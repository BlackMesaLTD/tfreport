package core

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"
)

// The diagram fixture (testdata/diagram_plan.json) is generated from real
// terraform output by scripts/gen-diagram-fixture.sh. These tests pin the
// cases it must keep covering, so a regeneration can't silently drop one.

const diagramFixture = "../../testdata/diagram_plan.json"

func loadDiagramFixture(t *testing.T) ([]byte, map[string]ResourceChange) {
	t.Helper()
	data, err := os.ReadFile(diagramFixture)
	if err != nil {
		t.Fatalf("reading fixture: %v (regenerate with scripts/gen-diagram-fixture.sh)", err)
	}
	changes, err := ParsePlan(data)
	if err != nil {
		t.Fatalf("ParsePlan: %v", err)
	}
	byAddr := make(map[string]ResourceChange, len(changes))
	for _, rc := range changes {
		byAddr[rc.Address] = rc
	}
	return data, byAddr
}

func TestDiagramFixture_ChangeCoverage(t *testing.T) {
	_, byAddr := loadDiagramFixture(t)

	cases := []struct {
		address string
		action  Action
		ops     []StateOp
	}{
		{"module.vnet.module.subnets.terraform_data.subnet[2]", ActionCreate, nil},
		{`module.nsg["app"].terraform_data.nsg`, ActionUpdate, nil},
		{`module.nsg["app"].terraform_data.assoc[0]`, ActionDelete, nil},
		{"module.vnet.terraform_data.gateway", ActionReplace, nil},
		{"module.bootstrap.terraform_data.resource_group", ActionNoOp, []StateOp{StateOpMove}},
		{`module.spoke["app"].terraform_data.vnet`, ActionNoOp, []StateOp{StateOpMove}},
		{"module.legacy.terraform_data.peering", ActionForget, []StateOp{StateOpForget}},
		{"terraform_data.imported_rt", ActionNoOp, []StateOp{StateOpImport}},
		{"terraform_data.imported_kv", ActionUpdate, []StateOp{StateOpImport}},
		{"data.terraform_remote_state.shared", ActionRead, nil},
		{"terraform_data.root_marker", ActionNoOp, nil},
		{"module.monitor.terraform_data.workspace", ActionNoOp, nil},
	}
	for _, c := range cases {
		rc, ok := byAddr[c.address]
		if !ok {
			t.Errorf("fixture lost %s", c.address)
			continue
		}
		if rc.Action != c.action {
			t.Errorf("%s: action %q, want %q", c.address, rc.Action, c.action)
		}
		got := rc.StateOps()
		if len(got) != len(c.ops) {
			t.Errorf("%s: state ops %v, want %v", c.address, got, c.ops)
			continue
		}
		for i := range got {
			if got[i] != c.ops[i] {
				t.Errorf("%s: state ops %v, want %v", c.address, got, c.ops)
			}
		}
	}
	if prev := byAddr[`module.spoke["app"].terraform_data.vnet`].PreviousAddress; prev != "module.spoke_old.terraform_data.vnet" {
		t.Errorf("whole-module move: previous address %q", prev)
	}
}

// fixtureCall mirrors the parts of the plan's configuration block the
// topology work needs; decoded independently of tfjson on purpose, so the
// test documents the raw JSON shape.
type fixtureCall struct {
	Source          string                     `json:"source"`
	Expressions     map[string]json.RawMessage `json:"expressions"`
	DependsOn       []string                   `json:"depends_on"`
	CountExpression json.RawMessage            `json:"count_expression"`
	Module          struct {
		ModuleCalls map[string]fixtureCall `json:"module_calls"`
	} `json:"module"`
}

func fixtureCallRefs(c fixtureCall) []string {
	seen := map[string]bool{}
	for _, raw := range c.Expressions {
		var e struct {
			References []string `json:"references"`
		}
		if json.Unmarshal(raw, &e) == nil {
			for _, r := range e.References {
				seen[r] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for r := range seen {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

func TestDiagramFixture_ConfigurationLinks(t *testing.T) {
	data, _ := loadDiagramFixture(t)
	var plan struct {
		Configuration struct {
			RootModule struct {
				ModuleCalls map[string]fixtureCall `json:"module_calls"`
			} `json:"root_module"`
		} `json:"configuration"`
	}
	if err := json.Unmarshal(data, &plan); err != nil {
		t.Fatal(err)
	}
	calls := plan.Configuration.RootModule.ModuleCalls

	// Module → module links via input references.
	links := map[string]string{
		"vnet":    "module.bootstrap.rg_name",
		"nsg":     "module.vnet.subnet_ids",
		"spoke":   "module.vnet.vnet_id",
		"monitor": "module.vnet.vnet_id",
	}
	for call, ref := range links {
		c, ok := calls[call]
		if !ok {
			t.Errorf("fixture lost module call %q", call)
			continue
		}
		if refs := fixtureCallRefs(c); !strings.Contains(strings.Join(refs, " "), ref) {
			t.Errorf("call %q: references %v, want %q", call, refs, ref)
		}
	}

	// Explicit ordering.
	if deps := calls["monitor"].DependsOn; len(deps) != 1 || deps[0] != "module.nsg" {
		t.Errorf("monitor depends_on = %v, want [module.nsg]", deps)
	}

	// Nested call whose references are scoped to the parent module
	// (terraform_data.vnet means module.vnet's resource) and to its inputs.
	sub, ok := calls["vnet"].Module.ModuleCalls["subnets"]
	if !ok {
		t.Fatal("fixture lost nested call vnet.subnets")
	}
	if refs := strings.Join(fixtureCallRefs(sub), " "); !strings.Contains(refs, "terraform_data.vnet.id") || !strings.Contains(refs, "var.cidrs") {
		t.Errorf("vnet.subnets references = %s", refs)
	}

	// Configured but empty: present in configuration, no resources in the plan.
	if len(calls["spare"].CountExpression) == 0 {
		t.Error("spare: count_expression missing")
	}

	// Forgotten module has no configuration.
	if _, ok := calls["legacy"]; ok {
		t.Error("legacy should be absent from configuration (removed {} block)")
	}
}

func TestDiagramFixture_TextPlanHeaders(t *testing.T) {
	data, err := os.ReadFile("../../testdata/diagram_plan.txt")
	if err != nil {
		t.Fatal(err)
	}
	blocks := ParseTextPlan(string(data))
	_, byAddr := loadDiagramFixture(t)
	for addr, rc := range byAddr {
		if rc.IsReportable() && rc.Action != ActionRead {
			if _, ok := blocks[addr]; !ok {
				t.Errorf("reportable %s has no text-plan block", addr)
			}
		}
	}
}

// The Azure variant is the same real plan with terraform_data relabelled to
// azurerm types: identical shape, no terraform_data left.
func TestDiagramAzureFixture_MirrorsRealPlan(t *testing.T) {
	_, real := loadDiagramFixture(t)
	data, err := os.ReadFile("../../testdata/diagram_azure_plan.json")
	if err != nil {
		t.Fatalf("%v (regenerate with scripts/gen-diagram-fixture.sh)", err)
	}
	if strings.Contains(string(data), "terraform_data") {
		t.Error("Azure variant still mentions terraform_data")
	}
	changes, err := ParsePlan(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != len(real) {
		t.Fatalf("Azure variant has %d resources, real plan %d", len(changes), len(real))
	}
	byAction := func(rcs []ResourceChange) map[Action]int {
		m := map[Action]int{}
		for _, rc := range rcs {
			m[rc.Action]++
		}
		return m
	}
	var realList []ResourceChange
	for _, rc := range real {
		realList = append(realList, rc)
	}
	a, b := byAction(changes), byAction(realList)
	for k, v := range b {
		if a[k] != v {
			t.Errorf("action %s: Azure %d, real %d", k, a[k], v)
		}
	}
	r, err := GenerateReport(data, ReportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Topology == nil || len(r.Topology.Links) != 5 {
		t.Errorf("Azure variant should keep the 5 module links")
	}
	for _, rc := range changes {
		if rc.Mode == "managed" && !strings.HasPrefix(rc.ResourceType, "azurerm_") {
			t.Errorf("%s: not relabelled", rc.Address)
		}
	}
}
