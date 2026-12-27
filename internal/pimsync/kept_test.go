package pimsync_test

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/calendar"
	"github.com/frostyard/frostmail/internal/davtest"
	"github.com/frostyard/frostmail/internal/pimsync"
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
			[]answer{five}},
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

// TestNoKeptCopyOfAContactThatStays: a refused restore of a deleted contact
// leaves the contact here and lists its address book again, so there is
// nothing to keep a copy of.
func TestNoKeptCopyOfAContactThatStays(t *testing.T) {
	b := davWrite(api.ServiceKindContacts, davtest.Options{}, contactSource, func(b *davBench) {
		id := b.deleteContact().RestoreID
		b.sync()
		if err := b.engine().People().Restore(b.t.Context(), &api.PeopleRestoreParams{RestoreID: id}); err != nil {
			b.t.Fatal(err)
		}
	})(t)
	source := b.only()
	b.wire.a = &answer{reply: status(403)}
	if err := b.m.Replay(t.Context(), b.acct); err != nil {
		t.Fatal(err)
	}
	if got := b.only(); string(got) != string(source) {
		t.Errorf("the contact is now\n%s", got)
	}
	if list := must[[]store.KeptCopy](t)(b.db.KeptCopies(t.Context())); len(list) != 0 {
		t.Errorf("copies = %+v", list)
	}
}

// TestKeptCopyOfASeries: a series whose changed occurrence is written first
// is kept under its own title and date.
func TestKeptCopyOfASeries(t *testing.T) {
	series := func(string, string) []byte {
		return ics("BEGIN:VEVENT", "UID:one", "DTSTAMP:20261001T000000Z", "RECURRENCE-ID:20261028T140000Z",
			"DTSTART:20261028T160000Z", "DTEND:20261028T170000Z", "SUMMARY:Changed once", "END:VEVENT",
			"BEGIN:VEVENT", "UID:one", "DTSTAMP:20261001T000000Z", "DTSTART:20261027T140000Z",
			"DTEND:20261027T150000Z", "RRULE:FREQ=DAILY;COUNT=5", "SUMMARY:Standup", "END:VEVENT")
	}
	b := davWrite(api.ServiceKindCalendar, davtest.Options{}, series, func(b *davBench) {
		for _, c := range b.collections() {
			if c.Name == "Second" {
				scope := api.EventScopeAll
				must[*api.EventWrite](b.t)(b.engine().Calendar().Update(b.t.Context(), &api.CalendarUpdateParams{ID: b.eventID(),
					RecurrenceID: ptr("2026-10-29T14:00:00.000Z"), Scope: &scope, Fields: api.EventFields{CalendarID: &c.ID}}))
			}
		}
	})(t)
	outcome(b, answer{reply: status(403)})
	list := must[[]store.KeptCopy](t)(b.db.KeptCopies(t.Context()))
	if len(list) != 1 || list[0].Title != "Standup" || list[0].Date != "2026-10-27T14:00:00.000Z" || list[0].Collection != "Second" {
		t.Fatalf("copies = %+v", list)
	}
	if src := string(list[0].Source); strings.Index(src, "Changed once") > strings.Index(src, "Standup") {
		t.Errorf("the changed occurrence is not first, so this tests nothing:\n%s", src)
	}
}

// TestKeptCopyKeepsLineBreaks: each kind of line break in a Google task's
// title and notes stays one in its file.
func TestKeptCopyKeepsLineBreaks(t *testing.T) {
	b := googleWrite(false, func(b *bench) {
		must[*api.Task](b.t)(b.engine().Tasks().Create(b.t.Context(), &api.TasksCreateParams{Title: "Mine\rtoo\r\nand\nmore",
			Notes: ptr("one\rtwo\r\nthree\nfour\r\rfive")}))
	})(t)
	outcome(b, answer{reply: status(403)})
	list := must[[]store.KeptCopy](t)(b.db.KeptCopies(t.Context()))
	if len(list) != 1 {
		t.Fatalf("%d copies, want 1", len(list))
	}
	todo := must[calendar.Todo](t)(calendar.ParseTodo(list[0].Source, calendar.Options{Local: time.UTC}))
	if want := "one\ntwo\nthree\nfour\n\nfive"; todo.Description != want {
		t.Errorf("notes = %q, want %q", todo.Description, want)
	}
	if want := "Mine\ntoo\nand\nmore"; todo.Summary != want || list[0].Title != want {
		t.Errorf("title = %q in the file, %q in the list; want %q", todo.Summary, list[0].Title, want)
	}
}

// TestKeptCopyGoesWithTheRemoval: the copy and the removal are one
// transaction, so a removal that fails leaves no copy, and the try that
// succeeds leaves one.
func TestKeptCopyGoesWithTheRemoval(t *testing.T) {
	refused := answer{reply: status(403)}
	for _, tt := range []struct {
		name string // the function that removes the item
		open func(*testing.T) *bench
		a    answer
	}{
		{"giveWay", davWrite(api.ServiceKindCalendar, davtest.Options{}, nil, func(b *davBench) { b.createEvent(api.EventFields{}) }), refused},
		{"failed", davWrite(api.ServiceKindContacts, davtest.Options{}, nil, func(b *davBench) { b.createContact() }), refused},
		{"keep", davWrite(api.ServiceKindCalendar, davtest.Options{NoETagOnPut: true}, nil, func(b *davBench) { b.createEvent(api.EventFields{}) }),
			answer{reads: true, reply: status(404)}},
		{"refusedTask", googleWrite(false, func(b *bench) {
			must[*api.Task](b.t)(b.engine().Tasks().Create(b.t.Context(), &api.TasksCreateParams{Title: "Mine"}))
		}), refused},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := tt.open(t)
			b.wire.a = &tt.a
			b.exec(`CREATE TRIGGER stuck BEFORE DELETE ON objects BEGIN SELECT RAISE(ABORT, 'stuck'); END`)
			if err := b.m.Replay(t.Context(), b.acct); err == nil || !strings.Contains(err.Error(), "stuck") {
				t.Fatalf("replay = %v, want the removal's failure", err)
			}
			b.only() // the item is still here
			if list := must[[]store.KeptCopy](t)(b.db.KeptCopies(t.Context())); len(list) != 0 {
				t.Errorf("copies after a removal that failed = %+v", list)
			}
			b.exec(`DROP TRIGGER stuck`)
			_ = b.m.Replay(t.Context(), b.acct)
			if list := must[[]store.KeptCopy](t)(b.db.KeptCopies(t.Context())); len(list) != 1 {
				t.Errorf("%d copies after the removal, want 1", len(list))
			}
		})
	}
}

// TestKeptCopyOfAnItemNotThereAfterwards: the server takes a new item
// without an ETag and answers 404 to the read after it. The item goes here,
// and a copy of it as it was here is kept; an edit's item leaves none.
func TestKeptCopyOfAnItemNotThereAfterwards(t *testing.T) {
	noETag := davtest.Options{NoETagOnPut: true}
	create := func(b *bench) { b.createEvent(api.EventFields{}) }
	dav := func(f func(*bench)) func(*davBench) { return func(b *davBench) { f(b.bench) } }
	for _, tt := range []struct {
		name   string
		open   func(*testing.T) *bench
		during func(*bench)
		kind   api.KeptKind // "" keeps none
		has    string
	}{
		{"CalDAV event", davWrite(api.ServiceKindCalendar, noETag, nil, dav(create)), nil, api.KeptKindEvent, "SUMMARY:Mine"},
		{"CalDAV event the server names", davWrite(api.ServiceKindCalendar, davtest.Options{RelocateCreates: true, NoETagOnPut: true}, nil, dav(create)),
			nil, api.KeptKindEvent, "SUMMARY:Mine"},
		{"CalDAV event, edited here meanwhile", davWrite(api.ServiceKindCalendar, noETag, nil, dav(create)), func(b *bench) { b.later() },
			api.KeptKindEvent, "LOCATION:Later"},
		{"CardDAV contact", davWrite(api.ServiceKindContacts, noETag, nil, dav((*bench).createContact)), nil, api.KeptKindContact, "FN:Mine"},
		{"Outlook event", graphWrite("", "", create), nil, api.KeptKindEvent, "SUMMARY:Mine"},
		{"edit of an event", davWrite(api.ServiceKindCalendar, noETag, eventSource, func(b *davBench) {
			b.updateEvent(api.EventFields{Summary: ptr("Mine")})
		}), nil, "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := tt.open(t)
			b.wire.a = &answer{reads: true, reply: status(404), during: tt.during}
			if err := b.m.Replay(t.Context(), b.acct); err != nil {
				t.Fatal(err)
			}
			for _, c := range b.collections() {
				if raws := must[map[string][]byte](t)(b.db.ObjectRaws(t.Context(), c.ID)); len(raws) != 0 {
					t.Fatalf("%d objects are still here", len(raws))
				}
			}
			list := must[[]store.KeptCopy](t)(b.db.KeptCopies(t.Context()))
			if tt.kind == "" {
				if len(list) != 0 {
					t.Errorf("copies = %+v", list)
				}
				return
			}
			if len(list) != 1 || list[0].Kind != tt.kind || list[0].Title != "Mine" || list[0].Reason == "" ||
				!strings.Contains(string(list[0].Source), tt.has) {
				t.Errorf("copies = %+v", list)
			}
		})
	}
}

// TestNoKeptCopyOfADeclinedInvitation: an invitation accepted from its mail
// and then declined before Outlook was reached is still a creation. Outlook
// takes the declined one off the calendar itself, so nothing is lost; an
// accepted one that is not there afterwards is.
func TestNoKeptCopyOfADeclinedInvitation(t *testing.T) {
	for _, tt := range []struct {
		name, partstat string
		more           []string
		want           int
	}{
		{"declined", "DECLINED", nil, 0},
		{"accepted", "ACCEPTED", nil, 1},
		{"one time of an accepted series declined", "ACCEPTED", []string{"BEGIN:VEVENT", "UID:inv-uid", "DTSTAMP:20261001T000000Z",
			"RECURRENCE-ID:20261104T150000Z", "DTSTART:20261104T150000Z", "DTEND:20261104T160000Z", "SUMMARY:FM planning",
			"ORGANIZER:mailto:bee@example.com", "ATTENDEE;PARTSTAT=DECLINED:mailto:cy@hotmail.com", "END:VEVENT"}, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := graphWrite(graphInvitation, "", func(b *bench) {
				ctx := b.t.Context()
				b.exec(`DELETE FROM objects`) // the invitation has not been listed here yet
				rule := "TRANSP:OPAQUE"
				if tt.more != nil {
					rule = "RRULE:FREQ=DAILY;COUNT=3"
				}
				cols := b.collections()
				col := cols[slices.IndexFunc(cols, func(c store.Collection) bool { return c.Name == "Calendar" })]
				obj := store.Object{CollectionID: col.ID, Href: "new.ics", Kind: store.ObjectVEvent, UID: "inv-uid",
					Raw: ics(slices.Concat([]string{"BEGIN:VEVENT", "UID:inv-uid", "DTSTAMP:20261001T000000Z", "DTSTART:20261103T150000Z",
						"DTEND:20261103T160000Z", rule, "SUMMARY:FM planning", "ORGANIZER:mailto:bee@example.com",
						"ATTENDEE;PARTSTAT=" + tt.partstat + ":mailto:cy@hotmail.com", "END:VEVENT"}, tt.more)...)}
				if err := b.db.Tx(ctx, func(tx *store.Tx) error {
					from, to := pimsync.Window(tx.Now())
					id, err := pimsync.StoreCalendarObject(ctx, tx, obj, calendar.Options{Local: time.UTC}, from, to)
					if err != nil {
						return err
					}
					_, err = tx.QueuePIMOp(ctx, store.PIMOp{AccountID: b.acct, CollectionID: col.ID, ObjectID: &id, Kind: "put", Href: obj.Href})
					return err
				}); err != nil {
					b.t.Fatal(err)
				}
			})(t)
			b.wire.a = &answer{reads: true, reply: status(404)}
			if err := b.m.Replay(t.Context(), b.acct); err != nil {
				t.Fatal(err)
			}
			if got := b.queue(); got != "–" {
				t.Fatalf("queue = %s; sent %v", got, b.wire.sent)
			}
			if list := must[[]store.KeptCopy](t)(b.db.KeptCopies(t.Context())); len(list) != tt.want {
				t.Errorf("%d copies, want %d: %+v", len(list), tt.want, list)
			}
		})
	}
}

// TestAFailedCopyDoesNotStopTheFinish: a copy that cannot be stored, or
// that leaves no room for the rest, is logged, and the change finishes as
// it does without copies. In "keep" the server took the item: it is not
// sent a second time.
func TestAFailedCopyDoesNotStopTheFinish(t *testing.T) {
	refused := answer{reply: status(403)}
	notThere := answer{reads: true, reply: status(404)}
	long := ptr(strings.Repeat("A long description. ", 5000)) // needs pages of its own
	event := func(b *bench) { b.createEvent(api.EventFields{Description: long}) }
	dav := func(f func(*bench)) func(*davBench) { return func(b *davBench) { f(b.bench) } }
	const noCopyKept = "no copy kept of an item that was not saved"
	for _, tt := range []struct {
		name string // the function that removes the item
		open func(*testing.T) *bench
		a    answer
	}{
		{"keep, Outlook", graphWrite("", "", event), notThere},
		{"keep, CalDAV", davWrite(api.ServiceKindCalendar, davtest.Options{NoETagOnPut: true}, nil, dav(event)), notThere},
		{"giveWay", davWrite(api.ServiceKindCalendar, davtest.Options{}, nil, dav(event)), refused},
		{"failed", davWrite(api.ServiceKindContacts, davtest.Options{}, nil, func(b *davBench) {
			must[*api.ContactWrite](b.t)(b.engine().People().Create(b.t.Context(),
				&api.PeopleCreateParams{Fields: api.ContactFields{GivenName: ptr("Mine"), Note: long}}))
		}), refused},
		{"refusedTask", googleWrite(false, func(b *bench) {
			must[*api.Task](b.t)(b.engine().Tasks().Create(b.t.Context(), &api.TasksCreateParams{Title: "Mine"}))
			// The queue's row holds the notes too: long ones there would need
			// the room without a copy as well.
			b.exec(`UPDATE objects SET raw = CAST(json_set(CAST(raw AS TEXT), '$.notes', printf('%.*c', 95000, 'x')) AS BLOB)`)
		}), refused},
	} {
		// finish replays the change, and again later, and describes what the
		// replays left. The copy's own event and log line are not in it.
		finish := func(t *testing.T, stop func(*bench)) (b *bench, left string) {
			b = tt.open(t)
			stop(b)
			b.events, b.log.list = nil, nil
			a := tt.a
			b.wire.a = &a
			for range 3 {
				if err := b.m.Replay(t.Context(), b.acct); err != nil {
					t.Fatal(err)
				}
				b.now = b.now.Add(2 * time.Hour)
			}
			if b.wire.writes != 1 {
				t.Errorf("the item was sent %d times: %v", b.wire.writes, b.wire.sent)
			}
			var events, log []string
			for _, ev := range b.events {
				if ev.Event != "kept.changed" {
					events = append(events, ev.Event)
				}
			}
			for _, m := range b.log.list {
				if m != noCopyKept {
					log = append(log, m)
				}
			}
			return b, strings.Join([]string{b.queue(), b.here(), strings.Join(events, " "), strings.Join(log, " ")}, "; ")
		}
		_, want := finish(t, func(*bench) {})
		for _, stop := range []struct {
			name string
			do   func(*bench)
		}{
			{"the database is full", func(b *bench) {
				// Room for the queue's row, as without copies, but not for the copy.
				if err := b.db.Tx(b.t.Context(), func(tx *store.Tx) error {
					var pages int
					if err := tx.QueryRowContext(b.t.Context(), `PRAGMA page_count`).Scan(&pages); err != nil {
						return err
					}
					_, err := tx.ExecContext(b.t.Context(), `PRAGMA max_page_count = `+strconv.Itoa(pages+4))
					return err
				}); err != nil {
					b.t.Fatal(err)
				}
			}},
			{"a later step fails", func(b *bench) {
				b.exec(`CREATE TRIGGER stuck BEFORE DELETE ON objects WHEN EXISTS (SELECT 1 FROM kept_copies)
					BEGIN SELECT RAISE(ABORT, 'no room'); END`)
			}},
		} {
			t.Run(tt.name+", "+stop.name, func(t *testing.T) {
				b, got := finish(t, stop.do)
				if got != want {
					t.Errorf("left %s\nwant %s", got, want)
				}
				if n := strings.Count(strings.Join(b.log.list, "\n"), noCopyKept); n != 1 {
					t.Errorf("logged %q", b.log.list)
				}
				if list := must[[]store.KeptCopy](t)(b.db.KeptCopies(t.Context())); len(list) != 0 {
					t.Errorf("copies = %d", len(list))
				}
			})
		}
	}
}

// TestAFailedCopyIsLoggedWhenTheFinishFailsToo: the replay returns the
// finish's own failure, and the copy's is in the log.
func TestAFailedCopyIsLoggedWhenTheFinishFailsToo(t *testing.T) {
	b := graphWrite("", "", func(b *bench) { b.createEvent(api.EventFields{}) })(t)
	b.wire.a = &answer{reads: true, reply: status(404)}
	b.exec(`CREATE TRIGGER no_copy BEFORE INSERT ON kept_copies BEGIN SELECT RAISE(ABORT, 'no room'); END`)
	b.exec(`CREATE TRIGGER stuck BEFORE DELETE ON objects BEGIN SELECT RAISE(ABORT, 'stuck'); END`)
	if err := b.m.Replay(t.Context(), b.acct); err == nil || !strings.Contains(err.Error(), "stuck") {
		t.Errorf("replay = %v, want the finish's failure", err)
	}
	if len(b.log.errs) != 1 || !strings.Contains(b.log.errs[0], "no room") {
		t.Errorf("logged %q %q, want the copy's failure once", b.log.list, b.log.errs)
	}
}
