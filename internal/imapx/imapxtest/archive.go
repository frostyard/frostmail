package imapxtest

import (
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/frostyard/frostmail/internal/imapx"
)

// AppendAt seeds a message with a known INTERNALDATE (independent of its
// Date header). It is only for fixtures, never the daemon's search path.
func AppendAt(t testing.TB, opts imapx.DialOptions, folder, raw string, at time.Time) uint32 {
	t.Helper()
	c, err := imapx.Dial(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	cmd := c.Append(folder, int64(len(raw)), &imap.AppendOptions{Time: at})
	if _, err := cmd.Write([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := cmd.Wait()
	if err != nil {
		t.Fatal(err)
	}
	return uint32(data.UID)
}
