package jsonrpc

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPrivateSocketAdmitsOnlyExpectedUID(t *testing.T) {
	// Use a real Unix peer. Comparing its kernel-supplied UID with a
	// different expected UID tests rejection without privileges or a
	// second user. In production Listen always supplies the daemon UID.
	for _, tc := range []struct {
		name  string
		other bool
	}{{"same UID", false}, {"different UID", true}} {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := os.MkdirTemp("", "uid-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			path := filepath.Join(dir, "rpc.sock")
			ln, err := Listen(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = ln.Close() }()
			l := ln.(*private)
			if l.uid != os.Getuid() {
				t.Fatalf("configured UID = %d, want own UID %d", l.uid, os.Getuid())
			}
			if tc.other {
				l.uid ^= 1
			}
			go func() {
				c, err := ln.Accept()
				if err == nil {
					defer func() { _ = c.Close() }()
					_, _ = c.Write([]byte{42})
				}
			}()
			client, err := net.Dial("unix", path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = client.Close() }()
			if err := client.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}
			var b [1]byte
			n, err := client.Read(b[:])
			if tc.other {
				if n != 0 || !errors.Is(err, io.EOF) {
					t.Fatalf("mismatched peer reached service: n=%d err=%v", n, err)
				}
			} else if n != 1 || b[0] != 42 || err != nil {
				t.Fatalf("own peer not served: n=%d byte=%d err=%v", n, b[0], err)
			}
		})
	}
}
