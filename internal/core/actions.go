package core

// ActionInfo is the canonical metadata for one Action. Every place that
// needs per-action behaviour (emoji, ordering, default impact, config key,
// label chars) reads it from ActionRegistry instead of keeping its own list,
// so adding an Action is a one-line change here.
type ActionInfo struct {
	Action Action
	// Severity orders actions worst-first: higher is more severe.
	Severity int
	// PlanVerb is terraform's wording in "Plan: N to add, …" ("" = not counted).
	PlanVerb string
	// Emoji is the prefix used in tables and summaries.
	Emoji string
	// DiffSymbol is the column-0 symbol in synthetic diff blocks.
	DiffSymbol string
	// DefaultImpact applies when no config override resolves.
	DefaultImpact Impact
	// LabelChars are the PR-label characters this action contributes.
	LabelChars []string
	// ConfigKey is the key accepted under `impact_defaults` ("" = not configurable).
	ConfigKey string
	// Style is how plan diagrams draw this action.
	Style ChangeStyle
}

// ChangeStyle is the diagram look of one kind of change. Shared by every
// diagram renderer so the legend never disagrees with the tables.
type ChangeStyle struct {
	Fill   string // Mermaid fill (hex)
	Stroke string // Mermaid stroke (hex)
	Dashed bool   // dashed border
	Eraser string // Eraser `color` value
	Word   string // legend wording, e.g. "changed in place"
}

// UnchangedStyle draws resources and modules with nothing to change (and
// data-source reads).
var UnchangedStyle = ChangeStyle{Fill: "#f5f5f5", Stroke: "#bdbdbd", Eraser: "gray", Word: "unchanged"}

// actionRegistry lists every Action in canonical display order:
// create, update, delete, replace, forget, read, no-op.
var actionRegistry = []ActionInfo{
	{Action: ActionCreate, Severity: 3, PlanVerb: "to add", Emoji: "✅", DiffSymbol: "+", DefaultImpact: ImpactLow, LabelChars: []string{"+"}, ConfigKey: "create",
		Style: ChangeStyle{Fill: "#d4f8d4", Stroke: "#2e7d32", Eraser: "green", Word: "new"}},
	{Action: ActionUpdate, Severity: 4, PlanVerb: "to change", Emoji: "⚠️", DiffSymbol: "!", DefaultImpact: ImpactMedium, LabelChars: []string{"~"}, ConfigKey: "update",
		Style: ChangeStyle{Fill: "#fff3c4", Stroke: "#b58900", Eraser: "orange", Word: "changed in place"}},
	{Action: ActionDelete, Severity: 5, PlanVerb: "to destroy", Emoji: "❗", DiffSymbol: "-", DefaultImpact: ImpactHigh, LabelChars: []string{"-"}, ConfigKey: "delete",
		Style: ChangeStyle{Fill: "#fbd5d5", Stroke: "#c62828", Eraser: "red", Word: "removed"}},
	{Action: ActionReplace, Severity: 6, PlanVerb: "to replace", Emoji: "❗", DiffSymbol: "!", DefaultImpact: ImpactCritical, LabelChars: []string{"+", "-"}, ConfigKey: "replace",
		Style: ChangeStyle{Fill: "#fbd5d5", Stroke: "#c62828", Dashed: true, Eraser: "red", Word: "destroyed and recreated"}},
	{Action: ActionForget, Severity: 2, PlanVerb: "to forget", Emoji: "\U0001F4E4", DiffSymbol: ".", DefaultImpact: ImpactMedium, LabelChars: []string{"~"}, ConfigKey: "forget",
		Style: ChangeStyle{Fill: "#ead7c3", Stroke: "#6d4c41", Dashed: true, Eraser: "brown", Word: "no longer managed — stays in the cloud"}},
	{Action: ActionRead, Severity: 1, PlanVerb: "to read", Emoji: "♻️", DiffSymbol: "#", DefaultImpact: ImpactLow, ConfigKey: "read",
		Style: UnchangedStyle},
	{Action: ActionNoOp, Severity: 0, DiffSymbol: " ", DefaultImpact: ImpactNone,
		Style: UnchangedStyle},
}

// ActionRegistry returns a copy of the registry in canonical display order.
func ActionRegistry() []ActionInfo {
	out := make([]ActionInfo, len(actionRegistry))
	copy(out, actionRegistry)
	return out
}

// LookupAction returns the registry entry for a.
func LookupAction(a Action) (ActionInfo, bool) {
	for _, info := range actionRegistry {
		if info.Action == a {
			return info, true
		}
	}
	return ActionInfo{}, false
}

// ActionForConfigKey maps an `impact_defaults` key to its Action.
func ActionForConfigKey(key string) (Action, bool) {
	for _, info := range actionRegistry {
		if info.ConfigKey != "" && info.ConfigKey == key {
			return info.Action, true
		}
	}
	return "", false
}

// WorstChange names the most significant change among action counts and
// state-op counts: replace > delete > update > create > forget > import >
// move > read, or "no change". Shared by the worst_action template helper
// and plan diagrams.
func WorstChange(counts map[Action]int, ops map[StateOp]int) string {
	best, bestRank := "", 0
	for _, info := range actionRegistry {
		if info.Action == ActionNoOp || info.Action == ActionRead {
			continue
		}
		if counts[info.Action] > 0 && info.Severity > bestRank {
			best, bestRank = string(info.Action), info.Severity
		}
	}
	if best != "" {
		return best
	}
	for _, op := range []StateOp{StateOpImport, StateOpMove} {
		if ops[op] > 0 {
			return string(op)
		}
	}
	if counts[ActionRead] > 0 {
		return string(ActionRead)
	}
	return "no change"
}

// ActionSeverity returns a's worst-first rank (0 for unknown / no-op).
func ActionSeverity(a Action) int {
	info, _ := LookupAction(a)
	return info.Severity
}
