// Package diagram turns a tfreport Report (plus its module Topology) into a
// renderer-neutral graph — module calls as groups, resources as nodes,
// module→module links as edges — and renders it as Eraser or Mermaid
// diagram code. One model, one legend, one icon table; the renderers only
// differ in syntax.
package diagram

import (
	"fmt"
	"hash/fnv"
	"regexp"
	"sort"
	"strings"

	"github.com/BlackMesaLTD/tfreport/internal/core"
)

// View selects what a diagram shows.
type View string

const (
	// ViewOverview: one node per top-level module call, plus links.
	ViewOverview View = "overview"
	// ViewInContext: the overview, with modules that have changes opened
	// up — changed resources in colour, unchanged ones as grey counts.
	ViewInContext View = "in_context"
	// ViewChangesOnly: only modules with changes and their changed
	// resources (plus linked unchanged modules as grey stubs).
	ViewChangesOnly View = "changes_only"
)

// Import display policies.
const (
	ImportsGrouped = "grouped" // one "N imported <type>" node per type per module
	ImportsEach    = "each"    // imports are ordinary nodes (still aggregated past the threshold)
	ImportsHidden  = "hidden"  // pure imports are not drawn; the module label counts them
)

// Options configures Build. The zero value is not useful — use Defaults().
type Options struct {
	View               View
	GroupSameTypeAbove int  // more than this many same-type siblings in one module become one "N <type>" node
	Neighbors          bool // changes_only: draw linked unchanged modules as stubs
	Imports            string
	DisplayNames       map[string]string // resource type → display name
	ResourceIcons      map[string]string // resource type → Eraser icon
	ModuleIcons        map[string]string // module type → Eraser icon
}

// Defaults returns the documented defaults.
func Defaults() Options {
	return Options{View: ViewChangesOnly, GroupSameTypeAbove: 3, Neighbors: true, Imports: ImportsGrouped}
}

// Kind is the visual change category of a node or group.
type Kind string

const (
	KindReplace   Kind = "replace"
	KindDelete    Kind = "delete"
	KindUpdate    Kind = "update"
	KindCreate    Kind = "create"
	KindForget    Kind = "forget"
	KindImport    Kind = "import"
	KindMove      Kind = "move"
	KindUnchanged Kind = "unchanged"
)

// kindOrder is worst-first; also the legend order.
var kindOrder = []Kind{KindReplace, KindDelete, KindUpdate, KindCreate, KindForget, KindImport, KindMove, KindUnchanged}

func kindRank(k Kind) int {
	for i, o := range kindOrder {
		if o == k {
			return len(kindOrder) - i
		}
	}
	return 0
}

// Style returns the shared style for a kind.
func (k Kind) Style() core.ChangeStyle {
	switch k {
	case KindImport:
		return core.StateOpStyle(core.StateOpImport)
	case KindMove:
		return core.StateOpStyle(core.StateOpMove)
	case KindUnchanged:
		return core.UnchangedStyle
	}
	info, _ := core.LookupAction(core.Action(k))
	return info.Style
}

// Emoji is the legend / badge emoji for a kind.
func (k Kind) Emoji() string {
	switch k {
	case KindReplace:
		return "🔁"
	case KindImport:
		return core.StateOpEmoji(core.StateOpImport)
	case KindMove:
		return core.StateOpEmoji(core.StateOpMove)
	case KindUnchanged:
		return "⬜"
	}
	return core.ActionEmoji(core.Action(k))
}

// Node is one resource, or an aggregate of same-type resources.
type Node struct {
	ID     string
	Label  string
	Marker string // change emoji + state-op badges, drawn before the label ("" = unchanged)
	Type   string // resource type as the reader knows it ("NSG rule", "4 NSG rules") — the icon's caption when the title sits on a wrapper
	Kind   Kind
	Icon   string // Eraser icon name ("" = none)
}

// Title is the text a renderer draws: the marker, then the label.
func (n Node) Title() string { return withMarker(n.Marker, n.Label) }

// Group is one top-level module call (or the root module).
type Group struct {
	ID        string
	Label     string
	Marker    string // worst change's emoji ("" = unchanged or stub)
	Kind      Kind
	Icon      string
	Nodes     []Node
	Collapsed bool // drawn as a single node
	Stub      bool // unchanged neighbour shown for context
	Leaving   bool // no configuration: deleted or forgotten module
}

// Title is the text a renderer draws: the marker, then the label.
func (g Group) Title() string { return withMarker(g.Marker, g.Label) }

// marker is the title prefix for a kind: its emoji, then any state-op
// badges (an import on top of an update is "⚠️📥"). Unchanged draws none —
// grey already says it, and a row of ⬜ would only add noise.
func marker(k Kind, badges []string) string {
	if k == KindUnchanged || k == "" {
		return strings.Join(badges, "")
	}
	return k.Emoji() + strings.Join(badges, "")
}

func withMarker(marker, label string) string {
	if marker == "" {
		return label
	}
	return marker + " " + label
}

// Edge links two groups (by Group.ID).
type Edge struct {
	From, To  string
	Label     string
	DependsOn bool // only an explicit depends_on joins them
}

// Graph is the renderer-neutral diagram.
type Graph struct {
	View   View
	Groups []Group
	Edges  []Edge
	Notes  []string
	Kinds  []Kind // kinds drawn, legend order
}

// Empty reports whether there is nothing to draw.
func (g Graph) Empty() bool { return len(g.Groups) == 0 }

// Build turns a report into a Graph.
func Build(r *core.Report, o Options) Graph {
	g := Graph{View: o.View}
	if r == nil {
		return g
	}
	if o.Imports == "" {
		o.Imports = ImportsGrouped
	}
	topo := r.Topology
	if topo == nil {
		g.Notes = append(g.Notes, "module links and unchanged modules are not available for this report (exported before tfreport v0.6) — showing changes only")
	}

	// Changed resources per top-level call.
	changed := map[string][]core.ResourceChange{}
	for _, mg := range r.ModuleGroups {
		for _, rc := range mg.Changes {
			if !rc.IsReportable() || rc.Action == core.ActionRead {
				continue
			}
			top := topName(rc.ModulePath)
			changed[top] = append(changed[top], rc)
		}
	}

	// Every top-level call: configured ones from the topology, plus changed
	// ones (which may have no configuration — deleted / forgotten).
	configured := map[string]bool{}
	if topo != nil {
		for _, c := range topo.Calls {
			configured[topName(c.Path)] = true
		}
	}
	all := map[string]bool{}
	for t := range configured {
		all[t] = true
	}
	for t := range changed {
		all[t] = true
	}
	tops := make([]string, 0, len(all))
	for t := range all {
		tops = append(tops, t)
	}
	sort.Slice(tops, func(i, j int) bool {
		li, lj := topo != nil && !configured[tops[i]], topo != nil && !configured[tops[j]]
		if li != lj {
			return !li // leaving groups last
		}
		return tops[i] < tops[j]
	})

	// Lifted top-level edges (needed before deciding neighbour stubs).
	type edgeAcc struct {
		via       map[string]bool
		reference bool
		other     map[string]bool
	}
	edgeMap := map[[2]string]*edgeAcc{}
	if topo != nil {
		for _, l := range topo.Links {
			from, to := topName(l.From), topName(l.To)
			if from == to {
				continue
			}
			k := [2]string{from, to}
			acc := edgeMap[k]
			if acc == nil {
				acc = &edgeAcc{via: map[string]bool{}, other: map[string]bool{}}
				edgeMap[k] = acc
			}
			switch l.Kind {
			case core.LinkReference, core.LinkIteration:
				acc.reference = true
				// Via names are inputs of l.To. Only a link into the
				// top-level call itself names an input the reader can see
				// on that call; a link into a nested call (vnet.nsg) still
				// joins the groups but its input names would mislabel the
				// edge.
				if l.To == modulePathOf(to) {
					for _, v := range l.Via {
						acc.via[v] = true
					}
				}
			default:
				acc.other[l.Kind] = true
			}
		}
	}
	linkedToChange := map[string]bool{}
	for k := range edgeMap {
		if len(changed[k[0]]) > 0 {
			linkedToChange[k[1]] = true
		}
		if len(changed[k[1]]) > 0 {
			linkedToChange[k[0]] = true
		}
	}

	kinds := map[Kind]bool{}
	visible := map[string]string{} // top → group ID
	var leaving []Group
	for _, top := range tops {
		rcs := changed[top]
		isLeaving := topo != nil && !configured[top]
		hasChanges := len(rcs) > 0

		grp := Group{ID: groupID(top), Leaving: isLeaving, Kind: KindUnchanged, Icon: moduleIcon(r, top, o)}
		switch o.View {
		case ViewOverview:
			grp.Collapsed = true
		case ViewInContext:
			grp.Collapsed = !hasChanges
		case ViewChangesOnly:
			if !hasChanges {
				if !(o.Neighbors && linkedToChange[top]) {
					continue
				}
				grp.Collapsed, grp.Stub = true, true
			}
		}

		hidden := 0
		if hasChanges {
			var nodes []Node
			nodes, hidden = buildNodes(top, rcs, o)
			for _, n := range nodes {
				if kindRank(n.Kind) > kindRank(grp.Kind) {
					grp.Kind = n.Kind
				}
			}
			if !grp.Collapsed {
				grp.Nodes = nodes
			}
		}
		if o.View == ViewInContext && !grp.Collapsed && topo != nil {
			grp.Nodes = append(grp.Nodes, unchangedNodes(top, topo, o)...)
		}
		grp.Label = groupLabel(top, rcs, topo, isLeaving, hidden)
		if !grp.Stub {
			grp.Marker = marker(grp.Kind, nil)
		}

		kinds[grp.Kind] = true
		for _, n := range grp.Nodes {
			kinds[n.Kind] = true
		}
		visible[top] = grp.ID
		if isLeaving {
			leaving = append(leaving, grp)
		} else {
			g.Groups = append(g.Groups, grp)
		}
	}
	g.Groups = append(g.Groups, leaving...)

	keys := make([][2]string, 0, len(edgeMap))
	for k := range edgeMap {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i][0] != keys[j][0] {
			return keys[i][0] < keys[j][0]
		}
		return keys[i][1] < keys[j][1]
	})
	for _, k := range keys {
		fromID, okF := visible[k[0]]
		toID, okT := visible[k[1]]
		if !okF || !okT {
			continue
		}
		acc := edgeMap[k]
		e := Edge{From: fromID, To: toID}
		if acc.reference {
			e.Label = strings.Join(sortedSet(acc.via), ", ")
		} else {
			e.DependsOn = true
			e.Label = "depends on"
		}
		g.Edges = append(g.Edges, e)
	}

	for _, k := range kindOrder {
		if kinds[k] {
			g.Kinds = append(g.Kinds, k)
		}
	}
	return g
}

// resourceKind maps a resource to its drawn kind and its state-op badges.
// The fill is the infrastructure action; a state op on top of an action is
// a badge. Pure state ops (no-op action) are drawn as move > import.
func resourceKind(rc core.ResourceChange) (Kind, []string) {
	var badges []string
	switch rc.Action {
	case core.ActionCreate, core.ActionUpdate, core.ActionDelete, core.ActionReplace:
		for _, op := range rc.StateOps() {
			badges = append(badges, core.StateOpEmoji(op))
		}
		return Kind(rc.Action), badges
	case core.ActionForget:
		return KindForget, nil
	}
	if rc.IsMove() {
		if rc.IsImport {
			badges = append(badges, core.StateOpEmoji(core.StateOpImport))
		}
		return KindMove, badges
	}
	if rc.IsImport {
		return KindImport, nil
	}
	return KindUnchanged, nil
}

func buildNodes(top string, rcs []core.ResourceChange, o Options) (nodes []Node, hiddenImports int) {
	type key struct {
		kind Kind
		mode string
		typ  string
	}
	type bucket struct {
		rcs    []core.ResourceChange
		badges map[string]bool
	}
	buckets := map[key]*bucket{}
	var order []key
	for _, rc := range rcs {
		k, badges := resourceKind(rc)
		if k == KindImport && o.Imports == ImportsHidden {
			hiddenImports++
			continue
		}
		bk := key{k, rc.Mode, rc.ResourceType}
		b := buckets[bk]
		if b == nil {
			b = &bucket{badges: map[string]bool{}}
			buckets[bk] = b
			order = append(order, bk)
		}
		b.rcs = append(b.rcs, rc)
		for _, x := range badges {
			b.badges[x] = true
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		if kindRank(order[i].kind) != kindRank(order[j].kind) {
			return kindRank(order[i].kind) > kindRank(order[j].kind)
		}
		return order[i].typ < order[j].typ
	})
	for _, k := range order {
		b := buckets[k]
		icon := o.ResourceIcons[k.typ]
		aggregate := len(b.rcs) > o.GroupSameTypeAbove || (k.kind == KindImport && o.Imports == ImportsGrouped && len(b.rcs) > 1)
		if aggregate {
			label := fmt.Sprintf("%d %s", len(b.rcs), plural(typeDisplay(k.mode, k.typ, o.DisplayNames)))
			if k.kind == KindImport {
				label += " imported"
			}
			nodes = append(nodes, Node{ID: nodeID(top, string(k.kind), k.mode, k.typ), Label: label, Marker: marker(k.kind, sortedSet(b.badges)),
				Type: plural(typeDisplay(k.mode, k.typ, o.DisplayNames)), Kind: k.kind, Icon: icon})
			continue
		}
		sort.Slice(b.rcs, func(i, j int) bool { return b.rcs[i].Address < b.rcs[j].Address })
		for _, rc := range b.rcs {
			_, badges := resourceKind(rc)
			nodes = append(nodes, Node{
				ID:     nodeID(top, rc.Mode, rc.Address, rc.DeposedKey),
				Label:  resourceLabel(rc, o.DisplayNames),
				Marker: marker(k.kind, badges),
				Type:   typeDisplay(rc.Mode, rc.ResourceType, o.DisplayNames),
				Kind:   k.kind,
				Icon:   icon,
			})
		}
	}
	return nodes, hiddenImports
}

// unchangedNodes draws a call's plain no-ops (including nested calls) as
// grey "N <type>" counts.
func unchangedNodes(top string, topo *core.Topology, o Options) []Node {
	counts := map[string]int{}
	for _, c := range topo.Calls {
		if topName(c.Path) != top {
			continue
		}
		for k, n := range c.Unchanged {
			counts[k] += n
		}
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var nodes []Node
	for _, k := range keys {
		mode, typ := "managed", k
		if strings.HasPrefix(k, "data.") {
			mode, typ = "data", strings.TrimPrefix(k, "data.")
		}
		name := typeDisplay(mode, typ, o.DisplayNames)
		if counts[k] != 1 {
			name = plural(name)
		}
		nodes = append(nodes, Node{
			ID:    nodeID(top, "unchanged", k),
			Label: fmt.Sprintf("%d %s unchanged", counts[k], name),
			Kind:  KindUnchanged,
			Icon:  o.ResourceIcons[typ],
		})
	}
	return nodes
}

func groupLabel(top string, rcs []core.ResourceChange, topo *core.Topology, leaving bool, hiddenImports int) string {
	label := top
	if top == "" {
		label = "root module"
	}
	if c, ok := topo.Call(modulePathOf(top)); ok && len(c.Instances) > 1 {
		label += fmt.Sprintf(" · %d instances", len(c.Instances))
	}
	if from := wholeModuleRename(top, rcs); from != "" {
		label += " — renamed from " + from
	}
	if hiddenImports > 0 {
		label += fmt.Sprintf(" · 📥 %d imported", hiddenImports)
	}
	_ = leaving // drawn inside the "Leaving Terraform" group; the label needs no suffix
	return label
}

// wholeModuleRename returns the old top-level call name when every change
// in the group is a move from one other top-level call.
func wholeModuleRename(top string, rcs []core.ResourceChange) string {
	from := ""
	for _, rc := range rcs {
		if !rc.IsMove() {
			return ""
		}
		prev := topName(core.ModuleOfAddress(rc.PreviousAddress))
		if prev == top || (from != "" && prev != from) {
			return ""
		}
		from = prev
	}
	if from == "" {
		return ""
	}
	return from
}

// DefaultModuleIcon is the Eraser icon for a module container with no
// configured module-type icon (and for the root module).
const DefaultModuleIcon = "terraform"

func moduleIcon(r *core.Report, top string, o Options) string {
	if top != "" && len(o.ModuleIcons) > 0 {
		if ic := o.ModuleIcons[core.ResolveModuleType(top, r.ModuleSources, top)]; ic != "" {
			return ic
		}
	}
	return DefaultModuleIcon
}

// --- labels -------------------------------------------------------------

var keyRe = regexp.MustCompile(`\[([^\]]*)\]`)

// humanKey turns a raw instance key into reader text: `"app"` → app, `2` → #2.
func humanKey(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, `"`) && strings.HasSuffix(raw, `"`) && len(raw) >= 2 {
		return raw[1 : len(raw)-1]
	}
	return "#" + raw
}

// resourceLabel: "<instance> · <nested module> · <type> <name> <index>".
func resourceLabel(rc core.ResourceChange, displayNames map[string]string) string {
	var parts []string
	m := core.ParseModuleAddress(rc.ModulePath)
	for i, seg := range m.Segments {
		var p string
		if i > 0 {
			p = seg.Name
		}
		if k := humanKey(seg.Instance); k != "" {
			if p != "" {
				p += " "
			}
			p += k
		}
		if p != "" {
			parts = append(parts, p)
		}
	}
	name := core.ResourceDisplayLabel(rc)
	label := typeDisplay(rc.Mode, rc.ResourceType, displayNames)
	if name != "" && name != rc.ResourceName {
		label += " " + name
	} else {
		label += " " + rc.ResourceName
		tail := rc.Address[strings.LastIndex(rc.Address, rc.ResourceType+"."+rc.ResourceName)+len(rc.ResourceType+"."+rc.ResourceName):]
		if m := keyRe.FindStringSubmatch(tail); m != nil {
			label += " " + humanKey(m[1])
		}
	}
	if rc.DeposedKey != "" {
		label += " (deposed)"
	}
	return strings.Join(append(parts, label), " · ")
}

var providerPrefixes = []string{"azurerm_", "azuread_", "azapi_", "aws_", "google_"}

func typeDisplay(mode, resourceType string, displayNames map[string]string) string {
	name, ok := displayNames[resourceType]
	if !ok || name == "" {
		name = resourceType
		for _, p := range providerPrefixes {
			if strings.HasPrefix(name, p) {
				name = strings.TrimPrefix(name, p)
				break
			}
		}
		name = strings.ReplaceAll(name, "_", " ")
	}
	if mode == "data" {
		name = "data: " + name
	}
	return name
}

func plural(s string) string {
	switch {
	case strings.HasSuffix(s, "s"), strings.HasSuffix(s, "x"), strings.HasSuffix(s, "ch"), strings.HasSuffix(s, "sh"):
		return s + "es"
	case strings.HasSuffix(s, "y") && len(s) > 1 && !strings.ContainsRune("aeiou", rune(s[len(s)-2])):
		return s[:len(s)-1] + "ies"
	}
	return s + "s"
}

// --- identity -----------------------------------------------------------

func topName(modulePath string) string {
	m := core.ParseModuleAddress(modulePath)
	if m.IsRoot() {
		return ""
	}
	return m.Segments[0].Name
}

func modulePathOf(top string) string {
	if top == "" {
		return ""
	}
	return "module." + top
}

var unsafeID = regexp.MustCompile(`[^A-Za-z0-9]+`)

// stableID: readable prefix + first 6 hex of FNV-1a over the full key, so
// sanitising can never make two different keys collide.
func stableID(prefix string, parts ...string) string {
	h := fnv.New32a()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	readable := unsafeID.ReplaceAllString(strings.Join(parts, "_"), "_")
	if len(readable) > 24 {
		readable = readable[:24]
	}
	return fmt.Sprintf("%s_%s_%06x", prefix, strings.Trim(readable, "_"), h.Sum32()&0xffffff)
}

func groupID(top string) string { return stableID("m", "module", top) }
func nodeID(top string, parts ...string) string {
	return stableID("n", append([]string{top}, parts...)...)
}

func sortedSet(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
