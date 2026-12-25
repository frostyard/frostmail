//go:build integration

package main

import (
	"os"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/internal/config"
)

func TestNewerMailStoreInWindow(t *testing.T) {
	status := func() string {
		return ask(t, `return document.querySelector('[role="status"]')?.textContent`)
	}
	ready(t)
	waitFor(t, "the ordinary reconnect message before maild starts", func() bool {
		return strings.Contains(status(), "Reconnecting to maild")
	})

	// The startup marker that maild leaves when it refuses a newer store.
	marker := config.StoreTooNewMarker(live.host.getenv("FROSTMAIL_SOCKET"))
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(marker) })

	var got string
	t.Cleanup(func() { t.Logf("last window status: %s", got) })
	waitFor(t, "the window's update or restore advice", func() bool {
		got = status()
		return strings.Contains(got, "written by a newer version of Frostmail") &&
			strings.Contains(got, "Update Frostmail, or restore the backup you made before updating") &&
			!strings.Contains(got, "Reconnecting to maild")
	})
}
