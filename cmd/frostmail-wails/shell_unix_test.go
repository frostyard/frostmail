//go:build !windows

package main

import (
	"net"
	"path/filepath"
	"testing"
)

// listenLocal listens where a local maild would: a Unix socket in dir.
func listenLocal(t *testing.T, dir string) (net.Listener, string) {
	t.Helper()
	socket := filepath.Join(dir, "maild.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln, socket
}
