package formatter

import (
	"maps"
	"slices"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
)

// HeaderCase constants control how column headers without an explicit
// DisplayName are formatted in columnar tables.
const (
	HeaderCaseRaw   = "raw"
	HeaderCaseTitle = "title"
	HeaderCaseUpper = "upper"
	HeaderCaseLower = "lower"
)

var headerInitialisms = map[string]string{
	"api":    "API",
	"arn":    "ARN",
	"cidr":   "CIDR",
	"cli":    "CLI",
	"cpu":    "CPU",
	"csv":    "CSV",
	"dag":    "DAG",
	"dns":    "DNS",
	"http":   "HTTP",
	"https":  "HTTPS",
	"id":     "ID",
	"ip":     "IP",
	"ipv4":   "IPv4",
	"ipv6":   "IPv6",
	"json":   "JSON",
	"jwt":    "JWT",
	"oauth":  "OAuth",
	"oauth2": "OAuth2",
	"oidc":   "OIDC",
	"ram":    "RAM",
	"saml":   "SAML",
	"sha256": "SHA256",
	"sql":    "SQL",
	"ssh":    "SSH",
	"ssl":    "SSL",
	"tls":    "TLS",
	"toml":   "TOML",
	"ttl":    "TTL",
	"tui":    "TUI",
	"uid":    "UID",
	"uri":    "URI",
	"url":    "URL",
	"uuid":   "UUID",
	"yaml":   "YAML",
}

// ColumnHint provides display hints for a specific column in columnar table rendering.
// This is the internal (formatter-level) representation; the public API exposes
// [tui.ColumnHint] which maps to this type.
type ColumnHint struct {
	// MaxWidth caps the column width (in characters). 0 = no cap.
	MaxWidth int

	// HardMaxWidth prevents surplus-width reclamation from expanding this column
	// beyond MaxWidth when Flex columns leave unused horizontal space.
	HardMaxWidth bool

	// Priority controls column importance when shrinking.
	// Higher values resist shrinking; lower values shrink first.
	Priority int

	// Align controls text alignment: "right" or "left" (default).
	Align string

	// DisplayName overrides the column header text.
	// Empty string means use the original field name.
	DisplayName string

	// Hidden marks this column as hidden. Hidden columns are never rendered
	// and are excluded from layout decisions like flex detection.
	Hidden bool

	// Flex marks this column as a flex column that absorbs remaining
	// space after fixed columns are allocated. When the table has more
	// room than the natural content width, flex columns expand to fill
	// the terminal width. MaxWidth acts as a minimum guarantee during
	// initial sizing, not a cap on expansion.
	// If no column is marked Flex, columns keep their natural width.
	Flex bool

	// Format selects semantic cell formatting ("status", "bar", "duration",
	// or "relative-time"), derived from JSON Schema x-kvx-format.
	Format string

	// Min is the optional numeric lower bound (from JSON Schema minimum),
	// used by bounded formats such as "bar".
	Min *float64

	// Max is the optional numeric upper bound (from JSON Schema maximum),
	// used by bounded formats such as "bar".
	Max *float64

	// Required marks this column as schema-required so progressive width
	// elision never drops it before falling back to list view.
	Required bool
}

// MergeColumnHints returns a new map merging explicit hints over base hints
// without mutating either input map. Returns nil when both maps are empty.
func MergeColumnHints(base, explicit map[string]ColumnHint) map[string]ColumnHint {
	if len(base) == 0 && len(explicit) == 0 {
		return nil
	}
	merged := make(map[string]ColumnHint, len(base))
	for k, v := range base {
		merged[k] = v
	}
	for k, v := range explicit {
		merged[k] = v
	}
	return merged
}

// HumanizeHeader converts a camelCase, PascalCase, snake_case, or kebab-case
// property identifier into Title Case words with standard initialism casing
// (for example, "createdAt" -> "Created At", "user_id" -> "User ID").
func HumanizeHeader(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return name
	}
	words := splitIdentifierWords(trimmed)
	if len(words) == 0 {
		return name
	}
	formatted := make([]string, len(words))
	for i, w := range words {
		lower := strings.ToLower(w)
		if canon, ok := headerInitialisms[lower]; ok {
			formatted[i] = canon
			continue
		}
		runes := []rune(w)
		first := unicode.ToUpper(runes[0])
		if len(runes) == 1 {
			formatted[i] = string(first)
			continue
		}
		formatted[i] = string(first) + strings.ToLower(string(runes[1:]))
	}
	return strings.Join(formatted, " ")
}

func splitIdentifierWords(s string) []string {
	runes := []rune(s)
	words := make([]string, 0, 4)
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, string(cur))
			cur = cur[:0]
		}
	}

	for i, r := range runes {
		if r == '_' || r == '-' || r == '.' || r == '/' || unicode.IsSpace(r) {
			flush()
			continue
		}
		if len(cur) > 0 {
			prev := cur[len(cur)-1]
			isLowerToUpper := (unicode.IsLower(prev) || unicode.IsDigit(prev)) && unicode.IsUpper(r)
			isAcronymBoundary := unicode.IsUpper(prev) && unicode.IsUpper(r) && i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if isLowerToUpper || isAcronymBoundary {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return words
}

// FormatColumnHeader returns the display header for col, preserving an explicit
// hint.DisplayName when present and applying headerCase ("raw", "title",
// "upper", "lower") otherwise.
func FormatColumnHeader(col string, hint ColumnHint, headerCase string) string {
	if hint.DisplayName != "" {
		return hint.DisplayName
	}
	switch strings.ToLower(strings.TrimSpace(headerCase)) {
	case HeaderCaseTitle:
		return HumanizeHeader(col)
	case HeaderCaseUpper:
		return strings.ToUpper(HumanizeHeader(col))
	case HeaderCaseLower:
		return strings.ToLower(HumanizeHeader(col))
	default:
		return col
	}
}

// ApplyHeaderCaseHints returns a shallow copy of hints with derived DisplayName
// values populated for columns that do not already specify DisplayName.
// Returns hints unchanged when headerCase is empty or "raw".
func ApplyHeaderCaseHints(columns []string, hints map[string]ColumnHint, headerCase string) map[string]ColumnHint {
	mode := strings.ToLower(strings.TrimSpace(headerCase))
	if (mode != HeaderCaseTitle && mode != HeaderCaseUpper && mode != HeaderCaseLower) || len(columns) == 0 {
		return hints
	}

	out := make(map[string]ColumnHint, max(len(hints), len(columns)))
	maps.Copy(out, hints)
	for _, col := range columns {
		h := out[col]
		if h.DisplayName != "" {
			continue
		}
		derived := FormatColumnHeader(col, h, mode)
		if derived == col {
			continue
		}
		if h.MaxWidth > 0 && h.MaxWidth >= lipgloss.Width(col) {
			if dw := lipgloss.Width(derived); dw > h.MaxWidth {
				h.MaxWidth = dw
			}
		}
		h.DisplayName = derived
		out[col] = h
	}
	return out
}

// InferSchemaRequiredColumns returns the sorted column names that are marked
// Required or carry ParseSchema's required priority boost ((numProps - i) + 10
// across sorted property keys). Returns nil when no required columns are found.
func InferSchemaRequiredColumns(hints map[string]ColumnHint) []string {
	if len(hints) == 0 {
		return nil
	}

	keys := make([]string, 0, len(hints))
	for k := range hints {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	required := make([]string, 0, len(keys))
	seen := make(map[string]bool, len(keys))
	for _, k := range keys {
		if hints[k].Required {
			required = append(required, k)
			seen[k] = true
		}
	}

	// Detect ParseSchema's priority encoding across 0..9 skipped non-object
	// property definitions (such as boolean subschemas like "z": true, which
	// increment parseSchemaObject's property count without emitting a hint).
	// Every hint emitted by ParseSchema also satisfies the structural invariant
	// (Flex || MaxWidth > 0 || Hidden || Format != ""), which distinguishes
	// schema-derived hints from manual Priority-only ColumnHint literals.
	allFromParseSchema := true
	for _, k := range keys {
		h := hints[k]
		if !h.Flex && h.MaxWidth <= 0 && !h.Hidden && h.Format == "" {
			allFromParseSchema = false
			break
		}
	}

	numProps := len(keys)
	if allFromParseSchema {
		for s := range 10 {
			m := numProps + s
			prevBase := m + 1
			valid := true
			candidate := make([]string, 0, numProps)
			for i, k := range keys {
				p := hints[k].Priority
				minBase := numProps - i
				maxBase := prevBase - 1
				switch {
				case p >= minBase && p <= maxBase:
					prevBase = p
				case p-10 >= minBase && p-10 <= maxBase:
					prevBase = p - 10
					candidate = append(candidate, k)
				default:
					valid = false
				}
				if !valid {
					break
				}
			}
			if valid && len(candidate) > 0 && len(candidate) < len(keys) {
				for _, k := range candidate {
					if !seen[k] {
						required = append(required, k)
						seen[k] = true
					}
				}
				break
			}
		}
	}

	if len(required) == 0 {
		return nil
	}
	slices.Sort(required)
	return required
}

// ProjectObjectMap returns a shallow map[string]any copy omitting keys marked
// hidden (via hiddenColumns or ColumnHint.Hidden) or excluded by selectColumns.
// Non-map inputs and unfiltered maps are returned unchanged without mutation.
func ProjectObjectMap(node any, hiddenColumns []string, selectColumns []string, hints map[string]ColumnHint) any {
	if node == nil {
		return nil
	}
	hasHiddenHint := false
	for _, h := range hints {
		if h.Hidden {
			hasHiddenHint = true
			break
		}
	}
	if len(hiddenColumns) == 0 && len(selectColumns) == 0 && !hasHiddenHint {
		return node
	}
	src, ok := toObjectMap(node)
	if !ok {
		return node
	}

	hiddenSet := make(map[string]bool, len(hiddenColumns))
	for _, col := range hiddenColumns {
		hiddenSet[col] = true
	}
	for name, h := range hints {
		if h.Hidden {
			hiddenSet[name] = true
		}
	}

	var selectSet map[string]bool
	if len(selectColumns) > 0 {
		selectSet = make(map[string]bool, len(selectColumns))
		for _, col := range selectColumns {
			selectSet[col] = true
		}
	}

	projected := make(map[string]any, len(src))
	for k, v := range src {
		if hiddenSet[k] {
			continue
		}
		if len(selectSet) > 0 && !selectSet[k] {
			continue
		}
		projected[k] = v
	}
	return projected
}
