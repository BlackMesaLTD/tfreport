package formatter

import (
	"strings"
	"testing"

	"github.com/BlackMesaLTD/tfreport/internal/core"
)

func TestRawDiagramTargets(t *testing.T) {
	r := loadReportWithLabel(t, "../../testdata/diagram_plan.json", "sub-a")
	for target, prefix := range map[string]string{"mermaid": "flowchart LR\n", "eraser": "// tfreport plan diagram (changes_only)\n"} {
		out, err := newFormatter(t, target).Format(r)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(out, prefix) || strings.Contains(out, "```") || strings.Contains(out, "<sub>") {
			t.Errorf("%s: raw output expected, got:\n%s", target, out)
		}
		other := loadReportWithLabel(t, "../../testdata/small_plan.json", "sub-b")
		multi, err := newFormatter(t, target).FormatMulti([]*core.Report{r, other})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(multi, "===== report: sub-a") || !strings.Contains(multi, "===== report: sub-b") {
			t.Errorf("%s multi: missing per-report separators:\n%s", target, multi)
		}
	}
}

func TestValidTargets_IncludeDiagrams(t *testing.T) {
	all := strings.Join(ValidTargets(), ",")
	for _, want := range []string{"eraser", "mermaid"} {
		if !strings.Contains(all, want) {
			t.Errorf("ValidTargets missing %s", want)
		}
		if _, err := Get(want); err != nil {
			t.Errorf("Get(%s): %v", want, err)
		}
	}
}
