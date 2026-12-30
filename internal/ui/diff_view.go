package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	runewidth "github.com/mattn/go-runewidth"
	"gopkg.in/yaml.v3"

	"github.com/oakwood-commons/kvx/internal/formatter"
)

// DefaultDiffSplitWidthThreshold is the default terminal width threshold below
// which the interactive diff view stacks Before above After instead of side-by-side.
const DefaultDiffSplitWidthThreshold = 90

// Change-kind filter modes for DiffViewModel.
const (
	DiffKindFilterAll      = "all"
	DiffKindFilterModified = "modified"
	DiffKindFilterAdded    = "added"
	DiffKindFilterRemoved  = "removed"
)

// DiffViewItem holds a single normalized diff entry for interactive display.
type DiffViewItem struct {
	Index      int
	Group      string
	Path       string
	Kind       string
	Before     any
	HasBefore  bool
	After      any
	HasAfter   bool
	Detail     string
	SearchText string
}

// DiffViewModel holds state for the interactive side-by-side diff view.
type DiffViewModel struct {
	Config       *DiffDisplayConfig
	Schema       *DisplaySchema
	Items        []DiffViewItem
	LeftRef      string
	RightRef     string
	ReportKind   string
	AddedCount   int
	RemovedCount int
	ModCount     int
	UnchCount    int

	Selected     int
	ScrollTop    int
	DetailScroll int
	KindFilter   string
	Filter       string
	SearchQuery  string
	KeyMode      KeyMode
	NoColor      bool
	Width        int
	Height       int
	FlashMsg     string
	FlashError   bool
}

// CycleDiffKindFilter advances the change-kind filter along the fixed cycle:
// all -> modified -> added -> removed -> all.
func CycleDiffKindFilter(current string) string {
	switch current {
	case "", DiffKindFilterAll:
		return DiffKindFilterModified
	case DiffKindFilterModified:
		return DiffKindFilterAdded
	case DiffKindFilterAdded:
		return DiffKindFilterRemoved
	case DiffKindFilterRemoved:
		return DiffKindFilterAll
	default:
		return DiffKindFilterAll
	}
}

func effectiveDiffField(configured, fallback string) string {
	if s := strings.TrimSpace(configured); s != "" {
		return s
	}
	return fallback
}

// isDiffViewNode reports whether node matches the structure expected by DiffDisplayConfig
// (either a report map containing an entries slice or a slice of entry maps).
func isDiffViewNode(node any, cfg *DiffDisplayConfig) bool {
	if cfg == nil || node == nil {
		return false
	}
	entriesKey := effectiveDiffField(cfg.EntriesField, "entries")
	switch v := node.(type) {
	case map[string]any:
		raw, ok := v[entriesKey]
		if !ok {
			return false
		}
		_, isSlice := raw.([]any)
		return isSlice
	case []any:
		pathKey := effectiveDiffField(cfg.PathField, "path")
		kindKey := effectiveDiffField(cfg.KindField, "kind")
		for _, elem := range v {
			m, ok := elem.(map[string]any)
			if !ok {
				return false
			}
			_, hasPath := m[pathKey]
			_, hasKind := m[kindKey]
			if !hasPath && !hasKind {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func buildDiffViewModel(node any, schema *DisplaySchema, keyMode KeyMode, noColor bool, width, height int) *DiffViewModel {
	if schema == nil || schema.Diff == nil || !isDiffViewNode(node, schema.Diff) {
		return nil
	}
	cfg := schema.Diff
	entriesKey := effectiveDiffField(cfg.EntriesField, "entries")
	pathKey := effectiveDiffField(cfg.PathField, "path")
	kindKey := effectiveDiffField(cfg.KindField, "kind")
	beforeKey := effectiveDiffField(cfg.BeforeField, "before")
	afterKey := effectiveDiffField(cfg.AfterField, "after")
	groupKey := effectiveDiffField(cfg.GroupField, "group")
	detailKey := effectiveDiffField(cfg.DetailField, "detail")

	dv := &DiffViewModel{
		Config:     cfg,
		Schema:     schema,
		KindFilter: DiffKindFilterAll,
		KeyMode:    keyMode,
		NoColor:    noColor,
		Width:      width,
		Height:     height,
	}

	var rawEntries []any
	switch v := node.(type) {
	case map[string]any:
		if s, ok := v["leftRef"].(string); ok {
			dv.LeftRef = s
		}
		if s, ok := v["rightRef"].(string); ok {
			dv.RightRef = s
		}
		if s, ok := v["kind"].(string); ok {
			dv.ReportKind = s
		}
		if arr, ok := v[entriesKey].([]any); ok {
			rawEntries = arr
		}
	case []any:
		rawEntries = v
	}

	items := make([]DiffViewItem, 0, len(rawEntries))
	for i, elem := range rawEntries {
		obj, ok := elem.(map[string]any)
		if !ok {
			continue
		}
		kindStr := strings.ToLower(strings.TrimSpace(formatter.Stringify(obj[kindKey])))
		if kindStr == "" {
			kindStr = DiffKindFilterModified
		}

		beforeVal := obj[beforeKey]
		afterVal := obj[afterKey]

		hasBefore := true
		hasAfter := true
		switch kindStr {
		case DiffKindFilterAdded:
			hasBefore = false
		case DiffKindFilterRemoved:
			hasAfter = false
		}

		item := DiffViewItem{
			Index:     i,
			Group:     formatter.Stringify(obj[groupKey]),
			Path:      formatter.Stringify(obj[pathKey]),
			Kind:      kindStr,
			Before:    beforeVal,
			HasBefore: hasBefore,
			After:     afterVal,
			HasAfter:  hasAfter,
			Detail:    formatter.Stringify(obj[detailKey]),
		}

		switch kindStr {
		case DiffKindFilterAdded:
			dv.AddedCount++
		case DiffKindFilterRemoved:
			dv.RemovedCount++
		case DiffKindFilterModified:
			dv.ModCount++
		default:
			dv.UnchCount++
		}

		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, formatter.Stringify(obj[k]))
		}
		item.SearchText = strings.Join(parts, " ")

		items = append(items, item)
	}
	dv.Items = items
	return dv
}

func filterDiffItems(dv *DiffViewModel) []DiffViewItem {
	if dv == nil {
		return nil
	}
	kindFilter := dv.KindFilter
	if kindFilter == "" {
		kindFilter = DiffKindFilterAll
	}
	if kindFilter == DiffKindFilterAll && dv.Filter == "" && dv.SearchQuery == "" {
		return dv.Items
	}

	filterLower := strings.ToLower(dv.Filter)
	searchLower := strings.ToLower(dv.SearchQuery)

	out := make([]DiffViewItem, 0, len(dv.Items))
	for _, it := range dv.Items {
		if kindFilter != DiffKindFilterAll && it.Kind != kindFilter {
			continue
		}
		if searchLower != "" && !strings.Contains(strings.ToLower(it.SearchText), searchLower) {
			continue
		}
		if filterLower != "" {
			if !strings.Contains(strings.ToLower(it.Path), filterLower) &&
				!strings.Contains(strings.ToLower(it.Group), filterLower) &&
				!strings.Contains(strings.ToLower(it.Kind), filterLower) {
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

// isDiffCycleKey reports whether keyStr triggers the mode-safe change-kind filter cycle:
// "c" in vim mode, "alt+c" in emacs mode, and "f8" in function mode, strictly when
// !m.InputFocused and no text-input search/filter bar is active.
func (m *Model) isDiffCycleKey(keyStr string) bool {
	if m == nil || m.InputFocused || m.AdvancedSearchActive || m.MapFilterActive {
		return false
	}
	mode := m.KeyMode
	if mode == "" {
		mode = DefaultKeyMode
	}
	switch mode {
	case KeyModeVim:
		return keyStr == "c"
	case KeyModeEmacs:
		return normalizeInputActionKey(keyStr) == "alt+c"
	case KeyModeFunction:
		return strings.EqualFold(keyStr, "f8")
	default:
		return false
	}
}

func (dv *DiffViewModel) cycleKindFilter() {
	if dv == nil {
		return
	}
	dv.KindFilter = CycleDiffKindFilter(dv.KindFilter)
	dv.Selected = 0
	dv.ScrollTop = 0
	dv.DetailScroll = 0
	dv.FlashMsg = ""
}

func (dv *DiffViewModel) copySelectedPath() {
	if dv == nil {
		return
	}
	items := filterDiffItems(dv)
	if len(items) == 0 || dv.Selected < 0 || dv.Selected >= len(items) {
		return
	}
	path := items[dv.Selected].Path
	if err := CopyToClipboard(path); err != nil {
		dv.FlashMsg = fmt.Sprintf("Clipboard unavailable: %v", err)
		dv.FlashError = true
		return
	}
	dv.FlashMsg = "Copied path: " + escapeDiffControlChars(path)
	dv.FlashError = false
}

func (dv *DiffViewModel) copySelectedEntry() {
	if dv == nil {
		return
	}
	items := filterDiffItems(dv)
	if len(items) == 0 || dv.Selected < 0 || dv.Selected >= len(items) {
		return
	}
	sel := items[dv.Selected]
	payload := map[string]any{
		"path": sel.Path,
		"kind": sel.Kind,
	}
	if sel.HasBefore {
		payload["before"] = sel.Before
	}
	if sel.HasAfter {
		payload["after"] = sel.After
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return
	}
	if copyErr := CopyToClipboard(string(b)); copyErr != nil {
		dv.FlashMsg = fmt.Sprintf("Clipboard unavailable: %v", copyErr)
		dv.FlashError = true
		return
	}
	dv.FlashMsg = "Copied diff entry"
	dv.FlashError = false
}

func resolveDiffMenuKeyAction(keyStr string) VimAction {
	menu := CurrentMenuConfig()
	var item *MenuItem
	switch strings.ToLower(keyStr) {
	case "f1":
		item = &menu.F1
	case "f2":
		item = &menu.F2
	case "f3":
		item = &menu.F3
	case "f4":
		item = &menu.F4
	case "f5":
		item = &menu.F5
	case "f6":
		item = &menu.F6
	case "f7":
		item = &menu.F7
	case "f8":
		item = &menu.F8
	case "f9":
		item = &menu.F9
	case "f10":
		item = &menu.F10
	case "f11":
		item = &menu.F11
	case "f12":
		item = &menu.F12
	default:
		return VimActionNone
	}
	if item == nil || !item.Enabled {
		return VimActionNone
	}
	switch item.Action {
	case "copy":
		return VimActionCopy
	case "copy_value":
		return VimActionCopyValue
	case "search":
		return VimActionSearch
	case "filter":
		return VimActionFilter
	case "view_toggle":
		return VimActionToggleView
	case "split_toggle":
		return VimActionToggleSplit
	case "quit":
		return VimActionQuit
	case "help":
		return VimActionHelp
	default:
		return VimActionNone
	}
}

// handleDiffViewKey processes key events when ViewMode == "diff".
func (m *Model) handleDiffViewKey(keyStr string) (bool, tea.Model, tea.Cmd) {
	if m.ViewMode != "diff" || m.DiffViewState == nil || m.InputFocused {
		return false, m, nil
	}

	dv := m.DiffViewState

	// When the search/filter input panel is active, never swallow text keys.
	if m.AdvancedSearchActive {
		if m.ListPanelMode == ListPanelModeFilter && dv.Filter != m.AdvancedSearchQuery {
			dv.Filter = m.AdvancedSearchQuery
			dv.Selected = 0
			dv.ScrollTop = 0
			dv.DetailScroll = 0
		}
		items := filterDiffItems(dv)
		if len(items) == 0 {
			dv.Selected = 0
		} else if dv.Selected >= len(items) {
			dv.Selected = len(items) - 1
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
			dv.Selected = 0
			dv.ScrollTop = 0
			dv.DetailScroll = 0
			m.ListPanelMode = ""
			return true, m, nil
		case "enter":
			m.AdvancedSearchActive = false
			m.SearchInput.Blur()
			if m.ListPanelMode == ListPanelModeSearch {
				dv.SearchQuery = m.AdvancedSearchQuery
				dv.Selected = 0
				dv.ScrollTop = 0
				dv.DetailScroll = 0
			}
			m.ListPanelMode = ""
			return true, m, nil
		case "up":
			if dv.Selected > 0 {
				dv.Selected--
				dv.DetailScroll = 0
			}
			return true, m, nil
		case "down":
			if len(items) > 0 && dv.Selected < len(items)-1 {
				dv.Selected++
				dv.DetailScroll = 0
			}
			return true, m, nil
		case "ctrl+c":
			m.clearPendingCLIOutput()
			return true, m, tea.Quit
		default:
			return false, m, nil
		}
	}

	// Mode-safe change-kind filter toggle runs before empty-list checks so cycling
	// through a bucket with zero matches never traps the user.
	if m.isDiffCycleKey(keyStr) {
		dv.cycleKindFilter()
		return true, m, nil
	}

	items := filterDiffItems(dv)
	action := m.resolveViewAction(keyStr)
	if action == VimActionNone {
		action = resolveDiffMenuKeyAction(keyStr)
	}

	switch action { //nolint:exhaustive // unhandled actions fall through to esc/scroll checks
	case VimActionQuit:
		return true, m, menuActionQuit(m)
	case VimActionHelp:
		m.HelpVisible = !m.HelpVisible
		m.applyLayout(true)
		return true, m, nil
	case VimActionToggleView:
		return true, m, menuActionToggleView(m)
	case VimActionToggleSplit:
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
		m.AdvancedSearchQuery = dv.Filter
		m.SearchInput.SetValue(dv.Filter)
		m.SearchInput.SetCursor(len(dv.Filter))
		return true, m, m.SearchInput.Focus()
	case VimActionUp:
		if dv.Selected > 0 {
			dv.Selected--
			dv.DetailScroll = 0
		}
		return true, m, nil
	case VimActionDown:
		if len(items) > 0 && dv.Selected < len(items)-1 {
			dv.Selected++
			dv.DetailScroll = 0
		}
		return true, m, nil
	case VimActionTop:
		dv.Selected = 0
		dv.ScrollTop = 0
		dv.DetailScroll = 0
		return true, m, nil
	case VimActionBottom:
		if len(items) > 0 {
			dv.Selected = len(items) - 1
			dv.DetailScroll = 0
		}
		return true, m, nil
	case VimActionCopy:
		dv.copySelectedPath()
		return true, m, nil
	case VimActionCopyValue:
		dv.copySelectedEntry()
		return true, m, nil
	case VimActionBack, VimActionClearSearch:
		if dv.resetActiveFilters() {
			return true, m, nil
		}
		if action == VimActionBack && m.FormPreviewReturnState != nil {
			resModel, cmd := m.restoreFormFromPreview()
			return true, resModel, cmd
		}
		return true, m, nil
	case VimActionForward, VimActionEnter, VimActionNextMatch, VimActionPrevMatch:
		return true, m, nil
	}

	switch keyStr {
	case "pgdown", "ctrl+d":
		dv.DetailScroll += 3
		return true, m, nil
	case "pgup", "ctrl+u":
		if dv.DetailScroll >= 3 {
			dv.DetailScroll -= 3
		} else {
			dv.DetailScroll = 0
		}
		return true, m, nil
	case "esc":
		if dv.resetActiveFilters() {
			return true, m, nil
		}
		if m.FormPreviewReturnState != nil {
			resModel, cmd := m.restoreFormFromPreview()
			return true, resModel, cmd
		}
		return true, m, nil
	}

	return false, m, nil
}

func (dv *DiffViewModel) resetActiveFilters() bool {
	if dv == nil {
		return false
	}
	if dv.Filter != "" {
		dv.Filter = ""
		dv.Selected = 0
		dv.ScrollTop = 0
		dv.DetailScroll = 0
		return true
	}
	if dv.SearchQuery != "" {
		dv.SearchQuery = ""
		dv.Selected = 0
		dv.ScrollTop = 0
		dv.DetailScroll = 0
		return true
	}
	if dv.KindFilter != "" && dv.KindFilter != DiffKindFilterAll {
		dv.KindFilter = DiffKindFilterAll
		dv.Selected = 0
		dv.ScrollTop = 0
		dv.DetailScroll = 0
		return true
	}
	return false
}

// --- CustomView interface implementation ---

func (dv *DiffViewModel) Title() string {
	if dv == nil {
		return "Diff"
	}
	if dv.Config != nil && strings.TrimSpace(dv.Config.Title) != "" {
		return escapeDiffControlChars(strings.TrimSpace(dv.Config.Title))
	}
	if dv.Schema != nil && strings.TrimSpace(dv.Schema.CollectionTitle) != "" {
		if strings.TrimSpace(dv.Schema.Icon) != "" {
			return escapeDiffControlChars(strings.TrimSpace(dv.Schema.Icon) + " " + strings.TrimSpace(dv.Schema.CollectionTitle))
		}
		return escapeDiffControlChars(strings.TrimSpace(dv.Schema.CollectionTitle))
	}
	if dv.LeftRef != "" || dv.RightRef != "" {
		l := escapeDiffControlChars(dv.LeftRef)
		if l == "" {
			l = "(left)"
		}
		r := escapeDiffControlChars(dv.RightRef)
		if r == "" {
			r = "(right)"
		}
		return fmt.Sprintf("Diff: %s -> %s", l, r)
	}
	return "Diff"
}

func (dv *DiffViewModel) FooterBar() string {
	if dv == nil {
		return ""
	}
	fkeyStyle := lipgloss.NewStyle().Bold(true)
	if !dv.NoColor {
		fkeyStyle = fkeyStyle.Foreground(lipgloss.Color("15")).Background(lipgloss.Color("240"))
	} else {
		fkeyStyle = fkeyStyle.Foreground(lipgloss.Color("#000000")).Background(lipgloss.Color("#ffffff"))
	}

	kindLabel := dv.KindFilter
	if kindLabel == "" {
		kindLabel = DiffKindFilterAll
	}
	kindHint := "kind:" + kindLabel

	mode := dv.KeyMode
	if mode == "" {
		mode = DefaultKeyMode
	}

	var pairs [][2]string
	switch mode {
	case KeyModeVim:
		pairs = [][2]string{
			{"?", "help"},
			{"v", "view"},
			{"/", "search"},
			{"f", "filter"},
			{"c", kindHint},
			{"y", "copy"},
			{"q", "quit"},
		}
	case KeyModeEmacs:
		pairs = [][2]string{
			{"F1", "help"},
			{"M-v", "view"},
			{"C-s", "search"},
			{"C-l", "filter"},
			{"M-c", kindHint},
			{"M-w", "copy"},
			{"C-q", "quit"},
		}
	case KeyModeFunction:
		pairs = [][2]string{
			{"F1", "help"},
			{"F2", "view"},
			{"F3", "search"},
			{"F4", "filter"},
			{"F8", kindHint},
			{"F5", "copy"},
			{"F10", "quit"},
		}
	}

	parts := make([]string, 0, len(pairs)*2)
	for _, p := range pairs {
		parts = append(parts, fkeyStyle.Render(p[0]), p[1])
	}
	return strings.Join(parts, " ")
}

func (dv *DiffViewModel) HandlesSearch() bool { return true }
func (dv *DiffViewModel) Init() tea.Cmd       { return nil }
func (dv *DiffViewModel) SearchTitle() string { return "" }

func (dv *DiffViewModel) FlashMessage() (string, bool) {
	if dv == nil {
		return "", false
	}
	return dv.FlashMsg, dv.FlashError
}

func (dv *DiffViewModel) RowCount() (count int, selected int, label string) {
	if dv == nil {
		return 0, 0, "diff: 0/0"
	}
	items := filterDiffItems(dv)
	total := len(items)
	sel := 0
	if total > 0 {
		sel = dv.Selected + 1
		if sel < 1 {
			sel = 1
		}
		if sel > total {
			sel = total
		}
	}
	kindLabel := dv.KindFilter
	if kindLabel == "" {
		kindLabel = DiffKindFilterAll
	}
	suffix := ""
	if kindLabel != DiffKindFilterAll {
		suffix += " [" + kindLabel + "]"
	}
	if dv.SearchQuery != "" {
		suffix += " /" + dv.SearchQuery
	}
	if dv.Filter != "" {
		suffix += " f:" + dv.Filter
	}
	return total, sel, fmt.Sprintf("diff: %d/%d%s", sel, total, suffix)
}

func (dv *DiffViewModel) Update(_ tea.Msg) (CustomView, tea.Cmd) {
	return dv, nil
}

func (dv *DiffViewModel) Render(width, height int, noColor bool) string {
	if dv == nil {
		return "  No differences found."
	}
	dv.Width = width
	dv.Height = height
	dv.NoColor = noColor
	return renderDiffView(dv, noColor)
}

func renderDiffView(dv *DiffViewModel, noColor bool) string {
	outerWidth := dv.Width
	if outerWidth <= 0 {
		outerWidth = 80
	}
	innerW := outerWidth - 2
	if innerW < 10 {
		innerW = max(4, outerWidth)
	}
	availH := dv.Height
	if availH < 6 {
		availH = 6
	}

	th := CurrentTheme()
	styleAdded := lipgloss.NewStyle()
	styleMod := lipgloss.NewStyle()
	styleRem := lipgloss.NewStyle()
	styleUnch := lipgloss.NewStyle()
	styleKey := lipgloss.NewStyle()
	styleHeader := lipgloss.NewStyle().Bold(true)
	styleSep := lipgloss.NewStyle()
	styleSel := lipgloss.NewStyle().Bold(true)
	styleBadge := lipgloss.NewStyle().Bold(true)

	if !noColor {
		if th.StatusSuccess != nil {
			styleAdded = styleAdded.Foreground(th.StatusSuccess)
		}
		if th.StatusColor != nil {
			styleMod = styleMod.Foreground(th.StatusColor)
		}
		if th.StatusError != nil {
			styleRem = styleRem.Foreground(th.StatusError)
		}
		if th.FooterFG != nil {
			styleUnch = styleUnch.Foreground(th.FooterFG)
		}
		if th.KeyColor != nil {
			styleKey = styleKey.Foreground(th.KeyColor)
		}
		if th.HeaderFG != nil {
			styleHeader = styleHeader.Foreground(th.HeaderFG)
		}
		if th.SeparatorColor != nil {
			styleSep = styleSep.Foreground(th.SeparatorColor)
		}
		if th.SelectedFG != nil {
			styleSel = styleSel.Foreground(th.SelectedFG)
		}
		if th.SelectedBG != nil {
			styleSel = styleSel.Background(th.SelectedBG)
		}
		if th.HeaderFG != nil && th.HeaderBG != nil {
			styleBadge = styleBadge.Foreground(th.HeaderFG).Background(th.HeaderBG)
		}
	} else {
		styleSel = styleSel.Reverse(true)
	}

	renderStyled := func(st lipgloss.Style, s string) string {
		if noColor || s == "" {
			return s
		}
		return st.Render(s)
	}

	// 1. Summary & active kind filter status bar
	kindLabel := dv.KindFilter
	if kindLabel == "" {
		kindLabel = DiffKindFilterAll
	}
	sumParts := []string{
		renderStyled(styleAdded, fmt.Sprintf("+%d added", dv.AddedCount)),
		renderStyled(styleMod, fmt.Sprintf("~%d modified", dv.ModCount)),
		renderStyled(styleRem, fmt.Sprintf("-%d removed", dv.RemovedCount)),
	}
	if dv.UnchCount > 0 {
		sumParts = append(sumParts, renderStyled(styleUnch, fmt.Sprintf("=%d unchanged", dv.UnchCount)))
	}
	filterTag := fmt.Sprintf("[kind: %s]", kindLabel)
	if !noColor {
		filterTag = styleBadge.Render(" kind: " + kindLabel + " ")
	}
	summaryBar := " " + strings.Join(sumParts, "  ") + "  " + filterTag
	summaryBar = clampANSITextWidth(summaryBar, innerW)

	if len(dv.Items) == 0 {
		return strings.Join([]string{
			summaryBar,
			renderStyled(styleSep, strings.Repeat("─", innerW)),
			"  No differences found.",
		}, "\n")
	}

	items := filterDiffItems(dv)
	if len(items) == 0 {
		cycleHint := dv.cycleKeyLabel()
		return strings.Join([]string{
			summaryBar,
			renderStyled(styleSep, strings.Repeat("─", innerW)),
			fmt.Sprintf("  (no %q entries -- press %s to cycle filter or Esc to reset)", kindLabel, cycleHint),
		}, "\n")
	}

	if dv.Selected < 0 {
		dv.Selected = 0
	}
	if dv.Selected >= len(items) {
		dv.Selected = len(items) - 1
	}

	// Budget vertical lines between change list and comparison pane:
	// 1 line summaryBar + listH lines + 1 line divider + paneH lines <= availH
	remainingH := availH - 2
	if remainingH < 4 {
		remainingH = 4
	}
	listH := min(len(items), max(2, remainingH*2/5))
	if remainingH-listH < 3 && listH > 1 {
		listH = max(1, remainingH-3)
	}
	paneH := max(2, remainingH-listH)

	maxListScroll := max(0, len(items)-listH)
	if dv.ScrollTop > maxListScroll {
		dv.ScrollTop = maxListScroll
	}
	if dv.Selected < dv.ScrollTop {
		dv.ScrollTop = dv.Selected
	}
	if dv.ScrollTop < 0 {
		dv.ScrollTop = 0
	}
	if dv.Selected >= dv.ScrollTop+listH {
		dv.ScrollTop = dv.Selected - listH + 1
	}
	endIdx := min(len(items), dv.ScrollTop+listH)

	lines := make([]string, 0, availH)
	lines = append(lines, summaryBar)

	for i := dv.ScrollTop; i < endIdx; i++ {
		it := items[i]
		isSel := i == dv.Selected

		badgePlain, badgeStyle := diffBadge(it.Kind, styleAdded, styleMod, styleRem, styleUnch)
		prefix := "  "
		if isSel {
			prefix = "> "
		}

		safeGroup := escapeDiffControlChars(it.Group)
		safePath := escapeDiffControlChars(it.Path)
		groupPrefix := ""
		if safeGroup != "" && safeGroup != safePath && !strings.HasPrefix(safePath, safeGroup+".") && !strings.HasPrefix(safePath, safeGroup+"[") {
			groupPrefix = "[" + safeGroup + "] "
		}

		if isSel {
			plainRow := prefix + badgePlain + " " + groupPrefix + safePath
			plainRow = truncateString(plainRow, innerW)
			plainRow = padToWidth(plainRow, innerW)
			lines = append(lines, styleSel.Render(plainRow))
			continue
		}

		badgeRendered := renderStyled(badgeStyle, badgePlain)
		pathText := groupPrefix + safePath
		maxPathW := max(4, innerW-runewidth.StringWidth(prefix)-runewidth.StringWidth(badgePlain)-1)
		pathRendered := renderStyled(styleKey, truncateString(pathText, maxPathW))
		row := prefix + badgeRendered + " " + pathRendered
		lines = append(lines, clampANSITextWidth(row, innerW))
	}

	selItem := items[dv.Selected]
	selPath := escapeDiffControlChars(selItem.Path)
	selKind := escapeDiffControlChars(selItem.Kind)
	divLabel := fmt.Sprintf(" %s (%s) ", selPath, selKind)
	if selItem.Detail != "" {
		divLabel = fmt.Sprintf(" %s (%s: %s) ", selPath, selKind, escapeDiffControlChars(selItem.Detail))
	}
	divLabel = truncateString(divLabel, max(4, innerW-4))
	dashTotal := max(0, innerW-runewidth.StringWidth(divLabel))
	leftDash := min(2, dashTotal)
	rightDash := max(0, dashTotal-leftDash)
	divider := renderStyled(styleSep, strings.Repeat("─", leftDash)) +
		renderStyled(styleHeader, divLabel) +
		renderStyled(styleSep, strings.Repeat("─", rightDash))
	lines = append(lines, clampANSITextWidth(divider, innerW))

	threshold := DefaultDiffSplitWidthThreshold
	if dv.Config != nil && dv.Config.SplitWidthThreshold > 0 {
		threshold = dv.Config.SplitWidthThreshold
	}

	beforeLines := formatDiffEntryPaneLines(selItem, false)
	afterLines := formatDiffEntryPaneLines(selItem, true)

	if outerWidth >= threshold && innerW >= 15 {
		paneLines := renderSideBySidePane(
			beforeLines, afterLines,
			selItem.HasBefore, selItem.HasAfter,
			innerW, paneH, dv.DetailScroll,
			noColor, styleRem, styleAdded, styleUnch, styleSep,
		)
		lines = append(lines, paneLines...)
	} else {
		paneLines := renderStackedPane(
			beforeLines, afterLines,
			selItem.HasBefore, selItem.HasAfter,
			innerW, paneH, dv.DetailScroll,
			noColor, styleRem, styleAdded, styleUnch,
		)
		lines = append(lines, paneLines...)
	}

	return strings.Join(lines, "\n")
}

func (dv *DiffViewModel) cycleKeyLabel() string {
	mode := dv.KeyMode
	if mode == "" {
		mode = DefaultKeyMode
	}
	switch mode {
	case KeyModeVim:
		return "c"
	case KeyModeEmacs:
		return "Alt+c"
	case KeyModeFunction:
		return "F8"
	default:
		return "c"
	}
}

func diffBadge(kind string, added, mod, rem, unch lipgloss.Style) (string, lipgloss.Style) {
	switch kind {
	case DiffKindFilterAdded:
		return "[+]", added
	case DiffKindFilterRemoved:
		return "[-]", rem
	case DiffKindFilterModified:
		return "[~]", mod
	default:
		return "[=]", unch
	}
}

func renderSideBySidePane(
	beforeLines, afterLines []string,
	hasBefore, hasAfter bool,
	innerW, paneH, scroll int,
	noColor bool,
	styleRem, styleAdded, styleMuted, styleSep lipgloss.Style,
) []string {
	leftW := max(4, (innerW-3)/2)
	rightW := max(4, innerW-leftW-3)

	apply := func(st lipgloss.Style, s string) string {
		if noColor || s == "" {
			return s
		}
		return st.Render(s)
	}

	beforeHdr := padToWidth(truncateString("Before", leftW), leftW)
	afterHdr := padToWidth(truncateString("After", rightW), rightW)
	sepBar := apply(styleSep, " │ ")
	hdrLine := apply(styleRem.Bold(true), beforeHdr) + sepBar + apply(styleAdded.Bold(true), afterHdr)

	out := make([]string, 0, paneH)
	out = append(out, hdrLine)
	if paneH <= 1 {
		return out
	}

	if paneH >= 3 {
		ruleLine := apply(styleSep, strings.Repeat("─", leftW)+"─┼─"+strings.Repeat("─", rightW))
		out = append(out, ruleLine)
	}

	bodyRows := paneH - len(out)
	maxContent := max(len(beforeLines), len(afterLines))
	start := 0
	if scroll > 0 && maxContent > bodyRows {
		start = min(scroll, maxContent-bodyRows)
	}

	leftValStyle := styleRem
	if !hasBefore {
		leftValStyle = styleMuted
	}
	rightValStyle := styleAdded
	if !hasAfter {
		rightValStyle = styleMuted
	}

	for row := range bodyRows {
		idx := start + row
		lText := ""
		if idx < len(beforeLines) {
			lText = beforeLines[idx]
		}
		rText := ""
		if idx < len(afterLines) {
			rText = afterLines[idx]
		}
		lCell := padToWidth(truncateString(lText, leftW), leftW)
		rCell := padToWidth(truncateString(rText, rightW), rightW)
		out = append(out, apply(leftValStyle, lCell)+sepBar+apply(rightValStyle, rCell))
	}

	return out
}

func renderStackedPane(
	beforeLines, afterLines []string,
	hasBefore, hasAfter bool,
	innerW, paneH, scroll int,
	noColor bool,
	styleRem, styleAdded, styleMuted lipgloss.Style,
) []string {
	apply := func(st lipgloss.Style, s string) string {
		if noColor || s == "" {
			return s
		}
		return st.Render(s)
	}

	valW := max(2, innerW-2)
	beforeBudget := max(1, (paneH-2)/2)
	afterBudget := max(1, paneH-2-beforeBudget)

	leftValStyle := styleRem
	if !hasBefore {
		leftValStyle = styleMuted
	}
	rightValStyle := styleAdded
	if !hasAfter {
		rightValStyle = styleMuted
	}

	sliceWithScroll := func(src []string, limit int) []string {
		if len(src) == 0 {
			return []string{""}
		}
		s := 0
		if scroll > 0 && len(src) > limit {
			s = min(scroll, len(src)-limit)
		}
		end := min(len(src), s+limit)
		return src[s:end]
	}

	out := make([]string, 0, paneH)
	out = append(out, apply(styleRem.Bold(true), truncateString("Before:", innerW)))
	for _, l := range sliceWithScroll(beforeLines, beforeBudget) {
		if len(out) >= paneH-1 {
			break
		}
		out = append(out, "  "+apply(leftValStyle, truncateString(l, valW)))
	}

	if len(out) < paneH {
		out = append(out, apply(styleAdded.Bold(true), truncateString("After:", innerW)))
	}
	for _, l := range sliceWithScroll(afterLines, afterBudget) {
		if len(out) >= paneH {
			break
		}
		out = append(out, "  "+apply(rightValStyle, truncateString(l, valW)))
	}

	return out
}

func formatDiffEntryPaneLines(item DiffViewItem, isAfter bool) []string {
	val := item.Before
	present := item.HasBefore
	if isAfter {
		val = item.After
		present = item.HasAfter
	}
	if !present {
		return []string{"(none)"}
	}
	if val == nil {
		fallback := ""
		trimmedDetail := strings.TrimSpace(item.Detail)
		switch item.Kind {
		case DiffKindFilterAdded:
			if trimmedDetail != "" {
				fallback = trimmedDetail
			} else {
				fallback = "(added)"
			}
		case DiffKindFilterRemoved:
			if trimmedDetail != "" {
				fallback = trimmedDetail
			} else {
				fallback = "(removed)"
			}
		default:
			if isAfter && trimmedDetail != "" {
				fallback = trimmedDetail
			} else {
				fallback = "(none)"
			}
		}
		norm := strings.ReplaceAll(strings.ReplaceAll(fallback, "\r\n", "\n"), "\r", "\n")
		rawLines := strings.Split(norm, "\n")
		for i, l := range rawLines {
			rawLines[i] = escapeDiffControlChars(l)
		}
		return rawLines
	}
	return formatDiffPaneLines(val, present)
}

func formatDiffPaneLines(val any, present bool) []string {
	if !present || val == nil {
		return []string{"(none)"}
	}
	switch v := val.(type) {
	case string:
		norm := strings.ReplaceAll(strings.ReplaceAll(v, "\r\n", "\n"), "\r", "\n")
		if strings.Contains(norm, "\n") {
			rawLines := strings.Split(norm, "\n")
			for i, l := range rawLines {
				rawLines[i] = escapeDiffControlChars(l)
			}
			return rawLines
		}
		return []string{strconv.Quote(norm)}
	case bool:
		return []string{strconv.FormatBool(v)}
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return []string{fmt.Sprint(v)}
	default:
		var buf bytes.Buffer
		enc := yaml.NewEncoder(&buf)
		enc.SetIndent(2)
		if err := enc.Encode(val); err == nil {
			_ = enc.Close()
			trimmed := strings.TrimRight(buf.String(), "\n")
			if trimmed == "" {
				return []string{"{}"}
			}
			rawLines := strings.Split(trimmed, "\n")
			for i, l := range rawLines {
				rawLines[i] = escapeDiffControlChars(l)
			}
			return rawLines
		}
		if b, err := json.MarshalIndent(val, "", "  "); err == nil {
			rawLines := strings.Split(string(b), "\n")
			for i, l := range rawLines {
				rawLines[i] = escapeDiffControlChars(l)
			}
			return rawLines
		}
		return []string{escapeDiffControlChars(fmt.Sprint(val))}
	}
}

func escapeDiffControlChars(s string) string {
	return formatter.EscapeControlChars(s)
}
