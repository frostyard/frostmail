package mailsync

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/blob"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/notify"
	"github.com/frostyard/frostmail/internal/store"
)

// No local server speaks Gmail's extensions, so the Gmail path is tested
// against gmailModel: All Mail, Spam and Trash hold messages under their own
// UIDs, labels live on the messages, and STORE, MOVE and EXPUNGE behave as
// Gmail's IMAP does in the cases Frostmail uses. Recorded sessions from a
// real account check the model (docs/plans/0006-m4-daily-driver.md).

const (
	gAll   = "[Gmail]/All Mail"
	gSpam  = "[Gmail]/Spam"
	gTrash = "[Gmail]/Trash"
)

type gmailModel struct {
	folders     map[string]*gmFolder
	labels      map[string]string // label folder path → X-GM-LABELS name
	msgs        []*gmMsg
	modseq      uint64
	nextID      uint64
	selected    string
	log         []string        // commands run, "SELECT path" and so on
	refuse      map[string]bool // commands answered NO, by name ("STORE labels")
	tagSearched bool            // a tag search has run in the current selection
}

type gmFolder struct{ validity, next uint32 }

type gmMsg struct {
	id, thread uint64
	folder     string
	uid        uint32
	labels     []string
	flags      []string
	modseq     uint64
	subject    string
	messageID  string
	copyTag    string
	arrived    time.Time // INTERNALDATE, for SEARCH SINCE

	noMessageID bool // the envelope has no Message-ID
}

func newGmailModel() *gmailModel {
	g := &gmailModel{
		folders: map[string]*gmFolder{},
		labels: map[string]string{
			"INBOX": `\Inbox`, "[Gmail]/Sent Mail": `\Sent`, "[Gmail]/Drafts": `\Draft`,
			"[Gmail]/Starred": `\Starred`, "[Gmail]/Important": `\Important`, "Work": "Work",
		},
		modseq: 100, nextID: 1000,
		refuse: map[string]bool{},
	}
	for _, f := range []string{gAll, gSpam, gTrash} {
		g.folders[f] = &gmFolder{validity: 7, next: 1}
	}
	return g
}

// add puts a new message in folder with labels; thread 0 starts a thread.
func (g *gmailModel) add(folder, subject string, thread uint64, labels ...string) *gmMsg {
	g.nextID++
	if thread == 0 {
		thread = g.nextID
	}
	m := &gmMsg{id: g.nextID, thread: thread, subject: subject, labels: labels, arrived: time.Now()}
	g.msgs = append(g.msgs, m)
	g.place(m, folder)
	return m
}

func (g *gmailModel) place(m *gmMsg, folder string) {
	f := g.folders[folder]
	m.folder, m.uid = folder, f.next
	f.next++
	g.touch(m)
}

func (g *gmailModel) touch(m *gmMsg) {
	g.modseq++
	m.modseq = g.modseq
}

// labelBase offsets a message's All Mail UID to its UID in a label folder.
const labelBase = 5000

// uidIn is a message's UID in folder: its own in its synced folder,
// labelBase more than its All Mail UID in the folder of a label it has, and
// 0 elsewhere.
func (g *gmailModel) uidIn(m *gmMsg, folder string) uint32 {
	if g.folders[folder] != nil {
		if m.folder == folder {
			return m.uid
		}
		return 0
	}
	if l := g.labels[folder]; l != "" && m.folder == gAll && slices.Contains(m.labels, l) {
		return labelBase + m.uid
	}
	return 0
}

func (g *gmailModel) in(folder string) []*gmMsg {
	var out []*gmMsg
	for _, m := range g.msgs {
		if g.uidIn(m, folder) != 0 {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b *gmMsg) int { return int(g.uidIn(a, folder)) - int(g.uidIn(b, folder)) })
	return out
}

func (g *gmailModel) at(uids []uint32) []*gmMsg {
	var out []*gmMsg
	for _, m := range g.in(g.selected) {
		if slices.Contains(uids, g.uidIn(m, g.selected)) {
			out = append(out, m)
		}
	}
	return out
}

func (g *gmailModel) Capabilities() imapx.Capabilities {
	return imapx.Capabilities{CondStore: true, Move: true, UIDPlus: true, Idle: true, SpecialUse: true, Gmail: true}
}

func (g *gmailModel) Select(_ context.Context, path string) (imapx.Selected, error) {
	g.log = append(g.log, "SELECT "+path)
	g.tagSearched = false
	f := g.folders[path]
	if f == nil && g.labels[path] != "" {
		f = &gmFolder{validity: 9, next: labelBase + g.folders[gAll].next}
	}
	if f == nil {
		return imapx.Selected{}, fmt.Errorf("select %s: no such folder", path)
	}
	g.selected = path
	return imapx.Selected{UIDValidity: f.validity, UIDNext: f.next, HighestModSeq: g.modseq, Messages: uint32(len(g.in(path)))}, nil
}

func (g *gmailModel) Status(_ context.Context, path string) (imapx.Selected, error) {
	g.log = append(g.log, "STATUS "+path)
	f := g.folders[path]
	if f == nil {
		return imapx.Selected{}, fmt.Errorf("status %s: not modeled", path)
	}
	return imapx.Selected{UIDValidity: f.validity, UIDNext: f.next, HighestModSeq: g.modseq, Messages: uint32(len(g.in(path)))}, nil
}

func (g *gmailModel) UIDsSince(_ context.Context, since time.Time) ([]uint32, error) {
	if since.IsZero() {
		g.log = append(g.log, "UID SEARCH")
	} else {
		g.log = append(g.log, "UID SEARCH SINCE "+since.Format("2-Jan-2006"))
	}
	uids := []uint32{}
	for _, m := range g.in(g.selected) {
		if !m.arrived.Before(since) {
			uids = append(uids, g.uidIn(m, g.selected))
		}
	}
	return uids, nil
}

func (g *gmailModel) FetchGmailHeaders(_ context.Context, uids []uint32) ([]store.MessageHeader, error) {
	g.log = append(g.log, fmt.Sprintf("FETCH headers %v", uids))
	var out []store.MessageHeader
	for _, m := range g.at(uids) {
		out = append(out, store.MessageHeader{
			UID: g.uidIn(m, g.selected), ModSeq: m.modseq, Flags: store.FlagsFromIMAP(m.flags),
			InternalDate: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), Date: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
			MessageID: m.headerMessageID(), Subject: m.subject, Size: 100,
			From:    store.Address{Name: "Ann", Addr: "ann@example.com"},
			GmMsgID: m.id, GmThrID: m.thread, Labels: slices.Clone(m.labels),
		})
	}
	return out, nil
}

func (g *gmailModel) FetchGmailChanges(_ context.Context, uids []uint32, since uint64) ([]store.FlagUpdate, error) {
	g.log = append(g.log, fmt.Sprintf("FETCH changes %v since %d", uids, since))
	var out []store.FlagUpdate
	for _, m := range g.at(uids) {
		if m.modseq > since {
			out = append(out, store.FlagUpdate{UID: g.uidIn(m, g.selected), ModSeq: m.modseq, Flags: store.FlagsFromIMAP(m.flags), Labels: append([]string{}, m.labels...)})
		}
	}
	return out, nil
}

func (g *gmailModel) FetchFlags(ctx context.Context, uids []uint32, since uint64) ([]store.FlagUpdate, error) {
	ups, err := g.FetchGmailChanges(ctx, uids, since)
	for i := range ups {
		ups[i].Labels = nil
	}
	return ups, err
}

func (g *gmailModel) StoreLabels(_ context.Context, uids []uint32, add, remove []string) error {
	g.log = append(g.log, fmt.Sprintf("STORE %v +labels %v -labels %v", uids, add, remove))
	if g.refuse["STORE labels"] {
		return &imap.Error{Type: imap.StatusResponseTypeNo, Text: "refused by the test"}
	}
	for _, m := range g.at(uids) {
		g.label(m, add, remove)
	}
	return nil
}

func (g *gmailModel) label(m *gmMsg, add, remove []string) {
	m.labels = slices.DeleteFunc(m.labels, func(l string) bool { return slices.Contains(remove, l) })
	for _, l := range add {
		if !slices.Contains(m.labels, l) {
			m.labels = append(m.labels, l)
		}
	}
	g.touch(m)
}

func (g *gmailModel) StoreFlags(_ context.Context, uids []uint32, add, remove []string) error {
	g.log = append(g.log, fmt.Sprintf("STORE %v +flags %v -flags %v", uids, add, remove))
	for _, m := range g.at(uids) {
		m.flags = slices.DeleteFunc(m.flags, func(f string) bool { return slices.Contains(remove, f) })
		for _, f := range add {
			if !slices.Contains(m.flags, f) {
				m.flags = append(m.flags, f)
			}
		}
		// Gmail keeps \Starred and \Flagged together.
		switch {
		case slices.Contains(add, `\Flagged`):
			g.label(m, []string{`\Starred`}, nil)
		case slices.Contains(remove, `\Flagged`):
			g.label(m, nil, []string{`\Starred`})
		default:
			g.touch(m)
		}
	}
	return nil
}

// Move moves messages to All Mail, Spam or Trash from any folder, or out of
// Spam or Trash into a label folder (which returns that folder's UIDs).
func (g *gmailModel) Move(_ context.Context, uids []uint32, dest string) (map[uint32]uint32, error) {
	g.log = append(g.log, fmt.Sprintf("MOVE %v %s", uids, dest))
	if g.refuse["MOVE"] {
		return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Text: "refused by the test"}
	}
	out := map[uint32]uint32{}
	for _, m := range g.at(uids) {
		old := g.uidIn(m, g.selected)
		switch {
		case g.folders[dest] != nil:
			g.place(m, dest)
			out[old] = m.uid
		case g.labels[dest] != "" && (g.selected == gSpam || g.selected == gTrash):
			g.place(m, gAll)
			g.label(m, []string{g.labels[dest]}, nil)
			out[old] = g.uidIn(m, dest)
		default:
			return nil, fmt.Errorf("move %s to %s: not modeled", g.selected, dest)
		}
	}
	return out, nil
}

func (g *gmailModel) MoveWithValidity(ctx context.Context, uids []uint32, dest string) (map[uint32]uint32, uint32, error) {
	mapped, err := g.Move(ctx, uids, dest)
	if folder := g.folders[dest]; folder != nil {
		return mapped, folder.validity, err
	}
	return mapped, 0, err // label UIDs are not used by the sync actor
}

func (g *gmailModel) FetchIdentity(ctx context.Context, uids []uint32) ([]store.MessageHeader, error) {
	return g.FetchGmailHeaders(ctx, uids)
}

// Copy is never sent to Gmail: copying adds a label (gmailCopy).
func (g *gmailModel) Copy(_ context.Context, uids []uint32, dest string) (map[uint32]uint32, error) {
	g.log = append(g.log, fmt.Sprintf("COPY %v %s", uids, dest))
	return nil, fmt.Errorf("copy %s to %s: not modeled", g.selected, dest)
}

func (m *gmMsg) headerMessageID() string {
	if m.noMessageID {
		return ""
	}
	return fmt.Sprintf("m%d@mail.gmail.com", m.id)
}

func (g *gmailModel) SearchMessageID(_ context.Context, msgid string) ([]uint32, error) {
	var out []uint32
	for _, m := range g.in(g.selected) {
		if m.headerMessageID() == msgid {
			out = append(out, g.uidIn(m, g.selected))
		}
	}
	return out, nil
}

func (g *gmailModel) SearchGmailMessageID(_ context.Context, id uint64) ([]uint32, error) {
	var out []uint32
	for _, m := range g.in(g.selected) {
		if m.id == id {
			out = append(out, g.uidIn(m, g.selected))
		}
	}
	return out, nil
}

func (g *gmailModel) SearchHeader(ctx context.Context, field, value string) ([]uint32, error) {
	if strings.EqualFold(field, "Message-ID") {
		return g.SearchMessageID(ctx, value)
	}
	if strings.EqualFold(field, "X-Frostmail-Copy") {
		if g.refuse["SEARCH copy tag in Trash"] && g.selected == gTrash {
			return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Text: "refused by the test"}
		}
		var out []uint32
		for _, m := range g.in(g.selected) {
			if strings.Contains(m.copyTag, value) {
				out = append(out, g.uidIn(m, g.selected))
			}
		}
		g.tagSearched = true
		return out, nil
	}
	return nil, nil // the model's messages have no other headers
}

func (g *gmailModel) FetchCopyHeaders(_ context.Context, uids []uint32) ([]imapx.CopyHeader, error) {
	if g.refuse["FETCH copy headers in Trash"] && g.selected == gTrash {
		return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Text: "refused by the test"}
	}
	if g.refuse["FETCH copy headers after tag search in Trash"] && g.selected == gTrash && g.tagSearched {
		return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Text: "refused by the test"}
	}
	var out []imapx.CopyHeader
	for _, u := range uids {
		for _, m := range g.in(g.selected) {
			if g.uidIn(m, g.selected) == u {
				out = append(out, imapx.CopyHeader{UID: u, MessageIDs: []string{"<" + m.messageID + ">"}, Tags: []string{m.copyTag}})
			}
		}
	}
	return out, nil
}

func (g *gmailModel) Append(context.Context, string, []byte, []string) (uint32, error) {
	return 0, errors.New("append: not modeled")
}

func (g *gmailModel) Create(context.Context, string) error { return errors.New("create: not modeled") }

func (g *gmailModel) Rename(context.Context, string, string) error {
	return errors.New("rename: not modeled")
}

func (g *gmailModel) Delete(context.Context, string) error { return errors.New("delete: not modeled") }

func (g *gmailModel) Expunge(_ context.Context, uids []uint32) error {
	g.log = append(g.log, fmt.Sprintf("EXPUNGE %v", uids))
	if g.selected != gTrash {
		return fmt.Errorf("expunge in %s: not modeled", g.selected)
	}
	for _, m := range g.at(uids) {
		if slices.Contains(m.flags, `\Deleted`) {
			g.msgs = slices.DeleteFunc(g.msgs, func(x *gmMsg) bool { return x == m })
		}
	}
	return nil
}

// gmailEnv is an actor on the Gmail path over a fresh store and a model.
type gmailEnv struct {
	t   *testing.T
	db  *store.DB
	a   *actor
	g   *gmailModel
	mbs map[string]int64 // path → mailbox ID
	seq int64            // events read so far
}

func newGmailEnv(t *testing.T) *gmailEnv {
	t.Helper()
	ctx := t.Context()
	dir := t.TempDir()
	db, err := store.Open(ctx, filepath.Join(dir, "mail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	m := New(db, nil, blob.New(filepath.Join(dir, "blobs")), slog.New(slog.DiscardHandler), Config{Chunk: 2}, func([]api.EventEnvelope) {})
	e := &gmailEnv{t: t, db: db, g: newGmailModel(), mbs: map[string]int64{}}
	server := store.ServerConfig{Host: "imap.gmail.com", Port: 993, TLS: api.TLSModeTLS, Username: "ann@gmail.com"}
	var acct store.Account
	var mbs []store.Mailbox
	err = db.Tx(ctx, func(tx *store.Tx) error {
		var err error
		acct, err = tx.InsertAccount(ctx, store.Account{Kind: api.AccountKindGmail, Email: "ann@gmail.com", Auth: api.AuthKindOAuth2, IMAP: server, SMTP: server})
		if err != nil {
			return err
		}
		list := []store.ServerMailbox{
			{Path: "INBOX", Delimiter: "/", Role: api.MailboxRoleInbox, Selectable: true},
			{Path: gAll, Delimiter: "/", Role: api.MailboxRoleAll, Attrs: []string{`\All`}, Selectable: true},
			{Path: gSpam, Delimiter: "/", Role: api.MailboxRoleJunk, Attrs: []string{`\Junk`}, Selectable: true},
			{Path: gTrash, Delimiter: "/", Role: api.MailboxRoleTrash, Attrs: []string{`\Trash`}, Selectable: true},
			{Path: "[Gmail]/Sent Mail", Delimiter: "/", Role: api.MailboxRoleSent, Attrs: []string{`\Sent`}, Selectable: true},
			{Path: "[Gmail]/Drafts", Delimiter: "/", Role: api.MailboxRoleDrafts, Attrs: []string{`\Drafts`}, Selectable: true},
			{Path: "[Gmail]/Starred", Delimiter: "/", Role: api.MailboxRoleFlagged, Attrs: []string{`\Flagged`}, Selectable: true},
			{Path: "[Gmail]/Important", Delimiter: "/", Role: api.MailboxRoleNone, Attrs: []string{`\Important`}, Selectable: true},
			{Path: "Work", Delimiter: "/", Role: api.MailboxRoleNone, Selectable: true},
		}
		if mbs, err = tx.ReplaceMailboxes(ctx, acct.ID, list); err != nil {
			return err
		}
		return tx.MarkGmailLabels(ctx, acct.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, mb := range mbs {
		e.mbs[mb.Path] = mb.ID
	}
	e.a = &actor{m: m, acct: acct, gmail: true, unsaved: map[int64]time.Time{}}
	e.drain()
	return e
}

// pass runs a Gmail pass and returns the commands it sent.
func (e *gmailEnv) pass() []string {
	e.t.Helper()
	e.g.log = nil
	if err := e.a.gmailPass(e.t.Context(), e.g); err != nil {
		e.t.Fatal(err)
	}
	e.invariants()
	return e.g.log
}

// invariants checks what every step must leave: labels without UIDs, and
// synced folders with UIDs unless a move there is pending.
func (e *gmailEnv) invariants() {
	e.t.Helper()
	if n := e.count(`SELECT COUNT(*) FROM message_mailbox mm JOIN mailboxes mb ON mb.id = mm.mailbox_id
		WHERE mb.is_gmail_label = 1 AND mm.uid IS NOT NULL`); n != 0 {
		e.t.Errorf("%d label memberships have a UID", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM message_mailbox mm JOIN mailboxes mb ON mb.id = mm.mailbox_id
		WHERE mb.is_gmail_label = 0 AND mm.uid IS NULL AND mm.pending = 0`); n != 0 {
		e.t.Errorf("%d synced memberships have no UID and no pending move", n)
	}
}

// subjects lists the subjects stored in a mailbox, sorted.
func (e *gmailEnv) subjects(path string) []string {
	e.t.Helper()
	out := []string{}
	e.query(func(tx *store.Tx) error {
		rows, err := tx.QueryContext(e.t.Context(), `SELECT m.subject FROM message_mailbox mm
			JOIN messages m ON m.id = mm.message_id WHERE mm.mailbox_id = ? ORDER BY m.subject`, e.mbs[path])
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return err
			}
			out = append(out, s)
		}
		return rows.Err()
	})
	return out
}

// id returns the stored message with subject.
func (e *gmailEnv) id(subject string) int64 {
	e.t.Helper()
	var id int64
	e.query(func(tx *store.Tx) error {
		return tx.QueryRowContext(e.t.Context(), `SELECT id FROM messages WHERE subject = ?`, subject).Scan(&id)
	})
	return id
}

func (e *gmailEnv) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	e.query(func(tx *store.Tx) error { return tx.QueryRowContext(e.t.Context(), query, args...).Scan(&n) })
	return n
}

func (e *gmailEnv) query(f func(tx *store.Tx) error) {
	e.t.Helper()
	if err := e.db.Tx(e.t.Context(), f); err != nil {
		e.t.Fatal(err)
	}
}

// drain returns the events emitted since the last drain.
func (e *gmailEnv) drain() []api.Event {
	e.t.Helper()
	envs, err := e.db.ChangesSince(e.t.Context(), e.seq)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []api.Event
	for _, env := range envs {
		e.seq = max(e.seq, env.Seq)
		ev, err := api.DecodeEvent(env.Event, env.Data)
		if err != nil {
			e.t.Fatal(err)
		}
		out = append(out, ev)
	}
	return out
}

// changedMailboxes lists the mailbox paths of mailbox.changed events.
func (e *gmailEnv) changedMailboxes(evs []api.Event) []string {
	var out []string
	for _, ev := range evs {
		if c, ok := ev.(api.MailboxChanged); ok {
			for path, id := range e.mbs {
				if id == c.ID && !slices.Contains(out, path) {
					out = append(out, path)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

func eq(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

func TestGmailInitialPass(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	hello := g.add(gAll, "Hello", 0, `\Inbox`, `\Important`)
	g.add(gAll, "Re: Hello", hello.thread, `\Inbox`, "Work")
	g.add(gAll, "Report", 0, `\Sent`, "Work", "Unknown label")
	g.add(gAll, "Archived", 0)
	g.add(gSpam, "Win big", 0)
	g.add(gTrash, "Old", 0)

	e.pass()
	eq(t, "INBOX", e.subjects("INBOX"), []string{"Hello", "Re: Hello"})
	eq(t, "Work", e.subjects("Work"), []string{"Re: Hello", "Report"})
	eq(t, "Sent", e.subjects("[Gmail]/Sent Mail"), []string{"Report"})
	eq(t, "Important", e.subjects("[Gmail]/Important"), []string{"Hello"})
	eq(t, "All Mail", e.subjects(gAll), []string{"Archived", "Hello", "Re: Hello", "Report"})
	eq(t, "Spam", e.subjects(gSpam), []string{"Win big"})
	eq(t, "Trash", e.subjects(gTrash), []string{"Old"})
	if n := e.count(`SELECT COUNT(*) FROM messages`); n != 6 {
		t.Errorf("stored %d messages, want each once (6)", n)
	}
	// Labels are memberships without UIDs; synced folders have UIDs.
	if n := e.count(`SELECT COUNT(*) FROM message_mailbox WHERE uid IS NULL AND mailbox_id IN (?, ?, ?)`,
		e.mbs[gAll], e.mbs[gSpam], e.mbs[gTrash]); n != 0 {
		t.Errorf("%d synced memberships without a UID", n)
	}
	if n := e.count(`SELECT COUNT(DISTINCT thread_id) FROM messages WHERE subject IN ('Hello', 'Re: Hello')`); n != 1 {
		t.Errorf("X-GM-THRID threads: %d threads, want 1", n)
	}

	// Nothing changed: each folder is one SELECT.
	eq(t, "commands of an idle pass", e.pass(), []string{"SELECT " + gAll, "SELECT " + gSpam, "SELECT " + gTrash})
}

func TestGmailLabelChangesArrive(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	a := g.add(gAll, "A", 0, `\Inbox`)
	b := g.add(gAll, "B", 0, `\Inbox`)
	e.pass()
	e.drain()
	idA := e.id("A")

	// In Gmail's web UI: A is archived and labeled Work, B is starred.
	g.label(a, []string{"Work"}, []string{`\Inbox`})
	b.flags = append(b.flags, `\Flagged`)
	g.label(b, []string{`\Starred`}, nil)
	log := e.pass()
	if !slices.ContainsFunc(log, func(c string) bool { return strings.HasPrefix(c, "FETCH changes") }) || slices.ContainsFunc(log, func(c string) bool { return strings.HasPrefix(c, "FETCH headers") }) {
		t.Errorf("label changes should be fetched as changes only: %q", log)
	}
	eq(t, "INBOX", e.subjects("INBOX"), []string{"B"})
	eq(t, "Work", e.subjects("Work"), []string{"A"})
	eq(t, "Starred", e.subjects("[Gmail]/Starred"), []string{"B"})
	if e.id("A") != idA {
		t.Error("a label change replaced the message row")
	}
	eq(t, "mailboxes announced", e.changedMailboxes(e.drain()), []string{"INBOX", "Work", gAll, "[Gmail]/Starred"})
}

func TestGmailArrivalMarkers(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	archived := g.add(gAll, "Archived", 0)
	restored := g.add(gTrash, "Trashed", archived.thread)
	arrivals := func() []int64 {
		var ids []int64
		for _, event := range e.drain() {
			if change, ok := event.(api.MessageChanged); ok {
				ids = append(ids, change.Arrived...)
			}
		}
		return ids
	}
	e.pass()
	if got := arrivals(); len(got) != 0 {
		t.Fatalf("initial sync arrivals = %v, want none", got)
	}

	g.label(archived, []string{`\Inbox`}, nil)
	g.place(restored, gAll)
	g.label(restored, []string{`\Inbox`}, nil)
	g.add(gAll, "Re: Archived", archived.thread, `\Inbox`)
	g.add(gAll, "Sent", archived.thread, `\Sent`)
	e.pass()
	if got, want := arrivals(), []int64{e.id("Re: Archived")}; !slices.Equal(got, want) {
		t.Fatalf("incremental sync arrivals = %v, want only %v", got, want)
	}
}

func TestGmailTrashKeepsTheMessage(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	m := g.add(gAll, "Doomed", 0, `\Inbox`, "Work")
	g.add(gAll, "Kept", 0, `\Inbox`)
	e.pass()
	id := e.id("Doomed")
	e.drain()

	// Deleted in the web UI: it leaves All Mail and every label for Trash.
	g.place(m, gTrash)
	e.pass()
	eq(t, "INBOX", e.subjects("INBOX"), []string{"Kept"})
	eq(t, "Work", e.subjects("Work"), nil)
	eq(t, "Trash", e.subjects(gTrash), []string{"Doomed"})
	if e.id("Doomed") != id {
		t.Error("moving to Trash replaced the message row; its body cache and selection are lost")
	}
	for _, ev := range e.drain() {
		if r, ok := ev.(api.MessageRemoved); ok {
			t.Errorf("message.removed %v for a message that only moved", r.IDs)
		}
	}

	// Emptied from Trash: gone after the pass, and announced.
	g.msgs = slices.DeleteFunc(g.msgs, func(x *gmMsg) bool { return x == m })
	e.pass()
	if n := e.count(`SELECT COUNT(*) FROM messages WHERE id = ?`, id); n != 0 {
		t.Error("a message no folder holds is still stored")
	}
	removed := false
	for _, ev := range e.drain() {
		if r, ok := ev.(api.MessageRemoved); ok && slices.Contains(r.IDs, id) {
			removed = true
		}
	}
	if !removed {
		t.Error("no message.removed for the deleted message")
	}
}

func TestGmailRestoreFromSpam(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	m := g.add(gSpam, "Not spam", 0)
	e.pass()
	id := e.id("Not spam")
	g.place(m, gAll)
	g.label(m, []string{`\Inbox`}, nil)
	e.pass()
	eq(t, "INBOX", e.subjects("INBOX"), []string{"Not spam"})
	eq(t, "Spam", e.subjects(gSpam), nil)
	if e.id("Not spam") != id {
		t.Error("restoring from Spam replaced the message row")
	}
}

func TestGmailUIDValidityChange(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	g.add(gAll, "One", 0, `\Inbox`)
	g.add(gAll, "Two", 0, "Work")
	e.pass()
	one, two := e.id("One"), e.id("Two")

	f := g.folders[gAll]
	f.validity, f.next = 8, 1
	for _, m := range g.in(gAll) {
		g.place(m, gAll)
	}
	e.pass()
	if e.id("One") != one || e.id("Two") != two {
		t.Error("a new UIDVALIDITY should re-attach messages by X-GM-MSGID")
	}
	eq(t, "INBOX", e.subjects("INBOX"), []string{"One"})
	eq(t, "Work", e.subjects("Work"), []string{"Two"})
}

// TestGmailModelRefusesUnmodeled keeps the model honest: a command it
// does not model fails instead of passing silently.
func TestGmailModelRefusesUnmodeled(t *testing.T) {
	g := newGmailModel()
	if _, err := g.Select(t.Context(), "Nonexistent"); err == nil {
		t.Error("selecting a folder Gmail does not have should fail")
	}
	g.add(gAll, "x", 0, "Work")
	for _, from := range []string{gAll, "Work"} {
		if _, err := g.Select(t.Context(), from); err != nil {
			t.Fatal(err)
		}
		uids, _ := g.UIDsSince(t.Context(), time.Time{})
		if _, err := g.Move(t.Context(), uids, "INBOX"); err == nil {
			t.Errorf("moving from %s to a label folder should fail in the model", from)
		}
	}
}

// replay sends the queued actions to the model.
func (e *gmailEnv) replay() []string {
	e.t.Helper()
	e.g.log = nil
	if err := e.a.replay(e.t.Context(), e.g); err != nil {
		e.t.Fatal(err)
	}
	e.invariants()
	return e.g.log
}

func (e *gmailEnv) move(ids []int64, from, to string) {
	e.t.Helper()
	if err := e.a.m.Move(e.t.Context(), ids, e.mbs[from], e.mbs[to]); err != nil {
		e.t.Fatal(err)
	}
}

func (g *gmailModel) find(subject string) *gmMsg {
	for _, m := range g.msgs {
		if m.subject == subject {
			return m
		}
	}
	return nil
}

func sorted(l []string) []string {
	out := slices.Clone(l)
	slices.Sort(out)
	return out
}

func TestGmailArchiveAndMoveBetweenLabels(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	g.add(gAll, "A", 0, `\Inbox`, "Work")
	g.add(gAll, "B", 0, `\Inbox`)
	e.pass()
	a, b := e.id("A"), e.id("B")
	e.drain()

	// Archive A from INBOX: it keeps Work. Move B from INBOX to Work.
	e.move([]int64{a}, "INBOX", gAll)
	e.move([]int64{b}, "INBOX", "Work")
	eq(t, "INBOX at once", e.subjects("INBOX"), nil)
	eq(t, "Work at once", e.subjects("Work"), []string{"A", "B"})
	eq(t, "All Mail at once", e.subjects(gAll), []string{"A", "B"})
	eq(t, "mailboxes announced", e.changedMailboxes(e.drain()), []string{"INBOX", "Work"})

	// A pass before the replay leaves the local change alone.
	e.pass()
	eq(t, "INBOX before the replay", e.subjects("INBOX"), nil)

	eq(t, "replay", e.replay(), []string{
		"SELECT " + gAll, "FETCH changes [1] since 0", `STORE [1] +labels [] -labels [\Inbox]`,
		"SELECT " + gAll, "FETCH changes [2] since 0", `STORE [2] +labels [Work] -labels [\Inbox]`,
	})
	eq(t, "A's labels", sorted(g.find("A").labels), []string{"Work"})
	eq(t, "B's labels", sorted(g.find("B").labels), []string{"Work"})
	e.pass()
	eq(t, "INBOX after", e.subjects("INBOX"), nil)
	eq(t, "Work after", e.subjects("Work"), []string{"A", "B"})

	// Without a source, a message leaves INBOX if it is there: A is not,
	// so moving it to INBOX only adds the label; C is, so moving it to Work
	// takes it out of INBOX.
	g.add(gAll, "C", 0, `\Inbox`)
	e.pass()
	c := e.id("C")
	if err := e.a.m.Move(t.Context(), []int64{a}, 0, e.mbs["INBOX"]); err != nil {
		t.Fatal(err)
	}
	if err := e.a.m.Move(t.Context(), []int64{c}, 0, e.mbs["Work"]); err != nil {
		t.Fatal(err)
	}
	e.replay()
	eq(t, "A's labels after a move without a source", sorted(g.find("A").labels), []string{"Work", `\Inbox`})
	eq(t, "C's labels after a move without a source", sorted(g.find("C").labels), []string{"Work"})
}

func TestGmailDeleteMovesToTrashThenExpunges(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	g.add(gAll, "Doomed", 0, `\Inbox`, "Work")
	e.pass()
	id := e.id("Doomed")

	if err := e.a.m.Delete(t.Context(), []int64{id}); err != nil {
		t.Fatal(err)
	}
	eq(t, "INBOX", e.subjects("INBOX"), nil)
	eq(t, "Work", e.subjects("Work"), nil)
	eq(t, "Trash", e.subjects(gTrash), []string{"Doomed"})
	eq(t, "replay", e.replay(), []string{"SELECT " + gAll, "FETCH changes [1] since 0", "MOVE [1] " + gTrash})
	if m := g.find("Doomed"); m.folder != gTrash {
		t.Fatalf("on the server the message is in %s", m.folder)
	}
	e.pass()
	if e.id("Doomed") != id {
		t.Error("the trashed message was stored again")
	}
	for _, ev := range e.drain() {
		if r, ok := ev.(api.MessageRemoved); ok {
			t.Errorf("message.removed %v for a message moved to Trash", r.IDs)
		}
	}

	// Deleting in Trash deletes it from the server.
	if err := e.a.m.Delete(t.Context(), []int64{id}); err != nil {
		t.Fatal(err)
	}
	eq(t, "replay in Trash", e.replay(), []string{"SELECT " + gTrash, "FETCH changes [1] since 0", `STORE [1] +flags [\Deleted] -flags []`, "EXPUNGE [1]"})
	if g.find("Doomed") != nil {
		t.Error("the message is still on the server")
	}
	e.pass()
	if n := e.count(`SELECT COUNT(*) FROM messages`); n != 0 {
		t.Errorf("%d messages stored after the delete", n)
	}
}

func TestGmailJunkAndBack(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	g.add(gAll, "Offer", 0, `\Inbox`)
	e.pass()
	id := e.id("Offer")

	e.move([]int64{id}, "INBOX", gSpam)
	eq(t, "INBOX", e.subjects("INBOX"), nil)
	eq(t, "Spam", e.subjects(gSpam), []string{"Offer"})
	eq(t, "replay to Spam", e.replay(), []string{"SELECT " + gAll, "FETCH changes [1] since 0", "MOVE [1] " + gSpam})
	e.pass()

	// Not junk: back to INBOX. Gmail returns it to All Mail with \Inbox.
	e.move([]int64{id}, gSpam, "INBOX")
	eq(t, "INBOX at once", e.subjects("INBOX"), []string{"Offer"})
	eq(t, "Spam at once", e.subjects(gSpam), nil)
	eq(t, "replay to INBOX", e.replay(), []string{"SELECT " + gSpam, "FETCH changes [1] since 0", "MOVE [1] INBOX"})
	if n := e.count(`SELECT COUNT(*) FROM message_mailbox WHERE pending = 1`); n != 0 {
		t.Errorf("%d memberships still pending after the replay", n)
	}
	e.pass()
	eq(t, "INBOX after", e.subjects("INBOX"), []string{"Offer"})
	eq(t, "All Mail after", e.subjects(gAll), []string{"Offer"})
	if e.id("Offer") != id {
		t.Error("the message came back as a new row")
	}
}

func TestGmailStarFollowsFlag(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	g.add(gAll, "Star me", 0, `\Inbox`)
	e.pass()
	id := e.id("Star me")
	e.drain()

	if err := e.a.m.SetFlags(t.Context(), []int64{id}, store.FlagChange{Flagged: new(true)}); err != nil {
		t.Fatal(err)
	}
	eq(t, "Starred at once", e.subjects("[Gmail]/Starred"), []string{"Star me"})
	if !slices.Contains(e.changedMailboxes(e.drain()), "[Gmail]/Starred") {
		t.Error("Starred's counts changed without mailbox.changed")
	}
	e.replay()
	if m := g.find("Star me"); !slices.Contains(m.labels, `\Starred`) {
		t.Errorf("server labels = %q", m.labels)
	}
	e.pass()
	eq(t, "Starred after", e.subjects("[Gmail]/Starred"), []string{"Star me"})

	if err := e.a.m.SetFlags(t.Context(), []int64{id}, store.FlagChange{Flagged: new(false)}); err != nil {
		t.Fatal(err)
	}
	eq(t, "Starred after unflagging", e.subjects("[Gmail]/Starred"), nil)
}

func TestGmailRefusedLabelEditIsUndone(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	g.add(gAll, "Stuck", 0, `\Inbox`)
	e.pass()
	id := e.id("Stuck")

	e.move([]int64{id}, "INBOX", "Work")
	g.refuse = map[string]bool{"STORE labels": true}
	e.replay()
	e.expectRefusal()
	e.pass()
	eq(t, "INBOX after the refusal", e.subjects("INBOX"), []string{"Stuck"})
	eq(t, "Work after the refusal", e.subjects("Work"), nil)
}

func TestGmailRefusedTrashIsUndone(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	g.add(gAll, "Keep", 0, `\Inbox`, "Work")
	e.pass()
	id := e.id("Keep")

	if err := e.a.m.Delete(t.Context(), []int64{id}); err != nil {
		t.Fatal(err)
	}
	g.refuse = map[string]bool{"MOVE": true}
	e.replay()
	e.pass()
	eq(t, "Trash after the refusal", e.subjects(gTrash), nil)
	eq(t, "INBOX after the refusal", e.subjects("INBOX"), []string{"Keep"})
	eq(t, "Work after the refusal", e.subjects("Work"), []string{"Keep"})
}

func TestGmailVerify(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	a := g.add(gAll, "A", 0, `\Inbox`, "Work")
	b := g.add(gAll, "B", 0, `\Inbox`)
	c := g.add(gAll, "C", 0, `\Inbox`)
	g.add(gTrash, "T", 0)
	e.pass()
	checks, err := e.a.m.verify(t.Context(), g, e.a.acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, ch := range checks {
		paths = append(paths, ch.Path)
		if !ch.OK() {
			t.Errorf("%s after a clean pass: %+v", ch.Path, ch)
		}
	}
	eq(t, "checked folders", sorted(paths), []string{gAll, gSpam, gTrash})

	// Not differences: A changed in the web UI after the pass, new mail
	// arrived, and C waits for a queued move to Work. A difference: B's
	// INBOX label was lost locally by a bug.
	g.label(a, nil, []string{"Work"})
	g.add(gAll, "New", 0, `\Inbox`)
	e.move([]int64{e.id(c.subject)}, "INBOX", "Work")
	bID := e.id(b.subject)
	e.query(func(tx *store.Tx) error {
		_, err := tx.EditGmailLabels(t.Context(), bID, nil, []int64{e.mbs["INBOX"]})
		return err
	})
	checks, err = e.a.m.verify(t.Context(), g, e.a.acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range checks {
		want := 0
		if ch.Path == gAll {
			want = 1
		}
		if ch.MissingLocally != nil || ch.MissingOnServer != nil || ch.FlagDiffs != 0 || ch.LabelDiffs != want {
			t.Errorf("%s = %+v, want only %d label differences", ch.Path, ch, want)
		}
	}

	// More bugs: B marked read locally only, T lost from the store, and a
	// copy of X kept locally after the server expunged it.
	x := g.add(gTrash, "X", 0)
	e.pass()
	tUID := g.find("T").uid
	e.query(func(tx *store.Tx) error {
		if _, err := tx.ExecContext(t.Context(), `UPDATE messages SET seen = 1 WHERE id = ?`, bID); err != nil {
			return err
		}
		_, err := tx.ExecContext(t.Context(), `DELETE FROM message_mailbox WHERE mailbox_id = ? AND uid = ?`, e.mbs[gTrash], tUID)
		return err
	})
	g.msgs = slices.DeleteFunc(g.msgs, func(m *gmMsg) bool { return m == x })
	checks, err = e.a.m.verify(t.Context(), g, e.a.acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range checks {
		switch ch.Path {
		case gAll:
			if ch.FlagDiffs != 1 {
				t.Errorf("All Mail = %+v, want one flag difference", ch)
			}
		case gTrash:
			if !slices.Equal(ch.MissingLocally, []uint32{tUID}) || !slices.Equal(ch.MissingOnServer, []uint32{x.uid}) {
				t.Errorf("Trash = %+v, want T missing here and X missing on the server", ch)
			}
		}
	}
}

func TestGmailAnnouncesNewInboxMail(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	var announced [][]notify.Mail
	e.a.m.cfg.Announce = func(_ context.Context, _ int64, mail []notify.Mail) error {
		announced = append(announced, mail)
		return nil
	}
	e.a.acct.Notify = true
	g.add(gAll, "Old", 0, `\Inbox`)
	e.pass()
	e.a.announceNew(t.Context())
	if len(announced) != 0 {
		t.Fatalf("the first sync announced %+v", announced)
	}

	g.add(gAll, "New", 0, `\Inbox`)
	g.add(gAll, "Filtered", 0, "Work")
	seen := g.add(gAll, "Read on the phone", 0, `\Inbox`)
	seen.flags = []string{`\Seen`}
	g.add(gSpam, "Spam", 0)
	e.pass()
	e.a.announceNew(t.Context())
	if len(announced) != 1 || len(announced[0]) != 1 || announced[0][0].Subject != "New" {
		t.Errorf("announced %+v, want only New", announced)
	}
}

// Polling notices changes made in Gmail's web UI even when IDLE on All
// Mail reports nothing, and costs three STATUS commands when nothing moved.
func TestGmailPollFindsWebChanges(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	m := g.add(gAll, "Welcome", 0, `\Inbox`)
	e.pass()
	mailboxes, err := e.db.ListMailboxes(t.Context(), e.a.acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	poll := func() []string {
		t.Helper()
		g.log = nil
		if err := e.a.gmailPoll(t.Context(), g, mailboxes); err != nil {
			t.Fatal(err)
		}
		return g.log
	}
	eq(t, "an idle poll", poll(), []string{"STATUS " + gAll, "STATUS " + gSpam, "STATUS " + gTrash})

	g.label(m, []string{"Work"}, nil)
	log := poll()
	if !slices.Contains(log, "SELECT "+gAll) {
		t.Errorf("a web label change did not start a pass: %q", log)
	}
	eq(t, "Work", e.subjects("Work"), []string{"Welcome"})
}

// window sets the account's sync window, in the store and in the actor.
func (e *gmailEnv) window(days int) {
	e.t.Helper()
	e.query(func(tx *store.Tx) error {
		_, err := tx.UpdateAccount(e.t.Context(), e.a.acct.ID, store.AccountUpdate{SyncDays: &days})
		return err
	})
	e.a.acct.SyncDays = days
}

// The sync window on Gmail (ADR-0016): each synced folder is searched
// SINCE the window's first day, so mail that arrived before it is not
// stored, and verify compares the same window. A narrower window drops a
// message from the store, labels and all.
func TestGmailWindow(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	old := g.add(gAll, "Old", 0, `\Inbox`, "Work")
	old.arrived = time.Now().AddDate(-2, 0, 0)
	month := g.add(gAll, "Last month", 0, `\Inbox`)
	month.arrived = time.Now().AddDate(0, 0, -30)
	g.add(gAll, "Today", 0, `\Inbox`)
	e.window(365)
	log := e.pass()
	since := "UID SEARCH SINCE " + windowAt(365, time.Now()).Format("2-Jan-2006")
	if !slices.Contains(log, since) {
		t.Errorf("the pass did not search the window: %q", log)
	}
	eq(t, "INBOX", e.subjects("INBOX"), []string{"Last month", "Today"})
	eq(t, "Work", e.subjects("Work"), []string{})
	checks, err := e.a.m.verify(t.Context(), g, e.a.acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range checks {
		if !ch.OK() {
			t.Errorf("%s with a window: %+v", ch.Path, ch)
		}
	}

	e.window(7)
	e.pass()
	eq(t, "INBOX after narrowing", e.subjects("INBOX"), []string{"Today"})
	if n := e.count(`SELECT COUNT(*) FROM messages`); n != 1 {
		t.Errorf("%d messages stored, want only today's", n)
	}
}

// A pass searches the server when it must: first, when messages arrived
// or left, and when the window's first day moved (or, with no window,
// when the store's count differs from the server's).
func TestMustSearch(t *testing.T) {
	last := time.Date(2026, 10, 8, 23, 0, 0, 0, time.UTC)
	st := store.SyncState{UIDNext: 10, ServerCount: 5, LastSyncAt: last}
	sel := imapx.Selected{UIDNext: 10, Messages: 5}
	a := &actor{acct: store.Account{SyncDays: 30}}
	for _, c := range []struct {
		what   string
		ok     bool
		sel    imapx.Selected
		stored int
		now    time.Time
		want   bool
	}{
		{"first pass", false, sel, 3, last, true},
		{"nothing moved, same day", true, sel, 3, last.Add(30 * time.Minute), false},
		{"the window's first day moved", true, sel, 3, last.Add(2 * time.Hour), true},
		{"new mail", true, imapx.Selected{UIDNext: 11, Messages: 6}, 3, last, true},
		{"mail left", true, imapx.Selected{UIDNext: 10, Messages: 4}, 3, last, true},
	} {
		if got := a.mustSearch(c.ok, st, c.sel, c.stored, c.now); got != c.want {
			t.Errorf("%s: mustSearch = %v, want %v", c.what, got, c.want)
		}
	}
	a.acct.SyncDays = 0
	if !a.mustSearch(true, st, sel, 3, last) || a.mustSearch(true, st, sel, 5, last.Add(48*time.Hour)) {
		t.Error("without a window, a pass must search when the counts differ, and only then")
	}
}

func TestGmailCopyAddsTheLabel(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	g.add(gAll, "A", 0, `\Inbox`)
	g.add(gAll, "B", 0, "Work")
	g.add(gSpam, "Junk", 0)
	e.pass()
	a, b, junk := e.id("A"), e.id("B"), e.id("Junk")
	e.drain()

	// A gains Work and keeps INBOX; B is already there; Junk is in no label.
	if err := e.a.m.Copy(t.Context(), []int64{a, b, junk}, e.mbs["Work"]); err != nil {
		t.Fatal(err)
	}
	eq(t, "INBOX at once", e.subjects("INBOX"), []string{"A"})
	eq(t, "Work at once", e.subjects("Work"), []string{"A", "B"})
	eq(t, "Spam at once", e.subjects(gSpam), []string{"Junk"})
	eq(t, "mailboxes announced", e.changedMailboxes(e.drain()), []string{"Work"})
	eq(t, "replay", e.replay(), []string{"SELECT " + gAll, "FETCH changes [1] since 0", `STORE [1] +labels [Work] -labels []`})
	eq(t, "A's labels", sorted(g.find("A").labels), []string{"Work", `\Inbox`})
	e.pass()
	eq(t, "Work after", e.subjects("Work"), []string{"A", "B"})

	for _, to := range []string{gSpam, gTrash, gAll, "[Gmail]/Starred"} {
		if err := e.a.m.Copy(t.Context(), []int64{a}, e.mbs[to]); !errors.Is(err, ErrInvalid) {
			t.Errorf("copy into %s = %v, want ErrInvalid", to, err)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM pending_ops`); n != 0 {
		t.Errorf("%d operations left", n)
	}
}

// gmailCopyIn adds a message with the copy's exact Message-ID and tag.
func gmailCopyIn(t *testing.T, env *gmailEnv, folder, subject, msgid, tag string) *gmMsg {
	t.Helper()
	m := env.g.add(folder, subject, 0)
	m.messageID, m.copyTag = msgid, tag
	return m
}

// noCopyUID is a Gmail connection whose MOVE sends no COPYUID response data,
// as a server without UIDPLUS does; the message still moves.
type noCopyUID struct{ *gmailModel }

func (c noCopyUID) Move(ctx context.Context, uids []uint32, dest string) (map[uint32]uint32, error) {
	if _, err := c.gmailModel.Move(ctx, uids, dest); err != nil {
		return nil, err
	}
	return nil, nil
}

// renumberTrash is a Gmail connection that renumbers Trash right after the
// MOVE: a new UIDVALIDITY, the moved copy under a new UID, and another
// message at the UID the MOVE reported.
type renumberTrash struct {
	*gmailModel
	renumbered bool
}

func (c *renumberTrash) Move(ctx context.Context, uids []uint32, dest string) (map[uint32]uint32, error) {
	out, err := c.gmailModel.Move(ctx, uids, dest)
	if err != nil || c.renumbered || len(out) == 0 {
		return out, err
	}
	c.renumbered = true
	var moved []*gmMsg
	for _, uid := range out {
		for _, m := range c.in(gTrash) {
			if c.uidIn(m, gTrash) == uid {
				moved = append(moved, m)
			}
		}
	}
	f := c.folders[gTrash]
	f.validity++
	f.next = 1
	c.add(gTrash, "Other", 0) // now at the destination UID the MOVE reported
	for _, m := range moved {
		m.uid = f.next
		f.next++
		c.touch(m)
	}
	return out, nil
}

// goneSourceConn answers its source path with NO [NONEXISTENT], as a folder
// deleted on the server does.
type goneSourceConn struct {
	*gmailModel
	path string
}

func (c goneSourceConn) Select(ctx context.Context, path string) (imapx.Selected, error) {
	if path == c.path {
		return imapx.Selected{}, &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeNonExistent,
			Text: "no such folder"}
	}
	return c.gmailModel.Select(ctx, path)
}

// restartedActor is a newly built actor that holds only what the store kept:
// the persisted op and the account's mailboxes.
func restartedActor(env *gmailEnv) *actor {
	return &actor{m: env.a.m, acct: env.a.acct, gmail: true, unsaved: map[int64]time.Time{}}
}

func TestGmailCopyDeleteRenumberedTrashKeepsOtherMail(t *testing.T) {
	env := newGmailEnv(t)
	m := gmailCopyIn(t, env, gAll, "draft", "draft@x", "tag")
	queueOn(t, env, gAll, env.g.uidIn(m, gAll), "draft@x", "tag")

	if err := env.a.replay(t.Context(), &renumberTrash{gmailModel: env.g}); err != nil {
		t.Fatal(err)
	}
	// Trash was renumbered after the MOVE, so the destination UID now names
	// an unrelated message. It is still there.
	other := env.g.find("Other")
	if other == nil || other.folder != gTrash {
		t.Fatalf("the unrelated message in Trash = %+v, want it kept", other)
	}
	if env.g.find("draft") != nil {
		t.Fatal("the proven copy is still on the server")
	}
	// The deletion went by the proof, never by the stale destination UID.
	for _, line := range env.g.log {
		if strings.Contains(line, "STORE [1] ") || strings.Contains(line, "EXPUNGE [1] ") {
			t.Fatalf("a destructive command used the stale destination UID: %q", line)
		}
	}
	for _, line := range env.g.log {
		if strings.HasPrefix(line, "EXPUNGE") {
			return
		}
	}
	t.Fatalf("the proven copy in Trash was not expunged: %v", env.g.log)
}

func TestGmailCopyWithoutCopyUIDIsFoundByTagInTrash(t *testing.T) {
	env := newGmailEnv(t)
	m := gmailCopyIn(t, env, gAll, "draft", "draft@x", "tag")
	env.g.add(gTrash, "Other", 0)
	queueOn(t, env, gAll, env.g.uidIn(m, gAll), "draft@x", "tag")

	if err := env.a.replay(t.Context(), noCopyUID{gmailModel: env.g}); err != nil {
		t.Fatal(err)
	}
	if env.g.find("draft") != nil {
		t.Fatal("the copy without a COPYUID is still in Trash")
	}
	if env.g.find("Other") == nil {
		t.Fatal("an unrelated message in Trash went with it")
	}
	var stored, expunged bool
	for _, line := range env.g.log {
		stored = stored || strings.HasPrefix(line, "STORE")
		expunged = expunged || strings.HasPrefix(line, "EXPUNGE")
	}
	if !stored || !expunged {
		t.Fatalf("commands = %v; want the Trash proof, STORE and EXPUNGE", env.g.log)
	}
}

func TestGmailMoveLostAcrossRestartIsFinishedInTrash(t *testing.T) {
	for _, tc := range []struct {
		name string
		conn func(*gmailEnv) conn
	}{
		{"source empty", func(e *gmailEnv) conn { return e.g }},
		{"source no such mailbox", func(e *gmailEnv) conn { return goneSourceConn{gmailModel: e.g, path: gAll} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newGmailEnv(t)
			// The server already moved the copy; the op is all maild kept.
			gmailCopyIn(t, env, gTrash, "draft", "draft@x", "tag")
			env.g.add(gTrash, "Other", 0)
			queueOn(t, env, gAll, 1, "draft@x", "tag")

			if err := restartedActor(env).replay(t.Context(), tc.conn(env)); err != nil {
				t.Fatal(err)
			}
			if env.g.find("draft") != nil {
				t.Fatal("the copy the MOVE left in Trash is still there")
			}
			if env.g.find("Other") == nil {
				t.Fatal("an unrelated message in Trash went with it")
			}
			if n := env.count(`SELECT COUNT(*) FROM pending_ops`); n != 0 {
				t.Fatalf("%d operations are still queued", n)
			}
		})
	}
}

func TestGmailSourceEmptyAndTrashEmptySettles(t *testing.T) {
	env := newGmailEnv(t)
	queueOn(t, env, gAll, 1, "draft@x", "tag")

	if err := env.a.replay(t.Context(), env.g); err != nil {
		t.Fatal(err)
	}
	if n := env.count(`SELECT COUNT(*) FROM pending_ops`); n != 0 {
		t.Fatalf("%d operations are still queued", n)
	}
	for _, line := range env.g.log {
		if strings.HasPrefix(line, "STORE") || strings.HasPrefix(line, "EXPUNGE") {
			t.Fatalf("an empty source and an empty Trash sent %q", line)
		}
	}
}

func TestGmailPartialMoveLeavesNoCopyInTrash(t *testing.T) {
	env := newGmailEnv(t)
	src := gmailCopyIn(t, env, gAll, "draft", "draft@x", "tag")
	// A partial MOVE left one exact copy in Trash before this run.
	gmailCopyIn(t, env, gTrash, "draft duplicate", "draft@x", "tag")
	env.g.add(gTrash, "Other", 0)
	queueOn(t, env, gAll, env.g.uidIn(src, gAll), "draft@x", "tag")

	if err := restartedActor(env).replay(t.Context(), env.g); err != nil {
		t.Fatal(err)
	}
	for _, subject := range []string{"draft", "draft duplicate"} {
		if env.g.find(subject) != nil {
			t.Fatalf("%q is still on the server; every exact copy in Trash must go", subject)
		}
	}
	if env.g.find("Other") == nil {
		t.Fatal("an unrelated message in Trash went with them")
	}
}

func TestGmailUnprovenTrashCandidateIsKeptNotProven(t *testing.T) {
	env := newGmailEnv(t)
	hub := activity.New(nil)
	env.a.m.cfg.Activity = hub
	m := env.g.add(gTrash, "Not the copy", 0)
	m.messageID, m.copyTag = "other@x", "tag" // the tag matches, the Message-ID does not
	queueOn(t, env, gAll, 1, "draft@x", "tag")

	if err := env.a.replay(t.Context(), env.g); err != nil {
		t.Fatal(err)
	}
	if env.g.find("Not the copy") == nil {
		t.Fatal("an unproven copy in Trash was deleted")
	}
	assertKept(t, hub, gTrash, api.DraftCopyKeptReasonNotproven)
}

// TestGmailMixedProvenAndUnprovenCandidateKeepsTheUnprovenOne: Trash holds
// the copy and a message with its tag but another Message-ID. Only the exact
// copy goes, and the unproven candidate is recorded as kept.
func TestGmailMixedProvenAndUnprovenCandidateKeepsTheUnprovenOne(t *testing.T) {
	env := newGmailEnv(t)
	hub := activity.New(nil)
	env.a.m.cfg.Activity = hub
	gmailCopyIn(t, env, gTrash, "draft", "draft@x", "tag")
	other := env.g.add(gTrash, "Not the copy", 0)
	other.messageID, other.copyTag = "other@x", "tag"
	env.g.add(gTrash, "Unrelated", 0)
	queueOn(t, env, gAll, 1, "draft@x", "tag")

	if err := restartedActor(env).replay(t.Context(), env.g); err != nil {
		t.Fatal(err)
	}
	if env.g.find("draft") != nil {
		t.Fatal("the exact copy is still in Trash")
	}
	if env.g.find("Not the copy") == nil || env.g.find("Unrelated") == nil {
		t.Fatal("an unproven or unrelated message in Trash went with the copy")
	}
	assertKept(t, hub, gTrash, api.DraftCopyKeptReasonNotproven)
}

// dropTrashRole hides Trash's role locally, as a pass that has not yet seen
// a listing naming it does.
func dropTrashRole(t *testing.T, env *gmailEnv) {
	t.Helper()
	env.query(func(tx *store.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE mailboxes SET role = 'none' WHERE id = ?`, env.mbs[gTrash])
		return err
	})
}

// restoreTrashRole gives the local Trash its role back, as a later listing
// does.
func restoreTrashRole(t *testing.T, env *gmailEnv) {
	t.Helper()
	env.query(func(tx *store.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE mailboxes SET role = 'trash' WHERE id = ?`, env.mbs[gTrash])
		return err
	})
}

// makeOpsDue clears a deferred op's next_try_at, so the next replay runs it.
func makeOpsDue(t *testing.T, env *gmailEnv) {
	t.Helper()
	env.query(func(tx *store.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE pending_ops SET next_try_at = ?`, store.FormatTime(time.Now()))
		return err
	})
}

// deferredOp returns the account's one queued draft-copy op and checks that
// the replay counted a bounded attempt.
func deferredOp(t *testing.T, env *gmailEnv) store.Op {
	t.Helper()
	ops, err := env.db.QueuedOps(t.Context(), env.a.acct.ID, opRemoveCopy)
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 || ops[0].Attempts == 0 {
		t.Fatalf("queued ops = %+v; want the deferred op with an attempt", ops)
	}
	return ops[0]
}

// TestGmailMissingTrashRoleDefersBeforeSettling is the review round 2
// regression: a pass that does not know Trash's role must defer the op, not
// settle it after a failed role lookup, so a later op still replays and the
// copy in Trash is finished once the role is known.
func TestGmailMissingTrashRoleDefersBeforeSettling(t *testing.T) {
	env := newGmailEnv(t)
	// The server already moved the copy to Trash; the op is all maild kept,
	// and this pass has not yet learned which local folder is Trash.
	gmailCopyIn(t, env, gTrash, "draft", "draft@x", "tag")
	env.g.add(gTrash, "Unrelated", 0)
	queueOn(t, env, gAll, 1, "draft@x", "tag")
	// A later op has no tag, so it settles without a server command and must
	// not be blocked by the deferral of the one before it.
	if err := env.db.Tx(t.Context(), func(tx *store.Tx) error {
		return QueueRemoveDraftCopy(t.Context(), tx, env.a.acct.ID, store.DraftCopy{Path: gAll, UID: 2, MessageID: "later@x"})
	}); err != nil {
		t.Fatal(err)
	}
	dropTrashRole(t, env)

	if err := restartedActor(env).replay(t.Context(), env.g); err != nil {
		t.Fatal(err)
	}
	deferredOp(t, env)
	for _, line := range env.g.log {
		if strings.HasPrefix(line, "STORE") || strings.HasPrefix(line, "EXPUNGE") || strings.HasPrefix(line, "MOVE") {
			t.Fatalf("an op without a known Trash role sent %q", line)
		}
	}
	ops, err := env.db.QueuedOps(t.Context(), env.a.acct.ID, opRemoveCopy)
	if err != nil {
		t.Fatal(err)
	}
	var later struct {
		Tag string `json:"tag"`
	}
	if err := json.Unmarshal(ops[0].Payload, &later); err != nil {
		t.Fatal(err)
	}
	if later.Tag == "" {
		t.Fatal("the later untagged op did not replay past the deferral")
	}
	if env.g.find("draft") == nil {
		t.Fatal("the copy in Trash went before the Trash role was known")
	}

	// A listing names Trash, and the deferred op is due again.
	restoreTrashRole(t, env)
	makeOpsDue(t, env)
	if err := restartedActor(env).replay(t.Context(), env.g); err != nil {
		t.Fatal(err)
	}
	if env.g.find("draft") != nil {
		t.Fatal("the copy in Trash is still there after the role was known")
	}
	if env.g.find("Unrelated") == nil {
		t.Fatal("an unrelated message in Trash went with the copy")
	}
	if n := env.count(`SELECT COUNT(*) FROM pending_ops`); n != 0 {
		t.Fatalf("%d operations are still queued", n)
	}
}

// TestGmailOldOpWithoutTrashRoleIsKeptNotProven: the 7-day limit still
// settles an op whose Trash role is unknown, recording it as kept.
func TestGmailOldOpWithoutTrashRoleIsKeptNotProven(t *testing.T) {
	env := newGmailEnv(t)
	hub := activity.New(nil)
	env.a.m.cfg.Activity = hub
	gmailCopyIn(t, env, gTrash, "draft", "draft@x", "tag")
	queueOn(t, env, gAll, 1, "draft@x", "tag")
	env.query(func(tx *store.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE pending_ops SET created_at = ?`, store.FormatTime(time.Now().Add(-8*24*time.Hour)))
		return err
	})
	dropTrashRole(t, env)

	if err := restartedActor(env).replay(t.Context(), env.g); err != nil {
		t.Fatal(err)
	}
	if n := env.count(`SELECT COUNT(*) FROM pending_ops`); n != 0 {
		t.Fatalf("%d operations are still queued", n)
	}
	if env.g.find("draft") == nil {
		t.Fatal("an 8-day-old op deleted the copy in Trash")
	}
	assertKept(t, hub, gAll, api.DraftCopyKeptReasonNotproven)
}

// trashRefusal makes one command in Trash fail as Gmail answers a NO.
type trashRefusal struct {
	*gmailModel
	selectErr  error
	storeErr   error
	expungeErr error
}

func (c trashRefusal) Select(ctx context.Context, path string) (imapx.Selected, error) {
	if path == gTrash && c.selectErr != nil {
		return imapx.Selected{}, c.selectErr
	}
	return c.gmailModel.Select(ctx, path)
}

func (c trashRefusal) StoreFlags(ctx context.Context, uids []uint32, add, remove []string) error {
	if c.storeErr != nil {
		return c.storeErr
	}
	return c.gmailModel.StoreFlags(ctx, uids, add, remove)
}

func (c trashRefusal) Expunge(ctx context.Context, uids []uint32) error {
	if c.expungeErr != nil {
		return c.expungeErr
	}
	return c.gmailModel.Expunge(ctx, uids)
}

// TestGmailTrashRefusalsDefer: a NO from Trash's SELECT, STORE or UID
// EXPUNGE keeps the op queued with a bounded attempt and deletes nothing.
func TestGmailTrashRefusalsDefer(t *testing.T) {
	for _, tc := range []struct {
		name     string
		refusal  trashRefusal
		wantKind string
	}{
		{"select", trashRefusal{selectErr: &imap.Error{Type: imap.StatusResponseTypeNo, Text: "no trash"}}, "SELECT"},
		{"store", trashRefusal{storeErr: &imap.Error{Type: imap.StatusResponseTypeNo, Text: "no store"}}, "STORE"},
		{"expunge", trashRefusal{expungeErr: &imap.Error{Type: imap.StatusResponseTypeNo, Text: "no expunge"}}, "EXPUNGE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newGmailEnv(t)
			gmailCopyIn(t, env, gTrash, "draft", "draft@x", "tag")
			queueOn(t, env, gAll, 1, "draft@x", "tag")
			cmd := tc.refusal
			cmd.gmailModel = env.g

			if err := restartedActor(env).replay(t.Context(), cmd); err != nil {
				t.Fatal(err)
			}
			deferredOp(t, env)
			if env.g.find("draft") == nil {
				t.Fatalf("the %s NO deleted the copy in Trash", tc.wantKind)
			}
			if tc.wantKind == "SELECT" {
				for _, line := range env.g.log {
					if strings.HasPrefix(line, "STORE") || strings.HasPrefix(line, "EXPUNGE") {
						t.Fatalf("a Trash SELECT NO sent %q", line)
					}
				}
			}
			if tc.wantKind == "STORE" {
				for _, line := range env.g.log {
					if strings.HasPrefix(line, "EXPUNGE") {
						t.Fatalf("a Trash STORE NO sent %q", line)
					}
				}
			}
		})
	}
}

// queuedCopyOp returns the account's one queued draft-copy op.
func queuedCopyOp(t *testing.T, env *gmailEnv) store.Op {
	t.Helper()
	ops, err := env.db.QueuedOps(t.Context(), env.a.acct.ID, opRemoveCopy)
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 {
		t.Fatalf("queued ops = %+v; want exactly one", ops)
	}
	return ops[0]
}

// assertCopyOpDeferred checks that the refused op is still the same queued op,
// counted once, with its retry in the future. A deferral may not replace it,
// settle it or drop it.
func assertCopyOpDeferred(t *testing.T, env *gmailEnv, wantID int64) {
	t.Helper()
	op := queuedCopyOp(t, env)
	if op.ID != wantID {
		t.Fatalf("queued op id = %d; want the deferred op %d", op.ID, wantID)
	}
	if op.Attempts != 1 {
		t.Fatalf("deferred op attempts = %d; want 1", op.Attempts)
	}
	var next string
	env.query(func(tx *store.Tx) error {
		return tx.QueryRowContext(t.Context(), `SELECT next_try_at FROM pending_ops WHERE id = ?`, op.ID).Scan(&next)
	})
	at, err := store.ParseTime(next)
	if err != nil {
		t.Fatal(err)
	}
	if at.Before(time.Now().Add(30 * time.Second)) {
		t.Fatalf("next_try_at = %v; want a future retry", at)
	}
}

// assertNoDeleteCommand checks a refusal sent no destructive command.
func assertNoDeleteCommand(t *testing.T, log []string) {
	t.Helper()
	for _, line := range log {
		if strings.HasPrefix(line, "STORE") || strings.HasPrefix(line, "EXPUNGE") {
			t.Fatalf("a refusal sent %q", line)
		}
	}
}

// TestGmailTrashTagSearchRefusalDefers: a NO to the tag SEARCH in Trash keeps
// the same op queued with one attempt and a future retry, and neither deletes
// the copy nor sends STORE or EXPUNGE.
func TestGmailTrashTagSearchRefusalDefers(t *testing.T) {
	env := newGmailEnv(t)
	// The copy is already in Trash: the run's only proof commands are the
	// source's (empty) search and Trash's tag SEARCH.
	gmailCopyIn(t, env, gTrash, "draft", "draft@x", "tag")
	env.g.add(gTrash, "Unrelated", 0)
	queueOn(t, env, gAll, 1, "draft@x", "tag")
	id := queuedCopyOp(t, env).ID
	env.g.refuse["SEARCH copy tag in Trash"] = true

	if err := restartedActor(env).replay(t.Context(), env.g); err != nil {
		t.Fatal(err)
	}
	assertCopyOpDeferred(t, env, id)
	assertNoDeleteCommand(t, env.g.log)
	if env.g.find("draft") == nil {
		t.Fatal("a refused Trash tag SEARCH deleted the copy")
	}
	if env.g.find("Unrelated") == nil {
		t.Fatal("a refused Trash tag SEARCH deleted unrelated mail")
	}
}

// TestGmailTrashHeaderFetchRefusalDefers: the same holds when Trash's header
// FETCH of the destination UIDs is refused after the MOVE. The source's own
// proof still runs, so this exercises the first, destination-UID FETCH in
// finishGmailTrash alone; the tag-results FETCH has its own guard in
// TestGmailTrashTagResultsHeaderFetchRefusalDefers.
func TestGmailTrashHeaderFetchRefusalDefers(t *testing.T) {
	env := newGmailEnv(t)
	m := gmailCopyIn(t, env, gAll, "draft", "draft@x", "tag")
	queueOn(t, env, gAll, env.g.uidIn(m, gAll), "draft@x", "tag")
	id := queuedCopyOp(t, env).ID
	env.g.refuse["FETCH copy headers in Trash"] = true

	if err := restartedActor(env).replay(t.Context(), env.g); err != nil {
		t.Fatal(err)
	}
	assertCopyOpDeferred(t, env, id)
	assertNoDeleteCommand(t, env.g.log)
	if env.g.find("draft") == nil {
		t.Fatal("a refused Trash header FETCH deleted the copy")
	}
}

// TestGmailTrashTagResultsHeaderFetchRefusalDefers: the tag SEARCH in Trash
// succeeds and the header FETCH of its results is refused. This is the second
// FETCH in finishGmailTrash, after the destination-UID one, which a lost MOVE
// leaves empty. The op keeps its identity, counts one attempt and retries
// later; the tagged copy and unrelated mail both survive in Trash, with no
// STORE or EXPUNGE.
func TestGmailTrashTagResultsHeaderFetchRefusalDefers(t *testing.T) {
	env := newGmailEnv(t)
	// The copy is only in Trash, so the source has no destination UIDs to
	// fetch: the tag search's results are the FETCH this run refuses.
	gmailCopyIn(t, env, gTrash, "draft", "draft@x", "tag")
	env.g.add(gTrash, "Unrelated", 0)
	queueOn(t, env, gAll, 1, "draft@x", "tag")
	id := queuedCopyOp(t, env).ID
	env.g.refuse["FETCH copy headers after tag search in Trash"] = true

	if err := restartedActor(env).replay(t.Context(), env.g); err != nil {
		t.Fatal(err)
	}
	assertCopyOpDeferred(t, env, id)
	assertNoDeleteCommand(t, env.g.log)
	if env.g.find("draft") == nil {
		t.Fatal("a refused tag-results header FETCH deleted the tagged copy")
	}
	if env.g.find("Unrelated") == nil {
		t.Fatal("a refused tag-results header FETCH deleted unrelated mail")
	}
}

// nonExistentTrash answers Trash's SELECT with NO [NONEXISTENT], as a folder
// deleted on the server does.
type nonExistentTrash struct{ *gmailModel }

func (c nonExistentTrash) Select(ctx context.Context, path string) (imapx.Selected, error) {
	if path == gTrash {
		return imapx.Selected{}, &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeNonExistent,
			Text: "no such folder"}
	}
	return c.gmailModel.Select(ctx, path)
}

// TestGmailTrashSelectNonexistentSettles: NO [NONEXISTENT] on Trash's SELECT
// is final, unlike an ordinary NO: the op settles, no deferred retry is left,
// and no destructive command goes out. The ordinary NO stays covered by
// TestGmailTrashRefusalsDefer.
func TestGmailTrashSelectNonexistentSettles(t *testing.T) {
	env := newGmailEnv(t)
	hub := activity.New(nil)
	env.a.m.cfg.Activity = hub
	gmailCopyIn(t, env, gTrash, "draft", "draft@x", "tag")
	queueOn(t, env, gAll, 1, "draft@x", "tag")

	if err := restartedActor(env).replay(t.Context(), nonExistentTrash{gmailModel: env.g}); err != nil {
		t.Fatal(err)
	}
	if n := env.count(`SELECT COUNT(*) FROM pending_ops`); n != 0 {
		t.Fatalf("%d operations are still queued; want the op settled", n)
	}
	assertNoDeleteCommand(t, env.g.log)
	if env.g.find("draft") == nil {
		t.Fatal("a missing Trash deleted the copy")
	}
	assertKept(t, hub, gAll, api.DraftCopyKeptReasonNotproven)
}

// TestGmailTrashCleanupKeepsLocalRowOfAnotherUIDValidity: Trash's proof
// selects one UIDVALIDITY, and a local Trash row of another one at the same
// UID is another message, so it survives while the proven remote copy is
// cleaned up. The matching-UIDVALIDITY case below is the removal control.
func TestGmailTrashCleanupKeepsLocalRowOfAnotherUIDValidity(t *testing.T) {
	env := newGmailEnv(t)
	ctx := t.Context()
	m := gmailCopyIn(t, env, gTrash, "draft", "draft@x", "tag")
	trashUID := env.g.uidIn(m, gTrash)
	mb := env.mbs[gTrash]
	seedLocalCopy(t, env, mb, trashUID, "other@x")
	setUIDValidity(t, env, mb, 6) // Trash's selection has 7
	queueOn(t, env, gAll, 1, "draft@x", "tag")

	if err := restartedActor(env).replay(ctx, env.g); err != nil {
		t.Fatal(err)
	}
	if env.g.find("draft") != nil {
		t.Fatal("the proven remote copy was not cleaned up")
	}
	if uids, err := env.db.MailboxUIDs(ctx, mb); err != nil || len(uids) != 1 || uids[0] != trashUID {
		t.Fatalf("local Trash row of another UIDVALIDITY = %v (%v); want UID %d kept", uids, err, trashUID)
	}
}

// TestGmailTrashCleanupRemovesLocalRowOfTheSelectedUIDValidity is the control
// for the guard above: at the selected UIDVALIDITY the local row is the
// proven copy and goes.
func TestGmailTrashCleanupRemovesLocalRowOfTheSelectedUIDValidity(t *testing.T) {
	env := newGmailEnv(t)
	ctx := t.Context()
	m := gmailCopyIn(t, env, gTrash, "draft", "draft@x", "tag")
	trashUID := env.g.uidIn(m, gTrash)
	mb := env.mbs[gTrash]
	seedLocalCopy(t, env, mb, trashUID, "draft@x")
	setUIDValidity(t, env, mb, 7) // Trash's selection has 7
	queueOn(t, env, gAll, 1, "draft@x", "tag")

	if err := restartedActor(env).replay(ctx, env.g); err != nil {
		t.Fatal(err)
	}
	if env.g.find("draft") != nil {
		t.Fatal("the proven remote copy was not cleaned up")
	}
	if uids, err := env.db.MailboxUIDs(ctx, mb); err != nil || len(uids) != 0 {
		t.Fatalf("local Trash row of the selected UIDVALIDITY = %v (%v); want it removed", uids, err)
	}
}

// TestGmailTrashRoleLookupFailurePropagates: a role lookup failure that is not
// store.ErrNotFound is a real error. It propagates unchanged out of the
// replay, and the op stays queued untouched (no settle, defer, undo or
// server command), unlike the missing-role case that defers. The failing
// lookup is the test's own: a renamed table, restored before the retry.
func TestGmailTrashRoleLookupFailurePropagates(t *testing.T) {
	env := newGmailEnv(t)
	ctx := t.Context()
	gmailCopyIn(t, env, gTrash, "draft", "draft@x", "tag")
	queueOn(t, env, gAll, 1, "draft@x", "tag")
	id := queuedCopyOp(t, env).ID
	var queuedNext string
	env.query(func(tx *store.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT next_try_at FROM pending_ops WHERE id = ?`, id).Scan(&queuedNext)
	})
	env.query(func(tx *store.Tx) error {
		_, err := tx.ExecContext(ctx, `ALTER TABLE mailboxes RENAME TO mailboxes_hidden`)
		return err
	})

	err := restartedActor(env).replay(ctx, env.g)
	if err == nil {
		t.Fatal("a real role lookup failure was swallowed")
	}
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, errDraftCopyDeferred) {
		t.Fatalf("role lookup failure = %v; want a propagated store error", err)
	}
	if !strings.Contains(err.Error(), "mailboxes") {
		t.Fatalf("role lookup failure = %v; want the lookup's own error", err)
	}
	if env.g.find("draft") == nil {
		t.Fatal("a role lookup failure deleted the copy")
	}
	assertNoDeleteCommand(t, env.g.log)
	for _, line := range env.g.log {
		if strings.HasPrefix(line, "SELECT") || strings.HasPrefix(line, "MOVE") {
			t.Fatalf("a role lookup failure sent %q", line)
		}
	}

	env.query(func(tx *store.Tx) error {
		_, err := tx.ExecContext(ctx, `ALTER TABLE mailboxes_hidden RENAME TO mailboxes`)
		return err
	})
	op := queuedCopyOp(t, env)
	if op.ID != id || op.Attempts != 0 {
		t.Fatalf("op after the failure = %+v; want op %d untouched", op, id)
	}
	var next string
	env.query(func(tx *store.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT next_try_at FROM pending_ops WHERE id = ?`, id).Scan(&next)
	})
	if next != queuedNext {
		t.Fatalf("op next_try_at = %q; want the untouched %q, not a deferred retry", next, queuedNext)
	}

	// With the lookup working again the same op settles, so the error was the
	// lookup's and not a missing Trash role (that case defers; see
	// TestGmailMissingTrashRoleDefersBeforeSettling).
	if err := restartedActor(env).replay(ctx, env.g); err != nil {
		t.Fatal(err)
	}
	if n := env.count(`SELECT COUNT(*) FROM pending_ops`); n != 0 {
		t.Fatalf("%d operations are still queued after the retry", n)
	}
	if env.g.find("draft") != nil {
		t.Fatal("the copy is still in Trash after the retry")
	}
}

// TestGmailCopyCleanupForgetsTheLocalSourceCopy: the Gmail cleanup proves and
// moves the copy out of its source folder, so the local membership of that
// folder goes at once, and the copy in Trash is deleted by its proof.
func TestGmailCopyCleanupForgetsTheLocalSourceCopy(t *testing.T) {
	env := newGmailEnv(t)
	ctx := t.Context()
	mb := env.mbs[gAll]
	m := gmailCopyIn(t, env, gAll, "draft", "draft@x", "tag")
	uid := env.g.uidIn(m, gAll)
	seedLocalCopy(t, env, mb, uid, "draft@x")
	setUIDValidity(t, env, mb, 5)
	queueOn(t, env, gAll, uid, "draft@x", "tag")
	cmd := &gmailModelWithValidity{gmailModel: env.g, validity: 5}

	if err := env.a.replay(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if uids, err := env.db.MailboxUIDs(ctx, mb); err != nil || len(uids) != 0 {
		t.Fatalf("local source holds %v (%v); want none", uids, err)
	}
	if env.g.find("draft") != nil {
		t.Fatal("the copy is still on the server")
	}
}

// gmailModelWithValidity reports validity as the source selection's
// UIDVALIDITY, as a local mailbox has it.
type gmailModelWithValidity struct {
	*gmailModel
	validity uint32
}

func (c *gmailModelWithValidity) Select(ctx context.Context, path string) (imapx.Selected, error) {
	sel, err := c.gmailModel.Select(ctx, path)
	if err == nil && path == gAll {
		sel.UIDValidity = c.validity
	}
	return sel, err
}

// Undo of a queued delete needs the Trash UID from the original MOVE, not
// the label's UID or the UID the message once had in All Mail.
func TestGmailUndoQueuedDelete(t *testing.T) {
	e := newGmailEnv(t)
	e.g.add(gTrash, "Other", 0)
	e.g.add(gAll, "Receipt", 0, `\Inbox`)
	e.pass()
	id := e.id("Receipt")
	if err := e.a.m.Delete(t.Context(), []int64{id}); err != nil {
		t.Fatal(err)
	}
	e.move([]int64{id}, gTrash, "INBOX")
	e.replay()
	e.pass()
	eq(t, "Inbox after Undo", e.subjects("INBOX"), []string{"Receipt"})
	eq(t, "server Trash", []string{e.g.find("Other").folder, e.g.find("Receipt").folder}, []string{gTrash, gAll})
	if got := e.id("Receipt"); got != id {
		t.Errorf("restored message id = %d, want %d", got, id)
	}
}

// A restore into a Gmail label temporarily has no local All Mail UID.
// Undo can be submitted while the restore is queued or after it was sent,
// without first syncing the new All Mail membership.
func TestGmailUndoRestoreFromSpamOrTrash(t *testing.T) {
	for _, box := range []string{gTrash, gSpam} {
		for _, label := range []string{"INBOX", "Work"} {
			for _, sent := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/sent=%t", box, label, sent), func(t *testing.T) {
					e := newGmailEnv(t)
					e.g.add(box, "Receipt", 0)
					e.g.add(gAll, "Other", 0, e.g.labels[label])
					e.pass()
					id := e.id("Receipt")
					e.move([]int64{id}, box, label)
					want := 2
					if sent {
						e.replay()
						want = 1
					}
					e.move([]int64{id}, label, box)
					if n := e.count(`SELECT COUNT(*) FROM pending_ops`); n != want {
						t.Errorf("pending operations = %d, want %d", n, want)
					}
					e.replay()
					e.pass()
					eq(t, "label", e.subjects(label), []string{"Other"})
					eq(t, "server folders", []string{e.g.find("Receipt").folder, e.g.find("Other").folder}, []string{box, gAll})
					if got := e.id("Receipt"); got != id {
						t.Errorf("restored message id = %d, want %d", got, id)
					}
				})
			}
		}
	}
}

// Until the All Mail UID syncs, both a flag edit and Undo must find the
// restored copy by its Gmail ID, even with no Message-ID in the envelope.
func TestGmailRestoreWithoutMessageID(t *testing.T) {
	for _, undo := range []bool{false, true} {
		name := "mark read"
		if undo {
			name = "undo"
		}
		t.Run(name, func(t *testing.T) {
			e := newGmailEnv(t)
			receipt := e.g.add(gSpam, "Receipt", 0)
			other := e.g.add(gAll, "Other", 0, `\Inbox`)
			receipt.noMessageID, other.noMessageID = true, true
			e.pass()
			ids := []int64{e.id("Receipt")}
			e.move(ids, gSpam, "INBOX")
			e.replay() // The restore reached Gmail; All Mail has not synced.
			if undo {
				e.move(ids, "INBOX", gSpam)
			} else if err := e.a.m.SetFlags(t.Context(), ids, store.FlagChange{Seen: new(true)}); err != nil {
				t.Fatal(err)
			}
			e.replay()
			if undo {
				eq(t, "server folders", []string{receipt.folder, other.folder}, []string{gSpam, gAll})
			} else {
				eq(t, "server flags", receipt.flags, []string{`\Seen`})
				eq(t, "other message's flags", other.flags, nil)
			}
			if n := refusals(t, e.db); n != 0 {
				t.Errorf("durable refusal events = %d, want none", n)
			}
		})
	}
}

// A lookalike in All Mail must not become the Undo target, even if SEARCH
// returns its UID and everything except its Gmail ID matches on FETCH.
func TestGmailUndoRestoreRefusesDifferentGmailID(t *testing.T) {
	e := newGmailEnv(t)
	receipt := e.g.add(gTrash, "Receipt", 0)
	other := e.g.add(gAll, "Other", 0, `\Inbox`)
	e.pass()
	ids := []int64{e.id("Receipt")}
	e.move(ids, gTrash, "INBOX")
	e.replay()
	e.move(ids, "INBOX", gTrash)
	// Before Undo replays, Gmail's web UI moved the receipt out of All Mail.
	e.g.place(receipt, gSpam)
	cmd := gmailUndoLookalike{e.g, other, fmt.Sprintf("m%d@mail.gmail.com", receipt.id)}
	if err := e.a.replay(t.Context(), cmd); err != nil {
		t.Fatal(err)
	}
	e.pass()
	eq(t, "server folders", []string{receipt.folder, other.folder}, []string{gSpam, gAll})
	if got := e.count(`SELECT COUNT(*) FROM changes WHERE event = 'message.refused'`); got != 1 {
		t.Errorf("durable refusal events = %d, want 1", got)
	}
}

type gmailUndoLookalike struct {
	*gmailModel
	other *gmMsg
	msgID string
}

func (c gmailUndoLookalike) SearchGmailMessageID(context.Context, uint64) ([]uint32, error) {
	return []uint32{c.uidIn(c.other, c.selected)}, nil
}

func (c gmailUndoLookalike) FetchIdentity(ctx context.Context, uids []uint32) ([]store.MessageHeader, error) {
	hs, err := c.gmailModel.FetchIdentity(ctx, uids)
	for i := range hs {
		hs[i].MessageID = c.msgID
	}
	return hs, err
}

func TestGmailUndoAfterRestoreRefusesUnsyncedLabelEdit(t *testing.T) {
	e := newGmailEnv(t)
	e.g.add(gAll, "Receipt", 0, "Work")
	e.pass()
	ids := []int64{e.id("Receipt")}
	e.move(ids, "Work", "INBOX")
	if err := e.a.m.Delete(t.Context(), ids); err != nil {
		t.Fatal(err)
	}
	e.move(ids, gTrash, "INBOX") // first Undo
	_ = e.a.m.Move(t.Context(), ids, e.mbs["INBOX"], e.mbs["Work"])
	e.expectRefusal()
	e.replay()
	e.pass()
	eq(t, "INBOX", e.subjects("INBOX"), []string{"Receipt"})
}

func TestGmailDeleteAfterSentRestoreRefusesVisibly(t *testing.T) {
	e := newGmailEnv(t)
	e.g.add(gTrash, "Receipt", 0)
	e.g.add(gAll, "Other", 0, `\Inbox`)
	e.pass()
	ids := []int64{e.id("Receipt"), e.id("Other")}
	e.move(ids[:1], gTrash, "INBOX")
	e.replay() // All Mail has not synced the restored message yet.
	if err := e.a.m.Delete(t.Context(), ids); err != nil {
		t.Fatal(err)
	}
	e.expectRefusal()
	e.replay()
	e.pass()
	eq(t, "INBOX", e.subjects("INBOX"), []string{"Receipt"})
	eq(t, "Trash", e.subjects(gTrash), []string{"Other"})
}

func TestGmailUnsyncedRestoreDoesNotBlockReminders(t *testing.T) {
	e := newGmailEnv(t)
	e.g.add(gTrash, "Receipt", 0)
	e.g.add(gAll, "Other", 0, "Work")
	e.pass()
	ctx := t.Context()
	ids := []int64{e.id("Receipt"), e.id("Other")}
	e.move(ids[:1], gTrash, "Work")
	at := time.Now().Truncate(time.Second)
	e.query(func(tx *store.Tx) error { return tx.SetMessageReminders(ctx, ids, at) })
	var announced []string
	e.a.m.cfg.Announce = func(_ context.Context, _ int64, mail []notify.Mail) error {
		for _, msg := range mail {
			announced = append(announced, msg.Subject)
		}
		return nil
	}
	if err := e.a.m.FireReminders(ctx, at); err != nil {
		t.Fatal(err)
	}
	due, err := e.db.DueMessageReminders(ctx, at)
	if err != nil || len(due) != 0 {
		t.Errorf("reminders still due: %v, %v", due, err)
	}
	slices.Sort(announced)
	eq(t, "announced", announced, []string{"Reminder: Other", "Reminder: Receipt"})
	e.expectRefusal()
	e.replay()
	e.pass()
	eq(t, "INBOX", e.subjects("INBOX"), []string{"Other"})
}

func (e *gmailEnv) expectRefusal() {
	e.t.Helper()
	if n := e.count(`SELECT COUNT(*) FROM changes WHERE event = 'message.refused'`); n != 1 {
		e.t.Errorf("durable refusal events = %d, want 1", n)
	}
}

func TestGmailArchiveAfterNotSpamRefusesOnlyUnsyncedRestore(t *testing.T) {
	e := newGmailEnv(t)
	e.g.add(gSpam, "Receipt", 0)
	e.g.add(gAll, "Other", 0, `\Inbox`)
	e.pass()
	ids := []int64{e.id("Receipt"), e.id("Other")}
	e.move(ids[:1], gSpam, "INBOX")
	if err := e.a.m.Move(t.Context(), ids, e.mbs["INBOX"], e.mbs[gAll]); err != nil {
		t.Fatal(err)
	}
	e.expectRefusal()
	e.replay()
	e.pass()
	eq(t, "INBOX", e.subjects("INBOX"), []string{"Receipt"})
	eq(t, "All Mail", e.subjects(gAll), []string{"Other", "Receipt"})
}

func TestGmailQueuedArchiveKeepsPresentMessages(t *testing.T) {
	e := newGmailEnv(t)
	gone := e.g.add(gAll, "Gone", 0, `\Inbox`)
	e.g.add(gAll, "Other", 0, `\Inbox`)
	e.pass()
	e.move([]int64{e.id("Gone"), e.id("Other")}, "INBOX", gAll)
	e.g.place(gone, gTrash)
	e.replay()
	e.pass()
	eq(t, "INBOX", e.subjects("INBOX"), nil)
	eq(t, "All Mail", e.subjects(gAll), []string{"Other"})
	e.expectRefusal()
}

func TestGmailUndoCopyRefusedWhileRestoreIsPending(t *testing.T) {
	e := newGmailEnv(t)
	e.g.add(gTrash, "Receipt", 0)
	e.pass()
	ids := []int64{e.id("Receipt")}
	e.move(ids, gTrash, "INBOX")
	if err := e.a.m.Copy(t.Context(), ids, e.mbs["Work"]); err != nil {
		t.Fatal(err)
	}
	e.expectRefusal()
	e.replay()
	e.pass()
	eq(t, "INBOX", e.subjects("INBOX"), []string{"Receipt"})
}

func TestGmailUndoTrashOrSpamRestoresOriginalLabelsOnSync(t *testing.T) {
	for _, folder := range []string{gTrash, gSpam} {
		t.Run(folder, func(t *testing.T) {
			e := newGmailEnv(t)
			labelFolders := []string{"INBOX", "[Gmail]/Important", "[Gmail]/Starred", "[Gmail]/Sent Mail", "Work"}
			var labels []string
			for _, label := range labelFolders {
				labels = append(labels, e.g.labels[label])
			}
			msg := e.g.add(gAll, "Receipt", 0, labels...)
			msg.flags = []string{`\Flagged`}
			e.pass()
			ids := []int64{e.id("Receipt")}
			if folder == gTrash {
				if err := e.a.m.DeleteGuarded(t.Context(), ids, e.mbs["INBOX"], e.mbs[gTrash]); err != nil {
					t.Fatal(err)
				}
			} else {
				e.move(ids, "INBOX", folder)
			}
			e.replay()
			eq(t, "quarantine", e.subjects(folder), []string{"Receipt"})
			for _, label := range labelFolders {
				eq(t, "hidden "+label, e.subjects(label), nil)
			}
			e.move(ids, folder, "INBOX")
			eq(t, "optimistic Inbox", e.subjects("INBOX"), []string{"Receipt"})
			for _, label := range append([]string{gAll}, labelFolders[1:]...) {
				eq(t, "not yet synced "+label, e.subjects(label), nil)
			}
			e.replay()
			e.pass()
			for _, label := range append([]string{gAll}, labelFolders...) {
				eq(t, "restored "+label, e.subjects(label), []string{"Receipt"})
			}
			eq(t, "emptied quarantine", e.subjects(folder), nil)
			if got := e.id("Receipt"); got != ids[0] {
				t.Errorf("restored message id = %d, want %d", got, ids[0])
			}
		})
	}
}
