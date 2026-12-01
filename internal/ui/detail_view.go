package ui

import (
	"fmt"
	"maps"
	"reflect"
	"sort"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	runewidth "github.com/mattn/go-runewidth"

	"github.com/oakwood-commons/kvx/internal/formatter"
)

// DetailRenderConfig holds explicit theme, color, and column-hint settings so
// detail section renderers never mutate or race on process-global state.
type DetailRenderConfig struct {
	Theme       Theme
	NoColor     bool
	ColumnHints map[string]formatter.ColumnHint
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

// DetailViewModel holds state for the sectioned detail rendering of a single object.
type DetailViewModel struct {
	Object          map[string]interface{} // The object being displayed
	Schema          *DisplaySchema         // Schema used to build sections
	Sections        []renderedSection      // Pre-computed rendered sections
	TitleText       string                 // Header title (from TitleField)
	ScrollTop       int                    // First visible line
	Width           int                    // Available width
	Height          int                    // Available height
	renderedNoColor bool                   // Whether Sections were rendered with NoColor
}

// renderedSection is a pre-computed section of the detail view.
type renderedSection struct {
	Title  string   // Section heading (may be empty)
	Lines  []string // Rendered lines
	Layout string   // Layout type for reference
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
		TitleText:       titleText,
		Width:           width,
		Height:          height,
		renderedNoColor: cfg.NoColor,
	}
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
	var titleText string
	if schema.Detail.TitleField != "" {
		titleText = formatter.Stringify(obj[schema.Detail.TitleField])
	}

	hiddenSet := make(map[string]bool, len(schema.Detail.HiddenFields))
	for _, h := range schema.Detail.HiddenFields {
		hiddenSet[h] = true
	}
	for name, hint := range cfg.ColumnHints {
		if hint.Hidden {
			hiddenSet[name] = true
		}
	}
	if schema.Detail.TitleField != "" {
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
		Theme:       th,
		NoColor:     opts.NoColor,
		ColumnHints: mergedHints,
	}

	titleText, sections := buildDetailSections(obj, schema, contentWidth, cfg)

	headerTitle := titleText
	if headerTitle == "" && schema.CollectionTitle != "" {
		headerTitle = schema.CollectionTitle
	}
	if headerTitle != "" && schema.Icon != "" {
		headerTitle = schema.Icon + " " + headerTitle
	}
	if headerTitle == "" && len(sections) == 0 && strings.TrimSpace(opts.FooterHint) == "" {
		return ""
	}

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
	rs := renderedSection{
		Title:  section.Title,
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
	default: // table
		rs.Lines = renderTableSectionWith(obj, section.Fields, width, hidden, section.ColumnOrder, cfg)
	}

	return rs
}

// renderInlineSection renders fields as "value1 · value2 · value3".
func renderInlineSection(obj map[string]interface{}, fields []string, width int, hidden map[string]bool) []string {
	return renderInlineSectionWith(obj, fields, width, hidden, DetailRenderConfig{Theme: CurrentTheme()})
}

func renderInlineSectionWith(obj map[string]interface{}, fields []string, width int, hidden map[string]bool, cfg DetailRenderConfig) []string {
	type inlinePart struct {
		raw       string
		formatted string
		hint      formatter.ColumnHint
	}

	var parts []inlinePart
	for _, f := range fields {
		if hidden[f] {
			continue
		}
		v := obj[f]
		if v == nil {
			continue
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

	if cfg.NoColor {
		if runewidth.StringWidth(plainLine) > width {
			if width <= 3 {
				plainLine = runewidth.Truncate(plainLine, width, "")
			} else {
				plainLine = runewidth.Truncate(plainLine, width-3, "") + "..."
			}
		}
		return []string{plainLine}
	}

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
	return []string{line}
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
	for _, f := range fields {
		if hidden[f] {
			continue
		}
		v := obj[f]
		if v == nil {
			continue
		}
		text := stringifyParagraphValue(v)
		if text == "" {
			continue
		}
		for _, paragraph := range strings.Split(text, "\n") {
			lines = append(lines, wrapParagraphWithInlineCode(paragraph, width, cfg)...)
		}
	}
	return lines
}

type inlineSpan struct {
	text   string
	isCode bool
}

type styledWord struct {
	spans []inlineSpan
	width int
}

func wrapParagraphWithInlineCode(paragraph string, width int, cfg DetailRenderConfig) []string {
	if paragraph == "" {
		return []string{""}
	}
	if !strings.ContainsRune(paragraph, '`') {
		wrapped := wrapPlainWithHardBreak(paragraph, width)
		return strings.Split(wrapped, "\n")
	}

	spans := parseInlineCodeSpans(paragraph)
	words := tokenizeStyledWords(spans)
	if len(words) == 0 {
		return []string{""}
	}

	var wrappedLines [][]styledWord
	var current []styledWord
	currentWidth := 0

	for _, w := range words {
		if width > 0 && w.width > width && len(current) == 0 {
			for _, chunk := range splitOversizedStyledWord(w, width) {
				wrappedLines = append(wrappedLines, []styledWord{chunk})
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
			if w.width > width {
				for _, chunk := range splitOversizedStyledWord(w, width) {
					wrappedLines = append(wrappedLines, []styledWord{chunk})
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
		wrappedLines = append(wrappedLines, current)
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
	return out
}

func wrapPlainWithHardBreak(text string, width int) string {
	if width <= 0 || runewidth.StringWidth(text) <= width {
		return text
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return text
	}
	var lines []string
	current := ""
	for _, word := range words {
		if runewidth.StringWidth(word) > width {
			if current != "" {
				lines = append(lines, current)
				current = ""
			}
			lines = append(lines, hardBreakPlainString(word, width)...)
			continue
		}
		if current == "" {
			current = word
			continue
		}
		candidate := current + " " + word
		if runewidth.StringWidth(candidate) > width {
			lines = append(lines, current)
			current = word
		} else {
			current = candidate
		}
	}
	if current != "" {
		lines = append(lines, current)
	}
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
	for _, f := range fields {
		if hidden[f] {
			continue
		}
		val := obj[f]
		if val == nil {
			continue
		}
		switch v := val.(type) {
		case string:
			s := stringifyCodeBlockValue(v)
			if s != "" {
				rawBlocks = append(rawBlocks, s)
			}
		case []any:
			var elemLines []string
			for _, elem := range v {
				s := stringifyCodeBlockValue(elem)
				if s != "" {
					elemLines = append(elemLines, s)
				}
			}
			if len(elemLines) > 0 {
				rawBlocks = append(rawBlocks, strings.Join(elemLines, "\n"))
			}
		default:
			rv := reflect.ValueOf(val)
			if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
				var elemLines []string
				for i := range rv.Len() {
					s := stringifyCodeBlockValue(rv.Index(i).Interface())
					if s != "" {
						elemLines = append(elemLines, s)
					}
				}
				if len(elemLines) > 0 {
					rawBlocks = append(rawBlocks, strings.Join(elemLines, "\n"))
				}
			} else {
				s := stringifyCodeBlockValue(val)
				if s != "" {
					rawBlocks = append(rawBlocks, s)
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
	for blockIdx, block := range rawBlocks {
		if blockIdx > 0 {
			out = append(out, "")
		}
		for _, rawLine := range strings.Split(block, "\n") {
			if strings.TrimSpace(rawLine) == "" {
				out = append(out, "")
				continue
			}
			wrapped := wrapCodeLine(rawLine, codeWidth)
			trimmedFirst := strings.TrimLeft(rawLine, " \t")
			isComment := strings.HasPrefix(trimmedFirst, "#")
			isCommand := strings.HasPrefix(trimmedFirst, "$ ") || trimmedFirst == "$"

			for segIdx, seg := range wrapped {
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
		if cfg.NoColor {
			return " " + s + " "
		}
		return badgeStyle.Render(s)
	}

	var badges []string
	for _, f := range fields {
		if hidden[f] {
			continue
		}
		val := obj[f]
		switch v := val.(type) {
		case []interface{}:
			for _, elem := range v {
				badges = append(badges, renderBadge(formatter.Stringify(elem)))
			}
		case string:
			badges = append(badges, renderBadge(v))
		default:
			if val == nil {
				break
			}
			rv := reflect.ValueOf(val)
			if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
				for i := range rv.Len() {
					badges = append(badges, renderBadge(formatter.Stringify(rv.Index(i).Interface())))
				}
			} else {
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
	return lines
}

// renderTableSection renders fields as KEY/VALUE rows.
// When a field contains []map[string]any, it renders an inline columnar table
// instead of the placeholder "[N items]" text.
func renderTableSection(obj map[string]interface{}, fields []string, width int, hidden map[string]bool, columnOrder []string) []string {
	return renderTableSectionWith(obj, fields, width, hidden, columnOrder, DetailRenderConfig{Theme: CurrentTheme()})
}

func renderTableSectionWith(obj map[string]interface{}, fields []string, width int, hidden map[string]bool, columnOrder []string, cfg DetailRenderConfig) []string {
	styles := formatter.StylesFromColors(TableColorsFromTheme(cfg.Theme))
	keyStyle := lipgloss.NewStyle()
	if cfg.Theme.KeyColor != nil {
		keyStyle = keyStyle.Foreground(cfg.Theme.KeyColor)
	}

	maxKeyLen := 0
	for _, f := range fields {
		if hidden[f] {
			continue
		}
		label := f
		if h, ok := cfg.ColumnHints[f]; ok && h.DisplayName != "" {
			label = h.DisplayName
		}
		if w := runewidth.StringWidth(label); w > maxKeyLen {
			maxKeyLen = w
		}
	}
	if maxKeyLen > width/3 && width/3 >= 3 {
		maxKeyLen = width / 3
	}

	var lines []string
	for _, f := range fields {
		if hidden[f] {
			continue
		}
		v := obj[f]
		if v == nil {
			continue
		}

		if rows, cols := extractNestedTable(v, columnOrder); rows != nil {
			tbl := renderInlineColumnarTableWith(cols, rows, width, cfg)
			lines = append(lines, tbl...)
			continue
		}

		key := f
		if h, ok := cfg.ColumnHints[f]; ok && h.DisplayName != "" {
			key = h.DisplayName
		}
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
		hint := cfg.ColumnHints[f]
		var val string
		rawScalar := formatter.Stringify(v)
		if hint.Format != "" {
			val = formatter.FormatSemanticValue(rawScalar, hint, cfg.NoColor)
			if runewidth.StringWidth(val) > valMaxW {
				val = runewidth.Truncate(val, valMaxW-3, "") + "..."
			}
		} else {
			val = stringifyValue(v, valMaxW)
		}

		if cfg.NoColor {
			lines = append(lines, key+"  "+val)
		} else {
			styledVal := formatter.StyleSemanticCell(val, rawScalar, hint, false, styles)
			lines = append(lines, keyStyle.Render(key)+"  "+styledVal)
		}
	}
	return lines
}

// stringifyValue converts a value to a display string with width limiting.
func stringifyValue(v interface{}, maxWidth int) string {
	if maxWidth < 3 {
		maxWidth = 3
	}
	switch val := v.(type) {
	case []interface{}:
		parts := make([]string, 0, len(val))
		for _, elem := range val {
			parts = append(parts, formatter.Stringify(elem))
		}
		s := "[" + strings.Join(parts, ", ") + "]"
		if runewidth.StringWidth(s) > maxWidth {
			s = runewidth.Truncate(s, maxWidth-3, "") + "..."
		}
		return s
	case map[string]interface{}:
		return fmt.Sprintf("{%d keys}", len(val))
	default:
		s := formatter.Stringify(v)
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

func (dv *DetailViewModel) Title() string {
	if dv == nil {
		return ""
	}
	return dv.TitleText
}
func (dv *DetailViewModel) FooterBar() string            { return "" }
func (dv *DetailViewModel) HandlesSearch() bool          { return false }
func (dv *DetailViewModel) Init() tea.Cmd                { return nil }
func (dv *DetailViewModel) SearchTitle() string          { return "" }
func (dv *DetailViewModel) FlashMessage() (string, bool) { return "", false }

func (dv *DetailViewModel) Render(width, height int, noColor bool) string {
	if dv.Schema != nil && dv.Object != nil && (width != dv.Width || noColor != dv.renderedNoColor) {
		contentWidth := width - 4
		if contentWidth < 10 {
			contentWidth = 10
		}
		cfg := DetailRenderConfig{
			Theme:       CurrentTheme(),
			NoColor:     noColor,
			ColumnHints: dv.Schema.ColumnHints,
		}
		_, dv.Sections = buildDetailSections(dv.Object, dv.Schema, contentWidth, cfg)
		dv.renderedNoColor = noColor
	}
	dv.Width = width
	dv.Height = height
	return renderDetailView(dv, nil, noColor)
}

func (dv *DetailViewModel) RowCount() (count int, selected int, label string) {
	return 1, 1, "detail"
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
	if v == nil {
		return nil, nil
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, nil
	}
	if rv.Len() == 0 {
		return nil, nil
	}

	rows := make([]map[string]interface{}, 0, rv.Len())
	colSet := map[string]bool{}

	for i := range rv.Len() {
		elem := rv.Index(i)
		if !elem.IsValid() {
			return nil, nil
		}
		m, mOK := coerceDetailMap(elem.Interface())
		if !mOK {
			return nil, nil
		}
		rows = append(rows, m)
		for k := range m {
			colSet[k] = true
		}
	}
	if len(colSet) == 0 {
		return nil, nil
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
	return rows, cols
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
			if row[col] != nil {
				raw = formatter.Stringify(row[col])
			}
			rawCells[r][c] = raw
			formatted := raw
			if h, ok := cfg.ColumnHints[col]; ok && h.Format != "" {
				formatted = formatter.FormatSemanticValue(raw, h, cfg.NoColor)
			}
			cellValues[r][c] = formatted
			if w := runewidth.StringWidth(formatted); w > colWidths[c] {
				colWidths[c] = w
			}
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
