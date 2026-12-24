package config

import (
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
