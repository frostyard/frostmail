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
// draft there (ADR-0065): new account, content and Message-ID, no server
// copy, the old copy's deletion queued in the old account, its failed
// Outbox rows gone, and draft.changed for both accounts. With an identity
// of its own account it is draft.update.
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
	if _, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, Content: moved}); code(err) != api.CodeConflict {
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
		{"a read-only account", api.DraftMoveParams{ID: d.ID, Content: withIdentity(moved, identRO.ID)}, api.CodeConflict},
		{"an unknown identity", api.DraftMoveParams{ID: d.ID, Content: withIdentity(moved, 9999)}, api.CodeInvalidParams},
		{"a subject with a line break", api.DraftMoveParams{ID: d.ID, Content: withSubject(moved, "Moved\r\nBcc: x@y.test")}, api.CodeInvalidParams},
		{"a missing draft", api.DraftMoveParams{ID: 9999, Content: moved}, api.CodeNotFound},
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
	got, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, Content: moved})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != d.ID || got.AccountID != b.ID || got.Content.IdentityID != identB.ID || got.Content.Subject != "Moved" || len(got.Attachments) != 1 {
		t.Fatalf("moved draft = %+v; want draft %d in account %d with its content and attachment", got, d.ID, b.ID)
	}
	after, err := srv.DB.GetDraft(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.MessageID == before.MessageID || !strings.HasSuffix(after.MessageID, "@second.test") {
		t.Errorf("Message-ID %q after the move (was %q); want a new one in the new identity's domain", after.MessageID, before.MessageID)
	}
	if after.ServerUID != 0 || !after.SavedAt.IsZero() || !after.UpdatedAt.After(before.UpdatedAt) {
		t.Errorf("server copy %d saved %v, updated %v (was %v); want no copy and a newer update", after.ServerUID, after.SavedAt, after.UpdatedAt, before.UpdatedAt)
	}
	ops, err := srv.DB.QueuedOps(ctx, a.ID, "delete")
	if err != nil || len(ops) != 1 || !strings.Contains(string(ops[0].Payload), `"uid":7`) {
		t.Errorf("account A's queued deletions = %+v, %v; want the old copy's (UID 7)", ops, err)
	}
	err = srv.DB.Tx(ctx, func(tx *store.Tx) error {
		rows, err := tx.OutboxOfDraft(ctx, d.ID)
		if err == nil && len(rows) != 0 {
			t.Errorf("outbox rows after the move = %+v; want the failed row gone", rows)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for acct, want := range map[int64]int{a.ID: 0, b.ID: 1} {
		list, err := c.Draft().Unsaved(ctx, &api.DraftUnsavedParams{AccountID: &acct})
		if err != nil || len(list) != want {
			t.Errorf("unsaved drafts of account %d = %+v, %v; want %d", acct, list, err, want)
		}
	}
	changed := map[int64]bool{}
	timeout := time.After(5 * time.Second)
	for !changed[a.ID] || !changed[b.ID] {
		select {
		case env := <-watch.Notifications():
			ev, err := api.DecodeEvent(env.Event, env.Data)
			if dc, ok := ev.(api.DraftChanged); err == nil && ok && dc.ID == d.ID && !dc.Deleted {
				changed[dc.AccountID] = true
			}
		case <-timeout:
			t.Fatalf("draft.changed after the move came for %v; want both accounts", changed)
		}
	}

	// An identity of the draft's own account is draft.update: the draft
	// keeps its account and Message-ID, and no copy is deleted.
	same := withSubject(moved, "Again")
	if _, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, Content: same}); err != nil {
		t.Fatal(err)
	}
	again, err := srv.DB.GetDraft(ctx, d.ID)
	if err != nil || again.AccountID != b.ID || again.MessageID != after.MessageID || again.Content.Subject != "Again" {
		t.Errorf("after a move within the account = %+v, %v; want an update", again, err)
	}
	if ops, err := srv.DB.QueuedOps(ctx, b.ID, "delete"); err != nil || len(ops) != 0 {
		t.Errorf("account B's queued deletions = %+v, %v; want none", ops, err)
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

// TestDraftMoveLeavesNoStaleWrite: after a draft moves, a caller that read
// it in the old account cannot change it there. An update with the old
// account's identity is refused and leaves the moved content, and an agent
// whose scope holds only the old account cannot delete or update it.
func TestDraftMoveLeavesNoStaleWrite(t *testing.T) {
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
	agent, _ := srv.DialAs(t, api.Caller{Kind: api.CallerKindAgent, Token: "t", Scope: api.Scope{Accounts: []int64{a.ID}, Write: true}})
	d, err := agent.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew, AccountID: &a.ID})
	if err != nil {
		t.Fatal(err)
	}
	stale := d.Content // as a window or the agent read it in account A
	ids, err := c.Identity().List(ctx, &api.IdentityListParams{AccountID: &b.ID})
	if err != nil || len(ids) == 0 {
		t.Fatalf("identities of B = %v, %v", ids, err)
	}
	moved := withSubject(withIdentity(d.Content, ids[0].ID), "Moved")
	if _, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, Content: moved}); err != nil {
		t.Fatal(err)
	}

	stale.Subject = "Stale"
	if _, err := c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: stale}); code(err) != api.CodeInvalidParams {
		t.Errorf("update with the old account's identity = %v; want invalidParams", err)
	}
	if _, err := agent.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: moved}); code(err) != api.CodeNotFound {
		t.Errorf("update by an agent of account A = %v; want notFound", err)
	}
	if err := agent.Draft().Delete(ctx, &api.DraftDeleteParams{ID: d.ID}); code(err) != api.CodeNotFound {
		t.Errorf("delete by an agent of account A = %v; want notFound", err)
	}
	got, err := srv.DB.GetDraft(ctx, d.ID)
	if err != nil || got.AccountID != b.ID || got.Content.Subject != "Moved" || got.Content.IdentityID != ids[0].ID {
		t.Fatalf("the moved draft = %+v, %v; want it unchanged in account %d", got, err, b.ID)
	}
}
