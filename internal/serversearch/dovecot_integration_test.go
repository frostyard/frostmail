//go:build integration

package serversearch_test

import (
	"crypto/rand"
	"net"
	"os"
	"strconv"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx"
)

// Run against a disposable dev Dovecot with plaintext IMAP, a static
// passdb (frostmail-test), and a separate maildir per username. The unique
// user holds only this test's seed mail; remove it with the dev container.
func TestDovecotServerSearch(t *testing.T) {
	addr := os.Getenv("FROSTMAIL_SEARCH_IT_ADDR")
	if addr == "" {
		t.Skip("FROSTMAIL_SEARCH_IT_ADDR is not set (disposable Dovecot)")
	}
	host, port, err := net.SplitHostPort(addr)
	check(t, err)
	p, err := strconv.Atoi(port)
	check(t, err)
	proveSearch(t, imapx.DialOptions{Host: host, Port: p, TLS: api.TLSModeInsecure,
		Username: "proof-" + rand.Text() + "@mailtest.test", Password: "frostmail-test"}, true)
}
