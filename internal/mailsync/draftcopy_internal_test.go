package mailsync

import (
	"context"
	"encoding/json/v2"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/store"
)

// copyConn is a scripted connection for the proven-copy replay.
type copyConn struct {
	msgs           map[uint32]imapx.CopyHeader
	selected       string
	selectErr      error
	selectFailures int
	searchErr      error
	fetchErr       error
	storeErr       error
	expungeErr     error
	deleted        []uint32
	expunged       []uint32
	stores         int
	selectCalls    int
	moveDest       string
	unsolicited    []imapx.CopyHeader
	caps           imapx.Capabilities
	validity       uint32 // SELECT's UIDVALIDITY
}

func newCopyConn(messages ...imapx.CopyHeader) *copyConn {
	c := &copyConn{msgs: map[uint32]imapx.CopyHeader{}, caps: imapx.Capabilities{UIDPlus: true}}
	for _, m := range messages {
		c.msgs[m.UID] = m
	}
	return c
}

func (c *copyConn) Capabilities() imapx.Capabilities { return c.caps }
func (c *copyConn) Select(_ context.Context, path string) (imapx.Selected, error) {
	c.selectCalls++
	c.selected = path
	if c.selectFailures > 0 {
		c.selectFailures--
		return imapx.Selected{}, c.selectErr
	}
	return imapx.Selected{UIDValidity: c.validity}, nil
}
func (c *copyConn) Status(context.Context, string) (imapx.Selected, error) {
	return imapx.Selected{}, nil
}
func (c *copyConn) UIDsSince(context.Context, time.Time) ([]uint32, error) { return nil, nil }
func (c *copyConn) SearchMessageID(ctx context.Context, msgid string) ([]uint32, error) {
	return c.search("Message-ID", msgid)
}
func (c *copyConn) SearchHeader(ctx context.Context, field, value string) ([]uint32, error) {
	return c.search(field, value)
}
func (c *copyConn) search(field, value string) ([]uint32, error) {
	if c.searchErr != nil {
		return nil, c.searchErr
	}
	var out []uint32
	for uid, m := range c.msgs {
		fields := m.Tags
		if field == "Message-ID" {
			fields = m.MessageIDs
		}
		for _, f := range fields {
			if strings.Contains(f, value) {
				out = append(out, uid)
				break
			}
		}
	}
	return out, nil
}
func (c *copyConn) FetchCopyHeaders(_ context.Context, uids []uint32) ([]imapx.CopyHeader, error) {
	if c.fetchErr != nil {
		return nil, c.fetchErr
	}
	var out []imapx.CopyHeader
	for _, u := range uids {
		if m, ok := c.msgs[u]; ok {
			out = append(out, m)
		}
	}
	out = append(out, c.unsolicited...)
	return out, nil
}
func (c *copyConn) StoreFlags(_ context.Context, uids []uint32, _, _ []string) error {
	c.stores++
	if c.storeErr != nil {
		return c.storeErr
	}
	c.deleted = append(c.deleted, uids...)
	return nil
}
func (c *copyConn) Expunge(_ context.Context, uids []uint32) error {
	if c.expungeErr != nil {
		return c.expungeErr
	}
	c.expunged = append(c.expunged, uids...)
	return nil
}
func (c *copyConn) FetchFlags(context.Context, []uint32, uint64) ([]store.FlagUpdate, error) {
	return nil, nil
}
func (c *copyConn) FetchGmailHeaders(context.Context, []uint32) ([]store.MessageHeader, error) {
	return nil, nil
}
func (c *copyConn) FetchGmailChanges(context.Context, []uint32, uint64) ([]store.FlagUpdate, error) {
	return nil, nil
}
func (c *copyConn) StoreLabels(context.Context, []uint32, []string, []string) error { return nil }
func (c *copyConn) Move(_ context.Context, _ []uint32, dest string) (map[uint32]uint32, error) {
	c.moveDest = dest
	return map[uint32]uint32{}, nil
}
func (c *copyConn) Copy(context.Context, []uint32, string) (map[uint32]uint32, error) {
	return map[uint32]uint32{}, nil
}
func (c *copyConn) Append(context.Context, string, []byte, []string) (uint32, error) { return 0, nil }
func (c *copyConn) Create(context.Context, string) error                             { return nil }
func (c *copyConn) Rename(context.Context, string, string) error                     { return nil }
func (c *copyConn) Delete(context.Context, string) error                             { return nil }

// copyActor is an actor with a real store, so a replay's local cleanup has
// somewhere to work. The store has one account and no mailboxes: a copy's
// mailbox is then unknown locally and nothing is removed, as in a pure
// replay test.
func copyActor(t *testing.T) (*actor, *activity.Hub) {
	t.Helper()
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "mail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var acct store.Account
	if err := db.Tx(ctx, func(tx *store.Tx) error {
		var err error
		acct, err = tx.InsertAccount(ctx, store.Account{Kind: api.AccountKindIMAP, Email: "ann@x.test",
			Auth: api.AuthKindPassword, IMAP: store.ServerConfig{Host: "imap.x.test", Port: 993, TLS: api.TLSModeTLS}, SMTP: store.ServerConfig{Host: "smtp.x.test", Port: 587, TLS: api.TLSModeTLS}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	hub := activity.New(nil)
	return &actor{m: &Manager{db: db, cfg: Config{Activity: hub}}, acct: acct}, hub
}

func copyOp(path string, uid uint32, msgid, tag string) store.Op {
	return store.Op{ID: 1, Kind: opRemoveCopy, CreatedAt: time.Now(), Payload: []byte(
		`{"path":"` + path + `","uid":` + itoaU(uid) + `,"messageId":"` + msgid + `","tag":"` + tag + `"}`)}
}

func itoaU(n uint32) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func exact(uid uint32, msgid, tag string) imapx.CopyHeader {
	return imapx.CopyHeader{UID: uid, MessageIDs: []string{"<" + msgid + ">"}, Tags: []string{tag}}
}

func TestProvenCopyIsDeleted(t *testing.T) {
	a, _ := copyActor(t)
	cmd := newCopyConn(exact(7, "draft@x", "tag"))
	if err := a.replayDeleteCopy(t.Context(), cmd, copyOp("Drafts", 7, "draft@x", "tag")); err != nil {
		t.Fatal(err)
	}
	if len(cmd.expunged) != 1 || cmd.expunged[0] != 7 {
		t.Fatalf("expunged = %v", cmd.expunged)
	}
}

func TestCopyFoundByTagWhenItsUIDMoved(t *testing.T) {
	a, _ := copyActor(t)
	// The recorded UID 8 now holds another message; the copy moved to 9.
	cmd := newCopyConn(exact(8, "other@x", "other"), exact(9, "draft@x", "tag"))
	if err := a.replayDeleteCopy(t.Context(), cmd, copyOp("Drafts", 8, "draft@x", "tag")); err != nil {
		t.Fatal(err)
	}
	if len(cmd.expunged) != 1 || cmd.expunged[0] != 9 {
		t.Fatalf("expunged = %v, want the moved copy 9", cmd.expunged)
	}
}

func TestEveryExactMatchOfTheTagIsDeleted(t *testing.T) {
	a, _ := copyActor(t)
	cmd := newCopyConn(exact(7, "draft@x", "tag"), exact(8, "draft@x", "tag"))
	if err := a.replayDeleteCopy(t.Context(), cmd, copyOp("Drafts", 7, "draft@x", "tag")); err != nil {
		t.Fatal(err)
	}
	if len(cmd.expunged) != 2 {
		t.Fatalf("expunged = %v, want both exact matches", cmd.expunged)
	}
}

func TestUntaggedCopyIsKept(t *testing.T) {
	a, hub := copyActor(t)
	cmd := newCopyConn(exact(7, "draft@x", ""))
	if err := a.replayDeleteCopy(t.Context(), cmd, copyOp("Drafts", 7, "draft@x", "")); err != nil {
		t.Fatal(err)
	}
	if len(cmd.deleted) != 0 || len(cmd.expunged) != 0 {
		t.Fatalf("an untagged copy was deleted: %v %v", cmd.deleted, cmd.expunged)
	}
	recent := hub.Recent(1)
	if len(recent) != 1 || recent[0].Kind != api.ActivityKindDraftcopykept ||
		recent[0].Reason == nil || *recent[0].Reason != api.DraftCopyKeptReasonUntagged {
		t.Fatalf("activity = %+v", recent)
	}
}

func TestDuplicateHeaderFieldsAreNotProven(t *testing.T) {
	a, _ := copyActor(t)
	bad := exact(7, "draft@x", "tag")
	bad.Tags = append(bad.Tags, "tag")
	cmd := newCopyConn(bad)
	if err := a.replayDeleteCopy(t.Context(), cmd, copyOp("Drafts", 7, "draft@x", "tag")); err != nil {
		t.Fatal(err)
	}
	if len(cmd.expunged) != 0 {
		t.Fatalf("a duplicate tag field proved: %v", cmd.expunged)
	}
}

func TestReplayClassifiesRefusals(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{"select no such mailbox", &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeNonExistent}, nil},
		{"select no", &imap.Error{Type: imap.StatusResponseTypeNo}, errDraftCopyDeferred},
		{"select bad", &imap.Error{Type: imap.StatusResponseTypeBad}, errDraftCopyDeferred},
		{"select bad with nonexistent code", &imap.Error{Type: imap.StatusResponseTypeBad, Code: imap.ResponseCodeNonExistent}, errDraftCopyDeferred},
		{"store no", &imap.Error{Type: imap.StatusResponseTypeNo}, errDraftCopyDeferred},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := copyActor(t)
			cmd := newCopyConn(exact(7, "draft@x", "tag"))
			if strings.HasPrefix(tc.name, "select") {
				cmd.selectErr, cmd.selectFailures = tc.err, 1
			} else {
				cmd.storeErr = tc.err
			}
			err := a.replayDeleteCopy(t.Context(), cmd, copyOp("Drafts", 7, "draft@x", "tag"))
			if tc.want == nil && err != nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestTransientErrorKeepsTheOp(t *testing.T) {
	a, _ := copyActor(t)
	cmd := newCopyConn(exact(7, "draft@x", "tag"))
	cmd.selectErr, cmd.selectFailures = errors.New("connection reset"), 1
	if err := a.replayDeleteCopy(t.Context(), cmd, copyOp("Drafts", 7, "draft@x", "tag")); err == nil || errors.Is(err, errDraftCopyDeferred) {
		t.Fatalf("transient error = %v, want the session-failure path", err)
	}
}

func TestRetryAfterLostStoreReplyProvesAgain(t *testing.T) {
	a, _ := copyActor(t)
	cmd := newCopyConn(exact(7, "draft@x", "tag"))
	cmd.storeErr = errors.New("lost reply")
	op := copyOp("Drafts", 7, "draft@x", "tag")
	if err := a.replayDeleteCopy(t.Context(), cmd, op); err == nil {
		t.Fatal("the lost STORE reply was not an error")
	}
	cmd.storeErr = nil
	if err := a.replayDeleteCopy(t.Context(), cmd, op); err != nil {
		t.Fatal(err)
	}
	if len(cmd.expunged) != 1 {
		t.Fatalf("retry expunged = %v", cmd.expunged)
	}
}

func TestDraftCopyPayloadKeepsLegacyApart(t *testing.T) {
	if hasDraftCopyPath([]byte(`{"mailbox":3,"uid":7}`)) {
		t.Fatal("a legacy payload was taken for the proven payload")
	}
	if !hasDraftCopyPath([]byte(`{"path":"Drafts","uid":7,"messageId":"x","tag":"t"}`)) {
		t.Fatal("the proven payload was not recognized")
	}
}

func TestOlderPayloadStillHasNoPath(t *testing.T) {
	if hasDraftCopyPath([]byte(`{"mailbox":0,"uid":9}`)) {
		t.Fatal("legacy decode gained a path")
	}
}

func TestSevenDayOldOpIsKeptNotProven(t *testing.T) {
	a, hub := copyActor(t)
	cmd := newCopyConn(exact(7, "draft@x", "tag"))
	op := copyOp("Drafts", 7, "draft@x", "tag")
	op.CreatedAt = time.Now().Add(-7 * 24 * time.Hour)
	if err := a.replayDeleteCopy(t.Context(), cmd, op); err != nil {
		t.Fatal(err)
	}
	if len(cmd.expunged) != 0 {
		t.Fatalf("a 7-day-old op deleted: %v", cmd.expunged)
	}
	if r := hub.Recent(1); len(r) != 1 || r[0].Reason == nil || *r[0].Reason != api.DraftCopyKeptReasonNotproven {
		t.Fatalf("activity = %+v", r)
	}
}

func TestReplayDefersRefusalAndRunsLaterOp(t *testing.T) {
	env := newGmailEnv(t)
	env.a.gmail = false
	ctx := t.Context()
	queue := func(tag string, uid uint32) {
		if err := env.db.Tx(ctx, func(tx *store.Tx) error {
			return QueueRemoveDraftCopy(ctx, tx, env.a.acct.ID, store.DraftCopy{Path: "Drafts", UID: uid, MessageID: "draft@x", Tag: tag})
		}); err != nil {
			t.Fatal(err)
		}
	}
	queue("first", 7)
	queue("second", 8)
	cmd := newCopyConn(exact(7, "draft@x", "first"), exact(8, "draft@x", "second"))
	cmd.selectErr = &imap.Error{Type: imap.StatusResponseTypeNo}
	cmd.selectFailures = 1
	if err := env.a.replay(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if len(cmd.expunged) != 1 || cmd.expunged[0] != 8 {
		t.Fatalf("expunged = %v; want the later op's copy 8", cmd.expunged)
	}
	ops, err := env.db.QueuedOps(ctx, env.a.acct.ID, opRemoveCopy)
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 || ops[0].Attempts != 1 || ops[0].CreatedAt.IsZero() {
		t.Fatalf("queued ops = %+v; want the first op deferred with an attempt and its created_at", ops)
	}
	var next string
	if err := env.db.Tx(ctx, func(tx *store.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT next_try_at FROM pending_ops WHERE id = ?`, ops[0].ID).Scan(&next)
	}); err != nil {
		t.Fatal(err)
	}
	if next == "" {
		t.Fatal("the deferred op has no next_try_at")
	}
	at, err := store.ParseTime(next)
	if err != nil {
		t.Fatal(err)
	}
	if at.Before(time.Now().Add(50 * time.Second)) {
		t.Fatalf("next_try_at = %v, want the first minute of backoff", at)
	}
}

func TestQueueKeepsAnUntaggedCopyForReplay(t *testing.T) {
	env := newGmailEnv(t)
	env.a.gmail = false
	ctx := t.Context()
	if err := env.db.Tx(ctx, func(tx *store.Tx) error {
		return QueueRemoveDraftCopy(ctx, tx, env.a.acct.ID, store.DraftCopy{Path: "Drafts", UID: 7, MessageID: "draft@x"})
	}); err != nil {
		t.Fatal(err)
	}
	ops, err := env.db.QueuedOps(ctx, env.a.acct.ID, opRemoveCopy)
	if err != nil || len(ops) != 1 {
		t.Fatalf("queued untagged copy = %v, %v; want 1 op", ops, err)
	}
	cmd := newCopyConn(exact(7, "draft@x", ""))
	if err := env.a.replay(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if len(cmd.deleted) != 0 || len(cmd.expunged) != 0 {
		t.Fatalf("untagged copy deleted: %v %v", cmd.deleted, cmd.expunged)
	}
	if ops, err := env.db.QueuedOps(ctx, env.a.acct.ID, opRemoveCopy); err != nil || len(ops) != 0 {
		t.Fatalf("untagged op did not settle: %v, %v", ops, err)
	}
}

func TestUnsolicitedOrZeroUIDIsNeverDeleted(t *testing.T) {
	for _, tc := range []struct {
		name string
		uid  uint32
		head imapx.CopyHeader
	}{
		{"unsolicited", 7, exact(9, "draft@x", "tag")},
		{"zero", 0, imapx.CopyHeader{UID: 0, MessageIDs: []string{"<draft@x>"}, Tags: []string{"tag"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := copyActor(t)
			cmd := newCopyConn()
			cmd.unsolicited = []imapx.CopyHeader{tc.head}
			if err := a.replayDeleteCopy(t.Context(), cmd, copyOp("Drafts", tc.uid, "draft@x", "tag")); err != nil {
				t.Fatal(err)
			}
			if len(cmd.deleted) != 0 || len(cmd.expunged) != 0 || cmd.moveDest != "" {
				t.Fatalf("unsolicited UID caused a delete: %+v %v %q", cmd.deleted, cmd.expunged, cmd.moveDest)
			}
		})
	}
}

func appendRaw(t *testing.T, s *imapx.Session, mailbox, msgid, tag string) uint32 {
	t.Helper()
	raw := "Message-ID: <" + msgid + ">\r\n"
	if tag != "" {
		raw += "X-Frostmail-Copy: " + tag + "\r\n"
	}
	raw += "Subject: copy\r\n\r\nbody\r\n"
	uid, err := s.Append(t.Context(), mailbox, []byte(raw), []string{`\Draft`})
	if err != nil {
		t.Fatal(err)
	}
	return uid
}

func queueOn(t *testing.T, env *gmailEnv, path string, uid uint32, msgid, tag string) {
	t.Helper()
	if err := env.db.Tx(t.Context(), func(tx *store.Tx) error {
		return QueueRemoveDraftCopy(t.Context(), tx, env.a.acct.ID, store.DraftCopy{Path: path, UID: uid, MessageID: msgid, Tag: tag})
	}); err != nil {
		t.Fatal(err)
	}
}

func replayOn(t *testing.T, env *gmailEnv, s *imapx.Session) int {
	t.Helper()
	if err := env.a.replay(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Select(t.Context(), "Drafts"); err != nil {
		t.Fatal(err)
	}
	uids, err := s.UIDs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return len(uids)
}

func TestCopyDeleteAfterRealDraftsRoleChangeKeepsOtherMail(t *testing.T) {
	env := newGmailEnv(t)
	env.a.gmail = false
	mem := imapxtest.StartMemFull(t)
	s, err := imapx.Open(t.Context(), mem.DialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	uid := appendRaw(t, s, "Drafts", "draft@x", "oldtag")
	if err := mem.User.Rename("Drafts", "OldDrafts", nil); err != nil {
		t.Fatal(err)
	}
	if err := mem.User.Create("Drafts", &imap.CreateOptions{SpecialUse: []imap.MailboxAttr{imap.MailboxAttrDrafts}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(t.Context(), "Drafts", []byte("Message-ID: <other@x>\r\n\r\nother\r\n"), nil); err != nil {
		t.Fatal(err)
	}
	queueOn(t, env, "Drafts", uid, "draft@x", "oldtag")
	if got := replayOn(t, env, s); got != 1 {
		t.Fatalf("Drafts holds %d messages after the role change; want the unrelated one", got)
	}
}

func TestCopyDeleteAfterRealUIDValidityChangeKeepsOtherMail(t *testing.T) {
	env := newGmailEnv(t)
	env.a.gmail = false
	mem := imapxtest.StartMemFull(t)
	s, err := imapx.Open(t.Context(), mem.DialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	uid := appendRaw(t, s, "Drafts", "draft@x", "oldtag")
	if err := mem.User.Delete("Drafts"); err != nil {
		t.Fatal(err)
	}
	if err := mem.User.Create("Drafts", &imap.CreateOptions{SpecialUse: []imap.MailboxAttr{imap.MailboxAttrDrafts}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(t.Context(), "Drafts", []byte("Message-ID: <other@x>\r\n\r\nother\r\n"), nil); err != nil {
		t.Fatal(err)
	}
	queueOn(t, env, "Drafts", uid, "draft@x", "oldtag")
	if got := replayOn(t, env, s); got != 1 {
		t.Fatalf("the renumbered Drafts holds %d messages; want the unrelated one", got)
	}
}

func TestCopyDeleteAfterRealServerChangeKeepsOtherMail(t *testing.T) {
	env := newGmailEnv(t)
	env.a.gmail = false
	first := imapxtest.StartMemFull(t)
	s1, err := imapx.Open(t.Context(), first.DialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer s1.Close()
	uid := appendRaw(t, s1, "Drafts", "draft@x", "oldtag")
	queueOn(t, env, "Drafts", uid, "draft@x", "oldtag")

	second := imapxtest.StartMemFull(t)
	s2, err := imapx.Open(t.Context(), second.DialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if _, err := s2.Append(t.Context(), "Drafts", []byte("Message-ID: <other@x>\r\n\r\nother\r\n"), nil); err != nil {
		t.Fatal(err)
	}
	if got := replayOn(t, env, s2); got != 1 {
		t.Fatalf("the second server's Drafts holds %d messages; want the unrelated one", got)
	}
}

func TestReplayRefusalMatrixThroughActor(t *testing.T) {
	for _, tc := range []struct {
		name       string
		selectErr  error
		storeErr   error
		age        bool
		wantQueued bool
	}{
		{"select nonexistent settles", &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeNonExistent}, nil, false, false},
		{"select no defers", &imap.Error{Type: imap.StatusResponseTypeNo}, nil, false, true},
		{"select unavailable defers", &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeUnavailable}, nil, false, true},
		{"select bad defers", &imap.Error{Type: imap.StatusResponseTypeBad}, nil, false, true},
		{"store no defers", nil, &imap.Error{Type: imap.StatusResponseTypeNo}, false, true},
		{"seven days settles", nil, nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newGmailEnv(t)
			env.a.gmail = false
			ctx := t.Context()
			if err := env.db.Tx(ctx, func(tx *store.Tx) error {
				return QueueRemoveDraftCopy(ctx, tx, env.a.acct.ID, store.DraftCopy{Path: "Drafts", UID: 7, MessageID: "draft@x", Tag: "tag"})
			}); err != nil {
				t.Fatal(err)
			}
			if tc.age {
				if err := env.db.Tx(ctx, func(tx *store.Tx) error {
					_, err := tx.ExecContext(ctx, `UPDATE pending_ops SET created_at = ?`, store.FormatTime(time.Now().Add(-8*24*time.Hour)))
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			cmd := newCopyConn(exact(7, "draft@x", "tag"))
			cmd.selectErr, cmd.storeErr = tc.selectErr, tc.storeErr
			if tc.selectErr != nil {
				cmd.selectFailures = 1
			}
			if err := env.a.replay(ctx, cmd); err != nil {
				t.Fatal(err)
			}
			ops, err := env.db.QueuedOps(ctx, env.a.acct.ID, opRemoveCopy)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantQueued != (len(ops) == 1) {
				t.Fatalf("queued ops = %+v, wantQueued=%v", ops, tc.wantQueued)
			}
			if tc.wantQueued && ops[0].Attempts == 0 {
				t.Fatalf("deferred op has no attempt: %+v", ops[0])
			}
		})
	}
}

func queueProofOp(t *testing.T, env *gmailEnv, tag string) {
	t.Helper()
	if err := env.db.Tx(t.Context(), func(tx *store.Tx) error {
		return QueueRemoveDraftCopy(t.Context(), tx, env.a.acct.ID, store.DraftCopy{Path: "Drafts", UID: 7, MessageID: "wanted@x", Tag: tag})
	}); err != nil {
		t.Fatal(err)
	}
}

func TestExactMessageIDProofKeepsDifferentMessageIDCopies(t *testing.T) {
	env := newGmailEnv(t)
	env.a.gmail = false
	queueProofOp(t, env, "tag")
	// UID 7 is the recorded UID and UID 8 is a tag-search hit; both carry the
	// exact tag but another Message-ID. UID 9 is unrelated mail.
	cmd := newCopyConn(exact(7, "different@x", "tag"), exact(8, "another@x", "tag"), exact(9, "unrelated@x", "other"))
	if err := env.a.replay(t.Context(), cmd); err != nil {
		t.Fatal(err)
	}
	if len(cmd.deleted) != 0 || len(cmd.expunged) != 0 || cmd.moveDest != "" {
		t.Fatalf("a different Message-ID was proven: deleted %v expunged %v move %q", cmd.deleted, cmd.expunged, cmd.moveDest)
	}
}

func TestExactTagProofRejectsASubstringSearchHit(t *testing.T) {
	env := newGmailEnv(t)
	env.a.gmail = false
	queueProofOp(t, env, "tag")
	// The correct Message-ID carries tag-extra, which SEARCH returns for tag.
	cmd := newCopyConn(exact(7, "wanted@x", "tag-extra"), exact(8, "unrelated@x", "other"))
	if err := env.a.replay(t.Context(), cmd); err != nil {
		t.Fatal(err)
	}
	if len(cmd.deleted) != 0 || len(cmd.expunged) != 0 || cmd.moveDest != "" {
		t.Fatalf("a substring tag was proven: deleted %v expunged %v move %q", cmd.deleted, cmd.expunged, cmd.moveDest)
	}
}

func TestNonUIDPlusDeletesByStoreOnly(t *testing.T) {
	env := newGmailEnv(t)
	env.a.gmail = false
	queueProofOp(t, env, "tag")
	cmd := newCopyConn(exact(7, "wanted@x", "tag"))
	cmd.caps.UIDPlus = false
	if err := env.a.replay(t.Context(), cmd); err != nil {
		t.Fatal(err)
	}
	if len(cmd.deleted) != 1 || len(cmd.expunged) != 0 {
		t.Fatalf("non-UIDPLUS deleted %v expunged %v; want STORE only", cmd.deleted, cmd.expunged)
	}
	if ops, err := env.db.QueuedOps(t.Context(), env.a.acct.ID, opRemoveCopy); err != nil || len(ops) != 0 {
		t.Fatalf("non-UIDPLUS op did not settle: %v, %v", ops, err)
	}
}

func TestDeferBackoffDoublesAndCapsAtAnHour(t *testing.T) {
	env := newGmailEnv(t)
	ctx := t.Context()
	for _, tc := range []struct {
		attempts int
		want     time.Duration
	}{
		{0, time.Minute}, {1, 2 * time.Minute}, {6, time.Hour},
	} {
		op := store.Op{ID: 1, Attempts: tc.attempts}
		before := time.Now()
		if err := env.a.deferDraftCopy(ctx, op, false); err != nil {
			t.Fatal(err)
		}
		var next string
		if err := env.db.Tx(ctx, func(tx *store.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT next_try_at FROM pending_ops WHERE id = 1`).Scan(&next)
		}); err != nil {
			// Queue an op for the first iteration.
			if err := env.db.Tx(ctx, func(tx *store.Tx) error {
				_, err := tx.QueueOp(ctx, env.a.acct.ID, opRemoveCopy, deleteCopyOp{Path: "Drafts", UID: 7, MessageID: "wanted@x", Tag: "tag"}, nil)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if err := env.a.deferDraftCopy(ctx, op, false); err != nil {
				t.Fatal(err)
			}
			if err := env.db.Tx(ctx, func(tx *store.Tx) error {
				return tx.QueryRowContext(ctx, `SELECT next_try_at FROM pending_ops WHERE id = 1`).Scan(&next)
			}); err != nil {
				t.Fatal(err)
			}
		}
		at, err := store.ParseTime(next)
		if err != nil {
			t.Fatal(err)
		}
		got := at.Sub(before)
		if got < tc.want-5*time.Second || got > tc.want+5*time.Second {
			t.Fatalf("attempts %d backoff = %v, want %v", tc.attempts, got, tc.want)
		}
	}
}

// assertKept checks the latest draftcopykept entry's path and reason. The
// replay records a pushed entry after it too.
func assertKept(t *testing.T, hub *activity.Hub, path string, reason api.DraftCopyKeptReason) {
	t.Helper()
	all := hub.Recent(10)
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Kind != api.ActivityKindDraftcopykept {
			continue
		}
		if all[i].Path == nil || *all[i].Path != path ||
			all[i].Reason == nil || *all[i].Reason != reason {
			t.Fatalf("draftcopykept = %+v; want path %q, reason %q", all[i], path, reason)
		}
		return
	}
	t.Fatalf("no draftcopykept entry in %+v", all)
}

func TestLegacyDeleteOpDeletesNothing(t *testing.T) {
	ctx := t.Context()
	env := newGmailEnv(t)
	env.a.gmail = false
	hub := activity.New(nil)
	env.a.m.cfg.Activity = hub
	path := "[Gmail]/Drafts"
	queue := func(mailbox int64) {
		t.Helper()
		if err := env.db.Tx(ctx, func(tx *store.Tx) error {
			_, err := tx.QueueOp(ctx, env.a.acct.ID, opRemoveCopy, removeCopyOp{Mailbox: mailbox, UID: 7}, nil)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}

	// An op queued before the proven deletion names only a mailbox and a UID.
	cmd := newCopyConn(exact(7, "draft@x", "tag"))
	queue(env.mbs[path])
	if err := env.a.replay(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if cmd.selectCalls != 0 || cmd.stores != 0 || len(cmd.deleted) != 0 || len(cmd.expunged) != 0 || cmd.moveDest != "" {
		t.Fatalf("a legacy op sent server commands: %+v", cmd)
	}
	assertKept(t, hub, path, api.DraftCopyKeptReasonLegacyop)

	// Its mailbox ID may name no mailbox: the entry's path is then empty.
	queue(999999)
	if err := env.a.replay(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	assertKept(t, hub, "", api.DraftCopyKeptReasonLegacyop)
	if ops, err := env.db.QueuedOps(ctx, env.a.acct.ID, opRemoveCopy); err != nil || len(ops) != 0 {
		t.Fatalf("legacy ops did not settle: %v, %v", ops, err)
	}
}

func TestOlderDecodeOfTheNewOpFindsNoMailbox(t *testing.T) {
	ctx := t.Context()
	env := newGmailEnv(t)
	payload, err := json.Marshal(deleteCopyOp{Path: "[Gmail]/Drafts", UID: 7, MessageID: "draft@x", Tag: "tag"})
	if err != nil {
		t.Fatal(err)
	}
	// An older maild reads the proven payload as its own mailbox-and-UID op.
	var older removeCopyOp
	if err := json.Unmarshal(payload, &older); err != nil {
		t.Fatal(err)
	}
	if older.Mailbox != 0 || older.UID != 7 {
		t.Fatalf("older decode = %+v; want mailbox 0 and uid 7", older)
	}
	if _, err := env.db.MailboxByID(ctx, env.a.acct.ID, older.Mailbox); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("mailbox %d of the older decode: %v; want ErrNotFound", older.Mailbox, err)
	}

	// Positive control: the older payload still resolves its own mailbox.
	id := env.mbs["[Gmail]/Drafts"]
	old, err := json.Marshal(removeCopyOp{Mailbox: id, UID: 7})
	if err != nil {
		t.Fatal(err)
	}
	var p removeCopyOp
	if err := json.Unmarshal(old, &p); err != nil {
		t.Fatal(err)
	}
	mb, err := env.db.MailboxByID(ctx, env.a.acct.ID, p.Mailbox)
	if err != nil || mb.Path != "[Gmail]/Drafts" {
		t.Fatalf("old payload's mailbox = %+v, %v", mb, err)
	}
}

// seedLocalCopy puts one local Drafts copy at uid in the gmailEnv's mailbox.
func seedLocalCopy(t *testing.T, env *gmailEnv, mailboxID int64, uid uint32, msgid string) {
	t.Helper()
	ctx := t.Context()
	if err := env.db.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.InsertHeaders(ctx, env.a.acct.ID, mailboxID, []store.MessageHeader{
			{UID: uid, MessageID: msgid, Subject: "Draft"},
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func setUIDValidity(t *testing.T, env *gmailEnv, mailboxID int64, validity uint32) {
	t.Helper()
	if err := env.db.Tx(t.Context(), func(tx *store.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE mailboxes SET uidvalidity = ? WHERE id = ?`, int64(validity), mailboxID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// TestProvenCleanupKeepsALocalRowOfAnotherUIDValidity: a local copy whose
// mailbox has another UIDVALIDITY than the proof selected is not the proven
// copy, so it stays.
func TestProvenCleanupKeepsALocalRowOfAnotherUIDValidity(t *testing.T) {
	env := newGmailEnv(t)
	ctx := t.Context()
	path := "[Gmail]/Drafts"
	mb := env.mbs[path]
	seedLocalCopy(t, env, mb, 7, "draft@x")
	setUIDValidity(t, env, mb, 6)
	env.a.gmail = false
	queueOn(t, env, path, 7, "draft@x", "tag")
	cmd := newCopyConn(exact(7, "draft@x", "tag"))
	cmd.validity = 5
	if err := env.a.replay(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if len(cmd.expunged) != 1 {
		t.Fatalf("the proven copy was not deleted: %v", cmd.expunged)
	}
	if uids, err := env.db.MailboxUIDs(ctx, mb); err != nil || len(uids) != 1 || uids[0] != 7 {
		t.Fatalf("local row of another UIDVALIDITY = %v (%v); want uid 7 kept", uids, err)
	}
}

// TestProvenCleanupKeepsALocalRowOfAnUnselectedMailbox: a mailbox maild never
// selected has no local UIDVALIDITY to prove the UID with, so nothing goes.
func TestProvenCleanupKeepsALocalRowOfAnUnselectedMailbox(t *testing.T) {
	env := newGmailEnv(t)
	ctx := t.Context()
	path := "[Gmail]/Drafts"
	mb := env.mbs[path]
	seedLocalCopy(t, env, mb, 7, "draft@x")
	setUIDValidity(t, env, mb, 0)
	env.a.gmail = false
	queueOn(t, env, path, 7, "draft@x", "tag")
	cmd := newCopyConn(exact(7, "draft@x", "tag"))
	cmd.validity = 0
	if err := env.a.replay(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if uids, err := env.db.MailboxUIDs(ctx, mb); err != nil || len(uids) != 1 {
		t.Fatalf("local row of an unselected mailbox = %v (%v); want it kept", uids, err)
	}
}

func TestPendingDraftCopyReplayRequiresProof(t *testing.T) {
	for _, proved := range []bool{false, true} {
		name := "unproven"
		if proved {
			name = "provable"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			a, hub := copyActor(t)
			if err := a.m.db.Tx(ctx, func(tx *store.Tx) error {
				return QueueDraftDeletions(ctx, tx, a.acct.ID, store.Draft{
					MessageID: "draft@x", PendingPath: "Drafts", PendingTag: "tag",
				})
			}); err != nil {
				t.Fatal(err)
			}
			cmd := newCopyConn(exact(7, "other@x", "tag"))
			if proved {
				cmd.msgs[9] = exact(9, "draft@x", "tag")
			}
			if err := a.replay(ctx, cmd); err != nil {
				t.Fatal(err)
			}
			if busy, err := a.m.db.HasQueuedOps(ctx, a.acct.ID); err != nil || busy {
				t.Fatalf("cleanup still queued: %t, %v", busy, err)
			}
			if proved {
				if !slices.Equal(cmd.expunged, []uint32{9}) {
					t.Fatalf("expunged %v, want only the proven copy", cmd.expunged)
				}
			} else if entries := hub.Recent(activity.MaxRecent); cmd.stores != 0 || !slices.ContainsFunc(entries, func(e api.ActivityEntry) bool {
				return e.Kind == api.ActivityKindDraftcopykept && e.Reason != nil && *e.Reason == api.DraftCopyKeptReasonNotproven
			}) {
				t.Fatalf("unproven copy issued %d STOREs and recorded %+v", cmd.stores, entries)
			}
		})
	}
}

func TestMissingDraftCopySettles(t *testing.T) {
	for _, tc := range []struct {
		name  string
		move  bool
		gmail bool
	}{
		{name: "ordinary empty search"},
		{name: "moved draft, missing folder", move: true},
		{name: "moved Gmail draft, missing folder and empty Trash", move: true, gmail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			env := newGmailEnv(t)
			env.a.gmail = tc.gmail
			if err := env.db.Tx(ctx, func(tx *store.Tx) error {
				return queuePendingCopyOf(ctx, tx, env.a.acct.ID, store.Draft{
					MessageID: "draft@x", PendingPath: "Drafts", PendingTag: "tag",
				}, tc.move)
			}); err != nil {
				t.Fatal(err)
			}
			cmd := newCopyConn()
			if tc.move {
				cmd.selectErr = &imap.Error{Type: imap.StatusResponseTypeNo, Code: "NONEXISTENT"}
				cmd.selectFailures = 1
			}
			if err := env.a.replay(ctx, cmd); err != nil {
				t.Fatal(err)
			}
			if busy, err := env.db.HasQueuedOps(ctx, env.a.acct.ID); err != nil || busy {
				t.Fatalf("missing copy still holds the mailbox guard: busy=%t, err=%v", busy, err)
			}
			if cmd.stores != 0 {
				t.Fatalf("missing copy issued %d STOREs", cmd.stores)
			}
		})
	}
}

func TestMovedGmailCopyProofRefusalsSettleWithoutDeleting(t *testing.T) {
	no := &imap.Error{Type: imap.StatusResponseTypeNo}
	bad := &imap.Error{Type: imap.StatusResponseTypeBad}
	for _, tc := range []struct {
		name  string
		setup func(*copyConn)
	}{
		{"SELECT NO", func(c *copyConn) { c.selectErr, c.selectFailures = no, 1 }},
		{"SEARCH BAD", func(c *copyConn) { c.searchErr = bad }},
		{"FETCH NO", func(c *copyConn) { c.fetchErr = no }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, moved := range []bool{false, true} {
				env := newGmailEnv(t)
				ctx := t.Context()
				hub := activity.New(nil)
				env.a.m.cfg.Activity = hub
				const path = "[Gmail]/Drafts"
				if err := env.db.Tx(ctx, func(tx *store.Tx) error {
					return queueDraftDeletions(ctx, tx, env.a.acct.ID, store.Draft{
						MessageID: "draft@x", PendingPath: path, PendingTag: "tag",
					}, moved)
				}); err != nil {
					t.Fatal(err)
				}
				cmd := newCopyConn(exact(7, "draft@x", "tag"))
				tc.setup(cmd)
				if err := env.a.replay(ctx, cmd); err != nil {
					t.Fatal(err)
				}
				if cmd.moveDest != "" || cmd.stores != 0 || len(cmd.expunged) != 0 {
					t.Fatal("a refusal to prove ownership issued a destructive command")
				}
				err := env.a.m.settledOps(ctx, env.a.acct.ID)
				if moved && err != nil || !moved && !errors.Is(err, ErrConflict) {
					t.Fatalf("folder guard with moved=%t: %v", moved, err)
				}
				kept := slices.ContainsFunc(hub.Recent(activity.MaxRecent), func(e api.ActivityEntry) bool {
					return e.Kind == api.ActivityKindDraftcopykept && e.Path != nil && *e.Path == path &&
						e.Reason != nil && *e.Reason == api.DraftCopyKeptReasonNotproven
				})
				if kept != moved {
					t.Fatalf("kept-copy Activity=%t with moved=%t", kept, moved)
				}
			}
		})
	}
}

func TestGmailProvenCopyExpungeRefusalStillDefers(t *testing.T) {
	for _, moved := range []bool{false, true} {
		env := newGmailEnv(t)
		ctx := t.Context()
		if err := env.db.Tx(ctx, func(tx *store.Tx) error {
			return queueDraftDeletions(ctx, tx, env.a.acct.ID, store.Draft{
				MessageID: "draft@x", PendingPath: "[Gmail]/Drafts", PendingTag: "tag",
			}, moved)
		}); err != nil {
			t.Fatal(err)
		}
		cmd := newCopyConn(exact(7, "draft@x", "tag"))
		cmd.expungeErr = &imap.Error{Type: imap.StatusResponseTypeNo}
		if err := env.a.replay(ctx, cmd); err != nil {
			t.Fatal(err)
		}
		if cmd.stores != 1 {
			t.Fatalf("copy did not reach proven Trash cleanup: %d STOREs", cmd.stores)
		}
		if err := env.a.m.settledOps(ctx, env.a.acct.ID); !errors.Is(err, ErrConflict) {
			t.Fatalf("known Trash cleanup no longer retries with moved=%t: %v", moved, err)
		}
	}
}
