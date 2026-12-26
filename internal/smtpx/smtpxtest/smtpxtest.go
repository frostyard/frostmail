// Package smtpxtest runs an in-process SMTP submission server for tests of
// sending: it records accepted messages and can refuse or hold them, or
// drop the connection before replying to DATA.
package smtpxtest

import (
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"

	"github.com/frostyard/frostmail/api"
)

// Message is one accepted message.
type Message struct {
	From string
	To   []string
	Data []byte
}

// Server is a running test server. It accepts AUTH PLAIN with any user
// name and its password, over plain TCP.
type Server struct {
	Addr     string
	password string
	srv      *smtp.Server
	// Token, when set before mail is sent, is the access token XOAUTH2
	// accepts (offered next to PLAIN).
	Token string

	mu        sync.Mutex
	changed   chan struct{} // closed and replaced whenever state changes
	msgs      []Message
	rcpt      []error // replies for the next RCPT commands
	dataReply *smtp.SMTPError
	hold      *hold
	held      int
	loseReply func(Message)
}

// hold makes DATA wait until done is closed; accept is set before.
type hold struct {
	done   chan struct{}
	accept bool
}

// Start runs a server until the test ends.
func Start(t testing.TB, password string) *Server {
	t.Helper()
	s := &Server{password: password, changed: make(chan struct{})}
	srv := smtp.NewServer(s)
	s.srv = srv
	srv.Domain = "smtp.test"
	srv.AllowInsecureAuth = true
	srv.ReadTimeout = 10 * time.Second
	srv.WriteTimeout = 10 * time.Second
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.Addr = ln.Addr().String()
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		s.mu.Lock()
		if h := s.hold; h != nil {
			s.hold = nil
			close(h.done)
		}
		s.mu.Unlock()
		_ = srv.Close()
	})
	return s
}

// SetMaxSize sets the announced size limit in bytes; 0 announces no limit.
// Call it before any connection to the server.
func (s *Server) SetMaxSize(n int64) {
	s.srv.MaxMessageBytes = n
}

// Config is the account setting that reaches the server.
func (s *Server) Config(username string) *api.ServerConfig {
	host, port, _ := net.SplitHostPort(s.Addr)
	p, _ := strconv.Atoi(port)
	return &api.ServerConfig{Host: host, Port: int64(p), TLS: api.TLSModeInsecure, Username: username}
}

// Messages returns the accepted messages so far.
func (s *Server) Messages() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.msgs)
}

// wait waits until cond holds, failing the test after timeout.
func (s *Server) wait(t testing.TB, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.After(timeout)
	for {
		s.mu.Lock()
		ok, ch := cond(), s.changed
		s.mu.Unlock()
		if ok {
			return
		}
		select {
		case <-ch:
		case <-deadline:
			t.Fatalf("timed out after %v waiting for %s", timeout, what)
		}
	}
}

// WaitMessages waits until n messages were accepted and returns them.
func (s *Server) WaitMessages(t testing.TB, n int, timeout time.Duration) []Message {
	t.Helper()
	s.wait(t, timeout, strconv.Itoa(n)+" messages", func() bool { return len(s.msgs) >= n })
	return s.Messages()
}

// RefuseRecipients makes the next RCPT commands fail with these replies,
// one each, before accepting again.
func (s *Server) RefuseRecipients(errs ...*smtp.SMTPError) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range errs {
		s.rcpt = append(s.rcpt, e)
	}
}

// RefuseNextData responds with reply after reading the next complete message.
func (s *Server) RefuseNextData(reply *smtp.SMTPError) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dataReply = reply
}

// Hold makes DATA wait, once the whole message has arrived, until release
// is called: release(true) accepts every held message and release(false)
// refuses them with a 451.
func (s *Server) Hold() (release func(accept bool)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := &hold{done: make(chan struct{})}
	s.hold = h
	return func(accept bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.hold != h {
			return
		}
		s.hold = nil
		h.accept = accept
		close(h.done)
	}
}

// LoseNextDataReply accepts the next message, calls afterAccept (for example
// to file the provider's Sent copy), then closes the connection before the
// client gets a reply. A nil callback just drops the reply.
func (s *Server) LoseNextDataReply(afterAccept func(Message)) {
	if afterAccept == nil {
		afterAccept = func(Message) {}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loseReply = afterAccept
}

// WaitHeld waits until n messages are held in DATA.
func (s *Server) WaitHeld(t testing.TB, n int, timeout time.Duration) {
	t.Helper()
	s.wait(t, timeout, strconv.Itoa(n)+" held messages", func() bool { return s.held >= n })
}

func (s *Server) notify() { close(s.changed); s.changed = make(chan struct{}) }

// NewSession implements smtp.Backend.
func (s *Server) NewSession(c *smtp.Conn) (smtp.Session, error) { return &session{s: s, conn: c}, nil }

type session struct {
	s    *Server
	conn *smtp.Conn
	from string
	to   []string
}

func (ss *session) AuthMechanisms() []string { return []string{sasl.Plain, "XOAUTH2"} }

func (ss *session) Auth(mech string) (sasl.Server, error) {
	if mech == "XOAUTH2" {
		return &xoauth2{token: ss.s.Token}, nil
	}
	return sasl.NewPlainServer(func(_, _, pass string) error {
		if pass != ss.s.password {
			return &smtp.SMTPError{Code: 535, EnhancedCode: smtp.EnhancedCode{5, 7, 8}, Message: "bad credentials"}
		}
		return nil
	}), nil
}

func (ss *session) Mail(from string, _ *smtp.MailOptions) error {
	ss.from = from
	return nil
}

func (ss *session) Rcpt(to string, _ *smtp.RcptOptions) error {
	ss.s.mu.Lock()
	defer ss.s.mu.Unlock()
	if len(ss.s.rcpt) > 0 {
		err := ss.s.rcpt[0]
		ss.s.rcpt = ss.s.rcpt[1:]
		return err
	}
	ss.to = append(ss.to, to)
	return nil
}

func (ss *session) Data(r io.Reader) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	ss.s.mu.Lock()
	h := ss.s.hold
	if h != nil {
		ss.s.held++
		ss.s.notify()
	}
	ss.s.mu.Unlock()
	if h != nil {
		<-h.done
		if !h.accept {
			return &smtp.SMTPError{Code: 451, EnhancedCode: smtp.EnhancedCode{4, 3, 0}, Message: "held message dropped"}
		}
	}
	ss.s.mu.Lock()
	if reply := ss.s.dataReply; reply != nil {
		ss.s.dataReply = nil
		ss.s.mu.Unlock()
		return reply
	}
	msg := Message{From: ss.from, To: slices.Clone(ss.to), Data: data}
	ss.s.msgs = append(ss.s.msgs, msg)
	loseReply := ss.s.loseReply
	ss.s.loseReply = nil
	ss.s.notify()
	ss.s.mu.Unlock()
	if loseReply != nil {
		loseReply(msg)
		_ = ss.conn.Close()
	}
	return nil
}

func (ss *session) Reset() {
	ss.from, ss.to = "", nil
}

func (ss *session) Logout() error { return nil }

// xoauth2 accepts "user=…\x01auth=Bearer <Token>\x01\x01" for any user.
type xoauth2 struct {
	token   string
	refused bool
}

func (x *xoauth2) Next(response []byte) ([]byte, bool, error) {
	if x.refused {
		return nil, true, &smtp.SMTPError{Code: 535, EnhancedCode: smtp.EnhancedCode{5, 7, 8}, Message: "bad token"}
	}
	r := string(response)
	if x.token != "" && strings.HasPrefix(r, "user=") && strings.HasSuffix(r, "\x01auth=Bearer "+x.token+"\x01\x01") {
		return nil, true, nil
	}
	x.refused = true
	return []byte(`{"status":"401","schemes":"Bearer","scope":"https://mail.google.com/"}`), false, nil
}
