package mailsync

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/oauth"
	"github.com/frostyard/frostmail/internal/providers"
	"github.com/frostyard/frostmail/internal/secrets"
	"github.com/frostyard/frostmail/internal/store"
)

// actor owns one account's connections. C1 runs sync and every change;
// C2, when the server has IDLE, idles on INBOX (All Mail on Gmail) and only
// signals changes; C3 fetches the bodies the user opens (bodies.go).
type actor struct {
	m           *Manager
	acct        store.Account
	cancel      context.CancelFunc
	done        chan struct{}
	wake        chan struct{} // a full pass
	ops         chan struct{} // offline actions are queued
	outbox      chan struct{} // a message was queued for sending
	drafts      chan struct{} // a draft changed
	sentRefresh chan struct{} // a sent copy is ready for sync
	bodies      chan bodyRequest
	// prefetch asks C3 to prefetch bodies, after a pass settles.
	prefetch chan struct{}

	// unsaved holds drafts whose copy the server refused, by the updated_at
	// that was refused; only the IMAP loop touches it.
	unsaved map[int64]time.Time

	// gmail is set per session when the account syncs the Gmail way
	// (ADR-0012); only the IMAP loop touches it.
	gmail bool
	// fresh collects messages new to a folder synced before, for the
	// next announcement; only the IMAP loop touches it.
	fresh []int64
	// ruleNotify holds the messages a rule's Send Notification named, for
	// the next announcement; only the IMAP loop touches it.
	ruleNotify []int64
	// copiedTo holds the mailboxes replayed copies went to, for syncCopies;
	// only the IMAP loop touches it.
	copiedTo map[int64]bool

	mu     sync.Mutex
	status api.SyncStatus
}

type bodyRequest struct {
	id int64
	// whole asks for the whole message, not only what a reader shows
	// (ADR-0037).
	whole bool
	reply chan bodyResult
}

type bodyResult struct {
	blobID string
	err    error
}

// errNoPassword means no password is stored for the account.
var errNoPassword = errors.New("no password is stored; use account.setPassword")

// errSignIn means an OAuth account has no usable grant: sign in again.
var errSignIn = errors.New("sign in again")

// credential returns what the account signs in with: its password, or for
// OAuth accounts a current access token (oauth true).
func (a *actor) credential(ctx context.Context) (secret string, isOAuth bool, err error) {
	if a.acct.Auth == api.AuthKindOAuth2 {
		if a.m.cfg.Tokens == nil {
			return "", true, fmt.Errorf("%w: maild has no OAuth sign-in", errSignIn)
		}
		tok, err := a.m.cfg.Tokens.AccessToken(ctx, a.acct.ID)
		if errors.Is(err, oauth.ErrReauth) || errors.Is(err, oauth.ErrNoClient) {
			return "", true, fmt.Errorf("%w: %w", errSignIn, err)
		}
		return tok, true, err
	}
	password, err := a.m.secrets.Get(ctx, secrets.AccountPassword(a.acct.ID))
	if errors.Is(err, secrets.ErrNotFound) {
		return "", false, errNoPassword
	}
	return password, false, err
}

// refreshed returns a new access token after the server refused one, or
// the error that ends the attempt.
func (a *actor) refreshed(ctx context.Context) (string, error) {
	a.m.cfg.Tokens.Invalidate(a.acct.ID)
	tok, _, err := a.credential(ctx)
	return tok, err
}

// refused records that the server refused the account's credential, so the
// account shows "Sign in again".
func (a *actor) refused(ctx context.Context) {
	err := a.m.db.Tx(context.WithoutCancel(ctx), func(tx *store.Tx) error { return tx.SetNeedsReauth(ctx, a.acct.ID, true) })
	if err != nil {
		a.m.log.Warn("mark account for sign-in", "account", a.acct.ID, "err", err)
	}
}

// signedIn clears "Sign in again" once the server takes the credential: a
// mark from a refusal that a later login proves wrong goes away.
func (a *actor) signedIn(ctx context.Context) {
	err := a.m.db.Tx(ctx, func(tx *store.Tx) error { return tx.SetNeedsReauth(ctx, a.acct.ID, false) })
	if err != nil {
		a.m.log.Warn("clear the account's sign-in mark", "account", a.acct.ID, "err", err)
	}
}

func (a *actor) stop() {
	a.cancel()
	<-a.done
}

func (a *actor) getStatus() api.SyncStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.status
}

// setStatus changes the status and publishes it.
func (a *actor) setStatus(f func(*api.SyncStatus)) {
	a.mu.Lock()
	f(&a.status)
	s := a.status
	a.mu.Unlock()
	a.m.progress(s)
}

func (a *actor) phase(p api.SyncPhase, err error) {
	a.setStatus(func(s *api.SyncStatus) {
		s.Phase, s.Mailbox, s.Done, s.Total = p, nil, 0, 0
		s.Error = nil
		if err != nil {
			text := err.Error()
			s.Error = &text
			var class api.ErrorClass
			switch {
			case p == api.SyncPhaseUnauthorized:
				class = api.ErrorClassAuth // also covers missing credentials and expired grants
			case errors.Is(err, secrets.ErrNoKeyring), errors.Is(err, secrets.ErrDismissed),
				errors.Is(err, secrets.ErrUnavailable), errors.Is(err, secrets.ErrUnseal):
				class = api.ErrorClassSecretstore
			default:
				class, _, _ = activity.Classify(err)
			}
			s.ErrorClass = &class
		}
		// Keep the typed failure visible during a retry until a pass succeeds.
	})
}

// run connects and syncs until ctx ends, retrying failures with backoff.
// A rejected login waits for a restart (a new password) or a sync request;
// a mailbox the server cannot open now (imapx.ErrUnavailable) is retried.
// An account that has never synced waits the same way for its first
// password, which is no refusal: it logs no stop and carries no sign-in mark.
//
// A store write that fails to apply the server's state records
// CodeApplyFailed once in each streak of failed sessions (recordApply).
func (a *actor) run(ctx context.Context) {
	backoff := a.m.cfg.MinBackoff
	applyReported := false
	for {
		healthy, err := a.connected(ctx)
		if ctx.Err() != nil {
			return
		}
		if healthy {
			backoff = a.m.cfg.MinBackoff
		}
		applyReported = a.recordApply(err, healthy, applyReported)
		waiting := errors.Is(err, errNoPassword) && a.neverSynced(ctx)
		if waiting {
			a.m.log.Info("sync waits for a password", "account", a.acct.ID)
		} else {
			a.m.log.Warn("sync stopped", "account", a.acct.ID, "err", err)
		}
		var retry <-chan time.Time
		switch {
		case waiting:
			a.phase(api.SyncPhaseUnauthorized, err)
		case errors.Is(err, imapx.ErrAuth), errors.Is(err, errNoPassword), errors.Is(err, errSignIn):
			a.refused(ctx)
			a.phase(api.SyncPhaseUnauthorized, err)
			if ctx.Err() == nil { // not a run being stopped for a restart
				a.record(activity.SignInNeeded(a.acct.ID, api.ActivityServerIMAP, err))
			}
		default:
			a.phase(api.SyncPhaseOffline, err)
			if ctx.Err() == nil {
				a.record(activity.Lost(a.acct.ID, api.ActivityServerIMAP, err))
			}
			retry = time.After(backoff)
			backoff = min(backoff*2, a.m.cfg.MaxBackoff)
		}
		select {
		case <-ctx.Done():
			return
		case <-retry:
		case <-a.wake:
		}
	}
}

// neverSynced reports whether no pass has ever stored this account's
// mailboxes, so the account has not synced yet: an account just added, which
// waits for its first password, is not one the server refused.
func (a *actor) neverSynced(ctx context.Context) bool {
	mbs, err := a.m.db.ListMailboxes(ctx, a.acct.ID)
	if err != nil {
		a.m.log.Warn("list mailboxes to tell a new account", "account", a.acct.ID, "err", err)
		return false
	}
	return len(mbs) == 0
}

func (a *actor) dialOptions(secret string, isOAuth bool) imapx.DialOptions {
	s := a.acct.IMAP
	opts := imapx.DialOptions{
		Host: s.Host, Port: s.Port, TLS: s.TLS, Username: s.Username, Password: secret, OAuth: isOAuth,
		ReadOnly: a.acct.ReadOnly, InsecureSkipVerify: a.m.cfg.InsecureSkipVerify,
		Log: a.m.log.With("account", a.acct.ID),
	}
	return opts
}

// traced is dialOptions for C1, the connection traces record.
func (a *actor) traced(opts imapx.DialOptions) imapx.DialOptions {
	if a.m.cfg.Trace != nil {
		opts.Trace = a.m.cfg.Trace(a.acct.ID)
	}
	return opts
}

// connected runs one connected session. healthy reports whether it got as
// far as a completed pass, which resets the retry backoff.
func (a *actor) connected(ctx context.Context) (healthy bool, err error) {
	secret, isOAuth, err := a.credential(ctx)
	if err != nil {
		return false, err
	}
	opts := a.dialOptions(secret, isOAuth)
	a.phase(api.SyncPhaseConnecting, nil)
	began := time.Now()
	openCtx := imapx.WithReadSilence(ctx, a.m.cfg.ReadSilence)
	cmd, err := imapx.Open(openCtx, a.traced(opts))
	if errors.Is(err, imapx.ErrAuth) && isOAuth {
		// Usually an expired access token: refresh once and try again.
		if opts.Password, err = a.refreshed(ctx); err != nil {
			return false, err
		}
		cmd, err = imapx.Open(openCtx, a.traced(opts))
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = cmd.Close() }()
	a.record(activity.Connected(a.acct.ID, time.Since(began)))
	a.signedIn(ctx)
	a.gmail = providers.ForKind(a.acct.Kind).Quirks.Gmail && cmd.Caps.Gmail

	// A stopped save may have APPENDed a copy the row still shows as
	// pending. Queue its proven deletion before any save of this session
	// (plan 0019 P2-S4, ADR-0065).
	if err := a.queuePendingCopies(ctx); err != nil {
		return false, err
	}
	if err := a.replay(ctx, cmd); err != nil {
		return false, err
	}
	mailboxes, err := a.fullPass(ctx, cmd)
	if err != nil {
		return false, err
	}
	// Ops that needed the mailbox list (a Sent copy on a new account).
	if err := a.replay(ctx, cmd); err != nil {
		return false, err
	}
	if err := a.saveDrafts(ctx, cmd); err != nil {
		return false, err
	}
	saveAt := a.nextDraftSave(ctx, true)
	a.settled(ctx)

	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dirty := make(chan struct{}, 1)
	idleErr := make(chan error, 1)
	watched := a.watched(mailboxes)
	if !cmd.Caps.Idle {
		watched = nil
	}
	if watched != nil {
		go a.idleLoop(sctx, opts, watched.Path, dirty, idleErr)
	}
	every := a.m.cfg.PollInterval
	if a.gmail {
		every = min(every, a.m.cfg.GmailPoll)
	}
	poll := time.NewTicker(every)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return true, ctx.Err()
		case err := <-idleErr:
			return true, fmt.Errorf("idle connection: %w", err)
		case <-dirty:
			a.record(activity.IdleWoke(a.acct.ID, watched.ID))
			// Queued ops replay before every pass: a source mailbox
			// reconciled before its move replays would take the moved
			// message back as new mail.
			if err := a.replay(ctx, cmd); err != nil {
				return true, err
			}
			if err := a.refresh(ctx, cmd, *watched); err != nil {
				return true, err
			}
			a.settled(ctx)
		case <-poll.C:
			if err := a.replay(ctx, cmd); err != nil {
				return true, err
			}
			if err := a.pollPass(ctx, cmd, mailboxes, watched); err != nil {
				return true, err
			}
			a.settled(ctx)
		case <-a.wake:
			if err := a.replay(ctx, cmd); err != nil {
				return true, err
			}
			if mailboxes, err = a.fullPass(ctx, cmd); err != nil {
				return true, err
			}
			a.settled(ctx)
		case <-a.ops:
			if err := a.replay(ctx, cmd); err != nil {
				return true, err
			}
			if synced, err := a.syncCopies(ctx, cmd); err != nil {
				return true, err
			} else if synced {
				a.settled(ctx)
			}
		case <-a.sentRefresh:
			if err := a.replay(ctx, cmd); err != nil {
				return true, err
			}
			if err := a.refreshSent(ctx, cmd); err != nil {
				return true, err
			}
			a.settled(ctx)
		case <-a.drafts:
			saveAt = a.nextDraftSave(ctx, false)
		case <-saveAt:
			if err := a.saveDrafts(ctx, cmd); err != nil {
				return true, err
			}
			saveAt = a.nextDraftSave(ctx, true)
			a.settled(ctx)
		}
	}
}

// syncCopies brings the mailboxes replayed copies went to up to date, so
// the copies show without waiting for the next poll. It reports whether
// it synced any.
func (a *actor) syncCopies(ctx context.Context, cmd *imapx.Session) (bool, error) {
	synced := false
	for id := range a.copiedTo {
		delete(a.copiedTo, id)
		mb, err := a.mailbox(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue // gone since; the next full pass relists
		}
		if err != nil {
			return synced, err
		}
		if err := a.refresh(ctx, cmd, mb); err != nil {
			return synced, err
		}
		synced = true
	}
	return synced, nil
}

// settled runs the rules on the new inbox mail of the work just done,
// announces the new mail, goes idle, and has C3 prefetch bodies.
func (a *actor) settled(ctx context.Context) {
	a.runRules(ctx)
	a.announceNew(ctx)
	a.idlePhase()
	if !a.m.cfg.NoPrefetch {
		select {
		case a.prefetch <- struct{}{}:
		default:
		}
	}
}

func (a *actor) idlePhase() {
	now := time.Now().UTC()
	a.setStatus(func(s *api.SyncStatus) {
		s.Phase, s.Mailbox, s.Done, s.Total, s.Error = api.SyncPhaseIdle, nil, 0, 0, nil
		s.ErrorClass = nil
		s.LastSyncAt = &now
	})
}

// watched is the mailbox C2 idles on: All Mail for Gmail, else INBOX.
func (a *actor) watched(mbs []store.Mailbox) *store.Mailbox {
	if a.gmail {
		return byRole(mbs, api.MailboxRoleAll)
	}
	return byRole(mbs, api.MailboxRoleInbox)
}

// refresh brings a mailbox up to date; on Gmail that is a Gmail pass, which
// any change to a label or synced folder needs.
func (a *actor) refresh(ctx context.Context, cmd *imapx.Session, mb store.Mailbox) error {
	ctx = imapx.WithReadSilence(ctx, a.m.cfg.ReadSilence)
	if a.gmail {
		return a.gmailPass(ctx, cmd)
	}
	return a.reconcile(ctx, cmd, mb)
}

// requestSentRefresh coalesces sends into a normal sync on the IMAP actor.
// SMTP acceptance and any APPEND op settle independently of that sync.
func (a *actor) requestSentRefresh() {
	select {
	case a.sentRefresh <- struct{}{}:
	default:
	}
}

func (a *actor) refreshSent(ctx context.Context, cmd *imapx.Session) error {
	sent, err := a.m.db.MailboxByRole(ctx, a.acct.ID, api.MailboxRoleSent)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// Gmail's Sent is a label; refresh uses the usual Gmail pass.
	return a.refresh(ctx, cmd, sent)
}

// fullPass lists mailboxes, mirrors them into the store, and reconciles each
// selectable one, INBOX first.
func (a *actor) fullPass(ctx context.Context, cmd *imapx.Session) ([]store.Mailbox, error) {
	ctx = imapx.WithReadSilence(ctx, a.m.cfg.ReadSilence)
	a.phase(api.SyncPhaseListing, nil)
	began := time.Now()
	list, err := cmd.List(ctx)
	if err != nil {
		return nil, err
	}
	a.record(activity.Listed(a.acct.ID, len(list), time.Since(began)))
	selectable := map[string]bool{}
	for _, mb := range list {
		selectable[mb.Path] = mb.Selectable
	}
	var mailboxes []store.Mailbox
	err = a.m.db.Tx(ctx, func(tx *store.Tx) error {
		var err error
		if mailboxes, err = tx.ReplaceMailboxes(ctx, a.acct.ID, list); err != nil || !a.gmail {
			return err
		}
		return tx.MarkGmailLabels(ctx, a.acct.ID)
	})
	if err != nil {
		return nil, applied(ctx, err)
	}
	if a.gmail {
		return mailboxes, a.gmailPass(ctx, cmd)
	}
	for _, mb := range mailboxes { // ListMailboxes order: INBOX, drafts, sent, …
		if !selectable[mb.Path] {
			continue
		}
		if err := a.reconcile(ctx, cmd, mb); err != nil {
			return nil, err
		}
	}
	return mailboxes, nil
}

// pollPass checks every selectable mailbox with STATUS and reconciles those
// whose state moved. The mailbox C2 watches is refreshed by a pass of its
// own instead: SELECT and its fast path, without a STATUS on a mailbox the
// watch may have selected, and a pass that finds new mail records it. Gmail
// polls differently (gmailPoll).
func (a *actor) pollPass(ctx context.Context, cmd *imapx.Session, mailboxes []store.Mailbox, watched *store.Mailbox) error {
	ctx = imapx.WithReadSilence(ctx, a.m.cfg.ReadSilence)
	if a.gmail {
		return a.gmailPoll(ctx, cmd, mailboxes)
	}
	for _, mb := range mailboxes {
		if watched != nil && mb.ID == watched.ID {
			added, err := a.reconcileCounted(ctx, cmd, mb, true)
			if err != nil {
				return err
			}
			if added > 0 {
				a.record(activity.PollCaught(a.acct.ID, mb.ID, added))
			}
			continue
		}
		st, ok, err := a.m.db.MailboxSyncState(ctx, mb.ID)
		if err != nil {
			return err
		}
		status, err := cmd.Status(ctx, mb.Path)
		if errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if err != nil {
			continue // \Noselect and vanished mailboxes; the next full pass relists
		}
		if ok && status.UIDValidity == st.UIDValidity && status.UIDNext == st.UIDNext &&
			status.Messages == st.ServerCount && status.HighestModSeq == st.HighestModSeq && cmd.Caps.CondStore {
			continue
		}
		if err := a.reconcile(ctx, cmd, mb); err != nil {
			return err
		}
	}
	return nil
}

// idleLoop keeps C2 in IDLE on path and signals dirty after every wake-up,
// whether from an unsolicited response or the IdleMax restart (a spare
// reconcile pass then takes the fast path).
func (a *actor) idleLoop(ctx context.Context, opts imapx.DialOptions, path string, dirty chan<- struct{}, errc chan<- error) {
	ctx = imapx.WithReadSilence(ctx, a.m.cfg.ReadSilence)
	wake := make(chan struct{}, 1)
	opts.OnUpdate = func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	opts = a.traced(opts)
	s, err := imapx.Open(ctx, opts)
	if err != nil {
		errc <- err
		return
	}
	defer func() { _ = s.Close() }()
	if _, err := s.Select(ctx, path); err != nil {
		errc <- err
		return
	}
	// Mail that arrived between C1's pass and this SELECT is already in
	// the SELECT result, so no unsolicited EXISTS will report it: ask for
	// one reconcile now (the fast path makes it cheap when nothing came).
	select {
	case dirty <- struct{}{}:
	default:
	}
	for {
		if err := s.Idle(ctx, wake, a.m.cfg.IdleMax, nil); err != nil {
			if ctx.Err() == nil {
				errc <- err
			}
			return
		}
		if ctx.Err() != nil {
			return
		}
		select {
		case dirty <- struct{}{}:
		default:
		}
	}
}
