package mailsync

import (
	"path/filepath"
	"testing"

	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/store"
)

func TestSentPathBeforeFirstSync(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "mail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mem := imapxtest.StartMemFull(t)
	cmd, err := imapx.Open(ctx, mem.DialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer cmd.Close()
	a := actor{m: &Manager{db: db}}
	if path, err := a.sentPath(ctx, cmd); err != nil || path != "Sent" {
		t.Fatalf("Sent path with no saved mailboxes = %q, %v; want Sent", path, err)
	}
}
