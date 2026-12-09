package imapxtest

import (
	"sync/atomic"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
)

// DropHeaders makes a memory server answer a header fetch with nothing, as
// when a UID the search listed disappears before the fetch reads it.
type DropHeaders struct {
	n    atomic.Int32
	used atomic.Int32
}

// Drop makes the next n header fetches (FETCH with ENVELOPE) return no data.
func (d *DropHeaders) Drop(n int32) { d.n.Store(n) }

// Dropped is how many header fetches Drop has emptied so far. A test that
// aims a drop at one fetch checks it was used, so the pass really asked the
// server for that UID and did not skip it for another reason.
func (d *DropHeaders) Dropped() int32 { return d.used.Load() }

// StartMemDropHeaders is StartMem whose header fetches Drop can empty.
func StartMemDropHeaders(t testing.TB) (*Mem, *DropHeaders) {
	t.Helper()
	drop := &DropHeaders{}
	m := startMemWith(t, imap.CapSet{imap.CapIMAP4rev1: {}}, func(s imapserver.Session) imapserver.Session {
		return &dropHeadersSession{Session: s, drop: drop}
	})
	return m, drop
}

type dropHeadersSession struct {
	imapserver.Session
	drop *DropHeaders
}

func (s *dropHeadersSession) Fetch(w *imapserver.FetchWriter, numSet imap.NumSet, options *imap.FetchOptions) error {
	if options.Envelope && s.drop.n.Add(-1) >= 0 {
		s.drop.used.Add(1)
		return nil
	}
	return s.Session.Fetch(w, numSet, options)
}
