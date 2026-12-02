package activity

import (
	"testing"

	"github.com/frostyard/frostmail/api"
)

func TestPathOnlyBelongsToDraftCopyKept(t *testing.T) {
	hub := New(nil)
	path := "Drafts"
	hub.Record(Entry{e: api.ActivityEntry{Kind: api.ActivityKindPushed, Path: &path}})
	got := hub.Recent(1)
	if len(got) != 1 || got[0].Path != nil {
		t.Fatalf("a path on another kind survived: %+v", got)
	}
}
