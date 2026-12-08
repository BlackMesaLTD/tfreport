package blocks

import (
	"fmt"
	"sort"
	"strings"

	"github.com/BlackMesaLTD/tfreport/internal/core"
)

// actionSummaryLine renders action counts in canonical registry order
// (create, update, delete, replace, forget, read; no-op omitted). Used by
// multiple blocks (summary_table, module_table, title) so centralized here.
func actionSummaryLine(counts map[core.Action]int) string {
	var parts []string
	for _, info := range core.ActionRegistry() {
		if info.Action == core.ActionNoOp {
			continue
		}
		if c := counts[info.Action]; c > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c, info.Action))
		}
	}
	return strings.Join(parts, ", ")
}

// changeSummaryLine is actionSummaryLine plus imports and moves, which carry
// no action of their own: "1 create, 2 update · 3 imported, 2 moved".
// Forgets are already an action ("1 forget"). A group whose only changes are
// Terraform-only reads "2 moved" instead of an empty cell.
func changeSummaryLine(counts map[core.Action]int, ops map[core.StateOp]int) string {
	line := actionSummaryLine(counts)
	extras := stateOpExtras(ops, "imported", "moved")
	switch {
	case extras == "":
		return line
	case line == "":
		return extras
	}
	return line + " · " + extras
}

// changeBreakdownEmoji is actionBreakdownEmoji plus "📥 N imported" /
// "↪️ N moved", for emoji-style cells.
func changeBreakdownEmoji(counts map[core.Action]int, ops map[core.StateOp]int) string {
	parts := []string{}
	if b := actionBreakdownEmoji(counts); b != "" {
		parts = append(parts, b)
	}
	if n := ops[core.StateOpImport]; n > 0 {
		parts = append(parts, fmt.Sprintf("%s %d imported", core.StateOpEmoji(core.StateOpImport), n))
	}
	if n := ops[core.StateOpMove]; n > 0 {
		parts = append(parts, fmt.Sprintf("%s %d moved", core.StateOpEmoji(core.StateOpMove), n))
	}
	return strings.Join(parts, " · ")
}

func stateOpExtras(ops map[core.StateOp]int, importWord, moveWord string) string {
	var parts []string
	if n := ops[core.StateOpImport]; n > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", n, importWord))
	}
	if n := ops[core.StateOpMove]; n > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", n, moveWord))
	}
	return strings.Join(parts, ", ")
}

// actionsWorstFirst returns every registry action except no-op and read,
// most severe first (replace, delete, update, create, forget).
func actionsWorstFirst() []core.Action {
	reg := core.ActionRegistry()
	sort.SliceStable(reg, func(i, j int) bool { return reg[i].Severity > reg[j].Severity })
	var out []core.Action
	for _, info := range reg {
		if info.Action != core.ActionNoOp && info.Action != core.ActionRead {
			out = append(out, info.Action)
		}
	}
	return out
}

// planCountsLine renders the infrastructure part of the plan line using
// terraform's verbs (add/change/destroy/replace/read), registry order.
// Forget is a Terraform-only change and is rendered by stateOpCountsLine.
func planCountsLine(counts map[core.Action]int) string {
	var parts []string
	for _, info := range core.ActionRegistry() {
		if info.PlanVerb == "" || info.Action == core.ActionForget {
			continue
		}
		if c := counts[info.Action]; c > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c, info.PlanVerb))
		}
	}
	return strings.Join(parts, ", ")
}

// stateOpPlanVerbs is the wording for Terraform-only changes in plan lines.
var stateOpPlanVerbs = map[core.StateOp]string{
	core.StateOpImport: "to import",
	core.StateOpMove:   "to rename/move",
	core.StateOpForget: "to stop managing",
}

// stateOpCountsLine renders "2 to import, 3 to rename/move, 1 to stop
// managing" ("" when there are none).
func stateOpCountsLine(counts map[core.StateOp]int) string {
	var parts []string
	for _, op := range core.StateOpOrder {
		if c := counts[op]; c > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c, stateOpPlanVerbs[op]))
		}
	}
	return strings.Join(parts, ", ")
}

// stateOpSummaryLine renders "2 import, 1 move, 1 forget" ("" when none).
func stateOpSummaryLine(counts map[core.StateOp]int) string {
	var parts []string
	for _, op := range core.StateOpOrder {
		if c := counts[op]; c > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c, op))
		}
	}
	return strings.Join(parts, ", ")
}

// stateOpEmojiLabel renders one state op for tables: "📥 import",
// "↪️ moved", "📤 no longer managed".
func stateOpEmojiLabel(op core.StateOp) string {
	return core.StateOpEmoji(op) + " " + stateOpWord(op)
}

// stateOpWord is the past-tense cell wording for a state op.
func stateOpWord(op core.StateOp) string {
	switch op {
	case core.StateOpImport:
		return "imported"
	case core.StateOpMove:
		return "moved"
	case core.StateOpForget:
		return "no longer managed"
	}
	return string(op)
}

// stateOpWords joins the cell wording for every state op on resources whose
// action carries no placeholder of its own (no-op, forget). Forget first,
// then move, then import; "" when none.
func stateOpWords(rcs []core.ResourceChange) string {
	seen := map[core.StateOp]bool{}
	for _, rc := range rcs {
		if rc.Action != core.ActionNoOp && rc.Action != core.ActionForget {
			continue
		}
		for _, op := range rc.StateOps() {
			seen[op] = true
		}
	}
	var words []string
	for _, op := range []core.StateOp{core.StateOpForget, core.StateOpMove, core.StateOpImport} {
		if seen[op] {
			words = append(words, stateOpWord(op))
		}
	}
	return strings.Join(words, ", ")
}

// actionCell renders an Action column cell: "⚠️ update". A resource whose
// only change is Terraform-only (action no-op) shows its state op instead,
// e.g. "↪️ moved", so the row never reads "no-op".
func actionCell(rc core.ResourceChange) string {
	if rc.Action == core.ActionNoOp {
		if ops := rc.StateOps(); len(ops) > 0 {
			return stateOpEmojiLabel(ops[0])
		}
	}
	emoji := core.ActionEmoji(rc.Action)
	if emoji == "" {
		return string(rc.Action)
	}
	return fmt.Sprintf("%s %s", emoji, rc.Action)
}

// renderResourceChangedCell is renderChangedCell for a whole resource: a
// resource whose only change is Terraform-only shows "moved" / "imported" /
// "no longer managed" in dash and wordy modes instead of "—".
func renderResourceChangedCell(rc core.ResourceChange, mode string, formatter func([]core.ChangedAttribute) string) string {
	if mode == "" || mode == ChangedAttrsDash || mode == ChangedAttrsWordy {
		if w := stateOpWords([]core.ResourceChange{rc}); w != "" {
			return w
		}
	}
	return renderChangedCell(rc.Action, rc.ChangedAttributes, mode, formatter)
}

// actionBreakdownEmoji renders action counts with emoji prefixes, destructive
// first. Used in table cells for visual priority (step-summary pattern).
func actionBreakdownEmoji(counts map[core.Action]int) string {
	var parts []string
	for _, a := range actionsWorstFirst() {
		if c, ok := counts[a]; ok && c > 0 {
			emoji := core.ActionEmoji(a)
			parts = append(parts, fmt.Sprintf("%s %d %s", emoji, c, a))
		}
	}
	return strings.Join(parts, ", ")
}

// actionDiffSymbol returns the diff-block symbol for an action (+/-/!/#/.)
// from the registry; " " for unknown actions.
func actionDiffSymbol(action core.Action) string {
	if info, ok := core.LookupAction(action); ok {
		return info.DiffSymbol
	}
	return " "
}

// overallEmoji returns the header emoji for a report's max impact.
func overallEmoji(impact core.Impact) string {
	switch impact {
	case core.ImpactCritical, core.ImpactHigh:
		return "❗"
	case core.ImpactMedium:
		return "⚠️"
	default:
		return "✅"
	}
}

// impactCircle returns the colored-circle emoji for an impact level.
func impactCircle(impact core.Impact) string {
	switch impact {
	case core.ImpactCritical, core.ImpactHigh:
		return "🔴"
	case core.ImpactMedium:
		return "🟡"
	case core.ImpactLow:
		return "🟢"
	default:
		return "⚪"
	}
}

// shortAddress strips the module-path prefix from an address for per-module
// rendering.
func shortAddress(address, modulePath string) string {
	if modulePath == "" || modulePath == "(root)" {
		return address
	}
	return strings.TrimPrefix(address, modulePath+".")
}

// displayName returns the human-readable name for a resource type using the
// context's DisplayNames map, falling back to the provider-stripped form
// ("azurerm_subnet" → "subnet").
func displayName(ctx *BlockContext, resourceType string) string {
	if ctx.DisplayNames != nil {
		if n, ok := ctx.DisplayNames[resourceType]; ok {
			return n
		}
	}
	parts := strings.SplitN(resourceType, "_", 2)
	if len(parts) == 2 {
		return strings.ReplaceAll(parts[1], "_", " ")
	}
	return resourceType
}

// resourceLabel formats a resource as "displayType: actualName" when a display
// name is available, or "type.name" otherwise.
func resourceLabel(ctx *BlockContext, rc core.ResourceChange) string {
	typeName := displayName(ctx, rc.ResourceType)
	actual := core.ResourceDisplayLabel(rc)
	if typeName != rc.ResourceType {
		return fmt.Sprintf("%s: %s", typeName, actual)
	}
	return fmt.Sprintf("%s.%s", rc.ResourceType, actual)
}

// formatAttrWithDesc formats an attribute as "key (description)" when the
// attribute carries a description, else just "key".
func formatAttrWithDesc(attr core.ChangedAttribute) string {
	if attr.Description != "" {
		return fmt.Sprintf("%s (%s)", attr.Key, attr.Description)
	}
	return attr.Key
}

// formatAttrsInline joins multiple changed attributes comma-separated.
func formatAttrsInline(attrs []core.ChangedAttribute) string {
	parts := make([]string, len(attrs))
	for i, a := range attrs {
		parts[i] = formatAttrWithDesc(a)
	}
	return strings.Join(parts, ", ")
}

// Valid values for the changed_attrs_display arg / OutputOptions.ChangedAttrsDisplay
// field. Centralized so blocks and tests share one source of truth.
const (
	ChangedAttrsDash  = "dash"  // "—" on create/delete
	ChangedAttrsWordy = "wordy" // "new" / "removed" on create/delete
	ChangedAttrsCount = "count" // "N attrs" on create/delete
	ChangedAttrsList  = "list"  // legacy: always render the keys-list
)

// validChangedAttrsMode reports whether mode is one of the four accepted
// values (or empty, which means "use default"). Returns nil on success and a
// typed error on unknown input matching the `unknown column %q (valid: …)`
// grammar used elsewhere.
func validChangedAttrsMode(blockName, mode string) error {
	switch mode {
	case "", ChangedAttrsDash, ChangedAttrsWordy, ChangedAttrsCount, ChangedAttrsList:
		return nil
	}
	return fmt.Errorf("%s: unknown changed_attrs_display %q (valid: dash, wordy, count, list)", blockName, mode)
}

// renderChangedCell produces the content for a "Changed" / "Changed
// Attributes" cell given the resource's action, its changed attributes,
// and the display mode. Update/replace always delegate to formatter (so
// callers keep their own cell formatting — backticked keys, inline joined
// with descriptions, etc.). Create, delete, read, and no-op honor mode:
//
//   - dash  (default) → "—"
//   - wordy           → "new" for create, "removed" for delete, "—" for read/no-op
//   - count           → "N attrs"
//   - list            → delegate to formatter (legacy full keys-list)
//
// Empty mode is treated as dash. When update/replace formatter output is
// empty (rare: an update with zero changed attrs), falls back to "—" so
// the cell is never blank.
func renderChangedCell(
	action core.Action,
	attrs []core.ChangedAttribute,
	mode string,
	formatter func([]core.ChangedAttribute) string,
) string {
	if mode == "" {
		mode = ChangedAttrsDash
	}
	if action == core.ActionUpdate || action == core.ActionReplace {
		s := formatter(attrs)
		if s == "" {
			return "—"
		}
		return s
	}
	switch mode {
	case ChangedAttrsWordy:
		switch action {
		case core.ActionCreate:
			return "new"
		case core.ActionDelete:
			return "removed"
		default:
			return "—"
		}
	case ChangedAttrsCount:
		return fmt.Sprintf("%d attrs", len(attrs))
	case ChangedAttrsList:
		s := formatter(attrs)
		if s == "" {
			return "—"
		}
		return s
	default: // ChangedAttrsDash
		return "—"
	}
}

// resolveChangedAttrsMode picks the effective display mode for a block call.
// Precedence: per-block arg > ctx.Output.ChangedAttrsDisplay > "dash".
func resolveChangedAttrsMode(ctx *BlockContext, argMode string) string {
	if argMode != "" {
		return argMode
	}
	if ctx != nil && ctx.Output.ChangedAttrsDisplay != "" {
		return ctx.Output.ChangedAttrsDisplay
	}
	return ChangedAttrsDash
}

// formatAttrsKeysOnly returns backtick-quoted, comma-separated attribute
// keys (no descriptions). Used in the changed-resources impact table.
func formatAttrsKeysOnly(attrs []core.ChangedAttribute) string {
	keys := core.ChangedAttributeKeys(attrs)
	return "`" + strings.Join(keys, "`, `") + "`"
}

// formatImpactWithNote renders impact as "🔴 high" with an optional " — _note_"
// suffix pulled from the NoteResolver for the first changed attribute that
// has a note.
func formatImpactWithNote(ctx *BlockContext, rc core.ResourceChange) string {
	out := fmt.Sprintf("%s %s", impactCircle(rc.Impact), rc.Impact)
	if ctx.NoteResolver == nil {
		return out
	}
	for _, a := range rc.ChangedAttributes {
		if note := ctx.NoteResolver(rc.ResourceType, a.Key); note != "" {
			out += fmt.Sprintf(" — _%s_", note)
			break
		}
	}
	return out
}

// codeFence returns the opening fence for a text-plan code block based on
// ctx.Output.CodeFormat.
func codeFence(ctx *BlockContext) string {
	switch ctx.Output.CodeFormat {
	case "diff":
		return "```diff"
	case "terraform", "hcl":
		return "```hcl"
	default:
		return "```"
	}
}

// canCollapse reports whether the target uses <details> collapsibles. Markdown
// target renders flat; GitHub targets use collapsibles.
func canCollapse(target string) bool {
	switch target {
	case "github-pr-body", "github-pr-comment", "github-step-summary":
		return true
	default:
		return false
	}
}

// currentReport returns the single report being rendered. In multi-report
// mode it returns the first report (used rarely; most blocks should iterate
// ctx.Reports explicitly).
func currentReport(ctx *BlockContext) *core.Report {
	if ctx.Report != nil {
		return ctx.Report
	}
	if len(ctx.Reports) > 0 {
		return ctx.Reports[0]
	}
	return nil
}

// allReports returns every report the context contains, normalized to a
// single-element slice in single-report mode for uniform iteration.
func allReports(ctx *BlockContext) []*core.Report {
	if len(ctx.Reports) > 0 {
		return ctx.Reports
	}
	if ctx.Report != nil {
		return []*core.Report{ctx.Report}
	}
	return nil
}

// reportLabel returns the report's label or "default".
func reportLabel(r *core.Report) string {
	if r != nil && r.Label != "" {
		return r.Label
	}
	return "default"
}

// totalResources sums TotalResources across all reports in ctx.
func totalResources(ctx *BlockContext) int {
	n := 0
	for _, r := range allReports(ctx) {
		n += r.TotalResources
	}
	return n
}
