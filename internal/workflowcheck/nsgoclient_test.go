package workflowcheck

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The NSGo client is gone from the repository (ADR-0069;
// docs/plans/0022-the-wails-client-on-windows.md, Phase 6): its folder, its
// module, its build script and its make targets. Nothing that runs may still
// call one of them: a caller left behind fails only when someone runs it.

// nsgoClient names what built, tested or ran the NSGo client.
var nsgoClient = []namedCall{
	{regexp.MustCompile(`\bnsgo-(build(-windows)?|test|live|pictures)\b`), "a make target of the NSGo client"},
	{regexp.MustCompile(`\bbuild-nsgo-native\.sh\b`), "scripts/build-nsgo-native.sh, the NSGo client's build"},
	{regexp.MustCompile(`\bcmd/frostmail-nsgo\b`), "cmd/frostmail-nsgo, the NSGo client's folder"},
	{regexp.MustCompile(`\bgo tool nsgo\b`), "NSGo's tool"},
	{regexp.MustCompile(`\bbuild/frostmail-nsgo\b`), "build/frostmail-nsgo, the NSGo client's program"},
}

// TestNothingBuildsTheNSGoClient reads the Makefile and every workflow.
func TestNothingBuildsTheNSGoClient(t *testing.T) {
	root := filepath.Join("..", "..")
	files := []string{filepath.Join(root, "Makefile")}
	workflows, err := filepath.Glob(filepath.Join(root, ".github", "workflows", "*.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(workflows) == 0 {
		t.Fatal("no workflow found: the check has no input")
	}
	files = append(files, workflows...)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		name, err := filepath.Rel(root, f)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range callers(filepath.ToSlash(name), string(data), nsgoClient) {
			t.Error(p)
		}
	}
	t.Logf("read the Makefile and %d workflows", len(workflows))
}

// TestNSGoClientCallers: the lines that were in the Makefile and in ci.yml
// before the client went are found, and the lines of what is left are not.
func TestNSGoClientCallers(t *testing.T) {
	for _, tc := range []struct {
		name, file, text string
		want             int
	}{
		{"ci.yml still cross-builds the NSGo client", ".github/workflows/ci.yml",
			"      - name: Cross-build the Windows client\n        run: make nsgo-build-windows\n", 1},
		{"ci.yml still runs the NSGo client's suites", ".github/workflows/ci.yml",
			"      - run: make nsgo-test nsgo-build\n      - run: make nsgo-live\n", 2},
		{"the Windows job still runs the NSGo build script", ".github/workflows/ci.yml",
			"          GOOS=windows GOARCH=amd64 CGO_ENABLED=0 scripts/build-nsgo-native.sh build/windows/frostmail.exe\n", 1},
		{"a workflow still reads the NSGo client's module", ".github/workflows/ci.yml",
			"          go-version-file: cmd/frostmail-nsgo/go.mod\n", 1},
		{"the Makefile's ci target still needs the NSGo client", "Makefile",
			"ci: verify nsgo-test wails-ui-check\n", 1},
		{"a make target still builds the NSGo client", "Makefile",
			"app-build: nsgo-build ## Build the app binary\n", 1},
		{"a recipe still runs NSGo's tool", "Makefile",
			"\tcd somewhere && go tool nsgo test -target linux\n", 1},
		{"a comment calls nothing", "Makefile",
			"# make nsgo-build went with cmd/frostmail-nsgo.\n", 0},
		{"a workflow's comment calls nothing", ".github/workflows/ci.yml",
			"      # The NSGo client's job had this name (make nsgo-test)\n        run: make wails-test IN_NSL='sh -c' # not make nsgo-test\n", 0},
		{"a job's name calls nothing", ".github/workflows/ci.yml",
			"  wails:\n    name: Desktop app (make nsgo-test)\n", 0},
		{"the lines of what is left", "Makefile",
			"wails-build-windows: wails-ui\n\t$(IN_NSL) 'cd $(WAILS) && go build -tags production -o ../../build/windows/frostmail.exe .'\n" +
				"\t\t--absent '$(DEB_WEB)/nsgo.json' --absent '$(DEB_WEB)/assets/nsgo.*.js' \\\n", 0},
	} {
		got := callers(tc.file, tc.text, nsgoClient)
		if len(got) != tc.want {
			t.Errorf("%s: %d callers found, want %d: %q", tc.name, len(got), tc.want, got)
		}
	}
}

// TestNoModuleNeedsNSGo reads every go.mod and go.sum of the repository's
// own modules: none names NSGo, and none names frostui, whose kit only the
// NSGo client took.
func TestNoModuleNeedsNSGo(t *testing.T) {
	root := filepath.Join("..", "..")
	mods := []string{filepath.Join(root, "go.mod")}
	more, err := filepath.Glob(filepath.Join(root, "cmd", "*", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	mods = append(mods, more...)
	if len(more) == 0 {
		t.Fatal("no module under cmd/ found: the Wails client's is missing, and the check has no input")
	}
	for _, mod := range mods {
		for _, f := range []string{mod, strings.TrimSuffix(mod, ".mod") + ".sum"} {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			name, err := filepath.Rel(root, f)
			if err != nil {
				t.Fatal(err)
			}
			for i, line := range strings.Split(string(data), "\n") {
				for _, gone := range []string{"github.com/nsgo-dev/nsgo", "github.com/frostyard/frostui"} {
					if strings.Contains(line, gone) {
						t.Errorf("%s:%d names %s: %s", filepath.ToSlash(name), i+1, gone, strings.TrimSpace(line))
					}
				}
			}
		}
	}
	t.Logf("read %d modules", len(mods))
}
