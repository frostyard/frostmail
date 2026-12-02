package imapx

import "testing"

func TestParseCopyHeaderMalformedIsUnproven(t *testing.T) {
	got := parseCopyHeader(7, []byte("Message-ID: <x@y>\r\nX-Frostmail-Copy\r\n\r\n"))
	if !got.Malformed || got.UID != 7 {
		t.Fatalf("parseCopyHeader(malformed) = %+v; want uid 7 malformed", got)
	}
	good := parseCopyHeader(8, []byte("Message-ID: <x@y>\r\nX-Frostmail-Copy: tag\r\n\r\n"))
	if good.Malformed || len(good.MessageIDs) != 1 || len(good.Tags) != 1 {
		t.Fatalf("parseCopyHeader(good) = %+v", good)
	}
}
