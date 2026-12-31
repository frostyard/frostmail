package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDevelopmentFlatpakInstallerAndHostMaild(t *testing.T) {
	root := t.TempDir()
	write := func(path, contents string) {
		t.Helper()
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for _, name := range []string{"install.sh", "dev-paths.sh", "dev-mail.sh", "frostmail-dev", "org.frostyard.FrostmailDev.desktop"} {
		path := "packaging/flatpak/" + name
		write(path, read("../"+path))
	}
	for _, name := range []string{"32x32.png", "128x128.png", "icon.png"} {
		write("packaging/icons/"+name, "icon")
	}
	write("build/frostmail-wails", "app")
	write("build/wails-licenses/go/LICENSE", "go")
	write("build/wails-licenses/npm/LICENSE", "npm")
	write("prefix/bin/frostmail", "existing command")
	write("bin/flatpak", `#!/bin/sh
printf '%s\n' call "$@" >> "$HOME/flatpak-args"
`)
	write("build/maild", `#!/bin/sh
printf '%s\n' "$FROSTMAIL_SOCKET" "$FROSTMAIL_CACHE_DIR" "$FROSTMAIL_DATA_DIR" "$FROSTMAIL_SECRETS" "$FROSTMAIL_APP" "$FROSTMAIL_NOTIFICATION_APP_ID" "$@"
`)
	cache := filepath.Join(root, "cache with spaces", "frostmail-flatpak-dev")
	socket := filepath.Join(root, "run", "frostmail-flatpak-dev", "maild.sock")
	prefix := filepath.Join(root, "prefix")
	data := filepath.Join(root, "share", "frostmail-flatpak-dev")
	t.Setenv("PATH", filepath.Join(root, "bin")+":"+os.Getenv("PATH"))
	t.Setenv("HOME", root)
	t.Setenv("PREFIX", prefix)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(root, "run"))
	t.Setenv("XDG_CACHE_HOME", filepath.Dir(cache))
	t.Setenv("XDG_DATA_HOME", filepath.Dir(data))
	// These may be set in a developer's shell for an entirely different store.
	for key, value := range map[string]string{
		"FROSTMAIL_SOCKET": "/release/maild.sock", "FROSTMAIL_CACHE_DIR": "/release/cache",
		"FROSTMAIL_DATA_DIR": "/release/data", "FROSTMAIL_APP": "/release/frostmail", "FROSTMAIL_SECRETS": "secret-service",
		"FROSTMAIL_NOTIFICATION_APP_ID": "org.frostyard.Frostmail",
	} {
		t.Setenv(key, value)
	}
	run := func(name string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), filepath.Join(root, name), args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
		return string(out)
	}
	run("packaging/flatpak/install.sh")
	args := read(filepath.Join(root, "flatpak-args"))
	for _, want := range []string{
		"build-init\nbuild/flatpak-dev/app\norg.frostyard.FrostmailDev\n",
		"--bundle\nbuild/flatpak-dev/frostmail-dev.flatpak\n",
		"--command=frostmail-dev\n", "--env=FROSTMAIL_SOCKET=" + socket + "\n", "--env=FROSTMAIL_CACHE_DIR=" + cache + "\n",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("Flatpak did not receive %q:\n%s", want, args)
		}
	}
	var grants []string
	for line := range strings.SplitSeq(args, "\n") {
		if strings.HasPrefix(line, "--filesystem=") {
			grants = append(grants, line)
		}
	}
	if want := []string{"--filesystem=xdg-run/frostmail-flatpak-dev", "--filesystem=xdg-cache/frostmail-flatpak-dev:ro"}; !slices.Equal(grants, want) {
		t.Errorf("filesystem grants = %q, want %q", grants, want)
	}
	if got := read(filepath.Join(prefix, "bin", "frostmail")); got != "existing command" {
		t.Errorf("existing frostmail command was changed: %q", got)
	}
	wrapper := filepath.Join("prefix", "bin", "frostmail-dev")
	run(wrapper, "--open-message", "42")
	if got := read(filepath.Join(root, "flatpak-args")); !strings.HasSuffix(got, "call\nrun\n--user\norg.frostyard.FrostmailDev\n--open-message\n42\n") {
		t.Errorf("wrapper did not target Frostmail Dev:\n%s", got)
	}
	if got, want := run("packaging/flatpak/dev-mail.sh", "maild", "-version"), strings.Join([]string{socket, cache, data, "file", filepath.Join(root, wrapper), "org.frostyard.FrostmailDev", "-version", ""}, "\n"); got != want {
		t.Errorf("host maild got %q, want %q", got, want)
	}
}

func TestLegacyBundleRetirementStopsHostBeforeReplacingFlatpak(t *testing.T) {
	data, err := os.ReadFile("../docs/design/desktop.md")
	if err != nil {
		t.Fatal(err)
	}
	_, migration, found := strings.Cut(string(data), "### Retiring the old development bundle\n")
	if !found {
		t.Fatal("missing legacy bundle retirement instructions")
	}
	migration, _, _ = strings.Cut(migration, "\n##")
	for _, step := range []string{
		"`systemctl --user disable --now maild.service`",
		"`rm ~/.local/bin/frostmail`",
		"`--reinstall`",
		"`flatpak uninstall --user org.frostyard.Frostmail`",
		"**Do not use\n   `--delete-data`.**",
	} {
		_, rest, found := strings.Cut(migration, step)
		if !found {
			t.Fatalf("migration guide is missing %q in order", step)
		}
		migration = rest
	}
}
