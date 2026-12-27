package store

import (
	"errors"
	"testing"

	"github.com/frostyard/frostmail/api"
)

// TestKeptCopyIDs: a dismissal deletes only its copy, whose ID no later
// copy takes; the copies outlive their collection and go with the account.
func TestKeptCopyIDs(t *testing.T) {
	ctx := t.Context()
	d, events := openTest(t)
	var acct Account
	keep := func(title string) error {
		return d.Tx(ctx, func(tx *Tx) error {
			return tx.KeepCopy(ctx, KeptCopy{AccountID: acct.ID, Collection: "Home", Kind: api.KeptKindEvent, Title: title, Source: []byte(title)})
		})
	}
	server := ServerConfig{Host: "h", Port: 993, TLS: api.TLSModeTLS, Username: "u"}
	if err := d.Tx(ctx, func(tx *Tx) (err error) {
		acct, err = tx.InsertAccount(ctx, Account{Kind: api.AccountKindIMAP, Email: "a@x.test", Auth: api.AuthKindPassword, IMAP: server, SMTP: server})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(keep("one"), keep("two")); err != nil {
		t.Fatal(err)
	}
	list, err := d.KeptCopies(ctx)
	if err != nil || len(list) != 2 || list[0].Title != "one" || list[1].Title != "two" {
		t.Fatalf("copies = %+v, %v", list, err)
	}
	last := list[1].ID
	*events = nil
	drop := func() error { return d.Tx(ctx, func(tx *Tx) error { return tx.DropKeptCopy(ctx, last) }) }
	if err := drop(); err != nil {
		t.Fatal(err)
	}
	if len(*events) != 1 || (*events)[0].Event != "kept.changed" {
		t.Errorf("events = %+v", *events)
	}
	if err := keep("three"); err != nil {
		t.Fatal(err)
	}
	if err := drop(); !errors.Is(err, ErrNotFound) {
		t.Errorf("the second dismissal = %v, want not found", err)
	}
	list, err = d.KeptCopies(ctx)
	if err != nil || len(list) != 2 || list[0].Title != "one" || list[1].Title != "three" || list[1].ID <= last {
		t.Fatalf("copies = %+v, %v", list, err)
	}
	if err := d.Tx(ctx, func(tx *Tx) error { return tx.DeleteAccount(ctx, acct.ID) }); err != nil {
		t.Fatal(err)
	}
	if list, err = d.KeptCopies(ctx); err != nil || len(list) != 0 {
		t.Errorf("after the account went: %+v, %v", list, err)
	}
}
