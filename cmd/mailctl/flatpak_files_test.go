package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/internal/config"
)

func TestFlatpakSendAttachmentFailureExplainsMaildsAccess(t *testing.T) {
	t.Setenv("FLATPAK_ID", config.AppID)
	e := newSendEnv(t, 0)
	_, err := runWithStdin(t, "body", "--socket", e.srv.Socket, "send", "--to", "bob@x.test",
		"--attach", filepath.Join(t.TempDir(), "hidden.txt"))
	if err == nil {
		t.Fatal("send unexpectedly succeeded")
	}
	for _, want := range []string{"hidden.txt", "the draft is kept", "maild must be able to read", "desktop attachment chooser"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("send error %q did not explain %q", err, want)
		}
	}
	if got := len(e.smtp.Messages()); got != 0 {
		t.Errorf("sent %d messages after attachment failure", got)
	}
}

func TestFlatpakRulesImportOpenFailureSuggestsStdin(t *testing.T) {
	t.Setenv("FLATPAK_ID", config.AppID)
	_, err := runWithStdin(t, "", "rules", "import", filepath.Join(t.TempDir(), "hidden.json"))
	if err == nil || !strings.Contains(err.Error(), "rules import -") {
		t.Errorf("rules import error = %v, want the stdin alternative", err)
	}
}
