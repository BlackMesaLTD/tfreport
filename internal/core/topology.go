package core

import (
	"sort"
	"strings"

	tfjson "github.com/hashicorp/terraform-json"
)

// Topology is the module structure of a plan plus the links between module
// calls, captured from the plan's `configuration` block at parse time —
// before the plain no-op filter, because diagrams need unchanged resources
// too. It stores only what the resource list can't give: which calls are
// configured, their sources, how they feed each other, and how many plain
// no-ops each holds.
type Topology struct {
	Calls []TopoCall `json:"calls"`
	Links []TopoLink `json:"links,omitempty"`
}

// TopoCall is one module call that owns resources (directly or through
// nested calls). Path is generic — instance keys stripped — e.g.
// "module.vnet.module.subnets"; "" is the root module.
type TopoCall struct {
	Path      string         `json:"path"`
	Source    string         `json:"source,omitempty"`
	Instances []string       `json:"instances,omitempty"` // raw for_each / count keys seen for this call, e.g. `"app"`, `0`
	Unchanged map[string]int `json:"unchanged,omitempty"` // TopoTypeKey(mode, type) → plain no-ops directly in this call
}

// TopoLink says module call To consumes something from call From.
type TopoLink struct {
	From string   `json:"from"`
	To   string   `json:"to"`
	Via  []string `json:"via,omitempty"` // input names on To, e.g. "rg_name"
	Kind string   `json:"kind"`          // LinkReference | LinkDependsOn | LinkIteration
}

const (
	LinkReference = "reference"  // an input expression references the other call's output
	LinkDependsOn = "depends_on" // explicit depends_on
	LinkIteration = "iteration"  // count expression references the other call
)

// TopoTypeKey is the Unchanged map key: the resource type, prefixed with
// "data." for data sources so they never aggregate with managed resources.
func TopoTypeKey(mode, resourceType string) string {
	if mode == string(tfjson.DataResourceMode) {
		return "data." + resourceType
	}
	return resourceType
}

// GenericModulePath strips instance keys from a module address:
// `module.nsg["app"].module.x[0]` → "module.nsg.module.x".
func GenericModulePath(moduleAddress string) string {
	m := ParseModuleAddress(moduleAddress)
	if m.IsRoot() {
		return ""
	}
	parts := make([]string, len(m.Segments))
	for i, seg := range m.Segments {
		parts[i] = "module." + seg.Name
	}
	return strings.Join(parts, ".")
}

// Call returns the call with the given generic path, if present.
func (t *Topology) Call(path string) (TopoCall, bool) {
	if t == nil {
		return TopoCall{}, false
	}
	for _, c := range t.Calls {
		if c.Path == path {
			return c, true
		}
	}
	return TopoCall{}, false
}

// BuildTopology derives the topology from a decoded plan and its parsed
// resource changes (unfiltered). Returns nil when the plan carries no
// configuration block.
//
// Reference scoping: references are relative to the module they appear in.
// Inside module.vnet, `module.x` means module.vnet.module.x, and `var.foo`
// means whatever module.vnet's caller passed as `foo` — resolved through the
// parent call's input expressions. References to resources, locals, each,
// count or path don't link modules and are ignored.
//
// Limits: calls with no configuration (deleted modules, removed {} blocks)
// are absent; `for_each` on module calls isn't written to plan JSON by
// Terraform (observed 1.17), so links that exist only through for_each are
// lost; `count` links are kept (LinkIteration).
func BuildTopology(plan *tfjson.Plan, changes []ResourceChange) *Topology {
	if plan == nil || plan.Config == nil || plan.Config.RootModule == nil {
		return nil
	}

	// Calls that own resources: every generic module path seen in the plan,
	// plus its ancestors (a call whose resources all sit in nested calls is
	// still a container). Instance keys are collected per level.
	owned := map[string]bool{}
	instances := map[string]map[string]bool{}
	unchanged := map[string]map[string]int{}
	for i := range changes {
		rc := &changes[i]
		m := ParseModuleAddress(rc.ModulePath)
		path := ""
		for _, seg := range m.Segments {
			if path != "" {
				path += "."
			}
			path += "module." + seg.Name
			owned[path] = true
			if seg.Instance != "" {
				if instances[path] == nil {
					instances[path] = map[string]bool{}
				}
				instances[path][seg.Instance] = true
			}
		}
		if path == "" {
			owned[""] = true
		}
		if !rc.IsReportable() { // plain no-op
			if unchanged[path] == nil {
				unchanged[path] = map[string]int{}
			}
			unchanged[path][TopoTypeKey(rc.Mode, rc.ResourceType)]++
		}
	}

	t := &Topology{}
	links := map[[3]string]map[string]bool{} // from,to,kind → via set
	addLink := func(from, to, kind, via string) {
		if from == "" || from == to || !owned[from] || !owned[to] {
			return
		}
		k := [3]string{from, to, kind}
		if links[k] == nil {
			links[k] = map[string]bool{}
		}
		if via != "" {
			links[k][via] = true
		}
	}

	if owned[""] {
		t.Calls = append(t.Calls, TopoCall{Path: "", Unchanged: unchanged[""]})
	}

	var walk func(mod *tfjson.ConfigModule, scope string, parentInputs map[string][]string)
	walk = func(mod *tfjson.ConfigModule, scope string, parentInputs map[string][]string) {
		if mod == nil {
			return
		}
		for name, mc := range mod.ModuleCalls {
			if mc == nil {
				continue
			}
			path := scope + "module." + name
			resolve := func(refs []string) []string { return resolveModuleRefs(refs, scope, parentInputs) }

			inputs := map[string][]string{}
			for input, expr := range mc.Expressions {
				srcs := resolve(expressionRefs(expr))
				inputs[input] = srcs
				for _, src := range srcs {
					addLink(src, path, LinkReference, input)
				}
			}
			for _, src := range resolve(expressionRefs(mc.CountExpression)) {
				addLink(src, path, LinkIteration, "count")
			}
			for _, src := range resolve(expressionRefs(mc.ForEachExpression)) {
				addLink(src, path, LinkIteration, "for_each")
			}
			for _, src := range resolve(mc.DependsOn) {
				addLink(src, path, LinkDependsOn, "")
			}

			if owned[path] {
				t.Calls = append(t.Calls, TopoCall{
					Path:      path,
					Source:    mc.Source,
					Instances: sortedSet(instances[path]),
					Unchanged: unchanged[path],
				})
			}
			walk(mc.Module, path+".", inputs)
		}
	}
	walk(plan.Config.RootModule, "", nil)

	sort.Slice(t.Calls, func(i, j int) bool { return t.Calls[i].Path < t.Calls[j].Path })
	for k, via := range links {
		t.Links = append(t.Links, TopoLink{From: k[0], To: k[1], Kind: k[2], Via: sortedSet(via)})
	}
	sort.Slice(t.Links, func(i, j int) bool {
		a, b := t.Links[i], t.Links[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		return a.Kind < b.Kind
	})
	return t
}

// resolveModuleRefs maps references written inside the module at `scope`
// (e.g. "module.vnet.") to generic module call paths.
func resolveModuleRefs(refs []string, scope string, parentInputs map[string][]string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, r := range refs {
		parts := strings.SplitN(r, ".", 3)
		if len(parts) < 2 {
			continue
		}
		name := parts[1]
		if i := strings.IndexByte(name, '['); i >= 0 {
			name = name[:i]
		}
		switch parts[0] {
		case "module":
			add(scope + "module." + name)
		case "var":
			for _, p := range parentInputs[name] {
				add(p)
			}
		}
	}
	return out
}

// expressionRefs collects every reference in an expression, including
// nested blocks.
func expressionRefs(e *tfjson.Expression) []string {
	if e == nil || e.ExpressionData == nil {
		return nil
	}
	refs := append([]string(nil), e.References...)
	for _, block := range e.NestedBlocks {
		for _, nested := range block {
			refs = append(refs, expressionRefs(nested)...)
		}
	}
	return refs
}

func sortedSet(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
