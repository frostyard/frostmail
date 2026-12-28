package pimsync_test

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/blob"
	"github.com/frostyard/frostmail/internal/davtest"
	"github.com/frostyard/frostmail/internal/engine"
	"github.com/frostyard/frostmail/internal/gtasks"
	"github.com/frostyard/frostmail/internal/gtasks/gtaskstest"
	"github.com/frostyard/frostmail/internal/pimsync"
	"github.com/frostyard/frostmail/internal/secrets"
	"github.com/frostyard/frostmail/internal/store"
)

// TestWriteOutcomes holds what each answer to a queued write leaves: the
// queue row, the copy here, what the app is told, and where things stand
// once the server is well again. testdata/write_outcomes.md is the record,
// faults included: it says what happens, not what should. A change that
// means to alter an outcome alters its line there
// (UPDATE_WRITE_OUTCOMES=1 writes the file).
func TestWriteOutcomes(t *testing.T) {
	const golden = "testdata/write_outcomes.md"
	writes := queuedWrites()
	lines := make([][]string, len(writes))
	t.Run("cases", func(t *testing.T) {
		for i, w := range writes {
			lines[i] = make([]string, len(w.answers))
			for j, a := range w.answers {
				t.Run(w.name+"/"+a.name, func(t *testing.T) {
					t.Parallel()
					lines[i][j] = outcome(w.open(t), a)
				})
			}
		}
	})
	if t.Failed() {
		return
	}
	var out strings.Builder
	out.WriteString(outcomesHead)
	for i, w := range writes {
		fmt.Fprintf(&out, "\n## %s\n\n| Answer | Sent | Queue | Copy here | Told | In the end |\n|---|---|---|---|---|---|\n", w.name)
		// Answers with one outcome share its line.
		var order []string
		names := map[string][]string{}
		for j, a := range w.answers {
			if names[lines[i][j]] == nil {
				order = append(order, lines[i][j])
			}
			names[lines[i][j]] = append(names[lines[i][j]], a.name)
		}
		for _, line := range order {
			fmt.Fprintf(&out, "| %s | %s |\n", strings.Join(names[line], "; "), line)
		}
	}
	if os.Getenv("UPDATE_WRITE_OUTCOMES") != "" {
		if err := os.WriteFile(golden, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	got, was := strings.Split(out.String(), "\n"), strings.Split(string(want), "\n")
	for i := range max(len(got), len(was)) {
		g, w := "", ""
		if i < len(got) {
			g = got[i]
		}
		if i < len(was) {
			w = was[i]
		}
		if g != w {
			t.Fatalf("%s:%d differs:\n got %s\nwant %s", golden, i+1, g, w)
		}
	}
}

const outcomesHead = `# What a queued write's answer leaves

Written by TestWriteOutcomes (` + "`UPDATE_WRITE_OUTCOMES=1 go test ./internal/pimsync -run TestWriteOutcomes`" + `).
It records what happens today, faults included, not what should happen.

- **Answer**: what the server did with the write; answers with the same outcome share a line. "Lost" is a write
  the server did whose reply never came, "unreadable" one whose reply is no reply of that server, "cut" one
  whose reply broke off. A number is a status given to every write (or to what the text names).
- **Sent**: the requests of the replay, without the sync that follows it.
- **Queue**: the rows left, with the version they are written on and the error kept.
- **Copy here**: each object: which edits it has (mine: the queued one; later: one made here while it was being sent;
  theirs: another client's), and whether its ETag is the server's.
- **Told**: events, activity entries, warnings in the log, and whether the people index was linked again.
- **In the end**: after two whole passes, two hours later, with a server that is well.
`

// queuedWrite is one kind of change to one kind of object at one provider.
type queuedWrite struct {
	name    string
	open    func(*testing.T) *bench // a synced account with the change queued
	answers []answer
}

// answer is what meets the write.
type answer struct {
	name   string
	before func(*bench) // after the change is queued, before it is sent
	during func(*bench) // as its first write reaches the server
	// reply answers the writes from the write-th on (1 is the first), or
	// the reads: those after a write, or all with allReads.
	reply    func(*wire, *http.Request) (*http.Response, error)
	write    int
	reads    bool
	allReads bool
	times    int // replays, each when the change is due again; 0 is 1
}

// bench is an account with one queued change, and all that can be seen of it.
type bench struct {
	t       *testing.T
	db      *store.DB
	m       *pimsync.Manager
	acct    int64
	wire    *wire
	hub     *activity.Hub
	log     *messages
	events  []api.EventEnvelope
	linked  int
	now     time.Time
	server  func() map[string]serverCopy
	theirs  func(what string) // another client's change: other, same or gone
	later   func()            // another edit here
	dropped func()            // the object deleted here
}

type serverCopy struct{ etag, text string }

// wire is the account's way to its server, which an answer interferes with.
type wire struct {
	base   http.RoundTripper
	b      *bench
	a      *answer
	writes int
	sent   []string
}

func (w *wire) RoundTrip(r *http.Request) (*http.Response, error) {
	if w.a == nil {
		return w.base.RoundTrip(r)
	}
	reading := r.Method == http.MethodGet || r.Method == "PROPFIND" || r.Method == "REPORT"
	w.sent = append(w.sent, requestName(r))
	hit := reading && w.a.reads && (w.writes > 0 || w.a.allReads)
	if !reading {
		w.writes++
		hit = !w.a.reads && w.writes >= max(w.a.write, 1)
		if f := w.a.during; f != nil && w.writes == 1 {
			a := w.a
			w.a = nil // the hook's own requests are not the replay's
			f(w.b)
			w.a = a
		}
	}
	if hit && w.a.reply != nil {
		return w.a.reply(w, r)
	}
	return w.base.RoundTrip(r)
}

// requestName is a request's method, with what it is about where Graph
// has several.
func requestName(r *http.Request) string {
	name := r.Method
	for _, part := range []string{"photo", "accept", "instances"} {
		if strings.Contains(r.URL.Path, "/"+part) {
			name += " " + part
		}
	}
	return name
}

func status(code int) func(*wire, *http.Request) (*http.Response, error) {
	return func(_ *wire, r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: code, Status: strconv.Itoa(code), Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
			Header: http.Header{"Retry-After": {"0"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	}
}

func unreachable(*wire, *http.Request) (*http.Response, error) {
	return nil, errors.New("no route to host")
}

func timedOut(*wire, *http.Request) (*http.Response, error) {
	return nil, context.DeadlineExceeded
}

func signedOut(*wire, *http.Request) (*http.Response, error) {
	return nil, pimsync.ErrSignIn
}

// googleRefusal is a Google Tasks error out of the account's own transport.
func googleRefusal(*wire, *http.Request) (*http.Response, error) {
	return nil, fmt.Errorf("transport: %w", &gtasks.APIError{Status: http.StatusForbidden})
}

func googleRefusalSignedOut(*wire, *http.Request) (*http.Response, error) {
	return nil, fmt.Errorf("transport: %w: %w", pimsync.ErrSignIn, &gtasks.APIError{Status: http.StatusForbidden})
}

// lost lets the server do the write and loses its reply.
func lost(w *wire, r *http.Request) (*http.Response, error) {
	resp, err := w.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	_ = resp.Body.Close()
	return nil, io.ErrUnexpectedEOF
}

// unreadable lets the server answer and puts a page in the reply's place.
func unreadable(w *wire, r *http.Request) (*http.Response, error) {
	return withBody(w, r, strings.NewReader("<html>"))
}

func cut(w *wire, r *http.Request) (*http.Response, error) {
	return withBody(w, r, brokenBody{})
}

func withBody(w *wire, r *http.Request, body io.Reader) (*http.Response, error) {
	resp, err := w.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	_ = resp.Body.Close()
	resp.Body, resp.ContentLength = io.NopCloser(body), -1
	return resp, nil
}

type brokenBody struct{}

func (brokenBody) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

// messages is a log's warnings, without their attributes.
type messages struct{ list, errs []string }

func (m *messages) Enabled(_ context.Context, l slog.Level) bool { return l >= slog.LevelWarn }
func (m *messages) WithAttrs([]slog.Attr) slog.Handler           { return m }
func (m *messages) WithGroup(string) slog.Handler                { return m }
func (m *messages) Handle(_ context.Context, r slog.Record) error {
	m.list = append(m.list, r.Message)
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "err" {
			m.errs = append(m.errs, a.Value.String())
		}
		return true
	})
	return nil
}

// outcome sends the bench's change into an answer and describes the rest.
func outcome(b *bench, a answer) string {
	b.t.Helper()
	ctx := b.t.Context()
	if a.before != nil {
		a.before(b)
	}
	b.events, b.log.list, b.linked = nil, nil, 0
	synced := b.syncState()
	b.wire.a = &a
	var err error
	for range max(a.times, 1) {
		if next := b.nextTry(); next.After(b.now) {
			b.now = next
		}
		b.wire.writes = 0
		err = b.m.Replay(ctx, b.acct)
	}
	b.wire.a = nil
	told := b.told(err)
	here := b.here()
	if b.syncState() != synced {
		here += "; will list again"
	}
	line := []string{repeats(b.wire.sent), b.queue(), here, told}
	b.now = b.now.Add(2 * time.Hour)
	for range 2 {
		_ = b.m.Pass(ctx, b.acct)
	}
	end := "here " + b.here() + "; server " + b.there()
	if q := b.queue(); q != "–" {
		end += "; queue " + q
	}
	return strings.Join(append(line, end), " | ")
}

// repeats joins a list, its runs counted.
func repeats(list []string) string {
	var out []string
	for i := 0; i < len(list); {
		n := 1
		for i+n < len(list) && list[i+n] == list[i] {
			n++
		}
		s := list[i]
		if n > 1 {
			s += " ×" + strconv.Itoa(n)
		}
		out, i = append(out, s), i+n
	}
	return cmp.Or(strings.Join(out, ", "), "–")
}

type queueRow struct {
	kind, href, ifMatch, state, next, lastError string
	attempts                                    int
	answer, answerID                            string
}

func (b *bench) rows() []queueRow {
	b.t.Helper()
	var out []queueRow
	err := b.db.Tx(b.t.Context(), func(tx *store.Tx) error {
		rows, err := tx.QueryContext(b.t.Context(), `SELECT kind, href, if_match, state, next_try_at, last_error, attempts,
				answer_json, COALESCE(json_extract(NULLIF(answer_json, ''), '$.id'), '')
			FROM pim_ops ORDER BY id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r queueRow
			if err := rows.Scan(&r.kind, &r.href, &r.ifMatch, &r.state, &r.next, &r.lastError, &r.attempts, &r.answer, &r.answerID); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	if err != nil {
		b.t.Fatal(err)
	}
	return out
}

// nextTry is when every waiting change is due.
func (b *bench) nextTry() time.Time {
	var last time.Time
	for _, r := range b.rows() {
		at, err := store.ParseTime(r.next)
		if err != nil {
			b.t.Fatal(err)
		}
		if r.state == "queued" && at.After(last) {
			last = at
		}
	}
	return last
}

// The parts of an error's text that differ from run to run or by status.
var (
	errorAddress = regexp.MustCompile(`(https?://[^/ "]+)?/?[^ "]*(/dav/|/v1\.0/|/tasks/v1/|me/)[^ ":]*`)
	errorStatus  = regexp.MustCompile(`HTTP \d{3}|(gtasks: )[A-Z][A-Za-z ]+: `)
	errorItem    = regexp.MustCompile(`AAMk-[a-z0-9]+`)
)

func (b *bench) queue() string {
	server := b.server()
	var out []string
	for _, r := range b.rows() {
		s := r.kind + " " + r.state
		if r.answer != "" {
			u := "awaiting read"
			if r.answerID == "" {
				u = "not linked"
			}
			out = append(out, r.kind+" accepted, "+u)
			continue
		}
		if r.attempts > 0 {
			s += " after " + strconv.Itoa(r.attempts)
		}
		if at, err := store.ParseTime(r.next); err == nil && r.state == "queued" && at.After(b.now) {
			s += ", again in " + at.Sub(b.now).String()
		}
		if !strings.HasPrefix(r.kind, "tasks.") {
			s += ", " + versionOf(r.ifMatch, r.href, server)
		}
		if r.lastError != "" {
			// encoding/json/v2 words its errors at random.
			text := strings.ReplaceAll(r.lastError, "json: unable to", "json: cannot")
			text = errorAddress.ReplaceAllString(text, "URL")
			text = errorItem.ReplaceAllString(errorStatus.ReplaceAllString(text, "${1}STATUS "), "ID")
			s += " (" + strings.TrimSpace(text) + ")"
		}
		out = append(out, s)
	}
	return cmp.Or(strings.Join(out, "; "), "–")
}

// versionOf names the version an ETag stands for.
func versionOf(etag, href string, server map[string]serverCopy) string {
	s, ok := server[href]
	switch {
	case etag == "":
		return "no version"
	case !ok:
		return "a version the server lacks"
	case s.etag == etag:
		return "server's version"
	}
	return "old version"
}

// edits names the changes a source has.
func edits(text string) string {
	var out []string
	for _, e := range []struct{ name, mark string }{{"mine", "Mine"}, {"mine", "PARTSTAT=ACCEPTED"}, {"mine", `"response":"accepted"`},
		{"later", "Later"}, {"theirs", "Theirs"}, {"photo", "PHOTO;"}, {"photo", "(photo)"}, {"occurrence", "Room 2"}} {
		if strings.Contains(text, e.mark) {
			out = append(out, e.name)
		}
	}
	return cmp.Or(strings.Join(slices.Compact(out), "+"), "as before")
}

func (b *bench) collections() []store.Collection {
	b.t.Helper()
	cols, err := b.db.Collections(b.t.Context(), store.CollectionFilter{AccountID: b.acct})
	if err != nil {
		b.t.Fatal(err)
	}
	return cols
}

func (b *bench) syncState() string {
	var out []string
	for _, c := range b.collections() {
		out = append(out, c.SyncToken+" "+c.CTag)
	}
	return strings.Join(out, "\n")
}

// here is the objects stored here; a collection is named beside another.
func (b *bench) here() string {
	b.t.Helper()
	server, cols := b.server(), b.collections()
	var out []string
	for _, c := range cols {
		raws, err := b.db.ObjectRaws(b.t.Context(), c.ID)
		if err != nil {
			b.t.Fatal(err)
		}
		etags, err := b.db.ObjectETags(b.t.Context(), c.ID)
		if err != nil {
			b.t.Fatal(err)
		}
		for href, raw := range raws {
			s := edits(string(raw)) + ", " + versionOf(etags[href], href, server)
			if len(cols) > 1 {
				s = c.Name + ": " + s
			}
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return cmp.Or(strings.Join(out, " & "), "gone")
}

func (b *bench) there() string {
	var out []string
	for _, s := range b.server() {
		out = append(out, edits(s.text))
	}
	slices.Sort(out)
	return cmp.Or(strings.Join(out, " & "), "gone")
}

func (b *bench) told(err error) string {
	b.t.Helper()
	var out []string
	for _, ev := range b.events {
		s := ev.Event
		if strings.HasSuffix(s, ".refused") {
			var r struct {
				Reason    string `json:"reason"`
				Summary   string `json:"summary"`
				Name      string `json:"name"`
				EventID   *int64 `json:"eventId"`
				ContactID *int64 `json:"contactId"`
			}
			if err := json.Unmarshal(ev.Data, &r); err != nil {
				b.t.Fatal(err)
			}
			s += " " + r.Reason + " “" + r.Summary + r.Name + "”"
			if r.EventID == nil && r.ContactID == nil {
				s += " without an ID"
			}
		}
		out = append(out, s)
	}
	refused := 0
	for _, e := range b.hub.Recent(activity.MaxRecent) {
		if e.Kind == api.ActivityKindPimrefused {
			refused++
		}
	}
	if refused > 0 {
		out = append(out, "activity: refused ×"+strconv.Itoa(refused))
	}
	if len(b.log.list) > 0 {
		out = append(out, "log: "+repeats(b.log.list))
	}
	if b.linked > 0 {
		out = append(out, "people linked")
	}
	if err != nil {
		out = append(out, "replay ended")
	}
	return cmp.Or(strings.Join(out, "; "), "–")
}

// newBench watches an account whose server is reached over base.
func newBench(t *testing.T, db *store.DB, acct int64, now time.Time, base http.RoundTripper, cfg pimsync.Config) *bench {
	t.Helper()
	b := &bench{t: t, db: db, acct: acct, now: now, hub: activity.New(nil), log: &messages{}}
	b.wire = &wire{base: base, b: b}
	db.Now = func() time.Time { return b.now }
	db.Observe = func(op string) {
		if op == store.OpRelinkPeople {
			b.linked++
		}
	}
	db.OnCommit = func(evs []api.EventEnvelope) { b.events = append(b.events, evs...) }
	sec := secrets.NewFile(filepath.Join(t.TempDir(), "secrets.json"))
	if err := sec.Set(t.Context(), secrets.AccountPassword(acct), davtest.Password); err != nil {
		t.Fatal(err)
	}
	cfg.HTTP, cfg.Activity = &http.Client{Transport: b.wire}, b.hub
	cfg.Now, cfg.Local = db.Now, time.UTC
	b.m = pimsync.New(db, sec, slog.New(b.log), cfg)
	return b
}

func (b *bench) sync() {
	b.t.Helper()
	if err := b.m.Pass(b.t.Context(), b.acct); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) engine() *engine.Engine {
	return engine.New(engine.Deps{DB: b.db, PIM: b.m, Blobs: blob.New(b.t.TempDir())})
}

// must fails the test for a write the engine did not take.
func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// eventID is the event's master or single row; there is only one series
// or event in a bench.
func (b *bench) eventID() int64 {
	b.t.Helper()
	for _, r := range must[[]store.EventRow](b.t)(b.db.Events(b.t.Context(), store.EventsFilter{})) {
		if r.RecurrenceID == "" {
			return r.ID
		}
	}
	b.t.Fatal("no event here")
	return 0
}

func (b *bench) contactID() int64 {
	b.t.Helper()
	people := must[[]store.PersonRow](b.t)(b.db.People(b.t.Context(), ""))
	if len(people) != 1 {
		b.t.Fatalf("people = %+v", people)
	}
	return people[0].ContactIDs[0]
}

func (b *bench) taskID() int64 {
	b.t.Helper()
	tasks := must[[]store.TaskRow](b.t)(b.db.Tasks(b.t.Context(), store.TaskFilter{Completed: true}))
	if len(tasks) != 1 {
		b.t.Fatalf("tasks = %+v", tasks)
	}
	return tasks[0].ObjectID
}

func (b *bench) updateEvent(f api.EventFields) *api.EventWrite {
	b.t.Helper()
	return must[*api.EventWrite](b.t)(b.engine().Calendar().Update(b.t.Context(), &api.CalendarUpdateParams{ID: b.eventID(), Fields: f}))
}

func (b *bench) createEvent(more api.EventFields) *api.EventWrite {
	b.t.Helper()
	start := time.Date(2026, 10, 27, 14, 0, 0, 0, time.UTC)
	more.Summary, more.AllDay, more.TimeZone = ptr("Mine"), ptr(false), ptr("America/New_York")
	more.Start, more.End = &start, ptr(start.Add(time.Hour))
	return must[*api.EventWrite](b.t)(b.engine().Calendar().Create(b.t.Context(), &api.CalendarCreateParams{Fields: more}))
}

func (b *bench) deleteEvent() *api.EventWrite {
	b.t.Helper()
	return must[*api.EventWrite](b.t)(b.engine().Calendar().Delete(b.t.Context(), &api.CalendarDeleteParams{ID: b.eventID()}))
}

func (b *bench) updateContact(f api.ContactFields) *api.ContactWrite {
	b.t.Helper()
	return must[*api.ContactWrite](b.t)(b.engine().People().Update(b.t.Context(), &api.PeopleUpdateParams{ID: b.contactID(), Fields: f}))
}

func (b *bench) createContact() {
	b.t.Helper()
	must[*api.ContactWrite](b.t)(b.engine().People().Create(b.t.Context(), &api.PeopleCreateParams{Fields: api.ContactFields{GivenName: ptr("Mine")}}))
}

func (b *bench) setPhoto() {
	b.t.Helper()
	must[*api.ContactWrite](b.t)(b.engine().People().SetPhoto(b.t.Context(), &api.PeopleSetPhotoParams{ID: b.contactID(),
		Photo: &api.Photo{ContentType: "image/jpeg", Data: base64.StdEncoding.EncodeToString([]byte("\xff\xd8\xff\xe0 a jpeg"))}}))
}

func (b *bench) deleteContact() *api.ContactWrite {
	b.t.Helper()
	return must[*api.ContactWrite](b.t)(b.engine().People().Delete(b.t.Context(), &api.PeopleDeleteParams{ID: b.contactID()}))
}

func (b *bench) updateTask(p api.TasksUpdateParams) {
	b.t.Helper()
	p.ID = b.taskID()
	must[*api.Task](b.t)(b.engine().Tasks().Update(b.t.Context(), &p))
}

func (b *bench) deleteTask() {
	b.t.Helper()
	if err := b.engine().Tasks().Delete(b.t.Context(), &api.TasksDeleteParams{ID: b.taskID()}); err != nil {
		b.t.Fatal(err)
	}
}

// queued is the only waiting put's href.
func (b *bench) queued() string {
	b.t.Helper()
	rows := b.rows()
	if len(rows) == 0 {
		b.t.Fatal("nothing is queued")
	}
	return rows[0].href
}

// davBench is an account at a DAV server with its one object, named one,
// in the collection first and nothing in the collection second.
type davBench struct {
	*bench
	dav   *davtest.Server
	first string
}

// source writes an object with two fields, a title and a note.
type source func(title, note string) []byte

func eventSource(title, note string) []byte {
	return ics("BEGIN:VEVENT", "UID:one", "DTSTAMP:20261001T000000Z", "SEQUENCE:0", "DTSTART:20261027T140000Z",
		"DTEND:20261027T150000Z", "SUMMARY:"+title, "LOCATION:"+note, "END:VEVENT")
}

func inviteSource(title, note string) []byte {
	return ics("BEGIN:VEVENT", "UID:one", "DTSTAMP:20261001T000000Z", "SEQUENCE:0", "DTSTART:20261027T140000Z",
		"DTEND:20261027T150000Z", "SUMMARY:"+title, "LOCATION:"+note, "ORGANIZER:mailto:ann@example.com",
		"ATTENDEE;PARTSTAT=NEEDS-ACTION:mailto:user@example.com", "END:VEVENT")
}

func contactSource(title, note string) []byte { return annCard(title, note) }

func taskSource(title, note string) []byte { return vtodo("one", title, "DESCRIPTION:"+note) }

// davWrite opens a bench over DAV: src is the object the server has first,
// nil for none.
func davWrite(kind api.ServiceKind, opts davtest.Options, src source, queue func(*davBench)) func(*testing.T) *bench {
	return func(t *testing.T) *bench {
		t.Helper()
		var e *env
		if kind == api.ServiceKindTasks {
			e = tasksDAVEnv(t, false)
		} else {
			e = newEnv(t, opts, kind)
		}
		if kind == api.ServiceKindTasks {
			e.dav = davtest.New(t, opts)
			if err := e.db.Tx(t.Context(), func(tx *store.Tx) error {
				return tx.SetService(t.Context(), e.acct.ID, kind, true, e.dav.URL+davtest.CalendarsHome)
			}); err != nil {
				t.Fatal(err)
			}
		}
		b := &davBench{bench: newBench(t, e.db, e.acct.ID, utcAt("2026-10-08T12:00Z"), e.dav.Client.Transport, pimsync.Config{}), dav: e.dav}
		colls := []string{}
		switch kind {
		case api.ServiceKindContacts:
			b.first = e.dav.AddressBook("first", "First")
		case api.ServiceKindTasks:
			b.first = e.dav.Calendar("first", "First", "", "VTODO")
		default:
			b.first = e.dav.Calendar("first", "First", "", "VEVENT")
			colls = append(colls, e.dav.Calendar("second", "Second", "", "VEVENT"))
		}
		colls = append(colls, b.first)
		one := b.first + "one"
		if src != nil {
			e.dav.Put(one, src("Planning", "Office"))
		}
		b.server = func() map[string]serverCopy {
			out := map[string]serverCopy{}
			for _, c := range colls {
				for _, p := range e.dav.Paths(c) {
					data, etag, _ := e.dav.Object(p)
					out[p] = serverCopy{etag, string(data)}
				}
			}
			return out
		}
		b.theirs = func(what string) {
			switch what {
			case "other":
				e.dav.Put(one, src("Planning", "Theirs"))
			case "same":
				e.dav.Put(one, src("Theirs", "Office"))
			case "gone":
				e.dav.Delete(one)
			case "there": // the object a creation is about to make
				e.dav.Put(b.queued(), map[api.ServiceKind]source{api.ServiceKindCalendar: eventSource,
					api.ServiceKindContacts: contactSource, api.ServiceKindTasks: taskSource}[kind]("Theirs", "Office"))
			}
		}
		switch kind {
		case api.ServiceKindContacts:
			b.later = func() { b.updateContact(api.ContactFields{Note: ptr("Later")}) }
			b.dropped = func() { b.deleteContact() }
		case api.ServiceKindTasks:
			b.later = func() { b.updateTask(api.TasksUpdateParams{Notes: ptr("Later")}) }
			b.dropped = b.deleteTask
		default:
			b.later = func() { b.updateEvent(api.EventFields{Location: ptr("Later")}) }
			b.dropped = func() { b.deleteEvent() }
		}
		b.sync()
		queue(b)
		return b.bench
	}
}

// graphWrite opens a bench over Microsoft Graph with an event, a contact,
// or neither.
func graphWrite(event, contact string, queue func(*bench)) func(*testing.T) *bench {
	return func(t *testing.T) *bench {
		t.Helper()
		e := newGraphEnv(t, allGraphScopes)
		e.srv.User = "cy@hotmail.com"
		e.srv.AddCalendar("cal-2", "Second", true)
		b := newBench(t, e.db, e.acct.ID, graphNow, http.DefaultTransport,
			pimsync.Config{GraphURL: e.srv.URL, Tokens: graphTokens{graph: "graph-token"}})
		if event != "" {
			e.srv.PutEvent("cal-1", event)
		}
		if contact != "" {
			e.srv.PutContact("contacts", contact, nil)
		}
		b.server = func() map[string]serverCopy {
			out := map[string]serverCopy{}
			add := func(id string, doc map[string]any, extra string) {
				text, err := json.Marshal(doc, json.Deterministic(true))
				if err != nil {
					t.Fatal(err)
				}
				out[id] = serverCopy{doc["@odata.etag"].(string), string(text) + extra}
			}
			for _, cal := range []string{"cal-1", "cal-2"} {
				for _, id := range e.srv.Events(cal) {
					add(id, e.srv.Event(id), "")
				}
			}
			for _, id := range graphContacts(t, e.srv.URL) {
				doc, photo := e.srv.Contact(id)
				extra := ""
				if photo != nil {
					extra = "(photo)"
				}
				add(id, doc, extra)
			}
			return out
		}
		b.theirs = func(what string) {
			switch {
			case what == "gone" && event != "":
				e.srv.DeleteEvent("cal-1", "AAMk-single")
			case what == "gone":
				for _, id := range graphContacts(t, e.srv.URL) {
					e.srv.DeleteContact("contacts", id)
				}
			case event != "":
				old := map[string]string{"other": "Office", "same": "Review"}[what]
				e.srv.PutEvent("cal-1", strings.ReplaceAll(event, old, "Theirs"))
			default:
				old := map[string]string{"other": "Notes", "same": "Writer"}[what]
				e.srv.PutContact("contacts", strings.ReplaceAll(contact, old, "Theirs"), nil)
			}
		}
		b.later = func() { b.updateEvent(api.EventFields{Location: ptr("Later")}) }
		b.dropped = func() { b.deleteEvent() }
		if event == "" && contact != "" {
			b.later = func() { b.updateContact(api.ContactFields{Note: ptr("Later")}) }
			b.dropped = func() { b.deleteContact() }
		}
		b.sync()
		queue(b)
		return b
	}
}

// graphContacts lists the fake's contacts, as graphtest.Events does events.
func graphContacts(t *testing.T, base string) []string {
	t.Helper()
	req := must[*http.Request](t)(http.NewRequestWithContext(t.Context(), http.MethodGet, base+"me/contacts", nil))
	req.Header.Set("Authorization", "Bearer graph-token")
	resp := must[*http.Response](t)(http.DefaultClient.Do(req))
	defer resp.Body.Close()
	var page struct {
		Value []struct {
			ID string `json:"id"`
		} `json:"value"`
	}
	if err := json.UnmarshalRead(resp.Body, &page); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range page.Value {
		out = append(out, c.ID)
	}
	return out
}

// googleWrite opens a bench over Google Tasks, with a task or none.
func googleWrite(task bool, queue func(*bench)) func(*testing.T) *bench {
	return func(t *testing.T) *bench {
		t.Helper()
		e := newTasksEnv(t, allScopes())
		b := newBench(t, e.db, e.acct.ID, utcAt("2026-10-08T12:00Z"), e.srv.Client.Transport, pimsync.Config{Tokens: e.tokens})
		list, id := e.srv.AddList("Tasks"), ""
		if task {
			id = e.srv.AddTask(list, gtaskstest.Task{Title: "Planning", Notes: "Office"})
		}
		b.server = func() map[string]serverCopy {
			out := map[string]serverCopy{}
			for _, task := range e.srv.Tasks(list) {
				if !task.Deleted {
					out[task.ID] = serverCopy{task.ETag, task.Title + " " + task.Notes}
				}
			}
			return out
		}
		b.theirs = func(what string) {
			switch what {
			case "other":
				e.srv.Update(list, id, func(t *gtaskstest.Task) { t.Notes = "Theirs" })
			case "same":
				e.srv.Update(list, id, func(t *gtaskstest.Task) { t.Title = "Theirs" })
			case "gone":
				e.srv.Remove(list, id)
			}
		}
		b.later = func() { b.updateTask(api.TasksUpdateParams{Notes: ptr("Later")}) }
		b.dropped = b.deleteTask
		b.sync()
		queue(b)
		return b
	}
}

// answers are what any server may answer any write, and more.
func answers(more ...[]answer) []answer {
	out := []answer{{name: "taken"}}
	for _, code := range []int{400, 401, 403, 404, 409, 410, 412, 413, 429, 500, 503, 507} {
		out = append(out, answer{name: strconv.Itoa(code), reply: status(code)})
	}
	out = append(out,
		answer{name: "the sign-in is to be done again", reply: signedOut},
		answer{name: "a Google Tasks 403 from the transport", reply: googleRefusal},
		answer{name: "a Google Tasks 403 and a sign-in to do again from the transport", reply: googleRefusalSignedOut},
		answer{name: "503 five times", reply: status(503), times: 5},
		answer{name: "unreachable", reply: unreachable},
		answer{name: "timeout", reply: timedOut},
		answer{name: "lost", reply: lost},
		answer{name: "unreadable", reply: unreadable},
		answer{name: "cut", reply: cut})
	return append(out, slices.Concat(more...)...)
}

// listedFirst loses the reply to a creation, and lists the object it made
// before the creation is due again.
func listedFirst(b *bench) {
	b.wire.a = &answer{reply: lost}
	if err := b.m.Replay(b.t.Context(), b.acct); err != nil {
		b.t.Fatal(err)
	}
	b.wire.a, b.wire.sent = nil, nil
	b.sync()
}

func theirs(names ...string) []answer {
	text := map[string]string{"other": "another field changed elsewhere", "same": "the same field changed elsewhere",
		"gone": "deleted elsewhere", "there": "the server has one there"}
	var out []answer
	for _, n := range names {
		out = append(out, answer{name: text[n], before: func(b *bench) { b.theirs(n) }})
	}
	return out
}

// meanwhile are the changes made here while the write is on its way.
func meanwhile() []answer {
	later, dropped := func(b *bench) { b.later() }, func(b *bench) { b.dropped() }
	return []answer{
		{name: "taken, edited here meanwhile", during: later},
		{name: "403, edited here meanwhile", during: later, reply: status(403)},
		{name: "503, edited here meanwhile", during: later, reply: status(503)},
		{name: "lost, edited here meanwhile", during: later, reply: lost},
		{name: "taken, deleted here meanwhile", during: dropped},
		{name: "lost, deleted here meanwhile", during: dropped, reply: lost},
	}
}

// again are the answers while a change is applied again after a 412.
func again() []answer {
	other := func(b *bench) { b.theirs("other") }
	var out []answer
	for _, r := range replies() {
		out = append(out, answer{name: "412, then the read: " + r.name, before: other, reads: true, reply: r.reply})
	}
	for _, r := range append(replies(), answer{name: "412", reply: status(412)}, answer{name: "lost", reply: lost}) {
		out = append(out, answer{name: "412, then the second write: " + r.name, before: other, write: 2, reply: r.reply})
	}
	return append(out, answer{name: "412, edited here meanwhile", before: other, during: func(b *bench) { b.later() }})
}

// readBack are the answers to the read after a write whose reply has no
// ETag.
func readBack() []answer {
	var out []answer
	for _, r := range append(replies(), answer{name: "404", reply: status(404)}) {
		out = append(out, answer{name: "taken, then the read: " + r.name, reads: true, reply: r.reply})
	}
	return out
}

func replies() []answer {
	return []answer{{name: "401", reply: status(401)}, {name: "403", reply: status(403)}, {name: "500", reply: status(500)},
		{name: "unreachable", reply: unreachable}, {name: "unreadable", reply: unreadable}}
}

// second are answers to the second write of a change that takes two.
func second(what string) []answer {
	var out []answer
	for _, code := range []int{401, 403, 404, 412, 503} {
		out = append(out, answer{name: what + ": " + strconv.Itoa(code), write: 2, reply: status(code)})
	}
	return append(out, answer{name: what + ": unreachable", write: 2, reply: unreachable}, answer{name: what + ": lost", write: 2, reply: lost})
}

// unsent are the changes nothing is sent for.
func unsent() []answer {
	return []answer{
		{name: "nothing to send: no such object here", before: func(b *bench) { b.exec(`DELETE FROM objects`) }},
		{name: "service off", before: func(b *bench) { b.exec(`UPDATE account_services SET enabled = 0`) }},
		{name: "a kind no replay knows", before: func(b *bench) { b.exec(`UPDATE pim_ops SET kind = iif(kind = 'put', 'tasks.patch', 'put')`) }},
	}
}

func (b *bench) exec(query string) {
	b.t.Helper()
	if err := b.db.Tx(b.t.Context(), func(tx *store.Tx) error {
		_, err := tx.ExecContext(b.t.Context(), query)
		return err
	}); err != nil {
		b.t.Fatal(err)
	}
}

// discovery are the answers while the server's home is not known yet.
func discovery() []answer {
	forget := func(b *bench) { b.exec(`UPDATE account_services SET home = ''`) }
	var out []answer
	for _, r := range append(replies()[:4], answer{name: "404", reply: status(404)}) {
		out = append(out, answer{name: "no home found: " + r.name, before: forget, allReads: true, reads: true, reply: r.reply})
	}
	return out
}

func queuedWrites() []queuedWrite {
	var (
		plain    = davtest.Options{}
		noETag   = davtest.Options{NoETagOnPut: true}
		relocate = davtest.Options{RelocateCreates: true, NoETagOnPut: true}
		calendar = api.ServiceKindCalendar
		contacts = api.ServiceKindContacts
		tasks    = api.ServiceKindTasks
		single   = strings.Replace(graphSingle, `"subject"`, `"location": {"displayName": "Office"}, "subject"`, 1)
		person   = strings.Replace(graphContact, `"displayName"`, `"jobTitle": "Writer", "personalNotes": "Notes", "displayName"`, 1)
	)
	// An undo writes the object whole, so nothing is applied again; the undo
	// of a delete creates it.
	restoreEvent := func(b *bench, id string) {
		b.sync()
		if err := b.engine().Calendar().Restore(b.t.Context(), &api.CalendarRestoreParams{RestoreID: id}); err != nil {
			b.t.Fatal(err)
		}
	}
	undoEvent := func(b *davBench) {
		b.updateEvent(api.EventFields{Summary: ptr("Mine")})
		b.sync()
		restoreEvent(b.bench, b.updateEvent(api.EventFields{Summary: ptr("Interim")}).RestoreID)
	}
	undoEventDelete := func(b *bench) { restoreEvent(b, b.deleteEvent().RestoreID) }
	restoreContact := func(b *bench, id string) {
		b.sync()
		if err := b.engine().People().Restore(b.t.Context(), &api.PeopleRestoreParams{RestoreID: id}); err != nil {
			b.t.Fatal(err)
		}
	}
	undoContact := func(b *davBench) {
		b.updateContact(api.ContactFields{Title: ptr("Mine")})
		b.sync()
		restoreContact(b.bench, b.updateContact(api.ContactFields{Title: ptr("Interim")}).RestoreID)
	}
	undoContactDelete := func(b *bench) { restoreContact(b, b.deleteContact().RestoreID) }
	deleteEvent := func(b *bench) { b.deleteEvent() }
	deleteContact := func(b *bench) { b.deleteContact() }
	move := func(b *bench) {
		for _, c := range b.collections() {
			if c.Name == "Second" {
				b.updateEvent(api.EventFields{CalendarID: &c.ID})
			}
		}
	}
	accept := func(b *bench) {
		must[*api.CalendarEvent](b.t)(b.engine().Calendar().Respond(b.t.Context(), &api.CalendarRespondParams{EventID: ptr(b.eventID()), Answer: api.PartStatAccepted}))
	}
	occurrence := func(b *bench) {
		must[*api.EventWrite](b.t)(b.engine().Calendar().Update(b.t.Context(), &api.CalendarUpdateParams{ID: b.eventID(),
			RecurrenceID: ptr("2026-10-29T13:30:00.000Z"), Scope: scope(api.EventScopeThis), Fields: api.EventFields{Location: ptr("Room 2")}}))
	}
	createTask := func(b *bench) {
		must[*api.Task](b.t)(b.engine().Tasks().Create(b.t.Context(), &api.TasksCreateParams{Title: "Mine"}))
	}
	editEvent := func(b *bench) { b.updateEvent(api.EventFields{Summary: ptr("Mine")}) }
	editContact := func(b *bench) { b.updateContact(api.ContactFields{Title: ptr("Mine")}) }
	editTask := func(b *bench) { b.updateTask(api.TasksUpdateParams{Title: ptr("Mine")}) }
	createEvent := func(b *bench) { b.createEvent(api.EventFields{}) }
	dav := func(f func(*bench)) func(*davBench) { return func(b *davBench) { f(b.bench) } }

	return []queuedWrite{
		{"CalDAV event: create", davWrite(calendar, plain, nil, dav(createEvent)), answers(theirs("there"), meanwhile())},
		{"CalDAV event: create, the server names it and sends no ETag", davWrite(calendar, relocate, nil, dav(createEvent)),
			slices.Concat([]answer{{name: "taken"}, {name: "taken, edited here meanwhile", during: func(b *bench) { b.later() }},
				{name: "lost", reply: lost}, {name: "lost, listed here, sent again", before: listedFirst}}, readBack())},
		{"CalDAV event: edit", davWrite(calendar, plain, eventSource, dav(editEvent)),
			answers(theirs("other", "same", "gone"), again(), meanwhile(), unsent(), discovery())},
		{"CalDAV event: edit, the server sends no ETag", davWrite(calendar, noETag, eventSource, dav(editEvent)),
			slices.Concat([]answer{{name: "taken"}, {name: "taken, edited here meanwhile", during: func(b *bench) { b.later() }}}, readBack(), theirs("other"))},
		{"CalDAV event: undo of an edit", davWrite(calendar, plain, eventSource, undoEvent), answers(theirs("other", "gone"))},
		{"CalDAV event: undo of a delete", davWrite(calendar, plain, eventSource, dav(undoEventDelete)), answers(theirs("there"))},
		{"CalDAV event: answer to an invitation", davWrite(calendar, plain, inviteSource, dav(accept)), answers(theirs("other", "gone"))},
		{"CalDAV event: delete", davWrite(calendar, plain, eventSource, dav(deleteEvent)), answers(theirs("other", "gone"))},
		{"CalDAV event: move to another calendar", davWrite(calendar, plain, eventSource, dav(move)),
			answers(theirs("other", "gone"), second("moved, then the delete"))},

		{"CardDAV contact: create", davWrite(contacts, plain, nil, dav((*bench).createContact)), answers(theirs("there"), meanwhile())},
		{"CardDAV contact: edit", davWrite(contacts, plain, contactSource, dav(editContact)),
			answers(theirs("other", "same", "gone"), again(), meanwhile(), unsent())},
		{"CardDAV contact: edit, the server sends no ETag", davWrite(contacts, noETag, contactSource, dav(editContact)),
			slices.Concat([]answer{{name: "taken"}}, readBack(), theirs("other"))},
		{"CardDAV contact: undo of an edit", davWrite(contacts, plain, contactSource, undoContact), answers(theirs("other", "gone"))},
		{"CardDAV contact: undo of a delete", davWrite(contacts, plain, contactSource, dav(undoContactDelete)), answers(theirs("there"))},
		{"CardDAV contact: delete", davWrite(contacts, plain, contactSource, dav(deleteContact)), answers(theirs("other", "gone"))},

		{"CalDAV task: create", davWrite(tasks, plain, nil, dav(createTask)), answers(theirs("there"), meanwhile())},
		{"CalDAV task: edit", davWrite(tasks, plain, taskSource, dav(editTask)), answers(theirs("other", "gone"), meanwhile(), unsent())},
		{"CalDAV task: edit, the server sends no ETag", davWrite(tasks, noETag, taskSource, dav(editTask)),
			slices.Concat([]answer{{name: "taken"}}, readBack())},
		{"CalDAV task: delete", davWrite(tasks, plain, taskSource, dav((*bench).deleteTask)), answers(theirs("other", "gone"))},

		{"Outlook event: create", graphWrite("", "", createEvent),
			answers(meanwhile(), readBack(), []answer{{name: "lost, listed here, sent again", before: listedFirst}})},
		{"Outlook event: create a series with a changed occurrence", graphWrite("", "", func(b *bench) {
			b.createEvent(api.EventFields{Rrule: ptr("FREQ=DAILY;COUNT=3")})
			must[*api.EventWrite](b.t)(b.engine().Calendar().Update(b.t.Context(), &api.CalendarUpdateParams{ID: b.eventID(),
				RecurrenceID: ptr("2026-10-28T14:00:00.000Z"), Scope: scope(api.EventScopeThis), Fields: api.EventFields{Location: ptr("Room 2")}}))
		}), slices.Concat([]answer{{name: "taken"}}, second("created, then the occurrence"))},
		{"Outlook event: edit", graphWrite(single, "", editEvent),
			answers(theirs("other", "same", "gone"), again(), meanwhile(), readBack(), unsent())},
		{"Outlook event: edit a series and an occurrence", graphWrite(graphSeries("Standup"), "", func(b *bench) {
			must[*api.EventWrite](b.t)(b.engine().Calendar().Update(b.t.Context(), &api.CalendarUpdateParams{ID: b.eventID(),
				RecurrenceID: ptr("2026-10-29T13:30:00.000Z"), Scope: scope(api.EventScopeAll), Fields: api.EventFields{Summary: ptr("Mine")}}))
			occurrence(b)
		}), slices.Concat([]answer{{name: "taken"}}, second("series written, then the occurrence"))},
		{"Outlook event: answer to an invitation", graphWrite(graphInvitation, "", accept), answers(readBack())},
		{"Outlook event: delete", graphWrite(single, "", deleteEvent), answers(theirs("other", "gone"))},
		{"Outlook event: undo of a delete", graphWrite(single, "", undoEventDelete), answers()},
		{"Outlook event: move to another calendar", graphWrite(single, "", move), answers(theirs("other", "gone"), second("moved, then the delete"))},

		{"Outlook contact: create", graphWrite("", "", (*bench).createContact),
			answers(readBack(), []answer{{name: "lost, listed here, sent again", before: listedFirst}})},
		{"Outlook contact: create with a photo", graphWrite("", "", func(b *bench) {
			b.createContact()
			b.setPhoto()
		}), slices.Concat([]answer{{name: "taken"}}, second("created, then the photo"))},
		{"Outlook contact: edit", graphWrite("", person, editContact),
			answers(theirs("other", "same", "gone"), again(), meanwhile(), readBack(), unsent())},
		{"Outlook contact: edit with a photo", graphWrite("", person, func(b *bench) {
			editContact(b)
			b.setPhoto()
		}), slices.Concat([]answer{{name: "taken"}}, second("fields written, then the photo"))},
		{"Outlook contact: remove the photo, which Outlook cannot", graphWrite("", person, func(b *bench) {
			b.setPhoto()
			b.sync()
			must[*api.ContactWrite](b.t)(b.engine().People().SetPhoto(b.t.Context(), &api.PeopleSetPhotoParams{ID: b.contactID()}))
		}), []answer{{name: "taken"}}},
		{"Outlook contact: delete", graphWrite("", person, deleteContact), answers(theirs("other", "gone"))},
		{"Outlook contact: undo of a delete", graphWrite("", person, undoContactDelete), answers()},

		{"Google task: create", googleWrite(false, createTask), answers(meanwhile())},
		{"Google task: edit", googleWrite(true, editTask), answers(theirs("other", "same", "gone"), meanwhile(), unsent(),
			[]answer{{name: "a payload nobody can read", before: func(b *bench) { b.exec(`UPDATE pim_ops SET payload_json = '['`) }}})},
		{"Google task: delete", googleWrite(true, (*bench).deleteTask), answers(theirs("other", "gone"))},
	}
}
