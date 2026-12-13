package workflowcheck

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// No CI job builds the Windows installer until plan 0018 is built (Brian's
// decision of 2026-12-01): none builds it, uploads it, or sets the check's
// environment. scripts/windows-installer.sh and packaging/windows/ build it
// by hand since plan 0022's Phase 4.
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
		for _, p := range installerCallerProblems(id, job) {
			t.Errorf("ci.yml: %s", p)
		}
	}
}

// installerCallerProblems says how a job would build the Windows installer:
// by its name, by calling a local installer workflow with jobs.<id>.uses,
// by a run step, by the installer's check environment, or by an upload
// path. A neutral job name does not hide a call to the installer's
// workflow; each problem names the job, "" when the job builds nothing.
func installerCallerProblems(id string, job *yaml.Node) []string {
	var problems []string
	if name := get(job, "name"); name != nil && strings.Contains(strings.ToLower(name.Value), "installer") {
		problems = append(problems, fmt.Sprintf("job %s is named %q; the installer build waits for plan 0018", id, name.Value))
	}
	if uses := get(job, "uses"); uses != nil && installerWorkflowCall(uses.Value) {
		problems = append(problems, fmt.Sprintf("job %s calls the local workflow %s; the installer build waits for plan 0018", id, uses.Value))
	}
	walk(job, func(m *yaml.Node) {
		for j := 0; j+1 < len(m.Content); j += 2 {
			key, value := m.Content[j], m.Content[j+1]
			switch {
			case key.Value == "run" && strings.Contains(value.Value, "windows-installer"):
				problems = append(problems, fmt.Sprintf("job %s runs the installer build; it waits for plan 0018", id))
			case key.Value == "FROSTMAIL_INSTALLER_CHECK":
				problems = append(problems, fmt.Sprintf("job %s builds the installer's check; it waits for plan 0018", id))
			case key.Value == "path" && strings.Contains(value.Value, "-setup.exe"):
				problems = append(problems, fmt.Sprintf("job %s uploads an installer; it waits for plan 0018", id))
			}
		}
	})
	return problems
}

// installerWorkflowCall reports whether a job's uses value calls a local
// reusable workflow whose file name mentions the installer. Local calls
// carry no @ref; a step's action reference (actions/checkout@...) is not
// one, and an unrelated local workflow (lint.yml) is not one either.
func installerWorkflowCall(uses string) bool {
	if !strings.HasPrefix(uses, "./") || !strings.Contains(uses, "/.github/workflows/") {
		return false
	}
	if ref, _, _ := strings.Cut(uses, "@"); ref != uses {
		uses = ref // a local call has no ref; still read its name if somebody writes one
	}
	return strings.Contains(strings.ToLower(uses[strings.LastIndex(uses, "/")+1:]), "installer")
}

// The guard itself: a neutrally named job that calls the installer's local
// workflow is found, and an unrelated local call or ordinary action step
// is not. The cases are inline YAML; the real ci.yml is the job's own test
// above.
func TestInstallerCallerProblems(t *testing.T) {
	job := func(body string) string {
		return "on: push\njobs:\n  build:\n    runs-on: windows-latest\n" + body
	}
	for _, c := range []struct{ name, yml, want string }{
		{"an ordinary job", job("    steps:\n      - run: go build ./...\n"), ""},
		{"an ordinary action step", job("    steps:\n      - uses: actions/checkout@" + strings.Repeat("a", 40) + "\n"), ""},
		{"an unrelated local workflow call", job("    uses: ./.github/workflows/lint.yml\n"), ""},
		{"an unrelated local action", job("    steps:\n      - uses: ./.github/actions/install-docs\n"), ""},
		{"a neutral name calling the installer workflow", job("    uses: ./.github/workflows/windows-installer.yml\n"), "calls the local workflow ./.github/workflows/windows-installer.yml"},
		{"the same call with a ref written on it", job("    uses: ./.github/workflows/windows-installer.yml@v1\n"), "calls the local workflow"},
		{"a job named for the installer", job("    name: Windows Installer\n"), `is named "Windows Installer"`},
		{"a run step that builds it", job("    steps:\n      - run: scripts/windows-installer.sh\n"), "runs the installer build"},
		{"the installer's check environment", job("    env:\n      FROSTMAIL_INSTALLER_CHECK: 1\n"), "builds the installer's check"},
		{"an upload of the built installer", job("    steps:\n      - uses: actions/upload-artifact@" + strings.Repeat("b", 40) + "\n        with:\n          path: dist/frostmail-setup.exe\n"), "uploads an installer"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var doc yaml.Node
			if err := yaml.Unmarshal([]byte(c.yml), &doc); err != nil {
				t.Fatal(err)
			}
			jobs := get(doc.Content[0], "jobs")
			var got []string
			for i := 0; i+1 < len(jobs.Content); i += 2 {
				got = append(got, installerCallerProblems(jobs.Content[i].Value, jobs.Content[i+1])...)
			}
			joined := strings.Join(got, "; ")
			if c.want == "" && joined != "" {
				t.Errorf("problems %q, want none", joined)
			}
			if c.want != "" && !strings.Contains(joined, c.want) {
				t.Errorf("problems %q, want one with %q", joined, c.want)
			}
		})
	}
}

// The Windows job opens the client's own window, without an installer: it
// builds the Wails client as build/windows/frostmail.exe, with Wails'
// production tag, and the maild beside it, starts the client, waits for a
// main window and reads the window's title, which the job's log then shows
// (plan 0022, Phase 6). Dropping that check is a decision too, so a test
// names it.
func TestWindowsJobOpensTheClientWindow(t *testing.T) {
	root, ok := workflows(t)["ci.yml"]
	if !ok {
		t.Fatal("no ci.yml")
	}
	job := get(get(root, "jobs"), "windows-app")
	if job == nil {
		t.Fatal("ci.yml: no job windows-app to open the client's window on Windows")
	}
	var runs []string
	for _, step := range get(job, "steps").Content {
		if run := get(step, "run"); run != nil {
			runs = append(runs, run.Value)
		}
	}
	for _, p := range windowsJobProblems(runs) {
		t.Error("ci.yml: " + p)
	}
}

// windowsJobProblems reads the Windows job's run steps.
func windowsJobProblems(runs []string) []string {
	var problems []string
	var client []string
	var probes, titles bool
	for _, run := range runs {
		for line := range strings.SplitSeq(run, "\n") {
			if strings.Contains(line, "build/windows/frostmail.exe") && strings.Contains(line, "go build") {
				client = append(client, line)
			}
		}
		if strings.Contains(run, "MainWindowHandle") {
			probes = true
			titles = strings.Contains(run, "MainWindowTitle") && strings.Contains(run, "'Frostmail'")
		}
	}
	switch {
	case len(client) != 1:
		problems = append(problems, fmt.Sprintf("the Windows job builds the client at build/windows/frostmail.exe %d times, want 1", len(client)))
	case !strings.Contains(client[0], "cd cmd/frostmail-wails &&"):
		problems = append(problems, "the Windows job's client is not built in cmd/frostmail-wails: "+strings.TrimSpace(client[0]))
	default:
		_, noTag := buildsWithoutProduction("ci.yml", client[0])
		problems = append(problems, noTag...)
	}
	if !probes {
		problems = append(problems, "the Windows job waits for no client window")
	} else if !titles {
		problems = append(problems, "the Windows job does not read the window's title and compare it with 'Frostmail'")
	}
	return problems
}

// The check itself: the job as it is passes, and each thing it guards is
// found when it goes.
func TestWindowsJobProblems(t *testing.T) {
	build := `(cd cmd/frostmail-wails && GOOS=windows go build -tags production -trimpath -o ../../build/windows/frostmail.exe .)`
	probe := "while ($client.MainWindowHandle -eq 0)\n$title = $client.MainWindowTitle\nif ($title -ne 'Frostmail') { throw }"
	for _, c := range []struct {
		name string
		runs []string
		want string
	}{
		{"the job as it is", []string{build, probe}, ""},
		{"no client is built", []string{probe}, "0 times"},
		{"the NSGo client's build", []string{"GOOS=windows scripts/build-nsgo-native.sh build/windows/frostmail.exe", probe}, "0 times"},
		{"a client built elsewhere", []string{"go build -tags production -o build/windows/frostmail.exe ./cmd/other", probe}, "not built in cmd/frostmail-wails"},
		{"a client without the production tag", []string{"(cd cmd/frostmail-wails && go build -trimpath -o ../../build/windows/frostmail.exe .)", probe}, "builds without -tags production"},
		{"no window is waited for", []string{build}, "waits for no client window"},
		{"the title is not read", []string{build, "while ($client.MainWindowHandle -eq 0)"}, "does not read the window's title"},
	} {
		got := strings.Join(windowsJobProblems(c.runs), "; ")
		if c.want == "" && got != "" {
			t.Errorf("%s: problems found: %s", c.name, got)
		}
		if c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: problems %q, want one with %q", c.name, got, c.want)
		}
	}
}

// The installer's script refuses rather than passes for a build: without
// the client's UI it stops before it builds anything, and it stops when one
// of the 5 files is missing or empty, when no makensis is found and when
// makensis wrote no installer. Before plan 0022's Phase 4 the script was
// NSGo's reference, which could not run, and this test held that refusal;
// these are the refusals of the script that builds.
func TestWindowsInstallerRefusesAnIncompleteBuild(t *testing.T) {
	script, err := os.ReadFile(filepath.Join("..", "..", "scripts", "windows-installer.sh"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(script)
	for _, want := range []string{
		`[ -f "$client/frontend/dist/index.html" ] || die`,
		`for f in frostmail.exe maild.exe mailctl.exe frostmail-notify.exe frostmail.png; do`,
		`[ -s "$pkg/$f" ] || die "the package has no $f"`,
		`[ -n "$makensis" ] || die`,
		`[ -s "$out/$setup" ] || die "makensis wrote no $out/$setup"`,
		`set -eu`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("windows-installer.sh no longer has %q: a run that builds nothing could pass for an installer build", want)
		}
	}
	// The client in the installer is the one a person runs.
	var client []string
	for line := range strings.SplitSeq(text, "\n") {
		if strings.Contains(line, "frostmail.exe") && strings.Contains(line, "go build") {
			client = append(client, line)
		}
	}
	builds, problems := buildsWithoutProduction("scripts/windows-installer.sh", strings.Join(client, "\n"))
	if builds != 1 {
		t.Errorf("windows-installer.sh builds the client %d times, want 1: the check has no input", builds)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

// The installed maild and mailctl say what they were built from. The build
// runs in a machine whose git may not read the checkout, so make reads the
// version and the commit where it runs and passes both to the script.
// Without this a build's programs print "dev (none)".
func TestWindowsInstallerProgramsAreStamped(t *testing.T) {
	read := func(parts ...string) string {
		data, err := os.ReadFile(filepath.Join(append([]string{"..", ".."}, parts...)...))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	recipe := ""
	for line := range strings.SplitSeq(read("Makefile"), "\n") {
		if strings.Contains(line, "scripts/windows-installer.sh $(NOTIFIER)") {
			recipe = line
		}
	}
	for _, want := range []string{`FROSTMAIL_BUILD_VERSION="$(VERSION)"`, `FROSTMAIL_BUILD_COMMIT="$(COMMIT)"`} {
		if !strings.Contains(recipe, want) {
			t.Errorf("make windows-installer no longer passes %s to the script", want)
		}
	}
	script := read("scripts", "windows-installer.sh")
	for _, want := range []string{
		"build_version=${FROSTMAIL_BUILD_VERSION:-",
		"build_commit=${FROSTMAIL_BUILD_COMMIT:-",
		`stamp="-X main.version=$build_version -X main.commit=$build_commit"`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("windows-installer.sh no longer has %q", want)
		}
	}
}

// A silent uninstall keeps the mail. Only a check's may answer yes to
// deleting it, and a check's mail folder is its own: frostmail.nsi refuses
// the switch without the check's names, before it reads the steps, and the
// script sets the 2 together.
func TestWindowsInstallerKeepsTheMailOnASilentUninstall(t *testing.T) {
	read := func(parts ...string) string {
		data, err := os.ReadFile(filepath.Join(append([]string{"..", ".."}, parts...)...))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	nsi := read("packaging", "windows", "frostmail.nsi")
	guard := strings.Index(nsi, "!ifdef FM_DELETE_SILENT\n  !ifndef FM_CHECK_NAMES\n    !error ")
	steps := strings.Index(nsi, `!include "installer.nsh"`)
	if guard < 0 || steps < 0 || guard > steps {
		t.Error("frostmail.nsi no longer refuses FM_DELETE_SILENT without FM_CHECK_NAMES before it includes installer.nsh")
	}
	nsh := read("packaging", "windows", "installer.nsh")
	for _, want := range []string{
		"!ifndef FM_DELETE_SILENT\n  !define FM_DELETE_SILENT \"IDNO\"\n!endif",
		"/SD ${FM_DELETE_SILENT} IDNO fm_keep_data\n  RMDir /r \"${FM_DATA_ROOT}\\Data\"",
	} {
		if !strings.Contains(nsh, want) {
			t.Errorf("installer.nsh no longer has %q: a silent uninstall could delete the mail", want)
		}
	}
	if strings.Count(nsh, "RMDir /r") != 3 {
		t.Errorf("installer.nsh deletes %d folders with what they hold, want the mail's 3 behind the question", strings.Count(nsh, "RMDir /r"))
	}
	if !strings.Contains(read("packaging", "windows", "installer-check.nsh"), `!define FM_DATA_ROOT "$LOCALAPPDATA\Frostmail Check"`) {
		t.Error("installer-check.nsh no longer gives a check a mail folder of its own")
	}
	found := 0
	for line := range strings.SplitSeq(read("scripts", "windows-installer.sh"), "\n") {
		if strings.Contains(line, "-DFM_DELETE_SILENT") {
			found++
			if !strings.Contains(line, "-DFM_CHECK_NAMES") {
				t.Errorf("windows-installer.sh sets FM_DELETE_SILENT without the check's names: %s", strings.TrimSpace(line))
			}
		}
	}
	if found != 1 {
		t.Errorf("windows-installer.sh sets FM_DELETE_SILENT in %d lines, want 1: the check has no input", found)
	}
}

// The installer's copyright line is the LICENSE file's own (Brian's choice
// of 2026-12-04; plan 0022, What remained, and the owner's answers): a
// line that names a licence, or another holder, is not one he chose.
func TestWindowsInstallerCopyrightIsTheLicenses(t *testing.T) {
	license, err := os.ReadFile(filepath.Join("..", "..", "LICENSE"))
	if err != nil {
		t.Fatal(err)
	}
	nsi, err := os.ReadFile(filepath.Join("..", "..", "packaging", "windows", "frostmail.nsi"))
	if err != nil {
		t.Fatal(err)
	}
	if problem := copyrightProblem(string(license), string(nsi)); problem != "" {
		t.Error(problem)
	}
}

// copyrightProblem says how an installer script's LegalCopyright differs
// from a licence text's copyright line, or "" when the 2 agree.
func copyrightProblem(license, nsi string) string {
	var holder string
	for line := range strings.Lines(license) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "Copyright (c) ") {
			holder = line
			break
		}
	}
	if holder == "" {
		return "LICENSE has no line that starts with \"Copyright (c) \""
	}
	var found []string
	for line := range strings.Lines(nsi) {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "VIAddVersionKey" {
			continue
		}
		if _, value, ok := strings.Cut(line, `"LegalCopyright" `); ok {
			found = append(found, strings.Trim(strings.TrimSpace(value), `"`))
		}
	}
	switch {
	case len(found) != 1:
		return fmt.Sprintf("the installer's script sets LegalCopyright %d times, want 1", len(found))
	case found[0] != holder:
		return fmt.Sprintf("the installer's LegalCopyright is %q, want LICENSE's line %q", found[0], holder)
	}
	return ""
}

func TestCopyrightProblem(t *testing.T) {
	const license = "MIT License\n\nCopyright (c) 2026 A Holder\n\nPermission is hereby granted\n"
	key := func(value string) string {
		return `VIAddVersionKey /LANG=${LANG_ENGLISH} "LegalCopyright" "` + value + "\"\n"
	}
	for _, c := range []struct {
		name, license, nsi, want string
	}{
		{"the license's line", license, key("Copyright (c) 2026 A Holder"), ""},
		{"a licence's name", license, key("MIT License"), `is "MIT License"`},
		{"another holder", license, key("Copyright (c) 2026 Someone Else"), "Someone Else"},
		{"another year", license, key("Copyright (c) 2025 A Holder"), "2025"},
		{"no line", license, "Name \"Frostmail\"\n", "0 times"},
		{"2 lines", license, key("Copyright (c) 2026 A Holder") + key("Copyright (c) 2026 A Holder"), "2 times"},
		{"a comment is not the line", license, "; " + key("Copyright (c) 2026 A Holder"), "0 times"},
		{"a license with no holder", "MIT License\n", key("MIT License"), "LICENSE has no line"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := copyrightProblem(c.license, c.nsi)
			if c.want == "" && got != "" {
				t.Errorf("problem %q, want none", got)
			}
			if c.want != "" && !strings.Contains(got, c.want) {
				t.Errorf("problem %q, want one with %q", got, c.want)
			}
		})
	}
}

// The installer's files install what the script builds, under the names the
// notifier and maild look for, and nothing reads the NSGo generator again.
func TestWindowsInstallerScriptInstallsTheFiveFiles(t *testing.T) {
	nsi, err := os.ReadFile(filepath.Join("..", "..", "packaging", "windows", "frostmail.nsi"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(nsi)
	for _, f := range []string{"frostmail.exe", "maild.exe", "mailctl.exe", "frostmail-notify.exe", "frostmail.png"} {
		if !strings.Contains(text, `"${FM_SRC}/`+f+`"`) {
			t.Errorf("frostmail.nsi installs no %s", f)
		}
	}
	for _, f := range []string{"${FM_EXE}", "maild.exe", "mailctl.exe", "frostmail-notify.exe", "frostmail.png", "Uninstall.exe"} {
		if !strings.Contains(text, `Delete "$INSTDIR\`+f+`"`) {
			t.Errorf("frostmail.nsi's uninstaller leaves %s", f)
		}
	}
	if !strings.Contains(text, "SetErrorLevel 3") || !strings.Contains(text, "Call FmWebView2") {
		t.Error("frostmail.nsi no longer stops on a computer with no WebView2 runtime")
	}
}

// The Windows program carries the app's icon: the compiled resources
// beside the client's sources hold every image of packaging/icons/icon.ico.
// windres stores each image's bytes as they are, so a change of the icon
// without make wails-syso fails here.
func TestWindowsProgramCarriesTheIcon(t *testing.T) {
	root := filepath.Join("..", "..")
	ico, err := os.ReadFile(filepath.Join(root, "packaging", "icons", "icon.ico"))
	if err != nil {
		t.Fatal(err)
	}
	syso, err := os.ReadFile(filepath.Join(root, "cmd", "frostmail-wails", "frostmail_windows_amd64.syso"))
	if err != nil {
		t.Fatalf("the Windows program has no compiled resources (make wails-syso): %v", err)
	}
	images, err := icoImages(ico)
	if err != nil {
		t.Fatal(err)
	}
	if len(images) == 0 {
		t.Fatal("icon.ico holds no image: the check has no input")
	}
	for i, image := range images {
		if !bytes.Contains(syso, image) {
			t.Errorf("the compiled resources do not hold image %d of icon.ico (%d bytes): run make wails-syso", i, len(image))
		}
	}
}

// The compiled resources are a file no person reads, which the Go linker
// puts in the Windows program. It is the client's only such file, and it is
// a COFF object for amd64 with 1 section, the resources', which holds data
// and no code.
func TestWindowsResourcesHoldNoCode(t *testing.T) {
	client := filepath.Join("..", "..", "cmd", "frostmail-wails")
	found, err := filepath.Glob(filepath.Join(client, "*.syso"))
	if err != nil {
		t.Fatal(err)
	}
	const name = "frostmail_windows_amd64.syso"
	if len(found) != 1 || filepath.Base(found[0]) != name {
		t.Fatalf("the client's compiled objects are %v; want %s alone", found, name)
	}
	object, err := pe.Open(found[0])
	if err != nil {
		t.Fatalf("%s is not a COFF object: %v", name, err)
	}
	defer object.Close()
	if why := resourcesOnly(object); why != "" {
		t.Errorf("%s: %s", name, why)
	}
}

// resourcesOnly says why a COFF object is more than compiled resources, or
// "" when it is not.
func resourcesOnly(object *pe.File) string {
	if object.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return fmt.Sprintf("its machine is %#x, not amd64's", object.Machine)
	}
	if len(object.Sections) != 1 {
		return fmt.Sprintf("it has %d sections; want the resources' alone", len(object.Sections))
	}
	section := object.Sections[0]
	if section.Name != ".rsrc" {
		return fmt.Sprintf("its section is %q, not .rsrc", section.Name)
	}
	if section.Characteristics&(pe.IMAGE_SCN_CNT_CODE|pe.IMAGE_SCN_MEM_EXECUTE) != 0 {
		return fmt.Sprintf("its section holds code (characteristics %#x)", section.Characteristics)
	}
	return ""
}

// icoImages gives the bytes of each image of an .ico file.
func icoImages(ico []byte) ([][]byte, error) {
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[2:]) != 1 {
		return nil, errors.New("not an .ico file")
	}
	n := int(binary.LittleEndian.Uint16(ico[4:]))
	var images [][]byte
	for i := range n {
		entry := 6 + 16*i
		if entry+16 > len(ico) {
			return nil, errors.New("the .ico file's directory is cut short")
		}
		size := int(binary.LittleEndian.Uint32(ico[entry+8:]))
		offset := int(binary.LittleEndian.Uint32(ico[entry+12:]))
		if size <= 0 || offset < 0 || offset+size > len(ico) {
			return nil, errors.New("the .ico file names an image outside itself")
		}
		images = append(images, ico[offset:offset+size])
	}
	return images, nil
}

// The check itself: an .ico of 2 images, and files that are not one.
func TestIcoImages(t *testing.T) {
	ico := []byte{0, 0, 1, 0, 2, 0}
	ico = append(ico, 16, 16, 0, 0, 1, 0, 32, 0, 3, 0, 0, 0, 38, 0, 0, 0)
	ico = append(ico, 32, 32, 0, 0, 1, 0, 32, 0, 2, 0, 0, 0, 41, 0, 0, 0)
	ico = append(ico, 'a', 'b', 'c', 'd', 'e')
	images, err := icoImages(ico)
	if err != nil || len(images) != 2 || string(images[0]) != "abc" || string(images[1]) != "de" {
		t.Errorf("icoImages gives %q, %v", images, err)
	}
	for _, bad := range [][]byte{nil, {0, 0, 2, 0, 1, 0}, ico[:30], append(append([]byte{}, ico[:14]...), 0xff, 0xff, 0xff, 0x7f)} {
		if _, err := icoImages(bad); err == nil {
			t.Errorf("icoImages takes % x", bad)
		}
	}
}

func TestResourcesOnly(t *testing.T) {
	section := func(name string, characteristics uint32) *pe.Section {
		return &pe.Section{SectionHeader: pe.SectionHeader{Name: name, Characteristics: characteristics}}
	}
	object := func(machine uint16, sections ...*pe.Section) *pe.File {
		return &pe.File{FileHeader: pe.FileHeader{Machine: machine}, Sections: sections}
	}
	const data = pe.IMAGE_SCN_CNT_INITIALIZED_DATA | pe.IMAGE_SCN_MEM_READ
	for _, c := range []struct {
		name   string
		object *pe.File
		ok     bool
	}{
		{"resources", object(pe.IMAGE_FILE_MACHINE_AMD64, section(".rsrc", data)), true},
		{"another machine", object(pe.IMAGE_FILE_MACHINE_I386, section(".rsrc", data)), false},
		{"no section", object(pe.IMAGE_FILE_MACHINE_AMD64), false},
		{"code beside the resources", object(pe.IMAGE_FILE_MACHINE_AMD64, section(".rsrc", data), section(".text", pe.IMAGE_SCN_CNT_CODE)), false},
		{"code alone", object(pe.IMAGE_FILE_MACHINE_AMD64, section(".text", pe.IMAGE_SCN_CNT_CODE|pe.IMAGE_SCN_MEM_EXECUTE)), false},
		{"resources that run", object(pe.IMAGE_FILE_MACHINE_AMD64, section(".rsrc", data|pe.IMAGE_SCN_MEM_EXECUTE)), false},
	} {
		if why := resourcesOnly(c.object); (why == "") != c.ok {
			t.Errorf("%s: resourcesOnly says %q", c.name, why)
		}
	}
}
