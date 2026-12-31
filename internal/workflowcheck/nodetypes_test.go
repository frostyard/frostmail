package workflowcheck

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// nodePin is one Node version a workflow names: NODE_VERSION in an env
// mapping or the literal node-version of setup-node.
type nodePin struct {
	where   string
	version string
}

// nodeMajor returns the major number of a version such as 24.19.5 or v24.24.0.
func nodeMajor(version string) (string, bool) {
	major, _, ok := strings.Cut(strings.TrimPrefix(version, "v"), ".")
	if !ok || major == "" || strings.Trim(major, "0123456789") != "" {
		return "", false
	}
	return major, true
}

// nodeTypesGaps lists what in typesVersion disagrees with the workflows'
// Node pins. @types/node must stay in the Node major the app runs on: a
// newer major accepts APIs the Node in CI and the Flatpak build lacks.
func nodeTypesGaps(typesVersion string, pins []nodePin) []string {
	var gaps []string
	major, ok := nodeMajor(typesVersion)
	if !ok {
		return []string{"@types/node version " + typesVersion + " has no major"}
	}
	if len(pins) == 0 {
		gaps = append(gaps, "no workflow names a Node version")
	}
	for _, pin := range pins {
		pinMajor, ok := nodeMajor(pin.version)
		if !ok {
			gaps = append(gaps, pin.where+": node version "+pin.version+" has no major")
			continue
		}
		if major != pinMajor {
			gaps = append(gaps, "@types/node "+typesVersion+" has major "+major+", want "+pinMajor+" as "+pin.where+" names "+pin.version)
		}
	}
	return gaps
}

// workflowNodePins collects every Node version the workflows name: each
// NODE_VERSION and each literal node-version (expressions name NODE_VERSION
// and are skipped). TestNodeTypesMatchTheWorkflows requires ci.yml's and
// flatpak.yml's NODE_VERSION to be among them.
func workflowNodePins(t *testing.T) []nodePin {
	t.Helper()
	var pins []nodePin
	for name, root := range workflows(t) {
		walk(root, func(m *yaml.Node) {
			for _, key := range []string{"NODE_VERSION", "node-version"} {
				n := get(m, key)
				if n == nil || n.Kind != yaml.ScalarNode || strings.Contains(n.Value, "${{") {
					continue
				}
				pins = append(pins, nodePin{
					where:   name + ":" + key,
					version: n.Value,
				})
			}
		})
	}
	return pins
}

// TestNodeTypesMatchTheWorkflows: the Wails UI's @types/node keeps the
// major of every Node version the workflows name (ci.yml and flatpak.yml's
// NODE_VERSION, and the literal node-version of setup-node elsewhere), so
// the type check cannot accept APIs the Node that builds the app lacks.
func TestNodeTypesMatchTheWorkflows(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "cmd", "frostmail-wails", "frontend", "package.json"))
	if err != nil {
		t.Fatalf("package.json: %v", err)
	}
	var pkg struct {
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		t.Fatalf("package.json: %v", err)
	}
	typesVersion, ok := pkg.DevDependencies["@types/node"]
	if !ok {
		t.Fatal("package.json: devDependencies has no @types/node")
	}
	pins := workflowNodePins(t)
	ci, flatpak := false, false
	for _, pin := range pins {
		ci = ci || strings.HasPrefix(pin.where, "ci.yml:NODE_VERSION")
		flatpak = flatpak || strings.HasPrefix(pin.where, "flatpak.yml:NODE_VERSION")
	}
	if !ci || !flatpak {
		t.Errorf("workflows name NODE_VERSION in ci.yml=%v flatpak.yml=%v, want both", ci, flatpak)
	}
	for _, gap := range nodeTypesGaps(typesVersion, pins) {
		t.Error(gap)
	}
	t.Logf("@types/node %s, %d workflow Node pins", typesVersion, len(pins))
}

// TestNodeTypesGaps checks the rule on its own: a matching major passes, a
// newer @types/node or another Node major in a workflow fails.
func TestNodeTypesGaps(t *testing.T) {
	pins := []nodePin{
		{where: "ci.yml:NODE_VERSION", version: "24.24.0"},
		{where: "flatpak.yml:NODE_VERSION", version: "24.24.0"},
	}
	for _, tc := range []struct {
		name    string
		types   string
		pins    []nodePin
		problem bool
	}{
		{name: "same major", types: "24.19.5", pins: pins},
		{name: "types ahead", types: "26.6.11", pins: pins, problem: true},
		{name: "one workflow ahead", types: "24.19.5", pins: []nodePin{{where: "ci.yml:NODE_VERSION", version: "26.0.0"}}, problem: true},
		{name: "no pin", types: "24.19.5", problem: true},
		{name: "types without major", types: "latest", pins: pins, problem: true},
		{name: "pin with v prefix", types: "24.19.5", pins: []nodePin{{where: "ci.yml:NODE_VERSION", version: "v24.24.0"}}},
	} {
		gaps := nodeTypesGaps(tc.types, tc.pins)
		if (len(gaps) > 0) != tc.problem {
			t.Errorf("%s: nodeTypesGaps(%q, %v) = %v, want a problem=%v", tc.name, tc.types, tc.pins, gaps, tc.problem)
		}
	}
}

// TestDependabotIgnoresOnlyNodeTypesMajor: the npm entry ignores only major
// updates of @types/node, so its 24.x minor and patch updates still arrive.
func TestDependabotIgnoresOnlyNodeTypesMajor(t *testing.T) {
	found := false
	for _, u := range readDependabot(t).Updates {
		if u.Ecosystem != "npm" {
			continue
		}
		for _, ig := range u.Ignore {
			if ig.Name != "@types/node" {
				continue
			}
			found = true
			if !slices.Equal(ig.UpdateTypes, []string{"version-update:semver-major"}) {
				t.Errorf("npm entry: @types/node ignore has update-types %v, want only [version-update:semver-major]", ig.UpdateTypes)
			}
			if len(ig.Versions) != 0 {
				t.Errorf("npm entry: @types/node ignore has versions %v, want none", ig.Versions)
			}
		}
	}
	if !found {
		t.Fatal("dependabot.yml: the npm entry has no ignore for @types/node")
	}
}
