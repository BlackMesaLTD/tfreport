package blocks

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/BlackMesaLTD/tfreport/internal/core"
)

// stateOpsReport loads the state-ops fixture WITHOUT the no-op filter, so
// tests can check that blocks drop the plain no-op themselves.
func stateOpsReport(t *testing.T) *core.Report {
	t.Helper()
	data, err := os.ReadFile("../../../testdata/state_ops_plan.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := core.GenerateReport(data, core.ReportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestChangedResourcesTable_AllIncludesStateOpsNotPlainNoOps(t *testing.T) {
	r := stateOpsReport(t)
	out, err := ChangedResourcesTable{}.Render(&BlockContext{Target: "markdown", Report: r}, map[string]any{"actions": "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"snet-legacy", "rt-handover", "snet-shared", "snet-spoke"} {
		if !strings.Contains(out, want) {
			t.Errorf("actions=all missing %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, "rg-net") {
		t.Errorf("actions=all leaked the plain no-op:\n%s", out)
	}

	def, err := ChangedResourcesTable{}.Render(&BlockContext{Target: "markdown", Report: r}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(def, "snet-legacy") {
		t.Errorf("default actions (update,delete,replace) should not list import-only rows:\n%s", def)
	}
}

func TestSummaryTableActionGroup_ForgetRowOnlyWhenPresent(t *testing.T) {
	r := stateOpsReport(t)
	out, err := SummaryTable{}.Render(&BlockContext{Target: "markdown", Report: r}, map[string]any{"group": "action"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "📤 forget") || !strings.Contains(out, "🟡 medium") {
		t.Errorf("forget row missing:\n%s", out)
	}
	small := loadReport(t, "../../../testdata/small_plan.json")
	out, err = SummaryTable{}.Render(&BlockContext{Target: "markdown", Report: small}, map[string]any{"group": "action"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "forget") {
		t.Errorf("forget row shown for a plan without forgets:\n%s", out)
	}
}

func TestHelpers_RegistryDriven(t *testing.T) {
	counts := map[core.Action]int{core.ActionForget: 1, core.ActionCreate: 2, core.ActionNoOp: 9, core.ActionRead: 1}
	if got := actionSummaryLine(counts); got != "2 create, 1 forget, 1 read" {
		t.Errorf("actionSummaryLine = %q", got)
	}
	want := []core.Action{core.ActionReplace, core.ActionDelete, core.ActionUpdate, core.ActionCreate, core.ActionForget}
	if got := actionsWorstFirst(); !reflect.DeepEqual(got, want) {
		t.Errorf("actionsWorstFirst = %v, want %v", got, want)
	}
	if got := actionBreakdownEmoji(counts); got != "✅ 2 create, 📤 1 forget" {
		t.Errorf("actionBreakdownEmoji = %q", got)
	}
	for a, sym := range map[core.Action]string{core.ActionCreate: "+", core.ActionDelete: "-", core.ActionUpdate: "!", core.ActionReplace: "!", core.ActionRead: "#", core.ActionForget: ".", core.ActionNoOp: " ", "bogus": " "} {
		if got := actionDiffSymbol(a); got != sym {
			t.Errorf("actionDiffSymbol(%s) = %q, want %q", a, got, sym)
		}
	}
	if got := defaultActionImpact(core.ActionForget); got != "🟡 medium" {
		t.Errorf("defaultActionImpact(forget) = %q", got)
	}
}

func TestDiffGroups_ActionOrderFromRegistry(t *testing.T) {
	order := []core.Action{core.ActionReplace, core.ActionDelete, core.ActionUpdate, core.ActionCreate, core.ActionForget, core.ActionRead, core.ActionNoOp}
	for i := 1; i < len(order); i++ {
		if actionOrder(order[i-1]) >= actionOrder(order[i]) {
			t.Errorf("actionOrder(%s) should sort before %s", order[i-1], order[i])
		}
	}
}

func stateOpsReportFiltered(t *testing.T) *core.Report {
	t.Helper()
	return loadReport(t, "../../../testdata/state_ops_plan.json")
}

func TestStateChanges_TableDefault(t *testing.T) {
	r := stateOpsReportFiltered(t)
	out, err := StateChanges{}.Render(&BlockContext{Target: "markdown", Report: r}, nil)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(out, "\n")
	if lines[0] != "| Change | Resource | Detail |" {
		t.Errorf("header = %q", lines[0])
	}
	// forget → move → import, module move rolled up.
	want := []string{
		"| 📤 no longer managed | `module.network.azurerm_public_ip.edge` | Terraform stops managing it; it stays in Azure |",
		"| 📤 no longer managed | `module.network.azurerm_route_table.handover` |",
		"| ↪️ moved | `module.spoke[\"app\"]` (2 resources) | whole module renamed from `module.spoke_old` |",
		"| ↪️ moved | `module.network.azurerm_network_security_group.app` | renamed from `module.network.azurerm_network_security_group.application` |",
		"| 📥 imported | `module.network.azurerm_subnet.identity` | imported by identity |",
		"| 📥 imported | `module.network.azurerm_subnet.legacy` | existing `/subscriptions/",
	}
	last := -1
	for _, w := range want {
		idx := strings.Index(out, w)
		if idx < 0 {
			t.Errorf("missing %q in:\n%s", w, out)
			continue
		}
		if idx < last {
			t.Errorf("row out of order: %q", w)
		}
		last = idx
	}
	if strings.Contains(out, "azurerm_resource_group.main") {
		t.Errorf("plain no-op listed:\n%s", out)
	}
	if strings.Contains(out, "client_config") {
		t.Errorf("data read listed:\n%s", out)
	}
}

func TestStateChanges_ArgsAndErrors(t *testing.T) {
	r := stateOpsReportFiltered(t)
	ctx := &BlockContext{Target: "markdown", Report: r}

	out, err := StateChanges{}.Render(ctx, map[string]any{"kinds": "move", "rollup": false, "format": "list"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out, "\n")+1 != 5 || !strings.Contains(out, "- ↪️ moved `module.spoke[\"app\"].azurerm_subnet.this` — renamed from `module.spoke_old.azurerm_subnet.this`") {
		t.Errorf("list/kinds/rollup=false:\n%s", out)
	}

	out, err = StateChanges{}.Render(ctx, map[string]any{"max": 2, "columns": "change,name,resource_type"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "| Change | Name | Type |") || !strings.Contains(out, "_… and 8 more_") {
		t.Errorf("max/columns:\n%s", out)
	}

	for _, args := range []map[string]any{{"kinds": "rename"}, {"format": "csv"}, {"columns": "bogus"}} {
		if _, err := (StateChanges{}).Render(ctx, args); err == nil {
			t.Errorf("args %v: expected error", args)
		}
	}

	small := loadReport(t, "../../../testdata/small_plan.json")
	if out, _ := (StateChanges{}).Render(&BlockContext{Target: "markdown", Report: small}, nil); out != "" {
		t.Errorf("plan without state ops should render nothing, got:\n%s", out)
	}
}

func TestStateChanges_MultiReportSubscriptionColumn(t *testing.T) {
	a := stateOpsReportFiltered(t)
	a.Label = "sub-a"
	small := loadReport(t, "../../../testdata/small_plan.json")
	small.Label = "sub-b"
	out, err := StateChanges{}.Render(&BlockContext{Target: "github-pr-body", Reports: []*core.Report{a, small}},
		map[string]any{"columns": "subscription,change,address", "kinds": "forget"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out, "| sub-a |") != 2 || strings.Contains(out, "sub-b") {
		t.Errorf("subscription column:\n%s", out)
	}
}

func TestChangedResourcesTable_StateOpColumnsAndFilter(t *testing.T) {
	r := stateOpsReportFiltered(t)
	ctx := &BlockContext{Target: "markdown", Report: r}
	out, err := ChangedResourcesTable{}.Render(ctx, map[string]any{
		"actions": "all", "state_op": "move", "columns": "name,action,state_op,previous_address,import_id,changed",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{
		"| Name | Action | Terraform-only | Moved from | Import ID | Changed |",
		"| snet-app | ↪️ moved | ↪️ moved | `module.network.azurerm_subnet.application` | — | moved |",
		"| nsg-app | ⚠️ update | ↪️ moved | `module.network.azurerm_network_security_group.application` | — | `tags` |",
		"| snet-shared | 📥 imported | 📥 imported, ↪️ moved | `module.network.azurerm_subnet.common` | `/subscriptions/",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\n%s", w, out)
		}
	}
	if strings.Contains(out, "snet-legacy") {
		t.Errorf("state_op=move should exclude import-only rows:\n%s", out)
	}
	if _, err := (ChangedResourcesTable{}).Render(ctx, map[string]any{"state_op": "rename"}); err == nil {
		t.Error("expected error for unknown state_op")
	}
}

func TestModulesTable_ChangedPlaceholderForStateOps(t *testing.T) {
	r := stateOpsReportFiltered(t)
	for _, mode := range []string{"dash", "wordy"} {
		out, err := ModulesTable{}.Render(&BlockContext{Target: "markdown", Report: r},
			map[string]any{"columns": "module,changed_attrs", "changed_attrs_display": mode})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "| `spoke[\"app\"]` | moved |") {
			t.Errorf("mode %s: spoke should read 'moved':\n%s", mode, out)
		}
	}
}

func TestDescribeActions_StateOps(t *testing.T) {
	cases := []struct {
		actions        map[core.Action]int
		imports, moves int
		want           string
	}{
		{map[core.Action]int{core.ActionNoOp: 2}, 2, 0, "📥 2 import-only"},
		{map[core.Action]int{core.ActionNoOp: 1}, 0, 1, "↪️ 1 moved"},
		{map[core.Action]int{core.ActionNoOp: 2}, 1, 1, "📥 1 import-only · ↪️ 1 moved"},
		{map[core.Action]int{core.ActionUpdate: 1}, 1, 1, "⚠️ 1 update · 📥 1 imported · ↪️ 1 moved"},
		{map[core.Action]int{core.ActionForget: 1}, 0, 0, "📤 1 forget"},
		{map[core.Action]int{core.ActionNoOp: 3}, 0, 0, "— 3 no-op"},
	}
	for _, c := range cases {
		if got := describeActions(c.actions, c.imports, c.moves); got != c.want {
			t.Errorf("describeActions(%v,%d,%d) = %q, want %q", c.actions, c.imports, c.moves, got, c.want)
		}
	}
}

func TestBanner_IfStateOp(t *testing.T) {
	r := stateOpsReportFiltered(t)
	small := loadReport(t, "../../../testdata/small_plan.json")
	args := map[string]any{"if_state_op": "forget", "text": "Handover"}
	if out, _ := (Banner{}).Render(&BlockContext{Target: "markdown", Report: r}, args); out != "⛔ **Handover**" {
		t.Errorf("should fire: %q", out)
	}
	if out, _ := (Banner{}).Render(&BlockContext{Target: "markdown", Report: small}, args); out != "" {
		t.Errorf("should not fire: %q", out)
	}
	if _, err := (Banner{}).Render(&BlockContext{Target: "markdown", Report: r}, map[string]any{"if_state_op": "x", "text": "t"}); err == nil {
		t.Error("expected error for unknown state op")
	}
}

func TestDeployChecklist_ActionsIncludeStateOps(t *testing.T) {
	r := stateOpsReportFiltered(t)
	r.Label = "sub-a"
	out, err := DeployChecklist{}.Render(&BlockContext{Target: "github-pr-body", Reports: []*core.Report{r}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "1 create, 2 update, 1 forget, 1 read; Terraform-only: 4 import, 5 move, 2 forget") {
		t.Errorf("got:\n%s", out)
	}
}

func TestGlossary_StateOps(t *testing.T) {
	out, err := Glossary{}.Render(&BlockContext{Target: "markdown"}, map[string]any{"include": "state_ops"})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"📥 **imported**", "↪️ **moved**", "📤 **no longer managed**", "stays in the cloud"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q:\n%s", w, out)
		}
	}
}

func TestChangeSummaryLine(t *testing.T) {
	cases := []struct {
		counts map[core.Action]int
		ops    map[core.StateOp]int
		line   string
		emoji  string
	}{
		{map[core.Action]int{core.ActionCreate: 1}, nil, "1 create", "✅ 1 create"},
		{map[core.Action]int{core.ActionNoOp: 2}, map[core.StateOp]int{core.StateOpMove: 2}, "2 moved", "↪️ 2 moved"},
		{map[core.Action]int{core.ActionUpdate: 1, core.ActionNoOp: 1}, map[core.StateOp]int{core.StateOpImport: 2}, "1 update · 2 imported", "⚠️ 1 update · 📥 2 imported"},
		{map[core.Action]int{core.ActionForget: 1}, map[core.StateOp]int{core.StateOpForget: 1}, "1 forget", "📤 1 forget"},
		{nil, nil, "", ""},
	}
	for _, c := range cases {
		if got := changeSummaryLine(c.counts, c.ops); got != c.line {
			t.Errorf("changeSummaryLine(%v,%v) = %q, want %q", c.counts, c.ops, got, c.line)
		}
		if got := changeBreakdownEmoji(c.counts, c.ops); got != c.emoji {
			t.Errorf("changeBreakdownEmoji(%v,%v) = %q, want %q", c.counts, c.ops, got, c.emoji)
		}
	}
}
