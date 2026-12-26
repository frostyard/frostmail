package imapxtest

import (
	"sync/atomic"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
)

// StartMemRefusingSentFetch is StartMem with a one-shot refusal of a Sent
// header fetch. The returned function arms the refusal.
func StartMemRefusingSentFetch(t testing.TB) (*Mem, func()) {
	t.Helper()
	var refuse atomic.Bool
	m := startMemWith(t, imap.CapSet{imap.CapIMAP4rev1: {}}, func(s imapserver.Session) imapserver.Session {
		return &sentFetchSession{Session: s, refuse: &refuse}
	})
	return m, func() { refuse.Store(true) }
}

type sentFetchSession struct {
	imapserver.Session
	refuse *atomic.Bool
	sent   bool
}

func (s *sentFetchSession) Select(mailbox string, opts *imap.SelectOptions) (*imap.SelectData, error) {
	data, err := s.Session.Select(mailbox, opts)
	s.sent = err == nil && mailbox == "Sent"
	return data, err
}

func (s *sentFetchSession) Fetch(w *imapserver.FetchWriter, nums imap.NumSet, opts *imap.FetchOptions) error {
	if s.sent && opts.Envelope && s.refuse.Swap(false) {
		return &imap.Error{Type: imap.StatusResponseTypeNo, Text: "Sent headers temporarily unavailable"}
	}
	return s.Session.Fetch(w, nums, opts)
}
