package ui

import (
	"reflect"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/oakwood-commons/kvx/internal/formatter"
	"github.com/oakwood-commons/kvx/internal/navigator"
	"github.com/oakwood-commons/kvx/pkg/loader"
)

// snapshotSubmitTimeout bounds how long RenderModelSnapshot waits for a
// StartKeys-triggered OnStatusInput callback to return.
var snapshotSubmitTimeout = 5 * time.Second

// ModelSnapshotConfig configures snapshot rendering using the Model implementation.
type ModelSnapshotConfig struct {
	Width       int
	Height      int
	NoColor     bool
	HelpVisible bool
	HideFooter  bool // Hide the footer bar (for non-interactive display)
	StartKeys   []string
	InitialExpr string
	Configure   func(*Model)
	Root        interface{}
	AppName     string
	HelpTitle   string
	HelpText    string
	ColumnHints map[string]formatter.ColumnHint
}

// RenderModelSnapshot renders a snapshot using the Model code path.
func RenderModelSnapshot(node interface{}, cfg ModelSnapshotConfig) string {
	return renderModelLayoutSnapshot(node, cfg)
}

func renderModelLayoutSnapshot(node interface{}, cfg ModelSnapshotConfig) string {
	m := InitialModel(node)
	m.Root = node
	if cfg.Root != nil {
		m.Root = cfg.Root
	}
	m.NoColor = cfg.NoColor
	m.HelpVisible = cfg.HelpVisible
	m.SnapshotMode = true
	if len(cfg.ColumnHints) > 0 && len(m.ColumnHints) == 0 {
		m.ColumnHints = cfg.ColumnHints
	}
	// Disable debouncing in snapshot mode so search results appear immediately
	m.SearchDebounceMs = 0
	if cfg.Width > 0 {
		m.WinWidth = cfg.Width
	} else {
		m.WinWidth = 80
	}
	if cfg.Height > 0 {
		m.WinHeight = cfg.Height
	} else {
		m.WinHeight = 24
	}
	if cfg.InitialExpr != "" {
		m.PathInput.SetValue(cfg.InitialExpr)
	}
	if cfg.Configure != nil {
		cfg.Configure(&m)
	}
	// Trigger custom view mode detection (list/detail) now that DisplaySchema may be set.
	m.updateViewMode(node)
	m.syncSplitWidthState(m.WinWidth)
	// Eager auto-decode: recursively decode all serialized scalars at load time
	if m.AllowDecode && m.AutoDecode == "eager" {
		m.Root = loader.RecursiveDecode(m.Root)
		m.Node = m.Root
		newModel := m.NavigateTo(m.Node, m.Path)
		m = *newModel
	}
	if cfg.Root != nil && strings.TrimSpace(cfg.InitialExpr) != "" && !reflect.DeepEqual(node, m.Root) {
		initProjectedSnapshotState(&m, node, cfg.InitialExpr)
	}
	if len(cfg.StartKeys) > 0 {
		ApplyStartupKeys(&m, cfg.StartKeys)
		settleSnapshotStatusSubmission(&m)
		_ = settleSnapshotFormSubmission(&m)
		m.PendingStartupCmds = nil
	}
	if containsF1(cfg.StartKeys) {
		m.HelpVisible = true
	}
	if strings.TrimSpace(cfg.HelpText) != "" {
		// When an explicit help text is provided (e.g., CLI popup text), avoid rendering an additional popup.
		m.HelpPopupText = ""
	}
	m.ApplyColorScheme()
	m.applyLayout(true)
	m.syncAllComponents()

	inputVisible := m.InputFocused || m.AdvancedSearchActive || m.MapFilterActive

	// Use explicit help text if provided, otherwise regenerate based on KeyMode
	helpText := strings.TrimSpace(cfg.HelpText)
	if helpText == "" && m.KeyMode != "" {
		menu := CurrentMenuConfig()
		helpText = strings.TrimSpace(GenerateHelpText(menu, m.AllowEditInput, nil, m.KeyMode))
	}

	state := panelLayoutStateFromModel(&m, PanelLayoutModelOptions{
		AppName:        cfg.AppName,
		HelpTitle:      cfg.HelpTitle,
		HelpText:       helpText,
		SnapshotHeader: m.ViewMode != "status" && m.ViewMode != "form",
		InputVisible:   inputVisible,
		HideFooter:     cfg.HideFooter,
		ColumnHints:    cfg.ColumnHints,
	})
	view := RenderPanelLayout(state)
	if cfg.NoColor {
		view = stripANSIExceptInverse(view)
	}
	if cfg.Height > 0 {
		view = padSnapshotHeight(view, cfg.Height, cfg.Width)
	}
	return view
}

func initProjectedSnapshotState(m *Model, projected interface{}, expr string) {
	trimmed := strings.TrimSpace(expr)
	if m == nil || trimmed == "" {
		return
	}
	if _, err := navigator.Navigate(m.Root, trimmed); err == nil {
		applyInitialExpr(m, trimmed)
		return
	}
	m.ProjectionRoot = projected
	m.ProjectionExpr = trimmed
	m.NavigateTo(projected, "")
	m.setExprResult(trimmed, projected)
	m.PathInput.SetValue(m.formatNavPathForDisplay(m.selectedRowPath()))
	m.PathInput.SetCursor(len(m.PathInput.Value()))
}

func padSnapshotHeight(view string, height, width int) string {
	if height <= 0 {
		return view
	}
	lines := strings.Split(strings.TrimRight(view, "\n"), "\n")
	if len(lines) >= height {
		return strings.Join(lines, "\n")
	}
	padLine := " "
	if width > 1 {
		padLine = strings.Repeat(" ", width)
	}
	for len(lines) < height {
		lines = append(lines, padLine)
	}
	return strings.Join(lines, "\n")
}

// settleSnapshotStatusSubmission executes a StartKeys-triggered status input
// submission while concurrently servicing DoneChan so callbacks that write a
// StatusResult to an unbuffered Config.Done channel cannot deadlock.
//
// Termination policy:
//   - Consumes at most one StatusResult from DoneChan while waiting for the
//     submission command to return, then drains DoneChan non-blockingly once
//     after submission completes (covering buffered channels).
//   - Bounds total wait time by snapshotSubmitTimeout so a stalled callback
//     cannot block RenderModelSnapshot indefinitely. If timeout fires before
//     DoneChan delivers a result, a one-shot background select drains at most
//     one late DoneChan send until submitCmd returns so an unbuffered Done
//     channel cannot deadlock the timed-out callback goroutine.
func settleSnapshotStatusSubmission(m *Model) {
	if m == nil || m.ViewMode != "status" || m.StatusViewState == nil ||
		!m.StatusViewState.InputSubmitting || m.StatusViewState.lastSubmitCmd == nil {
		return
	}

	submitCmd := m.StatusViewState.lastSubmitCmd
	doneChan := m.StatusViewState.DoneChan

	submitResCh := make(chan tea.Msg, 1)
	go func() {
		submitResCh <- submitCmd()
	}()

	timer := time.NewTimer(snapshotSubmitTimeout)
	defer timer.Stop()

	var (
		submitMsg      tea.Msg
		gotSubmit      bool
		pendingDoneMsg statusDoneMsg
		gotDone        bool
	)

	for !gotSubmit {
		select {
		case submitMsg = <-submitResCh:
			gotSubmit = true
		case doneRes, ok := <-doneChan:
			if ok {
				pendingDoneMsg = statusDoneMsg(doneRes)
				gotDone = true
			}
			// Stop selecting on doneChan after receiving one completion or close.
			doneChan = nil
		case <-timer.C:
			m.StatusViewState.InputSubmitting = false
			m.StatusViewState.lastSubmitCmd = nil
			if !gotDone && doneChan != nil {
				select {
				case doneRes, ok := <-doneChan:
					if ok {
						pendingDoneMsg = statusDoneMsg(doneRes)
						gotDone = true
					}
				default:
					go func(ch <-chan StatusResult) {
						select {
						case <-submitResCh:
						case <-ch:
						}
					}(doneChan)
				}
			}
			if gotDone {
				if updated, _ := m.Update(pendingDoneMsg); updated != nil {
					if um, ok := updated.(*Model); ok {
						*m = *um
					}
				}
			}
			return
		}
	}

	if !gotDone && doneChan != nil {
		select {
		case doneRes, ok := <-doneChan:
			if ok {
				pendingDoneMsg = statusDoneMsg(doneRes)
				gotDone = true
			}
		default:
		}
	}

	if updated, _ := m.Update(submitMsg); updated != nil {
		if um, ok := updated.(*Model); ok {
			*m = *um
		}
	}
	if gotDone {
		if updated, _ := m.Update(pendingDoneMsg); updated != nil {
			if um, ok := updated.(*Model); ok {
				*m = *um
			}
		}
	}
}

// settleSnapshotFormSubmission executes a StartKeys-triggered OnFormSubmit or
// OnFormPreview callback with a bounded timeout matching settleSnapshotStatusSubmission.
func settleSnapshotFormSubmission(m *Model) tea.Cmd {
	if m == nil || m.ViewMode != "form" || m.FormViewState == nil || m.FormViewState.PendingAsyncCmd == nil {
		return nil
	}

	asyncCmd := m.FormViewState.PendingAsyncCmd
	m.FormViewState.PendingAsyncCmd = nil

	resCh := make(chan tea.Msg, 1)
	go func() {
		resCh <- asyncCmd()
	}()

	timer := time.NewTimer(snapshotSubmitTimeout)
	defer timer.Stop()

	select {
	case resMsg := <-resCh:
		updated, followCmd := m.Update(resMsg)
		if updated != nil {
			if um, ok := updated.(*Model); ok {
				*m = *um
			}
		}
		return followCmd
	case <-timer.C:
		m.FormViewState.AsyncReqID++
		m.FormViewState.Submitting = false
		m.FormViewState.Previewing = false
		return m.FormViewState.setFlash("⚠ Form callback timed out", true)
	}
}

// settleInteractiveStartupFormCmd executes a StartKeys-triggered OnFormSubmit or
// OnFormPreview callback synchronously without a snapshot timeout so interactive
// startup sequences preserve full callback completion and retry ordering.
func settleInteractiveStartupFormCmd(m *Model) tea.Cmd {
	if m == nil || m.ViewMode != "form" || m.FormViewState == nil || m.FormViewState.PendingAsyncCmd == nil {
		return nil
	}

	asyncCmd := m.FormViewState.PendingAsyncCmd
	m.FormViewState.PendingAsyncCmd = nil

	resMsg := asyncCmd()
	updated, followCmd := m.Update(resMsg)
	if updated != nil {
		if um, ok := updated.(*Model); ok {
			*m = *um
		}
	}
	return followCmd
}
