package tui

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/oakwood-commons/kvx/internal/formatter"
	"github.com/oakwood-commons/kvx/internal/navigator"
	"github.com/oakwood-commons/kvx/internal/ui"
	"gopkg.in/yaml.v3"
)

// ArrayStyle constants control how array indices are displayed.
const (
	ArrayStyleIndex    = "index"    // [0], [1], [2]
	ArrayStyleNumbered = "numbered" // 1, 2, 3 (1-based, default)
	ArrayStyleBullet   = "bullet"   // •
	ArrayStyleNone     = "none"     // no index column
)

// ColumnarMode constants control when arrays render as multi-column tables.
const (
	ColumnarModeAuto   = "auto"   // detect homogeneous arrays (default)
	ColumnarModeAlways = "always" // always attempt columnar
	ColumnarModeNever  = "never"  // always use KEY/VALUE format
)

// HeaderCase constants control how column headers without an explicit
// ColumnHint.DisplayName are formatted in columnar tables.
const (
	HeaderCaseRaw   = formatter.HeaderCaseRaw   // preserve raw property name (default for RenderTable)
	HeaderCaseTitle = formatter.HeaderCaseTitle // humanize to Title Case (default for FormatAuto)
	HeaderCaseUpper = formatter.HeaderCaseUpper // humanize to UPPER CASE
	HeaderCaseLower = formatter.HeaderCaseLower // humanize to lower case
)

// OutputFormat controls the top-level rendering style.
type OutputFormat string

const (
	// FormatTable renders data as a columnar table (auto-detects arrays of objects).
	FormatTable OutputFormat = "table"
	// FormatList renders data as a vertical property list (one section per object).
	FormatList OutputFormat = "list"
	// FormatYAML renders data as YAML.
	FormatYAML OutputFormat = "yaml"
	// FormatJSON renders data as indented JSON.
	FormatJSON OutputFormat = "json"
	// FormatCSV renders data as CSV.
	FormatCSV OutputFormat = "csv"
	// FormatTOML renders data as TOML.
	FormatTOML OutputFormat = "toml"
	// FormatTree renders data as an ASCII tree structure.
	FormatTree OutputFormat = "tree"
	// FormatMermaid renders data as a Mermaid flowchart diagram.
	FormatMermaid OutputFormat = "mermaid"
	// FormatGraph renders data as a phased terminal DAG diagram.
	FormatGraph OutputFormat = "graph"
	// FormatPlan renders data as a phased dry-run / WhatIf execution plan.
	FormatPlan OutputFormat = "plan"
	// FormatCard renders a single object (or object slice) as an unclipped x-kvx-detail card.
	FormatCard OutputFormat = "card"
	// FormatAuto renders a phased execution plan when Schema.Plan is set,
	// a phased DAG for collections when Schema.Graph is set,
	// an x-kvx-detail card for single objects when Schema.Detail is set,
	// plain text for scalars and scalar slices, a tree for nested maps,
	// or a table with priority column elision and narrow-terminal list fallback.
	FormatAuto OutputFormat = "auto"
)

// SetMaxValueLines sets the default maximum number of lines rendered for
// multi-line values in the key-value table view. 0 disables multi-line
// rendering (newlines are escaped). Negative values mean unlimited.
// The default is 10.
//
// This can be overridden per-call via [TableOptions.MaxValueLines].
func SetMaxValueLines(n int) {
	formatter.SetMaxValueLines(n)
}

// MaxValueLines returns the current default multi-line value line cap.
func MaxValueLines() int {
	return formatter.MaxValueLines()
}

// PanelOptions configures data panel rendering.
//
// Deprecated: Use TableOptions instead.
type PanelOptions struct {
	NoColor       bool
	KeyColWidth   int
	ValueColWidth int
	Width         int // Total width. If 0, auto-detect terminal width.
}

// RenderDataPanel renders a two-column key/value table for the given node.
//
// Deprecated: Use RenderTable with Bordered: false instead.
func RenderDataPanel(node any, opts PanelOptions) string {
	return RenderTable(node, TableOptions{
		NoColor:       opts.NoColor,
		KeyColWidth:   opts.KeyColWidth,
		ValueColWidth: opts.ValueColWidth,
		Width:         opts.Width,
		Bordered:      false,
	})
}

// BorderedTableOptions configures bordered table rendering.
//
// Deprecated: Use TableOptions with Bordered: true instead.
type BorderedTableOptions struct {
	AppName       string
	Path          string
	Width         int
	NoColor       bool
	KeyColWidth   int
	ValueColWidth int
}

// RenderBorderedTable renders a bordered table view like the kvx CLI.
//
// Deprecated: Use RenderTable with Bordered: true instead.
func RenderBorderedTable(node any, opts BorderedTableOptions) string {
	return RenderTable(node, TableOptions{
		AppName:       opts.AppName,
		Path:          opts.Path,
		Width:         opts.Width,
		NoColor:       opts.NoColor,
		KeyColWidth:   opts.KeyColWidth,
		ValueColWidth: opts.ValueColWidth,
		Bordered:      true,
	})
}

// TableOptions configures table rendering.
type TableOptions struct {
	// Bordered adds box borders around the table (top/bottom/sides).
	// When true, renders like the kvx CLI with title and footer.
	// When false, renders just the KEY/VALUE table content.
	Bordered bool

	// Borderless omits the outer card border in FormatCard / RenderCard,
	// which render bordered by default.
	Borderless bool

	// AppName is shown in the top border when Bordered is true.
	// Defaults to "kvx" if empty.
	AppName string

	// Path is shown in the bottom border when Bordered is true.
	// Defaults to "_" if empty.
	Path string

	// Width is the total table width. If 0, auto-detect terminal width.
	Width int

	// NoColor disables color output.
	NoColor bool

	// KeyColWidth sets the key column width. If 0, auto-calculate.
	KeyColWidth int

	// ValueColWidth sets the value column width. If 0, auto-calculate.
	ValueColWidth int

	// ArrayStyle controls how array indices are displayed:
	//   "index"    - [0], [1], [2] (default for non-object arrays)
	//   "numbered" - 1, 2, 3 (1-based numbering, default overall)
	//   "bullet"   - •
	//   "none"     - no index/key column for arrays
	ArrayStyle string

	// ColumnarMode controls when arrays of objects render as multi-column tables:
	//   "auto"   - detect homogeneous arrays and render as columns (default)
	//   "always" - always attempt columnar rendering for arrays
	//   "never"  - always use KEY/VALUE format
	ColumnarMode string

	// ColumnOrder specifies the preferred order of columns for columnar rendering.
	// Fields not in this list are appended in alphabetical order.
	ColumnOrder []string

	// HiddenColumns specifies field names to omit from columnar rendering.
	HiddenColumns []string

	// SelectColumns, when non-empty, projects only these columns in order
	// and hides all other columns during columnar rendering.
	SelectColumns []string

	// RequiredColumns lists field names that must not be elided during narrow
	// columnar width adaptation and remain visible when empty under OmitEmpty
	// in list fallback (including boolean-schema properties that emit no ColumnHint).
	RequiredColumns []string

	// ColumnHints provides per-column display hints (max width, priority, alignment, etc.).
	// Keys are the original field names in the data. Use [ParseSchema] to derive hints
	// from a JSON Schema, or construct directly for programmatic control.
	ColumnHints map[string]ColumnHint

	// MaxValueLines caps how many lines a multi-line string value renders
	// in the key-value table view. If nil, the package-level default is used
	// (initially 10). A non-nil pointer to 0 disables multiline rendering.
	// Set to -1 for unlimited, or a positive number to cap at that many lines.
	MaxValueLines *int

	// Schema provides a display schema for automatic column derivation and
	// schema-aware rendering. When set and ColumnOrder/HiddenColumns are
	// empty, DeriveTableOptionsFromSchema is called to populate them.
	Schema *DisplaySchema

	// FooterHint is an optional static footer hint rendered beneath static
	// card output (FormatCard / RenderCard). Ignored when empty.
	FooterHint string

	// OmitEmpty suppresses nil, empty string, and empty container fields when
	// rendering trees, lists, or narrow-terminal list fallbacks.
	OmitEmpty bool

	// HeaderCase controls how columnar headers without an explicit
	// ColumnHint.DisplayName are formatted: "raw" (default for RenderTable),
	// "title" (default for FormatAuto), "upper", or "lower".
	HeaderCase string

	// GroupByField partitions rows into labeled sections by this field name,
	// preserving first-seen group order and hiding the redundant column unless
	// explicitly kept via SelectColumns or ColumnOrder. Overrides Schema.GroupBy
	// and Schema.List.GroupBy when non-empty.
	GroupByField string

	// SummaryFooter is an optional one-line summary rendered below human output
	// formats (auto, table, list, card) while leaving structured serialization
	// (json, yaml, csv, toml) and scalar plain-text outputs unchanged. Overrides
	// Schema.SummaryFooter when non-empty.
	SummaryFooter string
}

// RenderTable renders a two-column key/value table for the given node.
// Set Bordered: true for a boxed table with title and footer (like kvx CLI output).
// Set Bordered: false for just the table content without borders.
//
// For arrays of objects, if ColumnarMode is "auto" (default) or "always", the table
// will render with field names as column headers and values as rows.
//
// If Width is 0, terminal size is auto-detected.
// When Bordered is true, the table shrinks to fit its content width rather
// than always expanding to the full terminal width.
// DeriveTableOptionsFromSchema extracts column ordering and hidden fields
// from a DisplaySchema for use in non-interactive table rendering.
// Column order is derived from list config (titleField, badgeFields,
// secondaryFields, subtitleField). Hidden columns come from detail config
// (hiddenFields).
func DeriveTableOptionsFromSchema(ds *DisplaySchema) (columnOrder, hiddenColumns []string) {
	if ds == nil {
		return nil, nil
	}
	if ds.List != nil {
		seen := map[string]bool{}
		addUnique := func(field string) {
			if field != "" && !seen[field] {
				seen[field] = true
				columnOrder = append(columnOrder, field)
			}
		}
		addUnique(ds.List.TitleField)
		for _, f := range ds.List.BadgeFields {
			addUnique(f)
		}
		for _, f := range ds.List.SecondaryFields {
			addUnique(f)
		}
		if ds.List.SubtitleField != "" {
			addUnique(ds.List.SubtitleField)
		}
	}
	if ds.Detail != nil {
		seen := map[string]bool{}
		for _, f := range ds.Detail.HiddenFields {
			if !seen[f] {
				seen[f] = true
				hiddenColumns = append(hiddenColumns, f)
			}
		}
	}
	return columnOrder, hiddenColumns
}

func toFormatterHints(hints map[string]ColumnHint) map[string]formatter.ColumnHint {
	if len(hints) == 0 {
		return nil
	}
	out := make(map[string]formatter.ColumnHint, len(hints))
	for name, h := range hints {
		out[name] = formatter.ColumnHint{
			MaxWidth:     h.MaxWidth,
			HardMaxWidth: h.HardMaxWidth,
			Priority:     h.Priority,
			Align:        h.Align,
			DisplayName:  h.DisplayName,
			Hidden:       h.Hidden,
			Flex:         h.Flex,
			Format:       h.Format,
			Min:          h.Min,
			Max:          h.Max,
			Required:     h.Required,
		}
	}
	return out
}

func stampInferredRequiredHints(hints map[string]formatter.ColumnHint) map[string]formatter.ColumnHint {
	reqCols := formatter.InferSchemaRequiredColumns(hints)
	if len(reqCols) == 0 {
		return hints
	}
	cloned := make(map[string]formatter.ColumnHint, len(hints))
	maps.Copy(cloned, hints)
	for _, col := range reqCols {
		h := cloned[col]
		h.Required = true
		cloned[col] = h
	}
	return cloned
}

func mergedFormatterHints(opts TableOptions) map[string]formatter.ColumnHint {
	var schemaHints map[string]formatter.ColumnHint
	if opts.Schema != nil {
		schemaHints = stampInferredRequiredHints(opts.Schema.ColumnHints)
	}
	optHints := stampInferredRequiredHints(toFormatterHints(opts.ColumnHints))
	var merged map[string]formatter.ColumnHint
	switch {
	case len(schemaHints) == 0 && len(optHints) == 0:
		// No hints yet; RequiredColumns may still stamp entries below.
	case len(schemaHints) == 0:
		merged = optHints
	case len(optHints) == 0:
		merged = schemaHints
	default:
		merged = make(map[string]formatter.ColumnHint, max(len(schemaHints), len(optHints)))
		maps.Copy(merged, schemaHints)
		for k, v := range optHints {
			if prev, exists := merged[k]; exists && prev.Required {
				v.Required = true
			}
			merged[k] = v
		}
	}
	if len(opts.RequiredColumns) > 0 && len(merged) > 0 {
		cloned := make(map[string]formatter.ColumnHint, len(merged))
		maps.Copy(cloned, merged)
		for _, reqCol := range opts.RequiredColumns {
			if h, exists := cloned[reqCol]; exists {
				h.Required = true
				cloned[reqCol] = h
			}
		}
		merged = cloned
	}
	return merged
}

func effectiveGroupBy(opts TableOptions) string {
	if g := strings.TrimSpace(opts.GroupByField); g != "" {
		return g
	}
	if opts.Schema != nil {
		return opts.Schema.EffectiveGroupBy()
	}
	return ""
}

func effectiveSummaryFooter(opts TableOptions) string {
	if strings.TrimSpace(opts.SummaryFooter) != "" {
		return opts.SummaryFooter
	}
	if opts.Schema != nil && strings.TrimSpace(opts.Schema.SummaryFooter) != "" {
		return opts.Schema.SummaryFooter
	}
	return ""
}

func hasRenderedBottomBorder(s string) bool {
	plain := strings.TrimRight(ansi.Strip(s), "\n")
	return strings.HasSuffix(plain, "╯") || strings.HasSuffix(plain, "┘")
}

func appendTableSummaryFooter(rendered string, node any, summary string, termWidth int, noColor bool, styles formatter.RenderStyles) string {
	if strings.TrimSpace(summary) == "" || !formatter.ShouldAppendSummaryFooter(node) {
		return rendered
	}
	return formatter.AppendSummaryFooter(rendered, summary, hasRenderedBottomBorder(rendered), termWidth, noColor, styles)
}

func RenderTable(node any, opts TableOptions) string {
	summary := effectiveSummaryFooter(opts)
	opts.SummaryFooter = ""
	if opts.Schema != nil && opts.Schema.SummaryFooter != "" {
		sc := *opts.Schema
		sc.SummaryFooter = ""
		opts.Schema = &sc
	}

	explicitOrder := opts.ColumnOrder
	explicitSelect := opts.SelectColumns
	groupBy := effectiveGroupBy(opts)
	keepGroupCol := groupBy != "" && (slices.Contains(explicitSelect, groupBy) || slices.Contains(explicitOrder, groupBy))
	opts.GroupByField = groupBy

	hadExplicitGuidance := len(opts.SelectColumns) > 0 || len(opts.ColumnOrder) > 0 || len(opts.RequiredColumns) > 0 || len(opts.ColumnHints) > 0 || opts.Schema != nil || groupBy != ""

	// Auto-apply schema-derived column options when Schema is set and the
	// caller has not provided explicit overrides.
	if opts.Schema != nil {
		order, hidden := DeriveTableOptionsFromSchema(opts.Schema)
		if len(opts.ColumnOrder) == 0 && len(opts.SelectColumns) == 0 && len(order) > 0 {
			opts.ColumnOrder = order
		}
		if len(opts.HiddenColumns) == 0 && len(hidden) > 0 {
			opts.HiddenColumns = hidden
		}
	}

	th := ui.CurrentTheme()
	tc := ui.TableColorsFromTheme(th)
	formatter.SetTableTheme(tc)

	styles := formatter.StylesFromColors(tc)
	if opts.MaxValueLines != nil {
		styles.MaxValueLines = *opts.MaxValueLines
	}
	fmtHints := mergedFormatterHints(opts)
	if len(fmtHints) > 0 {
		styles.ColumnHints = fmtHints
	}

	// Auto-detect terminal width if not specified
	termWidth := opts.Width
	if termWidth <= 0 {
		termWidth, _ = DetectTerminalSize()
	}

	// Check for columnar rendering
	columnarMode := opts.ColumnarMode
	if columnarMode == "" {
		columnarMode = ColumnarModeAuto
	}

	allowDisjoint := columnarMode == ColumnarModeAlways || hadExplicitGuidance
	if shouldUseColumnarRenderingWith(node, columnarMode, allowDisjoint) {
		out := renderColumnarTable(node, opts, keepGroupCol, termWidth, styles, fmtHints, allowDisjoint, columnarMode)
		return appendTableSummaryFooter(out, node, summary, termWidth, opts.NoColor, styles)
	}

	node = formatter.ProjectObjectMap(node, opts.HiddenColumns, opts.SelectColumns, fmtHints)
	if len(opts.SelectColumns) > 0 && len(opts.ColumnOrder) == 0 {
		opts.ColumnOrder = opts.SelectColumns
	}

	// Standard KEY/VALUE table rendering
	// Create a minimal model for proper column width calculation

	// When bordered, calculate the natural content width and shrink to fit
	// so the table doesn't needlessly expand to the full terminal width.
	tableWidth := termWidth
	fitContent := false
	if opts.Bordered {
		rowOpts := navigator.DefaultRowOptions()
		if opts.ArrayStyle != "" {
			rowOpts.ArrayStyle = opts.ArrayStyle
		}
		rows := navigator.NodeToRowsWithOptions(node, rowOpts)
		naturalContentWidth := formatter.CalculateNaturalTableWidthWith(rows, styles)
		naturalTableWidth := naturalContentWidth + 2 // +2 for side borders
		if naturalTableWidth < termWidth {
			tableWidth = naturalTableWidth
			fitContent = true
		}

		// Ensure minimum width for title/footer visibility
		appName := opts.AppName
		if appName == "" {
			appName = "kvx"
		}
		path := opts.Path
		if path == "" {
			path = "_"
		}
		typeLabel := ""
		switch node.(type) {
		case map[string]any:
			typeLabel = "map: "
		case []any:
			typeLabel = "list: "
		}
		visibleRows := len(rows)
		if visibleRows == 0 {
			visibleRows = 1
		}
		pathWithSpace := fmt.Sprintf(" %s ", path)
		countWithSpace := fmt.Sprintf(" %s1/%d ", typeLabel, visibleRows)
		minFooterWidth := lipgloss.Width(pathWithSpace) + lipgloss.Width(countWithSpace) + 3
		minTableWidth := lipgloss.Width(appName) + 6
		if minFooterWidth > minTableWidth {
			minTableWidth = minFooterWidth
		}
		if tableWidth < minTableWidth {
			tableWidth = minTableWidth
		}
		if tableWidth > 2 {
			styles.MinSeparatorWidth = tableWidth - 2
		}
	}

	m := ui.InitialModel(node)
	m.NoColor = opts.NoColor
	m.Root = node
	m.Node = node
	m.WinWidth = tableWidth
	m.Layout.SetDimensions(tableWidth, 24)

	// Calculate column widths using the layout manager
	keyColWidth := opts.KeyColWidth
	if keyColWidth <= 0 {
		// Shrink key column when keys are short
		maxKey := 0
		if n, ok := node.(map[string]any); ok {
			for k := range n {
				if w := lipgloss.Width(k); w > maxKey {
					maxKey = w
				}
			}
		}
		if maxKey > 0 {
			minKey := 8
			maxKeyWidth := 30 // default max
			keyColWidth = maxKey + 2
			if keyColWidth < minKey {
				keyColWidth = minKey
			}
			if keyColWidth > maxKeyWidth {
				keyColWidth = maxKeyWidth
			}
		}
	}
	m.KeyColWidth = keyColWidth
	m.ConfiguredKeyColWidth = keyColWidth
	m.ConfiguredValueColWidth = opts.ValueColWidth
	keyW, valueW := m.Layout.CalculateColumnWidths(m.ConfiguredKeyColWidth, m.ConfiguredValueColWidth, m.AutoKeyColumnWidth)
	if valueW > 1 {
		valueW--
	}

	// Render the table content
	var tableView string
	if fitContent {
		rowOpts := navigator.DefaultRowOptions()
		if opts.ArrayStyle != "" {
			rowOpts.ArrayStyle = opts.ArrayStyle
		}
		rows := navigator.NodeToRowsWithOptions(node, rowOpts)
		tableView = formatter.RenderTableFitContentWith(rows, opts.NoColor, tableWidth-2, opts.ColumnOrder, styles)
	} else {
		tableView = formatter.RenderTableWith(node, opts.NoColor, keyW, valueW, opts.ColumnOrder, styles)
	}

	// If not bordered, return just the table content
	if !opts.Bordered {
		return appendTableSummaryFooter(tableView, node, summary, termWidth, opts.NoColor, styles)
	}

	// Add borders for bordered mode
	appName := opts.AppName
	if appName == "" {
		appName = "kvx"
	}
	path := opts.Path
	if path == "" {
		path = "_"
	}

	// Create top border - centered "╭─ appName ─────────────────────╮"
	borderChar := "─"
	availableWidth := tableWidth - 4 // -4 for "╭─" and "─╮"
	titleText := appName
	leftDashes := (availableWidth - len(titleText)) / 2
	rightDashes := availableWidth - len(titleText) - leftDashes
	topBorderLine := fmt.Sprintf("╭%s %s %s╮",
		strings.Repeat(borderChar, leftDashes),
		titleText,
		strings.Repeat(borderChar, rightDashes))

	// Apply theme colors to top border
	if !opts.NoColor && th.SeparatorColor != nil {
		borderStyle := lipgloss.NewStyle().Foreground(th.SeparatorColor)
		topBorderLine = borderStyle.Render(topBorderLine)
	}

	// Calculate row count for footer
	visibleRows := len(navigator.NodeToRows(node))
	if visibleRows == 0 {
		visibleRows = 1
	}

	// Determine node type label
	typeLabel := ""
	switch node.(type) {
	case map[string]any:
		typeLabel = "map"
	case []any:
		typeLabel = "list"
	}
	if typeLabel != "" {
		typeLabel += ": "
	}

	// Create footer: "╰ path ───────────────────── type: 1/N ╯"
	pathWithSpace := fmt.Sprintf(" %s ", path)
	countWithSpace := fmt.Sprintf(" %s1/%d ", typeLabel, visibleRows)
	// Recalculate dashes using tableWidth (which may be shrunk to fit content)
	dashes := tableWidth - lipgloss.Width(pathWithSpace) - lipgloss.Width(countWithSpace) - 2
	if dashes < 0 {
		dashes = 0
	}

	// Build bottom border with theme colors - foreground only, no background
	// to match CLI output styling
	var bottomBorderLine string
	if !opts.NoColor {
		leftText := pathWithSpace
		rightText := countWithSpace
		if th.StatusColor != nil {
			leftText = lipgloss.NewStyle().Foreground(th.StatusColor).Render(leftText)
		}
		if th.StatusSuccess != nil {
			rightText = lipgloss.NewStyle().Foreground(th.StatusSuccess).Render(rightText)
		}
		leftCorner := "╰"
		rightCorner := "╯"
		dashedLine := strings.Repeat(borderChar, dashes)
		if th.SeparatorColor != nil {
			borderStyle := lipgloss.NewStyle().Foreground(th.SeparatorColor)
			leftCorner = borderStyle.Render(leftCorner)
			rightCorner = borderStyle.Render(rightCorner)
			dashedLine = borderStyle.Render(dashedLine)
		}
		bottomBorderLine = leftCorner + leftText + dashedLine + rightText + rightCorner
	} else {
		bottomBorderLine = fmt.Sprintf("╰%s%s%s╯", pathWithSpace, strings.Repeat(borderChar, dashes), countWithSpace)
	}

	// Pad table lines to tableWidth (which may be shrunk to fit content)
	tableLines := strings.Split(tableView, "\n")
	paddedLines := make([]string, 0, len(tableLines))
	for i, line := range tableLines {
		// Skip trailing empty line
		if strings.TrimSpace(line) == "" && i == len(tableLines)-1 {
			continue
		}
		lineWidth := lipgloss.Width(line)
		padding := tableWidth - lineWidth - 2 // -2 for borders
		if padding < 0 {
			padding = 0
		}
		paddedLine := "│" + line + strings.Repeat(" ", padding) + "│"
		if !opts.NoColor && th.SeparatorColor != nil {
			borderStyle := lipgloss.NewStyle().Foreground(th.SeparatorColor)
			paddedLine = borderStyle.Render("│") + line + strings.Repeat(" ", padding) + borderStyle.Render("│")
		}
		paddedLines = append(paddedLines, paddedLine)
	}

	out := topBorderLine + "\n" + strings.Join(paddedLines, "\n") + "\n" + bottomBorderLine + "\n"
	return appendTableSummaryFooter(out, node, summary, termWidth, opts.NoColor, styles)
}

// shouldUseColumnarRenderingWith determines if columnar rendering should be used.
func shouldUseColumnarRenderingWith(node any, mode string, allowDisjoint bool) bool {
	switch mode {
	case ColumnarModeNever:
		return false
	case ColumnarModeAlways:
		if node == nil {
			return false
		}
		rv := reflect.ValueOf(node)
		return rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array
	default: // ColumnarModeAuto
		if allowDisjoint {
			ok, _ := navigator.IsObjectArray(node)
			return ok
		}
		isHomogeneous, _ := navigator.IsHomogeneousArray(node)
		return isHomogeneous
	}
}

func computeColumnarTableWidths(
	columns []string,
	rows [][]string,
	rowNumStyle string,
	fmtHints map[string]formatter.ColumnHint,
	hiddenCols []string,
	opts TableOptions,
	keepGroupCol bool,
	termWidth int,
) (tableWidth, contentWidth int) {
	tableWidth = termWidth
	if !opts.Bordered {
		return tableWidth, tableWidth
	}

	showRowNum := rowNumStyle != ArrayStyleNone
	effHidden := hiddenCols
	if _, grouped := formatter.PartitionColumnarGroups(columns, rows, opts.GroupByField); grouped {
		groupField := strings.TrimSpace(opts.GroupByField)
		if formatter.ShouldAutoHideGroupColumn(columns, groupField, hiddenCols, fmtHints, keepGroupCol) && !slices.Contains(hiddenCols, groupField) {
			effHidden = append(slices.Clone(hiddenCols), groupField)
		}
	}
	naturalContentWidth := formatter.CalculateNaturalGroupedColumnarWidthWithHints(columns, rows, showRowNum, len(rows), fmtHints, effHidden, opts.GroupByField, keepGroupCol)
	naturalTableWidth := naturalContentWidth + 2 // +2 for side borders
	if naturalTableWidth < termWidth && !formatter.HasVisibleFlexColumn(columns, fmtHints, effHidden) {
		tableWidth = naturalTableWidth
	}

	// Ensure minimum width for title/footer visibility
	appName := opts.AppName
	if appName == "" {
		appName = "kvx"
	}
	path := opts.Path
	if path == "" {
		path = "_"
	}
	pathWithSpace := fmt.Sprintf(" %s ", path)
	countWithSpace := fmt.Sprintf(" list: 1/%d ", len(rows))
	minFooterWidth := lipgloss.Width(pathWithSpace) + lipgloss.Width(countWithSpace) + 3
	minTableWidth := lipgloss.Width(appName) + 6
	if minFooterWidth > minTableWidth {
		minTableWidth = minFooterWidth
	}
	if tableWidth < minTableWidth {
		tableWidth = minTableWidth
	}

	return tableWidth, tableWidth - 2
}

// renderColumnarTable renders an object array as a multi-column table.
func renderColumnarTable(node any, opts TableOptions, keepGroupCol bool, termWidth int, styles formatter.RenderStyles, fmtHints map[string]formatter.ColumnHint, allowDisjoint bool, columnarMode string) string {
	effectiveOrder := opts.ColumnOrder
	if len(opts.SelectColumns) > 0 {
		effectiveOrder = opts.SelectColumns
	}

	columns, rows := navigator.ExtractColumnarDataWithOptions(node, allowDisjoint, effectiveOrder, fmtHints)
	if columns == nil {
		// Fall back to standard rendering
		return renderStandardTable(node, opts, termWidth, styles)
	}

	if opts.HeaderCase != "" {
		fmtHints = formatter.ApplyHeaderCaseHints(columns, fmtHints, opts.HeaderCase)
		if len(fmtHints) > 0 {
			styles.ColumnHints = fmtHints
		}
	}

	th := ui.CurrentTheme()

	// Determine row number style
	rowNumStyle := opts.ArrayStyle
	if rowNumStyle == "" {
		rowNumStyle = ArrayStyleNumbered
	}

	// Merge hidden columns from options, SelectColumns, and ColumnHints.
	baseHiddenCols := make([]string, 0, len(opts.HiddenColumns))
	hiddenSet := make(map[string]bool, len(opts.HiddenColumns))
	for _, col := range opts.HiddenColumns {
		if !hiddenSet[col] {
			baseHiddenCols = append(baseHiddenCols, col)
			hiddenSet[col] = true
		}
	}
	for name, hint := range fmtHints {
		if hint.Hidden && !hiddenSet[name] {
			baseHiddenCols = append(baseHiddenCols, name)
			hiddenSet[name] = true
		}
	}
	if len(opts.SelectColumns) > 0 {
		selectedSet := make(map[string]bool, len(opts.SelectColumns))
		for _, col := range opts.SelectColumns {
			selectedSet[col] = true
		}
		for _, col := range columns {
			if !selectedSet[col] && !hiddenSet[col] {
				baseHiddenCols = append(baseHiddenCols, col)
				hiddenSet[col] = true
			}
		}
	}

	preGroupHiddenCols := slices.Clone(baseHiddenCols)
	if _, grouped := formatter.PartitionColumnarGroups(columns, rows, opts.GroupByField); grouped {
		groupField := strings.TrimSpace(opts.GroupByField)
		if formatter.ShouldAutoHideGroupColumn(columns, groupField, baseHiddenCols, fmtHints, keepGroupCol) && !hiddenSet[groupField] {
			baseHiddenCols = append(baseHiddenCols, groupField)
			hiddenSet[groupField] = true
		}
	}

	hiddenCols := slices.Clone(baseHiddenCols)
	tableWidth, contentWidth := computeColumnarTableWidths(columns, rows, rowNumStyle, fmtHints, hiddenCols, opts, keepGroupCol, termWidth)

	readabilityWidth := contentWidth
	if opts.Bordered && termWidth-2 < readabilityWidth {
		readabilityWidth = max(termWidth-2, 0)
	}

	// Progressively drop low-priority optional columns in ColumnarModeAuto before
	// falling back to vertical list view when columns would be truncated to
	// unreadable widths. Required schema fields and SelectColumns are protected.
	protectedCols := slices.Clone(opts.SelectColumns)
	for _, reqCol := range opts.RequiredColumns {
		if !slices.Contains(protectedCols, reqCol) {
			protectedCols = append(protectedCols, reqCol)
		}
	}
	for _, reqCol := range formatter.InferSchemaRequiredColumns(fmtHints) {
		if !slices.Contains(protectedCols, reqCol) {
			protectedCols = append(protectedCols, reqCol)
		}
	}
	readableOpts := formatter.IsColumnarReadableOpts{
		HiddenColumns:    hiddenCols,
		RowNumberStyle:   rowNumStyle,
		ProtectedColumns: protectedCols,
	}
	if !formatter.IsColumnarReadable(columns, rows, readabilityWidth, fmtHints, readableOpts) {
		elided := false
		if columnarMode == ColumnarModeAuto && len(opts.SelectColumns) == 0 && formatter.HasPriorityHints(fmtHints, hiddenCols) {
			if toDrop := formatter.ColumnsToDropForReadability(columns, rows, readabilityWidth, fmtHints, readableOpts); len(toDrop) > 0 {
				hiddenCols = append(hiddenCols, toDrop...)
				tableWidth, contentWidth = computeColumnarTableWidths(columns, rows, rowNumStyle, fmtHints, hiddenCols, opts, keepGroupCol, termWidth)
				elided = true
			}
		}
		if !elided {
			return renderNarrowColumnarFallback(node, columns, preGroupHiddenCols, rowNumStyle, keepGroupCol, termWidth, opts, fmtHints, styles)
		}
	}

	// Render columnar content — pass original column names so that
	// filterColumns matches HiddenColumns correctly and the formatter
	// applies DisplayName overrides in a single place.
	tableView := formatter.RenderColumnarTableWith(columns, rows, formatter.ColumnarOptions{
		NoColor:         opts.NoColor,
		TotalWidth:      contentWidth,
		RowNumberStyle:  rowNumStyle,
		ColumnOrder:     effectiveOrder,
		HiddenColumns:   hiddenCols,
		ColumnHints:     fmtHints,
		HeaderCase:      opts.HeaderCase,
		GroupByField:    opts.GroupByField,
		KeepGroupColumn: keepGroupCol,
		FillSeparator:   opts.Bordered,
	}, styles)

	if !opts.Bordered {
		return tableView
	}

	// Add borders
	appName := opts.AppName
	if appName == "" {
		appName = "kvx"
	}
	path := opts.Path
	if path == "" {
		path = "_"
	}

	borderChar := "─"
	availableWidth := tableWidth - 4
	titleText := appName
	leftDashes := (availableWidth - len(titleText)) / 2
	rightDashes := availableWidth - len(titleText) - leftDashes
	topBorderLine := fmt.Sprintf("╭%s %s %s╮",
		strings.Repeat(borderChar, leftDashes),
		titleText,
		strings.Repeat(borderChar, rightDashes))

	if !opts.NoColor && th.SeparatorColor != nil {
		borderStyle := lipgloss.NewStyle().Foreground(th.SeparatorColor)
		topBorderLine = borderStyle.Render(topBorderLine)
	}

	// Footer
	visibleRows := len(rows)
	typeLabel := "list: "
	pathWithSpace := fmt.Sprintf(" %s ", path)
	countWithSpace := fmt.Sprintf(" %s1/%d ", typeLabel, visibleRows)
	dashes := tableWidth - lipgloss.Width(pathWithSpace) - lipgloss.Width(countWithSpace) - 2
	if dashes < 0 {
		dashes = 0
	}

	var bottomBorderLine string
	if !opts.NoColor {
		leftText := pathWithSpace
		rightText := countWithSpace
		if th.StatusColor != nil {
			leftText = lipgloss.NewStyle().Foreground(th.StatusColor).Render(leftText)
		}
		if th.StatusSuccess != nil {
			rightText = lipgloss.NewStyle().Foreground(th.StatusSuccess).Render(rightText)
		}
		leftCorner := "╰"
		rightCorner := "╯"
		dashedLine := strings.Repeat(borderChar, dashes)
		if th.SeparatorColor != nil {
			borderStyle := lipgloss.NewStyle().Foreground(th.SeparatorColor)
			leftCorner = borderStyle.Render(leftCorner)
			rightCorner = borderStyle.Render(rightCorner)
			dashedLine = borderStyle.Render(dashedLine)
		}
		bottomBorderLine = leftCorner + leftText + dashedLine + rightText + rightCorner
	} else {
		bottomBorderLine = fmt.Sprintf("╰%s%s%s╯", pathWithSpace, strings.Repeat(borderChar, dashes), countWithSpace)
	}

	// Add side borders to table lines
	tableLines := strings.Split(tableView, "\n")
	paddedLines := make([]string, 0, len(tableLines))
	for i, line := range tableLines {
		if strings.TrimSpace(line) == "" && i == len(tableLines)-1 {
			continue
		}
		lineWidth := lipgloss.Width(line)
		padding := tableWidth - lineWidth - 2
		if padding < 0 {
			padding = 0
		}
		paddedLine := "│" + line + strings.Repeat(" ", padding) + "│"
		if !opts.NoColor && th.SeparatorColor != nil {
			borderStyle := lipgloss.NewStyle().Foreground(th.SeparatorColor)
			paddedLine = borderStyle.Render("│") + line + strings.Repeat(" ", padding) + borderStyle.Render("│")
		}
		paddedLines = append(paddedLines, paddedLine)
	}

	return topBorderLine + "\n" + strings.Join(paddedLines, "\n") + "\n" + bottomBorderLine + "\n"
}

func renderNarrowColumnarFallback(
	node any,
	orderedColumns []string,
	hiddenCols []string,
	rowNumStyle string,
	keepGroupCol bool,
	availWidth int,
	opts TableOptions,
	fmtHints map[string]formatter.ColumnHint,
	styles formatter.RenderStyles,
) string {
	if len(opts.SelectColumns) == 0 && opts.Schema != nil && opts.Schema.List != nil && opts.Schema.List.TitleField != "" {
		if compact := renderCompactSchemaList(node, opts.Schema.List, hiddenCols, availWidth, opts, fmtHints, styles); compact != "" {
			return compact
		}
	}
	return formatter.FormatAsListWith(node, formatter.ListOptions{
		NoColor:         opts.NoColor,
		ArrayStyle:      rowNumStyle,
		HiddenColumns:   hiddenCols,
		ColumnOrder:     orderedColumns,
		SelectColumns:   opts.SelectColumns,
		RequiredColumns: opts.RequiredColumns,
		ColumnHints:     fmtHints,
		OmitEmpty:       true,
		GroupByField:    opts.GroupByField,
		KeepGroupColumn: keepGroupCol,
		ExplicitKeepSet: true,
		Width:           availWidth,
	}, styles)
}

func renderCompactSchemaList(
	node any,
	listCfg *ListDisplayConfig,
	hiddenCols []string,
	availWidth int,
	opts TableOptions,
	fmtHints map[string]formatter.ColumnHint,
	styles formatter.RenderStyles,
) string {
	objs := extractStringKeyMaps(node)
	if len(objs) == 0 {
		return ""
	}

	hiddenSet := make(map[string]bool, len(hiddenCols))
	for _, col := range hiddenCols {
		hiddenSet[col] = true
	}

	effArrayStyle := opts.ArrayStyle
	if effArrayStyle == "" {
		effArrayStyle = listCfg.ArrayStyle
	}

	th := ui.CurrentTheme()
	titleStyle := lipgloss.NewStyle().Bold(true)
	badgeStyle := lipgloss.NewStyle()
	if !opts.NoColor {
		titleStyle = titleStyle.Foreground(th.KeyColor)
		badgeStyle = badgeStyle.Foreground(th.HeaderFG).Background(th.HeaderBG)
	}
	badgeStyles := styles
	badgeStyles.Value = badgeStyle
	if !opts.NoColor {
		badgeStyles.StatusSuccess = badgeStyles.StatusSuccess.Background(th.HeaderBG)
		badgeStyles.StatusColor = badgeStyles.StatusColor.Background(th.HeaderBG)
		badgeStyles.StatusError = badgeStyles.StatusError.Background(th.HeaderBG)
		badgeStyles.DebugColor = badgeStyles.DebugColor.Background(th.HeaderBG)
		badgeStyles.Separator = badgeStyles.Separator.Background(th.HeaderBG)
	}

	maxSubLines := listCfg.SubtitleMaxLines
	if maxSubLines <= 0 {
		maxSubLines = 1
	}
	contIndent := "  "
	if availWidth > 0 && availWidth <= 4 {
		contIndent = ""
	}
	indentWidth := lipgloss.Width(contIndent)
	subWidth := availWidth - indentWidth
	if availWidth <= 0 {
		subWidth = 78
	} else if subWidth < 1 {
		subWidth = 1
	}

	renderItem := func(origIdx, displayIdx int, obj map[string]any) string {
		var itemLines []string

		prefix := ""
		if effArrayStyle != "" && effArrayStyle != ArrayStyleNone {
			idxForPrefix := displayIdx
			if effArrayStyle == ArrayStyleIndex {
				idxForPrefix = origIdx
			}
			if idx := formatter.FormatArrayIndex(idxForPrefix, effArrayStyle); idx != "" {
				plainPrefix := idx + " "
				switch {
				case availWidth > 0 && lipgloss.Width(plainPrefix) >= availWidth:
					prefix = truncateDisplayWidth(idx, availWidth)
					if !opts.NoColor {
						prefix = styles.Key.Render(prefix)
					}
				case opts.NoColor:
					prefix = plainPrefix
				default:
					prefix = styles.Key.Render(idx) + " "
				}
			}
		}

		rawTitle := ""
		if !hiddenSet[listCfg.TitleField] {
			rawTitle = formatter.EscapeControlChars(strings.TrimSpace(formatter.Stringify(obj[listCfg.TitleField])))
		}
		if rawTitle == "" {
			rawTitle = fmt.Sprintf("[%d]", origIdx)
		}
		titleText := rawTitle
		if h, ok := fmtHints[listCfg.TitleField]; ok && h.Format != "" {
			titleText = formatter.FormatSemanticValue(rawTitle, h, opts.NoColor)
		}
		prefixWidth := lipgloss.Width(prefix)
		if availWidth > 0 {
			titleBudget := availWidth - prefixWidth
			if titleBudget <= 0 {
				titleText = ""
			} else if lipgloss.Width(titleText) > titleBudget {
				titleText = truncateDisplayWidth(titleText, titleBudget)
			}
		}
		if titleText != "" && !opts.NoColor {
			titleText = titleStyle.Render(titleText)
		}

		var badges []string
		for _, bf := range listCfg.BadgeFields {
			if hiddenSet[bf] {
				continue
			}
			rawBadges := extractBadgeStrings(obj[bf])
			hint := fmtHints[bf]
			for _, raw := range rawBadges {
				formatted := raw
				if hint.Format != "" {
					formatted = formatter.FormatSemanticValue(raw, hint, opts.NoColor)
				}
				if opts.NoColor {
					plainBadge := "[" + formatted + "]"
					if availWidth > 0 && lipgloss.Width(plainBadge) > subWidth {
						if subWidth >= 3 {
							plainBadge = "[" + truncateDisplayWidth(formatted, subWidth-2) + "]"
						} else {
							plainBadge = truncateDisplayWidth(plainBadge, subWidth)
						}
					}
					badges = append(badges, plainBadge)
				} else {
					cellText := " " + formatted + " "
					if availWidth > 0 && lipgloss.Width(cellText) > subWidth {
						if subWidth >= 3 {
							cellText = " " + truncateDisplayWidth(formatted, subWidth-2) + " "
						} else {
							cellText = truncateDisplayWidth(formatted, subWidth)
						}
					}
					badges = append(badges, formatter.StyleSemanticCell(cellText, raw, hint, false, badgeStyles))
				}
			}
		}

		headerLine := prefix + titleText
		for _, badge := range badges {
			cand := headerLine + " " + badge
			if headerLine == "" {
				cand = badge
			}
			if availWidth > 0 && lipgloss.Width(cand) > availWidth {
				if headerLine != "" {
					itemLines = append(itemLines, headerLine)
				}
				headerLine = contIndent + badge
			} else {
				headerLine = cand
			}
		}
		if headerLine != "" {
			itemLines = append(itemLines, headerLine)
		}

		if listCfg.SubtitleField != "" && !hiddenSet[listCfg.SubtitleField] {
			if rawSub := strings.Join(strings.Fields(formatter.Stringify(obj[listCfg.SubtitleField])), " "); rawSub != "" {
				escapedSub := formatter.EscapeControlChars(rawSub)
				for _, sl := range wrapAndCapLines(escapedSub, subWidth, maxSubLines) {
					if !opts.NoColor {
						sl = styles.Value.Render(sl)
					}
					itemLines = append(itemLines, contIndent+sl)
				}
			}
		}

		if len(listCfg.SecondaryFields) > 0 {
			var secParts []string
			for _, sf := range listCfg.SecondaryFields {
				if hiddenSet[sf] {
					continue
				}
				raw := formatter.EscapeControlChars(strings.TrimSpace(formatter.Stringify(obj[sf])))
				if raw == "" {
					continue
				}
				hint := fmtHints[sf]
				formatted := raw
				if hint.Format != "" {
					formatted = formatter.FormatSemanticValue(raw, hint, opts.NoColor)
				}
				if availWidth > 0 && lipgloss.Width(formatted) > subWidth {
					formatted = truncateDisplayWidth(formatted, subWidth)
				}
				if !opts.NoColor {
					formatted = formatter.StyleSemanticCell(formatted, raw, hint, false, styles)
				}
				secParts = append(secParts, formatted)
			}
			if len(secParts) > 0 {
				sep := " · "
				if !opts.NoColor {
					sep = styles.Separator.Render(sep)
				}
				curSec := contIndent + secParts[0]
				for _, part := range secParts[1:] {
					cand := curSec + sep + part
					if availWidth > 0 && lipgloss.Width(cand) > availWidth {
						itemLines = append(itemLines, curSec)
						curSec = contIndent + part
					} else {
						curSec = cand
					}
				}
				itemLines = append(itemLines, curSec)
			}
		}

		return strings.Join(itemLines, "\n")
	}

	groupField := strings.TrimSpace(opts.GroupByField)
	if groupField == "" && listCfg != nil {
		groupField = strings.TrimSpace(listCfg.GroupBy)
	}
	if groupField != "" {
		anyObjs := make([]any, len(objs))
		for i, obj := range objs {
			anyObjs[i] = obj
		}
		if groups, grouped := formatter.PartitionObjectGroups(anyObjs, groupField); grouped {
			sections := make([]string, 0, len(groups))
			displayIdx := 0
			for _, grp := range groups {
				groupItems := make([]string, 0, len(grp.Indices))
				for _, origIdx := range grp.Indices {
					if origIdx >= 0 && origIdx < len(objs) {
						groupItems = append(groupItems, renderItem(origIdx, displayIdx, objs[origIdx]))
						displayIdx++
					}
				}
				if len(groupItems) == 0 {
					continue
				}
				hdr := formatter.RenderGroupHeader(grp.Label, availWidth, opts.NoColor, styles)
				sections = append(sections, hdr+"\n"+strings.Join(groupItems, "\n\n"))
			}
			if len(sections) > 0 {
				return strings.Join(sections, "\n\n") + "\n"
			}
		}
	}

	items := make([]string, 0, len(objs))
	for i, obj := range objs {
		items = append(items, renderItem(i, i, obj))
	}
	return strings.Join(items, "\n\n") + "\n"
}

func extractStringKeyMaps(node any) []map[string]any {
	if node == nil {
		return nil
	}
	rv := reflect.ValueOf(node)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil
	}
	out := make([]map[string]any, 0, rv.Len())
	for i := range rv.Len() {
		if m, ok := toStringKeyMapPanel(rv.Index(i).Interface()); ok {
			out = append(out, m)
		}
	}
	return out
}

func toStringKeyMapPanel(v any) (map[string]any, bool) {
	if v == nil {
		return nil, false
	}
	if m, ok := v.(map[string]any); ok {
		return m, true
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, false
		}
		if rv.Kind() == reflect.Pointer {
			if _, ok := rv.Interface().(fmt.Stringer); ok {
				return nil, false
			}
		}
		rv = rv.Elem()
	}
	if _, ok := rv.Interface().(fmt.Stringer); ok {
		return nil, false
	}
	if rv.Kind() != reflect.Map || rv.Type().Key().Kind() != reflect.String {
		return nil, false
	}
	if m, ok := rv.Interface().(map[string]any); ok {
		return m, true
	}
	out := make(map[string]any, rv.Len())
	for _, k := range rv.MapKeys() {
		out[k.String()] = rv.MapIndex(k).Interface()
	}
	return out, true
}

func extractBadgeStrings(v any) []string {
	return extractBadgeStringsVisited(v, nil)
}

func extractBadgeStringsVisited(v any, visited map[formatter.ContainerIdentity]bool) []string {
	if v == nil {
		return nil
	}
	val, rv, isNil, isStringer := unwrapAutoValue(v)
	if isNil {
		return nil
	}
	if isStringer {
		s := formatter.EscapeControlChars(strings.TrimSpace(formatter.Stringify(fmt.Sprint(val))))
		if s == "" {
			return nil
		}
		return []string{s}
	}
	if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		if id, hasID := formatter.ActiveContainerIdentity(v); hasID {
			if visited[id] {
				return nil
			}
			if visited == nil {
				visited = make(map[formatter.ContainerIdentity]bool, 4)
			}
			visited[id] = true
			defer delete(visited, id)
		}
		out := make([]string, 0, rv.Len())
		for i := range rv.Len() {
			out = append(out, extractBadgeStringsVisited(rv.Index(i).Interface(), visited)...)
		}
		return out
	}
	s := formatter.EscapeControlChars(strings.TrimSpace(formatter.Stringify(val)))
	if s == "" {
		return nil
	}
	return []string{s}
}

func wrapAndCapLines(text string, width, maxLines int) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := truncateDisplayWidth(words[0], width)
	for _, w := range words[1:] {
		cand := cur + " " + w
		if lipgloss.Width(cand) > width {
			lines = append(lines, cur)
			cur = truncateDisplayWidth(w, width)
		} else {
			cur = cand
		}
	}
	lines = append(lines, cur)

	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[:maxLines]
		last := lines[maxLines-1]
		if !strings.HasSuffix(last, "...") {
			if lipgloss.Width(last)+3 <= width {
				lines[maxLines-1] = last + "..."
			} else {
				lines[maxLines-1] = truncateDisplayWidth(last+"...", width)
			}
		}
	}
	return lines
}

func truncateDisplayWidth(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	tail := "..."
	target := maxWidth - 3
	if maxWidth <= 3 {
		tail = ""
		target = maxWidth
	}
	// Segment grapheme clusters explicitly via FirstGraphemeCluster because
	// ASCII-leading emoji sequences (such as keycaps "1️⃣") bypass Utf8State
	// cluster measurement in ansi.Truncate while measuring width 2 in lipgloss.Width.
	var b strings.Builder
	cur := 0
	for rem := s; rem != ""; {
		cluster, cw := ansi.FirstGraphemeCluster(rem, ansi.GraphemeWidth)
		if cluster == "" || cur+cw > target {
			break
		}
		b.WriteString(cluster)
		cur += cw
		rem = rem[len(cluster):]
	}
	b.WriteString(tail)
	return b.String()
}

// renderStandardTable renders a standard KEY/VALUE table.
func renderStandardTable(node any, opts TableOptions, termWidth int, styles formatter.RenderStyles) string {
	node = formatter.ProjectObjectMap(node, opts.HiddenColumns, opts.SelectColumns, styles.ColumnHints)
	if len(opts.SelectColumns) > 0 && len(opts.ColumnOrder) == 0 {
		opts.ColumnOrder = opts.SelectColumns
	}
	m := ui.InitialModel(node)
	m.NoColor = opts.NoColor
	m.Root = node
	m.Node = node
	m.WinWidth = termWidth
	m.Layout.SetDimensions(termWidth, 24)

	keyColWidth := opts.KeyColWidth
	if keyColWidth <= 0 {
		maxKey := 0
		if n, ok := node.(map[string]any); ok {
			for k := range n {
				if w := lipgloss.Width(k); w > maxKey {
					maxKey = w
				}
			}
		}
		if maxKey > 0 {
			minKey := 8
			maxKeyWidth := 30
			keyColWidth = maxKey + 2
			if keyColWidth < minKey {
				keyColWidth = minKey
			}
			if keyColWidth > maxKeyWidth {
				keyColWidth = maxKeyWidth
			}
		}
	}
	m.KeyColWidth = keyColWidth
	m.ConfiguredKeyColWidth = keyColWidth
	m.ConfiguredValueColWidth = opts.ValueColWidth
	keyW, valueW := m.Layout.CalculateColumnWidths(m.ConfiguredKeyColWidth, m.ConfiguredValueColWidth, m.AutoKeyColumnWidth)
	if valueW > 1 {
		valueW--
	}

	return formatter.RenderTableWith(node, opts.NoColor, keyW, valueW, opts.ColumnOrder, styles)
}

// RenderList renders data in a vertical list format.
// Arrays of objects display each element with an index header and indented properties.
// Maps display as key/value pairs. Scalars display as "value: <v>".
//
// This is the counterpart to RenderTable: use RenderTable for columnar output
// and RenderList for vertical per-object output.
//
//	fmt.Print(tui.RenderList(data, tui.ListOptions{}))
func RenderList(node any, opts ListOptions) string {
	th := ui.CurrentTheme()
	styles := formatter.StylesFromColors(ui.TableColorsFromTheme(th))
	keepGroupCol := opts.GroupByField != "" && (slices.Contains(opts.SelectColumns, strings.TrimSpace(opts.GroupByField)) || slices.Contains(opts.ColumnOrder, strings.TrimSpace(opts.GroupByField)))
	return formatter.FormatAsListWith(node, formatter.ListOptions{
		NoColor:         opts.NoColor,
		ArrayStyle:      opts.ArrayStyle,
		HiddenColumns:   opts.HiddenColumns,
		ColumnOrder:     opts.ColumnOrder,
		SelectColumns:   opts.SelectColumns,
		RequiredColumns: opts.RequiredColumns,
		ColumnHints:     stampInferredRequiredHints(toFormatterHints(opts.ColumnHints)),
		OmitEmpty:       opts.OmitEmpty,
		GroupByField:    opts.GroupByField,
		KeepGroupColumn: keepGroupCol,
		ExplicitKeepSet: true,
		SummaryFooter:   opts.SummaryFooter,
		Width:           opts.Width,
	}, styles)
}

// ListOptions controls list output formatting.
type ListOptions struct {
	NoColor         bool                  // disable color output
	ArrayStyle      string                // array index style: index, numbered, bullet, none
	HiddenColumns   []string              // columns to exclude from output
	ColumnOrder     []string              // preferred key display order; unlisted keys appended alphabetically
	SelectColumns   []string              // when non-empty, project only these keys in order
	RequiredColumns []string              // explicit required fields preserved under OmitEmpty even without ColumnHints
	ColumnHints     map[string]ColumnHint // optional per-field display/semantic formatting hints
	OmitEmpty       bool                  // omit nil, "", empty map, and empty slice/array fields
	GroupByField    string                // optional field name to partition homogeneous object arrays into sections
	SummaryFooter   string                // optional summary line appended beneath map or object-list output
	Width           int                   // optional width constraint for group headers and summary footer
}

// TreeOptions controls ASCII tree output formatting.
type TreeOptions = formatter.TreeOptions

// MermaidOptions controls Mermaid diagram output formatting.
type MermaidOptions = formatter.MermaidOptions

// PlanOptions controls phased execution plan output formatting.
type PlanOptions struct {
	// Width is the available terminal width in columns (if <= 0, auto-detect terminal width).
	Width int

	// NoColor disables ANSI color sequences while preserving badges and structure.
	NoColor bool

	// Config provides optional x-kvx-plan field mappings. When nil, common plan
	// wrappers (phases, actions, steps, changes, actionPlan) and fields are
	// detected automatically.
	Config *PlanDisplayConfig

	// ColumnHints provides optional per-property semantic formatting hints.
	ColumnHints map[string]ColumnHint

	// SelectedID highlights the matching action entry for interactive navigation.
	SelectedID string
}

// SchemaDocOptions controls standalone schema / property-tree rendering.
type SchemaDocOptions struct {
	// Width is the available terminal width in columns (if <= 0, auto-detect terminal width).
	Width int

	// NoColor disables ANSI color sequences while preserving structure and markers.
	NoColor bool

	// Title is an optional heading rendered above the property tree.
	Title string

	// MaxDepth caps recursive nested property expansion (defaults to 12 when <= 0).
	MaxDepth int

	// FieldOrder specifies preferred top-level property ordering before falling back
	// to required-first alphabetical ordering.
	FieldOrder []string
}

// GraphOptions controls phased terminal DAG output formatting.
type GraphOptions struct {
	// Width is the available terminal width in columns (if <= 0, auto-detect terminal width).
	Width int

	// NoColor disables ANSI color sequences while preserving box-drawing borders.
	NoColor bool

	// Direction overrides layout orientation: "auto" (default: LR when stages fit
	// Width, TD otherwise), "LR", or "TD".
	Direction string

	// Config provides optional x-kvx-graph field mappings. When nil, common
	// dependsOn arrays/maps and wrapper keys (nodes, actions, actionPlan) are
	// detected automatically.
	Config *GraphDisplayConfig

	// ColumnHints provides optional per-property semantic formatting hints.
	ColumnHints map[string]ColumnHint

	// SelectedID highlights the matching node card for interactive navigation.
	SelectedID string
}

// RenderTree renders data as an ASCII tree structure.
// Maps become branches with keys as labels, arrays show indexed children,
// and scalar values are displayed inline at leaves.
//
//	fmt.Print(tui.RenderTree(data, tui.TreeOptions{}))
func RenderTree(node any, opts TreeOptions) string {
	return formatter.FormatAsTree(node, opts)
}

// RenderMermaid renders data as a Mermaid flowchart diagram.
// Maps become nodes with edges to child nodes, arrays show indexed children,
// and scalar values are displayed as node labels.
//
//	fmt.Print(tui.RenderMermaid(data, tui.MermaidOptions{}))
func RenderMermaid(node any, opts MermaidOptions) string {
	return formatter.FormatAsMermaid(node, opts)
}

// RenderGraph renders data as a phased terminal DAG diagram.
// If opts.Width <= 0, terminal width is auto-detected.
func RenderGraph(node any, opts GraphOptions) string {
	if opts.Width <= 0 {
		opts.Width, _ = DetectTerminalSize()
	}
	th := ui.CurrentTheme()
	styles := formatter.StylesFromColors(ui.TableColorsFromTheme(th))
	fmtHints := toFormatterHints(opts.ColumnHints)
	if len(fmtHints) > 0 {
		styles.ColumnHints = fmtHints
	}
	return formatter.FormatAsGraphWith(node, formatter.GraphOptions{
		Width:       opts.Width,
		NoColor:     opts.NoColor,
		Direction:   opts.Direction,
		Config:      opts.Config,
		ColumnHints: fmtHints,
		SelectedID:  opts.SelectedID,
	}, styles)
}

// RenderPlan renders data as a phased execution plan (dry-run / WhatIf view).
// If opts.Width <= 0, terminal width is auto-detected.
func RenderPlan(node any, opts PlanOptions) string {
	if opts.Width <= 0 {
		opts.Width, _ = DetectTerminalSize()
	}
	th := ui.CurrentTheme()
	styles := formatter.StylesFromColors(ui.TableColorsFromTheme(th))
	fmtHints := toFormatterHints(opts.ColumnHints)
	if len(fmtHints) > 0 {
		styles.ColumnHints = fmtHints
	}
	return formatter.FormatAsPlanWith(node, formatter.PlanOptions{
		Width:       opts.Width,
		NoColor:     opts.NoColor,
		Config:      opts.Config,
		ColumnHints: fmtHints,
		SelectedID:  opts.SelectedID,
	}, styles)
}

// RenderSchemaDoc renders a JSON Schema document (map, JSON bytes/string, or struct)
// or normalized field descriptors as a width-wrapped recursive property-reference tree.
// If opts.Width <= 0, terminal width is auto-detected.
func RenderSchemaDoc(schema any, opts SchemaDocOptions) string {
	if opts.Width <= 0 {
		opts.Width, _ = DetectTerminalSize()
	}
	th := ui.CurrentTheme()
	return ui.RenderSchemaDocWith(schema, ui.SchemaDocRenderOptions{
		Width:      opts.Width,
		NoColor:    opts.NoColor,
		Title:      opts.Title,
		MaxDepth:   opts.MaxDepth,
		FieldOrder: opts.FieldOrder,
		Theme:      &th,
	})
}

func isStringKeyMapNode(node any) bool {
	if node == nil {
		return false
	}
	if _, ok := node.(map[string]any); ok {
		return true
	}
	rv := reflect.ValueOf(node)
	return rv.Kind() == reflect.Map && rv.Type().Key().Kind() == reflect.String
}

// RenderCard renders an object (or slice of objects) as an unclipped,
// width-wrapped x-kvx-detail card reading opts.Schema directly without
// touching CLI globals. Cards render with a rounded border by default; set
// opts.Borderless to true to omit the outer border. Falls back to RenderTable
// when opts.Schema or opts.Schema.Detail is nil or node is not an
// object/object-slice.
func RenderCard(node any, opts TableOptions) string {
	if opts.Schema == nil || opts.Schema.Detail == nil || node == nil {
		return RenderTable(node, opts)
	}

	termWidth := opts.Width
	if termWidth <= 0 {
		termWidth, _ = DetectTerminalSize()
	}

	th := ui.CurrentTheme()
	styles := formatter.StylesFromColors(ui.TableColorsFromTheme(th))
	fmtHints := mergedFormatterHints(opts)
	bordered := !opts.Borderless
	summary := effectiveSummaryFooter(opts)

	if isStringKeyMapNode(node) {
		card := ui.RenderDetailCard(node, opts.Schema, ui.StaticCardOptions{
			Width:       termWidth,
			NoColor:     opts.NoColor,
			Bordered:    bordered,
			AppName:     opts.AppName,
			FooterHint:  opts.FooterHint,
			Theme:       &th,
			ColumnHints: fmtHints,
		})
		return appendTableSummaryFooter(card, node, summary, termWidth, opts.NoColor, styles)
	}

	rv := reflect.ValueOf(node)
	if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		if rv.Len() == 0 {
			return appendTableSummaryFooter("", node, summary, termWidth, opts.NoColor, styles)
		}
		cards := make([]string, 0, rv.Len())
		for i := range rv.Len() {
			elem := rv.Index(i).Interface()
			if !isStringKeyMapNode(elem) {
				return RenderTable(node, opts)
			}
			hint := ""
			if bordered || i == rv.Len()-1 {
				hint = opts.FooterHint
			}
			card := ui.RenderDetailCard(elem, opts.Schema, ui.StaticCardOptions{
				Width:       termWidth,
				NoColor:     opts.NoColor,
				Bordered:    bordered,
				AppName:     opts.AppName,
				FooterHint:  hint,
				Theme:       &th,
				ColumnHints: fmtHints,
			})
			if card != "" {
				cards = append(cards, strings.TrimRight(card, "\n"))
			}
		}
		if len(cards) == 0 {
			return appendTableSummaryFooter("", node, summary, termWidth, opts.NoColor, styles)
		}
		out := strings.Join(cards, "\n\n") + "\n"
		return appendTableSummaryFooter(out, node, summary, termWidth, opts.NoColor, styles)
	}

	return RenderTable(node, opts)
}

// Render formats data according to the given OutputFormat.
//
// FormatTable, FormatCard, FormatGraph, FormatPlan, FormatList, and FormatAuto accept
// TableOptions for fine-tuning (borders, columnar mode, column hints, display
// schema, etc.). Serialization formats (FormatYAML, FormatJSON, FormatCSV,
// FormatTOML) ignore opts and render plain serialized output.
//
// Example:
//
//	fmt.Print(tui.Render(data, tui.FormatTable, tui.TableOptions{Bordered: true}))
//	fmt.Print(tui.Render(data, tui.FormatCard, tui.TableOptions{Schema: ds}))
//	fmt.Print(tui.Render(data, tui.FormatJSON, tui.TableOptions{}))
//	fmt.Print(tui.Render(data, tui.FormatCSV, tui.TableOptions{}))
func Render(node any, format OutputFormat, opts TableOptions) string {
	switch format {
	case FormatTable:
		return RenderTable(node, opts)
	case FormatCard:
		return RenderCard(node, opts)
	case FormatList:
		explicitOrder := opts.ColumnOrder
		explicitSelect := opts.SelectColumns
		groupBy := effectiveGroupBy(opts)
		keepGroupCol := groupBy != "" && (slices.Contains(explicitSelect, groupBy) || slices.Contains(explicitOrder, groupBy))
		if opts.Schema != nil {
			order, hidden := DeriveTableOptionsFromSchema(opts.Schema)
			if len(opts.ColumnOrder) == 0 && len(opts.SelectColumns) == 0 && len(order) > 0 {
				opts.ColumnOrder = order
			}
			if len(opts.HiddenColumns) == 0 && len(hidden) > 0 {
				opts.HiddenColumns = hidden
			}
		}
		th := ui.CurrentTheme()
		styles := formatter.StylesFromColors(ui.TableColorsFromTheme(th))
		return formatter.FormatAsListWith(node, formatter.ListOptions{
			NoColor:         opts.NoColor,
			ArrayStyle:      opts.ArrayStyle,
			HiddenColumns:   opts.HiddenColumns,
			ColumnOrder:     opts.ColumnOrder,
			SelectColumns:   opts.SelectColumns,
			RequiredColumns: opts.RequiredColumns,
			ColumnHints:     mergedFormatterHints(opts),
			OmitEmpty:       opts.OmitEmpty,
			GroupByField:    groupBy,
			KeepGroupColumn: keepGroupCol,
			ExplicitKeepSet: true,
			SummaryFooter:   effectiveSummaryFooter(opts),
			Width:           opts.Width,
		}, styles)
	case FormatYAML:
		return renderYAML(node)
	case FormatJSON:
		return renderJSON(node)
	case FormatCSV:
		return formatter.FormatAsCSV(node)
	case FormatTOML:
		return renderTOML(node)
	case FormatTree:
		return RenderTree(node, TreeOptions{
			OmitEmpty:   opts.OmitEmpty,
			ArrayStyle:  opts.ArrayStyle,
			ColumnOrder: opts.ColumnOrder,
		})
	case FormatMermaid:
		return RenderMermaid(node, MermaidOptions{})
	case FormatGraph:
		width := opts.Width
		if width <= 0 {
			width, _ = DetectTerminalSize()
		}
		var graphCfg *GraphDisplayConfig
		if opts.Schema != nil {
			graphCfg = opts.Schema.Graph
		}
		th := ui.CurrentTheme()
		styles := formatter.StylesFromColors(ui.TableColorsFromTheme(th))
		fmtHints := mergedFormatterHints(opts)
		if len(fmtHints) > 0 {
			styles.ColumnHints = fmtHints
		}
		graphOut := formatter.FormatAsGraphWith(node, formatter.GraphOptions{
			Width:       width,
			NoColor:     opts.NoColor,
			Config:      graphCfg,
			ColumnHints: fmtHints,
		}, styles)
		return appendTableSummaryFooter(graphOut, node, effectiveSummaryFooter(opts), width, opts.NoColor, styles)
	case FormatPlan:
		width := opts.Width
		if width <= 0 {
			width, _ = DetectTerminalSize()
		}
		var planCfg *PlanDisplayConfig
		if opts.Schema != nil {
			planCfg = opts.Schema.Plan
		}
		th := ui.CurrentTheme()
		styles := formatter.StylesFromColors(ui.TableColorsFromTheme(th))
		fmtHints := mergedFormatterHints(opts)
		if len(fmtHints) > 0 {
			styles.ColumnHints = fmtHints
		}
		planOut := formatter.FormatAsPlanWith(node, formatter.PlanOptions{
			Width:       width,
			NoColor:     opts.NoColor,
			Config:      planCfg,
			ColumnHints: fmtHints,
		}, styles)
		return appendTableSummaryFooter(planOut, node, effectiveSummaryFooter(opts), width, opts.NoColor, styles)
	case FormatAuto:
		if unwrapped, _, isNil, isStringer := unwrapAutoValue(node); !isNil && !isStringer {
			node = unwrapped
		}
		if opts.Schema != nil && opts.Schema.Plan != nil && formatter.IsPlanCollection(node, opts.Schema.Plan, true) {
			return Render(node, FormatPlan, opts)
		}
		if opts.Schema != nil && opts.Schema.Graph != nil && formatter.IsGraphCollection(node, opts.Schema.Graph, true) {
			return Render(node, FormatGraph, opts)
		}
		if opts.Schema != nil && opts.Schema.Detail != nil && isStringKeyMapNode(node) {
			return RenderCard(node, opts)
		}
		if plain, ok := renderAutoPlainText(node); ok {
			summary := effectiveSummaryFooter(opts)
			if strings.TrimSpace(summary) == "" {
				return plain
			}
			width := opts.Width
			if width <= 0 {
				width, _ = DetectTerminalSize()
			}
			styles := formatter.StylesFromColors(ui.TableColorsFromTheme(ui.CurrentTheme()))
			return appendTableSummaryFooter(plain, node, summary, width, opts.NoColor, styles)
		}
		if isStringKeyMapNode(node) && (opts.Schema == nil || (opts.Schema.Detail == nil && opts.Schema.Graph == nil && opts.Schema.Plan == nil)) {
			effectiveOrder := opts.ColumnOrder
			effectiveHidden := opts.HiddenColumns
			if opts.Schema != nil {
				order, hidden := DeriveTableOptionsFromSchema(opts.Schema)
				if len(effectiveOrder) == 0 && len(opts.SelectColumns) == 0 && len(order) > 0 {
					effectiveOrder = order
				}
				if len(effectiveHidden) == 0 && len(hidden) > 0 {
					effectiveHidden = hidden
				}
			}
			if len(opts.SelectColumns) > 0 {
				effectiveOrder = opts.SelectColumns
			}
			fmtHints := mergedFormatterHints(opts)
			projected := formatter.ProjectObjectMap(node, effectiveHidden, opts.SelectColumns, fmtHints)
			if hasNestedMapOrObjectSlice(projected) {
				var rootIDs []formatter.ContainerIdentity
				if origID, ok := formatter.ActiveContainerIdentity(node); ok {
					rootIDs = append(rootIDs, origID)
				}
				treeOut := formatter.FormatAsTreeWithRootIdentities(projected, TreeOptions{
					OmitEmpty:   opts.OmitEmpty,
					ArrayStyle:  opts.ArrayStyle,
					ColumnOrder: effectiveOrder,
				}, rootIDs...)
				styles := formatter.StylesFromColors(ui.TableColorsFromTheme(ui.CurrentTheme()))
				return appendTableSummaryFooter(treeOut, node, effectiveSummaryFooter(opts), opts.Width, opts.NoColor, styles)
			}
		}
		if opts.HeaderCase == "" {
			opts.HeaderCase = HeaderCaseTitle
		}
		return RenderTable(node, opts)
	}

	return RenderTable(node, opts)
}

func unwrapAutoValue(v any) (val any, rv reflect.Value, isNil bool, isStringer bool) {
	if v == nil {
		return nil, reflect.Value{}, true, false
	}
	rv = reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, reflect.Value{}, true, false
		}
		if rv.Kind() == reflect.Pointer {
			if _, ok := rv.Interface().(fmt.Stringer); ok {
				return rv.Interface(), rv, false, true
			}
		}
		rv = rv.Elem()
	}
	if _, ok := rv.Interface().(fmt.Stringer); ok {
		return rv.Interface(), rv, false, true
	}
	return rv.Interface(), rv, false, false
}

func renderAutoPlainText(node any) (string, bool) {
	val, rv, isNil, isStringer := unwrapAutoValue(node)
	if isNil {
		return fmt.Sprint(nil) + "\n", true
	}
	if isStringer {
		return fmt.Sprint(val) + "\n", true
	}

	switch rv.Kind() { //nolint:exhaustive // non-container kinds are scalars
	case reflect.Map:
		return "", false
	case reflect.Slice, reflect.Array:
		if rv.Len() == 0 {
			return "", true
		}
		for i := range rv.Len() {
			if !isAutoScalarValue(rv.Index(i).Interface()) {
				return "", false
			}
		}
		var b strings.Builder
		for i := range rv.Len() {
			_, _ = fmt.Fprint(&b, derefScalarValue(rv.Index(i).Interface()))
			b.WriteByte('\n')
		}
		return b.String(), true
	case reflect.Struct:
		return "", false
	default:
		return fmt.Sprint(val) + "\n", true
	}
}

func isAutoScalarValue(v any) bool {
	_, rv, isNil, isStringer := unwrapAutoValue(v)
	if isNil || isStringer {
		return true
	}
	switch rv.Kind() { //nolint:exhaustive // non-container kinds are scalars
	case reflect.Map, reflect.Slice, reflect.Array, reflect.Struct:
		return false
	default:
		return true
	}
}

func derefScalarValue(v any) any {
	val, _, isNil, _ := unwrapAutoValue(v)
	if isNil {
		return nil
	}
	return val
}

func hasNestedMapOrObjectSlice(node any) bool {
	m, ok := toStringKeyMapPanel(node)
	if !ok || len(m) == 0 {
		return false
	}
	var visited map[formatter.ContainerIdentity]bool
	if id, hasID := formatter.ActiveContainerIdentity(node); hasID {
		visited = map[formatter.ContainerIdentity]bool{id: true}
	}
	for _, val := range m {
		if isNestedContainerValue(val, visited) {
			return true
		}
	}
	return false
}

func isNestedContainerValue(v any, visited map[formatter.ContainerIdentity]bool) bool {
	if v == nil {
		return false
	}
	rv := reflect.ValueOf(v)
	for steps := 0; steps < 64 && (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface); steps++ {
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
	if rv.Kind() == reflect.Map {
		return rv.Type().Key().Kind() == reflect.String
	}
	if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		if id, hasID := formatter.ActiveContainerIdentity(v); hasID {
			if visited[id] {
				return true
			}
			if visited == nil {
				visited = make(map[formatter.ContainerIdentity]bool, 4)
			}
			visited[id] = true
			defer delete(visited, id)
		}
		for i := range rv.Len() {
			if isNestedContainerValue(rv.Index(i).Interface(), visited) {
				return true
			}
		}
	}
	return false
}

func renderYAML(node any) string {
	b, err := yaml.Marshal(node)
	if err != nil {
		return fmt.Sprintf("yaml marshal error: %v\n", err)
	}
	return string(b)
}

func renderJSON(node any) string {
	b, err := json.MarshalIndent(node, "", "  ")
	if err != nil {
		return fmt.Sprintf("json marshal error: %v\n", err)
	}
	return string(b) + "\n"
}

func renderTOML(node any) string {
	s, err := formatter.FormatTOML(node)
	if err != nil {
		return fmt.Sprintf("toml marshal error: %v\n", err)
	}
	return s
}

// MarshalTOML marshals data to TOML, wrapping slices/arrays in an "items" key
// since TOML does not support bare arrays as document roots. Returns the TOML
// string or an error.
func MarshalTOML(node any) (string, error) {
	return formatter.FormatTOML(node)
}

// ---------------------------------------------------------------------------
// High-level rendering helpers for library consumers (#63)
// ---------------------------------------------------------------------------

// CardListOptions configures the card-list renderer.
type CardListOptions struct {
	Width   int
	Height  int
	Schema  *DisplaySchema
	NoColor bool
}

// RenderCardList renders an array of objects as detail-view cards using the
// detail display schema (x-kvx-detail).  Each card is rendered via
// BuildDetailView with sections, layouts, and nested tables.
// Falls back to a plain table (via RenderTable) if no detail schema is
// available or BuildDetailView returns nil.
func RenderCardList(items []map[string]any, opts CardListOptions) string {
	if opts.Width <= 0 {
		opts.Width = 120
	}
	if opts.Height <= 0 {
		opts.Height = 1000
	}

	var schema *ui.DisplaySchema
	if opts.Schema != nil {
		schema = opts.Schema
	}

	lines := make([]string, 0, len(items))
	for _, item := range items {
		dv := ui.BuildDetailView(item, schema, opts.Width, opts.Height)
		if dv == nil {
			// No detail schema available -- fall back to plain table rendering
			// for the entire array instead of silently skipping items.
			anyItems := make([]any, len(items))
			for i, it := range items {
				anyItems[i] = it
			}
			return RenderTable(anyItems, TableOptions{
				Width:   opts.Width,
				NoColor: opts.NoColor,
				Schema:  opts.Schema,
			})
		}
		dv.HideCursor = true
		rendered := dv.Render(opts.Width, opts.Height, opts.NoColor)
		lines = append(lines, rendered)
	}
	return strings.Join(lines, "\n")
}

// DetailViewOptions configures the detail-view renderer.
type DetailViewOptions struct {
	Width   int
	Height  int
	Schema  *DisplaySchema
	NoColor bool
}

// RenderDetailView renders a single object as a detail view using the detail
// display schema (x-kvx-detail).  Sections, hidden fields, layouts, and
// column ordering are all honoured.
func RenderDetailView(obj any, opts DetailViewOptions) string {
	if opts.Width <= 0 {
		opts.Width = 120
	}
	if opts.Height <= 0 {
		opts.Height = 1000 // large enough to show all content without scrolling
	}

	m, ok := obj.(map[string]any)
	if !ok {
		return fmt.Sprintf("%v", obj)
	}

	var schema *ui.DisplaySchema
	if opts.Schema != nil {
		schema = opts.Schema
	}

	dv := ui.BuildDetailView(m, schema, opts.Width, opts.Height)
	if dv == nil {
		return fmt.Sprintf("%v", obj)
	}
	dv.HideCursor = true
	return dv.Render(opts.Width, opts.Height, opts.NoColor)
}

// RenderSchemaView renders data using the display schema: if the data is an
// array of objects it uses card-list mode; if it's a single object it uses
// detail-view mode.
func RenderSchemaView(data any, schema *DisplaySchema, width int, noColor ...bool) string {
	if width <= 0 {
		width = 120
	}
	nc := len(noColor) > 0 && noColor[0]

	switch v := data.(type) {
	case []any:
		items := make([]map[string]any, 0, len(v))
		for _, elem := range v {
			if m, ok := elem.(map[string]any); ok {
				items = append(items, m)
			}
		}
		if len(items) > 0 {
			out := RenderCardList(items, CardListOptions{Width: width, Schema: schema, NoColor: nc})
			if !strings.HasSuffix(out, "\n") {
				out += "\n"
			}
			return out
		}
	case []map[string]any:
		if len(v) > 0 {
			out := RenderCardList(v, CardListOptions{Width: width, Schema: schema, NoColor: nc})
			if !strings.HasSuffix(out, "\n") {
				out += "\n"
			}
			return out
		}
	case map[string]any:
		out := RenderDetailView(v, DetailViewOptions{Width: width, Schema: schema, NoColor: nc})
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		return out
	}

	// Fallback: just stringify.
	return fmt.Sprintf("%v\n", data)
}
