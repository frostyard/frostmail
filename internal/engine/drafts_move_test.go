package engine_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

// TestDraftMove: draft.move with an identity of another account moves the
// draft there (ADR-0065): a new draft in that account with the content,
// the attachments and a new Message-ID, and no server copy; the old draft
// deleted, its copy's deletion queued in the old account and its failed
// Outbox rows gone; draft.changed for both. With an identity of its own
// account it is draft.update.
func TestDraftMove(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	ctx := t.Context()
	a, err := c.Account().Create(ctx, createParams("ann@first.test"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Account().Create(ctx, createParams("ann@second.test"))
	if err != nil {
		t.Fatal(err)
	}
	roParams := createParams("ann@readonly.test")
	roParams.ReadOnly = ptr(true)
	ro, err := c.Account().Create(ctx, roParams)
	if err != nil {
		t.Fatal(err)
	}
	identity := func(acct int64) api.Identity {
		t.Helper()
		ids, err := c.Identity().List(ctx, &api.IdentityListParams{AccountID: &acct})
		if err != nil || len(ids) == 0 {
			t.Fatalf("identities of account %d = %v, %v", acct, ids, err)
		}
		return ids[0]
	}
	identB, identRO := identity(b.ID), identity(ro.ID)

	d, err := c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew, AccountID: &a.ID,
		To: []api.Address{{Address: "ada@example.com"}}})
	if err != nil {
		t.Fatal(err)
	}
	content := d.Content
	content.Subject = "Hello"
	if _, err := c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: content}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(file, []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Draft().Attach(ctx, &api.DraftAttachParams{ID: d.ID, Path: file}); err != nil {
		t.Fatal(err)
	}
	// The draft's server copy is UID 7 in account A's Drafts mailbox.
	err = srv.DB.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.ReplaceMailboxes(ctx, a.ID, []store.ServerMailbox{{Path: "Drafts", Role: api.MailboxRoleDrafts, Selectable: true}}); err != nil {
			return err
		}
		return tx.SetDraftServerCopy(ctx, d.ID, 7, time.Now())
	})
	if err != nil {
		t.Fatal(err)
	}
	before, err := srv.DB.GetDraft(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}

	moved := content
	moved.IdentityID = identB.ID
	moved.Subject = "Moved"

	// A draft being sent does not move.
	item, err := c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, AccountID: b.ID, Content: moved}); code(err) != api.CodeConflict {
		t.Fatalf("move of a queued draft = %v, want conflict", err)
	}
	// A failed send does not stop the move, and its row goes with it.
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error { return tx.MoveOutbox(ctx, item.ID, "queued", "failed") }); err != nil {
		t.Fatal(err)
	}

	// Refused moves change nothing.
	refused := []struct {
		name string
		p    api.DraftMoveParams
		want api.ErrorCode
	}{
		{"a read-only account", api.DraftMoveParams{ID: d.ID, AccountID: ro.ID, Content: withIdentity(moved, identRO.ID)}, api.CodeConflict},
		{"an unknown identity", api.DraftMoveParams{ID: d.ID, AccountID: b.ID, Content: withIdentity(moved, 9999)}, api.CodeInvalidParams},
		{"a subject with a line break", api.DraftMoveParams{ID: d.ID, AccountID: b.ID, Content: withSubject(moved, "Moved\r\nBcc: x@y.test")}, api.CodeInvalidParams},
		{"a missing draft", api.DraftMoveParams{ID: 9999, AccountID: b.ID, Content: moved}, api.CodeNotFound},
		// The caller saw the identity in another account: it can be an ID
		// that was given again (ADR-0065).
		{"an identity of another account than the caller saw", api.DraftMoveParams{ID: d.ID, AccountID: ro.ID, Content: moved}, api.CodeConflict},
		{"an identity of the draft's account, seen in another", api.DraftMoveParams{ID: d.ID, AccountID: b.ID, Content: withIdentity(moved, before.Content.IdentityID)}, api.CodeConflict},
	}
	for _, r := range refused {
		if _, err := c.Draft().Move(ctx, &r.p); code(err) != r.want {
			t.Errorf("move to %s = %v, want code %d", r.name, err, r.want)
		}
	}
	if now, err := srv.DB.GetDraft(ctx, d.ID); err != nil || now.AccountID != a.ID || now.MessageID != before.MessageID || now.ServerUID != 7 {
		t.Fatalf("after the refused moves = %+v, %v; want it unchanged", now, err)
	}

	watch := srv.Dial(t)
	if _, err := watch.Events().Subscribe(ctx, nil); err != nil {
		t.Fatal(err)
	}
	got, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, AccountID: b.ID, Content: moved})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == d.ID || got.AccountID != b.ID || got.Content.IdentityID != identB.ID || got.Content.Subject != "Moved" ||
		len(got.Attachments) != 1 || got.Attachments[0].Filename != "notes.txt" {
		t.Fatalf("moved draft = %+v; want a new draft in account %d with the content and the attachment", got, b.ID)
	}
	if _, err := c.Draft().Get(ctx, &api.DraftGetParams{ID: d.ID}); code(err) != api.CodeNotFound {
		t.Errorf("the old draft after the move = %v; want notFound", err)
	}
	after, err := srv.DB.GetDraft(ctx, got.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.MessageID == before.MessageID || !strings.HasSuffix(after.MessageID, "@second.test") {
		t.Errorf("Message-ID %q after the move (was %q); want a new one in the new identity's domain", after.MessageID, before.MessageID)
	}
	if after.Kind != before.Kind || after.ServerUID != 0 || !after.SavedAt.IsZero() {
		t.Errorf("moved draft kind %q, server copy %d saved %v; want kind %q and no copy", after.Kind, after.ServerUID, after.SavedAt, before.Kind)
	}
	if after.Attachments[0].BlobID != before.Attachments[0].BlobID {
		t.Errorf("attachment blob %q, want %q", after.Attachments[0].BlobID, before.Attachments[0].BlobID)
	}
	// The old copy stays in A's Drafts mailbox: a move deletes no server
	// copy.
	if ops, err := srv.DB.QueuedOps(ctx, a.ID, "delete"); err != nil || len(ops) != 0 {
		t.Errorf("account A's queued deletions = %+v, %v; want none", ops, err)
	}
	if _, err := srv.DB.GetOutbox(ctx, item.ID); err == nil {
		t.Errorf("outbox row %d is still there; want the failed row gone", item.ID)
	}
	for acct, want := range map[int64]int{a.ID: 0, b.ID: 1} {
		list, err := c.Draft().Unsaved(ctx, &api.DraftUnsavedParams{AccountID: &acct})
		if err != nil || len(list) != want {
			t.Errorf("unsaved drafts of account %d = %+v, %v; want %d", acct, list, err, want)
		}
	}
	var deleted, created bool
	timeout := time.After(5 * time.Second)
	for !deleted || !created {
		select {
		case env := <-watch.Notifications():
			ev, err := api.DecodeEvent(env.Event, env.Data)
			if dc, ok := ev.(api.DraftChanged); err == nil && ok {
				deleted = deleted || dc.ID == d.ID && dc.AccountID == a.ID && dc.Deleted
				created = created || dc.ID == got.ID && dc.AccountID == b.ID && !dc.Deleted
			}
		case <-timeout:
			t.Fatalf("draft.changed after the move: old deleted %v, new %v; want both", deleted, created)
		}
	}

	// An identity of the draft's own account is draft.update: the draft
	// keeps its ID, account and Message-ID, and no copy is deleted.
	same := withSubject(moved, "Again")
	again, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: got.ID, AccountID: b.ID, Content: same})
	if err != nil || again.ID != got.ID || again.AccountID != b.ID || again.Content.Subject != "Again" {
		t.Fatalf("a move within the account = %+v, %v; want an update", again, err)
	}
	if now, err := srv.DB.GetDraft(ctx, got.ID); err != nil || now.MessageID != after.MessageID {
		t.Errorf("Message-ID after a move within the account = %+v, %v; want %q", now, err, after.MessageID)
	}
	if ops, err := srv.DB.QueuedOps(ctx, b.ID, "delete"); err != nil || len(ops) != 0 {
		t.Errorf("account B's queued deletions = %+v, %v; want none", ops, err)
	}
}

// TestMovedDraftIsGoneForItsOldID: a move deletes the old draft, so work
// that still holds the old ID (a window, an agent, a send) finds no draft,
// as after draft.delete; none of it can reach the moved draft through it.
func TestMovedDraftIsGoneForItsOldID(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	ctx := t.Context()
	a, err := c.Account().Create(ctx, createParams("ann@first.test"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Account().Create(ctx, createParams("ann@second.test"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew, AccountID: &a.ID,
		To: []api.Address{{Address: "ada@example.com"}}})
	if err != nil {
		t.Fatal(err)
	}
	ids, err := c.Identity().List(ctx, &api.IdentityListParams{AccountID: &b.ID})
	if err != nil || len(ids) == 0 {
		t.Fatalf("identities of B = %v, %v", ids, err)
	}
	stale := d.Content
	got, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, AccountID: b.ID, Content: withSubject(withIdentity(d.Content, ids[0].ID), "Moved")})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "late.txt")
	if err := os.WriteFile(file, []byte("late"), 0o600); err != nil {
		t.Fatal(err)
	}
	calls := map[string]error{}
	_, calls["update"] = c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: withSubject(stale, "Stale")})
	_, calls["move"] = c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, AccountID: a.ID, Content: stale})
	_, calls["attach"] = c.Draft().Attach(ctx, &api.DraftAttachParams{ID: d.ID, Path: file})
	_, calls["send"] = c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	calls["delete"] = c.Draft().Delete(ctx, &api.DraftDeleteParams{ID: d.ID})
	for name, err := range calls {
		if code(err) != api.CodeNotFound {
			t.Errorf("%s of the old draft = %v; want notFound", name, err)
		}
	}
	now, err := srv.DB.GetDraft(ctx, got.ID)
	if err != nil || now.AccountID != b.ID || now.Content.Subject != "Moved" || len(now.Attachments) != 0 {
		t.Fatalf("the moved draft = %+v, %v; want it unchanged in account %d", now, err, b.ID)
	}
}

func withIdentity(c api.DraftContent, id int64) api.DraftContent {
	c.IdentityID = id
	return c
}

func withSubject(c api.DraftContent, s string) api.DraftContent {
	c.Subject = s
	return c
}

// TestDraftMoveAgainAfterALostReply: a caller whose draft.move reply was
// lost calls it again with the old ID and the same account; maild returns
// the draft that holds the content now, also after more moves, and
// changes nothing: no second draft, and no write over newer content.
// Another account, or a draft that is gone, is notFound.
func TestDraftMoveAgainAfterALostReply(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	ctx := t.Context()
	a, err := c.Account().Create(ctx, createParams("ann@first.test"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Account().Create(ctx, createParams("ann@second.test"))
	if err != nil {
		t.Fatal(err)
	}
	identOf := func(acct int64) int64 {
		t.Helper()
		ids, err := c.Identity().List(ctx, &api.IdentityListParams{AccountID: &acct})
		if err != nil || len(ids) == 0 {
			t.Fatalf("identities of account %d = %v, %v", acct, ids, err)
		}
		return ids[0].ID
	}
	d, err := c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew, AccountID: &a.ID})
	if err != nil {
		t.Fatal(err)
	}
	toB := withIdentity(d.Content, identOf(b.ID))
	first, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, AccountID: b.ID, Content: withSubject(toB, "First")})
	if err != nil {
		t.Fatal(err)
	}
	// The reply was lost: the caller still holds d.ID.
	again, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, AccountID: b.ID, Content: withSubject(toB, "Again")})
	if err != nil || again.ID != first.ID || again.AccountID != b.ID || again.Content.Subject != "First" {
		t.Fatalf("move again = %+v, %v; want draft %d unchanged", again, err, first.ID)
	}
	if _, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, AccountID: a.ID, Content: withSubject(d.Content, "Back")}); code(err) != api.CodeNotFound {
		t.Errorf("move again into another account = %v; want notFound", err)
	}
	// The draft moves on; the first ID still names the draft that holds
	// its content.
	back, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: first.ID, AccountID: a.ID, Content: withSubject(d.Content, "Back")})
	if err != nil {
		t.Fatal(err)
	}
	late, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, AccountID: a.ID, Content: withSubject(d.Content, "Late")})
	if err != nil || late.ID != back.ID || late.Content.Subject != "Back" {
		t.Fatalf("move again after 2 moves = %+v, %v; want draft %d unchanged", late, err, back.ID)
	}
	if now, err := c.Draft().Get(ctx, &api.DraftGetParams{ID: back.ID}); err != nil || now.Content.Subject != "Back" {
		t.Errorf("draft %d after the calls again = %+v, %v; want it unchanged", back.ID, now, err)
	}
	if list, err := c.Draft().List(ctx, &api.DraftListParams{}); err != nil || len(list) != 1 {
		t.Errorf("drafts = %+v, %v; want 1", list, err)
	}
	if err := c.Draft().Delete(ctx, &api.DraftDeleteParams{ID: back.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, AccountID: a.ID, Content: d.Content}); code(err) != api.CodeNotFound {
		t.Errorf("move again after the delete = %v; want notFound", err)
	}
}
