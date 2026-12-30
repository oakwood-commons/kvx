package ui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/oakwood-commons/kvx/internal/formatter"
)

// GraphViewModel holds interactive state for phased DAG rendering (x-kvx-graph).
type GraphViewModel struct {
	Config          *GraphDisplayConfig
	Schema          *DisplaySchema
	Plan            formatter.GraphPlan
	StageIdx        int
	NodeIdx         int
	ScrollTop       int
	Filter          string
	SearchQuery     string
	KeyMode         KeyMode
	NoColor         bool
	Width           int
	Height          int
	WindowWidth     int
	CollectionTitle string
	FlashMsg        string
	FlashError      bool
}

// isGraphViewNode reports whether node matches the structure expected by GraphDisplayConfig.
func isGraphViewNode(node any, cfg *GraphDisplayConfig) bool {
	if cfg == nil || node == nil {
		return false
	}
	return formatter.IsGraphCollection(node, cfg, true)
}

// buildGraphViewModel constructs a GraphViewModel from node and schema.
func buildGraphViewModel(node any, schema *DisplaySchema, keyMode KeyMode, noColor bool, width, height int) *GraphViewModel {
	if schema == nil || schema.Graph == nil {
		return nil
	}
	plan, ok := formatter.BuildGraphPlan(node, schema.Graph, schema.ColumnHints, true)
	if !ok {
		return nil
	}

	gv := &GraphViewModel{
		Config:      schema.Graph,
		Schema:      schema,
		Plan:        plan,
		KeyMode:     keyMode,
		NoColor:     noColor,
		Width:       width,
		Height:      height,
		WindowWidth: width,
	}

	title := strings.TrimSpace(formatter.EscapeControlChars(schema.Graph.Title))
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
	gv.CollectionTitle = title
	return gv
}

func filteredGraphPlan(gv *GraphViewModel) formatter.GraphPlan {
	if gv == nil {
		return formatter.GraphPlan{}
	}
	if gv.Filter == "" && gv.SearchQuery == "" {
		return gv.Plan
	}

	filterLower := strings.ToLower(gv.Filter)
	searchLower := strings.ToLower(gv.SearchQuery)

	var stages []formatter.GraphStage
	flatIdx := 0
	for _, st := range gv.Plan.Stages {
		var matched []formatter.GraphNode
		for _, n := range st.Nodes {
			if searchLower != "" && !strings.Contains(strings.ToLower(n.SearchText), searchLower) {
				continue
			}
			if filterLower != "" {
				if !strings.Contains(strings.ToLower(n.ID), filterLower) &&
					!strings.Contains(strings.ToLower(n.Label), filterLower) &&
					!strings.Contains(strings.ToLower(n.Status), filterLower) &&
					!strings.Contains(strings.ToLower(n.Subtitle), filterLower) {
					continue
				}
			}
			nCopy := n
			nCopy.FlatIndex = flatIdx
			flatIdx++
			matched = append(matched, nCopy)
		}
		if len(matched) > 0 {
			stages = append(stages, formatter.GraphStage{
				Name:    st.Name,
				IsCycle: st.IsCycle,
				Nodes:   matched,
			})
		}
	}

	return formatter.GraphPlan{
		Stages:          stages,
		WrapperPath:     gv.Plan.WrapperPath,
		WrapperKeys:     gv.Plan.WrapperKeys,
		IsMapCollection: gv.Plan.IsMapCollection,
		TotalNodes:      flatIdx,
	}
}

// NodeCount returns the number of currently visible nodes in the graph view.
func (gv *GraphViewModel) NodeCount() int {
	if gv == nil {
		return 0
	}
	return filteredGraphPlan(gv).TotalNodes
}

func (gv *GraphViewModel) clampSelection(plan formatter.GraphPlan) {
	if gv == nil || len(plan.Stages) == 0 {
		if gv != nil {
			gv.StageIdx = 0
			gv.NodeIdx = 0
		}
		return
	}
	if gv.StageIdx < 0 {
		gv.StageIdx = 0
	}
	if gv.StageIdx >= len(plan.Stages) {
		gv.StageIdx = len(plan.Stages) - 1
	}
	nodes := plan.Stages[gv.StageIdx].Nodes
	if gv.NodeIdx < 0 || len(nodes) == 0 {
		gv.NodeIdx = 0
		return
	}
	if gv.NodeIdx >= len(nodes) {
		gv.NodeIdx = len(nodes) - 1
	}
}

// SelectedNode returns the currently highlighted GraphNode.
func (gv *GraphViewModel) SelectedNode() (formatter.GraphNode, bool) {
	if gv == nil {
		return formatter.GraphNode{}, false
	}
	plan := filteredGraphPlan(gv)
	if len(plan.Stages) == 0 {
		return formatter.GraphNode{}, false
	}
	gv.clampSelection(plan)
	nodes := plan.Stages[gv.StageIdx].Nodes
	if len(nodes) == 0 {
		return formatter.GraphNode{}, false
	}
	return nodes[gv.NodeIdx], true
}

// SelectedNodeID returns the ID of the currently highlighted node, or "".
func (gv *GraphViewModel) SelectedNodeID() string {
	n, ok := gv.SelectedNode()
	if !ok {
		return ""
	}
	return n.ID
}

// SelectByID moves selection to the node matching id if present, clamping otherwise.
func (gv *GraphViewModel) SelectByID(id string) bool {
	if gv == nil {
		return false
	}
	plan := filteredGraphPlan(gv)
	if len(plan.Stages) == 0 {
		gv.StageIdx = 0
		gv.NodeIdx = 0
		return false
	}
	if id != "" {
		for si, st := range plan.Stages {
			for ni, n := range st.Nodes {
				if n.ID == id {
					gv.StageIdx = si
					gv.NodeIdx = ni
					return true
				}
			}
		}
	}
	gv.clampSelection(plan)
	return false
}

func appendLiteralMapKeyPath(basePath, mapKey string) string {
	if isValidCELIdentifier(mapKey) {
		if basePath != "" {
			return basePath + "." + mapKey
		}
		return "_." + mapKey
	}
	if basePath != "" {
		return basePath + celBracketExpr(mapKey)
	}
	return "_" + celBracketExpr(mapKey)
}

// ChildNavPath builds the navigation path from basePath to node.
func (gv *GraphViewModel) ChildNavPath(basePath string, node formatter.GraphNode) string {
	cur := basePath
	if gv != nil {
		switch {
		case len(gv.Plan.WrapperKeys) > 0:
			for _, seg := range gv.Plan.WrapperKeys {
				cur = appendLiteralMapKeyPath(cur, seg)
			}
		case gv.Plan.WrapperPath != "":
			for _, seg := range strings.Split(gv.Plan.WrapperPath, ".") {
				if seg != "" {
					cur = appendLiteralMapKeyPath(cur, seg)
				}
			}
		}
	}
	if gv != nil && gv.Plan.IsMapCollection {
		return appendLiteralMapKeyPath(cur, node.SourceKey)
	}
	return buildPathWithKey(cur, node.SourceKey)
}

func (m *Model) drillIntoStageItem(rawObj map[string]any, childPath string, recordDrill func(normPath string)) (tea.Model, tea.Cmd) {
	if (m.DisplaySchema == nil || m.DisplaySchema.Detail == nil) && m.DisplaySchema != nil {
		if formSchema, initVals, hasForm := resolveItemFormSchema(rawObj, m.DisplaySchema); hasForm {
			return m.openItemForm(formSchema, initVals)
		}
	}

	m.DetailSourcePath = m.Path
	m.storeCursorForPath(m.Path)

	normPath := normalizePathForModel(childPath)
	recordDrill(normPath)
	if m.DisplaySchema != nil && m.DisplaySchema.Detail != nil {
		m.ViewMode = "detail"
	} else {
		m.ViewMode = ""
	}
	newModel := m.NavigateTo(rawObj, normPath)
	newModel.PathKeys = parsePathKeys(newModel.Path)
	newModel.applyLayout(true)
	return newModel, nil
}

func (m *Model) refreshLiveGraphViewState() {
	gvCur := m.GraphViewState
	selID := gvCur.SelectedNodeID()
	if selID != "" {
		m.GraphSelectedID = selID
	}
	targetNode := m.syncLiveCurrentNode()
	if gv := buildGraphViewModel(targetNode, m.DisplaySchema, m.KeyMode, m.NoColor, m.WinWidth, m.WinHeight); gv != nil {
		gv.Filter, gv.SearchQuery, gv.ScrollTop = gvCur.Filter, gvCur.SearchQuery, gvCur.ScrollTop
		gv.StageIdx, gv.NodeIdx = gvCur.StageIdx, gvCur.NodeIdx
		gv.WindowWidth = m.WinWidth
		gv.SelectByID(selID)
		m.GraphViewState = gv
		m.GraphSelectedID = gv.SelectedNodeID()
	} else {
		m.updateViewMode(targetNode)
	}
	m.applyLayout(true)
}

func (m *Model) syncLiveCurrentNode() any {
	targetNode, resolvedPath := resolveLivePath(m.navRoot(), m.Path)
	m.Node = targetNode
	m.Path = resolvedPath
	m.PathKeys = parsePathKeys(resolvedPath)
	return targetNode
}

func (m *Model) drillIntoGraphNode(gv *GraphViewModel, selNode formatter.GraphNode) (tea.Model, tea.Cmd) {
	return m.drillIntoStageItem(selNode.RawObject, gv.ChildNavPath(m.Path, selNode), func(normPath string) {
		m.GraphSelectedID = selNode.ID
		m.DetailDrillStack = append(m.DetailDrillStack, detailDrillFrame{
			ParentNode:     m.Node,
			ParentPath:     normalizePathForModel(m.Path),
			ParentViewMode: "graph",
			ChildPath:      normPath,
			SelectedID:     selNode.ID,
			ScrollTop:      gv.ScrollTop,
		})
	})
}

func stepGraphNodePrev(gv *GraphViewModel, plan formatter.GraphPlan) bool {
	if gv == nil || len(plan.Stages) == 0 {
		return false
	}
	gv.clampSelection(plan)
	if gv.NodeIdx > 0 {
		gv.NodeIdx--
		return true
	}
	if gv.StageIdx > 0 {
		gv.StageIdx--
		prevNodes := plan.Stages[gv.StageIdx].Nodes
		if len(prevNodes) > 0 {
			gv.NodeIdx = len(prevNodes) - 1
		} else {
			gv.NodeIdx = 0
		}
		return true
	}
	return false
}

func stepGraphNodeNext(gv *GraphViewModel, plan formatter.GraphPlan) bool {
	if gv == nil || len(plan.Stages) == 0 {
		return false
	}
	gv.clampSelection(plan)
	if gv.NodeIdx < len(plan.Stages[gv.StageIdx].Nodes)-1 {
		gv.NodeIdx++
		return true
	}
	if gv.StageIdx < len(plan.Stages)-1 {
		gv.StageIdx++
		gv.NodeIdx = 0
		gv.clampSelection(plan)
		return true
	}
	return false
}

// handleGraphViewKey processes key events when ViewMode == "graph".
func (m *Model) handleGraphViewKey(keyStr string) (bool, tea.Model, tea.Cmd) {
	if m.ViewMode != "graph" || m.GraphViewState == nil {
		return false, m, nil
	}

	gv := m.GraphViewState

	// Handle active search/filter input bar without swallowing text entry keys.
	if m.AdvancedSearchActive {
		if m.ListPanelMode == ListPanelModeFilter && gv.Filter != m.AdvancedSearchQuery {
			gv.Filter = m.AdvancedSearchQuery
			gv.StageIdx = 0
			gv.NodeIdx = 0
			gv.ScrollTop = 0
		}
		plan := filteredGraphPlan(gv)
		gv.clampSelection(plan)

		switch keyStr {
		case "esc":
			m.AdvancedSearchActive = false
			m.AdvancedSearchQuery = ""
			m.SearchInput.SetValue("")
			m.SearchInput.Blur()
			if m.ListPanelMode == ListPanelModeFilter {
				gv.Filter = ""
			}
			gv.StageIdx = 0
			gv.NodeIdx = 0
			gv.ScrollTop = 0
			m.ListPanelMode = ""
			return true, m, nil
		case "enter":
			m.AdvancedSearchActive = false
			m.SearchInput.Blur()
			if m.ListPanelMode == ListPanelModeSearch {
				gv.SearchQuery = m.AdvancedSearchQuery
				gv.StageIdx = 0
				gv.NodeIdx = 0
				gv.ScrollTop = 0
			}
			m.ListPanelMode = ""
			return true, m, nil
		case "up":
			if stepGraphNodePrev(gv, plan) {
				m.SplitRightScroll = 0
			}
			return true, m, nil
		case "down":
			if stepGraphNodeNext(gv, plan) {
				m.SplitRightScroll = 0
			}
			return true, m, nil
		case "left":
			if gv.StageIdx > 0 {
				gv.StageIdx--
				gv.clampSelection(plan)
				m.SplitRightScroll = 0
			}
			return true, m, nil
		case "right":
			if len(plan.Stages) > 0 && gv.StageIdx < len(plan.Stages)-1 {
				gv.StageIdx++
				gv.clampSelection(plan)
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

	plan := filteredGraphPlan(gv)
	action := m.resolveViewAction(keyStr)

	var (
		selNode     formatter.GraphNode
		hasSelected bool
	)
	if len(plan.Stages) > 0 {
		gv.clampSelection(plan)
		selNode, hasSelected = gv.SelectedNode()

		// Check per-item x-kvx-form hotkey before type-ahead filtering.
		if hasSelected && mayMatchItemFormKey(keyStr, m.KeyMode, m.DisplaySchema, false) {
			if formSchema, initVals, hasForm := resolveItemFormSchema(selNode.RawObject, m.DisplaySchema); hasForm {
				if matchesItemFormHotkey(keyStr, m.KeyMode, formSchema.Form, false) {
					resModel, cmd := m.openItemForm(formSchema, initVals)
					return true, resModel, cmd
				}
			}
		}
	}

	switch action { //nolint:exhaustive // unhandled actions fall through to esc / type-ahead filter
	case VimActionUp:
		if stepGraphNodePrev(gv, plan) {
			m.SplitRightScroll = 0
		}
		return true, m, nil

	case VimActionDown:
		if stepGraphNodeNext(gv, plan) {
			m.SplitRightScroll = 0
		}
		return true, m, nil

	case VimActionForward:
		if len(plan.Stages) > 0 && gv.StageIdx < len(plan.Stages)-1 {
			gv.StageIdx++
			gv.clampSelection(plan)
			m.SplitRightScroll = 0
		}
		return true, m, nil

	case VimActionBack:
		if len(plan.Stages) > 0 && gv.StageIdx > 0 {
			gv.StageIdx--
			gv.clampSelection(plan)
			m.SplitRightScroll = 0
			return true, m, nil
		}
		if gv.Filter != "" {
			gv.Filter = ""
			gv.StageIdx = 0
			gv.NodeIdx = 0
			gv.ScrollTop = 0
			m.SplitRightScroll = 0
			return true, m, nil
		}
		if gv.SearchQuery != "" {
			gv.SearchQuery = ""
			gv.StageIdx = 0
			gv.NodeIdx = 0
			gv.ScrollTop = 0
			m.SplitRightScroll = 0
			return true, m, nil
		}
		res, cmd := m.navigateBack()
		return true, res, cmd

	case VimActionTop:
		gv.StageIdx = 0
		gv.NodeIdx = 0
		gv.ScrollTop = 0
		m.SplitRightScroll = 0
		return true, m, nil

	case VimActionBottom:
		if len(plan.Stages) > 0 {
			gv.StageIdx = len(plan.Stages) - 1
			gv.NodeIdx = len(plan.Stages[gv.StageIdx].Nodes) - 1
			m.SplitRightScroll = 0
		}
		return true, m, nil

	case VimActionEnter:
		if hasSelected {
			resModel, cmd := m.drillIntoGraphNode(gv, selNode)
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
		m.AdvancedSearchQuery = gv.Filter
		m.SearchInput.SetValue(gv.Filter)
		m.SearchInput.SetCursor(utf8.RuneCountInString(gv.Filter))
		return true, m, m.SearchInput.Focus()

	case VimActionClearSearch:
		if gv.Filter != "" {
			gv.Filter = ""
			gv.StageIdx = 0
			gv.NodeIdx = 0
			gv.ScrollTop = 0
			m.SplitRightScroll = 0
			return true, m, nil
		}
		if gv.SearchQuery != "" {
			gv.SearchQuery = ""
			gv.StageIdx = 0
			gv.NodeIdx = 0
			gv.ScrollTop = 0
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
		if gv.Filter != "" {
			gv.Filter = ""
			gv.StageIdx = 0
			gv.NodeIdx = 0
			gv.ScrollTop = 0
			m.SplitRightScroll = 0
			return true, m, nil
		}
		if gv.SearchQuery != "" {
			gv.SearchQuery = ""
			gv.StageIdx = 0
			gv.NodeIdx = 0
			gv.ScrollTop = 0
			m.SplitRightScroll = 0
			return true, m, nil
		}
		res, cmd := m.navigateBack()
		return true, res, cmd
	}

	if action == VimActionNone {
		if len(keyStr) == 1 && keyStr >= " " && keyStr <= "~" {
			if m.AllowFilter {
				gv.Filter += keyStr
				gv.StageIdx = 0
				gv.NodeIdx = 0
				gv.ScrollTop = 0
				m.SplitRightScroll = 0
			}
			return true, m, nil
		}
		if keyStr == "backspace" {
			if m.AllowFilter && gv.Filter != "" {
				runes := []rune(gv.Filter)
				gv.Filter = string(runes[:len(runes)-1])
				gv.StageIdx = 0
				gv.NodeIdx = 0
				gv.ScrollTop = 0
				m.SplitRightScroll = 0
			}
			return true, m, nil
		}
	}

	return false, m, nil
}

// renderGraphView renders the interactive phased DAG with automatic viewport scrolling.
func renderGraphView(gv *GraphViewModel, noColor bool) string {
	if gv == nil || gv.Plan.TotalNodes == 0 {
		return "  (empty)"
	}

	plan := filteredGraphPlan(gv)
	if len(plan.Stages) == 0 {
		return "  (no matches)"
	}

	gv.clampSelection(plan)
	selNode, _ := gv.SelectedNode()

	th := CurrentTheme()
	styles := formatter.StylesFromColors(TableColorsFromTheme(th))
	var colHints map[string]formatter.ColumnHint
	if gv.Schema != nil && len(gv.Schema.ColumnHints) > 0 {
		colHints = gv.Schema.ColumnHints
		styles.ColumnHints = colHints
	}

	contentWidth := gv.Width - 2
	if contentWidth < 10 {
		contentWidth = 10
	}
	availHeight := gv.Height
	if availHeight < 3 {
		availHeight = 3
	}

	rendered, lineRanges, _ := formatter.RenderGraphPlanWith(plan, formatter.GraphOptions{
		Width:       contentWidth,
		NoColor:     noColor,
		Config:      gv.Config,
		ColumnHints: colHints,
		SelectedID:  selNode.ID,
	}, styles)

	lines := strings.Split(strings.TrimRight(rendered, "\n"), "\n")
	if len(lines) == 0 {
		return "  (empty)"
	}

	if rng, ok := lineRanges[selNode.ID]; ok {
		startLine, endLine := rng[0], rng[1]
		if startLine <= 1 {
			startLine = 0 // keep stage header visible when top card is selected
		}
		if startLine < gv.ScrollTop {
			gv.ScrollTop = startLine
		}
		if endLine >= gv.ScrollTop+availHeight {
			gv.ScrollTop = endLine - availHeight + 1
			if gv.ScrollTop > startLine {
				gv.ScrollTop = startLine
			}
		}
	}

	maxScroll := len(lines) - availHeight
	if maxScroll < 0 {
		maxScroll = 0
	}
	if gv.ScrollTop > maxScroll {
		gv.ScrollTop = maxScroll
	}
	if gv.ScrollTop < 0 {
		gv.ScrollTop = 0
	}

	endIdx := gv.ScrollTop + availHeight
	if endIdx > len(lines) {
		endIdx = len(lines)
	}
	return strings.Join(lines[gv.ScrollTop:endIdx], "\n")
}

// SetSize updates the graph view dimensions from window resize events.
func (gv *GraphViewModel) SetSize(width, height int) {
	if gv == nil {
		return
	}
	gv.Width = width
	gv.Height = height
	gv.WindowWidth = width
}

// --- CustomView interface implementation ---

func (gv *GraphViewModel) Title() string { return gv.CollectionTitle }

func (gv *GraphViewModel) FooterBar() string {
	return gv.footerBarWithHint("")
}

func (gv *GraphViewModel) footerBarWithHint(extraHint string) string {
	if gv == nil {
		return ""
	}
	fkeyStyle := lipgloss.NewStyle()
	if !gv.NoColor {
		th := CurrentTheme()
		if th.FooterFG != nil {
			fkeyStyle = fkeyStyle.Foreground(th.FooterFG)
		}
		if th.FooterBG != nil {
			fkeyStyle = fkeyStyle.Background(th.FooterBG)
		}
		fkeyStyle = fkeyStyle.Bold(true)
	}
	renderKey := func(k string) string {
		if !gv.NoColor {
			return fkeyStyle.Render(k)
		}
		return k
	}

	maxW := gv.WindowWidth
	if maxW <= 0 {
		maxW = gv.Width
	}
	showSplit := maxW <= 0 || maxW >= DefaultSplitMinWidth
	navHint := renderKey("←/→") + " phase  " + renderKey("↑/↓") + " node"

	menu := CurrentMenuConfig()
	if menu.Items == nil {
		menu = DefaultMenuConfig()
	}
	menuEntry := func(actionName string) string {
		item, ok := menu.Items[actionName]
		if !ok || !item.Enabled || item.Label == "" {
			return ""
		}
		var key string
		switch gv.KeyMode {
		case KeyModeEmacs:
			key = formatEmacsKey(item.Keys.Emacs)
		case KeyModeFunction:
			key = strings.ToUpper(item.Keys.Function)
		case KeyModeVim:
			fallthrough
		default:
			key = item.Keys.Vim
		}
		if key == "" {
			return ""
		}
		return renderKey(key) + " " + item.Label
	}

	helpEntry := menuEntry("help")
	middleActions := []string{"search", "filter", "view_toggle"}
	if showSplit {
		middleActions = append(middleActions, "split_toggle")
	}
	middleParts := make([]string, 0, len(middleActions))
	for _, actionName := range middleActions {
		if entry := menuEntry(actionName); entry != "" {
			middleParts = append(middleParts, entry)
		}
	}
	quitEntry := menuEntry("quit")

	parts := make([]string, 0, len(middleParts)+4)
	if helpEntry != "" {
		parts = append(parts, helpEntry)
	}
	parts = append(parts, navHint)
	parts = append(parts, middleParts...)
	if extraHint != "" {
		parts = append(parts, extraHint)
	}
	if quitEntry != "" {
		parts = append(parts, quitEntry)
	}

	fitParts := func(entries []string) string {
		if quitEntry != "" {
			return fitFooterPartsPinLast(entries, maxW)
		}
		return fitFooterParts(entries, maxW)
	}

	if extraHint != "" && maxW > 0 && ansiVisibleWidth(strings.Join(parts, " ")) > maxW {
		// On tight widths, keep the item action hint ahead of search/filter/view so
		// it survives right-side truncation alongside any pinned quit entry.
		prioritized := make([]string, 0, len(parts))
		if helpEntry != "" {
			prioritized = append(prioritized, helpEntry)
		}
		prioritized = append(prioritized, navHint, extraHint)
		prioritized = append(prioritized, middleParts...)
		if quitEntry != "" {
			prioritized = append(prioritized, quitEntry)
		}
		return fitParts(prioritized)
	}

	return fitParts(parts)
}

func (gv *GraphViewModel) HandlesSearch() bool { return true }
func (gv *GraphViewModel) Init() tea.Cmd       { return nil }
func (gv *GraphViewModel) SearchTitle() string { return "" }

func (gv *GraphViewModel) FlashMessage() (string, bool) {
	if gv.FlashMsg != "" {
		return gv.FlashMsg, gv.FlashError
	}
	return "", false
}

func (gv *GraphViewModel) Render(width, height int, noColor bool) string {
	gv.Width = width
	gv.Height = height
	gv.NoColor = noColor
	return renderGraphView(gv, noColor)
}

func (gv *GraphViewModel) RowCount() (count int, selected int, label string) {
	if gv == nil {
		return 0, 0, "graph: 0/0"
	}
	plan := filteredGraphPlan(gv)
	total := plan.TotalNodes
	sel := 0
	if n, ok := gv.SelectedNode(); ok {
		sel = n.FlatIndex + 1
	}
	if sel > total {
		sel = total
	}
	filterSuffix := ""
	if gv.SearchQuery != "" {
		filterSuffix += " /" + gv.SearchQuery
	}
	if gv.Filter != "" {
		filterSuffix += " f:" + gv.Filter
	}
	return total, sel, fmt.Sprintf("graph: %d/%d%s", sel, total, filterSuffix)
}

func (gv *GraphViewModel) Update(_ tea.Msg) (CustomView, tea.Cmd) {
	return gv, nil
}
