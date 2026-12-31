package imapx_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/imapx/replay"
)

func TestArchiveSearchBoundsPlainSEARCHReply(t *testing.T) {
	// A legacy SEARCH can be too big even though it contains few unique
	// UIDs. The byte budget, not the expansion limit, must stop this reply.
	script, err := replay.Parse(strings.NewReader(`S: * OK [CAPABILITY IMAP4rev1] ready
C: A1 LOGIN "anyone" "anything"
S: A1 OK [CAPABILITY IMAP4rev1] logged in
C: A2 CAPABILITY
S: * CAPABILITY IMAP4rev1
S: A2 OK capabilities
C: A3 EXAMINE INBOX
S: * 1 EXISTS
S: * OK [UIDVALIDITY 1] valid
S: A3 OK [READ-ONLY] selected
C: A4 UID SEARCH BEFORE "1-Oct-2026" TEXT "needle"
S: * SEARCH` + strings.Repeat(" 1", 36<<10) + `
S: A4 OK done
`))
	if err != nil {
		t.Fatal(err)
	}
	srv := replay.Start(t, script)
	s, err := imapx.OpenArchive(t.Context(), replayDial(srv), true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Disconnect()
	if _, err = s.Select(t.Context(), "INBOX"); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	got, limited, err := s.SearchOlder(t.Context(), cutoff, []imapx.ArchiveTerm{{Text: "needle"}})
	if got != nil || limited || !errors.Is(err, imapx.ErrSearchTooBroad) {
		t.Fatalf("oversized SEARCH = %v, limited=%v, %v", got, limited, err)
	}
}

func TestArchiveFindsFiftyAndLimitsLargeText(t *testing.T) {
	mem := imapxtest.StartMemFull(t)
	opts := mem.DialOptions()
	cutoff := time.Now().UTC().Truncate(24 * time.Hour)
	at := cutoff.Add(-24 * time.Hour)
	for i := 1; i <= 51; i++ {
		raw := fmt.Sprintf("Subject: Needle %d\r\nContent-Type: text/plain\r\n\r\n", i)
		if i == 51 {
			raw += strings.Repeat(strings.Repeat("x", 128)+"\r\n", 17000)
		}
		imapxtest.AppendAt(t, opts, "INBOX", raw, at)
	}
	ctx := t.Context()
	s, err := imapx.OpenArchive(ctx, opts, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Disconnect()
	if _, err := s.Select(ctx, "INBOX"); err != nil {
		t.Fatal(err)
	}
	hits, limited, err := s.SearchOlder(ctx, cutoff, []imapx.ArchiveTerm{{Field: "subject", Text: "needle"}})
	if err != nil || !limited || len(hits) != 50 || hits[0].Subject != "Needle 51" || hits[49].Subject != "Needle 2" {
		t.Fatalf("51 matches → %d hits, limited=%v, %v", len(hits), limited, err)
	}
	reader, err := imapx.OpenArchive(ctx, opts, false)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Disconnect()
	if _, err := reader.Select(ctx, "INBOX"); err != nil {
		t.Fatal(err)
	}
	text, err := reader.ArchiveText(ctx, hits[0].UID)
	if text != "" || !errors.Is(err, imapx.ErrArchiveReadLimit) {
		t.Fatalf("oversized text = %d bytes, %v", len(text), err)
	}
}
