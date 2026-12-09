package core

// Action represents a terraform resource action.
type Action string

const (
	ActionCreate  Action = "create"
	ActionUpdate  Action = "update"
	ActionDelete  Action = "delete"
	ActionReplace Action = "replace" // ["delete","create"] in plan JSON
	ActionRead    Action = "read"
	ActionNoOp    Action = "no-op"
	// ActionForget is terraform's `removed { lifecycle { destroy = false } }`:
	// the object leaves state but stays in the cloud. Plan JSON ["forget"].
	ActionForget Action = "forget"
)

// Impact classification for a resource change.
type Impact string

const (
	ImpactCritical Impact = "critical" // replace (destroy + recreate)
	ImpactHigh     Impact = "high"     // delete
	ImpactMedium   Impact = "medium"   // update
	ImpactLow      Impact = "low"      // create, read
	ImpactNone     Impact = "none"     // no-op
)

// ActionEmoji returns the emoji prefix for an action (see ActionRegistry).
func ActionEmoji(a Action) string {
	if info, ok := LookupAction(a); ok {
		return info.Emoji
	}
	return ""
}

// ChangedAttribute represents a single attribute diff between before and after.
type ChangedAttribute struct {
	Key         string
	OldValue    any
	NewValue    any
	Computed    bool   // true if value comes from after_unknown
	Sensitive   bool   // true when terraform marked this attr sensitive in before/after sensitivity masks
	Description string // from preset or config
}

// SensitiveMask is the sentinel string used for OldValue/NewValue when the
// attribute is marked sensitive. Belt-and-braces: even if a downstream caller
// forgets to check .Sensitive, the raw value is already replaced with this
// string before the ChangedAttribute is returned by Diff().
const SensitiveMask = "(sensitive)"

// ResourceChange represents a single resource change parsed from plan JSON.
type ResourceChange struct {
	Address           string
	ModulePath        string // extracted from address (e.g., "module.virtual_network")
	Mode              string // "managed" or "data" (plan JSON mode; "" in reports exported before schema v3)
	DeposedKey        string // set for a deposed object (create_before_destroy leftover); shares Address with the current object
	ResourceType      string
	ResourceName      string
	ProviderName      string
	Action            Action
	Impact            Impact
	IsImport          bool     // true when terraform plan's `importing` field is set on this change
	ImportID          string   // importing.id; empty for import-by-identity
	PreviousAddress   string   // plan JSON previous_address; set when a moved {} block re-addresses the object
	RawActions        []string // terraform's action list verbatim (e.g. ["create","forget"]); Action is the reduced form
	ReplacePaths      []string // attributes terraform names as forcing a replacement (plan JSON replace_paths, dotted)
	DisplayLabel      string   // pre-computed from Before/After "name" attr; survives JSON round-trip
	ChangedAttributes []ChangedAttribute
	Before            map[string]any
	After             map[string]any
	AfterUnknown      map[string]any
	BeforeSensitive   any
	AfterSensitive    any

	// Preserved carries user-allowlisted attribute values (via
	// ReportOptions.PreserveAttributes / CLI --preserve) that survive
	// the JSON round-trip. Sensitive-marked attrs are NEVER preserved —
	// they're absent from this map regardless of the allowlist. Computed
	// (known after apply) values are preserved as the literal string
	// KnownAfterApply.
	Preserved map[string]any
}

// KnownAfterApply is the sentinel string stored in Preserved when the
// allowlisted attribute's value is computed (present in AfterUnknown).
const KnownAfterApply = "(known after apply)"

// ModuleGroup represents grouped changes for a module.
type ModuleGroup struct {
	Name         string
	Path         string
	Changes      []ResourceChange
	ActionCounts map[Action]int
	// StateOpCounts tallies imports / moves / forgets. Derived from Changes
	// (never serialized) so reports exported by older versions count correctly.
	StateOpCounts map[StateOp]int
	Description   string // from config overrides or presets
	// Module is the structured form of Path — parsed once during
	// GroupByModule so downstream readers (templates, HCL expressions,
	// block presets) can navigate segments without re-parsing. Kept
	// alongside Name/Path rather than replacing them so existing consumers
	// keep working; migration is incremental.
	Module Module
}

// KeyChange is a single plain-English sentence produced by the summarizer,
// tagged with the worst-case impact among the resources it covers. Impact
// enables filtering like `{{ key_changes "impact" "critical,high" }}`.
type KeyChange struct {
	Text   string
	Impact Impact
}

// Report is the intermediate representation — the heart of tfreport.
type Report struct {
	Label          string // subscription/environment label (for multi-report aggregation)
	ModuleGroups   []ModuleGroup
	KeyChanges     []KeyChange // plain-English sentences from summarizer, impact-tagged
	TotalResources int
	ActionCounts   map[Action]int
	// StateOpCounts tallies imports / moves / forgets across all groups.
	// Derived, never serialized.
	StateOpCounts map[StateOp]int
	// SchemaVersion is the report JSON schema version this report was
	// loaded from (0 for in-memory reports built from a plan). See
	// ReportSchemaVersion.
	SchemaVersion int
	// Topology is the module structure and module→module links, captured
	// from the plan's configuration before the no-op filter. Feeds plan
	// diagrams. nil for reports loaded from JSON exported before schema v3.
	Topology *Topology

	// PlainNoOpsDropped counts resources removed by the plain no-op filter
	// while building this report. In-memory only (diagnostics); 0 for
	// reports loaded from JSON.
	PlainNoOpsDropped int
	MaxImpact         Impact
	ModuleSources     map[string]string // top-level module call name → source URL
	TextPlanBlocks    map[string]string // resource address → native terraform text block
	// RuleDiffs holds a per-resource, per-element terraform-style diff for
	// resources with a registered block set (NSG security_rule, route-table
	// route): built by BuildRuleDiff at report time, survives the JSON
	// round-trip, rendered by the rule_delta block.
	RuleDiffs    map[string]string
	DisplayNames map[string]string // resource type → human-readable display name

	// Custom is a pass-through bag for user-supplied metadata that
	// accompanies a report from generation time through to template
	// rendering. Populated via `--custom key=value` on the CLI (repeatable).
	// Survives JSON round-trip via MarshalReport / UnmarshalReport.
	// Templates access values via `{{ $r.Custom.<key> }}` (Go's template
	// engine resolves map keys with dot syntax); keys with hyphens or
	// other special characters need `{{ index $r.Custom "some-key" }}`.
	Custom map[string]string
}
