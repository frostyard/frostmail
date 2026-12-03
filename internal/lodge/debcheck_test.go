package lodge_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// debCheck is the package check that make deb runs on every .deb it builds
// (frostyard/core ADR-0011, ADR-0058). These tests feed it hand-made .deb
// files, so each rule is shown to fail a bad package.
const debCheck = "../../packaging/deb-check.py"

// The package, a version, and the payload arguments make deb-check passes.
const debPkg, debVersion = "frostyard-maild", "1.2.3"

var debArgs = []string{
	"--exec", "/usr/bin/maild",
	"--exec", "/usr/bin/mailctl",
	"--exec", "/usr/libexec/frostmail/make-secrets-key",
	"--file", "/usr/lib/systemd/system/frostmail.socket",
	"--file", "/usr/lib/systemd/system/frostmail.service",
	"--file", "/usr/lib/systemd/system/frostmail-secrets-key.service",
	"--file", "/usr/lib/sysusers.d/frostmail.conf",
	"--file", "/usr/share/lodge/apps/mail/web/index.html",
	"--line", keyUnitPath, "Type=oneshot",
	"--line", mainUnitPath, "Requires=frostmail-secrets-key.service",
}

const (
	keyUnitPath  = "/usr/lib/systemd/system/frostmail-secrets-key.service"
	mainUnitPath = "/usr/lib/systemd/system/frostmail.service"
)

// debManifest is the --manifest path, or "" for none.
const debManifest = "/usr/share/lodge/apps/mail/app.json"

// A debEntry is one archive member of a hand-made .deb.
type debEntry struct {
	name     string
	typ      byte
	mode     int64
	uid, gid int
	body     string
	link     string
}

func file(name, body string) debEntry {
	return debEntry{name: name, typ: tar.TypeReg, mode: 0o644, body: body}
}

func exe(name string) debEntry {
	return debEntry{name: name, typ: tar.TypeReg, mode: 0o755, body: "\x7fELF"}
}

// goodDeb is the members of a package that passes: the directories, each
// --exec as a binary, each --file, and the manifest at debVersion.
func goodDeb() []debEntry {
	out := []debEntry{{name: "./usr/", typ: tar.TypeDir, mode: 0o755}, {name: "./usr/bin/", typ: tar.TypeDir, mode: 0o755}}
	lines := map[string]string{}
	for i := 0; i < len(debArgs); {
		switch debArgs[i] {
		case "--line":
			lines[debArgs[i+1]] += debArgs[i+2] + "\n"
			i += 3
			continue
		case "--exec":
			out = append(out, exe("."+debArgs[i+1]))
		default:
			if _, ok := lines[debArgs[i+1]]; !ok {
				out = append(out, file("."+debArgs[i+1], "x"))
			}
		}
		i += 2
	}
	for i := range out {
		if body, ok := lines["/"+strings.TrimPrefix(out[i].name, "./")]; ok {
			out[i].body = "[Unit]\n" + body
		}
	}
	if debManifest != "" {
		out = append(out, file("."+debManifest, `{"contract": 1, "version": "`+debVersion+`"}`))
	}
	return out
}

// firstArg is the path of the first debArgs flag named flag.
func firstArg(flag string) string {
	for i := 0; i+1 < len(debArgs); i++ {
		if debArgs[i] == flag {
			return debArgs[i+1]
		}
	}
	panic("no " + flag + " in debArgs")
}

func tgz(t *testing.T, entries []debEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: e.mode, Uid: e.uid, Gid: e.gid, Linkname: e.link, Size: int64(len(e.body))}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// writeDeb writes an ar archive in the .deb layout: debian-binary, then the
// control and data tarballs.
func writeDeb(t *testing.T, ctrl, data []debEntry) string {
	t.Helper()
	var ar bytes.Buffer
	ar.WriteString("!<arch>\n")
	for _, m := range []struct {
		name string
		body []byte
	}{
		{"debian-binary", []byte("2.0\n")},
		{"control.tar.gz", tgz(t, ctrl)},
		{"data.tar.gz", tgz(t, data)},
	} {
		fmt.Fprintf(&ar, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", m.name, 0, 0, 0, "100644", len(m.body))
		ar.Write(m.body)
		if len(m.body)%2 == 1 {
			ar.WriteByte('\n')
		}
	}
	path := filepath.Join(t.TempDir(), "test.deb")
	if err := os.WriteFile(path, ar.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// control is a control archive: the control file at version, and extra.
func control(version string, extra ...debEntry) []debEntry {
	c := fmt.Sprintf("Package: %s\nVersion: %s\nArchitecture: amd64\nMaintainer: x <x@example.com>\nDepends: systemd\nDescription: test\n", debPkg, version)
	return append([]debEntry{file("./control", c)}, extra...)
}

func runDebCheck(t *testing.T, deb string, extra ...string) (string, error) {
	t.Helper()
	for _, tool := range []string{"python3", "dpkg-deb"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	args := append([]string{debCheck, deb, debPkg, debVersion}, debArgs...)
	if debManifest != "" {
		args = append(args, "--manifest", debManifest)
	}
	out, err := exec.Command("python3", append(args, extra...)...).CombinedOutput()
	return string(out), err
}

// The web build's checks, as make deb-check gives them for the React UI's
// build in its Lodge mode (ADR-0068): the page loads packaged files under
// Lodge's mount, the bundle's files are there by patterns of their hashed
// names, and no file of the NSGo client's web build is.
const webDir = "/usr/share/lodge/apps/mail/web"

var webArgs = []string{
	"--file", webDir + "/icon.svg",
	"--page", webDir + "/index.html", "/app/mail/",
	"--glob", webDir + "/assets/index-*.js",
	"--glob", webDir + "/assets/index-*.css",
	"--glob", webDir + "/assets/*.woff2",
	"--absent", webDir + "/nsgo.json",
	"--absent", webDir + "/*.wasm",
	"--absent", webDir + "/assets/nsgo.*.js",
	"--absent", webDir + "/assets/wasm_exec.*.js",
}

// webPage is Vite's entry page, with its script and style sheet at base.
func webPage(base string) string {
	return `<!doctype html>
<html lang="en">
  <head>
    <meta charset="UTF-8" />
    <title>Frostmail</title>
    <script type="module" crossorigin src="` + base + `assets/index-M2qHs_Hy.js"></script>
    <link rel="stylesheet" crossorigin href="` + base + `assets/index-BBaH3pQk.css">
  </head>
  <body><div id="root"></div></body>
</html>
`
}

// webDeb is a package with the React UI's web build, whose entry page is
// page, and extra. An extra entry takes the place of a file of the same name.
func webDeb(page string, extra ...debEntry) []debEntry {
	out := goodDeb()
	for i := range out {
		if out[i].name == "."+webDir+"/index.html" {
			out[i].body = page
		}
	}
	web := []debEntry{
		{name: "." + webDir + "/assets/", typ: tar.TypeDir, mode: 0o755},
		file("."+webDir+"/icon.svg", "<svg/>"),
		file("."+webDir+"/assets/index-M2qHs_Hy.js", "mount()"),
		file("."+webDir+"/assets/index-BBaH3pQk.css", "body{}"),
		file("."+webDir+"/assets/inter-latin-wght-normal-Dx4kXJAl.woff2", "wOF2"),
	}
	for _, e := range web {
		replaced := false
		for _, x := range extra {
			replaced = replaced || x.name == e.name
		}
		if !replaced {
			out = append(out, e)
		}
	}
	return append(out, extra...)
}

func TestDebCheckPassesTheReactWebBuild(t *testing.T) {
	if out, err := runDebCheck(t, writeDeb(t, control(debVersion), webDeb(webPage("/app/mail/"))), webArgs...); err != nil {
		t.Fatalf("deb-check failed the React UI's web build: %v\n%s", err, out)
	}
}

func TestDebCheckFailsAnotherWebBuild(t *testing.T) {
	good := webPage("/app/mail/")
	asset := func(name, body string) debEntry { return file("."+webDir+"/assets/"+name, body) }
	cases := []debCase{
		// The desktop's build has the same file names, and its page names
		// them at the root, where Lodge serves nothing of the app's.
		{"a page built for the desktop's base", control(debVersion), webDeb(webPage("/")),
			webDir + "/index.html loads /assets/index-M2qHs_Hy.js, which is not under /app/mail/"},
		{"a style sheet at the desktop's base", control(debVersion), webDeb(webPage("/")),
			webDir + "/index.html loads /assets/index-BBaH3pQk.css, which is not under /app/mail/"},
		{"a page with a relative base", control(debVersion), webDeb(webPage("./")), "loads ./assets/index-M2qHs_Hy.js, which is not under /app/mail/"},
		{"a page from another origin", control(debVersion), webDeb(webPage("https://cdn.example/app/mail/")), "which is not under /app/mail/"},
		{"a page of another build, whose script the package lacks", control(debVersion),
			webDeb(strings.ReplaceAll(good, "index-M2qHs_Hy.js", "index-0ldBu1ld.js")),
			"loads /app/mail/assets/index-0ldBu1ld.js, and the package has no nonempty file " + webDir + "/assets/index-0ldBu1ld.js"},
		{"an empty script", control(debVersion), webDeb(good, asset("index-M2qHs_Hy.js", "")), "the package has no nonempty file " + webDir + "/assets/index-M2qHs_Hy.js"},
		{"a script out of the app's directory", control(debVersion),
			webDeb(strings.ReplaceAll(good, "assets/index-M2qHs_Hy.js", "../mail/web/assets/index-M2qHs_Hy.js")), "the package has no nonempty file"},
		{"a page with no script", control(debVersion), webDeb(strings.ReplaceAll(good, "<script", "<!-- <script") + "-->"), "/index.html loads no script"},
		{"a page with no style sheet", control(debVersion), webDeb(strings.ReplaceAll(good, `rel="stylesheet"`, `rel="preload"`)), "/index.html loads no style sheet"},
		{"no font", control(debVersion), webDeb(good, asset("inter-latin-wght-normal-Dx4kXJAl.woff2", "")), "no nonempty regular file matches " + webDir + "/assets/*.woff2"},
		{"the NSGo build's manifest", control(debVersion), webDeb(good, file("."+webDir+"/nsgo.json", "{}")), "nsgo.json matches"},
		{"the NSGo client's Wasm", control(debVersion), webDeb(good, asset("app.0123abcd.wasm", "\x00asm")), "app.0123abcd.wasm matches"},
		{"NSGo's script", control(debVersion), webDeb(good, asset("nsgo.455f930283.js", "x")), "nsgo.455f930283.js matches"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := runDebCheck(t, writeDeb(t, c.control, c.data), webArgs...)
			if err == nil {
				t.Fatalf("deb-check passed a package with %s:\n%s", c.name, out)
			}
			if !strings.Contains(out, c.want) {
				t.Errorf("deb-check's output lacks %q:\n%s", c.want, out)
			}
		})
	}
}

// --no-text refuses a file that holds a text; make deb-check gives none now.
func TestDebCheckNoText(t *testing.T) {
	deb := writeDeb(t, control(debVersion), webDeb(webPage("/app/mail/"), file("."+webDir+"/assets/extra.js", `e="__marker$"+k`)))
	out, err := runDebCheck(t, deb, "--no-text", webDir+"/*", "__marker")
	if err == nil || !strings.Contains(out, "extra.js holds '__marker'") {
		t.Fatalf("deb-check did not refuse the text: %v\n%s", err, out)
	}
	if out, err := runDebCheck(t, deb, "--no-text", webDir+"/*", "__absent"); err != nil {
		t.Fatalf("deb-check refused a text no file holds: %v\n%s", err, out)
	}
}

func TestDebCheckPassesAGoodPackage(t *testing.T) {
	deb := writeDeb(t, control(debVersion), goodDeb())
	if out, err := runDebCheck(t, deb); err != nil {
		t.Fatalf("deb-check failed a good package: %v\n%s", err, out)
	}
}

// A debCase is a bad package and the error deb-check must give for it.
type debCase struct {
	name    string
	control []debEntry
	data    []debEntry
	want    string
}

func TestDebCheckFailsABadPackage(t *testing.T) {
	without := func(name string) []debEntry {
		var out []debEntry
		for _, e := range goodDeb() {
			if e.name != name {
				out = append(out, e)
			}
		}
		return out
	}
	with := func(extra ...debEntry) []debEntry { return append(goodDeb(), extra...) }
	good := control(debVersion)
	bin, req := firstArg("--exec"), firstArg("--file")
	cases := []debCase{
		{"wrong version", control("9.9.9"), goodDeb(), "Version is"},
		{"a maintainer script", control(debVersion, exe("./postinst")), goodDeb(), "maintainer scripts"},
		{"a maintainer script that is a link", control(debVersion, debEntry{name: "./postinst", typ: tar.TypeSymlink, mode: 0o777, link: "control"}), goodDeb(), "maintainer scripts"},
		{"a maintainer script that is a hard link", control(debVersion, debEntry{name: "./preinst", typ: tar.TypeLink, mode: 0o755, link: "./control"}), goodDeb(), "maintainer scripts"},
		{"a conffiles list", control(debVersion, file("./conffiles", "/etc/x\n")), goodDeb(), "not allowed"},
		{"a path under /etc", good, with(file("./etc/x", "x")), "not under /usr"},
		{"a path that climbs out of /usr", good, with(file("./usr/../etc/x", "x")), "not under /usr"},
		{"an absolute path", good, with(file("/usr/share/x", "x")), "not under /usr"},
		{"a link out of /usr", good, with(debEntry{name: "./usr/share/x", typ: tar.TypeSymlink, mode: 0o777, link: "../../etc/shadow"}), "no links"},
		{"links that climb out of /usr together", good, with(
			debEntry{name: "./usr/a", typ: tar.TypeSymlink, mode: 0o777, link: "/usr"},
			debEntry{name: "./usr/b", typ: tar.TypeSymlink, mode: 0o777, link: "a/../etc"}), "no links"},
		{"a hard link", good, with(debEntry{name: "./usr/share/x", typ: tar.TypeLink, mode: 0o644, link: "." + bin}), "no links"},
		{"a group-writable file", good, with(debEntry{name: "./usr/share/x", typ: tar.TypeReg, mode: 0o664, body: "x"}), "writable"},
		{"a file not owned by root", good, with(debEntry{name: "./usr/share/x", typ: tar.TypeReg, mode: 0o644, uid: 1000, body: "x"}), "owned by"},
		{"a missing binary named with a space", good, append(without("."+bin), exe("."+bin+" backup")), bin + " is missing"},
		{"a binary that is not executable", good, append(without("."+bin), file("."+bin, "\x7fELF")), "mode 0755"},
		{"a binary that is a link", good, append(without("."+bin), debEntry{name: "." + bin, typ: tar.TypeSymlink, mode: 0o777, link: "missing"}), bin + " is missing"},
		{"a line that is missing", good, append(without("."+keyUnitPath), file("."+keyUnitPath, "[Unit]\nType=simple\n")), "has no line"},
		{"a line that is only part of another", good, append(without("."+mainUnitPath), file("."+mainUnitPath, "[Unit]\nRequires=frostmail-secrets-key.service.bak\n")), "has no line"},
		{"a line on a missing file", good, without("." + mainUnitPath), mainUnitPath + " is missing"},
		{"an empty required file", good, append(without("."+req), file("."+req, "")), "is empty"},
	}
	if debManifest != "" {
		m := "." + debManifest
		cases = append(cases,
			debCase{"a manifest at another version", good, append(without(m), file(m, `{"version": "0x2x3", "x": {"version": "`+debVersion+`"}}`)), "has version"},
			debCase{"a manifest that is not JSON", good, append(without(m), file(m, `"version": "`+debVersion+`"`)), "not JSON"},
		)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := runDebCheck(t, writeDeb(t, c.control, c.data))
			if err == nil {
				t.Fatalf("deb-check passed a package with %s:\n%s", c.name, out)
			}
			if !strings.Contains(out, c.want) {
				t.Errorf("deb-check's output lacks %q:\n%s", c.want, out)
			}
		})
	}
}
