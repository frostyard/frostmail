package view

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/store"
)

// Debounce is how long the manager waits after a change before recomputing
// views, so a burst of commits (an initial sync) costs one recompute.
const Debounce = 50 * time.Millisecond

// ErrNotFound means the view does not exist or belongs to another connection.
var ErrNotFound = errors.New("view: not found")

// Manager keeps the open views. Each is an ordered ID snapshot owned by one
// connection; after relevant commits the manager recomputes it and sends the
// owner a view.delta.
type Manager struct {
	db  *store.DB
	log *slog.Logger

	mu            sync.Mutex
	nextID        int64
	commitVersion uint64
	views         map[int64]*view
	dirty         map[int64]bool // account IDs changed since the last recompute; 0 = all
	changed       map[int64]bool // changed representative IDs
	kick          chan struct{}
}

type view struct {
	id     int64
	conn   api.Conn
	filter store.ViewFilter

	mu      sync.Mutex // orders range snapshots with their delta notifications
	ids     []int64
	seq     int64           // durable log cursor of the current snapshot
	watched map[int64]int64 // live range IDs and their last published unread counts
}

// NewManager returns a Manager; Run must be running for views to update.
func NewManager(db *store.DB, log *slog.Logger) *Manager {
	return &Manager{db: db, log: log, views: map[int64]*view{}, dirty: map[int64]bool{}, changed: map[int64]bool{}, kick: make(chan struct{}, 1)}
}

// Run recomputes dirty views until ctx ends.
func (m *Manager) Run(ctx context.Context) {
	for {
		midnight := time.NewTimer(untilMidnight(time.Now()))
		select {
		case <-ctx.Done():
			midnight.Stop()
			return
		case <-m.kick:
		case <-midnight.C:
			// Conditions' relative dates ("today") move with the day.
			m.mu.Lock()
			m.dirty[0] = true
			m.mu.Unlock()
		}
		midnight.Stop()
		select {
		case <-ctx.Done():
			return
		case <-time.After(Debounce):
		}
		m.recompute(ctx)
	}
}

// Open snapshots f for conn and closes the view when conn ends.
func (m *Manager) Open(ctx context.Context, conn api.Conn, f store.ViewFilter) (int64, int, error) {
	if conn == nil {
		return 0, 0, errors.New("view: views need a connection")
	}
	m.mu.Lock()
	version := m.commitVersion
	m.mu.Unlock()
	ids, seq, _, err := m.db.ViewSnapshot(ctx, f, nil, 0)
	if err != nil {
		return 0, 0, err
	}
	m.mu.Lock()
	m.nextID++
	v := &view{id: m.nextID, conn: conn, filter: f, ids: ids, seq: seq, watched: map[int64]int64{}}
	m.views[v.id] = v
	// A commit can land between reading the snapshot and registering it.
	raced := version != m.commitVersion
	if raced {
		m.dirty[f.AccountID] = true
	}
	m.mu.Unlock()
	if raced {
		m.schedule()
	}
	go func() {
		<-conn.Done()
		m.mu.Lock()
		delete(m.views, v.id)
		m.mu.Unlock()
	}()
	return v.id, len(ids), nil
}

// Summaries reads a range of a view conn owns. A live range keeps its indices
// even when a concurrent expunge leaves a hole, and enrolls the returned IDs
// for row updates. It cannot take post-delta indices until the delta was sent.
func (m *Manager) Summaries(ctx context.Context, conn api.Conn, id int64, start, end int, live bool) ([]api.MessageSummary, error) {
	m.mu.Lock()
	v := m.views[id]
	m.mu.Unlock()
	if v == nil || v.conn != conn {
		return nil, ErrNotFound
	}
	if start < 0 || end < start {
		return nil, errors.New("view: invalid range")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	end = min(end, len(v.ids))
	if start >= end {
		return []api.MessageSummary{}, nil
	}
	ids := v.ids[start:end]
	sums, err := m.db.Summaries(ctx, ids)
	if err != nil {
		return nil, err
	}
	countIDs := ids
	if live && v.filter.Threads && len(v.watched) > 0 {
		countIDs = make([]int64, 0, len(ids))
		for _, id := range ids {
			if _, watched := v.watched[id]; !watched {
				countIDs = append(countIDs, id)
			}
		}
	}
	counts, err := m.unread(ctx, v.filter, countIDs)
	if err != nil {
		return nil, err
	}
	out := make([]api.MessageSummary, 0, len(sums))
	i := 0
	for _, s := range sums {
		row := s.API()
		if v.filter.Threads {
			count := counts[s.ID]
			row.ThreadUnread = &count
		}
		if live {
			for ids[i] != s.ID {
				i++ // Summaries omits missing IDs without reordering.
			}
			at := int64(start + i)
			row.ViewIndex = &at
			// Another range might have been discarded by the client. Do not
			// swallow a pending count update by changing the published baseline.
			if count, watched := v.watched[s.ID]; watched && v.filter.Threads {
				row.ThreadUnread = &count
			} else if !watched {
				v.watched[s.ID] = counts[s.ID]
			}
		}
		out = append(out, row)
	}
	return out, nil
}

func (m *Manager) unread(ctx context.Context, f store.ViewFilter, ids []int64) (map[int64]int64, error) {
	if !f.Threads || len(ids) == 0 {
		return nil, nil
	}
	return m.db.ThreadUnread(ctx, f, ids)
}

// Filter returns the stored filter of a view conn owns.
func (m *Manager) Filter(conn api.Conn, id int64) (store.ViewFilter, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.views[id]
	if !ok || v.conn != conn {
		return store.ViewFilter{}, ErrNotFound
	}
	return v.filter, nil
}

// Close closes a view conn owns.
func (m *Manager) Close(conn api.Conn, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.views[id]
	if !ok || v.conn != conn {
		return ErrNotFound
	}
	delete(m.views, id)
	return nil
}

// OnCommit marks views affected by committed events dirty; it is chained
// into the store's OnCommit hook and never blocks.
func (m *Manager) OnCommit(evs []api.EventEnvelope) {
	changed := false
	m.mu.Lock()
	for _, env := range evs {
		ev, err := api.DecodeEvent(env.Event, env.Data)
		if err != nil {
			continue
		}
		switch e := ev.(type) {
		case api.MessageChanged:
			m.dirty[e.AccountID], changed = true, true
			for _, id := range e.IDs {
				m.changed[id] = true
			}
		case api.MessageRemoved:
			m.dirty[e.AccountID], changed = true, true
		case api.AccountChanged:
			if e.Deleted {
				m.dirty[0], changed = true, true
			}
		case api.VipChanged, api.PeopleChanged, api.SettingsChanged, api.SmartChanged:
			// Conditions on VIPs and People (ADR-0023) may list other messages.
			m.dirty[0], changed = true, true
		}
	}
	if changed {
		m.commitVersion++
	}
	m.mu.Unlock()
	if changed {
		m.schedule()
	}
}

func (m *Manager) schedule() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}

func (m *Manager) recompute(ctx context.Context) {
	m.mu.Lock()
	dirty, changed := m.dirty, m.changed
	m.dirty, m.changed = map[int64]bool{}, map[int64]bool{}
	var todo []*view
	for _, v := range m.views {
		if dirty[0] || dirty[v.filter.AccountID] || v.filter.AccountID == 0 && len(dirty) > 0 {
			todo = append(todo, v)
		}
	}
	m.mu.Unlock()
	for _, v := range todo {
		if err := m.update(ctx, v, changed); err != nil {
			m.log.Warn("recompute view", "view", v.id, "err", err)
			// A transient read failure must not lose a batched flag update.
			m.mu.Lock()
			m.dirty[v.filter.AccountID] = true
			maps.Copy(m.changed, changed)
			m.mu.Unlock()
			m.schedule()
		}
	}
}

func (m *Manager) update(ctx context.Context, v *view, changed map[int64]bool) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	f := v.filter
	if f.Unread != nil {
		// Rows read while the view is open stay (api.ViewQuery).
		f.Keep = v.ids
	}
	ids, seq, arrivals, err := m.db.ViewSnapshot(ctx, f, v.ids, v.seq)
	if err != nil {
		return err
	}
	m.mu.Lock()
	open := m.views[v.id] == v
	m.mu.Unlock()
	if !open {
		return nil
	}
	delta := api.ViewDelta{ID: v.id, Count: int64(len(ids)), Ops: Diff(v.ids, ids), Arrivals: arrivals}
	if len(delta.Ops) > 0 && delta.Ops[0].Op == api.ViewOpKindRemove {
		// A deletion can commit after this pass drains the event batch but
		// before ViewIDs reads it. Classify departures from storage, not the
		// event batch, before publishing the structural delta.
		present := make(map[int64]bool, len(ids))
		for _, id := range ids {
			present[id] = true
		}
		var departed []int64
		for _, id := range v.ids {
			if !present[id] {
				departed = append(departed, id)
			}
		}
		delta.Expunged, err = m.db.MissingMessageIDs(ctx, departed)
		if err != nil {
			return err
		}
	}
	watched := make([]int64, 0, len(v.watched))
	for _, id := range ids {
		if _, ok := v.watched[id]; ok {
			watched = append(watched, id)
		}
	}
	counts, err := m.unread(ctx, f, watched)
	if err != nil {
		return err
	}
	updates := make([]int64, 0)
	for _, id := range watched {
		if changed[id] || counts[id] != v.watched[id] {
			updates = append(updates, id)
		}
	}
	// Chunk changed summaries, not the cached ranges. A burst of changes
	// must not make one oversized notification.
	var batches [][]api.MessageSummary
	for chunk := range slices.Chunk(updates, 100) {
		sums, err := m.db.Summaries(ctx, chunk)
		if err != nil {
			return err
		}
		rows := make([]api.MessageSummary, 0, len(sums))
		for _, s := range sums {
			row := s.API()
			if f.Threads {
				count := counts[s.ID]
				row.ThreadUnread = &count
			}
			rows = append(rows, row)
		}
		batches = append(batches, rows)
	}
	v.ids, v.seq = ids, seq
	clear(v.watched)
	for _, id := range watched {
		v.watched[id] = counts[id]
	}
	for _, rows := range batches {
		delta.Rows = rows
		m.notify(v, delta)
		delta.Ops, delta.Expunged, delta.Arrivals = nil, nil, nil
	}
	if len(delta.Ops) > 0 || len(delta.Expunged) > 0 {
		m.notify(v, delta)
	}
	return nil
}

func (m *Manager) notify(v *view, delta api.ViewDelta) {
	if err := v.conn.Notify(delta); err != nil {
		m.log.Debug("view delta not sent", "view", v.id, "err", err)
	}
}

// untilMidnight is the time from t to the next local midnight.
func untilMidnight(t time.Time) time.Duration {
	next := time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
	return next.Sub(t)
}
