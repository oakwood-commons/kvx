package formatter

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/xlab/treeprint"
)

const (
	// defaultMaxArrayInline is the max number of array elements to show inline.
	defaultMaxArrayInline = 3
)

// TreeOptions controls tree output formatting.
type TreeOptions struct {
	// NoValues hides values at leaf nodes (structure only).
	NoValues bool
	// MaxDepth limits tree depth (0 = unlimited).
	MaxDepth int
	// ExpandArrays shows all array elements instead of "[N items]" summary.
	ExpandArrays bool
	// MaxArrayInline is max items to show inline for scalar arrays (default 3).
	MaxArrayInline int
	// MaxStringLen is max chars before truncating inline strings.
	// 0 or negative = no truncation (unlimited).
	MaxStringLen int
	// FieldHints provides per-field max lengths (e.g., from JSON Schema maxLength).
	// Keys are field names, values are max character lengths.
	FieldHints map[string]int
	// ArrayStyle controls how array indices are displayed:
	// "index" = [0], [1]; "numbered" = 1, 2; "bullet" = •; "none" = skip index.
	ArrayStyle string
	// OmitEmpty suppresses nil, empty string (""), and empty map/array ({}/[])
	// entries when rendering the tree.
	OmitEmpty bool
	// ColumnOrder specifies preferred map key ordering; unlisted keys are appended sorted.
	ColumnOrder []string
}

// ValidArrayStyles contains all valid array style values.
var ValidArrayStyles = []string{"index", "numbered", "bullet", "none"}

// ValidateArrayStyle returns an error if the style is invalid.
func ValidateArrayStyle(style string) error {
	if style == "" {
		return nil // empty means use default
	}
	for _, valid := range ValidArrayStyles {
		if style == valid {
			return nil
		}
	}
	return fmt.Errorf("invalid array-style %q: valid values are index, numbered, bullet, none", style)
}

// FormatArrayIndex formats an array index based on style.
// Exported for use by other formatters (mermaid, list).
func FormatArrayIndex(i int, style string) string {
	switch style {
	case "numbered":
		return fmt.Sprintf("%d", i+1)
	case "bullet":
		return "•"
	case "none":
		return ""
	default: // "index" or empty
		return fmt.Sprintf("[%d]", i)
	}
}

// formatKeyValue formats a key-value pair for display.
// If key is empty (e.g., from array-style none), returns just the value.
func formatKeyValue(key, value string) string {
	if key == "" {
		return value
	}
	return EscapeControlChars(key) + ": " + value
}

// formatKeyOnly returns the key or a placeholder if empty.
func formatKeyOnly(key string) string {
	if key == "" {
		return "(item)"
	}
	return EscapeControlChars(key)
}

// FormatAsTree renders data as an ASCII tree structure.
// Maps become branches with keys as labels, arrays show indexed children,
// and scalar values are displayed inline at leaves.
func FormatAsTree(node interface{}, opts TreeOptions) string {
	return FormatAsTreeWithRootIdentities(node, opts)
}

// FormatAsTreeWithRootIdentities renders data as an ASCII tree while treating
// any additional rootIdentities (for example, an unprojected source map before
// HiddenColumns/SelectColumns filtering) as already-active ancestor containers
// so back-references render as [cycle] instead of traversing unfiltered fields.
func FormatAsTreeWithRootIdentities(node interface{}, opts TreeOptions, rootIdentities ...ContainerIdentity) string {
	if opts.MaxArrayInline == 0 {
		opts.MaxArrayInline = defaultMaxArrayInline
	}
	// MaxStringLen <= 0 means no truncation (unlimited)

	var visited map[ContainerIdentity]bool
	if id, ok := ActiveContainerIdentity(node); ok {
		visited = map[ContainerIdentity]bool{id: true}
	}
	for _, rid := range rootIdentities {
		if visited == nil {
			visited = make(map[ContainerIdentity]bool, len(rootIdentities))
		}
		visited[rid] = true
	}

	tree := treeprint.New()
	buildTree(tree, node, opts, 0, visited)
	return tree.String()
}

// buildTree recursively builds the tree structure.
func buildTree(branch treeprint.Tree, node interface{}, opts TreeOptions, depth int, visited map[ContainerIdentity]bool) {
	// Check depth limit
	if opts.MaxDepth > 0 && depth >= opts.MaxDepth {
		branch.AddNode("...")
		return
	}

	if m, ok := toObjectMap(node); ok {
		buildMapTree(branch, m, opts, depth, visited)
		return
	}
	if arr, ok := toAnySlice(node); ok {
		buildArrayTree(branch, arr, opts, depth, visited)
		return
	}

	if opts.OmitEmpty && isTreeValueEmptyAtDepth(node, opts, depth, visited) {
		return
	}
	// Scalar at root level (unusual but handle it)
	branch.AddNode(formatScalarValue(node, opts))
}

// buildMapTree adds map entries as tree branches/nodes.
func buildMapTree(branch treeprint.Tree, m map[string]interface{}, opts TreeOptions, depth int, visited map[ContainerIdentity]bool) {
	if len(m) == 0 {
		return
	}

	keys := orderedMapKeys(m, opts.ColumnOrder)

	for _, key := range keys {
		val := m[key]
		if opts.OmitEmpty && isTreeValueEmptyAtDepth(val, opts, depth, visited) {
			continue
		}
		addNodeForValue(branch, key, val, opts, depth, visited)
	}
}

// buildArrayTree adds array elements as indexed children.
func buildArrayTree(branch treeprint.Tree, arr []interface{}, opts TreeOptions, depth int, visited map[ContainerIdentity]bool) {
	if len(arr) == 0 {
		return
	}

	for i, elem := range arr {
		if opts.OmitEmpty && isTreeValueEmptyAtDepth(elem, opts, depth, visited) {
			continue
		}
		indexKey := FormatArrayIndex(i, opts.ArrayStyle)
		addNodeForValue(branch, indexKey, elem, opts, depth, visited)
	}
}

// addNodeForValue adds a node or branch for a key-value pair.
func addNodeForValue(branch treeprint.Tree, key string, val interface{}, opts TreeOptions, depth int, visited map[ContainerIdentity]bool) {
	if opts.OmitEmpty && isTreeValueEmptyAtDepth(val, opts, depth, visited) {
		return
	}

	// Check depth limit before recursing
	if opts.MaxDepth > 0 && depth >= opts.MaxDepth {
		branch.AddNode(formatKeyValue(key, "..."))
		return
	}

	if id, ok := ActiveContainerIdentity(val); ok {
		if visited[id] {
			if opts.NoValues {
				branch.AddNode(formatKeyOnly(key))
			} else {
				branch.AddNode(formatKeyValue(key, "[cycle]"))
			}
			return
		}
		if visited == nil {
			visited = make(map[ContainerIdentity]bool, 4)
		}
		visited[id] = true
		defer delete(visited, id)
	}

	if v, ok := toObjectMap(val); ok {
		if len(v) == 0 {
			if opts.NoValues {
				branch.AddNode(formatKeyOnly(key))
			} else {
				branch.AddNode(formatKeyValue(key, "{}"))
			}
		} else {
			child := branch.AddBranch(formatKeyOnly(key))
			buildMapTree(child, v, opts, depth+1, visited)
		}
		return
	}

	if v, ok := toAnySlice(val); ok {
		addArrayNode(branch, key, v, opts, depth, visited)
		return
	}

	// Scalar value
	if opts.NoValues {
		branch.AddNode(formatKeyOnly(key))
	} else {
		branch.AddNode(formatKeyValue(key, formatScalarValueWithKey(key, val, opts)))
	}
}

// addArrayNode handles array nodes with appropriate inline/summary/expand logic.
func addArrayNode(branch treeprint.Tree, key string, v []interface{}, opts TreeOptions, depth int, visited map[ContainerIdentity]bool) {
	inlineItems := v
	if opts.OmitEmpty && len(v) > 0 {
		filtered := make([]any, 0, len(v))
		for _, elem := range v {
			if !isTreeValueEmptyAtDepth(elem, opts, depth+1, visited) {
				filtered = append(filtered, elem)
			}
		}
		inlineItems = filtered
	}

	scalarArr := isScalarArray(v)
	switch {
	case len(inlineItems) == 0:
		if opts.NoValues {
			branch.AddNode(formatKeyOnly(key))
		} else {
			branch.AddNode(formatKeyValue(key, "[]"))
		}
	case !opts.ExpandArrays && scalarArr && len(inlineItems) <= opts.MaxArrayInline:
		// Inline short scalar arrays
		if opts.NoValues {
			branch.AddNode(formatKeyOnly(key))
		} else {
			branch.AddNode(formatKeyValue(key, formatInlineArray(inlineItems)))
		}
	case !opts.ExpandArrays && scalarArr && len(inlineItems) > opts.MaxArrayInline:
		// Summarize long scalar arrays
		if opts.NoValues {
			branch.AddNode(formatKeyOnly(key))
		} else {
			branch.AddNode(formatKeyValue(key, fmt.Sprintf("[%d items]", len(inlineItems))))
		}
	default:
		// Complex array or expand mode - create branch with indexed children
		// retaining original slice indices for surviving elements.
		child := branch.AddBranch(formatKeyOnly(key))
		buildArrayTree(child, v, opts, depth+1, visited)
	}
}

// isScalarArray returns true if all elements are scalars (not maps or arrays).
func isScalarArray(arr []interface{}) bool {
	for _, elem := range arr {
		if _, ok := toObjectMap(elem); ok {
			return false
		}
		if _, ok := toAnySlice(elem); ok {
			return false
		}
	}
	return true
}

func toAnySlice(v any) ([]any, bool) {
	if v == nil {
		return nil, false
	}
	if s, ok := v.([]any); ok {
		return s, true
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
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, false
	}
	if s, ok := rv.Interface().([]any); ok {
		return s, true
	}
	out := make([]any, rv.Len())
	for i := range rv.Len() {
		out[i] = rv.Index(i).Interface()
	}
	return out, true
}

// ContainerIdentity uniquely identifies an active map, slice, or pointer-to-array
// container during cycle-safe traversal, including slice type and length so
// resliced views sharing a backing array (e.g. b[:1] vs b[:2]) remain distinct.
type ContainerIdentity struct {
	typ reflect.Type
	ptr uintptr
	len int
}

// ActiveContainerIdentity returns a comparable identity for non-empty map,
// slice, and pointer-to-array containers that do not implement fmt.Stringer.
func ActiveContainerIdentity(v any) (ContainerIdentity, bool) {
	if v == nil {
		return ContainerIdentity{}, false
	}
	rv := reflect.ValueOf(v)
	for steps := 0; steps < 64 && (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface); steps++ {
		if rv.IsNil() {
			return ContainerIdentity{}, false
		}
		if rv.Kind() == reflect.Pointer {
			if _, ok := rv.Interface().(fmt.Stringer); ok {
				return ContainerIdentity{}, false
			}
			if rv.Elem().Kind() == reflect.Array && rv.Elem().Len() > 0 {
				if _, elemStringer := rv.Elem().Interface().(fmt.Stringer); !elemStringer {
					return ContainerIdentity{typ: rv.Type(), ptr: rv.Pointer(), len: rv.Elem().Len()}, true
				}
			}
		}
		rv = rv.Elem()
	}
	if _, ok := rv.Interface().(fmt.Stringer); ok {
		return ContainerIdentity{}, false
	}
	switch rv.Kind() { //nolint:exhaustive // only maps and slices carry pointer identities here
	case reflect.Map:
		if rv.Len() == 0 {
			return ContainerIdentity{}, false
		}
		return ContainerIdentity{typ: rv.Type(), ptr: rv.Pointer()}, true
	case reflect.Slice:
		if rv.Len() == 0 {
			return ContainerIdentity{}, false
		}
		return ContainerIdentity{typ: rv.Type(), ptr: rv.Pointer(), len: rv.Len()}, true
	default:
		return ContainerIdentity{}, false
	}
}

func isTreeValueEmptyAtDepth(v any, opts TreeOptions, depth int, visited map[ContainerIdentity]bool) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return s == ""
	}
	if m, ok := toObjectMap(v); ok {
		if len(m) == 0 {
			return true
		}
		if opts.MaxDepth > 0 && depth >= opts.MaxDepth {
			return false
		}
		if id, hasID := ActiveContainerIdentity(v); hasID {
			if visited[id] {
				return true
			}
			if visited == nil {
				visited = make(map[ContainerIdentity]bool, 4)
			}
			visited[id] = true
			defer delete(visited, id)
		}
		for _, child := range m {
			if !isTreeValueEmptyAtDepth(child, opts, depth+1, visited) {
				return false
			}
		}
		return true
	}
	if arr, ok := toAnySlice(v); ok {
		if len(arr) == 0 {
			return true
		}
		if opts.MaxDepth > 0 && depth >= opts.MaxDepth {
			return false
		}
		if id, hasID := ActiveContainerIdentity(v); hasID {
			if visited[id] {
				return true
			}
			if visited == nil {
				visited = make(map[ContainerIdentity]bool, 4)
			}
			visited[id] = true
			defer delete(visited, id)
		}
		for _, elem := range arr {
			if !isTreeValueEmptyAtDepth(elem, opts, depth+1, visited) {
				return false
			}
		}
		return true
	}
	rv := reflect.ValueOf(v)
	for steps := 0; steps < 64 && (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface); steps++ {
		if rv.IsNil() {
			return true
		}
		if rv.Kind() == reflect.Pointer {
			if s, ok := rv.Interface().(fmt.Stringer); ok {
				return s.String() == ""
			}
		}
		rv = rv.Elem()
	}
	if s, ok := rv.Interface().(fmt.Stringer); ok {
		return s.String() == ""
	}
	if rv.Kind() == reflect.String {
		return rv.Len() == 0
	}
	if rv.Kind() == reflect.Map || rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		return rv.Len() == 0
	}
	return false
}

// formatInlineArray formats a scalar array as [a, b, c] with control characters escaped.
func formatInlineArray(arr []interface{}) string {
	parts := make([]string, len(arr))
	for i, elem := range arr {
		parts[i] = EscapeControlChars(formatScalarRaw(elem))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// formatScalarValue formats a scalar with truncation for display.
func formatScalarValue(v interface{}, opts TreeOptions) string {
	return formatScalarValueWithKey("", v, opts)
}

// formatScalarValueWithKey formats a scalar with key-specific truncation.
// Checks FieldHints for per-field max lengths, then falls back to MaxStringLen.
func formatScalarValueWithKey(key string, v interface{}, opts TreeOptions) string {
	s := formatScalarSimple(v)

	// Determine max length: field hint > global setting
	maxLen := opts.MaxStringLen
	if key != "" && opts.FieldHints != nil {
		if hint, ok := opts.FieldHints[key]; ok && hint > 0 {
			maxLen = hint
		}
	}

	// 0 or negative = no truncation
	if maxLen <= 0 {
		return s
	}

	if len(s) > maxLen {
		if maxLen <= 3 {
			return "..."
		}
		return s[:maxLen-3] + "..."
	}
	return s
}

// formatScalarSimple converts a scalar to a safe display string without truncation,
// escaping terminal control sequences while preserving intended line breaks.
func formatScalarSimple(v interface{}) string {
	return escapeTreeMultilineScalar(formatScalarRaw(v))
}

func unwrapTreeScalar(v any) (any, bool) {
	if v == nil {
		return nil, true
	}
	rv := reflect.ValueOf(v)
	for steps := 0; steps < 64 && (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface); steps++ {
		if rv.IsNil() {
			return nil, true
		}
		if rv.Kind() == reflect.Pointer {
			if s, ok := rv.Interface().(fmt.Stringer); ok {
				return s.String(), false
			}
		}
		rv = rv.Elem()
	}
	if s, ok := rv.Interface().(fmt.Stringer); ok {
		return s.String(), false
	}
	return rv.Interface(), false
}

func formatScalarRaw(v interface{}) string {
	unwrapped, isNil := unwrapTreeScalar(v)
	if isNil {
		return "null"
	}
	switch val := unwrapped.(type) {
	case bool:
		if val {
			return "true"
		}
		return "false"
	case string:
		return val
	case float64:
		// Format without trailing zeros for clean integers
		if val == float64(int64(val)) {
			return fmt.Sprintf("%d", int64(val))
		}
		return fmt.Sprintf("%g", val)
	case int, int64, int32:
		return fmt.Sprintf("%d", val)
	default:
		return fmt.Sprintf("%v", val)
	}
}

func escapeTreeMultilineScalar(s string) string {
	if s == "" {
		return s
	}
	normalized := strings.ReplaceAll(s, "\r\n", "\n")
	if !strings.Contains(normalized, "\n") {
		return EscapeControlChars(normalized)
	}
	lines := strings.Split(normalized, "\n")
	for i, line := range lines {
		lines[i] = EscapeControlChars(line)
	}
	return strings.Join(lines, "\n")
}
