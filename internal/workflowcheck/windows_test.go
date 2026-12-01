package workflowcheck

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The trial Windows installer is suspended until plan 0018 is built
// (Brian's decision of 2026-12-01): no CI job builds the installer, uploads
// it, or sets the check's environment. scripts/windows-installer.sh,
// packaging/windows/ and tools/nsgoinstaller stay as that plan's reference.
// The guard keeps the retired job from coming back by accident, and any
// return is a change to plan 0018's promise, which a person makes.
func TestWindowsInstallerStaysOutOfCI(t *testing.T) {
	root, ok := workflows(t)["ci.yml"]
	if !ok {
		t.Fatal("no ci.yml")
	}
	jobs := get(root, "jobs")
	if jobs == nil || jobs.Kind != yaml.MappingNode {
		t.Fatal("ci.yml has no jobs")
	}
	for i := 0; i+1 < len(jobs.Content); i += 2 {
		id, job := jobs.Content[i].Value, jobs.Content[i+1]
		if name := get(job, "name"); name != nil && strings.Contains(strings.ToLower(name.Value), "installer") {
			t.Errorf("ci.yml: job %s is named %q; the installer build waits for plan 0018", id, name.Value)
		}
		walk(job, func(m *yaml.Node) {
			for j := 0; j+1 < len(m.Content); j += 2 {
				key, value := m.Content[j], m.Content[j+1]
				switch {
				case key.Value == "run" && strings.Contains(value.Value, "windows-installer"):
					t.Errorf("ci.yml:%d: job %s runs the installer build; it waits for plan 0018", key.Line, id)
				case key.Value == "FROSTMAIL_INSTALLER_CHECK":
					t.Errorf("ci.yml:%d: job %s builds the installer's check; it waits for plan 0018", key.Line, id)
				case key.Value == "path" && strings.Contains(value.Value, "-setup.exe"):
					t.Errorf("ci.yml:%d: job %s uploads an installer; it waits for plan 0018", key.Line, id)
				}
			}
		})
	}
}

// The Windows job still opens the NSGo client's own window, without an
// installer: it builds the client and the maild beside it, starts the
// client, and waits for a main window. Dropping that check is a decision
// too, so a test names it.
func TestWindowsJobOpensTheClientWindow(t *testing.T) {
	root, ok := workflows(t)["ci.yml"]
	if !ok {
		t.Fatal("no ci.yml")
	}
	job := get(get(root, "jobs"), "windows-app")
	if job == nil {
		t.Fatal("ci.yml: no job windows-app to open the client's window on Windows")
	}
	var builds, probes bool
	for _, step := range get(job, "steps").Content {
		run := get(step, "run")
		if run == nil {
			continue
		}
		if strings.Contains(run.Value, "build/windows/frostmail.exe") {
			builds = true
		}
		if strings.Contains(run.Value, "MainWindowHandle") {
			probes = true
		}
	}
	if !builds {
		t.Error("ci.yml: the Windows job builds no client at build/windows/frostmail.exe")
	}
	if !probes {
		t.Error("ci.yml: the Windows job waits for no client window")
	}
}
