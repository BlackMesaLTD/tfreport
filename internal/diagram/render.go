package diagram

import (
	"fmt"
	"strings"
)

// Format selects the diagram language.
type Format string

const (
	FormatMermaid Format = "mermaid"
	FormatEraser  Format = "eraser"
)

// Render renders g in the given format. direction is LR (default), RL, TB
// or BT.
func Render(g Graph, f Format, direction string) string {
	if f == FormatEraser {
		return Eraser(g, direction)
	}
	return Mermaid(g, direction)
}

// Legend is the one-line key printed under every diagram.
func Legend(g Graph) string {
	var parts []string
	for _, k := range g.Kinds {
		parts = append(parts, k.Emoji()+" "+k.Style().Word)
	}
	line := strings.Join(parts, " · ")
	if len(g.Edges) > 0 {
		if line != "" {
			line += " · "
		}
		line += "arrows = Terraform inputs between modules, not network connections"
	}
	return line
}

// leavingTitle heads the container for modules with no configuration left.
var leavingTitle = withMarker(KindForget.Emoji(), "Leaving Terraform")

// EdgeCount is the number of edges the renderer will draw.
func (g Graph) EdgeCount() int { return len(g.Edges) }

// --- Mermaid --------------------------------------------------------------

// mermaidEscape makes text safe inside a quoted Mermaid label: entity codes
// for the characters Mermaid's parser treats specially. '#' first, since
// every entity code contains one.
func mermaidEscape(s string) string {
	r := strings.NewReplacer("#", "#35;", `"`, "#quot;", "<", "#lt;", ">", "#gt;", "&", "#amp;", "|", "#124;", "`", "#96;", "\n", " ")
	return r.Replace(s)
}

func mermaidDirection(d string) string {
	switch d {
	case "RL", "TB", "BT":
		return d
	}
	return "LR"
}

// Mermaid renders a flowchart. Classes come from the shared change styles;
// text colour is set explicitly so the diagram reads in dark mode.
func Mermaid(g Graph, direction string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "flowchart %s\n", mermaidDirection(direction))
	var classes []string // "id kind" pairs for groups drawn as subgraphs

	var writeGroup func(grp Group, indent string)
	writeGroup = func(grp Group, indent string) {
		if grp.Collapsed {
			cls := string(grp.Kind)
			if grp.Stub {
				cls = "stub"
			}
			fmt.Fprintf(&b, "%s%s[\"%s\"]:::%s\n", indent, grp.ID, mermaidEscape(grp.Title()), cls)
			return
		}
		fmt.Fprintf(&b, "%ssubgraph %s[\"%s\"]\n", indent, grp.ID, mermaidEscape(grp.Title()))
		for _, n := range grp.Nodes {
			fmt.Fprintf(&b, "%s  %s[\"%s\"]:::%s\n", indent, n.ID, mermaidEscape(n.Title()), n.Kind)
		}
		for _, inner := range grp.Groups {
			writeGroup(inner, indent+"  ")
		}
		fmt.Fprintf(&b, "%send\n", indent)
		classes = append(classes, grp.ID+" "+string(grp.Kind))
	}

	var leaving []Group
	for _, grp := range g.Groups {
		if grp.Leaving {
			leaving = append(leaving, grp)
			continue
		}
		writeGroup(grp, "  ")
	}
	if len(leaving) > 0 {
		fmt.Fprintf(&b, "  subgraph leaving_terraform[\"%s\"]\n", mermaidEscape(leavingTitle))
		for _, grp := range leaving {
			writeGroup(grp, "    ")
		}
		b.WriteString("  end\n")
		// Unclassed subgraphs take Mermaid's default (yellow) fill.
		classes = append(classes, "leaving_terraform "+string(KindForget))
	}
	for _, e := range g.Edges {
		if e.Label == "" { // `-.->||` is a Mermaid parse error
			fmt.Fprintf(&b, "  %s -.-> %s\n", e.From, e.To)
			continue
		}
		fmt.Fprintf(&b, "  %s -.->|%s| %s\n", e.From, mermaidEscape(e.Label), e.To)
	}
	for _, c := range classes {
		fmt.Fprintf(&b, "  class %s\n", c)
	}
	for _, k := range kindOrder {
		st := k.Style()
		line := fmt.Sprintf("  classDef %s fill:%s,stroke:%s,color:#000", k, st.Fill, st.Stroke)
		if st.Dashed {
			line += ",stroke-dasharray:5 3"
		}
		b.WriteString(line + "\n")
	}
	st := KindUnchanged.Style()
	fmt.Fprintf(&b, "  classDef stub fill:%s,stroke:%s,color:#616161,stroke-dasharray:3 3\n", st.Fill, st.Stroke)
	return b.String()
}

// --- Eraser ---------------------------------------------------------------

// eraserText makes text safe inside an Eraser quoted label: Eraser
// documents no escape for '"', so it becomes a single quote.
func eraserText(s string) string {
	return strings.NewReplacer(`"`, "'", "\n", " ").Replace(s)
}

func eraserDirection(d string) string {
	switch d {
	case "RL":
		return "left"
	case "TB":
		return "down"
	case "BT":
		return "up"
	}
	return "right"
}

func eraserProps(label string, k Kind, icon string) string {
	props := []string{fmt.Sprintf(`label: "%s"`, eraserText(label))}
	if icon != "" {
		props = append(props, "icon: "+icon)
	}
	// Quoted hex — the same colour Mermaid strokes with. Eraser's named
	// colours are a fixed palette; an unknown name (e.g. "brown") silently
	// falls back to another colour.
	props = append(props, fmt.Sprintf(`color: "%s"`, k.Style().Stroke))
	return "[" + strings.Join(props, ", ") + "]"
}

// wrapperID names the Eraser container around a resource node.
func wrapperID(nodeID string) string { return "w_" + nodeID }

// Eraser renders a cloud-architecture diagram. Node names are the stable
// IDs; the reader-facing text is the `label` property.
func Eraser(g Graph, direction string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "// tfreport plan diagram (%s)\ndirection %s\n", g.View, eraserDirection(direction))

	var writeGroup func(grp Group, indent string)
	writeGroup = func(grp Group, indent string) {
		if grp.Collapsed {
			fmt.Fprintf(&b, "%s%s %s\n", indent, grp.ID, eraserProps(grp.Title(), grp.Kind, grp.Icon))
			return
		}
		fmt.Fprintf(&b, "%s%s %s {\n", indent, grp.ID, eraserProps(grp.Title(), grp.Kind, grp.Icon))
		for _, n := range grp.Nodes {
			// An icon node has no filled backdrop in Eraser, so on its own
			// it would take on its container's colour. Every resource sits
			// in its own container in its own colour — changed ones
			// coloured, unchanged ones the pale unchanged grey — carrying
			// the title; the icon inside is captioned with its type.
			fmt.Fprintf(&b, "%s  %s %s {\n", indent, wrapperID(n.ID), eraserProps(n.Title(), n.Kind, ""))
			caption := n.Type
			if caption == "" {
				caption = n.Label
			}
			fmt.Fprintf(&b, "%s    %s %s\n", indent, n.ID, eraserProps(caption, n.Kind, n.Icon))
			fmt.Fprintf(&b, "%s  }\n", indent)
		}
		for _, inner := range grp.Groups {
			writeGroup(inner, indent+"  ")
		}
		fmt.Fprintf(&b, "%s}\n", indent)
	}

	var leaving []Group
	for _, grp := range g.Groups {
		if grp.Leaving {
			leaving = append(leaving, grp)
			continue
		}
		writeGroup(grp, "")
	}
	if len(leaving) > 0 {
		fmt.Fprintf(&b, "leaving_terraform %s {\n", eraserProps(leavingTitle, KindForget, ""))
		for _, grp := range leaving {
			writeGroup(grp, "  ")
		}
		b.WriteString("}\n")
	}
	for _, e := range g.Edges {
		if e.Label == "" {
			fmt.Fprintf(&b, "%s --> %s\n", e.From, e.To)
			continue
		}
		fmt.Fprintf(&b, "%s --> %s: %s\n", e.From, e.To, eraserText(e.Label))
	}
	return b.String()
}
