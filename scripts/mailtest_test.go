//go:build linux

package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMailtestRadicaleConfigPermissions(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	fakeIncus := `#!/bin/sh
set -eu
case "$*" in
    'info '*) exit 1 ;; # The container does not exist yet.
    'list '*) echo '192.0.2.10 (eth0)' ;;
    'file push - frostmail-mailtest/etc/radicale/config'*)
        cat >/dev/null
        printf '%s\n' "$*" >> "$INCUS_CALLS" ;;
    'file push - '*) cat >/dev/null ;;
    'exec frostmail-mailtest -- chown '*'/etc/radicale/config'|\
    'exec frostmail-mailtest -- systemctl restart radicale')
        printf '%s\n' "$*" >> "$INCUS_CALLS" ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "incus"), []byte(fakeIncus), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "bash", "../dev/incus/mailtest.sh", "up")
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "INCUS_CALLS="+calls)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mailtest up: %v\n%s", err, out)
	}
	got := strings.TrimSpace(readFile(t, dir, "calls"))
	want := `file push - frostmail-mailtest/etc/radicale/config --mode 0640
exec frostmail-mailtest -- chown root:radicale /etc/radicale/config
exec frostmail-mailtest -- systemctl restart radicale`
	if got != want {
		t.Errorf("Radicale config calls:\n%s\nwant:\n%s", got, want)
	}
}
