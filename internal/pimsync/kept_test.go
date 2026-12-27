package pimsync_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/calendar"
	"github.com/frostyard/frostmail/internal/davtest"
	"github.com/frostyard/frostmail/internal/store"
)

// lostOnce loses the reply to the first write; the server answers the rest.
func lostOnce() func(*wire, *http.Request) (*http.Response, error) {
	first := true
	return func(w *wire, r *http.Request) (*http.Response, error) {
		if first {
			first = false
			return lost(w, r)
		}
		return w.base.RoundTrip(r)
	}
}

// reopened is the bench's database after a restart of maild.
func (b *bench) reopened() *store.DB {
	b.t.Helper()
	var path string
	if err := b.db.Tx(b.t.Context(), func(tx *store.Tx) error {
		return tx.QueryRowContext(b.t.Context(), `SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&path)
	}); err != nil {
		b.t.Fatal(err)
	}
	if err := b.db.Close(); err != nil {
		b.t.Fatal(err)
	}
	db := must[*store.DB](b.t)(store.Open(b.t.Context(), path))
	b.t.Cleanup(func() { _ = db.Close() })
	return db
}

func (b *bench) only() []byte {
	b.t.Helper()
	var out [][]byte
	for _, c := range b.collections() {
		for _, raw := range must[map[string][]byte](b.t)(b.db.ObjectRaws(b.t.Context(), c.ID)) {
			out = append(out, raw)
		}
	}
	if len(out) != 1 {
		b.t.Fatalf("%d objects here, want 1", len(out))
	}
	return out[0]
}

// TestKeptCopies: a new item whose creation fails for good leaves one whole
// copy, which survives a restart and which no later pass sends or changes.
// TestWriteOutcomes holds that the queue and the requests are the ones they
// were without copies.
func TestKeptCopies(t *testing.T) {
	event := func(b *bench) { b.createEvent(api.EventFields{Location: ptr("Room 9"), Description: ptr("one\ntwo")}) }
	task := func(b *bench) {
		must[*api.Task](b.t)(b.engine().Tasks().Create(b.t.Context(), &api.TasksCreateParams{Title: "Mine, too",
			Notes: ptr("one\ntwo; three"), Due: ptr("2026-10-30")}))
	}
	dav := func(f func(*bench)) func(*davBench) { return func(b *davBench) { f(b.bench) } }
	undoDelete := func(b *davBench) {
		id := b.deleteContact().RestoreID
		b.sync()
		if err := b.engine().People().Restore(b.t.Context(), &api.PeopleRestoreParams{RestoreID: id}); err != nil {
			b.t.Fatal(err)
		}
	}
	const at = "2026-10-27T14:00:00.000Z"
	five := answer{name: "five 503s", reply: status(503), times: 5}
	refused := answer{name: "403", reply: status(403)}
	alwaysLost := answer{name: "five lost replies", reply: lost, times: 5}
	// The server has the item and refuses to create it again.
	thenRefused := func() answer { return answer{name: "lost reply, then 412", reply: lostOnce(), times: 2} }
	for _, tt := range []struct {
		name    string
		open    func(*testing.T) *bench
		want    store.KeptCopy
		google  bool
		answers []answer
	}{
		{"CalDAV event", davWrite(api.ServiceKindCalendar, davtest.Options{}, nil, dav(event)),
			store.KeptCopy{Kind: api.KeptKindEvent, Collection: "First", Title: "Mine", Date: at}, false,
			[]answer{five, refused, thenRefused()}},
		{"CardDAV contact", davWrite(api.ServiceKindContacts, davtest.Options{}, nil, dav((*bench).createContact)),
			store.KeptCopy{Kind: api.KeptKindContact, Collection: "First", Title: "Mine"}, false,
			[]answer{five, refused, thenRefused()}},
		{"CardDAV contact, the undo of a delete", davWrite(api.ServiceKindContacts, davtest.Options{}, contactSource, undoDelete),
			store.KeptCopy{Kind: api.KeptKindContact, Collection: "First", Title: "Ann Smith"}, false,
			[]answer{five, refused}},
		{"CalDAV task", davWrite(api.ServiceKindTasks, davtest.Options{}, nil, dav(task)),
			store.KeptCopy{Kind: api.KeptKindTask, Collection: "First", Title: "Mine, too", Date: "2026-10-30"}, false,
			[]answer{five, refused, thenRefused()}},
		{"Google task", googleWrite(false, task),
			store.KeptCopy{Kind: api.KeptKindTask, Collection: "Tasks", Title: "Mine, too", Date: "2026-10-30"}, true,
			[]answer{five, refused, alwaysLost}},
		{"Outlook event", graphWrite("", "", event),
			store.KeptCopy{Kind: api.KeptKindEvent, Collection: "Calendar", Title: "Mine", Date: at}, false,
			[]answer{five, refused, alwaysLost}},
		{"Outlook contact", graphWrite("", "", (*bench).createContact),
			store.KeptCopy{Kind: api.KeptKindContact, Collection: "Contacts", Title: "Mine"}, false,
			[]answer{five, refused, alwaysLost}},
	} {
		for _, a := range tt.answers {
			t.Run(tt.name+"/"+a.name, func(t *testing.T) {
				t.Parallel()
				b := tt.open(t)
				source := b.only()
				outcome(b, a)
				list := must[[]store.KeptCopy](t)(b.db.KeptCopies(t.Context()))
				if len(list) != 1 {
					t.Fatalf("%d copies, want 1", len(list))
				}
				c := list[0]
				if c.AccountID != b.acct || c.Reason == "" || c.KeptAt.IsZero() || c.Kind != tt.want.Kind ||
					c.Collection != tt.want.Collection || c.Title != tt.want.Title || c.Date != tt.want.Date {
					t.Errorf("copy = %+v\nwant %+v", c, tt.want)
				}
				if tt.google {
					todo := must[calendar.Todo](t)(calendar.ParseTodo(c.Source, calendar.Options{Local: time.UTC}))
					if todo.Summary != "Mine, too" || todo.Description != "one\ntwo; three" || todo.Due != "2026-10-30" || todo.Completed {
						t.Errorf("the task's copy = %+v", todo)
					}
				} else if string(c.Source) != string(source) {
					t.Errorf("source =\n%s\nwant\n%s", c.Source, source)
				}

				// Nothing sends it, days later or after a restart.
				b.now = b.now.Add(72 * time.Hour)
				b.wire.a, b.wire.sent = &answer{}, nil
				_ = b.m.Pass(t.Context(), b.acct)
				if i := slices.IndexFunc(b.wire.sent, func(s string) bool {
					return strings.HasPrefix(s, "PUT") || strings.HasPrefix(s, "POST") || strings.HasPrefix(s, "PATCH") || strings.HasPrefix(s, "DELETE")
				}); i >= 0 {
					t.Errorf("a later pass sent %v", b.wire.sent)
				}
				again := must[[]store.KeptCopy](t)(b.reopened().KeptCopies(t.Context()))
				if len(again) != 1 || again[0].ID != c.ID || string(again[0].Source) != string(c.Source) || again[0].Title != c.Title {
					t.Errorf("after a restart: %+v", again)
				}
			})
		}
	}
}

// TestKeptCopyHasLaterEdits: the copy is of the item as it is here when it
// is removed, with what was changed while it waited.
func TestKeptCopyHasLaterEdits(t *testing.T) {
	createTask := func(b *bench) {
		must[*api.Task](b.t)(b.engine().Tasks().Create(b.t.Context(), &api.TasksCreateParams{Title: "Mine"}))
	}
	for name, open := range map[string]func(*testing.T) *bench{
		"event": davWrite(api.ServiceKindCalendar, davtest.Options{}, nil, func(b *davBench) { b.createEvent(api.EventFields{}) }),
		// The edit of a Google task waits in a change of its own.
		"Google task": googleWrite(false, createTask),
	} {
		t.Run(name, func(t *testing.T) {
			b := open(t)
			outcome(b, answer{reply: status(403), during: func(b *bench) { b.later() }})
			list := must[[]store.KeptCopy](t)(b.db.KeptCopies(t.Context()))
			if len(list) != 1 || !strings.Contains(string(list[0].Source), "Later") {
				t.Errorf("copies = %+v", list)
			}
		})
	}
}

// TestNoKeptCopy: a creation that still waits, a change to an item the
// server has, and an item the user deleted leave no copy.
func TestNoKeptCopy(t *testing.T) {
	create := davWrite(api.ServiceKindCalendar, davtest.Options{}, nil, func(b *davBench) { b.createEvent(api.EventFields{}) })
	edit := davWrite(api.ServiceKindCalendar, davtest.Options{}, eventSource, func(b *davBench) {
		b.updateEvent(api.EventFields{Summary: ptr("Mine")})
	})
	remove := davWrite(api.ServiceKindCalendar, davtest.Options{}, eventSource, func(b *davBench) { b.deleteEvent() })
	for _, tt := range []struct {
		name string
		open func(*testing.T) *bench
		a    answer
	}{
		{"taken", create, answer{}},
		{"four 503s", create, answer{reply: status(503), times: 4}},
		{"deleted here meanwhile", create, answer{reply: status(503), times: 5, during: func(b *bench) { b.dropped() }}},
		{"an edit refused", edit, answer{reply: status(403)}},
		{"an edit after five 503s", edit, answer{reply: status(503), times: 5}},
		{"a delete refused", remove, answer{reply: status(403)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := tt.open(t)
			outcome(b, tt.a)
			if list := must[[]store.KeptCopy](t)(b.db.KeptCopies(t.Context())); len(list) != 0 {
				t.Errorf("copies = %+v", list)
			}
		})
	}
}
