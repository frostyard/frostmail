package store

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/frostyard/frostmail/api"
)

func TestExportCopiesTheDatabaseWithoutMigratingTheSource(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	src := filepath.Join(dir, "frostmail.db")
	d, err := Open(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	a := insertAccount(t, d, sampleAccount("a@mailtest.test"))
	if err := d.Tx(ctx, func(tx *Tx) error { return tx.SetSMTPMaxSize(ctx, a.ID, a.SMTP, 10_000_000) }); err != nil {
		t.Fatal(err)
	}
	oauth := sampleAccount("b@mailtest.test")
	oauth.Auth = api.AuthKindOAuth2
	insertAccount(t, d, oauth)
	known, err := KnownSchema()
	if err != nil || known < 2 {
		t.Fatalf("KnownSchema = %d, %v", known, err)
	}
	version, err := d.SchemaVersion(ctx)
	if err != nil || version != known {
		t.Fatalf("SchemaVersion = %d, %v; want %d", version, err, known)
	}
	storeID, err := d.StoreID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(dir, "copy.db")
	snap, err := Export(ctx, src, dst)
	if err != nil {
		t.Fatal(err)
	}
	want := []ExportedAccount{{ID: 1, Email: "a@mailtest.test"}, {ID: 2, Email: "b@mailtest.test", OAuth: true}}
	if snap.SchemaVersion != known || len(snap.Accounts) != 2 || snap.Accounts[0] != want[0] || snap.Accounts[1] != want[1] {
		t.Fatalf("Export = %+v, want schema %d and %+v", snap, known, want)
	}
	if snap.StoreID != storeID {
		t.Errorf("Snapshot.StoreID = %q, want %q", snap.StoreID, storeID)
	}
	if after, err := os.ReadFile(src); err != nil || !bytes.Equal(before, after) {
		t.Errorf("the source file changed: %v", err)
	}

	c, err := Open(ctx, dst)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	got, err := c.ListAccounts(ctx)
	if err != nil || len(got) != 2 || got[0].Email != "a@mailtest.test" || got[1].Email != "b@mailtest.test" || got[1].Auth != api.AuthKindOAuth2 {
		t.Fatalf("the copy lists %+v, %v", got, err)
	}

	if got[0].SMTPMaxSize != 10_000_000 {
		t.Errorf("the copy's SMTPMaxSize = %d, want 10000000", got[0].SMTPMaxSize)
	}

	// dst must be new.
	if _, err := Export(ctx, src, dst); err == nil {
		t.Error("Export over an existing file succeeded")
	}
	if _, err := Export(ctx, filepath.Join(dir, "missing.db"), filepath.Join(dir, "x.db")); err == nil {
		t.Error("Export of a missing database succeeded")
	}
	if _, err := os.Stat(filepath.Join(dir, "missing.db")); err == nil {
		t.Error("Export created the missing source")
	}
	if _, err := Export(ctx, src+"?x", filepath.Join(dir, "y.db")); err == nil {
		t.Error("Export of a path with ? succeeded")
	}
}

// A source with no store id row, or with no store_info table at all, exports
// an empty id and is not changed.
func TestExportWithoutAStoreID(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	src := filepath.Join(dir, "frostmail.db")
	d, err := Open(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	if snap, err := Export(ctx, src, filepath.Join(dir, "a.db")); err != nil || snap.StoreID != "" {
		t.Fatalf("Export with no row = %+v, %v; want an empty StoreID", snap, err)
	}
	if _, err := d.db.ExecContext(ctx, `DROP TABLE store_info`); err != nil {
		t.Fatal(err)
	}
	if snap, err := Export(ctx, src, filepath.Join(dir, "b.db")); err != nil || snap.StoreID != "" {
		t.Fatalf("Export with no table = %+v, %v; want an empty StoreID", snap, err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
}
