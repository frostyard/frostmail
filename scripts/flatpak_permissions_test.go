package scripts_test

import (
	"encoding/json/v2"
	"os"
	"strings"
	"testing"
)

func TestFlatpaksDoNotRequestBroadFilesystemAccess(t *testing.T) {
	var manifest struct {
		FinishArgs []string `json:"finish-args"`
	}
	release, err := os.ReadFile("../packaging/flatpak/org.frostyard.Frostmail.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(release, &manifest); err != nil {
		t.Fatal(err)
	}
	dev, err := os.ReadFile("../packaging/flatpak/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, app := range []struct {
		name string
		args []string
	}{
		{"release manifest", manifest.FinishArgs},
		{"development installer", strings.Fields(string(dev))},
	} {
		for _, arg := range app.args {
			if value, ok := strings.CutPrefix(arg, "--filesystem="); ok {
				path, _, _ := strings.Cut(value, ":")
				if path == "home" || path == "host" {
					t.Errorf("%s requests broad filesystem access: %s", app.name, arg)
				}
			}
		}
	}
}
