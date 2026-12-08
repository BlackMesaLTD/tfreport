package blocks

import (
	"fmt"
	"strings"

	"github.com/BlackMesaLTD/tfreport/internal/core"
)

// PlanCounts renders the "Plan: N to add, N to change, ..." line.
// Target-agnostic — same output across all targets.
//
// Args:
//
//	report (*core.Report, optional)
//	    Explicit report to count. Required when rendering per-report
//	    inside `{{ range .Reports }}` — pass `$r` so the block knows
//	    which subscription's counts to render. Absent → uses the
//	    context's current report (single-report case or first of many).
//
//	include_state_ops (bool, default true)
//	    Append a "Terraform-only: N to import, N to rename/move, N to stop
//	    managing" sentence when the report has any. Terraform's own plan
//	    line leaves moves out, so this is the only place they are counted.
//
//	include_imports (bool) — deprecated, ignored. Imports are counted by
//	    include_state_ops.
type PlanCounts struct{}

func (PlanCounts) Name() string { return "plan_counts" }

func (PlanCounts) Render(ctx *BlockContext, args map[string]any) (string, error) {
	var r *core.Report
	if v, ok := args["report"]; ok && v != nil {
		rr, ok := v.(*core.Report)
		if !ok {
			return "", fmt.Errorf("plan_counts: 'report' arg must be a *core.Report, got %T", v)
		}
		r = rr
	}
	if r == nil {
		r = currentReport(ctx)
	}
	if r == nil {
		return "No changes detected.", nil
	}

	var sentences []string
	if line := planCountsLine(r.ActionCounts); line != "" {
		sentences = append(sentences, fmt.Sprintf("Plan: %s.", line))
	}
	if ArgBool(args, "include_state_ops", true) {
		if line := stateOpCountsLine(r.StateOpCounts); line != "" {
			sentences = append(sentences, fmt.Sprintf("Terraform-only: %s.", line))
		}
	}
	if len(sentences) == 0 {
		return "No changes detected.", nil
	}
	return strings.Join(sentences, " "), nil
}

// Doc describes plan_counts for cmd/docgen.
func (PlanCounts) Doc() BlockDoc {
	return BlockDoc{
		Name:    "plan_counts",
		Summary: "Terraform-style verb summary (`Plan: 1 to add, 2 to change, 1 to destroy.`), followed by `Terraform-only: 2 to import, 3 to rename/move, 1 to stop managing.` when the plan has any imports, moves or forgets. Target-agnostic. A plan with neither renders `No changes detected.`",
		Args: []ArgDoc{
			{Name: "report", Type: "*core.Report", Default: "(current report)", Description: "Explicit report to count. Required when iterating `range .Reports` in multi-report mode; pass `$r`."},
			{Name: "include_state_ops", Type: "bool", Default: "true", Description: "Append the `Terraform-only: …` sentence (imports, moves, forgets). Set `false` for terraform's own line only."},
			{Name: "include_imports", Type: "bool", Default: "—", Description: "Deprecated, ignored: imports are counted by `include_state_ops`."},
		},
	}
}

func init() { defaultRegistry.Register(PlanCounts{}) }
