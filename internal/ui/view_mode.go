package ui

import (
	"fmt"
	"maps"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/oakwood-commons/kvx/internal/navigator"
)

// detailDrillFrame captures parent view state pushed onto Model.DetailDrillStack
// when drilling from a graph, plan, or detail view into a child node.
type detailDrillFrame struct {
	ParentNode     any
	ParentPath     string
	ParentViewMode string // "detail", "graph", or "plan"
	ChildPath      string // Normalized path of the drilled-in child node
	SelectedID     string // Stable node/action ID for graph/plan live-update relocation
	SelectedTarget int    // DetailViewModel.SelectedTarget before drilling
	ScrollTop      int    // ScrollTop before drilling
	Filter         string // DetailViewModel.Filter before drilling
	SearchQuery    string // DetailViewModel.SearchQuery before drilling
	CollapsedPaths map[string]bool
}

func cloneDetailDrillStack(stack []detailDrillFrame) []detailDrillFrame {
	if len(stack) == 0 {
		return nil
	}
	out := make([]detailDrillFrame, len(stack))
	for i, f := range stack {
		if len(f.CollapsedPaths) > 0 {
			f.CollapsedPaths = maps.Clone(f.CollapsedPaths)
		}
		out[i] = f
	}
	return out
}

func (m *Model) activeDetailDrillFrame() (*detailDrillFrame, bool) {
	if m == nil || len(m.DetailDrillStack) == 0 {
		return nil, false
	}
	return &m.DetailDrillStack[len(m.DetailDrillStack)-1], true
}

func (m *Model) activeDrillOrigin(parentViewMode string) (*detailDrillFrame, int, bool) {
	if m == nil {
		return nil, -1, false
	}
	for i := len(m.DetailDrillStack) - 1; i >= 0; i-- {
		if m.DetailDrillStack[i].ParentViewMode == parentViewMode {
			return &m.DetailDrillStack[i], i, true
		}
	}
	return nil, -1, false
}

func (m *Model) hasDrillOrigin(parentViewMode string) bool {
	_, _, ok := m.activeDrillOrigin(parentViewMode)
	return ok
}

func (m *Model) isAtDetailDrillChildPath() bool {
	top, ok := m.activeDetailDrillFrame()
	if !ok {
		return false
	}
	return normalizePathForModel(m.Path) == top.ChildPath
}

func (m *Model) rebaseDetailDrillStackFrom(startIdx int, oldPrefix, newPrefix string) {
	if m == nil || oldPrefix == "" || oldPrefix == newPrefix {
		return
	}
	for i := startIdx; i < len(m.DetailDrillStack); i++ {
		if isWithinGraphDrillSubtree(m.DetailDrillStack[i].ParentPath, oldPrefix) {
			m.DetailDrillStack[i].ParentPath = newPrefix + m.DetailDrillStack[i].ParentPath[len(oldPrefix):]
		}
		if isWithinGraphDrillSubtree(m.DetailDrillStack[i].ChildPath, oldPrefix) {
			m.DetailDrillStack[i].ChildPath = newPrefix + m.DetailDrillStack[i].ChildPath[len(oldPrefix):]
		}
	}
}

func (m *Model) resolveDrillParentNode(targetPath string, fallback any) (any, string) {
	if targetPath == "" {
		return m.navRoot(), ""
	}
	resolved, err := navigator.Resolve(m.navRoot(), targetPath)
	if err != nil {
		if fallback != nil {
			return fallback, targetPath
		}
		return m.navRoot(), ""
	}
	return resolved, targetPath
}

func (m *Model) refreshDetailDrillParentNodes() {
	if m == nil {
		return
	}
	for i := range m.DetailDrillStack {
		if m.DetailDrillStack[i].ParentViewMode != "detail" {
			continue
		}
		if m.DetailDrillStack[i].ParentPath == "" {
			m.DetailDrillStack[i].ParentNode = m.navRoot()
		} else if resolved, err := navigator.Resolve(m.navRoot(), m.DetailDrillStack[i].ParentPath); err == nil {
			m.DetailDrillStack[i].ParentNode = resolved
		}
	}
}

func (m *Model) pruneDetailDrillStackForLivePath(resolvedPath string) *detailDrillFrame {
	if m == nil || len(m.DetailDrillStack) == 0 {
		return nil
	}
	normResolved := normalizePathForModel(resolvedPath)
	keep := 0
	for keep < len(m.DetailDrillStack) && isWithinGraphDrillSubtree(normResolved, m.DetailDrillStack[keep].ChildPath) {
		keep++
	}
	if keep == len(m.DetailDrillStack) {
		return nil
	}
	popped := m.DetailDrillStack[keep]
	m.DetailDrillStack = m.DetailDrillStack[:keep]
	if normResolved == popped.ParentPath {
		return &popped
	}
	return nil
}

func (m *Model) restoreDetailFrameState(dv *DetailViewModel, frame detailDrillFrame) {
	if m == nil || dv == nil {
		return
	}
	dv.Filter = frame.Filter
	dv.SearchQuery = frame.SearchQuery
	if len(frame.CollapsedPaths) > 0 {
		dv.CollapsedPaths = maps.Clone(frame.CollapsedPaths)
		dv.foldRev++
	}
	dv.ensureSections(m.WinWidth, m.NoColor)
	dv.SelectedTarget = frame.SelectedTarget
	dv.clampSelectedTarget()
	dv.ScrollTop = frame.ScrollTop
}

// updateViewMode determines whether the current node should be rendered as a
// list view, detail view, or the default table view based on the DisplaySchema.
func (m *Model) updateViewMode(node interface{}) {
	if m.DisplaySchema == nil {
		m.ViewMode = ""
		m.ListViewState = nil
		m.DetailViewState = nil
		m.StatusViewState = nil
		m.DiffViewState = nil
		m.GraphViewState = nil
		m.PlanViewState = nil
		m.FormViewState = nil
		return
	}

	// Status view takes priority — it's a top-level screen, not a drill-down view.
	if m.DisplaySchema.Status != nil && m.DisplaySchema.Status.TitleField != "" {
		m.ViewMode = "status"
		sv := buildStatusViewModel(
			node, m.DisplaySchema, m.KeyMode, m.NoColor, m.DoneChan,
			m.WinWidth, m.WinHeight,
		)
		if sv != nil {
			sv.OnStatusInput = m.OnStatusInput
			sv.OpenURLFn = m.OpenURLFn
		}
		m.StatusViewState = sv
		m.ListViewState = nil
		m.DetailViewState = nil
		m.DiffViewState = nil
		m.GraphViewState = nil
		m.PlanViewState = nil
		m.FormViewState = nil
		return
	}

	// Root form view takes priority when x-kvx-form is declared without a parent list or graph.
	if IsStandaloneFormSchema(m.DisplaySchema) {
		m.ViewMode = "form"
		m.FormViewState = buildFormViewModelWithDialect(
			node, m.DisplaySchema, m.KeyMode, m.NoColor,
			m.OnFormSubmit, m.OnFormPreview, m.WinWidth, m.WinHeight, m.FormShellDialect,
		)
		m.ListViewState = nil
		m.DetailViewState = nil
		m.StatusViewState = nil
		m.DiffViewState = nil
		m.GraphViewState = nil
		m.PlanViewState = nil
		return
	}

	// Sticky user override: fall back to the default table view for list/detail/diff/graph/plan.
	if m.ShowRawView {
		m.ViewMode = ""
		m.ListViewState = nil
		m.DetailViewState = nil
		m.StatusViewState = nil
		m.DiffViewState = nil
		m.GraphViewState = nil
		m.PlanViewState = nil
		m.FormViewState = nil
		return
	}

	// Side-by-side diff view for normalized diff reports or diff entry slices.
	if m.DisplaySchema.Diff != nil && isDiffViewNode(node, m.DisplaySchema.Diff) {
		m.ViewMode = "diff"
		m.DiffViewState = buildDiffViewModel(
			node, m.DisplaySchema, m.KeyMode, m.NoColor, m.WinWidth, m.WinHeight,
		)
		m.ListViewState = nil
		m.DetailViewState = nil
		m.StatusViewState = nil
		m.GraphViewState = nil
		m.PlanViewState = nil
		m.FormViewState = nil
		return
	}

	// Unified drill stack: handle nodes drilled into from plan, graph, or detail views.
	if topFrame, hasDrill := m.activeDetailDrillFrame(); hasDrill {
		normPath := normalizePathForModel(m.Path)
		switch {
		case normPath == topFrame.ChildPath && (topFrame.ParentViewMode == "plan" || topFrame.ParentViewMode == "graph"):
			if obj, isObj := coerceDetailMap(node); isObj && m.DisplaySchema.Detail != nil {
				m.ViewMode = "detail"
				m.DetailViewState = buildDetailViewModel(obj, m.DisplaySchema, m.WinWidth, m.WinHeight)
				m.ListViewState = nil
				m.DiffViewState = nil
				m.GraphViewState = nil
				m.PlanViewState = nil
				m.FormViewState = nil
				return
			}
		case normPath == topFrame.ChildPath && topFrame.ParentViewMode == "detail":
			if obj, isObj := coerceDetailMap(node); isObj && m.DisplaySchema.Detail != nil && detailSchemaMatchesObject(obj, m.DisplaySchema.Detail) {
				m.ViewMode = "detail"
				m.DetailViewState = buildDetailViewModel(obj, m.DisplaySchema, m.WinWidth, m.WinHeight)
				m.ListViewState = nil
				m.DiffViewState = nil
				m.GraphViewState = nil
				m.PlanViewState = nil
				m.FormViewState = nil
				return
			}
			if m.DisplaySchema.List != nil && m.DisplaySchema.List.TitleField != "" && isHomogeneousObjectArray(node) {
				m.activateListViewMode(node)
				return
			}
		case m.ViewMode == "detail" && len(m.ListDrillStack) > 0 && m.ListDrillStack[len(m.ListDrillStack)-1].ItemPath == normPath:
			if obj, isObj := coerceDetailMap(node); isObj && m.DisplaySchema.Detail != nil {
				m.ViewMode = "detail"
				m.DetailViewState = buildDetailViewModel(obj, m.DisplaySchema, m.WinWidth, m.WinHeight)
				m.ListViewState = nil
				m.DiffViewState = nil
				m.GraphViewState = nil
				m.PlanViewState = nil
				m.FormViewState = nil
				return
			}
		case !m.hasDrillOrigin("plan") && !m.hasDrillOrigin("graph"):
			if m.DisplaySchema.List != nil && m.DisplaySchema.List.TitleField != "" && isHomogeneousObjectArray(node) {
				m.activateListViewMode(node)
				return
			}
		}
		m.ViewMode = ""
		m.ListViewState = nil
		m.DetailViewState = nil
		m.DiffViewState = nil
		m.GraphViewState = nil
		m.PlanViewState = nil
		m.FormViewState = nil
		return
	}

	// Phased execution plan view (x-kvx-plan).
	if m.DisplaySchema.Plan != nil && isPlanViewNode(node, m.DisplaySchema.Plan) {
		m.ViewMode = "plan"
		pv := buildPlanViewModel(
			node, MergeDisplaySchemaColumnHints(m.DisplaySchema, m.ColumnHints), m.KeyMode, m.NoColor, m.WinWidth, m.WinHeight,
		)
		if pv != nil && m.PlanSelectedID != "" {
			pv.SelectByID(m.PlanSelectedID)
		}
		m.PlanViewState = pv
		m.ListViewState = nil
		m.DetailViewState = nil
		m.StatusViewState = nil
		m.DiffViewState = nil
		m.GraphViewState = nil
		m.FormViewState = nil
		return
	}

	// Phased DAG graph view (x-kvx-graph).
	if m.DisplaySchema.Graph != nil && isGraphViewNode(node, m.DisplaySchema.Graph) {
		m.ViewMode = "graph"
		gv := buildGraphViewModel(
			node, m.DisplaySchema, m.KeyMode, m.NoColor, m.WinWidth, m.WinHeight,
		)
		if gv != nil && m.GraphSelectedID != "" {
			gv.SelectByID(m.GraphSelectedID)
		}
		m.GraphViewState = gv
		m.ListViewState = nil
		m.DetailViewState = nil
		m.StatusViewState = nil
		m.DiffViewState = nil
		m.PlanViewState = nil
		m.FormViewState = nil
		return
	}

	// Standalone detail schema on a single root object (when no collection view is configured)
	// or drill-in from list/detail view.
	isStandaloneRootDetail := m.DisplaySchema.Detail != nil &&
		m.DisplaySchema.List == nil &&
		m.DisplaySchema.Graph == nil &&
		m.DisplaySchema.Plan == nil &&
		m.DisplaySchema.Diff == nil &&
		(m.Path == "" || m.Path == "_")
	if m.ViewMode == "list" || m.ViewMode == "detail" || isStandaloneRootDetail {
		// If the node is a single object and we have detail config, show detail
		if _, isObj := node.(map[string]interface{}); isObj {
			if m.DisplaySchema.Detail != nil {
				m.ViewMode = "detail"
				m.DetailViewState = buildDetailViewModel(node, m.DisplaySchema, m.WinWidth, m.WinHeight)
				m.ListViewState = nil
				m.DiffViewState = nil
				m.GraphViewState = nil
				m.PlanViewState = nil
				m.FormViewState = nil
				return
			}
		}
	}

	// Check if node is a homogeneous array of objects for list view
	if m.DisplaySchema.List != nil && m.DisplaySchema.List.TitleField != "" && isHomogeneousObjectArray(node) {
		m.activateListViewMode(node)
		return
	}

	// Default: table view
	m.ViewMode = ""
	m.ListViewState = nil
	m.DetailViewState = nil
	m.DiffViewState = nil
	m.GraphViewState = nil
	m.PlanViewState = nil
	m.FormViewState = nil
}

func (m *Model) activateListViewMode(node interface{}) {
	m.ViewMode = "list"
	lv := buildListViewModel(node, m.DisplaySchema, m.WinWidth, m.WinHeight)
	if lv != nil && m.ListSelectedID != "" && normalizePathForModel(m.Path) == m.ListSelectedPath {
		for idx, it := range lv.Items {
			if it.ID == m.ListSelectedID {
				lv.Selected = idx
				break
			}
		}
	}
	m.ListViewState = lv
	m.DetailViewState = nil
	m.DiffViewState = nil
	m.GraphViewState = nil
	m.PlanViewState = nil
	m.FormViewState = nil
}

// schemaViewApplies reports whether a schema-driven list, detail, or diff view can
// render the current node. The toggle (v / F2) is only offered when true.
func (m *Model) schemaViewApplies() bool {
	if m.DisplaySchema == nil {
		return false
	}
	if m.DisplaySchema.Status != nil && m.DisplaySchema.Status.TitleField != "" {
		return false
	}
	if m.ViewMode == "form" || IsStandaloneFormSchema(m.DisplaySchema) {
		return false
	}
	if m.DisplaySchema.Diff != nil && isDiffViewNode(m.Node, m.DisplaySchema.Diff) {
		return true
	}
	if !m.hasDrillOrigin("plan") && m.DisplaySchema.Plan != nil && isPlanViewNode(m.Node, m.DisplaySchema.Plan) {
		return true
	}
	if !m.hasDrillOrigin("graph") && m.DisplaySchema.Graph != nil && isGraphViewNode(m.Node, m.DisplaySchema.Graph) {
		return true
	}
	if m.DisplaySchema.List != nil && m.DisplaySchema.List.TitleField != "" && isHomogeneousObjectArray(m.Node) {
		return true
	}
	if obj, isMap := coerceDetailMap(m.Node); isMap && m.DisplaySchema.Detail != nil {
		if topFrame, hasDrill := m.activeDetailDrillFrame(); hasDrill {
			normPath := normalizePathForModel(m.Path)
			if normPath == topFrame.ChildPath {
				if topFrame.ParentViewMode == "plan" || topFrame.ParentViewMode == "graph" {
					return true
				}
				if topFrame.ParentViewMode == "detail" {
					return detailSchemaMatchesObject(obj, m.DisplaySchema.Detail)
				}
			}
			if len(m.ListDrillStack) > 0 && m.ListDrillStack[len(m.ListDrillStack)-1].ItemPath == normPath {
				return true
			}
			return false
		}
		if m.DisplaySchema.List == nil && m.DisplaySchema.Graph == nil && m.DisplaySchema.Plan == nil && m.DisplaySchema.Diff == nil && (m.Path == "" || m.Path == "_") {
			return true
		}
		if m.ViewMode == "list" || m.ViewMode == "graph" || m.ViewMode == "plan" || m.ViewMode == "detail" {
			return true
		}
		if m.ShowRawView && (m.PreRawViewMode == "list" || m.PreRawViewMode == "graph" || m.PreRawViewMode == "plan" || m.PreRawViewMode == "detail") {
			return true
		}
	}
	return false
}

// activeCustomView returns the active CustomView for the current ViewMode,
// or nil when the default table view is active.
func (m *Model) activeCustomView() CustomView {
	switch m.ViewMode {
	case "list":
		if m.ListViewState != nil {
			return m.ListViewState
		}
	case "detail":
		if m.DetailViewState != nil {
			return m.DetailViewState
		}
	case "status":
		if m.StatusViewState != nil {
			return m.StatusViewState
		}
	case "diff":
		if m.DiffViewState != nil {
			return m.DiffViewState
		}
	case "graph":
		if m.GraphViewState != nil {
			return m.GraphViewState
		}
	case "plan":
		if m.PlanViewState != nil {
			return m.PlanViewState
		}
	case "form":
		if m.FormViewState != nil {
			return m.FormViewState
		}
	}
	return nil
}

// syncViewDimensions propagates updated terminal dimensions to all active view
// states and overlays so resize events immediately update layout widths/heights
// and invalidate width-dependent caches before the next key or View() call.
func (m *Model) syncViewDimensions(width, height int) {
	if m == nil {
		return
	}
	if m.ListViewState != nil {
		m.ListViewState.Width = width
		m.ListViewState.Height = height
	}
	if m.DetailViewState != nil {
		m.DetailViewState.SetSize(width, height)
	}
	if m.DiffViewState != nil {
		m.DiffViewState.Width = width
		m.DiffViewState.Height = height
	}
	if m.GraphViewState != nil {
		m.GraphViewState.Width = width
		m.GraphViewState.Height = height
	}
	if m.PlanViewState != nil {
		m.PlanViewState.SetSize(width, height)
	}
	if m.StatusViewState != nil {
		m.StatusViewState.SetSize(width, height)
	}
	if m.FormViewState != nil {
		m.FormViewState.SetSize(width, height)
	}
	m.FunctionPalette.Width = width
	m.FunctionPalette.Height = height
}

// resolveViewAction maps a raw keyStr to a VimAction, respecting the current KeyMode.
// Arrow keys and universal keys (ctrl+c, enter, esc, f1, backspace) are always
// resolved regardless of mode.  Mode-specific letter keys (j/k/h/l in vim,
// ctrl+n/ctrl+p/ctrl+b/ctrl+f in emacs) are resolved through the binding maps.
// In function mode only arrow keys, function keys, and universal keys are active.
func (m *Model) resolveViewAction(keyStr string) VimAction {
	// Universal keys first — always active in every mode.
	switch keyStr {
	case "up":
		return VimActionUp
	case "down":
		return VimActionDown
	case "left":
		return VimActionBack
	case "right":
		return VimActionForward
	case "enter":
		return VimActionEnter
	case "home":
		return VimActionTop
	case "end":
		return VimActionBottom
	case "ctrl+c":
		return VimActionQuit
	case "f1":
		return VimActionHelp
	}

	// Mode-specific bindings.
	switch m.KeyMode {
	case KeyModeVim:
		if a, ok := VimKeyBindings[keyStr]; ok {
			// Map pending-g to Top for single-press in list view
			if a == VimActionPendingG {
				return VimActionTop
			}
			return a
		}
	case KeyModeEmacs:
		if a, ok := EmacsKeyBindings[keyStr]; ok {
			return a
		}
	case KeyModeFunction:
		// Function mode: no single-letter shortcuts.
		// Only F-keys are resolved (f1 already handled above).
	}

	return VimActionNone
}

// handleListViewKey handles key events when in list view mode.
// Returns (handled bool, model, cmd).
func (m *Model) handleListViewKey(keyStr string) (bool, tea.Model, tea.Cmd) {
	if m.ViewMode != "list" || m.ListViewState == nil {
		return false, m, nil
	}

	lv := m.ListViewState

	// When the search panel is active, intercept navigation keys while
	// letting text input fall through to handleSearchInput.
	if m.AdvancedSearchActive {
		// In filter mode, sync list filter in real-time from the query.
		// In search mode, leave lv unchanged until Enter commits.
		if m.ListPanelMode == ListPanelModeFilter {
			lv.Filter = m.AdvancedSearchQuery
			lv.Selected = 0
			lv.ScrollTop = 0
		}
		items := filterListItems(lv)

		switch keyStr {
		case "esc":
			// Close panel and discard the pending query.
			m.AdvancedSearchActive = false
			m.AdvancedSearchQuery = ""
			m.SearchInput.SetValue("")
			m.SearchInput.Blur()
			if m.ListPanelMode == ListPanelModeFilter {
				lv.Filter = ""
			}
			lv.Selected = 0
			lv.ScrollTop = 0
			m.ListPanelMode = ""
			return true, m, nil
		case "enter":
			// Commit and close the panel.
			m.AdvancedSearchActive = false
			m.SearchInput.Blur()
			if m.ListPanelMode == ListPanelModeSearch {
				// Deep search: commit query across all fields.
				lv.SearchQuery = m.AdvancedSearchQuery
				lv.Selected = 0
				lv.ScrollTop = 0
			}
			// In filter mode, lv.Filter is already set above.
			m.ListPanelMode = ""
			return true, m, nil
		case "up":
			if lv.Selected > 0 {
				lv.Selected--
				m.SplitRightScroll = 0
			}
			return true, m, nil
		case "down":
			if len(items) > 0 && lv.Selected < len(items)-1 {
				lv.Selected++
				m.SplitRightScroll = 0
			}
			return true, m, nil
		case "right":
			// Drill into selected item (or focus right split pane) and close search
			if len(items) > 0 && lv.Selected < len(items) {
				m.AdvancedSearchActive = false
				m.SearchInput.Blur()
				m.ListPanelMode = ""
				if m.isSplitPreviewActive() && m.DisplaySchema != nil && m.DisplaySchema.Detail != nil {
					m.SplitFocusedRight = true
					return true, m, nil
				}
				item := items[lv.Selected]
				arr, ok := m.Node.([]interface{})
				if !ok || item.Index >= len(arr) {
					return true, m, nil
				}
				normSource := normalizePathForModel(m.Path)
				normPath := normalizePathForModel(buildPathWithKey(m.Path, fmt.Sprintf("[%d]", item.Index)))
				m.DetailSourcePath = m.Path
				m.ListSelectedID = item.ID
				m.ListSelectedPath = normSource
				m.ListDrillStack = append(m.ListDrillStack, listDrillFrame{
					SourcePath: normSource,
					SelectedID: item.ID,
					ItemPath:   normPath,
				})
				m.storeCursorForPath(m.Path)
				m.ViewMode = "detail"
				newModel := m.NavigateTo(arr[item.Index], normPath)
				newModel.PathKeys = parsePathKeys(newModel.Path)
				newModel.applyLayout(true)
				return true, newModel, nil
			}
			return true, m, nil
		case "ctrl+c":
			m.clearPendingCLIOutput()
			return true, m, tea.Quit
		default:
			// Let all other keys (printable chars, backspace, etc.) fall
			// through to handleSearchInput which manages the text input.
			return false, m, nil
		}
	}

	items := filterListItems(lv)

	// Resolve the key through the keymap system.
	action := m.resolveViewAction(keyStr)

	// When the list is empty, only allow quit, help, split/view toggle, esc (clear filter), and back.
	if len(items) == 0 {
		switch action { //nolint:exhaustive // only subset applies when list is empty
		case VimActionQuit:
			return true, m, menuActionQuit(m)
		case VimActionHelp:
			m.HelpVisible = !m.HelpVisible
			m.applyLayout(true)
			return true, m, nil
		case VimActionToggleSplit:
			return true, m, menuActionToggleSplit(m)
		case VimActionToggleView:
			return true, m, menuActionToggleView(m)
		case VimActionBack:
			if lv.Filter != "" {
				lv.Filter = ""
				lv.Selected = 0
				lv.ScrollTop = 0
				return true, m, nil
			}
			if lv.SearchQuery != "" {
				lv.SearchQuery = ""
				lv.Selected = 0
				lv.ScrollTop = 0
				return true, m, nil
			}
			result, cmd := m.navigateBack()
			return true, result, cmd
		default:
			// other actions are not applicable when the list is empty
		}
		if keyStr == "esc" && (lv.Filter != "" || lv.SearchQuery != "") {
			if lv.Filter != "" {
				lv.Filter = ""
			} else {
				lv.SearchQuery = ""
			}
			lv.Selected = 0
			lv.ScrollTop = 0
			return true, m, nil
		}
		return false, m, nil
	}

	// If the selected list item carries a per-item x-kvx-form action, check its
	// mode-safe hotkey before type-ahead filtering.
	if lv.Selected >= 0 && lv.Selected < len(items) && mayMatchItemFormKey(keyStr, m.KeyMode, m.DisplaySchema, false) {
		if arr, ok := m.Node.([]interface{}); ok && items[lv.Selected].Index < len(arr) {
			itemObj := arr[items[lv.Selected].Index]
			if formSchema, initVals, hasForm := resolveItemFormSchema(itemObj, m.DisplaySchema); hasForm {
				if matchesItemFormHotkey(keyStr, m.KeyMode, formSchema.Form, false) {
					resModel, cmd := m.openItemForm(formSchema, initVals)
					return true, resModel, cmd
				}
			}
		}
	}

	switch action { //nolint:exhaustive // unhandled actions fall through to type-ahead filter
	case VimActionUp:
		if lv.Selected > 0 {
			lv.Selected--
			m.SplitRightScroll = 0
		}
		return true, m, nil

	case VimActionDown:
		if lv.Selected < len(items)-1 {
			lv.Selected++
			m.SplitRightScroll = 0
		}
		return true, m, nil

	case VimActionTop:
		lv.Selected = 0
		lv.ScrollTop = 0
		m.SplitRightScroll = 0
		return true, m, nil

	case VimActionBottom:
		lv.Selected = len(items) - 1
		m.SplitRightScroll = 0
		return true, m, nil

	case VimActionForward, VimActionEnter:
		if m.isSplitPreviewActive() && m.DisplaySchema != nil && m.DisplaySchema.Detail != nil {
			m.SplitFocusedRight = true
			return true, m, nil
		}
		// Drill into the selected item (or open its form directly when no detail view is configured).
		if lv.Selected < len(items) {
			item := items[lv.Selected]
			arr, ok := m.Node.([]interface{})
			if !ok || item.Index >= len(arr) {
				return true, m, nil
			}
			childNode := arr[item.Index]
			if (m.DisplaySchema == nil || m.DisplaySchema.Detail == nil) && action == VimActionEnter {
				if formSchema, initVals, hasForm := resolveItemFormSchema(childNode, m.DisplaySchema); hasForm {
					resModel, cmd := m.openItemForm(formSchema, initVals)
					return true, resModel, cmd
				}
			}
			normSource := normalizePathForModel(m.Path)
			normPath := normalizePathForModel(buildPathWithKey(m.Path, fmt.Sprintf("[%d]", item.Index)))
			m.DetailSourcePath = m.Path
			m.ListSelectedID = item.ID
			m.ListSelectedPath = normSource
			m.ListDrillStack = append(m.ListDrillStack, listDrillFrame{
				SourcePath: normSource,
				SelectedID: item.ID,
				ItemPath:   normPath,
			})
			m.storeCursorForPath(m.Path)

			// Force detail view mode before NavigateTo
			m.ViewMode = "detail"
			newModel := m.NavigateTo(childNode, normPath)
			newModel.PathKeys = parsePathKeys(newModel.Path)
			newModel.applyLayout(true)
			return true, newModel, nil
		}
		return true, m, nil

	case VimActionBack:
		// Clear filter first, then search, then navigate back.
		if lv.Filter != "" {
			lv.Filter = ""
			lv.Selected = 0
			lv.ScrollTop = 0
			return true, m, nil
		}
		if lv.SearchQuery != "" {
			lv.SearchQuery = ""
			lv.Selected = 0
			lv.ScrollTop = 0
			return true, m, nil
		}
		// Navigate back to parent
		result, cmd := m.navigateBack()
		return true, result, cmd

	case VimActionSearch:
		// Open the search panel in search mode (deep search on Enter).
		m.ListPanelMode = ListPanelModeSearch
		m.AdvancedSearchActive = true
		m.AdvancedSearchCommitted = false
		m.AdvancedSearchQuery = ""
		m.SearchInput.SetValue("")
		m.SearchInput.SetCursor(0)
		return true, m, m.SearchInput.Focus()

	case VimActionFilter:
		// Open the search panel in filter mode (real-time title+subtitle).
		m.ListPanelMode = ListPanelModeFilter
		m.AdvancedSearchActive = true
		m.AdvancedSearchCommitted = false
		m.AdvancedSearchQuery = lv.Filter
		m.SearchInput.SetValue(lv.Filter)
		m.SearchInput.SetCursor(len(lv.Filter))
		return true, m, m.SearchInput.Focus()

	case VimActionCopy, VimActionCopyValue, VimActionNextMatch, VimActionPrevMatch, VimActionClearSearch:
		// No meaningful use in list view; consume to prevent fallthrough.
		return true, m, nil

	case VimActionToggleView:
		return true, m, menuActionToggleView(m)

	case VimActionToggleSplit:
		return true, m, menuActionToggleSplit(m)

	case VimActionQuit:
		return true, m, menuActionQuit(m)

	case VimActionHelp:
		m.HelpVisible = !m.HelpVisible
		m.applyLayout(true)
		return true, m, nil
	}

	// esc always clears filter/search or navigates back, regardless of mode.
	if keyStr == "esc" {
		if lv.Filter != "" {
			lv.Filter = ""
			lv.Selected = 0
			lv.ScrollTop = 0
			return true, m, nil
		}
		if lv.SearchQuery != "" {
			lv.SearchQuery = ""
			lv.Selected = 0
			lv.ScrollTop = 0
			return true, m, nil
		}
		result, cmd := m.navigateBack()
		return true, result, cmd
	}

	// Type-ahead filter: single printable rune (only when action is unresolved).
	if action == VimActionNone {
		if len(keyStr) == 1 && keyStr >= " " && keyStr <= "~" {
			lv.Filter += keyStr
			lv.Selected = 0
			lv.ScrollTop = 0
			return true, m, nil
		}
		// Backspace to remove filter character
		if keyStr == "backspace" && lv.Filter != "" {
			lv.Filter = lv.Filter[:len(lv.Filter)-1]
			lv.Selected = 0
			lv.ScrollTop = 0
			return true, m, nil
		}
	}

	return false, m, nil
}

// handleDetailViewKey handles key events when in detail view mode.
// Returns (handled bool, model, cmd).
func (m *Model) handleDetailViewKey(keyStr string) (bool, tea.Model, tea.Cmd) {
	if m.ViewMode != "detail" || m.DetailViewState == nil {
		return false, m, nil
	}

	dv := m.DetailViewState
	dv.FlashMsg = ""
	dv.FlashIsError = false
	dv.ensureSections(m.WinWidth, m.NoColor)
	if m.AdvancedSearchActive && dv.HasSchemaSection() {
		if m.ListPanelMode == ListPanelModeFilter && dv.Filter != m.AdvancedSearchQuery {
			dv.Filter = m.AdvancedSearchQuery
			dv.SelectedTarget = 0
			dv.ScrollTop = 0
			dv.ensureSections(m.WinWidth, m.NoColor)
		}
		switch keyStr {
		case "esc":
			m.AdvancedSearchActive = false
			m.AdvancedSearchQuery = ""
			m.SearchInput.SetValue("")
			m.SearchInput.Blur()
			if m.ListPanelMode == ListPanelModeFilter {
				dv.Filter = ""
			}
			dv.SelectedTarget = 0
			dv.ScrollTop = 0
			m.ListPanelMode = ""
			return true, m, nil
		case "enter":
			m.AdvancedSearchActive = false
			m.SearchInput.Blur()
			if m.ListPanelMode == ListPanelModeSearch {
				dv.SearchQuery = m.AdvancedSearchQuery
				dv.SelectedTarget = 0
				dv.ScrollTop = 0
			}
			m.ListPanelMode = ""
			return true, m, nil
		case "up":
			dv.stepTarget(-1)
			return true, m, nil
		case "down":
			dv.stepTarget(1)
			return true, m, nil
		case "ctrl+c":
			m.clearPendingCLIOutput()
			return true, m, tea.Quit
		default:
			return false, m, nil
		}
	}

	if mayMatchItemFormKey(keyStr, m.KeyMode, m.DisplaySchema, true) {
		if formSchema, initVals, hasForm := resolveItemFormSchema(dv.Object, m.DisplaySchema); hasForm {
			if matchesItemFormHotkey(keyStr, m.KeyMode, formSchema.Form, true) {
				resModel, cmd := m.openItemForm(formSchema, initVals)
				return true, resModel, cmd
			}
		}
	}
	action := m.resolveViewAction(keyStr)

	switch action { //nolint:exhaustive // only navigation subset applies in detail view
	case VimActionUp:
		dv.stepTarget(-1)
		return true, m, nil

	case VimActionDown:
		dv.stepTarget(1)
		return true, m, nil

	case VimActionForward, VimActionEnter:
		if action == VimActionEnter {
			if formSchema, initVals, hasForm := resolveItemFormSchema(dv.Object, m.DisplaySchema); hasForm {
				resModel, cmd := m.openItemForm(formSchema, initVals)
				return true, resModel, cmd
			}
		}
		if target, ok := dv.selectedNavTarget(); ok {
			resModel := m.drillIntoDetailTarget(dv, target)
			return true, resModel, nil
		}
		return true, m, nil

	case VimActionBack:
		if dv.Filter != "" {
			dv.Filter = ""
			dv.SelectedTarget = 0
			dv.ScrollTop = 0
			return true, m, nil
		}
		if dv.SearchQuery != "" {
			dv.SearchQuery = ""
			dv.SelectedTarget = 0
			dv.ScrollTop = 0
			return true, m, nil
		}
		result, cmd := m.navigateBack()
		return true, result, cmd

	case VimActionTop:
		dv.SelectedTarget = 0
		dv.ScrollTop = 0
		return true, m, nil

	case VimActionBottom:
		if len(dv.Targets) > 0 {
			dv.SelectedTarget = len(dv.Targets) - 1
		}
		dv.ScrollTop = dv.MaxScroll()
		return true, m, nil

	case VimActionSearch:
		if dv.HasSchemaSection() {
			m.ListPanelMode = ListPanelModeSearch
			m.AdvancedSearchActive = true
			m.AdvancedSearchCommitted = false
			m.AdvancedSearchQuery = ""
			m.SearchInput.SetValue("")
			m.SearchInput.SetCursor(0)
			return true, m, m.SearchInput.Focus()
		}
		return true, m, nil

	case VimActionFilter:
		if dv.HasSchemaSection() {
			m.ListPanelMode = ListPanelModeFilter
			m.AdvancedSearchActive = true
			m.AdvancedSearchCommitted = false
			m.AdvancedSearchQuery = dv.Filter
			m.SearchInput.SetValue(dv.Filter)
			m.SearchInput.SetCursor(utf8.RuneCountInString(dv.Filter))
			return true, m, m.SearchInput.Focus()
		}
		return true, m, nil

	case VimActionClearSearch:
		if dv.Filter != "" {
			dv.Filter = ""
			dv.SelectedTarget = 0
			dv.ScrollTop = 0
			return true, m, nil
		}
		if dv.SearchQuery != "" {
			dv.SearchQuery = ""
			dv.SelectedTarget = 0
			dv.ScrollTop = 0
			return true, m, nil
		}
		return true, m, nil

	case VimActionNextMatch, VimActionPrevMatch:
		return true, m, nil

	case VimActionCopy:
		return true, m, m.copyDetailPath()

	case VimActionCopyValue:
		return true, m, m.copyDetailValue()

	case VimActionToggleView:
		return true, m, menuActionToggleView(m)

	case VimActionToggleSplit:
		return true, m, menuActionToggleSplit(m)

	case VimActionQuit:
		return true, m, menuActionQuit(m)

	case VimActionHelp:
		m.HelpVisible = !m.HelpVisible
		m.applyLayout(true)
		return true, m, nil
	}

	if keyStr == "space" || keyStr == " " {
		if dv.ToggleAllSchemaFolds() {
			return true, m, nil
		}
	}

	// esc clears active schema filter/search; backspace trims an active schema filter; otherwise navigate back.
	if keyStr == "esc" || keyStr == "backspace" {
		if keyStr == "backspace" && dv.HasSchemaSection() && dv.Filter != "" {
			runes := []rune(dv.Filter)
			dv.Filter = string(runes[:len(runes)-1])
			dv.SelectedTarget = 0
			dv.ScrollTop = 0
			return true, m, nil
		}
		if keyStr == "esc" && (dv.Filter != "" || dv.SearchQuery != "") {
			if dv.Filter != "" {
				dv.Filter = ""
			} else {
				dv.SearchQuery = ""
			}
			dv.SelectedTarget = 0
			dv.ScrollTop = 0
			return true, m, nil
		}
		result, cmd := m.navigateBack()
		return true, result, cmd
	}

	return false, m, nil
}

func (m *Model) drillIntoDetailTarget(dv *DetailViewModel, target detailNavTarget) tea.Model {
	if m == nil || dv == nil {
		return m
	}
	parentPath := normalizePathForModel(m.Path)
	childPath := appendDetailRelPath(parentPath, target.RelPath)
	if childPath == parentPath {
		return m
	}

	var collapsed map[string]bool
	if len(dv.CollapsedPaths) > 0 {
		collapsed = maps.Clone(dv.CollapsedPaths)
	}
	m.DetailSourcePath = m.Path
	m.storeCursorForPath(m.Path)
	m.DetailDrillStack = append(m.DetailDrillStack, detailDrillFrame{
		ParentNode:     m.Node,
		ParentPath:     parentPath,
		ParentViewMode: "detail",
		ChildPath:      childPath,
		SelectedTarget: dv.SelectedTarget,
		ScrollTop:      dv.ScrollTop,
		Filter:         dv.Filter,
		SearchQuery:    dv.SearchQuery,
		CollapsedPaths: collapsed,
	})

	newModel := m.NavigateTo(normalizeDetailDrillNode(target.Node), childPath)
	newModel.PathKeys = parsePathKeys(newModel.Path)
	newModel.applyLayout(true)
	return newModel
}

func (m *Model) copyDetailPath() tea.Cmd {
	if m == nil || m.DetailViewState == nil {
		return nil
	}
	dv := m.DetailViewState
	dv.ensureSections(m.WinWidth, m.NoColor)
	path := normalizePathForModel(m.Path)
	if target, ok := dv.selectedNavTarget(); ok {
		path = appendDetailRelPath(path, target.RelPath)
	}
	expr := m.formatNavPathForDisplay(path)
	if expr == "" {
		expr = m.formatNavPathForDisplay("")
	}
	cliSafe := makePathCLISafe(expr)
	if err := copyToClipboard(cliSafe); err != nil {
		msg := fmt.Sprintf("Clipboard unavailable: %v", err)
		m.ErrMsg = msg
		m.StatusType = "error"
		dv.FlashMsg = msg
		dv.FlashIsError = true
	} else {
		msg := fmt.Sprintf("Copied: %s", cliSafe)
		m.ErrMsg = msg
		m.StatusType = "success"
		dv.FlashMsg = msg
		dv.FlashIsError = false
	}
	return nil
}

func (m *Model) copyDetailValue() tea.Cmd {
	if m == nil || m.DetailViewState == nil {
		return nil
	}
	dv := m.DetailViewState
	dv.ensureSections(m.WinWidth, m.NoColor)
	var val any
	if dv.Object != nil {
		val = dv.Object
	} else {
		val = m.Node
	}
	if target, ok := dv.selectedNavTarget(); ok {
		val = target.Node
	}
	payload, summary, isJSON := formatCopyValue(val)
	if err := copyToClipboard(payload); err != nil {
		msg := fmt.Sprintf("Clipboard unavailable: %v", err)
		m.ErrMsg = msg
		m.StatusType = "error"
		dv.FlashMsg = msg
		dv.FlashIsError = true
		return nil
	}
	var msg string
	if isJSON {
		msg = fmt.Sprintf("Copied value (JSON, %d bytes)", len(payload))
	} else {
		msg = fmt.Sprintf("Copied value: %s", summary)
	}
	m.ErrMsg = msg
	m.StatusType = "success"
	dv.FlashMsg = msg
	dv.FlashIsError = false
	return nil
}

// renderCustomViewContent renders the content for custom view modes (list, detail, status).
// Returns the rendered string and true if a custom view was rendered, or ("", false) for default.
func (m *Model) renderCustomViewContent() (string, bool) {
	return m.renderCustomViewContentWithSize(0, 0)
}

func (m *Model) renderCustomViewContentWithSize(widthOverride, heightOverride int) (string, bool) {
	cv := m.activeCustomView()
	if cv == nil {
		return "", false
	}

	// Sync filter state before rendering/counting.
	m.syncCustomViewFilter()
	if m.ViewMode == "diff" && m.DiffViewState != nil {
		m.DiffViewState.KeyMode = m.KeyMode
		m.DiffViewState.NoColor = m.NoColor
	}
	if m.ViewMode == "graph" && m.GraphViewState != nil {
		m.GraphViewState.KeyMode = m.KeyMode
		m.GraphViewState.NoColor = m.NoColor
	}
	if m.ViewMode == "plan" && m.PlanViewState != nil {
		m.PlanViewState.KeyMode = m.KeyMode
		m.PlanViewState.NoColor = m.NoColor
	}
	if m.ViewMode == "form" && m.FormViewState != nil {
		m.FormViewState.KeyMode = m.KeyMode
		m.FormViewState.NoColor = m.NoColor
	}

	width := m.WinWidth
	if widthOverride > 0 {
		width = widthOverride
	}
	height := heightOverride
	if height <= 0 {
		height = m.WinHeight - 6 // account for borders, footer, status
		if m.ViewMode == "status" || m.ViewMode == "form" {
			// Status and form views omit the 3-row bottom Expression/Search/Filter panel.
			// Account for panel borders (2), footer (1), status flash line(s) (1+),
			// optional debug bar, and optional non-modal info popup.
			overhead := 4
			if m.DebugMode {
				overhead++
			}
			flashText := ""
			if m.ViewMode == "status" && m.StatusViewState != nil {
				flashText = m.StatusViewState.FlashMsg
			} else if m.ViewMode == "form" && m.FormViewState != nil {
				flashText = m.FormViewState.FlashMsg
			}
			if flashText == "" {
				flashText = m.effectiveSummaryFooter()
			}
			if flashText != "" && m.WinWidth > 2 {
				wrapped := wrapPlainText(flashText, m.WinWidth-2)
				if flashLines := len(strings.Split(wrapped, "\n")); flashLines > 1 {
					overhead += flashLines - 1
				}
			}
			if popup := infoPopupText(m); popup != "" && m.WinWidth > 2 {
				renderedPopup := renderHelpMarkdown(popup, m.WinWidth-2, m.NoColor)
				overhead += len(strings.Split(renderedPopup, "\n")) + 2
			}
			height = m.WinHeight - overhead
			if height < 1 {
				height = 1
			}
		}
	}
	content := cv.Render(width, height, m.NoColor)
	return content, true
}

// customViewRowCount returns the item count for the footer label in custom view modes.
func (m *Model) customViewRowCount() (count int, selected int, label string) {
	cv := m.activeCustomView()
	if cv == nil {
		return 0, 0, ""
	}

	// Sync filter state before counting.
	m.syncCustomViewFilter()

	return cv.RowCount()
}

// syncCustomViewFilter syncs the search panel query into the active custom view
// filter when the panel mode is "filter" and the search panel is active.
func (m *Model) syncCustomViewFilter() {
	if !m.AdvancedSearchActive || m.ListPanelMode != ListPanelModeFilter {
		return
	}
	if m.ViewMode == "list" && m.ListViewState != nil {
		m.ListViewState.Filter = m.AdvancedSearchQuery
	}
	if m.ViewMode == "diff" && m.DiffViewState != nil && m.DiffViewState.Filter != m.AdvancedSearchQuery {
		m.DiffViewState.Filter = m.AdvancedSearchQuery
		m.DiffViewState.Selected = 0
		m.DiffViewState.ScrollTop = 0
		m.DiffViewState.DetailScroll = 0
	}
	if m.ViewMode == "graph" && m.GraphViewState != nil && m.GraphViewState.Filter != m.AdvancedSearchQuery {
		m.GraphViewState.Filter = m.AdvancedSearchQuery
		m.GraphViewState.StageIdx = 0
		m.GraphViewState.NodeIdx = 0
		m.GraphViewState.ScrollTop = 0
	}
	if m.ViewMode == "plan" && m.PlanViewState != nil && m.PlanViewState.Filter != m.AdvancedSearchQuery {
		m.PlanViewState.Filter = m.AdvancedSearchQuery
		m.PlanViewState.StageIdx = 0
		m.PlanViewState.ActionIdx = 0
		m.PlanViewState.ScrollTop = 0
	}
	if m.ViewMode == "detail" && m.DetailViewState != nil && m.DetailViewState.HasSchemaSection() && m.DetailViewState.Filter != m.AdvancedSearchQuery {
		m.DetailViewState.Filter = m.AdvancedSearchQuery
		m.DetailViewState.SelectedTarget = 0
		m.DetailViewState.ScrollTop = 0
	}
}

// customSearchTitle returns the panel title override for the search/filter panel
// when a custom view is active. Returns "" when no override is needed
// (i.e. the default "Search" title should be used).
func (m *Model) customSearchTitle() string {
	cv := m.activeCustomView()
	if cv == nil {
		return ""
	}
	// The view itself may provide a title override.
	if t := cv.SearchTitle(); t != "" {
		return t
	}
	// Model-level overrides (e.g. list/diff/graph/plan/detail panel filter mode).
	if (m.ViewMode == "list" || m.ViewMode == "diff" || m.ViewMode == "graph" || m.ViewMode == "plan" || m.ViewMode == "detail") && m.ListPanelMode == ListPanelModeFilter {
		return "Filter"
	}
	return "" // default "Search"
}

// handleStatusViewKey handles key events when in status view mode.
// Returns (handled bool, model, cmd). Unhandled function keys return handled=false
// so Model.Update can fall back to handleMenuKey (e.g. custom F12 popups/actions).
func (m *Model) handleStatusViewKey(msg tea.KeyPressMsg) (bool, tea.Model, tea.Cmd) {
	if m.ViewMode != "status" || m.StatusViewState == nil {
		return false, m, nil
	}

	updated, cmd, handled := m.StatusViewState.handleKeyWithHandled(msg)
	if updated != nil {
		m.StatusViewState = updated
	}
	return handled, m, cmd
}

// handleFormViewKey handles key events when in form view mode.
// Unhandled function keys return handled=false so Model.Update can fall back to handleMenuKey.
func (m *Model) handleFormViewKey(msg tea.KeyPressMsg) (bool, tea.Model, tea.Cmd) {
	if m.ViewMode != "form" || m.FormViewState == nil {
		return false, m, nil
	}
	m.FormViewState.KeyMode = m.KeyMode
	m.FormViewState.NoColor = m.NoColor

	updated, cmd, handled := m.FormViewState.handleKeyWithHandled(msg)
	if updated != nil {
		m.FormViewState = updated
	}

	// Execute synchronous quit, cancel, or submit (when OnFormSubmit is nil)
	// directly so single-step transitions complete immediately in both interactive
	// mode and ApplyStartupKeys without invoking arbitrary tea.Cmd closures.
	if m.FormViewState != nil && m.FormViewState.PendingSyncAction != "" {
		syncAction := m.FormViewState.PendingSyncAction
		m.FormViewState.PendingSyncAction = ""
		switch syncAction {
		case "quit":
			resModel, quitCmd := m.handleFormHardQuit()
			return true, resModel, quitCmd
		case "cancel":
			resModel, cancelCmd := m.handleFormCancel()
			return true, resModel, cancelCmd
		case "submit":
			resModel, submitCmd := m.handleFormSubmitResult(formSubmitResultMsg{
				ReqID:  m.FormViewState.AsyncReqID,
				Result: m.FormViewState.PendingSubmitResult,
			})
			return true, resModel, submitCmd
		}
	}

	return handled, m, cmd
}
