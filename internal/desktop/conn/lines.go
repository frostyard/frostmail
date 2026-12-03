package conn

import (
	"context"
	"net"
)

// DialLines connects to the target's maild and returns the connection
// itself, one JSON-RPC message a line in each direction, for a client whose
// JSON-RPC lives elsewhere: the Wails client's page (cmd/frostmail-wails,
// bridge.go). It sends no rpc.hello; the page does. A lodge connection
// carries each line as one text frame, as Dial's does.
func DialLines(ctx context.Context, t Target) (net.Conn, error) {
	if t.Lodge == nil {
		return dialLocalLines(ctx, t.Socket)
	}
	return dialLodge(ctx, *t.Lodge)
}
