package engine_test

import (
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

// TestEditedDrafts: draft.edited names a draft by its copy's Message-ID, with
// its newest content, from the first edit after the copy was saved until
// that edit is saved too, so Drafts never passes an old copy for the newest.
func TestEditedDrafts(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	ctx := t.Context()
	a, err := c.Account().Create(ctx, createParams("me@mailtest.test"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew, AccountID: &a.ID})
	if err != nil {
		t.Fatal(err)
	}
	edited := func() []api.EditedDraft {
		t.Helper()
		list, err := c.Draft().Edited(ctx, &api.DraftEditedParams{})
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	edit := func(html string) time.Time {
		t.Helper()
		content := d.Content
		content.HTML = html
		got, err := c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: content})
		if err != nil {
			t.Fatal(err)
		}
		return got.UpdatedAt
	}
	// save records a copy of the version of at, as the draft saver does, and
	// stores it as sync does.
	var mailbox int64
	save := func(uid uint32, at time.Time) string {
		t.Helper()
		dr, err := srv.DB.GetDraft(ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		err = srv.DB.Tx(ctx, func(tx *store.Tx) error {
			if mailbox == 0 {
				mbs, err := tx.ReplaceMailboxes(ctx, a.ID, []store.ServerMailbox{{Path: "Drafts", Role: api.MailboxRoleDrafts, Selectable: true}})
				if err != nil {
					return err
				}
				mailbox = mbs[0].ID
			}
			if _, err := tx.RecordDraftServerCopy(ctx, d.ID, "Drafts", uid, "tag", at); err != nil {
				return err
			}
			_, err := tx.InsertHeaders(ctx, a.ID, mailbox, []store.MessageHeader{{UID: uid, MessageID: dr.MessageID,
				Date: at, InternalDate: at, Flags: store.Flags{Draft: true, Seen: true}}})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return dr.MessageID
	}

	if got := edited(); len(got) != 0 {
		t.Fatalf("an untouched draft is edited: %+v", got)
	}
	msgid := save(1, edit("<p>first</p>"))
	if got := edited(); len(got) != 0 {
		t.Fatalf("a saved draft is edited: %+v", got)
	}
	at := edit("<p>second</p>")
	got := edited()
	if len(got) != 1 || got[0].Draft.ID != d.ID || got[0].Draft.Content.HTML != "<p>second</p>" {
		t.Fatalf("draft.edited after an edit = %+v, want the draft with its newest text", got)
	}
	// The list's row carries the same Message-ID, which is how it finds the edit.
	ids, err := srv.DB.ViewIDs(ctx, store.ViewFilter{Role: "drafts"})
	if err != nil || len(ids) != 1 {
		t.Fatalf("Drafts holds %v, %v; want one copy", ids, err)
	}
	rows, err := c.Message().Summaries(ctx, &api.MessageSummariesParams{IDs: ids})
	if err != nil || len(rows) != 1 || rows[0].DraftMessageID == nil ||
		*rows[0].DraftMessageID != got[0].DraftMessageID || got[0].DraftMessageID != msgid {
		t.Fatalf("the copy's row = %+v, %v; want draftMessageId %q", rows, err, got[0].DraftMessageID)
	}
	// Listing it saved nothing.
	if dr, err := srv.DB.GetDraft(ctx, d.ID); err != nil || !dr.UpdatedAt.Equal(at) || dr.SavedAt.Equal(at) {
		t.Fatalf("draft after listing = %+v, %v; want the edit still to save", dr, err)
	}
	save(2, at)
	if got := edited(); len(got) != 0 {
		t.Fatalf("draft.edited after the edit was saved = %+v", got)
	}

	agent, _ := srv.DialAs(t, api.Caller{Kind: api.CallerKindAgent, Token: "t", Scope: api.Scope{All: true, Write: true}})
	if _, err := agent.Draft().Edited(ctx, &api.DraftEditedParams{}); err == nil {
		t.Error("draft.edited answered an agent")
	}
}
