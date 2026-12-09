#!/usr/bin/env python3
"""Regenerate the diagram scenario fixtures from REAL terraform output.

  scripts/gen_diagram_scenarios.py [SCENARIO ...]   (default: every scenario)

Layout (testdata/diagram/):
  estate/                     shared root config + nested modules; the
                              variable defaults are the baseline estate
  scenarios/<name>/
    base.tfvars   (optional)  extra vars for the baseline apply
    base/*.tf     (optional)  root files present only for the baseline apply
    change.tfvars (required)  the change being planned
    change/*.tf   (optional)  root files added for the plan (moved / removed /
                              import blocks)
    plan.json, plan.txt       GENERATED — never hand-edit

For each scenario: copy the estate to a temp dir, apply the baseline, swap
the overlays, plan the change, then `terraform show -json` / `-no-color`.
Output is normalised (generated UUIDs → stable `id-NNNN`, fixed timestamp,
temp paths removed, relevant_attributes sorted) and relabelled: every
terraform_data resource is named after the azurerm type it stands for, and
becomes that type, so diagrams show Azure icons. A name missing from AZURE
is an error.

terraform_data only — no provider download, no credentials. Needs
terraform >= 1.7 (removed {} blocks).
"""
from __future__ import annotations

import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
ESTATE = ROOT / "testdata" / "diagram" / "estate"
SCENARIOS = ROOT / "testdata" / "diagram" / "scenarios"

# terraform_data resource name → the azurerm type it stands for.
AZURE = {
    "resource_group": "azurerm_resource_group",
    "management_lock": "azurerm_management_lock",
    "role_assignment": "azurerm_role_assignment",
    "route_table": "azurerm_route_table",
    "route": "azurerm_route",
    "subnet_service_endpoint_storage_policy": "azurerm_subnet_service_endpoint_storage_policy",
    "virtual_network": "azurerm_virtual_network",
    "subnet": "azurerm_subnet",
    "subnet_network_security_group_association": "azurerm_subnet_network_security_group_association",
    "subnet_route_table_association": "azurerm_subnet_route_table_association",
    "network_security_group": "azurerm_network_security_group",
    "intra": "azurerm_network_security_rule",
    "inter": "azurerm_network_security_rule",
    "extra": "azurerm_network_security_rule",
    "spoke_to_hub": "azurerm_virtual_network_peering",
    "hub_to_spoke": "azurerm_virtual_network_peering",
    "public_ip": "azurerm_public_ip",
    "network_interface": "azurerm_network_interface",
    "linux_virtual_machine": "azurerm_linux_virtual_machine",
    "managed_disk": "azurerm_managed_disk",
    "virtual_machine_data_disk_attachment": "azurerm_virtual_machine_data_disk_attachment",
    "log_analytics_workspace": "azurerm_log_analytics_workspace",
    "monitor_diagnostic_setting": "azurerm_monitor_diagnostic_setting",
    "network_watcher_flow_log": "azurerm_network_watcher_flow_log",
    "network_ddos_protection_plan": "azurerm_network_ddos_protection_plan",
}

UUID_RE = re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}")
ADDR_RE = re.compile(r"\bterraform_data\.([A-Za-z0-9_]+)")
BLOCK_RE = re.compile(r'resource "terraform_data" "([A-Za-z0-9_]+)"')


def log(msg: str) -> None:
    sys.stderr.write(f"gen-diagram-scenarios: {msg}\n")


def tf(work: Path, *args: str) -> str:
    proc = subprocess.run(
        ["terraform", f"-chdir={work}", *args, "-no-color"],
        capture_output=True,
        text=True,
        check=False,
        env={
            **os.environ,
            "TF_IN_AUTOMATION": "1",
            "TF_INPUT": "0",
            "CHECKPOINT_DISABLE": "1",
        },
    )
    if proc.returncode != 0:
        sys.exit(
            f"gen-diagram-scenarios: terraform {' '.join(args)} failed in {work}:\n{proc.stderr}"
        )
    return proc.stdout


def az_type(name: str) -> str:
    if name not in AZURE:
        sys.exit(
            f"gen-diagram-scenarios: no azurerm mapping for terraform_data.{name} — add it to AZURE"
        )
    return AZURE[name]


def az_text(text: str) -> str:
    text = ADDR_RE.sub(lambda m: f"{az_type(m.group(1))}.{m.group(1)}", text)
    return BLOCK_RE.sub(
        lambda m: f'resource "{az_type(m.group(1))}" "{m.group(1)}"', text
    )


def az_walk(node):  # noqa: ANN001, ANN201 — arbitrary JSON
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


def copy_tf(src: Path, dst: Path) -> list[Path]:
    copied = []
    if src.is_dir():
        for f in sorted(src.glob("*.tf")):
            shutil.copy(f, dst / f.name)
            copied.append(dst / f.name)
    return copied


def generate(scenario: Path) -> None:
    change_vars = scenario / "change.tfvars"
    if not change_vars.is_file():
        sys.exit(f"gen-diagram-scenarios: {scenario.name} has no change.tfvars")
    with tempfile.TemporaryDirectory(prefix="tfreport-scenario-") as tmp:
        work = Path(tmp) / "estate"
        shutil.copytree(ESTATE, work)
        base_files = copy_tf(scenario / "base", work)
        tf(work, "init")
        apply_args = ["apply", "-auto-approve"]
        if (scenario / "base.tfvars").is_file():
            shutil.copy(scenario / "base.tfvars", work / "base.tfvars")
            apply_args.append("-var-file=base.tfvars")
        tf(work, *apply_args)

        for f in base_files:
            f.unlink()
        copy_tf(scenario / "change", work)
        shutil.copy(change_vars, work / "change.tfvars")
        tf(work, "init")
        tf(work, "plan", "-var-file=change.tfvars", "-out=plan.out")
        raw_json = tf(work, "show", "-json", "plan.out")
        raw_txt = tf(work, "show", "plan.out")

        mapping: dict[str, str] = {}
        for m in UUID_RE.finditer(raw_json + raw_txt):
            mapping.setdefault(m.group(0), f"id-{len(mapping) + 1:04d}")

        def normalise(text: str) -> str:
            text = UUID_RE.sub(lambda m: mapping[m.group(0)], text)
            return text.replace(str(work) + "/", "").replace(str(work), ".")

        plan = json.loads(normalise(raw_json))
        plan["timestamp"] = "2000-01-01T00:00:00Z"
        if "relevant_attributes" in plan:  # a set, emitted in random order
            plan["relevant_attributes"].sort(
                key=lambda r: (r.get("resource", ""), json.dumps(r.get("attribute")))
            )
        plan = az_walk(plan)
        plan.pop("provider_schemas", None)

    (scenario / "plan.json").write_text(json.dumps(plan, indent=2) + "\n")
    (scenario / "plan.txt").write_text(az_text(normalise(raw_txt)))
    log(
        f"{scenario.name}: wrote plan.json and plan.txt ({len(mapping)} ids normalised)"
    )


def main(argv: list[str]) -> int:
    if shutil.which("terraform") is None:
        sys.exit("gen-diagram-scenarios: terraform not on PATH")
    names = argv or sorted(p.name for p in SCENARIOS.iterdir() if p.is_dir())
    for name in names:
        scenario = SCENARIOS / name
        if not scenario.is_dir():
            sys.exit(f"gen-diagram-scenarios: no scenario {name!r} under {SCENARIOS}")
        generate(scenario)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
