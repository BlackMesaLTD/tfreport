package formatter

import (
	"strings"
	"testing"

	"github.com/BlackMesaLTD/tfreport/internal/core"
)

var markdownTargets = []string{"markdown", "github-pr-body", "github-pr-comment", "github-step-summary"}

// The default templates show a "Terraform-only changes" section only when
// the plan has imports, moves or forgets.
func TestDefaultTemplates_StateChangesSection(t *testing.T) {
	state := loadReportWithLabel(t, "../../testdata/state_ops_plan.json", "sub-a")
	small := loadReportWithLabel(t, "../../testdata/small_plan.json", "sub-b")

	for _, target := range markdownTargets {
		t.Run(target, func(t *testing.T) {
			out, err := newFormatter(t, target).Format(state)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"Terraform-only changes", "📤 no longer managed", "whole module renamed from `module.spoke_old`", "📥 imported"} {
				if !strings.Contains(out, want) {
					t.Errorf("single: missing %q", want)
				}
			}

			out, err = newFormatter(t, target).Format(small)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out, "Terraform-only") {
				t.Errorf("single: section shown for a plan without state ops")
			}

			multi, err := newFormatter(t, target).FormatMulti([]*core.Report{state, small})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(multi, "Terraform-only changes") || !strings.Contains(multi, "| sub-a | 📤 no longer managed |") {
				t.Errorf("multi: missing section or subscription column:\n%s", multi)
			}
			if strings.Contains(multi, "| sub-b | 📤") || strings.Contains(multi, "| sub-b | ↪️") || strings.Contains(multi, "| sub-b | 📥") {
				t.Errorf("multi: sub-b has no state ops but appears in the section")
			}
		})
	}
}

// The module summary never shows an empty Actions cell for a module whose
// only changes are Terraform-only.
func TestDefaultTemplates_MoveOnlyModuleHasActions(t *testing.T) {
	state := loadReportWithLabel(t, "../../testdata/state_ops_plan.json", "sub-a")
	out, err := newFormatter(t, "github-pr-body").Format(state)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "| spoke[\"app\"] | 2 | 2 moved |") {
		t.Errorf("move-only module row:\n%s", out)
	}
}
