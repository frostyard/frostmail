package imapx

import (
	"errors"
	"math"
	"testing"

	"github.com/emersion/go-imap/v2"
)

func TestArchiveUIDBoundsBeforeExpansion(t *testing.T) {
	if _, _, err := archiveUIDs(&imap.SearchData{All: imap.UIDSet{{Start: 1, Stop: math.MaxUint32}}}); !errors.Is(err, ErrSearchTooBroad) {
		t.Fatalf("compacted huge SEARCH = %v", err)
	}
	if _, _, err := archiveUIDs(&imap.SearchData{All: imap.UIDSet{{Start: 1, Stop: 0}}}); err == nil {
		t.Fatal("dynamic SEARCH accepted")
	}
	got, limited, err := archiveUIDs(&imap.SearchData{All: imap.UIDSet{{Start: math.MaxUint32 - 50, Stop: math.MaxUint32}}})
	if err != nil || !limited || len(got) != 50 || got[0] != math.MaxUint32 || got[49] != math.MaxUint32-49 {
		t.Fatalf("bounded SEARCH = %v, limited=%v, %v", got, limited, err)
	}
}
