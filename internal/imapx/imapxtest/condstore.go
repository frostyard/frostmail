package imapxtest

import (
	"bufio"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
)

// PollCounts counts the commands a test asks about: the passes over the
// watched mailbox and the work an expensive reconcile would send. It
// counts every connection through the proxy, so a test reads it as C1's
// work only while C2's one SELECT has already happened and its IDLE stays
// up; StatusInbox pins the watched mailbox out of the STATUS path.
type PollCounts struct {
	mu          sync.Mutex
	selects     int
	fetches     int
	searches    int
	statusInbox int
}

// Selects is how many SELECT or EXAMINE commands the client sent.
func (c *PollCounts) Selects() int { c.mu.Lock(); defer c.mu.Unlock(); return c.selects }

// Fetches is how many FETCH commands the client sent.
func (c *PollCounts) Fetches() int { c.mu.Lock(); defer c.mu.Unlock(); return c.fetches }

// Searches is how many SEARCH commands the client sent.
func (c *PollCounts) Searches() int { c.mu.Lock(); defer c.mu.Unlock(); return c.searches }

// StatusInbox is how many STATUS commands named INBOX. The watched mailbox
// must never have one: a STATUS is refused while another connection has it
// selected (RFC 3501 §6.3.10).
func (c *PollCounts) StatusInbox() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.statusInbox
}

func (c *PollCounts) count(command string) {
	upper := commandName(command)
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case strings.HasPrefix(upper, "SELECT "), strings.HasPrefix(upper, "EXAMINE "):
		c.selects++
	case strings.HasPrefix(upper, "UID FETCH"), strings.HasPrefix(upper, "FETCH "):
		c.fetches++
	case strings.HasPrefix(upper, "UID SEARCH"), strings.HasPrefix(upper, "SEARCH "):
		c.searches++
	}
	if strings.HasPrefix(upper, "STATUS ") && strings.Contains(upper, "INBOX") {
		c.statusInbox++
	}
}

// commandName is a command line without its tag.
func commandName(line string) string {
	_, command, ok := strings.Cut(strings.TrimSpace(line), " ")
	if !ok {
		return ""
	}
	return strings.ToUpper(command)
}

// StartMemCondStore is StartMem that advertises CONDSTORE and IDLE but never
// sends an IDLE update, so a test can prove the poll backstop syncs the
// watched mailbox. SELECT's (CONDSTORE) option is dropped on the way to the
// memory server, which has no CONDSTORE: the client still takes the fast
// path, and the server's counts stand in for it. The returned counts see
// the commands of the connection through Addr; DirectAddr is the memory
// server itself, for a test that appends.
func StartMemCondStore(t testing.TB) (*Mem, *PollCounts) {
	t.Helper()
	m := startMemConn(t,
		imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapCondStore: {}, imap.CapIdle: {}},
		func(_ *imapserver.Conn, s imapserver.Session) imapserver.Session {
			return &silentIdleSession{Session: s}
		})
	direct := m.Addr
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	counts := &PollCounts{}
	go func() {
		for {
			client, err := ln.Accept()
			if err != nil {
				return
			}
			go condStoreProxy(client, direct, counts)
		}
	}()
	m.DirectAddr = direct
	m.Addr = ln.Addr().String()
	return m, counts
}

// condStoreProxy carries one client to the memory server, dropping SELECT's
// CONDSTORE option and counting the commands a test watches.
func condStoreProxy(client net.Conn, upstream string, counts *PollCounts) {
	defer func() { _ = client.Close() }()
	server, err := net.Dial("tcp", upstream)
	if err != nil {
		return
	}
	defer func() { _ = server.Close() }()
	go func() {
		serverToClient(client, server)
		_ = client.Close()
	}()
	reader := bufio.NewReader(client)
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			command := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
			counts.count(command)
			if _, werr := io.WriteString(server, withoutCondStore(line)); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// serverToClient passes the server's bytes through, adding CONDSTORE to its
// CAPABILITY response (the memory server has no backend for it) and leaving
// literals untouched. It returns when either side closes.
func serverToClient(client, server net.Conn) {
	reader := bufio.NewReader(server)
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			if withCaps := addCondStoreCap(line); withCaps != line {
				line = withCaps
			}
			if _, werr := io.WriteString(client, line); werr != nil {
				return
			}
			if size, ok := literalSize(line); ok {
				if _, werr := io.CopyN(client, reader, size); werr != nil {
					return
				}
			}
		}
		if err != nil {
			return
		}
	}
}

// addCondStoreCap adds CONDSTORE to a CAPABILITY response.
func addCondStoreCap(line string) string {
	if !strings.HasPrefix(line, "* CAPABILITY ") || strings.Contains(line, "CONDSTORE") {
		return line
	}
	end := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	return end + " CONDSTORE\r\n"
}

// literalSize returns the size a server line announces, as in "{123}".
func literalSize(line string) (int64, bool) {
	end := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if !strings.HasSuffix(end, "}") {
		return 0, false
	}
	open := strings.LastIndexByte(end, '{')
	if open < 0 || open+1 >= len(end)-1 {
		return 0, false
	}
	n, err := strconv.ParseInt(end[open+1:len(end)-1], 10, 64)
	return n, err == nil
}

// withoutCondStore drops the CONDSTORE-only parts of a command, which the
// memory server does not parse: the SELECT option, the FETCH items MODSEQ and
// CHANGEDSINCE, and STATUS's HIGHESTMODSEQ.
func withoutCondStore(line string) string {
	command := commandName(line)
	switch {
	case strings.HasPrefix(command, "SELECT "), strings.HasPrefix(command, "EXAMINE "):
		line = strings.Replace(line, " (CONDSTORE)", "", 1)
	case strings.HasPrefix(command, "UID FETCH "), strings.HasPrefix(command, "FETCH "):
		line = strings.Replace(line, " MODSEQ", "", 1)
		if at := strings.Index(line, " (CHANGEDSINCE "); at >= 0 {
			if end := strings.Index(line[at:], ")"); end >= 0 {
				line = line[:at] + line[at+end+1:]
			}
		}
	case strings.HasPrefix(command, "STATUS "):
		line = strings.Replace(line, " HIGHESTMODSEQ", "", 1)
	}
	return line
}

// silentIdleSession keeps an IDLE open but reports no updates, as a watch
// the server stopped reporting on.
type silentIdleSession struct {
	imapserver.Session
}

func (s *silentIdleSession) Idle(_ *imapserver.UpdateWriter, stop <-chan struct{}) error {
	<-stop
	return nil
}

// StartMemCondStoreRefusingStore is StartMemCondStore whose STORE answers a
// healthy NO, for a deferred replay while the poll backstop keeps running.
func StartMemCondStoreRefusingStore(t testing.TB) (*Mem, *PollCounts) {
	t.Helper()
	m := startMemConn(t,
		imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapCondStore: {}, imap.CapIdle: {}},
		func(_ *imapserver.Conn, s imapserver.Session) imapserver.Session {
			return &refusingStoreSession{Session: &silentIdleSession{Session: s}}
		})
	direct := m.Addr
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	counts := &PollCounts{}
	go func() {
		for {
			client, err := ln.Accept()
			if err != nil {
				return
			}
			go condStoreProxy(client, direct, counts)
		}
	}()
	m.DirectAddr = direct
	m.Addr = ln.Addr().String()
	return m, counts
}

type refusingStoreSession struct{ imapserver.Session }

func (s *refusingStoreSession) Store(_ *imapserver.FetchWriter, _ imap.NumSet, _ *imap.StoreFlags, _ *imap.StoreOptions) error {
	return &imap.Error{Type: imap.StatusResponseTypeNo, Text: "STORE refused"}
}
