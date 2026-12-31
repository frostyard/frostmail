// Package serversearch keeps read-only IMAP search independent of the sync
// actor. It shares the normal OAuth token source, but never writes mail,
// blobs, or arrival notifications.
package serversearch

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/mailsync"
	"github.com/frostyard/frostmail/internal/oauth"
	"github.com/frostyard/frostmail/internal/secrets"
	"github.com/frostyard/frostmail/internal/store"
)

const (
	requestLimit = 10 * time.Second
	handleTTL    = 5 * time.Minute
)

// Service shares only an in-flight job limit across connections. Search
// handles are kept in the connection's own Scope, never in this map.
type Service struct {
	db       *store.DB
	secrets  credentialReader
	tokens   mailsync.TokenSource
	insecure bool
	mu       sync.Mutex
	active   map[int64]*job
}

type job struct {
	scope *Scope
	s     *search
	done  chan struct{}
}

type credentialReader interface {
	Get(context.Context, string) (string, error)
}

func New(db *store.DB, sec credentialReader, tokens mailsync.TokenSource, insecure bool) *Service {
	return &Service{db: db, secrets: sec, tokens: tokens, insecure: insecure, active: make(map[int64]*job)}
}

// Scope belongs to one RPC connection. Cancel works for both a running
// request and a completed search, including any open in flight.
type Scope struct {
	mu      sync.Mutex
	current *search
}

type search struct {
	ctx    context.Context
	cancel context.CancelFunc
	// Set once under Scope.mu, after all hits are ready.
	result *result
}

type result struct {
	accountID, mailboxID int64
	folder               store.SearchFolder
	uidValidity          uint32 // generation of the EXAMINEd folder, never of a different window source
	uids                 map[string]uint32
}

func (sc *Scope) start(ctx context.Context, ttl time.Duration) *search {
	sctx, cancel := context.WithTimeout(ctx, ttl)
	s := &search{ctx: sctx, cancel: cancel}
	sc.mu.Lock()
	if old := sc.current; old != nil {
		old.cancel()
	}
	sc.current = s
	sc.mu.Unlock()
	context.AfterFunc(sctx, func() { sc.discard(s) })
	return s
}

func (sc *Scope) discard(s *search) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if sc.current == s {
		sc.current = nil
		s.cancel()
	}
}

func (sc *Scope) Cancel() {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if s := sc.current; s != nil {
		sc.current = nil
		s.cancel()
	}
}

func (sc *Scope) publish(s *search, r *result) bool {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if sc.current != s || s.ctx.Err() != nil {
		return false
	}
	s.result = r
	return true
}

func (sc *Scope) lookup(handle string) (*search, *result, uint32) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	s := sc.current
	if s == nil || s.ctx.Err() != nil || s.result == nil {
		return nil, nil, 0
	}
	return s, s.result, s.result.uids[handle]
}

// acquire never queues behind another connection, nor behind an open on
// this search. A replacement may wait for its cancelled predecessor to
// close its socket, within the new request's deadline.
func (v *Service) acquire(ctx context.Context, sc *Scope, s *search, accountID int64) (func(), error) {
	for ctx.Err() == nil {
		v.mu.Lock()
		old := v.active[accountID]
		if old == nil {
			j := &job{scope: sc, s: s, done: make(chan struct{})}
			v.active[accountID] = j
			v.mu.Unlock()
			return func() {
				v.mu.Lock()
				defer v.mu.Unlock()
				delete(v.active, accountID)
				close(j.done)
			}, nil
		}
		v.mu.Unlock()
		if old.scope != sc || old.s == s || old.s.ctx.Err() == nil {
			return nil, api.Conflict("another server search operation is running for this account")
		}
		select {
		case <-old.done:
		case <-ctx.Done():
		}
	}
	return nil, ctx.Err()
}

func (v *Service) Search(conn context.Context, sc *Scope, p *api.ServersearchSearchParams) (*api.ServerSearchResult, error) {
	s := sc.start(conn, handleTTL)
	keep := false
	defer func() {
		if !keep {
			sc.discard(s)
		}
	}()
	ctx, cancel := context.WithTimeout(s.ctx, requestLimit)
	defer cancel()
	terms, err := parseQuery(p.Query)
	if err != nil {
		return nil, err
	}
	answer := &api.ServerSearchResult{}
	folder, err := v.db.SearchFolder(ctx, p.AccountID, p.MailboxID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, api.NotFound("no such server folder in this account")
	}
	if err != nil {
		answer.Status = status(ctx, err)
		return answer, nil
	}
	answer.Folder = folder.Path
	if folder.SyncDays <= 0 {
		return nil, api.InvalidParams("this account keeps mail from every day; it has no older window to search")
	}
	if folder.LastSync.IsZero() {
		if folder.GmailLabel {
			return nil, api.Unavailable("wait for All Mail's local sync window to be applied")
		}
		return nil, api.Unavailable("wait for this folder's local sync window to be applied")
	}
	cutoff := mailsync.WindowStart(folder.SyncDays, folder.LastSync)
	answer.Cutoff = &cutoff
	release, err := v.acquire(ctx, sc, s, p.AccountID)
	if e, ok := errors.AsType[*api.Error](err); ok {
		return nil, e
	}
	if err != nil {
		answer.Status = status(ctx, err)
		return answer, nil
	}
	defer release()

	hits, limited, generation, err := v.searchOlder(ctx, p.AccountID, folder, cutoff, terms)
	if err == nil && ctx.Err() == nil {
		// Reject a changed scope, not a routine pass that left this day
		// and folder generation unchanged.
		err = v.checkFolder(ctx, p.AccountID, p.MailboxID, folder, true)
	}
	if errors.Is(err, errCredential) && ctx.Err() == nil {
		return nil, api.Unavailable("server search needs a current IMAP sign-in")
	}
	if err != nil || ctx.Err() != nil {
		answer.Status = status(ctx, err)
		return answer, nil
	}
	answer.Status = api.ServerSearchStatusOk
	switch {
	case limited:
		answer.Status = api.ServerSearchStatusLimited
	case len(hits) == 0:
		answer.Status = api.ServerSearchStatusEmpty
	}
	r := &result{accountID: p.AccountID, mailboxID: p.MailboxID, folder: folder, uidValidity: generation, uids: make(map[string]uint32, len(hits))}
	for _, h := range hits {
		handle := rand.Text()
		r.uids[handle] = h.UID
		answer.Hits = append(answer.Hits, api.ServerSearchHit{Handle: handle, From: h.From, Subject: h.Subject, Date: h.Date})
	}
	if !sc.publish(s, r) {
		answer.Status, answer.Hits = api.ServerSearchStatusCancelled, nil
		return answer, nil
	}
	keep = len(hits) != 0
	return answer, nil
}

func (v *Service) searchOlder(ctx context.Context, accountID int64, folder store.SearchFolder, cutoff time.Time, terms []imapx.ArchiveTerm) ([]imapx.ArchiveHit, bool, uint32, error) {
	s, selected, err := v.examine(ctx, accountID, folder, true)
	if err != nil {
		return nil, false, 0, err
	}
	defer s.Disconnect()
	// A Gmail label has no synced UID membership to compare with. Pin
	// the label generation from this session, not All Mail's generation.
	if selected.UIDValidity == 0 || !folder.GmailLabel && selected.UIDValidity != folder.WindowUIDValidity {
		return nil, false, 0, errStale
	}
	hits, limited, err := s.SearchOlder(ctx, cutoff, terms)
	return hits, limited, selected.UIDValidity, err
}

func (v *Service) Open(sc *Scope, p *api.ServersearchOpenParams) (*api.ServerSearchText, error) {
	s, r, uid := sc.lookup(p.Handle)
	if uid == 0 {
		return &api.ServerSearchText{Status: api.ServerSearchStatusStale}, nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, requestLimit)
	defer cancel()
	release, err := v.acquire(ctx, sc, s, r.accountID)
	if e, ok := errors.AsType[*api.Error](err); ok {
		return nil, e
	}
	if err != nil {
		return &api.ServerSearchText{Status: status(ctx, err)}, nil
	}
	defer release()
	text, err := v.openText(ctx, r, uid)
	if err == nil && ctx.Err() == nil {
		err = v.checkFolder(ctx, r.accountID, r.mailboxID, r.folder, false)
	}
	if errors.Is(err, errCredential) && ctx.Err() == nil {
		return nil, api.Unavailable("server search needs a current IMAP sign-in")
	}
	if s.ctx.Err() == context.DeadlineExceeded {
		return &api.ServerSearchText{Status: api.ServerSearchStatusStale}, nil
	}
	if err != nil || ctx.Err() != nil {
		return &api.ServerSearchText{Status: status(ctx, err)}, nil
	}
	return &api.ServerSearchText{Status: api.ServerSearchStatusOk, Text: text}, nil
}

func (v *Service) openText(ctx context.Context, r *result, uid uint32) (string, error) {
	if err := v.checkFolder(ctx, r.accountID, r.mailboxID, r.folder, false); err != nil {
		return "", err
	}
	s, selected, err := v.examine(ctx, r.accountID, r.folder, false)
	if err != nil {
		return "", err
	}
	defer s.Disconnect()
	if selected.UIDValidity != r.uidValidity {
		return "", errStale
	}
	return s.ArchiveText(ctx, uid)
}

func (v *Service) checkFolder(ctx context.Context, accountID, mailboxID int64, old store.SearchFolder, sameDay bool) error {
	f, err := v.db.SearchFolder(ctx, accountID, mailboxID)
	if errors.Is(err, store.ErrNotFound) {
		return errStale
	}
	if err != nil {
		return err
	}
	if f.Path != old.Path || f.IMAP != old.IMAP || f.Auth != old.Auth || f.SyncDays != old.SyncDays ||
		f.GmailLabel != old.GmailLabel || f.WindowMailboxID != old.WindowMailboxID ||
		f.WindowUIDValidity != old.WindowUIDValidity || f.LastSync.IsZero() ||
		(sameDay && !mailsync.WindowStart(f.SyncDays, f.LastSync).Equal(mailsync.WindowStart(old.SyncDays, old.LastSync))) {
		return errStale
	}
	return nil
}

var (
	errStale      = errors.New("search again")
	errCredential = errors.New("imap credential is not available")
)

func (v *Service) examine(ctx context.Context, accountID int64, folder store.SearchFolder, search bool) (*imapx.Session, imapx.Selected, error) {
	cfg := folder.IMAP
	opts := imapx.DialOptions{Host: cfg.Host, Port: cfg.Port, TLS: cfg.TLS, Username: cfg.Username, InsecureSkipVerify: v.insecure}
	opts.OAuth = folder.Auth == api.AuthKindOAuth2
	var err error
	if opts.OAuth {
		opts.Password, err = v.accessToken(ctx, accountID)
	} else {
		opts.Password, err = v.secrets.Get(ctx, secrets.AccountPassword(accountID))
		if errors.Is(err, secrets.ErrNotFound) {
			err = errCredential
		}
	}
	if err != nil {
		return nil, imapx.Selected{}, err
	}
	s, err := imapx.OpenArchive(ctx, opts, search)
	if opts.OAuth && errors.Is(err, imapx.ErrAuth) && ctx.Err() == nil {
		// As in sync, a server can refuse a token before its stated
		// expiry. The one refresh and retry share the request deadline.
		v.tokens.Invalidate(accountID)
		if opts.Password, err = v.accessToken(ctx, accountID); err != nil {
			return nil, imapx.Selected{}, err
		}
		s, err = imapx.OpenArchive(ctx, opts, search)
		if errors.Is(err, imapx.ErrAuth) {
			err = errCredential
		}
	}
	if err != nil {
		return nil, imapx.Selected{}, err
	}
	sel, err := s.Select(ctx, folder.Path)
	if err != nil {
		s.Disconnect()
		if code, _ := imapx.ResponseCode(err); code == "NONEXISTENT" {
			return nil, imapx.Selected{}, errStale
		}
		return nil, imapx.Selected{}, err
	}
	return s, sel, nil
}

func (v *Service) accessToken(ctx context.Context, accountID int64) (string, error) {
	if v.tokens == nil {
		return "", errCredential
	}
	token, err := v.tokens.AccessToken(ctx, accountID)
	if errors.Is(err, oauth.ErrReauth) || errors.Is(err, oauth.ErrNoClient) || errors.Is(err, oauth.ErrNoScope) {
		return "", errCredential
	}
	return token, err
}

// Never return the server's error text to the RPC runtime or a logger: it
// may repeat the user's search terms (even in an invalid reply).
func status(ctx context.Context, err error) api.ServerSearchStatus {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return api.ServerSearchStatusCancelled
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return api.ServerSearchStatusTimeout
	case errors.Is(err, errStale) || errors.Is(err, imapx.ErrNoMessage):
		return api.ServerSearchStatusStale
	case errors.Is(err, imapx.ErrSearchTooBroad):
		return api.ServerSearchStatusToobroad
	case errors.Is(err, imapx.ErrArchiveReadLimit):
		return api.ServerSearchStatusLimited
	case errors.Is(err, imapx.ErrUnavailable):
		return api.ServerSearchStatusOffline
	}
	class, _, _ := activity.Classify(err)
	switch class {
	case api.ErrorClassNetwork:
		return api.ServerSearchStatusOffline
	case api.ErrorClassTimeout:
		return api.ServerSearchStatusTimeout
	default:
		return api.ServerSearchStatusFailed
	}
}
