# Output Templates

tfreport composes output via user-overridable Go `text/template`s. Every
markdown-flavor target (`markdown`, `github-pr-body`, `github-pr-comment`,
`github-step-summary`) ships a default template that you can customize by:

1. **Filtering sections** — keep/drop named blocks from the default template
   (no template knowledge required).
2. **Replacing the template inline** or **pointing at a file**.
3. **Dropping to raw data** for fully custom output via the exposed report
   struct + Sprig functions.

The `json` target is the canonical interchange format and is not
customizable.

> **Looking for ready-made templates?** See
> [docs/template-recipes.md](template-recipes.md) for eight curated
> recipes organized by persona (SRE, architect, newbie, power user) and
> scenario (greenfield, import, surgical change, fleet bump).
>
> **Designing templates for your team?** See
> [docs/template-design-guide.md](template-design-guide.md) for the
> repeatable five-step design loop and the gap roadmap.
>
> **Looking for the authoritative block reference?** See
> [docs/blocks.md](blocks.md) — auto-generated from `Block.Doc()`
> metadata via `make docs`. Lists every registered block's args, columns
> (where applicable), and example renderings. The sections below in
> this file are the narrative companion; blocks.md is the truth.

---

## Table of Contents

- [Three composition tiers](#three-composition-tiers)
- [Block reference (with examples)](#block-reference)
  - [`title`](#title) · [`plan_counts`](#plan_counts) · [`key_changes`](#key_changes) · [`summary_table`](#summary_table)
  - [`module_details`](#module_details) · [`instance_detail`](#instance_detail) · [`text_plan`](#text_plan)
  - [`changed_resources_table`](#changed_resources_table) · [`deploy_checklist`](#deploy_checklist) · [`footer`](#footer)
  - [`risk_histogram`](#risk_histogram) · [`diff_groups`](#diff_groups) · [`fleet_homogeneity`](#fleet_homogeneity) · [`glossary`](#glossary)
  - [`state_changes`](#state_changes) (imports, moves, forgets) · [`diagram`](#diagram) (plan diagrams)
- [Template helpers](#template-helpers) (`action_count`, `import_count`, `state_op_count`, `worst_action`, `count_where` / `resources`, `sample`, `impact_is`, `action_is`)
- [`where` expressions (`self` fields)](#where-expressions)
- [Raw data (`.Report`, `.Reports`)](#raw-data-escape-hatch)
- [Sprig functions](#sprig-functions)
- [`{{ include "path" }}`](#include-path)
- [Configuring a target](#configuring-a-target)
- [Worked examples](#worked-examples)
- [Default templates (reference)](#default-templates-reference)
- [Template design constraints](#template-design-constraints)

---

## Three Composition Tiers

### Tier 1 — Pre-rendered properties

Zero-arg template variables. Target-grammar aware (e.g. `.Title` renders
differently for step-summary vs markdown).

| Variable                 | Block name           | What you get                                         |
|--------------------------|----------------------|------------------------------------------------------|
| `{{ .Title }}`           | `title`              | Plan title header                                    |
| `{{ .PlanCounts }}`      | `plan_counts`        | "Plan: 2 to add, 3 to change, 1 to destroy."         |
| `{{ .KeyChanges }}`      | `key_changes`        | Plain-English summary bullets                        |
| `{{ .SummaryTable }}`    | `summary_table`      | Resource-count table (module/module_type/subscription) |
| `{{ .DeployChecklist }}` | `deploy_checklist`   | `- [ ] **label** (impact)` checkboxes (multi-report) |
| `{{ .CrossSubTable }}`   | `summary_table`      | Per-subscription table (multi-report only)           |
| `{{ .Footer }}`          | `footer`             | Credit + data-source read count                      |

### Tier 2 — Parameterized functions

Template functions with `key=value` arguments (space-separated in Go
template syntax). Use these when you want the same block rendered
differently than the property form.

### Tier 3 — Raw-data escape hatch

`{{ .Target }}`, `{{ .Report }}`, `{{ .Reports }}` expose the underlying
`core.Report` struct for fully custom output — see
[Raw data escape hatch](#raw-data-escape-hatch).

---

## Block Reference

Every example below shows: **template input** → **rendered output** (run
against `testdata/small_plan.json`, which has 1 create, 2 update, 1 delete).

### `title`

Target-aware plan header.

**Template:**
```tmpl
{{ .Title }}
```

**Rendered per target:**

| Target              | Output                                              |
|---------------------|-----------------------------------------------------|
| `markdown`          | `# Terraform Plan Report`                            |
| `github-pr-body`    | `## Infrastructure Change Summary`                   |
| `github-pr-comment` | `### Terraform Plan — 4 resources`                   |
| `github-step-summary` | `### ❗ Terraform Plan detected changes to infrastructure.` |

Multi-report: pr-comment header becomes `### Terraform Plan — 2 subscriptions, 8 resources`.

**No arguments.**

---

### `plan_counts`

Terraform-style verb summary.

**Template:**
```tmpl
{{ .PlanCounts }}
```

**Rendered:**
```
Plan: 1 to add, 2 to change, 1 to destroy. Terraform-only: 2 to import, 3 to rename/move, 1 to stop managing.
```

The `Terraform-only:` sentence appears only when the plan imports, moves or
forgets something. Terraform's own `Plan:` line leaves moves out entirely,
so this is where reviewers see them. A plan with only Terraform-only changes
renders just that sentence; an empty plan renders `No changes detected.` —
so you don't need `{{ if }}` guards in your template.

| Arg | Type | Default | Meaning |
|---|---|---|---|
| `report` | `*core.Report` | current | Report to count (pass `$r` inside `range .Reports`) |
| `include_state_ops` | bool | `true` | `false` drops the `Terraform-only:` sentence |
| `include_imports` | bool | — | Deprecated, ignored (imports are in the `Terraform-only:` sentence) |

---

### `key_changes`

Plain-English summary bullets. Prepends a `## Key Changes` header on the
`markdown` target and `**Key changes:**` on `github-pr-body`. Otherwise
emits just the bullets (you supply the context).

**Template (property form):**
```tmpl
{{ .KeyChanges }}
```

**Rendered (markdown target):**
```
## Key Changes

- ✅ New private endpoint: pe-web
- ❗ Removing route: legacy-route
- ⚠️ Tags updates across 2 subnets
```

**Parameterized form — cap to the top N:**
```tmpl
{{ key_changes "max" 2 }}
```
→
```
## Key Changes

- ✅ New private endpoint: pe-web
- ❗ Removing route: legacy-route
- _... 1 more changes_
```

| Arg   | Type  | Default | Meaning                              |
|-------|-------|---------|--------------------------------------|
| `max` | int   | `0`     | Maximum bullets (`0` = unlimited). Adds a `... N more changes` tail when truncating. |

---

### `summary_table`

Top-level resource-count table. Three groupings:

#### `group="module"` — flat per-module rows

**Template:**
```tmpl
{{ summary_table "group" "module" }}
```
→
```
| Module | Resources | Actions |
|--------|-----------|---------|
| privatelink | 1 | 1 create |
| routes | 1 | 1 delete |
| virtual_network | 2 | 2 update |
```

#### `group="module_type"` — two-level (module source type → instances)

Used by `github-step-summary`. Requires `Report.ModuleSources` (populated
from the plan's `configuration.root_module.module_calls`).

**Template:**
```tmpl
{{ summary_table "group" "module_type" }}
```
→
```
| Module Type | Instances | Resources | Actions |
|-------------|-----------|-----------|--------|
| routes | 1 | 1 | ❗ 1 delete |
| virtual_network | 1 | 2 | ⚠️ 2 update |
| privatelink | 1 | 1 | ✅ 1 create |
```

Rows are sorted by severity (destructive first), then alphabetical.

If `.tfreport.yml` provides `module_descriptions_file`, a `Description`
column is inserted automatically.

#### `group="subscription"` — per-report rows (multi-report only)

**Template:**
```tmpl
{{ summary_table "group" "subscription" }}
```
→ (multi-report, pr-body grammar)
```
| Subscription | Resources | Impact | Actions |
|--------------|-----------|--------|---------|
| prod-east | 4 | ❗ high | 1 create, 2 update, 1 delete |
| prod-west | 4 | ❗ high | 1 create, 2 update, 1 delete |
```

The `github-pr-comment` target uses a more compact variant:
```
| Subscription | Impact | Add | Update | Delete | Replace |
```

| Arg          | Type   | Default (target-dependent) | Meaning                       |
|--------------|--------|-----------------------------|-------------------------------|
| `group`      | string | `subscription` when multi; `module_type` for step-summary with sources; else `module` | `module` · `module_type` · `subscription` · `action` · `resource_type` |
| `hide_empty` | bool   | `false`                     | Drop rows with zero non-read resources |
| `max`        | int    | `0`                         | Cap rows; `0` = unlimited. Appends `_... N more …_`. `action` grouping ignores this. |

#### `group="action"` — action breakdown

```tmpl
{{ summary_table "group" "action" }}
```
→
```
| Action | Count | Impact |
|--------|-------|--------|
| ✅ create | 1 | 🟢 low |
| ⚠️ update | 2 | 🟡 medium |
| ❗ delete | 1 | 🔴 high |
| ❗ replace | 0 | — |
| ♻️ read | 0 | — |
```

#### `group="resource_type"` — aggregated across modules

```tmpl
{{ summary_table "group" "resource_type" }}
```
→
```
| Resource Type | Count | Actions |
|---------------|-------|---------|
| route (`azurerm_route`) | 1 | ❗ 1 delete |
| subnet (`azurerm_subnet`) | 2 | ⚠️ 2 update |
```

---

### `module_details`

Per-module section — the "what changed in this module" section used by the
flat targets (`markdown`, `github-pr-body`) and the diff-block variant for
`github-pr-comment`.

#### Per-module resource table (default)

**Template:**
```tmpl
{{ module_details }}
```
→ (markdown target)
```
### ✅ **privatelink** (1 resources: 1 create)

| Resource | Action | Changed Attributes |
|----------|--------|--------------------|
| `azurerm_private_endpoint.web` | ✅ create | location, name, tags |


### ❗ **routes** (1 resources: 1 delete)

| Resource | Action | Changed Attributes |
|----------|--------|--------------------|
| `azurerm_route.legacy` | ❗ delete | address_prefix, name, next_hop_type |
```

On `github-pr-body`, each module is wrapped in a `<details>` collapsible.

#### `per_resource=true` — diff-block (pr-comment default)

**Template:**
```tmpl
{{ module_details "per_resource" "true" }}
```
→
```
<details><summary>✅ **privatelink** (1 resources: 1 create)</summary>

```diff
+ azurerm_private_endpoint: pe-web [location, name, tags]
```

</details>
```

| Arg            | Type | Default (target-dependent) | Meaning                                                   |
|----------------|------|-----------------------------|-----------------------------------------------------------|
| `per_resource` | bool | `true` for `github-pr-comment`, `false` elsewhere | Emit a `\`\`\`diff` block instead of the full resource table |

---

### `instance_detail`

Per-module-instance collapsibles — the workhorse of `github-step-summary`.
Each top-level module instance becomes a `<details>` section with an
optional changed-resources impact table, text-plan (if supplied via
`--text-plan-file`) or synthetic diff fallback.

**Template:**
```tmpl
{{ instance_detail }}
```
→
```
<details><summary>❗ routes — Terraform Plan (1 delete)</summary>

**Changed resources:**

| Resource | Name | Changed | Impact |
|----------|------|---------|--------|
| route | legacy-route | `address_prefix`, `name`, `next_hop_type` | 🔴 high |

```diff
- route: legacy-route
```

</details>
```

**Show only the diff block, skip the impact table:**
```tmpl
{{ instance_detail "show" "diff" }}
```

**Nest sub-modules as their own dropdowns:**
```tmpl
{{ instance_detail "group_submodules" "true" }}
```
(useful when an instance includes many sub-modules and you want per-submodule grouping)

| Arg                | Type   | Default                           | Meaning                                 |
|--------------------|--------|-----------------------------------|-----------------------------------------|
| `show`             | csv    | `impact_table,diff`               | Which inner sections to include         |
| `group_submodules` | bool   | inherits `output.group_submodules` | Nest sub-modules as dropdowns           |
| `max`              | int    | inherits `output.max_resources_in_summary` (fallback 50) | Cap instances shown. `0` = unlimited. |

Instance ordering: descending impact, then alphabetical. Capped by
`output.max_resources_in_summary` (default 50); overflow renders as
`_... N more instances_`.

---

### `text_plan`

Native terraform plan text blocks, budget-aware. Only produces output when
you passed `--text-plan-file plan.txt` to tfreport (or the report was loaded
from a JSON with `text_plan_blocks` populated).

Blocks are keyed by resource address. Moves (`# OLD has moved to NEW`) are
keyed under the **new** address, matching the plan JSON; forgets
(`# X will no longer be managed by Terraform`) and imports
(`# X will be imported`) get their own blocks too.

**Template:**
```tmpl
{{ text_plan }}
```
→
````
```diff
  # module.virtual_network.azurerm_subnet.app will be updated in-place
  ~ resource "azurerm_subnet" "app" {
        name                  = "app-subnet"
      ~ tags                  = {
          - "BusinessUnit" = "DTS" -> null
            ...
        }
    }
```
````

**Filter to specific addresses:**
```tmpl
{{ text_plan "addresses" "module.virtual_network.azurerm_subnet.app,module.routes.azurerm_route.legacy" }}
```

**Change the fence:**
```tmpl
{{ text_plan "fence" "hcl" }}
```
produces an ```` ```hcl ```` block with Terraform syntax highlighting
instead of the diff-format green/red.

**Budget behavior:** consumes bytes from `output.step_summary_max_kb` (default
800 KB). Once the budget is exhausted, subsequent calls return empty
string. When a single call would exceed the remaining budget, the block is
truncated at the last newline boundary with a `# ... truncated (output
size limit)` marker appended.

| Arg         | Type   | Default                       | Meaning                                     |
|-------------|--------|-------------------------------|---------------------------------------------|
| `addresses` | csv    | empty (all blocks)            | Restrict to these resource addresses        |
| `fence`     | string | inherits `output.code_format` | `diff` / `hcl` / `plain`                    |

---

### `changed_resources_table`

Per-resource impact table — the `| Resource | Name | Changed | Impact |`
table used inside instance dropdowns. Notes from `.tfreport.yml` resource
or global attribute entries appear inline in the Impact column.

**Template:**
```tmpl
{{ changed_resources_table }}
```
→
```
**Changed resources:**

| Resource | Name | Changed | Impact |
|----------|------|---------|--------|
| subnet | app-subnet | `tags` | 🟡 medium — _Cosmetic only_ |
| route | legacy-route | `address_prefix`, `name` | 🔴 high |
```

**Include create + read rows too:**
```tmpl
{{ changed_resources_table "actions" "all" }}
```

**Just deletes/replaces (the high-impact stuff):**
```tmpl
{{ changed_resources_table "actions" "delete,replace" }}
```

**Everything that was renamed, with where it came from:**
```tmpl
{{ changed_resources_table "actions" "all" "state_op" "move" "columns" "name,action,previous_address,changed" }}
```

| Arg        | Type   | Default                 | Meaning                                              |
|------------|--------|-------------------------|------------------------------------------------------|
| `actions`  | csv    | `update,delete,replace` | Filter rows by action; `all` is every action, including Terraform-only rows (move / import with no other action). Plain no-ops are never listed. |
| `state_op` | csv    | —                       | Keep rows carrying any of `import`, `move`, `forget`. |
| `max`      | int    | `0`                     | Cap rows; `0` = unlimited. Appends `_... N more resources_`. |

Terraform-only columns: `state_op` (`📤 no longer managed`, `↪️ moved`,
`📥 imported`), `previous_address` (moved from), `import_id`. A resource
whose only change is Terraform-only shows that change in the `action` and
`changed` columns (`↪️ moved` / `moved`) instead of `no-op` / `—`.

---

### `deploy_checklist`

Multi-report GitHub-style checkboxes — one task per subscription.

**Template:**
```tmpl
{{ .DeployChecklist }}
```
→ (two subscriptions)
```
### Deploy Checklist
- [ ] **prod-east** (high) — 1 create, 2 update, 1 delete
- [ ] **prod-west** (medium) — 3 update
```

Meaningful only in multi-report mode. Single-report renders a one-item list.

**No arguments.**

---

### `footer`

Credit line and optional data-source read count. Empty when there's nothing
to announce (no reads, markdown target).

**Template:**
```tmpl
{{ .Footer }}
```
→ (on github-pr-body with 3 data-source reads)
```
<sub>♻️ 3 data source reads not shown</sub>
<sub>Generated by tfreport</sub>
```

Markdown target emits only the read-count footnote (no credit line).

**No arguments.**

---

### `risk_histogram`

Impact distribution across every resource in scope.

**Template:**
```tmpl
{{ risk_histogram }}
```
→
```
| Impact | Count | Bar |
|--------|-------|-----|
| 🔴 critical | 0 |  |
| 🔴 high | 1 | █ |
| 🟡 medium | 2 | ██ |
| 🟢 low | 1 | █ |
```

**Inline style** (single line):
```tmpl
{{ risk_histogram "style" "inline" }}
```
→ `🔴 0 · 🔴 1 · 🟡 2 · 🟢 1`

| Arg            | Values                   | Default  |
|----------------|--------------------------|----------|
| `style`        | `bar`, `table`, `inline` | `bar`    |
| `include_none` | `true`, `false`          | `false`  |
| `max_bar`      | int                      | `40`     |

---

### `diff_groups`

Deduplicates resources by change fingerprint. "50 NSGs all changing
`tags` identically" collapses into one row with count 50; genuinely
distinct changes remain individually listed.

**Template:**
```tmpl
{{ diff_groups }}
```
→
```
**Deduplicated changes:**

| Pattern | Count | Sample |
|---------|-------|--------|
| ⚠️ update [tags] | 2 | `module.virtual_network.azurerm_subnet.app` |

_1 resource with unique changes:_

- ❗ `module.routes.azurerm_route.legacy` [address_prefix, name, next_hop_type]
```

| Arg         | Type   | Default                   | Meaning                                                |
|-------------|--------|---------------------------|--------------------------------------------------------|
| `threshold` | int    | `2`                       | Only collapse groups with >= threshold members         |
| `actions`   | csv    | `update,delete,replace`   | Which actions participate (imports/reads usually skip) |

**Fingerprint:** sha1(action + sorted attribute keys + per-attribute
before/after JSON). Slice order matters (see design guide caveat).

---

### `fleet_homogeneity`

Multi-report-only. Answers "are all these reports identical?" When yes:
one unified summary + labels. When no: majority pattern + outlier list.

**Template:**
```tmpl
{{ fleet_homogeneity }}
```

**Homogeneous (default `summary` style):**
```
✅ **Fleet uniform** — all 12 subscriptions show identical changes:

- ✅ New private endpoint: pe-web
- ⚠️ Tags updates across 2 subnets

<sub>Applies to: sub-a, sub-b, sub-c, sub-d, sub-e, sub-f, sub-g, sub-h (+ 4 more)</sub>
```

**Divergent:**
```
⚠️ **Fleet divergent** — 1 of 3 subscriptions differ from the majority pattern.

**Majority (2 subs):** 1 create, 2 update, 1 delete

**Outliers:**
- **sub-c** — 4 create, 6 update, 2 delete
```

| Arg           | Values                          | Default       |
|---------------|---------------------------------|---------------|
| `style`       | `summary`, `banner`, `table`    | `summary`     |
| `fingerprint` | `key_changes`, `action_counts`  | `key_changes` |

Single-report mode: returns empty string.

---

### `state_changes`

Lists Terraform-only changes — what Terraform tracks changes, the
infrastructure does not:

- 📤 **no longer managed** — `removed {}` with `lifecycle { destroy = false }`; the resource stays in the cloud
- ↪️ **moved** — `moved {}`; renamed in Terraform code only
- 📥 **imported** — `import {}`; an existing resource comes under Terraform management

Rows run forget → move → import. A move of two or more resources between
the same two modules is rolled up into one row. Renders nothing when the
plan has no Terraform-only changes, so it is safe to include unconditionally.

**Template:**
```tmpl
{{ state_changes }}
```
→
```
| Change | Resource | Detail |
|---|---|---|
| 📤 no longer managed | `module.net.azurerm_route_table.legacy` | Terraform stops managing it; it stays in Azure |
| ↪️ moved | `module.spoke["app"]` (2 resources) | whole module renamed from `module.spoke_old` |
| ↪️ moved | `module.net.azurerm_subnet.app` | renamed from `module.net.azurerm_subnet.application` |
| 📥 imported | `module.net.azurerm_subnet.legacy` | existing `/subscriptions/…/subnets/snet-legacy` |
```

| Arg | Type | Default | Meaning |
|---|---|---|---|
| `kinds` | csv | `forget,move,import` | Which operations to list |
| `format` | string | `table` | `table` or `list` |
| `columns` | csv | `change,address,detail` | Also: `resource_type`, `name`, `module`, `subscription` (multi-report) |
| `rollup` | bool | `true` | Roll a whole-module move into one row |
| `max` | int | `0` | Cap rows; appends `_… and N more_` |

For imports alone with the legacy columns, `imports_list` still works.

---

### `diagram`

Plan diagram: module calls as containers, links between modules labelled
with the input that carries the value, resources coloured by change.
Built from the report's module topology (plan JSON `configuration`), so it
needs a plan from `terraform show -json` — and, for `--report-file` input, a
report from tfreport ≥ v0.6 (schema 3). Older reports draw changes only, with
a note.

**Template:**
```tmpl
{{ diagram }}                                   {{/* changes_only, Mermaid */}}
{{ diagram "view" "overview" }}
{{ diagram "view" "in_context" "format" "eraser" }}
{{ range $r := .Reports }}{{ diagram "report" $r }}{{ end }}
```
→ (`changes_only`, abbreviated)
````
```mermaid
flowchart LR
  subgraph m_module_vnet_824ad2["vnet"]
    n_…["terraform data gateway"]:::replace
    n_…["subnets · terraform data subnet #35;2"]:::create
  end
  m_module_monitor_ed04b5["monitor"]:::stub
  m_module_vnet_824ad2 -.->|vnet_id| m_module_monitor_ed04b5
  …
```

<sub>🔁 destroyed and recreated · ✅ new · ⬜ unchanged · arrows = Terraform inputs between modules, not network connections</sub>
````

| Arg | Type | Default | Meaning |
|---|---|---|---|
| `view` | string | `output.diagram.view` → `changes_only` | `overview`, `in_context`, `changes_only` |
| `format` | string | `output.diagram.format` → `mermaid` | `mermaid` (inline on GitHub, no icons) or `eraser` (cloud icons; paste into eraser.io or render with the `tfreport-diagram` action) |
| `direction` | string | `LR` | `LR`, `RL`, `TB`, `BT` |
| `group_same_type_above` | int | `3` | More same-type, same-change resources in a module than this become one node (`352 security rules`) |
| `neighbors` | bool | `true` | `changes_only`: draw linked unchanged modules as grey stubs |
| `imports` | string | `grouped` | `grouped`, `each`, `hidden` |
| `report` | `*core.Report` | current | Pass `$r` inside `range .Reports` |
| `legend` / `fence` | bool | `true` | Legend line; markdown code fence |
| `auto` | bool | `false` | Render only when `output.diagram.enabled` (used by the default templates) |
| `max_chars` / `max_edges` | int | `45000` / `450` | Per-diagram caps (Mermaid's limits: 50,000 / 500) |

**Reading the diagram.** Fill colour is the infrastructure change, and
every changed node and module leads its title with that change's emoji; a
Terraform-only change on top of it follows as a badge (`⚠️📥 key vault` =
updated and imported). A module takes the colour and emoji of its worst
change; unchanged ones carry no emoji. Mermaid and Eraser use the same hex
colours. Inner module calls are containers inside their parent (`vnet` ⊃
`nsg · 3 instances`), each with the same marker and colour rules; arrows
land on the inner call that consumes the input when it is drawn. In Eraser,
where an icon has no filled box behind it, every resource sits in its own
container in its own colour — changed ones coloured, unchanged ones pale
grey — with the title on the container and the icon captioned with its
type; module containers carry the `terraform` icon unless config sets a
module-type icon. `for_each` keys
read `app`, `count` indexes `#2`. A whole module renamed by `moved {}` reads
`spoke — renamed from spoke_old`. Modules leaving Terraform (deleted, or
`removed {}`) have no configuration and sit in a **Leaving Terraform** group.

**Size.** Too big for `max_chars` / `max_edges`, or for what is left of the
document's shared diagram budget (PR body / comment: 20,000 characters;
step summary: 200,000), the block steps down — everything grouped and no
stubs, then the overview — and finally prints a one-line note instead.

---

### `glossary`

Opt-in reference section defining tfreport's actions + impacts + imports
(and, with `"include" "state_ops"`, imports / moves / forgets).
Never included in default templates.

**Template:**
```tmpl
{{ glossary }}
```
→
```
> 💡 **What do these words mean?**
>
> **Actions** (what terraform will do to each resource)
> - ✅ **create** — brand-new resources (safe)
> - ⚠️ **update** — modifying an existing resource in place (usually safe)
> - ❗ **delete** — removing a resource (data loss risk)
> - ❗ **replace** — destroy-then-recreate (brief outage on that resource)
> - ♻️ **read** — data source refresh (no change to infra)
>
> **Impact** (reviewer priority)
> - 🔴 **critical / high** — destructive or force-new
> - 🟡 **medium** — in-place update
> - 🟢 **low** — create or read (additive)
> - ⚪ **none** — no-op or cosmetic (e.g. tags)
```

| Arg       | Values                              | Default             |
|-----------|-------------------------------------|---------------------|
| `include` | csv of `actions`, `impacts`, `imports` | `actions,impacts` |
| `level`   | `beginner`, `intermediate`          | `beginner`          |

---

## Template Helpers

Non-block helpers registered in the engine funcmap — callable directly
from templates.

### `action_count "<action>"`

Aggregated count across all reports in scope. Typo-safe (unknown actions
return 0, no panic).

```tmpl
{{ action_count "delete" }}       {{/* returns int */}}
{{ if gt (action_count "replace") 0 }}⛔ Replacements planned.{{ end }}
```

### `import_count`

Counts resources with `IsImport=true` across all reports in scope.

```tmpl
{{ import_count }} resources being imported
```

### `state_op_count "<op>"`

Counts one Terraform-only operation — `import`, `move` or `forget` — across
all reports in scope. Typo-safe (unknown names return 0).

```tmpl
{{ if gt (state_op_count "forget") 0 }}> 📤 Some resources are being handed over — Terraform will stop managing them.{{ end }}
```

### `worst_action <scope>`

The most significant change in scope, in this order:
`replace` > `delete` > `update` > `create` > `forget` > `import` > `move` > `read`,
or `no change` when there is nothing.

Pass a report or module group (`$r`, `$mg`, `.Report`) to see imports and
moves; bare action counts (`$r.ActionCounts`) only see actions.

```tmpl
{{ range $r := .Reports }}{{ $r.Label }}: `{{ worst_action $r }}`{{ end }}
```

### `count_where` / `resources`

Predicate-based count and iteration over every resource in scope. Pass
key/value pairs; predicates AND together, csv values within one predicate OR.

| Predicate | Values |
|---|---|
| `action` | csv of actions (`create,update,delete,replace,forget,read,no-op`) |
| `impact` | csv of impacts |
| `module`, `module_type`, `resource_type` | csv |
| `is_import` | `true` / `false` |
| `state_op` | csv of `import`, `move`, `forget` — matches when the resource carries **any** of them (a resource can be moved and imported) |
| `changed` | `true` / `false` — `true` means something to approve: create, update, delete, replace, forget, or any state operation. Reads and plain no-ops are `false`. |

Unknown predicates, and values other than `true`/`false` or a valid state
operation, fail the render with an error.

```tmpl
{{ count_where "state_op" "move,forget" }} Terraform-only changes
{{ range $rc := resources "changed" "true" }}{{ action_emoji $rc }} {{ $rc.Address }}
{{ end }}
```

### `sample N slice`

Returns the first N elements of any slice. When `len(slice) <= N`, returns
the original slice unchanged.

```tmpl
{{ range $mg := sample 3 .Report.ModuleGroups -}}
- {{ $mg.Name }}
{{ end -}}
```

### `impact_is "wanted" got` / `action_is "wanted" got`

Stringifies both arguments and compares. Removes the `(printf "%s" …)`
wart that plain `{{ eq }}` requires against typed strings.

```tmpl
{{ if impact_is "critical" .Report.MaxImpact }}
> ⛔ Critical-impact plan.
{{ end }}
```

### `action_emoji` / `impact_emoji` / `resource_label`

Data formatters callable inside raw-data loops. `action_emoji` takes an
action or a whole resource; given a resource whose only change is
Terraform-only it returns 📥 (import), ↪️ (move) or 📤 (forget), so rows are
never blank.

```tmpl
{{ range $rc := $mg.Changes }}
{{ action_emoji $rc }} {{ resource_label $rc }}
{{ end }}
```

---

## `where` expressions

Blocks with a `where` arg (`table`, `changed_resources_table`,
`module_details`, `summary_table`, `risk_histogram`, …) evaluate an HCL
expression per tree node, with the node bound to `self`.

**Every node:**

| Field | Type | Meaning |
|---|---|---|
| `kind`, `name`, `depth` | string, string, number | Node identity |
| `resource_count`, `import_count` | number | Resources / imports in this sub-tree |
| `action_counts` | map(number) | `self.action_counts.update`, … |
| `state_op_counts` | map(number) | `import`, `move`, `forget` — every key present (0 when absent) |
| `max_impact` | string | Worst impact in this sub-tree |
| `changed_attrs` | list(string) | Union of changed attribute keys |
| `is_leaf`, `child_count` | bool, number | Shape |

**Resource nodes add:**

| Field | Type | Meaning |
|---|---|---|
| `address`, `module_path`, `resource_type`, `resource_name`, `display_label` | string | Identity |
| `action`, `impact` | string | `forget` is an action (`removed {}` with `destroy = false`) |
| `is_import` | bool | `import {}` block brings the object into state |
| `is_move` | bool | `moved {}` block re-addresses the object |
| `is_forget` | bool | Terraform stops managing the object; it stays in the cloud |
| `state_ops` | list(string) | `import` / `move` / `forget` — a resource can carry more than one |
| `previous_address` | string | Address before the move (`""` when not moved) |
| `import_id` | string | Cloud ID being imported (`""` for import-by-identity) |

```tmpl
{{ table "path" "resource" "where" "self.is_move || self.is_forget" }}
{{ table "path" "resource" "where" "contains(self.state_ops, \"import\") && self.action == \"update\"" }}
```

---

## Raw-data Escape Hatch

When the blocks don't do what you want, drop into the underlying structs:

| Variable    | Type             | When populated                    |
|-------------|------------------|-----------------------------------|
| `.Target`   | `string`         | Always                            |
| `.Report`   | `*core.Report`   | Single-report mode only           |
| `.Reports`  | `[]*core.Report` | Multi-report mode only            |

**`core.Report` fields:**

```go
Label          string                // subscription label
ModuleGroups   []ModuleGroup         // resources grouped by module path (each carries Name, Path, and structured Module)
KeyChanges     []KeyChange           // {Text, Impact} pairs from summarizer
TotalResources int
ActionCounts   map[Action]int        // "create" → 5, "delete" → 2, "forget" → 1, ...
StateOpCounts  map[StateOp]int       // "import" / "move" / "forget" → count (nil when none)
MaxImpact      Impact                // "critical" | "high" | "medium" | "low" | "none"
ModuleSources  map[string]string     // top-level module call → source URL
TextPlanBlocks map[string]string     // address → native text plan block
DisplayNames   map[string]string     // resource_type → human name
Custom         map[string]string     // user-supplied metadata (see `--custom` below)
```

**State operations on a `core.ResourceChange`** (`$rc` inside a
`range $mg.Changes` loop):

```go
Action          Action    // "forget" when terraform drops the object from state only
IsImport        bool      // import {} block
ImportID        string    // cloud ID being imported ("" for import-by-identity)
PreviousAddress string    // address before a moved {} block ("" when not moved)
RawActions      []string  // terraform's action list verbatim, e.g. ["create","forget"]
```

Methods: `$rc.IsMove`, `$rc.IsForget`, `$rc.StateOps`, `$rc.IsReportable`
(false only for a plain no-op), `$rc.IsChange` (something to approve:
create / update / delete / replace / forget, or any state operation).

### `.Custom` — user-supplied metadata

Arbitrary key/value metadata attached to a report at preparation time, accessible in templates as `{{ $r.Custom.<key> }}`. Populated via the CLI flag `--custom key=value` (repeatable) or via the `prepare` composite action's `custom:` input (YAML `key: value` block). Survives JSON round-trip, so a plan workflow can attach context (subscription ID, owner, plan-workflow run ID, environment tag) that a downstream reporter consumes.

**CLI:**

```bash
tfreport --plan-file plan.json --target json \
  --label sub-alpha \
  --custom sub_id=00000000-0000-0000-0000-000000000001 \
  --custom run_id=$GITHUB_RUN_ID \
  --custom owner=platform-team
```

**Composite action:**

```yaml
- uses: BlackMesaLTD/tfreport/.github/action/prepare@v0.0.5
  with:
    plan-file: ./plan.show.json
    label: sub-alpha
    custom: |
      sub_id: ${{ matrix.ID }}
      run_id: ${{ github.run_id }}
      owner: platform-team
```

**Template access:**

```tmpl
{{ range $r := .Reports }}
- [ ] {{ $r.Label }} — `{{ index $r.Custom "sub_id" | default "—" }}` —
  [Summary]({{ env "GITHUB_SERVER_URL" }}/{{ env "GITHUB_REPOSITORY" }}/actions/runs/{{ index $r.Custom "run_id" }})
{{ end }}
```

**Key syntax:** keys are user-defined strings. Dot access (`{{ $r.Custom.sub_id }}`) works for keys that are valid Go identifiers; keys with hyphens, dots, or other special chars need `{{ index $r.Custom "some-key" }}`. Missing keys return empty string, so pipe through Sprig's `default` helper when you want a fallback.

**Not supported:**
- Multi-report mode (`tfreport --report-file x --report-file y --custom …`) errors — custom metadata is per-report and must be set at prepare time.
- Nested values — values are plain strings. If you need structure, encode as JSON and `fromJson` in the template.

### `.Preserved` — opt-in resource attribute values

Per-resource attribute values pulled from terraform's `after` (fallback `before`) maps, gated through terraform's sensitivity mask. Populated via the CLI flag `--preserve <path>` (repeatable), config key `output.preserve_attributes`, or the `prepare` / `action` / `report-plan` composite actions' `preserve_attributes:` input. Accessed in templates as `{{ index $rc.Preserved "<path>" }}`.

Unlike `.Custom` (report-level metadata supplied by the CALLER), `.Preserved` is resource-level data pulled from the plan itself — resource IDs, locations, tag values, etc. The allowlist is opt-in because the report JSON is deliberately lean; preserving every attribute would bloat artifacts.

**CLI:**

```bash
tfreport --plan-file plan.show.json --target json \
  --preserve id \
  --preserve location \
  --preserve tags.environment
```

**Composite action:**

```yaml
- uses: BlackMesaLTD/tfreport/.github/action/prepare@v0.1.0
  with:
    plan-file: ./plan.show.json
    label: sub-alpha
    preserve_attributes: |
      id
      location
      tags.environment
```

**Template access:**

```tmpl
{{ range $mg := $r.ModuleGroups }}{{ range $rc := $mg.Changes }}
- `{{ $rc.Address }}` →
  id: `{{ index $rc.Preserved "id" | default "—" }}`,
  location: `{{ index $rc.Preserved "location" | default "—" }}`
{{ end }}{{ end }}
```

**Path syntax:** dotted paths walk into nested maps (`tags.environment` → `tags.environment`). Flat keys match the top level. Paths into list-of-objects (e.g. `rules.name`) are not supported in v1 — the path stops at the list boundary and returns absent.

**Safety model:**
- Sensitive-marked attributes (per terraform's `before_sensitive` / `after_sensitive`) are **absent** from `$rc.Preserved` — not rendered as `(sensitive)`. Use `{{ index $rc.Preserved "key" | default "—" }}` for a safe fallback.
- A stderr warning is emitted at prepare time naming the path + resource address (but NEVER the value) when an allowlisted attr is skipped due to sensitivity.
- Computed values (present in `after_unknown`) are preserved as the literal string `(known after apply)` — useful because on creates, every resource's `id` is computed.
- Sensitive + computed: sensitive wins (absent).

**`core.ResourceChange` fields** (iterated via `$mg.Changes`):

```go
Address           string
ModulePath        string
ResourceType      string
ResourceName      string
Action            Action             // "create" | "update" | "delete" | "replace" | "read" | "no-op"
Impact            Impact
IsImport          bool               // true when terraform's `importing` marker is set
DisplayLabel      string             // pre-computed display label
ChangedAttributes []ChangedAttribute // {Key, Description, OldValue, NewValue, Computed, Sensitive}
Preserved         map[string]any     // allowlisted attr values (see `.Preserved` section above)
```

`ChangedAttribute.Sensitive` is true when terraform flagged the attr via `before_sensitive`/`after_sensitive`; `OldValue`/`NewValue` are already replaced with the literal string `(sensitive)` when Sensitive=true, so downstream formatters can render them verbatim without leaking secrets.

**`core.ModuleGroup` fields** (iterated via `.Report.ModuleGroups`):

```go
Name         string              // leaf module-call name; legacy, use $mg.Module.Last.Name
Path         string              // raw terraform module address; legacy, use $mg.Module.Address
Changes      []ResourceChange    // all resources inside this module
ActionCounts map[Action]int
Description  string              // from config overrides or presets
Module       Module              // structured form of Path (see below)
```

**`core.Module` fields + accessors:**

```go
Address  string           // canonical module address, "" for root
Segments []ModuleSegment  // outermost to innermost; zero length for root
```

| Accessor | Returns | Use |
|---|---|---|
| `{{ $mg.Module.IsRoot }}` | bool | True iff this is the terraform root module. |
| `{{ $mg.Module.Depth }}` | int | Number of module-call segments. |
| `{{ $mg.Module.First.Name }}` | string | Outermost segment name — the module call declared in the root module. |
| `{{ $mg.Module.Last.Name }}` | string | Innermost segment name — the module that directly owns the resources. |
| `{{ $mg.Module.Last.Instance }}` | string | `for_each` key or `count` index of the innermost segment; empty if neither. |
| `{{ $mg.Module.Path }}` | string | Same as `$mg.Module.Address` and `$mg.Path`. |

`ModuleSegment` is `{Name, Instance}`. Instance carries the raw bytes inside `[...]` — e.g. `"privatelink.adf.azure.com"` for a string key (quotes included) or `0` for a count index.

See `internal/core/types.go` and `internal/core/modules.go` for the full schema including `ModuleGroup`, `Module`, and `ResourceChange`.

**Example — roll your own summary:**

```tmpl
### {{ .Report.TotalResources }} changes across {{ len .Report.ModuleGroups }} modules

{{ range $mg := .Report.ModuleGroups -}}
- **{{ $mg.Name }}** ({{ len $mg.Changes }} resources)
{{ end }}
```
→
```
### 4 changes across 3 modules

- **privatelink** (1 resources)
- **routes** (1 resources)
- **virtual_network** (2 resources)
```

---

## Sprig Functions

The [Sprig](https://masterminds.github.io/sprig/) library is registered.
Roughly 100 helpers are available; useful picks:

| Function             | Purpose                                              |
|----------------------|------------------------------------------------------|
| `default "fallback" .X` | Fallback when `.X` is empty                        |
| `eq`, `ne`, `lt`, `gt`  | Comparisons inside `{{ if }}`                      |
| `upper`, `lower`, `title`, `trim` | String case / whitespace            |
| `join ", " .List`    | Join a list with a separator                          |
| `contains "sub" .Str` | Substring check                                      |
| `printf "%02d" .N`   | Formatted output                                      |
| `now \| date "2006-01-02"` | Current date / formatting                        |

**Example — conditionally add a warning banner:**

```tmpl
{{ if eq .Report.MaxImpact "critical" }}
> ⛔ **This plan contains critical-impact changes. Deploy with care.**
{{ end }}

{{ .Title }}
```

---

## `{{ include "path" }}`

Inlines an external file, sandboxed to the directory of your
`.tfreport.yml`. Absolute paths, `../` traversal, and symlink escapes are
refused.

**Template:**
```tmpl
{{ .Title }}

{{ .KeyChanges }}

---

{{ include "./.github/tfreport-footer.md" }}
```

Assuming `./.github/tfreport-footer.md` contains a legal disclaimer, it's
inlined into every rendered output.

---

## Authoring Workflow

The fastest path from "I want custom output" to "shipped":

**1. Copy a default as your starting point.** The four single-report
defaults are inlined below under [Default Templates](#default-templates-reference).
Paste into a `.tmpl` file anywhere under your repo — templates are
sandboxed to the config-file directory, so `./.tfreport/step-summary.tmpl`
or `./ci/pr-comment.tmpl` are both fine.

**2. Wire it up.** Add one stanza to `.tfreport.yml`:

```yaml
output:
  targets:
    github-step-summary:
      template_file: ./.tfreport/step-summary.tmpl
```

**3. Iterate locally.** Save a plan fixture once:

```bash
terraform show -json plan.out > /tmp/plan.json
```

Then re-render on every edit:

```bash
tfreport --plan-file /tmp/plan.json --target github-step-summary
```

Parse errors surface with line numbers (`template parse: template:
tfreport:7: unexpected EOF`). Runtime errors (like a bad arg to
`summary_table`) surface the block name.

**4. Reach for the block catalog.** Start with zero-arg properties
(`{{ .Title }}`, `{{ .SummaryTable }}`) for 80% of what you want. Reach
for parameterized functions (`{{ summary_table "group" "module" }}`,
`{{ key_changes "max" 5 }}`) when you want something the default doesn't
do. Drop to raw data (`{{ range .Report.ModuleGroups }}`) only when
neither covers your case.

**5. Test against multiple fixtures.** A template that looks great for a
small plan may be noisy on a 200-resource plan. Test against
`testdata/small_plan.json`, `medium_plan.json`, and an empty plan
(`{"format_version":"1.2","resource_changes":[],"configuration":{"root_module":{}}}`)
before shipping.

### Where to put your templates

- **Inline (`template:` in YAML)** — up to ~5 lines. Anything longer
  gets awkward with YAML escaping.
- **External file (`template_file: ./path`)** — anything larger. Path is
  resolved relative to `.tfreport.yml`; absolute paths and `../`
  traversal are refused.
- Convention: we recommend `./.tfreport/<target>.tmpl` so custom templates
  are colocated with the config. But anywhere under the repo is fine.

### Don't start from scratch unless you have to

Most real-world customizations are additions or subtractions from a
default:

| If you want to…                          | Use                                    |
|------------------------------------------|----------------------------------------|
| Hide one section                          | `sections.hide: [footer]`              |
| Show only specific sections               | `sections.show: [title, key_changes]`  |
| Add a line or banner                      | Inline `template:` wrapping `.Title` etc. |
| Change grouping of the summary table      | `{{ summary_table "group" "module" }}` instead of `{{ .SummaryTable }}` |
| Show top-N changes only                   | `{{ key_changes "max" 10 }}`           |
| Inject a legal disclaimer                 | `{{ include "./.github/legal.md" }}`   |
| Fully custom output                       | Write from scratch using `.Report`     |

---

## Configuring a Target

Add an `output.targets.<name>` block to `.tfreport.yml`. Three mutually
exclusive modes:

### Mode A — Section filter (no template knowledge required)

Drop blocks from the default template:

```yaml
output:
  targets:
    github-pr-comment:
      sections:
        hide: [footer]
    markdown:
      sections:
        show: [title, key_changes, footer]
```

- `show` keeps only named sections; order follows the default template
  (show is a filter, not a reorder).
- `hide` keeps everything except the named sections.
- `show` and `hide` are mutually exclusive.
- Unknown block names are silently ignored (forward-compatible with future
  blocks).

### Mode B — Inline template

```yaml
output:
  targets:
    github-pr-body:
      template: |
        {{ .Title }}

        ## Priority changes
        {{ key_changes "max" 10 }}

        {{ .DeployChecklist }}

        {{ include "./.github/approval-notes.md" }}
```

### Mode C — Template from file

```yaml
output:
  targets:
    github-step-summary:
      template_file: ./.tfreport/step-summary.tmpl
```

Path is relative to the config file's directory; same sandbox rules as
`include`.

---

## Worked Examples

### 1. "Just the highlights" PR comment

```yaml
output:
  targets:
    github-pr-comment:
      template: |
        ### {{ .Report.TotalResources }} resource change{{ if ne .Report.TotalResources 1 }}s{{ end }}

        {{ range $kc := .Report.KeyChanges }}- {{ $kc.Text }}
        {{ end }}
```

### 2. Step-summary with a banner for destructive plans

```yaml
output:
  targets:
    github-step-summary:
      template: |
        {{ if eq .Report.MaxImpact "critical" }}
        > ⛔ **This plan replaces or destroys resources. Human review required.**
        {{ end }}

        {{ .Title }}
        {{ .PlanCounts }}

        {{ summary_table "group" "module_type" }}

        {{ instance_detail "show" "impact_table,diff" }}

        {{ .Footer }}
```

### 3. PR body with a deploy checklist + custom intro

```yaml
output:
  targets:
    github-pr-body:
      template: |
        {{ include "./.github/terraform-intro.md" }}

        {{ .CrossSubTable }}

        {{ .DeployChecklist }}

        {{ range $r := .Reports }}
        <details><summary>{{ $r.Label }} — {{ $r.TotalResources }} changes, {{ $r.MaxImpact }} impact</summary>

        {{ range $kc := $r.KeyChanges }}- {{ $kc }}
        {{ end }}
        </details>
        {{ end }}

        {{ .Footer }}
```

### 4. Hide the footer credit on PR comments

```yaml
output:
  targets:
    github-pr-comment:
      sections:
        hide: [footer]
```

### 5. Minimal markdown — title + key changes only

```yaml
output:
  targets:
    markdown:
      sections:
        show: [title, key_changes]
```

---

## Default Templates (Reference)

These are the templates shipped with the binary (from
`internal/formatter/templates/*.tmpl`). Showing them here so you don't have
to navigate the source tree to remember what the defaults look like.

### `markdown.tmpl`

```tmpl
{{/* block: title */}}
{{ .Title }}

{{/* block: plan_counts */}}
**{{ .Report.TotalResources }} resources** — {{ .PlanCounts }}

{{/* block: key_changes */}}
{{ .KeyChanges }}

{{/* block: state_changes */}}
{{- with state_changes }}
## Terraform-only changes

These change what Terraform tracks, not the infrastructure.

{{ . }}

{{ end -}}
{{/* block: diagram */}}
{{- with diagram "auto" true }}
## Plan diagram

{{ . }}

{{ end -}}
{{/* block: module_details */}}
## Modules

{{ module_details }}

{{/* block: footer */}}
{{ .Footer }}
```

### `github-pr-body.tmpl`

```tmpl
{{/* block: title */}}
{{ .Title }}

{{/* block: summary_table */}}
{{ .SummaryTable }}

{{/* block: key_changes */}}
{{ .KeyChanges }}

{{/* block: state_changes */}}
{{- with state_changes }}
### Terraform-only changes

These change what Terraform tracks, not the infrastructure.

{{ . }}

{{ end -}}
{{/* block: diagram */}}
{{- with diagram "auto" true }}
### Plan diagram

{{ . }}

{{ end -}}
{{/* block: module_details */}}
{{ module_details }}

{{/* block: footer */}}
{{ .Footer }}
```

### `github-pr-comment.tmpl`

```tmpl
{{/* block: title */}}
{{ .Title }}

{{/* block: key_changes */}}
{{ .KeyChanges }}

{{/* block: state_changes */}}
{{- with state_changes }}
### Terraform-only changes

These change what Terraform tracks, not the infrastructure.

{{ . }}

{{ end -}}
{{/* block: diagram */}}
{{- with diagram "auto" true }}
### Plan diagram

{{ . }}

{{ end -}}
{{/* block: module_details */}}
{{ module_details }}

{{/* block: footer */}}
{{ .Footer }}
```

### `github-step-summary.tmpl`

```tmpl
{{/* block: title */}}
{{ .Title }}
{{/* block: plan_counts */}}
{{ .PlanCounts }}

{{/* block: summary_table */}}
{{ .SummaryTable }}

{{/* block: state_changes */}}
{{- with state_changes }}
<details><summary>Terraform-only changes (what Terraform tracks, not the infrastructure)</summary>

{{ . }}

</details>

{{ end -}}
{{/* block: diagram */}}
{{- with diagram "auto" true }}
### Plan diagram

{{ . }}

{{ end -}}
---

{{/* block: instance_detail */}}
{{ instance_detail }}

{{/* block: footer */}}
{{ .Footer }}
```

Multi-report variants (`*.multi.tmpl`) exist for every target; they iterate
`{{ range $r := .Reports }}` and use `{{ .CrossSubTable }}` /
`{{ .DeployChecklist }}` at the top.

Every default template (single and multi) has a `state_changes` section
listing imports, moves and forgets; it renders nothing — not even a
heading — when the plan has none. Multi-report templates add a
`subscription` column. If your config uses an allow-list
(`sections.show: [...]`), add `state_changes` to keep it.

Every default template also has a `diagram` section — **off** until
`output.diagram.enabled: true` (see [`diagram`](#diagram)); multi-report
templates draw one diagram per report with changes.

---

## Template Design Constraints

### Section markers and control flow

The default templates mark each section with `{{/* block: NAME */}}`. These
markers are how `sections.show/hide` identifies sections. When you write
your own template, you can include markers for future readers — they're
rendered as empty strings.

**Constraint:** section markers must not split Go template flow control
(`{{ if }}` / `{{ range }}` / `{{ end }}`) across section boundaries. If
you hide a section, everything between its marker and the next marker is
removed; an unmatched `{{ if }}` would fail to parse.

The default templates follow this rule by relying on blocks returning
empty strings for empty data instead of wrapping sections in `{{ if }}`.

### Block names

Block names in `sections.show` / `sections.hide` must match exactly one of:
`title`, `plan_counts`, `key_changes`, `summary_table`, `module_details`,
`instance_detail`, `deploy_checklist`, `changed_resources_table`,
`text_plan`, `state_changes`, `diagram`, `cross_sub_table`, `per_report`, `footer`.

Unknown names are silently ignored so configs stay forward-compatible when
new blocks are added.

### `json` target is not customizable

The `json` target is the canonical tfreport interchange format — its
structure is stable so other tools can consume it. You can still filter
what ends up in the report (e.g. via `--include-noop`), but you can't
override how it's serialized.
