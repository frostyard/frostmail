//go:build linux

package scripts_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// uiDist is where the Go program embeds the Wails client's UI from, and so
// where the Flatpak's build must find the built files (ADR-0067).
const uiDist = "cmd/frostmail-wails/frontend/dist"

// flatpakJobs are the ui and flatpak jobs of .github/workflows/flatpak.yml.
func flatpakJobs(t *testing.T) (ui, flatpak struct {
	Needs yaml.Node     `yaml:"needs"`
	Steps []publishStep `yaml:"steps"`
}) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", ".github", "workflows", "flatpak.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Needs yaml.Node     `yaml:"needs"`
			Steps []publishStep `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &wf); err != nil {
		t.Fatalf("flatpak.yml: %v", err)
	}
	return wf.Jobs["ui"], wf.Jobs["flatpak"]
}

// The Flatpak's build has no network and no Node, so it cannot build the
// Wails client's UI. The workflow builds it first, from the frozen
// lockfile, and the flatpak job takes exactly those files, at the place the
// program embeds them from, before the build reads the checkout.
func TestFlatpakBuildTakesTheUIItsRunBuilt(t *testing.T) {
	ui, flatpak := flatpakJobs(t)

	built := slices.IndexFunc(ui.Steps, func(s publishStep) bool { return strings.Contains(s.Run, "make wails-ui") })
	if built < 0 {
		t.Fatal("the ui job never builds the UI (make wails-ui)")
	}
	kept := slices.IndexFunc(ui.Steps, func(s publishStep) bool { return strings.HasPrefix(s.Uses, "actions/upload-artifact@") })
	if kept < built {
		t.Fatalf("the ui job keeps its files at step %d, and builds them at %d", kept, built)
	}
	up := ui.Steps[kept].With
	if up["path"] != uiDist || up["if-no-files-found"] != "error" || up["name"] == "" {
		t.Errorf("the ui job keeps %v, want the files of %s, and a failure when there are none", up, uiDist)
	}
	// A re-run of the failed jobs keeps the ui job's result and runs the
	// flatpak job again, for up to 30 days after the run: the files must
	// still be there. A re-run of all jobs uploads them again under the
	// same name, which must replace the earlier ones, not fail.
	if days, err := strconv.Atoi(up["retention-days"]); err != nil || days < 30 {
		t.Errorf("the UI's files are kept for %q days, want at least the 30 days a job can be re-run in", up["retention-days"])
	}
	if up["overwrite"] != "true" {
		t.Errorf("the ui job's overwrite = %q, want true: a re-run of all jobs uploads the files again", up["overwrite"])
	}

	var needs []string
	switch flatpak.Needs.Kind {
	case yaml.ScalarNode:
		needs = []string{flatpak.Needs.Value}
	case yaml.SequenceNode:
		for _, n := range flatpak.Needs.Content {
			needs = append(needs, n.Value)
		}
	}
	if !slices.Contains(needs, "ui") {
		t.Errorf("the flatpak job needs %v, not the ui job: it would build without the UI", needs)
	}
	build := slices.IndexFunc(flatpak.Steps, func(s publishStep) bool {
		return strings.Contains(s.Uses, "flatpak/flatpak-github-actions/flatpak-builder")
	})
	if build < 0 {
		t.Fatal("the flatpak job never builds the Flatpak")
	}
	taken := slices.IndexFunc(flatpak.Steps, func(s publishStep) bool {
		return strings.HasPrefix(s.Uses, "actions/download-artifact@") && s.With["name"] == up["name"]
	})
	if taken < 0 || taken > build {
		t.Fatalf("the flatpak job takes the UI at step %d, and builds at %d: the UI must come first", taken, build)
	}
	if got := flatpak.Steps[taken].With["path"]; got != uiDist {
		t.Errorf("the flatpak job puts the UI at %q, want %q, where the program embeds it from", got, uiDist)
	}
}

// The manifest carries the built UI into the build with the checkout, and
// leaves the packages it was built from outside; its tests ask the
// installed program whether it holds a UI.
func TestFlatpakManifestBuildsAndChecksTheWailsClient(t *testing.T) {
	manifest := readFile(t, filepath.Join("..", "packaging", "flatpak"), stampManifest)
	for _, want := range []string{
		`scripts/build-wails-native.sh build/frostmail-wails`,
		`"install -Dm755 build/frostmail-wails /app/libexec/frostmail-wails"`,
		`"/app/libexec/frostmail-wails -version"`,
		`"cmd/frostmail-wails/frontend/node_modules"`,
	} {
		if !strings.Contains(manifest, want) {
			t.Errorf("the manifest does not hold %s", want)
		}
	}
	// The Flatpak held the NSGo client for 1 release, v0.13.0, and holds it
	// no longer (ADR-0067): the manifest neither builds nor installs it.
	for _, gone := range []string{"frostmail-nsgo", "build-nsgo-native.sh"} {
		if strings.Contains(manifest, gone) {
			t.Errorf("the manifest names %s: the Flatpak holds no NSGo client", gone)
		}
	}
	// The directory source must not skip the client's directory or the UI.
	for _, skipped := range []string{`"cmd"`, `"cmd/frostmail-wails"`, `"cmd/frostmail-wails/frontend"`, `"` + uiDist + `"`} {
		if strings.Contains(manifest, skipped) {
			t.Errorf("the manifest skips %s, which the build needs", skipped)
		}
	}
}
