package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoLicencesRequiresTextForLinkedModule(t *testing.T) {
	script, err := filepath.Abs("go-licences.py")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "library"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"go.mod":         "module example.com/application\ngo 1.27.5\nrequire example.com/library v1.2.3\nreplace example.com/library => ./library\n",
		"main.go":        "package main\nimport \"example.com/library\"\nfunc main() { println(library.Name) }\n",
		"library/go.mod": "module example.com/library\ngo 1.27.5\n",
		"library/lib.go": "package library\nvar Name = \"linked\"\n",
		"library/NOTICE": "A notice alone is not a licence.\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) (string, error) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), args[0], args[1:]...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOPROXY=off", "GOTOOLCHAIN=local", "GOWORK=off")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := run("go", "build", "-o", "app", "."); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, out)
	}
	const key = "example.com/library@v1.2.3-local"
	if out, err := run("python3", script, "notices", "app"); err == nil || !strings.Contains(out, key+": no licence text") {
		t.Fatalf("missing licence: %v\n%s", err, out)
	}
	const text = "Fixture licence text, copied verbatim.\n"
	if err := os.WriteFile(filepath.Join(dir, "library", "COPYING"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run("python3", script, "notices", "app"); err != nil {
		t.Fatalf("licence present: %v\n%s", err, out)
	}
	got, err := os.ReadFile(filepath.Join(dir, "notices", key, "COPYING"))
	if err != nil || string(got) != text {
		t.Fatalf("copied licence: %q, %v", got, err)
	}
}
