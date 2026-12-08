package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/BlackMesaLTD/tfreport/internal/config"
	"github.com/BlackMesaLTD/tfreport/internal/core"
	"github.com/BlackMesaLTD/tfreport/internal/formatter"
	"github.com/BlackMesaLTD/tfreport/internal/formatter/blocks"
	"github.com/BlackMesaLTD/tfreport/internal/formatter/template"
	"github.com/BlackMesaLTD/tfreport/internal/formatter/templates"
	"github.com/BlackMesaLTD/tfreport/internal/preserve"
	"github.com/BlackMesaLTD/tfreport/internal/presets"
)

var (
	version = "dev"

	flagTarget           string
	flagConfig           string
	flagPlanFile         string
	flagTextPlanFile     string
	flagReportFiles      []string
	flagLabel            string
	flagCustom           []string
	flagPreserve         []string
	flagChangedOnly      bool // deprecated: plain no-ops are excluded by default
	flagIncludeNoOp      bool
	flagDiagramView      string
	flagQuiet            bool
	flagPreviousBodyFile string
)

var rootCmd = &cobra.Command{
	Use:   "tfreport",
	Short: "Transform Terraform plans into human-readable reports",
	Long: `tfreport is a general-purpose Terraform reporting tool that transforms
plan output into structured, human-readable reports for CI/CD pipelines.

Best results — both JSON and text plan (step-summary and pr-comment targets
render native per-resource text blocks only when text is supplied):
  terraform show -json     plan.out > plan.show.json
  terraform show -no-color plan.out > plan.show.txt
  tfreport --plan-file plan.show.json --text-plan-file plan.show.txt --target github-step-summary

Shortcut — the bundled wrapper does both terraform show calls for you:
  tfreport-from-plan plan.out --target github-step-summary

JSON-only (tables and counts; no per-resource text blocks):
  terraform show -json plan.out | tfreport --target github-pr-body
  tfreport --plan-file plan.show.json --target json

Re-ingest a previously exported report (for cross-step pipeline composition):
  tfreport --report-file report.json --target github-step-summary`,
	Version:       version,
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE:          run,
}

func init() {
	rootCmd.Flags().StringVarP(&flagTarget, "target", "t", "markdown", "output target (markdown, github-pr-body, github-pr-comment, github-step-summary, json, labels)")
	rootCmd.Flags().StringVarP(&flagConfig, "config", "c", "", "path to .tfreport.yml config file")
	rootCmd.Flags().StringVarP(&flagPlanFile, "plan-file", "f", "", "read plan JSON from file instead of stdin")
	rootCmd.Flags().StringVar(&flagTextPlanFile, "text-plan-file", "", "path to terraform text plan output (terraform show -no-color plan.out)")
	rootCmd.Flags().StringSliceVar(&flagReportFiles, "report-file", nil, "read previously exported tfreport JSON (repeatable for multi-report aggregation)")
	rootCmd.Flags().StringVar(&flagLabel, "label", "", "subscription/environment label (stored in JSON export)")
	rootCmd.Flags().StringArrayVar(&flagCustom, "custom", nil, "custom key=value metadata (repeatable). Accessible in templates as {{ $r.Custom.<key> }}")
	rootCmd.Flags().StringArrayVar(&flagPreserve, "preserve", nil, "attribute path to preserve on each resource (repeatable). Dotted paths walk nested maps. Sensitive-marked attrs are never preserved. Accessible as {{ $rc.Preserved.<path> }}")
	rootCmd.Flags().StringVar(&flagDiagramView, "diagram-view", "", "plan diagram view for this run: overview, in_context or changes_only (overrides output.diagram.view)")
	rootCmd.Flags().BoolVar(&flagIncludeNoOp, "include-noop", false, "keep plain no-ops (resources with nothing to change) in the report; excluded by default")
	rootCmd.Flags().BoolVar(&flagChangedOnly, "changed-only", false, "deprecated: plain no-ops are now excluded by default; this flag does nothing")
	rootCmd.Flags().BoolVarP(&flagQuiet, "quiet", "q", false, "suppress non-essential output")
	rootCmd.Flags().StringVar(&flagPreviousBodyFile, "previous-body-file", "", "path to the previously-rendered body (e.g. fetched PR body). Use `-` for stdin. When set, preserve regions carry their prior contents forward.")
}

// Execute runs the root command.
func Execute() error {
	return rootCmd.Execute()
}

// SetVersion sets the version string (used by goreleaser).
func SetVersion(v string) {
	version = v
	rootCmd.Version = v
}

func run(cmd *cobra.Command, args []string) error {
	cfg, configDir, err := config.Load(flagConfig)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	if err := checkNoOpFlags(os.Stderr, flagChangedOnly, flagIncludeNoOp); err != nil {
		return err
	}
	if err := applyDiagramView(&cfg, flagDiagramView); err != nil {
		return err
	}
	if keys := cfg.UnknownImpactDefaultKeys(); len(keys) > 0 {
		fmt.Fprintf(os.Stderr, "warning: impact_defaults: ignoring unknown action key(s) %s (valid: create, update, delete, replace, forget, read)\n", strings.Join(keys, ", "))
	}

	// Both --previous-body-file=- and the plan input can consume stdin.
	// Reject the ambiguous combination early with an actionable error
	// instead of letting one eat the other's bytes.
	if flagPreviousBodyFile == "-" && flagPlanFile == "" && len(flagReportFiles) == 0 {
		return fmt.Errorf("--previous-body-file=- conflicts with stdin plan input; supply --plan-file or --report-file when using stdin for the prior body")
	}

	priorRegions, err := loadPreviousBody(flagPreviousBodyFile, cfg.Output.PreserveStrict)
	if err != nil {
		return err
	}

	if len(flagReportFiles) > 1 {
		if len(flagCustom) > 0 {
			return fmt.Errorf("--custom is not supported in multi-report mode; set custom metadata per report at prepare time (when the plan JSON is first ingested)")
		}
		return runMultiReport(cfg, configDir, flagReportFiles, flagTarget, priorRegions)
	}

	var report *core.Report
	if len(flagReportFiles) == 1 {
		report, err = loadReport(flagReportFiles[0])
	} else {
		report, err = buildReportFromPlan(cfg)
		if err == nil && flagLabel != "" {
			report.Label = flagLabel
		}
	}
	if err != nil {
		return err
	}

	if err := applyCustomFlags(report, flagCustom); err != nil {
		return err
	}

	moduleTypeDescriptions, err := loadModuleTypeDescriptions(cfg)
	if err != nil {
		return err
	}

	f, err := formatter.Get(flagTarget)
	if err != nil {
		return err
	}

	if tf, ok := f.(*formatter.TemplateFormatter); ok {
		if err := configureTemplateFormatter(tf, cfg, configDir, report, nil, moduleTypeDescriptions, priorRegions); err != nil {
			return err
		}
	}

	output, err := f.Format(report)
	if err != nil {
		return fmt.Errorf("formatting report: %w", err)
	}

	merged, err := preserve.Reconcile(output, priorRegions)
	if err != nil {
		return fmt.Errorf("reconciling preserve regions: %w", err)
	}

	fmt.Print(merged)
	return nil
}

func runMultiReport(cfg config.Config, configDir string, paths []string, target string, priorRegions map[string]preserve.Region) error {
	f, err := formatter.Get(target)
	if err != nil {
		return err
	}

	mf, ok := f.(formatter.MultiReportFormatter)
	if !ok {
		return fmt.Errorf("target %q does not support multiple report files", target)
	}

	reports, err := loadReports(paths)
	if err != nil {
		return err
	}

	moduleTypeDescriptions, err := loadModuleTypeDescriptions(cfg)
	if err != nil {
		return err
	}

	if tf, ok := f.(*formatter.TemplateFormatter); ok {
		if err := configureTemplateFormatter(tf, cfg, configDir, nil, reports, moduleTypeDescriptions, priorRegions); err != nil {
			return err
		}
	}

	output, err := mf.FormatMulti(reports)
	if err != nil {
		return fmt.Errorf("formatting multi-report: %w", err)
	}

	merged, err := preserve.Reconcile(output, priorRegions)
	if err != nil {
		return fmt.Errorf("reconciling preserve regions: %w", err)
	}

	fmt.Print(merged)
	return nil
}

// configureTemplateFormatter fills in the BlockContext, wires the sandboxed
// include function, and resolves the user template override (inline/file/sections).
func configureTemplateFormatter(
	tf *formatter.TemplateFormatter,
	cfg config.Config,
	configDir string,
	report *core.Report,
	reports []*core.Report,
	moduleTypeDescriptions map[string]string,
	priorRegions map[string]preserve.Region,
) error {
	effOut := cfg.EffectiveOutput(tf.Target)
	budget := &blocks.TextPlanBudget{Remaining: stepSummaryBudgetBytes(effOut)}
	ctx := &blocks.BlockContext{
		Target:                 tf.Target,
		Report:                 report,
		Reports:                reports,
		Output:                 outputOptions(effOut),
		NoteResolver:           cfg.AttributeNoteResolver(),
		ModuleTypeDescriptions: moduleTypeDescriptions,
		TextBudget:             budget,
		DiagramBudget:          &blocks.TextPlanBudget{Remaining: blocks.DiagramBudgetFor(tf.Target)},
		ResourceIcons:          diagramIcons(cfg, append([]*core.Report{report}, reports...)...),
		ModuleTypeIcons:        cfg.ModuleTypeEraserIcons(),
		ConfigDir:              configDir,
		PriorRegions:           priorRegions,
	}
	if report != nil {
		ctx.DisplayNames = report.DisplayNames
		ctx.Tree = core.BuildTree(report)
	} else if len(reports) > 0 && reports[0] != nil {
		ctx.DisplayNames = reports[0].DisplayNames
		ctx.Tree = core.BuildTree(reports...)
	}

	// Preset resolvers are only available when building from plan (not from
	// already-serialized report JSON). Populate them when we have the presets.
	if len(flagReportFiles) == 0 && len(cfg.Presets) > 0 {
		var loaded []*presets.Preset
		for _, name := range cfg.Presets {
			if p, _ := presets.Load(name); p != nil {
				loaded = append(loaded, p)
			}
		}
		if len(loaded) > 0 {
			ctx.ForceNewResolver = presets.ForceNewResolver(loaded...)
			ctx.DescriptionResolver = presets.DescriptionResolver(loaded...)
		}
	}

	tf.Context = ctx
	tf.Engine = template.New(blocks.Default()).
		WithIncludeFunc(template.MakeIncludeFunc(configDir))

	// Resolve user template override for this target.
	tc, ok := cfg.Output.Targets[tf.Target]
	if !ok || tc.IsZero() {
		return nil
	}
	override, err := resolveUserTemplate(tc, configDir, tf.Target, len(reports) > 1)
	if err != nil {
		return err
	}
	tf.UserTemplate = override
	return nil
}

// resolveUserTemplate produces the template text that should override the
// embedded default for a target. Returns empty string to fall back to the
// default (e.g. when only sections filtering is requested and markers
// aren't present).
func resolveUserTemplate(tc config.TargetConfig, configDir, target string, multi bool) (string, error) {
	switch {
	case tc.Template != "":
		return tc.Template, nil
	case tc.TemplateFile != "":
		abs, err := resolveTemplatePath(configDir, tc.TemplateFile)
		if err != nil {
			return "", err
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			return "", fmt.Errorf("reading template_file: %w", err)
		}
		return string(data), nil
	case !tc.Sections.IsZero():
		defaultText := templates.Default(target, multi)
		return template.ApplySections(defaultText, template.SectionSelector{
			Show: tc.Sections.Show,
			Hide: tc.Sections.Hide,
		})
	}
	return "", nil
}

// resolveTemplatePath applies the same sandbox rules as the include function:
// relative to configDir, no absolute paths, no traversal outside configDir.
func resolveTemplatePath(configDir, relPath string) (string, error) {
	if configDir == "" {
		return "", fmt.Errorf("template_file: no config directory available")
	}
	if filepath.IsAbs(relPath) {
		return "", fmt.Errorf("template_file: absolute paths not permitted: %q", relPath)
	}
	abs, err := filepath.Abs(configDir)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	joined := filepath.Join(abs, filepath.Clean(relPath))
	sep := string(os.PathSeparator)
	if joined != abs && !strings.HasPrefix(joined, abs+sep) {
		return "", fmt.Errorf("template_file: path escapes config directory: %q", relPath)
	}
	return joined, nil
}

// applyCustomFlags parses --custom entries and merges them onto
// report.Custom. CLI values take precedence over any Custom map already
// present on the report (relevant when loaded from a --report-file whose
// JSON already contains custom metadata). A nil or empty flag list is a
// no-op. Parse errors bubble up with the offending entry.
func applyCustomFlags(report *core.Report, flags []string) error {
	custom, err := parseCustomFlags(flags)
	if err != nil {
		return err
	}
	if len(custom) == 0 {
		return nil
	}
	if report.Custom == nil {
		report.Custom = custom
		return nil
	}
	for k, v := range custom {
		report.Custom[k] = v
	}
	return nil
}

// resolvePreserveAttributes merges --preserve CLI flags with the
// output.preserve_attributes config list. CLI wins when both are set
// (per DEC-1c / REQ-2). An empty CLI flag falls back to the config list.
func resolvePreserveAttributes(cliFlags, cfgList []string) []string {
	if len(cliFlags) > 0 {
		return cliFlags
	}
	return cfgList
}

// parseCustomFlags converts a slice of "key=value" strings from the
// --custom flag into a map. Empty input returns nil. Entries without an
// `=` return a helpful error naming the offending entry; empty keys are
// rejected. Later occurrences of the same key overwrite earlier ones.
func parseCustomFlags(entries []string) (map[string]string, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(entries))
	for _, entry := range entries {
		eq := strings.IndexByte(entry, '=')
		if eq < 0 {
			return nil, fmt.Errorf("--custom %q: expected key=value", entry)
		}
		key := strings.TrimSpace(entry[:eq])
		if key == "" {
			return nil, fmt.Errorf("--custom %q: key must not be empty", entry)
		}
		out[key] = entry[eq+1:]
	}
	return out, nil
}

func outputOptions(out config.OutputConfig) blocks.OutputOptions {
	return blocks.OutputOptions{
		MaxResourcesInSummary: out.MaxResourcesInSummary,
		GroupSubmodules:       out.GroupSubmodules,
		SubmoduleDepth:        out.SubmoduleDepth,
		StepSummaryMaxKB:      out.StepSummaryMaxKB,
		CodeFormat:            out.CodeFormat,
		ChangedAttrsDisplay:   out.ChangedAttrsDisplay,
		CollapseUnchanged:     out.CollapseUnchanged,
		UnchangedContext:      out.UnchangedContext,
		Diagram:               diagramOptions(out.Diagram),
	}
}

// diagramOptions resolves output.diagram onto the documented defaults.
func diagramOptions(d config.DiagramConfig) blocks.DiagramOptions {
	o := blocks.DefaultDiagramOptions()
	if d.Enabled != nil {
		o.Enabled = *d.Enabled
	}
	if d.View != "" {
		o.View = d.View
	}
	if d.Format != "" {
		o.Format = d.Format
	}
	if d.Direction != "" {
		o.Direction = d.Direction
	}
	if d.GroupSameTypeAbove != nil {
		o.GroupSameTypeAbove = *d.GroupSameTypeAbove
	}
	if d.Neighbors != nil {
		o.Neighbors = *d.Neighbors
	}
	if d.Imports != "" {
		o.Imports = d.Imports
	}
	return o
}

// diagramIcons maps resource type → Eraser icon. Sources, in order:
// presets named in config; then the built-in preset of every provider whose
// resources appear in the reports (azurerm_* → azurerm), so icons follow
// the resource's own type with no config; then resources.<type>.icon
// overrides, which always win.
func diagramIcons(cfg config.Config, reports ...*core.Report) map[string]string {
	icons := map[string]string{}
	add := func(p *presets.Preset) {
		for t, ic := range presets.EraserIcons(p) {
			if _, seen := icons[t]; !seen {
				icons[t] = ic
			}
		}
	}
	loaded := map[string]bool{}
	for _, name := range cfg.Presets {
		if p, err := presets.Load(name); err == nil && p != nil {
			add(p)
			loaded[name] = true
		}
	}
	for _, provider := range reportProviders(reports...) {
		if loaded[provider] {
			continue
		}
		if p, err := presets.Load(provider); err == nil && p != nil {
			add(p)
			loaded[provider] = true
		}
	}
	for t, ic := range cfg.ResourceEraserIcons() {
		icons[t] = ic
	}
	return icons
}

// reportProviders returns the provider prefixes ("azurerm", "aws", …) of
// every resource type in the reports, including unchanged types recorded
// in the topology. Sorted, deduplicated.
func reportProviders(reports ...*core.Report) []string {
	seen := map[string]bool{}
	note := func(resourceType string) {
		resourceType = strings.TrimPrefix(resourceType, "data.")
		if i := strings.IndexByte(resourceType, '_'); i > 0 {
			seen[resourceType[:i]] = true
		}
	}
	for _, r := range reports {
		if r == nil {
			continue
		}
		for _, mg := range r.ModuleGroups {
			for _, rc := range mg.Changes {
				note(rc.ResourceType)
			}
		}
		if r.Topology != nil {
			for _, c := range r.Topology.Calls {
				for k := range c.Unchanged {
					note(k)
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func stepSummaryBudgetBytes(out config.OutputConfig) int {
	kb := out.StepSummaryMaxKB
	if kb <= 0 {
		kb = 800
	}
	return kb * 1024
}

func loadModuleTypeDescriptions(cfg config.Config) (map[string]string, error) {
	if cfg.ModuleDescriptionsFile == "" {
		return nil, nil
	}
	data, err := os.ReadFile(cfg.ModuleDescriptionsFile)
	if err != nil {
		return nil, fmt.Errorf("reading module descriptions file: %w", err)
	}
	out := make(map[string]string)
	if err := yaml.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("parsing module descriptions file: %w", err)
	}
	return out, nil
}

func loadReports(paths []string) ([]*core.Report, error) {
	reports := make([]*core.Report, 0, len(paths))
	for _, p := range paths {
		r, err := loadReport(p)
		if err != nil {
			return nil, err
		}
		if r.Label == "" {
			r.Label = labelFromFilename(p)
		}
		reports = append(reports, r)
	}
	return reports, nil
}

func labelFromFilename(path string) string {
	base := filepath.Base(path)
	base = strings.TrimSuffix(base, ".json")
	base = strings.TrimPrefix(base, "report-")
	base = strings.TrimPrefix(base, "report_")
	return base
}

func loadReport(path string) (*core.Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading report file: %w", err)
	}
	report, err := core.UnmarshalReport(data)
	if err != nil {
		return nil, fmt.Errorf("parsing report file: %w", err)
	}
	warnNewerSchema(os.Stderr, path, report)
	// Reports exported by tfreport ≤ v0.4.x (or with --include-noop) carry
	// plain no-ops; drop them here so totals match a fresh plan render.
	if !flagIncludeNoOp {
		core.FilterReportable(report)
	}
	return report, nil
}

// applyDiagramView applies --diagram-view to the global diagram config and
// every target override, so it wins everywhere for this run.
func applyDiagramView(cfg *config.Config, view string) error {
	if view == "" {
		return nil
	}
	switch view {
	case "overview", "in_context", "changes_only":
	default:
		return fmt.Errorf("--diagram-view: unknown view %q (valid: overview, in_context, changes_only)", view)
	}
	cfg.Output.Diagram.View = view
	for name, tc := range cfg.Output.Targets {
		if tc.Diagram != nil {
			d := *tc.Diagram
			d.View = view
			tc.Diagram = &d
			cfg.Output.Targets[name] = tc
		}
	}
	return nil
}

// checkNoOpFlags validates the no-op flags: --changed-only is deprecated
// (its behaviour is the default) and contradicts --include-noop.
func checkNoOpFlags(w io.Writer, changedOnly, includeNoOp bool) error {
	if changedOnly && includeNoOp {
		return fmt.Errorf("--changed-only and --include-noop contradict each other; drop --changed-only (plain no-ops are excluded by default)")
	}
	if changedOnly {
		fmt.Fprintln(w, "warning: --changed-only is deprecated — plain no-ops are now excluded by default; remove the flag (use --include-noop to keep them)")
	}
	return nil
}

// warnNewerSchema flags a report exported by a newer tfreport: it may carry
// actions or fields this build renders incompletely (e.g. no PR label).
func warnNewerSchema(w io.Writer, path string, r *core.Report) {
	if r.SchemaVersion > core.ReportSchemaVersion {
		fmt.Fprintf(w, "warning: %s uses report schema v%d; this tfreport understands up to v%d — upgrade tfreport for complete output\n",
			path, r.SchemaVersion, core.ReportSchemaVersion)
	}
}

func buildReportFromPlan(cfg config.Config) (*core.Report, error) {
	planJSON, err := readPlanJSON()
	if err != nil {
		return nil, fmt.Errorf("reading plan JSON: %w", err)
	}
	report, err := buildReportFromBytes(cfg, planJSON, flagTextPlanFile, flagIncludeNoOp, flagPreserve)
	if err != nil {
		return nil, err
	}
	reportDiagnostics(os.Stderr, report, flagTextPlanFile != "", flagQuiet)
	return report, nil
}

// missingTextSample caps how many addresses the missing-text warning names.
const missingTextSample = 5

// reportDiagnostics writes a one-line summary of what the report contains
// (reportable resources, plain no-ops, state operations) and warns when a
// text plan was supplied but some reportable resources got no block — the
// symptom of terraform output tfreport can't parse, which would otherwise
// silently drop those resources from text_plan sections. quiet suppresses
// the summary line; warnings always print.
func reportDiagnostics(w io.Writer, r *core.Report, textPlanGiven, quiet bool) {
	reportable, plainNoOps := 0, 0
	var missing []string
	for _, mg := range r.ModuleGroups {
		for _, rc := range mg.Changes {
			if !rc.IsReportable() {
				plainNoOps++
				continue
			}
			reportable++
			if textPlanGiven && r.TextPlanBlocks[rc.Address] == "" {
				missing = append(missing, rc.Address)
			}
		}
	}

	line := fmt.Sprintf("tfreport: %d reportable resource(s)", reportable)
	switch {
	case r.PlainNoOpsDropped > 0:
		line += fmt.Sprintf(", %d plain no-op(s) excluded", r.PlainNoOpsDropped)
	case plainNoOps > 0:
		line += fmt.Sprintf(", %d plain no-op(s) included", plainNoOps)
	}
	var ops []string
	for _, op := range core.StateOpOrder {
		if n := r.StateOpCounts[op]; n > 0 {
			ops = append(ops, fmt.Sprintf("%d %s", n, op))
		}
	}
	if len(ops) > 0 {
		line += "; Terraform-only: " + strings.Join(ops, ", ")
	}
	if !quiet {
		fmt.Fprintln(w, line)
	}

	if len(missing) > 0 {
		sample := missing
		more := ""
		if len(sample) > missingTextSample {
			more = fmt.Sprintf(", … %d more", len(sample)-missingTextSample)
			sample = sample[:missingTextSample]
		}
		fmt.Fprintf(w, "warning: %d reportable resource(s) have no text-plan block: %s%s\n", len(missing), strings.Join(sample, ", "), more)
	}
}

// buildReportFromBytes runs the full plan pipeline over plan JSON bytes plus
// an optional text plan file. Shared by the root render path and `inspect`.
func buildReportFromBytes(cfg config.Config, planJSON []byte, textPlanFile string, includeNoOp bool, preserve []string) (*core.Report, error) {
	if !json.Valid(planJSON) {
		return nil, fmt.Errorf("input is not valid JSON")
	}

	opts := core.ReportOptions{
		IncludeNoOp:        includeNoOp,
		ImpactOverrides:    cfg.ImpactOverrides(),
		PreserveAttributes: resolvePreserveAttributes(preserve, cfg.Output.PreserveAttributes),
		Warn: func(msg string) {
			fmt.Fprintln(os.Stderr, msg)
		},
	}

	if len(cfg.Presets) > 0 {
		var loadedPresets []*presets.Preset
		for _, name := range cfg.Presets {
			p, err := presets.Load(name)
			if err != nil {
				return nil, fmt.Errorf("loading preset %q: %w", name, err)
			}
			loadedPresets = append(loadedPresets, p)
		}
		opts.DisplayNames = presets.DisplayNames(loadedPresets...)
		opts.DescriptionResolver = presets.DescriptionResolver(loadedPresets...)

		forceNewResolver := presets.ForceNewResolver(loadedPresets...)
		opts.AttributeResolver = chainResolvers(cfg, forceNewResolver)
	} else {
		opts.AttributeResolver = chainResolvers(cfg, nil)
	}

	if opts.DisplayNames == nil {
		opts.DisplayNames = make(map[string]string)
	}
	for resType := range cfg.Resources {
		if dn := cfg.ResourceDisplayName(resType); dn != "" {
			opts.DisplayNames[resType] = dn
		}
	}

	if len(cfg.Modules) > 0 {
		opts.ModuleDescriptions = make(map[string]string)
		for name, mc := range cfg.Modules {
			opts.ModuleDescriptions[name] = mc.Description
		}
	}

	report, err := core.GenerateReport(planJSON, opts)
	if err != nil {
		return nil, fmt.Errorf("generating report: %w", err)
	}

	if textPlanFile != "" {
		textData, err := os.ReadFile(textPlanFile)
		if err != nil {
			return nil, fmt.Errorf("reading text plan file: %w", err)
		}
		report.TextPlanBlocks = core.ParseTextPlan(string(textData))
	}

	return report, nil
}

func chainResolvers(cfg config.Config, forceNewResolver func(string, string) (bool, bool)) core.AttributeResolver {
	return func(resourceType, attrName string) (core.Impact, bool) {
		if impact, ok := cfg.AttributeImpact(resourceType, attrName); ok {
			return impact, true
		}
		// Expanded block-set keys ("security_rule[x].priority") inherit any
		// override on their base attribute; cosmetic keys (".format",
		// ".order") are functionally no-ops and resolve to none.
		if base := core.BaseAttributeKey(attrName); base != attrName {
			if impact, ok := cfg.AttributeImpact(resourceType, base); ok {
				return impact, true
			}
		}
		// Object-style rule resources: "security_rule[x].priority" on an
		// azurerm_network_security_rule still honours an override on "priority".
		if field := core.FieldOfAttributeKey(attrName); field != "" {
			if impact, ok := cfg.AttributeImpact(resourceType, field); ok {
				return impact, true
			}
		}
		if core.IsCosmeticKey(attrName) {
			return core.ImpactNone, true
		}
		if forceNewResolver != nil {
			if forceNew, found := forceNewResolver(resourceType, attrName); found && forceNew {
				return core.ImpactCritical, true
			}
		}
		return "", false
	}
}

func readPlanJSON() ([]byte, error) {
	if flagPlanFile != "" {
		return os.ReadFile(flagPlanFile)
	}

	stat, err := os.Stdin.Stat()
	if err != nil {
		return nil, fmt.Errorf("checking stdin: %w", err)
	}

	if (stat.Mode() & os.ModeCharDevice) != 0 {
		return nil, fmt.Errorf("no input: pipe plan JSON via stdin or use --plan-file / --report-file")
	}

	return io.ReadAll(os.Stdin)
}
