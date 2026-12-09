package ui

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"sort"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	runewidth "github.com/mattn/go-runewidth"

	"github.com/oakwood-commons/kvx/internal/formatter"
	"github.com/oakwood-commons/kvx/internal/navigator"
)

const defaultMaxSchemaDocDepth = 12

// SchemaDocField represents a normalized property or type descriptor in a
// recursive schema reference tree.
type SchemaDocField struct {
	Name        string
	Path        string
	Type        string
	Required    bool
	Deprecated  bool
	Recursive   bool
	Truncated   bool
	Description string
	Default     any
	HasDefault  bool
	Enum        []string
	Validation  string
	Example     any
	HasExample  bool
	Children    []SchemaDocField
	rawNode     any
	dataPath    string
}

// SchemaDocRenderOptions configures standalone or embedded schema property-tree rendering.
type SchemaDocRenderOptions struct {
	Width              int
	NoColor            bool
	Title              string
	MaxDepth           int
	FieldOrder         []string
	Theme              *Theme
	MaxCollectionItems int
	MaxTextLines       int
	EscapeControls     bool
	Filter             string
	Collapsed          map[string]bool
	SelectedPath       string
}

type schemaExtractContext struct {
	root       map[string]any
	maxDepth   int
	activeRefs map[string]bool
	visitedPtr map[uintptr]bool
}

// RenderSchemaDocWith renders a JSON Schema document or normalized field
// descriptor collection as a width-wrapped, NoColor-safe property tree.
func RenderSchemaDocWith(schema any, opts SchemaDocRenderOptions) string {
	if schema == nil {
		return ""
	}
	th := CurrentTheme()
	if opts.Theme != nil {
		th = *opts.Theme
	}
	width := opts.Width
	if width <= 0 {
		width = 80
	}
	maxDepth := opts.MaxDepth
	if maxDepth <= 0 {
		maxDepth = defaultMaxSchemaDocDepth
	}

	fields := ExtractSchemaDocFields(schema, maxDepth, opts.FieldOrder)
	if strings.TrimSpace(opts.Filter) != "" {
		fields = filterSchemaDocFields(fields, opts.Filter)
	}
	if len(fields) == 0 && strings.TrimSpace(opts.Title) == "" {
		return ""
	}

	cfg := DetailRenderConfig{
		Theme:              th,
		NoColor:            opts.NoColor,
		MaxCollectionItems: opts.MaxCollectionItems,
		MaxTextLines:       opts.MaxTextLines,
		EscapeControls:     opts.EscapeControls,
	}

	var out []string
	if title := strings.TrimSpace(opts.Title); title != "" {
		if cfg.EscapeControls {
			title = escapeDiffControlChars(title)
		} else {
			title = formatter.EscapeControlChars(title)
		}
		titleStyle := lipgloss.NewStyle().Bold(true)
		if !opts.NoColor && th.HeaderFG != nil {
			titleStyle = titleStyle.Foreground(th.HeaderFG)
		}
		for _, tl := range strings.Split(wrapPlainWithHardBreak(title, width), "\n") {
			if opts.NoColor {
				out = append(out, tl)
			} else {
				out = append(out, titleStyle.Render(tl))
			}
		}
		ruleW := min(max(runewidth.StringWidth(title), 12), width)
		rule := strings.Repeat("─", ruleW)
		if !opts.NoColor && th.SeparatorColor != nil {
			rule = lipgloss.NewStyle().Foreground(th.SeparatorColor).Render(rule)
		}
		out = append(out, rule)
	}

	bodyLines, extraLines, _ := renderSchemaDocFields(fields, width, cfg, opts.Collapsed, opts.SelectedPath, "")
	out = append(out, bodyLines...)
	if extraLines > 0 {
		out = append(out, renderDetailTruncatedNotice(extraLines, "lines", cfg))
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

func renderSchemaSectionWith(
	obj map[string]any,
	fields []string,
	width int,
	hidden map[string]bool,
	fieldOrder []string,
	cfg DetailRenderConfig,
	collapsed map[string]bool,
	selectedPath string,
	filters ...string,
) ([]string, []detailNavTarget) {
	var visible []string
	for _, f := range fields {
		if hidden[f] || obj[f] == nil {
			continue
		}
		visible = append(visible, f)
	}
	if len(visible) == 0 {
		return nil, nil
	}

	var allLines []string
	var allTargets []detailNavTarget
	extraLines := 0
	for idx, f := range visible {
		if cfg.MaxTextLines > 0 && len(allLines) >= cfg.MaxTextLines {
			extraLines++
			continue
		}
		docFields := ExtractSchemaDocFields(obj[f], defaultMaxSchemaDocDepth, fieldOrder)
		for _, flt := range filters {
			if strings.TrimSpace(flt) != "" {
				docFields = filterSchemaDocFields(docFields, flt)
			}
		}
		if len(docFields) == 0 {
			continue
		}
		if len(visible) > 1 {
			docFields = prefixSchemaDocPaths(docFields, f)
		}
		if len(allLines) > 0 && idx > 0 {
			allLines = append(allLines, "")
		}
		if len(visible) > 1 {
			label := f
			if h, ok := cfg.ColumnHints[f]; ok && h.DisplayName != "" {
				label = h.DisplayName
			}
			label = sanitizeSchemaText(label, cfg.EscapeControls)
			hdrStyle := lipgloss.NewStyle().Bold(true)
			if !cfg.NoColor && cfg.Theme.HeaderFG != nil {
				hdrStyle = hdrStyle.Foreground(cfg.Theme.HeaderFG)
			}
			for _, hl := range strings.Split(wrapPlainWithHardBreak(label, width), "\n") {
				if cfg.NoColor {
					allLines = append(allLines, hl)
				} else {
					allLines = append(allLines, hdrStyle.Render(hl))
				}
			}
		}

		subCfg := cfg
		if cfg.MaxTextLines > 0 {
			rem := cfg.MaxTextLines - len(allLines)
			if rem < 1 {
				extraLines += len(docFields)
				continue
			}
			subCfg.MaxTextLines = rem
		}
		lineOffset := len(allLines)
		fieldRelBase := detailFieldRelPath(f)
		rendered, remExtra, fieldTargets := renderSchemaDocFields(docFields, width, subCfg, collapsed, selectedPath, fieldRelBase)
		if isDrillableDetailValue(obj[f]) {
			for _, t := range fieldTargets {
				resolved, err := navigator.Resolve(obj, appendDetailRelPath("", t.RelPath))
				if err != nil || !isDrillableDetailValue(resolved) {
					continue
				}
				t.Node = normalizeDetailDrillNode(resolved)
				t.LineStart += lineOffset
				t.LineEnd += lineOffset
				allTargets = append(allTargets, t)
			}
		}
		allLines = append(allLines, rendered...)
		extraLines += remExtra
	}

	if extraLines > 0 {
		allLines = append(allLines, renderDetailTruncatedNotice(extraLines, "lines", cfg))
	}
	return allLines, allTargets
}

func prefixSchemaDocPaths(fields []SchemaDocField, prefix string) []SchemaDocField {
	if prefix == "" || len(fields) == 0 {
		return fields
	}
	out := make([]SchemaDocField, len(fields))
	for i, f := range fields {
		fCopy := f
		if fCopy.Path != "" {
			fCopy.Path = prefix + "." + fCopy.Path
		} else {
			fCopy.Path = prefix + "." + fCopy.Name
		}
		fCopy.Children = prefixSchemaDocPaths(fCopy.Children, prefix)
		out[i] = fCopy
	}
	return out
}

// ExtractSchemaDocFields normalizes either a standard JSON Schema document
// (with properties, required, items, $defs/definitions, and $ref) or pre-normalized
// field slices/maps into a recursive slice of SchemaDocField entries.
func ExtractSchemaDocFields(raw any, maxDepth int, fieldOrder []string) []SchemaDocField {
	if raw == nil {
		return nil
	}
	if maxDepth <= 0 {
		maxDepth = defaultMaxSchemaDocDepth
	}

	normalized := normalizeSchemaInput(raw, make(map[uintptr]bool))
	if normalized == nil {
		return nil
	}

	if arr, ok := normalized.([]any); ok {
		ctx := &schemaExtractContext{
			maxDepth:   maxDepth,
			activeRefs: make(map[string]bool),
			visitedPtr: make(map[uintptr]bool),
		}
		return extractNormalizedFieldSlice(arr, "", "", 0, fieldOrder, ctx)
	}

	m, ok := normalized.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}

	ctx := &schemaExtractContext{
		root:       m,
		maxDepth:   maxDepth,
		activeRefs: make(map[string]bool),
		visitedPtr: make(map[uintptr]bool),
	}

	// Pre-normalized wrapper with "fields" or "children" slice (without JSON Schema "properties").
	if _, hasProps := m["properties"].(map[string]any); !hasProps {
		if name, hasName := m["name"].(string); hasName && strings.TrimSpace(name) != "" && looksLikeNormalizedFieldDescriptor(m) {
			single := extractSingleNormalizedField(m, "", "", 0, ctx)
			return []SchemaDocField{single}
		}
		if fieldsArr, isSlice := m["fields"].([]any); isSlice {
			return extractNormalizedFieldSlice(fieldsArr, "", "fields", 0, fieldOrder, ctx)
		}
		if childrenArr, isSlice := m["children"].([]any); isSlice {
			return extractNormalizedFieldSlice(childrenArr, "", "children", 0, fieldOrder, ctx)
		}
	}

	if isJSONSchemaRoot(m) {
		return extractFromJSONSchemaObject(m, "", "", 0, fieldOrder, ctx)
	}

	// Direct map of property-name -> property schema / descriptor.
	if looksLikePropertyDescriptorMap(m) {
		return extractPropertyMap(m, nil, "", "", 0, fieldOrder, ctx)
	}

	return nil
}

func normalizeSchemaInput(v any, visited map[uintptr]bool) any {
	if v == nil {
		return nil
	}
	switch val := v.(type) {
	case []byte:
		trimmed := strings.TrimSpace(string(val))
		if trimmed == "" {
			return nil
		}
		var parsed any
		if err := UnmarshalJSONWithNumbers([]byte(trimmed), &parsed); err == nil {
			return parsed
		}
		return nil
	case string:
		trimmed := strings.TrimSpace(val)
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			var parsed any
			if err := UnmarshalJSONWithNumbers([]byte(trimmed), &parsed); err == nil {
				return parsed
			}
		}
		return val
	case map[string]any:
		return normalizeAnyMap(val, visited)
	case []any:
		return normalizeAnySlice(val, visited)
	}

	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil
		}
		if rv.Kind() == reflect.Pointer {
			ptr := rv.Pointer()
			if ptr != 0 {
				if visited[ptr] {
					return nil
				}
				visited[ptr] = true
				defer delete(visited, ptr)
			}
		}
		rv = rv.Elem()
	}

	switch rv.Kind() { //nolint:exhaustive // scalars return directly via Interface()
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return nil
		}
		if rv.Len() > 0 {
			ptr := rv.Pointer()
			if ptr != 0 {
				if visited[ptr] {
					return nil
				}
				visited[ptr] = true
				defer delete(visited, ptr)
			}
		}
		out := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			out[iter.Key().String()] = normalizeSchemaInput(iter.Value().Interface(), visited)
		}
		return out

	case reflect.Slice, reflect.Array:
		if rv.Kind() == reflect.Slice && rv.Len() > 0 {
			ptr := rv.Pointer()
			if ptr != 0 {
				if visited[ptr] {
					return nil
				}
				visited[ptr] = true
				defer delete(visited, ptr)
			}
		}
		out := make([]any, 0, rv.Len())
		for i := range rv.Len() {
			out = append(out, normalizeSchemaInput(rv.Index(i).Interface(), visited))
		}
		return out

	case reflect.Struct:
		return structToSchemaMap(rv, visited)

	default:
		return rv.Interface()
	}
}

func normalizeAnyMap(m map[string]any, visited map[uintptr]bool) map[string]any {
	rv := reflect.ValueOf(m)
	if rv.Len() > 0 {
		ptr := rv.Pointer()
		if ptr != 0 {
			if visited[ptr] {
				return nil
			}
			visited[ptr] = true
			defer delete(visited, ptr)
		}
	}
	out := make(map[string]any, len(m))
	for k, val := range m {
		out[k] = normalizeSchemaInput(val, visited)
	}
	return out
}

func normalizeAnySlice(s []any, visited map[uintptr]bool) []any {
	rv := reflect.ValueOf(s)
	if rv.Len() > 0 {
		ptr := rv.Pointer()
		if ptr != 0 {
			if visited[ptr] {
				return nil
			}
			visited[ptr] = true
			defer delete(visited, ptr)
		}
	}
	out := make([]any, len(s))
	for i, elem := range s {
		out[i] = normalizeSchemaInput(elem, visited)
	}
	return out
}

func structToSchemaMap(rv reflect.Value, visited map[uintptr]bool) map[string]any {
	rt := rv.Type()
	out := make(map[string]any, rt.NumField())
	for i := range rt.NumField() {
		sf := rt.Field(i)
		if !sf.IsExported() {
			continue
		}
		if sf.Anonymous && sf.Type.Kind() == reflect.Struct {
			maps.Copy(out, structToSchemaMap(rv.Field(i), visited))
			continue
		}
		key, skip := schemaFieldKey(sf)
		if skip || key == "" {
			continue
		}
		fv := rv.Field(i)
		if hasOmitEmptyTag(sf) && fv.IsZero() {
			continue
		}
		out[key] = normalizeSchemaInput(fv.Interface(), visited)
	}
	return out
}

func schemaFieldKey(sf reflect.StructField) (string, bool) {
	for _, tagName := range []string{"json", "yaml"} {
		if tag, ok := sf.Tag.Lookup(tagName); ok {
			parts := strings.Split(tag, ",")
			name := strings.TrimSpace(parts[0])
			if name == "-" {
				return "", true
			}
			if name != "" {
				return name, false
			}
		}
	}
	if sf.Name == "" {
		return "", true
	}
	runes := []rune(sf.Name)
	runes[0] = unicode.ToLower(runes[0])
	return string(runes), false
}

func hasOmitEmptyTag(sf reflect.StructField) bool {
	for _, tagName := range []string{"json", "yaml"} {
		if tag, ok := sf.Tag.Lookup(tagName); ok {
			parts := strings.Split(tag, ",")
			for _, p := range parts[1:] {
				if strings.TrimSpace(p) == "omitempty" {
					return true
				}
			}
		}
	}
	return false
}

func isJSONSchemaRoot(m map[string]any) bool {
	if _, ok := m["properties"].(map[string]any); ok {
		return true
	}
	if _, ok := m["$schema"]; ok {
		return true
	}
	if _, ok := m["$ref"].(string); ok {
		return true
	}
	if _, ok := m["allOf"].([]any); ok {
		return true
	}
	if _, ok := m["anyOf"].([]any); ok {
		return true
	}
	if _, ok := m["oneOf"].([]any); ok {
		return true
	}
	if typ := extractSchemaTypeString(m); typ == "array" || typ == "object" {
		if _, hasItems := m["items"]; hasItems {
			return true
		}
		if _, hasAdd := m["additionalProperties"].(map[string]any); hasAdd {
			return true
		}
	}
	return false
}

func looksLikeNormalizedFieldDescriptor(m map[string]any) bool {
	for _, k := range []string{"type", "description", "required", "default", "enum", "validation", "example", "examples", "fields", "children"} {
		if _, exists := m[k]; exists {
			return true
		}
	}
	return false
}

func looksLikePropertyDescriptorMap(m map[string]any) bool {
	if len(m) == 0 {
		return false
	}
	matched := 0
	for _, v := range m {
		switch sub := v.(type) {
		case bool:
			matched++
		case map[string]any:
			if looksLikeNormalizedFieldDescriptor(sub) || isJSONSchemaRoot(sub) {
				matched++
			}
		}
	}
	return matched > 0 && matched == len(m)
}

func extractNormalizedFieldSlice(arr []any, parentPath, dataParentPath string, depth int, fieldOrder []string, ctx *schemaExtractContext) []SchemaDocField {
	if len(arr) == 0 {
		return nil
	}
	rawFields := make([]SchemaDocField, 0, len(arr))
	for i, elem := range arr {
		m, ok := elem.(map[string]any)
		if !ok {
			continue
		}
		elemDataPath := fmt.Sprintf("%s[%d]", dataParentPath, i)
		f := extractSingleNormalizedField(m, parentPath, elemDataPath, depth, ctx)
		if f.Name == "" {
			continue
		}
		rawFields = append(rawFields, f)
	}
	if len(fieldOrder) == 0 {
		return rawFields
	}
	byName := make(map[string]SchemaDocField, len(rawFields))
	for _, f := range rawFields {
		byName[f.Name] = f
	}
	used := make(map[string]bool, len(rawFields))
	ordered := make([]SchemaDocField, 0, len(rawFields))
	for _, name := range fieldOrder {
		if f, exists := byName[name]; exists && !used[name] {
			used[name] = true
			ordered = append(ordered, f)
		}
	}
	for _, f := range rawFields {
		if !used[f.Name] {
			ordered = append(ordered, f)
		}
	}
	return ordered
}

func extractSingleNormalizedField(m map[string]any, parentPath, dataPath string, depth int, ctx *schemaExtractContext) SchemaDocField {
	name := firstNonEmptyString(m, "name", "field", "key")
	path := name
	if parentPath != "" && name != "" {
		path = parentPath + "." + name
	}

	req, _ := m["required"].(bool)
	dep, _ := m["deprecated"].(bool)

	field := SchemaDocField{
		Name:        name,
		Path:        path,
		Type:        extractNormalizedType(m, ctx),
		Required:    req,
		Deprecated:  dep,
		Description: firstNonEmptyString(m, "description", "summary", "doc"),
		Enum:        extractEnumDisplayList(m["enum"]),
		Validation:  buildValidationSummary(m),
		rawNode:     m,
		dataPath:    dataPath,
	}
	if defVal, exists := m["default"]; exists && defVal != nil {
		field.Default = defVal
		field.HasDefault = true
	}
	if exVal, exists := m["example"]; exists && exVal != nil {
		field.Example = exVal
		field.HasExample = true
	} else if exArr, exists := m["examples"].([]any); exists && len(exArr) > 0 {
		if len(exArr) == 1 {
			field.Example = exArr[0]
		} else {
			field.Example = exArr
		}
		field.HasExample = true
	}

	// Extract recursive children from fields, children, properties, or items.
	hasRawChildren := hasNestedChildren(m)
	if depth >= ctx.maxDepth {
		if hasRawChildren {
			field.Truncated = true
		}
		return field
	}

	if fieldsArr, ok := m["fields"].([]any); ok && len(fieldsArr) > 0 {
		field.Children = extractNormalizedFieldSlice(fieldsArr, path, joinDetailRelPath(dataPath, "fields"), depth+1, nil, ctx)
	} else if childrenArr, ok := m["children"].([]any); ok && len(childrenArr) > 0 {
		field.Children = extractNormalizedFieldSlice(childrenArr, path, joinDetailRelPath(dataPath, "children"), depth+1, nil, ctx)
	} else if propsMap, ok := m["properties"].(map[string]any); ok && len(propsMap) > 0 {
		reqList := parseStringSliceAny(m["required"])
		field.Children = extractPropertyMap(propsMap, reqList, path, joinDetailRelPath(dataPath, "properties"), depth+1, nil, ctx)
	} else if itemsMap, ok := m["items"].(map[string]any); ok {
		if len(field.Enum) == 0 {
			field.Enum = extractEnumDisplayList(itemsMap["enum"])
		}
		children, cyc, trunc := extractChildrenFromSchemaNode(itemsMap, path, joinDetailRelPath(dataPath, "items"), depth+1, ctx)
		field.Children = children
		if cyc {
			field.Recursive = true
		}
		if trunc {
			field.Truncated = true
		}
	}

	return field
}

func hasNestedChildren(m map[string]any) bool {
	if arr, ok := m["fields"].([]any); ok && len(arr) > 0 {
		return true
	}
	if arr, ok := m["children"].([]any); ok && len(arr) > 0 {
		return true
	}
	if pm, ok := m["properties"].(map[string]any); ok && len(pm) > 0 {
		return true
	}
	if im, ok := m["items"].(map[string]any); ok {
		if pm, ok := im["properties"].(map[string]any); ok && len(pm) > 0 {
			return true
		}
		if _, ok := im["$ref"].(string); ok {
			return true
		}
	}
	return false
}

func extractFromJSONSchemaObject(schema map[string]any, parentPath, dataParentPath string, depth int, fieldOrder []string, ctx *schemaExtractContext) []SchemaDocField {
	resolved, refKey, isCycle := resolveSchemaNode(schema, ctx)
	if isCycle {
		return nil
	}
	if refKey != "" {
		ctx.activeRefs[refKey] = true
		defer delete(ctx.activeRefs, refKey)
	}
	resolvedDataPath := resolveNodeDataPath(schema, dataParentPath, ctx)

	schemaType := extractSchemaTypeString(resolved)
	if schemaType == "array" {
		if itemsMap, ok := resolved["items"].(map[string]any); ok {
			return extractFromJSONSchemaObject(itemsMap, parentPath, joinDetailRelPath(resolvedDataPath, "items"), depth, fieldOrder, ctx)
		}
	}

	props, reqList, propPaths, propRaws, propSources := mergeObjectPropertiesAndRequired(resolved, resolvedDataPath, ctx)
	if len(props) > 0 {
		return extractPropertyMapWithSources(props, reqList, parentPath, joinDetailRelPath(resolvedDataPath, "properties"), propPaths, propRaws, propSources, depth, fieldOrder, ctx)
	}

	if addProps, ok := resolved["additionalProperties"].(map[string]any); ok {
		return extractFromJSONSchemaObject(addProps, parentPath, joinDetailRelPath(resolvedDataPath, "additionalProperties"), depth, fieldOrder, ctx)
	}

	return nil
}

type indexedSchemaBranch struct {
	idx  int
	node map[string]any
}

type schemaPropSource struct {
	path string
	node map[string]any
}

func appendPropSource(sources map[string][]schemaPropSource, key, path string, raw any) map[string][]schemaPropSource {
	m, ok := raw.(map[string]any)
	if !ok {
		return sources
	}
	if sources == nil {
		sources = make(map[string][]schemaPropSource)
	}
	sources[key] = append(sources[key], schemaPropSource{path: path, node: m})
	return sources
}

func nonNullCombinatorBranchesIndexed(schema map[string]any, combKey string) []indexedSchemaBranch {
	arr, ok := schema[combKey].([]any)
	if !ok || len(arr) == 0 {
		return nil
	}
	var nonNull []indexedSchemaBranch
	for i, elem := range arr {
		sub, ok := elem.(map[string]any)
		if !ok {
			continue
		}
		if t, _ := sub["type"].(string); t == "null" && len(sub) == 1 {
			continue
		}
		nonNull = append(nonNull, indexedSchemaBranch{idx: i, node: sub})
	}
	return nonNull
}

func mergeObjectPropertiesAndRequired(
	schema map[string]any,
	baseDataPath string,
	ctx *schemaExtractContext,
) (map[string]any, []string, map[string]string, map[string]any, map[string][]schemaPropSource) {
	var mergedProps map[string]any
	var mergedReq []string
	var propPaths map[string]string
	var propRaws map[string]any
	var propSources map[string][]schemaPropSource

	ensureMetaMaps := func(sizeHint int) {
		if propPaths == nil {
			propPaths = make(map[string]string, sizeHint)
		}
		if propRaws == nil {
			propRaws = make(map[string]any, sizeHint)
		}
	}

	if props, ok := schema["properties"].(map[string]any); ok && len(props) > 0 {
		mergedProps = make(map[string]any, len(props))
		maps.Copy(mergedProps, props)
		ensureMetaMaps(len(props))
		propsBase := joinDetailRelPath(baseDataPath, "properties")
		for k, v := range props {
			p := joinDetailRelPath(propsBase, detailFieldRelPath(k))
			propPaths[k] = p
			propRaws[k] = v
			propSources = appendPropSource(propSources, k, p, v)
		}
	}
	mergedReq = append(mergedReq, parseStringSliceAny(schema["required"])...)

	// Merge allOf object branches.
	if allOf, ok := schema["allOf"].([]any); ok {
		allOfBase := joinDetailRelPath(baseDataPath, "allOf")
		for i, elem := range allOf {
			sub, ok := elem.(map[string]any)
			if !ok {
				continue
			}
			resolvedSub, refKey, isCycle := resolveSchemaNode(sub, ctx)
			if isCycle {
				continue
			}
			if refKey != "" {
				ctx.activeRefs[refKey] = true
			}
			branchPath := resolveNodeDataPath(sub, fmt.Sprintf("%s[%d]", allOfBase, i), ctx)
			subProps, subReq, subPaths, subRaws, subSources := mergeObjectPropertiesAndRequired(resolvedSub, branchPath, ctx)
			if refKey != "" {
				delete(ctx.activeRefs, refKey)
			}
			if len(subProps) > 0 {
				if mergedProps == nil {
					mergedProps = make(map[string]any, len(subProps))
				}
				ensureMetaMaps(len(subProps))
				for k, v := range subProps {
					if _, exists := mergedProps[k]; !exists {
						mergedProps[k] = v
						propPaths[k] = subPaths[k]
						propRaws[k] = subRaws[k]
						if srcs := subSources[k]; len(srcs) > 0 {
							if propSources == nil {
								propSources = make(map[string][]schemaPropSource)
							}
							propSources[k] = append([]schemaPropSource(nil), srcs...)
						}
					}
				}
			}
			mergedReq = append(mergedReq, subReq...)
		}
	}

	mergeBranchMeta := func(subProps map[string]any, subPaths map[string]string, subRaws map[string]any, subSources map[string][]schemaPropSource) {
		if len(subProps) == 0 {
			return
		}
		ensureMetaMaps(len(subProps))
		for k := range subProps {
			if _, exists := propPaths[k]; !exists {
				propPaths[k] = subPaths[k]
				propRaws[k] = subRaws[k]
			}
			if srcs := subSources[k]; len(srcs) > 0 {
				if propSources == nil {
					propSources = make(map[string][]schemaPropSource)
				}
				propSources[k] = append(propSources[k], srcs...)
			} else {
				propSources = appendPropSource(propSources, k, subPaths[k], subRaws[k])
			}
		}
	}

	// Merge non-null anyOf / oneOf object alternatives, intersecting required fields across
	// multi-branch unions so branch-specific required properties are not marked universally required.
	for _, combKey := range []string{"anyOf", "oneOf"} {
		nonNull := nonNullCombinatorBranchesIndexed(schema, combKey)
		if len(nonNull) == 0 {
			continue
		}
		combBase := joinDetailRelPath(baseDataPath, combKey)
		if len(nonNull) == 1 {
			b := nonNull[0]
			resolvedSub, refKey, isCycle := resolveSchemaNode(b.node, ctx)
			if !isCycle {
				if refKey != "" {
					ctx.activeRefs[refKey] = true
				}
				branchPath := resolveNodeDataPath(b.node, fmt.Sprintf("%s[%d]", combBase, b.idx), ctx)
				subProps, subReq, subPaths, subRaws, subSources := mergeObjectPropertiesAndRequired(resolvedSub, branchPath, ctx)
				if refKey != "" {
					delete(ctx.activeRefs, refKey)
				}
				mergedProps = mergeUnionObjectProperties(mergedProps, subProps)
				mergeBranchMeta(subProps, subPaths, subRaws, subSources)
				mergedReq = append(mergedReq, subReq...)
			}
			continue
		}

		var commonReq map[string]bool
		var commonOrder []string
		validBranches := 0
		for _, b := range nonNull {
			resolvedSub, refKey, isCycle := resolveSchemaNode(b.node, ctx)
			if isCycle {
				continue
			}
			validBranches++
			if refKey != "" {
				ctx.activeRefs[refKey] = true
			}
			branchPath := resolveNodeDataPath(b.node, fmt.Sprintf("%s[%d]", combBase, b.idx), ctx)
			subProps, subReq, subPaths, subRaws, subSources := mergeObjectPropertiesAndRequired(resolvedSub, branchPath, ctx)
			if refKey != "" {
				delete(ctx.activeRefs, refKey)
			}
			mergedProps = mergeUnionObjectProperties(mergedProps, subProps)
			mergeBranchMeta(subProps, subPaths, subRaws, subSources)
			branchSet := make(map[string]bool, len(subReq))
			for _, r := range subReq {
				branchSet[r] = true
			}
			if commonReq == nil {
				commonReq = branchSet
				commonOrder = append(commonOrder, subReq...)
			} else {
				for r := range commonReq {
					if !branchSet[r] {
						delete(commonReq, r)
					}
				}
			}
		}
		if validBranches > 0 && len(commonReq) > 0 {
			for _, r := range commonOrder {
				if commonReq[r] {
					mergedReq = append(mergedReq, r)
					delete(commonReq, r)
				}
			}
		}
	}

	return mergedProps, mergedReq, propPaths, propRaws, propSources
}

func nonNullCombinatorBranches(schema map[string]any, combKey string) []map[string]any {
	arr, ok := schema[combKey].([]any)
	if !ok || len(arr) == 0 {
		return nil
	}
	var nonNull []map[string]any
	for _, elem := range arr {
		sub, ok := elem.(map[string]any)
		if !ok {
			continue
		}
		if t, _ := sub["type"].(string); t == "null" && len(sub) == 1 {
			continue
		}
		nonNull = append(nonNull, sub)
	}
	return nonNull
}

func mergeUnionObjectProperties(base, branch map[string]any) map[string]any {
	if len(branch) == 0 {
		return base
	}
	if base == nil {
		base = make(map[string]any, len(branch))
	}
	for k, v := range branch {
		exist, exists := base[k]
		if !exists {
			base[k] = v
			continue
		}
		existMap, eOK := exist.(map[string]any)
		vMap, vOK := v.(map[string]any)
		if eOK && vOK {
			var branches []any
			if prevBranches, hasPrev := existMap["anyOf"].([]any); hasPrev && len(existMap) <= 2 {
				branches = append(branches, prevBranches...)
			} else {
				branches = append(branches, existMap)
			}
			branches = append(branches, vMap)
			combined := map[string]any{
				"anyOf": branches,
			}
			if desc := firstNonEmptyString(existMap, "description", "summary"); desc != "" {
				combined["description"] = desc
			} else if desc := firstNonEmptyString(vMap, "description", "summary"); desc != "" {
				combined["description"] = desc
			}
			base[k] = combined
		}
	}
	return base
}

func extractPropertyMap(
	props map[string]any,
	required []string,
	parentPath string,
	dataParentPath string,
	depth int,
	fieldOrder []string,
	ctx *schemaExtractContext,
) []SchemaDocField {
	return extractPropertyMapWithSources(props, required, parentPath, dataParentPath, nil, nil, nil, depth, fieldOrder, ctx)
}

func extractPropertyMapWithSources(
	props map[string]any,
	required []string,
	parentPath string,
	dataParentPath string,
	propPaths map[string]string,
	propRaws map[string]any,
	propSources map[string][]schemaPropSource,
	depth int,
	fieldOrder []string,
	ctx *schemaExtractContext,
) []SchemaDocField {
	if len(props) == 0 {
		return nil
	}
	reqSet := make(map[string]bool, len(required))
	for _, r := range required {
		reqSet[r] = true
	}
	// Also honor boolean "required": true on pre-normalized map descriptors.
	for k, rawVal := range props {
		if pm, ok := rawVal.(map[string]any); ok {
			if b, ok := pm["required"].(bool); ok && b {
				reqSet[k] = true
			}
		}
	}

	orderedKeys := OrderFormFieldNames(props, reqSet, fieldOrder)
	out := make([]SchemaDocField, 0, len(orderedKeys))
	for _, name := range orderedKeys {
		rawProp, exists := props[name]
		if !exists {
			continue
		}
		path := name
		if parentPath != "" {
			path = parentPath + "." + name
		}
		propDataPath := joinDetailRelPath(dataParentPath, detailFieldRelPath(name))
		if propPaths != nil {
			if explicitPath, ok := propPaths[name]; ok {
				propDataPath = explicitPath
			}
		}

		if boolSchema, isBool := rawProp.(bool); isBool {
			typ := "any"
			if !boolSchema {
				typ = "never"
			}
			out = append(out, SchemaDocField{
				Name:     name,
				Path:     path,
				Type:     typ,
				Required: reqSet[name],
				dataPath: propDataPath,
			})
			continue
		}

		propMap, ok := rawProp.(map[string]any)
		if !ok {
			continue
		}
		if vis, ok := propMap["x-kvx-visible"].(bool); ok && !vis {
			continue
		}

		sourceRaw := rawProp
		if propRaws != nil {
			if explicitRaw, ok := propRaws[name]; ok {
				sourceRaw = explicitRaw
			}
		}
		var sources []schemaPropSource
		if propSources != nil {
			sources = propSources[name]
		}

		out = append(out, extractJSONSchemaProperty(name, path, propDataPath, propMap, sourceRaw, sources, reqSet[name], depth, ctx))
	}
	return out
}

func extractJSONSchemaProperty(
	name string,
	path string,
	dataPath string,
	propMap map[string]any,
	sourceRaw any,
	sources []schemaPropSource,
	required bool,
	depth int,
	ctx *schemaExtractContext,
) SchemaDocField {
	resolved, refKey, isCycle := resolveSchemaNode(propMap, ctx)
	effective := mergeSchemaOverlay(resolved, propMap)
	if !isCycle && refKey != "" {
		ctx.activeRefs[refKey] = true
		defer delete(ctx.activeRefs, refKey)
	}

	targetNode := sourceRaw
	if targetNode == nil {
		targetNode = propMap
	}
	targetDataPath := dataPath
	refResolved := false
	if !isCycle && refKey != "" {
		if ptrPath, ok := resolveNodeRefTargetPath(propMap, ctx); ok {
			targetDataPath = ptrPath
			targetNode = resolved
			refResolved = true
		}
	}

	dep, _ := effective["deprecated"].(bool)
	desc := firstNonEmptyString(effective, "description", "summary")
	if desc == "" {
		if title, ok := effective["title"].(string); ok && strings.TrimSpace(title) != "" && !strings.EqualFold(strings.TrimSpace(title), name) {
			desc = strings.TrimSpace(title)
		}
	}

	var displayType string
	typeCycle := false
	if isCycle {
		if refKey != "" {
			displayType = refDisplayName(refKey)
		} else {
			displayType = "object"
		}
	} else {
		displayType, typeCycle = deriveJSONSchemaDisplayType(effective, propMap, refKey, ctx)
	}

	field := SchemaDocField{
		Name:        name,
		Path:        path,
		Type:        displayType,
		Required:    required,
		Deprecated:  dep,
		Recursive:   isCycle || typeCycle,
		Description: desc,
		Enum:        extractEnumDisplayList(effective["enum"]),
		Validation:  buildValidationSummary(effective),
		rawNode:     targetNode,
		dataPath:    targetDataPath,
	}

	if defVal, exists := effective["default"]; exists && defVal != nil {
		field.Default = defVal
		field.HasDefault = true
	}
	if exVal, exists := effective["example"]; exists && exVal != nil {
		field.Example = exVal
		field.HasExample = true
	} else if exArr, exists := effective["examples"].([]any); exists && len(exArr) > 0 {
		if len(exArr) == 1 {
			field.Example = exArr[0]
		} else {
			field.Example = exArr
		}
		field.HasExample = true
	}

	if isCycle {
		return field
	}

	// Pre-normalized fields/children inside a map-keyed descriptor.
	if fieldsArr, ok := effective["fields"].([]any); ok && len(fieldsArr) > 0 {
		if depth >= ctx.maxDepth {
			field.Truncated = true
			return field
		}
		fieldsBase := targetDataPath
		if _, hasLocal := propMap["fields"].([]any); hasLocal {
			fieldsBase = dataPath
		}
		field.Children = extractNormalizedFieldSlice(fieldsArr, path, joinDetailRelPath(fieldsBase, "fields"), depth+1, nil, ctx)
		return field
	}
	if childrenArr, ok := effective["children"].([]any); ok && len(childrenArr) > 0 {
		if depth >= ctx.maxDepth {
			field.Truncated = true
			return field
		}
		childrenBase := targetDataPath
		if _, hasLocal := propMap["children"].([]any); hasLocal {
			childrenBase = dataPath
		}
		field.Children = extractNormalizedFieldSlice(childrenArr, path, joinDetailRelPath(childrenBase, "children"), depth+1, nil, ctx)
		return field
	}

	var children []SchemaDocField
	var childCycle, childTrunc bool
	switch {
	case len(sources) > 1:
		// Extract union-merged children via effective so union types and required
		// intersection stay exact, then patch each descendant's real dataPath from
		// its concrete source branch in ctx.root.
		children, childCycle, childTrunc = extractChildrenFromSchemaNode(effective, path, targetDataPath, depth+1, ctx)
		sourcePaths := make(map[string]string)
		for _, src := range sources {
			branchChildren, _, _ := extractChildrenFromSchemaNode(src.node, path, src.path, depth+1, ctx)
			collectSchemaFieldDataPaths(branchChildren, "", sourcePaths)
		}
		applySchemaFieldDataPaths(children, "", sourcePaths)
	case refKey != "" && len(propMap) > 1:
		// $ref with sibling keywords: local sibling properties keep dataPath
		// while referenced definition properties keep targetDataPath.
		localOnly := make(map[string]any, len(propMap)-1)
		for k, v := range propMap {
			if k != "$ref" {
				localOnly[k] = v
			}
		}
		var refProps map[string]any
		var refReq []string
		if refResolved {
			refProps, refReq, _, _, _ = mergeObjectPropertiesAndRequired(resolved, targetDataPath, ctx)
		}
		localProps, localReq, _, _, _ := mergeObjectPropertiesAndRequired(localOnly, dataPath, ctx)
		localChildren, lCyc, lTrunc := extractChildrenFromSchemaNodeWithRequired(localOnly, path, dataPath, depth+1, refReq, ctx)
		childCycle = lCyc
		childTrunc = lTrunc
		children = localChildren
		if refResolved {
			// Apply sibling required constraints (direct or via local combinators)
			// only to direct object properties of the referenced schema, never to
			// flattened items or additionalProperties children.
			refChildren, rCyc, rTrunc := extractChildrenFromSchemaNodeWithRequired(resolved, path, targetDataPath, depth+1, localReq, ctx)
			childCycle = childCycle || rCyc
			childTrunc = childTrunc || rTrunc
			// Prefer direct object properties over flattened items/additionalProperties
			// children on name collisions so direct required flags and dataPaths survive.
			sameLevel := (len(localProps) > 0) == (len(refProps) > 0)
			if len(localProps) == 0 && len(refProps) > 0 {
				children = mergeSchemaDocFieldLists(refChildren, children, sameLevel)
			} else {
				children = mergeSchemaDocFieldLists(children, refChildren, sameLevel)
			}
		}
	default:
		children, childCycle, childTrunc = extractChildrenFromSchemaNode(effective, path, targetDataPath, depth+1, ctx)
	}
	field.Children = children
	if childCycle {
		field.Recursive = true
	}
	if childTrunc {
		field.Truncated = true
	}
	if len(field.Enum) == 0 {
		if itemsMap, ok := effective["items"].(map[string]any); ok {
			resolvedItems, _, itemCycle := resolveSchemaNode(itemsMap, ctx)
			if !itemCycle {
				field.Enum = extractEnumDisplayList(resolvedItems["enum"])
			}
		}
	}
	return field
}

func extractChildrenFromSchemaNode(node map[string]any, path, dataPath string, nextDepth int, ctx *schemaExtractContext) (children []SchemaDocField, recursive bool, truncated bool) {
	return extractChildrenFromSchemaNodeWithRequired(node, path, dataPath, nextDepth, nil, ctx)
}

func extractChildrenFromSchemaNodeWithRequired(node map[string]any, path, dataPath string, nextDepth int, extraRequired []string, ctx *schemaExtractContext) (children []SchemaDocField, recursive bool, truncated bool) {
	resolved, refKey, isCycle := resolveSchemaNode(node, ctx)
	if isCycle {
		return nil, true, false
	}
	if refKey != "" {
		ctx.activeRefs[refKey] = true
		defer delete(ctx.activeRefs, refKey)
	}
	nodeDataPath := resolveNodeDataPath(node, dataPath, ctx)

	props, reqList, propPaths, propRaws, propSources := mergeObjectPropertiesAndRequired(resolved, nodeDataPath, ctx)
	if len(props) > 0 {
		if nextDepth > ctx.maxDepth {
			return nil, false, true
		}
		if len(extraRequired) > 0 {
			reqList = append(reqList, extraRequired...)
		}
		return extractPropertyMapWithSources(props, reqList, path, joinDetailRelPath(nodeDataPath, "properties"), propPaths, propRaws, propSources, nextDepth, nil, ctx), false, false
	}

	if itemsMap, ok := resolved["items"].(map[string]any); ok {
		return extractChildrenFromSchemaNode(itemsMap, path, joinDetailRelPath(nodeDataPath, "items"), nextDepth, ctx)
	}

	if addProps, ok := resolved["additionalProperties"].(map[string]any); ok {
		return extractChildrenFromSchemaNode(addProps, path, joinDetailRelPath(nodeDataPath, "additionalProperties"), nextDepth, ctx)
	}

	var unionChildren []SchemaDocField
	seenNames := make(map[string]struct{})
	unionRecursive := false
	unionTruncated := false
	for _, combKey := range []string{"allOf", "anyOf", "oneOf"} {
		combBase := joinDetailRelPath(nodeDataPath, combKey)
		for _, b := range nonNullCombinatorBranchesIndexed(resolved, combKey) {
			branchPath := fmt.Sprintf("%s[%d]", combBase, b.idx)
			children, rec, trunc := extractChildrenFromSchemaNode(b.node, path, branchPath, nextDepth, ctx)
			if rec {
				unionRecursive = true
			}
			if trunc {
				unionTruncated = true
			}
			for _, child := range children {
				if _, dup := seenNames[child.Name]; dup {
					continue
				}
				seenNames[child.Name] = struct{}{}
				unionChildren = append(unionChildren, child)
			}
		}
	}
	if len(unionChildren) > 0 || unionRecursive || unionTruncated {
		return unionChildren, unionRecursive, unionTruncated
	}

	return nil, false, false
}

func collectSchemaFieldDataPaths(fields []SchemaDocField, prefix string, out map[string]string) {
	for _, f := range fields {
		key := joinDetailRelPath(prefix, detailFieldRelPath(f.Name))
		if f.dataPath != "" {
			if _, exists := out[key]; !exists {
				out[key] = f.dataPath
			}
		}
		if len(f.Children) > 0 {
			collectSchemaFieldDataPaths(f.Children, key, out)
		}
	}
}

func applySchemaFieldDataPaths(fields []SchemaDocField, prefix string, sourcePaths map[string]string) {
	for i := range fields {
		key := joinDetailRelPath(prefix, detailFieldRelPath(fields[i].Name))
		if p, ok := sourcePaths[key]; ok {
			fields[i].dataPath = p
		} else {
			fields[i].dataPath = ""
		}
		if len(fields[i].Children) > 0 {
			applySchemaFieldDataPaths(fields[i].Children, key, sourcePaths)
		}
	}
}

func mergeSchemaDocFieldLists(base, extra []SchemaDocField, mergeCollisions bool) []SchemaDocField {
	if len(extra) == 0 {
		return base
	}
	if len(base) == 0 {
		return extra
	}
	idxByName := make(map[string]int, len(base))
	for i, f := range base {
		idxByName[f.Name] = i
	}
	for _, ch := range extra {
		if prevIdx, exists := idxByName[ch.Name]; exists {
			if mergeCollisions {
				if len(ch.Children) > 0 {
					base[prevIdx].Children = mergeSchemaDocFieldLists(base[prevIdx].Children, ch.Children, true)
				}
				base[prevIdx].Recursive = base[prevIdx].Recursive || ch.Recursive
				base[prevIdx].Truncated = base[prevIdx].Truncated || ch.Truncated
			}
			continue
		}
		idxByName[ch.Name] = len(base)
		base = append(base, ch)
	}
	sort.SliceStable(base, func(i, j int) bool {
		if base[i].Required != base[j].Required {
			return base[i].Required
		}
		return base[i].Name < base[j].Name
	})
	return base
}

func jsonPointerToRelPath(ref string) (string, bool) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "#" {
		return "", true
	}
	if !strings.HasPrefix(trimmed, "#/") {
		return "", false
	}
	segs := strings.Split(trimmed[2:], "/")
	cur := ""
	for _, rawSeg := range segs {
		seg := strings.ReplaceAll(strings.ReplaceAll(rawSeg, "~1", "/"), "~0", "~")
		cur = joinDetailRelPath(cur, detailFieldRelPath(seg))
	}
	return cur, true
}

func resolveNodeRefTargetPath(node map[string]any, ctx *schemaExtractContext) (string, bool) {
	if node == nil || ctx == nil {
		return "", false
	}
	cur := node
	finalRef := ""
	visited := make(map[string]bool)
	for step := 0; step < 32; step++ {
		r, ok := cur["$ref"].(string)
		if !ok || strings.TrimSpace(r) == "" {
			if finalRef == "" {
				return "", false
			}
			return jsonPointerToRelPath(finalRef)
		}
		r = strings.TrimSpace(r)
		if visited[r] {
			return "", false
		}
		visited[r] = true
		target, found := lookupJSONPointer(ctx.root, r)
		if !found {
			return "", false
		}
		finalRef = r
		cur = target
	}
	return "", false
}

func resolveNodeDataPath(node map[string]any, fallbackPath string, ctx *schemaExtractContext) string {
	if ptrPath, ok := resolveNodeRefTargetPath(node, ctx); ok {
		return ptrPath
	}
	return fallbackPath
}

func mergeSchemaOverlay(resolved, local map[string]any) map[string]any {
	if resolved == nil {
		return local
	}
	if local == nil {
		return resolved
	}
	merged := make(map[string]any, len(resolved))
	maps.Copy(merged, resolved)
	for k, v := range local {
		if k == "$ref" {
			continue
		}
		merged[k] = v
	}
	return merged
}

func resolveSchemaNode(node map[string]any, ctx *schemaExtractContext) (resolved map[string]any, canonicalRef string, isCycle bool) {
	if node == nil || ctx == nil {
		return node, "", false
	}
	refStr, hasRef := node["$ref"].(string)
	if !hasRef || strings.TrimSpace(refStr) == "" {
		return node, "", false
	}
	refStr = strings.TrimSpace(refStr)
	if ctx.activeRefs[refStr] {
		return node, refStr, true
	}

	visitedChain := map[string]bool{refStr: true}
	cur := node
	firstRef := refStr
	for step := 0; step < 32; step++ {
		r, ok := cur["$ref"].(string)
		if !ok || strings.TrimSpace(r) == "" {
			return cur, firstRef, false
		}
		r = strings.TrimSpace(r)
		if step > 0 {
			if ctx.activeRefs[r] || visitedChain[r] {
				return cur, firstRef, true
			}
			visitedChain[r] = true
		}
		target, found := lookupJSONPointer(ctx.root, r)
		if !found {
			return cur, firstRef, false
		}
		cur = target
	}
	return cur, firstRef, true
}

func lookupJSONPointer(root map[string]any, ref string) (map[string]any, bool) {
	if root == nil {
		return nil, false
	}
	if ref == "#" {
		return root, true
	}
	if !strings.HasPrefix(ref, "#/") {
		return nil, false
	}
	segs := strings.Split(ref[2:], "/")
	var cur any = root
	for _, rawSeg := range segs {
		seg := strings.ReplaceAll(strings.ReplaceAll(rawSeg, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		next, exists := m[seg]
		if !exists {
			return nil, false
		}
		cur = next
	}
	res, ok := cur.(map[string]any)
	return res, ok
}

func refDisplayName(ref string) string {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" || trimmed == "#" {
		return "object"
	}
	if idx := strings.LastIndexByte(trimmed, '/'); idx >= 0 && idx+1 < len(trimmed) {
		return strings.ReplaceAll(strings.ReplaceAll(trimmed[idx+1:], "~1", "/"), "~0", "~")
	}
	return trimmed
}

func extractNormalizedType(m map[string]any, ctx *schemaExtractContext) string {
	if s := extractSchemaTypeString(m); s != "" {
		if s == "array" {
			if itemsMap, ok := m["items"].(map[string]any); ok {
				elemType := deriveItemTypeLabel(itemsMap, ctx)
				if elemType != "" {
					return "[]" + elemType
				}
			}
		}
		return s
	}
	if _, ok := m["fields"].([]any); ok {
		return "object"
	}
	if _, ok := m["children"].([]any); ok {
		return "object"
	}
	if _, ok := m["properties"].(map[string]any); ok {
		return "object"
	}
	return ""
}

func deriveJSONSchemaDisplayType(effective, original map[string]any, refKey string, ctx *schemaExtractContext) (string, bool) {
	if extractSchemaTypeString(effective) == "" {
		for _, combKey := range []string{"anyOf", "oneOf"} {
			branches := nonNullCombinatorBranches(effective, combKey)
			if len(branches) == 1 {
				nonNull := branches[0]
				resolvedSub, subRef, subCycle := resolveSchemaNode(nonNull, ctx)
				if subCycle {
					return refDisplayName(subRef), true
				}
				if subRef != "" {
					ctx.activeRefs[subRef] = true
					defer delete(ctx.activeRefs, subRef)
				}
				return deriveJSONSchemaDisplayType(mergeSchemaOverlay(resolvedSub, nonNull), nonNull, subRef, ctx)
			}
			if len(branches) > 1 {
				var types []string
				seen := make(map[string]bool, len(branches))
				anyCycle := false
				for _, b := range branches {
					resolvedSub, subRef, subCycle := resolveSchemaNode(b, ctx)
					if subCycle {
						anyCycle = true
						lbl := refDisplayName(subRef)
						if lbl != "" && !seen[lbl] {
							seen[lbl] = true
							types = append(types, lbl)
						}
						continue
					}
					if subRef != "" {
						ctx.activeRefs[subRef] = true
					}
					t, bCycle := deriveJSONSchemaDisplayType(mergeSchemaOverlay(resolvedSub, b), b, subRef, ctx)
					if subRef != "" {
						delete(ctx.activeRefs, subRef)
					}
					if bCycle {
						anyCycle = true
					}
					if t != "" && t != "any" && !seen[t] {
						seen[t] = true
						types = append(types, t)
					}
				}
				if len(types) == 1 {
					return types[0], anyCycle
				}
				if len(types) > 1 {
					return strings.Join(types, " | "), anyCycle
				}
			}
		}
	}

	baseType := extractSchemaTypeString(effective)
	if baseType == "array" {
		if itemsMap, ok := effective["items"].(map[string]any); ok {
			elemType := deriveItemTypeLabel(itemsMap, ctx)
			if elemType != "" {
				return "[]" + elemType, false
			}
		}
		return "array", false
	}

	if baseType == "object" || baseType == "" {
		if addProps, ok := effective["additionalProperties"].(map[string]any); ok {
			if _, hasDirectProps := effective["properties"].(map[string]any); !hasDirectProps {
				valType := deriveItemTypeLabel(addProps, ctx)
				if valType == "" {
					valType = "any"
				}
				return "map[string]" + valType, false
			}
		}
	}

	if refKey != "" {
		refLabel := refDisplayName(refKey)
		if baseType == "" || baseType == "object" {
			return refLabel, false
		}
	}
	if rawRef, ok := original["$ref"].(string); ok && rawRef != "" && (baseType == "" || baseType == "object") {
		return refDisplayName(rawRef), false
	}

	if baseType != "" {
		return baseType, false
	}
	if _, hasProps := effective["properties"].(map[string]any); hasProps {
		return "object", false
	}
	if _, hasAllOf := effective["allOf"].([]any); hasAllOf {
		return "object", false
	}
	if _, hasEnum := effective["enum"].([]any); hasEnum {
		return "enum", false
	}
	return "any", false
}

func deriveItemTypeLabel(itemsMap map[string]any, ctx *schemaExtractContext) string {
	if refStr, ok := itemsMap["$ref"].(string); ok && strings.TrimSpace(refStr) != "" {
		resolved, _, isCycle := resolveSchemaNode(itemsMap, ctx)
		if !isCycle && resolved != nil {
			t := extractSchemaTypeString(resolved)
			if t != "" && t != "object" {
				return t
			}
		}
		return refDisplayName(refStr)
	}
	t := extractSchemaTypeString(itemsMap)
	if t == "array" {
		if nested, ok := itemsMap["items"].(map[string]any); ok {
			sub := deriveItemTypeLabel(nested, ctx)
			if sub != "" {
				return "[]" + sub
			}
		}
		return "array"
	}
	if t != "" {
		return t
	}
	if _, hasProps := itemsMap["properties"].(map[string]any); hasProps {
		return "object"
	}
	return "any"
}

func extractSchemaTypeString(m map[string]any) string {
	switch t := m["type"].(type) {
	case string:
		return strings.TrimSpace(t)
	case []any:
		var nonNull []string
		for _, elem := range t {
			if s, ok := elem.(string); ok {
				s = strings.TrimSpace(s)
				if s != "" && s != "null" {
					nonNull = append(nonNull, s)
				}
			}
		}
		if len(nonNull) == 1 {
			return nonNull[0]
		}
		if len(nonNull) > 1 {
			return strings.Join(nonNull, " | ")
		}
	}
	return ""
}

func extractEnumDisplayList(raw any) []string {
	if raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		out := make([]string, 0, len(v))
		for _, s := range v {
			out = append(out, formatSchemaScalarToken(s))
		}
		return out
	case []any:
		out := make([]string, 0, len(v))
		for _, elem := range v {
			out = append(out, formatSchemaScalarToken(elem))
		}
		return out
	}
	return nil
}

func buildValidationSummary(m map[string]any) string {
	var parts []string

	// Explicit pre-normalized validation field.
	if valRaw, exists := m["validation"]; exists && valRaw != nil {
		switch v := valRaw.(type) {
		case string:
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				parts = append(parts, trimmed)
			}
		case []string:
			for _, s := range v {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					parts = append(parts, trimmed)
				}
			}
		case []any:
			for _, elem := range v {
				if trimmed := strings.TrimSpace(formatter.Stringify(elem)); trimmed != "" {
					parts = append(parts, trimmed)
				}
			}
		case map[string]any:
			keys := make([]string, 0, len(v))
			for k := range v {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if v[k] != nil {
					parts = append(parts, fmt.Sprintf("%s: %s", k, formatSchemaScalarToken(v[k])))
				}
			}
		}
	}

	if format, ok := m["format"].(string); ok && strings.TrimSpace(format) != "" {
		parts = append(parts, "format: "+strings.TrimSpace(format))
	}
	if constVal, exists := m["const"]; exists && constVal != nil {
		parts = append(parts, "const: "+formatSchemaValue(constVal))
	}
	if v, exists := m["minimum"]; exists && v != nil {
		parts = append(parts, "min: "+formatSchemaScalarToken(v))
	}
	if v, exists := m["exclusiveMinimum"]; exists && v != nil {
		parts = append(parts, "exclusiveMin: "+formatSchemaScalarToken(v))
	}
	if v, exists := m["maximum"]; exists && v != nil {
		parts = append(parts, "max: "+formatSchemaScalarToken(v))
	}
	if v, exists := m["exclusiveMaximum"]; exists && v != nil {
		parts = append(parts, "exclusiveMax: "+formatSchemaScalarToken(v))
	}
	if v, exists := m["multipleOf"]; exists && v != nil {
		parts = append(parts, "multipleOf: "+formatSchemaScalarToken(v))
	}
	if v, exists := m["minLength"]; exists && v != nil {
		parts = append(parts, "minLength: "+formatSchemaScalarToken(v))
	}
	if v, exists := m["maxLength"]; exists && v != nil {
		parts = append(parts, "maxLength: "+formatSchemaScalarToken(v))
	}
	if pat, ok := m["pattern"].(string); ok && pat != "" {
		parts = append(parts, "pattern: "+pat)
	}
	if v, exists := m["minItems"]; exists && v != nil {
		parts = append(parts, "minItems: "+formatSchemaScalarToken(v))
	}
	if v, exists := m["maxItems"]; exists && v != nil {
		parts = append(parts, "maxItems: "+formatSchemaScalarToken(v))
	}
	if uniq, ok := m["uniqueItems"].(bool); ok && uniq {
		parts = append(parts, "uniqueItems: true")
	}

	return strings.Join(parts, ", ")
}

func formatSchemaScalarToken(v any) string {
	switch t := v.(type) {
	case string:
		if t == "" || strings.ContainsAny(t, ", \t\n\r") {
			return fmt.Sprintf("%q", t)
		}
		return t
	case json.Number:
		return t.String()
	default:
		return formatter.Stringify(v)
	}
}

func formatSchemaValue(v any) string {
	switch t := v.(type) {
	case string:
		if t == "" {
			return `""`
		}
		return t
	case json.Number:
		return t.String()
	case map[string]any, []any:
		if b, err := json.Marshal(t); err == nil {
			return string(b)
		}
		return formatter.Stringify(v)
	default:
		return formatter.Stringify(v)
	}
}

func firstNonEmptyString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func parseStringSliceAny(v any) []string {
	switch arr := v.(type) {
	case []string:
		return arr
	case []any:
		out := make([]string, 0, len(arr))
		for _, elem := range arr {
			if s, ok := elem.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func filterSchemaDocFields(fields []SchemaDocField, query string) []SchemaDocField {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return fields
	}
	var out []SchemaDocField
	for _, f := range fields {
		selfMatches := schemaFieldMatches(f, q)
		if selfMatches {
			// Preserve all children under a directly matched parent property.
			out = append(out, f)
			continue
		}
		matchedChildren := filterSchemaDocFields(f.Children, query)
		if len(matchedChildren) > 0 {
			fCopy := f
			fCopy.Children = matchedChildren
			out = append(out, fCopy)
		}
	}
	return out
}

func schemaFieldMatches(f SchemaDocField, lowerQuery string) bool {
	if strings.Contains(strings.ToLower(f.Name), lowerQuery) ||
		strings.Contains(strings.ToLower(f.Path), lowerQuery) ||
		strings.Contains(strings.ToLower(f.Type), lowerQuery) ||
		strings.Contains(strings.ToLower(f.Description), lowerQuery) ||
		strings.Contains(strings.ToLower(f.Validation), lowerQuery) {
		return true
	}
	for _, e := range f.Enum {
		if strings.Contains(strings.ToLower(e), lowerQuery) {
			return true
		}
	}
	if f.HasDefault && strings.Contains(strings.ToLower(formatSchemaValue(f.Default)), lowerQuery) {
		return true
	}
	if f.HasExample && strings.Contains(strings.ToLower(formatSchemaValue(f.Example)), lowerQuery) {
		return true
	}
	return false
}

// CollectExpandableSchemaPaths returns all field paths that have child properties
// in pre-order traversal, used for interactive fold/expand navigation.
func CollectExpandableSchemaPaths(fields []SchemaDocField) []string {
	var paths []string
	var walk func(items []SchemaDocField)
	walk = func(items []SchemaDocField) {
		for _, f := range items {
			if len(f.Children) > 0 && f.Path != "" {
				paths = append(paths, f.Path)
			}
			if len(f.Children) > 0 {
				walk(f.Children)
			}
		}
	}
	walk(fields)
	return paths
}

func sanitizeSchemaText(s string, escapeControls bool) string {
	if escapeControls {
		return escapeDiffControlChars(s)
	}
	return formatter.EscapeControlChars(s)
}

func renderSchemaDocFields(
	fields []SchemaDocField,
	width int,
	cfg DetailRenderConfig,
	collapsed map[string]bool,
	selectedPath string,
	fieldRelBase string,
) (lines []string, extraLines int, targets []detailNavTarget) {
	if len(fields) == 0 {
		return nil, 0, nil
	}
	if width < 8 {
		width = 8
	}

	nameStyle := lipgloss.NewStyle().Bold(true)
	typeStyle := lipgloss.NewStyle()
	reqStyle := lipgloss.NewStyle().Bold(true)
	metaStyle := lipgloss.NewStyle()
	descStyle := lipgloss.NewStyle()

	if !cfg.NoColor {
		if cfg.Theme.KeyColor != nil {
			nameStyle = nameStyle.Foreground(cfg.Theme.KeyColor)
		}
		if cfg.Theme.StatusColor != nil {
			typeStyle = typeStyle.Foreground(cfg.Theme.StatusColor)
		}
		if cfg.Theme.StatusError != nil {
			reqStyle = reqStyle.Foreground(cfg.Theme.StatusError)
		}
		if cfg.Theme.DebugColor != nil {
			metaStyle = metaStyle.Foreground(cfg.Theme.DebugColor)
		}
		if cfg.Theme.ValueColor != nil {
			descStyle = descStyle.Foreground(cfg.Theme.ValueColor)
		}
	}

	maxIndent := max(width/2-2, 0)
	indentForDepth := func(depth int) string {
		n := depth * 2
		if n > maxIndent {
			n = maxIndent
		}
		return strings.Repeat(" ", n)
	}

	emitLine := func(line string) bool {
		if cfg.MaxTextLines > 0 && len(lines) >= cfg.MaxTextLines {
			extraLines++
			return false
		}
		if lipgloss.Width(line) > width {
			line = clampANSITextWidth(line, width)
		}
		lines = append(lines, line)
		return true
	}

	emitMetaLine := func(depth int, label, value string) {
		cleanVal := sanitizeSchemaText(value, cfg.EscapeControls)
		if cleanVal == "" {
			return
		}
		ind := indentForDepth(depth + 1)
		indW := runewidth.StringWidth(ind)
		avail := max(width-indW, 4)
		contAvail := avail
		if avail > 6 {
			contAvail = max(avail-2, 4)
		}
		full := label + ": " + cleanVal
		wrapped := wrapWithHangingIndent(full, avail, contAvail)
		for idx, wl := range wrapped {
			prefix := ind
			if idx > 0 && avail > 6 {
				prefix = ind + "  "
			}
			styled := wl
			if !cfg.NoColor {
				styled = metaStyle.Render(wl)
			}
			_ = emitLine(prefix + styled)
		}
	}

	renderedItems := 0
	var walk func(items []SchemaDocField, depth int)
	walk = func(items []SchemaDocField, depth int) {
		for _, f := range items {
			if cfg.MaxCollectionItems > 0 && renderedItems >= cfg.MaxCollectionItems {
				extraLines++
				continue
			}
			renderedItems++

			ind := indentForDepth(depth)
			isFolded := len(f.Children) > 0 && collapsed != nil && collapsed[f.Path]
			isSelected := selectedPath != "" && f.Path == selectedPath

			cleanName := sanitizeSchemaText(f.Name, cfg.EscapeControls)
			cleanType := sanitizeSchemaText(f.Type, cfg.EscapeControls)
			if f.Recursive {
				if cleanType != "" {
					cleanType += " (recursive)"
				} else {
					cleanType = "recursive"
				}
			}

			foldGlyph := ""
			if isFolded || isSelected {
				foldGlyph = "▸ "
			}

			startLine := len(lines)
			for _, headerLine := range renderSchemaHeaderLines(
				ind,
				foldGlyph,
				cleanName,
				cleanType,
				f.Required,
				f.Deprecated,
				isFolded,
				len(f.Children),
				width,
				cfg.NoColor,
				nameStyle,
				typeStyle,
				reqStyle,
				metaStyle,
			) {
				_ = emitLine(headerLine)
			}

			// Wrapped description (supports `inline_code` spans).
			if strings.TrimSpace(f.Description) != "" {
				descInd := indentForDepth(depth + 1)
				descAvail := max(width-runewidth.StringWidth(descInd), 4)
				descText := stringifyParagraphValue(f.Description)
				for _, para := range strings.Split(descText, "\n") {
					if strings.TrimSpace(para) == "" {
						continue
					}
					if cfg.EscapeControls {
						para = escapeDiffControlChars(para)
					}
					wrapped := wrapParagraphWithInlineCode(para, descAvail, cfg)
					for _, dl := range wrapped {
						if !cfg.NoColor && !strings.Contains(dl, "\x1b") {
							dl = descStyle.Render(dl)
						}
						_ = emitLine(descInd + dl)
					}
				}
			}

			if f.HasDefault {
				emitMetaLine(depth, "Default", formatSchemaValue(f.Default))
			}
			if len(f.Enum) > 0 {
				emitMetaLine(depth, "Enum", strings.Join(f.Enum, ", "))
			}
			if f.Validation != "" {
				emitMetaLine(depth, "Validation", f.Validation)
			}
			if f.HasExample {
				emitMetaLine(depth, "Example", formatSchemaValue(f.Example))
			}

			ownEndLine := len(lines) - 1
			if ownEndLine >= startLine && isDrillableDetailValue(f.rawNode) {
				relPath := joinDetailRelPath(fieldRelBase, f.dataPath)
				if relPath == "" {
					relPath = joinDetailRelPath(fieldRelBase, detailFieldRelPath(f.Name))
				}
				targets = append(targets, detailNavTarget{
					Label:     f.Name,
					RelPath:   relPath,
					Node:      normalizeDetailDrillNode(f.rawNode),
					LineStart: startLine,
					LineEnd:   ownEndLine,
				})
			}

			if f.Truncated {
				truncInd := indentForDepth(depth + 1)
				msg := "... (nested properties omitted at max depth)"
				if !cfg.NoColor {
					msg = metaStyle.Render(msg)
				}
				_ = emitLine(truncInd + msg)
			} else if len(f.Children) > 0 && !isFolded {
				walk(f.Children, depth+1)
			}
		}
	}

	walk(fields, 0)
	return lines, extraLines, targets
}

type schemaHeaderToken struct {
	plain string
	style *lipgloss.Style
}

func renderSchemaHeaderLines(
	ind string,
	foldGlyph string,
	cleanName string,
	cleanType string,
	required bool,
	deprecated bool,
	isFolded bool,
	childCount int,
	width int,
	noColor bool,
	nameStyle lipgloss.Style,
	typeStyle lipgloss.Style,
	reqStyle lipgloss.Style,
	metaStyle lipgloss.Style,
) []string {
	tokens := make([]schemaHeaderToken, 0, 5)
	tokens = append(tokens, schemaHeaderToken{plain: foldGlyph + cleanName, style: &nameStyle})
	if cleanType != "" {
		tokens = append(tokens, schemaHeaderToken{plain: "<" + cleanType + ">", style: &typeStyle})
	}
	if required {
		tokens = append(tokens, schemaHeaderToken{plain: "*", style: &reqStyle})
	}
	if deprecated {
		tokens = append(tokens, schemaHeaderToken{plain: "(deprecated)", style: &metaStyle})
	}
	if isFolded {
		tokens = append(tokens, schemaHeaderToken{plain: fmt.Sprintf("[%d fields]", childCount), style: &metaStyle})
	}

	renderTok := func(txt string, st *lipgloss.Style) string {
		if noColor || st == nil {
			return txt
		}
		return st.Render(txt)
	}

	indW := runewidth.StringWidth(ind)
	firstAvail := max(width-indW, 4)
	contInd := ind
	if firstAvail > 6 && indW+2 <= width/2 {
		contInd = ind + "  "
	}
	contAvail := max(width-runewidth.StringWidth(contInd), 4)

	var out []string
	curBuf := strings.Builder{}
	curW := 0
	limit := firstAvail
	curPrefix := ind

	flush := func() {
		if curW == 0 {
			return
		}
		out = append(out, curPrefix+curBuf.String())
		curBuf.Reset()
		curW = 0
		limit = contAvail
		curPrefix = contInd
	}

	for _, tok := range tokens {
		tw := runewidth.StringWidth(tok.plain)
		if tw == 0 {
			continue
		}
		sepW := 0
		if curW > 0 {
			sepW = 1
		}
		if curW > 0 && curW+sepW+tw > limit {
			flush()
			sepW = 0
		}
		if tw > limit {
			for _, chunk := range hardBreakPlainString(tok.plain, limit) {
				if curW > 0 {
					flush()
				}
				curBuf.WriteString(renderTok(chunk, tok.style))
				curW = runewidth.StringWidth(chunk)
				flush()
			}
			continue
		}
		if sepW > 0 {
			curBuf.WriteByte(' ')
			curW++
		}
		curBuf.WriteString(renderTok(tok.plain, tok.style))
		curW += tw
	}
	flush()
	return out
}

func wrapWithHangingIndent(text string, firstWidth, contWidth int) []string {
	if firstWidth <= 0 || runewidth.StringWidth(text) <= firstWidth {
		return []string{text}
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{text}
	}
	var lines []string
	cur := ""
	limit := firstWidth
	for _, word := range words {
		if runewidth.StringWidth(word) > limit {
			if cur != "" {
				lines = append(lines, cur)
				cur = ""
				limit = contWidth
			}
			for _, ch := range hardBreakPlainString(word, limit) {
				lines = append(lines, ch)
				limit = contWidth
			}
			continue
		}
		if cur == "" {
			cur = word
			continue
		}
		cand := cur + " " + word
		if runewidth.StringWidth(cand) > limit {
			lines = append(lines, cur)
			cur = word
			limit = contWidth
		} else {
			cur = cand
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}
