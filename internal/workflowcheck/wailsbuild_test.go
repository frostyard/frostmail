package workflowcheck

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The Wails client a person runs is built with Wails' production tag
// (docs/plans/0022-the-wails-client-on-windows.md, Phase 3, row 16).
// Without it Wails runs in its debug mode: every web view has the engine's
// developer tools and its own menus on every element, and the app's pages
// come from the server that FRONTEND_DEVSERVER_URL names. The live tests
// run the same build, and TestNoDeveloperTools reads the engine's setting
// there; these tests hold the commands, which fail nothing by themselves
// when the tag goes.

var (
	goBuild        = regexp.MustCompile(`\bgo build\b`)
	productionTags = regexp.MustCompile(`^\s+-tags[ =]"?[\w,]*\bproduction\b`)
)

// buildsWithoutProduction lists the go build commands of a script or of a
// Makefile's lines that do not start with -tags naming production. A
// comment builds nothing.
func buildsWithoutProduction(name, text string) (builds int, problems []string) {
	for i, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		for _, at := range goBuild.FindAllStringIndex(line, -1) {
			builds++
			if !productionTags.MatchString(line[at[1]:]) {
				problems = append(problems, name+":"+strconv.Itoa(i+1)+" builds without -tags production: "+strings.TrimSpace(line))
			}
		}
	}
	return builds, problems
}

// wailsRecipes are the Makefile's lines that run a command in the Wails
// client's folder.
func wailsRecipes(makefile string) string {
	var lines []string
	for _, line := range strings.Split(makefile, "\n") {
		if strings.Contains(line, "cd $(WAILS) &&") {
			lines = append(lines, line)
		} else {
			lines = append(lines, "")
		}
	}
	return strings.Join(lines, "\n")
}

func TestTheWailsClientIsBuiltForProduction(t *testing.T) {
	root := filepath.Join("..", "..")
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	for name, text := range map[string]string{
		"scripts/build-wails-native.sh": read("scripts/build-wails-native.sh"),
		"Makefile":                      wailsRecipes(read("Makefile")),
	} {
		builds, problems := buildsWithoutProduction(name, text)
		if builds == 0 {
			t.Errorf("%s builds no Wails client: the check has no input", name)
		}
		for _, p := range problems {
			t.Error(p)
		}
	}
	// The live tests' builds take their tags from a default.
	for name, want := range map[string]string{
		"scripts/wails-live.sh":  "WAILS_LIVE_TAGS=${WAILS_LIVE_TAGS:-integration,production}",
		"scripts/wails-live.ps1": "[string]$Tags = 'integration,production'",
	} {
		if !strings.Contains(read(name), want) {
			t.Errorf("%s does not default its tags with %q: the live tests would run Wails' debug mode", name, want)
		}
	}
}

// The check itself: a build with no tag, one with another tag, and a
// build in a comment.
func TestBuildsWithoutProduction(t *testing.T) {
	for _, c := range []struct {
		text     string
		builds   int
		problems int
	}{
		{`CGO_ENABLED=1 go build -tags production -trimpath -o "$out" .`, 1, 0},
		{`go vet . && go build -tags integration,production -o x .`, 1, 0},
		{`CGO_ENABLED=1 go build -trimpath -o "$out" .`, 1, 1},
		{`go build -tags integration -o x . && go build -tags production -o y .`, 2, 1},
		{`go build -trimpath -tags production -o x .`, 1, 1},
		{`# go build -trimpath -o x .`, 0, 0},
	} {
		builds, problems := buildsWithoutProduction("x", c.text)
		if builds != c.builds || len(problems) != c.problems {
			t.Errorf("%q: %d builds and %d problems, want %d and %d: %v", c.text, builds, len(problems), c.builds, c.problems, problems)
		}
	}
}
