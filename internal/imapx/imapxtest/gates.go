package imapxtest

import (
	"sync"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
)

// Gates holds one APPEND one MOVE and one FETCH of a Mem server until a test releases
// them. A test arms a hold just before the command it means to catch, and so
// interleaves maild's work with a change on the server deterministically.
type Gates struct {
	mu         sync.Mutex
	appendHold *Hold
	moveHold   *Hold
	fetchHold  *Hold
}

// Hold is one held command: Reached is closed when the server has taken the
// command, and the command runs on after Release.
type Hold struct {
	Reached chan struct{}
	release chan struct{}
	once    sync.Once // closes release
	reached sync.Once // closes Reached
}

// Release lets the held command run.
func (h *Hold) Release() { h.once.Do(func() { close(h.release) }) }

// HoldAppend holds the next APPEND at the server, after it has read the
// command and before it runs it.
func (g *Gates) HoldAppend() *Hold {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.appendHold = &Hold{Reached: make(chan struct{}), release: make(chan struct{})}
	return g.appendHold
}

// HoldFetch holds every FETCH's reply from now until Release: the server
// runs the FETCH, then waits before the client sees the reply's completion.
// Reached is closed by the first one.
func (g *Gates) HoldFetch() *Hold {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fetchHold = &Hold{Reached: make(chan struct{}), release: make(chan struct{})}
	return g.fetchHold
}

// HoldMove holds the next MOVE after the server reads it, before executing it.
func (g *Gates) HoldMove() *Hold {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.moveHold = &Hold{Reached: make(chan struct{}), release: make(chan struct{})}
	return g.moveHold
}

func (g *Gates) takeMove() *Hold {
	g.mu.Lock()
	defer g.mu.Unlock()
	h := g.moveHold
	g.moveHold = nil
	return h
}

func (g *Gates) takeAppend() *Hold {
	g.mu.Lock()
	defer g.mu.Unlock()
	h := g.appendHold
	g.appendHold = nil
	return h
}

func (g *Gates) currentFetch() *Hold {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.fetchHold
}

// StartMemFullGated is StartMemFull whose APPENDs, MOVEs and FETCHes can be held
// with the returned Gates.
func StartMemFullGated(t testing.TB) (*Mem, *Gates) {
	t.Helper()
	gates := &Gates{}
	m := startMemWith(t, imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapMove: {}, imap.CapUIDPlus: {}, imap.CapESearch: {}},
		func(s imapserver.Session) imapserver.Session {
			return &holdSession{Session: s, gates: gates}
		})
	return m, gates
}

type holdSession struct {
	imapserver.Session
	gates *Gates
}

func (s *holdSession) Append(mailbox string, r imap.LiteralReader, options *imap.AppendOptions) (*imap.AppendData, error) {
	hold := s.gates.takeAppend()
	if hold != nil {
		close(hold.Reached)
		<-hold.release
	}
	return s.Session.Append(mailbox, r, options)
}

func (s *holdSession) Fetch(w *imapserver.FetchWriter, numSet imap.NumSet, options *imap.FetchOptions) error {
	hold := s.gates.currentFetch()
	err := s.Session.Fetch(w, numSet, options)
	if hold != nil {
		hold.reached.Do(func() { close(hold.Reached) })
		<-hold.release
	}
	return err
}

func (s *holdSession) Move(w *imapserver.MoveWriter, numSet imap.NumSet, dest string) error {
	if h := s.gates.takeMove(); h != nil {
		close(h.Reached)
		<-h.release
	}
	return s.Session.(imapserver.SessionMove).Move(w, numSet, dest)
}

func (s *holdSession) Namespace() (*imap.NamespaceData, error) {
	return s.Session.(imapserver.SessionNamespace).Namespace()
}
