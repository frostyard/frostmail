package pimsync_test

import (
	"context"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/calendar"
	"github.com/frostyard/frostmail/internal/davtest"
	"github.com/frostyard/frostmail/internal/pimsync"
	"github.com/frostyard/frostmail/internal/secrets"
	"github.com/frostyard/frostmail/internal/store"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (b *bench) notices() []store.KeptCopy {
	b.t.Helper()
	return must[[]store.KeptCopy](b.t)(b.db.KeptCopies(b.t.Context()))
}

// notice is the only notice there is.
func (b *bench) notice() store.KeptCopy {
	b.t.Helper()
	list := b.notices()
	if len(list) != 1 {
		b.t.Fatalf("%d notices, want 1: %+v", len(list), list)
	}
	return list[0]
}

func (b *bench) tellLate() {
	b.t.Helper()
	if err := b.m.TellLate(b.t.Context()); err != nil {
		b.t.Fatal(err)
	}
}

// changes are one queued change of each kind an item can have.
func changes() map[string]struct {
	open func(*testing.T) *bench
	want store.KeptCopy
} {
	type change = struct {
		open func(*testing.T) *bench
		want store.KeptCopy
	}
	want := func(kind api.KeptKind, change api.KeptChange, title string) store.KeptCopy {
		return store.KeptCopy{Kind: kind, Change: change, Title: title}
	}
	const event, contact, task = api.KeptKindEvent, api.KeptKindContact, api.KeptKindTask
	const create, edit, remove = api.KeptChangeCreate, api.KeptChangeEdit, api.KeptChangeDelete
	dav := func(service api.ServiceKind, source func(string, string) []byte, f func(*bench)) func(*testing.T) *bench {
		return davWrite(service, davtest.Options{}, source, func(b *davBench) { f(b.bench) })
	}
	editEvent := func(b *bench) { b.updateEvent(api.EventFields{Summary: ptr("Mine")}) }
	editContact := func(b *bench) { b.updateContact(api.ContactFields{Note: ptr("Mine")}) }
	editTask := func(b *bench) { b.updateTask(api.TasksUpdateParams{Title: ptr("Mine")}) }
	single := strings.Replace(graphSingle, `"subject"`, `"location": {"displayName": "Office"}, "subject"`, 1)
	return map[string]change{
		"CalDAV event, create":  {dav(api.ServiceKindCalendar, nil, func(b *bench) { b.createEvent(api.EventFields{}) }), want(event, create, "Mine")},
		"CalDAV event, edit":    {dav(api.ServiceKindCalendar, eventSource, editEvent), want(event, edit, "Mine")},
		"CalDAV event, delete":  {dav(api.ServiceKindCalendar, eventSource, func(b *bench) { b.deleteEvent() }), want(event, remove, "Planning")},
		"CardDAV contact, edit": {dav(api.ServiceKindContacts, contactSource, editContact), want(contact, edit, "Ann Smith")},
		"CardDAV contact, delete": {dav(api.ServiceKindContacts, contactSource, func(b *bench) { b.deleteContact() }),
			want(contact, remove, "Ann Smith")},
		"CalDAV task, edit":     {dav(api.ServiceKindTasks, taskSource, editTask), want(task, edit, "Mine")},
		"CalDAV task, delete":   {dav(api.ServiceKindTasks, taskSource, (*bench).deleteTask), want(task, remove, "Planning")},
		"Google task, edit":     {googleWrite(true, editTask), want(task, edit, "Mine")},
		"Google task, delete":   {googleWrite(true, (*bench).deleteTask), want(task, remove, "Planning")},
		"Outlook event, edit":   {graphWrite(single, "", editEvent), want(event, edit, "Mine")},
		"Outlook event, delete": {graphWrite(single, "", func(b *bench) { b.deleteEvent() }), want(event, remove, "Review")},
	}
}

// TestDeadlineToNotice: maild itself tells of a change that has waited 15
// minutes. Nothing happens to the account meanwhile: no pass, no poll and
// no change; with its service off it does not even have a loop. Looking
// for late changes sends nothing.
func TestDeadlineToNotice(t *testing.T) {
	for _, on := range []bool{true, false} {
		t.Run(map[bool]string{true: "the server refuses the sign-in", false: "the service is off"}[on], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				db := must[*store.DB](t)(store.Open(ctx, filepath.Join(t.TempDir(), "mail.db")))
				defer func() { _ = db.Close() }()
				server := store.ServerConfig{Host: "h", Port: 993, TLS: api.TLSModeTLS, Username: "u"}
				var acct store.Account
				if err := db.Tx(ctx, func(tx *store.Tx) (err error) {
					if acct, err = tx.InsertAccount(ctx, store.Account{Kind: api.AccountKindIMAP, Email: "a@x.test", Auth: api.AuthKindPassword,
						IMAP: server, SMTP: server}); err != nil {
						return err
					}
					if err := tx.SetService(ctx, acct.ID, api.ServiceKindCalendar, on, "https://dav.test/"); err != nil {
						return err
					}
					cols, err := tx.ReplaceCollections(ctx, acct.ID, api.CollectionKindCalendar, []store.RemoteCollection{{Href: "/home/", Name: "Home"}})
					if err != nil {
						return err
					}
					id, err := tx.PutObject(ctx, store.Object{CollectionID: cols[0].ID, Href: "/home/one.ics", Kind: store.ObjectVEvent, UID: "one",
						Raw: eventSource("Lunch", "Office")})
					if err != nil {
						return err
					}
					_, err = tx.QueuePIMOp(ctx, store.PIMOp{AccountID: acct.ID, CollectionID: cols[0].ID, ObjectID: &id, Kind: "put", Href: "/home/one.ics"})
					return err
				}); err != nil {
					t.Fatal(err)
				}
				sec := secrets.NewFile(filepath.Join(t.TempDir(), "secrets.json"))
				if err := sec.Set(ctx, secrets.AccountPassword(acct.ID), "old"); err != nil {
					t.Fatal(err)
				}
				var mu sync.Mutex
				var sent, events []string
				db.OnCommit = func(evs []api.EventEnvelope) {
					mu.Lock()
					defer mu.Unlock()
					for _, ev := range evs {
						events = append(events, ev.Event)
					}
				}
				seen := func() (int, string) {
					mu.Lock()
					defer mu.Unlock()
					return len(sent), strings.Join(events, " ")
				}
				run, stop := context.WithCancel(ctx)
				m := pimsync.New(db, sec, slog.New(slog.DiscardHandler), pimsync.Config{Interval: 24 * time.Hour,
					HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
						mu.Lock()
						defer mu.Unlock()
						sent = append(sent, r.Method)
						return status(http.StatusUnauthorized)(nil, r)
					})}})
				if err := m.Start(run); err != nil {
					t.Fatal(err)
				}
				defer func() { stop(); m.Wait() }()

				time.Sleep(14*time.Minute + 30*time.Second)
				synctest.Wait()
				requests, before := seen()
				if (requests > 0) != on {
					t.Fatalf("%d requests with the service on = %v", requests, on)
				}
				if list := must[[]store.KeptCopy](t)(db.KeptCopies(ctx)); len(list) != 0 {
					t.Fatalf("notices before the deadline = %+v", list)
				}
				time.Sleep(2 * time.Minute)
				synctest.Wait()
				list := must[[]store.KeptCopy](t)(db.KeptCopies(ctx))
				if len(list) != 1 || list[0].OpID == 0 || list[0].Title != "Lunch" || list[0].AccountID != acct.ID {
					t.Fatalf("notices after the deadline = %+v", list)
				}
				time.Sleep(time.Hour)
				synctest.Wait()
				after, told := seen()
				if after != requests {
					t.Errorf("%d requests, %d before the deadline", after, requests)
				}
				if got := strings.TrimSpace(strings.TrimPrefix(told, before)); got != "kept.changed" {
					t.Errorf("events since = %q, want one kept.changed", got)
				}
			})
		})
	}
}

// TestLateNotice: the notice of a waiting change names its item, sends
// nothing, leaves the queue as it was and goes when the change is saved.
func TestLateNotice(t *testing.T) {
	for name, tt := range changes() {
		t.Run(name, func(t *testing.T) {
			b := tt.open(t)
			queue := b.queue()
			b.wire.a = &answer{}
			b.tellLate()
			if list := b.notices(); len(list) != 0 {
				t.Fatalf("notices of a new change = %+v", list)
			}
			b.now = b.now.Add(15 * time.Minute)
			b.tellLate()
			b.tellLate()
			c := b.notice()
			if c.OpID == 0 || len(c.Source) != 0 || c.Kind != tt.want.Kind || c.Change != tt.want.Change || c.Title != tt.want.Title {
				t.Errorf("notice = %+v, want %+v", c, tt.want)
			}
			if len(b.wire.sent) != 0 || b.queue() != queue {
				t.Errorf("sent %v; queue %s, was %s", b.wire.sent, b.queue(), queue)
			}
			b.events = nil
			if err := b.m.Replay(t.Context(), b.acct); err != nil {
				t.Fatal(err)
			}
			if list := b.notices(); len(list) != 0 {
				t.Errorf("notices after the change was saved = %+v", list)
			}
			if !strings.Contains(b.told(nil), "kept.changed") {
				t.Errorf("told %s, want kept.changed", b.told(nil))
			}
		})
	}
}

// TestFailedChange: a change that fails for good leaves one notice, in
// place of the one that it waits, which stays after a restart. An edit's
// has the item with the edit in it, a delete's nothing.
func TestFailedChange(t *testing.T) {
	for name, tt := range changes() {
		for _, a := range []answer{{name: "403", reply: status(403)}, {name: "five 503s", reply: status(503), times: 5}} {
			t.Run(name+"/"+a.name, func(t *testing.T) {
				b := tt.open(t)
				b.now = b.now.Add(15 * time.Minute)
				b.tellLate()
				// Dismissed while it waited, the failure is still told.
				if err := b.engine().Kept().Dismiss(t.Context(), &api.KeptDismissParams{ID: b.notice().ID}); err != nil {
					t.Fatal(err)
				}
				b.tellLate()
				if list := b.notices(); len(list) != 0 {
					t.Fatalf("told again after a dismissal: %+v", list)
				}
				outcome(b, a)
				b.tellLate()
				c := b.notice()
				if c.OpID != 0 || c.Reason == "" || c.Kind != tt.want.Kind || c.Change != tt.want.Change || c.Title != tt.want.Title {
					t.Errorf("notice = %+v, want %+v", c, tt.want)
				}
				if has := strings.Contains(string(c.Source), "Mine"); has != (c.Change != api.KeptChangeDelete) {
					t.Errorf("source = %q", c.Source)
				}
				if again := must[[]store.KeptCopy](t)(b.reopened().KeptCopies(t.Context())); len(again) != 1 || again[0].ID != c.ID {
					t.Errorf("after a restart: %+v", again)
				}
			})
		}
	}
}

// TestOneNoticeForAMove: a move is a create and a delete that waits for it.
func TestOneNoticeForAMove(t *testing.T) {
	b := davWrite(api.ServiceKindCalendar, davtest.Options{}, eventSource, func(b *davBench) {
		for _, c := range b.collections() {
			if c.Name == "Second" {
				b.updateEvent(api.EventFields{CalendarID: &c.ID})
			}
		}
	})(t)
	b.now = b.now.Add(15 * time.Minute)
	b.tellLate()
	if c := b.notice(); c.OpID == 0 || c.Change != api.KeptChangeCreate || c.Collection != "Second" {
		t.Errorf("late notice = %+v", c)
	}
	outcome(b, answer{reply: status(503), times: 5})
	if c := b.notice(); c.OpID != 0 || c.Change != api.KeptChangeCreate {
		t.Errorf("failed notice = %+v", c)
	}
}

// TestOneNoticeForAnItem: a Google task's changes wait one by one; the
// oldest is told. Deleting the item here takes the notice with it.
func TestOneNoticeForAnItem(t *testing.T) {
	b := googleWrite(false, func(b *bench) {
		must[*api.Task](b.t)(b.engine().Tasks().Create(b.t.Context(), &api.TasksCreateParams{Title: "Mine"}))
		b.later()
	})(t)
	b.now = b.now.Add(15 * time.Minute)
	b.tellLate()
	if c := b.notice(); c.Change != api.KeptChangeCreate {
		t.Errorf("notice = %+v", c)
	}
	b.events = nil
	b.dropped()
	if list := b.notices(); len(list) != 0 || !strings.Contains(b.told(nil), "kept.changed") {
		t.Errorf("after a delete: %+v; told %s", list, b.told(nil))
	}
}

// TestCopyOfAGoogleEditAfterASavedOne: Google's answer to the first edit
// replaces the task here; the copy of the next has that edit all the same,
// and the ones that wait after it.
func TestCopyOfAGoogleEditAfterASavedOne(t *testing.T) {
	for name, tt := range map[string]struct {
		status   int
		listGone bool
	}{"refused": {403, false}, "the task is gone": {404, false}, "the list is gone": {503, true}} {
		t.Run(name, func(t *testing.T) {
			b := googleWrite(true, func(b *bench) {
				b.updateTask(api.TasksUpdateParams{Title: ptr("Mine")})
				b.later()
				b.updateTask(api.TasksUpdateParams{Completed: ptr(true)})
			})(t)
			b.wire.a = &answer{write: 2, reply: status(tt.status)}
			if err := b.m.Replay(t.Context(), b.acct); err != nil {
				t.Fatal(err)
			}
			b.wire.a = nil
			if tt.listGone {
				b.exec(`UPDATE collections SET href = 'gone'`)
				b.sync()
			}
			list := b.notices()
			if len(list) == 0 {
				t.Fatal("no notice")
			}
			todo := must[calendar.Todo](t)(calendar.ParseTodo(list[0].Source, calendar.Options{Local: time.UTC}))
			if list[0].Change != api.KeptChangeEdit || todo.Summary != "Mine" || todo.Description != "Later" || !todo.Completed {
				t.Errorf("notice = %+v", list[0])
			}
		})
	}
}

// TestCopyOfEachFieldOfAGoogleEdit: each field a refused edit changes is in
// the copy as the edit has it, over what Google answered to an earlier one.
func TestCopyOfEachFieldOfAGoogleEdit(t *testing.T) {
	type todo struct {
		title, notes, due string
		completed         bool
	}
	for name, tt := range map[string]struct {
		edit api.TasksUpdateParams
		want todo
	}{
		"title":      {api.TasksUpdateParams{Title: ptr("Mine")}, todo{"Mine", "Notes", "2026-10-30", true}},
		"notes":      {api.TasksUpdateParams{Notes: ptr("Mine")}, todo{"Saved", "Mine", "2026-10-30", true}},
		"no notes":   {api.TasksUpdateParams{Notes: ptr("")}, todo{"Saved", "", "2026-10-30", true}},
		"due":        {api.TasksUpdateParams{Due: ptr("2026-11-02")}, todo{"Saved", "Notes", "2026-11-02", true}},
		"no due":     {api.TasksUpdateParams{Due: ptr("")}, todo{"Saved", "Notes", "", true}},
		"reopened":   {api.TasksUpdateParams{Completed: ptr(false)}, todo{"Saved", "Notes", "2026-10-30", false}},
		"every one":  {api.TasksUpdateParams{Title: ptr("Mine"), Notes: ptr("New"), Due: ptr(""), Completed: ptr(false)}, todo{"Mine", "New", "", false}},
		"still done": {api.TasksUpdateParams{Completed: ptr(true)}, todo{"Saved", "Notes", "2026-10-30", true}},
	} {
		t.Run(name, func(t *testing.T) {
			b := googleWrite(true, func(b *bench) {
				b.updateTask(api.TasksUpdateParams{Title: ptr("Saved"), Notes: ptr("Notes"), Due: ptr("2026-10-30"), Completed: ptr(true)})
				b.updateTask(tt.edit)
			})(t)
			b.wire.a = &answer{write: 2, reply: status(403)}
			if err := b.m.Replay(t.Context(), b.acct); err != nil {
				t.Fatal(err)
			}
			c := must[calendar.Todo](t)(calendar.ParseTodo(b.notice().Source, calendar.Options{Local: time.UTC}))
			if got := (todo{c.Summary, c.Description, c.Due, c.Completed}); got != tt.want {
				t.Errorf("copy = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// TestCopyOfACompletedGoogleTaskWithoutItsTime: the status says whether a
// task is completed, as it does where the task is listed.
func TestCopyOfACompletedGoogleTaskWithoutItsTime(t *testing.T) {
	b := googleWrite(true, func(b *bench) { b.updateTask(api.TasksUpdateParams{Completed: ptr(true)}) })(t)
	b.exec(`UPDATE objects SET raw = CAST(json_remove(CAST(raw AS TEXT), '$.completed') AS BLOB)`)
	b.exec(`UPDATE pim_ops SET payload_json = '{"title":"Mine"}'`)
	outcome(b, answer{reply: status(403)})
	if c := must[calendar.Todo](t)(calendar.ParseTodo(b.notice().Source, calendar.Options{Local: time.UTC})); !c.Completed || c.Summary != "Mine" {
		t.Errorf("copy = %+v", c)
	}
}

// TestDeletedItemHasNoLateEdit: deleting an item here ends the notice of
// its edit, and only the delete is told of later.
func TestDeletedItemHasNoLateEdit(t *testing.T) {
	for name, tt := range changes() {
		if tt.want.Change != api.KeptChangeEdit {
			continue
		}
		t.Run(name, func(t *testing.T) {
			b := tt.open(t)
			b.now = b.now.Add(15 * time.Minute)
			b.tellLate()
			b.notice()
			b.events = nil
			b.dropped()
			if list := b.notices(); len(list) != 0 || !strings.Contains(b.told(nil), "kept.changed") {
				t.Errorf("after the delete: %+v; told %s", list, b.told(nil))
			}
			b.now = b.now.Add(15 * time.Minute)
			b.tellLate()
			if c := b.notice(); c.Change != api.KeptChangeDelete {
				t.Errorf("notice = %+v", c)
			}
		})
	}
}

// TestLateNoticeGoesWithItsList: an open window is told that the notice of a
// delete went with its list.
func TestLateNoticeGoesWithItsList(t *testing.T) {
	b := googleWrite(true, (*bench).deleteTask)(t)
	b.now = b.now.Add(15 * time.Minute)
	b.tellLate()
	b.notice()
	b.exec(`UPDATE collections SET href = 'gone'`)
	b.exec(`UPDATE pim_ops SET next_try_at = '2099-01-01T00:00:00.000Z'`)
	b.events = nil
	b.sync()
	if list := b.notices(); len(list) != 0 || !strings.Contains(b.told(nil), "kept.changed") {
		t.Errorf("notices = %+v; told %s", list, b.told(nil))
	}
}

// TestNoticeOfAListThatIsGone: a list the server no longer has takes its
// waiting changes with it, and the user is told.
func TestNoticeOfAListThatIsGone(t *testing.T) {
	b := googleWrite(false, func(b *bench) {
		must[*api.Task](b.t)(b.engine().Tasks().Create(b.t.Context(), &api.TasksCreateParams{Title: "Mine"}))
		b.later()
	})(t)
	b.now = b.now.Add(15 * time.Minute)
	b.tellLate()
	b.exec(`UPDATE collections SET href = 'gone'`)
	b.exec(`UPDATE pim_ops SET next_try_at = '2099-01-01T00:00:00.000Z'`)
	b.sync()
	c := b.notice()
	if c.OpID != 0 || c.Title != "Mine" || !strings.Contains(string(c.Source), "Later") {
		t.Errorf("notice = %+v", c)
	}
}
