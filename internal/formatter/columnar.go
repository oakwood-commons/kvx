package formatter

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
)

// TableFormatOptions configures overall table rendering behavior.
type TableFormatOptions struct {
	// ArrayStyle controls how array indices are displayed:
	//   "index" = [0], [1], [2]; "numbered" = 1, 2, 3 (default); "bullet" = •; "none" = no index
	ArrayStyle string

	// ColumnarMode controls when arrays render as multi-column tables:
	//   "auto" = detect homogeneous arrays (default); "always" = force; "never" = KEY/VALUE only
	ColumnarMode string

	// ColumnOrder specifies preferred column order for columnar tables.
	ColumnOrder []string

	// HiddenColumns specifies columns to omit from columnar tables.
	HiddenColumns []string

	// SelectColumns, when non-empty, means "show only these columns".
	// Any column not in this list is automatically hidden.
	// The column order is also derived from this list.
	SelectColumns []string

	// ColumnHints provides per-column display hints derived from a JSON Schema.
	// Keys are the original JSON field names.
	ColumnHints map[string]ColumnHint

	// GroupByField partitions rows into sections by this field name, preserving
	// first-seen group order and hiding the redundant column unless KeepGroupColumn is true.
	GroupByField string

	// KeepGroupColumn preserves GroupByField as a visible column inside grouped tables.
	KeepGroupColumn bool

	// SummaryFooter is an optional summary line rendered beneath human output modes.
	SummaryFooter string
}

// TableOptions aliases TableFormatOptions for callers referencing formatter.TableOptions.
type TableOptions = TableFormatOptions

// DefaultTableFormatOptions returns sensible defaults for table formatting.
func DefaultTableFormatOptions() TableFormatOptions {
	return TableFormatOptions{
		ArrayStyle:   "numbered",
		ColumnarMode: "auto",
	}
}

// ApplySelectColumns resolves SelectColumns against the actual column names.
// When SelectColumns is non-empty, any column not in the set is appended to
// HiddenColumns and ColumnOrder is set to SelectColumns.
func (opts *TableFormatOptions) ApplySelectColumns(columns []string) {
	if len(opts.SelectColumns) == 0 {
		return
	}
	selected := make(map[string]bool, len(opts.SelectColumns))
	for _, c := range opts.SelectColumns {
		selected[c] = true
	}
	hidden := make(map[string]bool, len(opts.HiddenColumns))
	for _, c := range opts.HiddenColumns {
		hidden[c] = true
	}
	for _, c := range columns {
		if !selected[c] && !hidden[c] {
			opts.HiddenColumns = append(opts.HiddenColumns, c)
		}
	}
	opts.ColumnOrder = opts.SelectColumns
}

// EffectiveColumnOrder returns SelectColumns if set, otherwise ColumnOrder.
func (opts *TableFormatOptions) EffectiveColumnOrder() []string {
	if len(opts.SelectColumns) > 0 {
		return opts.SelectColumns
	}
	return opts.ColumnOrder
}

// OrderColumns orders a set of unique field names deterministically:
//  1. Fields listed in preferredOrder (such as SelectColumns or ColumnOrder) that exist in fields.
//  2. Remaining fields ordered by ColumnHint.Priority descending (default 0),
//     with ties broken alphabetically.
func OrderColumns(fields []string, preferredOrder []string, hints map[string]ColumnHint) []string {
	if len(fields) == 0 {
		return nil
	}

	fieldSet := make(map[string]bool, len(fields))
	for _, f := range fields {
		fieldSet[f] = true
	}

	columns := make([]string, 0, len(fields))
	seen := make(map[string]bool, len(fields))
	for _, f := range preferredOrder {
		if fieldSet[f] && !seen[f] {
			columns = append(columns, f)
			seen[f] = true
		}
	}

	remaining := make([]string, 0, len(fields)-len(columns))
	for _, f := range fields {
		if !seen[f] {
			remaining = append(remaining, f)
			seen[f] = true
		}
	}

	sort.Slice(remaining, func(i, j int) bool {
		pi, pj := 0, 0
		if len(hints) > 0 {
			if h, ok := hints[remaining[i]]; ok {
				pi = h.Priority
			}
			if h, ok := hints[remaining[j]]; ok {
				pj = h.Priority
			}
		}
		if pi != pj {
			return pi > pj
		}
		return remaining[i] < remaining[j]
	})

	columns = append(columns, remaining...)
	return columns
}

// ExtractColumns inspects all object rows to compute the deterministic union of
// keys, honoring SelectColumns / ColumnOrder first, then ColumnHint.Priority
// descending, then sorted remaining keys.
func ExtractColumns(rows []map[string]any, opts TableFormatOptions) []string {
	if len(rows) == 0 {
		return nil
	}
	keySet := make(map[string]struct{})
	for _, row := range rows {
		for k := range row {
			keySet[k] = struct{}{}
		}
	}
	if len(keySet) == 0 {
		return nil
	}
	fields := make([]string, 0, len(keySet))
	for k := range keySet {
		fields = append(fields, k)
	}
	return OrderColumns(fields, opts.EffectiveColumnOrder(), opts.ColumnHints)
}

func formatRowsWithHints(columns []string, rows [][]string, hints map[string]ColumnHint, noColor bool) [][]string {
	if len(hints) == 0 || len(columns) == 0 || len(rows) == 0 {
		return rows
	}
	hasFormat := false
	for _, col := range columns {
		if h, ok := hints[col]; ok && h.Format != "" {
			hasFormat = true
			break
		}
	}
	if !hasFormat {
		return rows
	}

	formatted := make([][]string, len(rows))
	for r, row := range rows {
		newRow := make([]string, len(row))
		for c, val := range row {
			if c < len(columns) {
				if h, ok := hints[columns[c]]; ok && h.Format != "" {
					val = FormatSemanticValue(val, h, noColor)
				}
			}
			newRow[c] = val
		}
		formatted[r] = newRow
	}
	return formatted
}

func reorderColumnarData(columns []string, rows [][]string, order []string) ([]string, [][]string) {
	if len(order) == 0 || len(columns) == 0 {
		return columns, rows
	}
	idxByName := make(map[string]int, len(columns))
	for i, c := range columns {
		idxByName[c] = i
	}
	perm := make([]int, 0, len(columns))
	used := make([]bool, len(columns))
	for _, name := range order {
		if idx, ok := idxByName[name]; ok && !used[idx] {
			perm = append(perm, idx)
			used[idx] = true
		}
	}
	for i := range columns {
		if !used[i] {
			perm = append(perm, i)
		}
	}
	newCols := make([]string, len(columns))
	for i, idx := range perm {
		newCols[i] = columns[idx]
	}
	newRows := make([][]string, len(rows))
	for r, row := range rows {
		nr := make([]string, len(perm))
		for i, idx := range perm {
			if idx < len(row) {
				nr[i] = row[idx]
			}
		}
		newRows[r] = nr
	}
	return newCols, newRows
}

// CalculateNaturalColumnarWidth calculates the natural width needed for a columnar table
// without truncation. Returns the width needed for all columns including separators.
func CalculateNaturalColumnarWidth(columns []string, rows [][]string, showRowNum bool, numRows int) int {
	return CalculateNaturalColumnarWidthWithHints(columns, rows, showRowNum, numRows, nil, nil)
}

// CalculateNaturalColumnarWidthWithHints is like CalculateNaturalColumnarWidth but
// accounts for hidden columns, display-name overrides, and MaxWidth caps from hints.
func CalculateNaturalColumnarWidthWithHints(columns []string, rows [][]string, showRowNum bool, numRows int, hints map[string]ColumnHint, hiddenColumns []string) int {
	if len(columns) == 0 {
		return 0
	}

	// Filter out hidden columns
	visCols, visRows := filterColumns(columns, rows, hiddenColumns)
	if len(visCols) == 0 {
		return 0
	}
	visRows = formatRowsWithHints(visCols, visRows, hints, false)

	sepWidth := 2

	// Calculate row number column width
	rowNumWidth := 0
	if showRowNum {
		rowNumWidth = len(fmt.Sprintf("%d", numRows)) + 2 // padding
	}

	// Calculate natural width for each column (header or display name + max data)
	colWidths := make([]int, len(visCols))
	for i, col := range visCols {
		header := col
		if h, ok := hints[col]; ok && h.DisplayName != "" {
			header = h.DisplayName
		}
		colWidths[i] = lipgloss.Width(header)
	}
	for _, row := range visRows {
		for i, val := range row {
			if i < len(colWidths) {
				w := lipgloss.Width(val)
				if w > colWidths[i] {
					colWidths[i] = w
				}
			}
		}
	}

	// Apply MaxWidth caps from hints
	for i, col := range visCols {
		if h, ok := hints[col]; ok && h.MaxWidth > 0 && colWidths[i] > h.MaxWidth {
			colWidths[i] = h.MaxWidth
		}
	}

	// Sum up total width: rowNum + sep + col1 + sep + col2 + sep + ...
	totalWidth := 0
	if showRowNum {
		totalWidth += rowNumWidth + sepWidth
	}
	for i, w := range colWidths {
		totalWidth += w
		if i < len(colWidths)-1 {
			totalWidth += sepWidth
		}
	}

	return totalWidth
}

// CalculateNaturalGroupedColumnarWidthWithHints calculates the natural width of a
// columnar table while accounting for auto-hidden GroupByField and group header widths.
func CalculateNaturalGroupedColumnarWidthWithHints(
	columns []string,
	rows [][]string,
	showRowNum bool,
	numRows int,
	hints map[string]ColumnHint,
	hiddenColumns []string,
	groupByField string,
	keepGroupColumn bool,
) int {
	groups, grouped := PartitionColumnarGroups(columns, rows, groupByField)
	effHidden := hiddenColumns
	if grouped && ShouldAutoHideGroupColumn(columns, groupByField, hiddenColumns, hints, keepGroupColumn) {
		effHidden = append(slices.Clone(hiddenColumns), strings.TrimSpace(groupByField))
	}
	baseWidth := CalculateNaturalColumnarWidthWithHints(columns, rows, showRowNum, numRows, hints, effHidden)
	if !grouped {
		return baseWidth
	}
	for _, g := range groups {
		if gw := lipgloss.Width(g.Label) + 4; gw > baseWidth {
			baseWidth = gw
		}
	}
	return baseWidth
}

// ColumnarOptions configures columnar table rendering.
type ColumnarOptions struct {
	// NoColor disables color output
	NoColor bool

	// TotalWidth is the total available width. If 0, uses terminal width.
	TotalWidth int

	// RowNumberStyle controls how row numbers are displayed:
	//   "numbered" - 1, 2, 3 (default)
	//   "index"    - [0], [1], [2]
	//   "bullet"   - •
	//   "none"     - no row number column
	RowNumberStyle string

	// ColumnOrder specifies preferred column order. Unspecified columns are appended.
	ColumnOrder []string

	// HiddenColumns specifies columns to omit from output.
	HiddenColumns []string

	// ColumnHints provides per-column display hints for width, priority, and alignment.
	// Keys are the original field names (before any display name remapping).
	ColumnHints map[string]ColumnHint

	// HeaderCase controls how column headers without an explicit DisplayName are
	// formatted: "raw" (default), "title", "upper", or "lower".
	HeaderCase string

	// GroupByField partitions rows into labeled sections by this field name,
	// preserving first-seen group order and sharing column widths across all groups.
	GroupByField string

	// KeepGroupColumn keeps GroupByField visible inside grouped tables even when
	// not listed in ColumnOrder.
	KeepGroupColumn bool

	// SummaryFooter is an optional summary line appended beneath the rendered table.
	SummaryFooter string

	// FillSeparator expands the column header divider (and grouped section rules)
	// to TotalWidth when TotalWidth exceeds the summed column widths (for example
	// in bordered tables widened by title/footer minimums or capped columns).
	FillSeparator bool
}

// RenderColumnarTable renders data as a multi-column table with field names as headers.
// columns: the field names (column headers)
// rows: the data rows (each row has values corresponding to columns)
//
// NOTE: this reads process-global styles, which is unsafe for concurrent
// rendering (see issue #83). Prefer RenderColumnarTableWith.
func RenderColumnarTable(columns []string, rows [][]string, opts ColumnarOptions) string {
	return RenderColumnarTableWith(columns, rows, opts, CurrentRenderStyles())
}

// RenderColumnarTableWith is like RenderColumnarTable but takes styles
// explicitly and reads no global state, making it safe to call concurrently
// with different styles.
func RenderColumnarTableWith(columns []string, rows [][]string, opts ColumnarOptions, styles RenderStyles) string {
	if len(columns) == 0 || len(rows) == 0 {
		return ""
	}

	if len(opts.ColumnOrder) > 0 {
		columns, rows = reorderColumnarData(columns, rows, opts.ColumnOrder)
	}

	groups, grouped := PartitionColumnarGroups(columns, rows, opts.GroupByField)
	effectiveHidden := opts.HiddenColumns
	if grouped {
		keepGroupCol := opts.KeepGroupColumn || slices.Contains(opts.ColumnOrder, strings.TrimSpace(opts.GroupByField))
		if ShouldAutoHideGroupColumn(columns, opts.GroupByField, effectiveHidden, opts.ColumnHints, keepGroupCol) {
			effectiveHidden = append(slices.Clone(effectiveHidden), strings.TrimSpace(opts.GroupByField))
		}
	}

	// Filter hidden columns
	visibleCols, rawVisibleRows := filterColumns(columns, rows, effectiveHidden)
	if len(visibleCols) == 0 {
		return ""
	}
	if opts.HeaderCase != "" {
		opts.ColumnHints = ApplyHeaderCaseHints(visibleCols, opts.ColumnHints, opts.HeaderCase)
	}
	visibleRows := formatRowsWithHints(visibleCols, rawVisibleRows, opts.ColumnHints, opts.NoColor)

	// Apply DisplayName overrides to visible columns for headers.
	// Keep track of original names for hint lookup.
	displayCols := make([]string, len(visibleCols))
	for i, col := range visibleCols {
		displayCols[i] = col
		if h, ok := opts.ColumnHints[col]; ok && h.DisplayName != "" {
			displayCols[i] = h.DisplayName
		}
	}

	// Build per-column alignment lookup.
	// visibleCols are original field names, matching ColumnHints keys.
	colAligns := make([]string, len(visibleCols))
	if len(opts.ColumnHints) > 0 {
		for i, col := range visibleCols {
			if h, ok := opts.ColumnHints[col]; ok {
				colAligns[i] = h.Align
			}
		}
	}

	// Determine total width
	totalWidth := opts.TotalWidth
	if totalWidth <= 0 {
		totalWidth = getTerminalWidth()
	}

	// Calculate whether we need a row number column
	showRowNum := opts.RowNumberStyle != "none"
	rowNumWidth := 0
	if showRowNum {
		// Width based on number of rows
		maxRowNum := len(rows)
		rowNumWidth = len(fmt.Sprintf("%d", maxRowNum)) + 2 // padding
		if opts.RowNumberStyle == "bullet" {
			rowNumWidth = 3 // "• " plus padding
		}
	}

	// Calculate column widths
	sepWidth := 2
	availableWidth := totalWidth - rowNumWidth
	if showRowNum {
		availableWidth -= sepWidth
	}
	resolvedHints := resolveHints(visibleCols, opts)
	colWidths := calculateColumnWidths(displayCols, visibleRows, availableWidth, resolvedHints)

	var b strings.Builder

	// Render header
	headerRow := renderHeader(displayCols, colWidths, sepWidth, rowNumWidth, showRowNum, opts.NoColor, styles)
	b.WriteString(headerRow + "\n")

	// Separator line - width needs to match header width including row number separator
	totalHeaderWidth := rowNumWidth
	if showRowNum && len(colWidths) > 0 {
		totalHeaderWidth += sepWidth // separator between row number and first column
	}
	for i, w := range colWidths {
		totalHeaderWidth += w
		if i < len(colWidths)-1 {
			totalHeaderWidth += sepWidth
		}
	}
	separatorWidth := totalHeaderWidth
	if opts.FillSeparator && totalWidth > separatorWidth {
		separatorWidth = totalWidth
	}
	separator := strings.Repeat("─", separatorWidth)
	if !opts.NoColor {
		separator = styles.Separator.Render(separator)
	}
	b.WriteString(separator + "\n")

	// Render data rows
	if grouped {
		headerBound := separatorWidth
		for _, grp := range groups {
			if gw := lipgloss.Width(grp.Label) + 4; gw > headerBound {
				headerBound = gw
			}
		}
		if totalWidth > 0 && headerBound > totalWidth {
			headerBound = totalWidth
		}
		displayNum := 0
		for gIdx, grp := range groups {
			if gIdx > 0 {
				b.WriteString("\n")
			}
			b.WriteString(RenderGroupHeader(grp.Label, headerBound, opts.NoColor, styles) + "\n")
			for _, origIdx := range grp.Indices {
				if origIdx < 0 || origIdx >= len(visibleRows) {
					continue
				}
				var rawRow []string
				if origIdx < len(rawVisibleRows) {
					rawRow = rawVisibleRows[origIdx]
				}
				rowNumIdx := displayNum
				if opts.RowNumberStyle == "index" {
					rowNumIdx = origIdx
				}
				displayNum++
				rowStr := renderDataRow(rowNumIdx, visibleRows[origIdx], rawRow, colWidths, sepWidth, rowNumWidth, opts.RowNumberStyle, opts.NoColor, colAligns, resolvedHints, styles)
				b.WriteString(rowStr + "\n")
			}
		}
	} else {
		for i, row := range visibleRows {
			var rawRow []string
			if i < len(rawVisibleRows) {
				rawRow = rawVisibleRows[i]
			}
			rowStr := renderDataRow(i, row, rawRow, colWidths, sepWidth, rowNumWidth, opts.RowNumberStyle, opts.NoColor, colAligns, resolvedHints, styles)
			b.WriteString(rowStr + "\n")
		}
	}

	out := b.String()
	if strings.TrimSpace(opts.SummaryFooter) != "" {
		out = AppendSummaryFooter(out, opts.SummaryFooter, false, totalWidth, opts.NoColor, styles)
	}
	return out
}

func filterColumns(columns []string, rows [][]string, hidden []string) ([]string, [][]string) {
	if len(hidden) == 0 {
		return columns, rows
	}

	hiddenSet := make(map[string]bool, len(hidden))
	for _, h := range hidden {
		hiddenSet[h] = true
	}

	// Find indices of visible columns
	visibleIndices := make([]int, 0, len(columns))
	visibleCols := make([]string, 0, len(columns))
	for i, col := range columns {
		if !hiddenSet[col] {
			visibleIndices = append(visibleIndices, i)
			visibleCols = append(visibleCols, col)
		}
	}

	// Filter rows to only include visible columns
	visibleRows := make([][]string, len(rows))
	for i, row := range rows {
		newRow := make([]string, len(visibleIndices))
		for j, idx := range visibleIndices {
			if idx < len(row) {
				newRow[j] = row[idx]
			}
		}
		visibleRows[i] = newRow
	}

	return visibleCols, visibleRows
}

func calculateColumnWidths(columns []string, rows [][]string, availableWidth int, hints []ColumnHint) []int {
	numCols := len(columns)
	if numCols == 0 {
		return nil
	}

	const sepWidth = 2
	naturalWidths := make([]int, numCols)
	for i, col := range columns {
		naturalWidths[i] = lipgloss.Width(col)
	}

	// Expand to fit data
	for _, row := range rows {
		for i, val := range row {
			if i < numCols {
				w := lipgloss.Width(val)
				if w > naturalWidths[i] {
					naturalWidths[i] = w
				}
			}
		}
	}

	widths := slices.Clone(naturalWidths)

	// Apply MaxWidth caps from hints before any shrinking
	for i := range columns {
		if i < len(hints) && hints[i].MaxWidth > 0 && widths[i] > hints[i].MaxWidth {
			widths[i] = hints[i].MaxWidth
		}
	}

	// Calculate space for separators and determine if we need to shrink
	totalSeps := (numCols - 1) * sepWidth
	usableWidth := availableWidth - totalSeps

	// Separate flex and non-flex columns. Flex columns are sized to
	// their header width during the shrink phase; they receive whatever
	// remains via distributeSurplus afterward.
	var flexIdxs []int
	if len(hints) > 0 {
		for i := range hints {
			if i < numCols && hints[i].Flex {
				flexIdxs = append(flexIdxs, i)
				// Reduce flex columns to header width for the shrink phase.
				// This prevents their content from inflating totalNeeded
				// and squeezing non-flex columns.
				widths[i] = lipgloss.Width(columns[i])
				if hints[i].MaxWidth > 0 && widths[i] < hints[i].MaxWidth {
					widths[i] = hints[i].MaxWidth
				}
			}
		}
	}

	// Calculate total needed
	totalNeeded := 0
	for _, w := range widths {
		totalNeeded += w
	}

	// Only apply constraints if we exceed available space
	if totalNeeded > usableWidth && usableWidth > 0 {
		if hasPrioritySlice(hints) {
			// Priority-based shrinking: shrink lowest-priority columns first
			widths = shrinkByPriority(widths, usableWidth, hints)
		} else {
			widths = shrinkProportional(widths, usableWidth)
		}
	}

	// Distribute surplus space: expand flex columns to their natural content
	// width first, then reclaim leftover unused width for MaxWidth-clipped
	// columns in descending Priority order before padding trailing blank space
	// onto flex columns.
	if surplus := usableWidth - totalUsed(widths); surplus > 0 && len(flexIdxs) > 0 {
		distributeSurplusWithReclaim(widths, naturalWidths, flexIdxs, hints, surplus)
	}

	return widths
}

// totalUsed returns the sum of all column widths.
func totalUsed(widths []int) int {
	t := 0
	for _, w := range widths {
		t += w
	}
	return t
}

// distributeSurplusWithReclaim allocates surplus horizontal width in three stages:
//  1. Expand flex columns up to their natural content width so flex text fits.
//  2. Reclaim remaining unused width for non-flex columns clipped below their
//     natural width (such as MaxWidth-capped columns) in descending Priority order.
//  3. Pad any remaining blank space evenly across flex columns.
func distributeSurplusWithReclaim(widths, naturalWidths []int, flexIdxs []int, hints []ColumnHint, surplus int) {
	if len(flexIdxs) == 0 || surplus <= 0 {
		return
	}
	remaining := surplus

	// Stage 1: satisfy flex columns up to their natural content width.
	for remaining > 0 {
		needCount := 0
		for _, idx := range flexIdxs {
			if idx < len(naturalWidths) && widths[idx] < naturalWidths[idx] {
				needCount++
			}
		}
		if needCount == 0 {
			break
		}
		share := max(remaining/needCount, 1)
		for _, idx := range flexIdxs {
			if remaining <= 0 {
				break
			}
			if idx >= len(naturalWidths) || widths[idx] >= naturalWidths[idx] {
				continue
			}
			need := naturalWidths[idx] - widths[idx]
			add := min(share, need, remaining)
			widths[idx] += add
			remaining -= add
		}
	}

	// Stage 2: reclaim leftover width for clipped columns in descending Priority order.
	if remaining > 0 {
		flexSet := make(map[int]bool, len(flexIdxs))
		for _, idx := range flexIdxs {
			flexSet[idx] = true
		}
		type reclaimCandidate struct {
			idx      int
			priority int
			deficit  int
		}
		var clipped []reclaimCandidate
		for i := range widths {
			if flexSet[i] || i >= len(naturalWidths) {
				continue
			}
			targetWidth := naturalWidths[i]
			if i < len(hints) && hints[i].HardMaxWidth && hints[i].MaxWidth > 0 && hints[i].MaxWidth < targetWidth {
				targetWidth = hints[i].MaxWidth
			}
			if widths[i] >= targetWidth {
				continue
			}
			pri := 0
			if i < len(hints) {
				pri = hints[i].Priority
			}
			clipped = append(clipped, reclaimCandidate{
				idx:      i,
				priority: pri,
				deficit:  targetWidth - widths[i],
			})
		}
		sort.SliceStable(clipped, func(a, b int) bool {
			if clipped[a].priority != clipped[b].priority {
				return clipped[a].priority > clipped[b].priority
			}
			return clipped[a].idx < clipped[b].idx
		})
		for _, rc := range clipped {
			if remaining <= 0 {
				break
			}
			add := min(rc.deficit, remaining)
			widths[rc.idx] += add
			remaining -= add
		}
	}

	// Stage 3: pad remaining trailing blank space onto flex columns.
	if remaining > 0 {
		distributeSurplus(widths, flexIdxs, remaining)
	}
}

// distributeSurplus distributes extra space evenly among flex columns.
// Flex columns expand freely — MaxWidth is treated as a minimum guarantee
// (already applied during initial sizing), not a cap on expansion.
func distributeSurplus(widths []int, flexIdxs []int, surplus int) {
	if len(flexIdxs) == 0 {
		return
	}
	remaining := surplus
	for remaining > 0 {
		share := remaining / len(flexIdxs)
		if share == 0 {
			share = 1
		}
		for _, idx := range flexIdxs {
			if remaining <= 0 {
				break
			}
			add := share
			if add > remaining {
				add = remaining
			}
			widths[idx] += add
			remaining -= add
		}
	}
}

// HasFlexColumn reports whether any visible (non-hidden) hint has Flex set.
// Hidden columns are excluded because they are never rendered and should not
// influence table width decisions.
func HasFlexColumn(hints map[string]ColumnHint) bool {
	for _, h := range hints {
		if h.Flex && !h.Hidden {
			return true
		}
	}
	return false
}

// HasVisibleFlexColumn reports whether any column present in columns that is
// neither marked Hidden in hints nor listed in hiddenColumns has Flex set.
func HasVisibleFlexColumn(columns []string, hints map[string]ColumnHint, hiddenColumns []string) bool {
	if len(columns) == 0 || len(hints) == 0 {
		return false
	}
	var hiddenSet map[string]bool
	if len(hiddenColumns) > 0 {
		hiddenSet = make(map[string]bool, len(hiddenColumns))
		for _, col := range hiddenColumns {
			hiddenSet[col] = true
		}
	}
	for _, col := range columns {
		if hiddenSet[col] {
			continue
		}
		if h, ok := hints[col]; ok && h.Flex && !h.Hidden {
			return true
		}
	}
	return false
}

// ColumnarOverhead returns the fixed character overhead for a columnar table
// with borders: 2 for side borders + 2 per inter-column separator.
// Callers can use this to compute available content width:
//
//	contentWidth = termWidth - ColumnarOverhead(numCols, showRowNum, numRows)
func ColumnarOverhead(numCols int, showRowNum bool, numRows int) int {
	const sepWidth = 2
	const borderWidth = 2 // left + right border characters

	overhead := borderWidth
	if numCols > 1 {
		overhead += (numCols - 1) * sepWidth
	}
	if showRowNum && numCols > 0 {
		rowNumWidth := len(fmt.Sprintf("%d", numRows)) + 2
		overhead += rowNumWidth + sepWidth
	}
	return overhead
}

func renderHeader(columns []string, widths []int, sepWidth, rowNumWidth int, showRowNum, noColor bool, styles RenderStyles) string {
	sep := strings.Repeat(" ", sepWidth)
	sliceCap := len(columns)
	if showRowNum {
		const maxInt = int(^uint(0) >> 1)
		if sliceCap < maxInt {
			sliceCap++
		}
	}
	parts := make([]string, 0, sliceCap)

	// Row number header
	if showRowNum {
		header := padRight("#", rowNumWidth)
		if !noColor {
			header = styles.Header.Render(header)
		}
		parts = append(parts, header)
	}

	// Column headers
	for i, col := range columns {
		w := widths[i]
		header := padRight(truncate(col, w), w)
		if !noColor {
			header = styles.Header.Render(header)
		}
		parts = append(parts, header)
	}

	return strings.Join(parts, sep)
}

func renderDataRow(rowIndex int, values []string, rawValues []string, widths []int, sepWidth, rowNumWidth int, rowNumStyle string, noColor bool, colAligns []string, hints []ColumnHint, styles RenderStyles) string {
	sep := strings.Repeat(" ", sepWidth)
	sliceCap := len(values)
	if rowNumStyle != "none" {
		const maxInt = int(^uint(0) >> 1)
		if sliceCap < maxInt {
			sliceCap++
		}
	}
	parts := make([]string, 0, sliceCap)

	// Row number
	if rowNumStyle != "none" {
		var numStr string
		switch rowNumStyle {
		case "index":
			numStr = fmt.Sprintf("[%d]", rowIndex)
		case "bullet":
			numStr = "•"
		default: // "numbered"
			numStr = fmt.Sprintf("%d", rowIndex+1)
		}
		numStr = padRight(numStr, rowNumWidth)
		if !noColor {
			numStr = styles.Key.Render(numStr)
		}
		parts = append(parts, numStr)
	}

	// Values
	for i, val := range values {
		if i >= len(widths) {
			break
		}
		w := widths[i]
		var valStr string
		if i < len(colAligns) && colAligns[i] == "right" {
			valStr = padLeft(truncate(val, w), w)
		} else {
			valStr = padRight(truncate(val, w), w)
		}
		if !noColor {
			rawVal := val
			if i < len(rawValues) {
				rawVal = rawValues[i]
			}
			var hint ColumnHint
			if i < len(hints) {
				hint = hints[i]
			}
			valStr = StyleSemanticCell(valStr, rawVal, hint, noColor, styles)
		}
		parts = append(parts, valStr)
	}

	return strings.Join(parts, sep)
}

// resolveHints builds a per-column hint slice so that calculateColumnWidths
// and shrinkByPriority can look up hints by index, avoiding collisions when
// multiple columns share the same display name.
//
// visibleCols: original field names after hidden-column filtering.
// opts:        ColumnarOptions carrying the ColumnHints map (keyed by original field name).
func resolveHints(visibleCols []string, opts ColumnarOptions) []ColumnHint {
	if len(opts.ColumnHints) == 0 {
		return nil
	}

	result := make([]ColumnHint, len(visibleCols))
	for i, vc := range visibleCols {
		if h, ok := opts.ColumnHints[vc]; ok {
			result[i] = h
		}
	}
	return result
}

func hasPrioritySlice(hints []ColumnHint) bool {
	for _, h := range hints {
		if h.Priority != 0 {
			return true
		}
	}
	return false
}

// HasPriorityHints reports whether any visible column (not marked Hidden and
// not listed in hiddenColumns) has a non-zero Priority hint.
func HasPriorityHints(hints map[string]ColumnHint, hiddenColumns []string) bool {
	if len(hints) == 0 {
		return false
	}
	var hiddenSet map[string]bool
	if len(hiddenColumns) > 0 {
		hiddenSet = make(map[string]bool, len(hiddenColumns))
		for _, col := range hiddenColumns {
			hiddenSet[col] = true
		}
	}
	for name, h := range hints {
		if h.Priority != 0 && !h.Hidden && !hiddenSet[name] {
			return true
		}
	}
	return false
}

// shrinkByPriority reduces column widths to fit within usableWidth by shrinking
// lowest-priority columns first. Higher Priority values mean the column is more
// important and will be shrunk last.
func shrinkByPriority(widths []int, usableWidth int, hints []ColumnHint) []int {
	const minColWidth = 3
	total := 0
	for _, w := range widths {
		total += w
	}
	excess := total - usableWidth
	if excess <= 0 {
		return widths
	}

	// Build column indices sorted by priority ascending (lowest priority first)
	type colPri struct {
		idx      int
		priority int
	}
	cols := make([]colPri, len(widths))
	for i := range widths {
		pri := 0
		if i < len(hints) {
			pri = hints[i].Priority
		}
		cols[i] = colPri{idx: i, priority: pri}
	}
	sort.SliceStable(cols, func(a, b int) bool {
		if cols[a].priority != cols[b].priority {
			return cols[a].priority < cols[b].priority
		}
		return cols[a].idx > cols[b].idx
	})

	// Shrink columns starting from lowest priority
	for _, cp := range cols {
		if excess <= 0 {
			break
		}
		shrinkable := widths[cp.idx] - minColWidth
		if shrinkable <= 0 {
			continue
		}
		shrink := shrinkable
		if shrink > excess {
			shrink = excess
		}
		widths[cp.idx] -= shrink
		excess -= shrink
	}

	return widths
}

// defaultMaxColWidth is the initial cap applied to columns before proportional
// shrinking. It prevents a single column from dominating the entire table width.
const defaultMaxColWidth = 40

// shrinkProportional reduces column widths to fit within usableWidth using
// proportional allocation. Columns whose natural width already fits within a
// fair share are preserved at their natural size, and only wider columns are
// shrunk. This prevents short columns (e.g. "severity"=8) from being truncated
// while longer columns still have unused padding.
func shrinkProportional(naturalWidths []int, usableWidth int) []int {
	const minColWidth = 3
	numCols := len(naturalWidths)
	widths := make([]int, numCols)
	copy(widths, naturalWidths)

	// Cap excessively wide columns first
	for i := range widths {
		if widths[i] > defaultMaxColWidth {
			widths[i] = defaultMaxColWidth
		}
	}

	if totalUsed(widths) <= usableWidth {
		return widths
	}

	// Two-pass approach: lock columns that fit at natural size, shrink the rest.
	// A column "fits" if its natural (capped) width is at or below the fair
	// share (usableWidth / numCols). Locked columns keep their natural width;
	// the remaining space is distributed proportionally among the rest.
	//
	// Guard: if locking would leave unlocked columns with less than
	// minReadableWidth each, skip locking entirely and shrink all columns
	// proportionally. This prevents narrow-but-locked columns from starving
	// wider columns below the readability threshold.
	fairShare := usableWidth / numCols
	locked := make([]bool, numCols)
	lockedTotal := 0
	unlocked := 0
	for i, w := range widths {
		if w <= fairShare {
			locked[i] = true
			lockedTotal += w
		} else {
			unlocked++
		}
	}

	// If locking would starve unlocked columns, fall back to full proportional.
	if unlocked > 0 {
		perUnlocked := (usableWidth - lockedTotal) / unlocked
		if perUnlocked < minReadableWidth {
			// Reset: treat all columns as unlocked
			for i := range locked {
				locked[i] = false
			}
			lockedTotal = 0
			unlocked = numCols
		}
	}

	if unlocked == 0 {
		// All columns are at or below fair share — shouldn't happen since
		// total > usableWidth, but handle it gracefully with equal split.
		each := usableWidth / numCols
		for i := range widths {
			widths[i] = each
			if widths[i] < minColWidth {
				widths[i] = minColWidth
			}
		}
		return widths
	}

	remainingWidth := usableWidth - lockedTotal
	// Distribute remaining space proportionally among unlocked columns
	unlockedTotal := 0
	for i := range widths {
		if !locked[i] {
			unlockedTotal += widths[i]
		}
	}
	for i := range widths {
		if locked[i] {
			continue
		}
		proportion := float64(widths[i]) / float64(unlockedTotal)
		widths[i] = int(proportion * float64(remainingWidth))
		if widths[i] < minColWidth {
			widths[i] = minColWidth
		}
	}

	adjustRounding(widths, locked, usableWidth, minColWidth)

	return widths
}

// adjustRounding corrects rounding errors from proportional allocation by
// adding to or removing from the widest unlocked columns until the total
// matches targetWidth exactly.
func adjustRounding(widths []int, locked []bool, targetWidth, minWidth int) {
	for totalUsed(widths) < targetWidth {
		bestIdx := -1
		for i := range widths {
			if !locked[i] && (bestIdx == -1 || widths[i] > widths[bestIdx]) {
				bestIdx = i
			}
		}
		if bestIdx == -1 {
			break
		}
		widths[bestIdx]++
	}

	for totalUsed(widths) > targetWidth {
		maxIdx := -1
		for i := range widths {
			if !locked[i] && (maxIdx == -1 || widths[i] > widths[maxIdx]) {
				maxIdx = i
			}
		}
		if maxIdx == -1 || widths[maxIdx] <= minWidth {
			break
		}
		widths[maxIdx]--
	}
}

// minReadableWidth is the minimum column width before data becomes unreadable.
// Below this, columns show mostly ellipsis (e.g. "ab...") which is useless.
const minReadableWidth = 8

// IsColumnarReadableOpts configures the readability check to match the renderer.
type IsColumnarReadableOpts struct {
	HiddenColumns    []string // columns to exclude (same as ColumnarOptions.HiddenColumns)
	RowNumberStyle   string   // "none" means no row number column; otherwise accounts for its width
	ProtectedColumns []string // columns that must never be dropped during elision (e.g. SelectColumns)
	MinKeepColumns   int      // minimum visible columns to keep when eliding (defaults to 2 when <= 0)
}

// IsColumnarReadable checks whether a columnar table can be rendered readably
// within the given available width. It returns false if any column whose natural
// width exceeds minReadableWidth would be shrunk below that threshold, meaning
// the table data would be effectively truncated to the point of being unusable.
//
// This function applies the same transformations as RenderColumnarTable:
// filtering hidden columns and accounting for the row-number column width.
func IsColumnarReadable(columns []string, rows [][]string, availableWidth int, hints map[string]ColumnHint, opts IsColumnarReadableOpts) bool {
	if len(columns) == 0 {
		return true
	}

	// Filter hidden columns (same as the renderer does)
	visibleCols, visibleRows := filterColumns(columns, rows, opts.HiddenColumns)
	if len(visibleCols) == 0 {
		return true
	}
	visibleRows = formatRowsWithHints(visibleCols, visibleRows, hints, false)

	// Account for row number column (same calculation as RenderColumnarTable)
	showRowNum := opts.RowNumberStyle != "none" && opts.RowNumberStyle != ""
	rowNumWidth := 0
	if showRowNum {
		maxRowNum := len(visibleRows)
		if maxRowNum == 0 {
			maxRowNum = 1
		}
		rowNumWidth = len(fmt.Sprintf("%d", maxRowNum)) + 2 // padding
		if opts.RowNumberStyle == "bullet" {
			rowNumWidth = 3 // "• " plus padding
		}
	}

	const sepWidth = 2
	effectiveWidth := availableWidth - rowNumWidth
	if showRowNum {
		effectiveWidth -= sepWidth
	}

	totalSeps := 0
	if len(visibleCols) > 1 {
		totalSeps = (len(visibleCols) - 1) * sepWidth
	}
	if effectiveWidth < minReadableWidth || effectiveWidth-totalSeps <= 0 {
		return false
	}

	// Build display column names matching the renderer so that natural
	// width calculations and assigned widths are consistent.
	displayCols := make([]string, len(visibleCols))
	naturalWidths := make([]int, len(visibleCols))
	for i, col := range visibleCols {
		header := col
		if h, ok := hints[col]; ok && h.DisplayName != "" {
			header = h.DisplayName
		}
		displayCols[i] = header
		naturalWidths[i] = lipgloss.Width(header)
	}
	for _, row := range visibleRows {
		for i, val := range row {
			if i < len(naturalWidths) {
				if w := lipgloss.Width(val); w > naturalWidths[i] {
					naturalWidths[i] = w
				}
			}
		}
	}

	// Cap naturalWidths at MaxWidth when set: columns with a MaxWidth
	// hint are intentionally narrow (e.g. enum-only fields), so their
	// effective natural width for readability purposes is the cap, not
	// the header width.
	for i, col := range visibleCols {
		if h, ok := hints[col]; ok && h.MaxWidth > 0 && naturalWidths[i] > h.MaxWidth {
			naturalWidths[i] = h.MaxWidth
		}
	}

	// Convert hints map to slice for calculateColumnWidths
	var hintSlice []ColumnHint
	if len(hints) > 0 {
		hintSlice = make([]ColumnHint, len(visibleCols))
		for i, col := range visibleCols {
			if h, ok := hints[col]; ok {
				hintSlice[i] = h
			}
		}
	}

	// Calculate assigned widths using the same algorithm the renderer uses.
	// Pass displayCols so header widths match the renderer exactly.
	assigned := calculateColumnWidths(displayCols, visibleRows, effectiveWidth, hintSlice)

	// A column is unreadable when its allocated width drops below
	// minReadableWidth. We only flag columns whose content naturally
	// needs that much space; tiny columns (e.g. "ok"/"yn") are fine
	// at narrow widths. Flex columns are skipped entirely — they are
	// designed to accept whatever width remains after fixed columns
	// are allocated, so they should never trigger a list fallback.
	for i, w := range assigned {
		if len(hintSlice) > i && hintSlice[i].Flex {
			continue
		}
		minNeeded := min(naturalWidths[i], minReadableWidth)
		if w < minNeeded {
			return false
		}
	}

	return true
}

// ColumnsToDropForReadability returns the names of columns that should be
// hidden (dropped) so the remaining table is readable at the given width.
// It drops columns one at a time, starting with the lowest priority, until
// the table becomes readable. It never drops below MinKeepColumns (default 2)
// visible columns and never drops columns listed in opts.ProtectedColumns.
// If the table is already readable or cannot be made readable, it returns nil.
func ColumnsToDropForReadability(columns []string, rows [][]string, availableWidth int, hints map[string]ColumnHint, opts IsColumnarReadableOpts) []string {
	if IsColumnarReadable(columns, rows, availableWidth, hints, opts) {
		return nil
	}

	minKeepColumns := opts.MinKeepColumns
	if minKeepColumns <= 0 {
		minKeepColumns = 2
	}

	// Filter out already-hidden columns to get visible set
	visibleCols, _ := filterColumns(columns, rows, opts.HiddenColumns)
	if len(visibleCols) <= minKeepColumns {
		return nil
	}

	var protected map[string]bool
	if len(opts.ProtectedColumns) > 0 {
		protected = make(map[string]bool, len(opts.ProtectedColumns))
		for _, col := range opts.ProtectedColumns {
			protected[col] = true
		}
	}

	// Build priority-sorted list of droppable columns (lowest priority first).
	// Use stable sort so that equal-priority columns preserve their original
	// declaration order, giving deterministic results across Go versions.
	type colPri struct {
		name     string
		priority int
		index    int
	}
	droppable := make([]colPri, 0, len(visibleCols))
	for i, col := range visibleCols {
		if protected[col] {
			continue
		}
		pri := 0
		if h, ok := hints[col]; ok {
			if h.Required {
				continue
			}
			pri = h.Priority
		}
		droppable = append(droppable, colPri{name: col, priority: pri, index: i})
	}
	if len(droppable) == 0 {
		return nil
	}
	sort.SliceStable(droppable, func(a, b int) bool {
		if droppable[a].priority != droppable[b].priority {
			return droppable[a].priority < droppable[b].priority
		}
		// Equal priority: drop later columns first (higher index = less important)
		return droppable[a].index > droppable[b].index
	})

	// Iteratively drop lowest-priority columns until readable
	toDrop := make([]string, 0, len(droppable))
	hidden := slices.Clone(opts.HiddenColumns)

	for _, cp := range droppable {
		if len(visibleCols)-len(toDrop) <= minKeepColumns {
			break
		}
		toDrop = append(toDrop, cp.name)
		hidden = append(hidden, cp.name)
		checkOpts := IsColumnarReadableOpts{
			HiddenColumns:  hidden,
			RowNumberStyle: opts.RowNumberStyle,
		}
		if IsColumnarReadable(columns, rows, availableWidth, hints, checkOpts) {
			return toDrop
		}
	}

	// Even after dropping all droppable columns, still not readable
	return nil
}

// padLeft right-aligns s within the given width, padding with spaces on the left.
func padLeft(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return truncate(s, width)
	}
	return strings.Repeat(" ", width-w) + s
}
