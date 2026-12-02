package mailsync

import (
	"testing"

	"github.com/frostyard/frostmail/internal/imapx"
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
