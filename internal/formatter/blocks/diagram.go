package blocks

import (
	"fmt"
	"strings"

	"github.com/BlackMesaLTD/tfreport/internal/core"
	"github.com/BlackMesaLTD/tfreport/internal/diagram"
)

// Diagram renders a plan diagram (Eraser or Mermaid) from the report's
// module topology. See internal/diagram for the model.
//
// Args (defaults come from output.diagram, then the documented defaults):
//
//	view                  overview | in_context | changes_only
//	format                mermaid | eraser
//	direction             LR | RL | TB | BT
//	group_same_type_above int — more same-type siblings than this become one node
//	neighbors             bool — changes_only: draw linked unchanged modules as stubs
//	imports               grouped | each | hidden
//	report                *core.Report — explicit report (inside range .Reports)
//	legend                bool (default true) — one-line legend under the diagram
//	fence                 bool (default true) — wrap in a markdown code fence
//	auto                  bool — render only when output.diagram.enabled (default templates)
//	max_chars             int (default 45000) — per-diagram size cap
//	max_edges             int (default 450) — per-diagram edge cap
//
// Size: a diagram over max_chars / max_edges — or over what is left of the
// document's shared diagram budget — steps down: same view with everything
// grouped and no neighbour stubs, then the overview, then a one-line note.
type Diagram struct{}

func (Diagram) Name() string { return "diagram" }

// Diagram size defaults. Mermaid's own limits are 50,000 characters and 500
// edges; the defaults leave headroom.
const (
	DiagramMaxChars = 45000
	DiagramMaxEdges = 450
)

// DiagramOptions is the resolved output.diagram config for a target.
type DiagramOptions struct {
	Enabled            bool
	View               string
	Format             string
	Direction          string
	GroupSameTypeAbove int
	Neighbors          bool
	Imports            string
}

// DefaultDiagramOptions are the documented defaults.
func DefaultDiagramOptions() DiagramOptions {
	d := diagram.Defaults()
	return DiagramOptions{
		View:               string(d.View),
		Format:             string(diagram.FormatMermaid),
		Direction:          "LR",
		GroupSameTypeAbove: d.GroupSameTypeAbove,
		Neighbors:          d.Neighbors,
		Imports:            d.Imports,
	}
}

// DiagramBudgetFor is the per-document diagram budget (characters) for a
// target: diagrams in one document draw from it. 0 = no shared budget
// (only the per-diagram cap applies).
func DiagramBudgetFor(target string) int {
	switch target {
	case "github-pr-body", "github-pr-comment":
		return 20000 // GitHub caps a body/comment near 65,536 chars, tables included
	case "github-step-summary":
		return 200000
	}
	return 0
}

func (Diagram) Render(ctx *BlockContext, args map[string]any) (string, error) {
	cfg := ctx.Output.Diagram
	if cfg.View == "" { // context built without output options (tests, library use)
		enabled := cfg.Enabled
		cfg = DefaultDiagramOptions()
		cfg.Enabled = enabled
	}
	if ArgBool(args, "auto", false) && !cfg.Enabled {
		return "", nil
	}

	r := currentReport(ctx)
	if v, ok := args["report"]; ok && v != nil {
		rr, ok := v.(*core.Report)
		if !ok {
			return "", fmt.Errorf("diagram: 'report' arg must be a *core.Report, got %T", v)
		}
		r = rr
	}
	if r == nil {
		return "", nil
	}

	view := ArgString(args, "view", cfg.View)
	format := ArgString(args, "format", cfg.Format)
	direction := ArgString(args, "direction", cfg.Direction)
	imports := ArgString(args, "imports", cfg.Imports)
	if err := oneOf("view", view, "overview", "in_context", "changes_only"); err != nil {
		return "", err
	}
	if err := oneOf("format", format, "mermaid", "eraser"); err != nil {
		return "", err
	}
	if err := oneOf("direction", direction, "LR", "RL", "TB", "BT"); err != nil {
		return "", err
	}
	if err := oneOf("imports", imports, "grouped", "each", "hidden"); err != nil {
		return "", err
	}

	opts := diagram.Options{
		View:               diagram.View(view),
		GroupSameTypeAbove: ArgInt(args, "group_same_type_above", cfg.GroupSameTypeAbove),
		Neighbors:          ArgBool(args, "neighbors", cfg.Neighbors),
		Imports:            imports,
		DisplayNames:       ctx.DisplayNames,
		ResourceIcons:      ctx.ResourceIcons,
		ModuleIcons:        ctx.ModuleTypeIcons,
	}
	if opts.GroupSameTypeAbove < 0 {
		return "", fmt.Errorf("diagram: group_same_type_above must be >= 0")
	}
	if r.DisplayNames != nil && opts.DisplayNames == nil {
		opts.DisplayNames = r.DisplayNames
	}

	if ctx.DiagramBudget != nil && ctx.DiagramBudget.Remaining < 0 {
		return "_Plan diagram omitted — this document's diagram budget is used up._", nil
	}
	maxChars := ArgInt(args, "max_chars", DiagramMaxChars)
	maxEdges := ArgInt(args, "max_edges", DiagramMaxEdges)
	if ctx.DiagramBudget != nil && ctx.DiagramBudget.Remaining > 0 && ctx.DiagramBudget.Remaining < maxChars {
		maxChars = ctx.DiagramBudget.Remaining
	}

	// Step-down chain.
	attempts := []diagram.Options{opts}
	squeezed := opts
	squeezed.GroupSameTypeAbove, squeezed.Neighbors = 0, false
	attempts = append(attempts, squeezed)
	if opts.View != diagram.ViewOverview {
		ov := squeezed
		ov.View = diagram.ViewOverview
		attempts = append(attempts, ov)
	}

	var g diagram.Graph
	var code string
	fitted := false
	for i, o := range attempts {
		g = diagram.Build(r, o)
		if g.Empty() {
			return "", nil
		}
		code = diagram.Render(g, diagram.Format(format), direction)
		if len(code) <= maxChars && g.EdgeCount() <= maxEdges {
			fitted = true
			if i > 0 {
				g.Notes = append(g.Notes, fmt.Sprintf("diagram reduced to fit (shown as %s)", o.View))
			}
			break
		}
	}
	if !fitted {
		return fmt.Sprintf("_Plan diagram too large to show (%d module groups) — see the tables below._", len(g.Groups)), nil
	}
	if ctx.DiagramBudget != nil && ctx.DiagramBudget.Remaining > 0 {
		ctx.DiagramBudget.Remaining -= len(code)
		if ctx.DiagramBudget.Remaining <= 0 {
			ctx.DiagramBudget.Remaining = -1 // exhausted: later diagrams get the note
		}
	}

	var b strings.Builder
	fence := ArgBool(args, "fence", true)
	if fence {
		for _, n := range g.Notes {
			fmt.Fprintf(&b, "> %s\n\n", n)
		}
	} else {
		// Raw output must stay valid diagram code: notes become trailing
		// comments in the diagram's own syntax.
		prefix := "%%"
		if format == "eraser" {
			prefix = "//"
		}
		var notes strings.Builder
		for _, n := range g.Notes {
			fmt.Fprintf(&notes, "\n%s %s", prefix, n)
		}
		code = strings.TrimRight(code, "\n") + notes.String() + "\n"
	}
	if fence {
		lang := "mermaid"
		if format == "eraser" {
			lang = "" // GitHub has no Eraser highlighter
		}
		fmt.Fprintf(&b, "```%s\n%s```", lang, code)
	} else {
		b.WriteString(strings.TrimRight(code, "\n"))
	}
	if ArgBool(args, "legend", true) {
		if l := diagram.Legend(g); l != "" {
			fmt.Fprintf(&b, "\n\n<sub>%s</sub>", l)
		}
	}
	return b.String(), nil
}

func oneOf(arg, val string, valid ...string) error {
	for _, v := range valid {
		if val == v {
			return nil
		}
	}
	return fmt.Errorf("diagram: unknown %s %q (valid: %s)", arg, val, strings.Join(valid, ", "))
}

// Doc describes diagram for cmd/docgen.
func (Diagram) Doc() BlockDoc {
	return BlockDoc{
		Name:    "diagram",
		Summary: "Plan diagram from the report's module topology: modules as containers, links between modules (labelled with the input name), resources coloured by change. Mermaid renders inline on GitHub; Eraser code is for eraser.io (cloud icons). Needs a report from tfreport ≥ v0.6 (schema 3) for links and unchanged modules.",
		Args: []ArgDoc{
			{Name: "view", Type: "string", Default: "(output.diagram.view or `changes_only`)", Description: "`overview` (one node per module), `in_context` (changed modules opened, unchanged resources as grey counts), `changes_only` (only modules with changes, plus linked unchanged modules as grey stubs)."},
			{Name: "format", Type: "string", Default: "(output.diagram.format or `mermaid`)", Description: "`mermaid` (renders inline on GitHub, no icons) or `eraser` (eraser.io diagram code, cloud icons)."},
			{Name: "direction", Type: "string", Default: "`LR`", Description: "`LR`, `RL`, `TB` or `BT`."},
			{Name: "group_same_type_above", Type: "int", Default: "3", Description: "More same-type, same-change resources in one module than this become one node (`352 security rules`). `0` groups everything."},
			{Name: "neighbors", Type: "bool", Default: "true", Description: "`changes_only`: draw unchanged modules linked to changed ones as grey stubs, so links keep their context."},
			{Name: "imports", Type: "string", Default: "`grouped`", Description: "`grouped` (one `N … imported` node per type), `each`, or `hidden` (counted on the module label)."},
			{Name: "report", Type: "*core.Report", Default: "(current report)", Description: "Explicit report — pass `$r` inside `range .Reports`."},
			{Name: "legend", Type: "bool", Default: "true", Description: "One-line legend under the diagram."},
			{Name: "fence", Type: "bool", Default: "true", Description: "Wrap in a markdown code fence (```` ```mermaid ````)."},
			{Name: "auto", Type: "bool", Default: "false", Description: "Render only when `output.diagram.enabled` is true — used by the default templates."},
			{Name: "max_chars", Type: "int", Default: "45000", Description: "Per-diagram size cap (Mermaid's limit is 50,000). Also capped by the document's shared diagram budget (PR body / comment: 20,000)."},
			{Name: "max_edges", Type: "int", Default: "450", Description: "Per-diagram edge cap (Mermaid's limit is 500)."},
		},
		Examples: []ExampleDoc{{
			Template: `{{ diagram "view" "overview" "legend" false }}`,
			Rendered: "```mermaid\nflowchart LR\n  m_module_bootstrap_e810f1[\"bootstrap\"]:::move\n  m_module_vnet_824ad2[\"vnet\"]:::replace\n  m_module_bootstrap_e810f1 -.->|rg_name| m_module_vnet_824ad2\n  …\n```",
		}},
	}
}

func init() { defaultRegistry.Register(Diagram{}) }
