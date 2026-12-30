package ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaskedSecretPlaceholder is rendered in place of sensitive values in live
// command previews, snapshots, clipboard copies, and CLI command strings.
const MaskedSecretPlaceholder = "********"

// UnmarshalJSONWithNumbers decodes JSON bytes into dst with json.Decoder.UseNumber
// enabled so 64-bit integer literals above 2^53 retain exact precision instead of
// rounding to float64, while rejecting trailing tokens after the root value.
func UnmarshalJSONWithNumbers(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return fmt.Errorf("invalid trailing data after JSON value")
		}
		return err
	}
	return nil
}

// UnmarshalJSON decodes FormDisplayConfig through ParseFormExtension with UseNumber
// so standalone displaySchema form.fields, list.form.fields, and detail.form.fields
// accept numeric and boolean enum arrays and preserve exact 64-bit integer values.
func (f *FormDisplayConfig) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var raw map[string]any
	if err := UnmarshalJSONWithNumbers(trimmed, &raw); err != nil {
		return fmt.Errorf("display schema: form must be an object: %w", err)
	}
	parsed, err := ParseFormExtension(raw)
	if err != nil {
		return err
	}
	*f = *parsed
	return nil
}

// ParseFormExtension parses a raw x-kvx-form or displaySchema.form map into a FormDisplayConfig.
func ParseFormExtension(raw map[string]any) (*FormDisplayConfig, error) {
	fc := &FormDisplayConfig{}
	if v, exists := raw["title"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("display schema: form.title must be a string, got %T", v)
		}
		fc.Title = s
	}
	if v, exists := raw["description"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("display schema: form.description must be a string, got %T", v)
		}
		fc.Description = s
	}
	if v, exists := raw["target"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("display schema: form.target must be a string, got %T", v)
		}
		fc.Target = s
	}
	if v, exists := raw["commandPrefix"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("display schema: form.commandPrefix must be a string, got %T", v)
		}
		fc.CommandPrefix = s
	}
	if v, exists := raw["argStyle"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("display schema: form.argStyle must be a string, got %T", v)
		}
		fc.ArgStyle = s
	}
	if v, exists := raw["shellDialect"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("display schema: form.shellDialect must be a string, got %T", v)
		}
		fc.ShellDialect = ShellDialect(s)
	}
	if v, exists := raw["fieldOrder"]; exists && v != nil {
		order, ok := parseSchemaStringSlice(v)
		if !ok {
			return nil, fmt.Errorf("display schema: form.fieldOrder must be an array of strings")
		}
		fc.FieldOrder = order
	}
	if v, exists := raw["omitDefaults"]; exists && v != nil {
		b, ok := v.(bool)
		if !ok {
			return nil, fmt.Errorf("display schema: form.omitDefaults must be a boolean, got %T", v)
		}
		fc.OmitDefaults = &b
	}
	if v, exists := raw["schemaField"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("display schema: form.schemaField must be a string, got %T", v)
		}
		fc.SchemaField = s
	}
	if v, exists := raw["valuesField"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("display schema: form.valuesField must be a string, got %T", v)
		}
		fc.ValuesField = s
	}
	if v, ok := raw["actionLabel"].(string); ok && v != "" {
		fc.ActionLabel = v
	} else if v, ok := raw["label"].(string); ok && v != "" {
		fc.ActionLabel = v
	}
	if keysRaw, ok := raw["keys"].(map[string]any); ok {
		if v, ok := keysRaw["vim"].(string); ok {
			fc.Keys.Vim = v
		}
		if v, ok := keysRaw["emacs"].(string); ok {
			fc.Keys.Emacs = v
		}
		if v, ok := keysRaw["function"].(string); ok {
			fc.Keys.Function = v
		}
	}
	if fieldsRaw, exists := raw["fields"]; exists && fieldsRaw != nil {
		fieldsSlice, ok := fieldsRaw.([]any)
		if !ok {
			return nil, fmt.Errorf("display schema: form.fields must be an array")
		}
		parsedFields := make([]FormFieldSchema, 0, len(fieldsSlice))
		for i, elem := range fieldsSlice {
			fMap, ok := elem.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("display schema: form.fields[%d] must be an object", i)
			}
			name, _ := fMap["name"].(string)
			if strings.TrimSpace(name) == "" {
				return nil, fmt.Errorf("display schema: form.fields[%d].name is required", i)
			}
			req, _ := fMap["required"].(bool)
			fs, err := parseFormPropertySchema(name, fMap, req)
			if err != nil {
				return nil, err
			}
			parsedFields = append(parsedFields, fs)
		}
		fc.Fields = parsedFields
	}
	if err := ValidateFormDisplayConfig(fc); err != nil {
		return nil, err
	}
	return fc, nil
}

// ValidateFormDisplayConfig checks that a FormDisplayConfig and its fields are valid.
func ValidateFormDisplayConfig(fc *FormDisplayConfig) error {
	if fc == nil {
		return nil
	}
	if containsControlRunes(fc.CommandPrefix) {
		return fmt.Errorf("display schema: form.commandPrefix must not contain control characters or newlines")
	}
	switch fc.ArgStyle {
	case "", FormArgStylePositionalKV, FormArgStyleFlags, FormArgStyleJSON:
	default:
		return fmt.Errorf(
			"display schema: form.argStyle: unknown style %q (expected %q, %q, or %q)",
			fc.ArgStyle, FormArgStylePositionalKV, FormArgStyleFlags, FormArgStyleJSON,
		)
	}
	switch fc.ShellDialect {
	case "", ShellDialectAuto, ShellDialectPOSIX, ShellDialectPowerShell:
	default:
		return fmt.Errorf(
			"display schema: form.shellDialect: unknown dialect %q (expected %q, %q, or %q)",
			fc.ShellDialect, ShellDialectAuto, ShellDialectPOSIX, ShellDialectPowerShell,
		)
	}
	for i, f := range fc.Fields {
		if strings.TrimSpace(f.Name) == "" {
			return fmt.Errorf("display schema: form.fields[%d].name is required", i)
		}
		if f.MinLength != nil && *f.MinLength < 0 {
			return fmt.Errorf("display schema: form field %q minLength must be >= 0 (got %d)", f.Name, *f.MinLength)
		}
		if f.MaxLength != nil && *f.MaxLength < 0 {
			return fmt.Errorf("display schema: form field %q maxLength must be >= 0 (got %d)", f.Name, *f.MaxLength)
		}
		if f.MinLength != nil && f.MaxLength != nil && *f.MinLength > *f.MaxLength {
			return fmt.Errorf("display schema: form field %q minLength (%d) exceeds maxLength (%d)", f.Name, *f.MinLength, *f.MaxLength)
		}
		if f.MinItems != nil && *f.MinItems < 0 {
			return fmt.Errorf("display schema: form field %q minItems must be >= 0 (got %d)", f.Name, *f.MinItems)
		}
		if f.MaxItems != nil && *f.MaxItems < 0 {
			return fmt.Errorf("display schema: form field %q maxItems must be >= 0 (got %d)", f.Name, *f.MaxItems)
		}
		if f.MinItems != nil && f.MaxItems != nil && *f.MinItems > *f.MaxItems {
			return fmt.Errorf("display schema: form field %q minItems (%d) exceeds maxItems (%d)", f.Name, *f.MinItems, *f.MaxItems)
		}
		if f.Minimum != nil && (math.IsNaN(*f.Minimum) || math.IsInf(*f.Minimum, 0)) {
			return fmt.Errorf("display schema: form field %q minimum must be a finite number", f.Name)
		}
		if f.Maximum != nil && (math.IsNaN(*f.Maximum) || math.IsInf(*f.Maximum, 0)) {
			return fmt.Errorf("display schema: form field %q maximum must be a finite number", f.Name)
		}
		if minLabel, maxLabel, exceeded := formBoundsExceed(f); exceeded {
			return fmt.Errorf("display schema: form field %q minimum (%s) exceeds maximum (%s)", f.Name, minLabel, maxLabel)
		}
		if f.Pattern != "" {
			if _, err := regexp.Compile(f.Pattern); err != nil {
				return fmt.Errorf("display schema: form field %q has invalid pattern %q: %w", f.Name, f.Pattern, err)
			}
		}
	}
	return nil
}

func containsControlRunes(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// StripControlRunes removes C0/C1 control runes and invalid UTF-8 bytes so
// untrusted schema metadata or field values cannot inject newlines or terminal
// escape sequences into clipboard commands or stdout.
func StripControlRunes(s string) string {
	if !containsControlRunes(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			i++
			continue
		}
		if !unicode.IsControl(r) {
			b.WriteRune(r)
		}
		i += size
	}
	return b.String()
}

// ExtractFormFieldsFromJSONSchema extracts ordered FormFieldSchema definitions from
// a JSON Schema map's properties and required keywords.
// Fields listed in fieldOrder appear first (in that order), followed by remaining
// required fields alphabetically, then remaining optional fields alphabetically.
func ExtractFormFieldsFromJSONSchema(raw map[string]any, fieldOrder []string) ([]FormFieldSchema, error) {
	props, required := findFormProperties(raw)
	if len(props) == 0 {
		return nil, nil
	}

	reqSet := make(map[string]bool, len(required))
	for _, r := range required {
		reqSet[r] = true
	}

	orderedNames := OrderFormFieldNames(props, reqSet, fieldOrder)
	fields := make([]FormFieldSchema, 0, len(orderedNames))
	for _, name := range orderedNames {
		propVal, ok := props[name]
		if !ok {
			continue
		}
		propMap, ok := propVal.(map[string]any)
		if !ok {
			continue
		}
		fs, err := parseFormPropertySchema(name, propMap, reqSet[name])
		if err != nil {
			return nil, err
		}
		fields = append(fields, fs)
	}
	return fields, nil
}

// OrderFormFieldNames computes deterministic field order: explicit fieldOrder first,
// then remaining required fields sorted alphabetically, then remaining optional
// fields sorted alphabetically.
func OrderFormFieldNames[V any](props map[string]V, requiredSet map[string]bool, fieldOrder []string) []string {
	ordered := make([]string, 0, len(props))
	seen := make(map[string]bool, len(props))

	for _, name := range fieldOrder {
		if seen[name] {
			continue
		}
		if _, exists := props[name]; exists {
			seen[name] = true
			ordered = append(ordered, name)
		}
	}

	var remReq []string
	var remOpt []string
	for name := range props {
		if seen[name] {
			continue
		}
		if requiredSet[name] {
			remReq = append(remReq, name)
		} else {
			remOpt = append(remOpt, name)
		}
	}
	sort.Strings(remReq)
	sort.Strings(remOpt)

	ordered = append(ordered, remReq...)
	ordered = append(ordered, remOpt...)
	return ordered
}

func findFormProperties(schema map[string]any) (map[string]any, []string) {
	if schema == nil {
		return nil, nil
	}
	if props, ok := schema["properties"].(map[string]any); ok {
		req, _ := parseSchemaStringSlice(schema["required"])
		return props, req
	}
	if typ, _ := schema["type"].(string); typ == "array" {
		if items, ok := schema["items"].(map[string]any); ok {
			if props, ok := items["properties"].(map[string]any); ok {
				req, _ := parseSchemaStringSlice(items["required"])
				return props, req
			}
		}
	}
	return nil, nil
}

func parseFormPropertySchema(name string, propMap map[string]any, required bool) (FormFieldSchema, error) {
	fs := FormFieldSchema{
		Name:     name,
		Type:     extractSchemaPropertyType(propMap),
		Required: required,
	}
	if v, ok := propMap["title"].(string); ok {
		fs.Title = v
	}
	if v, ok := propMap["description"].(string); ok {
		fs.Description = v
	}
	if v, exists := propMap["default"]; exists && v != nil {
		fs.Default = v
	}
	if enumVals, exists := propMap["enum"]; exists && enumVals != nil {
		fs.Enum = extractEnumStrings(enumVals)
	}
	if v, ok := propMap["format"].(string); ok {
		fs.Format = v
	}
	if v, ok := propMap["writeOnly"].(bool); ok {
		fs.WriteOnly = v
	}
	if v, exists := propMap["minimum"]; exists && v != nil {
		f, ok := schemaNumberToFloat64(v)
		if !ok {
			return fs, fmt.Errorf("display schema: property %q minimum must be a finite number", name)
		}
		fs.Minimum = &f
		fs.minRaw = exactSchemaNumberString(v)
	}
	if v, exists := propMap["maximum"]; exists && v != nil {
		f, ok := schemaNumberToFloat64(v)
		if !ok {
			return fs, fmt.Errorf("display schema: property %q maximum must be a finite number", name)
		}
		fs.Maximum = &f
		fs.maxRaw = exactSchemaNumberString(v)
	}
	if v, exists := propMap["minLength"]; exists && v != nil {
		n, err := parseFormNonNegativeInt(name+".minLength", v)
		if err != nil {
			return fs, err
		}
		fs.MinLength = &n
	}
	if v, exists := propMap["maxLength"]; exists && v != nil {
		n, err := parseFormNonNegativeInt(name+".maxLength", v)
		if err != nil {
			return fs, err
		}
		fs.MaxLength = &n
	}
	if v, exists := propMap["pattern"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return fs, fmt.Errorf("display schema: property %q pattern must be a string", name)
		}
		if s != "" {
			if _, err := regexp.Compile(s); err != nil {
				return fs, fmt.Errorf("display schema: property %q invalid pattern %q: %w", name, s, err)
			}
		}
		fs.Pattern = s
	}
	if v, exists := propMap["minItems"]; exists && v != nil {
		n, err := parseFormNonNegativeInt(name+".minItems", v)
		if err != nil {
			return fs, err
		}
		fs.MinItems = &n
	}
	if v, exists := propMap["maxItems"]; exists && v != nil {
		n, err := parseFormNonNegativeInt(name+".maxItems", v)
		if err != nil {
			return fs, err
		}
		fs.MaxItems = &n
	}
	if v, exists := propMap["uniqueItems"]; exists && v != nil {
		b, ok := v.(bool)
		if !ok {
			return fs, fmt.Errorf("display schema: property %q uniqueItems must be a boolean, got %T", name, v)
		}
		fs.UniqueItems = b
	}
	if v, exists := propMap["itemsType"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return fs, fmt.Errorf("display schema: property %q itemsType must be a string, got %T", name, v)
		}
		fs.ItemsType = s
	}
	if itemsMap, ok := propMap["items"].(map[string]any); ok {
		if itemType := extractSchemaPropertyType(itemsMap); itemType != "" {
			fs.ItemsType = itemType
		} else if _, hasProps := itemsMap["properties"].(map[string]any); hasProps {
			fs.ItemsType = "object"
		} else if itemsMap["items"] != nil {
			fs.ItemsType = "array"
		}
		if itemsEnum, exists := itemsMap["enum"]; exists && itemsEnum != nil {
			fs.ItemsEnum, fs.itemsEnumRaw = extractEnumStringsAndRaw(itemsEnum)
		}
		if itemWriteOnly, ok := itemsMap["writeOnly"].(bool); ok && itemWriteOnly {
			fs.WriteOnly = true
		}
		if itemFmt, ok := itemsMap["format"].(string); ok && itemFmt == "password" {
			fs.WriteOnly = true
			if fs.Format == "" {
				fs.Format = "password"
			}
		}
	} else if itemsEnum, exists := propMap["itemsEnum"]; exists && itemsEnum != nil {
		fs.ItemsEnum, fs.itemsEnumRaw = extractEnumStringsAndRaw(itemsEnum)
	}
	if fs.ItemsType == "" && len(fs.itemsEnumRaw) > 0 {
		fs.ItemsType = inferItemsEnumType(fs.itemsEnumRaw)
	}

	if fs.Type == "" {
		if propMap["items"] != nil || len(fs.ItemsEnum) > 0 || fs.MinItems != nil || fs.MaxItems != nil || fs.UniqueItems {
			fs.Type = "array"
		} else {
			fs.Type = "string"
		}
	}

	if fs.MinLength != nil && fs.MaxLength != nil && *fs.MinLength > *fs.MaxLength {
		return fs, fmt.Errorf("display schema: property %q minLength (%d) exceeds maxLength (%d)", name, *fs.MinLength, *fs.MaxLength)
	}
	if fs.MinItems != nil && fs.MaxItems != nil && *fs.MinItems > *fs.MaxItems {
		return fs, fmt.Errorf("display schema: property %q minItems (%d) exceeds maxItems (%d)", name, *fs.MinItems, *fs.MaxItems)
	}
	if minLabel, maxLabel, exceeded := formBoundsExceed(fs); exceeded {
		return fs, fmt.Errorf("display schema: property %q minimum (%s) exceeds maximum (%s)", name, minLabel, maxLabel)
	}
	return fs, nil
}

func exactSchemaNumberString(v any) string {
	switch n := v.(type) {
	case json.Number:
		if canon, ok := NormalizeJSONIntegerString(n.String(), 512); ok {
			return canon
		}
		return strings.TrimSpace(n.String())
	case int:
		return strconv.Itoa(n)
	case int64:
		return strconv.FormatInt(n, 10)
	default:
		return ""
	}
}

func formBoundBigFloat(ptr *float64, raw string) (*big.Float, string) {
	if ptr == nil || math.IsNaN(*ptr) || math.IsInf(*ptr, 0) {
		return nil, ""
	}
	if raw != "" {
		if rawF, err := strconv.ParseFloat(raw, 64); err == nil && rawF == *ptr {
			if bf, _, err := new(big.Float).SetPrec(256).Parse(raw, 10); err == nil {
				label := raw
				if canon, ok := NormalizeJSONIntegerString(raw, 512); ok {
					label = canon
				}
				return bf, label
			}
		}
	}
	return new(big.Float).SetPrec(256).SetFloat64(*ptr), strconv.FormatFloat(*ptr, 'f', -1, 64)
}

func formBoundsExceed(f FormFieldSchema) (string, string, bool) {
	if f.Minimum == nil || f.Maximum == nil {
		return "", "", false
	}
	minBF, minLabel := formBoundBigFloat(f.Minimum, f.minRaw)
	maxBF, maxLabel := formBoundBigFloat(f.Maximum, f.maxRaw)
	if minBF != nil && maxBF != nil && minBF.Cmp(maxBF) > 0 {
		return minLabel, maxLabel, true
	}
	return "", "", false
}

// ParseJSONNumberInt64 parses an exact signed 64-bit integer from a json.Number,
// accepting integral decimal and exponent spellings (such as 12.0 or 1.2e1) while
// rejecting non-zero fractional parts and 64-bit overflow.
func ParseJSONNumberInt64(n json.Number) (int64, error) {
	if i, err := n.Int64(); err == nil {
		return i, nil
	}
	canon, ok := NormalizeJSONIntegerString(n.String(), 20)
	if !ok {
		return 0, fmt.Errorf("invalid integer %q", n.String())
	}
	return strconv.ParseInt(canon, 10, 64)
}

func extractSchemaPropertyType(prop map[string]any) string {
	switch t := prop["type"].(type) {
	case string:
		return t
	case []any:
		for _, elem := range t {
			if s, ok := elem.(string); ok && s != "null" {
				return s
			}
		}
	case []string:
		for _, s := range t {
			if s != "null" {
				return s
			}
		}
	}
	return ""
}

func parseSchemaStringSlice(v any) ([]string, bool) {
	if v == nil {
		return nil, true
	}
	switch arr := v.(type) {
	case []string:
		out := make([]string, len(arr))
		copy(out, arr)
		return out, true
	case []any:
		out := make([]string, 0, len(arr))
		for _, elem := range arr {
			s, ok := elem.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		return nil, false
	}
}

func extractEnumStrings(v any) []string {
	strs, _ := extractEnumStringsAndRaw(v)
	return strs
}

func extractEnumStringsAndRaw(v any) ([]string, []any) {
	switch arr := v.(type) {
	case []string:
		out := make([]string, len(arr))
		copy(out, arr)
		raw := make([]any, len(arr))
		for i, s := range arr {
			raw[i] = s
		}
		return out, raw
	case []int:
		out := make([]string, len(arr))
		raw := make([]any, len(arr))
		for i, n := range arr {
			out[i] = strconv.Itoa(n)
			raw[i] = n
		}
		return out, raw
	case []int64:
		out := make([]string, len(arr))
		raw := make([]any, len(arr))
		for i, n := range arr {
			out[i] = strconv.FormatInt(n, 10)
			raw[i] = n
		}
		return out, raw
	case []float64:
		out := make([]string, 0, len(arr))
		raw := make([]any, 0, len(arr))
		for _, n := range arr {
			if math.IsNaN(n) || math.IsInf(n, 0) {
				continue
			}
			out = append(out, strconv.FormatFloat(n, 'f', -1, 64))
			raw = append(raw, n)
		}
		return out, raw
	case []bool:
		out := make([]string, len(arr))
		raw := make([]any, len(arr))
		for i, b := range arr {
			out[i] = strconv.FormatBool(b)
			raw[i] = b
		}
		return out, raw
	case []any:
		out := make([]string, 0, len(arr))
		raw := make([]any, 0, len(arr))
		for _, elem := range arr {
			if elem == nil {
				continue
			}
			out = append(out, formatScalarDefault(elem))
			raw = append(raw, elem)
		}
		return out, raw
	default:
		return nil, nil
	}
}

func inferItemsEnumType(raw []any) string {
	if len(raw) == 0 {
		return ""
	}
	var seenString, seenBool, seenInt, seenFloat bool
	for _, elem := range raw {
		switch val := elem.(type) {
		case string:
			seenString = true
		case bool:
			seenBool = true
		case int, int64, int32, uint, uint64:
			seenInt = true
		case float32, float64:
			seenFloat = true
		case json.Number:
			s := val.String()
			if !strings.ContainsAny(s, ".eE") {
				if _, ok := NormalizeJSONIntegerString(s, 512); ok {
					seenInt = true
					continue
				}
			}
			if _, ok := schemaNumberToFloat64(val); ok {
				seenFloat = true
				continue
			}
			return ""
		default:
			return ""
		}
	}
	seenNum := seenInt || seenFloat
	categories := 0
	if seenString {
		categories++
	}
	if seenBool {
		categories++
	}
	if seenNum {
		categories++
	}
	if categories != 1 {
		return ""
	}
	switch {
	case seenString:
		return "string"
	case seenBool:
		return "boolean"
	case seenInt && !seenFloat:
		return "integer"
	default:
		return "number"
	}
}

func schemaNumberToFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case float32:
		f := float64(n)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func parseFormNonNegativeInt(field string, v any) (int, error) {
	switch n := v.(type) {
	case int:
		if n < 0 {
			return 0, fmt.Errorf("display schema: %q must be >= 0 (got %d)", field, n)
		}
		return n, nil
	case int64:
		if n < 0 || n > math.MaxInt32 {
			return 0, fmt.Errorf("display schema: %q must be >= 0 (got %d)", field, n)
		}
		return int(int32(n)), nil
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || math.Trunc(n) != n {
			return 0, fmt.Errorf("display schema: %q must be a non-negative integer (got %v)", field, n)
		}
		if n > float64(math.MaxInt32) {
			return 0, fmt.Errorf("display schema: %q exceeds maximum integer", field)
		}
		return int(int32(n)), nil
	case json.Number:
		canon, ok := NormalizeJSONIntegerString(n.String(), 20)
		if !ok {
			return 0, fmt.Errorf("display schema: %q must be a non-negative integer (got %q)", field, n.String())
		}
		parsed32, err := strconv.ParseInt(canon, 10, 32)
		if err != nil || parsed32 < 0 {
			return 0, fmt.Errorf("display schema: %q must be a non-negative integer (got %q)", field, n.String())
		}
		return int(int32(parsed32)), nil
	default:
		return 0, fmt.Errorf("display schema: %q must be a non-negative integer, got %T", field, v)
	}
}

// FormCommandArg represents one resolved field ready for CLI command formatting.
type FormCommandArg struct {
	Name       string
	Type       string
	Value      any
	IsSecret   bool
	Structured bool
}

// DetectShellDialect inspects the current OS and shell environment variables
// to infer whether generated commands should target POSIX shells or PowerShell.
func DetectShellDialect() ShellDialect {
	return detectShellDialectFromEnv(
		runtime.GOOS,
		os.Getenv("MSYSTEM"),
		os.Getenv("PSModulePath"),
		os.Getenv("SHELL"),
	)
}

func detectShellDialectFromEnv(goos, msystem, psModulePath, shell string) ShellDialect {
	// MSYS2 / Git Bash environments on Windows set MSYSTEM and expect POSIX quoting.
	if strings.TrimSpace(msystem) != "" {
		return ShellDialectPOSIX
	}
	if strings.TrimSpace(psModulePath) != "" || goos == "windows" {
		return ShellDialectPowerShell
	}
	if isPowerShellBinaryPath(shell) {
		return ShellDialectPowerShell
	}
	return ShellDialectPOSIX
}

func isPowerShellBinaryPath(shell string) bool {
	trimmed := strings.TrimSpace(shell)
	if trimmed == "" {
		return false
	}
	norm := strings.ReplaceAll(trimmed, `\`, "/")
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(norm)), ".exe")
	return base == "pwsh" || base == "powershell"
}

// ResolveShellDialect resolves dialect into a concrete shell dialect
// (ShellDialectPOSIX or ShellDialectPowerShell), auto-detecting when empty or
// ShellDialectAuto.
func ResolveShellDialect(dialect ShellDialect) ShellDialect {
	switch dialect {
	case ShellDialectPOSIX:
		return ShellDialectPOSIX
	case ShellDialectPowerShell:
		return ShellDialectPowerShell
	case "", ShellDialectAuto:
		return DetectShellDialect()
	default:
		return DetectShellDialect()
	}
}

var psSingleQuoteEscaper = strings.NewReplacer(
	"'", "''",
	"\u2018", "\u2018\u2018",
	"\u2019", "\u2019\u2019",
	"\u201a", "\u201a\u201a",
	"\u201b", "\u201b\u201b",
)

// ShellQuote quotes s for safe literal interpolation in the target shell
// dialect. Values containing spaces or single quotes without double-quote
// metacharacters (", smart double quotes, $, `, \, !, %) are wrapped in double
// quotes so they parse identically in Bash, Zsh, and PowerShell; other
// non-bareword values use dialect-specific single-quote escaping.
//
// For ShellDialectPowerShell, quoting targets PowerShell 7.3+ with Standard
// $PSNativeCommandArgumentPassing (and PowerShell cmdlets/functions); Windows
// PowerShell 5.1 and Legacy native-argument mode strip embedded double quotes
// when passing arguments to external native executables.
func ShellQuote(s string, dialect ShellDialect) string {
	s = StripControlRunes(s)
	if s == "" {
		return "''"
	}
	if s == MaskedSecretPlaceholder {
		return "'" + MaskedSecretPlaceholder + "'"
	}
	resolved := ResolveShellDialect(dialect)
	// PowerShell treats a leading '@' as splatting and ',' as an array operator,
	// so only barewords safe in the resolved dialect remain unquoted.
	if s[0] != '@' && isSafeShellBareword(s, resolved) {
		return s
	}
	// PowerShell also recognizes Unicode smart double quotes (U+201C..U+201E) as
	// double-quoted string delimiters, so exclude them from the "..." fast path.
	if !strings.ContainsAny(s, "\"\u201c\u201d\u201e$`\\!%") {
		return `"` + strings.ReplaceAll(s, `"`, "") + `"`
	}
	if resolved == ShellDialectPowerShell {
		// PowerShell treats U+0027 and U+2018..U+201B identically as single-quote
		// delimiters; double every delimiter so none closes the literal early.
		return "'" + psSingleQuoteEscaper.Replace(s) + "'"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func isSafeShellBareword(s string, resolvedDialect ShellDialect) bool {
	if resolvedDialect == ShellDialectPowerShell && strings.ContainsRune(s, ',') {
		return false
	}
	return isSafePOSIXBareword(s)
}

// POSIXShellQuote quotes s for safe literal interpolation in a POSIX shell.
// Barewords containing only safe characters [a-zA-Z0-9_./:@+,-] are returned
// unquoted; all other strings (including empty strings and wildcards like
// MaskedSecretPlaceholder) are wrapped in single quotes with embedded single
// quotes escaped as '\”.
func POSIXShellQuote(s string) string {
	s = StripControlRunes(s)
	if s == "" {
		return "''"
	}
	if isSafePOSIXBareword(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func isSafePOSIXBareword(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if isAlphaNum {
			continue
		}
		switch c {
		case '_', '-', '.', '/', ':', '@', '+', ',':
			continue
		default:
			return false
		}
	}
	return true
}

func isSafePOSIXKey(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '_' && c != '-' && c != '.' {
			return false
		}
	}
	return true
}

// BuildFormCommand formats resolved FormCommandArg entries into a shell-safe
// command string according to FormDisplayConfig (argStyle, shellDialect, commandPrefix).
// Sensitive fields (IsSecret == true) are always masked with MaskedSecretPlaceholder,
// and C0/C1 control characters are stripped so untrusted schemas cannot inject
// newlines or terminal escape sequences into clipboard copies or stdout.
func BuildFormCommand(cfg *FormDisplayConfig, args []FormCommandArg) string {
	return BuildFormCommandWithDialect(cfg, args, cfg.EffectiveShellDialect())
}

// BuildFormCommandWithDialect formats resolved FormCommandArg entries using the
// specified shell quoting dialect (auto-detecting when dialect is empty or
// ShellDialectAuto).
func BuildFormCommandWithDialect(cfg *FormDisplayConfig, args []FormCommandArg, dialect ShellDialect) string {
	style := cfg.EffectiveArgStyle()
	if dialect == "" {
		dialect = cfg.EffectiveShellDialect()
	}
	resolvedDialect := ResolveShellDialect(dialect)

	prefix := ""
	if cfg != nil {
		rawPrefix := cfg.CommandPrefix
		if cfg.commandPrefixTemplate != "" {
			rawPrefix = cfg.commandPrefixTemplate
		}
		if strings.Contains(rawPrefix, "{target}") && cfg.Target != "" {
			rawPrefix = strings.ReplaceAll(rawPrefix, "{target}", ShellQuote(cfg.Target, resolvedDialect))
		}
		prefix = strings.TrimSpace(StripControlRunes(rawPrefix))
	}

	if style == FormArgStyleJSON {
		jsonStr := marshalOrderedFormJSON(args)
		if prefix == "" {
			return jsonStr
		}
		return prefix + " " + ShellQuote(jsonStr, resolvedDialect)
	}

	var tokens []string
	if prefix != "" {
		tokens = append(tokens, prefix)
	}

	for _, arg := range args {
		cleanName := StripControlRunes(arg.Name)
		if cleanName == "" {
			continue
		}
		switch style {
		case FormArgStylePositionalKV:
			valStr := StripControlRunes(formatFormArgString(arg))
			quotedVal := ShellQuote(valStr, resolvedDialect)
			// PowerShell does not concatenate mid-token quotes on unquoted positional arguments
			// (such as key="a b"), so quote the full key=value token unless valStr is a bareword or masked secret.
			if isSafePOSIXKey(cleanName) && (resolvedDialect != ShellDialectPowerShell || arg.IsSecret || quotedVal == valStr) {
				tokens = append(tokens, cleanName+"="+quotedVal)
			} else {
				tokens = append(tokens, ShellQuote(cleanName+"="+valStr, resolvedDialect))
			}

		case FormArgStyleFlags:
			fallthrough
		default:
			if arg.Type == "boolean" && !arg.IsSecret {
				b, _ := arg.Value.(bool)
				if b {
					rawFlag := "--" + cleanName
					if isSafePOSIXKey(cleanName) {
						tokens = append(tokens, rawFlag)
					} else {
						tokens = append(tokens, ShellQuote(rawFlag, resolvedDialect))
					}
				} else {
					rawFlag := "--" + cleanName + "=false"
					if isSafePOSIXKey(cleanName) {
						tokens = append(tokens, rawFlag)
					} else {
						tokens = append(tokens, ShellQuote(rawFlag, resolvedDialect))
					}
				}
				continue
			}

			valStr := StripControlRunes(formatFormArgString(arg))
			if strings.HasPrefix(valStr, "-") {
				quotedVal := ShellQuote(valStr, resolvedDialect)
				if isSafePOSIXKey(cleanName) && (resolvedDialect != ShellDialectPowerShell || arg.IsSecret || quotedVal == valStr) {
					tokens = append(tokens, "--"+cleanName+"="+quotedVal)
				} else {
					tokens = append(tokens, ShellQuote("--"+cleanName+"="+valStr, resolvedDialect))
				}
				continue
			}

			if isSafePOSIXKey(cleanName) {
				tokens = append(tokens, "--"+cleanName, ShellQuote(valStr, resolvedDialect))
			} else {
				tokens = append(tokens, ShellQuote("--"+cleanName, resolvedDialect), ShellQuote(valStr, resolvedDialect))
			}
		}
	}

	return strings.Join(tokens, " ")
}

func formatFormArgString(arg FormCommandArg) string {
	if arg.IsSecret {
		return MaskedSecretPlaceholder
	}
	if _, isRawStr := arg.Value.(string); arg.Structured && arg.Value != nil && !isRawStr {
		if encoded, ok := encodeJSONToken(sanitizeJSONValue(arg.Value)); ok {
			return string(encoded)
		}
	}
	switch v := arg.Value.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 64)
	case json.Number:
		return v.String()
	case []string:
		cleaned := make([]string, 0, len(v))
		for _, elem := range v {
			cleaned = append(cleaned, StripControlRunes(elem))
		}
		return strings.Join(cleaned, ",")
	case []int:
		parts := make([]string, len(v))
		for i, elem := range v {
			parts[i] = strconv.Itoa(elem)
		}
		return strings.Join(parts, ",")
	case []int64:
		parts := make([]string, len(v))
		for i, elem := range v {
			parts[i] = strconv.FormatInt(elem, 10)
		}
		return strings.Join(parts, ",")
	case []float64:
		parts := make([]string, len(v))
		for i, elem := range v {
			parts[i] = strconv.FormatFloat(elem, 'f', -1, 64)
		}
		return strings.Join(parts, ",")
	case []bool:
		parts := make([]string, len(v))
		for i, elem := range v {
			parts[i] = strconv.FormatBool(elem)
		}
		return strings.Join(parts, ",")
	case []any:
		if sliceContainsStructuredElements(v) {
			if encoded, ok := encodeJSONToken(sanitizeJSONValue(v)); ok {
				return string(encoded)
			}
		}
		parts := make([]string, 0, len(v))
		for _, elem := range v {
			parts = append(parts, StripControlRunes(formatScalarDefault(elem)))
		}
		return strings.Join(parts, ",")
	case map[string]any:
		if encoded, ok := encodeJSONToken(sanitizeJSONValue(v)); ok {
			return string(encoded)
		}
		return fmt.Sprintf("%v", v)
	default:
		if v == nil {
			return ""
		}
		rv := reflect.ValueOf(v)
		for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
			if rv.IsNil() {
				return ""
			}
			rv = rv.Elem()
		}
		if rv.Kind() == reflect.Map || (rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() != reflect.Uint8) || rv.Kind() == reflect.Array {
			if encoded, ok := encodeJSONToken(sanitizeJSONValue(v)); ok {
				return string(encoded)
			}
		}
		return fmt.Sprintf("%v", v)
	}
}

func sanitizeJSONValue(v any) any {
	switch val := v.(type) {
	case string:
		return StripControlRunes(val)
	case []string:
		out := make([]string, 0, len(val))
		for _, s := range val {
			out = append(out, StripControlRunes(s))
		}
		return out
	case []any:
		out := make([]any, 0, len(val))
		for _, elem := range val {
			out = append(out, sanitizeJSONValue(elem))
		}
		return out
	case map[string]any:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]any, len(val))
		for _, k := range keys {
			out[StripControlRunes(k)] = sanitizeJSONValue(val[k])
		}
		return out
	default:
		if v == nil {
			return nil
		}
		rv := reflect.ValueOf(v)
		for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
			if rv.IsNil() {
				return nil
			}
			rv = rv.Elem()
		}
		switch rv.Kind() { //nolint:exhaustive // scalars return unchanged
		case reflect.Map:
			if rv.Type().Key().Kind() == reflect.String {
				keys := make([]string, 0, rv.Len())
				rawMap := make(map[string]any, rv.Len())
				iter := rv.MapRange()
				for iter.Next() {
					k := iter.Key().String()
					keys = append(keys, k)
					rawMap[k] = iter.Value().Interface()
				}
				sort.Strings(keys)
				out := make(map[string]any, len(keys))
				for _, k := range keys {
					out[StripControlRunes(k)] = sanitizeJSONValue(rawMap[k])
				}
				return out
			}
		case reflect.Slice, reflect.Array:
			if rv.Type().Elem().Kind() != reflect.Uint8 {
				out := make([]any, rv.Len())
				for i := range rv.Len() {
					out[i] = sanitizeJSONValue(rv.Index(i).Interface())
				}
				return out
			}
		}
		return v
	}
}

func encodeJSONToken(v any) ([]byte, bool) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, false
	}
	return bytes.TrimSuffix(b.Bytes(), []byte{'\n'}), true
}

func marshalOrderedFormJSON(args []FormCommandArg) string {
	var buf bytes.Buffer
	buf.WriteByte('{')
	written := 0
	for _, arg := range args {
		cleanKey := StripControlRunes(arg.Name)
		if cleanKey == "" {
			continue
		}
		keyBytes, ok := encodeJSONToken(cleanKey)
		if !ok {
			continue
		}
		if written > 0 {
			buf.WriteByte(',')
		}
		buf.Write(keyBytes)
		buf.WriteByte(':')
		var val any = MaskedSecretPlaceholder
		if !arg.IsSecret {
			val = sanitizeJSONValue(arg.Value)
		}
		valBytes, ok := encodeJSONToken(val)
		if !ok {
			valBytes = []byte("null")
		}
		buf.Write(valBytes)
		written++
	}
	buf.WriteByte('}')
	return buf.String()
}
