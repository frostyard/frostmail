package mailsync

import (
	"testing"

	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/store"
)

func TestProvenCopyUIDRejectsUnprovenCandidates(t *testing.T) {
	const tag = "TAG"
	for _, tc := range []struct {
		name    string
		headers []imapx.CopyHeader
		want    uint32
	}{
		{"exact", []imapx.CopyHeader{{UID: 7, MessageIDs: []string{"<x@y>"}, Tags: []string{tag}}}, 7},
		{"tag substring", []imapx.CopyHeader{{UID: 7, MessageIDs: []string{"<x@y>"}, Tags: []string{tag + "x"}}}, 0},
		{"wrong message id", []imapx.CopyHeader{{UID: 7, MessageIDs: []string{"<other-x@y>"}, Tags: []string{tag}}}, 0},
		{"duplicate tag fields", []imapx.CopyHeader{{UID: 7, MessageIDs: []string{"<x@y>"}, Tags: []string{tag, tag}}}, 0},
		{"duplicate exact candidates", []imapx.CopyHeader{
			{UID: 7, MessageIDs: []string{"<x@y>"}, Tags: []string{tag}},
			{UID: 8, MessageIDs: []string{"<x@y>"}, Tags: []string{tag}},
		}, 0},
		{"malformed", []imapx.CopyHeader{{UID: 7, Malformed: true}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := provenCopyUID("x@y", tag, tc.headers); got != tc.want {
				t.Fatalf("provenCopyUID = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestCopyToReplace covers the guards of a save's replaced copy: the first
// save replaces nothing, a copy recorded with UID 0 is still replaced by its
// tag, and the same copy recorded again replaces nothing.
func TestCopyToReplace(t *testing.T) {
	recorded := store.Draft{ServerUID: 3, ServerPath: "Drafts", ServerTag: "old"}
	for _, tc := range []struct {
		name    string
		prev    store.Draft
		newUID  uint32
		newTag  string
		want    store.DraftCopy
		wantYes bool
	}{
		{"first save has no copy", store.Draft{}, 4, "new", store.DraftCopy{}, false},
		{"a copy with uid 0 is replaced by its tag", store.Draft{ServerUID: 0, ServerPath: "Drafts", ServerTag: "old"},
			1, "new", store.DraftCopy{Path: "Drafts", UID: 0, MessageID: "draft@x", Tag: "old"}, true},
		{"another tag at the same uid is replaced", recorded, 3, "new",
			store.DraftCopy{Path: "Drafts", UID: 3, MessageID: "draft@x", Tag: "old"}, true},
		{"the same copy again replaces nothing", recorded, 3, "old", store.DraftCopy{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := copyToReplace(tc.prev, "draft@x", tc.newUID, tc.newTag)
			if ok != tc.wantYes || got != tc.want {
				t.Fatalf("copyToReplace = %+v, %v; want %+v, %v", got, ok, tc.want, tc.wantYes)
			}
		})
	}
}
