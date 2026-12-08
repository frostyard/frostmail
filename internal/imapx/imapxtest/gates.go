package imapxtest

import (
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
)

// Gates holds one APPEND and one FETCH of a Mem server until a test releases
// them. A test arms a hold just before the command it means to catch, and so
// interleaves maild's work with a change on the server deterministically.
type Gates struct {
	mu               sync.Mutex
	appendHold       *Hold
	fetchHold        *Hold
	refuseCopySearch bool
}

// Hold is one held command: Reached is closed when the server has taken the
// command, and the command runs on after Release.
type Hold struct {
	Reached chan struct{}
	release chan struct{}
	once    sync.Once // closes release
	reached sync.Once // closes Reached
	refused bool      // read after release closes
	dropped bool      // read after release closes
}

// Release lets the held command run.
func (h *Hold) Release() { h.once.Do(func() { close(h.release) }) }

// RefuseAppend releases a held APPEND with a tagged NO.
func (h *Hold) RefuseAppend() {
	h.once.Do(func() {
		h.refused = true
		close(h.release)
	})
}

// DropAppend disconnects a held APPEND without giving the client a reply.
func (h *Hold) DropAppend() {
	h.once.Do(func() {
		h.dropped = true
		close(h.release)
	})
}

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

// RefuseCopySearch makes the next ownership-tag search return a tagged NO.
func (g *Gates) RefuseCopySearch() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.refuseCopySearch = true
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

// StartMemFullGated is StartMemFull whose APPENDs and FETCHes can be held
// with the returned Gates.
func StartMemFullGated(t testing.TB) (*Mem, *Gates) {
	t.Helper()
	gates := &Gates{}
	m := startMemConn(t, imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapMove: {}, imap.CapUIDPlus: {}, imap.CapESearch: {}},
		func(c *imapserver.Conn, s imapserver.Session) imapserver.Session {
			return &holdSession{Session: s, gates: gates, conn: c}
		})
	return m, gates
}

type holdSession struct {
	imapserver.Session
	gates *Gates
	conn  *imapserver.Conn
}

func (s *holdSession) Append(mailbox string, r imap.LiteralReader, options *imap.AppendOptions) (*imap.AppendData, error) {
	hold := s.gates.takeAppend()
	if hold != nil {
		close(hold.Reached)
		<-hold.release
		if hold.dropped {
			_ = s.conn.NetConn().Close()
			return nil, io.EOF
		}
		if hold.refused {
			if _, err := io.Copy(io.Discard, r); err != nil {
				return nil, err
			}
			return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Text: "test APPEND refusal"}
		}
	}
	return s.Session.Append(mailbox, r, options)
}

func (s *holdSession) Search(kind imapserver.NumKind, criteria *imap.SearchCriteria, options *imap.SearchOptions) (*imap.SearchData, error) {
	for _, header := range criteria.Header {
		if strings.EqualFold(header.Key, "X-Frostmail-Copy") {
			s.gates.mu.Lock()
			refuse := s.gates.refuseCopySearch
			s.gates.refuseCopySearch = false
			s.gates.mu.Unlock()
			if refuse {
				return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Text: "test copy SEARCH refusal"}
			}
			break
		}
	}
	return s.Session.Search(kind, criteria, options)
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
	return s.Session.(imapserver.SessionMove).Move(w, numSet, dest)
}

func (s *holdSession) Namespace() (*imap.NamespaceData, error) {
	return s.Session.(imapserver.SessionNamespace).Namespace()
}
