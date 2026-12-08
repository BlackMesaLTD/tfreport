package core

import (
	"os"
	"reflect"
	"strings"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/zclconf/go-cty/cty"
)

const stateOpsFixture = "../../testdata/state_ops_plan.json"

func loadStateOpsChanges(t *testing.T) map[string]ResourceChange {
	t.Helper()
	data, err := os.ReadFile(stateOpsFixture)
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	changes, err := ParsePlan(data)
	if err != nil {
		t.Fatalf("ParsePlan: %v", err)
	}
	byAddr := make(map[string]ResourceChange, len(changes))
	for _, rc := range changes {
		byAddr[rc.Address] = rc
	}
	return byAddr
}

func generateStateOpsReport(t *testing.T, changedOnly bool) *Report { // changedOnly=false keeps plain no-ops
	t.Helper()
	data, err := os.ReadFile(stateOpsFixture)
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	r, err := GenerateReport(data, ReportOptions{IncludeNoOp: !changedOnly})
	if err != nil {
		t.Fatalf("GenerateReport: %v", err)
	}
	return r
}

func TestParsePlan_StateOps(t *testing.T) {
	byAddr := loadStateOpsChanges(t)

	tests := []struct {
		address      string
		action       Action
		rawActions   []string
		prevAddress  string
		isImport     bool
		importIDPart string
		stateOps     []StateOp
		reportable   bool
		change       bool
	}{
		{"module.network.azurerm_resource_group.main", ActionNoOp, []string{"no-op"}, "", false, "", nil, false, false},
		{"module.network.azurerm_subnet.app", ActionNoOp, []string{"no-op"}, "module.network.azurerm_subnet.application", false, "", []StateOp{StateOpMove}, true, true},
		{"module.network.azurerm_subnet.legacy", ActionNoOp, []string{"no-op"}, "", true, "/subnets/snet-legacy", []StateOp{StateOpImport}, true, true},
		{"module.network.azurerm_route_table.handover", ActionForget, []string{"forget"}, "", false, "", []StateOp{StateOpForget}, true, true},
		{"module.network.azurerm_network_security_group.app", ActionUpdate, []string{"update"}, "module.network.azurerm_network_security_group.application", false, "", []StateOp{StateOpMove}, true, true},
		{"module.network.azurerm_virtual_network.hub", ActionUpdate, []string{"update"}, "", true, "/virtualNetworks/vnet-hub", []StateOp{StateOpImport}, true, true},
		{"module.network.azurerm_subnet.shared", ActionNoOp, []string{"no-op"}, "module.network.azurerm_subnet.common", true, "/subnets/snet-shared", []StateOp{StateOpImport, StateOpMove}, true, true},
		{`module.spoke["app"].azurerm_virtual_network.this`, ActionNoOp, []string{"no-op"}, "module.spoke_old.azurerm_virtual_network.this", false, "", []StateOp{StateOpMove}, true, true},
		{"data.azurerm_client_config.current", ActionRead, []string{"read"}, "", false, "", nil, true, false},
		{"module.network.azurerm_public_ip.edge", ActionCreate, []string{"create", "forget"}, "", false, "", []StateOp{StateOpForget}, true, true},
		{"module.network.azurerm_subnet.identity", ActionNoOp, []string{"no-op"}, "", true, "", []StateOp{StateOpImport}, true, true},
	}

	for _, tt := range tests {
		t.Run(tt.address, func(t *testing.T) {
			rc, ok := byAddr[tt.address]
			if !ok {
				t.Fatalf("address %q not in fixture", tt.address)
			}
			if rc.Action != tt.action {
				t.Errorf("Action = %q, want %q", rc.Action, tt.action)
			}
			if !reflect.DeepEqual(rc.RawActions, tt.rawActions) {
				t.Errorf("RawActions = %v, want %v", rc.RawActions, tt.rawActions)
			}
			if rc.PreviousAddress != tt.prevAddress {
				t.Errorf("PreviousAddress = %q, want %q", rc.PreviousAddress, tt.prevAddress)
			}
			if rc.IsImport != tt.isImport {
				t.Errorf("IsImport = %v, want %v", rc.IsImport, tt.isImport)
			}
			if tt.importIDPart == "" && rc.ImportID != "" {
				t.Errorf("ImportID = %q, want empty", rc.ImportID)
			}
			if tt.importIDPart != "" && !strings.HasSuffix(rc.ImportID, tt.importIDPart) {
				t.Errorf("ImportID = %q, want suffix %q", rc.ImportID, tt.importIDPart)
			}
			if got := rc.StateOps(); !reflect.DeepEqual(got, tt.stateOps) {
				t.Errorf("StateOps() = %v, want %v", got, tt.stateOps)
			}
			for _, op := range StateOpOrder {
				want := false
				for _, o := range tt.stateOps {
					want = want || o == op
				}
				if rc.HasStateOp(op) != want {
					t.Errorf("HasStateOp(%q) = %v, want %v", op, !want, want)
				}
			}
			if rc.IsReportable() != tt.reportable {
				t.Errorf("IsReportable() = %v, want %v", rc.IsReportable(), tt.reportable)
			}
			if rc.IsChange() != tt.change {
				t.Errorf("IsChange() = %v, want %v", rc.IsChange(), tt.change)
			}
		})
	}
}

func TestMapTfAction_Forget(t *testing.T) {
	tests := []struct {
		in   tfjson.Actions
		want Action
	}{
		{tfjson.Actions{tfjson.ActionForget}, ActionForget},
		{tfjson.Actions{tfjson.ActionCreate, tfjson.ActionForget}, ActionCreate},
		{tfjson.Actions{tfjson.ActionForget, tfjson.ActionCreate}, ActionCreate},
		{tfjson.Actions{tfjson.ActionDelete, tfjson.ActionCreate}, ActionReplace},
		{tfjson.Actions{tfjson.ActionNoop}, ActionNoOp},
		{tfjson.Actions{}, ActionNoOp},
	}
	for _, tt := range tests {
		if got := mapTfAction(tt.in); got != tt.want {
			t.Errorf("mapTfAction(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestIsMove_SameAddressIsNotAMove(t *testing.T) {
	rc := ResourceChange{Address: "a.b", PreviousAddress: "a.b"}
	if rc.IsMove() {
		t.Error("IsMove() = true for identical previous address")
	}
}

func TestGenerateReport_ForgetHasNoDiff(t *testing.T) {
	r := generateStateOpsReport(t, false)
	for _, g := range r.ModuleGroups {
		for _, rc := range g.Changes {
			if rc.Action == ActionForget && len(rc.ChangedAttributes) > 0 {
				t.Errorf("%s: forget carries changed attrs %v", rc.Address, ChangedAttributeKeys(rc.ChangedAttributes))
			}
		}
	}
}

func TestGenerateReport_ForgetDefaultImpact(t *testing.T) {
	r := generateStateOpsReport(t, false)
	for _, g := range r.ModuleGroups {
		for _, rc := range g.Changes {
			if rc.Action == ActionForget && rc.Impact != ImpactMedium {
				t.Errorf("%s: impact = %q, want medium", rc.Address, rc.Impact)
			}
		}
	}
}

func TestClassifyImpact_ForgetOverride(t *testing.T) {
	changes := []ResourceChange{{Action: ActionForget}}
	ClassifyImpact(changes, map[Action]Impact{ActionForget: ImpactHigh}, nil)
	if changes[0].Impact != ImpactHigh {
		t.Errorf("impact = %q, want high", changes[0].Impact)
	}
}

func TestGenerateReport_StateOpCounts(t *testing.T) {
	r := generateStateOpsReport(t, false)
	want := map[StateOp]int{StateOpImport: 4, StateOpMove: 5, StateOpForget: 2}
	if !reflect.DeepEqual(r.StateOpCounts, want) {
		t.Errorf("Report.StateOpCounts = %v, want %v", r.StateOpCounts, want)
	}
	groupSum := TotalStateOpCounts(r.ModuleGroups)
	if !reflect.DeepEqual(groupSum, want) {
		t.Errorf("sum of group StateOpCounts = %v, want %v", groupSum, want)
	}
	for _, g := range r.ModuleGroups {
		if g.Path == `module.spoke["app"]` && g.StateOpCounts[StateOpMove] != 2 {
			t.Errorf("spoke group moves = %d, want 2", g.StateOpCounts[StateOpMove])
		}
	}
	if r.ActionCounts[ActionForget] != 1 {
		t.Errorf("ActionCounts[forget] = %d, want 1", r.ActionCounts[ActionForget])
	}
}

func TestCountStateOps_NilWhenNone(t *testing.T) {
	if got := CountStateOps([]ResourceChange{{Action: ActionUpdate}}); got != nil {
		t.Errorf("CountStateOps = %v, want nil", got)
	}
}

func TestStateOpsRoundTrip(t *testing.T) {
	r := generateStateOpsReport(t, false)
	data, err := MarshalReport(r)
	if err != nil {
		t.Fatalf("MarshalReport: %v", err)
	}
	if !strings.Contains(string(data), `"schema_version": 3`) {
		t.Error("report with a topology should be written as schema_version 3")
	}
	got, err := UnmarshalReport(data)
	if err != nil {
		t.Fatalf("UnmarshalReport: %v", err)
	}
	if got.SchemaVersion != ReportSchemaVersion {
		t.Errorf("SchemaVersion = %d, want %d", got.SchemaVersion, ReportSchemaVersion)
	}
	if !reflect.DeepEqual(got.StateOpCounts, r.StateOpCounts) {
		t.Errorf("StateOpCounts after round-trip = %v, want %v", got.StateOpCounts, r.StateOpCounts)
	}
	want := map[string]ResourceChange{}
	for _, g := range r.ModuleGroups {
		for _, rc := range g.Changes {
			want[rc.Address] = rc
		}
	}
	for _, g := range got.ModuleGroups {
		if !reflect.DeepEqual(g.StateOpCounts, CountStateOps(g.Changes)) {
			t.Errorf("group %s StateOpCounts not derived", g.Path)
		}
		for _, rc := range g.Changes {
			w := want[rc.Address]
			if rc.PreviousAddress != w.PreviousAddress || rc.ImportID != w.ImportID ||
				!reflect.DeepEqual(rc.RawActions, w.RawActions) || rc.Action != w.Action {
				t.Errorf("%s: round-trip mismatch: got (%q,%q,%v,%q) want (%q,%q,%v,%q)", rc.Address,
					rc.PreviousAddress, rc.ImportID, rc.RawActions, rc.Action,
					w.PreviousAddress, w.ImportID, w.RawActions, w.Action)
			}
		}
	}
}

// A pre-versioning export (tfreport ≤ v0.4.x) has no schema_version and no
// per-resource actions; imports must still be counted from is_import.
func TestUnmarshalReport_LegacyDerivesStateOpCounts(t *testing.T) {
	legacy := `{
  "module_groups": [{
    "name": "net", "path": "module.net",
    "action_counts": {"no-op": 2},
    "changes": [
      {"address": "module.net.azurerm_subnet.a", "module_path": "module.net", "resource_type": "azurerm_subnet", "resource_name": "a", "action": "no-op", "impact": "none", "is_import": true},
      {"address": "module.net.azurerm_subnet.b", "module_path": "module.net", "resource_type": "azurerm_subnet", "resource_name": "b", "action": "no-op", "impact": "none"}
    ]
  }],
  "total_resources": 2,
  "action_counts": {"no-op": 2},
  "max_impact": "none"
}`
	r, err := UnmarshalReport([]byte(legacy))
	if err != nil {
		t.Fatalf("UnmarshalReport: %v", err)
	}
	if r.SchemaVersion != 1 {
		t.Errorf("SchemaVersion = %d, want 1", r.SchemaVersion)
	}
	if r.StateOpCounts[StateOpImport] != 1 || len(r.StateOpCounts) != 1 {
		t.Errorf("StateOpCounts = %v, want map[import:1]", r.StateOpCounts)
	}
	if r.ModuleGroups[0].StateOpCounts[StateOpImport] != 1 {
		t.Errorf("group StateOpCounts = %v", r.ModuleGroups[0].StateOpCounts)
	}
}

func TestUnmarshalReport_NewerSchemaLoads(t *testing.T) {
	r, err := UnmarshalReport([]byte(`{"schema_version": 99, "module_groups": [], "total_resources": 0, "action_counts": {}, "max_impact": "none"}`))
	if err != nil {
		t.Fatalf("UnmarshalReport: %v", err)
	}
	if r.SchemaVersion != 99 {
		t.Errorf("SchemaVersion = %d, want 99", r.SchemaVersion)
	}
}

func TestBuildTree_StateOpAggregates(t *testing.T) {
	r := generateStateOpsReport(t, false)
	tree := BuildTree(r)
	if !reflect.DeepEqual(tree.Root.Agg.StateOpCounts, r.StateOpCounts) {
		t.Errorf("root StateOpCounts = %v, want %v", tree.Root.Agg.StateOpCounts, r.StateOpCounts)
	}
	spoke := findChild(tree.Root, KindModuleCall, "spoke")
	if spoke == nil {
		t.Fatal("spoke module_call not found")
	}
	if spoke.Agg.StateOpCounts[StateOpMove] != 2 {
		t.Errorf("spoke moves = %d, want 2", spoke.Agg.StateOpCounts[StateOpMove])
	}
}

func TestNodeValue_StateOpFields(t *testing.T) {
	r := generateStateOpsReport(t, false)
	tree := BuildTree(r)

	var shared *Node
	tree.Walk(func(n *Node) bool {
		if n.Kind == KindResource && n.Name == "module.network.azurerm_subnet.shared" {
			shared = n
			return false
		}
		return true
	})
	if shared == nil {
		t.Fatal("shared subnet node not found")
	}

	eval := func(src string) cty.Value {
		t.Helper()
		e, err := ParseExpr(src, "test")
		if err != nil {
			t.Fatalf("ParseExpr(%q): %v", src, err)
		}
		v, err := Eval(e, shared, nil)
		if err != nil {
			t.Fatalf("Eval(%q): %v", src, err)
		}
		return v
	}

	if !eval(`self.is_move && self.is_import && !self.is_forget`).True() {
		t.Error("expected is_move && is_import && !is_forget")
	}
	if !eval(`contains(self.state_ops, "move")`).True() {
		t.Error("state_ops should contain move")
	}
	if got := eval(`self.previous_address`).AsString(); got != "module.network.azurerm_subnet.common" {
		t.Errorf("previous_address = %q", got)
	}
	if got := eval(`self.import_id`).AsString(); !strings.HasSuffix(got, "/subnets/snet-shared") {
		t.Errorf("import_id = %q", got)
	}
	if !eval(`self.state_op_counts.move == 1 && self.state_op_counts.forget == 0`).True() {
		t.Error("state_op_counts should carry every key, zero when absent")
	}

	rootVal := NodeValue(tree.Root).GetAttr("state_op_counts").Index(cty.StringVal("forget"))
	if !rootVal.Equals(cty.NumberIntVal(2)).True() {
		t.Errorf("root state_op_counts.forget = %v, want 2", rootVal.GoString())
	}
}
