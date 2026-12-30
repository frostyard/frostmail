// Package mailsync keeps each account's local store in step with its IMAP
// server: one actor per account runs the reconcile pass, watches INBOX with
// IDLE, polls the other mailboxes and fetches bodies on demand
// (docs/design/sync.md).
package mailsync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/frostyard/std/problems"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/blob"
	"github.com/frostyard/frostmail/internal/notify"
	"github.com/frostyard/frostmail/internal/render"
	"github.com/frostyard/frostmail/internal/secrets"
	"github.com/frostyard/frostmail/internal/store"
)

// Config tunes sync. Zero fields take the defaults in brackets.
type Config struct {
	PollInterval time.Duration // polling interval for the watched INBOX and the other mailboxes [5m]
	// BodyIdle closes the body connection (C3) after this long without a
	// request [2m].
	BodyIdle time.Duration
	// NoPrefetch turns off C3's prefetch of recent INBOX and VIP bodies
	// (ADR-0037), for tests that watch the body connection.
	NoPrefetch bool
	// Now is the sync window's clock (ADR-0016): the day a pass searches
	// SINCE and its sync state's time [time.Now]. Replay tests stop it at
	// the recording's time.
	Now func() time.Time
	// GmailPoll is the Gmail accounts' polling interval [1m]: Gmail's IDLE
	// reports new mail but not label or flag changes made elsewhere.
	GmailPoll   time.Duration
	ReadSilence time.Duration // time without response bytes during a read pass [30s]
	IdleMax     time.Duration // re-issue IDLE before servers time it out [25m]
	Chunk       int           // UIDs per header fetch [500]
	MinBackoff  time.Duration // first retry after a failure [2s]
	MaxBackoff  time.Duration // longest retry interval [5m]
	// InsecureSkipVerify accepts any TLS certificate; for test servers only
	// (FROSTMAIL_INSECURE_TLS=1).
	InsecureSkipVerify bool
	// Trace, if set, receives each account's raw IMAP exchange.
	Trace func(accountID int64) io.Writer
	// DraftQuiet is how long a draft must be unchanged before its server
	// copy is written [5s].
	DraftQuiet time.Duration
	// Parts is the parts cache quoted inline images are read from when a
	// draft is built; nil leaves them out.
	Parts *render.PartsCache
	// Tokens gives OAuth accounts their access tokens (oauth.Manager); nil
	// leaves OAuth accounts unable to sign in.
	Tokens TokenSource
	// Announce shows an account's new inbox mail on the desktop
	// (notify.Desktop); nil announces nothing.
	Announce func(ctx context.Context, accountID int64, mail []notify.Mail) error
	// SendRetry is the unit of the outbox's retry schedule [1m]: one unit
	// when the temporary error carries no SMTP reply, else 1, 2, 5 and 15
	// units by attempt, then 60.
	SendRetry time.Duration
	// Problems, when set, records CodeApplyFailed in the local journal when
	// a store write that applies the server's state fails (ADR-0049); nil
	// records nothing.
	Problems *problems.Recorder
	// Activity, when set, records what sync does in the background
	// (ADR-0055); nil records nothing.
	Activity *activity.Hub
}

func (c Config) withDefaults() Config {
	if c.ReadSilence <= 0 {
		c.ReadSilence = 30 * time.Second
	}
	if c.PollInterval == 0 {
		c.PollInterval = 5 * time.Minute
	}
	if c.GmailPoll == 0 {
		c.GmailPoll = time.Minute
	}
	if c.BodyIdle == 0 {
		c.BodyIdle = 2 * time.Minute
	}
	if c.IdleMax == 0 {
		c.IdleMax = 25 * time.Minute
	}
	if c.Chunk == 0 {
		c.Chunk = 500
	}
	if c.MinBackoff == 0 {
		c.MinBackoff = 2 * time.Second
	}
	if c.MaxBackoff == 0 {
		c.MaxBackoff = 5 * time.Minute
	}
	if c.DraftQuiet == 0 {
		c.DraftQuiet = 5 * time.Second
	}
	if c.SendRetry == 0 {
		c.SendRetry = time.Minute
	}
	return c
}

// TokenSource gives OAuth access tokens.
type TokenSource interface {
	AccessToken(ctx context.Context, accountID int64) (string, error)
	// Invalidate drops a token the server refused.
	Invalidate(accountID int64)
}

// Manager runs one actor per account.
type Manager struct {
	db      *store.DB
	secrets secrets.Store
	blobs   *blob.Store
	log     *slog.Logger
	cfg     Config
	publish func([]api.EventEnvelope)

	mu     sync.Mutex
	ctx    context.Context
	actors map[int64]*actor
	wg     sync.WaitGroup
	// interrupted holds outbox rows left in sending, by account, until the
	// account's next sender checks Sent for them.
	interrupted map[int64][]int64
	// eraseHook, when set, runs before each mailbox transaction of EraseOld:
	// tests change the account's settings there, between the pass's list read
	// and the transaction that acts on them (see erase_test.go).
	eraseHook func(ctx context.Context, accountID int64)
}

// New returns a Manager. publish delivers transient events (sync.progress);
// durable events go through the store as usual.
func New(db *store.DB, sec secrets.Store, blobs *blob.Store, log *slog.Logger, cfg Config, publish func([]api.EventEnvelope)) *Manager {
	return &Manager{
		db: db, secrets: sec, blobs: blobs, log: log, cfg: cfg.withDefaults(), publish: publish,
		actors: map[int64]*actor{}, interrupted: map[int64][]int64{},
	}
}

// Start runs an actor for every account until ctx ends.
func (m *Manager) Start(ctx context.Context) error {
	if err := m.collectInterrupted(ctx); err != nil {
		return err
	}
	m.mu.Lock()
	m.ctx = ctx
	m.mu.Unlock()
	return m.Reload(ctx)
}

// Wait blocks until every actor has stopped after the Start context ended.
func (m *Manager) Wait() { m.wg.Wait() }

// Reload starts actors for accounts without one and stops actors whose
// account is gone.
func (m *Manager) Reload(ctx context.Context) error {
	accounts, err := m.db.ListAccounts(ctx)
	if err != nil {
		return fmt.Errorf("reload accounts: %w", err)
	}
	var stopping []*actor
	m.mu.Lock()
	if m.ctx == nil {
		m.mu.Unlock()
		return errors.New("mailsync: Reload before Start")
	}
	live := map[int64]bool{}
	for _, a := range accounts {
		live[a.ID] = true
		if _, ok := m.actors[a.ID]; !ok {
			m.startLocked(a)
		}
	}
	for id, a := range m.actors {
		if !live[id] {
			stopping = append(stopping, a)
			delete(m.actors, id)
		}
	}
	m.mu.Unlock()
	for _, a := range stopping { // outside the lock: logout can take seconds
		a.stop()
	}
	return nil
}

// Restart stops an account's actor and starts a fresh one with the current
// settings and password.
func (m *Manager) Restart(ctx context.Context, accountID int64) error {
	acct, err := m.db.GetAccount(ctx, accountID)
	if err != nil {
		return err
	}
	m.mu.Lock()
	old := m.actors[accountID]
	delete(m.actors, accountID)
	m.mu.Unlock()
	if old != nil {
		old.stop() // before the new actor connects
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx == nil {
		return errors.New("mailsync: Restart before Start")
	}
	if _, ok := m.actors[accountID]; !ok {
		m.startLocked(acct)
	}
	return nil
}

func (m *Manager) startLocked(acct store.Account) {
	ctx, cancel := context.WithCancel(m.ctx)
	a := &actor{
		m: m, acct: acct, cancel: cancel, done: make(chan struct{}),
		wake: make(chan struct{}, 1), ops: make(chan struct{}, 1), bodies: make(chan bodyRequest), prefetch: make(chan struct{}, 1),
		outbox: make(chan struct{}, 1), drafts: make(chan struct{}, 1), sentRefresh: make(chan struct{}, 1),
		unsaved: map[int64]time.Time{}, status: api.SyncStatus{AccountID: acct.ID, Phase: api.SyncPhaseConnecting},
	}
	m.actors[acct.ID] = a
	m.wg.Go(func() {
		defer close(a.done)
		var senders sync.WaitGroup
		senders.Go(func() { a.sendLoop(ctx) })
		senders.Go(func() { a.bodyLoop(ctx) })
		a.run(ctx)
		senders.Wait()
	})
}

// Status returns the sync state of one account, or of all when accountID is 0.
func (m *Manager) Status(accountID int64) []api.SyncStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []api.SyncStatus{}
	for id, a := range m.actors {
		if accountID == 0 || id == accountID {
			out = append(out, a.getStatus())
		}
	}
	slices.SortFunc(out, func(a, b api.SyncStatus) int { return int(a.AccountID - b.AccountID) })
	return out
}

// SyncNow asks an account's actor for a full pass.
func (m *Manager) SyncNow(accountID int64) error {
	a := m.actor(accountID)
	if a == nil {
		return store.ErrNotFound
	}
	select {
	case a.wake <- struct{}{}:
	default:
	}
	return nil
}

// FetchBody makes sure a message's whole raw body is in the blob store,
// asking its account's actor to fetch it if needed, and returns the blob
// ID.
func (m *Manager) FetchBody(ctx context.Context, messageID int64) (string, error) {
	return m.fetchBody(ctx, messageID, true)
}

// FetchDisplay makes sure what a reader shows of a message is in the blob
// store, its whole body or else its display copy (ADR-0037), asking its
// account's actor to fetch the display copy if needed, and returns the
// blob ID.
func (m *Manager) FetchDisplay(ctx context.Context, messageID int64) (string, error) {
	return m.fetchBody(ctx, messageID, false)
}

func (m *Manager) fetchBody(ctx context.Context, messageID int64, whole bool) (string, error) {
	detail, err := m.db.GetMessage(ctx, messageID)
	if err != nil {
		return "", err
	}
	if id := m.stored(detail, whole); id != "" {
		return id, nil
	}
	a := m.actor(detail.AccountID)
	if a == nil {
		return "", fmt.Errorf("mailsync: account %d is not running", detail.AccountID)
	}
	reply := make(chan bodyResult, 1)
	select {
	case a.bodies <- bodyRequest{id: messageID, whole: whole, reply: reply}:
	case <-ctx.Done():
		return "", ctx.Err()
	case <-a.done:
		return "", ErrOffline
	}
	select {
	case r := <-reply:
		return r.blobID, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// stored is the blob that answers a request for a message's body now: its
// whole body, or unless whole is asked for, its display copy; "" when the
// blob store has neither.
func (m *Manager) stored(d store.MessageDetail, whole bool) string {
	ids := []string{d.BlobID}
	if !whole {
		ids = append(ids, d.DisplayBlobID)
	}
	for _, id := range ids {
		if id == "" {
			continue
		}
		if ok, _ := m.blobs.Has(id); ok {
			return id
		}
	}
	return ""
}

// windowNow is the time a pass's sync window is computed from.
func (m *Manager) windowNow() time.Time {
	if m.cfg.Now != nil {
		return m.cfg.Now()
	}
	return time.Now()
}

// ErrOffline means the account is not connected, so a body that is not
// stored locally cannot be fetched now.
var ErrOffline = errors.New("mailsync: account is offline")

func (m *Manager) actor(id int64) *actor {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.actors[id]
}

// record keeps an activity entry (ADR-0055).
func (a *actor) record(e activity.Entry) { a.m.cfg.Activity.Record(e) }

// progress publishes a transient sync.progress event.
func (m *Manager) progress(s api.SyncStatus) {
	if m.publish == nil {
		return
	}
	env, err := api.NewEnvelope(0, api.SyncProgress{Status: s})
	if err != nil {
		m.log.Warn("encode sync progress", "err", err)
		return
	}
	m.publish([]api.EventEnvelope{env})
}
