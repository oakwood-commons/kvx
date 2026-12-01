package formatter

// ColumnHint provides display hints for a specific column in columnar table rendering.
// This is the internal (formatter-level) representation; the public API exposes
// [tui.ColumnHint] which maps to this type.
type ColumnHint struct {
	// MaxWidth caps the column width (in characters). 0 = no cap.
	MaxWidth int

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
}

// MergeColumnHints returns a new map merging explicit hints over base hints
// without mutating either input map. Returns nil when both maps are empty.
func MergeColumnHints(base, explicit map[string]ColumnHint) map[string]ColumnHint {
	if len(base) == 0 && len(explicit) == 0 {
		return nil
	}
	merged := make(map[string]ColumnHint, len(base)+len(explicit))
	for k, v := range base {
		merged[k] = v
	}
	for k, v := range explicit {
		merged[k] = v
	}
	return merged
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
