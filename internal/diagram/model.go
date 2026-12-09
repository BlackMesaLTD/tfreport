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

// Group is one module call (or the root module): a top-level call in
// Graph.Groups, or an inner call nested in its parent's Groups.
type Group struct {
	ID        string
	Path      string // generic module path, e.g. "module.vnet.module.nsg"; "" = root
	Label     string
	Marker    string // worst change's emoji ("" = unchanged or stub)
	Kind      Kind
	Icon      string
	Nodes     []Node  // resources declared directly in this call
	Groups    []Group // inner module calls
	Collapsed bool    // drawn as a single node
	Stub      bool    // unchanged neighbour shown for context
	Leaving   bool    // no configuration: deleted or forgotten module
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

	// Changed resources per top-level call, and per generic module path.
	changed := map[string][]core.ResourceChange{}
	b := &builder{r: r, o: o, topo: topo, byPath: map[string][]core.ResourceChange{}, subtree: map[string]bool{}, kinds: map[Kind]bool{}, visible: map[string]string{}}
	for _, mg := range r.ModuleGroups {
		for _, rc := range mg.Changes {
			if !rc.IsReportable() || rc.Action == core.ActionRead {
				continue
			}
			top := topName(rc.ModulePath)
			changed[top] = append(changed[top], rc)
			path := core.GenericModulePath(rc.ModulePath)
			b.byPath[path] = append(b.byPath[path], rc)
			for p := path; p != ""; p = parentPath(p) {
				b.subtree[p] = true
			}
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

	// Top-level neighbours of changes (for changes_only stubs).
	linkedToChange := map[string]bool{}
	if topo != nil {
		for _, l := range topo.Links {
			from, to := topName(l.From), topName(l.To)
			if from == to {
				continue
			}
			if len(changed[from]) > 0 {
				linkedToChange[to] = true
			}
			if len(changed[to]) > 0 {
				linkedToChange[from] = true
			}
		}
	}

	var leaving []Group
	for _, top := range tops {
		rcs := changed[top]
		isLeaving := topo != nil && !configured[top]
		hasChanges := len(rcs) > 0
		path := modulePathOf(top)

		grp := Group{ID: groupID(top), Path: path, Leaving: isLeaving, Kind: KindUnchanged, Icon: moduleIcon(r, top, o)}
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

		hidden := b.fill(&grp, top)
		if grp.Collapsed {
			grp.Nodes, grp.Groups = nil, nil
		}
		grp.Label = groupLabel(top, rcs, topo, isLeaving, hidden)
		if !grp.Stub {
			grp.Marker = marker(grp.Kind, nil)
		}
		b.note(grp)
		if isLeaving {
			leaving = append(leaving, grp)
		} else {
			g.Groups = append(g.Groups, grp)
		}
	}
	g.Groups = append(g.Groups, leaving...)
	g.Edges = b.edges()

	for _, k := range kindOrder {
		if b.kinds[k] {
			g.Kinds = append(g.Kinds, k)
		}
	}
	return g
}

// builder carries Build's shared state while it walks the module tree.
type builder struct {
	r       *core.Report
	o       Options
	topo    *core.Topology
	byPath  map[string][]core.ResourceChange // changed resources declared directly in a call
	subtree map[string]bool                  // calls with a change at or below them
	kinds   map[Kind]bool
	visible map[string]string // generic path → drawn group ID
}

// fill gives grp (at grp.Path, under top-level call top) its own changed
// resources, its unchanged counts (in_context) and its inner calls, and
// sets its Kind to the worst change in the subtree. Returns imports hidden
// by the `hidden` imports policy.
func (b *builder) fill(grp *Group, top string) int {
	nodes, hidden := buildNodes(top, b.byPath[grp.Path], b.o)
	if b.o.View == ViewInContext && b.topo != nil && !grp.Collapsed {
		nodes = append(nodes, unchangedNodes(top, grp.Path, b.topo, b.o)...)
	}
	grp.Nodes = nodes
	for _, n := range nodes {
		grp.Kind = worse(grp.Kind, n.Kind)
	}
	if grp.Path == "" { // the root's inner calls are the top-level groups
		return hidden
	}
	for _, child := range b.children(grp.Path) {
		cg := Group{ID: groupPathID(child), Path: child, Kind: KindUnchanged, Icon: b.innerIcon(child)}
		cg.Collapsed = grp.Collapsed || !b.subtree[child]
		hidden += b.fill(&cg, top)
		if cg.Collapsed {
			cg.Nodes, cg.Groups = nil, nil
		}
		cg.Label = innerLabel(child, b.topo)
		cg.Marker = marker(cg.Kind, nil)
		grp.Kind = worse(grp.Kind, cg.Kind)
		grp.Groups = append(grp.Groups, cg)
	}
	return hidden
}

// children lists the inner calls of path to draw: those with changes, plus
// (in_context) every configured inner call that owns resources.
func (b *builder) children(path string) []string {
	set := map[string]bool{}
	add := func(p string) {
		for p != "" && parentPath(p) != path {
			p = parentPath(p)
		}
		if p != "" && strings.HasPrefix(p, path+".") {
			set[p] = true
		}
	}
	for p := range b.subtree {
		add(p)
	}
	if b.o.View == ViewInContext && b.topo != nil {
		for _, c := range b.topo.Calls {
			add(c.Path)
		}
	}
	return sortedSet(set)
}

// note records a drawn group (and its drawn inner groups) for edges and
// the legend.
func (b *builder) note(grp Group) {
	b.visible[grp.Path] = grp.ID
	b.kinds[grp.Kind] = true
	for _, n := range grp.Nodes {
		b.kinds[n.Kind] = true
	}
	for _, cg := range grp.Groups {
		b.note(cg)
	}
}

// edges draws each topology link between the deepest drawn containers of
// its two ends. An inner call that is drawn gets its own arrow (vnet.nsg ←
// bootstrap: resource_group); one that isn't is lifted to its nearest
// drawn ancestor. Input names label an arrow only when it lands on the
// call that declares them.
func (b *builder) edges() []Edge {
	if b.topo == nil {
		return nil
	}
	type acc struct {
		via       map[string]bool
		reference bool
	}
	accs := map[[2]string]*acc{}
	for _, l := range b.topo.Links {
		from, okF := b.drawnAncestor(l.From)
		to, okT := b.drawnAncestor(l.To)
		if !okF || !okT || from == to || strings.HasPrefix(from, to+".") || strings.HasPrefix(to, from+".") {
			continue // missing, or inside one container
		}
		k := [2]string{from, to}
		a := accs[k]
		if a == nil {
			a = &acc{via: map[string]bool{}}
			accs[k] = a
		}
		if l.Kind == core.LinkReference || l.Kind == core.LinkIteration {
			a.reference = true
			if l.To == to {
				for _, v := range l.Via {
					a.via[v] = true
				}
			}
		}
	}
	keys := make([][2]string, 0, len(accs))
	for k := range accs {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i][0] != keys[j][0] {
			return keys[i][0] < keys[j][0]
		}
		return keys[i][1] < keys[j][1]
	})
	var out []Edge
	for _, k := range keys {
		a := accs[k]
		e := Edge{From: b.visible[k[0]], To: b.visible[k[1]]}
		if a.reference {
			e.Label = strings.Join(sortedSet(a.via), ", ")
		} else {
			e.DependsOn = true
			e.Label = "depends on"
		}
		out = append(out, e)
	}
	return out
}

// drawnAncestor: path itself or its nearest drawn ancestor call. Never
// climbs past a top-level call — the root module's box is not a container
// of the top-level calls.
func (b *builder) drawnAncestor(path string) (string, bool) {
	for p := path; ; p = parentPath(p) {
		if _, ok := b.visible[p]; ok {
			return p, true
		}
		if parentPath(p) == "" {
			return "", false
		}
	}
}

func (b *builder) innerIcon(path string) string {
	if c, ok := b.topo.Call(path); ok && len(b.o.ModuleIcons) > 0 {
		if ic := b.o.ModuleIcons[core.ExtractModuleType(c.Source)]; ic != "" {
			return ic
		}
	}
	return DefaultModuleIcon
}

// innerLabel: the call's own name, with its instance count.
func innerLabel(path string, topo *core.Topology) string {
	label := path[strings.LastIndex(path, "module.")+len("module."):]
	if c, ok := topo.Call(path); ok && len(c.Instances) > 1 {
		label += fmt.Sprintf(" · %d instances", len(c.Instances))
	}
	return label
}

// parentPath: "module.a.module.b" → "module.a"; "module.a" → "".
func parentPath(path string) string {
	if i := strings.LastIndex(path, ".module."); i >= 0 {
		return path[:i]
	}
	return ""
}

func worse(a, b Kind) Kind {
	if kindRank(b) > kindRank(a) {
		return b
	}
	return a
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

// unchangedNodes draws the plain no-ops declared directly in the call at
// path as grey "N <type>" counts (inner calls draw their own).
func unchangedNodes(top, path string, topo *core.Topology, o Options) []Node {
	c, ok := topo.Call(path)
	if !ok {
		return nil
	}
	keys := make([]string, 0, len(c.Unchanged))
	for k := range c.Unchanged {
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
		if c.Unchanged[k] != 1 {
			name = plural(name)
		}
		nodes = append(nodes, Node{
			ID:    nodeID(top, "unchanged", path, k),
			Label: fmt.Sprintf("%d %s", c.Unchanged[k], name),
			Type:  name,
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

// resourceLabel: "<instance keys> · <type> <name> <index>".
func resourceLabel(rc core.ResourceChange, displayNames map[string]string) string {
	var parts []string
	m := core.ParseModuleAddress(rc.ModulePath)
	// Module names are the containers' titles; only instance keys
	// (for_each / count) tell instances of one call apart.
	for _, seg := range m.Segments {
		if k := humanKey(seg.Instance); k != "" {
			parts = append(parts, k)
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

// groupPathID identifies an inner call by its full generic path.
func groupPathID(path string) string { return stableID("m", "call", path) }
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
