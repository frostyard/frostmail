package pimsync

import (
	"errors"
	"fmt"
	"io"
	"net"
	"testing"

	"github.com/frostyard/frostmail/internal/davx"
	"github.com/frostyard/frostmail/internal/graph"
	"github.com/frostyard/frostmail/internal/gtasks"
)

// TestNotWritten holds the verdicts notWritten gives.
func TestNotWritten(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want verdict
	}{
		{davx.ErrPrecondition, refused},
		{&davx.StatusError{Code: 403}, refused},
		{&graph.StatusError{Status: 403}, refused},
		{&gtasks.APIError{Status: 403}, refused},
		{errUnstorable, refused},
		{&davx.StatusError{Code: 503}, trouble},
		{&graph.StatusError{Status: 503}, trouble},
		{&gtasks.APIError{Status: 503}, trouble},
		{davx.ErrNotFound, trouble},
		{gtasks.ErrNotFound, trouble},
		{graph.ErrDeltaExpired, trouble},
		{davx.ErrUnauthorized, trouble},
		{errSignIn, trouble},
		{fmt.Errorf("%w: %w", errSignIn, &gtasks.APIError{Status: 403}), trouble},
		{&net.OpError{Op: "dial", Err: errors.New("no route to host")}, trouble},
		{&net.OpError{Op: "read", Err: errors.New("connection reset")}, unclear},
		{io.ErrUnexpectedEOF, unclear},
	} {
		if got := notWritten(fmt.Errorf("write: %w", tt.err)); got.verdict != tt.want {
			t.Errorf("%v: verdict %d, want %d", tt.err, got.verdict, tt.want)
		}
	}
}
