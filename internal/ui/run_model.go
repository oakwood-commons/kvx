package ui

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/term"

	"github.com/oakwood-commons/kvx/internal/formatter"
	"github.com/oakwood-commons/kvx/internal/navigator"
	"github.com/oakwood-commons/kvx/pkg/loader"
)

// RunModel starts the Bubble Tea TUI using the Model implementation.
// Width/height of 0 will auto-detect the terminal size (falling back to defaults).
// Extra ProgramOptions (e.g., custom IO) can be provided to mirror tea.NewProgram.
func RunModel(appName string, root interface{}, helpTitle, helpText string, debugEnabled bool, debugSink func(string), initialExpr string, width, height int, startKeys []string, noColor bool, exprModeEntryHelp string, functionHelpOverrides map[string]string, configure func(*Model), opts ...tea.ProgramOption) error {
	_, err := runModelWithFormResult(context.Background(), appName, root, helpTitle, helpText, debugEnabled, debugSink, initialExpr, width, height, startKeys, noColor, exprModeEntryHelp, functionHelpOverrides, configure, opts...)
	return err
}

// RunModelWithContext starts the Bubble Tea TUI and gracefully quits the program
// when ctx is cancelled by sending tea.Quit through context.AfterFunc.
// Routing cancellation through tea.Quit avoids Bubble Tea v2's shutdown(true) path,
// ensuring the input read loop drains before cancelReader closes and preventing
// caller-supplied tea.WithContext options from overriding cancellation.
func RunModelWithContext(ctx context.Context, appName string, root interface{}, helpTitle, helpText string, debugEnabled bool, debugSink func(string), initialExpr string, width, height int, startKeys []string, noColor bool, exprModeEntryHelp string, functionHelpOverrides map[string]string, configure func(*Model), opts ...tea.ProgramOption) error {
	_, err := runModelWithFormResult(ctx, appName, root, helpTitle, helpText, debugEnabled, debugSink, initialExpr, width, height, startKeys, noColor, exprModeEntryHelp, functionHelpOverrides, configure, opts...)
	return err
}

// RunModelWithFormResult starts the Bubble Tea TUI and returns any captured
// FormResult after the alt-screen exits cleanly.
func RunModelWithFormResult(appName string, root interface{}, helpTitle, helpText string, debugEnabled bool, debugSink func(string), initialExpr string, width, height int, startKeys []string, noColor bool, exprModeEntryHelp string, functionHelpOverrides map[string]string, configure func(*Model), opts ...tea.ProgramOption) (*FormResult, error) {
	return runModelWithFormResult(context.Background(), appName, root, helpTitle, helpText, debugEnabled, debugSink, initialExpr, width, height, startKeys, noColor, exprModeEntryHelp, functionHelpOverrides, configure, opts...)
}

// RunModelWithResultContext starts the Bubble Tea TUI with context cancellation
// support and reports whether output was written to os.Stdout via the output action.
func RunModelWithResultContext(ctx context.Context, appName string, root interface{}, helpTitle, helpText string, debugEnabled bool, debugSink func(string), initialExpr string, width, height int, startKeys []string, noColor bool, exprModeEntryHelp string, functionHelpOverrides map[string]string, configure func(*Model), opts ...tea.ProgramOption) (bool, error) {
	_, printed, err := runModelInternal(ctx, appName, root, helpTitle, helpText, debugEnabled, debugSink, initialExpr, width, height, startKeys, noColor, exprModeEntryHelp, functionHelpOverrides, configure, opts...)
	return printed, err
}

func runModelWithFormResult(ctx context.Context, appName string, root interface{}, helpTitle, helpText string, debugEnabled bool, debugSink func(string), initialExpr string, width, height int, startKeys []string, noColor bool, exprModeEntryHelp string, functionHelpOverrides map[string]string, configure func(*Model), opts ...tea.ProgramOption) (*FormResult, error) {
	capturedForm, _, err := runModelInternal(ctx, appName, root, helpTitle, helpText, debugEnabled, debugSink, initialExpr, width, height, startKeys, noColor, exprModeEntryHelp, functionHelpOverrides, configure, opts...)
	return capturedForm, err
}

func runModelInternal(ctx context.Context, appName string, root interface{}, helpTitle, helpText string, debugEnabled bool, debugSink func(string), initialExpr string, width, height int, startKeys []string, noColor bool, exprModeEntryHelp string, functionHelpOverrides map[string]string, configure func(*Model), opts ...tea.ProgramOption) (*FormResult, bool, error) {
	_ = appName
	_ = helpTitle
	_ = helpText
	_ = exprModeEntryHelp
	_ = functionHelpOverrides

	m := InitialModel(root)
	m.Root = root
	m.Node = root
	m.NoColor = noColor
	m.DebugMode = debugEnabled
	m.AppName = strings.TrimSpace(appName)
	m.HelpTitle = strings.TrimSpace(helpTitle)
	m.HelpText = strings.TrimRight(helpText, "\n")
	if len(functionHelpOverrides) > 0 {
		m.FunctionHelpOverrides = functionHelpOverrides
	}

	if configure != nil {
		configure(&m)
	}
	// Trigger custom view mode detection (list/detail/status/diff/form) now that DisplaySchema may be set.
	m.updateViewMode(root)

	// Eager auto-decode: recursively decode all serialized scalars at load time
	if m.AllowDecode && m.AutoDecode == "eager" {
		m.Root = loader.RecursiveDecode(m.Root)
		m.Node = m.Root
		// Regenerate table rows from the decoded tree
		newModel := m.NavigateTo(m.Node, m.Path)
		m = *newModel
	}

	applyInitialExpr(&m, initialExpr)

	if width > 0 || height > 0 {
		runW := width
		runH := height
		if runW <= 0 || runH <= 0 {
			if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
				if runW <= 0 {
					runW = w
				}
				if runH <= 0 {
					runH = h
				}
			}
		}
		if runW <= 0 {
			runW = 80
		}
		if runH <= 0 {
			runH = 24
		}
		m.ForceWindowSize = true
		m.DesiredWinWidth = runW
		m.DesiredWinHeight = runH
		m.WinWidth = runW
		m.WinHeight = runH
		m.syncSplitWidthState(runW)
		m.syncViewDimensions(runW, runH)
		opts = append(opts, tea.WithWindowSize(runW, runH))
	} else {
		runW, runH := 80, 24
		if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
			if w > 0 {
				runW = w
			}
			if h > 0 {
				runH = h
			}
		}
		m.WinWidth = runW
		m.WinHeight = runH
		m.syncSplitWidthState(runW)
		m.syncViewDimensions(runW, runH)
	}

	if len(startKeys) > 0 {
		ApplyStartupKeys(&m, startKeys)
	}
	if containsF1(startKeys) {
		m.HelpVisible = true
	}

	m.ApplyColorScheme()
	m.applyLayout(true)
	m.syncAllComponents()

	if m.UpdatesChan != nil && m.UpdatesStop == nil {
		stopCh := make(chan struct{})
		m.UpdatesStop = stopCh
		defer close(stopCh)
	}

	if ctx != nil && ctx.Err() != nil {
		return nil, false, nil
	}

	progOpts := opts
	if ctx != nil && ctx.Done() != nil {
		// Override any caller-supplied tea.WithContext so cancellation runs exclusively
		// through context.AfterFunc -> prog.Quit() (shutdown(false)) rather than Bubble Tea's
		// killed shutdown path.
		progOpts = make([]tea.ProgramOption, 0, len(opts)+1)
		progOpts = append(progOpts, opts...)
		progOpts = append(progOpts, tea.WithContext(context.Background()))
	}

	prog := tea.NewProgram(&m, progOpts...)
	if ctx != nil && ctx.Done() != nil {
		stopCancel := context.AfterFunc(ctx, func() {
			go prog.Quit()
		})
		defer stopCancel()
	}
	finalModel, err := prog.Run()
	var capturedForm *FormResult
	var printedToStdout bool
	if finalModel != nil {
		if fm, ok := finalModel.(*Model); ok && fm != nil {
			flushDebugEvents(fm, debugSink)
			if err == nil && (ctx == nil || ctx.Err() == nil) {
				var printErr error
				printedToStdout, printErr = printPendingCLIExpr(fm)
				if printErr != nil {
					err = printErr
				}
			}
			capturedForm = fm.FormResult
		}
	}
	return capturedForm, printedToStdout, err
}

func applyInitialExpr(m *Model, expr string) {
	if m == nil {
		return
	}
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return
	}
	node, err := navigator.Navigate(m.Root, trimmed)
	if err != nil {
		m.ErrMsg = fmt.Sprintf("explore expression error: %v", err)
		m.StatusType = "error"
		return
	}
	isExpr := (strings.Contains(trimmed, "(") && strings.Contains(trimmed, ")")) || m.isExpression(trimmed)
	if isExpr {
		normalizedPath := normalizePathForModel(trimmed)
		if navigatedNode, err := navigator.Resolve(m.Root, normalizedPath); err == nil {
			// Path-like expression: keep path so left arrow can navigate back up.
			node = navigatedNode
			m.ProjectionRoot = nil
			m.ProjectionExpr = ""
			m.NavigateTo(node, normalizedPath)
		} else {
			// Non-path expression: preserve projected node and source expression
			// so generated paths stay valid against m.Root on copy and quit.
			m.ProjectionRoot = node
			m.ProjectionExpr = trimmed
			m.NavigateTo(node, "")
		}
		m.setExprResult(trimmed, node)
		m.PathInput.SetValue(m.formatNavPathForDisplay(m.selectedRowPath()))
		m.PathInput.SetCursor(len(m.PathInput.Value()))
		return
	}
	m.ProjectionRoot = nil
	m.ProjectionExpr = ""
	m.NavigateTo(node, normalizePathForModel(trimmed))
}

func flushDebugEvents(m *Model, debugSink func(string)) {
	if m == nil || debugSink == nil {
		return
	}
	for _, ev := range m.DebugEvents {
		debugSink(ev.Message)
	}
}

func printPendingCLIExpr(m *Model) (bool, error) {
	return printPendingCLIExprTo(m, os.Stdout)
}

func printPendingCLIExprTo(m *Model, w io.Writer) (bool, error) {
	if m == nil {
		return false, nil
	}
	if m.HasPendingDetailCard {
		width := m.WinWidth
		if width <= 0 {
			if tw, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && tw > 0 {
				width = tw
			} else {
				width = 80
			}
		}
		out := RenderDetailCard(m.PendingDetailNode, m.PendingDetailSchema, StaticCardOptions{
			Width:       width,
			NoColor:     m.NoColor,
			Bordered:    false,
			ColumnHints: m.ColumnHints,
		})
		if out == "" {
			return false, nil
		}
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		n, err := fmt.Fprint(w, out)
		if err != nil {
			return n > 0, fmt.Errorf("write detail output to stdout: %w", err)
		}
		return n > 0, nil
	}
	if m.HasPendingCLINode {
		out := renderCLIOutput(m.PendingCLINode, m.NoColor)
		n, err := fmt.Fprint(w, out)
		if err != nil {
			return n > 0, fmt.Errorf("write filtered output to stdout: %w", err)
		}
		return n > 0, nil
	}
	expr := strings.TrimSpace(m.PendingCLIExpr)
	if expr == "" {
		return false, nil
	}
	node, err := m.evaluateForOutput(expr, m.PendingCLIUseProjection)
	if err != nil {
		fmt.Fprintf(os.Stderr, "explore expression error: %v\n", err)
		return false, nil
	}
	out := renderCLIOutput(node, m.NoColor)
	n, err := fmt.Fprint(w, out)
	if err != nil {
		return n > 0, fmt.Errorf("write expression output to stdout: %w", err)
	}
	return n > 0, nil
}

// CLIOutputRenderer lets embedders override how print-and-exit (p / F11) renders values to stdout.
// It should mirror the CLI output conventions; the default renderer preserves newlines
// for scalar strings so multiline values print cleanly.
type CLIOutputRenderer func(node interface{}, noColor bool) string

type cliOutputRendererConfig struct {
	fn     CLIOutputRenderer
	custom bool
}

var cliOutputRendererState atomic.Pointer[cliOutputRendererConfig]

// SetCLIOutputRenderer overrides the renderer used for printing CLI output on print-and-exit.
// Passing nil restores the default renderer.
func SetCLIOutputRenderer(fn CLIOutputRenderer) {
	if fn == nil {
		cliOutputRendererState.Store(nil)
		return
	}
	cliOutputRendererState.Store(&cliOutputRendererConfig{
		fn:     fn,
		custom: true,
	})
}

func hasCustomCLIOutputRenderer() bool {
	cfg := cliOutputRendererState.Load()
	return cfg != nil && cfg.custom
}

func renderCLIOutput(node interface{}, noColor bool) string {
	if cfg := cliOutputRendererState.Load(); cfg != nil && cfg.fn != nil {
		return cfg.fn(node, noColor)
	}
	return defaultCLIOutputRenderer(node, noColor)
}

func defaultCLIOutputRenderer(node interface{}, noColor bool) string {
	if node == nil {
		return "\n"
	}
	if arr, ok := node.([]interface{}); ok {
		if isSimpleScalarArray(arr) {
			var b strings.Builder
			for i, v := range arr {
				if i > 0 {
					b.WriteString("\n")
				}
				b.WriteString(formatter.StringifyPreserveNewlines(v))
			}
			if !strings.HasSuffix(b.String(), "\n") {
				b.WriteString("\n")
			}
			return b.String()
		}
	}
	if isCompositeNode(node) {
		return RenderNodeTable(node, noColor, DefaultKeyColWidth, 0, 0)
	}
	return fmt.Sprintf("%s\n", formatter.StringifyPreserveNewlines(node))
}
