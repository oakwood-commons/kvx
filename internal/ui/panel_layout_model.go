package ui

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/oakwood-commons/kvx/internal/formatter"
)

// PanelLayoutModelOptions configures how model state is mapped to the panel layout renderer.
type PanelLayoutModelOptions struct {
	AppName        string
	HelpTitle      string
	HelpText       string
	SnapshotHeader bool
	InputVisible   bool
	HideFooter     bool // Hide the footer bar (for non-interactive display)
	ColumnHints    map[string]formatter.ColumnHint
}

func panelLayoutStateFromModel(m *Model, opts PanelLayoutModelOptions) PanelLayoutState {
	if m == nil {
		return PanelLayoutState{}
	}

	showSearchResults := m.AdvancedSearchActive && (m.AdvancedSearchCommitted || len(m.AdvancedSearchResults) > 0)
	rowCount := len(m.AllRows)
	if showSearchResults {
		rowCount = len(m.AdvancedSearchResults)
	} else if rowCount == 0 && len(m.Tbl.Rows()) > 0 {
		rowCount = len(m.Tbl.Rows())
	}

	selected := m.Tbl.Cursor()
	if selected < 0 {
		selected = 0
	}

	displayNode := m.Node
	filteredCount := -1
	var filteredRows [][]string
	useFilteredRows := false
	if !m.AdvancedSearchActive && !m.SuggestionFilterActive && m.FilterActive && m.FilterBuffer != "" {
		filterLower := strings.ToLower(m.FilterBuffer)
		switch cur := m.Node.(type) {
		case map[string]interface{}:
			filtered := map[string]interface{}{}
			for k, v := range cur {
				cand := k
				if strings.HasPrefix(cand, "[") && strings.HasSuffix(cand, "]") {
					cand = cand[1 : len(cand)-1]
				}
				if strings.HasPrefix(strings.ToLower(cand), filterLower) {
					filtered[k] = v
				}
			}
			displayNode = filtered
			filteredCount = len(filtered)
		case []interface{}:
			filteredRows = make([][]string, 0, len(cur))
			for i, elem := range cur {
				if strings.HasPrefix(strconv.Itoa(i), filterLower) {
					filteredRows = append(filteredRows, []string{
						arrayElementDisplayKey(i, elem),
						formatter.StringifyPreserveNewlines(elem),
					})
				}
			}
			useFilteredRows = true
			filteredCount = len(filteredRows)
		}
	}
	// Handle 'f' key filter mode for maps and arrays
	if !m.AdvancedSearchActive && m.MapFilterActive {
		switch cur := m.Node.(type) {
		case map[string]interface{}:
			if m.MapFilterQuery == "" {
				displayNode = cur
				filteredCount = len(cur)
			} else {
				filtered := map[string]interface{}{}
				queryLower := strings.ToLower(m.MapFilterQuery)
				for k := range cur {
					if strings.Contains(strings.ToLower(k), queryLower) {
						filtered[k] = cur[k]
					}
				}
				displayNode = filtered
				filteredCount = len(filtered)
			}
		case []interface{}:
			if m.MapFilterQuery == "" {
				displayNode = cur
				filteredCount = len(cur)
			} else {
				queryLower := strings.ToLower(m.MapFilterQuery)
				filteredRows = make([][]string, 0, len(cur))
				for i, elem := range cur {
					displayKey := arrayElementDisplayKey(i, elem)
					valStr := formatter.Stringify(elem)
					if strings.Contains(strings.ToLower(displayKey), queryLower) ||
						strings.Contains(strings.ToLower(valStr), queryLower) {
						filteredRows = append(filteredRows, []string{displayKey, formatter.StringifyPreserveNewlines(elem)})
					}
				}
				useFilteredRows = true
				filteredCount = len(filteredRows)
			}
		}
	}
	if filteredCount >= 0 {
		rowCount = filteredCount
	}

	pathLabel := ""
	if m.InputFocused {
		pathLabel = formatExprDisplay(m.ExprDisplay)
		if pathLabel == "" {
			pathLabel = formatExprDisplay(m.Path)
		}
	} else {
		pathLabel = m.formatNavPathForDisplay(strings.TrimSpace(m.selectedRowPath()))
	}
	if pathLabel == "" {
		pathLabel = "_"
	}

	searchResults := []searchHit{}
	if m.AdvancedSearchActive && len(m.AdvancedSearchResults) > 0 {
		searchResults = make([]searchHit, len(m.AdvancedSearchResults))
		for i, res := range m.AdvancedSearchResults {
			searchResults[i] = searchHit(res)
		}
	}

	input := m.PathInput
	var inputRef PanelLayoutInput = &input
	if m.AdvancedSearchActive {
		m.SearchInput.SetValue(m.AdvancedSearchQuery)
		m.SearchInput.SetCursor(len(m.AdvancedSearchQuery))
		inputRef = &m.SearchInput
	} else if m.MapFilterActive {
		m.MapFilterInput.SetValue(m.MapFilterQuery)
		m.MapFilterInput.SetCursor(len(m.MapFilterQuery))
		inputRef = &m.MapFilterInput
	}
	title := strings.TrimSpace(escapeDiffControlChars(opts.AppName))
	if title == "" {
		title = "kvx"
	}
	// In custom view modes, promote the data-driven title into the panel
	// border so it appears once (top border only, not repeated in the content
	// area or bottom border).
	if cv := m.activeCustomView(); cv != nil {
		if t := strings.TrimSpace(escapeDiffControlChars(cv.Title())); t != "" {
			title = t
		} else if dt := formatDetailTitle("", m.DisplaySchema); dt != "" {
			title = dt
		}
	}

	helpText := strings.TrimSpace(opts.HelpText)
	popupText := strings.TrimSpace(helpPopupText(m))
	if m.HelpVisible && popupText != "" {
		helpText = ""
	}

	infoMessage := ""
	infoError := false
	if cv := m.activeCustomView(); cv != nil {
		if flash, isErr := cv.FlashMessage(); flash != "" {
			infoMessage = flash
			infoError = isErr
		} else if strings.TrimSpace(m.CustomViewHint) != "" {
			infoMessage = m.CustomViewHint
		}
	}
	if infoMessage == "" && m.activeCustomView() == nil {
		if strings.TrimSpace(m.ErrMsg) != "" {
			infoMessage = m.ErrMsg
			infoError = m.StatusType == "error"
		} else if m.InputFocused {
			infoMessage = m.detectFunctionHelp()
			if infoMessage == "" && m.ShowSuggestionSummary && m.SuggestionSummary != "" {
				infoMessage = m.SuggestionSummary
			}
		} else if m.DecodedActive {
			infoMessage = "✓ decoded"
		} else if hint := m.decodeHintForSelectedRow(); hint != "" {
			infoMessage = hint
		}
	}
	if infoMessage == "" {
		infoMessage = m.effectiveSummaryFooter()
	}

	var colHints map[string]formatter.ColumnHint
	if (m.DisplaySchema != nil && len(m.DisplaySchema.ColumnHints) > 0) || len(m.ColumnHints) > 0 || len(opts.ColumnHints) > 0 {
		colHints = make(map[string]formatter.ColumnHint)
		if m.DisplaySchema != nil {
			maps.Copy(colHints, m.DisplaySchema.ColumnHints)
		}
		maps.Copy(colHints, m.ColumnHints)
		maps.Copy(colHints, opts.ColumnHints)
	}

	schemaActive := m.DisplaySchema.HasCustomView() && !m.ShowRawView
	state := PanelLayoutState{
		WinWidth:          m.WinWidth,
		WinHeight:         m.WinHeight,
		NoColor:           m.NoColor,
		SnapshotHeader:    opts.SnapshotHeader,
		DebugEnabled:      m.DebugMode,
		AllowEditInput:    m.AllowEditInput && !schemaActive,
		HideCopy:          schemaActive && m.ViewMode != "detail",
		ShowViewToggle:    m.schemaViewApplies(),
		ShowSplitToggle:   m.isSplitPreviewApplicable() && m.WinWidth >= DefaultSplitMinWidth,
		HideFooter:        opts.HideFooter,
		KeyMode:           m.KeyMode,
		HelpVisible:       m.HelpVisible,
		HelpTitle:         opts.HelpTitle,
		HelpText:          helpText,
		Title:             title,
		InfoMessage:       infoMessage,
		InfoError:         infoError,
		InfoPopupText:     infoPopupText(m),
		HelpPopupText:     popupText,
		InputVisible:      opts.InputVisible,
		Input:             inputRef,
		InputPreferHead:   false,
		ExprMode:          m.InputFocused,
		ExprType:          m.ExprType,
		SearchActive:      m.AdvancedSearchActive,
		ShowSearchResults: showSearchResults,
		SearchTitle:       m.customSearchTitle(),
		SearchResults:     searchResults,
		MapFilterActive:   m.MapFilterActive,
		UseFilteredRows:   useFilteredRows,
		FilteredRows:      filteredRows,
		ScalarScroll:      m.ScalarScroll,
		PaletteContent:    paletteContent(m),
		DisplayNode:       displayNode,
		Node:              m.Node,
		RowCount:          rowCount,
		SelectedRow:       selected,
		PathLabel:         pathLabel,
		KeyColWidth:       m.KeyColWidth,
		ColumnHints:       colHints,
	}

	if m.isSplitPreviewActive() {
		metrics := computePanelLayoutMetrics(state)
		leftW, rightW := computeSplitPaneWidths(metrics.panelWidth, m.effectiveSplitLeftRatio())
		visibleHeight := metrics.dataPanelHeight - 2
		if visibleHeight < 1 {
			visibleHeight = 1
		}

		if cv := m.activeCustomView(); cv != nil {
			m.syncCustomViewFilter()
			leftContentWidth := leftW - 2
			if leftContentWidth < 10 {
				leftContentWidth = 10
			}
			state.CustomContent = cv.Render(leftContentWidth, visibleHeight, m.NoColor)
			state.PathLabel = ""
			if count, sel, label := m.customViewRowCount(); label != "" {
				state.CustomFooterLabel = label
				state.RowCount = count
				state.SelectedRow = sel - 1
			}
		}

		entry := m.ensureSplitPreviewCached(rightW, m.NoColor, opts.ColumnHints)
		totalLines := len(entry.lines)
		maxScroll := totalLines - visibleHeight
		if maxScroll < 0 {
			maxScroll = 0
		}
		scrollTop := m.SplitRightScroll
		if scrollTop > maxScroll {
			scrollTop = maxScroll
		}
		if scrollTop < 0 {
			scrollTop = 0
		}
		endLine := scrollTop + visibleHeight
		if endLine > totalLines {
			endLine = totalLines
		}
		var visibleLines []string
		if totalLines > 0 {
			visibleLines = entry.lines[scrollTop:endLine]
		}

		rightFooterLeft := ""
		if m.SplitFocusedRight {
			switch m.ViewMode {
			case "graph":
				rightFooterLeft = "Esc: graph"
			case "plan":
				rightFooterLeft = "Esc: plan"
			default:
				rightFooterLeft = "Esc: list"
			}
		}
		rightFooterLabel := "preview"
		if entry.isDetail {
			rightFooterLabel = "detail"
		}
		if totalLines > visibleHeight || m.SplitFocusedRight {
			if totalLines > 0 {
				rightFooterLabel = fmt.Sprintf("%d-%d/%d", scrollTop+1, endLine, totalLines)
			}
		}

		state.SplitActive = true
		state.SplitLeftRatio = m.effectiveSplitLeftRatio()
		state.SplitFocusedRight = m.SplitFocusedRight
		state.SplitRightTitle = entry.title
		state.SplitRightContent = strings.Join(visibleLines, "\n")
		state.SplitRightFooterLeft = rightFooterLeft
		state.SplitRightFooterLabel = rightFooterLabel
	} else if m.activeCustomView() != nil {
		metrics := computePanelLayoutMetrics(state)
		visibleHeight := metrics.dataPanelHeight - 2
		if visibleHeight < 1 {
			visibleHeight = 1
		}
		if customContent, ok := m.renderCustomViewContentWithSize(metrics.panelWidth, visibleHeight); ok {
			// Apply custom view mode content (list/detail views)
			state.CustomContent = customContent
			// Keep breadcrumb path visible in detail views for non-root paths;
			// clear it for root detail cards and other custom views.
			if m.ViewMode == "detail" {
				if normPath := normalizePathForModel(m.Path); normPath != "" {
					state.PathLabel = m.formatNavPathForDisplay(normPath)
				} else {
					state.PathLabel = ""
				}
			} else {
				state.PathLabel = ""
			}
			if count, sel, label := m.customViewRowCount(); label != "" {
				state.CustomFooterLabel = label
				state.RowCount = count
				state.SelectedRow = sel - 1
			}
		}
	}

	// Custom view provides its own footer (action bar with copy/open/quit keys).
	extraHint := m.activeItemFormFooterHint()
	if !m.InputFocused {
		if cv := m.activeCustomView(); cv != nil {
			if gv, isGraph := cv.(*GraphViewModel); isGraph {
				if bar := gv.footerBarWithHint(extraHint); bar != "" {
					state.CustomFooter = bar
					extraHint = ""
				}
			} else if bar := cv.FooterBar(); bar != "" {
				state.CustomFooter = bar
			}
		}
	}
	state.ExtraFooterHint = extraHint

	return state
}

func infoPopupText(m *Model) string {
	if m == nil {
		return ""
	}
	if !m.ShowInfoPopup || !m.InfoPopupEnabled {
		return ""
	}
	return strings.TrimSpace(m.InfoPopup)
}

func helpPopupText(m *Model) string {
	if m == nil {
		return ""
	}
	if !m.HelpVisible {
		return ""
	}
	return strings.TrimSpace(m.HelpPopupText)
}

func paletteContent(m *Model) string {
	if m == nil || !m.FunctionPalette.Visible {
		return ""
	}
	// Sync palette dimensions with current window size so it matches the other panels.
	m.FunctionPalette.Width = m.WinWidth
	m.FunctionPalette.Height = m.WinHeight
	return m.FunctionPalette.View()
}
