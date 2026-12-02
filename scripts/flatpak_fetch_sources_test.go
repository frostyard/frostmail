//go:build linux

package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeFlatpakBuilder writes a fake flatpak-builder that records its arguments.
// It exits 1 for the first failFirst attempts unless permanent is set; it
// fails outright when called for anything but the download-only source phase.
func fakeFlatpakBuilder(t *testing.T) (dir, log string) {
	t.Helper()
	dir = t.TempDir()
	log = filepath.Join(dir, "calls")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$CALLS"
n=$(cat "$COUNT" 2>/dev/null || echo 0)
n=$((n + 1)); printf '%s\n' "$n" > "$COUNT"
case " $* " in
  *" --download-only "*) ;;
  *) echo "not the source phase: $*" >&2; exit 99 ;;
esac
if [ "$PERMANENT" = 1 ] || [ "$n" -le "$FAIL_FIRST" ]; then exit 1; fi
exit 0
`
	path := filepath.Join(dir, "flatpak-builder")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, log
}

func runFetch(t *testing.T, dir, log string, permanent bool, failFirst int, attempts string) (string, error) {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(root, "scripts", "flatpak-fetch-sources.sh"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"PATH="+dir+":"+os.Getenv("PATH"),
		"FLATPAK_FETCH_ATTEMPTS="+attempts,
		"FLATPAK_FETCH_DELAY=0",
		"FLATPAK_BUILD_DIR="+filepath.Join(dir, "build"),
		"FLATPAK_STATE_DIR="+filepath.Join(dir, "state"),
		"CALLS="+log,
		"COUNT="+filepath.Join(dir, "count"),
		"FAIL_FIRST="+itoa(failFirst),
		"PERMANENT="+map[bool]string{true: "1", false: "0"}[permanent],
	)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func calls(t *testing.T, log string) []string {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func TestFlatpakSourceFetchRetriesATransientFailure(t *testing.T) {
	dir, log := fakeFlatpakBuilder(t)
	out, err := runFetch(t, dir, log, false, 1, "3")
	got := calls(t, log)
	if len(got) != 2 {
		t.Fatalf("attempts = %d (%v), want 2 (fetch error: %v)\n%s", len(got), got, err, out)
	}
	if err != nil {
		t.Fatalf("fetch = %v\n%s", err, out)
	}
	for _, call := range got {
		if !strings.Contains(call, "--download-only") || !strings.Contains(call, "org.frostyard.Frostmail.json") {
			t.Fatalf("call = %q, want the download-only source phase", call)
		}
		if strings.Contains(call, "--install-deps-from") {
			t.Fatalf("call = %q installs runtime dependencies; the retry is source-only", call)
		}
	}
}

func TestFlatpakSourceFetchStopsAfterTheAttemptLimit(t *testing.T) {
	dir, log := fakeFlatpakBuilder(t)
	out, err := runFetch(t, dir, log, false, 99, "3")
	if err == nil {
		t.Fatalf("fetch succeeded on an exhausted source download:\n%s", out)
	}
	if got := calls(t, log); len(got) != 3 {
		t.Fatalf("attempts = %d (%v), want 3", len(got), got)
	}
}

func TestFlatpakSourceFetchFailsOnAPermanentSourceError(t *testing.T) {
	dir, log := fakeFlatpakBuilder(t)
	out, err := runFetch(t, dir, log, true, 0, "3")
	if err == nil {
		t.Fatalf("fetch succeeded on a permanent source error:\n%s", out)
	}
	if got := calls(t, log); len(got) != 3 {
		t.Fatalf("attempts = %d (%v), want 3", len(got), got)
	}
}

// The retry script only ever calls flatpak-builder --download-only, and the
// pinned build-and-test action stays a single step after it: a build or smoke
// failure is not wrapped by this retry.
func TestFlatpakRetryCoversOnlyTheSourceDownload(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	workflow, err := os.ReadFile(filepath.Join(root, ".github/workflows/flatpak.yml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(workflow)
	restore := strings.Index(text, "uses: actions/cache/restore@")
	fetch := strings.Index(text, "name: Fetch the Flatpak sources")
	build := strings.Index(text, "name: Build and test")
	if restore < 0 || fetch < 0 || build < 0 || restore >= fetch || fetch >= build {
		t.Fatalf("the cache restore, source fetch and build steps are not in order")
	}
	step := text[build:]
	if end := strings.Index(step, "\n      - name:"); end > 0 {
		step = step[:end]
	}
	if strings.Contains(step, "continue-on-error") || strings.Contains(step, "--download-only") ||
		strings.Contains(step, "scripts/flatpak-fetch-sources.sh") {
		t.Fatalf("the Build and test step is wrapped or retried:\n%s", step)
	}
	if !strings.Contains(step, "run-tests: true") || !strings.Contains(step, "restore-cache: false") {
		t.Fatalf("the build action lost its tests or its restore setting:\n%s", step)
	}
	if strings.Contains(step, "state-dir:") || strings.Contains(step, "build-dir:") {
		t.Fatalf("the build step changes the shared cache directory:\n%s", step)
	}
	script, err := os.ReadFile(filepath.Join(root, "scripts/flatpak-fetch-sources.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(script), "--install-deps-from") {
		t.Fatal("the source-only retry installs runtime dependencies")
	}
	// The restore and the action resolve the same key: the action appends the
	// architecture to its explicit cache-key.
	key := "flatpak-builder-${{ hashFiles('packaging/flatpak/org.frostyard.Frostmail.json', 'packaging/flatpak/go-sources.json') }}"
	if !strings.Contains(text[restore:fetch], key+"-x86_64") || !strings.Contains(step, "cache-key: "+key) {
		t.Fatalf("the restore key and the action cache-key do not resolve to the same key")
	}
}
