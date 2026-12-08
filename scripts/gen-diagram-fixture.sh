#!/usr/bin/env bash
# gen-diagram-fixture.sh — regenerates testdata/diagram_plan.{json,txt}, the
# fixture for module-topology / diagram tests, from REAL terraform output.
#
#   1. apply testdata/diagram/base/   (fresh local state in a temp dir)
#   2. swap in testdata/diagram/change/ and re-init
#   3. plan, then `terraform show -json` and `terraform show -no-color`
#   4. normalise: generated UUIDs → stable `id-NNNN` placeholders (same map
#      for JSON and text), the plan timestamp fixed, temp paths removed,
#      relevant_attributes sorted (terraform emits that set in random order)
#   5. write an Azure variant, testdata/diagram_azure_plan.{json,txt}: the
#      same real plan with each terraform_data resource relabelled to the
#      azurerm type its name stands for (vnet → azurerm_virtual_network, …),
#      so diagrams can show module links AND Azure icons. Generating a real
#      azurerm plan would need Azure credentials.
#
# The configs use only terraform_data and terraform_remote_state (local
# backend), so no provider download and no credentials are needed.
# Requires terraform >= 1.7 (removed {} blocks) and python3.
#
# Usage: scripts/gen-diagram-fixture.sh
# Never hand-edit the generated files — change the configs and re-run.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SRC="$ROOT/testdata/diagram"
OUT_JSON="$ROOT/testdata/diagram_plan.json"
OUT_TXT="$ROOT/testdata/diagram_plan.txt"
AZ_JSON="$ROOT/testdata/diagram_azure_plan.json"
AZ_TXT="$ROOT/testdata/diagram_azure_plan.txt"

command -v terraform >/dev/null || { echo "gen-diagram-fixture: terraform not on PATH" >&2; exit 1; }
command -v python3 >/dev/null || { echo "gen-diagram-fixture: python3 not on PATH" >&2; exit 1; }
tf_version="$(terraform version -json | python3 -c 'import json,sys; print(json.load(sys.stdin)["terraform_version"])')"
python3 - "$tf_version" <<'EOF' || { echo "gen-diagram-fixture: terraform >= 1.7 required (removed {} blocks), found $tf_version" >&2; exit 1; }
import sys
major, minor = (int(x) for x in sys.argv[1].split(".")[:2])
sys.exit(0 if (major, minor) >= (1, 7) else 1)
EOF

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
export TF_IN_AUTOMATION=1 TF_INPUT=0 CHECKPOINT_DISABLE=1

tf() { terraform -chdir="$WORK" "$@"; }

echo "gen-diagram-fixture: terraform $tf_version, workdir $WORK" >&2
cp -R "$SRC/base/." "$WORK/"
tf init -no-color >/dev/null
tf apply -auto-approve -no-color >/dev/null

# Swap configuration, keep state + provider cache, re-init for new module calls.
find "$WORK" -mindepth 1 -maxdepth 1 ! -name 'terraform.tfstate' ! -name '.terraform' ! -name '.terraform.lock.hcl' -exec rm -rf {} +
cp -R "$SRC/change/." "$WORK/"
tf init -no-color >/dev/null
tf plan -no-color -out=plan.out >/dev/null
tf show -json plan.out >"$WORK/raw.json"
tf show -no-color plan.out >"$WORK/raw.txt"

python3 - "$WORK" "$OUT_JSON" "$OUT_TXT" "$AZ_JSON" "$AZ_TXT" <<'EOF'
import json, re, sys

work, out_json, out_txt, az_json, az_txt = sys.argv[1:6]
raw_json = open(f"{work}/raw.json").read()
raw_txt = open(f"{work}/raw.txt").read()

uuid_re = re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}")
mapping = {}
for m in uuid_re.finditer(raw_json + raw_txt):
    mapping.setdefault(m.group(0), f"id-{len(mapping) + 1:04d}")

def normalise(text):
    text = uuid_re.sub(lambda m: mapping[m.group(0)], text)
    return text.replace(work + "/", "").replace(work, ".")

plan = json.loads(normalise(raw_json))
plan["timestamp"] = "2000-01-01T00:00:00Z"
# Terraform emits relevant_attributes in a nondeterministic order; it is a set.
if "relevant_attributes" in plan:
    plan["relevant_attributes"].sort(key=lambda r: (r.get("resource", ""), json.dumps(r.get("attribute"))))
with open(out_json, "w") as f:
    json.dump(plan, f, indent=2)
    f.write("\n")
text = normalise(raw_txt)
with open(out_txt, "w") as f:
    f.write(text)
print(f"gen-diagram-fixture: wrote {out_json} and {out_txt} ({len(mapping)} ids normalised)", file=sys.stderr)

# ---- Azure variant: relabel terraform_data resources by name --------------
AZURE = {
    "rg": "azurerm_resource_group",
    "resource_group": "azurerm_resource_group",
    "root_marker": "azurerm_resource_group",
    "vnet": "azurerm_virtual_network",
    "gateway": "azurerm_virtual_network_gateway",
    "subnet": "azurerm_subnet",
    "nsg": "azurerm_network_security_group",
    "assoc": "azurerm_subnet_network_security_group_association",
    "peering": "azurerm_virtual_network_peering",
    "workspace": "azurerm_log_analytics_workspace",
    "imported_kv": "azurerm_key_vault",
    "imported_rt": "azurerm_route_table",
    "unused": "azurerm_storage_account",
}
addr_re = re.compile(r"\bterraform_data\.([A-Za-z0-9_]+)")
block_re = re.compile(r'resource "terraform_data" "([A-Za-z0-9_]+)"')

def az_type(name):
    if name not in AZURE:
        sys.exit(f"gen-diagram-fixture: no azurerm mapping for terraform_data.{name} — add it to AZURE")
    return AZURE[name]

def az_text(t):
    t = addr_re.sub(lambda m: f"{az_type(m.group(1))}.{m.group(1)}", t)
    return block_re.sub(lambda m: f'resource "{az_type(m.group(1))}" "{m.group(1)}"', t)

def az_walk(node):
    if isinstance(node, dict):
        out = {k: az_walk(v) for k, v in node.items()}
        if out.get("type") == "terraform_data" and "name" in out:
            out["type"] = az_type(out["name"])
            if out.get("provider_name") == "terraform.io/builtin/terraform":
                out["provider_name"] = "registry.terraform.io/hashicorp/azurerm"
        return out
    if isinstance(node, list):
        return [az_walk(v) for v in node]
    if isinstance(node, str):
        return az_text(node)
    return node

az = az_walk(plan)
az.pop("provider_schemas", None)
with open(az_json, "w") as f:
    json.dump(az, f, indent=2)
    f.write("\n")
with open(az_txt, "w") as f:
    f.write(az_text(text))
print(f"gen-diagram-fixture: wrote {az_json} and {az_txt} (Azure variant)", file=sys.stderr)
EOF
