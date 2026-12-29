package ui

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/oakwood-commons/kvx/internal/formatter"
	"github.com/oakwood-commons/kvx/internal/navigator"
	"github.com/oakwood-commons/kvx/pkg/loader"
)

// Responsive layout thresholds and preview bounds for the master-detail split pane.
const (
	DefaultSplitAutoWidthThreshold = 110
	DefaultSplitMinWidth           = 90
	DefaultSplitLeftRatio          = 0.40
	MinSplitPaneWidth              = 24

	unfocusedCollectionPreviewCap = 40
	focusedCollectionPreviewCap   = 500
	maxDecodePreviewBytes         = 65536
)

type splitPreviewCacheKey struct {
	path          string
	selectedKey   string
	selectedIdx   int
	viewMode      string
	showRaw       bool
	focusedCap    bool
	rightWidth    int
	noColor       bool
	allowDecode   bool
	extraHintsLen int
	displaySchema *DisplaySchema
	filterSummary string
	liveUpdateSeq int
	theme         ThemeConfig
}

type splitPreviewCacheEntry struct {
	key      splitPreviewCacheKey
	title    string
	lines    []string
	isDetail bool
}

// IsValidSplitPreviewMode reports whether mode is a recognized split preview setting.
func IsValidSplitPreviewMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", SplitPreviewAuto, SplitPreviewAlways, SplitPreviewOff:
		return true
	default:
		return false
	}
}

// computeSplitPaneWidths divides totalWidth into left and right bordered pane widths.
// The sum leftWidth + rightWidth always equals totalWidth when totalWidth >= 2*MinSplitPaneWidth.
func computeSplitPaneWidths(totalWidth int, leftRatio float64) (leftWidth, rightWidth int) {
	if leftRatio < 0.20 || leftRatio > 0.80 || math.IsNaN(leftRatio) || math.IsInf(leftRatio, 0) {
		leftRatio = DefaultSplitLeftRatio
	}
	leftWidth = int(math.Round(float64(totalWidth) * leftRatio))
	if leftWidth < MinSplitPaneWidth {
		leftWidth = MinSplitPaneWidth
	}
	if totalWidth-leftWidth < MinSplitPaneWidth {
		leftWidth = totalWidth - MinSplitPaneWidth
	}
	if leftWidth < 4 {
		leftWidth = totalWidth / 2
	}
	rightWidth = totalWidth - leftWidth
	return leftWidth, rightWidth
}

// isSplitPreviewApplicable reports whether the current view mode and node support
// a master-detail split preview pane. Custom full-screen views (status, diff,
// detail, form) and scalar leaf nodes return false.
func (m *Model) isSplitPreviewApplicable() bool {
	if m == nil {
		return false
	}
	if m.ViewMode != "" && m.ViewMode != "list" && m.ViewMode != "graph" && m.ViewMode != "plan" {
		return false
	}
	if m.ViewMode == "list" {
		return m.ListViewState != nil
	}
	if m.ViewMode == "graph" {
		return m.GraphViewState != nil
	}
	if m.ViewMode == "plan" {
		return m.PlanViewState != nil
	}
	return isCompositeNode(m.Node)
}

func (m *Model) effectiveSplitPreviewMode() string {
	if m == nil {
		return SplitPreviewAuto
	}
	if !m.ShowRawView && m.DisplaySchema != nil {
		switch {
		case m.ViewMode == "plan" && m.DisplaySchema.Plan != nil:
			if s := strings.ToLower(strings.TrimSpace(m.DisplaySchema.Plan.SplitPreview)); s != "" && IsValidSplitPreviewMode(s) {
				return s
			}
		case m.ViewMode == "graph" && m.DisplaySchema.Graph != nil:
			if s := strings.ToLower(strings.TrimSpace(m.DisplaySchema.Graph.SplitPreview)); s != "" && IsValidSplitPreviewMode(s) {
				return s
			}
		case m.DisplaySchema.List != nil:
			if s := strings.ToLower(strings.TrimSpace(m.DisplaySchema.List.SplitPreview)); s != "" && IsValidSplitPreviewMode(s) {
				return s
			}
		}
	}
	if s := strings.ToLower(strings.TrimSpace(m.SplitPreviewMode)); s != "" && IsValidSplitPreviewMode(s) {
		return s
	}
	return SplitPreviewAuto
}

func (m *Model) effectiveSplitLeftRatio() float64 {
	if m == nil {
		return DefaultSplitLeftRatio
	}
	if !m.ShowRawView && m.DisplaySchema != nil {
		switch {
		case m.ViewMode == "plan" && m.DisplaySchema.Plan != nil:
			r := m.DisplaySchema.Plan.SplitRatio
			if r >= 0.20 && r <= 0.80 && !math.IsNaN(r) && !math.IsInf(r, 0) {
				return r
			}
		case m.ViewMode == "graph" && m.DisplaySchema.Graph != nil:
			r := m.DisplaySchema.Graph.SplitRatio
			if r >= 0.20 && r <= 0.80 && !math.IsNaN(r) && !math.IsInf(r, 0) {
				return r
			}
		case m.DisplaySchema.List != nil:
			r := m.DisplaySchema.List.SplitRatio
			if r >= 0.20 && r <= 0.80 && !math.IsNaN(r) && !math.IsInf(r, 0) {
				return r
			}
		}
	}
	if m.SplitLeftRatio >= 0.20 && m.SplitLeftRatio <= 0.80 && !math.IsNaN(m.SplitLeftRatio) && !math.IsInf(m.SplitLeftRatio, 0) {
		return m.SplitLeftRatio
	}
	return DefaultSplitLeftRatio
}

func (m *Model) isAutoSplitTargetNode() bool {
	if m == nil {
		return false
	}
	if m.ViewMode == "list" {
		return true
	}
	if m.ViewMode == "graph" {
		return m.GraphViewState != nil && m.GraphViewState.Plan.TotalNodes > 0
	}
	if m.ViewMode == "plan" {
		return m.PlanViewState != nil && m.PlanViewState.Plan.TotalActions > 0
	}
	return m.ViewMode == "" && isHomogeneousObjectArray(m.Node)
}

// isSplitPreviewActive reports whether the master-detail split pane is currently rendered.
func (m *Model) isSplitPreviewActive() bool {
	if !m.isSplitPreviewApplicable() {
		return false
	}
	if m.WinWidth < DefaultSplitMinWidth {
		return false
	}
	leftW, rightW := computeSplitPaneWidths(m.WinWidth, m.effectiveSplitLeftRatio())
	if leftW < MinSplitPaneWidth || rightW < MinSplitPaneWidth {
		return false
	}
	if m.SplitUserSet {
		return m.SplitUserEnabled
	}
	switch m.effectiveSplitPreviewMode() {
	case SplitPreviewOff:
		return false
	case SplitPreviewAlways:
		return true
	default:
		if !m.isAutoSplitTargetNode() {
			return false
		}
		if m.WinWidth >= DefaultSplitAutoWidthThreshold {
			return true
		}
		return m.SplitAutoExpanded
	}
}

// syncSplitWidthState updates width-driven split hysteresis and clears right-pane
// focus whenever the terminal shrinks below the readable split threshold.
func (m *Model) syncSplitWidthState(width int) {
	if m == nil {
		return
	}
	if width >= DefaultSplitAutoWidthThreshold {
		m.SplitAutoExpanded = true
	} else if width > 0 && width < DefaultSplitMinWidth {
		m.SplitAutoExpanded = false
		m.SplitFocusedRight = false
	}
	if !m.isSplitPreviewActive() {
		m.SplitFocusedRight = false
	}
}

// canToggleSplitFocus reports whether Tab / Shift+Tab should switch focus between
// the left navigation pane and the right preview pane.
func (m *Model) canToggleSplitFocus() bool {
	return m != nil &&
		!m.InputFocused &&
		!m.AdvancedSearchActive &&
		!m.MapFilterActive &&
		!m.HelpVisible &&
		!m.FunctionPalette.Visible &&
		(!m.ShowInfoPopup || !m.InfoPopupModal) &&
		m.isSplitPreviewActive()
}

func (m *Model) copySplitConfigTo(dst *Model) {
	if m == nil || dst == nil {
		return
	}
	dst.DisplaySchema = m.DisplaySchema
	dst.SummaryFooter = m.SummaryFooter
	dst.ShowRawView = m.ShowRawView
	dst.PreRawViewMode = m.PreRawViewMode
	dst.AllowDecode = m.AllowDecode
	dst.AutoDecode = m.AutoDecode
	dst.AllowEditInput = m.AllowEditInput
	dst.AllowFilter = m.AllowFilter
	dst.AllowSuggestions = m.AllowSuggestions
	dst.AllowIntellisense = m.AllowIntellisense
	dst.ColumnHints = m.ColumnHints
	dst.SnapshotMode = m.SnapshotMode
	dst.KeyMode = m.KeyMode
	dst.SplitPreviewMode = m.SplitPreviewMode
	dst.SplitLeftRatio = m.SplitLeftRatio
	dst.SplitAutoExpanded = m.SplitAutoExpanded
	dst.SplitUserSet = m.SplitUserSet
	dst.SplitUserEnabled = m.SplitUserEnabled
	dst.GraphSelectedID = m.GraphSelectedID
	dst.PlanSelectedID = m.PlanSelectedID
	dst.DoneChan = m.DoneChan
	dst.UpdatesChan = m.UpdatesChan
	dst.UpdatesStop = m.UpdatesStop
	dst.liveUpdateSeq = m.liveUpdateSeq
	dst.OnStatusInput = m.OnStatusInput
	dst.OnFormSubmit = m.OnFormSubmit
	dst.OnFormPreview = m.OnFormPreview
	dst.FormShellDialect = m.FormShellDialect
	dst.OpenURLFn = m.OpenURLFn
	dst.SplitFocusedRight = false
	dst.SplitRightScroll = 0
	if !dst.ShowRawView && dst.DisplaySchema != nil {
		dst.updateViewMode(dst.Node)
	}
}

// menuActionToggleSplit flips the master-detail split preview pane on or off.
func menuActionToggleSplit(m *Model) tea.Cmd {
	if m == nil ||
		m.InputFocused ||
		m.AdvancedSearchActive ||
		m.MapFilterActive ||
		!m.isSplitPreviewApplicable() ||
		m.WinWidth < DefaultSplitMinWidth {
		return nil
	}
	currentlyActive := m.isSplitPreviewActive()
	m.SplitUserSet = true
	m.SplitUserEnabled = !currentlyActive
	if !m.SplitUserEnabled {
		m.SplitFocusedRight = false
	}
	m.SplitRightScroll = 0
	m.applyLayout(true)
	return nil
}

// splitPreviewViewportHeight returns the inner line budget available for the right preview pane.
func (m *Model) splitPreviewViewportHeight() int {
	if m == nil {
		return 10
	}
	infoMsg := ""
	infoErr := false
	if cv := m.activeCustomView(); cv != nil {
		if flash, isErr := cv.FlashMessage(); flash != "" {
			infoMsg = flash
			infoErr = isErr
		}
	} else if strings.TrimSpace(m.ErrMsg) != "" {
		infoMsg = m.ErrMsg
		infoErr = m.StatusType == "error"
	} else if m.InputFocused {
		infoMsg = m.detectFunctionHelp()
		if infoMsg == "" && m.ShowSuggestionSummary && m.SuggestionSummary != "" {
			infoMsg = m.SuggestionSummary
		}
	} else if m.DecodedActive {
		infoMsg = "✓ decoded"
	} else if hint := m.decodeHintForSelectedRow(); hint != "" {
		infoMsg = hint
	}
	if infoMsg == "" {
		infoMsg = m.effectiveSummaryFooter()
	}
	metrics := computePanelLayoutMetrics(PanelLayoutState{
		WinWidth:       m.WinWidth,
		WinHeight:      m.WinHeight,
		NoColor:        m.NoColor,
		SnapshotHeader: m.SnapshotMode && m.ViewMode != "status",
		HelpVisible:    m.HelpVisible,
		HelpPopupText:  helpPopupText(m),
		InfoMessage:    infoMsg,
		InfoError:      infoErr,
		InfoPopupText:  infoPopupText(m),
		InputVisible:   m.InputFocused || m.AdvancedSearchActive || m.MapFilterActive,
	})
	h := metrics.dataPanelHeight - 2
	if h < 1 {
		h = 1
	}
	return h
}

func (m *Model) splitFilterSummary() string {
	if m == nil {
		return ""
	}
	if m.ViewMode == "list" && m.ListViewState != nil {
		return m.ListViewState.Filter + "\x00" + m.ListViewState.SearchQuery
	}
	if m.ViewMode == "graph" && m.GraphViewState != nil {
		return m.GraphViewState.Filter + "\x00" + m.GraphViewState.SearchQuery
	}
	if m.ViewMode == "plan" && m.PlanViewState != nil {
		return m.PlanViewState.Filter + "\x00" + m.PlanViewState.SearchQuery
	}
	if m.AdvancedSearchActive {
		return fmt.Sprintf("s:%s:%t", m.AdvancedSearchQuery, m.AdvancedSearchCommitted)
	}
	if m.MapFilterActive {
		return "m:" + m.MapFilterQuery
	}
	if m.FilterActive {
		return "f:" + m.FilterBuffer
	}
	return ""
}

func unquoteSelectedTableKey(selectedKey string) (rawKey string, arrayIdx int, isIndex bool) {
	if strings.HasPrefix(selectedKey, "[") && strings.HasSuffix(selectedKey, "]") {
		inner := selectedKey[1 : len(selectedKey)-1]
		if strings.HasPrefix(inner, "\"") && strings.HasSuffix(inner, "\"") && len(inner) > 1 {
			return inner[1 : len(inner)-1], -1, false
		}
		if idx, err := strconv.Atoi(inner); err == nil {
			return inner, idx, true
		}
	}
	return selectedKey, -1, false
}

// selectedSplitPreviewTarget returns the currently highlighted child value, display label, and index.
func (m *Model) selectedSplitPreviewTarget() (item any, label string, idx int, ok bool) {
	return m.resolveSplitSelectedItem()
}

// resolveSplitSelectedItem returns the currently highlighted child value, display label, and index.
func (m *Model) resolveSplitSelectedItem() (item any, label string, idx int, ok bool) {
	if m == nil {
		return nil, "", -1, false
	}
	if m.ViewMode == "plan" && m.PlanViewState != nil {
		m.syncCustomViewFilter()
		selAction, hasSel := m.PlanViewState.SelectedAction()
		if !hasSel {
			return nil, "", -1, false
		}
		itemTitle := strings.TrimSpace(selAction.Label)
		if itemTitle == "" {
			itemTitle = selAction.VisibleID
		}
		return selAction.RawObject, itemTitle, selAction.FlatIndex, true
	}
	if m.ViewMode == "graph" && m.GraphViewState != nil {
		m.syncCustomViewFilter()
		selNode, hasSel := m.GraphViewState.SelectedNode()
		if !hasSel {
			return nil, "", -1, false
		}
		itemTitle := strings.TrimSpace(selNode.Label)
		if itemTitle == "" {
			itemTitle = selNode.ID
		}
		return selNode.RawObject, itemTitle, selNode.FlatIndex, true
	}
	if m.ViewMode == "list" && m.ListViewState != nil {
		m.syncCustomViewFilter()
		items := filterListItems(m.ListViewState)
		if len(items) == 0 {
			return nil, "", -1, false
		}
		sel := m.ListViewState.Selected
		if sel < 0 {
			sel = 0
		}
		if sel >= len(items) {
			sel = len(items) - 1
		}
		origIdx := items[sel].Index
		arr, isArr := m.Node.([]interface{})
		if !isArr || origIdx < 0 || origIdx >= len(arr) {
			return nil, "", -1, false
		}
		itemTitle := strings.TrimSpace(items[sel].Title)
		if itemTitle == "" {
			itemTitle = fmt.Sprintf("[%d]", origIdx)
		}
		return arr[origIdx], itemTitle, origIdx, true
	}

	if m.AdvancedSearchActive {
		if len(m.AdvancedSearchResults) == 0 {
			return nil, "", -1, false
		}
		sel := m.Tbl.Cursor()
		if sel < 0 {
			sel = 0
		}
		if sel >= len(m.AdvancedSearchResults) {
			sel = len(m.AdvancedSearchResults) - 1
		}
		hit := m.AdvancedSearchResults[sel]
		hitLabel := strings.TrimSpace(hit.FullPath)
		if hitLabel == "" {
			hitLabel = strings.TrimSpace(hit.Key)
		}
		return hit.Node, hitLabel, sel, true
	}

	selectedKey, hasKey := m.selectedRowKey()
	if hasKey {
		if container, isMap := coerceDetailMap(m.Node); isMap && len(container) > 0 {
			if val, exists := container[selectedKey]; exists {
				label := selectedKey
				if label == "" {
					label = `""`
				}
				return val, label, m.Tbl.Cursor(), true
			}
		}
		if selectedKey != "" && !m.isSyntheticScalarRowKey(selectedKey) {
			rawKey, arrIdx, isIdx := unquoteSelectedTableKey(selectedKey)
			switch container := m.Node.(type) {
			case []interface{}:
				if isIdx && arrIdx >= 0 && arrIdx < len(container) {
					return container[arrIdx], fmt.Sprintf("[%d]", arrIdx), arrIdx, true
				}
				cur := m.Tbl.Cursor()
				if cur >= 0 && cur < len(container) {
					return container[cur], fmt.Sprintf("[%d]", cur), cur, true
				}
			case map[string]interface{}:
				if val, exists := container[rawKey]; exists {
					return val, rawKey, m.Tbl.Cursor(), true
				}
			}
			if resolved, err := navigator.Resolve(m.Node, selectedKey); err == nil {
				return resolved, rawKey, m.Tbl.Cursor(), true
			}
		}
	}

	if (!m.FilterActive || m.FilterBuffer == "") && (!m.MapFilterActive || m.MapFilterQuery == "") {
		if arr, isArr := m.Node.([]interface{}); isArr && len(arr) > 0 {
			cur := m.Tbl.Cursor()
			if cur < 0 {
				cur = 0
			}
			if cur >= len(arr) {
				cur = len(arr) - 1
			}
			return arr[cur], fmt.Sprintf("[%d]", cur), cur, true
		}
	}

	return nil, "", -1, false
}

func (m *Model) mergedColumnHints(extra map[string]formatter.ColumnHint) map[string]formatter.ColumnHint {
	hasSchemaHints := m.DisplaySchema != nil && len(m.DisplaySchema.ColumnHints) > 0
	if !hasSchemaHints && len(m.ColumnHints) == 0 && len(extra) == 0 {
		return nil
	}
	merged := make(map[string]formatter.ColumnHint)
	if hasSchemaHints {
		maps.Copy(merged, m.DisplaySchema.ColumnHints)
	}
	maps.Copy(merged, m.ColumnHints)
	maps.Copy(merged, extra)
	return merged
}

func (m *Model) ensureSplitPreviewCached(rightWidth int, noColor bool, extraHints map[string]formatter.ColumnHint) *splitPreviewCacheEntry {
	if rightWidth < MinSplitPaneWidth {
		_, rightWidth = computeSplitPaneWidths(m.WinWidth, m.effectiveSplitLeftRatio())
	}
	if rightWidth < 6 {
		rightWidth = 6
	}

	item, keyLabel, idx, ok := m.resolveSplitSelectedItem()
	if !ok {
		emptyMsg := "  (empty)"
		if (m.ViewMode == "list" && m.ListViewState != nil && len(m.ListViewState.Items) > 0) ||
			(m.ViewMode == "graph" && m.GraphViewState != nil && m.GraphViewState.Plan.TotalNodes > 0) ||
			(m.ViewMode == "plan" && m.PlanViewState != nil && m.PlanViewState.Plan.TotalActions > 0) ||
			m.AdvancedSearchActive || m.MapFilterActive || m.FilterActive {
			emptyMsg = "  (no matches)"
		}
		return &splitPreviewCacheEntry{
			title: "Preview",
			lines: []string{emptyMsg},
		}
	}

	tokenKey := keyLabel
	tokenIdx := idx
	if m.ViewMode == "graph" && m.GraphViewState != nil {
		if selNode, hasSel := m.GraphViewState.SelectedNode(); hasSel {
			tokenKey = selNode.ID
			tokenIdx = 0
		}
	}
	if m.ViewMode == "plan" && m.PlanViewState != nil {
		if selAction, hasSel := m.PlanViewState.SelectedAction(); hasSel {
			tokenKey = selAction.ID
			tokenIdx = 0
		}
	}
	selectionToken := fmt.Sprintf("%s\x00%s\x00%s\x00%d", m.Path, m.ViewMode, tokenKey, tokenIdx)
	if m.lastSplitSelectionToken != selectionToken {
		m.lastSplitSelectionToken = selectionToken
		m.SplitRightScroll = 0
	}

	cacheKey := splitPreviewCacheKey{
		path:          m.Path,
		selectedKey:   tokenKey,
		selectedIdx:   tokenIdx,
		viewMode:      m.ViewMode,
		showRaw:       m.ShowRawView,
		focusedCap:    m.SplitFocusedRight,
		rightWidth:    rightWidth,
		noColor:       noColor,
		allowDecode:   m.AllowDecode,
		extraHintsLen: len(extraHints),
		displaySchema: m.DisplaySchema,
		filterSummary: m.splitFilterSummary(),
		liveUpdateSeq: m.liveUpdateSeq,
		theme:         ThemeConfigFromTheme(CurrentTheme()),
	}
	if m.splitPreviewCache != nil && m.splitPreviewCache.key == cacheKey {
		return m.splitPreviewCache
	}

	hints := m.mergedColumnHints(extraHints)
	title, lines, isDetail := m.buildSplitPreviewContent(item, keyLabel, rightWidth, noColor, hints)
	if len(lines) == 0 {
		lines = []string{"  (empty)"}
	}
	entry := &splitPreviewCacheEntry{
		key:      cacheKey,
		title:    title,
		lines:    lines,
		isDetail: isDetail,
	}
	m.splitPreviewCache = entry
	return entry
}

func (m *Model) buildSplitPreviewContent(item any, fallbackTitle string, rightWidth int, noColor bool, colHints map[string]formatter.ColumnHint) (title string, lines []string, isDetail bool) {
	title = strings.TrimSpace(escapeDiffControlChars(fallbackTitle))
	if title == "" {
		title = "Preview"
	}

	// Prefer x-kvx-detail sectioned view when defined on object items.
	if !m.ShowRawView && m.DisplaySchema != nil && m.DisplaySchema.Detail != nil {
		if obj, isObj := coerceDetailMap(item); isObj {
			capLimit := unfocusedCollectionPreviewCap
			if m.SplitFocusedRight {
				capLimit = focusedCollectionPreviewCap
			}
			schema := MergeDisplaySchemaColumnHints(m.DisplaySchema, colHints)
			dv := buildDetailViewModelWithConfig(obj, schema, rightWidth, 24, DetailRenderConfig{
				Theme:              CurrentTheme(),
				NoColor:            noColor,
				ColumnHints:        schema.ColumnHints,
				MaxCollectionItems: capLimit,
				MaxTextLines:       capLimit,
				EscapeControls:     true,
			})
			if dv != nil {
				if dvTitle := strings.TrimSpace(escapeDiffControlChars(dv.Title())); dvTitle != "" {
					cleanIcon := escapeDiffControlChars(schema.Icon)
					if cleanIcon != "" {
						title = cleanIcon + " " + dvTitle
					} else {
						title = dvTitle
					}
				}
				th := CurrentTheme()
				var detailLines []string
				for _, sec := range dv.Sections {
					if len(detailLines) > 0 {
						detailLines = append(detailLines, "")
					}
					if sec.Title != "" {
						if noColor {
							detailLines = append(detailLines, sec.Title)
						} else {
							secStyle := lipgloss.NewStyle().Bold(true)
							if th.StatusColor != nil {
								secStyle = secStyle.Foreground(th.StatusColor)
							}
							detailLines = append(detailLines, secStyle.Render(sec.Title))
						}
					}
					detailLines = append(detailLines, sec.Lines...)
				}
				return title, detailLines, true
			}
		}
	}

	if !m.ShowRawView && m.ViewMode == "plan" && (m.DisplaySchema == nil || m.DisplaySchema.Detail == nil) {
		if planTitle, planLines, ok := m.buildPlanSplitPreviewContent(rightWidth, noColor, colHints); ok {
			return planTitle, planLines, true
		}
	}

	return title, m.renderFallbackPreviewLines(item, rightWidth, noColor, colHints, true), false
}

func (m *Model) renderFallbackPreviewLines(item any, rightWidth int, noColor bool, colHints map[string]formatter.ColumnHint, allowDecode bool) []string {
	innerWidth := rightWidth - 2
	if innerWidth < 1 {
		innerWidth = 1
	}
	capLimit := unfocusedCollectionPreviewCap
	if m.SplitFocusedRight {
		capLimit = focusedCollectionPreviewCap
	}

	renderSlicePreview := func(capped []interface{}, remaining int) []string {
		var lines []string
		if rows, cols := extractNestedTable(capped, nil); len(cols) > 0 {
			lines = renderInlineColumnarTableWith(cols, rows, innerWidth, DetailRenderConfig{
				Theme:              CurrentTheme(),
				NoColor:            noColor,
				ColumnHints:        colHints,
				MaxCollectionItems: capLimit,
				MaxTextLines:       capLimit,
				EscapeControls:     true,
			})
		} else {
			lines = renderPreviewTableLines(capped, innerWidth, capLimit, noColor, colHints)
		}
		if remaining > 0 {
			lines = append(lines, renderPreviewTruncatedNotice(remaining, "items", noColor))
		}
		return lines
	}

	renderMapPreview := func(val map[string]interface{}) []string {
		if len(val) == 0 {
			return []string{"  (empty map)"}
		}
		target := val
		remaining := 0
		if len(val) > capLimit {
			keys := make([]string, 0, len(val))
			for k := range val {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			subset := make(map[string]interface{}, capLimit)
			for _, k := range keys[:capLimit] {
				subset[k] = val[k]
			}
			target = subset
			remaining = len(val) - capLimit
		}
		lines := renderPreviewTableLines(target, innerWidth, capLimit, noColor, colHints)
		if remaining > 0 {
			lines = append(lines, renderPreviewTruncatedNotice(remaining, "keys", noColor))
		}
		return lines
	}

	switch val := item.(type) {
	case []interface{}:
		if len(val) == 0 {
			return []string{"  (empty array)"}
		}
		capped := val
		remaining := 0
		if len(val) > capLimit {
			capped = val[:capLimit]
			remaining = len(val) - capLimit
		}
		return renderSlicePreview(capped, remaining)

	case map[string]interface{}:
		return renderMapPreview(val)

	case string:
		if allowDecode && m.AllowDecode && len(val) > 0 && len(val) <= maxDecodePreviewBytes {
			if decoded, ok := loader.TryDecode(val); ok {
				badge := "✓ decoded preview"
				if !noColor {
					th := CurrentTheme()
					if th.StatusSuccess != nil {
						badge = lipgloss.NewStyle().Foreground(th.StatusSuccess).Bold(true).Render(badge)
					}
				}
				decodedLines := m.renderFallbackPreviewLines(decoded, rightWidth, noColor, colHints, false)
				return append([]string{badge, ""}, decodedLines...)
			}
		}
		return renderPreviewScalarLines(val, innerWidth, capLimit, noColor)

	default:
		if coerced, ok := coerceDetailMap(item); ok {
			return renderMapPreview(coerced)
		}
		if rv := reflect.ValueOf(item); rv.IsValid() && (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array) {
			total := rv.Len()
			if total == 0 {
				return []string{"  (empty array)"}
			}
			limit := total
			remaining := 0
			if total > capLimit {
				limit = capLimit
				remaining = total - capLimit
			}
			capped := make([]interface{}, limit)
			for i := range limit {
				capped[i] = rv.Index(i).Interface()
			}
			return renderSlicePreview(capped, remaining)
		}
		return renderPreviewScalarLines(item, innerWidth, capLimit, noColor)
	}
}

func renderPreviewTableLines(node any, innerWidth int, capLimit int, noColor bool, colHints map[string]formatter.ColumnHint) []string {
	boundedNode, _ := boundInlinePreviewValue(node, capLimit, 0)
	th := CurrentTheme()
	colors := TableColorsFromTheme(th)
	styles := formatter.StylesFromColors(colors)
	styles.MaxValueLines = 6
	styles.EscapeControls = true
	if len(colHints) > 0 {
		styles.ColumnHints = colHints
	}

	keyColWidth := 18
	if innerWidth < 40 {
		keyColWidth = innerWidth / 3
		if keyColWidth < 8 {
			keyColWidth = 8
		}
	}
	valColWidth := innerWidth - keyColWidth - 2
	if valColWidth < 10 {
		valColWidth = 10
	}

	rendered := formatter.RenderTableWith(boundedNode, noColor, keyColWidth, valColWidth, nil, styles)
	rendered = strings.TrimRight(rendered, "\n")
	if rendered == "" {
		return []string{"  (empty)"}
	}
	rawLines := strings.Split(rendered, "\n")
	for i, line := range rawLines {
		rawLines[i] = clampANSITextWidth(line, innerWidth)
	}
	return rawLines
}

func renderPreviewScalarLines(node any, innerWidth int, capLimit int, noColor bool) []string {
	if innerWidth < 1 {
		innerWidth = 1
	}
	if capLimit < 1 {
		capLimit = unfocusedCollectionPreviewCap
	}
	th := CurrentTheme()
	headerStyle := lipgloss.NewStyle().Bold(true)
	valStyle := lipgloss.NewStyle()
	if !noColor {
		headerStyle = headerStyle.Foreground(th.HeaderFG).Background(th.HeaderBG)
		valStyle = valStyle.Foreground(th.ValueColor)
	}

	var lines []string
	lines = append(lines, headerStyle.Width(innerWidth).Render("VALUE"))
	raw := formatter.StringifyPreserveNewlines(node)
	byteTruncated := 0
	if len(raw) > maxDecodePreviewBytes {
		cut := maxDecodePreviewBytes
		for cut > 0 && !utf8.RuneStart(raw[cut]) {
			cut--
		}
		byteTruncated = len(raw) - cut
		raw = raw[:cut]
	}

	rawLines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	wrappedCount := 0
	extraLines := 0
	for _, rawLn := range rawLines {
		cleanLn := escapeDiffControlChars(rawLn)
		wrapped := wrapPlainWithHardBreak(cleanLn, innerWidth)
		for _, ln := range strings.Split(wrapped, "\n") {
			if wrappedCount >= capLimit {
				extraLines++
				continue
			}
			wrappedCount++
			if noColor {
				lines = append(lines, clampANSITextWidth(ln, innerWidth))
			} else {
				lines = append(lines, valStyle.Render(clampANSITextWidth(ln, innerWidth)))
			}
		}
	}
	if extraLines > 0 {
		lines = append(lines, renderPreviewTruncatedNotice(extraLines, "lines", noColor))
	} else if byteTruncated > 0 {
		lines = append(lines, renderPreviewTruncatedNotice(byteTruncated, "bytes", noColor))
	}
	return lines
}

func renderPreviewTruncatedNotice(remaining int, noun string, noColor bool) string {
	msg := fmt.Sprintf("... (%d more %s)", remaining, noun)
	if noColor {
		return msg
	}
	th := CurrentTheme()
	if th.DebugColor != nil {
		return lipgloss.NewStyle().Foreground(th.DebugColor).Render(msg)
	}
	return msg
}

// scrollSplitRightBy adjusts the right preview pane scroll offset within [0, maxScroll].
func (m *Model) scrollSplitRightBy(delta int) {
	if m == nil {
		return
	}
	entry := m.ensureSplitPreviewCached(0, m.NoColor, nil)
	viewport := m.splitPreviewViewportHeight()
	maxScroll := len(entry.lines) - viewport
	if maxScroll < 0 {
		maxScroll = 0
	}
	next := m.SplitRightScroll + delta
	if next < 0 {
		next = 0
	}
	if next > maxScroll {
		next = maxScroll
	}
	m.SplitRightScroll = next
}

func (m *Model) scrollSplitRightToBottom() {
	if m == nil {
		return
	}
	entry := m.ensureSplitPreviewCached(0, m.NoColor, nil)
	viewport := m.splitPreviewViewportHeight()
	maxScroll := len(entry.lines) - viewport
	if maxScroll < 0 {
		maxScroll = 0
	}
	m.SplitRightScroll = maxScroll
}

// handleSplitRightFocusKey handles keyboard navigation when focus is on the right preview pane.
// Returns false for global menu/mode actions (help, quit, split/view toggle, search, expr, copy)
// so standard handlers process them cleanly.
func (m *Model) handleSplitRightFocusKey(msg tea.KeyPressMsg, keyStr string) bool {
	if m == nil || !m.SplitFocusedRight || !m.isSplitPreviewActive() {
		return false
	}

	if keyStr == "tab" || keyStr == "shift+tab" || msg.Key().Code == tea.KeyTab {
		m.SplitFocusedRight = false
		m.PendingVimKey = ""
		return true
	}
	if keyStr == "esc" || msg.Key().Code == tea.KeyEscape {
		m.SplitFocusedRight = false
		m.PendingVimKey = ""
		return true
	}

	if msg.Key().Code == tea.KeyPgDown || keyStr == "pgdown" || keyStr == "pagedown" || keyStr == "ctrl+d" {
		m.PendingVimKey = ""
		page := m.splitPreviewViewportHeight() - 2
		if page < 1 {
			page = 1
		}
		m.scrollSplitRightBy(page)
		return true
	}
	if msg.Key().Code == tea.KeyPgUp || keyStr == "pgup" || keyStr == "pageup" || keyStr == "ctrl+u" {
		m.PendingVimKey = ""
		page := m.splitPreviewViewportHeight() - 2
		if page < 1 {
			page = 1
		}
		m.scrollSplitRightBy(-page)
		return true
	}

	if keyStr == "alt+left" {
		m.SplitFocusedRight = false
		m.PendingVimKey = ""
		return true
	}

	if m.KeyMode == KeyModeVim && keyStr == "g" {
		m.PendingVimKey = ""
		m.SplitRightScroll = 0
		return true
	}

	action := m.resolveViewAction(keyStr)
	switch action { //nolint:exhaustive // unhandled actions check global pass-through or are consumed
	case VimActionDown:
		m.scrollSplitRightBy(1)
		return true
	case VimActionUp:
		m.scrollSplitRightBy(-1)
		return true
	case VimActionTop:
		m.SplitRightScroll = 0
		return true
	case VimActionBottom:
		m.scrollSplitRightToBottom()
		return true
	case VimActionBack, VimActionClearSearch:
		m.SplitFocusedRight = false
		m.PendingVimKey = ""
		return true
	case VimActionForward, VimActionEnter:
		return true
	case VimActionSearch, VimActionFilter, VimActionExpr, VimActionToggleView, VimActionToggleSplit:
		m.SplitFocusedRight = false
		m.PendingVimKey = ""
		return false
	case VimActionHelp, VimActionPrint, VimActionQuit, VimActionCopy, VimActionCopyValue:
		return false
	}

	// Consume unbound keys while focused on the read-only preview pane so typing
	// does not trigger a type-ahead filter on the unfocused left pane.
	return true
}
