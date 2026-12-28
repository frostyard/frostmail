package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/internal/config"
	"golang.org/x/sys/unix"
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

func TestFlatpakExportRejectsTemporaryHome(t *testing.T) {
	var mem unix.Statfs_t
	if err := unix.Statfs("/dev/shm", &mem); err != nil || mem.Type != unix.TMPFS_MAGIC {
		t.Skipf("need /dev/shm on tmpfs: statfs = %v, type = %#x", err, mem.Type)
	}
	home, err := os.MkdirTemp("/dev/shm", "frostmail-export-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	newExportFixture(t)
	t.Setenv("HOME", home)
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(home, alias); err != nil {
		t.Fatal(err)
	}

	t.Run("Flatpak", func(t *testing.T) {
		t.Setenv("FLATPAK_ID", config.AppID)
		for name, parent := range map[string]string{"home": home, "symlink": alias} {
			t.Run(name, func(t *testing.T) {
				dir := filepath.Join(parent, name+"-export")
				out, err := runMailctl(t, "export", dir)
				if err == nil || !strings.Contains(err.Error(), "temporary storage") || !strings.Contains(err.Error(), "--filesystem=/absolute/host/parent:rw") {
					t.Errorf("export to %s: error = %v, want temporary storage and grant hint", dir, err)
				}
				if strings.Contains(out, "exported to ") {
					t.Errorf("export to %s reported success: %q", dir, out)
				}
				if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("export to %s left a destination: stat = %v", dir, err)
				}
			})
		}
	})
	dir := filepath.Join(home, "frostmail-export")
	t.Setenv("FLATPAK_ID", "")
	if out, err := runMailctl(t, "export", dir); err != nil || !strings.Contains(out, "exported to ") {
		t.Fatalf("host export to tmpfs = %q, %v", out, err)
	}
	t.Setenv("FLATPAK_ID", config.AppID)
	if out, err := runMailctl(t, "export", "--check", dir); err != nil || !strings.Contains(out, "ok: MANIFEST") {
		t.Fatalf("Flatpak check of readable export on tmpfs = %q, %v", out, err)
	}
}

func TestFlatpakManifestOpenFailureSuggestsReadGrant(t *testing.T) {
	newExportFixture(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := filepath.Join(t.TempDir(), "hidden-export")
	for _, cmd := range [][]string{{"import"}, {"export", "--check"}} {
		args := append(cmd, dir)
		t.Run(strings.Join(cmd, " "), func(t *testing.T) {
			for _, id := range []string{config.AppID, ""} {
				t.Setenv("FLATPAK_ID", id)
				_, err := runMailctl(t, args...)
				if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "MANIFEST is missing or unreadable") {
					t.Errorf("FLATPAK_ID=%q: error = %v, want missing MANIFEST", id, err)
				}
				if got := err != nil && strings.Contains(err.Error(), "--filesystem=/absolute/host/export:ro"); got != (id == config.AppID) {
					t.Errorf("FLATPAK_ID=%q: wrong read grant hint: %v", id, err)
				}
			}
		})
	}
}
