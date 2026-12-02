package imapxtest

import (
	"sync"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
)

// AppendHold holds every APPEND at the server until Release is closed, after
// Reached reports the first one.
type AppendHold struct {
	Reached chan struct{}
	Release chan struct{}
	once    sync.Once
}

// StartMemHoldingAppends is StartMem with an APPEND hold, for a test that needs
// to look at the database between a save's APPEND and its record.
func StartMemHoldingAppends(t testing.TB) (*Mem, *AppendHold) {
	t.Helper()
	hold := &AppendHold{Reached: make(chan struct{}), Release: make(chan struct{})}
	m := startMemWith(t, imap.CapSet{imap.CapIMAP4rev1: {}}, func(s imapserver.Session) imapserver.Session {
		return &holdingAppendSession{Session: s, hold: hold}
	})
	return m, hold
}

type holdingAppendSession struct {
	imapserver.Session
	hold *AppendHold
}

func (s *holdingAppendSession) Append(mailbox string, r imap.LiteralReader, options *imap.AppendOptions) (*imap.AppendData, error) {
	s.hold.once.Do(func() { close(s.hold.Reached) })
	<-s.hold.Release
	return s.Session.Append(mailbox, r, options)
}

// StartMemAfterAppend is StartMem that calls after once a successful APPEND
// has been stored, before the server answers the client. A test uses it to put
// another client's message after the one just saved.
func StartMemAfterAppend(t testing.TB, after func()) *Mem {
	t.Helper()
	return startMemWith(t, imap.CapSet{imap.CapIMAP4rev1: {}}, func(s imapserver.Session) imapserver.Session {
		return &afterAppendSession{Session: s, after: after}
	})
}

type afterAppendSession struct {
	imapserver.Session
	after func()
}

func (s *afterAppendSession) Append(mailbox string, r imap.LiteralReader, options *imap.AppendOptions) (*imap.AppendData, error) {
	data, err := s.Session.Append(mailbox, r, options)
	if err == nil {
		s.after()
	}
	return data, err
}
