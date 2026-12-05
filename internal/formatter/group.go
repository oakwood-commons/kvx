package formatter

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
)

var stringerType = reflect.TypeFor[fmt.Stringer]()

// DefaultEmptyGroupLabel is used when a row has a blank or missing groupBy value.
const DefaultEmptyGroupLabel = "Other"

// RowGroup represents an ordered partition of rows sharing a groupBy value.
type RowGroup struct {
	Label   string
	Indices []int
}

// PartitionColumnarGroups partitions row indices by groupByField in first-seen order.
// Returns (nil, false) when groupByField is empty or absent from columns.
func PartitionColumnarGroups(columns []string, rows [][]string, groupByField string) ([]RowGroup, bool) {
	field := strings.TrimSpace(groupByField)
	if field == "" || len(columns) == 0 || len(rows) == 0 {
		return nil, false
	}
	colIdx := slices.Index(columns, field)
	if colIdx < 0 {
		return nil, false
	}

	var groups []RowGroup
	groupIdxByLabel := make(map[string]int)
	for i, row := range rows {
		raw := ""
		if colIdx < len(row) {
			raw = EscapeControlChars(strings.TrimSpace(row[colIdx]))
		}
		if raw == "" {
			raw = DefaultEmptyGroupLabel
		}
		if gIdx, exists := groupIdxByLabel[raw]; exists {
			groups[gIdx].Indices = append(groups[gIdx].Indices, i)
		} else {
			groupIdxByLabel[raw] = len(groups)
			groups = append(groups, RowGroup{
				Label:   raw,
				Indices: []int{i},
			})
		}
	}
	return groups, len(groups) > 0
}

// PartitionObjectGroups partitions a slice of object maps by groupByField in first-seen order.
// Returns (nil, false) when groupByField is empty or no element contains that key.
func PartitionObjectGroups(arr []any, groupByField string) ([]RowGroup, bool) {
	field := strings.TrimSpace(groupByField)
	if field == "" || len(arr) == 0 {
		return nil, false
	}

	hasField := false
	for _, elem := range arr {
		if m, ok := toObjectMap(elem); ok {
			if _, exists := m[field]; exists {
				hasField = true
				break
			}
		}
	}
	if !hasField {
		return nil, false
	}

	var groups []RowGroup
	groupIdxByLabel := make(map[string]int)
	for i, elem := range arr {
		raw := ""
		if m, ok := toObjectMap(elem); ok {
			raw = EscapeControlChars(strings.TrimSpace(Stringify(m[field])))
		}
		if raw == "" {
			raw = DefaultEmptyGroupLabel
		}
		if gIdx, exists := groupIdxByLabel[raw]; exists {
			groups[gIdx].Indices = append(groups[gIdx].Indices, i)
		} else {
			groupIdxByLabel[raw] = len(groups)
			groups = append(groups, RowGroup{
				Label:   raw,
				Indices: []int{i},
			})
		}
	}
	return groups, len(groups) > 0
}

// ShouldAutoHideGroupColumn reports whether groupByField should be hidden inside
// grouped tables so it is not repeated in every row. Returns false when
// keepGroupColumn is true, when groupByField is already hidden, or when hiding
// it would leave zero visible columns.
func ShouldAutoHideGroupColumn(columns []string, groupByField string, hiddenColumns []string, hints map[string]ColumnHint, keepGroupColumn bool) bool {
	field := strings.TrimSpace(groupByField)
	if field == "" || keepGroupColumn {
		return false
	}
	hiddenSet := make(map[string]bool, len(hiddenColumns))
	for _, h := range hiddenColumns {
		hiddenSet[h] = true
	}
	for name, h := range hints {
		if h.Hidden {
			hiddenSet[name] = true
		}
	}
	if hiddenSet[field] {
		return false
	}

	remainingVisible := 0
	foundField := false
	for _, col := range columns {
		if col == field {
			foundField = true
			continue
		}
		if !hiddenSet[col] {
			remainingVisible++
		}
	}
	return foundField && remainingVisible > 0
}

// RenderGroupHeader renders a themed, NoColor-safe section header spanning up to width.
func RenderGroupHeader(label string, width int, noColor bool, styles RenderStyles) string {
	safeLabel := EscapeControlChars(strings.TrimSpace(label))
	if safeLabel == "" {
		safeLabel = DefaultEmptyGroupLabel
	}
	titleStyle := styles.StatusColor.Bold(true)

	if width <= 0 {
		if noColor {
			return "── " + safeLabel
		}
		return styles.Separator.Render("── ") + titleStyle.Render(safeLabel)
	}
	if width <= 4 {
		t := truncate(safeLabel, width)
		if noColor {
			return t
		}
		return titleStyle.Render(t)
	}

	labelW := lipgloss.Width(safeLabel)
	if labelW+3 >= width {
		t := truncate(safeLabel, width-3)
		if noColor {
			return "── " + t
		}
		return styles.Separator.Render("── ") + titleStyle.Render(t)
	}

	dashes := width - labelW - 4
	tail := " " + strings.Repeat("─", dashes)
	if noColor {
		return "── " + safeLabel + tail
	}
	return styles.Separator.Render("── ") + titleStyle.Render(safeLabel) + styles.Separator.Render(tail)
}

// FormatSummaryFooter formats a summary footer string within optional width bounds,
// escaping control characters and styling with styles.Footer when noColor is false.
func FormatSummaryFooter(summaryFooter string, width int, noColor bool, styles RenderStyles) string {
	normalized := strings.ReplaceAll(summaryFooter, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	if strings.TrimSpace(normalized) == "" {
		return ""
	}

	rawLines := strings.Split(strings.TrimSpace(normalized), "\n")
	var outLines []string
	for _, rawLine := range rawLines {
		safeLine := EscapeControlChars(strings.TrimSpace(rawLine))
		if safeLine == "" {
			outLines = append(outLines, "")
			continue
		}
		wrapped := wrapFooterText(safeLine, width)
		for _, wl := range wrapped {
			if noColor {
				outLines = append(outLines, wl)
			} else {
				outLines = append(outLines, styles.Footer.Render(wl))
			}
		}
	}
	return strings.Join(outLines, "\n")
}

// AppendSummaryFooter appends summaryFooter cleanly below rendered human output.
// When hasBottomBorder is true (for example, after a rounded box border), the
// summary line appears directly on the next line; otherwise a blank separator
// line precedes it so raw table/list rows remain visually distinct.
func AppendSummaryFooter(rendered, summaryFooter string, hasBottomBorder bool, width int, noColor bool, styles RenderStyles) string {
	formatted := FormatSummaryFooter(summaryFooter, width, noColor, styles)
	if formatted == "" {
		return rendered
	}
	if strings.TrimSpace(rendered) == "" {
		return formatted + "\n"
	}
	trimmedRendered := strings.TrimRight(rendered, "\n")
	if hasBottomBorder {
		return trimmedRendered + "\n" + formatted + "\n"
	}
	return trimmedRendered + "\n\n" + formatted + "\n"
}

func wrapFooterText(text string, width int) []string {
	if width <= 0 || lipgloss.Width(text) <= width {
		return []string{text}
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{""}
	}

	var lines []string
	cur := ""
	for _, word := range words {
		if lipgloss.Width(word) > width {
			if cur != "" {
				lines = append(lines, cur)
				cur = ""
			}
			for rem := word; rem != ""; {
				chunk, rest := splitAtDisplayWidth(rem, width)
				lines = append(lines, chunk)
				rem = rest
			}
			continue
		}
		if cur == "" {
			cur = word
			continue
		}
		cand := cur + " " + word
		if lipgloss.Width(cand) <= width {
			cur = cand
		} else {
			lines = append(lines, cur)
			cur = word
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

func splitAtDisplayWidth(s string, maxWidth int) (chunk, rest string) {
	if maxWidth <= 0 || s == "" {
		return "", s
	}
	cur := 0
	for i, r := range s {
		rw := lipgloss.Width(string(r))
		if cur+rw > maxWidth {
			if i == 0 {
				return string(r), s[len(string(r)):]
			}
			return s[:i], s[i:]
		}
		cur += rw
	}
	return s, ""
}

// IsObjectContainerElementType reports whether a slice/array element type can
// hold structured records (string-keyed maps, non-Stringer structs, or open
// interfaces) rather than scalar values.
func IsObjectContainerElementType(t reflect.Type) bool {
	if t == nil {
		return false
	}
	for t.Kind() == reflect.Pointer {
		if t.Implements(stringerType) {
			return false
		}
		t = t.Elem()
	}
	if t.Implements(stringerType) {
		return false
	}
	switch t.Kind() { //nolint:exhaustive // non-container kinds are scalars
	case reflect.Map:
		return t.Key().Kind() == reflect.String
	case reflect.Struct, reflect.Interface:
		return true
	default:
		return false
	}
}

// ShouldAppendSummaryFooter reports whether node represents structured data
// eligible for a summary footer, excluding nil, scalar values, fmt.Stringer
// values, non-empty scalar slices/arrays, and empty scalar-typed slices/arrays.
func ShouldAppendSummaryFooter(node any) bool {
	if node == nil {
		return false
	}
	rv := reflect.ValueOf(node)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return false
		}
		if rv.Kind() == reflect.Pointer {
			if _, ok := rv.Interface().(fmt.Stringer); ok {
				return false
			}
		}
		rv = rv.Elem()
	}
	if _, ok := rv.Interface().(fmt.Stringer); ok {
		return false
	}
	switch rv.Kind() { //nolint:exhaustive // non-container kinds are scalars
	case reflect.Map, reflect.Struct:
		return true
	case reflect.Slice, reflect.Array:
		if rv.Len() == 0 {
			return IsObjectContainerElementType(rv.Type().Elem())
		}
		for i := range rv.Len() {
			if !isScalarSummaryElement(rv.Index(i).Interface()) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func isScalarSummaryElement(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return true
		}
		if rv.Kind() == reflect.Pointer {
			if _, ok := rv.Interface().(fmt.Stringer); ok {
				return true
			}
		}
		rv = rv.Elem()
	}
	if _, ok := rv.Interface().(fmt.Stringer); ok {
		return true
	}
	switch rv.Kind() { //nolint:exhaustive // non-container kinds are scalars
	case reflect.Map, reflect.Slice, reflect.Array, reflect.Struct:
		return false
	default:
		return true
	}
}
