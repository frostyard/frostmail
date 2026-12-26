package mailsync

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/providers"
	"github.com/frostyard/frostmail/internal/smtpx"
	"github.com/frostyard/frostmail/internal/store"
)

// Sending (docs/design/send.md, Outbox). Each account has a sender next to
// its IMAP actor, so mail goes out while IMAP is down. A message the SMTP
// server accepted is marked accepted, its draft deleted and its Sent copy
// queued as an offline op, all in one transaction; the IMAP actor writes
// the copy and marks it sent. Rows left in sending by a stopped sender are
// checked against Sent before the next sender submits mail.

// The op kinds pending_ops allows for these (migration 0001).
const (
	opAppendSent = "append"
	opRemoveCopy = "delete"
)

// appendSentOp saves a sent message in the account's Sent mailbox.
type appendSentOp struct {
	Outbox    int64  `json:"outbox"`
	Blob      string `json:"blob"`
	MessageID string `json:"messageId"`
}

// removeCopyOp is an op queued before the proven deletion (plan 0019 P2-S2):
// a mailbox ID and a UID, with no Message-ID or tag. It never deletes anything.
type removeCopyOp struct {
	Mailbox int64  `json:"mailbox"`
	UID     uint32 `json:"uid"`
}

// Kick tells an account's IMAP actor that offline ops are queued.
func (m *Manager) Kick(accountID int64) { m.kick(accountID) }

// OutboxChanged wakes an account's sender: a message was queued or retried.
func (m *Manager) OutboxChanged(accountID int64) {
	if a := m.actor(accountID); a != nil {
		select {
		case a.outbox <- struct{}{}:
		default:
		}
	}
}

// DraftsChanged tells an account's IMAP actor that a draft changed, so it
// saves the server copy once the draft is quiet.
func (m *Manager) DraftsChanged(accountID int64) {
	if a := m.actor(accountID); a != nil {
		select {
		case a.drafts <- struct{}{}:
		default:
		}
	}
}

// addInterrupted records outbox rows left in sending, for the account's
// next sender to check.
func (m *Manager) addInterrupted(accountID int64, ids ...int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.interrupted[accountID] = append(m.interrupted[accountID], ids...)
}

func (m *Manager) takeInterrupted(accountID int64) []int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := m.interrupted[accountID]
	delete(m.interrupted, accountID)
	return ids
}

// collectInterrupted finds rows a previous maild left in sending.
func (m *Manager) collectInterrupted(ctx context.Context) error {
	rows, err := m.db.OutboxInState(ctx, 0, "sending")
	if err != nil {
		return fmt.Errorf("interrupted sends: %w", err)
	}
	for _, r := range rows {
		m.addInterrupted(r.AccountID, r.ID)
	}
	return nil
}

// sendLoop sends the account's due messages until ctx ends, waking when a
// message is queued and when the next one falls due.
func (a *actor) sendLoop(ctx context.Context) {
	if err := a.settleInterrupted(ctx); err != nil && ctx.Err() == nil {
		a.m.log.Warn("recover outbox", "account", a.acct.ID, "err", err)
	}
	if a.acct.ReadOnly {
		<-ctx.Done() // nothing is sent; making the account writable restarts the actor
		return
	}
	for {
		a.sendDue(ctx)
		var due <-chan time.Time
		at, ok, err := a.m.db.NextOutboxDue(ctx, a.acct.ID)
		switch {
		case err != nil && ctx.Err() == nil:
			a.m.log.Warn("outbox", "account", a.acct.ID, "err", err)
			due = time.After(a.m.cfg.MaxBackoff)
		case ok:
			// At least a moment, so a row the clock disagrees about cannot
			// spin, and at most a minute: timers do not run while the
			// computer sleeps, so a Send Later time is checked against the
			// wall clock (ADR-0025).
			due = time.After(min(max(time.Until(at), 10*time.Millisecond), time.Minute))
		}
		select {
		case <-ctx.Done():
			return
		case <-a.outbox:
		case <-due:
		}
	}
}

// sendDue sends every queued message whose time has come, oldest first.
func (a *actor) sendDue(ctx context.Context) {
	items, err := a.m.db.DueOutbox(ctx, a.acct.ID, time.Now())
	if err != nil {
		if ctx.Err() == nil {
			a.m.log.Warn("outbox", "account", a.acct.ID, "err", err)
		}
		return
	}
	for _, it := range items {
		if ctx.Err() != nil {
			return
		}
		if err := a.sendOne(ctx, it.ID); err != nil && ctx.Err() == nil {
			a.m.log.Warn("send", "account", a.acct.ID, "outbox", it.ID, "err", err)
		}
	}
}

// sendOne claims a queued message, submits it, and records the outcome.
func (a *actor) sendOne(ctx context.Context, id int64) error {
	var it store.OutboxItem
	err := a.m.db.TxDurable(ctx, func(tx *store.Tx) error {
		// Use the row we actually claim, not a snapshot from before a
		// concurrent reschedule or draft deletion.
		var err error
		if it, err = tx.GetOutbox(ctx, id); err != nil {
			return err
		}
		if it.SendAt.After(time.Now()) {
			return store.ErrConflict
		}
		// A user may have retried an unconfirmed reply just before giving
		// a different answer. Keep the warning, but do not submit it.
		if it.DraftID == 0 && it.LastError == store.OutboxDeliveryUnknown {
			stale, err := tx.InvitationReplySuperseded(ctx, it.ID)
			if err != nil {
				return err
			}
			if stale {
				if err := tx.MoveOutbox(ctx, it.ID, "queued", "failed"); err != nil {
					return err
				}
				it.State = "failed"
				return emitOutbox(ctx, tx, it, api.OutboxStateFailed)
			}
		}
		if err := tx.MoveOutbox(ctx, it.ID, "queued", "sending"); err != nil {
			return err
		}
		return emitOutbox(ctx, tx, it, api.OutboxStateSending)
	})
	if errors.Is(err, store.ErrConflict) || errors.Is(err, store.ErrNotFound) {
		return nil // cancelled, or claimed by someone else
	}
	if err != nil {
		return err
	}
	if it.State == "failed" {
		return nil // superseded before the retry was claimed
	}
	wasUnconfirmed := it.LastError == store.OutboxDeliveryUnknown
	if wasUnconfirmed {
		found, err := a.findInSent(ctx, it)
		if found {
			return a.acceptSentCopy(context.WithoutCancel(ctx), it)
		}
		if err != nil && ctx.Err() == nil {
			a.logSentCheck(it, err)
		}
	}
	began := time.Now()
	// Record acceptance as soon as the final DATA reply arrives, even if
	// ctx ends, before QUIT and the best-effort SMTP SIZE write.
	wctx := context.WithoutCancel(ctx)
	var recordErr error
	sendErr := a.submit(ctx, it, func() {
		elapsed := time.Since(began)
		recordErr = a.accepted(wctx, it, true)
		a.record(activity.Sent(a.acct.ID, elapsed))
	})
	switch {
	case sendErr == nil:
		return recordErr // a storage error is not an SMTP refusal
	case errors.Is(sendErr, smtpx.ErrDeliveryUnknown):
		return a.settleUnconfirmed(ctx, it, sendErr)
	case wasUnconfirmed:
		// A refusal of this attempt proves nothing about the previous one.
		// Park it again rather than rolling the user's one retry forward.
		return a.parkUnconfirmed(wctx, it, sendErr)
	case smtpx.Permanent(sendErr) || errors.Is(sendErr, errUnsendable):
		a.record(activity.SendFailed(a.acct.ID, sendErr, false))
		return a.failSend(wctx, it, sendErr.Error())
	default:
		a.record(activity.SendFailed(a.acct.ID, sendErr, true))
		next := time.Now().Add(retryDelay(sendErr, it.Attempts+1, a.m.cfg.SendRetry))
		return a.m.db.TxDurable(wctx, func(tx *store.Tx) error {
			if err := tx.RetryOutboxLater(wctx, it.ID, next, sendErr.Error()); err != nil {
				return err
			}
			return emitSendFailure(wctx, tx, it, api.OutboxStateQueued, sendErr.Error())
		})
	}
}

// retryDelay is how long a message waits after a temporary failure, in
// units of Config.SendRetry (a minute): one unit while the server cannot be
// reached (so mail goes out soon after it returns), else 1, 2, 5 and 15
// units by attempt, then 60.
func retryDelay(err error, attempt int, unit time.Duration) time.Duration {
	if !smtpx.Replied(err) {
		return unit
	}
	steps := []time.Duration{1, 2, 5, 15}
	if attempt >= 1 && attempt <= len(steps) {
		return steps[attempt-1] * unit
	}
	return 60 * unit
}

// submit hands one message to the account's SMTP server. For OAuth
// accounts a refused token is refreshed once.
func (a *actor) submit(ctx context.Context, it store.OutboxItem, onAccepted func()) error {
	secret, isOAuth, err := a.credential(ctx)
	if errors.Is(err, errNoPassword) || errors.Is(err, errSignIn) {
		return fmt.Errorf("%w: %w", smtpx.ErrAuth, err)
	}
	if err != nil {
		return err
	}
	s := a.acct.SMTP
	opts := smtpx.Options{
		Host: s.Host, Port: s.Port, TLS: s.TLS, Username: s.Username, Password: secret, OAuth: isOAuth,
		InsecureSkipVerify: a.m.cfg.InsecureSkipVerify, OnAccepted: onAccepted,
	}
	sizeSeen := int64(-1)
	opts.SizeSeen = func(limit int64) { sizeSeen = limit }
	err = a.sendBlob(ctx, opts, it)
	if errors.Is(err, smtpx.ErrAuth) && isOAuth {
		if opts.Password, err = a.refreshed(ctx); err != nil {
			err = fmt.Errorf("%w: %w", smtpx.ErrAuth, err)
		} else {
			err = a.sendBlob(ctx, opts, it)
		}
	}
	if sizeSeen >= 0 {
		wctx := context.WithoutCancel(ctx)
		if saveErr := a.m.db.Tx(wctx, func(tx *store.Tx) error {
			return tx.SetSMTPMaxSize(wctx, a.acct.ID, s, sizeSeen)
		}); saveErr != nil {
			a.m.log.Warn("smtp size", "account", a.acct.ID, "err", saveErr)
		}
	}
	return err
}

// sendBlob submits the outbox row's built message.
func (a *actor) sendBlob(ctx context.Context, opts smtpx.Options, it store.OutboxItem) error {
	f, err := a.m.blobs.Open(it.BlobID)
	if err != nil {
		return fmt.Errorf("%w: %w", errUnsendable, err)
	}
	defer f.Close()
	size, err := blobSize(f)
	if err != nil {
		return err
	}
	return smtpx.Send(ctx, opts, smtpx.Envelope{From: it.From, To: it.Recipients}, size, f)
}

// errUnsendable marks a send that can never work: the built message is
// gone from the blob store.
var errUnsendable = errors.New("the built message is missing")

func blobSize(r io.Reader) (int64, error) {
	f, ok := r.(*os.File)
	if !ok {
		return 0, errors.New("blob is not a file")
	}
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

// accepted records that the server took a message: the row moves to
// accepted, any unchanged draft and its server copy go, the recipients are
// counted for suggestions, and the Sent copy is queued (Gmail and Outlook.com file
// their own, the profile's SavesSent, so their rows are sent at once).
// appendCopy false means the copy is known to be in Sent already.
func (a *actor) accepted(ctx context.Context, it store.OutboxItem, appendCopy bool) error {
	serverFilesCopy := appendCopy && providers.ForKind(a.acct.Kind).Quirks.SavesSent
	err := a.m.db.TxDurable(ctx, func(tx *store.Tx) error {
		if err := tx.MoveOutbox(ctx, it.ID, "sending", "accepted"); err != nil {
			return err
		}
		if err := finishDraft(ctx, tx, it); err != nil {
			return err
		}
		seen := append([]store.Address(nil), it.To...)
		for _, r := range it.Recipients {
			seen = append(seen, store.Address{Addr: r})
		}
		if err := tx.RecordAddresses(ctx, seen, tx.Now()); err != nil {
			return err
		}
		if !appendCopy || serverFilesCopy {
			if err := tx.MoveOutbox(ctx, it.ID, "accepted", "sent"); err != nil {
				return err
			}
			return emitOutbox(ctx, tx, it, api.OutboxStateSent)
		}
		op := appendSentOp{Outbox: it.ID, Blob: it.BlobID, MessageID: it.MessageID}
		if _, err := tx.QueueOp(ctx, a.acct.ID, opAppendSent, op, nil); err != nil {
			return err
		}
		return emitOutbox(ctx, tx, it, api.OutboxStateAccepted)
	})
	if err != nil {
		return err
	}
	a.m.kick(a.acct.ID)
	if serverFilesCopy {
		a.requestSentRefresh()
	}
	return nil
}

// finishDraft removes only the draft version that was actually sent.
func finishDraft(ctx context.Context, tx *store.Tx, it store.OutboxItem) error {
	if it.DraftID == 0 {
		return nil
	}
	d, err := tx.GetDraft(ctx, it.DraftID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if it.DraftChanged(d.UpdatedAt) {
		return tx.DetachOutboxDraft(ctx, it.ID)
	}
	if _, err := tx.DeleteDraft(ctx, it.DraftID); err != nil {
		return err
	}
	if err := QueueDraftDeletions(ctx, tx, it.AccountID, d); err != nil {
		return err
	}
	return tx.Emit(ctx, api.DraftChanged{ID: d.ID, AccountID: d.AccountID, Deleted: true})
}

func emitOutbox(ctx context.Context, tx *store.Tx, it store.OutboxItem, state api.OutboxState) error {
	return tx.Emit(ctx, api.OutboxChanged{ID: it.ID, AccountID: it.AccountID, State: state})
}

// settleInterrupted checks only claims left by a stopped sender, not the
// current sender's in-flight SMTP attempts.
func (a *actor) settleInterrupted(ctx context.Context) error {
	ids := a.m.takeInterrupted(a.acct.ID)
	for i, id := range ids {
		it, err := a.m.db.GetOutbox(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			a.m.addInterrupted(a.acct.ID, ids[i:]...)
			return err
		}
		if it.State == "sending" {
			if err := a.settleUnconfirmed(ctx, it, smtpx.ErrDeliveryUnknown); err != nil {
				a.m.addInterrupted(a.acct.ID, ids[i+1:]...)
				return err
			}
		}
	}
	return nil
}

// settleUnconfirmed accepts a matching Sent copy as evidence of submission.
// No match, a missing mailbox and a failed lookup are all inconclusive.
func (a *actor) settleUnconfirmed(ctx context.Context, it store.OutboxItem, sendErr error) error {
	found, err := a.findInSent(ctx, it)
	wctx := context.WithoutCancel(ctx)
	switch {
	case found:
		if err = a.acceptSentCopy(wctx, it); err == nil {
			return nil
		}
	case ctx.Err() == nil:
		if err != nil {
			a.logSentCheck(it, err)
		}
		if err = a.parkUnconfirmed(wctx, it, sendErr); err == nil {
			return nil
		}
	}
	// A shutdown or failed store write leaves the durable sending claim
	// in place, so the next sender checks it instead of submitting it.
	a.m.addInterrupted(a.acct.ID, it.ID)
	return err
}

func (a *actor) acceptSentCopy(ctx context.Context, it store.OutboxItem) error {
	if err := a.accepted(ctx, it, false); err != nil {
		return err
	}
	a.requestSentRefresh()
	return nil
}

func (a *actor) logSentCheck(it store.OutboxItem, err error) {
	a.m.log.Warn("check Sent for unconfirmed send", "account", a.acct.ID, "outbox", it.ID, "err", err)
}

func (a *actor) parkUnconfirmed(ctx context.Context, it store.OutboxItem, err error) error {
	a.record(activity.SendUnconfirmed(a.acct.ID, err))
	return a.failSend(ctx, it, store.OutboxDeliveryUnknown)
}

func (a *actor) failSend(ctx context.Context, it store.OutboxItem, reason string) error {
	return a.m.db.TxDurable(ctx, func(tx *store.Tx) error {
		if err := tx.FailOutbox(ctx, it.ID, reason); err != nil {
			return err
		}
		return emitSendFailure(ctx, tx, it, api.OutboxStateFailed, reason)
	})
}

// emitSendFailure retires a superseded reply whose submission was still in
// flight when the new answer was queued. Keep any uncertain outcome visible.
func emitSendFailure(ctx context.Context, tx *store.Tx, it store.OutboxItem, state api.OutboxState, reason string) error {
	if it.DraftID == 0 && reason != store.OutboxDeliveryUnknown {
		stale, err := tx.InvitationReplySuperseded(ctx, it.ID)
		if err != nil {
			return err
		}
		if stale {
			if err := tx.DeleteOutbox(ctx, it.ID); err != nil {
				return err
			}
			return tx.Emit(ctx, api.OutboxChanged{ID: it.ID, AccountID: it.AccountID, State: api.OutboxStateSending, Deleted: true})
		}
	}
	return emitOutbox(ctx, tx, it, state)
}

// findInSent uses a bounded, read-only IMAP session. This checks the server
// even if the regular sync is offline or has not imported the copy yet.
func (a *actor) findInSent(ctx context.Context, it store.OutboxItem) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	secret, isOAuth, err := a.credential(ctx)
	if err != nil {
		return false, err
	}
	opts := a.dialOptions(secret, isOAuth)
	opts.ReadOnly = true
	cmd, err := imapx.Open(ctx, opts)
	if errors.Is(err, imapx.ErrAuth) && isOAuth {
		if opts.Password, err = a.refreshed(ctx); err == nil {
			cmd, err = imapx.Open(ctx, opts)
		}
	}
	if err != nil {
		return false, err
	}
	defer cmd.Close()

	path, err := a.sentPath(ctx, cmd)
	if err != nil || path == "" {
		return false, err
	}
	if _, err := cmd.Select(ctx, path); err != nil {
		return false, err
	}
	fields := []string{"Message-ID"}
	if field := providers.ForKind(a.acct.Kind).Quirks.OriginalMessageID; field != "" {
		fields = append(fields, field)
	}
	// A redirect's ID is in Resent-Message-ID, not the source's Message-ID.
	fields = append(fields, "Resent-Message-ID")
	for _, field := range fields {
		found, err := cmd.HasHeaderMessageID(ctx, field, it.MessageID)
		if found || err != nil {
			return found, err
		}
	}
	return false, nil
}

func (a *actor) sentPath(ctx context.Context, cmd *imapx.Session) (string, error) {
	// Prefer the stored role (it may be set by the user). Before the first
	// sync, resolve the role from the server's mailbox list instead.
	sent, err := a.m.db.MailboxByRole(ctx, a.acct.ID, api.MailboxRoleSent)
	if err == nil {
		return sent.Path, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	mailboxes, err := cmd.List(ctx)
	if err != nil {
		return "", err
	}
	for _, mb := range mailboxes {
		if mb.Role == api.MailboxRoleSent && mb.Selectable {
			return mb.Path, nil
		}
	}
	return "", nil
}

// replayAppendSent writes a sent message's copy into Sent, unless a copy
// with its Message-ID is already there (a replay after a crash), and marks
// the row sent. Without a Sent mailbox the row is marked sent directly.
func (a *actor) replayAppendSent(ctx context.Context, cmd conn, op store.Op) error {
	var p appendSentOp
	if err := json.Unmarshal(op.Payload, &p); err != nil {
		return err
	}
	mbs, err := a.m.db.ListMailboxes(ctx, a.acct.ID)
	if err != nil {
		return err
	}
	if len(mbs) == 0 {
		return errAfterListing // never listed: whether there is a Sent mailbox is unknown
	}
	sent, err := a.m.db.MailboxByRole(ctx, a.acct.ID, api.MailboxRoleSent)
	if errors.Is(err, store.ErrNotFound) {
		return a.markSent(ctx, p.Outbox)
	}
	if err != nil {
		return err
	}
	if _, err := cmd.Select(ctx, sent.Path); err != nil {
		return err
	}
	have, err := cmd.SearchMessageID(ctx, p.MessageID)
	if err != nil {
		return err
	}
	if len(have) == 0 {
		raw, err := a.readBlob(p.Blob)
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("sent copy: %w: %w", store.ErrNotFound, err) // refused: settle the row
		}
		if err != nil {
			return err
		}
		if _, err := cmd.Append(ctx, sent.Path, raw, []string{`\Seen`}); err != nil {
			return err
		}
	}
	if err := a.markSent(ctx, p.Outbox); err != nil {
		return err
	}
	a.requestSentRefresh()
	return nil
}

// errAfterListing keeps an op queued until the account's mailboxes have
// been listed; the replay after the first full pass runs it.
var errAfterListing = errors.New("mailsync: the op waits for the mailbox list")

// markSent moves an accepted row to sent.
func (a *actor) markSent(ctx context.Context, id int64) error {
	return a.m.db.Tx(ctx, func(tx *store.Tx) error {
		err := tx.MoveOutbox(ctx, id, "accepted", "sent")
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrConflict) {
			return nil
		}
		if err != nil {
			return err
		}
		return tx.Emit(ctx, api.OutboxChanged{ID: id, AccountID: a.acct.ID, State: api.OutboxStateSent})
	})
}

func (a *actor) readBlob(id string) ([]byte, error) {
	f, err := a.m.blobs.Open(id)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}
