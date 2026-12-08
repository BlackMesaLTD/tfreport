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
}

// actionRegistry lists every Action in canonical display order:
// create, update, delete, replace, forget, read, no-op.
var actionRegistry = []ActionInfo{
	{Action: ActionCreate, Severity: 3, PlanVerb: "to add", Emoji: "✅", DiffSymbol: "+", DefaultImpact: ImpactLow, LabelChars: []string{"+"}, ConfigKey: "create"},
	{Action: ActionUpdate, Severity: 4, PlanVerb: "to change", Emoji: "⚠️", DiffSymbol: "!", DefaultImpact: ImpactMedium, LabelChars: []string{"~"}, ConfigKey: "update"},
	{Action: ActionDelete, Severity: 5, PlanVerb: "to destroy", Emoji: "❗", DiffSymbol: "-", DefaultImpact: ImpactHigh, LabelChars: []string{"-"}, ConfigKey: "delete"},
	{Action: ActionReplace, Severity: 6, PlanVerb: "to replace", Emoji: "❗", DiffSymbol: "!", DefaultImpact: ImpactCritical, LabelChars: []string{"+", "-"}, ConfigKey: "replace"},
	{Action: ActionForget, Severity: 2, PlanVerb: "to forget", Emoji: "\U0001F4E4", DiffSymbol: ".", DefaultImpact: ImpactMedium, LabelChars: []string{"~"}, ConfigKey: "forget"},
	{Action: ActionRead, Severity: 1, PlanVerb: "to read", Emoji: "♻️", DiffSymbol: "#", DefaultImpact: ImpactLow, ConfigKey: "read"},
	{Action: ActionNoOp, Severity: 0, DiffSymbol: " ", DefaultImpact: ImpactNone},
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

// ActionSeverity returns a's worst-first rank (0 for unknown / no-op).
func ActionSeverity(a Action) int {
	info, _ := LookupAction(a)
	return info.Severity
}
