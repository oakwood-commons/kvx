package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"cel.dev/cel-go/cel"
	tea "charm.land/bubbletea/v2"
	"golang.org/x/term"

	"github.com/oakwood-commons/kvx/internal/ui"
	"github.com/oakwood-commons/kvx/pkg/loader"
)

// defaultFallbackTermWidth is used when terminal size cannot be detected.
const defaultFallbackTermWidth = 120

var (
	isTerminalFileFn = func(f *os.File) bool {
		return f != nil && term.IsTerminal(int(f.Fd()))
	}
	canOpenTTYFn = func() bool {
		in, out, err := tea.OpenTTY()
		if err != nil {
			return false
		}
		if in != nil {
			_ = in.Close()
		}
		if out != nil && out != in {
			_ = out.Close()
		}
		return true
	}
)

func hasCustomProgramOptions(opts []tea.ProgramOption) bool {
	for _, opt := range opts {
		if opt != nil {
			return true
		}
	}
	return false
}

// checkInteractiveTTY guards full-screen TUI entrypoints against hanging or emitting
// raw escape sequences when stdout is not a terminal (or when stdin is piped and no
// controlling TTY device is available). Because Bubble Tea v2 tea.ProgramOption
// values are opaque, passing Config.NoTTYGuard or any non-nil tea.ProgramOption
// (including non-I/O options such as tea.WithContext as well as tea.WithoutRenderer,
// tea.WithInput, tea.WithOutput, or WithIO) bypasses the check.
func checkInteractiveTTY(cfg Config, opts []tea.ProgramOption) error {
	if cfg.NoTTYGuard || hasCustomProgramOptions(opts) {
		return nil
	}
	if !isTerminalFileFn(os.Stdout) {
		return ErrNonInteractive
	}
	if !isTerminalFileFn(os.Stdin) && !canOpenTTYFn() {
		return ErrNonInteractive
	}
	return nil
}

// DetectTerminalSize returns the best-effort terminal width and height by probing
// stdout, stderr, and stdin, then falling back to the COLUMNS environment variable.
// If detection fails completely, returns generous defaults (120, 24) to avoid
// overly narrow output in CI or non-TTY environments.
//
// This is useful for library consumers who want auto-sizing behavior:
//
//	width, _ := tui.DetectTerminalSize()
//	fmt.Print(tui.RenderBorderedTable(data, tui.BorderedTableOptions{Width: width}))
//
// Alternatively, pass Width: 0 to RenderBorderedTable for automatic detection.
func DetectTerminalSize() (width int, height int) {
	fds := []uintptr{os.Stdout.Fd(), os.Stderr.Fd(), os.Stdin.Fd()}
	for _, fd := range fds {
		if w, h, err := term.GetSize(int(fd)); err == nil && (w > 0 || h > 0) {
			return w, h
		}
	}
	if col := os.Getenv("COLUMNS"); col != "" {
		if w, err := strconv.Atoi(col); err == nil && w > 0 {
			return w, 0
		}
	}
	return defaultFallbackTermWidth, 24
}

// ExpressionProvider matches the UI expression provider interface.
type ExpressionProvider interface {
	Evaluate(expr string, root interface{}) (interface{}, error)
	DiscoverSuggestions() []string
	IsExpression(expr string) bool
}

// SetExpressionProvider sets a global expression provider for the TUI.
// Host applications can call this before launching the UI to plug in a custom evaluator.
func SetExpressionProvider(p ExpressionProvider) {
	ui.SetExpressionProvider(p)
}

// ResetExpressionProvider restores the default CEL expression provider.
// Useful for testing or resetting state.
func ResetExpressionProvider() {
	ui.ResetExpressionProvider()
}

// DefaultExpressionProvider returns the built-in CEL-based provider.
func DefaultExpressionProvider() ExpressionProvider {
	return ui.DefaultExpressionProvider()
}

// NewCELExpressionProvider creates an ExpressionProvider from a CEL environment
// (cel.dev/cel-go/cel). This helper makes it easy to use custom CEL environments
// (with extended functions) with the TUI. The environment should include the "_"
// variable for root data access.
//
// exampleHints is optional and can provide helpful usage examples for functions.
// For example: map[string]string{"myFunc": "e.g. myFunc(arg)"}
//
// Example:
//
//	import "cel.dev/cel-go/cel"
//
//	env, _ := cel.NewEnv(
//	    cel.Variable("_", cel.DynType),
//	    cel.Function("myFunc", ...),
//	)
//	provider := tui.NewCELExpressionProvider(env, nil)
//	tui.SetExpressionProvider(provider)
func NewCELExpressionProvider(env *cel.Env, exampleHints map[string]string) ExpressionProvider {
	return ui.NewCELExpressionProvider(env, exampleHints)
}

// RunResult reports session exit metadata from an interactive TUI run.
type RunResult struct {
	// PrintedToStdout is true when the session exited via the output action
	// (p / Alt+p / F11) and wrote output to os.Stdout.
	PrintedToStdout bool
}

// Run starts the shell-backed Bubble Tea TUI with the provided root data and config.
// Host applications can pass optional tea.ProgramOption values to control IO.
// Returns ErrNonInteractive when no interactive terminal is available unless
// cfg.NoTTYGuard is true or any non-nil tea.ProgramOption (including non-I/O
// options such as tea.WithContext) is supplied.
func Run(root interface{}, cfg Config, opts ...tea.ProgramOption) error {
	return runWithContext(context.Background(), root, cfg, opts...)
}

// RunWithResult starts the shell-backed Bubble Tea TUI with the provided root
// data and config, returning RunResult to report whether output was written to
// os.Stdout via the output action.
func RunWithResult(root interface{}, cfg Config, opts ...tea.ProgramOption) (RunResult, error) {
	return RunWithResultContext(context.Background(), root, cfg, opts...)
}

// RunWithResultContext starts the shell-backed Bubble Tea TUI with context
// cancellation support and returns RunResult to report whether output was
// written to os.Stdout via the output action.
func RunWithResultContext(ctx context.Context, root interface{}, cfg Config, opts ...tea.ProgramOption) (RunResult, error) {
	return runWithResultContext(ctx, root, cfg, opts...)
}

func runWithContext(ctx context.Context, root interface{}, cfg Config, opts ...tea.ProgramOption) error {
	_, err := runWithResultContext(ctx, root, cfg, opts...)
	return err
}

func runWithResultContext(ctx context.Context, root interface{}, cfg Config, opts ...tea.ProgramOption) (RunResult, error) {
	if err := checkInteractiveTTY(cfg, opts); err != nil {
		return RunResult{}, err
	}

	cfg.Apply()

	appName := strings.TrimSpace(cfg.AppName)
	if appName == "" {
		appName = "kvx"
	}

	menu := ui.DefaultMenuConfig()
	if cfg.Menu != nil {
		menu = *cfg.Menu
	}
	allowEdit := true
	if cfg.AllowEditInput != nil {
		allowEdit = *cfg.AllowEditInput
	}

	helpTitle := "Help"
	if strings.TrimSpace(cfg.HelpAboutTitle) != "" {
		helpTitle = strings.TrimSpace(cfg.HelpAboutTitle)
	}
	km := ui.DefaultKeyMode
	if cfg.KeyMode != "" && ui.IsValidKeyMode(cfg.KeyMode) {
		km = ui.KeyMode(cfg.KeyMode)
	}
	helpText := strings.TrimSpace(strings.Join(cfg.HelpAboutLines, "\n"))
	if helpText == "" {
		helpText = strings.TrimSpace(ui.GenerateHelpText(menu, allowEdit, cfg.HelpNavigationDescriptions, km))
	}

	configure := func(m *ui.Model) {
		configureModelFromConfig(m, cfg)
	}

	printed, err := ui.RunModelWithResultContext(ctx, appName, root, helpTitle, helpText, cfg.DebugEnabled, cfg.DebugSink, cfg.InitialExpr, cfg.Width, cfg.Height, cfg.StartKeys, cfg.NoColor, cfg.ExprModeEntryHelp, cfg.FunctionHelpOverrides, configure, opts...)
	return RunResult{PrintedToStdout: printed}, err
}

// RunForm launches a schema-driven interactive form (x-kvx-form), exits the
// Bubble Tea alt-screen cleanly on submit or cancel, and returns the resulting
// FormResult so host CLIs can execute commands on normal stdout/stderr.
// Returns ErrNonInteractive when no interactive terminal is available unless
// cfg.NoTTYGuard is true or any non-nil tea.ProgramOption (including non-I/O
// options such as tea.WithContext) is supplied.
func RunForm(initialValues map[string]any, schemaJSON []byte, cfg Config, opts ...tea.ProgramOption) (*FormResult, error) {
	if len(schemaJSON) > 0 {
		if ds, dsErr := ParseDisplaySchema(schemaJSON); dsErr == nil {
			cfg.DisplaySchema = ds
		} else {
			hints, ds, err := ParseSchemaWithDisplay(schemaJSON)
			if err != nil {
				return nil, fmt.Errorf("tui.RunForm: %w", err)
			}
			if ds != nil {
				cfg.DisplaySchema = ds
			}
			if len(hints) > 0 && len(cfg.ColumnHints) == 0 {
				cfg.ColumnHints = hints
			}
		}
	}
	if cfg.DisplaySchema == nil || cfg.DisplaySchema.Form == nil {
		return nil, fmt.Errorf("tui.RunForm: schema with x-kvx-form is required")
	}
	if err := checkInteractiveTTY(cfg, opts); err != nil {
		return nil, err
	}
	// Ensure root form mode activates even if the input schema also declared list/status/graph/plan extensions.
	dsCopy := *cfg.DisplaySchema
	dsCopy.List = nil
	dsCopy.Status = nil
	dsCopy.Graph = nil
	dsCopy.Plan = nil
	cfg.DisplaySchema = &dsCopy

	var root any = map[string]any{}
	if initialValues != nil {
		normalized, err := loader.LoadObject(ui.PreserveExactJSONNumbers(initialValues))
		if err != nil {
			return nil, fmt.Errorf("tui.RunForm: failed to normalize initial values: %w", err)
		}
		if normalized != nil {
			root = normalized
		}
	}

	cfg.Apply()

	appName := strings.TrimSpace(cfg.AppName)
	if appName == "" {
		appName = "kvx"
	}

	menu := ui.DefaultMenuConfig()
	if cfg.Menu != nil {
		menu = *cfg.Menu
	}
	allowEdit := true
	if cfg.AllowEditInput != nil {
		allowEdit = *cfg.AllowEditInput
	}

	helpTitle := "Help"
	if strings.TrimSpace(cfg.HelpAboutTitle) != "" {
		helpTitle = strings.TrimSpace(cfg.HelpAboutTitle)
	}
	km := ui.DefaultKeyMode
	if cfg.KeyMode != "" && ui.IsValidKeyMode(cfg.KeyMode) {
		km = ui.KeyMode(cfg.KeyMode)
	}
	helpText := strings.TrimSpace(strings.Join(cfg.HelpAboutLines, "\n"))
	if helpText == "" {
		helpText = strings.TrimSpace(ui.GenerateHelpText(menu, allowEdit, cfg.HelpNavigationDescriptions, km))
	}

	configure := func(m *ui.Model) {
		configureModelFromConfig(m, cfg)
	}

	res, err := ui.RunModelWithFormResult(
		appName, root, helpTitle, helpText,
		cfg.DebugEnabled, cfg.DebugSink, cfg.InitialExpr,
		cfg.Width, cfg.Height, cfg.StartKeys, cfg.NoColor,
		cfg.ExprModeEntryHelp, cfg.FunctionHelpOverrides,
		configure, opts...,
	)
	if err != nil {
		return nil, err
	}
	if res == nil {
		target := ""
		if cfg.DisplaySchema != nil && cfg.DisplaySchema.Form != nil {
			target = cfg.DisplaySchema.Form.Target
		}
		res = &FormResult{
			Submitted: false,
			Target:    target,
			Values:    map[string]any{},
		}
	}
	return res, nil
}

// RenderSnapshot renders a fullscreen snapshot of the TUI and returns it as a string.
// This is useful for non-interactive display in the alt-screen buffer.
// The caller is responsible for printing to stdout and handling alt-screen transitions.
func RenderSnapshot(root interface{}, cfg Config) string {
	cfg.Apply()

	appName := strings.TrimSpace(cfg.AppName)
	if appName == "" {
		appName = "kvx"
	}

	menu := ui.DefaultMenuConfig()
	if cfg.Menu != nil {
		menu = *cfg.Menu
	}
	allowEdit := true
	if cfg.AllowEditInput != nil {
		allowEdit = *cfg.AllowEditInput
	}

	helpTitle := "Help"
	if strings.TrimSpace(cfg.HelpAboutTitle) != "" {
		helpTitle = strings.TrimSpace(cfg.HelpAboutTitle)
	}
	km := ui.DefaultKeyMode
	if cfg.KeyMode != "" && ui.IsValidKeyMode(cfg.KeyMode) {
		km = ui.KeyMode(cfg.KeyMode)
	}
	helpText := strings.TrimSpace(strings.Join(cfg.HelpAboutLines, "\n"))
	if helpText == "" {
		helpText = strings.TrimSpace(ui.GenerateHelpText(menu, allowEdit, cfg.HelpNavigationDescriptions, km))
	}

	snapCfg := ui.ModelSnapshotConfig{
		Root:        root,
		Width:       cfg.Width,
		Height:      cfg.Height,
		NoColor:     cfg.NoColor,
		HideFooter:  cfg.HideFooter,
		StartKeys:   cfg.StartKeys,
		AppName:     appName,
		HelpTitle:   helpTitle,
		HelpText:    helpText,
		ColumnHints: toFormatterHints(cfg.ColumnHints),
	}
	if cfg.InitialExpr != "" {
		snapCfg.InitialExpr = cfg.InitialExpr
	}
	snapCfg.Configure = func(m *ui.Model) {
		configureModelFromConfig(m, cfg)
	}

	return ui.RenderModelSnapshot(root, snapCfg)
}

func configureModelFromConfig(m *ui.Model, cfg Config) {
	if cfg.AllowEditInput != nil {
		m.AllowEditInput = *cfg.AllowEditInput
	}
	if cfg.AllowFilter != nil {
		m.AllowFilter = *cfg.AllowFilter
	}
	if cfg.AllowSuggestions != nil {
		m.AllowSuggestions = *cfg.AllowSuggestions
	}
	if cfg.AllowIntellisense != nil {
		m.AllowIntellisense = *cfg.AllowIntellisense
	}
	if strings.TrimSpace(cfg.KeyHeader) != "" {
		m.KeyHeader = cfg.KeyHeader
	}
	if strings.TrimSpace(cfg.ValueHeader) != "" {
		m.ValueHeader = cfg.ValueHeader
	}
	if strings.TrimSpace(cfg.InputPromptUnfocused) != "" {
		m.InputPromptUnfocused = cfg.InputPromptUnfocused
	}
	if strings.TrimSpace(cfg.InputPromptFocused) != "" {
		m.InputPromptFocused = cfg.InputPromptFocused
	}
	if strings.TrimSpace(cfg.InputPlaceholder) != "" {
		m.InputPlaceholder = cfg.InputPlaceholder
		m.PathInput.Placeholder = cfg.InputPlaceholder
	}
	if strings.TrimSpace(cfg.HelpAboutTitle) != "" {
		m.HelpAboutTitle = cfg.HelpAboutTitle
	}
	if len(cfg.HelpAboutLines) > 0 {
		m.HelpAboutLines = cfg.HelpAboutLines
	}
	if cfg.HelpNavigationDescriptions != nil {
		m.HelpNavigationDescriptions = cfg.HelpNavigationDescriptions
	}
	if cfg.AllowDecode != nil {
		m.AllowDecode = *cfg.AllowDecode
	}
	if cfg.AutoDecode != "" {
		m.AutoDecode = cfg.AutoDecode
	}
	applyColumnHintsToModel(m, cfg)
	if cfg.Done != nil {
		m.DoneChan = cfg.Done
	}
	if cfg.Updates != nil {
		m.UpdatesChan = cfg.Updates
	}
	if cfg.OnStatusInput != nil {
		m.OnStatusInput = cfg.OnStatusInput
	}
	if cfg.OnFormSubmit != nil {
		m.OnFormSubmit = cfg.OnFormSubmit
	}
	if cfg.OnFormPreview != nil {
		m.OnFormPreview = cfg.OnFormPreview
	}
	if cfg.OpenURL != nil {
		m.OpenURLFn = cfg.OpenURL
	}
	if cfg.ExpressionProvider != nil {
		m.ExprProvider = cfg.ExpressionProvider
	}
	if cfg.KeyMode != "" && ui.IsValidKeyMode(cfg.KeyMode) {
		m.KeyMode = ui.KeyMode(cfg.KeyMode)
	}
	if cfg.KeyColWidth > 0 {
		m.ConfiguredKeyColWidth = cfg.KeyColWidth
	}
	if len(cfg.FunctionExamples) > 0 {
		m.FunctionExamples = cfg.FunctionExamples
	}
	if cfg.Performance != nil {
		if cfg.Performance.FilterDebounceMs != nil {
			m.SearchDebounceMs = *cfg.Performance.FilterDebounceMs
		}
		if cfg.Performance.SearchResultLimit != nil {
			m.SearchResultLimit = *cfg.Performance.SearchResultLimit
		}
		if cfg.Performance.ScrollBufferRows != nil {
			m.ScrollBufferRows = *cfg.Performance.ScrollBufferRows
		}
		if cfg.Performance.VirtualScrolling != nil {
			m.VirtualScrolling = *cfg.Performance.VirtualScrolling
		}
	}
	if cfg.SplitPreview != "" {
		m.SplitPreviewMode = cfg.SplitPreview
	}
	if cfg.SplitRatio > 0 {
		m.SplitLeftRatio = cfg.SplitRatio
	}
	if strings.TrimSpace(cfg.SummaryFooter) != "" {
		m.SummaryFooter = cfg.SummaryFooter
	}
	if cfg.ShellDialect != "" {
		m.FormShellDialect = cfg.ShellDialect
	}
}

func applyColumnHintsToModel(m *ui.Model, cfg Config) {
	if len(cfg.ColumnHints) > 0 {
		m.ColumnHints = toFormatterHints(cfg.ColumnHints)
	}
	if cfg.DisplaySchema != nil {
		m.DisplaySchema = ui.MergeDisplaySchemaColumnHints(cfg.DisplaySchema, m.ColumnHints)
	}
}

// WithIO returns tea.ProgramOptions to set custom input/output.
func WithIO(in io.Reader, out io.Writer) []tea.ProgramOption {
	opts := []tea.ProgramOption{}
	if in != nil {
		opts = append(opts, tea.WithInput(in))
	}
	if out != nil {
		opts = append(opts, tea.WithOutput(out))
	}
	return opts
}
