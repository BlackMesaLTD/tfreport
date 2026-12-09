package diagram

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/BlackMesaLTD/tfreport/internal/core"
)

var update = flag.Bool("update", false, "rewrite golden files")

func fixtureReport(t *testing.T) *core.Report {
	t.Helper()
	data, err := os.ReadFile("../../testdata/diagram_plan.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := core.GenerateReport(data, core.ReportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run: go test ./internal/diagram -update)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs from golden (run: go test ./internal/diagram -update)\n--- got ---\n%s", name, got)
	}
}

func TestGoldens(t *testing.T) {
	r := fixtureReport(t)
	for _, v := range []View{ViewOverview, ViewInContext, ViewChangesOnly} {
		for _, f := range []Format{FormatMermaid, FormatEraser} {
			o := Defaults()
			o.View = v
			g := Build(r, o)
			golden(t, string(v)+"."+string(f), Render(g, f, "LR")+"\n<!-- legend: "+Legend(g)+" -->\n")
		}
	}
}

func groupByLabel(g Graph, prefix string) (Group, bool) {
	for _, grp := range g.Groups {
		if strings.HasPrefix(grp.Label, prefix) {
			return grp, true
		}
	}
	return Group{}, false
}

func TestBuild_Views(t *testing.T) {
	r := fixtureReport(t)

	ov := Build(r, Options{View: ViewOverview, GroupSameTypeAbove: 3, Neighbors: true})
	if len(ov.Groups) != 7 {
		t.Errorf("overview groups = %d, want 7 (root, bootstrap, monitor, nsg, spoke, vnet, legacy)", len(ov.Groups))
	}
	for _, grp := range ov.Groups {
		if !grp.Collapsed || len(grp.Nodes) != 0 {
			t.Errorf("overview: %q should be a single node", grp.Label)
		}
	}
	if len(ov.Edges) != 5 {
		t.Errorf("overview edges = %d, want 5", len(ov.Edges))
	}

	ic := Build(r, Options{View: ViewInContext, GroupSameTypeAbove: 3, Neighbors: true})
	vnet, _ := groupByLabel(ic, "vnet")
	if vnet.Collapsed || vnet.Kind != KindReplace {
		t.Errorf("in_context vnet = %+v", vnet)
	}
	// Inner module calls are containers of their own: vnet holds its own
	// unchanged vnet resource, and the nested subnets call holds the new
	// subnet plus the two unchanged ones.
	hasNode := func(nodes []Node, kind Kind, label string) bool {
		for _, n := range nodes {
			if n.Kind == kind && n.Label == label {
				return true
			}
		}
		return false
	}
	if !hasNode(vnet.Nodes, KindUnchanged, "1 terraform data") {
		t.Errorf("in_context vnet should show its own 1 unchanged resource: %+v", vnet.Nodes)
	}
	if len(vnet.Groups) != 1 || vnet.Groups[0].Label != "subnets" || vnet.Groups[0].Kind != KindCreate ||
		vnet.Groups[0].Icon != DefaultModuleIcon || vnet.Groups[0].Path != "module.vnet.module.subnets" {
		t.Fatalf("in_context vnet should contain the subnets call as a container: %+v", vnet.Groups)
	}
	if sub := vnet.Groups[0]; !hasNode(sub.Nodes, KindUnchanged, "2 terraform datas") || !hasNode(sub.Nodes, KindCreate, "terraform data subnet #2") {
		t.Errorf("subnets container nodes: %+v", sub.Nodes)
	}
	if mon, _ := groupByLabel(ic, "monitor"); !mon.Collapsed {
		t.Error("in_context: unchanged monitor should stay collapsed")
	}

	co := Build(r, Options{View: ViewChangesOnly, GroupSameTypeAbove: 3, Neighbors: true})
	mon, ok := groupByLabel(co, "monitor")
	if !ok || !mon.Stub {
		t.Error("changes_only: monitor should be a neighbour stub")
	}
	noN := Build(r, Options{View: ViewChangesOnly, GroupSameTypeAbove: 3, Neighbors: false})
	if _, ok := groupByLabel(noN, "monitor"); ok {
		t.Error("neighbors=false: monitor should be hidden")
	}
	for _, e := range noN.Edges {
		if strings.Contains(e.To, "monitor") || strings.Contains(e.From, "monitor") {
			t.Error("edge to hidden group kept")
		}
	}
}

func TestBuild_LabelsAndGroups(t *testing.T) {
	g := Build(fixtureReport(t), Defaults())
	spoke, _ := groupByLabel(g, "spoke")
	if spoke.Label != "spoke — renamed from spoke_old" || spoke.Kind != KindMove {
		t.Errorf("whole-module move: %+v", spoke)
	}
	nsg, _ := groupByLabel(g, "nsg")
	if nsg.Label != "nsg · 2 instances" {
		t.Errorf("nsg label = %q", nsg.Label)
	}
	var sawApp, sawIdx bool
	for _, n := range nsg.Nodes {
		sawApp = sawApp || strings.HasPrefix(n.Label, "app · ")
		sawIdx = sawIdx || strings.Contains(n.Label, "assoc #0")
	}
	if !sawApp || !sawIdx {
		t.Errorf("instance keys not humanised: %+v", nsg.Nodes)
	}
	legacy, ok := groupByLabel(g, "legacy")
	if !ok || !legacy.Leaving || legacy.Kind != KindForget {
		t.Errorf("forgotten module: %+v", legacy)
	}
	root, _ := groupByLabel(g, "root module")
	var badge bool
	for _, n := range root.Nodes {
		if n.Kind == KindUpdate && n.Marker == "⚠️📥" && strings.HasPrefix(n.Title(), "⚠️📥 ") {
			badge = true
		}
	}
	if !badge {
		t.Errorf("import+update should be an update node led by ⚠️📥: %+v", root.Nodes)
	}
}

// Every changed node and group leads with its change emoji, so the kind
// reads without colour; unchanged ones carry no marker.
func TestBuild_TitleMarkers(t *testing.T) {
	g := Build(fixtureReport(t), Options{View: ViewInContext, GroupSameTypeAbove: 3, Neighbors: true})
	for _, grp := range g.Groups {
		want := ""
		if grp.Kind != KindUnchanged {
			want = grp.Kind.Emoji()
		}
		if grp.Marker != want {
			t.Errorf("group %q: marker %q, want %q", grp.Label, grp.Marker, want)
		}
		for _, n := range grp.Nodes {
			if n.Kind == KindUnchanged {
				if n.Marker != "" {
					t.Errorf("unchanged node %q has marker %q", n.Label, n.Marker)
				}
				continue
			}
			if !strings.HasPrefix(n.Marker, n.Kind.Emoji()) || n.Title() != n.Marker+" "+n.Label {
				t.Errorf("node %q (%s): title %q", n.Label, n.Kind, n.Title())
			}
		}
	}
	legacy, _ := groupByLabel(g, "legacy")
	if legacy.Title() != "📤 legacy" {
		t.Errorf("forgotten module title = %q", legacy.Title())
	}
}

// Eraser colours are the shared hex strokes — named colours outside
// Eraser's palette (brown) silently rendered as something else.
func TestEraser_HexColours(t *testing.T) {
	out := Eraser(Build(fixtureReport(t), Options{View: ViewInContext, GroupSameTypeAbove: 3, Neighbors: true}), "LR")
	for _, k := range []Kind{KindForget, KindUpdate, KindReplace, KindCreate, KindMove, KindImport, KindUnchanged} {
		if want := `color: "` + k.Style().Stroke + `"`; !strings.Contains(out, want) {
			t.Errorf("Eraser output lacks %s for %s", want, k)
		}
	}
	if eraserNamedColour.MatchString(out) {
		t.Errorf("Eraser output still uses a named colour:\n%s", out)
	}
	if !strings.Contains(out, `leaving_terraform [label: "📤 Leaving Terraform", color: "#6d4c41"]`) {
		t.Errorf("leaving container not brown:\n%s", out)
	}
}

// The Mermaid "Leaving Terraform" container is brown too, not Mermaid's
// default subgraph yellow.
func TestMermaid_LeavingContainerClassed(t *testing.T) {
	out := Mermaid(Build(fixtureReport(t), Defaults()), "LR")
	if !strings.Contains(out, "  class leaving_terraform forget\n") {
		t.Errorf("leaving container has no forget class:\n%s", out)
	}
}

// Eraser icon nodes have no filled backdrop, so every resource sits in its
// own container in its own colour — an unchanged one inside a changed
// module stays visibly unchanged (pale grey), not on the module's colour.
func TestEraser_ChangedNodesWrapped(t *testing.T) {
	g := Build(fixtureReport(t), Options{View: ViewInContext, GroupSameTypeAbove: 3, Neighbors: true,
		DisplayNames: map[string]string{"terraform_data": "data"}})
	out := Eraser(g, "LR")
	var changed, unchanged int
	for _, n := range allNodes(g.Groups) {
		{
			if n.Kind == KindUnchanged {
				unchanged++
			} else {
				changed++
			}
			colour := n.Kind.Style().Stroke
			wrap := wrapperID(n.ID) + ` [label: "` + eraserText(n.Title()) + `", color: "` + colour + `"] {`
			if !strings.Contains(out, wrap) {
				t.Errorf("changed node %s not wrapped: want %q", n.ID, wrap)
			}
		}
	}
	if changed == 0 || unchanged == 0 {
		t.Fatalf("fixture should have both changed (%d) and unchanged (%d) nodes", changed, unchanged)
	}
}

// Module containers carry the Terraform icon unless config names one.
func TestModuleIcon_DefaultTerraform(t *testing.T) {
	g := Build(fixtureReport(t), Defaults())
	for _, grp := range g.Groups {
		if grp.Icon != DefaultModuleIcon {
			t.Errorf("group %q icon %q, want %q", grp.Label, grp.Icon, DefaultModuleIcon)
		}
	}
	r := fixtureReport(t)
	o := Defaults()
	o.ModuleIcons = map[string]string{"vnet": "azure-virtual-networks"}
	g = Build(r, o)
	if vnet, _ := groupByLabel(g, "vnet"); vnet.Icon != "azure-virtual-networks" {
		t.Errorf("configured module icon ignored: %q", vnet.Icon)
	}
	if !strings.Contains(Eraser(g, "LR"), "icon: terraform") {
		t.Error("Eraser output lacks the terraform icon")
	}
}

// allNodes collects the nodes of groups and all their inner groups.
func allNodes(groups []Group) []Node {
	var out []Node
	for _, g := range groups {
		out = append(out, g.Nodes...)
		out = append(out, allNodes(g.Groups)...)
	}
	return out
}

// Arrows land on the inner call that consumes the input when it is drawn,
// labelled with that call's own input names.
func TestBuild_EdgesToInnerCalls(t *testing.T) {
	g := Build(scenarioReport(t, "02-subnet-resize"), scenarioOptions(t, ViewInContext))
	vnet, _ := groupByLabel(g, "vnet")
	var nsg Group
	for _, cg := range vnet.Groups {
		if cg.Path == "module.vnet.module.nsg" {
			nsg = cg
		}
	}
	if nsg.ID == "" || nsg.Label != "nsg · 3 instances" || nsg.Kind != KindUpdate || nsg.Marker != "⚠️" {
		t.Fatalf("vnet.nsg container: %+v", nsg)
	}
	boot, _ := groupByLabel(g, "bootstrap")
	var found bool
	for _, e := range g.Edges {
		if e.From == boot.ID && e.To == nsg.ID {
			found = true
			if !strings.Contains(e.Label, "resource_group") {
				t.Errorf("bootstrap → vnet.nsg label %q lacks resource_group", e.Label)
			}
		}
		if e.From == vnet.ID && e.To == nsg.ID || e.From == nsg.ID && e.To == vnet.ID {
			t.Errorf("edge between a container and its own inner call: %+v", e)
		}
	}
	if !found {
		t.Errorf("no bootstrap → vnet.nsg edge: %+v", g.Edges)
	}
}

// An arrow whose far end isn't drawn is dropped, never lifted onto the
// root module's box (which does not contain the top-level calls); and an
// arrow with no input name renders as valid diagram code.
func TestBuild_EdgesNeverLiftToRoot(t *testing.T) {
	for _, name := range scenarioNames {
		for _, v := range []View{ViewOverview, ViewInContext, ViewChangesOnly} {
			g := Build(scenarioReport(t, name), scenarioOptions(t, v))
			root := groupID("")
			for _, e := range g.Edges {
				if e.From == root || e.To == root {
					t.Errorf("%s/%s: edge touches the root module: %+v", name, v, e)
				}
			}
		}
	}
	g := Graph{Groups: []Group{{ID: "a", Collapsed: true}, {ID: "b", Collapsed: true}}, Edges: []Edge{{From: "a", To: "b"}}}
	if mm := Mermaid(g, "LR"); !strings.Contains(mm, "  a -.-> b\n") || strings.Contains(mm, "||") {
		t.Errorf("unlabelled Mermaid edge:\n%s", mm)
	}
	if er := Eraser(g, "LR"); !strings.Contains(er, "a --> b\n") || strings.Contains(er, "b: ") {
		t.Errorf("unlabelled Eraser edge:\n%s", er)
	}
}

var eraserNamedColour = regexp.MustCompile(`color: [a-z]`)
var eraserColourProp = regexp.MustCompile(`, color: "#[0-9a-f]{6}"`)

func TestBuild_ImportsPolicies(t *testing.T) {
	mk := func(n int) *core.Report {
		var rcs []core.ResourceChange
		for i := 0; i < n; i++ {
			rcs = append(rcs, core.ResourceChange{
				Address: "module.net.azurerm_subnet.s" + string(rune('a'+i)), ModulePath: "module.net",
				ResourceType: "azurerm_subnet", ResourceName: "s", Mode: "managed", Action: core.ActionNoOp, IsImport: true,
			})
		}
		return &core.Report{ModuleGroups: []core.ModuleGroup{{Path: "module.net", Changes: rcs}}}
	}
	o := Defaults()
	g := Build(mk(2), o)
	if net, _ := groupByLabel(g, "net"); len(net.Nodes) != 1 || net.Nodes[0].Label != "2 subnets imported" {
		t.Errorf("grouped: %+v", net.Nodes)
	}
	o.Imports = ImportsEach
	if net, _ := groupByLabel(Build(mk(2), o), "net"); len(net.Nodes) != 2 {
		t.Errorf("each: %+v", net.Nodes)
	}
	o.Imports = ImportsHidden
	if net, _ := groupByLabel(Build(mk(2), o), "net"); len(net.Nodes) != 0 || !strings.Contains(net.Label, "📥 2 imported") {
		t.Errorf("hidden: %+v", net)
	}
	o.Imports = ImportsEach
	if net, _ := groupByLabel(Build(mk(5), o), "net"); len(net.Nodes) != 1 {
		t.Errorf("each still aggregates past the threshold: %+v", net.Nodes)
	}
}

func TestBuild_DataAndManagedNeverAggregate(t *testing.T) {
	r := &core.Report{ModuleGroups: []core.ModuleGroup{{Path: "module.m", Changes: []core.ResourceChange{
		{Address: "module.m.data.x_t.a", ModulePath: "module.m", ResourceType: "x_t", ResourceName: "a", Mode: "data", Action: core.ActionNoOp, IsImport: true},
		{Address: "module.m.x_t.a", ModulePath: "module.m", ResourceType: "x_t", ResourceName: "a", Mode: "managed", Action: core.ActionNoOp, IsImport: true},
	}}}}
	o := Defaults()
	o.GroupSameTypeAbove = 0
	m, _ := groupByLabel(Build(r, o), "m")
	if len(m.Nodes) != 2 {
		t.Errorf("data and managed of one type merged: %+v", m.Nodes)
	}
}

func TestBuild_NoTopologyNote(t *testing.T) {
	r := fixtureReport(t)
	r.Topology = nil
	g := Build(r, Defaults())
	if len(g.Notes) == 0 || len(g.Edges) != 0 {
		t.Errorf("v2 report: notes=%v edges=%d", g.Notes, len(g.Edges))
	}
	for _, grp := range g.Groups {
		if grp.Leaving {
			t.Error("without topology nothing can be called leaving")
		}
	}
}

func TestIDs_UniqueAndStable(t *testing.T) {
	r := fixtureReport(t)
	o := Defaults()
	o.View = ViewInContext
	a, b := Build(r, o), Build(r, o)
	seen := map[string]bool{}
	for i, grp := range a.Groups {
		if grp.ID != b.Groups[i].ID {
			t.Error("unstable group ID")
		}
		for _, id := range append([]string{grp.ID}, nodeIDs(grp)...) {
			if seen[id] {
				t.Errorf("duplicate ID %s", id)
			}
			seen[id] = true
		}
	}
	if stableID("n", "a.b") == stableID("n", "a_b") {
		t.Error("sanitised keys collided")
	}
	if nodeID("m", "managed", "x.y", "") == nodeID("m", "managed", "x.y", "dep1") {
		t.Error("deposed object shares the current object's ID")
	}
}

func nodeIDs(g Group) []string {
	var out []string
	for _, n := range g.Nodes {
		out = append(out, n.ID)
	}
	return out
}

// Arbitrary for_each keys must never break the diagram syntax.
func FuzzLabels(f *testing.F) {
	for _, s := range []string{`app`, `a"b`, `<x>&#`, "back`tick|pipe", "multi\nline", `ü 🎉`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, key string) {
		if !utf8.ValidString(key) {
			return
		}
		quoted := `"` + strings.ReplaceAll(key, `"`, `\"`) + `"`
		r := &core.Report{ModuleGroups: []core.ModuleGroup{{Path: "module.m[" + quoted + "]", Changes: []core.ResourceChange{{
			Address: "module.m[" + quoted + "].x_t.a", ModulePath: "module.m[" + quoted + "]", ResourceType: "x_t", ResourceName: "a",
			Mode: "managed", Action: core.ActionCreate,
		}}}}}
		g := Build(r, Defaults())
		mm := Mermaid(g, "LR")
		for _, line := range strings.Split(mm, "\n") {
			if i := strings.Index(line, `["`); i >= 0 {
				inner := line[i+2 : strings.LastIndex(line, `"]`)]
				if strings.ContainsAny(inner, "\"<>`|\n") {
					t.Fatalf("unescaped Mermaid label: %q", line)
				}
			}
		}
		for _, line := range strings.Split(Eraser(g, "LR"), "\n") {
			if i := strings.Index(line, `label: "`); i >= 0 {
				rest := eraserColourProp.ReplaceAllString(line[i+len(`label: "`):], "")
				if strings.Count(rest, `"`) != 1 {
					t.Fatalf("unescaped Eraser label: %q", line)
				}
			}
		}
	})
}

func TestLegend(t *testing.T) {
	g := Build(fixtureReport(t), Defaults())
	l := Legend(g)
	for _, want := range []string{"🔁 destroyed and recreated", "📤 no longer managed", "not network connections"} {
		if !strings.Contains(l, want) {
			t.Errorf("legend missing %q: %s", want, l)
		}
	}
}

func TestHelpers(t *testing.T) {
	if humanKey(`"app"`) != "app" || humanKey("2") != "#2" || humanKey("") != "" {
		t.Error("humanKey")
	}
	if typeDisplay("managed", "azurerm_route_table", nil) != "route table" || typeDisplay("data", "aws_vpc", nil) != "data: vpc" {
		t.Error("typeDisplay")
	}
	if typeDisplay("managed", "azurerm_subnet", map[string]string{"azurerm_subnet": "Subnet"}) != "Subnet" {
		t.Error("display names")
	}
	if plural("security rule") != "security rules" || plural("policy") != "policies" || plural("address") != "addresses" {
		t.Error("plural")
	}
	if mermaidEscape(`a"b<c>&#`) != "a#quot;b#lt;c#gt;#amp;#35;" {
		t.Errorf("mermaidEscape = %q", mermaidEscape(`a"b<c>&#`))
	}
}
