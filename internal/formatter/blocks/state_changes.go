package blocks

import (
	"fmt"
	"sort"
	"strings"

	"github.com/BlackMesaLTD/tfreport/internal/core"
)

// StateChanges lists Terraform-only changes — imports (import {}), moves
// (moved {}) and forgets (removed {} with destroy = false). These change what
// Terraform tracks, not the infrastructure, so terraform's own plan line
// under-reports them (moves are not counted at all).
//
// Args:
//
//	kinds csv (default "forget,move,import")
//	    Which operations to list. Rows always appear forget → move → import.
//
//	format (table|list; default "table")
//
//	columns csv (default "change,address,detail"; table only)
//	    change, address, detail, resource_type, name, module, subscription.
//
//	rollup bool (default true)
//	    Collapse a whole-module move (≥ 2 resources moving between the same
//	    two modules) into one row: "module.b (N resources) — from module.a".
//
//	max int (default 0 = unlimited)
//	    Cap rows; appends "_… and N more_".
type StateChanges struct{}

func (StateChanges) Name() string { return "state_changes" }

var stateChangesColumns = []string{"change", "address", "detail", "resource_type", "name", "module", "subscription"}

var stateChangesHeadings = map[string]string{
	"change":        "Change",
	"address":       "Resource",
	"detail":        "Detail",
	"resource_type": "Type",
	"name":          "Name",
	"module":        "Module",
	"subscription":  "Subscription",
}

// stateChangesOrder is the row order: the most consequential first.
var stateChangesOrder = []core.StateOp{core.StateOpForget, core.StateOpMove, core.StateOpImport}

// stateChangeRow is one line of output: a resource, or a rolled-up module move.
type stateChangeRow struct {
	op     core.StateOp
	report *core.Report
	rc     *core.ResourceChange // nil for a roll-up row
	// roll-up only
	fromModule, toModule string
	count                int
}

func (StateChanges) Render(ctx *BlockContext, args map[string]any) (string, error) {
	format := ArgString(args, "format", "table")
	if format != "table" && format != "list" {
		return "", fmt.Errorf("state_changes: unknown format %q (valid: table, list)", format)
	}
	kinds, err := parseStateOpKinds(ArgCSV(args, "kinds"))
	if err != nil {
		return "", err
	}
	cols := defaultCols(ArgCSV(args, "columns"), []string{"change", "address", "detail"})
	if err := validateColumns("state_changes", cols, toSet(stateChangesColumns)); err != nil {
		return "", err
	}
	rows := collectStateChangeRows(ctx, kinds, ArgBool(args, "rollup", true))
	if len(rows) == 0 {
		return "", nil
	}

	truncated := 0
	if max := ArgInt(args, "max", 0); max > 0 && len(rows) > max {
		truncated = len(rows) - max
		rows = rows[:max]
	}

	if format == "list" {
		var b strings.Builder
		for _, row := range rows {
			fmt.Fprintf(&b, "- %s %s — %s\n", stateOpEmojiLabel(row.op), stateChangeCell(row, "address"), stateChangeCell(row, "detail"))
		}
		if truncated > 0 {
			fmt.Fprintf(&b, "- _… and %d more_\n", truncated)
		}
		return strings.TrimRight(b.String(), "\n"), nil
	}

	headings := mapSlice(cols, func(id string) string { return stateChangesHeadings[id] })
	opts := tableRenderOpts{}
	if truncated > 0 {
		opts.TruncatedCount = truncated
		opts.TruncationLine = fmt.Sprintf("_… and %d more_", truncated)
	}
	return renderMarkdownTable(len(rows), headings, cols, func(i int, col string) string {
		return stateChangeCell(rows[i], col)
	}, opts), nil
}

// parseStateOpKinds validates the kinds arg; empty means all three.
func parseStateOpKinds(items []string) (map[core.StateOp]bool, error) {
	kinds := map[core.StateOp]bool{}
	if len(items) == 0 {
		for _, op := range core.StateOpOrder {
			kinds[op] = true
		}
		return kinds, nil
	}
	for _, it := range items {
		op := core.StateOp(strings.ToLower(it))
		switch op {
		case core.StateOpImport, core.StateOpMove, core.StateOpForget:
			kinds[op] = true
		default:
			return nil, fmt.Errorf("state_changes: unknown kind %q (valid: import, move, forget)", it)
		}
	}
	return kinds, nil
}

func collectStateChangeRows(ctx *BlockContext, kinds map[core.StateOp]bool, rollup bool) []stateChangeRow {
	var rows []stateChangeRow
	for _, op := range stateChangesOrder {
		if !kinds[op] {
			continue
		}
		for _, r := range allReports(ctx) {
			var perResource []stateChangeRow
			type modKey struct{ from, to string }
			moduleMoves := map[modKey][]*core.ResourceChange{}
			var modOrder []modKey
			for gi := range r.ModuleGroups {
				for ci := range r.ModuleGroups[gi].Changes {
					rc := &r.ModuleGroups[gi].Changes[ci]
					if !rc.HasStateOp(op) {
						continue
					}
					if op == core.StateOpMove && rollup {
						k := modKey{core.ModuleOfAddress(rc.PreviousAddress), core.ModuleOfAddress(rc.Address)}
						if k.from != k.to {
							if _, seen := moduleMoves[k]; !seen {
								modOrder = append(modOrder, k)
							}
							moduleMoves[k] = append(moduleMoves[k], rc)
							continue
						}
					}
					perResource = append(perResource, stateChangeRow{op: op, report: r, rc: rc})
				}
			}
			for _, k := range modOrder {
				members := moduleMoves[k]
				if len(members) < 2 {
					perResource = append(perResource, stateChangeRow{op: op, report: r, rc: members[0]})
					continue
				}
				rows = append(rows, stateChangeRow{op: op, report: r, fromModule: k.from, toModule: k.to, count: len(members)})
			}
			sort.SliceStable(perResource, func(i, j int) bool { return perResource[i].rc.Address < perResource[j].rc.Address })
			rows = append(rows, perResource...)
		}
	}
	return rows
}

func stateChangeCell(row stateChangeRow, col string) string {
	if row.rc == nil { // module roll-up
		switch col {
		case "change":
			return stateOpEmojiLabel(row.op)
		case "address":
			return fmt.Sprintf("`%s` (%d resources)", moduleOrRoot(row.toModule), row.count)
		case "detail":
			return fmt.Sprintf("whole module renamed from `%s`", moduleOrRoot(row.fromModule))
		case "module":
			return moduleOrRoot(row.toModule)
		case "subscription":
			return reportLabel(row.report)
		}
		return ""
	}
	rc := row.rc
	switch col {
	case "change":
		return stateOpEmojiLabel(row.op)
	case "address":
		return fmt.Sprintf("`%s`", rc.Address)
	case "detail":
		return stateChangeDetail(row.op, rc)
	case "resource_type":
		return displayNameFor(row.report, rc.ResourceType)
	case "name":
		return core.ResourceDisplayLabel(*rc)
	case "module":
		return moduleOrRoot(core.ModuleOfAddress(rc.Address))
	case "subscription":
		return reportLabel(row.report)
	}
	return ""
}

// stateChangeDetail explains one state operation in reviewer terms.
func stateChangeDetail(op core.StateOp, rc *core.ResourceChange) string {
	cloud := core.CloudName([]string{rc.ResourceType})
	switch op {
	case core.StateOpForget:
		return fmt.Sprintf("Terraform stops managing it; it stays in %s", cloud)
	case core.StateOpMove:
		return fmt.Sprintf("renamed from `%s`", rc.PreviousAddress)
	case core.StateOpImport:
		if rc.ImportID == "" {
			return "imported by identity"
		}
		return fmt.Sprintf("existing `%s`", rc.ImportID)
	}
	return ""
}

func moduleOrRoot(path string) string {
	if path == "" {
		return "(root)"
	}
	return path
}

// displayNameFor resolves a resource type's display name from the report,
// falling back to the raw type.
func displayNameFor(r *core.Report, resourceType string) string {
	if r != nil {
		if dn, ok := r.DisplayNames[resourceType]; ok && dn != "" {
			return dn
		}
	}
	return resourceType
}

// Doc describes state_changes for cmd/docgen.
func (StateChanges) Doc() BlockDoc {
	cols := make([]ColumnDoc, 0, len(stateChangesColumns))
	desc := map[string]string{
		"change":        "`📤 no longer managed`, `↪️ moved` or `📥 imported`.",
		"address":       "Resource address (backticked); for a rolled-up module move, the new module and resource count.",
		"detail":        "Forget: where the object stays. Move: the previous address (or module). Import: the cloud ID being imported, or `imported by identity`.",
		"resource_type": "Display name for the resource type.",
		"name":          "Resource display label.",
		"module":        "Module path the resource lives in after the change.",
		"subscription":  "Report label (multi-report).",
	}
	for _, id := range stateChangesColumns {
		cols = append(cols, ColumnDoc{ID: id, Heading: stateChangesHeadings[id], Description: desc[id]})
	}
	return BlockDoc{
		Name:    "state_changes",
		Summary: "Lists Terraform-only changes — imports (`import {}`), moves (`moved {}`) and forgets (`removed {}` with `destroy = false`) — which change what Terraform tracks, not the infrastructure. Rows run forget → move → import; a whole-module move rolls up into one row. Empty when the plan has none.",
		Args: []ArgDoc{
			{Name: "kinds", Type: "csv", Default: "forget,move,import", Description: "Which operations to list."},
			{Name: "format", Type: "string", Default: "table", Description: "`table` or `list`."},
			{Name: "columns", Type: "csv", Default: "change,address,detail", Description: "Table-mode columns."},
			{Name: "rollup", Type: "bool", Default: "true", Description: "Collapse a move of ≥ 2 resources between the same two modules into one row."},
			{Name: "max", Type: "int", Default: "0 (no limit)", Description: "Cap rows; appends `_… and N more_`."},
		},
		Columns: cols,
		Examples: []ExampleDoc{
			{
				Template: `{{ state_changes }}`,
				Rendered: "| Change | Resource | Detail |\n|---|---|---|\n| 📤 no longer managed | `module.net.azurerm_route_table.legacy` | Terraform stops managing it; it stays in Azure |\n| ↪️ moved | `module.spoke[\"app\"]` (2 resources) | whole module renamed from `module.spoke_old` |\n| 📥 imported | `module.net.azurerm_subnet.legacy` | existing `/subscriptions/…/subnets/snet-legacy` |",
			},
		},
	}
}

func init() { defaultRegistry.Register(StateChanges{}) }
