package ui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/oakwood-commons/kvx/internal/formatter"
)

// PlanViewModel holds interactive state for phased execution plan rendering (x-kvx-plan).
type PlanViewModel struct {
	Config                *PlanDisplayConfig
	Schema                *DisplaySchema
	Plan                  formatter.ExecutionPlan
	StageIdx              int
	ActionIdx             int
	ScrollTop             int
	Filter                string
	SearchQuery           string
	KeyMode               KeyMode
	NoColor               bool
	Width                 int
	Height                int
	CollectionTitle       string
	FlashMsg              string
	FlashError            bool
	autoScrollInitialized bool
	lastAutoScrollKey     string
	scrollToBottom        bool
	selStartLine          int
	selEndLine            int
	totalLines            int
	availHeight           int
	windowWidth           int
	windowHeight          int
	renderedWidth         int
	renderedHeight        int
}

// isPlanViewNode reports whether node matches the structure expected by PlanDisplayConfig.
func isPlanViewNode(node any, cfg *PlanDisplayConfig) bool {
	if cfg == nil || node == nil {
		return false
	}
	return formatter.IsPlanCollection(node, cfg, true)
}

// buildPlanViewModel constructs a PlanViewModel from node and schema.
func buildPlanViewModel(node any, schema *DisplaySchema, keyMode KeyMode, noColor bool, width, height int) *PlanViewModel {
	if schema == nil || schema.Plan == nil {
		return nil
	}
	planCfg := schema.Plan
	plan, ok := formatter.BuildExecutionPlan(node, planCfg, schema.ColumnHints, true)
	if !ok {
		return nil
	}

	pv := &PlanViewModel{
		Config:       planCfg,
		Schema:       schema,
		Plan:         plan,
		KeyMode:      keyMode,
		NoColor:      noColor,
		Width:        width,
		Height:       height,
		windowWidth:  width,
		windowHeight: height,
	}

	title := strings.TrimSpace(formatter.EscapeControlChars(schema.Plan.Title))
	if title == "" {
		var parts []string
		if icon := strings.TrimSpace(formatter.EscapeControlChars(schema.Icon)); icon != "" {
			parts = append(parts, icon)
		}
		if ct := strings.TrimSpace(formatter.EscapeControlChars(schema.CollectionTitle)); ct != "" {
			parts = append(parts, ct)
		}
		if len(parts) > 0 {
			title = strings.Join(parts, " ")
		}
	}
	pv.CollectionTitle = title
	return pv
}

func filteredExecutionPlan(pv *PlanViewModel) formatter.ExecutionPlan {
	if pv == nil {
		return formatter.ExecutionPlan{}
	}
	if pv.Filter == "" && pv.SearchQuery == "" {
		return pv.Plan
	}

	filterLower := strings.ToLower(pv.Filter)
	searchLower := strings.ToLower(pv.SearchQuery)

	var filterActions func(items []formatter.PlanAction) []formatter.PlanAction
	filterActions = func(items []formatter.PlanAction) []formatter.PlanAction {
		var out []formatter.PlanAction
		for _, a := range items {
			matchedChildren := filterActions(a.Children)
			selfOK := planActionMatches(a, filterLower, searchLower)
			if !selfOK && len(matchedChildren) == 0 {
				continue
			}
			aCopy := a
			if len(a.Children) > 0 {
				if selfOK && len(matchedChildren) == 0 {
					aCopy.Children = clonePlanActions(a.Children)
				} else {
					aCopy.Children = matchedChildren
				}
			}
			out = append(out, aCopy)
		}
		return out
	}

	var stages []formatter.PlanStage
	flatIdx := 0
	var renumber func(items []formatter.PlanAction)
	renumber = func(items []formatter.PlanAction) {
		for i := range items {
			items[i].FlatIndex = flatIdx
			flatIdx++
			if len(items[i].Children) > 0 {
				renumber(items[i].Children)
			}
		}
	}

	for _, st := range pv.Plan.Stages {
		matched := filterActions(st.Actions)
		if len(matched) > 0 {
			renumber(matched)
			stages = append(stages, formatter.PlanStage{
				Name:    st.Name,
				IsCycle: st.IsCycle,
				Actions: matched,
			})
		}
	}

	return formatter.ExecutionPlan{
		Stages:       stages,
		Warnings:     pv.Plan.Warnings,
		TotalActions: flatIdx,
	}
}

func clonePlanActions(items []formatter.PlanAction) []formatter.PlanAction {
	if len(items) == 0 {
		return nil
	}
	out := make([]formatter.PlanAction, len(items))
	for i, it := range items {
		it.Children = clonePlanActions(it.Children)
		out[i] = it
	}
	return out
}

func (pv *PlanViewModel) autoScrollKey(selectedID string) string {
	if pv == nil {
		return ""
	}
	return selectedID + "\x00" + pv.Filter + "\x00" + pv.SearchQuery
}

// SetSize updates the plan view dimensions and resets cached viewport metrics
// and auto-scroll tracking only when the window size actually changed so
// restoring a saved plan view without resizing preserves manual scroll state.
func (pv *PlanViewModel) SetSize(width, height int) {
	if pv == nil {
		return
	}
	if pv.windowWidth == width && pv.windowHeight == height {
		return
	}
	pv.windowWidth = width
	pv.windowHeight = height
	pv.Width = width
	pv.Height = height
	pv.availHeight = 0
	pv.autoScrollInitialized = false
}

func (pv *PlanViewModel) markManualScroll() {
	if pv == nil {
		return
	}
	pv.scrollToBottom = false
	pv.autoScrollInitialized = true
	pv.lastAutoScrollKey = pv.autoScrollKey(pv.SelectedActionID())
}

func (m *Model) syncPlanViewportMetrics(pv *PlanViewModel) {
	if m == nil || pv == nil {
		return
	}
	w := pv.Width
	h := pv.Height
	if m.WinWidth > 0 {
		if m.isSplitPreviewActive() {
			leftW, _ := computeSplitPaneWidths(m.WinWidth, m.effectiveSplitLeftRatio())
			w = max(leftW-2, 10)
		} else {
			w = m.WinWidth
		}
	}
	if m.WinHeight > 0 && pv.availHeight == 0 {
		h = max(m.WinHeight-6, 1)
	}
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 18
	}
	pv.Width = w
	pv.Height = h
	_ = renderPlanView(pv, true)
}

func planActionMatches(a formatter.PlanAction, filterLower, searchLower string) bool {
	if searchLower != "" && !strings.Contains(strings.ToLower(a.SearchText), searchLower) {
		return false
	}
	if filterLower != "" {
		if !strings.Contains(strings.ToLower(a.VisibleID), filterLower) &&
			!strings.Contains(strings.ToLower(a.Label), filterLower) &&
			!strings.Contains(strings.ToLower(a.Status), filterLower) &&
			!strings.Contains(strings.ToLower(a.Summary), filterLower) &&
			!strings.Contains(strings.ToLower(a.When), filterLower) &&
			!strings.Contains(strings.ToLower(a.Deferred), filterLower) &&
			!strings.Contains(strings.ToLower(a.Fingerprint), filterLower) {
			return false
		}
	}
	return true
}

// ActionCount returns the number of currently visible actions in the plan view.
func (pv *PlanViewModel) ActionCount() int {
	if pv == nil {
		return 0
	}
	return filteredExecutionPlan(pv).TotalActions
}

func (pv *PlanViewModel) clampSelection(plan formatter.ExecutionPlan) {
	if pv == nil || len(plan.Stages) == 0 {
		if pv != nil {
			pv.StageIdx = 0
			pv.ActionIdx = 0
		}
		return
	}
	if pv.StageIdx < 0 {
		pv.StageIdx = 0
	}
	if pv.StageIdx >= len(plan.Stages) {
		pv.StageIdx = len(plan.Stages) - 1
	}
	flat := formatter.FlattenStageActions(plan.Stages[pv.StageIdx].Actions)
	if pv.ActionIdx < 0 || len(flat) == 0 {
		pv.ActionIdx = 0
		return
	}
	if pv.ActionIdx >= len(flat) {
		pv.ActionIdx = len(flat) - 1
	}
}

// SelectedAction returns the currently highlighted PlanAction.
func (pv *PlanViewModel) SelectedAction() (formatter.PlanAction, bool) {
	if pv == nil {
		return formatter.PlanAction{}, false
	}
	plan := filteredExecutionPlan(pv)
	if len(plan.Stages) == 0 {
		return formatter.PlanAction{}, false
	}
	pv.clampSelection(plan)
	flat := formatter.FlattenStageActions(plan.Stages[pv.StageIdx].Actions)
	if len(flat) == 0 {
		return formatter.PlanAction{}, false
	}
	return flat[pv.ActionIdx], true
}

// SelectedActionID returns the unique ID of the currently highlighted action, or "".
func (pv *PlanViewModel) SelectedActionID() string {
	a, ok := pv.SelectedAction()
	if !ok {
		return ""
	}
	return a.ID
}

// SelectByID moves selection to the action matching id if present, clamping otherwise.
func (pv *PlanViewModel) SelectByID(id string) bool {
	if pv == nil {
		return false
	}
	plan := filteredExecutionPlan(pv)
	if len(plan.Stages) == 0 {
		pv.StageIdx = 0
		pv.ActionIdx = 0
		return false
	}
	if id != "" {
		for si, st := range plan.Stages {
			flat := formatter.FlattenStageActions(st.Actions)
			for ai, a := range flat {
				if a.ID == id {
					pv.StageIdx = si
					pv.ActionIdx = ai
					return true
				}
			}
		}
	}
	pv.clampSelection(plan)
	return false
}

// ChildNavPath builds the CEL navigation path from basePath to action.
func (pv *PlanViewModel) ChildNavPath(basePath string, action formatter.PlanAction) string {
	cur := basePath
	for _, seg := range action.NavSegments {
		if seg.IsIndex {
			cur = buildPathWithKey(cur, fmt.Sprintf("[%d]", seg.Index))
		} else {
			cur = appendLiteralMapKeyPath(cur, seg.Key)
		}
	}
	return cur
}

func (m *Model) refreshLivePlanViewState() {
	pvCur := m.PlanViewState
	selID := pvCur.SelectedActionID()
	if selID != "" {
		m.PlanSelectedID = selID
	}
	targetNode := m.syncLiveCurrentNode()
	if pv := buildPlanViewModel(targetNode, MergeDisplaySchemaColumnHints(m.DisplaySchema, m.ColumnHints), m.KeyMode, m.NoColor, m.WinWidth, m.WinHeight); pv != nil {
		pv.Filter, pv.SearchQuery, pv.ScrollTop = pvCur.Filter, pvCur.SearchQuery, pvCur.ScrollTop
		pv.StageIdx, pv.ActionIdx = pvCur.StageIdx, pvCur.ActionIdx
		pv.SelectByID(selID)
		if pv.SelectedActionID() == selID {
			pv.markManualScroll()
		}
		m.PlanViewState = pv
		m.PlanSelectedID = pv.SelectedActionID()
	} else {
		m.updateViewMode(targetNode)
	}
	m.applyLayout(true)
}

func (m *Model) drillIntoPlanAction(pv *PlanViewModel, selAction formatter.PlanAction) (tea.Model, tea.Cmd) {
	return m.drillIntoStageItem(selAction.RawObject, pv.ChildNavPath(m.Path, selAction), func(normPath string) {
		m.PlanSelectedID = selAction.ID
		m.DetailDrillStack = append(m.DetailDrillStack, detailDrillFrame{
			ParentNode:     m.Node,
			ParentPath:     normalizePathForModel(m.Path),
			ParentViewMode: "plan",
			ChildPath:      normPath,
			SelectedID:     selAction.ID,
			ScrollTop:      pv.ScrollTop,
		})
	})
}

func stepPlanActionPrev(pv *PlanViewModel, plan formatter.ExecutionPlan) bool {
	if len(plan.Stages) == 0 {
		return false
	}
	if pv.ActionIdx > 0 {
		pv.ActionIdx--
		return true
	}
	if pv.StageIdx > 0 {
		pv.StageIdx--
		prevFlat := formatter.FlattenStageActions(plan.Stages[pv.StageIdx].Actions)
		if len(prevFlat) > 0 {
			pv.ActionIdx = len(prevFlat) - 1
		} else {
			pv.ActionIdx = 0
		}
		return true
	}
	return false
}

func stepPlanActionNext(pv *PlanViewModel, plan formatter.ExecutionPlan) bool {
	if len(plan.Stages) == 0 {
		return false
	}
	curFlat := formatter.FlattenStageActions(plan.Stages[pv.StageIdx].Actions)
	if pv.ActionIdx < len(curFlat)-1 {
		pv.ActionIdx++
		return true
	}
	if pv.StageIdx < len(plan.Stages)-1 {
		pv.StageIdx++
		pv.ActionIdx = 0
		return true
	}
	return false
}

// handlePlanViewKey processes key events when ViewMode == "plan".
func (m *Model) handlePlanViewKey(keyStr string) (bool, tea.Model, tea.Cmd) {
	if m.ViewMode != "plan" || m.PlanViewState == nil {
		return false, m, nil
	}

	pv := m.PlanViewState

	// Handle active search/filter input bar without swallowing text entry keys.
	if m.AdvancedSearchActive {
		if m.ListPanelMode == ListPanelModeFilter && pv.Filter != m.AdvancedSearchQuery {
			pv.Filter = m.AdvancedSearchQuery
			pv.StageIdx = 0
			pv.ActionIdx = 0
			pv.ScrollTop = 0
		}
		plan := filteredExecutionPlan(pv)
		pv.clampSelection(plan)

		switch keyStr {
		case "esc":
			m.AdvancedSearchActive = false
			m.AdvancedSearchQuery = ""
			m.SearchInput.SetValue("")
			m.SearchInput.Blur()
			if m.ListPanelMode == ListPanelModeFilter {
				pv.Filter = ""
			}
			pv.StageIdx = 0
			pv.ActionIdx = 0
			pv.ScrollTop = 0
			m.ListPanelMode = ""
			return true, m, nil
		case "enter":
			m.AdvancedSearchActive = false
			m.SearchInput.Blur()
			if m.ListPanelMode == ListPanelModeSearch {
				pv.SearchQuery = m.AdvancedSearchQuery
				pv.StageIdx = 0
				pv.ActionIdx = 0
				pv.ScrollTop = 0
			}
			m.ListPanelMode = ""
			return true, m, nil
		case "up":
			if stepPlanActionPrev(pv, plan) {
				pv.scrollToBottom = false
				m.SplitRightScroll = 0
			}
			return true, m, nil
		case "down":
			if stepPlanActionNext(pv, plan) {
				pv.scrollToBottom = false
				m.SplitRightScroll = 0
			}
			return true, m, nil
		case "left":
			if pv.StageIdx > 0 {
				pv.StageIdx--
				pv.ActionIdx = 0
				pv.scrollToBottom = false
				pv.clampSelection(plan)
				m.SplitRightScroll = 0
			}
			return true, m, nil
		case "right":
			if len(plan.Stages) > 0 && pv.StageIdx < len(plan.Stages)-1 {
				pv.StageIdx++
				pv.ActionIdx = 0
				pv.scrollToBottom = false
				pv.clampSelection(plan)
				m.SplitRightScroll = 0
			}
			return true, m, nil
		case "ctrl+c":
			m.clearPendingCLIOutput()
			return true, m, tea.Quit
		default:
			return false, m, nil
		}
	}

	plan := filteredExecutionPlan(pv)
	action := m.resolveViewAction(keyStr)

	var (
		selAction   formatter.PlanAction
		hasSelected bool
	)
	if len(plan.Stages) > 0 {
		pv.clampSelection(plan)
		selAction, hasSelected = pv.SelectedAction()

		if hasSelected && mayMatchItemFormKey(keyStr, m.KeyMode, m.DisplaySchema, false) {
			if formSchema, initVals, hasForm := resolveItemFormSchema(selAction.RawObject, m.DisplaySchema); hasForm {
				if matchesItemFormHotkey(keyStr, m.KeyMode, formSchema.Form, false) {
					resModel, cmd := m.openItemForm(formSchema, initVals)
					return true, resModel, cmd
				}
			}
		}
	}

	if !pv.autoScrollInitialized || pv.availHeight == 0 || pv.scrollToBottom || pv.autoScrollKey(selAction.ID) != pv.lastAutoScrollKey {
		m.syncPlanViewportMetrics(pv)
	}

	switch keyStr {
	case "pgdown", "pagedown", "ctrl+d":
		step := max(pv.availHeight/2, 1)
		pv.ScrollTop += step
		pv.markManualScroll()
		return true, m, nil
	case "pgup", "pageup", "ctrl+u":
		step := max(pv.availHeight/2, 1)
		pv.ScrollTop = max(pv.ScrollTop-step, 0)
		pv.markManualScroll()
		return true, m, nil
	}

	switch action { //nolint:exhaustive // unhandled actions fall through to esc / type-ahead filter
	case VimActionUp:
		if pv.availHeight > 0 && pv.ScrollTop > pv.selStartLine {
			pv.ScrollTop--
			pv.markManualScroll()
			return true, m, nil
		}
		if stepPlanActionPrev(pv, plan) {
			pv.scrollToBottom = false
			m.SplitRightScroll = 0
		} else if pv.ScrollTop > 0 {
			pv.ScrollTop--
			pv.markManualScroll()
		}
		return true, m, nil

	case VimActionDown:
		maxScroll := max(pv.totalLines-pv.availHeight, 0)
		if pv.availHeight > 0 && pv.selEndLine >= pv.ScrollTop+pv.availHeight && pv.ScrollTop < maxScroll {
			pv.ScrollTop++
			pv.markManualScroll()
			return true, m, nil
		}
		if stepPlanActionNext(pv, plan) {
			pv.scrollToBottom = false
			m.SplitRightScroll = 0
		} else if pv.availHeight == 0 || pv.ScrollTop < maxScroll {
			pv.ScrollTop++
			pv.markManualScroll()
		}
		return true, m, nil

	case VimActionForward:
		if len(plan.Stages) > 0 && pv.StageIdx < len(plan.Stages)-1 {
			pv.StageIdx++
			pv.ActionIdx = 0
			pv.scrollToBottom = false
			pv.clampSelection(plan)
			m.SplitRightScroll = 0
		}
		return true, m, nil

	case VimActionBack:
		if len(plan.Stages) > 0 && pv.StageIdx > 0 {
			pv.StageIdx--
			pv.ActionIdx = 0
			pv.scrollToBottom = false
			pv.clampSelection(plan)
			m.SplitRightScroll = 0
			return true, m, nil
		}
		if pv.Filter != "" {
			pv.Filter = ""
			pv.StageIdx = 0
			pv.ActionIdx = 0
			pv.ScrollTop = 0
			m.SplitRightScroll = 0
			return true, m, nil
		}
		if pv.SearchQuery != "" {
			pv.SearchQuery = ""
			pv.StageIdx = 0
			pv.ActionIdx = 0
			pv.ScrollTop = 0
			m.SplitRightScroll = 0
			return true, m, nil
		}
		res, cmd := m.navigateBack()
		return true, res, cmd

	case VimActionTop:
		pv.StageIdx = 0
		pv.ActionIdx = 0
		pv.ScrollTop = 0
		pv.scrollToBottom = false
		pv.autoScrollInitialized = false
		m.SplitRightScroll = 0
		return true, m, nil

	case VimActionBottom:
		if len(plan.Stages) > 0 {
			pv.StageIdx = len(plan.Stages) - 1
			lastFlat := formatter.FlattenStageActions(plan.Stages[pv.StageIdx].Actions)
			if len(lastFlat) > 0 {
				pv.ActionIdx = len(lastFlat) - 1
			} else {
				pv.ActionIdx = 0
			}
			m.SplitRightScroll = 0
		}
		pv.scrollToBottom = true
		return true, m, nil

	case VimActionEnter:
		if hasSelected {
			resModel, cmd := m.drillIntoPlanAction(pv, selAction)
			return true, resModel, cmd
		}
		return true, m, nil

	case VimActionSearch:
		m.ListPanelMode = ListPanelModeSearch
		m.AdvancedSearchActive = true
		m.AdvancedSearchCommitted = false
		m.AdvancedSearchQuery = ""
		m.SearchInput.SetValue("")
		m.SearchInput.SetCursor(0)
		return true, m, m.SearchInput.Focus()

	case VimActionFilter:
		m.ListPanelMode = ListPanelModeFilter
		m.AdvancedSearchActive = true
		m.AdvancedSearchCommitted = false
		m.AdvancedSearchQuery = pv.Filter
		m.SearchInput.SetValue(pv.Filter)
		m.SearchInput.SetCursor(utf8.RuneCountInString(pv.Filter))
		return true, m, m.SearchInput.Focus()

	case VimActionClearSearch:
		if pv.Filter != "" {
			pv.Filter = ""
			pv.StageIdx = 0
			pv.ActionIdx = 0
			pv.ScrollTop = 0
			m.SplitRightScroll = 0
			return true, m, nil
		}
		if pv.SearchQuery != "" {
			pv.SearchQuery = ""
			pv.StageIdx = 0
			pv.ActionIdx = 0
			pv.ScrollTop = 0
			m.SplitRightScroll = 0
			return true, m, nil
		}
		if m.FormPreviewReturnState != nil {
			res, cmd := m.navigateBack()
			return true, res, cmd
		}
		return true, m, nil

	case VimActionCopy, VimActionCopyValue, VimActionNextMatch, VimActionPrevMatch:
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

	if keyStr == "esc" {
		if pv.Filter != "" {
			pv.Filter = ""
			pv.StageIdx = 0
			pv.ActionIdx = 0
			pv.ScrollTop = 0
			m.SplitRightScroll = 0
			return true, m, nil
		}
		if pv.SearchQuery != "" {
			pv.SearchQuery = ""
			pv.StageIdx = 0
			pv.ActionIdx = 0
			pv.ScrollTop = 0
			m.SplitRightScroll = 0
			return true, m, nil
		}
		res, cmd := m.navigateBack()
		return true, res, cmd
	}

	if action == VimActionNone {
		if len(keyStr) == 1 && keyStr >= " " && keyStr <= "~" {
			if m.AllowFilter {
				pv.Filter += keyStr
				pv.StageIdx = 0
				pv.ActionIdx = 0
				pv.ScrollTop = 0
				m.SplitRightScroll = 0
			}
			return true, m, nil
		}
		if keyStr == "backspace" {
			if m.AllowFilter && pv.Filter != "" {
				runes := []rune(pv.Filter)
				pv.Filter = string(runes[:len(runes)-1])
				pv.StageIdx = 0
				pv.ActionIdx = 0
				pv.ScrollTop = 0
				m.SplitRightScroll = 0
			}
			return true, m, nil
		}
	}

	return false, m, nil
}

// buildPlanSplitPreviewContent renders the right-hand split preview pane for the
// selected plan action, prioritizing its full materialized inputs subtree.
func (m *Model) buildPlanSplitPreviewContent(rightWidth int, noColor bool, colHints map[string]formatter.ColumnHint) (title string, lines []string, ok bool) {
	if m == nil || m.PlanViewState == nil {
		return "", nil, false
	}
	m.syncCustomViewFilter()
	sel, hasSel := m.PlanViewState.SelectedAction()
	if !hasSel {
		return "", nil, false
	}

	label := strings.TrimSpace(escapeDiffControlChars(sel.Label))
	if label == "" {
		label = strings.TrimSpace(escapeDiffControlChars(sel.VisibleID))
	}
	if label == "" {
		label = "Preview"
	}

	innerWidth := max(rightWidth-2, 8)
	capLimit := unfocusedCollectionPreviewCap
	if m.SplitFocusedRight {
		capLimit = focusedCollectionPreviewCap
	}

	th := CurrentTheme()
	styles := formatter.StylesFromColors(TableColorsFromTheme(th))
	if len(colHints) > 0 {
		styles.ColumnHints = colHints
	}

	var out []string
	// Action summary header line(s) for context.
	hdrText := label
	if sel.Status != "" {
		hdrText = "[" + sel.Status + "] " + label
	}
	for _, hl := range strings.Split(wrapPlainWithHardBreak(hdrText, innerWidth), "\n") {
		if noColor {
			out = append(out, hl)
		} else {
			out = append(out, styles.Key.Bold(true).Render(hl))
		}
	}
	if sel.Summary != "" {
		for _, sl := range strings.Split(wrapPlainWithHardBreak(escapeDiffControlChars(sel.Summary), innerWidth), "\n") {
			if noColor {
				out = append(out, sl)
			} else {
				out = append(out, styles.Value.Render(sl))
			}
		}
	}

	emitMeta := func(k, v string) {
		if v == "" {
			return
		}
		for _, ml := range strings.Split(wrapPlainWithHardBreak(k+": "+escapeDiffControlChars(v), innerWidth), "\n") {
			if noColor {
				out = append(out, ml)
			} else {
				out = append(out, styles.DebugColor.Render(ml))
			}
		}
	}
	emitMeta("when", sel.When)
	if len(sel.DependsOn) > 0 && !sel.DependsOnHidden {
		emitMeta("dependsOn", strings.Join(sel.DependsOn, ", "))
	}
	emitMeta("deferred", sel.Deferred)
	emitMeta("fingerprint", sel.Fingerprint)

	if sel.HasInputs {
		title = label + " · inputs"
		out = append(out, "")
		secHdr := "Materialized Inputs"
		if !noColor {
			secStyle := lipgloss.NewStyle().Bold(true)
			if th.StatusColor != nil {
				secStyle = secStyle.Foreground(th.StatusColor)
			}
			secHdr = secStyle.Render(secHdr)
		}
		out = append(out, secHdr)

		inLines := formatter.RenderPlanInputsLines(sel.Inputs, innerWidth, capLimit, noColor, styles)
		for _, il := range inLines {
			out = append(out, clampANSITextWidth(il, innerWidth))
		}
		return title, out, true
	}

	title = label
	out = append(out, "")
	emptyNotice := "(no materialized inputs)"
	if !noColor {
		emptyNotice = styles.DebugColor.Render(emptyNotice)
	}
	out = append(out, emptyNotice)
	return title, out, true
}

func renderPlanView(pv *PlanViewModel, noColor bool) string {
	if pv == nil || (pv.Plan.TotalActions == 0 && len(pv.Plan.Warnings) == 0) {
		return "  (empty)"
	}

	plan := filteredExecutionPlan(pv)
	if len(plan.Stages) == 0 && (pv.Filter != "" || pv.SearchQuery != "") {
		return "  (no matches)"
	}

	pv.clampSelection(plan)
	selAction, _ := pv.SelectedAction()

	th := CurrentTheme()
	styles := formatter.StylesFromColors(TableColorsFromTheme(th))
	var colHints map[string]formatter.ColumnHint
	if pv.Schema != nil && len(pv.Schema.ColumnHints) > 0 {
		colHints = pv.Schema.ColumnHints
		styles.ColumnHints = colHints
	}

	contentWidth := max(pv.Width-2, 12)
	availHeight := max(pv.Height, 3)

	rendered, lineRanges := formatter.RenderExecutionPlanWith(plan, formatter.PlanOptions{
		Width:       contentWidth,
		NoColor:     noColor,
		Config:      pv.Config,
		ColumnHints: colHints,
		SelectedID:  selAction.ID,
	}, styles)

	lines := strings.Split(strings.TrimRight(rendered, "\n"), "\n")
	if len(lines) == 0 {
		return "  (empty)"
	}

	maxScroll := max(len(lines)-availHeight, 0)
	pv.totalLines = len(lines)
	pv.availHeight = availHeight
	pv.selStartLine = 0
	pv.selEndLine = 0

	if rng, ok := lineRanges[selAction.ID]; ok {
		startLine, endLine := rng[0], rng[1]
		if startLine <= 2 {
			startLine = 0 // keep Phase 1 heading + rule visible when top action is selected
		}
		pv.selStartLine = startLine
		pv.selEndLine = endLine

		curKey := pv.autoScrollKey(selAction.ID)
		if !pv.scrollToBottom && (!pv.autoScrollInitialized || curKey != pv.lastAutoScrollKey) {
			pv.autoScrollInitialized = true
			pv.lastAutoScrollKey = curKey
			if startLine < pv.ScrollTop {
				pv.ScrollTop = startLine
			}
			if endLine >= pv.ScrollTop+availHeight {
				pv.ScrollTop = endLine - availHeight + 1
				if pv.ScrollTop > startLine {
					pv.ScrollTop = startLine
				}
			}
		}
	}

	if pv.scrollToBottom {
		pv.ScrollTop = maxScroll
		pv.scrollToBottom = false
		pv.autoScrollInitialized = true
		pv.lastAutoScrollKey = pv.autoScrollKey(selAction.ID)
	}

	if pv.ScrollTop > maxScroll {
		pv.ScrollTop = maxScroll
	}
	if pv.ScrollTop < 0 {
		pv.ScrollTop = 0
	}

	endIdx := min(pv.ScrollTop+availHeight, len(lines))
	return strings.Join(lines[pv.ScrollTop:endIdx], "\n")
}

// --- CustomView interface implementation ---

func (pv *PlanViewModel) Title() string       { return pv.CollectionTitle }
func (pv *PlanViewModel) FooterBar() string   { return "" }
func (pv *PlanViewModel) HandlesSearch() bool { return true }
func (pv *PlanViewModel) Init() tea.Cmd       { return nil }
func (pv *PlanViewModel) SearchTitle() string { return "" }

func (pv *PlanViewModel) FlashMessage() (string, bool) {
	if pv.FlashMsg != "" {
		return pv.FlashMsg, pv.FlashError
	}
	return "", false
}

func (pv *PlanViewModel) Render(width, height int, noColor bool) string {
	if (pv.renderedWidth > 0 || pv.renderedHeight > 0) && (pv.renderedWidth != width || pv.renderedHeight != height) {
		pv.availHeight = 0
		pv.autoScrollInitialized = false
	}
	pv.Width = width
	pv.Height = height
	pv.renderedWidth = width
	pv.renderedHeight = height
	pv.NoColor = noColor
	return renderPlanView(pv, noColor)
}

func (pv *PlanViewModel) RowCount() (count int, selected int, label string) {
	if pv == nil {
		return 0, 0, "plan: 0/0"
	}
	plan := filteredExecutionPlan(pv)
	total := plan.TotalActions
	sel := 0
	if a, ok := pv.SelectedAction(); ok {
		sel = a.FlatIndex + 1
	}
	if sel > total {
		sel = total
	}
	filterSuffix := ""
	if pv.SearchQuery != "" {
		filterSuffix += " /" + pv.SearchQuery
	}
	if pv.Filter != "" {
		filterSuffix += " f:" + pv.Filter
	}
	return total, sel, fmt.Sprintf("plan: %d/%d%s", sel, total, filterSuffix)
}

func (pv *PlanViewModel) Update(_ tea.Msg) (CustomView, tea.Cmd) {
	return pv, nil
}
