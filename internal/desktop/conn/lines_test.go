//go:build !windows && !js

package conn

import (
	"bufio"
	"net"
	"path/filepath"
	"testing"
)

// DialLines hands over the connection as it is: the first line maild reads
// is the caller's own, not an rpc.hello the dialer sent.
func TestDialLinesSaysNothing(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "maild.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	first := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		line, _ := bufio.NewReader(c).ReadString('\n')
		first <- line
	}()
	c, err := DialLines(t.Context(), Target{Socket: socket})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	const mine = "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"rpc.hello\"}\n"
	if _, err := c.Write([]byte(mine)); err != nil {
		t.Fatal(err)
	}
	if got := <-first; got != mine {
		t.Errorf("maild first read %q, want the caller's own line", got)
	}
}

// With no maild at the socket, DialLines fails; it starts none on Linux.
func TestDialLinesWithNoMaild(t *testing.T) {
	if _, err := DialLines(t.Context(), Target{Socket: filepath.Join(t.TempDir(), "none.sock")}); err == nil {
		t.Fatal("a connection to no maild")
	}
}
