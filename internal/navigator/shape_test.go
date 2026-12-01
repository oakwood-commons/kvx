package navigator

import (
	"reflect"
	"testing"

	"github.com/oakwood-commons/kvx/internal/formatter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDetectShape(t *testing.T) {
	tests := []struct {
		name     string
		data     any
		wantKind ShapeKind
		wantLen  int
	}{
		{
			name:     "nil",
			data:     nil,
			wantKind: ShapeScalar,
			wantLen:  0,
		},
		{
			name:     "string scalar",
			data:     "hello",
			wantKind: ShapeScalar,
			wantLen:  0,
		},
		{
			name:     "int scalar",
			data:     42,
			wantKind: ShapeScalar,
			wantLen:  0,
		},
		{
			name:     "empty map",
			data:     map[string]any{},
			wantKind: ShapeMap,
			wantLen:  0,
		},
		{
			name:     "map with values",
			data:     map[string]any{"a": 1, "b": 2},
			wantKind: ShapeMap,
			wantLen:  2,
		},
		{
			name:     "empty array",
			data:     []any{},
			wantKind: ShapeArray,
			wantLen:  0,
		},
		{
			name:     "simple array",
			data:     []any{1, 2, 3},
			wantKind: ShapeArray,
			wantLen:  3,
		},
		{
			name: "homogeneous array of objects",
			data: []any{
				map[string]any{"name": "Alice", "age": 30},
				map[string]any{"name": "Bob", "age": 25},
			},
			wantKind: ShapeHomogeneousArray,
			wantLen:  2,
		},
		{
			name: "heterogeneous array - different keys",
			data: []any{
				map[string]any{"name": "Alice"},
				map[string]any{"title": "Engineer"},
			},
			wantKind: ShapeArray,
			wantLen:  2,
		},
		{
			name: "mixed array - objects and scalars",
			data: []any{
				map[string]any{"name": "Alice"},
				"scalar",
			},
			wantKind: ShapeArray,
			wantLen:  2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shape := DetectShape(tt.data)
			assert.Equal(t, tt.wantKind, shape.Kind)
			assert.Equal(t, tt.wantLen, shape.Length)
		})
	}
}

func TestIsHomogeneousArray(t *testing.T) {
	tests := []struct {
		name       string
		data       any
		wantResult bool
		wantFields []string
	}{
		{
			name:       "nil",
			data:       nil,
			wantResult: false,
		},
		{
			name:       "not an array",
			data:       map[string]any{"a": 1},
			wantResult: false,
		},
		{
			name:       "empty array",
			data:       []any{},
			wantResult: false,
		},
		{
			name:       "array of scalars",
			data:       []any{1, 2, 3},
			wantResult: false,
		},
		{
			name: "single object",
			data: []any{
				map[string]any{"name": "Alice", "age": 30},
			},
			wantResult: true,
			wantFields: []string{"age", "name"},
		},
		{
			name: "homogeneous - same keys",
			data: []any{
				map[string]any{"id": 1, "name": "Alice"},
				map[string]any{"id": 2, "name": "Bob"},
				map[string]any{"id": 3, "name": "Charlie"},
			},
			wantResult: true,
			wantFields: []string{"id", "name"},
		},
		{
			name: "sparse - shared id with optional keys",
			data: []any{
				map[string]any{"id": 1, "name": "Alice"},
				map[string]any{"id": 2, "email": "bob@example.com"},
			},
			wantResult: true,
			wantFields: []string{"email", "id", "name"},
		},
		{
			name: "sparse - extra optional key in one row",
			data: []any{
				map[string]any{"id": 1, "name": "Alice"},
				map[string]any{"id": 2, "name": "Bob", "extra": true},
			},
			wantResult: true,
			wantFields: []string{"extra", "id", "name"},
		},
		{
			name: "sparse - empty map at index 0",
			data: []any{
				map[string]any{},
				map[string]any{"id": 1, "name": "Alice"},
				map[string]any{"id": 2},
			},
			wantResult: true,
			wantFields: []string{"id", "name"},
		},
		{
			name: "disjoint maps - zero shared keys",
			data: []any{
				map[string]any{"name": "Alice"},
				map[string]any{"title": "Engineer"},
			},
			wantResult: false,
		},
		{
			name: "all empty maps - empty key union",
			data: []any{
				map[string]any{},
				map[string]any{},
			},
			wantResult: false,
		},
		{
			name: "uses map[string]interface{} type",
			data: []interface{}{
				map[string]interface{}{"x": 1, "y": 2},
				map[string]interface{}{"x": 3, "y": 4},
			},
			wantResult: true,
			wantFields: []string{"x", "y"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, fields := IsHomogeneousArray(tt.data)
			assert.Equal(t, tt.wantResult, result)
			if tt.wantResult {
				assert.Equal(t, tt.wantFields, fields)
			}
		})
	}
}

func TestExtractColumnarData(t *testing.T) {
	t.Run("homogeneous array", func(t *testing.T) {
		data := []any{
			map[string]any{"name": "Alice", "age": 30},
			map[string]any{"name": "Bob", "age": 25},
		}

		columns, rows := ExtractColumnarData(data, nil)
		require.NotNil(t, columns)
		require.NotNil(t, rows)

		assert.Equal(t, []string{"age", "name"}, columns)
		assert.Len(t, rows, 2)
		// Values are stringified
		assert.Equal(t, "30", rows[0][0])
		assert.Equal(t, "Alice", rows[0][1])
		assert.Equal(t, "25", rows[1][0])
		assert.Equal(t, "Bob", rows[1][1])
	})

	t.Run("with custom field order", func(t *testing.T) {
		data := []any{
			map[string]any{"id": 1, "name": "Alice", "age": 30},
			map[string]any{"id": 2, "name": "Bob", "age": 25},
		}

		columns, rows := ExtractColumnarData(data, []string{"name", "id"})
		require.NotNil(t, columns)

		// Custom order with remaining fields appended
		assert.Equal(t, []string{"name", "id", "age"}, columns)
		assert.Equal(t, "Alice", rows[0][0])
		assert.Equal(t, "1", rows[0][1])
	})

	t.Run("non-homogeneous returns nil", func(t *testing.T) {
		data := []any{1, 2, 3}
		columns, rows := ExtractColumnarData(data, nil)
		assert.Nil(t, columns)
		assert.Nil(t, rows)
	})
}

func TestToStringKeyMap(t *testing.T) {
	tests := []struct {
		name   string
		input  any
		wantOk bool
	}{
		{"nil", nil, false},
		{"string", "hello", false},
		{"int", 42, false},
		{"map[string]any", map[string]any{"a": 1}, true},
		{"map[string]interface{}", map[string]interface{}{"a": 1}, true},
		{"slice", []any{1, 2}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ok := toStringKeyMap(tt.input)
			assert.Equal(t, tt.wantOk, ok)
		})
	}
}

func TestIsHomogeneousReflectArray(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		rv := reflect.ValueOf([]any{})
		ok, keys := isHomogeneousReflectArray(rv)
		assert.False(t, ok)
		assert.Nil(t, keys)
	})

	t.Run("homogeneous maps", func(t *testing.T) {
		data := []any{
			map[string]any{"a": 1, "b": 2},
			map[string]any{"a": 3, "b": 4},
		}
		rv := reflect.ValueOf(data)
		ok, keys := isHomogeneousReflectArray(rv)
		assert.True(t, ok)
		assert.Equal(t, []string{"a", "b"}, keys)
	})

	t.Run("heterogeneous maps", func(t *testing.T) {
		data := []any{
			map[string]any{"a": 1},
			map[string]any{"b": 2},
		}
		rv := reflect.ValueOf(data)
		ok, _ := isHomogeneousReflectArray(rv)
		assert.False(t, ok)
	})

	t.Run("non-map elements", func(t *testing.T) {
		data := []any{"a", "b"}
		rv := reflect.ValueOf(data)
		ok, keys := isHomogeneousReflectArray(rv)
		assert.False(t, ok)
		assert.Nil(t, keys)
	})

	t.Run("first element nil", func(t *testing.T) {
		data := []any{nil, map[string]any{"a": 1}}
		rv := reflect.ValueOf(data)
		ok, _ := isHomogeneousReflectArray(rv)
		assert.False(t, ok)
	})

	t.Run("typed slice with empty first element and sparse optional keys", func(t *testing.T) {
		data := []map[string]any{
			{},
			{"catalog": "official", "name": "http", "displayName": "HTTP Provider"},
			{"catalog": "official", "name": "exec"},
		}
		rv := reflect.ValueOf(data)
		ok, keys := isHomogeneousReflectArray(rv)
		assert.True(t, ok)
		assert.Equal(t, []string{"catalog", "displayName", "name"}, keys)
	})
}

func TestIsObjectArray(t *testing.T) {
	t.Run("disjoint maps return true with key union", func(t *testing.T) {
		data := []any{
			map[string]any{"a": 1},
			map[string]any{"b": 2},
		}
		ok, keys := IsObjectArray(data)
		assert.True(t, ok)
		assert.Equal(t, []string{"a", "b"}, keys)
	})

	t.Run("all empty maps return false", func(t *testing.T) {
		data := []any{map[string]any{}, map[string]any{}}
		ok, keys := IsObjectArray(data)
		assert.False(t, ok)
		assert.Nil(t, keys)
	})

	t.Run("nil and scalar slices return false", func(t *testing.T) {
		ok, _ := IsObjectArray(nil)
		assert.False(t, ok)
		ok, _ = IsObjectArray([]any{"a", "b"})
		assert.False(t, ok)
	})
}

func TestExtractColumnarDataWithOptions(t *testing.T) {
	t.Run("empty first row and sparse optional keys render empty strings", func(t *testing.T) {
		data := []any{
			map[string]any{},
			map[string]any{"name": "alpha", "displayName": "Alpha", "version": "1.0.0"},
			map[string]any{"name": "beta", "version": "2.0.0"},
		}
		cols, rows := ExtractColumnarDataWithOptions(data, false, nil, nil)
		require.Equal(t, []string{"displayName", "name", "version"}, cols)
		require.Equal(t, [][]string{
			{"", "", ""},
			{"Alpha", "alpha", "1.0.0"},
			{"", "beta", "2.0.0"},
		}, rows)
	})

	t.Run("orders by preferredOrder then hint priority then alphabetical", func(t *testing.T) {
		data := []any{
			map[string]any{"z_extra": "1", "a_extra": "2", "req": "r1", "opt": "o1", "first": "f1"},
			map[string]any{"req": "r2", "first": "f2"},
		}
		hints := map[string]formatter.ColumnHint{
			"req": {Priority: 15},
			"opt": {Priority: 5},
		}
		cols, rows := ExtractColumnarDataWithOptions(data, false, []string{"first"}, hints)
		require.Equal(t, []string{"first", "req", "opt", "a_extra", "z_extra"}, cols)
		require.Equal(t, [][]string{
			{"f1", "r1", "o1", "2", "1"},
			{"f2", "r2", "", "", ""},
		}, rows)
	})

	t.Run("disjoint maps rejected when allowDisjoint is false, extracted when true", func(t *testing.T) {
		data := []any{
			map[string]any{"alpha": "1"},
			map[string]any{"beta": "2"},
		}
		cols, rows := ExtractColumnarDataWithOptions(data, false, nil, nil)
		assert.Nil(t, cols)
		assert.Nil(t, rows)

		cols, rows = ExtractColumnarDataWithOptions(data, true, nil, nil)
		require.Equal(t, []string{"alpha", "beta"}, cols)
		require.Equal(t, [][]string{
			{"1", ""},
			{"", "2"},
		}, rows)
	})
}

func BenchmarkIsHomogeneousArray_Sparse(b *testing.B) {
	data := make([]any, 50)
	data[0] = map[string]any{}
	for i := 1; i < len(data); i++ {
		row := map[string]any{"id": i, "name": "item"}
		if i%2 == 0 {
			row["displayName"] = "Display Item"
		}
		if i%3 == 0 {
			row["tags"] = "core"
		}
		data[i] = row
	}
	b.ResetTimer()
	for range b.N {
		_, _ = IsHomogeneousArray(data)
	}
}

func BenchmarkExtractColumnarDataWithOptions(b *testing.B) {
	data := make([]any, 50)
	for i := range data {
		row := map[string]any{"id": i, "name": "item", "status": "ready"}
		if i%2 == 0 {
			row["description"] = "optional description"
		}
		data[i] = row
	}
	hints := map[string]formatter.ColumnHint{
		"name":   {Priority: 20},
		"status": {Priority: 15},
	}
	b.ResetTimer()
	for range b.N {
		_, _ = ExtractColumnarDataWithOptions(data, false, []string{"id"}, hints)
	}
}
