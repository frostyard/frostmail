package engine_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

// TestKept lists a kept copy, saves its source to a file, which keeps the
// copy, and dismisses it.
func TestKept(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	ctx := t.Context()
	const source = "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Ann\r\nEND:VCARD\r\n"
	server := store.ServerConfig{Host: "h", Port: 993, TLS: api.TLSModeTLS, Username: "u"}
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		acct, err := tx.InsertAccount(ctx, store.Account{Kind: api.AccountKindIMAP, Email: "a@x.test", Auth: api.AuthKindPassword, IMAP: server, SMTP: server})
		if err != nil {
			return err
		}
		return tx.KeepCopy(ctx, store.KeptCopy{AccountID: acct.ID, Collection: "Friends", Kind: api.KeptKindContact, Title: "Ann",
			Reason: "HTTP 503", Source: []byte(source)})
	}); err != nil {
		t.Fatal(err)
	}
	list, err := c.Kept().List(ctx, &api.KeptListParams{})
	if err != nil || len(list) != 1 || list[0].Title != "Ann" || list[0].Kind != api.KeptKindContact ||
		list[0].Collection != "Friends" || list[0].Reason != "HTTP 503" || list[0].KeptAt.IsZero() {
		t.Fatalf("list = %+v, %v", list, err)
	}
	id := list[0].ID
	path := filepath.Join(t.TempDir(), "Ann.vcf")
	if err := c.Kept().Save(ctx, &api.KeptSaveParams{ID: id, Path: path}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != source {
		t.Errorf("file = %q, %v", got, err)
	}
	if err := c.Kept().Save(ctx, &api.KeptSaveParams{ID: id, Path: "Ann.vcf"}); code(err) != api.CodeInvalidParams {
		t.Errorf("a relative path = %v", err)
	}
	if err := c.Kept().Dismiss(ctx, &api.KeptDismissParams{ID: id}); err != nil {
		t.Fatalf("dismiss after a save: %v", err)
	}
	if err := c.Kept().Save(ctx, &api.KeptSaveParams{ID: id, Path: path}); code(err) != api.CodeNotFound {
		t.Errorf("saving a dismissed copy = %v", err)
	}
	if err := c.Kept().Dismiss(ctx, &api.KeptDismissParams{ID: id}); code(err) != api.CodeNotFound {
		t.Errorf("a second dismissal = %v", err)
	}
	if list, err := c.Kept().List(ctx, &api.KeptListParams{}); err != nil || len(list) != 0 {
		t.Errorf("list = %+v, %v", list, err)
	}
}
