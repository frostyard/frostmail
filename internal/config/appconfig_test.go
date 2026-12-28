package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckLocalDesktop(t *testing.T) {
	for _, tc := range []struct {
		name, file string // file "" means no file
		wantErr    bool
	}{
		{"no file", "", false},
		{"empty object", `{}`, false},
		{"no lodge key", `{"other": 1}`, false},
		{"empty lodge", `{"lodge": ""}`, false},
		{"null lodge", `{"lodge": null}`, false},
		{"lodge", `{"lodge": "https://lodge.example.ts.net"}`, true},
		{"lodge and unknown keys", `{"x": [1], "lodge": "http://127.0.0.1:8080", "y": {}}`, true},
		{"not JSON", `lodge`, true},
		{"empty file", ``, true},
		{"lodge is not a string", `{"lodge": 7}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "app.json")
			if tc.file != "" || tc.name == "empty file" {
				if err := os.WriteFile(path, []byte(tc.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := checkLocalDesktop(path)
			if (err != nil) != tc.wantErr {
				t.Fatalf("checkLocalDesktop: %v; want error %v", err, tc.wantErr)
			}
			if err != nil && !strings.Contains(err.Error(), path) {
				t.Fatalf("error %q does not name the file", err)
			}
		})
	}
}

func TestCheckLocalDesktopNeverWrites(t *testing.T) {
	dir := t.TempDir()
	if err := checkLocalDesktop(filepath.Join(dir, "app.json")); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("checkLocalDesktop made %v", ents)
	}
}

func TestSetAsideServerSelection(t *testing.T) {
	dir := t.TempDir()
	getenv := func(name string) string { return map[string]string{"HOME": dir, "XDG_CONFIG_HOME": dir}[name] }
	path, err := AppConfigFile(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetAsideServerSelection(getenv); err != nil {
		t.Fatalf("with no file: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	// Two selections, one after the other: each keeps its bytes.
	for i, aside := range []string{path + ".server", path + ".server-2"} {
		original := `{"x": ` + string(rune('1'+i)) + `, "lodge": "https://lodge.example.ts.net"}`
		if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := CheckLocalDesktop(getenv); !errors.Is(err, ErrServerMode) {
			t.Fatalf("CheckLocalDesktop = %v; want ErrServerMode", err)
		}
		if err := SetAsideServerSelection(getenv); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(aside); err != nil || string(got) != original {
			t.Fatalf("%s = %q, %v; want the selection unchanged", aside, got, err)
		}
		if err := CheckLocalDesktop(getenv); err != nil {
			t.Fatalf("CheckLocalDesktop after it was set aside: %v", err)
		}
	}
	if got, err := os.ReadFile(path + ".server"); err != nil || !strings.Contains(string(got), `"x": 1`) {
		t.Fatalf("the first selection = %q, %v; want it kept", got, err)
	}
	// A file that selects no server, or that cannot be read, stays.
	for _, tc := range []struct {
		file    string
		wantErr bool
	}{{`{"other": 1}`, false}, {`nope`, true}} {
		if err := os.WriteFile(path, []byte(tc.file), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := SetAsideServerSelection(getenv); (err != nil) != tc.wantErr {
			t.Fatalf("with %s: %v; want error %v", tc.file, err, tc.wantErr)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != tc.file {
			t.Fatalf("app.json = %q, %v; want %q unchanged", got, err, tc.file)
		}
	}
}

// The rename itself refuses a name that is taken, so a file made there after
// any earlier look is never lost.
func TestRenameNewKeepsWhatExists(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "app.json"), filepath.Join(dir, "app.json.server")
	for _, path := range []string{from, to} {
		if err := os.WriteFile(path, []byte(path), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := renameNew(from, to); !errors.Is(err, fs.ErrExist) {
		t.Errorf("renameNew = %v; want fs.ErrExist", err)
	}
	for _, path := range []string{from, to} {
		if got, err := os.ReadFile(path); err != nil || string(got) != path {
			t.Errorf("%s = %q, %v; want it unchanged", path, got, err)
		}
	}
}
