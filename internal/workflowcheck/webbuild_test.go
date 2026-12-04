package workflowcheck

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Lodge's mail app is the React UI of cmd/frostmail-wails/frontend, built in
// its Lodge mode (ADR-0068; docs/plans/0021-the-react-ui-in-lodge.md, Phase
// 3). The NSGo client's web build, its loader in app/ and their make targets
// are gone, and nothing that runs may still call one of them: a caller left
// behind fails only when someone runs it.

// A named call is a pattern of a line that runs something, and what it runs.
type namedCall struct {
	pattern *regexp.Regexp
	what    string
}

// nsgoWebBuild names what built, checked or ran the NSGo web build.
var nsgoWebBuild = []namedCall{
	{regexp.MustCompile(`\bnsgo-lodge-app\b`), "make nsgo-lodge-app, which staged the NSGo web build"},
	{regexp.MustCompile(`\bnsgo-smoke\b`), "dev/lodge/nsgo-smoke.py, the NSGo web build's browser test"},
	{regexp.MustCompile(`\bGOOS=js\b|\bGOARCH=wasm\b`), "a build of Go code for js/wasm"},
	{regexp.MustCompile(`\bnsgo build\b.*-target web\b`), "NSGo's web build"},
	{regexp.MustCompile(`(^|[^-\w])ui-(check|test|vitest|fmt)\b`), "a make target of the loader in app/"},
	{regexp.MustCompile(`\bcd app &&`), "a command run in app/, where the loader was"},
}

// nsgoWebBuildCallers lists the lines of a Makefile or a workflow that still
// call the NSGo web build. A comment calls nothing: the Makefile's lines
// that start with #, and a workflow's text after a #. Neither does a
// workflow's name, of a job or of a step: the job "App UI (make ui-check)"
// keeps the name of the required check, and runs the React UI's checks.
func nsgoWebBuildCallers(name, text string) []string {
	return callers(name, text, nsgoWebBuild)
}

// callers lists the lines of a Makefile or a workflow that match one of the
// named calls, by nsgoWebBuildCallers' rule for what a comment and a name
// are.
func callers(name, text string, calls []namedCall) []string {
	var problems []string
	for i, line := range strings.Split(text, "\n") {
		code := line
		if strings.HasPrefix(strings.TrimSpace(code), "#") {
			continue
		}
		if strings.HasSuffix(name, ".yml") {
			code, _, _ = strings.Cut(code, " #")
			if strings.HasPrefix(strings.TrimPrefix(strings.TrimSpace(code), "- "), "name:") {
				continue
			}
		}
		for _, n := range calls {
			if n.pattern.MatchString(code) {
				problems = append(problems, name+":"+strconv.Itoa(i+1)+" names "+n.what+": "+strings.TrimSpace(line))
			}
		}
	}
	return problems
}

// TestNothingCallsTheNSGoWebBuild reads the Makefile and every workflow.
func TestNothingCallsTheNSGoWebBuild(t *testing.T) {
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
		for _, p := range nsgoWebBuildCallers(name, string(data)) {
			t.Error(p)
		}
	}
	t.Logf("read the Makefile and %d workflows", len(workflows))
}

// TestNSGoWebBuildCallers: the lines that were in the Makefile and in ci.yml
// before the switch are found, and the lines of the React build are not.
func TestNSGoWebBuildCallers(t *testing.T) {
	for _, tc := range []struct {
		name, file, text string
		want             int
	}{
		{"ci.yml still stages the NSGo web build", ".github/workflows/ci.yml",
			"      - name: Build the Lodge app with the shared client\n        run: make nsgo-lodge-app IN_NSL='sh -c'\n", 1},
		{"nsgo-test still builds for js/wasm", "Makefile",
			"nsgo-test: ## Exercise the shared mail workspace and compile it for Lodge\n" +
				"\tcd cmd/frostmail-nsgo && go test -tags integration ./... && GOOS=js GOARCH=wasm go build -o ../../build/frostmail.wasm .\n", 1},
		{"web-build still runs NSGo's tool and the loader's Vite", "Makefile",
			"web-build:\n\tcd cmd/frostmail-nsgo && go tool nsgo build -target web -channel none -installers=false -output ../../build/nsgo-web\n" +
				"\t$(IN_NSL) 'cd app && pnpm install --frozen-lockfile --silent && pnpm exec vite build --base /app/mail/ --outDir ../build/web --emptyOutDir'\n", 2},
		{"ci.yml still runs the loader's checks", ".github/workflows/ci.yml",
			"        run: make ui-check IN_NSL='sh -c'\n", 1},
		{"the Makefile's ci target still needs the loader's checks", "Makefile",
			"ci: verify ui-check nsgo-test nsgo-build\n", 1},
		{"a comment calls nothing", "Makefile",
			"# make nsgo-lodge-app is gone, and nothing builds for GOOS=js.\n", 0},
		{"a workflow's comment calls nothing", ".github/workflows/ci.yml",
			"      # make ui-check went with the loader\n        run: make wails-ui-check IN_NSL='sh -c' # not make ui-check\n", 0},
		{"a job's name calls nothing", ".github/workflows/ci.yml",
			"  ui:\n    name: App UI (make ui-check)\n      - name: Biome, typecheck and Vitest\n        run: make wails-ui-check IN_NSL='sh -c'\n", 0},
		{"a step named after the loader's target still runs it", ".github/workflows/ci.yml",
			"      - name: App UI (make ui-check)\n        run: make ui-check IN_NSL='sh -c'\n", 1},
		{"the React build's lines", "Makefile",
			"web-build:\n\t$(IN_NSL) 'cd cmd/frostmail-wails/frontend && pnpm install --frozen-lockfile --silent && " +
				"pnpm exec vite build --mode lodge --base /app/mail/ --outDir ../../../build/web --emptyOutDir'\n" +
				"wails-ui-check:\n\t$(IN_NSL) '$(WAILS_UI) && pnpm run check'\n" +
				"\t\t--absent '$(DEB_WEB)/nsgo.json' --absent '$(DEB_WEB)/*.wasm' \\\n", 0},
	} {
		got := nsgoWebBuildCallers(tc.file, tc.text)
		if len(got) != tc.want {
			t.Errorf("%s: %d callers found, want %d: %q", tc.name, len(got), tc.want, got)
		}
	}
}

// TestWebBuildIsTheReactUI: make web-build builds the Wails client's UI in
// its Lodge mode from the frozen lockfile, make lodge-ui-app stages that
// build and no other, and make deb-check refuses the NSGo build's files
// and a page built for another base than Lodge's mount.
func TestWebBuildIsTheReactUI(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	recipes := makeRecipes(string(data))
	web := recipes["web-build"]
	for _, want := range []string{
		"cd cmd/frostmail-wails/frontend", "pnpm install --frozen-lockfile",
		"vite build --mode lodge --base /app/mail/", "--outDir ../../../build/web",
	} {
		if !strings.Contains(web, want) {
			t.Errorf("make web-build's recipe has no %q:\n%s", want, web)
		}
	}
	stage := recipes["lodge-ui-app"]
	if !strings.Contains(stage, "cp -R build/web ") || strings.Contains(stage, "vite") {
		t.Errorf("make lodge-ui-app does not stage make web-build's output, or builds its own:\n%s", stage)
	}
	if !regexp.MustCompile(`(?m)^lodge-ui-app:[^#\n]*\bweb-build\b`).Match(data) {
		t.Error("make lodge-ui-app does not need web-build")
	}
	check := recipes["deb-check"]
	for _, want := range []string{
		"--absent '$(DEB_WEB)/nsgo.json'", "--absent '$(DEB_WEB)/*.wasm'",
		// The same base as web-build's --base, above.
		"--page $(DEB_WEB)/index.html /app/mail/",
		"--glob '$(DEB_WEB)/assets/index-*.js'", "--glob '$(DEB_WEB)/assets/index-*.css'",
	} {
		if !strings.Contains(check, want) {
			t.Errorf("make deb-check's recipe has no %s:\n%s", want, check)
		}
	}
}

// makeRecipes gives each target's recipe lines, joined, by the target's name.
func makeRecipes(text string) map[string]string {
	recipes := map[string]string{}
	target := regexp.MustCompile(`^([A-Za-z0-9_.-]+):`)
	current := ""
	for line := range strings.SplitSeq(text, "\n") {
		if m := target.FindStringSubmatch(line); m != nil {
			current = m[1]
			continue
		}
		if strings.HasPrefix(line, "\t") && current != "" {
			recipes[current] += line + "\n"
			continue
		}
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "#") {
			current = ""
		}
	}
	return recipes
}
