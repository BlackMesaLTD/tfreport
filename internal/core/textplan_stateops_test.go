package core

import (
	"os"
	"sort"
	"strings"
	"testing"
)

func loadStateOpsTextPlan(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../testdata/state_ops_plan.txt")
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	return string(data)
}

func TestParseTextPlan_StateOpHeaders(t *testing.T) {
	blocks := ParseTextPlan(loadStateOpsTextPlan(t))

	tests := []struct {
		address  string
		contains []string
		excludes []string
	}{
		// Move-only: keyed under the NEW address, not the old one.
		{"module.network.azurerm_subnet.app", []string{"has moved to module.network.azurerm_subnet.app", `resource "azurerm_subnet" "app"`}, []string{"snet-identity"}},
		{`module.spoke["app"].azurerm_subnet.this`, []string{`has moved to module.spoke["app"].azurerm_subnet.this`}, []string{"vnet-app"}},
		{`module.spoke["app"].azurerm_virtual_network.this`, []string{"vnet-app"}, nil},
		// Forget.
		{"module.network.azurerm_route_table.handover", []string{"will no longer be managed by Terraform", `. resource "azurerm_route_table" "handover"`}, []string{"snet-app"}},
		// Move + update keeps the "(moved from …)" note in its own block.
		{"module.network.azurerm_network_security_group.app", []string{"will be updated in-place", "# (moved from module.network.azurerm_network_security_group.application)"}, nil},
		// Import + update keeps "(imported from …)".
		{"module.network.azurerm_virtual_network.hub", []string{`# (imported from "/subscriptions/`}, nil},
		// Move + import.
		{"module.network.azurerm_subnet.shared", []string{"will be imported", "# (moved from module.network.azurerm_subnet.common)"}, nil},
		// Existing headers still parse.
		{"module.network.azurerm_subnet.legacy", []string{"will be imported"}, nil},
		{"module.network.azurerm_public_ip.edge", []string{"will be created"}, nil},
		{"data.azurerm_client_config.current", []string{"will be read during apply"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.address, func(t *testing.T) {
			block, ok := blocks[tt.address]
			if !ok {
				keys := make([]string, 0, len(blocks))
				for k := range blocks {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				t.Fatalf("no block for %q; have %v", tt.address, keys)
			}
			for _, want := range tt.contains {
				if !strings.Contains(block, want) {
					t.Errorf("block missing %q:\n%s", want, block)
				}
			}
			for _, bad := range tt.excludes {
				if strings.Contains(block, bad) {
					t.Errorf("block leaked %q from a neighbouring resource:\n%s", bad, block)
				}
			}
		})
	}

	for _, old := range []string{
		"module.network.azurerm_subnet.application",
		"module.spoke_old.azurerm_subnet.this",
		"module.spoke_old.azurerm_virtual_network.this",
	} {
		if _, ok := blocks[old]; ok {
			t.Errorf("block keyed under pre-move address %q", old)
		}
	}
}

// Every reportable resource in the JSON fixture must get a text block.
func TestParseTextPlan_StateOpsCoverJSONFixture(t *testing.T) {
	blocks := ParseTextPlan(loadStateOpsTextPlan(t))
	for addr, rc := range loadStateOpsChanges(t) {
		if !rc.IsReportable() {
			continue
		}
		if _, ok := blocks[addr]; !ok {
			t.Errorf("reportable resource %s has no text-plan block", addr)
		}
	}
}

func TestCollapseUnchanged_KeepsStateOpMarkersAndNotes(t *testing.T) {
	blocks := ParseTextPlan(loadStateOpsTextPlan(t))
	for _, addr := range []string{
		"module.network.azurerm_network_security_group.app",
		"module.network.azurerm_virtual_network.hub",
		"module.network.azurerm_subnet.shared",
		"module.network.azurerm_subnet.app",
		"module.network.azurerm_route_table.handover",
	} {
		block := blocks[addr]
		header := strings.TrimSpace(block)
		header = strings.SplitN(header, "\n", 2)[0]
		if !strings.HasPrefix(header, "# ") {
			t.Fatalf("%s: unexpected block start %q", addr, header)
		}
		for _, keep := range []int{0, 1} {
			got := CollapseUnchanged(block, keep)
			if !strings.Contains(got, header) {
				t.Errorf("%s keep=%d: header dropped:\n%s", addr, keep, got)
			}
			for _, note := range []string{"# (moved from", "# (imported from"} {
				if strings.Contains(block, note) && !strings.Contains(got, note) {
					t.Errorf("%s keep=%d: %q note collapsed away:\n%s", addr, keep, note, got)
				}
			}
		}
	}
}

func TestMarkerAddress(t *testing.T) {
	cases := map[string]string{
		`  # a.b will be created`:                               "a.b",
		`  # a.old has moved to a.new`:                          "a.new",
		`  # m["x"].r.n will no longer be managed by Terraform`: `m["x"].r.n`,
	}
	for line, want := range cases {
		sm := markerRe.FindStringSubmatch(line)
		if sm == nil {
			t.Errorf("%q: no match", line)
			continue
		}
		if got := markerAddress(sm); got != want {
			t.Errorf("%q: address = %q, want %q", line, got, want)
		}
	}
}
