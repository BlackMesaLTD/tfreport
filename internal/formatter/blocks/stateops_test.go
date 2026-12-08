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
