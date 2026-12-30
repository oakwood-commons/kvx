package ui

import (
	"fmt"
	"maps"
	"reflect"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	runewidth "github.com/mattn/go-runewidth"

	"github.com/oakwood-commons/kvx/internal/formatter"
)

// DetailRenderConfig holds explicit theme, color, and column-hint settings so
// detail section renderers never mutate or race on process-global state.
// Positive MaxCollectionItems / MaxTextLines bound collection and text work for
// split-pane previews; zero leaves full-screen detail views and static cards unlimited.
type DetailRenderConfig struct {
	Theme              Theme
	NoColor            bool
	ColumnHints        map[string]formatter.ColumnHint
	MaxCollectionItems int
	MaxTextLines       int
	EscapeControls     bool
	SchemaFilter       string
	SchemaSearchQuery  string
	SchemaCollapsed    map[string]bool
}

func renderDetailTruncatedNotice(remaining int, noun string, cfg DetailRenderConfig) string {
	msg := fmt.Sprintf("... (%d more %s)", remaining, noun)
	if cfg.NoColor {
		return msg
	}
	if cfg.Theme.DebugColor != nil {
		return lipgloss.NewStyle().Foreground(cfg.Theme.DebugColor).Render(msg)
	}
	return msg
}

func clampPreviewBytes(s string) (string, int) {
	if len(s) <= maxDecodePreviewBytes {
		return s, 0
	}
	cut := maxDecodePreviewBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], len(s) - cut
}

// StaticCardOptions configures unclipped static detail-card rendering.
type StaticCardOptions struct {
	Width       int
	NoColor     bool
	Bordered    bool
	AppName     string
	FooterHint  string
	Theme       *Theme
	ColumnHints map[string]formatter.ColumnHint
}

// detailNavTarget represents a selectable, drillable target within an
// interactive detail view.
type detailNavTarget struct {
	Label     string
	RelPath   string // Relative CEL path from DetailViewModel.Object
	Node      any    // Underlying child value to drill into or copy
	LineStart int    // Inclusive 0-based line index in flattened rendered lines
	LineEnd   int    // Inclusive 0-based line index in flattened rendered lines
}

// DetailViewModel holds state for the sectioned detail rendering of a single object.
type DetailViewModel struct {
	Object          map[string]interface{} // The object being displayed
	Schema          *DisplaySchema         // Schema used to build sections
	Sections        []renderedSection      // Pre-computed rendered sections
	Targets         []detailNavTarget      // Flattened selectable targets with absolute line indices
	SelectedTarget  int                    // Currently highlighted target index
	HideCursor      bool                   // Suppress selection cursor gutter (used by static renderers)
	TitleText       string                 // Header title (from TitleField)
	ScrollTop       int                    // First visible line
	Width           int                    // Available width
	Height          int                    // Available height
	Filter          string                 // Active real-time filter for schema sections
	SearchQuery     string                 // Committed search query for schema sections
	CollapsedPaths  map[string]bool        // Folded schema property paths in interactive mode
	FlashMsg        string                 // Transient flash feedback (e.g. clipboard copy)
	FlashIsError    bool                   // Whether FlashMsg represents an error
	renderedWidth   int                    // Cached contentWidth used for Sections
	renderedNoColor bool                   // Whether Sections were rendered with NoColor
	renderedFilter  string                 // Cached filter token used for Sections
	renderedFoldRev int                    // Cached fold revision used for Sections
	foldRev         int
}

// renderedSection is a pre-computed section of the detail view.
type renderedSection struct {
	Title   string            // Section heading (may be empty)
	Lines   []string          // Rendered lines
	Layout  string            // Layout type for reference
	Targets []detailNavTarget // Targets with LineStart/LineEnd relative to Lines
}

// BuildDetailView creates a DetailViewModel from an object using the display schema.
// This is the public entry point for library consumers (pkg/tui).
func BuildDetailView(node interface{}, schema *DisplaySchema, width, height int) *DetailViewModel {
	return buildDetailViewModel(node, schema, width, height)
}

// buildDetailViewModel creates a DetailViewModel from an object using the display schema.
func buildDetailViewModel(node interface{}, schema *DisplaySchema, width, height int) *DetailViewModel {
	cfg := DetailRenderConfig{
		Theme:   CurrentTheme(),
		NoColor: false,
	}
	if schema != nil && len(schema.ColumnHints) > 0 {
		cfg.ColumnHints = schema.ColumnHints
	}
	return buildDetailViewModelWithConfig(node, schema, width, height, cfg)
}

func buildDetailViewModelWithConfig(node interface{}, schema *DisplaySchema, width, height int, cfg DetailRenderConfig) *DetailViewModel {
	obj, ok := coerceDetailMap(node)
	if !ok || schema == nil || schema.Detail == nil {
		return nil
	}

	contentWidth := width - 4
	if contentWidth < 10 {
		contentWidth = 10
	}

	titleText, sections := buildDetailSections(obj, schema, contentWidth, cfg)

	return &DetailViewModel{
		Object:          obj,
		Schema:          schema,
		Sections:        sections,
		Targets:         flattenDetailTargets(sections),
		TitleText:       titleText,
		Width:           width,
		Height:          height,
		renderedWidth:   contentWidth,
		renderedNoColor: cfg.NoColor,
	}
}

func detailFieldRelPath(key string) string {
	if isValidCELIdentifier(key) {
		return key
	}
	return celBracketExpr(key)
}

func joinDetailRelPath(parent, child string) string {
	if parent == "" {
		return child
	}
	if child == "" {
		return parent
	}
	if strings.HasPrefix(child, "[") {
		return parent + child
	}
	return parent + "." + child
}

func appendDetailRelPath(basePath, relPath string) string {
	rel := strings.TrimSpace(relPath)
	if rel == "" {
		return normalizePathForModel(basePath)
	}
	base := normalizePathForModel(basePath)
	if base == "" {
		base = "_"
	}
	if strings.HasPrefix(rel, "[") {
		return normalizePathForModel(base + rel)
	}
	return normalizePathForModel(base + "." + rel)
}

func isDrillableDetailValue(v any) bool {
	if v == nil {
		return false
	}
	switch val := v.(type) {
	case []byte:
		return false
	case map[string]any:
		return val != nil
	case []any:
		return val != nil
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() { //nolint:exhaustive // only composite collections are drillable
	case reflect.Map:
		return !rv.IsNil() && rv.Type().Key().Kind() == reflect.String
	case reflect.Slice:
		return !rv.IsNil()
	case reflect.Array:
		return true
	default:
		return false
	}
}

func normalizeDetailDrillNode(v any) any {
	if v == nil {
		return nil
	}
	switch val := v.(type) {
	case map[string]any, []any:
		return val
	}
	if m, ok := coerceDetailMap(v); ok {
		return m
	}
	rv := reflect.ValueOf(v)
	if rv.IsValid() && (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array) {
		out := make([]any, rv.Len())
		for i := range rv.Len() {
			elem := rv.Index(i).Interface()
			if em, ok := coerceDetailMap(elem); ok {
				out[i] = em
			} else {
				out[i] = elem
			}
		}
		return out
	}
	return v
}

// detailSchemaMatchesObject reports whether obj contains at least one field
// referenced by detail.TitleField or detail.Sections. When drilling beneath a
// detail card, matching child objects stay in detail view while arbitrary
// nested maps fall back to the generic explorer view.
func detailSchemaMatchesObject(obj map[string]any, detail *DetailDisplayConfig) bool {
	if obj == nil || detail == nil {
		return false
	}
	if detail.TitleField != "" {
		if _, ok := obj[detail.TitleField]; ok {
			return true
		}
	}
	for _, sec := range detail.Sections {
		for _, f := range sec.Fields {
			if _, ok := obj[f]; ok {
				return true
			}
		}
	}
	return false
}

func flattenDetailTargets(sections []renderedSection) []detailNavTarget {
	var out []detailNavTarget
	lineIdx := 0
	for _, sec := range sections {
		lineIdx++ // leading blank separator line emitted by renderDetailView
		if sec.Title != "" {
			lineIdx++ // section heading line
		}
		for _, t := range sec.Targets {
			t.LineStart += lineIdx
			t.LineEnd += lineIdx
			out = append(out, t)
		}
		lineIdx += len(sec.Lines)
	}
	return out
}

func truncatePlain(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= maxW {
		return s
	}
	if maxW <= 3 {
		return runewidth.Truncate(s, maxW, "")
	}
	return runewidth.Truncate(s, maxW, "...")
}

func coerceDetailMap(node any) (map[string]any, bool) {
	if node == nil {
		return nil, false
	}
	if m, ok := node.(map[string]any); ok {
		return m, true
	}
	rv := reflect.ValueOf(node)
	if rv.Kind() != reflect.Map || rv.Type().Key().Kind() != reflect.String {
		return nil, false
	}
	out := make(map[string]any, rv.Len())
	for _, k := range rv.MapKeys() {
		out[k.String()] = rv.MapIndex(k).Interface()
	}
	return out, true
}

func buildDetailSections(obj map[string]any, schema *DisplaySchema, contentWidth int, cfg DetailRenderConfig) (string, []renderedSection) {
	hiddenSet := make(map[string]bool, len(schema.Detail.HiddenFields))
	for _, h := range schema.Detail.HiddenFields {
		hiddenSet[h] = true
	}
	for name, hint := range cfg.ColumnHints {
		if hint.Hidden {
			hiddenSet[name] = true
		}
	}
	if len(schema.Detail.HiddenFields) > 0 {
		mergedHints := maps.Clone(cfg.ColumnHints)
		if mergedHints == nil {
			mergedHints = make(map[string]formatter.ColumnHint)
		}
		for _, h := range schema.Detail.HiddenFields {
			hint := mergedHints[h]
			hint.Hidden = true
			mergedHints[h] = hint
		}
		cfg.ColumnHints = mergedHints
	}

	var titleText string
	if schema.Detail.TitleField != "" {
		if !hiddenSet[schema.Detail.TitleField] {
			titleText = formatter.Stringify(obj[schema.Detail.TitleField])
			if cfg.EscapeControls {
				titleText = escapeDiffControlChars(titleText)
			}
		}
		hiddenSet[schema.Detail.TitleField] = true
	}

	covered := make(map[string]bool)
	for _, s := range schema.Detail.Sections {
		for _, f := range s.Fields {
			covered[f] = true
		}
	}

	var sections []renderedSection
	for _, s := range schema.Detail.Sections {
		rs := renderDetailSectionWith(obj, s, contentWidth, hiddenSet, cfg)
		if len(rs.Lines) > 0 {
			sections = append(sections, rs)
		}
	}

	otherKeys := collectObjectKeys(obj, nil)
	var otherFields []string
	for _, k := range otherKeys {
		if !covered[k] && !hiddenSet[k] {
			otherFields = append(otherFields, k)
		}
	}
	if len(otherFields) > 0 {
		other := DetailSection{
			Fields: otherFields,
			Layout: DisplayLayoutTable,
		}
		rs := renderDetailSectionWith(obj, other, contentWidth, hiddenSet, cfg)
		if len(rs.Lines) > 0 {
			sections = append(sections, rs)
		}
	}

	return titleText, sections
}

// RenderDetailCard renders a single object using an x-kvx-detail schema into an
// unclipped, width-wrapped card string without interactive TUI viewport slicing
// or hotkey chrome. When opts.NoColor is true, zero ANSI escape sequences are emitted.
func RenderDetailCard(node any, schema *DisplaySchema, opts StaticCardOptions) string {
	obj, ok := coerceDetailMap(node)
	if !ok || schema == nil || schema.Detail == nil {
		return ""
	}

	th := CurrentTheme()
	if opts.Theme != nil {
		th = *opts.Theme
	}

	var mergedHints map[string]formatter.ColumnHint
	if len(schema.ColumnHints) > 0 || len(opts.ColumnHints) > 0 {
		mergedHints = make(map[string]formatter.ColumnHint, len(schema.ColumnHints))
		maps.Copy(mergedHints, schema.ColumnHints)
		maps.Copy(mergedHints, opts.ColumnHints)
	}

	width := opts.Width
	if width <= 0 {
		width = 80
	}

	contentWidth := width
	if opts.Bordered {
		if width < 6 {
			width = 6
		}
		contentWidth = width - 4
	}
	if contentWidth < 1 {
		contentWidth = 1
	}

	cfg := DetailRenderConfig{
		Theme:          th,
		NoColor:        opts.NoColor,
		ColumnHints:    mergedHints,
		EscapeControls: true,
	}

	titleText, sections := buildDetailSections(obj, schema, contentWidth, cfg)
	if titleText == "" && len(sections) == 0 && strings.TrimSpace(opts.FooterHint) == "" {
		return ""
	}

	headerTitle := formatDetailTitle(titleText, schema)

	if opts.Bordered {
		return renderBorderedStaticCard(headerTitle, sections, width, opts, th)
	}
	return renderBorderlessStaticCard(headerTitle, sections, contentWidth, opts, th)
}

func renderBorderlessStaticCard(headerTitle string, sections []renderedSection, contentWidth int, opts StaticCardOptions, th Theme) string {
	var lines []string

	if headerTitle != "" {
		wrappedTitle := strings.Split(wrapPlainWithHardBreak(headerTitle, contentWidth), "\n")
		maxTitleW := 0
		titleStyle := lipgloss.NewStyle().Bold(true)
		if !opts.NoColor && th.HeaderFG != nil {
			titleStyle = titleStyle.Foreground(th.HeaderFG)
		}
		for _, tl := range wrappedTitle {
			if w := runewidth.StringWidth(tl); w > maxTitleW {
				maxTitleW = w
			}
			if opts.NoColor {
				lines = append(lines, tl)
			} else {
				lines = append(lines, titleStyle.Render(tl))
			}
		}
		ruleLen := maxTitleW
		if ruleLen < 20 {
			ruleLen = 20
		}
		if ruleLen > contentWidth {
			ruleLen = contentWidth
		}
		rule := strings.Repeat("─", ruleLen)
		if !opts.NoColor && th.SeparatorColor != nil {
			rule = lipgloss.NewStyle().Foreground(th.SeparatorColor).Render(rule)
		}
		lines = append(lines, rule)
	}

	for _, sec := range sections {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		if sec.Title != "" {
			secStyle := lipgloss.NewStyle().Bold(true)
			if !opts.NoColor && th.StatusColor != nil {
				secStyle = secStyle.Foreground(th.StatusColor)
			}
			for _, stl := range strings.Split(wrapPlainWithHardBreak(sec.Title, contentWidth), "\n") {
				if opts.NoColor {
					lines = append(lines, stl)
				} else {
					lines = append(lines, secStyle.Render(stl))
				}
			}
		}
		for _, sl := range sec.Lines {
			if lipgloss.Width(sl) > contentWidth {
				sl = clampANSITextWidth(sl, contentWidth)
			}
			lines = append(lines, sl)
		}
	}

	if strings.TrimSpace(opts.FooterHint) != "" {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		hintText := wrapPlainWithHardBreak(opts.FooterHint, contentWidth)
		footerStyle := lipgloss.NewStyle()
		if !opts.NoColor && th.FooterFG != nil {
			footerStyle = footerStyle.Foreground(th.FooterFG)
		}
		for _, hl := range strings.Split(hintText, "\n") {
			if opts.NoColor {
				lines = append(lines, hl)
			} else {
				lines = append(lines, footerStyle.Render(hl))
			}
		}
	}

	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

func renderBorderedStaticCard(headerTitle string, sections []renderedSection, width int, opts StaticCardOptions, th Theme) string {
	title := headerTitle
	if title == "" {
		title = opts.AppName
	}
	if title == "" {
		title = "kvx"
	}

	cardWidth := width
	if cardWidth < 6 {
		cardWidth = 6
	}
	innerWidth := cardWidth - 4
	if innerWidth < 1 {
		innerWidth = 1
	}

	var bodyLines []string
	for i, sec := range sections {
		if i > 0 {
			bodyLines = append(bodyLines, "")
		}
		if sec.Title != "" {
			secStyle := lipgloss.NewStyle().Bold(true)
			if !opts.NoColor && th.StatusColor != nil {
				secStyle = secStyle.Foreground(th.StatusColor)
			}
			for _, stl := range strings.Split(wrapPlainWithHardBreak(sec.Title, innerWidth), "\n") {
				if opts.NoColor {
					bodyLines = append(bodyLines, stl)
				} else {
					bodyLines = append(bodyLines, secStyle.Render(stl))
				}
			}
		}
		bodyLines = append(bodyLines, sec.Lines...)
	}

	borderChar := "─"
	availTop := cardWidth - 4
	titleW := runewidth.StringWidth(title)
	if titleW > availTop {
		title = truncatePlain(title, availTop)
		titleW = runewidth.StringWidth(title)
	}
	leftDashes := (availTop - titleW) / 2
	rightDashes := availTop - titleW - leftDashes
	if leftDashes < 0 {
		leftDashes = 0
	}
	if rightDashes < 0 {
		rightDashes = 0
	}

	var topBorder string
	if opts.NoColor {
		topBorder = fmt.Sprintf("╭%s %s %s╮", strings.Repeat(borderChar, leftDashes), title, strings.Repeat(borderChar, rightDashes))
	} else {
		borderStyle := lipgloss.NewStyle()
		if th.SeparatorColor != nil {
			borderStyle = borderStyle.Foreground(th.SeparatorColor)
		}
		titleStyle := lipgloss.NewStyle().Bold(true)
		if th.HeaderFG != nil {
			titleStyle = titleStyle.Foreground(th.HeaderFG)
		}
		topBorder = borderStyle.Render("╭"+strings.Repeat(borderChar, leftDashes)+" ") +
			titleStyle.Render(title) +
			borderStyle.Render(" "+strings.Repeat(borderChar, rightDashes)+"╮")
	}

	var bottomBorder string
	if strings.TrimSpace(opts.FooterHint) != "" {
		hint := opts.FooterHint
		maxHintW := cardWidth - 4
		if runewidth.StringWidth(hint) > maxHintW {
			hint = truncatePlain(hint, maxHintW)
		}
		hintWithSpace := " " + hint + " "
		dashes := cardWidth - runewidth.StringWidth(hintWithSpace) - 2
		if dashes < 0 {
			dashes = 0
		}
		if opts.NoColor {
			bottomBorder = fmt.Sprintf("╰%s%s╯", hintWithSpace, strings.Repeat(borderChar, dashes))
		} else {
			borderStyle := lipgloss.NewStyle()
			if th.SeparatorColor != nil {
				borderStyle = borderStyle.Foreground(th.SeparatorColor)
			}
			hintStyle := lipgloss.NewStyle()
			if th.FooterFG != nil {
				hintStyle = hintStyle.Foreground(th.FooterFG)
			}
			bottomBorder = borderStyle.Render("╰") + hintStyle.Render(hintWithSpace) + borderStyle.Render(strings.Repeat(borderChar, dashes)+"╯")
		}
	} else {
		rawBottom := "╰" + strings.Repeat(borderChar, cardWidth-2) + "╯"
		if !opts.NoColor && th.SeparatorColor != nil {
			bottomBorder = lipgloss.NewStyle().Foreground(th.SeparatorColor).Render(rawBottom)
		} else {
			bottomBorder = rawBottom
		}
	}

	var out strings.Builder
	out.WriteString(topBorder)
	out.WriteString("\n")

	leftSide := "│ "
	rightSide := " │"
	if !opts.NoColor && th.SeparatorColor != nil {
		bStyle := lipgloss.NewStyle().Foreground(th.SeparatorColor)
		leftSide = bStyle.Render("│") + " "
		rightSide = " " + bStyle.Render("│")
	}

	for _, line := range bodyLines {
		visW := lipgloss.Width(line)
		if visW > innerWidth {
			line = clampANSITextWidth(line, innerWidth)
			visW = lipgloss.Width(line)
		}
		pad := innerWidth - visW
		if pad < 0 {
			pad = 0
		}
		out.WriteString(leftSide)
		out.WriteString(line)
		out.WriteString(strings.Repeat(" ", pad))
		out.WriteString(rightSide)
		out.WriteString("\n")
	}

	out.WriteString(bottomBorder)
	out.WriteString("\n")
	return out.String()
}

func renderDetailSectionWith(obj map[string]interface{}, section DetailSection, width int, hidden map[string]bool, cfg DetailRenderConfig) renderedSection {
	secTitle := section.Title
	if cfg.EscapeControls && secTitle != "" {
		secTitle = escapeDiffControlChars(secTitle)
	}
	rs := renderedSection{
		Title:  secTitle,
		Layout: section.Layout,
	}

	layout := section.Layout
	if layout == "" {
		layout = DisplayLayoutTable
	}

	switch layout {
	case DisplayLayoutInline:
		rs.Lines = renderInlineSectionWith(obj, section.Fields, width, hidden, cfg)
	case DisplayLayoutParagraph:
		rs.Lines = renderParagraphSectionWith(obj, section.Fields, width, hidden, cfg)
	case DisplayLayoutTags:
		rs.Lines = renderTagsSectionWith(obj, section.Fields, width, hidden, cfg)
	case DisplayLayoutCode:
		rs.Lines = renderCodeSectionWith(obj, section.Fields, width, hidden, cfg)
	case DisplayLayoutSchema:
		rs.Lines, rs.Targets = renderSchemaSectionWith(obj, section.Fields, width, hidden, section.ColumnOrder, cfg, cfg.SchemaCollapsed, "", cfg.SchemaSearchQuery, cfg.SchemaFilter)
	default: // table
		rs.Lines, rs.Targets = renderTableSectionLinesWith(obj, section.Fields, width, hidden, section.ColumnOrder, section.Title, strings.TrimSpace(section.Title) != "", cfg)
	}

	return rs
}

// renderInlineSection renders fields as "value1 · value2 · value3".
func renderInlineSection(obj map[string]interface{}, fields []string, width int, hidden map[string]bool) []string {
	return renderInlineSectionWith(obj, fields, width, hidden, DetailRenderConfig{Theme: CurrentTheme()})
}

func boundInlinePreviewValue(v any, maxItems int, depth int) (any, int) {
	if v == nil || maxItems <= 0 {
		return v, 0
	}
	if depth > 4 {
		return "...", 0
	}
	switch val := v.(type) {
	case string:
		if len(val) > maxDecodePreviewBytes {
			trimmed, _ := clampPreviewBytes(val)
			return trimmed, 0
		}
		return val, 0
	case []interface{}:
		extra := 0
		limit := len(val)
		if limit > maxItems {
			extra += limit - maxItems
			limit = maxItems
		}
		out := make([]interface{}, limit)
		for i := range limit {
			elem, subExtra := boundInlinePreviewValue(val[i], maxItems, depth+1)
			out[i] = elem
			extra += subExtra
		}
		return out, extra
	default:
		if m, isMap := coerceDetailMap(v); isMap {
			extra := 0
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			limit := len(keys)
			if limit > maxItems {
				extra += limit - maxItems
				limit = maxItems
			}
			out := make(map[string]interface{}, limit)
			for _, k := range keys[:limit] {
				elem, subExtra := boundInlinePreviewValue(m[k], maxItems, depth+1)
				out[k] = elem
				extra += subExtra
			}
			return out, extra
		}
		rv := reflect.ValueOf(v)
		if rv.IsValid() && (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array) {
			extra := 0
			limit := rv.Len()
			if limit > maxItems {
				extra += limit - maxItems
				limit = maxItems
			}
			out := make([]interface{}, limit)
			for i := range limit {
				elem, subExtra := boundInlinePreviewValue(rv.Index(i).Interface(), maxItems, depth+1)
				out[i] = elem
				extra += subExtra
			}
			return out, extra
		}
		if rv.IsValid() && rv.Kind() == reflect.String && rv.Len() > maxDecodePreviewBytes {
			trimmed, _ := clampPreviewBytes(rv.String())
			return trimmed, 0
		}
		return v, 0
	}
}

func renderInlineSectionWith(obj map[string]interface{}, fields []string, width int, hidden map[string]bool, cfg DetailRenderConfig) []string {
	type inlinePart struct {
		raw       string
		formatted string
		hint      formatter.ColumnHint
	}

	var parts []inlinePart
	extraItems := 0
	for _, f := range fields {
		if hidden[f] {
			continue
		}
		v := obj[f]
		if v == nil {
			continue
		}
		if cfg.MaxCollectionItems > 0 && len(parts) >= cfg.MaxCollectionItems {
			extraItems++
			continue
		}
		if cfg.MaxCollectionItems > 0 {
			bounded, trimmedCount := boundInlinePreviewValue(v, cfg.MaxCollectionItems, 0)
			v = bounded
			extraItems += trimmedCount
		} else if cfg.MaxTextLines > 0 {
			if str, ok := v.(string); ok && len(str) > maxDecodePreviewBytes {
				trimmed, _ := clampPreviewBytes(str)
				v = trimmed
			}
		}
		raw := formatter.Stringify(v)
		if raw == "" {
			continue
		}
		hint := cfg.ColumnHints[f]
		formatted := raw
		if hint.Format != "" {
			formatted = formatter.FormatSemanticValue(raw, hint, cfg.NoColor)
		}
		if cfg.EscapeControls {
			formatted = escapeDiffControlChars(formatted)
		}
		parts = append(parts, inlinePart{raw: raw, formatted: formatted, hint: hint})
	}
	if len(parts) == 0 {
		return nil
	}

	plainParts := make([]string, len(parts))
	for i, p := range parts {
		plainParts[i] = p.formatted
	}
	plainLine := strings.Join(plainParts, " · ")

	var out []string
	if cfg.NoColor {
		if runewidth.StringWidth(plainLine) > width {
			if width <= 3 {
				plainLine = runewidth.Truncate(plainLine, width, "")
			} else {
				plainLine = runewidth.Truncate(plainLine, width-3, "") + "..."
			}
		}
		out = []string{plainLine}
	} else {
		styles := formatter.StylesFromColors(TableColorsFromTheme(cfg.Theme))
		styledParts := make([]string, len(parts))
		for i, p := range parts {
			if p.hint.Format != "" {
				styledParts[i] = formatter.StyleSemanticCell(p.formatted, p.raw, p.hint, false, styles)
			} else {
				styledParts[i] = styles.Value.Render(p.formatted)
			}
		}
		sep := styles.Separator.Render(" · ")
		line := strings.Join(styledParts, sep)
		if runewidth.StringWidth(plainLine) > width {
			line = clampANSITextWidth(line, width)
		}
		out = []string{line}
	}
	if extraItems > 0 {
		out = append(out, renderDetailTruncatedNotice(extraItems, "items", cfg))
	}
	return out
}

// renderParagraphSection renders fields as wrapped text paragraphs.
func renderParagraphSection(obj map[string]interface{}, fields []string, width int, hidden map[string]bool) []string {
	return renderParagraphSectionWith(obj, fields, width, hidden, DetailRenderConfig{Theme: CurrentTheme(), NoColor: true})
}

func stringifyParagraphValue(v any) string {
	if v == nil {
		return ""
	}
	var s string
	if str, ok := v.(string); ok {
		s = str
	} else if rv := reflect.ValueOf(v); rv.Kind() == reflect.String {
		s = rv.String()
	} else {
		return formatter.StringifyPreserveNewlines(v)
	}
	if !strings.ContainsRune(s, '`') {
		return formatter.StringifyPreserveNewlines(s)
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	var b strings.Builder
	for _, sp := range parseInlineCodeSpans(s) {
		if sp.isCode {
			b.WriteByte('`')
			b.WriteString(sp.text)
			b.WriteByte('`')
		} else {
			b.WriteString(formatter.StringifyPreserveNewlines(sp.text))
		}
	}
	return b.String()
}

func renderParagraphSectionWith(obj map[string]interface{}, fields []string, width int, hidden map[string]bool, cfg DetailRenderConfig) []string {
	var lines []string
	extraLines := 0
	byteTruncated := 0
	for _, f := range fields {
		if hidden[f] {
			continue
		}
		v := obj[f]
		if v == nil {
			continue
		}
		if cfg.MaxTextLines > 0 {
			if str, ok := v.(string); ok {
				trimmed, cutBytes := clampPreviewBytes(str)
				byteTruncated += cutBytes
				v = trimmed
			} else if rv := reflect.ValueOf(v); rv.Kind() == reflect.String {
				trimmed, cutBytes := clampPreviewBytes(rv.String())
				byteTruncated += cutBytes
				v = trimmed
			}
		}
		text := stringifyParagraphValue(v)
		if text == "" {
			continue
		}
		paragraphs := strings.Split(text, "\n")
		for pIdx, paragraph := range paragraphs {
			if cfg.MaxTextLines > 0 && len(lines) >= cfg.MaxTextLines {
				extraLines += len(paragraphs) - pIdx
				break
			}
			if cfg.EscapeControls {
				paragraph = formatter.EscapeControlCharsPreserveNewlineTab(paragraph)
			}
			if cfg.MaxTextLines > 0 {
				budget := cfg.MaxTextLines - len(lines)
				wrapped, remLines := wrapParagraphWithInlineCodeLimited(paragraph, width, cfg, budget)
				lines = append(lines, wrapped...)
				extraLines += remLines
			} else {
				lines = append(lines, wrapParagraphWithInlineCode(paragraph, width, cfg)...)
			}
		}
	}
	if extraLines > 0 {
		lines = append(lines, renderDetailTruncatedNotice(extraLines, "lines", cfg))
	} else if byteTruncated > 0 {
		lines = append(lines, renderDetailTruncatedNotice(byteTruncated, "bytes", cfg))
	}
	return lines
}

func estimateRemainingWrappedLines(remWidth, lineWidth int) int {
	if remWidth <= 0 {
		return 0
	}
	if lineWidth < 1 {
		lineWidth = 1
	}
	n := (remWidth + lineWidth - 1) / lineWidth
	if n < 1 {
		return 1
	}
	return n
}

func wrapPlainWithHardBreakLimited(text string, width int, maxLines int) ([]string, int) {
	if width <= 0 || runewidth.StringWidth(text) <= width {
		return []string{text}, 0
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{text}, 0
	}
	remWordsWidth := func(startIdx int) int {
		total := 0
		for _, w := range words[startIdx:] {
			if total > 0 {
				total++
			}
			total += runewidth.StringWidth(w)
		}
		return total
	}
	var lines []string
	current := ""
	for wIdx, word := range words {
		if runewidth.StringWidth(word) > width {
			if current != "" {
				lines = append(lines, current)
				current = ""
				if maxLines > 0 && len(lines) >= maxLines {
					return lines, estimateRemainingWrappedLines(remWordsWidth(wIdx), width)
				}
			}
			chunks := hardBreakPlainString(word, width)
			for cIdx, ch := range chunks {
				if maxLines > 0 && len(lines) >= maxLines {
					return lines, (len(chunks) - cIdx) + estimateRemainingWrappedLines(remWordsWidth(wIdx+1), width)
				}
				lines = append(lines, ch)
			}
			continue
		}
		if current == "" {
			current = word
			continue
		}
		candidate := current + " " + word
		if runewidth.StringWidth(candidate) > width {
			lines = append(lines, current)
			if maxLines > 0 && len(lines) >= maxLines {
				return lines, estimateRemainingWrappedLines(remWordsWidth(wIdx), width)
			}
			current = word
		} else {
			current = candidate
		}
	}
	if current != "" {
		if maxLines > 0 && len(lines) >= maxLines {
			return lines, 1
		}
		lines = append(lines, current)
	}
	return lines, 0
}

func wrapParagraphWithInlineCode(paragraph string, width int, cfg DetailRenderConfig) []string {
	out, _ := wrapParagraphWithInlineCodeLimited(paragraph, width, cfg, 0)
	return out
}

func wrapParagraphWithInlineCodeLimited(paragraph string, width int, cfg DetailRenderConfig, maxLines int) ([]string, int) {
	if paragraph == "" {
		return []string{""}, 0
	}
	if !strings.ContainsRune(paragraph, '`') {
		return wrapPlainWithHardBreakLimited(paragraph, width, maxLines)
	}

	spans := parseInlineCodeSpans(paragraph)
	words := tokenizeStyledWords(spans)
	if len(words) == 0 {
		return []string{""}, 0
	}

	var wrappedLines [][]styledWord
	var current []styledWord
	currentWidth := 0
	remLines := 0

	remWordsWidth := func(startIdx int) int {
		total := 0
		for _, rw := range words[startIdx:] {
			if total > 0 {
				total++
			}
			total += rw.width
		}
		return total
	}

	for wIdx, w := range words {
		if width > 0 && w.width > width && len(current) == 0 {
			chunks := splitOversizedStyledWord(w, width)
			for cIdx, chunk := range chunks {
				if maxLines > 0 && len(wrappedLines) >= maxLines {
					remLines = (len(chunks) - cIdx) + estimateRemainingWrappedLines(remWordsWidth(wIdx+1), width)
					break
				}
				wrappedLines = append(wrappedLines, []styledWord{chunk})
			}
			if remLines > 0 {
				break
			}
			continue
		}
		needed := w.width
		if len(current) > 0 {
			needed++ // space
		}
		if width > 0 && len(current) > 0 && currentWidth+needed > width {
			wrappedLines = append(wrappedLines, current)
			current = nil
			currentWidth = 0
			if maxLines > 0 && len(wrappedLines) >= maxLines {
				remLines = estimateRemainingWrappedLines(remWordsWidth(wIdx), width)
				break
			}
			if w.width > width {
				chunks := splitOversizedStyledWord(w, width)
				for cIdx, chunk := range chunks {
					if maxLines > 0 && len(wrappedLines) >= maxLines {
						remLines = (len(chunks) - cIdx) + estimateRemainingWrappedLines(remWordsWidth(wIdx+1), width)
						break
					}
					wrappedLines = append(wrappedLines, []styledWord{chunk})
				}
				if remLines > 0 {
					break
				}
				continue
			}
		}
		if len(current) > 0 {
			currentWidth++
		}
		current = append(current, w)
		currentWidth += w.width
	}
	if len(current) > 0 {
		if maxLines > 0 && len(wrappedLines) >= maxLines {
			remLines++
		} else {
			wrappedLines = append(wrappedLines, current)
		}
	}

	codeStyle := lipgloss.NewStyle().Bold(true)
	if cfg.Theme.StatusSuccess != nil {
		codeStyle = codeStyle.Foreground(cfg.Theme.StatusSuccess)
	} else if cfg.Theme.KeyColor != nil {
		codeStyle = codeStyle.Foreground(cfg.Theme.KeyColor)
	}

	out := make([]string, 0, len(wrappedLines))
	for _, lineWords := range wrappedLines {
		out = append(out, renderStyledWordLine(lineWords, cfg.NoColor, codeStyle))
	}
	return out, remLines
}

type inlineSpan struct {
	text   string
	isCode bool
}

type styledWord struct {
	spans []inlineSpan
	width int
}

func wrapPlainWithHardBreak(text string, width int) string {
	lines, _ := wrapPlainWithHardBreakLimited(text, width, 0)
	return strings.Join(lines, "\n")
}

func hardBreakPlainString(s string, width int) []string {
	if width <= 0 {
		return []string{s}
	}
	var chunks []string
	var b strings.Builder
	curW := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if curW+rw > width && curW > 0 {
			chunks = append(chunks, b.String())
			b.Reset()
			curW = 0
		}
		b.WriteRune(r)
		curW += rw
	}
	if b.Len() > 0 {
		chunks = append(chunks, b.String())
	}
	return chunks
}

func parseInlineCodeSpans(s string) []inlineSpan {
	var spans []inlineSpan
	rest := s
	for len(rest) > 0 {
		openIdx := strings.IndexByte(rest, '`')
		if openIdx == -1 {
			spans = append(spans, inlineSpan{text: rest, isCode: false})
			break
		}
		closeRel := strings.IndexByte(rest[openIdx+1:], '`')
		if closeRel == -1 {
			spans = append(spans, inlineSpan{text: rest, isCode: false})
			break
		}
		if openIdx > 0 {
			spans = append(spans, inlineSpan{text: rest[:openIdx], isCode: false})
		}
		codeContent := rest[openIdx+1 : openIdx+1+closeRel]
		if strings.ContainsRune(codeContent, '\n') {
			spans = append(spans, inlineSpan{text: "`", isCode: false})
			rest = rest[openIdx+1:]
			continue
		}
		if codeContent == "" {
			spans = append(spans, inlineSpan{text: "``", isCode: false})
		} else {
			spans = append(spans, inlineSpan{text: codeContent, isCode: true})
		}
		rest = rest[openIdx+1+closeRel+1:]
	}
	return spans
}

func codeRuneDisplayWidth(r rune) int {
	if r == '\t' {
		return 4
	}
	return runewidth.RuneWidth(r)
}

func codeStringDisplayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += codeRuneDisplayWidth(r)
	}
	return w
}

func spanRuneDisplayWidth(r rune, isCode bool) int {
	if isCode {
		return codeRuneDisplayWidth(r)
	}
	return runewidth.RuneWidth(r)
}

func tokenizeStyledWords(spans []inlineSpan) []styledWord {
	var words []styledWord
	var curSpans []inlineSpan
	curWidth := 0

	flushWord := func() {
		if len(curSpans) == 0 {
			return
		}
		words = append(words, styledWord{
			spans: curSpans,
			width: curWidth,
		})
		curSpans = nil
		curWidth = 0
	}

	appendRune := func(r rune, isCode bool) {
		if len(curSpans) > 0 && curSpans[len(curSpans)-1].isCode == isCode {
			curSpans[len(curSpans)-1].text += string(r)
		} else {
			curSpans = append(curSpans, inlineSpan{text: string(r), isCode: isCode})
		}
		curWidth += spanRuneDisplayWidth(r, isCode)
	}

	for _, sp := range spans {
		if sp.isCode {
			// Preserve spaces and tabs verbatim inside inline code spans.
			for _, r := range sp.text {
				appendRune(r, true)
			}
			continue
		}
		for _, r := range sp.text {
			if unicode.IsSpace(r) {
				flushWord()
			} else {
				appendRune(r, false)
			}
		}
	}
	flushWord()
	return words
}

func splitOversizedStyledWord(w styledWord, width int) []styledWord {
	if width <= 0 || w.width <= width {
		return []styledWord{w}
	}
	if len(w.spans) == 1 && w.spans[0].isCode {
		return splitCodeSpanToWords(w.spans[0].text, width)
	}
	if len(w.spans) == 2 && w.spans[0].isCode && !w.spans[1].isCode {
		suffixW := runewidth.StringWidth(w.spans[1].text)
		chunks := splitCodeSpanToWords(w.spans[0].text, width)
		if len(chunks) > 0 && suffixW > 0 {
			last := &chunks[len(chunks)-1]
			if last.width+suffixW <= width {
				last.spans = append(last.spans, w.spans[1])
				last.width += suffixW
				return chunks
			}
			for _, part := range hardBreakPlainString(w.spans[1].text, width) {
				chunks = append(chunks, styledWord{
					spans: []inlineSpan{{text: part, isCode: false}},
					width: runewidth.StringWidth(part),
				})
			}
			return chunks
		}
	}
	var chunks []styledWord
	var curSpans []inlineSpan
	curW := 0
	for _, sp := range w.spans {
		for _, r := range sp.text {
			rw := spanRuneDisplayWidth(r, sp.isCode)
			if curW+rw > width && curW > 0 {
				chunks = append(chunks, styledWord{spans: curSpans, width: curW})
				curSpans = nil
				curW = 0
			}
			if len(curSpans) > 0 && curSpans[len(curSpans)-1].isCode == sp.isCode {
				curSpans[len(curSpans)-1].text += string(r)
			} else {
				curSpans = append(curSpans, inlineSpan{text: string(r), isCode: sp.isCode})
			}
			curW += rw
		}
	}
	if len(curSpans) > 0 {
		chunks = append(chunks, styledWord{spans: curSpans, width: curW})
	}
	return chunks
}

func splitCodeSpanToWords(code string, width int) []styledWord {
	var chunks []styledWord
	var scanState codeScanState
	rem := code
	for rem != "" {
		if codeStringDisplayWidth(rem) <= width {
			chunks = append(chunks, styledWord{
				spans: []inlineSpan{{text: rem, isCode: true}},
				width: codeStringDisplayWidth(rem),
			})
			break
		}
		var head string
		head, rem, scanState = splitCodeSegment(rem, width, scanState)
		chunks = append(chunks, styledWord{
			spans: []inlineSpan{{text: head, isCode: true}},
			width: codeStringDisplayWidth(head),
		})
	}
	return chunks
}

func renderStyledWordLine(words []styledWord, noColor bool, codeStyle lipgloss.Style) string {
	var merged []inlineSpan
	appendSpan := func(text string, isCode bool) {
		if text == "" {
			return
		}
		if len(merged) > 0 && merged[len(merged)-1].isCode == isCode {
			merged[len(merged)-1].text += text
		} else {
			merged = append(merged, inlineSpan{text: text, isCode: isCode})
		}
	}

	for i, w := range words {
		if i > 0 {
			appendSpan(" ", false)
		}
		for _, sp := range w.spans {
			appendSpan(sp.text, sp.isCode)
		}
	}

	var b strings.Builder
	for _, sp := range merged {
		if !noColor && sp.isCode {
			b.WriteString(codeStyle.Render(sp.text))
		} else {
			b.WriteString(sp.text)
		}
	}
	return b.String()
}

func stringifyCodeBlockValue(v any) string {
	if v == nil {
		return ""
	}
	var s string
	if str, ok := v.(string); ok {
		s = str
	} else if rv := reflect.ValueOf(v); rv.Kind() == reflect.String {
		s = rv.String()
	} else {
		s = formatter.Stringify(v)
	}
	// Normalize actual CRLF / CR line endings without expanding literal \n or \r sequences.
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}

// renderCodeSectionWith renders shell/YAML/code examples wrapped to terminal
// width, styling "# comment" and "$ command" lines using explicit theme colors.
// When cfg.NoColor is true, zero ANSI escape sequences are emitted.
func renderCodeSectionWith(obj map[string]interface{}, fields []string, width int, hidden map[string]bool, cfg DetailRenderConfig) []string {
	var rawBlocks []string
	extraLines := 0
	byteTruncated := 0
	collectedRawLines := 0

	clampBlock := func(s string) string {
		if cfg.MaxTextLines > 0 && len(s) > maxDecodePreviewBytes {
			trimmed, cutBytes := clampPreviewBytes(s)
			byteTruncated += cutBytes
			return trimmed
		}
		return s
	}

	for _, f := range fields {
		if hidden[f] {
			continue
		}
		val := obj[f]
		if val == nil {
			continue
		}
		if cfg.MaxTextLines > 0 && collectedRawLines >= cfg.MaxTextLines {
			extraLines++
			continue
		}
		switch v := val.(type) {
		case string:
			s := stringifyCodeBlockValue(clampBlock(v))
			if s != "" {
				rawBlocks = append(rawBlocks, s)
				collectedRawLines += strings.Count(s, "\n") + 1
			}
		case []any:
			var elemLines []string
			for idx, elem := range v {
				if cfg.MaxTextLines > 0 && collectedRawLines+len(elemLines) >= cfg.MaxTextLines {
					extraLines += len(v) - idx
					break
				}
				s := stringifyCodeBlockValue(elem)
				if s != "" {
					s = clampBlock(s)
					elemLines = append(elemLines, s)
				}
			}
			if len(elemLines) > 0 {
				joined := strings.Join(elemLines, "\n")
				rawBlocks = append(rawBlocks, joined)
				collectedRawLines += strings.Count(joined, "\n") + 1
			}
		default:
			rv := reflect.ValueOf(val)
			if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
				var elemLines []string
				for i := range rv.Len() {
					if cfg.MaxTextLines > 0 && collectedRawLines+len(elemLines) >= cfg.MaxTextLines {
						extraLines += rv.Len() - i
						break
					}
					s := stringifyCodeBlockValue(rv.Index(i).Interface())
					if s != "" {
						s = clampBlock(s)
						elemLines = append(elemLines, s)
					}
				}
				if len(elemLines) > 0 {
					joined := strings.Join(elemLines, "\n")
					rawBlocks = append(rawBlocks, joined)
					collectedRawLines += strings.Count(joined, "\n") + 1
				}
			} else {
				s := clampBlock(stringifyCodeBlockValue(val))
				if s != "" {
					rawBlocks = append(rawBlocks, s)
					collectedRawLines += strings.Count(s, "\n") + 1
				}
			}
		}
	}
	if len(rawBlocks) == 0 {
		return nil
	}

	indent := "  "
	codeWidth := width - len(indent)
	if codeWidth < 6 {
		indent = ""
		codeWidth = width
	}
	if codeWidth < 4 {
		codeWidth = 4
	}

	commentStyle := lipgloss.NewStyle()
	promptStyle := lipgloss.NewStyle()
	cmdStyle := lipgloss.NewStyle().Bold(true)
	bodyStyle := lipgloss.NewStyle()
	if !cfg.NoColor {
		if cfg.Theme.DebugColor != nil {
			commentStyle = commentStyle.Foreground(cfg.Theme.DebugColor)
		}
		if cfg.Theme.StatusColor != nil {
			promptStyle = promptStyle.Foreground(cfg.Theme.StatusColor)
		}
		if cfg.Theme.StatusSuccess != nil {
			cmdStyle = cmdStyle.Foreground(cfg.Theme.StatusSuccess)
		} else if cfg.Theme.KeyColor != nil {
			cmdStyle = cmdStyle.Foreground(cfg.Theme.KeyColor)
		}
		if cfg.Theme.ValueColor != nil {
			bodyStyle = bodyStyle.Foreground(cfg.Theme.ValueColor)
		}
	}

	var out []string
	emittedLines := 0
	for blockIdx, block := range rawBlocks {
		if cfg.MaxTextLines > 0 && emittedLines >= cfg.MaxTextLines {
			extraLines += strings.Count(block, "\n") + 1
			continue
		}
		if blockIdx > 0 {
			out = append(out, "")
		}
		rawLines := strings.Split(block, "\n")
		for lineIdx, rawLine := range rawLines {
			if cfg.MaxTextLines > 0 && emittedLines >= cfg.MaxTextLines {
				extraLines += len(rawLines) - lineIdx
				break
			}
			if strings.TrimSpace(rawLine) == "" {
				out = append(out, "")
				emittedLines++
				continue
			}
			if cfg.EscapeControls {
				rawLine = formatter.EscapeControlCharsPreserveNewlineTab(rawLine)
			}
			wrapped := wrapCodeLine(rawLine, codeWidth)
			if cfg.MaxTextLines > 0 {
				budget := cfg.MaxTextLines - emittedLines
				if len(wrapped) > budget {
					extraLines += len(wrapped) - budget
					wrapped = wrapped[:budget]
				}
			}
			trimmedFirst := strings.TrimLeft(rawLine, " \t")
			isComment := strings.HasPrefix(trimmedFirst, "#")
			isCommand := strings.HasPrefix(trimmedFirst, "$ ") || trimmedFirst == "$"

			for segIdx, seg := range wrapped {
				emittedLines++
				if cfg.NoColor {
					out = append(out, indent+seg)
					continue
				}
				switch {
				case isComment:
					out = append(out, indent+commentStyle.Render(seg))
				case isCommand && segIdx == 0:
					dollarIdx := strings.IndexByte(seg, '$')
					if dollarIdx >= 0 {
						lead := seg[:dollarIdx]
						after := seg[dollarIdx+1:]
						out = append(out, indent+lead+promptStyle.Render("$")+cmdStyle.Render(after))
					} else {
						out = append(out, indent+cmdStyle.Render(seg))
					}
				case isCommand:
					out = append(out, indent+cmdStyle.Render(seg))
				default:
					out = append(out, indent+bodyStyle.Render(seg))
				}
			}
		}
	}
	if extraLines > 0 {
		out = append(out, renderDetailTruncatedNotice(extraLines, "lines", cfg))
	} else if byteTruncated > 0 {
		out = append(out, renderDetailTruncatedNotice(byteTruncated, "bytes", cfg))
	}
	return out
}

func wrapCodeLine(line string, width int) []string {
	if width <= 0 || codeStringDisplayWidth(line) <= width {
		return []string{line}
	}
	leadLen := len(line) - len(strings.TrimLeft(line, " \t"))
	lead := line[:leadLen]
	if codeStringDisplayWidth(lead) >= width/2 {
		lead = ""
	}
	contPrefix := lead + "  "
	if codeStringDisplayWidth(contPrefix) >= width/2 {
		contPrefix = ""
	}

	var lines []string
	var scanState codeScanState
	rem := line
	first := true
	for rem != "" {
		prefix := ""
		if !first {
			prefix = contPrefix
		}
		avail := width - codeStringDisplayWidth(prefix)
		if avail < 1 {
			prefix = ""
			avail = width
			if avail < 1 {
				avail = 1
			}
		}
		if codeStringDisplayWidth(rem) <= avail {
			lines = append(lines, prefix+rem)
			break
		}
		var head string
		head, rem, scanState = splitCodeSegment(rem, avail, scanState)
		lines = append(lines, prefix+head)
		first = false
	}
	if len(lines) == 0 {
		return []string{line}
	}
	return lines
}

type codeScanState struct {
	inSingle bool
	inDouble bool
	escaped  bool
}

func advanceCodeScanState(st codeScanState, r rune) codeScanState {
	if st.escaped {
		st.escaped = false
		return st
	}
	if r == '\\' && !st.inSingle {
		st.escaped = true
		return st
	}
	if r == '\'' && !st.inDouble {
		st.inSingle = !st.inSingle
	} else if r == '"' && !st.inSingle {
		st.inDouble = !st.inDouble
	}
	return st
}

// splitCodeSegment breaks rem within avail display columns, preferring the last
// unescaped, unquoted space/tab run so whitespace inside quotes, escaped
// whitespace, and spaces preceding the break boundary remain intact. Quote and
// escape state at the exact split position is returned for continuation cuts.
func splitCodeSegment(rem string, avail int, state codeScanState) (string, string, codeScanState) {
	if avail <= 0 {
		return rem, "", state
	}
	curW := 0
	st := state
	seenNonWS := false
	inWSRun := false
	lastWSStart := -1
	lastWSEnd := -1
	var stateAtWSEnd codeScanState
	hardCutByte := 0
	stateAtHardCut := state

	for idx, r := range rem {
		rw := codeRuneDisplayWidth(r)
		isBreakWS := (r == ' ' || r == '\t') && !st.inSingle && !st.inDouble && !st.escaped
		afterSt := advanceCodeScanState(st, r)

		if isBreakWS && seenNonWS {
			if !inWSRun {
				if curW <= avail {
					lastWSStart = idx
					lastWSEnd = idx + len(string(r))
					stateAtWSEnd = afterSt
					inWSRun = true
				}
			} else if lastWSStart >= 0 {
				lastWSEnd = idx + len(string(r))
				stateAtWSEnd = afterSt
			}
		} else {
			inWSRun = false
		}

		if curW+rw > avail && hardCutByte > 0 && !inWSRun {
			break
		}
		if curW+rw <= avail || hardCutByte == 0 {
			hardCutByte = idx + len(string(r))
			stateAtHardCut = afterSt
		}
		curW += rw
		st = afterSt

		if !isBreakWS {
			seenNonWS = true
		}

		if curW > avail && !inWSRun {
			break
		}
	}

	if lastWSStart > 0 && lastWSEnd <= len(rem) {
		return rem[:lastWSStart], rem[lastWSEnd:], stateAtWSEnd
	}
	if hardCutByte <= 0 || hardCutByte >= len(rem) {
		return rem, "", st
	}
	return rem[:hardCutByte], rem[hardCutByte:], stateAtHardCut
}

// renderTagsSection renders array fields as colored pill badges.
func renderTagsSection(obj map[string]interface{}, fields []string, width int, hidden map[string]bool) []string {
	return renderTagsSectionWith(obj, fields, width, hidden, DetailRenderConfig{Theme: CurrentTheme()})
}

func renderTagsSectionWith(obj map[string]interface{}, fields []string, width int, hidden map[string]bool, cfg DetailRenderConfig) []string {
	badgeStyle := lipgloss.NewStyle().
		Foreground(cfg.Theme.HeaderFG).
		Background(cfg.Theme.HeaderBG).
		PaddingLeft(1).
		PaddingRight(1)

	renderBadge := func(s string) string {
		if cfg.EscapeControls {
			s = escapeDiffControlChars(s)
		}
		if cfg.NoColor {
			return " " + s + " "
		}
		return badgeStyle.Render(s)
	}

	var badges []string
	extraItems := 0
	for _, f := range fields {
		if hidden[f] {
			continue
		}
		val := obj[f]
		if val == nil {
			continue
		}
		switch v := val.(type) {
		case []interface{}:
			for idx, elem := range v {
				if cfg.MaxCollectionItems > 0 && len(badges) >= cfg.MaxCollectionItems {
					extraItems += len(v) - idx
					break
				}
				badges = append(badges, renderBadge(formatter.Stringify(elem)))
			}
		case string:
			if cfg.MaxCollectionItems > 0 && len(badges) >= cfg.MaxCollectionItems {
				extraItems++
				continue
			}
			badges = append(badges, renderBadge(v))
		default:
			rv := reflect.ValueOf(val)
			if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
				for i := range rv.Len() {
					if cfg.MaxCollectionItems > 0 && len(badges) >= cfg.MaxCollectionItems {
						extraItems += rv.Len() - i
						break
					}
					badges = append(badges, renderBadge(formatter.Stringify(rv.Index(i).Interface())))
				}
			} else {
				if cfg.MaxCollectionItems > 0 && len(badges) >= cfg.MaxCollectionItems {
					extraItems++
					continue
				}
				badges = append(badges, renderBadge(formatter.Stringify(val)))
			}
		}
	}
	if len(badges) == 0 {
		return nil
	}

	var lines []string
	currentLine := ""
	currentWidth := 0
	for _, badge := range badges {
		bw := runewidth.StringWidth(stripANSI(badge))
		spaceNeeded := bw
		if currentWidth > 0 {
			spaceNeeded++
		}
		if currentWidth+spaceNeeded > width && currentWidth > 0 {
			lines = append(lines, currentLine)
			currentLine = badge
			currentWidth = bw
		} else {
			if currentWidth > 0 {
				currentLine += " "
				currentWidth++
			}
			currentLine += badge
			currentWidth += bw
		}
	}
	if currentLine != "" {
		lines = append(lines, currentLine)
	}
	if extraItems > 0 {
		lines = append(lines, renderDetailTruncatedNotice(extraItems, "items", cfg))
	}
	return lines
}

// renderTableSection renders fields as KEY/VALUE rows.
// When a field contains []map[string]any, it renders an inline columnar table
// instead of the placeholder "[N items]" text. Non-empty string-keyed map
// fields expand into aligned multi-row KEY/VALUE entries with drillable child
// targets.
func renderTableSection(obj map[string]interface{}, fields []string, width int, hidden map[string]bool, columnOrder []string) []string {
	lines, _ := renderTableSectionWith(obj, fields, width, hidden, columnOrder, DetailRenderConfig{Theme: CurrentTheme()})
	return lines
}

func orderedMapKeys(m map[string]any, columnOrder []string) []string {
	keys := make([]string, 0, len(m))
	used := make(map[string]bool, len(columnOrder))
	for _, c := range columnOrder {
		if _, ok := m[c]; ok && !used[c] {
			keys = append(keys, c)
			used[c] = true
		}
	}
	remaining := make([]string, 0, len(m)-len(keys))
	for k := range m {
		if !used[k] {
			remaining = append(remaining, k)
		}
	}
	sort.Strings(remaining)
	keys = append(keys, remaining...)
	return keys
}

func normalizeDetailStringValue(v any, clampBytes bool) (string, bool) {
	if v == nil {
		return "", false
	}
	var s string
	if str, ok := v.(string); ok {
		s = str
	} else if rv := reflect.ValueOf(v); rv.Kind() == reflect.String {
		s = rv.String()
	} else {
		return "", false
	}
	if clampBytes && len(s) > maxDecodePreviewBytes {
		s, _ = clampPreviewBytes(s)
	}
	return s, true
}

func formatTableRowValue(v any, hint formatter.ColumnHint, valMaxW int, cfg DetailRenderConfig) (val, rawScalar string) {
	if hint.Format != "" && !isDrillableDetailValue(v) {
		clamp := cfg.MaxCollectionItems > 0 || cfg.MaxTextLines > 0
		if str, isStr := normalizeDetailStringValue(v, clamp); isStr {
			rawScalar = formatter.Stringify(str)
		} else {
			rawScalar = formatter.Stringify(v)
		}
		val = formatter.FormatSemanticValue(rawScalar, hint, cfg.NoColor)
		if cfg.EscapeControls {
			val = escapeDiffControlChars(val)
		}
		if runewidth.StringWidth(val) > valMaxW {
			val = truncatePlain(val, valMaxW)
		}
		return val, rawScalar
	}
	return stringifyValueWithEscape(v, valMaxW, cfg.EscapeControls), ""
}

func sanitizeTableLabel(label string, escapeControls bool) string {
	if escapeControls {
		return escapeDiffControlChars(label)
	}
	return formatter.Stringify(label)
}

func clampTableKeyWidth(maxKeyLen, availWidth int) int {
	maxAllowed := availWidth / 3
	if maxAllowed < 3 {
		maxAllowed = max(availWidth-5, 1)
	}
	if maxKeyLen > maxAllowed {
		return maxAllowed
	}
	return maxKeyLen
}

func renderNestedMapRowsWith(
	fieldName string,
	m map[string]any,
	width int,
	columnOrder []string,
	omitSubheading bool,
	baseLine int,
	keyStyle lipgloss.Style,
	styles formatter.RenderStyles,
	cfg DetailRenderConfig,
) ([]string, []detailNavTarget) {
	var lines []string
	var targets []detailNavTarget

	allKeys := orderedMapKeys(m, columnOrder)
	keys := make([]string, 0, len(allKeys))
	for _, k := range allKeys {
		if cfg.ColumnHints[k].Hidden {
			continue
		}
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		return nil, nil
	}

	fieldRel := detailFieldRelPath(fieldName)
	indent := ""
	if !omitSubheading {
		fieldLabel := fieldName
		if h, ok := cfg.ColumnHints[fieldName]; ok && h.DisplayName != "" {
			fieldLabel = h.DisplayName
		}
		fieldLabel = sanitizeTableLabel(fieldLabel, cfg.EscapeControls)
		if runewidth.StringWidth(fieldLabel) > width {
			fieldLabel = truncatePlain(fieldLabel, width)
		}
		subheadLine := baseLine + len(lines)
		if cfg.NoColor {
			lines = append(lines, fieldLabel)
		} else {
			lines = append(lines, keyStyle.Bold(true).Render(fieldLabel))
		}
		targets = append(targets, detailNavTarget{
			Label:     fieldName,
			RelPath:   fieldRel,
			Node:      m,
			LineStart: subheadLine,
			LineEnd:   subheadLine,
		})
		if width-2 >= 6 {
			indent = "  "
		}
	}

	availWidth := width - len(indent)
	if availWidth < 1 {
		availWidth = 1
	}

	extraKeys := 0
	if cfg.MaxCollectionItems > 0 && len(keys) > cfg.MaxCollectionItems {
		extraKeys = len(keys) - cfg.MaxCollectionItems
		keys = keys[:cfg.MaxCollectionItems]
	}

	dispKeys := make([]string, len(keys))
	maxKeyLen := 0
	for i, k := range keys {
		label := k
		if h, ok := cfg.ColumnHints[k]; ok && h.DisplayName != "" {
			label = h.DisplayName
		}
		label = sanitizeTableLabel(label, cfg.EscapeControls)
		dispKeys[i] = label
		if w := runewidth.StringWidth(label); w > maxKeyLen {
			maxKeyLen = w
		}
	}
	maxKeyLen = clampTableKeyWidth(maxKeyLen, availWidth)

	valMaxW := availWidth - maxKeyLen - 2
	if valMaxW < 3 {
		valMaxW = 3
	}

	firstRowLine := baseLine + len(lines)
	childTargetsAdded := 0
	for i, childKey := range keys {
		childVal := m[childKey]
		dispKey := dispKeys[i]
		if runewidth.StringWidth(dispKey) > maxKeyLen {
			dispKey = truncatePlain(dispKey, maxKeyLen)
		}
		if pad := maxKeyLen - runewidth.StringWidth(dispKey); pad > 0 {
			dispKey += strings.Repeat(" ", pad)
		}

		drillable := isDrillableDetailValue(childVal)
		var hint formatter.ColumnHint
		if !drillable {
			hint = cfg.ColumnHints[childKey]
		}
		val, rawScalar := formatTableRowValue(childVal, hint, valMaxW, cfg)

		rowLine := baseLine + len(lines)
		if cfg.NoColor {
			lines = append(lines, indent+dispKey+"  "+val)
		} else {
			styledVal := formatter.StyleSemanticCell(val, rawScalar, hint, false, styles)
			lines = append(lines, indent+keyStyle.Render(dispKey)+"  "+styledVal)
		}

		if drillable {
			targets = append(targets, detailNavTarget{
				Label:     fmt.Sprintf("%s.%s", fieldName, childKey),
				RelPath:   joinDetailRelPath(fieldRel, detailFieldRelPath(childKey)),
				Node:      childVal,
				LineStart: rowLine,
				LineEnd:   rowLine,
			})
			childTargetsAdded++
		}
	}
	lastRowLine := baseLine + len(lines) - 1

	// When a single-field titled map omits its subheading and has only scalar
	// children, expose the map itself as one selectable target so Enter and y/Y
	// still work on the section.
	if omitSubheading && childTargetsAdded == 0 && len(keys) > 0 {
		targets = append(targets, detailNavTarget{
			Label:     fieldName,
			RelPath:   fieldRel,
			Node:      m,
			LineStart: firstRowLine,
			LineEnd:   lastRowLine,
		})
	}

	if extraKeys > 0 {
		notice := indent + renderDetailTruncatedNotice(extraKeys, "keys", cfg)
		if lipgloss.Width(notice) > width {
			notice = clampANSITextWidth(notice, width)
		}
		lines = append(lines, notice)
	}

	return lines, targets
}

func renderTableSectionWith(obj map[string]interface{}, fields []string, width int, hidden map[string]bool, columnOrder []string, cfg DetailRenderConfig) ([]string, []detailNavTarget) {
	return renderTableSectionLinesWith(obj, fields, width, hidden, columnOrder, "", true, cfg)
}

func extractMultilineString(v any) (string, bool) {
	if v == nil {
		return "", false
	}
	var s string
	if str, ok := v.(string); ok {
		s = str
	} else if rv := reflect.ValueOf(v); rv.Kind() == reflect.String {
		s = rv.String()
	} else {
		return "", false
	}
	if !strings.ContainsAny(s, "\n\r") {
		return "", false
	}
	return s, true
}

func renderMultilineScalarLines(rawStr string, width int, styles formatter.RenderStyles, cfg DetailRenderConfig) []string {
	byteTruncated := 0
	if cfg.MaxTextLines > 0 && len(rawStr) > maxDecodePreviewBytes {
		rawStr, byteTruncated = clampPreviewBytes(rawStr)
	}
	normalized := strings.ReplaceAll(rawStr, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	rawLines := strings.Split(normalized, "\n")
	var out []string
	extraLines := 0
	for idx, rawLine := range rawLines {
		if cfg.MaxTextLines > 0 && len(out) >= cfg.MaxTextLines {
			extraLines += len(rawLines) - idx
			break
		}
		if cfg.EscapeControls {
			rawLine = formatter.EscapeControlCharsPreserveNewlineTab(rawLine)
		}
		var wrapped []string
		var remLines int
		switch {
		case rawLine == "":
			wrapped = []string{""}
		case cfg.MaxTextLines > 0:
			budget := cfg.MaxTextLines - len(out)
			wrapped, remLines = wrapPlainWithHardBreakLimited(rawLine, width, budget)
			extraLines += remLines
		default:
			wrapped, _ = wrapPlainWithHardBreakLimited(rawLine, width, 0)
		}
		for _, wl := range wrapped {
			if cfg.NoColor {
				out = append(out, wl)
			} else {
				out = append(out, styles.Value.Render(wl))
			}
		}
	}
	if extraLines > 0 {
		out = append(out, renderDetailTruncatedNotice(extraLines, "lines", cfg))
	} else if byteTruncated > 0 {
		out = append(out, renderDetailTruncatedNotice(byteTruncated, "bytes", cfg))
	}
	return out
}

func renderTableSectionLinesWith(obj map[string]interface{}, fields []string, width int, hidden map[string]bool, columnOrder []string, secTitle string, hasSectionTitle bool, cfg DetailRenderConfig) ([]string, []detailNavTarget) {
	styles := formatter.StylesFromColors(TableColorsFromTheme(cfg.Theme))
	keyStyle := lipgloss.NewStyle()
	if cfg.Theme.KeyColor != nil {
		keyStyle = keyStyle.Foreground(cfg.Theme.KeyColor)
	}

	visibleFields := make([]string, 0, len(fields))
	extraFields := 0
	for _, f := range fields {
		if hidden[f] || obj[f] == nil {
			continue
		}
		if cfg.MaxCollectionItems > 0 && len(visibleFields) >= cfg.MaxCollectionItems {
			extraFields++
			continue
		}
		visibleFields = append(visibleFields, f)
	}

	type preparedTableField struct {
		name      string
		val       any
		tblRows   []map[string]any
		tblCols   []string
		tblExtra  int
		nestedMap map[string]any
	}

	prepared := make([]preparedTableField, 0, len(visibleFields))
	maxKeyLen := 0
	for _, f := range visibleFields {
		v := obj[f]
		pf := preparedTableField{name: f, val: v}
		if rows, cols, extraNestedRows := extractNestedTableLimited(v, columnOrder, cfg.MaxCollectionItems); rows != nil {
			pf.tblRows = rows
			pf.tblCols = cols
			pf.tblExtra = extraNestedRows
		} else if m, isMap := coerceDetailMap(v); isMap && len(m) > 0 {
			pf.nestedMap = m
		} else {
			label := f
			if h, ok := cfg.ColumnHints[f]; ok && h.DisplayName != "" {
				label = h.DisplayName
			}
			label = sanitizeTableLabel(label, cfg.EscapeControls)
			if w := runewidth.StringWidth(label); w > maxKeyLen {
				maxKeyLen = w
			}
		}
		prepared = append(prepared, pf)
	}
	maxKeyLen = clampTableKeyWidth(maxKeyLen, width)

	omitSubheading := hasSectionTitle && len(fields) == 1
	var lines []string
	var targets []detailNavTarget
	for _, pf := range prepared {
		f := pf.name
		v := pf.val

		if pf.tblRows != nil {
			baseLine := len(lines)
			tbl := renderInlineColumnarTableWith(pf.tblCols, pf.tblRows, width, cfg)
			lines = append(lines, tbl...)
			if len(tbl) > 1 {
				fieldRel := detailFieldRelPath(f)
				for r, row := range pf.tblRows {
					rowLine := baseLine + 1 + r
					if rowLine >= len(lines) {
						break
					}
					targets = append(targets, detailNavTarget{
						Label:     fmt.Sprintf("%s[%d]", f, r),
						RelPath:   fmt.Sprintf("%s[%d]", fieldRel, r),
						Node:      row,
						LineStart: rowLine,
						LineEnd:   rowLine,
					})
				}
			}
			if len(tbl) > 0 && pf.tblExtra > 0 {
				lines = append(lines, renderDetailTruncatedNotice(pf.tblExtra, "items", cfg))
			}
			continue
		}

		if pf.nestedMap != nil {
			mapLines, mapTargets := renderNestedMapRowsWith(
				f,
				pf.nestedMap,
				width,
				columnOrder,
				omitSubheading,
				len(lines),
				keyStyle,
				styles,
				cfg,
			)
			lines = append(lines, mapLines...)
			targets = append(targets, mapTargets...)
			continue
		}

		rawFieldLabel := f
		if h, ok := cfg.ColumnHints[f]; ok && h.DisplayName != "" {
			rawFieldLabel = h.DisplayName
		}
		drillable := isDrillableDetailValue(v)
		var hint formatter.ColumnHint
		if !drillable {
			hint = cfg.ColumnHints[f]
		}

		trimmedSecTitle := strings.TrimSpace(secTitle)
		omitScalarLabel := len(visibleFields) == 1 && trimmedSecTitle != "" && strings.EqualFold(strings.TrimSpace(rawFieldLabel), trimmedSecTitle)
		if omitScalarLabel {
			if !drillable && hint.Format == "" {
				if mlStr, isMultiline := extractMultilineString(v); isMultiline {
					lines = append(lines, renderMultilineScalarLines(mlStr, width, styles, cfg)...)
					continue
				}
			}
			valMaxW := max(width, 3)
			val, rawScalar := formatTableRowValue(v, hint, valMaxW, cfg)
			rowLine := len(lines)
			if cfg.NoColor {
				lines = append(lines, val)
			} else {
				styledVal := formatter.StyleSemanticCell(val, rawScalar, hint, false, styles)
				lines = append(lines, styledVal)
			}
			if drillable {
				targets = append(targets, detailNavTarget{
					Label:     f,
					RelPath:   detailFieldRelPath(f),
					Node:      v,
					LineStart: rowLine,
					LineEnd:   rowLine,
				})
			}
			continue
		}

		key := sanitizeTableLabel(rawFieldLabel, cfg.EscapeControls)
		if runewidth.StringWidth(key) > maxKeyLen {
			key = truncatePlain(key, maxKeyLen)
		}
		if pad := maxKeyLen - runewidth.StringWidth(key); pad > 0 {
			key += strings.Repeat(" ", pad)
		}

		valMaxW := width - maxKeyLen - 2
		if valMaxW < 3 {
			valMaxW = 3
		}
		val, rawScalar := formatTableRowValue(v, hint, valMaxW, cfg)

		rowLine := len(lines)
		if cfg.NoColor {
			lines = append(lines, key+"  "+val)
		} else {
			styledVal := formatter.StyleSemanticCell(val, rawScalar, hint, false, styles)
			lines = append(lines, keyStyle.Render(key)+"  "+styledVal)
		}
		if drillable {
			targets = append(targets, detailNavTarget{
				Label:     f,
				RelPath:   detailFieldRelPath(f),
				Node:      v,
				LineStart: rowLine,
				LineEnd:   rowLine,
			})
		}
	}
	if extraFields > 0 {
		lines = append(lines, renderDetailTruncatedNotice(extraFields, "fields", cfg))
	}
	return lines, targets
}

// stringifyValue converts a value to a display string with width limiting.
func stringifyValue(v interface{}, maxWidth int) string {
	return stringifyValueWithEscape(v, maxWidth, false)
}

func formatSliceElementSummary(elem any) string {
	if elem == nil {
		return ""
	}
	switch val := elem.(type) {
	case map[string]any:
		if len(val) == 0 {
			return "{}"
		}
		return fmt.Sprintf("{%d keys}", len(val))
	case []any:
		if len(val) == 0 {
			return "[]"
		}
		return fmt.Sprintf("[%d items]", len(val))
	case []byte:
		if len(val) == 0 {
			return "[]"
		}
		return fmt.Sprintf("[%d bytes]", len(val))
	}
	if str, isStr := normalizeDetailStringValue(elem, true); isStr {
		return formatter.Stringify(str)
	}
	rv := reflect.ValueOf(elem)
	switch rv.Kind() { //nolint:exhaustive // summarize composite elements in O(1) without full serialization
	case reflect.Map:
		if rv.Len() == 0 {
			return "{}"
		}
		return fmt.Sprintf("{%d keys}", rv.Len())
	case reflect.Slice, reflect.Array:
		if rv.Len() == 0 {
			return "[]"
		}
		return fmt.Sprintf("[%d items]", rv.Len())
	default:
		return formatter.Stringify(elem)
	}
}

func stringifyValueWithEscape(v interface{}, maxWidth int, escapeControls bool) string {
	if maxWidth < 3 {
		maxWidth = 3
	}
	formatSliceBounded := func(length int, elemAt func(int) interface{}) string {
		var b strings.Builder
		b.WriteByte('[')
		curW := 1
		for i := range length {
			if i > 0 {
				b.WriteString(", ")
				curW += 2
			}
			elemStr := formatSliceElementSummary(elemAt(i))
			if escapeControls {
				elemStr = escapeDiffControlChars(elemStr)
			}
			b.WriteString(elemStr)
			curW += runewidth.StringWidth(elemStr)
			if curW > maxWidth {
				return runewidth.Truncate(b.String(), maxWidth-3, "") + "..."
			}
		}
		b.WriteByte(']')
		s := b.String()
		if runewidth.StringWidth(s) > maxWidth {
			return runewidth.Truncate(s, maxWidth-3, "") + "..."
		}
		return s
	}

	switch val := v.(type) {
	case []interface{}:
		return formatSliceBounded(len(val), func(i int) interface{} { return val[i] })
	case map[string]interface{}:
		if len(val) == 0 {
			return "{}"
		}
		return truncatePlain(fmt.Sprintf("{%d keys}", len(val)), maxWidth)
	case string:
		if len(val) > maxDecodePreviewBytes {
			trimmed, _ := clampPreviewBytes(val)
			val = trimmed
		}
		s := formatter.Stringify(val)
		if escapeControls {
			s = escapeDiffControlChars(s)
		}
		if runewidth.StringWidth(s) > maxWidth {
			s = runewidth.Truncate(s, maxWidth-3, "") + "..."
		}
		return s
	default:
		rv := reflect.ValueOf(v)
		if rv.IsValid() && (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array) {
			return formatSliceBounded(rv.Len(), func(i int) interface{} { return rv.Index(i).Interface() })
		}
		if rv.IsValid() && rv.Kind() == reflect.Map && rv.Type().Key().Kind() == reflect.String {
			if rv.Len() == 0 {
				return "{}"
			}
			return truncatePlain(fmt.Sprintf("{%d keys}", rv.Len()), maxWidth)
		}
		if rv.IsValid() && rv.Kind() == reflect.String {
			str, _ := normalizeDetailStringValue(v, true)
			s := formatter.Stringify(str)
			if escapeControls {
				s = escapeDiffControlChars(s)
			}
			if runewidth.StringWidth(s) > maxWidth {
				s = runewidth.Truncate(s, maxWidth-3, "") + "..."
			}
			return s
		}
		s := formatter.Stringify(v)
		if escapeControls {
			s = escapeDiffControlChars(s)
		}
		if runewidth.StringWidth(s) > maxWidth {
			s = runewidth.Truncate(s, maxWidth-3, "") + "..."
		}
		return s
	}
}

// renderDetailView renders the full detail view for the panel layout.
func renderDetailView(dv *DetailViewModel, _ *DisplaySchema, noColor bool) string {
	if dv == nil {
		return "  (no data)"
	}

	th := CurrentTheme()

	var allLines []string

	// Title is rendered in the panel border by panelLayoutStateFromModel,
	// so we skip it here to avoid duplication.

	for _, sec := range dv.Sections {
		allLines = append(allLines, "")

		if sec.Title != "" {
			if noColor {
				allLines = append(allLines, sec.Title)
			} else {
				sectionStyle := lipgloss.NewStyle().Bold(true)
				if th.StatusColor != nil {
					sectionStyle = sectionStyle.Foreground(th.StatusColor)
				}
				allLines = append(allLines, sectionStyle.Render(sec.Title))
			}
		}

		allLines = append(allLines, sec.Lines...)
	}

	if !dv.HideCursor && len(dv.Targets) > 0 {
		dv.clampSelectedTarget()
		sel := dv.Targets[dv.SelectedTarget]
		cursorPrefix := "▸ "
		if !noColor {
			cursorStyle := lipgloss.NewStyle().Bold(true)
			if th.SelectedBG != nil {
				cursorStyle = cursorStyle.Foreground(th.SelectedBG)
			} else if th.HeaderFG != nil {
				cursorStyle = cursorStyle.Foreground(th.HeaderFG)
			}
			cursorPrefix = cursorStyle.Render("▸") + " "
		}
		maxLineW := max(dv.Width-2, 1)
		for i, ln := range allLines {
			prefix := "  "
			if i == sel.LineStart {
				prefix = cursorPrefix
			}
			guttered := prefix + ln
			if dv.Width > 2 && lipgloss.Width(guttered) > maxLineW {
				guttered = clampANSITextWidth(guttered, maxLineW)
			}
			allLines[i] = guttered
		}
	}

	totalLines := len(allLines)
	visibleHeight := dv.Height - 2 // borders
	if visibleHeight < 1 {
		visibleHeight = 1
	}

	if dv.ScrollTop > totalLines-visibleHeight {
		dv.ScrollTop = totalLines - visibleHeight
	}
	if dv.ScrollTop < 0 {
		dv.ScrollTop = 0
	}

	endLine := dv.ScrollTop + visibleHeight
	if endLine > totalLines {
		endLine = totalLines
	}

	visible := allLines[dv.ScrollTop:endLine]

	return strings.Join(visible, "\n")
}

// --- CustomView interface implementation ---

// formatDetailTitle formats an interactive or static detail panel title by
// escaping control characters, falling back to schema.CollectionTitle when
// rawTitle is empty, and prepending schema.Icon when present.
func formatDetailTitle(rawTitle string, schema *DisplaySchema) string {
	headerTitle := strings.TrimSpace(escapeDiffControlChars(rawTitle))
	if headerTitle == "" && schema != nil && schema.CollectionTitle != "" {
		headerTitle = strings.TrimSpace(escapeDiffControlChars(schema.CollectionTitle))
	}
	if headerTitle != "" && schema != nil && schema.Icon != "" {
		if cleanIcon := strings.TrimSpace(escapeDiffControlChars(schema.Icon)); cleanIcon != "" {
			headerTitle = cleanIcon + " " + headerTitle
		}
	}
	return headerTitle
}

func (dv *DetailViewModel) Title() string {
	if dv == nil {
		return ""
	}
	return formatDetailTitle(dv.TitleText, dv.Schema)
}
func (dv *DetailViewModel) FooterBar() string { return "" }

// HasSchemaSection reports whether the detail configuration includes any
// section with Layout == DisplayLayoutSchema.
func (dv *DetailViewModel) HasSchemaSection() bool {
	if dv == nil || dv.Schema == nil || dv.Schema.Detail == nil {
		return false
	}
	for _, s := range dv.Schema.Detail.Sections {
		if s.Layout == DisplayLayoutSchema {
			return true
		}
	}
	return false
}

func (dv *DetailViewModel) schemaFilterCacheKey() string {
	if dv == nil {
		return ""
	}
	return strings.TrimSpace(dv.SearchQuery) + "\x00" + strings.TrimSpace(dv.Filter)
}

func restoreDetailViewInteractiveState(dst, src *DetailViewModel) {
	if dst == nil || src == nil {
		return
	}
	dst.ScrollTop = src.ScrollTop
	dst.Filter = src.Filter
	dst.SearchQuery = src.SearchQuery
	if len(src.CollapsedPaths) > 0 {
		dst.CollapsedPaths = maps.Clone(src.CollapsedPaths)
		dst.foldRev = src.foldRev + 1
	}
	dst.ensureSections(dst.Width, dst.renderedNoColor)
	if prevTarget, ok := src.selectedNavTarget(); ok && prevTarget.RelPath != "" {
		dst.selectTargetByRelPath(prevTarget.RelPath, src.SelectedTarget)
	} else {
		dst.SelectedTarget = src.SelectedTarget
		dst.clampSelectedTarget()
	}
}

func (dv *DetailViewModel) clampSelectedTarget() {
	if dv == nil || len(dv.Targets) == 0 {
		if dv != nil {
			dv.SelectedTarget = 0
		}
		return
	}
	if dv.SelectedTarget < 0 {
		dv.SelectedTarget = 0
	}
	if dv.SelectedTarget >= len(dv.Targets) {
		dv.SelectedTarget = len(dv.Targets) - 1
	}
}

func (dv *DetailViewModel) selectTargetByRelPath(relPath string, fallbackIdx int) {
	if dv == nil || len(dv.Targets) == 0 {
		if dv != nil {
			dv.SelectedTarget = 0
		}
		return
	}
	if relPath != "" {
		if fallbackIdx >= 0 && fallbackIdx < len(dv.Targets) && dv.Targets[fallbackIdx].RelPath == relPath {
			dv.SelectedTarget = fallbackIdx
			return
		}
		for i, t := range dv.Targets {
			if t.RelPath == relPath {
				dv.SelectedTarget = i
				return
			}
		}
	}
	dv.SelectedTarget = fallbackIdx
	dv.clampSelectedTarget()
}

// selectedNavTarget returns the currently selected drillable target, if any.
func (dv *DetailViewModel) selectedNavTarget() (detailNavTarget, bool) {
	if dv == nil || len(dv.Targets) == 0 {
		return detailNavTarget{}, false
	}
	dv.clampSelectedTarget()
	return dv.Targets[dv.SelectedTarget], true
}

func (dv *DetailViewModel) ensureSelectedTargetVisible() {
	if dv == nil || len(dv.Targets) == 0 {
		return
	}
	dv.clampSelectedTarget()
	t := dv.Targets[dv.SelectedTarget]
	visibleHeight := max(dv.Height-2, 1)
	if t.LineStart < dv.ScrollTop {
		dv.ScrollTop = t.LineStart
	} else if t.LineEnd >= dv.ScrollTop+visibleHeight {
		dv.ScrollTop = t.LineEnd - visibleHeight + 1
		if t.LineStart < dv.ScrollTop {
			dv.ScrollTop = t.LineStart
		}
	}
	if dv.ScrollTop < 0 {
		dv.ScrollTop = 0
	}
	if maxS := dv.MaxScroll(); dv.ScrollTop > maxS {
		dv.ScrollTop = maxS
	}
}

func (dv *DetailViewModel) stepTarget(delta int) {
	if dv == nil || delta == 0 {
		return
	}
	maxS := dv.MaxScroll()
	if len(dv.Targets) == 0 {
		if delta < 0 {
			if dv.ScrollTop > 0 {
				dv.ScrollTop--
			}
		} else if dv.ScrollTop < maxS {
			dv.ScrollTop++
		}
		return
	}
	dv.clampSelectedTarget()
	visibleHeight := max(dv.Height-2, 1)
	cur := dv.Targets[dv.SelectedTarget]
	if delta > 0 {
		if cur.LineStart >= dv.ScrollTop+visibleHeight {
			if dv.ScrollTop < maxS {
				dv.ScrollTop++
			}
			return
		}
		if dv.SelectedTarget < len(dv.Targets)-1 {
			next := dv.Targets[dv.SelectedTarget+1]
			nextScroll := min(next.LineEnd-visibleHeight+1, next.LineStart)
			if nextScroll > dv.ScrollTop+visibleHeight && dv.ScrollTop < maxS {
				dv.ScrollTop++
				return
			}
			dv.SelectedTarget++
			dv.ensureSelectedTargetVisible()
			return
		}
		if dv.ScrollTop < maxS {
			dv.ScrollTop++
		}
		return
	}
	if cur.LineEnd < dv.ScrollTop {
		if dv.ScrollTop > 0 {
			dv.ScrollTop--
		}
		return
	}
	if dv.SelectedTarget > 0 {
		prev := dv.Targets[dv.SelectedTarget-1]
		if prev.LineStart+visibleHeight < dv.ScrollTop && dv.ScrollTop > 0 {
			dv.ScrollTop--
			return
		}
		dv.SelectedTarget--
		dv.ensureSelectedTargetVisible()
		return
	}
	if dv.ScrollTop > 0 {
		dv.ScrollTop--
	}
}

// MaxScroll returns the maximum top-line scroll offset for the detail viewport.
func (dv *DetailViewModel) MaxScroll() int {
	if dv == nil {
		return 0
	}
	totalLines := 0
	for _, sec := range dv.Sections {
		totalLines++
		if sec.Title != "" {
			totalLines++
		}
		totalLines += len(sec.Lines)
	}
	visibleHeight := max(dv.Height-2, 1)
	return max(totalLines-visibleHeight, 0)
}

// ToggleAllSchemaFolds collapses or expands nested property subtrees across all
// schema sections in interactive detail mode.
func (dv *DetailViewModel) ToggleAllSchemaFolds() bool {
	if !dv.HasSchemaSection() || dv.Object == nil {
		return false
	}
	hiddenSet := make(map[string]bool, len(dv.Schema.Detail.HiddenFields))
	for _, h := range dv.Schema.Detail.HiddenFields {
		hiddenSet[h] = true
	}
	for name, hint := range dv.Schema.ColumnHints {
		if hint.Hidden {
			hiddenSet[name] = true
		}
	}
	if dv.Schema.Detail.TitleField != "" {
		hiddenSet[dv.Schema.Detail.TitleField] = true
	}

	var allPaths []string
	for _, s := range dv.Schema.Detail.Sections {
		if s.Layout != DisplayLayoutSchema {
			continue
		}
		var visible []string
		for _, f := range s.Fields {
			if !hiddenSet[f] && dv.Object[f] != nil {
				visible = append(visible, f)
			}
		}
		for _, f := range visible {
			docFields := ExtractSchemaDocFields(dv.Object[f], defaultMaxSchemaDocDepth, s.ColumnOrder)
			if len(visible) > 1 {
				docFields = prefixSchemaDocPaths(docFields, f)
			}
			allPaths = append(allPaths, CollectExpandableSchemaPaths(docFields)...)
		}
	}
	if len(allPaths) == 0 {
		return false
	}
	if dv.CollapsedPaths == nil {
		dv.CollapsedPaths = make(map[string]bool, len(allPaths))
	}
	anyExpanded := false
	for _, p := range allPaths {
		if !dv.CollapsedPaths[p] {
			anyExpanded = true
			break
		}
	}
	if anyExpanded {
		for _, p := range allPaths {
			dv.CollapsedPaths[p] = true
		}
	} else {
		clear(dv.CollapsedPaths)
	}
	dv.foldRev++
	dv.ScrollTop = 0
	dv.ensureSections(dv.Width, dv.renderedNoColor)
	if len(dv.Targets) > 0 {
		dv.ensureSelectedTargetVisible()
	}
	return true
}

func (dv *DetailViewModel) HandlesSearch() bool {
	return dv.HasSchemaSection()
}
func (dv *DetailViewModel) Init() tea.Cmd       { return nil }
func (dv *DetailViewModel) SearchTitle() string { return "" }
func (dv *DetailViewModel) FlashMessage() (string, bool) {
	if dv == nil {
		return "", false
	}
	return dv.FlashMsg, dv.FlashIsError
}

// SetSize updates the detail view dimensions and rebuilds cached sections when
// the effective content width changes so scroll bounds and wrapped layouts stay
// accurate immediately after a terminal resize.
func (dv *DetailViewModel) SetSize(width, height int) {
	if dv == nil {
		return
	}
	dv.Width = width
	dv.Height = height
	dv.ensureSections(width, dv.renderedNoColor)
}

func (dv *DetailViewModel) ensureSections(width int, noColor bool) {
	if dv == nil || dv.Schema == nil || dv.Object == nil {
		return
	}
	filterKey := dv.schemaFilterCacheKey()
	var collapsed map[string]bool
	if dv.HasSchemaSection() {
		if dv.CollapsedPaths == nil {
			dv.CollapsedPaths = make(map[string]bool)
		}
		collapsed = dv.CollapsedPaths
	}
	contentWidth := max(width-4, 10)
	if contentWidth == dv.renderedWidth && noColor == dv.renderedNoColor && filterKey == dv.renderedFilter && dv.foldRev == dv.renderedFoldRev {
		return
	}
	prevRelPath := ""
	prevIdx := dv.SelectedTarget
	if cur, ok := dv.selectedNavTarget(); ok {
		prevRelPath = cur.RelPath
	}
	cfg := DetailRenderConfig{
		Theme:             CurrentTheme(),
		NoColor:           noColor,
		ColumnHints:       dv.Schema.ColumnHints,
		SchemaFilter:      strings.TrimSpace(dv.Filter),
		SchemaSearchQuery: strings.TrimSpace(dv.SearchQuery),
		SchemaCollapsed:   collapsed,
	}
	_, dv.Sections = buildDetailSections(dv.Object, dv.Schema, contentWidth, cfg)
	dv.Targets = flattenDetailTargets(dv.Sections)
	dv.selectTargetByRelPath(prevRelPath, prevIdx)
	dv.renderedWidth = contentWidth
	dv.renderedNoColor = noColor
	dv.renderedFilter = filterKey
	dv.renderedFoldRev = dv.foldRev
}

func (dv *DetailViewModel) Render(width, height int, noColor bool) string {
	hasActiveQuery := strings.TrimSpace(dv.Filter) != "" || strings.TrimSpace(dv.SearchQuery) != ""
	dv.ensureSections(width, noColor)
	dv.Width = width
	dv.Height = height
	if hasActiveQuery && len(dv.Sections) == 0 {
		return "  (no matches)"
	}
	return renderDetailView(dv, nil, noColor)
}

func (dv *DetailViewModel) RowCount() (count int, selected int, label string) {
	lbl := "detail"
	count = 1
	selected = 1
	if dv != nil {
		if !dv.HideCursor && len(dv.Targets) > 0 {
			dv.clampSelectedTarget()
			count = len(dv.Targets)
			selected = dv.SelectedTarget + 1
			lbl = fmt.Sprintf("detail: %d/%d", selected, count)
		}
		if dv.SearchQuery != "" {
			lbl += " /" + dv.SearchQuery
		}
		if dv.Filter != "" {
			lbl += " f:" + dv.Filter
		}
	}
	return count, selected, lbl
}

func (dv *DetailViewModel) Update(_ tea.Msg) (CustomView, tea.Cmd) {
	return dv, nil // detail view has no async messages
}

// ---------------------------------------------------------------------------
// Nested table helpers
// ---------------------------------------------------------------------------

// extractNestedTable checks whether v is a homogeneous slice of string-keyed maps.
// If so it returns the rows and an ordered list of column names, applying
// columnOrder to put preferred columns first. Returns (nil, nil) otherwise.
func extractNestedTable(v interface{}, columnOrder []string) ([]map[string]interface{}, []string) {
	rows, cols, _ := extractNestedTableLimited(v, columnOrder, 0)
	return rows, cols
}

func extractNestedTableLimited(v interface{}, columnOrder []string, maxRows int) ([]map[string]interface{}, []string, int) {
	if v == nil {
		return nil, nil, 0
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, nil, 0
	}
	totalLen := rv.Len()
	if totalLen == 0 {
		return nil, nil, 0
	}

	limit := totalLen
	extraRows := 0
	if maxRows > 0 && limit > maxRows {
		extraRows = limit - maxRows
		limit = maxRows
	}

	rows := make([]map[string]interface{}, 0, limit)
	colSet := map[string]bool{}

	for i := range limit {
		elem := rv.Index(i)
		if !elem.IsValid() {
			return nil, nil, 0
		}
		m, mOK := coerceDetailMap(elem.Interface())
		if !mOK {
			return nil, nil, 0
		}
		rows = append(rows, m)
		for k := range m {
			colSet[k] = true
		}
	}
	if len(colSet) == 0 {
		return nil, nil, 0
	}

	var cols []string
	used := map[string]bool{}
	for _, c := range columnOrder {
		if colSet[c] && !used[c] {
			cols = append(cols, c)
			used[c] = true
		}
	}
	remaining := make([]string, 0, len(colSet))
	for c := range colSet {
		if !used[c] {
			remaining = append(remaining, c)
		}
	}
	sort.Strings(remaining)
	cols = append(cols, remaining...)
	return rows, cols, extraRows
}

// renderInlineColumnarTable renders a list of maps as a compact columnar table.
func renderInlineColumnarTable(cols []string, rows []map[string]interface{}, width int, th *Theme) []string {
	themeVal := CurrentTheme()
	if th != nil {
		themeVal = *th
	}
	return renderInlineColumnarTableWith(cols, rows, width, DetailRenderConfig{Theme: themeVal})
}

func renderInlineColumnarTableWith(cols []string, rows []map[string]interface{}, width int, cfg DetailRenderConfig) []string {
	if len(cols) == 0 || len(rows) == 0 {
		return nil
	}
	if len(cfg.ColumnHints) > 0 {
		visibleCols := make([]string, 0, len(cols))
		for _, c := range cols {
			if cfg.ColumnHints[c].Hidden {
				continue
			}
			visibleCols = append(visibleCols, c)
		}
		if len(visibleCols) == 0 {
			return nil
		}
		cols = visibleCols
	}
	headerStyle := lipgloss.NewStyle().Bold(true)
	if cfg.Theme.HeaderFG != nil {
		headerStyle = headerStyle.Foreground(cfg.Theme.HeaderFG)
	}
	styles := formatter.StylesFromColors(TableColorsFromTheme(cfg.Theme))

	displayHeaders := make([]string, len(cols))
	colWidths := make([]int, len(cols))
	for i, c := range cols {
		hdr := c
		if h, ok := cfg.ColumnHints[c]; ok && h.DisplayName != "" {
			hdr = h.DisplayName
		}
		if cfg.EscapeControls {
			hdr = escapeDiffControlChars(hdr)
		}
		displayHeaders[i] = hdr
		colWidths[i] = runewidth.StringWidth(hdr)
	}

	rawCells := make([][]string, len(rows))
	cellValues := make([][]string, len(rows))
	for r, row := range rows {
		rawCells[r] = make([]string, len(cols))
		cellValues[r] = make([]string, len(cols))
		for c, col := range cols {
			var raw string
			if cellVal := row[col]; cellVal != nil {
				if str, ok := cellVal.(string); ok && len(str) > maxDecodePreviewBytes && (cfg.MaxCollectionItems > 0 || cfg.MaxTextLines > 0) {
					trimmed, _ := clampPreviewBytes(str)
					cellVal = trimmed
				}
				raw = formatter.Stringify(cellVal)
			}
			rawCells[r][c] = raw
			formatted := raw
			if h, ok := cfg.ColumnHints[col]; ok && h.Format != "" {
				formatted = formatter.FormatSemanticValue(raw, h, cfg.NoColor)
			}
			if cfg.EscapeControls {
				formatted = escapeDiffControlChars(formatted)
			}
			cellValues[r][c] = formatted
			if w := runewidth.StringWidth(formatted); w > colWidths[c] {
				colWidths[c] = w
			}
		}
	}

	maxSingleColW := width
	if maxSingleColW < 3 {
		maxSingleColW = 3
	}
	for i, w := range colWidths {
		if w > maxSingleColW {
			colWidths[i] = maxSingleColW
		}
	}

	gap := 2
	totalWidth := 0
	for _, w := range colWidths {
		totalWidth += w
	}
	totalWidth += gap * (len(colWidths) - 1)
	if totalWidth > width {
		excess := totalWidth - width
		for excess > 0 {
			maxIdx, maxW := 0, 0
			for i, w := range colWidths {
				if w > maxW {
					maxIdx, maxW = i, w
				}
			}
			if maxW <= 3 {
				break
			}
			colWidths[maxIdx]--
			excess--
		}
	}

	sep := strings.Repeat(" ", gap)
	headerParts := make([]string, 0, len(cols))
	for i, hdr := range displayHeaders {
		cell := truncatePlain(hdr, colWidths[i])
		if pad := colWidths[i] - runewidth.StringWidth(cell); pad > 0 {
			cell += strings.Repeat(" ", pad)
		}
		if cfg.NoColor {
			headerParts = append(headerParts, cell)
		} else {
			headerParts = append(headerParts, headerStyle.Render(cell))
		}
	}
	lines := []string{strings.Join(headerParts, sep)}

	for r, cells := range cellValues {
		parts := make([]string, 0, len(cells))
		for i, val := range cells {
			cell := truncatePlain(val, colWidths[i])
			if pad := colWidths[i] - runewidth.StringWidth(cell); pad > 0 {
				cell += strings.Repeat(" ", pad)
			}
			if cfg.NoColor {
				parts = append(parts, cell)
			} else {
				hint := cfg.ColumnHints[cols[i]]
				parts = append(parts, formatter.StyleSemanticCell(cell, rawCells[r][i], hint, false, styles))
			}
		}
		lines = append(lines, strings.Join(parts, sep))
	}
	return lines
}
