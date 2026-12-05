package tui

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/oakwood-commons/kvx/internal/ui"
)

// ColumnHint provides display hints for a specific column in columnar table rendering.
// Hints can be constructed directly in Go code or parsed from a JSON Schema
// using [ParseSchema].
type ColumnHint struct {
	// MaxWidth caps the column width (in characters).
	// Derived from JSON Schema maxLength, format, or enum values.
	// 0 means no cap (use natural width).
	MaxWidth int

	// Priority controls column importance during width allocation.
	// Higher values = more important; columns with higher priority resist
	// shrinking when the table exceeds available width.
	// Derived from JSON Schema required membership and property declaration order.
	// 0 is the default; negative values are valid (lower priority).
	Priority int

	// DisplayName overrides the column header text.
	// Derived from JSON Schema title.
	// Empty string means use the original field name.
	DisplayName string

	// Align controls text alignment within the column.
	// "right" for numeric columns, "left" (default) for everything else.
	// Derived from JSON Schema type (integer/number → right).
	Align string

	// Hidden omits this column from output entirely.
	// Derived from JSON Schema deprecated: true.
	// Merges with the existing HiddenColumns mechanism.
	Hidden bool

	// Flex marks this column as a flex column that absorbs remaining
	// terminal width after fixed columns are allocated. When set, bordered
	// tables fill the full terminal width instead of shrinking to content.
	// MaxWidth acts as a minimum guarantee during initial sizing, not a
	// cap on expansion.
	// Derived from JSON Schema when a property has no maxLength, enum,
	// or format constraint (i.e. MaxWidth == 0). Can also be set manually.
	Flex bool

	// Format selects semantic cell formatting ("status", "bar", "duration",
	// or "relative-time"). Derived from JSON Schema x-kvx-format.
	Format string

	// Min is the optional numeric lower bound (derived from JSON Schema minimum),
	// used by bounded semantic formats such as "bar".
	Min *float64

	// Max is the optional numeric upper bound (derived from JSON Schema maximum),
	// used by bounded semantic formats such as "bar".
	Max *float64

	// Required marks this column as schema-required so progressive width elision
	// and empty-field suppression never drop it.
	Required bool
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

// ParseSchema extracts [ColumnHint] values from a standard JSON Schema document.
// It reads the schema's properties (for objects) or items.properties (for arrays
// of objects) and derives display hints from standard JSON Schema fields:
//
//   - title → DisplayName
//   - maxLength → MaxWidth
//   - enum → MaxWidth (longest enum value length)
//   - format (date, date-time, uuid, uri, email, ipv4, ipv6) → MaxWidth
//   - type (integer, number) → Align "right"
//   - deprecated: true → Hidden
//   - required array → Priority boost (+10 for required properties)
//   - Property declaration order → Priority tiebreaker (first declared = highest)
//
// The schemaJSON must be valid JSON. Returns a map keyed by property name.
func ParseSchema(schemaJSON []byte) (map[string]ColumnHint, error) {
	hints, _, err := ParseSchemaWithDisplay(schemaJSON)
	return hints, err
}

// ParseSchemaWithDisplay extracts both [ColumnHint] values and an optional
// [DisplaySchema] from a JSON Schema document. The display schema is derived
// from x-kvx-* vendor extension keys (e.g., x-kvx-list, x-kvx-detail,
// x-kvx-graph, x-kvx-status, x-kvx-diff, x-kvx-form, x-kvx-icon,
// x-kvx-collectionTitle).
//
// When no x-kvx-* extensions are present, the returned *DisplaySchema is nil.
// This function is a superset of [ParseSchema].
func ParseSchemaWithDisplay(schemaJSON []byte) (map[string]ColumnHint, *DisplaySchema, error) {
	var raw map[string]any
	if err := ui.UnmarshalJSONWithNumbers(schemaJSON, &raw); err != nil {
		return nil, nil, fmt.Errorf("invalid JSON schema: %w", err)
	}
	hints, err := parseSchemaObject(raw)
	if err != nil {
		return nil, nil, err
	}
	ds, err := extractDisplaySchemaFromJSONSchema(raw)
	if err != nil {
		return hints, nil, err
	}
	if ds != nil {
		if ds.Graph != nil {
			if nodeSub := findGraphNodeSubschema(raw, ds.Graph); nodeSub != nil {
				if subHints, subErr := parseSchemaObject(nodeSub); subErr == nil && len(subHints) > 0 {
					if hints == nil {
						hints = make(map[string]ColumnHint, len(subHints))
					}
					for k, h := range subHints {
						if _, exists := hints[k]; !exists {
							hints[k] = h
						}
					}
				}
			}
		}
		if err := validateDisplaySchema(ds); err != nil {
			return hints, nil, err
		}
		if len(hints) > 0 {
			ds.ColumnHints = toFormatterHints(hints)
		}
	}
	return hints, ds, nil
}

// findGraphNodeSubschema locates the item/entry object subschema for x-kvx-graph
// schemas that wrap nodes inside a root property (e.g. properties.<nodesField>.items)
// or map entries via additionalProperties.
func findGraphNodeSubschema(raw map[string]any, gc *GraphDisplayConfig) map[string]any {
	if raw == nil {
		return nil
	}
	extractEntrySub := func(container map[string]any) map[string]any {
		if container == nil {
			return nil
		}
		if items, ok := container["items"].(map[string]any); ok {
			if _, hasProps := items["properties"].(map[string]any); hasProps {
				return items
			}
		}
		if addProps, ok := container["additionalProperties"].(map[string]any); ok {
			if _, hasProps := addProps["properties"].(map[string]any); hasProps {
				return addProps
			}
		}
		return nil
	}

	if gc != nil && strings.TrimSpace(gc.NodesField) != "" {
		fieldPath := strings.TrimSpace(gc.NodesField)
		if props, ok := raw["properties"].(map[string]any); ok {
			if direct, ok := props[fieldPath].(map[string]any); ok {
				if sub := extractEntrySub(direct); sub != nil {
					return sub
				}
			}
		}
		parts := strings.Split(fieldPath, ".")
		cur := raw
		found := true
		for idx := 0; idx < len(parts); idx++ {
			seg := parts[idx]
			if seg == "" {
				continue
			}
			props, ok := cur["properties"].(map[string]any)
			if !ok {
				found = false
				break
			}
			rem := strings.Join(parts[idx:], ".")
			if exact, ok := props[rem].(map[string]any); ok {
				cur = exact
				break
			}
			next, ok := props[seg].(map[string]any)
			if !ok {
				found = false
				break
			}
			cur = next
		}
		if found && cur != nil {
			if sub := extractEntrySub(cur); sub != nil {
				return sub
			}
		}
	}

	if props, ok := raw["properties"].(map[string]any); ok {
		for _, wk := range []string{"nodes", "actions", "actionPlan"} {
			if cand, ok := props[wk].(map[string]any); ok {
				if sub := extractEntrySub(cand); sub != nil {
					return sub
				}
			}
		}
	}

	return extractEntrySub(raw)
}

func parseSchemaObject(raw map[string]any) (map[string]ColumnHint, error) { //nolint:unparam
	// Determine where properties live:
	// 1. If type=array with items.properties → use items.properties
	// 2. If type=object with properties → use properties directly
	// 3. If properties exists at top level → use it
	properties, required := findProperties(raw)
	if properties == nil {
		return nil, nil
	}

	requiredSet := make(map[string]bool, len(required))
	for _, r := range required {
		requiredSet[r] = true
	}

	// Parse ordered keys from properties using json.Decoder to preserve order.
	// Since we already unmarshalled, we use the map but also try to extract order.
	// Standard encoding/json doesn't preserve order in map[string]any, so we
	// derive order from the sorted keys as a fallback. If the caller wants
	// explicit order, they can set ColumnOrder on TableOptions.
	propKeys := sortedKeys(properties)

	hints := make(map[string]ColumnHint, len(propKeys))
	numProps := len(propKeys)

	for i, key := range propKeys {
		propRaw, ok := properties[key]
		if !ok {
			continue
		}
		propMap, ok := propRaw.(map[string]any)
		if !ok {
			continue
		}

		hint := ColumnHint{Required: requiredSet[key]}

		// title → DisplayName
		if title, ok := propMap["title"].(string); ok && title != "" {
			hint.DisplayName = title
		}

		// maxLength → MaxWidth
		if ml, ok := toInt(propMap["maxLength"]); ok && ml > 0 {
			hint.MaxWidth = ml
		}

		// enum → MaxWidth (longest value)
		if enumVals, ok := propMap["enum"].([]any); ok && len(enumVals) > 0 {
			maxEnum := 0
			for _, v := range enumVals {
				s := fmt.Sprintf("%v", v)
				if w := lipgloss.Width(s); w > maxEnum {
					maxEnum = w
				}
			}
			if maxEnum > 0 && (hint.MaxWidth == 0 || maxEnum < hint.MaxWidth) {
				hint.MaxWidth = maxEnum
			}
		}

		// format → MaxWidth for known formats
		if format, ok := propMap["format"].(string); ok {
			if fw := formatWidth(format); fw > 0 && (hint.MaxWidth == 0 || fw < hint.MaxWidth) {
				hint.MaxWidth = fw
			}
		}

		// type → Align
		propType := jsonSchemaType(propMap)
		if propType == "integer" || propType == "number" {
			hint.Align = "right"
		}

		// deprecated → Hidden
		if dep, ok := propMap["deprecated"].(bool); ok && dep {
			hint.Hidden = true
		}

		// x-kvx-format → Format; minimum/maximum → Min/Max.
		// Semantic formats ("bar", "status", "duration", "relative-time") expand or
		// rewrite raw values at render time, so raw maxLength/enum/format caps do
		// not reflect the rendered cell width.
		if xf, ok := propMap["x-kvx-format"].(string); ok && xf != "" {
			hint.Format = xf
			hint.MaxWidth = 0
		}
		if minVal, ok := toFloat64(propMap["minimum"]); ok {
			v := minVal
			hint.Min = &v
		}
		if maxVal, ok := toFloat64(propMap["maximum"]); ok {
			v := maxVal
			hint.Max = &v
		}

		// Ensure MaxWidth is at least as wide as the display header so the
		// column title is not truncated by a width cap derived from data
		// (e.g. enum values shorter than the header text).
		if hint.MaxWidth > 0 {
			header := key
			if hint.DisplayName != "" {
				header = hint.DisplayName
			}
			if hw := lipgloss.Width(header); hw > hint.MaxWidth {
				hint.MaxWidth = hw
			}
		}

		// Priority: required fields get a boost of +10,
		// then ordered by declaration (first property = highest base priority).
		basePriority := numProps - i // first property gets highest base
		if requiredSet[key] {
			basePriority += 10
		}
		hint.Priority = basePriority

		// Columns without a MaxWidth constraint (no maxLength, enum, or
		// format cap) and without a compact semantic format are natural flex
		// candidates — they have unbounded content that should absorb
		// remaining terminal width.
		// Hidden columns are excluded — they are never rendered and should
		// not influence table width decisions.
		if hint.MaxWidth == 0 && !hint.Hidden && hint.Format == "" {
			hint.Flex = true
		}

		hints[key] = hint
	}

	return hints, nil
}

// findProperties locates the properties map and required list from a schema.
// Handles both object schemas and array-of-objects schemas.
func findProperties(schema map[string]any) (map[string]any, []string) {
	schemaType, _ := schema["type"].(string)

	// Array with items
	if schemaType == "array" {
		if items, ok := schema["items"].(map[string]any); ok {
			return findProperties(items)
		}
		return nil, nil
	}

	// Object or top-level properties
	if props, ok := schema["properties"].(map[string]any); ok {
		required := extractStringArray(schema["required"])
		return props, required
	}

	return nil, nil
}

// extractStringArray converts an []any to []string.
func extractStringArray(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			result = append(result, s)
		}
	}
	return result
}

// jsonSchemaType extracts the type string from a property schema.
// Handles both "type": "string" and "type": ["string", "null"].
func jsonSchemaType(prop map[string]any) string {
	switch t := prop["type"].(type) {
	case string:
		return t
	case []any:
		for _, v := range t {
			if s, ok := v.(string); ok && s != "null" {
				return s
			}
		}
	}
	return ""
}

// formatWidth returns a suggested max width for known JSON Schema format values.
func formatWidth(format string) int {
	switch format {
	case "date":
		return 10 // 2024-01-15
	case "date-time":
		return 26 // 2024-01-15T14:30:00+00:00
	case "time":
		return 15 // 14:30:00+00:00
	case "uuid":
		return 36 // f81d4fae-7dec-11d0-a765-00a0c91e6bf6
	case "ipv4":
		return 15 // 255.255.255.255
	case "ipv6":
		return 39 // full IPv6
	case "email":
		return 40 // reasonable email cap
	case "uri", "iri":
		return 60 // URIs can be long, cap conservatively
	default:
		return 0
	}
}

// toInt converts a JSON number (float64) to int.
func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
			return 0, false
		}
		if math.MaxInt == math.MaxInt64 {
			if n < float64(math.MinInt64) || n >= float64(math.MaxInt64) {
				return 0, false
			}
		} else if n < float64(math.MinInt) || n > float64(math.MaxInt) {
			return 0, false
		}
		return int(n), true
	case int:
		return n, true
	case int64:
		if n >= int64(math.MinInt) && n <= int64(math.MaxInt) {
			return int(n), true
		}
	case json.Number:
		if canon, ok := ui.NormalizeJSONIntegerString(n.String(), 20); ok {
			if parsed, err := strconv.Atoi(canon); err == nil {
				return parsed, true
			}
		}
	}
	return 0, false
}

// toFloat64 converts a JSON number to a finite float64.
func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		if f, err := n.Float64(); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f, true
		}
	}
	return 0, false
}

// sortedKeys returns the keys of a map in sorted order.
func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
