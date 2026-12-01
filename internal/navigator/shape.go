package navigator

import (
	"reflect"
	"sort"

	"github.com/oakwood-commons/kvx/internal/formatter"
)

// ShapeKind describes the general structure of data.
type ShapeKind string

const (
	ShapeScalar           ShapeKind = "scalar"
	ShapeMap              ShapeKind = "map"
	ShapeArray            ShapeKind = "array"
	ShapeHomogeneousArray ShapeKind = "homogeneous_array" // Array of objects with consistent/overlapping keys
)

// ShapeInfo describes the structure of data for rendering decisions.
type ShapeInfo struct {
	Kind   ShapeKind
	Fields []string // For homogeneous arrays: the union of field names (sorted)
	Length int      // For arrays: number of elements
}

// DetectShape analyzes data and returns its structural characteristics.
func DetectShape(data any) ShapeInfo {
	if data == nil {
		return ShapeInfo{Kind: ShapeScalar}
	}

	rv := reflect.ValueOf(data)
	switch rv.Kind() { //nolint:exhaustive // only map and slice are structurally relevant
	case reflect.Map:
		return ShapeInfo{Kind: ShapeMap, Length: rv.Len()}

	case reflect.Slice, reflect.Array:
		length := rv.Len()
		if length == 0 {
			return ShapeInfo{Kind: ShapeArray, Length: 0}
		}

		// Check if it's a homogeneous array of objects
		isHomogeneous, fields := IsHomogeneousArray(data)
		if isHomogeneous {
			return ShapeInfo{
				Kind:   ShapeHomogeneousArray,
				Fields: fields,
				Length: length,
			}
		}
		return ShapeInfo{Kind: ShapeArray, Length: length}

	default:
		return ShapeInfo{Kind: ShapeScalar}
	}
}

// IsHomogeneousArray checks if data is a non-empty array of string-keyed objects
// with a non-empty key union and at least one shared key across non-empty object
// rows. Returns true and the sorted union of field names if so.
func IsHomogeneousArray(data any) (bool, []string) {
	if data == nil {
		return false, nil
	}
	rv := reflect.ValueOf(data)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return false, nil
	}
	if rv.Len() == 0 {
		return false, nil
	}

	if arr, ok := data.([]any); ok {
		return isHomogeneousInterfaceArray(arr)
	}
	return isHomogeneousReflectArray(rv)
}

// IsObjectArray checks if data is a non-empty array where every element is a
// string-keyed map and the union of keys across elements is non-empty, even if
// non-empty rows share zero keys. Used when explicit columnar mode, schema,
// column hints, or column order is supplied.
func IsObjectArray(data any) (bool, []string) {
	if data == nil {
		return false, nil
	}
	rv := reflect.ValueOf(data)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return false, nil
	}
	if rv.Len() == 0 {
		return false, nil
	}

	if arr, ok := data.([]any); ok {
		allMaps, keys, _ := inspectInterfaceArray(arr)
		if !allMaps || len(keys) == 0 {
			return false, nil
		}
		return true, keys
	}
	allMaps, keys, _ := inspectReflectArray(rv)
	if !allMaps || len(keys) == 0 {
		return false, nil
	}
	return true, keys
}

func isHomogeneousInterfaceArray(arr []any) (bool, []string) {
	allMaps, keys, hasShared := inspectInterfaceArray(arr)
	if !allMaps || len(keys) == 0 || !hasShared {
		return false, nil
	}
	return true, keys
}

func isHomogeneousReflectArray(rv reflect.Value) (bool, []string) {
	allMaps, keys, hasShared := inspectReflectArray(rv)
	if !allMaps || len(keys) == 0 || !hasShared {
		return false, nil
	}
	return true, keys
}

func inspectInterfaceArray(arr []any) (allMaps bool, unionKeys []string, hasSharedKey bool) {
	if len(arr) == 0 {
		return false, nil, false
	}

	unionSet := make(map[string]struct{})
	var sharedSet map[string]struct{}
	nonEmptyCount := 0

	for _, elem := range arr {
		elemMap, ok := toStringKeyMap(elem)
		if !ok {
			return false, nil, false
		}
		for k := range elemMap {
			unionSet[k] = struct{}{}
		}
		if len(elemMap) > 0 {
			if nonEmptyCount == 0 {
				sharedSet = make(map[string]struct{}, len(elemMap))
				for k := range elemMap {
					sharedSet[k] = struct{}{}
				}
			} else {
				for k := range sharedSet {
					if _, exists := elemMap[k]; !exists {
						delete(sharedSet, k)
					}
				}
			}
			nonEmptyCount++
		}
	}

	if len(unionSet) == 0 {
		return false, nil, false
	}

	keys := make([]string, 0, len(unionSet))
	for k := range unionSet {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return true, keys, len(sharedSet) > 0
}

func inspectReflectArray(rv reflect.Value) (allMaps bool, unionKeys []string, hasSharedKey bool) {
	length := rv.Len()
	if length == 0 {
		return false, nil, false
	}

	unionSet := make(map[string]struct{})
	var sharedSet map[string]struct{}
	nonEmptyCount := 0

	for i := 0; i < length; i++ {
		elem := rv.Index(i)
		if !elem.IsValid() {
			return false, nil, false
		}
		elemMap, ok := toStringKeyMap(elem.Interface())
		if !ok {
			return false, nil, false
		}
		for k := range elemMap {
			unionSet[k] = struct{}{}
		}
		if len(elemMap) > 0 {
			if nonEmptyCount == 0 {
				sharedSet = make(map[string]struct{}, len(elemMap))
				for k := range elemMap {
					sharedSet[k] = struct{}{}
				}
			} else {
				for k := range sharedSet {
					if _, exists := elemMap[k]; !exists {
						delete(sharedSet, k)
					}
				}
			}
			nonEmptyCount++
		}
	}

	if len(unionSet) == 0 {
		return false, nil, false
	}

	keys := make([]string, 0, len(unionSet))
	for k := range unionSet {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return true, keys, len(sharedSet) > 0
}

// toStringKeyMap attempts to convert a value to a map with string keys.
func toStringKeyMap(v any) (map[string]any, bool) {
	if v == nil {
		return nil, false
	}

	if m, ok := v.(map[string]any); ok {
		return m, true
	}

	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Map {
		return nil, false
	}
	if rv.Type().Key().Kind() != reflect.String {
		return nil, false
	}

	result := make(map[string]any, rv.Len())
	for _, key := range rv.MapKeys() {
		result[key.String()] = rv.MapIndex(key).Interface()
	}
	return result, true
}

// ExtractColumnarData extracts data from an object array into columnar format.
// When fieldOrder is empty, the disjoint-bag guard requires at least one shared
// key across non-empty object rows. Missing optional keys render as "".
func ExtractColumnarData(data any, fieldOrder []string) ([]string, [][]string) {
	return ExtractColumnarDataWithOptions(data, len(fieldOrder) > 0, fieldOrder, nil)
}

// ExtractColumnarDataWithOptions extracts data from an object array into
// columnar format, ordering columns by fieldOrder first, then hint priority
// descending, then sorted remaining keys. When allowDisjoint is true, object
// arrays with non-empty key unions are extracted even when rows share zero keys.
func ExtractColumnarDataWithOptions(data any, allowDisjoint bool, fieldOrder []string, hints map[string]formatter.ColumnHint) ([]string, [][]string) {
	var (
		ok     bool
		fields []string
	)
	if allowDisjoint {
		ok, fields = IsObjectArray(data)
	} else {
		ok, fields = IsHomogeneousArray(data)
	}
	if !ok {
		return nil, nil
	}

	columns := formatter.OrderColumns(fields, fieldOrder, hints)
	if len(columns) == 0 {
		return nil, nil
	}

	rv := reflect.ValueOf(data)
	rows := make([][]string, 0, rv.Len())

	for i := 0; i < rv.Len(); i++ {
		elem := rv.Index(i).Interface()
		m, _ := toStringKeyMap(elem)

		row := make([]string, len(columns))
		for j, col := range columns {
			if val, exists := m[col]; exists {
				row[j] = stringify(val)
			}
		}
		rows = append(rows, row)
	}

	return columns, rows
}

// stringify converts a value to a display string using the formatter package.
func stringify(v any) string {
	return formatter.Stringify(v)
}
