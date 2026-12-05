package formatter

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
)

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
	KeepGroupColumn bool                  // preserve GroupByField inside each grouped item
	ExplicitKeepSet bool                  // true when caller explicitly resolved KeepGroupColumn (ignoring derived ColumnOrder/SelectColumns)
	SummaryFooter   string                // optional summary line appended beneath map or object-list output
	Width           int                   // optional width constraint for group headers and summary footer
}

// FormatAsList renders data in a vertical list format.
// Arrays of objects display each element with an index header and indented properties.
// Maps display as key/value pairs with indentation.
// Scalar values display as "value: <scalar>".
//
// NOTE: this reads process-global styles, which is unsafe for concurrent
// rendering (see issue #83). Prefer FormatAsListWith.
func FormatAsList(node interface{}, opts ListOptions) string {
	return FormatAsListWith(node, opts, CurrentRenderStyles())
}

// FormatAsListWith is like FormatAsList but takes styles explicitly and
// reads no global state, making it safe to call concurrently with different
// styles.
func FormatAsListWith(node interface{}, opts ListOptions, styles RenderStyles) string {
	if len(opts.ColumnHints) > 0 {
		styles.ColumnHints = MergeColumnHints(styles.ColumnHints, opts.ColumnHints)
	}
	if len(opts.SelectColumns) > 0 && len(opts.ColumnOrder) == 0 {
		opts.ColumnOrder = opts.SelectColumns
	}
	var b strings.Builder
	appendFooter := false

	switch v := node.(type) {
	case []interface{}:
		out, isObjList := formatArrayAsListDetailed(v, opts, styles)
		b.WriteString(out)
		appendFooter = isObjList
	case map[string]interface{}:
		b.WriteString(formatMapAsListWithOptions(v, "", opts, styles))
		appendFooter = true
	default:
		if node != nil {
			rv := reflect.ValueOf(node)
			switch rv.Kind() { //nolint:exhaustive // only slice/array and string-keyed map have list representations
			case reflect.Slice, reflect.Array:
				if rv.Len() == 0 {
					if IsObjectContainerElementType(rv.Type().Elem()) && strings.TrimSpace(opts.SummaryFooter) != "" {
						return AppendSummaryFooter("", opts.SummaryFooter, false, opts.Width, opts.NoColor, styles)
					}
					return ""
				}
				arr := make([]any, rv.Len())
				for i := range rv.Len() {
					arr[i] = rv.Index(i).Interface()
				}
				out, isObjList := formatArrayAsListDetailed(arr, opts, styles)
				if isObjList && strings.TrimSpace(opts.SummaryFooter) != "" {
					return AppendSummaryFooter(out, opts.SummaryFooter, false, opts.Width, opts.NoColor, styles)
				}
				return out
			case reflect.Map:
				if rv.Type().Key().Kind() == reflect.String {
					m := make(map[string]any, rv.Len())
					for _, k := range rv.MapKeys() {
						m[k.String()] = rv.MapIndex(k).Interface()
					}
					out := formatMapAsListWithOptions(m, "", opts, styles)
					if strings.TrimSpace(opts.SummaryFooter) != "" {
						return AppendSummaryFooter(out, opts.SummaryFooter, false, opts.Width, opts.NoColor, styles)
					}
					return out
				}
			}
		}
		// Scalar values: display with "value:" label
		labelStr := "value"
		if !opts.NoColor {
			labelStr = styles.Key.Render(labelStr)
		}
		valueStr := StringifyPreserveNewlines(v)
		if !opts.NoColor {
			valueStr = styles.Value.Render(valueStr)
		}
		b.WriteString(labelStr)
		b.WriteString(": ")
		b.WriteString(valueStr)
		b.WriteString("\n")
	}

	out := b.String()
	if appendFooter && strings.TrimSpace(opts.SummaryFooter) != "" {
		out = AppendSummaryFooter(out, opts.SummaryFooter, false, opts.Width, opts.NoColor, styles)
	}
	return out
}

func formatArrayAsListDetailed(arr []interface{}, opts ListOptions, styles RenderStyles) (string, bool) {
	if len(arr) == 0 {
		return "", true
	}

	var b strings.Builder

	// Check if this is a homogeneous array of maps (objects)
	isHomogeneousObjects := len(arr) > 0
	firstIsMap := isObjectType(arr[0])

	if firstIsMap {
		for _, item := range arr {
			if !isObjectType(item) {
				isHomogeneousObjects = false
				break
			}
		}
	} else {
		isHomogeneousObjects = false
	}

	if isHomogeneousObjects {
		if groups, grouped := PartitionObjectGroups(arr, opts.GroupByField); grouped {
			groupField := strings.TrimSpace(opts.GroupByField)
			keepGroupCol := opts.KeepGroupColumn
			if !opts.ExplicitKeepSet {
				keepGroupCol = keepGroupCol ||
					slices.Contains(opts.SelectColumns, groupField) ||
					slices.Contains(opts.ColumnOrder, groupField)
			}
			itemOpts := opts
			if !keepGroupCol && !slices.Contains(itemOpts.HiddenColumns, groupField) {
				itemOpts.HiddenColumns = append(slices.Clone(itemOpts.HiddenColumns), groupField)
			}

			emittedGroups := 0
			displayIdx := 0
			for _, grp := range groups {
				var groupBuf strings.Builder
				emittedInGroup := 0
				for _, origIdx := range grp.Indices {
					elem := arr[origIdx]
					idxForHeader := displayIdx
					if opts.ArrayStyle == "index" {
						idxForHeader = origIdx
					}
					headerStr := FormatArrayIndex(idxForHeader, opts.ArrayStyle)
					indent := "  "
					if headerStr == "" {
						indent = ""
					}
					var props string
					if m, ok := toObjectMap(elem); ok {
						props = formatMapAsListWithOptions(m, indent, itemOpts, styles)
						if props == "" && !keepGroupCol {
							props = formatMapAsListWithOptions(m, indent, opts, styles)
						}
					}
					if opts.OmitEmpty && props == "" {
						continue
					}
					displayIdx++
					if emittedInGroup > 0 {
						groupBuf.WriteString("\n")
					}
					emittedInGroup++
					if headerStr != "" {
						if !opts.NoColor {
							headerStr = styles.Header.Render(headerStr)
						}
						groupBuf.WriteString(headerStr)
						groupBuf.WriteString("\n")
					}
					groupBuf.WriteString(props)
				}
				if emittedInGroup == 0 {
					continue
				}
				if emittedGroups > 0 {
					b.WriteString("\n")
				}
				emittedGroups++
				b.WriteString(RenderGroupHeader(grp.Label, opts.Width, opts.NoColor, styles))
				b.WriteString("\n")
				b.WriteString(groupBuf.String())
			}
			return b.String(), true
		}

		// Array of objects: show each with index header and indented properties
		emitted := 0
		for i, elem := range arr {
			headerStr := FormatArrayIndex(i, opts.ArrayStyle)
			indent := "  "
			if headerStr == "" {
				indent = ""
			}
			var props string
			if m, ok := toObjectMap(elem); ok {
				props = formatMapAsListWithOptions(m, indent, opts, styles)
			}
			if opts.OmitEmpty && props == "" {
				continue
			}
			if emitted > 0 {
				b.WriteString("\n")
			}
			emitted++

			// Header for this element (skip if style is "none")
			if headerStr != "" {
				if !opts.NoColor {
					headerStr = styles.Header.Render(headerStr)
				}
				b.WriteString(headerStr)
				b.WriteString("\n")
			}
			b.WriteString(props)
		}
		return b.String(), true
	}

	// Array of scalars or mixed types: print each on its own line (same as table)
	for _, elem := range arr {
		b.WriteString(StringifyPreserveNewlines(elem))
		b.WriteString("\n")
	}

	return b.String(), false
}

func formatMapAsListWithOptions(m map[string]interface{}, indent string, opts ListOptions, styles RenderStyles) string {
	if len(m) == 0 {
		return ""
	}

	var b strings.Builder

	effectiveOrder := opts.ColumnOrder
	if len(opts.SelectColumns) > 0 {
		effectiveOrder = opts.SelectColumns
	}
	keys := orderedMapKeys(m, effectiveOrder)

	hasHiddenCols := len(opts.HiddenColumns) > 0
	hasSelectCols := len(opts.SelectColumns) > 0
	hasHiddenHints := false
	for _, h := range styles.ColumnHints {
		if h.Hidden {
			hasHiddenHints = true
			break
		}
	}
	if hasHiddenCols || hasSelectCols || hasHiddenHints || opts.OmitEmpty {
		hidden := make(map[string]bool, len(opts.HiddenColumns))
		for _, col := range opts.HiddenColumns {
			hidden[col] = true
		}
		for name, h := range styles.ColumnHints {
			if h.Hidden {
				hidden[name] = true
			}
		}
		var selectSet map[string]bool
		if hasSelectCols {
			selectSet = make(map[string]bool, len(opts.SelectColumns))
			for _, col := range opts.SelectColumns {
				selectSet[col] = true
			}
		}
		var requiredSet map[string]bool
		if len(opts.RequiredColumns) > 0 {
			requiredSet = make(map[string]bool, len(opts.RequiredColumns))
			for _, col := range opts.RequiredColumns {
				requiredSet[col] = true
			}
		}
		filtered := make([]string, 0, len(keys))
		for _, k := range keys {
			if hidden[k] {
				continue
			}
			if hasSelectCols && !selectSet[k] {
				continue
			}
			if opts.OmitEmpty && !styles.ColumnHints[k].Required && !requiredSet[k] && isEmptyListFieldValue(m[k]) {
				continue
			}
			filtered = append(filtered, k)
		}
		keys = filtered
	}
	if len(keys) == 0 {
		return ""
	}

	for i, key := range keys {
		if i > 0 {
			b.WriteString("\n")
		}

		keyStr := indent + key
		if !opts.NoColor {
			keyStr = styles.Key.Render(keyStr)
		}

		val := m[key]
		rawVal := StringifyPreserveNewlines(val)
		valStr := rawVal
		var hint ColumnHint
		if len(styles.ColumnHints) > 0 {
			hint = styles.ColumnHints[key]
		}
		if hint.Format != "" {
			valStr = FormatSemanticValue(escapeScalarString(rawVal), hint, opts.NoColor)
		}
		if !opts.NoColor {
			valStr = StyleSemanticCell(valStr, rawVal, hint, false, styles)
		}

		b.WriteString(keyStr)
		b.WriteString(": ")
		b.WriteString(valStr)
	}

	b.WriteString("\n")
	return b.String()
}

// isObjectType returns true if v is a string-keyed map (representing JSON object)
func isObjectType(v interface{}) bool {
	_, ok := toObjectMap(v)
	return ok
}

func isEmptyListFieldValue(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return s == ""
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return true
		}
		rv = rv.Elem()
	}
	switch rv.Kind() { //nolint:exhaustive // only strings and containers can be empty
	case reflect.String, reflect.Slice, reflect.Array, reflect.Map:
		return rv.Len() == 0
	default:
		return false
	}
}

func toObjectMap(v interface{}) (map[string]interface{}, bool) {
	if v == nil {
		return nil, false
	}
	if m, ok := v.(map[string]interface{}); ok {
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
	if m, ok := rv.Interface().(map[string]interface{}); ok {
		return m, true
	}
	out := make(map[string]interface{}, rv.Len())
	for _, k := range rv.MapKeys() {
		out[k.String()] = rv.MapIndex(k).Interface()
	}
	return out, true
}

// getSortedKeys returns sorted keys from a map
func getSortedKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}

	slices.Sort(keys)
	return keys
}

// orderedMapKeys returns map keys ordered by columnOrder first, then remaining
// keys in alphabetical order. Keys in columnOrder that do not exist in the map
// are skipped. When columnOrder is nil or empty, all keys are returned sorted.
func orderedMapKeys(m map[string]any, columnOrder []string) []string {
	if len(columnOrder) == 0 {
		return getSortedKeys(m)
	}

	result := make([]string, 0, len(m))
	used := make(map[string]bool, len(columnOrder))

	for _, key := range columnOrder {
		if used[key] {
			continue
		}
		if _, exists := m[key]; exists {
			result = append(result, key)
			used[key] = true
		}
	}

	remaining := make([]string, 0, len(m))
	for k := range m {
		if !used[k] {
			remaining = append(remaining, k)
		}
	}
	slices.Sort(remaining)

	return append(result, remaining...)
}
