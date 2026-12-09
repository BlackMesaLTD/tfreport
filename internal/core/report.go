package core

import "fmt"

// GenerateReport runs the full core pipeline:
// parse -> diff -> group -> classify -> summarize -> report
func GenerateReport(planJSON []byte, opts ReportOptions) (*Report, error) {
	// Step 1: Decode the plan JSON once; resources, module sources and the
	// module topology all come from the same decoded value.
	plan, err := decodePlan(planJSON)
	if err != nil {
		return nil, err
	}
	changes := changesFromPlan(plan)

	// Step 1b: Module topology for diagrams — captured BEFORE the no-op
	// filter, because diagrams need the unchanged resources too.
	topology := BuildTopology(plan, changes)

	// Step 2: Filter plain no-ops unless asked to keep them
	planned := len(changes)
	if !opts.IncludeNoOp {
		changes = filterChanged(changes)
	}
	plainNoOpsDropped := planned - len(changes)

	// Step 3: Diff each resource's before/after
	for i := range changes {
		rc := &changes[i]
		if rc.Action == ActionForget {
			// The object leaves state but stays in the cloud: after is
			// null, so a diff would report every attribute as removed.
			continue
		}
		rc.ChangedAttributes = Diff(rc.Before, rc.After, rc.AfterUnknown, rc.BeforeSensitive, rc.AfterSensitive)
	}

	// Step 3b: Populate attribute descriptions from presets
	if opts.DescriptionResolver != nil {
		for i := range changes {
			for j := range changes[i].ChangedAttributes {
				desc := opts.DescriptionResolver(changes[i].ResourceType, changes[i].ChangedAttributes[j].Key)
				changes[i].ChangedAttributes[j].Description = desc
			}
		}
	}

	// Step 3b': Expand registered block sets (NSG security_rule, route table
	// route) into per-element keys so "security_rule" never hides whether a
	// rule was added, removed, re-prioritised or merely rewritten in list
	// form. Runs after descriptions so preset lookups saw the base key.
	ruleDiffs := map[string]string{}
	for i := range changes {
		ExpandResourceChanges(&changes[i])
		if d := BuildRuleDiff(&changes[i]); d != "" {
			ruleDiffs[changes[i].Address] = d
		}
	}

	// Step 3c: Preserve allowlisted attribute values (Layer 2 — gated by
	// sensitivity; see preserve.go).
	if len(opts.PreserveAttributes) > 0 {
		for i := range changes {
			PreserveAttributes(&changes[i], opts.PreserveAttributes, opts.Warn)
		}
	}

	// Step 4: Classify impact
	ClassifyImpact(changes, opts.ImpactOverrides, opts.AttributeResolver)

	// Step 4b: Pre-compute display labels (from Before/After "name" attr)
	for i := range changes {
		changes[i].DisplayLabel = ResourceDisplayLabel(changes[i])
	}

	// Step 5: Group by module
	groups := GroupByModule(changes)

	// Step 5b: Disambiguate colliding module names
	DisambiguateNames(groups)

	// Step 6: Apply module descriptions from config
	for i := range groups {
		if desc, ok := opts.ModuleDescriptions[groups[i].Name]; ok {
			groups[i].Description = desc
		}
	}

	// Step 7: Summarize per group and overall
	var allKeyChanges []KeyChange
	for i := range groups {
		groupSentences := Summarize(groups[i].Changes, opts.DisplayNames)
		allKeyChanges = append(allKeyChanges, groupSentences...)
	}

	// Step 7b: Deduplicate key changes — identical sentences from multiple
	// modules are collapsed with a count suffix. Max impact is preserved
	// across collisions.
	allKeyChanges = deduplicateKeyChanges(allKeyChanges)

	// Step 8: Aggregate
	totalCounts := TotalActionCounts(groups)
	totalResources := 0
	for _, c := range totalCounts {
		totalResources += c
	}

	// Step 9: Module sources for type grouping (same decoded plan)
	moduleSources := moduleSourcesFromPlan(plan)

	report := &Report{
		ModuleGroups:   groups,
		KeyChanges:     allKeyChanges,
		TotalResources: totalResources,
		ActionCounts:   totalCounts,
		MaxImpact:      MaxImpactOverall(groups),
		ModuleSources:  moduleSources,
		DisplayNames:   opts.DisplayNames,
		RuleDiffs:      ruleDiffs,
		Topology:       topology,
	}
	report.PlainNoOpsDropped = plainNoOpsDropped
	RefreshStateOpCounts(report)
	return report, nil
}

// ReportOptions configures the report generation pipeline.
type ReportOptions struct {
	// IncludeNoOp keeps plain no-ops (nothing changes, no state operation)
	// in the report. The zero value drops them; moves, imports, forgets and
	// data-source reads are always kept.
	IncludeNoOp         bool
	ImpactOverrides     map[Action]Impact
	AttributeResolver   AttributeResolver
	ModuleDescriptions  map[string]string
	DisplayNames        map[string]string
	DescriptionResolver func(resourceType, attrName string) string

	// PreserveAttributes is the opt-in allowlist of attribute paths to
	// preserve on each ResourceChange. Dotted paths walk into nested maps
	// (e.g. "tags.environment"). Sensitive-marked attrs are never preserved
	// regardless of this list. See preserve.go for full semantics.
	PreserveAttributes []string

	// Warn is called once per allowlisted-but-sensitive attribute skipped
	// during preservation. Defaults to a no-op when nil. CLI wires this
	// to log.Println so warnings surface on stderr.
	Warn func(msg string)
}

// deduplicateKeyChanges collapses repeated sentences. If the same Text
// appears N times (from N modules), it's kept once with " (×N modules)"
// appended and the worst-case Impact is retained.
func deduplicateKeyChanges(entries []KeyChange) []KeyChange {
	if len(entries) == 0 {
		return nil
	}

	counts := make(map[string]int)
	impacts := make(map[string]Impact)
	var order []string
	for _, kc := range entries {
		if counts[kc.Text] == 0 {
			order = append(order, kc.Text)
		}
		counts[kc.Text]++
		if ImpactSeverity(kc.Impact) > ImpactSeverity(impacts[kc.Text]) {
			impacts[kc.Text] = kc.Impact
		}
	}

	result := make([]KeyChange, 0, len(order))
	for _, text := range order {
		out := text
		if counts[text] > 1 {
			out = fmt.Sprintf("%s (×%d modules)", text, counts[text])
		}
		result = append(result, KeyChange{Text: out, Impact: impacts[text]})
	}
	return result
}

// filterChanged drops plain no-ops (nothing changes, no state operation).
// Moves, imports, forgets and data-source reads are kept — see
// ResourceChange.IsReportable.
// FilterReportable drops plain no-ops from a report that was built without
// the filter — typically one loaded from JSON exported by tfreport ≤ v0.4.x
// or with --include-noop. Recomputes action counts, totals and state-op
// counts; removes module groups left empty. Returns how many were dropped
// (also added to r.PlainNoOpsDropped).
func FilterReportable(r *Report) int {
	if r == nil {
		return 0
	}
	dropped := 0
	groups := r.ModuleGroups[:0]
	for _, g := range r.ModuleGroups {
		kept := filterChanged(g.Changes)
		dropped += len(g.Changes) - len(kept)
		if len(kept) == 0 {
			continue
		}
		g.Changes = kept
		g.ActionCounts = make(map[Action]int)
		for _, rc := range kept {
			g.ActionCounts[rc.Action]++
		}
		groups = append(groups, g)
	}
	if dropped == 0 {
		return 0
	}
	r.ModuleGroups = groups
	r.ActionCounts = TotalActionCounts(groups)
	r.TotalResources = 0
	for _, c := range r.ActionCounts {
		r.TotalResources += c
	}
	r.MaxImpact = MaxImpactOverall(groups)
	r.PlainNoOpsDropped += dropped
	RefreshStateOpCounts(r)
	return dropped
}

func filterChanged(changes []ResourceChange) []ResourceChange {
	var filtered []ResourceChange
	for _, rc := range changes {
		if rc.IsReportable() {
			filtered = append(filtered, rc)
		}
	}
	return filtered
}
