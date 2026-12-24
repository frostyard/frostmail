//go:build linux

package rpcserver

import (
	"log/slog"
	"net"

	"github.com/frostyard/frostmail/internal/jsonrpc"
)

// Listen creates the maild socket at path (docs/specs/rpc-protocol.md,
// Transport) with the local RPC runtime: mode 0600, in a directory that must be
// private (0700 and owned by the user; it is created if missing). A stale
// socket is replaced; a live one means maild is already running. Accept
// admits only processes of the user running maild, and closes the rest,
// logged to log.
func Listen(path string, log *slog.Logger) (net.Listener, error) {
	return jsonrpc.ListenWith(path, jsonrpc.ListenOptions{Name: "maild", Logger: log})
}
