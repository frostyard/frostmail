package engine

import "testing"

func TestDraftCopyTagMalformedHeaderIsUnprovable(t *testing.T) {
	raw := "Subject: malformed\r\nMessage-ID: <malformed@x.test>\r\nX-Frostmail-Copy\r\n\r\nbody\r\n"
	if _, untagged, provable := copyTag([]byte(raw)); provable || untagged {
		t.Fatalf("copyTag(malformed) = untagged %v provable %v; want unprovable", untagged, provable)
	}
}
