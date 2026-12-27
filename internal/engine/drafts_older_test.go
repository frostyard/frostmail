package engine_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

// olderDrafts is one account's Drafts, with what the draft saver and sync do.
type olderDrafts struct {
	t       *testing.T
	srv     *rpctest.Server
	c       *api.Client
	acct    int64
	mailbox int64
}

func newOlderDrafts(t *testing.T) *olderDrafts {
	t.Helper()
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	a, err := c.Account().Create(t.Context(), createParams("me@mailtest.test"))
	if err != nil {
		t.Fatal(err)
	}
	h := &olderDrafts{t: t, srv: srv, c: c, acct: a.ID}
	h.tx(func(ctx context.Context, tx *store.Tx) error {
		mbs, err := tx.ReplaceMailboxes(ctx, a.ID, []store.ServerMailbox{{Path: "Drafts", Role: api.MailboxRoleDrafts, Selectable: true}})
		if err == nil {
			h.mailbox = mbs[0].ID
		}
		return err
	})
	return h
}

func (h *olderDrafts) tx(fn func(context.Context, *store.Tx) error) {
	h.t.Helper()
	ctx := h.t.Context()
	if err := h.srv.DB.Tx(ctx, func(tx *store.Tx) error { return fn(ctx, tx) }); err != nil {
		h.t.Fatal(err)
	}
}

// draft makes a draft and returns its ID and Message-ID.
func (h *olderDrafts) draft() (int64, string) {
	h.t.Helper()
	ctx := h.t.Context()
	d, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew, AccountID: &h.acct})
	if err != nil {
		h.t.Fatal(err)
	}
	dr, err := h.srv.DB.GetDraft(ctx, d.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	return d.ID, dr.MessageID
}

// edit stores new text and returns the version it makes.
func (h *olderDrafts) edit(id int64, html string) time.Time {
	h.t.Helper()
	ctx := h.t.Context()
	d, err := h.c.Draft().Get(ctx, &api.DraftGetParams{ID: id})
	if err != nil {
		h.t.Fatal(err)
	}
	d.Content.HTML = html
	d, err = h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: id, Content: d.Content})
	if err != nil {
		h.t.Fatal(err)
	}
	return d.UpdatedAt
}

// accept records that the server took the version of at, as the saver does.
func (h *olderDrafts) accept(id int64, uid uint32, at time.Time) {
	h.t.Helper()
	h.tx(func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.RecordDraftServerCopy(ctx, id, "Drafts", uid, "tag", at)
		return err
	})
}

// store stores a copy dated at, as sync does: mail dates have whole seconds.
func (h *olderDrafts) store(uid uint32, msgid string, at time.Time) int64 {
	h.t.Helper()
	var id int64
	h.tx(func(ctx context.Context, tx *store.Tx) error {
		ids, err := tx.InsertHeaders(ctx, h.acct, h.mailbox, []store.MessageHeader{{UID: uid, MessageID: msgid,
			Date: at.Truncate(time.Second), InternalDate: time.Now(), Flags: store.Flags{Draft: true, Seen: true}}})
		if err == nil {
			id = ids[0]
		}
		return err
	})
	return id
}

func (h *olderDrafts) want(what string, ids ...int64) {
	h.t.Helper()
	got, err := h.c.Draft().OlderCopies(h.t.Context(), &api.DraftOlderCopiesParams{})
	if err != nil || !slices.Equal(got, ids) {
		h.t.Fatalf("%s: draft.olderCopies = %v, %v; want %v", what, got, err, ids)
	}
}

// TestOlderDraftCopies follows a draft's copies: one is older from the first
// edit after its save until it is removed, and a draft with no copy lists
// nothing, edited or not.
func TestOlderDraftCopies(t *testing.T) {
	h := newOlderDrafts(t)
	now := time.Now().Truncate(time.Second)
	h.srv.DB.Now = func() time.Time { return now }
	later := func() { now = now.Add(5 * time.Second) }

	id, msgid := h.draft()
	h.want("a new draft")
	later()
	first := h.edit(id, "<p>first</p>")
	h.want("a new draft with an edit and no copy")
	h.accept(id, 1, first)
	old := h.store(1, msgid, first)
	h.want("a saved draft")

	later()
	second := h.edit(id, "<p>second</p>")
	h.want("an edited draft", old)
	if dr, err := h.srv.DB.GetDraft(t.Context(), id); err != nil || !dr.UpdatedAt.Equal(second) || !dr.SavedAt.Equal(first) {
		t.Fatalf("draft after listing = %+v, %v; want the edit still to save", dr, err)
	}
	h.accept(id, 2, second)
	h.want("the server has the new copy, and sync has not stored it", old)
	fresh := h.store(2, msgid, second)
	h.want("both copies stored", old)
	h.tx(func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE id = ?`, old)
		return err
	})
	h.want("the new copy alone")
	later()
	h.edit(id, "<p>third</p>")
	h.want("the next edit", fresh)

	agent, _ := h.srv.DialAs(t, api.Caller{Kind: api.CallerKindAgent, Token: "t", Scope: api.Scope{All: true, Write: true}})
	if _, err := agent.Draft().OlderCopies(t.Context(), &api.DraftOlderCopiesParams{}); err == nil {
		t.Error("draft.olderCopies answered an agent")
	}
	if err := h.c.Draft().Delete(t.Context(), &api.DraftDeleteParams{ID: id}); err != nil {
		t.Fatal(err)
	}
	h.want("a discarded draft, whose copy still lingers")
}

// TestOlderDraftCopiesLimits shows what docs/design/send.md says is not
// listed; before the save, each copy is.
func TestOlderDraftCopiesLimits(t *testing.T) {
	t.Run("a copy saved in the same second", func(t *testing.T) {
		h := newOlderDrafts(t)
		now := time.Now().Truncate(time.Second)
		h.srv.DB.Now = func() time.Time { return now }
		id, msgid := h.draft()
		first := h.edit(id, "<p>first</p>")
		h.accept(id, 1, first)
		old := h.store(1, msgid, first)
		second := h.edit(id, "<p>second</p>")
		h.want("edited", old)
		h.accept(id, 2, second)
		h.want("saved")
	})
	t.Run("a copy without a Message-ID whose UID changed", func(t *testing.T) {
		h := newOlderDrafts(t)
		id, _ := h.draft()
		h.accept(id, 1, time.Now().Add(-time.Hour))
		old := h.store(1, "", time.Now().Add(-time.Hour))
		h.edit(id, "<p>edited</p>")
		h.want("edited", old)
		h.tx(func(ctx context.Context, tx *store.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE message_mailbox SET uid = 9 WHERE message_id = ?`, old)
			return err
		})
		h.want("its UID changed")
	})
}

// TestOlderDraftCopiesMatchesOnlyItsDraft: a Message-ID is an account's own,
// and a sent message keeps its draft's.
func TestOlderDraftCopiesMatchesOnlyItsDraft(t *testing.T) {
	h := newOlderDrafts(t)
	other, err := h.c.Account().Create(t.Context(), createParams("you@mailtest.test"))
	if err != nil {
		t.Fatal(err)
	}
	id, msgid := h.draft()
	at := h.edit(id, "<p>edited</p>")
	h.tx(func(ctx context.Context, tx *store.Tx) error {
		for _, m := range []struct {
			acct  int64
			path  string
			role  api.MailboxRole
			flags store.Flags
		}{
			{other.ID, "Drafts", api.MailboxRoleDrafts, store.Flags{Draft: true}},
			{h.acct, "Sent", api.MailboxRoleSent, store.Flags{Seen: true}},
		} {
			mbs, err := tx.ReplaceMailboxes(ctx, m.acct, []store.ServerMailbox{{Path: m.path, Role: m.role, Selectable: true}})
			if err != nil {
				return err
			}
			if _, err := tx.InsertHeaders(ctx, m.acct, mbs[0].ID, []store.MessageHeader{{UID: 1, MessageID: msgid,
				Date: at, InternalDate: at, Flags: m.flags}}); err != nil {
				return err
			}
		}
		return nil
	})
	h.want("another account's draft and a sent message")
}

// TestOlderDraftCopiesOfLargeDrafts: drafts with inline images, together more
// than an RPC message holds, do not keep a fourth draft's copy unmarked.
func TestOlderDraftCopiesOfLargeDrafts(t *testing.T) {
	h := newOlderDrafts(t)
	image := `<p><img src="data:image/png;base64,` + strings.Repeat("A", 6<<20) + `"></p>`
	var want []int64
	for uid, html := range []string{image, image, image, "<p>short</p>"} {
		id, msgid := h.draft()
		want = append(want, h.store(uint32(uid)+1, msgid, time.Now()))
		h.edit(id, html)
	}
	h.want("three large drafts and a short one", want...)
	if _, err := h.c.Draft().List(t.Context(), &api.DraftListParams{}); err == nil {
		t.Error("the drafts fit in one RPC message: make them larger")
	}
}
