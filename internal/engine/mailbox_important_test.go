package engine_test

import (
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

func TestMailboxListIdentifiesGmailImportantByAttribute(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	ctx := t.Context()
	acct, err := c.Account().Create(ctx, createParams("test1@mailtest.test"))
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.ReplaceMailboxes(ctx, acct.ID, []store.ServerMailbox{
			{Path: "[Gmail]/Wichtig", Delimiter: "/", Role: api.MailboxRoleNone, Attrs: []string{`\important`}, Selectable: true},
			{Path: "Important", Role: api.MailboxRoleNone, Selectable: true},
		}); err != nil {
			return err
		}
		return tx.MarkGmailLabels(ctx, acct.ID)
	}); err != nil {
		t.Fatal(err)
	}
	boxes, err := c.Mailbox().List(ctx, &api.MailboxListParams{AccountID: &acct.ID})
	if err != nil || len(boxes) != 2 {
		t.Fatalf("list = %+v, %v; want two Gmail labels", boxes, err)
	}
	for _, box := range boxes {
		important := box.Important != nil && *box.Important
		if !box.Label || important != (box.Path == "[Gmail]/Wichtig") {
			t.Errorf("mailbox %q: label = %t, Important = %t", box.Path, box.Label, important)
		}
	}
}
