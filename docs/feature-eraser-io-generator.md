# Concept: plan diagrams (Mermaid + Eraser)

Status: **built** (phases 1–6 in one change). Concept revised after review
(SRE, architect, network implementation engineer) and after researching icons
and existing tools. Decisions D1, D2, D4–D6 were adopted as recommended and
can still be changed (see [Decisions](#decisions-needed)).

**As built** — where the implementation differs from the design below:

- The diagram is built from the report plus its `Topology`
  (`internal/diagram`), not attached to `BuildTree`: the tree added nothing
  the renderer needed. Unchanged counts still come only from `Topology`.
- Views shipped: `overview`, `in_context`, `changes_only` (D6 = b — no
  `detail` view, no intra-module links).
- Inside an opened module, nested-module resources are listed with their
  nested call as a label prefix (`subnets · subnet #2`) rather than as
  nested containers.
- Per-document diagram budget: 20,000 characters for PR body / comment,
  200,000 for the step summary; per-diagram caps 45,000 characters / 450
  edges.
- `--diagram-view` CLI flag overrides `output.diagram.view` for one run (the
  delivery action uses it).
- Raw `--target eraser|mermaid` with several `--report-file`s print one
  diagram per report, separated by a comment line (not one combined
  diagram).
- Eraser delivery: `.github/action/diagram` (PNG artifact via
  `returnImageAsFile`, editable Eraser file via `fileOptions.create`);
  committing PNGs to the PR branch was not built.
- Tests: `internal/diagram` goldens (3 views × 2 formats), a label fuzzer,
  block / config / preset / target tests, `scripts/test_eraser_render.py`;
  `.github/workflows/diagrams.yml` runs the Mermaid (mermaid-cli) and Eraser
  (API, `ERASER_API_TOKEN`) end-to-end renders; `ci.yml` smoke-tests the
  delivery action without a token.

## Idea

tfreport already knows, per resource, whether Terraform will create, update,
delete, replace, import, move or forget it. Draw that on a diagram:

- **Modules are containers.** A module call is a box; its resources (or
  nested modules) sit inside.
- **Modules that feed each other are linked** — e.g. a bootstrap module
  whose resource-group name is an input to the virtual-network module.
- **Colour is the change**, using the same vocabulary as the rest of
  tfreport.

Two output languages, **not** competing:

- **Eraser** (eraser.io diagram-as-code) — **primary**. Real cloud icons,
  stronger layout, and teams that already have Eraser get an editable
  diagram. The diagram code is plain text tfreport always emits; rendering an
  image needs the Eraser API (paid, see [Eraser delivery](#eraser-delivery)).
- **Mermaid** — **open-source fallback**. Renders natively in GitHub
  markdown (PR bodies, comments, step summaries) with no account or token,
  but **cannot show cloud icons on GitHub** (see
  [Icons in Mermaid](#icons-in-mermaid)). Mermaid would only become the sole
  format if that changed.

Both renderers share one model, one legend and one icon table; they differ
only in syntax.

## Diagram views

Names are provisional (D5).

| View (provisional) | Proposed name | Shows | Use |
|---|---|---|---|
| `collapsed` | `overview` | One node per module call (type + name, instance count) and the links between them | "What is this stack?" |
| `expanded` | `detail` | Module containers → instances → nested modules → resources | Design detail |
| `plan` | `in_context` | `overview`, except modules with changes open up: changed resources in colour, unchanged ones as grey "N security rules" | Reviewing a plan in context |
| `changes` | `changes_only` | Modules with changes, their changed resources, plus directly linked modules as grey stubs (D2) | Small, focused PR view |

Example — `changes_only` view of the local test plan, illustrative (labels
as this design specifies; the prototype printed raw types):

```mermaid
flowchart LR
  subgraph n_bootstrap["bootstrap — renamed in Terraform only"]
    n_rg["resource group (renamed)"]:::move
  end
  subgraph n_vnet["vnet"]
    n_s2["subnets · subnet #2"]:::create
  end
  subgraph n_nsg["nsg · 2 instances"]
    subgraph n_app["app"]
      n_a1["nsg"]:::update
      n_a2["nsg association"]:::delete
    end
  end
  n_bootstrap -. rg_name .-> n_vnet
  n_vnet -. subnet_id .-> n_nsg
  classDef create fill:#d4f8d4,stroke:#2e7d32,color:#000
  classDef update fill:#fff3c4,stroke:#b58900,color:#000
  classDef delete fill:#fbd5d5,stroke:#c62828,color:#000
  classDef move fill:#d6e8fb,stroke:#1565c0,color:#000
```

<sub>Arrows = Terraform inputs between modules, **not** network connections.</sub>

### Legend

| Change | Node style | Legend wording (as in `state_changes`) | Eraser `color` |
|---|---|---|---|
| create | green fill | ✅ new | `green` |
| update | amber fill | ⚠️ changed in place | `orange` |
| delete | red fill | ❗ removed | `red` |
| replace | red fill, dashed border, 🔁 suffix | 🔁 destroyed and recreated | `red` |
| forget | **brown** fill, dashed border | 📤 no longer managed — stays in the cloud | `brown` (unverified) |
| import | purple fill | 📥 brought under Terraform | `purple` |
| move | blue fill | ↪️ renamed in Terraform only, no change in the cloud | `blue` |
| unchanged / read | light grey, grey text | — | `gray` |

**Combined changes.** A move or import sits alongside an action (a resource
can be moved *and* updated). Rule: **the fill colour is the infrastructure
action; a state operation adds a badge** (`↪️`, `📥`) and a dashed border.
The import / move / forget fills are used only when there is no other action.
A module container takes the colour of its worst change (the
`worst_action` order).

Text colour is set explicitly on every class (`color:#000`) so the diagram
reads in GitHub dark mode. Each change also carries an emoji or word suffix,
so the meaning never relies on colour alone (colour-blind readers).

**Links** are dashed and labelled with the input name (`-. rg_name .->`);
`depends_on` links are dotted and labelled `depends on`. Every diagram ends
with the one-line legend, including "arrows = Terraform inputs, not network
connections".

**Labels** are written for people, not Terraform:

| Terraform | Label |
|---|---|
| `for_each` key `["app"]` | `app` |
| `count` index `[2]` | `#2` |
| call with 2 instances | `nsg · 2 instances` |
| 352 same-type siblings | `352 security rules` |
| whole module moved | container `spoke — renamed from spoke_old` |

## Icons

### One icon table

A single table maps each resource **type** to its icon, so every resource
node in a diagram carries the icon of the resource it represents. It lives
with the provider presets (`internal/presets/builtin/*.json`, an `icon`
object per resource type).

**No config needed:** tfreport loads the built-in preset of every provider
whose resources appear in the plan (`azurerm_*` → azurerm), after any presets
named in config. Override or add per type in config:

```yaml
resources:
  azurerm_firewall:
    icon:
      eraser: azure-firewalls   # not shipped: add once confirmed in Eraser
```

Shipped set — 32 azurerm types, **only names confirmed verbatim** on Eraser's
icon reference (docs.eraser.io/docs/icons):

| Resource types | Eraser icon |
|---|---|
| `virtual_network` | `azure-virtual-networks` |
| `subnet` | `azure-subnet` |
| `network_security_group`, `network_security_rule`, `subnet_network_security_group_association` | `azure-network-security-groups` |
| `route_table`, `route`, `subnet_route_table_association` | `azure-route-tables` |
| `virtual_network_peering` | `azure-peerings` |
| `private_endpoint` | `azure-private-endpoints` |
| `private_link_service` | `azure-private-link` |
| `virtual_network_gateway` | `azure-virtual-network-gateways` |
| `local_network_gateway` | `azure-local-network-gateways` |
| `public_ip`, `public_ip_prefix` | `azure-public-ip-addresses` |
| `nat_gateway`, `subnet_nat_gateway_association` | `azure-nat` |
| `resource_group` | `azure-resource-groups` |
| `network_interface` | `azure-network-interfaces` |
| `lb` | `azure-load-balancers` |
| `key_vault` | `azure-key-vaults` |
| `storage_account` | `azure-storage-accounts` |
| `linux_virtual_machine`, `windows_virtual_machine`, `virtual_machine` | `azure-virtual-machine` |
| `log_analytics_workspace` | `azure-log-analytics-workspaces` |
| `monitor_diagnostic_setting` | `azure-monitor` |
| `network_watcher` | `azure-network-watcher` |
| `route_filter` | `azure-route-filters` |
| `web_application_firewall_policy` | `azure-web-application-firewall-policies-waf` |
| `ip_group` | `azure-ip-groups` |
| `user_assigned_identity` | `azure-managed-identities` |

- **Not shipped** (name not confirmed, or no icon): firewall
  (`azure-firewalls`?), DNS zones (`azure-dns-zones`?), Eraser has no
  private-DNS-zone icon. Add them in config once confirmed in Eraser.
- A type with no icon is drawn without one (no warning today).
- Module containers get an icon from a **new** `module_types.<type>.icon` key
  (the existing `modules:` map is keyed by call name, not type).
- Eraser publishes no machine-readable icon list, so the table is maintained
  by hand. The Eraser CI test renders the azurerm fixture's `changes_only`
  diagram, asserts every resource node carries an icon, and shows the image
  in the step summary — a renamed icon shows up there as a blank.
- **Sources and licences:** mingrammer/diagrams (MIT) is a usable reference
  for which icon suits a type. Terravision has a ready `azurerm_*` → icon map
  but is AGPL-3.0 — reference only, not copied. Microsoft's Azure
  Architecture Icons may be used in architecture diagrams but not
  relicensed; tfreport ships icon **names**, not the SVGs.

### Icons in Mermaid

Researched against GitHub's Mermaid renderer bundle and response headers:

- GitHub never calls `registerIconPacks`, so icon-pack icons (`logos:`,
  Iconify, `@{ icon: … }`, `architecture-beta` beyond its five built-ins:
  cloud, database, disk, internet, server) render blank. Font Awesome
  (`fa:`) has no CSS or fonts in the sandbox.
- The sandbox's CSP allows images from `raw.githubusercontent.com`,
  `github.com` and `data:` URIs. Mermaid's image node (`@{ img: "<url>" }`,
  Mermaid ≥ 11.3) could therefore show Azure SVGs hosted in a **public** repo.
  Raw URLs from private repos need a token and won't load; `data:` URIs would
  blow the 50k size limit on real plans. **Untested.**
- No Azure architecture icon set exists on Iconify.

So Mermaid uses text and emoji labels by default. An optional
`mermaid_icons: <base URL>` mode (public image host) is worth adding only if
the GitHub render test shows image nodes load.

## Where the data comes from

Tested against `terraform show -json` (Terraform 1.17, a purpose-built
multi-module config, and three production-sized plans):

| Need | Source in plan JSON | Verified |
|---|---|---|
| Resource → module, action, state op | `resource_changes[]` (already parsed) | ✅ |
| Unchanged resources (overview / detail / in-context) | `resource_changes[]` with `["no-op"]` — every managed resource is listed | ✅ |
| Module links | `configuration…module_calls.<call>.expressions.<input>.references`, e.g. `["module.bootstrap.rg_name", "module.bootstrap"]` | ✅ |
| Explicit ordering | `module_calls.<call>.depends_on` | ✅ (present when set) |
| Links via iteration | `count_expression` references ✅; **`for_each` on module calls is not written to the plan JSON** (Terraform 1.17, verified on the fixture) — links that exist only through `for_each` can't be recovered | partly |
| Links inside a module | nested `module_calls` / `resources[].expressions.*.references` | ✅ data present; resolution not prototyped |
| Module type (icon) | `module_calls.<call>.source` (top level **and nested**) | ✅ |
| Resource display names | presets / config `display_name` (existing) | ✅ |

**Reference scoping.** References are relative to the module they appear in.
Inside `module.vnet`, a call that references `module.x` means
`module.vnet.module.x`; a `var.foo` reference means "whatever the parent
passed as `foo`", resolved through the parent call's `expressions.foo`. Nested
call links need this rule, not only intra-module links.

**Limits found:**

1. **Deleted and forgotten things have no configuration.** A removed module
   (or a `removed {}` block) exists only in `resource_changes`; its links
   are not in the plan JSON at all. These are drawn in their own labelled
   group — **"Leaving Terraform"** — so they don't look like a rendering bug.
2. **Configured but empty calls.** A call can appear in `configuration` with
   no resources in the plan (`count = 0`, skipped modules). In one production
   plan, 50 calls were configured and 4 had resources. Only calls with
   resources are drawn; links to empty calls are dropped.
3. **Links are call-level, not instance-level.** `module.vnet.subnet_ids`
   names the call, not `module.vnet["a"]`. Links attach to the call container.
4. **Default no-op filter.** Since v0.5.0 plain no-ops are dropped before the
   report is built — but the overview / detail / in-context views need them.
   Topology is captured at plan-parse time, separately (§1).
5. **`for_each` on module calls is absent from `configuration`** (observed
   with Terraform 1.17: `count_expression` is written, `for_each` is not).
   Instances still appear in `resource_changes`; only links that exist
   purely through a `for_each` expression are lost.
6. **Mode and deposed objects.** The parser ignores `mode` and `deposed` today.
   A data source and a managed resource of the same type must not aggregate
   together, and a deposed object shares its address with the current one.

## Testing done

A throwaway prototype (Python, not in the repo) implemented all four views in
both languages.

**Local multi-module config** — bootstrap → vnet (nested `subnets`) → nsg
(`for_each`) → peering (`depends_on`); second plan adds a subnet, updates the
NSGs, deletes an association, `moved {}` in bootstrap, `removed {}` on
peering. All four views rendered the expected nodes, colours and the two
reference links; the forgotten `peering` module rendered unlinked, as
predicted.

**Bugs the prototype hit:**

| Bug | Cause | Fix in design |
|---|---|---|
| Broken Mermaid labels | `for_each` keys (`["app"]`) put `"` inside quoted labels | Escape the full Mermaid set: `"` `#` `<` `>` `&` → `#quot;` `#35;` `#lt;` `#gt;` `#amp;`; fuzz-test arbitrary keys |
| Broken Eraser names | same, in quoted node names | No documented escape → replace `"` in names; keep the real text in `label` |
| `terraform_data` shown as `data` | stripping everything up to the first `_` | Presets / config display names; fall back to the full type |
| Node-ID collisions | sanitising addresses to `[A-Za-z0-9_]` | Sanitised prefix + first 6 hex of FNV-1a over `mode + address + deposed key` |

**Scale (production-sized plans, Mermaid output):**

| Plan | Resources | overview | detail | in context | changes only |
|---|---|---|---|---|---|
| A | ~500 (≈ ¾ one type: security rules) | 4.8k chars · 27 nodes · 27 edges | 18k · 98 · 27 | 7.1k · 42 · 27 | 2.3k · 12 · 1 |
| B | ~250 | 3.8k · 18 · 26 | 23k · 81 · 26 | 14k · 56 · 26 | 12k · 40 · 13 |
| C | ~15 | 1.0k · 4 · 5 | 2.8k · 14 · 5 | 1.3k · 5 · 5 | 0.9k · 2 · 0 |

Mermaid's defaults are `maxTextSize: 50000` characters and `maxEdges: 500`.
With **same-type siblings aggregated** everything fits. **Without
aggregation the detail view is 95k (A) and 58k (B) characters — it would not
render.** Aggregation is mandatory. (The `changes only` column was measured
without neighbour stubs; with them, links survive.)

**Not yet tested** — gate before the first Mermaid PR merges (render the
goldens in a real PR body, comment and step summary):

- GitHub renders `classDef`, `class` on a **subgraph** (coloured containers),
  nested `subgraph`, dashed labelled links, and the escapes; also inside
  `<details>` and in dark mode. GitHub publishes no Mermaid version or limits
  (render `info` in a PR to read the version).
- Eraser colour names (`brown`) and icon names (`azure-virtual-networks`,
  `azure-network-security-groups`, `azure-route-tables`, `azure-subnet`,
  `azure-resource-groups` — from Eraser's icon page, unconfirmed).
- The Eraser render API end to end.
- No Mermaid parser runs in CI (installing one from npm was not available in
  this environment). Until one does, the guarantee is "never exceeds the
  size limits", not "always renders".

## Design

### 1. Capture topology at plan-parse time (`core`)

**Decode the plan once.** `GenerateReport` decodes the plan JSON twice today
(`ParsePlan`, `ParseModuleSources`); topology needs a third read of the same
`configuration`. Decode once into `*tfjson.Plan` and build resources, module
sources and topology from it. `ModuleSources` becomes derivable from
topology (top-level entries) but stays in the JSON for compatibility.

**Store only what the tree can't derive.** `core.BuildTree` already models
`module_call → module_instance → resource` with per-subtree aggregates; the
`table` / `where` / query layer runs on it. `Topology` adds only:

```go
type Topology struct {
    Calls []TopoCall // calls that own resources, incl. nested and a "(root)" pseudo-call
    Links []TopoLink
}
type TopoCall struct {
    Path      string         // "module.vnet.module.subnets"; "" for root
    Source    string         // module source (nested calls too)
    Unchanged map[string]int // "managed:azurerm_network_security_rule" → count of plain no-ops
}
type TopoLink struct {
    From, To string   // call paths (scoped — see "Reference scoping")
    Via      []string // input names ("rg_name")
    Kind     string   // "reference" | "depends_on" | "iteration"
}
```

`BuildTree` attaches `Source`, `Unchanged` and links to the matching
`module_call` nodes (via `Node.Meta` or new `Aggregates` fields), and the
`diagram` block renders **from the tree** — the same structure every other
block uses.

**No double counting.** Unchanged resources are drawn **only** from
`Topology.Unchanged`, never from `ModuleGroups` — so `--include-noop` (which
keeps no-ops in the groups) and `FilterReportable` on loaded reports (which
removes them) don't change the diagram. Topology is never filtered.

**Parser additions:** keep terraform-json `Mode` and `DeposedKey` on
`ResourceChange` (aggregation keys on mode + type; IDs hash on address +
deposed key).

**Schema v3.** `topology` is serialised `omitempty`. A report that has a
topology writes `schema_version: 3`; one without stays at 2. A v2 report
still loads; diagrams then show changes only, with a visible note
("topology not available — re-run prepare with tfreport ≥ vX").

Deterministic ordering everywhere (sorted paths / types) so goldens are
stable.

### 2. One legend source (`core`)

The registry has no colours today. Add `DiagramClass` and `EraserColor` to
`ActionInfo`, a matching table for `StateOp`, and extend
`TestActionRegistry_Complete` to require them. Move `worstActionFn` from the
template package into core (`core.WorstChange(report|group)`) so templates
and diagrams share one ordering.

### 3. Render (`formatter/blocks`)

New block `diagram`:

| Arg | Default | Meaning |
|---|---|---|
| `view` | `changes_only` | `overview`, `detail`, `in_context`, `changes_only` (D5) |
| `report` | current | Report to draw (pass `$r` inside `range .Reports`) |
| `format` | `mermaid` | `mermaid` (fenced block — renders inline on GitHub) or `eraser` (fenced code to copy). Inline output defaults to Mermaid because GitHub can't render Eraser code; the Eraser *picture* arrives through the delivery action (§5) |
| `direction` | `LR` | Mermaid `flowchart` / Eraser `direction` |
| `group_same_type_above` | `3` | 4 or more same-type siblings in one container become "N security rules" |
| `neighbors` | `true` | `changes_only`: draw directly linked unchanged modules as grey stubs (D2) |
| `imports` | `grouped` | `grouped` (one "N imported" node per type per module), `each`, `hidden` (D1) — applies to every view |
| `legend` | `true` | One-line legend under the diagram |

The block defaults to `changes_only`, the same view proposed for templates (D4).

**Size budget, not just a per-diagram cap.** A diagram must fit both
Mermaid's limits and the target's:

- Per diagram: 45,000 characters and 450 edges (under Mermaid's 50k / 500).
- Per document: diagrams draw from a shared, per-target budget, like
  `TextPlanBudget` does for step summaries — about 20k characters for
  `github-pr-body` / `github-pr-comment` (GitHub caps a body at about 65k
  characters including tables; unverified exact figure) and part of
  `step_summary_max_kb` for `github-step-summary`.
- Step-down when over either: `detail → in_context → overview`; for
  `changes_only`, raise grouping (`group_same_type_above: 0`), drop neighbour
  stubs, then fall back to a one-line note ("diagram too large — 41 modules
  changed, see table below").

**Multi-report** (several subscriptions / accounts): one diagram per report,
only for reports with changes, all drawing from the same budget; reports that
run out get the one-line note. Cross-report links aren't in any single plan
and aren't drawn.

Separately, the PR-body writer (`scripts/gh_api.py`) does not check length
today; add a guard with a clear error.

### 4. Icons and names (presets + config)

- Resource display names: existing presets / `resources.<type>.display_name`.
- Icons: see [Icons](#icons) — one table in presets, overridable per type;
  module icons under a new `module_types.<type>.icon` key.

### 5. Targets and delivery

- **Block** for templates: `{{ diagram }}`, `{{ diagram "format" "mermaid" }}`.
- **Raw targets** `--target eraser` / `--target mermaid`: code only, no
  markdown fence, for artifacts and copy-paste. One report per run (no
  multi-report); added to `ValidTargets`, the composite actions' target lists
  and the docs.

<a id="eraser-delivery"></a>**Eraser delivery.** The diagram code is free
and always available. Turning it into a picture uses the Eraser API:

| | |
|---|---|
| Endpoint | `POST https://app.eraser.io/api/render/elements`, `Authorization: Bearer <token>`, `diagramType: cloud-architecture-diagram` |
| Plan | Paid plan with usage-based billing (no API on the free plan) |
| Cost | about **$0.20 per render** (`render/elements`); calls stop when the monthly spend limit is hit |
| Image link | **expires after 1 hour** by default; `urlSettings.access: public` makes it permanent unless an admin disables public links; `returnImageAsFile` streams the PNG instead |
| Editable file | `fileOptions.create` creates an Eraser file and returns its link |

Delivery options, all opt-in through a new composite action
(`.github/action/diagram`) that holds the token:

1. **Eraser file link in the PR** (recommended for teams with Eraser):
   create an Eraser file per PR and put its link in the PR body or comment —
   reviewers open an editable diagram in their workspace.
2. **PNG as a workflow artifact** (`returnImageAsFile`), linked from the step
   summary.
3. **PNG committed to the PR branch** (e.g. `.tfreport/diagrams/<label>.png`)
   and shown inline. Not to the default branch — it would bloat history.

Never write the expiring image URL into a PR body. The token comes from a
secret and is never logged or stored in the report.

**Cost control.** A matrix of 20 subscriptions re-planned on 10 pushes would
be about $40 per PR if every leg rendered. The action therefore renders
**once per PR run** from the aggregated reports (one diagram per report with
changes, inside the per-run budget), only when diagram content changed since
the last render (hash of the diagram code), and optionally only when a label
is present (`diagram-render`).

### 6. How a consumer turns it on

Opt-in first (D4). Default templates gain a `diagram` section that is
**present but empty unless enabled**, so no template copying is needed:

```yaml
output:
  diagram:
    enabled: true           # default false in the first release
    view: changes_only      # overview | detail | in_context | changes_only
```

Per target, `output.targets.<name>.diagram` overrides it (e.g. `overview` in
the step summary, `changes_only` in the PR body). Custom templates call
`{{ diagram }}` directly.

Rollout for a consumer repo:

1. Bump the action SHA **and** the `version:` input on **every** tfreport
   step (prepare and render) in the same PR. A render step on an older
   binary fails at template parse on `{{ diagram }}` ("function not
   defined"); a prepare step on an older binary produces v2 reports, so
   diagrams degrade to "changes only" with the note above.
2. Add `output.diagram` (or `{{ diagram }}` in a custom template).
3. Check a real PR before announcing.

The first release ships under an rc tag and is checked on a real PR before
promotion.

<a id="decisions-needed"></a>
## Decisions (adopted as recommended)

- **D1 — imports.** (a) each import as a node; (b) hidden, with a
  "📥 N imported" badge on the module; (c) one "N imported" node per type
  per module, in every view. **Recommendation: (c)**: visible but compact,
  so brownfield onboarding (hundreds of imports) doesn't swamp the diagram.
- **D2 — context in `changes_only`.** Draw directly linked unchanged modules
  as grey stubs? **Recommendation: yes.** Without them, links mostly
  disappear (27 → 1 in test plan A).
- **D3 — superseded.** Eraser is the primary format (decided). Delivery
  options are in [Eraser delivery](#eraser-delivery).
- **D4 — default templates.** Diagram section in the default templates,
  **off** until `output.diagram.enabled: true`? **Recommendation: yes**, and
  flip the default (with a release note and `enabled: false` as the opt-out)
  only after real PRs confirm GitHub rendering.
- **D6 — architecture diagrams via Terravision?** Terravision (AGPL-3.0,
  active, strong azurerm coverage) draws the *architecture* — grouped
  resource group → VNet → subnet — from Terraform code, with PNG / SVG /
  draw.io output and a GitHub Action. It shows **no planned changes** and no
  module containers. Options: (a) tfreport builds all four views; (b)
  tfreport builds only the change views (`in_context`, `changes_only`) and
  the docs recommend Terravision (run as a separate CI step — AGPL doesn't
  reach tfreport) for architecture diagrams. **Recommendation: (b)**, keeping
  `overview` (cheap, module-level, needed as the base of `in_context`).
- **D5 — view names.** `collapsed / expanded / plan / changes` (from the
  idea) or `overview / detail / in_context / changes_only`? `plan` and
  `changes` both read as "the plan", and `collapsed` / `expanded` clash with
  `<details>` collapsing. **Recommendation: the new names.**

## Existing tools (researched)

No existing tool combines planned changes, module containers, good Azure
support and offline CI — and none emits Eraser code from a plan.

| Tool | Plan changes | Modules as containers | Azure | Output | Status |
|---|---|---|---|---|---|
| Rover | ✅ | ✅ nested | any | web UI / SVG | dormant since 2022 |
| terraform-plan-visualizer | ✅ | ✅ | any | browser app, no CLI | tiny |
| terraform-visual | ✅ | ? | any | HTML | low activity |
| Inkdrop | ✅ | ✗ | AWS only | SVG on PRs | active |
| Pluralith | ✅ | ✓ | yes | own UI / API key | likely dormant |
| Terravision | ✗ | ✗ (RG/VNet/subnet) | ✅ strong | PNG / SVG / draw.io | very active (see D6) |
| Terramaid | ✗ | ✗ | any | Mermaid | archived |
| Inframap, Blast Radius, `terraform graph` | ✗ | ✗ | weak | DOT / d3 | mixed |
| Brainboard, Cloudcraft, Hava, Holori, Overmind | SaaS; mostly live-account scans; Azure weak or AWS-only | | | | |
| D2 (d2lang) | — (a renderer) | ✅ | icons by URL | SVG / PNG offline, Go library | active, MPL-2.0 |

D2 is the only open-source path to real icons without a SaaS; noted as a
possible third renderer, not planned.

## Testing the renderers

`.github/workflows/diagrams.yml` — two jobs, beside the unit and golden
tests. Both write the rendered diagrams to the job's **step summary**, so
every run demonstrates the feature:

- **Eraser** — renders the azurerm fixture's (`state_ops_plan.json`)
  `changes_only` diagram through the API (`ERASER_API_TOKEN` secret): asserts
  every resource node carries its Azure icon, embeds the image (public URL —
  fine for synthetic fixtures) and an editable-file link in the step
  summary, uploads `changes_only.png` as an artifact. One render (~$0.20)
  per run; runs only when diagram code, the icon table or a fixture changes;
  skipped with a notice when the secret is absent (forks).
- **Mermaid** — every view of both fixtures inline in the step summary, and
  each rendered with `@mermaid-js/mermaid-cli` (headless Chrome on the
  runner), failing on any parse or render error. Plus a one-off manual check
  of GitHub rendering in a PR body / comment, inside `<details>`, dark mode.

The links fixture (`diagram_plan.json`) is real terraform output but uses
`terraform_data`, which has no icon — an azurerm plan needs Azure
credentials to generate. So the icon demonstration uses the azurerm fixture,
and the links demonstration the terraform_data one.

## Phasing

1. **Fixture** *(built: `testdata/diagram/{base,change}/`,
   `scripts/gen-diagram-fixture.sh`, `testdata/diagram_plan.{json,txt}`,
   coverage pinned by `internal/core/diagram_fixture_test.go`)* — commit the purpose-built multi-module Terraform config, a
   regeneration script, and the plan JSON + text it produces (real
   `terraform show` output, never hand-written; `terraform_data` only, no
   provider; generated IDs normalised to stable placeholders). Covers links,
   `depends_on`, `for_each`, `count`, nested modules, root resources, a
   deferred data-source read, create / update / delete / replace / move /
   whole-module move / forget, and a configured-but-empty call. No code.
   (No existing fixture has a single `references` entry.)
2. **Core groundwork** — decode the plan once; keep `mode` and `deposed`;
   registry colour fields; `core.WorstChange`; icon table in presets +
   config override. No output change.
3. **Topology** — scoped links, nested sources, unchanged counts, root
   pseudo-call, schema v3, v2 round-trip tests, `BuildTree` attachment,
   benchmark on a thousands-of-resources plan.
4. **Eraser renderer** — `diagram` block (`format=eraser`), `overview` +
   `changes_only` + `in_context`, legend, aggregation, escaping, size budget,
   `output.diagram`, default-template section (off), `--target eraser`,
   goldens. **Eraser CI test** (needs `ERASER_API_TOKEN`).
5. **Mermaid renderer** — `format=mermaid`, same views, `--target mermaid`.
   **Mermaid CI test**, then the manual GitHub rendering check.
6. **Eraser delivery action** — file link / PNG artifact / PR-branch PNG,
   with the cost controls.
7. **(If D6 = a)** `detail` view and intra-module links.

## Out of scope

- Cross-report (cross-subscription / account) links.
- Links for deleted / forgotten modules (no config in the plan).
- Resource-attribute-level diagrams (e.g. NSG rule flows).
