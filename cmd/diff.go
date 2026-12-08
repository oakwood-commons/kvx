package cmd

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/go-logr/logr"
	"github.com/spf13/cobra"

	"github.com/oakwood-commons/kvx/internal/formatter"
	"github.com/oakwood-commons/kvx/internal/ui"
	"github.com/oakwood-commons/kvx/pkg/core"
	"github.com/oakwood-commons/kvx/pkg/diff"
	"github.com/oakwood-commons/kvx/pkg/logger"
	"github.com/oakwood-commons/kvx/pkg/tui"
)

// ExitCodeError carries an explicit process exit status from a Cobra command
// without calling os.Exit inside RunE, preserving all deferred cleanups.
type ExitCodeError struct {
	Code    int
	Err     error
	Printed bool
}

func (e ExitCodeError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

func (e ExitCodeError) Unwrap() error {
	return e.Err
}

// ExitCode returns the numeric process exit code.
func (e ExitCodeError) ExitCode() int {
	return e.Code
}

type diffOptions struct {
	interactive      bool
	snapshot         bool
	output           string
	expression       string
	whereExpr        string
	autoDecode       string
	arrayKey         string
	pathArrayKeys    []string
	ignorePaths      []string
	includeUnchanged bool
	groupTopLevel    bool
	exitCode         bool
	noColor          bool
	startKeys        []string
	width            int
	height           int
	keyMode          string
	themeName        string
	configFile       string
	debug            bool
}

var diffEntriesColumnOrder = []string{"group", "path", "kind", "before", "after", "detail"}

func newDiffCmd() *cobra.Command {
	var opts diffOptions

	cmd := &cobra.Command{
		Use:   "diff <left> <right>",
		Short: "Compare two structured documents across formats",
		Long: "Perform a key-order-independent structural diff between two files or stdin ('-') " +
			"across JSON, YAML, TOML, NDJSON, CSV, and Bearer JWTs.",
		Example: strings.Join([]string{
			"  kvx diff a.yaml b.json",
			"  kvx diff old.yaml new.yaml --array-key name",
			"  kvx diff left.json right.json --auto-decode eager --ignore-path 'metadata.updatedAt'",
			"  kvx diff a.yaml b.yaml --exit-code",
			"  kvx diff a.yaml b.yaml -o table -w '_.kind == \"modified\"'",
			"  kvx diff a.yaml b.yaml -i",
		}, "\n"),
		SilenceErrors: true,
		SilenceUsage:  true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 2 {
				err := fmt.Errorf("accepts 2 arg(s), received %d", len(args))
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), err)
				return ExitCodeError{Code: 2, Err: err, Printed: true}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDiff(cmd, args, &opts)
		},
	}

	cmd.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		_, _ = fmt.Fprintln(c.ErrOrStderr(), err)
		return ExitCodeError{Code: 2, Err: err, Printed: true}
	})
	defaultHelp := (&cobra.Command{}).HelpFunc()
	cmd.SetHelpFunc(func(c *cobra.Command, a []string) {
		_, _ = fmt.Fprint(c.OutOrStdout(), helpAboutHeader())
		defaultHelp(c, a)
	})

	f := cmd.Flags()
	f.BoolVarP(&opts.interactive, "interactive", "i", false, "open interactive side-by-side diff view")
	f.BoolVar(&opts.snapshot, "snapshot", false, "render a single interactive diff TUI frame and exit")
	f.StringVarP(&opts.output, "output", "o", "auto", "output format: auto|text|json|yaml|table|list|tree|csv|toml|mermaid")
	f.StringVarP(&opts.expression, "expression", "e", "", "CEL expression to evaluate against diff output ('_' root)")
	f.StringVarP(&opts.whereExpr, "where", "w", "", "per-item CEL boolean filter over diff entries ('_' is each entry)")
	f.StringVar(&opts.autoDecode, "auto-decode", "", "recursively decode nested JSON/YAML/TOML/NDJSON/JWT strings: eager|lazy|true|disabled")
	f.StringVar(&opts.arrayKey, "array-key", "", "scalar field name used to match array-of-object items by identity (e.g. 'name' or 'id')")
	f.StringArrayVar(&opts.pathArrayKeys, "path-array-key", nil, "per-path array identity key in path=field form (e.g. 'spec.containers=name')")
	f.StringArrayVar(&opts.ignorePaths, "ignore-path", nil, "glob path pattern(s) to ignore during comparison (repeatable)")
	f.BoolVar(&opts.includeUnchanged, "include-unchanged", false, "include unchanged leaf values in the diff report")
	f.BoolVar(&opts.groupTopLevel, "group-top-level", true, "group diff entries by their top-level path segment")
	f.BoolVar(&opts.exitCode, "exit-code", false, "exit with status 1 if differences are found, 0 if identical")
	f.BoolVar(&opts.noColor, "no-color", false, "disable ANSI color output")
	f.StringArrayVar(&opts.startKeys, "press", nil, "simulate startup keys in interactive or snapshot mode (e.g. 'c', '<Alt+c>', '<F8>')")
	f.IntVar(&opts.width, "width", 0, "output width in columns")
	f.IntVar(&opts.height, "height", 0, "output height in rows")
	f.StringVar(&opts.keyMode, "keymap", "", "keybinding mode: vim (default), emacs, or function")
	f.StringVar(&opts.themeName, "theme", "", "theme name (default from config; see 'kvx config theme')")
	f.StringVar(&opts.configFile, "config-file", "", "path to a YAML config file")
	f.BoolVar(&opts.debug, "debug", false, "enable debug diagnostics")

	return cmd
}

func runDiff(cmd *cobra.Command, args []string, opts *diffOptions) error {
	leftArg := args[0]
	rightArg := args[1]

	if leftArg == "-" && rightArg == "-" {
		return failDiffUsage(cmd, errors.New(`stdin ("-") may be used for at most one side of diff, not both <left> and <right>`))
	}

	autoDecodeEnabled, err := parseDiffAutoDecode(opts.autoDecode)
	if err != nil {
		return failDiffUsage(cmd, err)
	}

	pathKeys, err := parsePathArrayKeySpecs(opts.pathArrayKeys)
	if err != nil {
		return failDiffUsage(cmd, err)
	}

	if err := validateDiffOutputFormat(opts.output); err != nil {
		return failDiffUsage(cmd, err)
	}

	resolvedCfgPath := resolveConfigPath(opts.configFile)
	cfg, err := loadMergedConfig(resolvedCfgPath)
	if err != nil && opts.configFile != "" {
		return failDiffUsage(cmd, fmt.Errorf("failed to load config: %w", err))
	}
	applyFunctionExamples(cfg, true)
	if initErr := ui.InitializeThemes(&cfg); initErr != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Warning: Failed to initialize themes: %v\n", initErr)
	}
	themeFlagSet := cmd.Flags().Changed("theme")
	if themeErr := applyThemeFromConfig(cfg, opts.themeName, themeFlagSet); themeErr != nil {
		printThemeSelectionError(cmd.ErrOrStderr(), themeErr)
		return ExitCodeError{Code: 2, Err: themeErr, Printed: true}
	}

	resolvedKeyMode, err := resolveDiffKeyMode(cfg, opts.keyMode)
	if err != nil {
		return failDiffUsage(cmd, err)
	}

	var interactiveOpts []tea.ProgramOption
	if opts.interactive && !opts.snapshot {
		var cleanup func()
		interactiveOpts, cleanup = getProgramOptionsFn()
		defer cleanup()
		if err := ensureInteractiveTerminal(interactiveOpts); err != nil {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), err)
			return ExitCodeError{Code: 1, Err: err, Printed: true}
		}
	}

	lgr := *logger.FromContext(rootCtx)
	stdinReader := cmd.InOrStdin()

	leftData, err := loadDiffSide(leftArg, stdinReader, lgr)
	if err != nil {
		return failDiffUsage(cmd, fmt.Errorf("failed to load left input (%s): %w", leftArg, err))
	}
	rightData, err := loadDiffSide(rightArg, stdinReader, lgr)
	if err != nil {
		return failDiffUsage(cmd, fmt.Errorf("failed to load right input (%s): %w", rightArg, err))
	}

	cmpOpts := []diff.Option{
		diff.WithKind("document"),
		diff.WithRefs(leftArg, rightArg),
		diff.WithGroupTopLevel(opts.groupTopLevel),
		diff.WithIncludeUnchanged(opts.includeUnchanged),
		diff.WithAutoDecode(autoDecodeEnabled),
	}
	if opts.arrayKey != "" {
		cmpOpts = append(cmpOpts, diff.WithArrayKey(opts.arrayKey))
	}
	if len(pathKeys) > 0 {
		cmpOpts = append(cmpOpts, diff.WithPathArrayKeys(pathKeys))
	}
	if len(opts.ignorePaths) > 0 {
		cmpOpts = append(cmpOpts, diff.WithIgnorePaths(splitSpecsOutsideBracketsAndQuotes(opts.ignorePaths)...))
	}

	report := diff.Compare(leftData, rightData, cmpOpts...)

	var engine *core.Engine
	if opts.whereExpr != "" || opts.expression != "" {
		engine, err = core.New()
		if err != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "failed to init evaluator: %v\n", err)
			return ExitCodeError{Code: 1, Err: err, Printed: true}
		}
	}

	if opts.whereExpr != "" {
		filteredReport, filterErr := filterReportEntries(engine, report, opts.whereExpr)
		if filterErr != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "where filter error: %v\n", filterErr)
			if hint := buildWhereHint(filterErr, opts.whereExpr); hint != "" {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), hint)
			}
			return ExitCodeError{Code: 2, Err: filterErr, Printed: true}
		}
		report = filteredReport
	}

	appName := strings.TrimSpace(cfg.About.Name)
	if appName == "" {
		appName = "kvx"
	}

	if opts.snapshot || opts.interactive {
		if runErr := runDiffTUI(cmd, engine, report, cfg, appName, resolvedKeyMode, opts, interactiveOpts); runErr != nil {
			return runErr
		}
	} else {
		if renderErr := renderDiffCLIOutput(cmd, engine, report, cfg, appName, opts); renderErr != nil {
			return renderErr
		}
	}

	if opts.exitCode && report.HasChanges() {
		return ExitCodeError{Code: 1, Printed: true}
	}
	return nil
}

func failDiffUsage(cmd *cobra.Command, err error) error {
	_, _ = fmt.Fprintln(cmd.ErrOrStderr(), err)
	return ExitCodeError{Code: 2, Err: err, Printed: true}
}

func parseDiffAutoDecode(val string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "", "disabled", "false", "0", "none":
		return false, nil
	case "eager", "lazy", "true", "1":
		return true, nil
	default:
		return false, fmt.Errorf("invalid --auto-decode value %q (expected 'eager', 'lazy', 'true', or 'disabled')", val)
	}
}

func splitSpecsOutsideBracketsAndQuotes(specs []string) []string {
	if len(specs) == 0 {
		return nil
	}
	var out []string
	for _, raw := range specs {
		inQuote := false
		escaped := false
		bracketDepth := 0
		start := 0
		for i := range len(raw) {
			ch := raw[i]
			if inQuote {
				if escaped {
					escaped = false
					continue
				}
				if ch == '\\' {
					escaped = true
					continue
				}
				if ch == '"' {
					inQuote = false
				}
				continue
			}
			switch ch {
			case '"':
				inQuote = true
			case '[':
				bracketDepth++
			case ']':
				if bracketDepth > 0 {
					bracketDepth--
				}
			case ',':
				if bracketDepth == 0 {
					if part := strings.TrimSpace(raw[start:i]); part != "" {
						out = append(out, part)
					}
					start = i + 1
				}
			}
		}
		if tail := strings.TrimSpace(raw[start:]); tail != "" {
			out = append(out, tail)
		}
	}
	return out
}

func parsePathArrayKeySpecs(specs []string) (map[string]string, error) {
	expanded := splitSpecsOutsideBracketsAndQuotes(specs)
	if len(expanded) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(expanded))
	for _, spec := range expanded {
		trimmed := strings.TrimSpace(spec)
		if trimmed == "" {
			continue
		}
		eq, sepErr := findPathKeySeparator(trimmed)
		if sepErr != nil || eq <= 0 || eq == len(trimmed)-1 {
			return nil, fmt.Errorf("invalid --path-array-key %q (expected path=field, e.g. 'items=name')", spec)
		}
		pathPart := strings.TrimSpace(trimmed[:eq])
		keyPart := strings.TrimSpace(trimmed[eq+1:])
		if pathPart == "" || keyPart == "" {
			return nil, fmt.Errorf("invalid --path-array-key %q (expected path=field)", spec)
		}
		out[pathPart] = keyPart
	}
	return out, nil
}

// findPathKeySeparator locates the '=' delimiter separating a path pattern from
// its key field name outside bracketed ('[...]') and double-quoted ('"..."')
// path segments so keyed selectors such as 'spec.containers[name=api].ports=port'
// parse without splitting inside '[name=api]'.
func findPathKeySeparator(s string) (int, error) {
	inQuote := false
	escaped := false
	bracketDepth := 0
	sepIdx := -1
	for i := range len(s) {
		ch := s[i]
		if inQuote {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inQuote = false
			}
			continue
		}
		switch ch {
		case '"':
			inQuote = true
		case '[':
			bracketDepth++
		case ']':
			if bracketDepth == 0 {
				return -1, errors.New("unmatched ']'")
			}
			bracketDepth--
		case '=':
			if bracketDepth == 0 {
				if sepIdx != -1 {
					return -1, errors.New("multiple '=' separators")
				}
				sepIdx = i
			}
		}
	}
	if inQuote || bracketDepth != 0 {
		return -1, errors.New("unclosed quote or bracket")
	}
	return sepIdx, nil
}

func validateDiffOutputFormat(format string) error {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "auto", "text", "json", "yaml", "raw", "table", "list", "tree", "csv", "toml", "mermaid":
		return nil
	default:
		return fmt.Errorf("invalid output format %q (expected auto|text|json|yaml|table|list|tree|csv|toml|mermaid)", format)
	}
}

func resolveDiffKeyMode(cfg ui.ThemeConfigFile, flagVal string) (ui.KeyMode, error) {
	if trimmed := strings.TrimSpace(flagVal); trimmed != "" {
		if !ui.IsValidKeyMode(trimmed) {
			return ui.DefaultKeyMode, fmt.Errorf("invalid --keymap %q (expected vim, emacs, or function)", flagVal)
		}
		return ui.KeyMode(trimmed), nil
	}
	if envVal := strings.TrimSpace(os.Getenv("KVX_KEY_MODE")); envVal != "" && ui.IsValidKeyMode(envVal) {
		return ui.KeyMode(envVal), nil
	}
	if cfg.Features.KeyMode != nil && *cfg.Features.KeyMode != "" && ui.IsValidKeyMode(*cfg.Features.KeyMode) {
		return ui.KeyMode(*cfg.Features.KeyMode), nil
	}
	return ui.DefaultKeyMode, nil
}

func loadDiffSide(arg string, stdin io.Reader, lgr logr.Logger) (any, error) {
	if arg == "-" {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("read stdin: %w", err)
		}
		if len(bytes.TrimSpace(data)) == 0 {
			return nil, errors.New("stdin is empty")
		}
		parsed, parseErr := core.LoadRootBytesWithLogger(data, lgr)
		if parseErr == nil {
			switch parsed.(type) {
			case map[string]any, []any:
				return parsed, nil
			}
		}
		if looksLikeCSV(data) {
			return parseCSV(data)
		}
		return parsed, parseErr
	}

	root, _, err := loadInputData([]string{arg}, "", false, nil, lgr)
	return root, err
}

func looksLikeCSV(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] == '{' || trimmed[0] == '[' || bytes.HasPrefix(trimmed, []byte("---")) {
		return false
	}
	reader := csv.NewReader(bytes.NewReader(data))
	records, err := reader.ReadAll()
	if err != nil || len(records) < 2 || len(records[0]) <= 1 {
		return false
	}
	parsed, parseErr := core.LoadRootBytesWithLogger(data, logr.Discard())
	if parseErr == nil {
		switch parsed.(type) {
		case map[string]any, []any:
			return false
		}
	}
	return true
}

func filterReportEntries(engine *core.Engine, report *diff.Report, where string) (*diff.Report, error) {
	entriesNode, err := core.LoadObject(report.Entries)
	if err != nil {
		return nil, err
	}
	entriesSlice, ok := entriesNode.([]any)
	if !ok {
		return report, nil
	}

	out := diff.New(report.Kind, report.LeftRef, report.RightRef)
	if len(entriesSlice) == 0 {
		return out, nil
	}

	ptrToIdx := make(map[uintptr]int, len(entriesSlice))
	for i, item := range entriesSlice {
		if m, isMap := item.(map[string]any); isMap {
			ptrToIdx[reflect.ValueOf(m).Pointer()] = i
		}
	}

	matched, evalErr := engine.EvaluateWhere(where, entriesSlice)
	if evalErr != nil {
		return nil, evalErr
	}
	for _, m := range matched {
		if mMap, isMap := m.(map[string]any); isMap {
			if idx, found := ptrToIdx[reflect.ValueOf(mMap).Pointer()]; found && idx < len(report.Entries) {
				out.Add(report.Entries[idx])
				continue
			}
			if raw, mErr := json.Marshal(mMap); mErr == nil {
				var entry diff.Entry
				if uErr := json.Unmarshal(raw, &entry); uErr == nil {
					out.Add(entry)
				}
			}
		}
	}
	return out, nil
}

func runDiffTUI(
	cmd *cobra.Command,
	engine *core.Engine,
	report *diff.Report,
	cfg ui.ThemeConfigFile,
	appName string,
	km ui.KeyMode,
	opts *diffOptions,
	progOpts []tea.ProgramOption,
) error {
	rootNode, err := core.LoadObject(report)
	if err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "failed to normalize diff report: %v\n", err)
		return ExitCodeError{Code: 1, Err: err, Printed: true}
	}

	snapshotNode := rootNode
	if opts.expression != "" {
		if engine == nil {
			engine, err = core.New()
			if err != nil {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "failed to init evaluator: %v\n", err)
				return ExitCodeError{Code: 1, Err: err, Printed: true}
			}
		}
		projectedNode, evalErr := engine.Evaluate(opts.expression, rootNode)
		if evalErr != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "explore expression error: %v\n", evalErr)
			if hint := buildSuggestion(opts.expression, rootNode); hint != "" {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), hint)
			}
			return ExitCodeError{Code: 2, Err: evalErr, Printed: true}
		}
		snapshotNode = projectedNode
	}

	title := "Diff"
	if report.LeftRef != "" || report.RightRef != "" {
		title = fmt.Sprintf("Diff: %s -> %s", report.LeftRef, report.RightRef)
	}
	ds := &tui.DisplaySchema{
		Version: "v1",
		Diff: &tui.DiffDisplayConfig{
			Title: title,
		},
	}

	tuiCfg := tui.DefaultConfig()
	tuiCfg.AppName = appName
	tuiCfg.Theme = ui.CurrentTheme()
	if menuHasData(cfg.Menu) {
		menuCfg := ui.MenuFromConfig(cfg.Menu, cfg.Features.AllowEditInput)
		tuiCfg.Menu = &menuCfg
	}
	tuiCfg.NoColor = opts.noColor
	tuiCfg.StartKeys = opts.startKeys
	tuiCfg.InitialExpr = opts.expression
	tuiCfg.DisplaySchema = ds
	tuiCfg.KeyMode = string(km)
	tuiCfg.DebugEnabled = opts.debug
	if cfg.Features.AllowEditInput != nil {
		tuiCfg.AllowEditInput = cfg.Features.AllowEditInput
	}
	if cfg.Features.AllowFilter != nil {
		tuiCfg.AllowFilter = cfg.Features.AllowFilter
	}
	if cfg.Features.AllowSuggestions != nil {
		tuiCfg.AllowSuggestions = cfg.Features.AllowSuggestions
	}
	if cfg.Features.AllowIntellisense != nil {
		tuiCfg.AllowIntellisense = cfg.Features.AllowIntellisense
	}

	if opts.snapshot {
		tuiCfg.Apply()
		detW, detH := detectTerminalSize()
		sizing := resolveSnapshotSize(opts.width, opts.height, detW, detH)
		resolvedCfgPath := resolveConfigPath(opts.configFile)
		helpTitle, helpText := loadHelp(resolvedCfgPath, km)
		view := ui.RenderModelSnapshot(snapshotNode, ui.ModelSnapshotConfig{
			Width:       sizing.Width,
			Height:      sizing.Height,
			NoColor:     opts.noColor,
			HelpVisible: snapshotHelpVisible(opts.startKeys),
			StartKeys:   opts.startKeys,
			InitialExpr: opts.expression,
			Root:        rootNode,
			AppName:     appName,
			HelpTitle:   helpTitle,
			HelpText:    helpText,
			Configure: func(m *ui.Model) {
				applySnapshotConfigToModel(m, cfg)
				m.KeyMode = km
				m.DisplaySchema = ds
			},
		})
		_, _ = fmt.Fprint(cmd.OutOrStdout(), view)
		if !strings.HasSuffix(view, "\n") {
			_, _ = fmt.Fprint(cmd.OutOrStdout(), "\n")
		}
		return nil
	}

	if cmd.Flags().Changed("width") {
		tuiCfg.Width = opts.width
	}
	if cmd.Flags().Changed("height") {
		tuiCfg.Height = opts.height
	}

	if runErr := tui.Run(rootNode, tuiCfg, progOpts...); runErr != nil {
		runErr = formatInteractiveError(runErr)
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), runErr)
		return ExitCodeError{Code: 1, Err: runErr, Printed: true}
	}
	return nil
}

func renderDiffCLIOutput(
	cmd *cobra.Command,
	engine *core.Engine,
	report *diff.Report,
	cfg ui.ThemeConfigFile,
	appName string,
	opts *diffOptions,
) error {
	format := strings.ToLower(strings.TrimSpace(opts.output))
	if format == "" {
		format = "auto"
	}

	isEntriesFormat := format == "table" || format == "list" || format == "tree" ||
		format == "csv" || format == "toml" || format == "mermaid"

	// Fast path when no -e projection is supplied.
	if opts.expression == "" {
		switch format {
		case "auto", "text":
			rendered := diff.Render(report, diff.RenderOptions{
				NoColor: opts.noColor,
				Width:   opts.width,
			})
			_, _ = fmt.Fprint(cmd.OutOrStdout(), rendered)
			return nil
		case "json":
			b, err := json.MarshalIndent(report, "", "  ")
			if err != nil {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "failed to marshal json: %v\n", err)
				return ExitCodeError{Code: 1, Err: err, Printed: true}
			}
			_, _ = fmt.Fprint(cmd.OutOrStdout(), string(b)+"\n")
			return nil
		case "yaml", "raw":
			yamlOpts := yamlFormatOptionsFromConfig(cfg)
			node, err := core.LoadObject(report)
			if err != nil {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "failed to normalize report: %v\n", err)
				return ExitCodeError{Code: 1, Err: err, Printed: true}
			}
			s, err := formatter.FormatYAML(node, yamlOpts)
			if err != nil {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "failed to marshal yaml: %v\n", err)
				return ExitCodeError{Code: 1, Err: err, Printed: true}
			}
			_, _ = fmt.Fprint(cmd.OutOrStdout(), s)
			return nil
		}

		entriesNode, err := core.LoadObject(report.Entries)
		if err != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "failed to normalize diff entries: %v\n", err)
			return ExitCodeError{Code: 1, Err: err, Printed: true}
		}
		return emitFormattedDiffNode(cmd, entriesNode, format, cfg, appName, opts)
	}

	// Evaluate -e expression: entries-oriented formats bind '_' to Report.Entries first
	// (falling back to Report for expressions like _.summary), while report-oriented
	// formats bind '_' to Report first (falling back to Report.Entries).
	reportNode, err := core.LoadObject(report)
	if err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "failed to normalize diff report: %v\n", err)
		return ExitCodeError{Code: 1, Err: err, Printed: true}
	}
	entriesNode, err := core.LoadObject(report.Entries)
	if err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "failed to normalize diff entries: %v\n", err)
		return ExitCodeError{Code: 1, Err: err, Printed: true}
	}

	primaryRoot := reportNode
	fallbackRoot := entriesNode
	if isEntriesFormat {
		primaryRoot = entriesNode
		fallbackRoot = reportNode
	}

	evaluated, evalErr := engine.Evaluate(opts.expression, primaryRoot)
	if evalErr != nil {
		if alt, altErr := engine.Evaluate(opts.expression, fallbackRoot); altErr == nil {
			evaluated = alt
			evalErr = nil
		}
	}
	if evalErr != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "explore expression error: %v\n", evalErr)
		if hint := buildSuggestion(opts.expression, primaryRoot); hint != "" {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), hint)
		}
		return ExitCodeError{Code: 2, Err: evalErr, Printed: true}
	}

	if format == "text" {
		format = "auto"
	}
	return emitFormattedDiffNode(cmd, evaluated, format, cfg, appName, opts)
}

func emitFormattedDiffNode(
	cmd *cobra.Command,
	node any,
	format string,
	cfg ui.ThemeConfigFile,
	appName string,
	opts *diffOptions,
) error {
	width := opts.width
	if width <= 0 {
		w, _ := detectTerminalSize()
		width = w
	}

	tblOpts := tui.TableOptions{
		Bordered:    true,
		AppName:     appName,
		Path:        "_",
		Width:       width,
		NoColor:     opts.noColor,
		ColumnOrder: diffEntriesColumnOrder,
	}

	switch format {
	case "json":
		b, err := json.MarshalIndent(node, "", "  ")
		if err != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "failed to marshal json: %v\n", err)
			return ExitCodeError{Code: 1, Err: err, Printed: true}
		}
		_, _ = fmt.Fprint(cmd.OutOrStdout(), string(b)+"\n")
	case "yaml", "raw":
		s, err := formatter.FormatYAML(node, yamlFormatOptionsFromConfig(cfg))
		if err != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "failed to marshal yaml: %v\n", err)
			return ExitCodeError{Code: 1, Err: err, Printed: true}
		}
		_, _ = fmt.Fprint(cmd.OutOrStdout(), s)
	case "toml":
		s, err := tui.MarshalTOML(node)
		if err != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "failed to marshal toml: %v\n", err)
			return ExitCodeError{Code: 1, Err: err, Printed: true}
		}
		_, _ = fmt.Fprint(cmd.OutOrStdout(), s)
	case "csv":
		_, _ = fmt.Fprint(cmd.OutOrStdout(), tui.Render(node, tui.FormatCSV, tblOpts))
	case "table":
		_, _ = fmt.Fprint(cmd.OutOrStdout(), tui.Render(node, tui.FormatTable, tblOpts))
	case "list":
		_, _ = fmt.Fprint(cmd.OutOrStdout(), tui.Render(node, tui.FormatList, tblOpts))
	case "tree":
		_, _ = fmt.Fprint(cmd.OutOrStdout(), tui.Render(node, tui.FormatTree, tblOpts))
	case "mermaid":
		_, _ = fmt.Fprint(cmd.OutOrStdout(), tui.Render(node, tui.FormatMermaid, tblOpts))
	default:
		isCollection, isSimpleArray := classifyNode(node)
		switch {
		case isSimpleArray:
			if elems, ok := node.([]any); ok {
				for _, elem := range elems {
					_, _ = fmt.Fprintln(cmd.OutOrStdout(), formatter.StringifyPreserveNewlines(elem))
				}
				return nil
			}
		case !isCollection:
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), formatter.StringifyPreserveNewlines(node))
			return nil
		}
		out := tui.Render(node, tui.FormatAuto, tblOpts)
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		_, _ = fmt.Fprint(cmd.OutOrStdout(), out)
	}
	return nil
}
