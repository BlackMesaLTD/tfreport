package core

import (
	"fmt"
	"strings"
)

// StateOpEmoji returns the emoji for a state operation:
// 📥 import, ↪️ move, 📤 forget.
func StateOpEmoji(op StateOp) string {
	switch op {
	case StateOpImport:
		return "\U0001F4E5"
	case StateOpMove:
		return "↪️"
	case StateOpForget:
		return "\U0001F4E4"
	}
	return ""
}

// stateOpBucket collects resources sharing one state-op sentence.
type stateOpBucket struct {
	resourceTypes []string
	resources     []string
	maxImpact     Impact
}

func (b *stateOpBucket) add(rc ResourceChange) {
	b.resourceTypes = appendUnique(b.resourceTypes, rc.ResourceType)
	b.resources = append(b.resources, ResourceDisplayLabel(rc))
	if ImpactSeverity(rc.Impact) > ImpactSeverity(b.maxImpact) {
		b.maxImpact = rc.Impact
	}
}

// summarizeStateOps produces the plain-English sentences for imports, moves
// and forgets, written for change coordinators: what happens in Terraform
// and whether anything changes in the cloud. "Pure" means the resource has
// no infrastructure action alongside the state operation; resources that are
// also updated get the shorter wording, since the update has its own sentence.
func summarizeStateOps(changes []ResourceChange, displayNames map[string]string) []KeyChange {
	type moduleMove struct{ from, to string }
	var (
		importsPure, importsMixed stateOpBucket
		movesPure, movesMixed     stateOpBucket
		forgets                   stateOpBucket
		modMoves                  = map[moduleMove]*stateOpBucket{}
		modMovePure               = map[moduleMove]bool{}
		modOrder                  []moduleMove
		allTypes                  []string
	)

	for _, rc := range changes {
		ops := rc.StateOps()
		if len(ops) == 0 {
			continue
		}
		allTypes = appendUnique(allTypes, rc.ResourceType)
		pure := rc.Action == ActionNoOp
		for _, op := range ops {
			switch op {
			case StateOpImport:
				if pure {
					importsPure.add(rc)
				} else {
					importsMixed.add(rc)
				}
			case StateOpMove:
				from, to := ModuleOfAddress(rc.PreviousAddress), ModuleOfAddress(rc.Address)
				if from != to {
					k := moduleMove{from, to}
					b, ok := modMoves[k]
					if !ok {
						b = &stateOpBucket{}
						modMoves[k] = b
						modMovePure[k] = true
						modOrder = append(modOrder, k)
					}
					b.add(rc)
					modMovePure[k] = modMovePure[k] && pure
				} else if pure {
					movesPure.add(rc)
				} else {
					movesMixed.add(rc)
				}
			case StateOpForget:
				forgets.add(rc)
			}
		}
	}
	if len(allTypes) == 0 {
		return nil
	}
	cloud := CloudName(allTypes)
	noChange := fmt.Sprintf(" (no change in %s)", cloud)

	var out []KeyChange
	emit := func(text string, impact Impact) {
		out = append(out, KeyChange{Text: text, Impact: impact})
	}
	subject := func(b stateOpBucket) string {
		names := make([]string, len(b.resourceTypes))
		for i, rt := range b.resourceTypes {
			names[i] = displayName(rt, displayNames)
		}
		if len(b.resources) == 1 {
			return fmt.Sprintf("%s %s", names[0], b.resources[0])
		}
		return fmt.Sprintf("%d %s", len(b.resources), pluralizeTypes(names, len(b.resources)))
	}

	imp := StateOpEmoji(StateOpImport)
	if len(importsPure.resources) > 0 {
		emit(fmt.Sprintf("%s Bring %s under Terraform management%s", imp, subject(importsPure), noChange), importsPure.maxImpact)
	}
	if len(importsMixed.resources) > 0 {
		emit(fmt.Sprintf("%s Bring %s under Terraform management", imp, subject(importsMixed)), importsMixed.maxImpact)
	}

	mv := StateOpEmoji(StateOpMove)
	for _, k := range modOrder {
		b := modMoves[k]
		noun := "resource"
		if len(b.resources) != 1 {
			noun = "resources"
		}
		if modMovePure[k] {
			emit(fmt.Sprintf("%s Rename module `%s` → `%s` in Terraform code only (%d %s, no change in %s)",
				mv, moduleDisplay(k.from), moduleDisplay(k.to), len(b.resources), noun, cloud), b.maxImpact)
		} else {
			emit(fmt.Sprintf("%s Rename module `%s` → `%s` in Terraform code (%d %s)",
				mv, moduleDisplay(k.from), moduleDisplay(k.to), len(b.resources), noun), b.maxImpact)
		}
	}
	if len(movesPure.resources) > 0 {
		emit(fmt.Sprintf("%s Rename %s in Terraform code only%s", mv, subject(movesPure), noChange), movesPure.maxImpact)
	}
	if len(movesMixed.resources) > 0 {
		emit(fmt.Sprintf("%s Rename %s in Terraform code", mv, subject(movesMixed)), movesMixed.maxImpact)
	}

	if len(forgets.resources) > 0 {
		pronoun := "it stays"
		if len(forgets.resources) != 1 {
			pronoun = "they stay"
		}
		emit(fmt.Sprintf("%s Stop managing %s with Terraform (%s in %s; future changes won't be tracked by this pipeline)",
			StateOpEmoji(StateOpForget), subject(forgets), pronoun, cloud), forgets.maxImpact)
	}
	return out
}

// CloudName names the cloud behind a set of resource types, from their
// provider prefix. Mixed or unknown providers read "the cloud".
func CloudName(resourceTypes []string) string {
	name := ""
	for _, rt := range resourceTypes {
		var n string
		switch strings.SplitN(rt, "_", 2)[0] {
		case "azurerm", "azuread", "azapi":
			n = "Azure"
		case "aws":
			n = "AWS"
		case "google":
			n = "Google Cloud"
		default:
			return "the cloud"
		}
		if name != "" && name != n {
			return "the cloud"
		}
		name = n
	}
	if name == "" {
		return "the cloud"
	}
	return name
}

// ModuleOfAddress returns the module path of a resource address — every
// leading `module.NAME[KEY]` step — or "" for a root-module resource.
// Instance keys may contain dots ("module.x[\"a.b\"]"), so brackets and
// quotes are honoured.
func ModuleOfAddress(addr string) string {
	end := 0
	i := 0
	for strings.HasPrefix(addr[i:], "module.") {
		j := i + len("module.")
		for j < len(addr) && addr[j] != '.' && addr[j] != '[' {
			j++
		}
		if j < len(addr) && addr[j] == '[' {
			inQuote := false
			for j < len(addr) {
				c := addr[j]
				if c == '"' && (j == 0 || addr[j-1] != '\\') {
					inQuote = !inQuote
				}
				j++
				if c == ']' && !inQuote {
					break
				}
			}
		}
		end = j
		if j >= len(addr) || addr[j] != '.' {
			break
		}
		i = j + 1
	}
	return addr[:end]
}

// moduleDisplay renders a module path for prose: "module.a.module.b" → "a.b",
// "" → "(root)".
func moduleDisplay(path string) string {
	if path == "" {
		return "(root)"
	}
	return strings.ReplaceAll(strings.TrimPrefix(path, "module."), ".module.", ".")
}
