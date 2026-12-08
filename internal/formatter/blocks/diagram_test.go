package blocks

import (
	"os"
	"strings"
	"testing"

	"github.com/BlackMesaLTD/tfreport/internal/core"
)

func diagramReport(t *testing.T) *core.Report {
	t.Helper()
	data, err := os.ReadFile("../../../testdata/diagram_plan.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := core.GenerateReport(data, core.ReportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDiagramBlock_DefaultsAndFence(t *testing.T) {
	ctx := &BlockContext{Target: "markdown", Report: diagramReport(t)}
	out, err := Diagram{}.Render(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "```mermaid\nflowchart LR\n") || !strings.Contains(out, "<sub>") {
		t.Errorf("default render:\n%s", out)
	}
	out, _ = Diagram{}.Render(ctx, map[string]any{"format": "eraser", "fence": false, "legend": false})
	if !strings.HasPrefix(out, "// tfreport plan diagram (changes_only)\ndirection right") || strings.Contains(out, "```") {
		t.Errorf("raw eraser:\n%s", out)
	}
}

func TestDiagramBlock_AutoRespectsEnabled(t *testing.T) {
	ctx := &BlockContext{Target: "github-pr-body", Report: diagramReport(t)}
	if out, _ := (Diagram{}).Render(ctx, map[string]any{"auto": true}); out != "" {
		t.Errorf("auto with diagrams disabled should render nothing, got %q", out[:40])
	}
	ctx.Output.Diagram = DefaultDiagramOptions()
	ctx.Output.Diagram.Enabled = true
	if out, _ := (Diagram{}).Render(ctx, map[string]any{"auto": true}); out == "" {
		t.Error("auto with diagrams enabled should render")
	}
}

func TestDiagramBlock_ConfigDefaultsApply(t *testing.T) {
	ctx := &BlockContext{Target: "markdown", Report: diagramReport(t)}
	ctx.Output.Diagram = DefaultDiagramOptions()
	ctx.Output.Diagram.View = "overview"
	ctx.Output.Diagram.Format = "eraser"
	out, _ := Diagram{}.Render(ctx, map[string]any{"fence": false})
	if !strings.Contains(out, "(overview)") {
		t.Errorf("config view/format not applied:\n%s", out)
	}
}

func TestDiagramBlock_InvalidArgs(t *testing.T) {
	ctx := &BlockContext{Target: "markdown", Report: diagramReport(t)}
	for _, args := range []map[string]any{
		{"view": "detail"}, {"format": "d2"}, {"direction": "up"}, {"imports": "some"},
		{"group_same_type_above": -1}, {"report": "nope"},
	} {
		if _, err := (Diagram{}).Render(ctx, args); err == nil {
			t.Errorf("args %v: expected error", args)
		}
	}
}

func TestDiagramBlock_StepDownAndNote(t *testing.T) {
	ctx := &BlockContext{Target: "markdown", Report: diagramReport(t)}
	full, _ := Diagram{}.Render(ctx, map[string]any{"view": "in_context", "fence": false, "legend": false})
	out, _ := Diagram{}.Render(ctx, map[string]any{"view": "in_context", "max_chars": 1700})
	if !strings.Contains(out, "diagram reduced to fit") || len(out) >= len(full)+200 {
		t.Errorf("expected a reduced diagram:\n%s", out)
	}
	out, _ = Diagram{}.Render(ctx, map[string]any{"max_chars": 50})
	if !strings.Contains(out, "too large to show") {
		t.Errorf("expected the too-large note, got:\n%s", out)
	}
	out, _ = Diagram{}.Render(ctx, map[string]any{"max_edges": 0})
	if !strings.Contains(out, "too large to show") {
		t.Errorf("edge cap ignored:\n%s", out)
	}
}

func TestDiagramBlock_SharedBudget(t *testing.T) {
	r := diagramReport(t)
	ctx := &BlockContext{Target: "github-pr-body", Report: r, DiagramBudget: &TextPlanBudget{Remaining: 3000}}
	first, _ := Diagram{}.Render(ctx, map[string]any{"view": "overview"})
	if !strings.Contains(first, "flowchart") {
		t.Fatalf("first diagram should fit:\n%s", first)
	}
	second, _ := Diagram{}.Render(ctx, map[string]any{"view": "overview"})
	third, _ := Diagram{}.Render(ctx, map[string]any{"view": "overview"})
	if !strings.Contains(second+third, "budget is used up") && !strings.Contains(second+third, "too large") {
		t.Errorf("budget never ran out:\n%s\n%s", second, third)
	}
}

func TestDiagramBlock_ReportArgAndIcons(t *testing.T) {
	r := diagramReport(t)
	ctx := &BlockContext{Target: "markdown", ResourceIcons: map[string]string{"terraform_data": "azure-subnet"}}
	out, err := Diagram{}.Render(ctx, map[string]any{"report": r, "format": "eraser", "fence": false})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "icon: azure-subnet") {
		t.Errorf("icons not applied:\n%s", out)
	}
	if out, _ := (Diagram{}).Render(&BlockContext{Target: "markdown"}, nil); out != "" {
		t.Error("no report should render nothing")
	}
}

func TestDiagramBudgetFor(t *testing.T) {
	if DiagramBudgetFor("github-pr-body") != 20000 || DiagramBudgetFor("github-step-summary") != 200000 || DiagramBudgetFor("eraser") != 0 {
		t.Error("budgets")
	}
}

// Raw (unfenced) output must stay valid diagram code: notes become comments.
func TestDiagramBlock_RawNotesAreComments(t *testing.T) {
	r := diagramReport(t)
	r.Topology = nil // forces the "not available" note
	ctx := &BlockContext{Target: "mermaid", Report: r}
	mm, _ := Diagram{}.Render(ctx, map[string]any{"fence": false, "legend": false})
	if !strings.HasPrefix(mm, "flowchart LR") || !strings.Contains(mm, "\n%% module links") || strings.Contains(mm, "> ") {
		t.Errorf("raw mermaid note:\n%s", mm)
	}
	er, _ := Diagram{}.Render(ctx, map[string]any{"fence": false, "legend": false, "format": "eraser"})
	if !strings.HasPrefix(er, "// tfreport plan diagram") || !strings.Contains(er, "\n// module links") {
		t.Errorf("raw eraser note:\n%s", er)
	}
	fenced, _ := Diagram{}.Render(ctx, nil)
	if !strings.HasPrefix(fenced, "> module links") {
		t.Errorf("fenced note should be a markdown quote:\n%s", fenced)
	}
}
