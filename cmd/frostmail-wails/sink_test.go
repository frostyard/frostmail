package main

import (
	"errors"
	"io"
	"net"
	"net/url"
	"slices"
	"testing"
	"time"
)

// The sink closes a connection and sends nothing: what a web view asks of
// its proxy goes nowhere.
func TestTheSinkAnswersNothing(t *testing.T) {
	s, err := openSink(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.ln.Close() })
	u, err := url.Parse(s.proxy())
	if err != nil || u.Scheme != "http" {
		t.Fatalf("the sink's proxy address is %q: %v", s.proxy(), err)
	}
	if ip := net.ParseIP(u.Hostname()); ip == nil || !ip.IsLoopback() {
		t.Fatalf("the sink listens at %q, want a loopback address", u.Host)
	}
	for _, ask := range []string{"CONNECT example.test:443 HTTP/1.1\r\nHost: example.test:443\r\n\r\n", "GET http://example.test/ HTTP/1.1\r\nHost: example.test\r\n\r\n", ""} {
		c, err := net.Dial("tcp", u.Host)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_, _ = io.WriteString(c, ask)
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		// The sink may close before it reads what was asked, which the
		// asker sees as a reset: an end all the same.
		got, err := io.ReadAll(c)
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			t.Errorf("after %q the sink left the connection open", ask)
		}
		if len(got) != 0 {
			t.Errorf("after %q the sink answered %q", ask, got)
		}
	}
}

// The arguments name the sink as the proxy, and take the loopback rule
// away: without "<-loopback>" a web view reaches this machine's ports past
// its proxy.
func TestTheSinksArguments(t *testing.T) {
	got := sinkArguments("http://127.0.0.1:4321")
	want := []string{"--proxy-server=http://127.0.0.1:4321", "--proxy-bypass-list=<-loopback>"}
	if !slices.Equal(got, want) {
		t.Errorf("the arguments are %q, want %q", got, want)
	}
}
