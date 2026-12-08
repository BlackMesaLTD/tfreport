package core

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
)

func diagramFixtureReport(t *testing.T, includeNoOp bool) *Report {
	t.Helper()
	data, _ := loadDiagramFixture(t)
	r, err := GenerateReport(data, ReportOptions{IncludeNoOp: includeNoOp})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestBuildTopology_Fixture(t *testing.T) {
	r := diagramFixtureReport(t, false)
	topo := r.Topology
	if topo == nil {
		t.Fatal("no topology")
	}

	var paths []string
	for _, c := range topo.Calls {
		paths = append(paths, c.Path)
	}
	wantPaths := []string{"", "module.bootstrap", "module.monitor", "module.nsg", "module.spoke", "module.vnet", "module.vnet.module.subnets"}
	if !reflect.DeepEqual(paths, wantPaths) {
		t.Errorf("calls = %v, want %v (legacy has no config; spare has no resources)", paths, wantPaths)
	}

	got := map[string]string{}
	for _, l := range topo.Links {
		got[l.From+" -> "+l.To] = l.Kind + ":" + strings.Join(l.Via, ",")
	}
	want := map[string]string{
		"module.bootstrap -> module.vnet": "reference:rg_name",
		"module.vnet -> module.nsg":       "reference:subnet_id",
		"module.vnet -> module.spoke":     "reference:vnet_id",
		"module.vnet -> module.monitor":   "reference:vnet_id",
		"module.nsg -> module.monitor":    "depends_on:",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("links = %v\nwant %v", got, want)
	}

	nsg, _ := topo.Call("module.nsg")
	if !reflect.DeepEqual(nsg.Instances, []string{`"app"`, `"data"`}) {
		t.Errorf("nsg instances = %v", nsg.Instances)
	}
	sub, _ := topo.Call("module.vnet.module.subnets")
	if sub.Source != "../subnets" || sub.Unchanged["terraform_data"] != 2 {
		t.Errorf("nested call = %+v", sub)
	}
	if root, _ := topo.Call(""); root.Unchanged["terraform_data"] != 1 {
		t.Errorf("root unchanged = %v (root_marker only — imported_rt is an import)", root.Unchanged)
	}
}

// Unchanged counts come from the plan before the no-op filter, so they are
// identical with and without --include-noop.
func TestBuildTopology_IndependentOfNoOpFilter(t *testing.T) {
	a := diagramFixtureReport(t, false).Topology
	b := diagramFixtureReport(t, true).Topology
	if !reflect.DeepEqual(a, b) {
		t.Error("topology differs with IncludeNoOp")
	}
}

func TestResolveModuleRefs_Scoping(t *testing.T) {
	parent := map[string][]string{"vnet_id": {"module.vnet"}}
	got := resolveModuleRefs([]string{
		"module.peer.id", "module.peer", // scoped to the current module
		`module.many["a"].out`, // instance keys stripped
		"var.vnet_id",          // resolved through the parent's inputs
		"var.unknown", "terraform_data.x.id", "each.key", "local.y", "path.module",
	}, "module.hub.", parent)
	want := []string{"module.hub.module.peer", "module.hub.module.many", "module.vnet"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestExpressionRefs_NestedBlocks(t *testing.T) {
	var e tfjson.Expression
	if err := json.Unmarshal([]byte(`[{"x": {"references": ["module.a.out", "module.a"]}}, {"y": {"references": ["var.z"]}}]`), &e); err != nil {
		t.Fatal(err)
	}
	got := expressionRefs(&e)
	if len(got) != 3 {
		t.Errorf("nested refs = %v", got)
	}
	if expressionRefs(nil) != nil {
		t.Error("nil expression")
	}
}

func TestBuildTopology_NoConfiguration(t *testing.T) {
	if BuildTopology(&tfjson.Plan{}, nil) != nil {
		t.Error("expected nil topology without configuration")
	}
}

func TestGenericModulePath(t *testing.T) {
	cases := map[string]string{
		"":                                  "",
		"module.a":                          "module.a",
		`module.nsg["app"].module.x[0]`:     "module.nsg.module.x",
		`module.k["a.b"].module.inner["c"]`: "module.k.module.inner",
	}
	for in, want := range cases {
		if got := GenericModulePath(in); got != want {
			t.Errorf("GenericModulePath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTopoTypeKey(t *testing.T) {
	if TopoTypeKey("data", "x") != "data.x" || TopoTypeKey("managed", "x") != "x" || TopoTypeKey("", "x") != "x" {
		t.Error("TopoTypeKey")
	}
}

func TestReportIO_TopologyModeDeposedRoundTrip(t *testing.T) {
	r := diagramFixtureReport(t, false)
	r.ModuleGroups[0].Changes[0].DeposedKey = "abc123"
	data, err := MarshalReport(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"schema_version": 3`) || !strings.Contains(string(data), `"topology"`) {
		t.Error("v3 report should carry schema_version 3 and topology")
	}
	got, err := UnmarshalReport(data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Topology, r.Topology) {
		t.Error("topology lost in round trip")
	}
	if got.ModuleGroups[0].Changes[0].DeposedKey != "abc123" {
		t.Error("deposed key lost")
	}
	for _, g := range got.ModuleGroups {
		for _, rc := range g.Changes {
			if rc.Mode == "" {
				t.Errorf("%s: mode lost", rc.Address)
			}
		}
	}

	r.Topology = nil
	data, _ = MarshalReport(r)
	if !strings.Contains(string(data), `"schema_version": 2`) {
		t.Error("a report without topology should still be written as schema 2")
	}
}

func TestParsePlan_ModeAndDeposed(t *testing.T) {
	_, byAddr := loadDiagramFixture(t)
	if byAddr["data.terraform_remote_state.shared"].Mode != "data" || byAddr["terraform_data.root_marker"].Mode != "managed" {
		t.Error("mode not parsed")
	}
	plan := `{"format_version":"1.2","resource_changes":[{"address":"a.b","mode":"managed","type":"a","name":"b","deposed":"d1","change":{"actions":["delete"]}}]}`
	changes, err := ParsePlan([]byte(plan))
	if err != nil || len(changes) != 1 || changes[0].DeposedKey != "d1" {
		t.Errorf("deposed not parsed: %+v %v", changes, err)
	}
}

func TestActionRegistry_Styles(t *testing.T) {
	for _, info := range ActionRegistry() {
		if info.Style.Fill == "" || info.Style.Stroke == "" || info.Style.Eraser == "" || info.Style.Word == "" {
			t.Errorf("action %q has an incomplete diagram style: %+v", info.Action, info.Style)
		}
	}
	for _, op := range StateOpOrder {
		if StateOpStyle(op).Fill == "" {
			t.Errorf("state op %q has no style", op)
		}
	}
}

func TestWorstChange(t *testing.T) {
	cases := []struct {
		c    map[Action]int
		o    map[StateOp]int
		want string
	}{
		{nil, nil, "no change"},
		{map[Action]int{ActionCreate: 1, ActionReplace: 1}, nil, "replace"},
		{map[Action]int{ActionForget: 1}, map[StateOp]int{StateOpImport: 1}, "forget"},
		{nil, map[StateOp]int{StateOpMove: 1, StateOpImport: 1}, "import"},
		{map[Action]int{ActionRead: 2}, map[StateOp]int{StateOpMove: 1}, "move"},
		{map[Action]int{ActionRead: 2, ActionNoOp: 5}, nil, "read"},
	}
	for _, c := range cases {
		if got := WorstChange(c.c, c.o); got != c.want {
			t.Errorf("WorstChange(%v,%v) = %q, want %q", c.c, c.o, got, c.want)
		}
	}
}
