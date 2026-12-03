package main

import (
	"net"
	"os"
	"strconv"
	"testing"

	"github.com/Microsoft/go-winio"
)

// listenLocal listens where a local maild would: a named pipe, of the
// test's own name and never the user's own pipe.
func listenLocal(t *testing.T, _ string) (net.Listener, string) {
	t.Helper()
	pipe := `\\.\pipe\frostmail-shell-test-` + strconv.Itoa(os.Getpid())
	// A pipe holds what is written before its other end reads, as a
	// socket does, only when it has buffers.
	ln, err := winio.ListenPipe(pipe, &winio.PipeConfig{InputBufferSize: 65536, OutputBufferSize: 65536})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln, pipe
}
