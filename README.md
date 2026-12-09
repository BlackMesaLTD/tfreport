# tfreport

Transform Terraform plans into human-readable reports for CI/CD pipelines.

## Features

- **Works for any provider, any resource** — pure plan-format consumer, zero provider-specific assumptions
- **Dual input** — combine plan JSON (structured diff, classification) with plan text (native per-resource output) for the richest reports
- **Plain-English summaries** — groups changes and generates human-readable descriptions
- **Multiple output targets** — markdown, GitHub PR body, PR comment, step summary, JSON
- **Provider presets** — bundled display names + per-attribute metadata for azurerm (54 resource types)
- **Attribute-level impact** — global and per-resource-type overrides (e.g., tags = none)
- **Preset generator** — `presetgen` tool parses provider docs to generate enriched presets
- **Team config** — `.tfreport.yml` for module descriptions, attribute overrides, impact rules
- **State preservation** — checkboxes, radio selections, and free-text notes survive PR re-renders ([docs](docs/state-preservation.md))
- **Single binary** — zero runtime dependencies, installs in seconds

## Quick Start

The richest output combines the two views of a plan — the structured JSON (for classification and diffs) and the native text output (for per-resource plan blocks that reviewers recognise at a glance).

```bash
# Easiest: the bundled wrapper derives both views from a plan.out and invokes tfreport
tfreport-from-plan plan.out --target github-step-summary

# Manual equivalent: do both terraform show calls yourself
terraform show -json     plan.out > plan.show.json
terraform show -no-color plan.out > plan.show.txt
tfreport --plan-file plan.show.json --text-plan-file plan.show.txt --target github-step-summary
```

Filenames use a `.show.` infix so they don't collide with the streaming `terraform plan -json` log that some workflows also name `plan.json`. Pick whatever names you like — tfreport doesn't care, the inputs are just flags.

JSON-only modes (work fine, but step-summary / pr-comment lose their per-resource text blocks):

```bash
# Pipe plan JSON via stdin
terraform show -json plan.out | tfreport --target github-pr-body

# Canonical interchange JSON for programmatic consumers
tfreport --plan-file plan.show.json --target json
```

## Inspect a plan locally

`tfreport inspect` is a workbench over the same engine CI renders: ask
questions of a plan on your machine, from whatever you have to hand.

```bash
tfreport inspect plan.out                     # breakdown: type × action, attrs driving updates, replacements (with forced-by), creates, destroys
tfreport inspect plan.show.json plan.txt      # the two files CI has
tfreport inspect report.json                  # a prepare artifact downloaded from a run
tfreport inspect plan.out --attr tags         # every resource touching an attribute (base key or prefix)
tfreport inspect plan.out --show 'nsg["app"]' --diff-only   # one resource: per-rule diff, then the raw block with context collapsed
tfreport inspect plan.out --rules             # NSG / route-table rule delta: net-losing sets, removed-and-not-re-added names, cosmetic-only counts
tfreport inspect plan.out --type subnet --action replace --json
tfreport inspect plan.out --action move        # state operations too: import, move, forget
```

The breakdown ends with a **STATE CHANGES (Terraform-only)** section listing
moves (with their previous address), forgets and imports (with the import ID).

Parsed input is cached under `$XDG_CACHE_HOME/tfreport` (override with
`TFREPORT_CACHE_DIR`), keyed on file identity, config and binary version,
so repeated questions are instant. Colour is on for terminals and off for
pipes or `NO_COLOR`. `inspect` never parses anything the report does not
already carry — if a question cannot be answered, the fix belongs in core
so CI benefits too.

## Install

**Prebuilt binary (recommended — includes `tfreport-from-plan`):** Download the archive for your platform from the [Releases page](https://github.com/BlackMesaLTD/tfreport/releases/latest) and extract both `tfreport` and `tfreport-from-plan` into your `$PATH`.

**Via `go install` (`tfreport` only):**

```bash
go install github.com/BlackMesaLTD/tfreport/cmd/tfreport@latest
```

The `tfreport-from-plan` wrapper is a short shell script — if you go the `go install` route, copy [`scripts/tfreport-from-plan.sh`](scripts/tfreport-from-plan.sh) from this repo into your `$PATH` as well.

## Output Targets

| Target | Description |
|--------|-------------|
| `markdown` | Plain markdown with tables and key changes (default) |
| `github-pr-body` | Cross-subscription summary with deploy checkboxes |
| `github-pr-comment` | Per-module detail with diff blocks |
| `github-step-summary` | Nested collapsible sections for GitHub Actions summary |
| `json` | Structured JSON for programmatic consumption (canonical interchange format; carries a `schema_version` — `--report-file` warns when a report comes from a newer tfreport) |
| `labels` | Manifest of GitHub PR labels to reconcile (consumed by `scripts/gh_api.py --labels` or the `tfreport-labels` composite action) |
| `eraser` | Plan diagram as raw [Eraser](https://www.eraser.io) diagram code — cloud icons; see [Plan diagrams](#plan-diagrams) |
| `mermaid` | Plan diagram as raw Mermaid code (renders natively on GitHub, no icons) |

Every non-JSON target is composed from user-overridable Go templates. Filter sections, replace the template inline, or point at a file. See [docs/output-templates.md](docs/output-templates.md) for the block catalog.

### Label management

`--target labels` emits a JSON array of `{name, color, description}` entries — one per report — describing the GitHub labels that should be attached to the current PR. Label names mirror the `git-labeler.py` convention (`[ + ~ - ] <Report.Label>`); colour follows worst-severity (`-` red, `~` amber, `+` green). Terraform-only changes count as `~`: a move (`moved {}`) or import (`import {}`) with no other action, and any forget (`removed {}` with `destroy = false`). Plain no-ops contribute nothing. The description ends with the literal sentinel ` [tfreport]` that identifies the label as tfreport-managed.

```bash
# Single plan
tfreport --plan-file plan.show.json --label sub-eastus --target labels > labels.json

# Multi-report (one entry per --report-file)
tfreport --report-file sub-a.json --report-file sub-b.json --target labels > labels.json

# Apply the manifest (JIT upsert + stale-removal)
python3 scripts/gh_api.py --labels --manifest labels.json \
  --github-token "$GITHUB_TOKEN" --pr-number 123
```

Reconciliation is one pass: for every manifest entry the applier upserts the repo label (PATCH-then-POST on 404) and attaches it to the PR; any label whose description ends with ` [tfreport]` and is not in the manifest gets removed. An empty manifest is valid and removes every prior tfreport label from the PR. Labels with non-marker descriptions are left untouched — manual takeover is a strip-the-marker operation.

In CI, the `.github/action/labels` composite action wires this together:

```yaml
- uses: ./.github/action/labels
  with:
    plan-file: plan.show.json
    label: sub-eastus
    github-token: ${{ secrets.GITHUB_TOKEN }}
```

Two layers of test coverage live alongside this:
- **Offline stub**: `scripts/test_gh_api_e2e.py` runs in `make test-py`, validates the wire contract end-to-end against a stdlib `http.server` stub. No secrets, no network.
- **Live workflow**: `.github/workflows/labels-e2e.yml` runs against real GitHub on PRs that touch label-management code (paths-filtered) or via `workflow_dispatch`. Creates a unique `live-e2e-pr-<num>` label, verifies attachment + marker description, applies an empty manifest, verifies removal, and cleans up in an `always()` step.

## Plan diagrams

tfreport can draw the plan: **module calls as containers** (inner module
calls nested inside their parent), the **links
between modules** (labelled with the input that carries the value — e.g.
`rg_name` from a bootstrap module into a virtual-network module), and
**resources coloured by change** — the same vocabulary as the tables
(✅ new · ⚠️ changed in place · ❗ removed · 🔁 destroyed and recreated ·
📤 no longer managed · 📥 brought under Terraform · ↪️ renamed in Terraform
only · ⬜ unchanged). Every changed module and resource leads its title with
that emoji (`⚠️📥 key vault` = imported and changed), so the change reads
without colour; both formats use the same hex colours.

Three views:

| View | Shows |
|---|---|
| `changes_only` (default) | Modules with changes and their changed resources, plus linked unchanged modules as grey stubs for context |
| `in_context` | Every module; modules with changes open up, unchanged resources shown as grey counts |
| `overview` | One box per module and the links between them |

Two formats, one model:

- **Eraser** (primary) — [eraser.io](https://www.eraser.io) diagram code where
  every resource carries the icon of its type (`azurerm_virtual_network` →
  `azure-virtual-networks`). Icons come from the provider's built-in preset
  automatically — 39 azurerm types today — and can be added or overridden per
  type in config. The
  [`tfreport-diagram`](.github/action/diagram/action.yml) composite action
  renders it through the Eraser API — PNG as a workflow artifact and/or an
  editable Eraser file linked from the PR. The API needs a paid Eraser plan
  (about $0.20 per render).
- **Mermaid** (open-source fallback) — renders inline in PR bodies,
  comments and step summaries with no account. GitHub's Mermaid has **no
  icon support**, so nodes carry text labels.

Turn the diagram section of the default templates on, or call the block
yourself:

```yaml
output:
  diagram:
    enabled: true           # default templates draw a diagram (off by default)
    view: changes_only      # overview | in_context | changes_only
```

```bash
tfreport --plan-file plan.json --target eraser > plan.eraser          # raw Eraser code
tfreport --plan-file plan.json --target mermaid --diagram-view overview
```

Links come from the plan's `configuration` block, so diagrams need a plan
exported with `terraform show -json` and — for `--report-file` input — a
report from tfreport ≥ v0.6 (schema 3). Modules that leave Terraform
(deleted, or `removed {}`) have no configuration and are drawn in a
"Leaving Terraform" group. For an **architecture** picture (resource group →
VNet → subnet) rather than a change picture, run
[Terravision](https://github.com/patrickchugh/terravision) as a separate
CI step. Block reference: [`diagram`](docs/blocks.md#diagram).

### Trying it locally

`scripts/diagram_demo.py` draws every fixture in every view, in both
formats — the same script the Diagrams workflow runs:

```bash
go build -o tfreport ./cmd/tfreport
python3 scripts/diagram_demo.py --out out/diagrams --summary out/diagrams.md
ERASER_API_TOKEN=… python3 scripts/diagram_demo.py --format eraser --render png   # PNGs, nothing published
```

Fixtures: `testdata/diagram_azure_plan.json` (every change type) and the
scenarios under `testdata/diagram/scenarios/` — real Terraform plans of one
nested spoke estate (`testdata/diagram/estate/`), one change each: an NSG
rule edit, a subnet resize, a subnet replacement that cascades to its VMs,
a new workload, and an adopt-and-refactor (forget, move, import, delete).
Regenerate them with `scripts/gen_diagram_scenarios.py` (needs `terraform`,
no provider or credentials); never hand-edit `plan.json` / `plan.txt`.

## Example Output

```
# Terraform Plan Report

**4 resources** across 3 modules (1 create, 2 update, 1 delete)

## Key Changes

- ✅ New private endpoint: pe-web
- ❗ Removing route: legacy
- ⚠️ Tags updates across 2 subnets
- 📥 Bring 3 subnets under Terraform management (no change in Azure)
- ↪️ Rename module `spoke_old` → `spoke["app"]` in Terraform code only (2 resources, no change in Azure)
- 📤 Stop managing route table rt-legacy with Terraform (it stays in Azure; future changes won't be tracked by this pipeline)
```

Terraform-only changes (imports, moves, forgets) get their own sentences.
"No change in Azure" appears only when the resource has no other action;
the cloud is named from the provider prefix (`azurerm` → Azure, `aws` → AWS,
`google` → Google Cloud).

## Configuration

Create `.tfreport.yml` in your repo root. See [docs/configuration.md](docs/configuration.md) for the full reference.

```yaml
presets:
  - azurerm

# Global attributes — apply to ALL resource types
global_attributes:
  tags:
    impact: none
    note: "Cosmetic only"

# Per-resource-type attribute overrides
resources:
  azurerm_virtual_network:
    attributes:
      name:
        impact: critical
        note: "Forces replacement"
      address_space:
        impact: high

modules:
  virtual_network:
    description: "Managed VNet with subnets, NSGs, and route tables"

impact_defaults:
  replace: critical
  delete: high
  update: medium
  create: low
```

### Impact Resolution Order

For update actions, attribute-level impact is resolved in this priority:

1. **Resource-specific** — `resources.<type>.attributes.<attr>.impact`
2. **Global attribute** — `global_attributes.<attr>.impact`
3. **Preset force_new** — if preset marks attribute as `force_new: true`
4. **Action default** — `impact_defaults.<action>` (`forget` — a `removed {}` block with `destroy = false` — defaults to `medium`)

If ALL changed attributes resolve to an impact, the highest is used. If ANY attribute lacks an override, falls back to action default.

### Backward Compatibility

The old `attributes:` key (without `global_` prefix) still works and is treated as `global_attributes:`.

## Preset Generator

The `presetgen` tool generates enriched preset JSON from Terraform provider documentation. See [docs/presetgen.md](docs/presetgen.md) for full usage.

```bash
# Install
go install github.com/BlackMesaLTD/tfreport/cmd/presetgen@latest

# Generate from provider docs
presetgen --provider azurerm \
  --docs-dir ./terraform-provider-azurerm/website/docs/r/ \
  --existing-preset azurerm.json \
  --output enriched-azurerm.json
```

## GitHub Actions

Seven composite actions under `.github/action/`. Start with one of the two presets; reach for primitives only when composing something unusual.

### Presets (recommended — one step per journey)

| Path | When to use |
|---|---|
| `action/report-plan` | Single Terraform plan → rendered + sent to GitHub |
| `action/report-matrix` | Multi-subscription matrix → download artifacts, aggregate, sent to GitHub |

### Primitives (mix-and-match for unusual flows)

| Path | Stage | Job |
|---|---|---|
| `action` | render | Render a single plan to a file / step output |
| `action/prepare` | upload | Per-sub matrix leg — export report JSON + upload as an artifact |
| `action/download` | download | Download artifacts by pattern + emit an inventory (`count`, `reports`) |
| `action/aggregate` | render | Combine N local report JSONs into one rendered output |
| `action/send` | send | Write a rendered snippet to step summary / PR body / sticky PR comment |

The pipeline shape:

```
Single plan:    render → send
Matrix:         prepare (per sub) → download → aggregate → send
```

Presets and primitives are each self-contained — no composite action references any sibling composite. Shared shell/python logic (binary install, custom-input parsing, the send logic) lives in `scripts/`. Pinning `@vX.Y.Z` on an outer action is the only version coordination needed.

### Single plan — `report-plan` preset

```yaml
- uses: hashicorp/setup-terraform@v3
- run: terraform plan -out=plan.out
- uses: BlackMesaLTD/tfreport/.github/action/report-plan@v0
  with:
    plan: plan.out
    target: github-pr-body
    pr-body-marker: TFREPORT
    github-token: ${{ secrets.GITHUB_TOKEN }}
```

Variants: pass `plan-file` (+ optional `text-plan-file`) instead of `plan` if you have the plan derivations already. Add `step-summary: 'true'` and `pr-comment-marker: TFREPORT` in any combination to hit multiple destinations from one call.

### Multi-subscription matrix — `prepare` + `report-matrix` preset

**Inside the plan matrix** (one step per leg) — `tfreport-prepare` exports a per-sub report JSON and uploads it as an artifact:

```yaml
- uses: BlackMesaLTD/tfreport/.github/action/prepare@v0
  with:
    plan-file: ./subscriptions/${{ matrix.subscription }}/plan.show.json
    text-plan-file: ./subscriptions/${{ matrix.subscription }}/plan.show.txt
    label: ${{ matrix.subscription }}
    config: .tfreport.yml
    # Optional: attach per-sub metadata that downstream templates can read
    # as {{ $r.Custom.<key> }} (e.g. subscription GUID, plan-workflow run ID).
    custom: |
      sub_id: ${{ matrix.ID }}
      run_id: ${{ github.run_id }}
```

Default artifact name is `tfreport-<label>` (override with `artifact-name`).

**In a downstream job** — one step does the rest:

```yaml
- uses: BlackMesaLTD/tfreport/.github/action/report-matrix@v0
  with:
    target: github-pr-body
    config: .tfreport.yml
    pr-body-marker: TFREPORT
    github-token: ${{ secrets.GITHUB_TOKEN }}
```

`artifact-pattern` defaults to `tfreport-*` matching what `prepare` uploads. Empty-state is handled automatically — if zero matching artifacts exist, the preset writes its `empty-message` default (`_No infrastructure changes detected in this PR._`, overridable) and still sends it.

### Per-leg step summary in a matrix workflow

When you want a per-subscription step summary AND a per-subscription report JSON for the downstream PR aggregation, pair `prepare` with `report-plan` inside each matrix leg. This is the migration target for legacy script-driven step summaries (`terraform show -no-color … | tf2diff | tf2mdsummary >> $GITHUB_STEP_SUMMARY` and friends).

```yaml
- uses: BlackMesaLTD/tfreport/.github/action/prepare@v0
  with:
    plan-file: ./subscriptions/${{ matrix.subscription }}/plan.show.json
    text-plan-file: ./subscriptions/${{ matrix.subscription }}/plan.txt
    label: ${{ matrix.subscription }}
    config: .tfreport.yml
    custom: |
      sub_id: ${{ matrix.ID }}

- uses: BlackMesaLTD/tfreport/.github/action/report-plan@v0
  with:
    plan-file: ./subscriptions/${{ matrix.subscription }}/plan.show.json
    text-plan-file: ./subscriptions/${{ matrix.subscription }}/plan.txt
    label: ${{ matrix.subscription }}
    config: .tfreport.yml
    target: github-step-summary
    step-summary: 'true'
    custom: |
      sub_id: ${{ matrix.ID }}
```

Both steps source `scripts/install-tfreport.sh`; from v0.3.1 the script short-circuits when the binary is already on disk so the second invocation re-uses the first install. Override `output.targets.github-step-summary.template` in `.tfreport.yml` for a project-specific layout — per-resource collapsibles, single big diff block, custom emoji legend, etc.

### `send` — destinations in detail

Three optional destinations; any combination in a single call. Every preset exposes these inputs; so does `send` directly for power users with pre-rendered markdown.

| Input | Effect |
|---|---|
| `step-summary: 'true'` | Appends to `$GITHUB_STEP_SUMMARY`. No token needed. |
| `pr-body-marker: FOO` | Splices between `<!-- BEGIN_FOO -->` and `<!-- END_FOO -->` in the PR description. Appends the markers at the end if absent. Needs `github-token`. |
| `pr-comment-marker: BAR` | Upserts a sticky PR comment identified by `<!-- BAR -->` at the start of the comment body. Creates on first run, edits the same comment thereafter. Needs `github-token`. |

PR number is auto-derived from `$GITHUB_EVENT_PATH` (both `pull_request` and `issue` events). Override with `pr-number` for unusual cases. Outside PR context, PR destinations log a warning and skip — non-fatal.

Job permissions needed for PR destinations: `pull-requests: write`.

### Large renders

Step output `report` is capped at ~1 MB by GitHub. `output-file` is always canonical — prefer it for step-summary renders across many subs. Presets always write to a temp file internally so `send` never hits the cap regardless.

### Bare shell equivalent

Skip the composite action entirely and shell out:

```yaml
- name: Generate report
  run: |
    terraform show -json     plan.out > plan.show.json
    terraform show -no-color plan.out > plan.show.txt
    tfreport --plan-file plan.show.json --text-plan-file plan.show.txt \
             --target github-step-summary >> $GITHUB_STEP_SUMMARY
```

## CLI Reference

```
tfreport [flags]

Flags:
  -t, --target string            output target (default "markdown")
  -f, --plan-file string         read plan JSON from file instead of stdin
      --text-plan-file string    path to terraform text plan output (from `terraform show -no-color plan.out`)
      --report-file strings      read previously exported tfreport JSON (repeatable for multi-report aggregation)
      --label string             subscription/environment label (stored in JSON export)
      --custom key=value         arbitrary metadata stored on the report (repeatable).
                                 Accessible in templates as {{ $r.Custom.<key> }} and survives JSON round-trip.
      --previous-body-file path  previously-rendered body (e.g. fetched PR body).
                                 When set, preserve regions carry prior content forward.
                                 Use `-` for stdin. See docs/state-preservation.md.
  -c, --config string            path to .tfreport.yml config file
      --diagram-view string      plan diagram view for this run: overview, in_context or changes_only
      --include-noop             keep plain no-ops (resources with nothing to change); excluded by default
      --changed-only             deprecated: no-op exclusion is now the default; accepted, does nothing, warns
  -q, --quiet                    suppress non-essential output (the stderr summary line)
  -v, --version                  version for tfreport
  -h, --help                     help for tfreport
```

**Plain no-ops are excluded by default** — resources Terraform will leave
untouched never appear in reports or counts. Imports, moves, forgets and
data-source reads are always kept. `--include-noop` brings plain no-ops
back; `--report-file` input is filtered the same way, so reports exported
by older tfreport versions render with the same totals. The composite
actions take `include-noop: true`; their `changed-only` input is deprecated
(`true` does nothing, `false` maps to `include-noop: true`).

When building from a plan, tfreport writes one summary line to stderr —
reportable resources, plain no-ops, and Terraform-only changes — plus a
warning if `--text-plan-file` was given but some reportable resources got no
text block, or if `impact_defaults` has an unknown key:

```
tfreport: 11 reportable resource(s), 1 plain no-op(s) excluded; Terraform-only: 4 import, 5 move, 2 forget
```

The `tfreport-from-plan` wrapper takes a terraform binary plan file and forwards remaining flags:

```
tfreport-from-plan <plan.out> [tfreport flags...]

Environment:
  TFREPORT_TERRAFORM_BIN   path to the terraform binary (default: terraform on PATH)
  TFREPORT_BIN             path to the tfreport binary  (default: tfreport on PATH)
```

```
presetgen [flags]

Flags:
      --provider string          provider name prefix, e.g. azurerm (required)
      --docs-dir string          path to provider docs/r/ directory (required)
  -o, --output string            output path for generated preset JSON (required)
      --schema-file string       terraform providers schema -json output (optional)
      --existing-preset string   merge with existing preset JSON (optional)
      --resources string         comma-separated resource types to include (optional)
      --version string           provider version string for the preset (optional)
```

## Architecture

```
terraform show -json     plan.out  ──┐
terraform show -no-color plan.out  ──┤
                                     ▼
                       ┌─────────────────────────────────┐
                       │ Core Engine                     │
                       │  Parser → Differ → Grouper      │
                       │  → Classifier → Summarizer      │
                       │  → Report (+ text plan blocks)  │
                       └───────────────┬─────────────────┘
                                       │
                          ┌────────────┼────────────┐
                          ▼            ▼            ▼
                       Provider    Team Config   Output
                       Presets     .tfreport.yml Formatters
                       (azurerm)   global_attrs   (5 targets)
                                   resources
```

The structured JSON powers grouping, diffing, classification, and summaries.
The text plan supplies the native per-resource blocks that reviewers recognise from their terminal — only rendered by `github-step-summary` and `github-pr-comment` targets, and only when a text plan is supplied.

## License

Apache 2.0
