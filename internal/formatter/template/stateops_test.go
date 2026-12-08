package template

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/BlackMesaLTD/tfreport/internal/core"
	"github.com/BlackMesaLTD/tfreport/internal/formatter/blocks"
)

func loadStateOpsReport(t *testing.T) *core.Report {
	t.Helper()
	data, err := os.ReadFile("../../../testdata/state_ops_plan.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := core.GenerateReport(data, core.ReportOptions{ChangedOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func renderStateOps(t *testing.T, r *core.Report, tmpl string) (string, error) {
	t.Helper()
	return New(blocks.Default()).Render(tmpl, &blocks.BlockContext{Target: "markdown", Report: r})
}

func TestWorstAction_ReportScopeSeesStateOps(t *testing.T) {
	cases := []struct {
		name string
		r    *core.Report
		want string
	}{
		{"import only", &core.Report{StateOpCounts: map[core.StateOp]int{core.StateOpImport: 2, core.StateOpMove: 1}}, "import"},
		{"move only", &core.Report{StateOpCounts: map[core.StateOp]int{core.StateOpMove: 1}}, "move"},
		{"forget beats import", &core.Report{ActionCounts: map[core.Action]int{core.ActionForget: 1}, StateOpCounts: map[core.StateOp]int{core.StateOpImport: 1, core.StateOpForget: 1}}, "forget"},
		{"move beats read", &core.Report{ActionCounts: map[core.Action]int{core.ActionRead: 3}, StateOpCounts: map[core.StateOp]int{core.StateOpMove: 1}}, "move"},
		{"nothing", &core.Report{ActionCounts: map[core.Action]int{core.ActionNoOp: 4}}, "no change"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := renderStateOps(t, c.r, `{{ worst_action .Report }}`)
			if err != nil {
				t.Fatal(err)
			}
			if strings.TrimSpace(out) != c.want {
				t.Errorf("want %q, got %q", c.want, out)
			}
		})
	}
}

func TestWorstAction_ModuleGroupScope(t *testing.T) {
	r := loadStateOpsReport(t)
	out, err := renderStateOps(t, r, `{{ range $mg := .Report.ModuleGroups }}{{ $mg.Path }}={{ worst_action $mg }};{{ end }}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `module.spoke["app"]=move;`) {
		t.Errorf("spoke module should report move, got %q", out)
	}
	if !strings.Contains(out, `module.network=update;`) {
		t.Errorf("network module should report update, got %q", out)
	}
}

func TestWorstAction_RejectsOtherTypes(t *testing.T) {
	if _, err := renderStateOps(t, &core.Report{}, `{{ worst_action "update" }}`); err == nil {
		t.Error("expected error for string scope")
	}
}

func TestActionEmoji_ResourceStateOps(t *testing.T) {
	r := loadStateOpsReport(t)
	out, err := renderStateOps(t, r, `{{ range resources "module" "network" }}{{ .ResourceName }}={{ action_emoji . }};{{ end }}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"app=⚠️;",     // move + update → update wins
		"legacy=📥;",   // import only
		"handover=📤;", // forget
		"shared=📥;",   // move + import → first op (import)
		"edge=✅;",     // create + forget → create
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
	if got, _ := renderStateOps(t, r, `{{ action_emoji "forget" }}|{{ action_emoji "no-op" }}`); got != "📤|" {
		t.Errorf("string form = %q", got)
	}
}

func TestStateOpCount(t *testing.T) {
	r := loadStateOpsReport(t)
	out, err := renderStateOps(t, r, `{{ state_op_count "import" }}/{{ state_op_count "move" }}/{{ state_op_count "forget" }}/{{ state_op_count "bogus" }}`)
	if err != nil {
		t.Fatal(err)
	}
	if out != "4/5/2/0" {
		t.Errorf("got %q, want 4/5/2/0", out)
	}
}

func TestResourcesPredicates_StateOpAndChanged(t *testing.T) {
	r := loadStateOpsReport(t)
	cases := []struct {
		tmpl string
		want int
	}{
		{`{{ count_where "state_op" "move" }}`, 5},
		{`{{ count_where "state_op" "move,forget" }}`, 7},
		{`{{ count_where "state_op" "import" "action" "no-op" }}`, 3},
		{`{{ count_where "changed" "true" }}`, 10},
		{`{{ count_where "changed" "false" }}`, 1}, // the data-source read
		{`{{ count_where "action" "create,update,delete,replace,forget" "changed" "true" }}`, 4},
	}
	for _, c := range cases {
		out, err := renderStateOps(t, r, c.tmpl)
		if err != nil {
			t.Fatalf("%s: %v", c.tmpl, err)
		}
		if strings.TrimSpace(out) != strconv.Itoa(c.want) {
			t.Errorf("%s = %s, want %d", c.tmpl, out, c.want)
		}
	}
}

func TestResourcesPredicates_InvalidValues(t *testing.T) {
	r := loadStateOpsReport(t)
	for _, tmpl := range []string{
		`{{ count_where "state_op" "rename" }}`,
		`{{ count_where "changed" "yes" }}`,
		`{{ count_where "reportable" "true" }}`,
	} {
		if _, err := renderStateOps(t, r, tmpl); err == nil {
			t.Errorf("%s: expected error", tmpl)
		}
	}
}

func TestStateChangesBlockRegistered(t *testing.T) {
	out, err := renderStateOps(t, loadStateOpsReport(t), `{{ state_changes "kinds" "forget" "format" "list" }}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "📤 no longer managed `module.network.azurerm_route_table.handover`") {
		t.Errorf("got %q", out)
	}
}

// Every block in the registry must be callable from templates.
func TestEveryBlockHasTemplateFunc(t *testing.T) {
	funcs := New(blocks.Default()).buildFuncMap(&blocks.BlockContext{Target: "markdown"})
	for _, name := range blocks.Default().Names() {
		if _, ok := funcs[name]; !ok {
			t.Errorf("block %q is registered but has no template function", name)
		}
	}
}
