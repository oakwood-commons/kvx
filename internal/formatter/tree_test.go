package formatter

import (
	"net"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFormatAsTree_SimpleMap(t *testing.T) {
	data := map[string]interface{}{
		"name":   "alice",
		"active": true,
		"count":  float64(42),
	}

	result := FormatAsTree(data, TreeOptions{})

	// Check root marker
	if !strings.HasPrefix(result, ".") {
		t.Error("expected tree to start with root marker '.'")
	}

	// Check key-value pairs
	if !strings.Contains(result, "name: alice") {
		t.Errorf("expected 'name: alice' in output, got:\n%s", result)
	}
	if !strings.Contains(result, "active: true") {
		t.Errorf("expected 'active: true' in output, got:\n%s", result)
	}
	if !strings.Contains(result, "count: 42") {
		t.Errorf("expected 'count: 42' in output, got:\n%s", result)
	}
}

func TestFormatAsTree_NestedMap(t *testing.T) {
	data := map[string]interface{}{
		"server": map[string]interface{}{
			"host": "localhost",
			"port": float64(8080),
		},
	}

	result := FormatAsTree(data, TreeOptions{})

	// Check branch structure
	if !strings.Contains(result, "server") {
		t.Errorf("expected 'server' branch, got:\n%s", result)
	}
	if !strings.Contains(result, "host: localhost") {
		t.Errorf("expected 'host: localhost' in output, got:\n%s", result)
	}
	if !strings.Contains(result, "port: 8080") {
		t.Errorf("expected 'port: 8080' in output, got:\n%s", result)
	}
}

func TestFormatAsTree_ArrayOfObjects(t *testing.T) {
	data := map[string]interface{}{
		"items": []interface{}{
			map[string]interface{}{"name": "item1"},
			map[string]interface{}{"name": "item2"},
		},
	}

	result := FormatAsTree(data, TreeOptions{ArrayStyle: "index"})

	// Check indexed array entries
	if !strings.Contains(result, "[0]") {
		t.Errorf("expected '[0]' index, got:\n%s", result)
	}
	if !strings.Contains(result, "[1]") {
		t.Errorf("expected '[1]' index, got:\n%s", result)
	}
	if !strings.Contains(result, "name: item1") {
		t.Errorf("expected 'name: item1', got:\n%s", result)
	}
	if !strings.Contains(result, "name: item2") {
		t.Errorf("expected 'name: item2', got:\n%s", result)
	}
}

func TestFormatAsTree_ScalarArrayInline(t *testing.T) {
	data := map[string]interface{}{
		"tags": []interface{}{"a", "b", "c"},
	}

	result := FormatAsTree(data, TreeOptions{})

	// Short scalar arrays should be inline
	if !strings.Contains(result, "tags: [a, b, c]") {
		t.Errorf("expected inline array 'tags: [a, b, c]', got:\n%s", result)
	}
}

func TestFormatAsTree_ScalarArraySummary(t *testing.T) {
	data := map[string]interface{}{
		"numbers": []interface{}{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
	}

	result := FormatAsTree(data, TreeOptions{})

	// Long scalar arrays should be summarized
	if !strings.Contains(result, "numbers: [10 items]") {
		t.Errorf("expected summary 'numbers: [10 items]', got:\n%s", result)
	}
}

func TestFormatAsTree_ScalarArrayExpand(t *testing.T) {
	data := map[string]interface{}{
		"numbers": []interface{}{1, 2, 3, 4, 5},
	}

	result := FormatAsTree(data, TreeOptions{ExpandArrays: true, ArrayStyle: "index"})

	// With ExpandArrays, should show indexed entries
	if !strings.Contains(result, "[0]") {
		t.Errorf("expected '[0]' when expanding arrays, got:\n%s", result)
	}
	if !strings.Contains(result, "[4]") {
		t.Errorf("expected '[4]' when expanding arrays, got:\n%s", result)
	}
}

func TestFormatAsTree_NoValues(t *testing.T) {
	data := map[string]interface{}{
		"name": "alice",
		"age":  float64(30),
	}

	result := FormatAsTree(data, TreeOptions{NoValues: true})

	// Should show keys only, no values
	if strings.Contains(result, "alice") {
		t.Errorf("should not contain value 'alice' with NoValues, got:\n%s", result)
	}
	if strings.Contains(result, "30") {
		t.Errorf("should not contain value '30' with NoValues, got:\n%s", result)
	}
	// But should still have the key names
	if !strings.Contains(result, "name") {
		t.Errorf("expected key 'name', got:\n%s", result)
	}
	if !strings.Contains(result, "age") {
		t.Errorf("expected key 'age', got:\n%s", result)
	}
}

func TestFormatAsTree_MaxDepth(t *testing.T) {
	data := map[string]interface{}{
		"level1": map[string]interface{}{
			"level2": map[string]interface{}{
				"level3": "deep",
			},
		},
	}

	result := FormatAsTree(data, TreeOptions{MaxDepth: 2})

	// At depth 2, should show level1 and level2, but truncate level3's value
	if !strings.Contains(result, "level1") {
		t.Errorf("expected 'level1', got:\n%s", result)
	}
	if !strings.Contains(result, "level2") {
		t.Errorf("expected 'level2', got:\n%s", result)
	}
	// Should truncate at level3 with "..."
	if !strings.Contains(result, "...") {
		t.Errorf("expected truncation '...' at max depth, got:\n%s", result)
	}
	// Should not fully show level3's value "deep"
	if strings.Contains(result, "deep") {
		t.Errorf("should not contain 'deep' at max depth 2, got:\n%s", result)
	}
}

func TestFormatAsTree_EmptyMap(t *testing.T) {
	data := map[string]interface{}{
		"empty": map[string]interface{}{},
	}

	result := FormatAsTree(data, TreeOptions{})

	if !strings.Contains(result, "empty: {}") {
		t.Errorf("expected 'empty: {}', got:\n%s", result)
	}
}

func TestFormatAsTree_EmptyArray(t *testing.T) {
	data := map[string]interface{}{
		"empty": []interface{}{},
	}

	result := FormatAsTree(data, TreeOptions{})

	if !strings.Contains(result, "empty: []") {
		t.Errorf("expected 'empty: []', got:\n%s", result)
	}
}

func TestFormatAsTree_NullValue(t *testing.T) {
	data := map[string]interface{}{
		"value": nil,
	}

	result := FormatAsTree(data, TreeOptions{})

	if !strings.Contains(result, "value: null") {
		t.Errorf("expected 'value: null', got:\n%s", result)
	}
}

func TestFormatAsTree_LongStringTruncation(t *testing.T) {
	data := map[string]interface{}{
		"description": "This is a very long description that should be truncated for display",
	}

	result := FormatAsTree(data, TreeOptions{MaxStringLen: 30})

	// Should be truncated with ellipsis
	if !strings.Contains(result, "...") {
		t.Errorf("expected truncated string with '...', got:\n%s", result)
	}
	// Should not contain the full string
	if strings.Contains(result, "truncated for display") {
		t.Errorf("should have truncated the string, got:\n%s", result)
	}
}

func TestFormatAsTree_BoxDrawingChars(t *testing.T) {
	data := map[string]interface{}{
		"a": "1",
		"b": "2",
	}

	result := FormatAsTree(data, TreeOptions{})

	// Check for tree drawing characters
	if !strings.Contains(result, "├") && !strings.Contains(result, "└") {
		t.Errorf("expected tree box-drawing characters, got:\n%s", result)
	}
	if !strings.Contains(result, "──") {
		t.Errorf("expected horizontal line characters, got:\n%s", result)
	}
}

func TestFormatAsTree_ArrayStyleNone(t *testing.T) {
	// When array-style is "none", empty keys should show value-only or "(item)" labels
	t.Run("scalar array", func(t *testing.T) {
		data := map[string]interface{}{
			"tags": []interface{}{"a", "b", "c"},
		}
		result := FormatAsTree(data, TreeOptions{ExpandArrays: true, ArrayStyle: "none"})

		// Should show just the values, not ": a" or empty nodes
		if !strings.Contains(result, "a") {
			t.Errorf("expected value 'a' in output, got:\n%s", result)
		}
		if !strings.Contains(result, "b") {
			t.Errorf("expected value 'b' in output, got:\n%s", result)
		}
		if !strings.Contains(result, "c") {
			t.Errorf("expected value 'c' in output, got:\n%s", result)
		}
		if strings.Contains(result, ": a") {
			t.Errorf("expected no colon before value, got:\n%s", result)
		}
	})

	t.Run("object array", func(t *testing.T) {
		data := map[string]interface{}{
			"items": []interface{}{
				map[string]interface{}{"name": "foo"},
			},
		}
		result := FormatAsTree(data, TreeOptions{ExpandArrays: true, ArrayStyle: "none"})

		// Object array elements should show "(item)" placeholder
		if !strings.Contains(result, "(item)") {
			t.Errorf("expected '(item)' placeholder in output, got:\n%s", result)
		}
		if !strings.Contains(result, "name: foo") {
			t.Errorf("expected 'name: foo' in output, got:\n%s", result)
		}
	})
}

func TestValidateArrayStyle(t *testing.T) {
	// Valid styles
	for _, style := range []string{"index", "numbered", "bullet", "none", ""} {
		if err := ValidateArrayStyle(style); err != nil {
			t.Errorf("ValidateArrayStyle(%q) should be valid, got %v", style, err)
		}
	}
	// Invalid styles
	for _, style := range []string{"invalid", "fancy", "roman"} {
		if err := ValidateArrayStyle(style); err == nil {
			t.Errorf("ValidateArrayStyle(%q) should be invalid", style)
		}
	}
}

func TestFormatScalarValue_NoTruncation(t *testing.T) {
	opts := TreeOptions{MaxStringLen: 0}
	result := formatScalarValue("hello world", opts)
	if result != "hello world" {
		t.Fatalf("expected 'hello world', got %q", result)
	}
}

func TestFormatScalarValue_Truncation(t *testing.T) {
	opts := TreeOptions{MaxStringLen: 10}
	result := formatScalarValue("a very long string", opts)
	if len(result) > 10 {
		t.Fatalf("expected max length 10, got %d: %q", len(result), result)
	}
	if !strings.HasSuffix(result, "...") {
		t.Fatalf("expected trailing '...', got %q", result)
	}
}

func TestFormatScalarValue_ShortMaxLen(t *testing.T) {
	opts := TreeOptions{MaxStringLen: 3}
	result := formatScalarValue("hello", opts)
	if result != "..." {
		t.Fatalf("expected '...', got %q", result)
	}
}

func TestFormatScalarValue_NilValue(t *testing.T) {
	opts := TreeOptions{}
	result := formatScalarValue(nil, opts)
	if result != "null" {
		t.Fatalf("expected 'null', got %q", result)
	}
}

func TestFormatScalarValue_Boolean(t *testing.T) {
	opts := TreeOptions{}
	if formatScalarValue(true, opts) != "true" {
		t.Fatal("expected 'true'")
	}
	if formatScalarValue(false, opts) != "false" {
		t.Fatal("expected 'false'")
	}
}

func TestFormatScalarValue_Numbers(t *testing.T) {
	opts := TreeOptions{}
	if formatScalarValue(float64(42), opts) != "42" {
		t.Fatalf("expected '42', got %q", formatScalarValue(float64(42), opts))
	}
	if formatScalarValue(3.14, opts) != "3.14" {
		t.Fatalf("expected '3.14', got %q", formatScalarValue(3.14, opts))
	}
}

func TestFormatScalarValueWithKey_FieldHint(t *testing.T) {
	opts := TreeOptions{
		MaxStringLen: 20,
		FieldHints:   map[string]int{"name": 5},
	}
	result := formatScalarValueWithKey("name", "Alice Johnson", opts)
	if len(result) > 5 {
		t.Fatalf("expected max length 5, got %d: %q", len(result), result)
	}
}

func TestFormatAsTree_ScalarRoot(t *testing.T) {
	out := FormatAsTree("hello", TreeOptions{})
	assert.Contains(t, out, "hello")
}

func TestFormatAsTree_MaxDepthLimit(t *testing.T) {
	node := map[string]interface{}{
		"a": map[string]interface{}{
			"b": map[string]interface{}{
				"c": "deep",
			},
		},
	}
	out := FormatAsTree(node, TreeOptions{MaxDepth: 1})
	assert.Contains(t, out, "...")
}

func TestFormatAsTree_ExpandArrays(t *testing.T) {
	node := map[string]interface{}{
		"tags": []interface{}{"go", "rust"},
	}
	out := FormatAsTree(node, TreeOptions{ExpandArrays: true})
	assert.Contains(t, out, "go")
	assert.Contains(t, out, "rust")
}

func TestFormatArrayIndex_AllStyles(t *testing.T) {
	assert.Equal(t, "[0]", FormatArrayIndex(0, "index"))
	assert.Equal(t, "1", FormatArrayIndex(0, "numbered"))
	assert.Equal(t, "•", FormatArrayIndex(0, "bullet"))
	assert.Equal(t, "", FormatArrayIndex(0, "none"))
	assert.Equal(t, "[0]", FormatArrayIndex(0, ""))
}

func TestFormatAsTree_OmitEmptyAndTypedContainers(t *testing.T) {
	t.Run("OmitEmpty suppresses empty maps, arrays, nil, and blank strings while preserving false and zero", func(t *testing.T) {
		node := map[string]any{
			"apiServer": map[string]any{
				"audit": map[string]any{},
				"auth": map[string]any{
					"oidc":   map[string]any{},
					"issuer": "https://auth.example.com",
				},
			},
			"blank":   "",
			"nothing": nil,
			"empty":   []any{},
			"enabled": false,
			"retries": 0,
			"tags":    []string{"alpha", "", "beta"},
		}

		out := FormatAsTree(node, TreeOptions{OmitEmpty: true})
		assert.Contains(t, out, "apiServer")
		assert.Contains(t, out, "issuer: https://auth.example.com")
		assert.Contains(t, out, "enabled: false")
		assert.Contains(t, out, "retries: 0")
		assert.Contains(t, out, "tags: [alpha, beta]")
		assert.NotContains(t, out, "audit")
		assert.NotContains(t, out, "oidc")
		assert.NotContains(t, out, "blank")
		assert.NotContains(t, out, "nothing")
		assert.NotContains(t, out, "empty")
	})

	t.Run("typed Go maps and typed object slices render as tree branches", func(t *testing.T) {
		node := map[string]any{
			"endpoints": []map[string]string{
				{"host": "api.example.com", "protocol": "https"},
			},
			"labels": map[string]string{
				"env": "prod",
			},
		}

		out := FormatAsTree(node, TreeOptions{
			ArrayStyle:  "index",
			ColumnOrder: []string{"labels", "endpoints"},
		})
		assert.Contains(t, out, "[0]")
		assert.Contains(t, out, "host: api.example.com")
		assert.Contains(t, out, "env: prod")
		assert.NotContains(t, out, "map[")

		labelsIdx := strings.Index(out, "labels")
		endpointsIdx := strings.Index(out, "endpoints")
		assert.Greater(t, endpointsIdx, labelsIdx, "ColumnOrder places labels before endpoints")
	})

	t.Run("root short scalar slice renders indexed entries rather than empty tree", func(t *testing.T) {
		rootTyped := FormatAsTree([]string{"alpha", "beta"}, TreeOptions{})
		assert.Contains(t, rootTyped, "[0]: alpha")
		assert.Contains(t, rootTyped, "[1]: beta")

		rootUntyped := FormatAsTree([]any{"one", "two"}, TreeOptions{ArrayStyle: "numbered"})
		assert.Contains(t, rootUntyped, "1: one")
		assert.Contains(t, rootUntyped, "2: two")
	})

	t.Run("OmitEmpty preserves original array indices for complex and expanded arrays", func(t *testing.T) {
		node := map[string]any{
			"items": []any{
				nil,
				map[string]any{"name": "second"},
			},
			"expanded": []any{"", "kept"},
		}
		out := FormatAsTree(node, TreeOptions{
			OmitEmpty:    true,
			ArrayStyle:   "index",
			ExpandArrays: true,
		})
		assert.Contains(t, out, "[1]")
		assert.NotContains(t, out, "[0]")
		assert.Contains(t, out, "name: second")
		assert.Contains(t, out, "[1]: kept")
	})

	t.Run("OmitEmpty handles cyclic maps and slices without stack overflow and preserves shared DAG nodes", func(t *testing.T) {
		cyclicMap := map[string]any{}
		cyclicMap["self"] = cyclicMap
		assert.NotPanics(t, func() {
			out := FormatAsTree(cyclicMap, TreeOptions{MaxDepth: 1})
			assert.Contains(t, out, "self: [cycle]")

			emptyOut := FormatAsTree(cyclicMap, TreeOptions{MaxDepth: 1, OmitEmpty: true})
			assert.Equal(t, ".\n", emptyOut)
		})

		pureEmptyCycle := map[string]any{}
		pureEmptyCycle["self"] = pureEmptyCycle
		assert.NotPanics(t, func() {
			out := FormatAsTree(map[string]any{"cycle": pureEmptyCycle, "ok": "yes"}, TreeOptions{OmitEmpty: true})
			assert.Contains(t, out, "ok: yes")
			assert.NotContains(t, out, "cycle")
		})

		cyclicSlice := make([]any, 1)
		cyclicSlice[0] = cyclicSlice
		assert.NotPanics(t, func() {
			out := FormatAsTree(map[string]any{"arr": cyclicSlice, "ok": "yes"}, TreeOptions{OmitEmpty: true})
			assert.Contains(t, out, "ok: yes")
			assert.NotContains(t, out, "arr")
		})

		shared := map[string]any{"k": "v"}
		dagOut := FormatAsTree(map[string]any{"first": shared, "second": shared}, TreeOptions{OmitEmpty: true})
		assert.Equal(t, 2, strings.Count(dagOut, "k: v"))
	})

	t.Run("escapes terminal control sequences in keys, leaves, and inline arrays while preserving newlines", func(t *testing.T) {
		untrusted := map[string]any{
			"bad\x1b[2Jkey": "safe\x1b[31mred\x1b[0m\nsecond line\rcarriage",
			"inline":        []string{"ok", "inject\x07\x1b]0;pwn\x07"},
		}
		out := FormatAsTree(untrusted, TreeOptions{})
		assert.NotContains(t, out, "\x1b")
		assert.NotContains(t, out, "\x07")
		assert.NotContains(t, out, "\r")
		assert.Contains(t, out, `\x1b[2Jkey`)
		assert.Contains(t, out, `\x1b[31mred\x1b[0m`)
		assert.Contains(t, out, "second line\\rcarriage")
		assert.Contains(t, out, `\a\x1b]0;pwn\a`)
	})

	t.Run("container-backed Stringers such as net.IP render as scalar strings in trees", func(t *testing.T) {
		out := FormatAsTree(map[string]any{"ip": net.ParseIP("192.0.2.1")}, TreeOptions{})
		assert.Contains(t, out, "ip: 192.0.2.1")
		assert.NotContains(t, out, "[16 items]")
	})

	t.Run("active-cycle identity includes slice length and type and renders non-empty cycles safely", func(t *testing.T) {
		b := make([]any, 2)
		b[0] = b
		b[1] = "kept"

		out := FormatAsTree(map[string]any{"sliceView": b[:1]}, TreeOptions{
			OmitEmpty:  true,
			MaxDepth:   3,
			ArrayStyle: "index",
		})
		assert.Contains(t, out, "sliceView")
		assert.Contains(t, out, "[1]: kept")

		// Unbounded non-empty cycles render [cycle] markers instead of overflowing the stack.
		nonEmptyCycle := FormatAsTree(map[string]any{"arr": b}, TreeOptions{ArrayStyle: "index"})
		assert.Contains(t, nonEmptyCycle, "[0]: [cycle]")
		assert.Contains(t, nonEmptyCycle, "[1]: kept")
	})

	t.Run("scalar pointers and pointer-receiver Stringers dereference cleanly in nested maps and inline arrays", func(t *testing.T) {
		host := "db.internal"
		var nilStr *string
		parsedURL, _ := url.Parse("https://example.com/health")
		var nilURL *url.URL

		out := FormatAsTree(map[string]any{
			"nested": map[string]*string{
				"host":  &host,
				"empty": nilStr,
			},
			"inline":  []*string{&host, nilStr},
			"service": parsedURL,
			"nilURL":  nilURL,
		}, TreeOptions{})
		assert.Contains(t, out, "host: db.internal")
		assert.Contains(t, out, "empty: null")
		assert.Contains(t, out, "inline: [db.internal, null]")
		assert.Contains(t, out, "service: https://example.com/health")
		assert.Contains(t, out, "nilURL: null")
		assert.NotContains(t, out, "0x")
	})
}
