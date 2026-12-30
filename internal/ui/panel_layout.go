package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	runewidth "github.com/mattn/go-runewidth"

	"github.com/oakwood-commons/kvx/internal/formatter"
)

// PanelLayoutInput is the minimal interface needed to render the input panel.
type PanelLayoutInput interface {
	SetWidth(int)
	SetCursor(int)
	Position() int
	View() string
	Value() string
}

// PanelLayoutState captures the panel layout inputs without shell update logic.
// This allows other models to drive the same layout while sharing rendering logic.
type PanelLayoutState struct {
	WinWidth        int
	WinHeight       int
	NoColor         bool
	SnapshotHeader  bool
	DebugEnabled    bool
	AllowEditInput  bool
	HideCopy        bool // Hide both copy path (y) and copy value (Y) from the footer
	ShowViewToggle  bool // Show the schema<->raw view toggle in the footer
	ShowSplitToggle bool // Show the split preview toggle in the footer
	HideFooter      bool // Hide the footer bar (for non-interactive display)
	KeyMode         KeyMode

	HelpVisible bool
	HelpTitle   string
	HelpText    string

	Title string

	InfoMessage string
	InfoError   bool

	InfoPopupText string
	HelpPopupText string

	InputVisible    bool
	Input           PanelLayoutInput
	InputPreferHead bool

	ExprMode bool
	ExprType string

	SearchActive      bool
	ShowSearchResults bool   // Render the search results table instead of the current node table
	SearchTitle       string // Override for the search/filter panel title (e.g. "Filter")
	SearchResults     []searchHit
	MapFilterActive   bool       // 'f' key filter mode for maps and arrays
	UseFilteredRows   bool       // Render FilteredRows via formatter.RenderRowsWith
	FilteredRows      [][]string // Pre-filtered [displayKey, value] rows preserving original indices
	ScalarScroll      int        // Vertical scroll offset in full-screen scalar view
	PaletteContent    string     // Pre-rendered function palette overlay

	DisplayNode interface{}
	Node        interface{}
	RowCount    int
	SelectedRow int
	PathLabel   string
	KeyColWidth int
	ColumnHints map[string]formatter.ColumnHint

	// CustomContent overrides the default table rendering when set.
	// Used by display schema list/detail views.
	CustomContent string
	// CustomFooterLabel overrides the default "type: N/M" label in the data panel footer.
	CustomFooterLabel string
	// CustomFooter replaces the default footer bar when set (e.g. status view action bar).
	CustomFooter string
	// ExtraFooterHint appends an item-level action hint to the footer bar (placed before quit when space permits).
	ExtraFooterHint string

	// Master-detail split preview pane state (splitting only the main data panel region).
	SplitActive           bool
	SplitLeftRatio        float64
	SplitFocusedRight     bool
	SplitRightTitle       string
	SplitRightContent     string
	SplitRightFooterLeft  string
	SplitRightFooterLabel string
}

type panelLayoutMetrics struct {
	winWidth          int
	winHeight         int
	panelWidth        int
	bottomHeight      int
	statusPanelWidth  int
	statusPanelHeight int
	inputPanelHeight  int
	infoPanelHeight   int
	helpPanelHeight   int
	dataPanelHeight   int
	helpContent       string
	infoContent       string
}

func computePanelLayoutMetrics(state PanelLayoutState) panelLayoutMetrics {
	winW := state.WinWidth
	winH := state.WinHeight
	if winW <= 0 {
		winW = 80
	}
	if winH <= 0 {
		winH = 24
	}
	if winH < 6 {
		winH = 6
	}
	if winW < 4 {
		winW = 4
	}

	bottomHeight := 1
	if state.HideFooter {
		bottomHeight = 0
	}
	statusPanelWidth := winW
	if statusPanelWidth < 1 {
		statusPanelWidth = 1
	}
	statusPanelHeight := 0
	showStatusPanel := !state.SnapshotHeader || (strings.TrimSpace(state.InfoMessage) != "" && !state.InfoError)
	if showStatusPanel {
		wrappedInfo := wrapPlainText(strings.TrimRight(state.InfoMessage, "\n"), statusPanelWidth)
		linesInfo := strings.Split(wrappedInfo, "\n")
		if len(linesInfo) == 0 {
			linesInfo = []string{""}
		}
		statusPanelHeight = len(linesInfo)
		if statusPanelHeight < 1 {
			statusPanelHeight = 1
		}
	}
	inputPanelHeight := 0
	if state.InputVisible {
		inputPanelHeight = 3
	}
	panelWidth := winW
	if panelWidth < 4 {
		panelWidth = 4
	}
	helpContent := strings.TrimSpace(state.HelpText)
	popupContent := strings.TrimSpace(state.HelpPopupText)
	if popupContent != "" {
		helpContent = popupContent
	} else if helpContent == "" {
		helpContent = "<help is not configured>"
	}
	if state.HelpVisible {
		helpWidthLimit := panelWidth - 2
		if helpWidthLimit < 1 {
			helpWidthLimit = 1
		}
		helpContent = renderHelpMarkdown(helpContent, helpWidthLimit, state.NoColor)
	}

	infoContent := strings.TrimSpace(state.InfoPopupText)
	if infoContent != "" {
		infoContent = renderHelpMarkdown(infoContent, panelWidth-2, state.NoColor)
	}

	if statusPanelHeight > 0 {
		minContentRows := 3
		if state.HelpVisible {
			minContentRows = 4
		}
		if infoContent != "" {
			minContentRows += 3
		}
		maxStatusHeight := winH - bottomHeight - inputPanelHeight - minContentRows
		if maxStatusHeight < 0 {
			maxStatusHeight = 0
		}
		if statusPanelHeight > maxStatusHeight {
			statusPanelHeight = maxStatusHeight
		}
	}

	mainHeight := winH - bottomHeight - statusPanelHeight - inputPanelHeight
	if mainHeight < 3 {
		mainHeight = 3
	}

	infoPanelHeight := 0
	if infoContent != "" {
		infoLines := len(strings.Split(infoContent, "\n"))
		infoPanelHeight = infoLines + 2
		if infoPanelHeight > mainHeight-3 {
			infoPanelHeight = intMax(3, mainHeight-3)
		}
	}
	remainingHeight := mainHeight - infoPanelHeight
	if remainingHeight < 3 {
		remainingHeight = 3
	}

	minDataPanelHeight := 3
	if state.HelpVisible {
		minDataPanelHeight = 1
	}

	helpPanelHeight := 0
	if state.HelpVisible {
		helpLines := len(strings.Split(helpContent, "\n"))
		helpPanelHeight = helpLines + 2
		if helpPanelHeight > remainingHeight-minDataPanelHeight {
			helpPanelHeight = intMax(3, remainingHeight-minDataPanelHeight)
		}
	}
	dataPanelHeight := remainingHeight - helpPanelHeight
	if dataPanelHeight > remainingHeight {
		dataPanelHeight = remainingHeight
	}
	if dataPanelHeight < minDataPanelHeight {
		dataPanelHeight = minDataPanelHeight
	}

	return panelLayoutMetrics{
		winWidth:          winW,
		winHeight:         winH,
		panelWidth:        panelWidth,
		bottomHeight:      bottomHeight,
		statusPanelWidth:  statusPanelWidth,
		statusPanelHeight: statusPanelHeight,
		inputPanelHeight:  inputPanelHeight,
		infoPanelHeight:   infoPanelHeight,
		helpPanelHeight:   helpPanelHeight,
		dataPanelHeight:   dataPanelHeight,
		helpContent:       helpContent,
		infoContent:       infoContent,
	}
}

// RenderPanelLayout renders the panel layout using precomputed state.
func RenderPanelLayout(state PanelLayoutState) string {
	metrics := computePanelLayoutMetrics(state)
	state.WinWidth = metrics.winWidth
	state.WinHeight = metrics.winHeight
	statusPanelWidth := metrics.statusPanelWidth
	statusPanelHeight := metrics.statusPanelHeight
	inputPanelHeight := metrics.inputPanelHeight
	panelWidth := metrics.panelWidth
	helpContent := metrics.helpContent
	infoContent := metrics.infoContent
	infoPanelHeight := metrics.infoPanelHeight
	helpPanelHeight := metrics.helpPanelHeight
	dataPanelHeight := metrics.dataPanelHeight

	th := CurrentTheme()
	panelBorder := borderForTheme(th)
	highlightRows := true

	leftPaneWidth := panelWidth
	rightPaneWidth := 0
	splitActive := state.SplitActive && panelWidth >= DefaultSplitMinWidth
	if splitActive {
		leftPaneWidth, rightPaneWidth = computeSplitPaneWidths(panelWidth, state.SplitLeftRatio)
		if leftPaneWidth < MinSplitPaneWidth || rightPaneWidth < MinSplitPaneWidth {
			splitActive = false
			leftPaneWidth = panelWidth
			rightPaneWidth = 0
		}
	}

	// Render a table of the root data for the left/main panel (clamped to pane width)
	keyColWidth := state.KeyColWidth
	if keyColWidth <= 0 {
		keyColWidth = DefaultKeyColWidth
	}
	// Reserve the separator width (2 spaces) between columns to align with formatter.RenderTable
	availableForValues := leftPaneWidth - keyColWidth - 4 // allow space for borders + 2-space separator
	if availableForValues < 10 {
		// Narrow layouts: shrink key column to leave room for values
		keyColWidth = leftPaneWidth / 2
		if keyColWidth < 8 {
			keyColWidth = 8
		}
		availableForValues = leftPaneWidth - keyColWidth - 4
	}
	if availableForValues < 10 {
		availableForValues = 10
	}
	rowCount := state.RowCount
	selectedRow := state.SelectedRow
	if rowCount == 0 {
		selectedRow = 0
	}
	if rowCount > 0 && selectedRow >= rowCount {
		selectedRow = rowCount - 1
	}

	innerPanelWidth := leftPaneWidth - 2
	if innerPanelWidth < 1 {
		innerPanelWidth = 1
	}

	var tableText string
	var scalarRes scalarBlockResult
	displayNode := state.DisplayNode
	switch {
	case state.CustomContent != "":
		// Display schema list/detail view overrides the default table rendering
		tableText = state.CustomContent
		tableText = clampANSITextWidth(tableText, innerPanelWidth+2)
	case !isCompositeNode(displayNode):
		scalarRes = renderScalarBlockScrolled(displayNode, innerPanelWidth, dataPanelHeight-2, state.ScalarScroll, state.NoColor)
		tableText = scalarRes.text
	case state.ShowSearchResults:
		tableText = renderSearchTable(state.SearchResults, keyColWidth, availableForValues, state.NoColor)
		var windowSelected int
		tableText, windowSelected = windowTable(tableText, selectedRow, dataPanelHeight-2)
		if highlightRows {
			tableText = highlightTableRow(tableText, windowSelected, leftPaneWidth-2, state.NoColor)
		}
		// Clamp after highlighting to ensure ANSI codes don't trigger wrapping
		tableText = clampANSITextWidth(tableText, innerPanelWidth+2)
	default:
		// Keep formatter table colors in sync with the current theme for the main view.
		th := CurrentTheme()
		colors := TableColorsFromTheme(th)
		formatter.SetTableTheme(colors)
		// Disable multi-line value rendering for the interactive table.
		// The TUI cursor tracks logical rows (one per key), so multi-line
		// expansion would break selection highlighting and navigation.
		styles := formatter.StylesFromColors(colors)
		styles.MaxValueLines = 0
		if len(state.ColumnHints) > 0 {
			styles.ColumnHints = state.ColumnHints
		}
		if state.UseFilteredRows {
			tableText = formatter.RenderRowsWith(state.FilteredRows, state.NoColor, keyColWidth, availableForValues, styles)
		} else if arr, isArr := displayNode.([]interface{}); isArr {
			rows := make([][]string, len(arr))
			for i, v := range arr {
				rows[i] = []string{arrayElementDisplayKey(i, v), formatter.StringifyPreserveNewlines(v)}
			}
			tableText = formatter.RenderRowsWith(rows, state.NoColor, keyColWidth, availableForValues, styles)
		} else {
			tableText = formatter.RenderTableWith(displayNode, state.NoColor, keyColWidth, availableForValues, nil, styles)
		}
		// Clamp to the inner content width (panel width minus borders) to prevent wrapping.
		// Clamp with +2 to preserve all three ellipsis dots that truncate() adds.
		tableText = clampANSITextWidth(tableText, innerPanelWidth+2)
		var windowSelected int
		tableText, windowSelected = windowTable(tableText, selectedRow, dataPanelHeight-2)
		if highlightRows {
			tableText = highlightTableRow(tableText, windowSelected, leftPaneWidth-2, state.NoColor)
		}
		// Final clamp after highlighting so ANSI styling cannot cause wrapping
		tableText = clampANSITextWidth(tableText, innerPanelWidth+2)
	}
	// Clamp to the panel content height so the layout stays within the requested window size
	tableText = clampANSITextHeight(tableText, dataPanelHeight-2)
	// Compute counts for label
	totalRows := rowCount
	dataPanelTitle := strings.TrimSpace(state.Title)
	if dataPanelTitle == "" {
		dataPanelTitle = "kvx"
	}

	leftBorderColor := th.SeparatorColor
	rightBorderColor := th.SeparatorColor
	if splitActive {
		if state.SplitFocusedRight {
			rightBorderColor = th.HeaderFG
		} else {
			leftBorderColor = th.HeaderFG
		}
	}

	var dataPanel string
	if splitActive {
		leftPanel := strings.TrimRight(panelWithTitleAndBorderColor(dataPanelTitle, tableText, leftPaneWidth, dataPanelHeight, panelBorder, leftBorderColor, state.NoColor), "\n")
		pathLabel := state.PathLabel
		if state.CustomFooterLabel != "" {
			leftPanel = addBottomLabelWithBorderColor(leftPanel, strings.TrimSpace(pathLabel)+" ", state.CustomFooterLabel, leftPaneWidth, leftBorderColor)
		} else if totalRows > 0 {
			selectedDisplay := selectedRow + 1
			if selectedDisplay < 1 {
				selectedDisplay = 1
			}
			if selectedDisplay > totalRows {
				selectedDisplay = totalRows
			}
			typeStr := ""
			if state.Node != nil {
				typeStr = nodeTypeLabel(state.Node)
				if typeStr != "" && typeStr != "any" {
					typeStr += ": "
				} else {
					typeStr = ""
				}
			}
			label := fmt.Sprintf("%s%d/%d", typeStr, selectedDisplay, totalRows)
			leftPanel = addBottomLabelWithBorderColor(leftPanel, strings.TrimSpace(pathLabel)+" ", label, leftPaneWidth, leftBorderColor)
		}

		rightTitle := strings.TrimSpace(state.SplitRightTitle)
		if rightTitle == "" {
			rightTitle = "Preview"
		}
		rightContent := clampANSITextHeight(state.SplitRightContent, dataPanelHeight-2)
		rightPanel := strings.TrimRight(panelWithTitleAndBorderColor(rightTitle, rightContent, rightPaneWidth, dataPanelHeight, panelBorder, rightBorderColor, state.NoColor), "\n")
		if state.SplitRightFooterLeft != "" || state.SplitRightFooterLabel != "" {
			rightPanel = addBottomLabelWithBorderColor(rightPanel, state.SplitRightFooterLeft, state.SplitRightFooterLabel, rightPaneWidth, rightBorderColor)
		}
		dataPanel = strings.TrimRight(lipgloss.JoinHorizontal(lipgloss.Top, leftPanel, rightPanel), "\n")
	} else {
		dataPanel = strings.TrimRight(panelWithTitle(dataPanelTitle, tableText, panelWidth, dataPanelHeight, panelBorder, state.NoColor), "\n")
		pathLabel := state.PathLabel
		if state.CustomFooterLabel != "" {
			// Custom view mode (list/detail) provides its own footer label
			dataPanel = addBottomLabel(dataPanel, strings.TrimSpace(pathLabel)+" ", state.CustomFooterLabel, state.WinWidth)
		} else if totalRows > 0 {
			selectedDisplay := selectedRow + 1
			if selectedDisplay < 1 {
				selectedDisplay = 1
			}
			if selectedDisplay > totalRows {
				selectedDisplay = totalRows
			}
			// Include node type in the label (e.g., "map: 1/10")
			typeStr := ""
			if state.Node != nil {
				typeStr = nodeTypeLabel(state.Node)
				if typeStr != "" && typeStr != "any" {
					typeStr += ": "
				} else {
					typeStr = ""
				}
			}
			label := fmt.Sprintf("%s%d/%d", typeStr, selectedDisplay, totalRows)
			if !isCompositeNode(displayNode) && scalarRes.totalLines > 0 && scalarRes.totalLines > dataPanelHeight-3 {
				label = fmt.Sprintf("%s%d-%d/%d", typeStr, scalarRes.startLine, scalarRes.endLine, scalarRes.totalLines)
			}
			dataPanel = addBottomLabel(dataPanel, strings.TrimSpace(pathLabel)+" ", label, state.WinWidth)
		}
	}

	helpPanel := ""
	if state.HelpVisible {
		title := state.HelpTitle
		if strings.TrimSpace(title) == "" {
			title = "Help"
		}
		helpWidth := panelWidth
		if helpContent != "" {
			maxContentWidth := 0
			for _, line := range strings.Split(helpContent, "\n") {
				w := ansiVisibleWidth(line)
				if w > maxContentWidth {
					maxContentWidth = w
				}
			}
			candidate := maxContentWidth + 2          // borders
			titleWidth := ansiVisibleWidth(title) + 4 // borders + spaces
			if titleWidth > candidate {
				candidate = titleWidth
			}
			if candidate > 3 && candidate < helpWidth {
				helpWidth = candidate
			}
		}
		helpPanel = strings.TrimRight(panelWithTitle(title, helpContent, helpWidth, helpPanelHeight, panelBorder, state.NoColor), "\n")
	}
	infoPanel := ""
	if infoPanelHeight > 0 && infoContent != "" {
		infoPanel = strings.TrimRight(panelWithTitle("Info", infoContent, panelWidth, infoPanelHeight, panelBorder, state.NoColor), "\n")
	}

	statusPanel := ""
	if statusPanelHeight > 0 {
		msg := wrapPlainText(strings.TrimRight(state.InfoMessage, "\n"), statusPanelWidth)
		lines := boundStatusPanelLines(strings.Split(msg, "\n"), statusPanelHeight, statusPanelWidth)
		if state.InputVisible {
			style := lipgloss.NewStyle()
			if !state.NoColor {
				theme := CurrentTheme()
				if state.InfoError {
					style = style.Foreground(theme.StatusError)
				} else {
					style = style.Foreground(theme.StatusColor)
				}
			}
			for i, line := range lines {
				lines[i] = padANSIToWidth(style.Render(line), statusPanelWidth)
			}
		} else {
			style := lipgloss.NewStyle()
			if !state.NoColor {
				theme := CurrentTheme()
				if state.InfoError {
					style = style.Foreground(theme.StatusError)
				} else {
					style = style.Foreground(theme.StatusSuccess)
				}
			}
			for i, line := range lines {
				styled := style.Render(line)
				msgWidth := ansiVisibleWidth(styled)
				if msgWidth > statusPanelWidth {
					styled = runewidth.Truncate(styled, statusPanelWidth, "")
					msgWidth = ansiVisibleWidth(styled)
				}
				padding := statusPanelWidth - msgWidth
				if padding < 0 {
					padding = 0
				}
				lines[i] = strings.Repeat(" ", padding) + styled
			}
		}
		statusPanel = strings.Join(lines, "\n")
	}

	// Input panel spans full width with a border; set input width to the inner content width.
	innerInputWidth := panelWidth
	if innerInputWidth < 1 {
		innerInputWidth = 1
	}
	contentInputWidth := innerInputWidth - 2 // account for borders inside panelWithTitle
	if contentInputWidth < 1 {
		contentInputWidth = 1
	}
	inputPanel := ""
	if state.InputVisible {
		inputTitle := "Input"
		switch {
		case state.ExprMode:
			inputTitle = "Expression"
		case state.SearchActive:
			inputTitle = "Search"
			if state.SearchTitle != "" {
				inputTitle = state.SearchTitle
			}
		case state.MapFilterActive:
			inputTitle = "Filter"
		}
		// Build input view with optional ghosted completion appended.
		targetContentWidth := contentInputWidth
		var inputView string
		var inputValue string
		prompt := "❯ "
		if state.SearchActive {
			prompt = searchPrompt(state.NoColor)
		} else if state.MapFilterActive {
			prompt = "🔍 " // Filter prompt
		}
		promptWidth := ansiVisibleWidth(prompt)
		if promptWidth < 1 {
			promptWidth = 0
		}
		bodyWidth := targetContentWidth - promptWidth
		if bodyWidth < 1 {
			bodyWidth = 1
		}
		if state.Input != nil {
			state.Input.SetWidth(bodyWidth)
			state.Input.SetCursor(state.Input.Position())
			inputValue = state.Input.Value()
			inputView = state.Input.View()
			if state.NoColor {
				inputView = ansiRegexp.ReplaceAllString(inputView, "")
			}
			if inputValue != "" {
				desiredWidth := runewidth.StringWidth(inputValue)
				if state.ExprMode || state.SearchActive || state.MapFilterActive {
					desiredWidth++
				}
				inputView = clampANSITextWidth(inputView, desiredWidth)
			}
			inputView = strings.TrimRight(inputView, " ")
		}

		// textinput.View() returns just the value (no prompt since we disabled it)
		body := inputView

		// Truncate body if needed
		if ansiVisibleWidth(body) > bodyWidth {
			// For empty search input, keep the hint intact (trim on the right only).
			if strings.TrimSpace(inputValue) == "" || state.InputPreferHead {
				body = clampANSITextWidth(body, bodyWidth)
			} else {
				body = leftTruncateANSI(body, bodyWidth)
			}
		}

		// Add prompt to the body
		inputView = prompt + body
		if ansiVisibleWidth(inputView) < targetContentWidth {
			inputView = padANSIToWidth(inputView, targetContentWidth)
		}
		inputPanel = strings.TrimRight(panelWithTitle(inputTitle, inputView, innerInputWidth, inputPanelHeight, panelBorder, state.NoColor), "\n")
	}

	// Combine all panels vertically
	normalizePanel := func(panel string, target int) string {
		if target <= 0 || strings.TrimSpace(panel) == "" {
			return ""
		}
		lines := strings.Split(strings.TrimRight(panel, "\n"), "\n")
		if len(lines) > target && target >= 2 {
			top := lines[0]
			bottom := lines[len(lines)-1]
			mid := lines[1 : len(lines)-1]
			if len(mid) > target-2 {
				headCount := target - 3
				if headCount < 0 {
					headCount = 0
				}
				head := mid
				if headCount < len(mid) {
					head = mid[:headCount]
				}
				tail := []string{}
				if len(mid) > 0 {
					tail = []string{mid[len(mid)-1]}
				}
				combined := make([]string, 0, len(head)+len(tail))
				combined = append(combined, head...)
				combined = append(combined, tail...)
				mid = combined
			}
			lines = append([]string{top}, append(mid, bottom)...)
		} else if len(lines) > target {
			lines = lines[:target]
		}
		for len(lines) < target {
			width := runewidth.StringWidth(lines[0])
			if width < 2 {
				width = 2
			}
			lines = append(lines, "│"+strings.Repeat(" ", width-2)+"│")
		}
		return strings.Join(lines, "\n")
	}

	if !splitActive {
		dataPanel = normalizePanel(dataPanel, dataPanelHeight)
	} else if dataPanelHeight > 0 {
		splitLines := strings.Split(strings.TrimRight(dataPanel, "\n"), "\n")
		if len(splitLines) > dataPanelHeight {
			dataPanel = strings.Join(splitLines[:dataPanelHeight], "\n")
		}
	}
	helpPanel = normalizePanel(helpPanel, helpPanelHeight)
	infoPanel = normalizePanel(infoPanel, infoPanelHeight)
	// Status panel is borderless; ensure content is trimmed and optional.
	statusPanel = strings.TrimRight(statusPanel, "\n")
	if statusPanelHeight <= 0 {
		statusPanel = ""
	}
	inputPanel = normalizePanel(inputPanel, inputPanelHeight)

	var topLines []string
	split := func(block string) []string {
		if strings.TrimSpace(block) == "" {
			return []string{}
		}
		return strings.Split(strings.TrimRight(block, "\n"), "\n")
	}

	topLines = split(infoPanel)
	helpLines := split(helpPanel)
	paletteLines := split(state.PaletteContent)
	dataLines := split(dataPanel)
	p3Lines := split(statusPanel)
	// When the function palette is open, it replaces the help panel area.
	overlayLines := helpLines
	if len(paletteLines) > 0 {
		overlayLines = paletteLines
	}
	mainLines := append(append(overlayLines, dataLines...), p3Lines...)
	inputLines := split(inputPanel)
	bottomWidth := state.WinWidth
	if bottomWidth < 1 {
		bottomWidth = 1
	}

	// Build footer unless hidden
	var bottomLines []string
	if !state.HideFooter {
		var leftFooter string
		if state.CustomFooter != "" {
			leftFooter = state.CustomFooter
			if !state.ExprMode && state.ExtraFooterHint != "" {
				candidate := leftFooter + " " + state.ExtraFooterHint
				if ansiVisibleWidth(candidate) <= bottomWidth {
					leftFooter = candidate
				}
			}
		} else {
			extra := ""
			if !state.ExprMode {
				extra = state.ExtraFooterHint
			}
			leftFooter = renderFooterWithSplitAndHint(state.NoColor, state.AllowEditInput, state.HideCopy, state.ShowViewToggle, state.ShowSplitToggle, state.ExprMode, bottomWidth, state.KeyMode, extra)
		}
		if strings.TrimSpace(leftFooter) == "" {
			leftFooter = "F1 help"
		}
		rightFooter := ""

		// Preserve debug dimensions on the right when enabled
		if state.DebugEnabled {
			rightFooter = fmt.Sprintf("Rows: %d  Cols: %d", state.WinHeight, state.WinWidth)
		}
		// Ensure the right footer remains visible by truncating the menu when space is tight.
		if rightFooter != "" {
			maxLeft := bottomWidth - ansiVisibleWidth(rightFooter) - 1
			if maxLeft < 0 {
				maxLeft = 0
			}
			if ansiVisibleWidth(leftFooter) > maxLeft {
				leftFooter = clampANSITextWidth(leftFooter, maxLeft)
			}
		}
		space := bottomWidth - ansiVisibleWidth(leftFooter) - ansiVisibleWidth(rightFooter)
		if space < 1 {
			space = 1
		}
		bottomLine := leftFooter + strings.Repeat(" ", space) + rightFooter
		if ansiVisibleWidth(bottomLine) < bottomWidth {
			bottomLine = padANSIToWidth(bottomLine, bottomWidth)
		} else if ansiVisibleWidth(bottomLine) > bottomWidth {
			bottomLine = runewidth.Truncate(bottomLine, bottomWidth, "")
		}
		footerStyle := lipgloss.NewStyle()
		if !state.NoColor {
			footerStyle = footerStyle.Foreground(CurrentTheme().FooterFG).Background(CurrentTheme().FooterBG)
		}
		bottomLines = []string{footerStyle.Render(bottomLine)}
	}

	headerLines := []string{}
	target := state.WinHeight
	if target <= 0 {
		target = len(topLines) + len(mainLines) + len(inputLines) + len(bottomLines)
	}

	// Ensure input and bottom are always kept; trim main if needed.
	remainingForMain := target - len(topLines) - len(inputLines) - len(bottomLines)
	if remainingForMain < 0 {
		remainingForMain = 0
	}
	if len(mainLines) > remainingForMain {
		keepTail := statusPanelHeight
		if keepTail > len(mainLines) {
			keepTail = len(mainLines)
		}
		if remainingForMain <= keepTail {
			mainLines = mainLines[len(mainLines)-keepTail:]
		} else {
			head := remainingForMain - keepTail
			mainLines = append(mainLines[:head], mainLines[len(mainLines)-keepTail:]...)
		}
	}

	lines := append([]string{}, topLines...)
	lines = append(lines, mainLines...)
	lines = append(lines, inputLines...)
	lines = append(lines, bottomLines...)
	if len(headerLines) > 0 {
		lines = append(headerLines, lines...)
	}
	// Pad or trim to match target height.
	for len(lines) < target {
		lines = append(lines, " ")
	}
	if len(lines) > target && target > 0 {
		lines = lines[:target]
	}

	return strings.Join(lines, "\n")
}

func boundStatusPanelLines(lines []string, maxLines, maxWidth int) []string {
	if maxLines <= 0 {
		return nil
	}
	if len(lines) > maxLines {
		bounded := append([]string(nil), lines[:maxLines]...)
		last := bounded[maxLines-1]
		switch {
		case maxWidth <= 0:
			bounded[maxLines-1] = last + "..."
		case maxWidth <= 3:
			bounded[maxLines-1] = runewidth.Truncate(last, maxWidth, "")
		case runewidth.StringWidth(last)+3 <= maxWidth:
			bounded[maxLines-1] = last + "..."
		default:
			bounded[maxLines-1] = strings.TrimRight(runewidth.Truncate(last, maxWidth-3, ""), " ") + "..."
		}
		return bounded
	}
	for len(lines) < maxLines {
		lines = append(lines, "")
	}
	return lines
}
