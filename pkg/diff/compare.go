package diff

import (
	"bytes"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/oakwood-commons/kvx/pkg/core"
	"github.com/oakwood-commons/kvx/pkg/loader"
)

const (
	defaultReportKind = "document"
	rootScalarPath    = "_"
	maxExactFloatInt  = 9223372036854775808.0  // 2^63
	maxExactFloatUint = 18446744073709551616.0 // 2^64
)

// Option configures structural comparison in Compare.
type Option func(*compareConfig)

type compiledGlob struct {
	raw   string
	regex *regexp.Regexp
}

type pathKeyRule struct {
	pattern  compiledGlob
	keyField string
}

type compareConfig struct {
	kind             string
	leftRef          string
	rightRef         string
	ignoreGlobs      []compiledGlob
	includeUnchanged bool
	groupTopLevel    bool
	autoDecode       bool
	arrayKey         string
	exactArrayKeys   map[string]string
	globArrayKeys    []pathKeyRule
}

// WithKind sets the Report.Kind field produced by Compare (default: "document").
func WithKind(kind string) Option {
	return func(c *compareConfig) {
		c.kind = kind
	}
}

// WithRefs sets LeftRef and RightRef on the Report produced by Compare.
func WithRefs(leftRef, rightRef string) Option {
	return func(c *compareConfig) {
		c.leftRef = leftRef
		c.rightRef = rightRef
	}
}

// WithIgnorePaths ignores diff paths matching any of the supplied glob patterns.
// Patterns support "*", "**", "?", and bracket wildcards such as "items[*].updatedAt".
func WithIgnorePaths(globs ...string) Option {
	return func(c *compareConfig) {
		for _, g := range globs {
			norm := normalizePattern(g)
			if norm == "" {
				continue
			}
			c.ignoreGlobs = append(c.ignoreGlobs, compileGlob(norm))
		}
	}
}

// WithIncludeUnchanged controls whether equal leaf values are emitted as ChangeUnchanged.
func WithIncludeUnchanged(include bool) Option {
	return func(c *compareConfig) {
		c.includeUnchanged = include
	}
}

// WithGroupTopLevel populates Entry.Group from the top-level path segment.
func WithGroupTopLevel(group bool) Option {
	return func(c *compareConfig) {
		c.groupTopLevel = group
	}
}

// WithAutoDecode recursively decodes serialized JSON, YAML, TOML, NDJSON, and JWT
// string leaves via loader.RecursiveDecode before comparing structures.
func WithAutoDecode(autoDecode bool) Option {
	return func(c *compareConfig) {
		c.autoDecode = autoDecode
	}
}

// WithArrayKey matches array-of-object elements by the given scalar field name
// (for example, "name" -> "items[name=auth].timeout"), falling back to positional
// indexing when elements do not carry unique scalar values for that key.
func WithArrayKey(keyField string) Option {
	return func(c *compareConfig) {
		c.arrayKey = strings.TrimSpace(keyField)
	}
}

// WithPathArrayKeys configures per-path scalar identity keys for arrays of objects.
// Map keys may be exact paths (e.g. "spec.containers") or globs (e.g. "*.containers").
func WithPathArrayKeys(pathKeys map[string]string) Option {
	return func(c *compareConfig) {
		if len(pathKeys) == 0 {
			return
		}
		if c.exactArrayKeys == nil {
			c.exactArrayKeys = make(map[string]string, len(pathKeys))
		}
		keys := make([]string, 0, len(pathKeys))
		for k := range pathKeys {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, rawPath := range keys {
			field := strings.TrimSpace(pathKeys[rawPath])
			if field == "" {
				continue
			}
			norm := normalizePattern(rawPath)
			if strings.ContainsAny(norm, "*?") {
				c.globArrayKeys = append(c.globArrayKeys, pathKeyRule{
					pattern:  compileGlob(norm),
					keyField: field,
				})
			} else {
				c.exactArrayKeys[norm] = field
			}
		}
	}
}

// Compare performs a key-order-independent structural comparison of left and right,
// normalizing typed Go structs, slices, and maps via core.LoadObject.
func Compare(left, right any, opts ...Option) *Report {
	cfg := compareConfig{
		kind: defaultReportKind,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	report := New(cfg.kind, cfg.leftRef, cfg.rightRef)
	normLeft := normalizeInput(left, cfg.autoDecode)
	normRight := normalizeInput(right, cfg.autoDecode)

	cfg.compareNodes(report, "", normLeft, normRight, true)
	return report
}

func normalizeInput(v any, autoDecode bool) any {
	var out any
	switch val := v.(type) {
	case nil:
		out = nil
	case string:
		out = val
	case []byte:
		if val != nil {
			cp := make([]byte, len(val))
			copy(cp, val)
			out = cp
		}
	default:
		rv := reflect.ValueOf(v)
		switch rv.Kind() { //nolint:exhaustive // only nilable reference kinds need nil handling before LoadObject
		case reflect.Pointer, reflect.Map, reflect.Interface, reflect.Func, reflect.Chan:
			if rv.IsNil() {
				out = nil
			} else if loaded, err := core.LoadObject(v); err == nil {
				out = loaded
			} else if norm, normErr := loader.NormalizeValue(v); normErr == nil {
				out = norm
			} else {
				out = v
			}
		case reflect.Slice:
			if rv.IsNil() {
				out = []any{}
			} else if loaded, err := core.LoadObject(v); err == nil {
				out = loaded
			} else if norm, normErr := loader.NormalizeValue(v); normErr == nil {
				out = norm
			} else {
				out = v
			}
		default:
			if loaded, err := core.LoadObject(v); err == nil {
				out = loaded
			} else if norm, normErr := loader.NormalizeValue(v); normErr == nil {
				out = norm
			} else {
				out = v
			}
		}
	}

	if autoDecode && out != nil {
		out = decodeNormalizedTree(out, 0)
	}
	return out
}

const maxAutoDecodeDepth = 20

func decodeNormalizedTree(node any, depth int) any {
	if depth > maxAutoDecodeDepth || node == nil {
		return node
	}
	switch v := node.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, val := range v {
			out[k] = decodeNormalizedTree(val, depth+1)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, val := range v {
			out[i] = decodeNormalizedTree(val, depth+1)
		}
		return out
	case string:
		if decoded, ok := loader.TryDecode(v); ok {
			return decodeNormalizedTree(decoded, depth+1)
		}
		return v
	case []byte:
		if utf8.Valid(v) {
			if decoded, ok := loader.TryDecode(string(v)); ok {
				return decodeNormalizedTree(decoded, depth+1)
			}
		}
		return v
	default:
		return node
	}
}

func (c *compareConfig) compareNodes(report *Report, currentPath string, left, right any, isRoot bool) {
	if currentPath != "" && c.shouldIgnore(currentPath) {
		return
	}

	leftMap, leftIsMap := left.(map[string]any)
	rightMap, rightIsMap := right.(map[string]any)
	if leftIsMap && rightIsMap {
		c.compareMaps(report, currentPath, leftMap, rightMap)
		return
	}

	leftSlice, leftIsSlice := left.([]any)
	rightSlice, rightIsSlice := right.([]any)
	if leftIsSlice && rightIsSlice {
		c.compareSlices(report, currentPath, leftSlice, rightSlice)
		return
	}

	// Only apply the synthetic "_" root ignore check when neither side is a
	// container, so patterns like "_*" ignore underscore-prefixed fields without
	// suppressing an entire container root comparison.
	if isRoot && !leftIsMap && !rightIsMap && !leftIsSlice && !rightIsSlice && c.shouldIgnore(rootScalarPath) {
		return
	}

	leafPath := currentPath
	if leafPath == "" {
		leafPath = rootScalarPath
	}

	if isRoot {
		switch {
		case left == nil && right == nil:
			if c.includeUnchanged {
				c.emit(report, leafPath, ChangeUnchanged, nil, nil)
			}
			return
		case left == nil && right != nil:
			pruned, keep := c.pruneIgnored("", right)
			if keep {
				c.emit(report, leafPath, ChangeAdded, nil, pruned)
			}
			return
		case left != nil && right == nil:
			pruned, keep := c.pruneIgnored("", left)
			if keep {
				c.emit(report, leafPath, ChangeRemoved, pruned, nil)
			}
			return
		}
	}

	if len(c.ignoreGlobs) > 0 {
		pruneBase := currentPath
		if isRoot {
			pruneBase = ""
		}
		left = c.pruneContainerForModified(pruneBase, left)
		right = c.pruneContainerForModified(pruneBase, right)
	}

	if valuesEqual(left, right) {
		if c.includeUnchanged {
			c.emit(report, leafPath, ChangeUnchanged, left, right)
		}
		return
	}

	c.emit(report, leafPath, ChangeModified, left, right)
}

func (c *compareConfig) compareMaps(report *Report, currentPath string, leftMap, rightMap map[string]any) {
	if len(leftMap) == 0 && len(rightMap) == 0 {
		if c.includeUnchanged && currentPath != "" {
			c.emit(report, currentPath, ChangeUnchanged, leftMap, rightMap)
		}
		return
	}

	keySet := make(map[string]struct{}, len(leftMap))
	for k := range leftMap {
		keySet[k] = struct{}{}
	}
	for k := range rightMap {
		keySet[k] = struct{}{}
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	for _, k := range keys {
		childPath := joinMapPath(currentPath, k)
		if c.shouldIgnore(childPath) {
			continue
		}
		lv, inLeft := leftMap[k]
		rv, inRight := rightMap[k]
		switch {
		case inLeft && !inRight:
			pruned, keep := c.pruneIgnored(childPath, lv)
			if keep {
				c.emit(report, childPath, ChangeRemoved, pruned, nil)
			}
		case !inLeft && inRight:
			pruned, keep := c.pruneIgnored(childPath, rv)
			if keep {
				c.emit(report, childPath, ChangeAdded, nil, pruned)
			}
		default:
			c.compareNodes(report, childPath, lv, rv, false)
		}
	}
}

func (c *compareConfig) compareSlices(report *Report, currentPath string, leftSlice, rightSlice []any) {
	if len(leftSlice) == 0 && len(rightSlice) == 0 {
		if c.includeUnchanged && currentPath != "" {
			c.emit(report, currentPath, ChangeUnchanged, leftSlice, rightSlice)
		}
		return
	}

	keyField := c.arrayKeyForPath(currentPath)
	if keyField != "" {
		if leftIndexed, rightIndexed, order, ok := indexByKeyField(leftSlice, rightSlice, keyField); ok {
			for _, id := range order {
				elemPath := fmt.Sprintf("%s[%s=%s]", currentPath, keyField, formatIdentityToken(id))
				if c.shouldIgnore(elemPath) {
					continue
				}
				lv, inLeft := leftIndexed[id]
				rv, inRight := rightIndexed[id]
				switch {
				case inLeft && !inRight:
					pruned, keep := c.pruneIgnored(elemPath, lv)
					if keep {
						c.emit(report, elemPath, ChangeRemoved, pruned, nil)
					}
				case !inLeft && inRight:
					pruned, keep := c.pruneIgnored(elemPath, rv)
					if keep {
						c.emit(report, elemPath, ChangeAdded, nil, pruned)
					}
				default:
					c.compareNodes(report, elemPath, lv, rv, false)
				}
			}
			return
		}
	}

	commonLen := min(len(leftSlice), len(rightSlice))
	for i := range commonLen {
		elemPath := fmt.Sprintf("%s[%d]", currentPath, i)
		c.compareNodes(report, elemPath, leftSlice[i], rightSlice[i], false)
	}
	for i := commonLen; i < len(leftSlice); i++ {
		elemPath := fmt.Sprintf("%s[%d]", currentPath, i)
		if c.shouldIgnore(elemPath) {
			continue
		}
		pruned, keep := c.pruneIgnored(elemPath, leftSlice[i])
		if keep {
			c.emit(report, elemPath, ChangeRemoved, pruned, nil)
		}
	}
	for i := commonLen; i < len(rightSlice); i++ {
		elemPath := fmt.Sprintf("%s[%d]", currentPath, i)
		if c.shouldIgnore(elemPath) {
			continue
		}
		pruned, keep := c.pruneIgnored(elemPath, rightSlice[i])
		if keep {
			c.emit(report, elemPath, ChangeAdded, nil, pruned)
		}
	}
}

func (c *compareConfig) arrayKeyForPath(currentPath string) string {
	if c.exactArrayKeys != nil {
		if field, ok := c.exactArrayKeys[currentPath]; ok {
			return field
		}
	}
	for _, rule := range c.globArrayKeys {
		if rule.pattern.matches(currentPath) {
			return rule.keyField
		}
	}
	return c.arrayKey
}

func indexByKeyField(leftSlice, rightSlice []any, keyField string) (map[string]map[string]any, map[string]map[string]any, []string, bool) {
	leftMap := make(map[string]map[string]any, len(leftSlice))
	rightMap := make(map[string]map[string]any, len(rightSlice))
	order := make([]string, 0, len(leftSlice))

	for _, item := range leftSlice {
		obj, id, ok := extractScalarIdentity(item, keyField)
		if !ok {
			return nil, nil, nil, false
		}
		if _, dup := leftMap[id]; dup {
			return nil, nil, nil, false
		}
		leftMap[id] = obj
		order = append(order, id)
	}

	for _, item := range rightSlice {
		obj, id, ok := extractScalarIdentity(item, keyField)
		if !ok {
			return nil, nil, nil, false
		}
		if _, dup := rightMap[id]; dup {
			return nil, nil, nil, false
		}
		rightMap[id] = obj
		if _, seen := leftMap[id]; !seen {
			order = append(order, id)
		}
	}

	return leftMap, rightMap, order, true
}

func extractScalarIdentity(item any, keyField string) (map[string]any, string, bool) {
	obj, ok := item.(map[string]any)
	if !ok {
		return nil, "", false
	}
	raw, exists := obj[keyField]
	if !exists || raw == nil {
		return nil, "", false
	}
	switch v := raw.(type) {
	case string:
		if v == "" {
			return nil, "", false
		}
		return obj, v, true
	case bool:
		return obj, strconv.FormatBool(v), true
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return obj, fmt.Sprint(v), true
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, "", false
		}
		if f == 0 {
			f = 0
		}
		return obj, strconv.FormatFloat(f, 'f', -1, 32), true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, "", false
		}
		if v == 0 {
			v = 0
		}
		return obj, strconv.FormatFloat(v, 'f', -1, 64), true
	default:
		return nil, "", false
	}
}

func formatIdentityToken(id string) string {
	if strings.ContainsAny(id, "[] \t\r\n\"") {
		return strconv.Quote(id)
	}
	return id
}

func (c *compareConfig) emit(report *Report, path string, kind ChangeKind, before, after any) {
	group := ""
	if c.groupTopLevel {
		group = extractTopLevelGroup(path)
	}
	report.Add(Entry{
		Group:  group,
		Path:   path,
		Kind:   kind,
		Before: before,
		After:  after,
	})
}

func extractTopLevelGroup(path string) string {
	if path == "" || path == rootScalarPath {
		return ""
	}
	if strings.HasPrefix(path, "[") {
		end := findClosingBracket(path, 0)
		if end > 0 {
			inner := path[1:end]
			if len(inner) >= 2 && inner[0] == '"' && inner[len(inner)-1] == '"' {
				if unq, err := strconv.Unquote(inner); err == nil {
					return unq
				}
			}
			return path[:end+1]
		}
		return path
	}
	for i := range len(path) {
		if path[i] == '.' || path[i] == '[' {
			return path[:i]
		}
	}
	return path
}

func findClosingBracket(s string, start int) int {
	inQuote := false
	escaped := false
	for i := start + 1; i < len(s); i++ {
		ch := s[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inQuote {
			escaped = true
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			continue
		}
		if ch == ']' && !inQuote {
			return i
		}
	}
	return -1
}

func joinMapPath(base, key string) string {
	if isValidIdentifier(key) {
		if base == "" {
			return key
		}
		return base + "." + key
	}
	bracket := "[" + strconv.Quote(key) + "]"
	if base == "" {
		return bracket
	}
	return base + bracket
}

func isValidIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 {
			if !unicode.IsLetter(r) && r != '_' {
				return false
			}
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return false
		}
	}
	return true
}

func normalizePattern(p string) string {
	s := strings.TrimSpace(p)
	switch {
	case s == rootScalarPath:
		return rootScalarPath
	case strings.HasPrefix(s, "_."):
		return s[2:]
	case strings.HasPrefix(s, "_["):
		return s[1:]
	default:
		return s
	}
}

func compileGlob(pattern string) compiledGlob {
	if pattern == "**" || pattern == rootScalarPath {
		return compiledGlob{
			raw:   pattern,
			regex: regexp.MustCompile(`^.*$`),
		}
	}

	var b strings.Builder
	b.WriteString("^")
	inBracket := false
	i := 0
	for i < len(pattern) {
		if !inBracket && strings.HasPrefix(pattern[i:], "**.") {
			// Match zero or more leading segments (e.g. "**.secret" matches both "secret" and "a.b.secret").
			b.WriteString(`(?:.+[.\]])?`)
			i += 3
			continue
		}
		if strings.HasPrefix(pattern[i:], "**") {
			b.WriteString(`.*`)
			i += 2
			continue
		}
		r, size := utf8.DecodeRuneInString(pattern[i:])
		switch r {
		case '[':
			inBracket = true
			b.WriteString(`\[`)
		case ']':
			inBracket = false
			b.WriteString(`\]`)
		case '*':
			if inBracket {
				b.WriteString(`[^\]]*`)
			} else {
				b.WriteString(`[^.\[\]]*`)
			}
		case '?':
			if inBracket {
				b.WriteString(`[^\]]`)
			} else {
				b.WriteString(`[^.\[\]]`)
			}
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
		i += size
	}
	b.WriteString("$")

	return compiledGlob{
		raw:   pattern,
		regex: regexp.MustCompile(b.String()),
	}
}

func (g compiledGlob) matches(path string) bool {
	if g.raw == path {
		return true
	}
	if !strings.ContainsAny(g.raw, "*?") {
		if strings.HasPrefix(path, g.raw+".") || strings.HasPrefix(path, g.raw+"[") {
			return true
		}
	}
	return g.regex != nil && g.regex.MatchString(path)
}

func (c *compareConfig) shouldIgnore(path string) bool {
	if len(c.ignoreGlobs) == 0 {
		return false
	}
	for _, g := range c.ignoreGlobs {
		if g.matches(path) {
			return true
		}
	}
	return false
}

// pruneContainerForModified strips ignored descendants from a container node
// when a subtree changes structural kind (for example, map replaced by scalar).
// If every descendant inside the container is ignored, an empty container of
// the same kind is preserved so the type change remains accurate without
// exposing ignored fields.
func (c *compareConfig) pruneContainerForModified(basePath string, val any) any {
	pruned, keep := c.pruneIgnored(basePath, val)
	if keep {
		return pruned
	}
	switch val.(type) {
	case map[string]any:
		return map[string]any{}
	case []any:
		return []any{}
	default:
		return pruned
	}
}

// pruneIgnored removes ignored nested keys/elements from newly added or removed
// containers so ignore rules apply consistently even when an entire parent map
// or slice exists on only one side.
func (c *compareConfig) pruneIgnored(basePath string, val any) (any, bool) {
	if len(c.ignoreGlobs) == 0 {
		return val, true
	}
	switch v := val.(type) {
	case map[string]any:
		if len(v) == 0 {
			return v, true
		}
		out := make(map[string]any, len(v))
		prunedAny := false
		for k, child := range v {
			childPath := joinMapPath(basePath, k)
			if c.shouldIgnore(childPath) {
				prunedAny = true
				continue
			}
			prunedChild, keep := c.pruneIgnored(childPath, child)
			if !keep {
				prunedAny = true
				continue
			}
			out[k] = prunedChild
		}
		if len(out) == 0 && prunedAny {
			return nil, false
		}
		return out, true
	case []any:
		if len(v) == 0 {
			return v, true
		}
		keyField := c.arrayKeyForPath(basePath)
		var ids []string
		useKeyed := false
		if keyField != "" {
			_, _, ids, useKeyed = indexByKeyField(v, nil, keyField)
		}
		out := make([]any, 0, len(v))
		prunedAny := false
		for i, elem := range v {
			childBase := fmt.Sprintf("%s[%d]", basePath, i)
			if useKeyed {
				childBase = fmt.Sprintf("%s[%s=%s]", basePath, keyField, formatIdentityToken(ids[i]))
			}
			if c.shouldIgnore(childBase) {
				prunedAny = true
				continue
			}
			prunedElem, keep := c.pruneIgnored(childBase, elem)
			if !keep {
				prunedAny = true
				continue
			}
			out = append(out, prunedElem)
		}
		if len(out) == 0 && prunedAny {
			return nil, false
		}
		return out, true
	default:
		return val, true
	}
}

func valuesEqual(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}

	if eq, bothNums := numbersEqual(a, b); bothNums {
		return eq
	}

	switch av := a.(type) {
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	case []byte:
		bv, ok := b.([]byte)
		return ok && bytes.Equal(av, bv)
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, valA := range av {
			valB, exists := bv[k]
			if !exists || !valuesEqual(valA, valB) {
				return false
			}
		}
		return true
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !valuesEqual(av[i], bv[i]) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(a, b)
	}
}

type numClass uint8

const (
	numNone numClass = iota
	numSigned
	numUnsigned
	numFloat
)

type parsedNum struct {
	class numClass
	i64   int64
	u64   uint64
	f64   float64
}

func classifyNumber(v any) parsedNum {
	switch n := v.(type) {
	case int:
		return parsedNum{class: numSigned, i64: int64(n)}
	case int8:
		return parsedNum{class: numSigned, i64: int64(n)}
	case int16:
		return parsedNum{class: numSigned, i64: int64(n)}
	case int32:
		return parsedNum{class: numSigned, i64: int64(n)}
	case int64:
		return parsedNum{class: numSigned, i64: n}
	case uint:
		return parsedNum{class: numUnsigned, u64: uint64(n)}
	case uint8:
		return parsedNum{class: numUnsigned, u64: uint64(n)}
	case uint16:
		return parsedNum{class: numUnsigned, u64: uint64(n)}
	case uint32:
		return parsedNum{class: numUnsigned, u64: uint64(n)}
	case uint64:
		return parsedNum{class: numUnsigned, u64: n}
	case float32:
		return parsedNum{class: numFloat, f64: float64(n)}
	case float64:
		return parsedNum{class: numFloat, f64: n}
	default:
		return parsedNum{class: numNone}
	}
}

func numbersEqual(a, b any) (bool, bool) {
	na := classifyNumber(a)
	if na.class == numNone {
		return false, false
	}
	nb := classifyNumber(b)
	if nb.class == numNone {
		return false, false
	}

	switch na.class { //nolint:exhaustive // numNone handled above
	case numSigned:
		switch nb.class { //nolint:exhaustive // numNone handled above
		case numSigned:
			return na.i64 == nb.i64, true
		case numUnsigned:
			return na.i64 >= 0 && uint64(na.i64) == nb.u64, true
		case numFloat:
			return signedEqualsFloat(na.i64, nb.f64), true
		}
	case numUnsigned:
		switch nb.class { //nolint:exhaustive // numNone handled above
		case numSigned:
			return nb.i64 >= 0 && na.u64 == uint64(nb.i64), true
		case numUnsigned:
			return na.u64 == nb.u64, true
		case numFloat:
			return unsignedEqualsFloat(na.u64, nb.f64), true
		}
	case numFloat:
		switch nb.class { //nolint:exhaustive // numNone handled above
		case numSigned:
			return signedEqualsFloat(nb.i64, na.f64), true
		case numUnsigned:
			return unsignedEqualsFloat(nb.u64, na.f64), true
		case numFloat:
			if math.IsNaN(na.f64) && math.IsNaN(nb.f64) {
				return true, true
			}
			return na.f64 == nb.f64, true
		}
	}
	return false, true
}

func signedEqualsFloat(i int64, f float64) bool {
	if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
		return false
	}
	if f < -maxExactFloatInt || f >= maxExactFloatInt {
		return false
	}
	fi := int64(f)
	return float64(fi) == f && fi == i
}

func unsignedEqualsFloat(u uint64, f float64) bool {
	if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || math.Trunc(f) != f {
		return false
	}
	if f >= maxExactFloatUint {
		return false
	}
	fu := uint64(f)
	return float64(fu) == f && fu == u
}
