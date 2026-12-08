package core

import (
	"reflect"
	"strings"
	"testing"
)

func TestCharsForChange_StateOps(t *testing.T) {
	cases := []struct {
		name string
		rc   ResourceChange
		want []string
	}{
		{"plain no-op", ResourceChange{Action: ActionNoOp}, nil},
		{"move only", ResourceChange{Action: ActionNoOp, Address: "a.new", PreviousAddress: "a.old"}, []string{"~"}},
		{"import only", ResourceChange{Action: ActionNoOp, IsImport: true}, []string{"~"}},
		{"forget", ResourceChange{Action: ActionForget}, []string{"~"}},
		{"create+import", ResourceChange{Action: ActionCreate, IsImport: true}, []string{"+"}},
		{"update+move", ResourceChange{Action: ActionUpdate, Address: "a.new", PreviousAddress: "a.old"}, []string{"~"}},
		{"create+forget", ResourceChange{Action: ActionCreate, RawActions: []string{"create", "forget"}}, []string{"+", "~"}},
		{"read", ResourceChange{Action: ActionRead}, nil},
		{"replace", ResourceChange{Action: ActionReplace}, []string{"+", "-"}},
	}
	for _, c := range cases {
		if got := charsForChange(c.rc); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: chars = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDeriveLabel_StateOpOnlyReport(t *testing.T) {
	r := generateStateOpsReport(t, true)
	r.Label = "sub-a"
	spec, ok := DeriveLabel(r)
	if !ok {
		t.Fatal("expected a label")
	}
	if spec.Name != "[ + ~ ] sub-a" {
		t.Errorf("name = %q", spec.Name)
	}

	moveOnly := &Report{Label: "sub-b", ModuleGroups: []ModuleGroup{{Changes: []ResourceChange{
		{Action: ActionNoOp, Address: "x.new", PreviousAddress: "x.old"},
	}}}}
	spec, ok = DeriveLabel(moveOnly)
	if !ok || spec.Name != "[ ~ ] sub-b" || spec.Color != LabelColorAmber {
		t.Errorf("move-only label = %+v, %v", spec, ok)
	}
}

func TestFilterChanged_KeepsStateOpsAndReads(t *testing.T) {
	r := generateStateOpsReport(t, true)
	if r.PlainNoOpsDropped != 1 {
		t.Errorf("PlainNoOpsDropped = %d, want 1", r.PlainNoOpsDropped)
	}
	if r.TotalResources != 11 {
		t.Errorf("TotalResources = %d, want 11", r.TotalResources)
	}
	for _, g := range r.ModuleGroups {
		for _, rc := range g.Changes {
			if !rc.IsReportable() {
				t.Errorf("plain no-op %s survived the filter", rc.Address)
			}
		}
	}
	if r.ActionCounts[ActionRead] != 1 {
		t.Errorf("data-source read dropped: ActionCounts = %v", r.ActionCounts)
	}
}

func TestSummarize_StateOpSentences(t *testing.T) {
	r := generateStateOpsReport(t, true)
	var texts []string
	for _, kc := range r.KeyChanges {
		texts = append(texts, kc.Text)
	}
	all := strings.Join(texts, "\n")
	for _, want := range []string{
		"📥 Bring 3 subnets under Terraform management (no change in Azure)",
		"📥 Bring virtual network vnet-hub under Terraform management",
		"↪️ Rename 2 subnets in Terraform code only (no change in Azure)",
		"↪️ Rename network security group nsg-app in Terraform code",
		"↪️ Rename module `spoke_old` → `spoke[\"app\"]` in Terraform code only (2 resources, no change in Azure)",
		"📤 Stop managing 2 route table and public ip with Terraform (they stay in Azure; future changes won't be tracked by this pipeline)",
		"✅ New public ip: pip-edge",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing sentence %q in:\n%s", want, all)
		}
	}
	if strings.Contains(all, "address") {
		t.Errorf("sentences must not say 'address' (reads as an IP range):\n%s", all)
	}
	for _, kc := range r.KeyChanges {
		if strings.HasPrefix(kc.Text, "📤") && kc.Impact != ImpactMedium {
			t.Errorf("forget sentence impact = %q, want medium", kc.Impact)
		}
	}
}

func TestSummarize_SingleForgetWording(t *testing.T) {
	got := Summarize([]ResourceChange{{Action: ActionForget, ResourceType: "azurerm_route_table", DisplayLabel: "rt-a", Impact: ImpactMedium}}, nil)
	want := "📤 Stop managing route table rt-a with Terraform (it stays in Azure; future changes won't be tracked by this pipeline)"
	if len(got) != 1 || got[0].Text != want {
		t.Errorf("got %+v, want %q", got, want)
	}
}

func TestModuleOfAddress(t *testing.T) {
	cases := map[string]string{
		"azurerm_subnet.a":                         "",
		"module.net.azurerm_subnet.a":              "module.net",
		`module.spoke["a.b"].azurerm_subnet.a`:     `module.spoke["a.b"]`,
		`module.a[0].module.b["x"].aws_vpc.this`:   `module.a[0].module.b["x"]`,
		"data.azurerm_client_config.current":       "",
		"module.net.data.azurerm_client_config.cc": "module.net",
	}
	for in, want := range cases {
		if got := ModuleOfAddress(in); got != want {
			t.Errorf("ModuleOfAddress(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCloudName(t *testing.T) {
	cases := []struct {
		types []string
		want  string
	}{
		{[]string{"azurerm_subnet", "azapi_resource"}, "Azure"},
		{[]string{"aws_vpc"}, "AWS"},
		{[]string{"google_compute_network"}, "Google Cloud"},
		{[]string{"aws_vpc", "azurerm_subnet"}, "the cloud"},
		{[]string{"random_id"}, "the cloud"},
	}
	for _, c := range cases {
		if got := CloudName(c.types); got != c.want {
			t.Errorf("CloudName(%v) = %q, want %q", c.types, got, c.want)
		}
	}
}

func TestGenerateReport_DefaultExcludesPlainNoOps(t *testing.T) {
	def := generateStateOpsReport(t, true)
	keep := generateStateOpsReport(t, false)
	if def.TotalResources != 11 || keep.TotalResources != 12 {
		t.Errorf("TotalResources default=%d include-noop=%d, want 11/12", def.TotalResources, keep.TotalResources)
	}
	if keep.ActionCounts[ActionNoOp] != 7 || def.ActionCounts[ActionNoOp] != 6 {
		t.Errorf("no-op counts default=%d include-noop=%d (state-only no-ops stay)", def.ActionCounts[ActionNoOp], keep.ActionCounts[ActionNoOp])
	}
}

func TestFilterReportable(t *testing.T) {
	r := generateStateOpsReport(t, false) // with the plain no-op
	data, err := MarshalReport(r)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := UnmarshalReport(data)
	if err != nil {
		t.Fatal(err)
	}
	if n := FilterReportable(loaded); n != 1 {
		t.Fatalf("dropped %d, want 1", n)
	}
	want := generateStateOpsReport(t, true)
	if loaded.TotalResources != want.TotalResources || !reflect.DeepEqual(loaded.ActionCounts, want.ActionCounts) {
		t.Errorf("after filter: total=%d counts=%v, want total=%d counts=%v",
			loaded.TotalResources, loaded.ActionCounts, want.TotalResources, want.ActionCounts)
	}
	if !reflect.DeepEqual(loaded.StateOpCounts, want.StateOpCounts) || loaded.PlainNoOpsDropped != 1 {
		t.Errorf("state ops %v dropped %d", loaded.StateOpCounts, loaded.PlainNoOpsDropped)
	}
	if n := FilterReportable(loaded); n != 0 {
		t.Errorf("second pass dropped %d, want 0", n)
	}
}

func TestFilterReportable_RemovesEmptyGroups(t *testing.T) {
	r := &Report{ModuleGroups: []ModuleGroup{
		{Path: "module.a", Changes: []ResourceChange{{Address: "module.a.x.y", Action: ActionNoOp}}},
		{Path: "module.b", Changes: []ResourceChange{{Address: "module.b.x.y", Action: ActionUpdate, Impact: ImpactMedium}}},
	}, TotalResources: 2, ActionCounts: map[Action]int{ActionNoOp: 1, ActionUpdate: 1}}
	FilterReportable(r)
	if len(r.ModuleGroups) != 1 || r.ModuleGroups[0].Path != "module.b" || r.TotalResources != 1 || r.MaxImpact != ImpactMedium {
		t.Errorf("got groups=%d total=%d max=%q", len(r.ModuleGroups), r.TotalResources, r.MaxImpact)
	}
	if FilterReportable(nil) != 0 {
		t.Error("nil report")
	}
}
