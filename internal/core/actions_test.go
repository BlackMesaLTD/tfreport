package core

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"
)

// declaredActions parses types.go for every `X Action = "..."` constant, so
// adding an Action without a registry entry fails this test.
func declaredActions(t *testing.T) []Action {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "types.go", nil, 0)
	if err != nil {
		t.Fatalf("parsing types.go: %v", err)
	}
	var out []Action
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			if id, ok := vs.Type.(*ast.Ident); !ok || id.Name != "Action" {
				continue
			}
			for _, v := range vs.Values {
				lit, ok := v.(*ast.BasicLit)
				if !ok {
					continue
				}
				s, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatalf("unquoting %s: %v", lit.Value, err)
				}
				out = append(out, Action(s))
			}
		}
	}
	return out
}

func TestActionRegistry_Complete(t *testing.T) {
	declared := declaredActions(t)
	if len(declared) == 0 {
		t.Fatal("found no Action constants in types.go")
	}
	reg := ActionRegistry()
	if len(reg) != len(declared) {
		t.Errorf("registry has %d entries, types.go declares %d actions", len(reg), len(declared))
	}
	for _, a := range declared {
		if _, ok := LookupAction(a); !ok {
			t.Errorf("action %q declared in types.go but missing from actionRegistry", a)
		}
	}
	seen := map[Action]bool{}
	for _, info := range reg {
		if seen[info.Action] {
			t.Errorf("duplicate registry entry for %q", info.Action)
		}
		seen[info.Action] = true
	}
}

func TestActionRegistry_SeverityOrder(t *testing.T) {
	order := []Action{ActionReplace, ActionDelete, ActionUpdate, ActionCreate, ActionForget, ActionRead, ActionNoOp}
	for i := 1; i < len(order); i++ {
		if ActionSeverity(order[i-1]) <= ActionSeverity(order[i]) {
			t.Errorf("severity(%s)=%d should exceed severity(%s)=%d",
				order[i-1], ActionSeverity(order[i-1]), order[i], ActionSeverity(order[i]))
		}
	}
}

func TestActionForConfigKey(t *testing.T) {
	for _, key := range []string{"create", "update", "delete", "replace", "forget", "read"} {
		a, ok := ActionForConfigKey(key)
		if !ok || string(a) != key {
			t.Errorf("ActionForConfigKey(%q) = %q, %v", key, a, ok)
		}
	}
	for _, key := range []string{"no-op", "import", "move", ""} {
		if _, ok := ActionForConfigKey(key); ok {
			t.Errorf("ActionForConfigKey(%q) should not resolve", key)
		}
	}
}

func TestActionEmoji_FromRegistry(t *testing.T) {
	if got := ActionEmoji(ActionForget); got != "\U0001F4E4" {
		t.Errorf("ActionEmoji(forget) = %q", got)
	}
	if got := ActionEmoji(ActionNoOp); got != "" {
		t.Errorf("ActionEmoji(no-op) = %q, want empty", got)
	}
	if got := ActionEmoji(Action("bogus")); got != "" {
		t.Errorf("ActionEmoji(bogus) = %q, want empty", got)
	}
}
