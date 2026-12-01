package tui

import (
	"strings"
	"sync"
	"testing"

	"github.com/oakwood-commons/kvx/internal/formatter"
	"github.com/oakwood-commons/kvx/internal/ui"
	"github.com/oakwood-commons/kvx/pkg/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderDataPanel(t *testing.T) {
	node := map[string]any{
		"name": "kvx",
	}

	out := RenderDataPanel(node, PanelOptions{
		NoColor:       true,
		KeyColWidth:   10,
		ValueColWidth: 10,
	})

	if !strings.Contains(out, "KEY") {
		t.Fatalf("expected header KEY, got output: %q", out)
	}
	if !strings.Contains(out, "VALUE") {
		t.Fatalf("expected header VALUE, got output: %q", out)
	}
	if !strings.Contains(out, "name") {
		t.Fatalf("expected key name, got output: %q", out)
	}
	if !strings.Contains(out, "kvx") {
		t.Fatalf("expected value kvx, got output: %q", out)
	}
}

func TestRenderTable_ColumnarWithDisplayHints(t *testing.T) {
	// Array of homogeneous objects — triggers columnar rendering
	data := []any{
		map[string]any{"user_id": "u001", "full_name": "Alice", "internal_code": "X123", "score": 95},
		map[string]any{"user_id": "u002", "full_name": "Bob", "internal_code": "Y456", "score": 87},
	}

	hints := map[string]ColumnHint{
		"user_id":       {DisplayName: "ID"},
		"full_name":     {DisplayName: "Name"},
		"internal_code": {Hidden: true},
		"score":         {Align: "right"},
	}

	out := RenderTable(data, TableOptions{
		NoColor:      true,
		Width:        100,
		ColumnarMode: "always",
		ColumnHints:  hints,
	})

	t.Run("display names in header", func(t *testing.T) {
		if !strings.Contains(out, "ID") {
			t.Errorf("expected renamed header 'ID', got:\n%s", out)
		}
		if !strings.Contains(out, "Name") {
			t.Errorf("expected renamed header 'Name', got:\n%s", out)
		}
	})

	t.Run("hidden column excluded", func(t *testing.T) {
		if strings.Contains(out, "internal_code") || strings.Contains(out, "X123") || strings.Contains(out, "Y456") {
			t.Errorf("expected hidden column internal_code to be excluded, got:\n%s", out)
		}
	})

	t.Run("data values present", func(t *testing.T) {
		if !strings.Contains(out, "Alice") || !strings.Contains(out, "Bob") {
			t.Errorf("expected data values, got:\n%s", out)
		}
	})

	t.Run("right-aligned score", func(t *testing.T) {
		lines := strings.Split(out, "\n")
		found := false
		for _, line := range lines {
			if strings.Contains(line, "Bob") && strings.Contains(line, "87") {
				idx := strings.Index(line, "87")
				if idx > 0 && line[idx-1] == ' ' {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("expected right-aligned score column, got:\n%s", out)
		}
	})
}

func TestRenderTable_ColumnarMaxWidthWithDisplayName(t *testing.T) {
	data := []any{
		map[string]any{"name": "Very Long Name That Should Be Capped", "val": "ok"},
		map[string]any{"name": "Another Long Name Here Too", "val": "ok"},
	}

	hints := map[string]ColumnHint{
		"name": {DisplayName: "Full Name", MaxWidth: 10},
	}

	out := RenderTable(data, TableOptions{
		NoColor:      true,
		Width:        100,
		ColumnarMode: "always",
		ColumnHints:  hints,
	})

	// Header should use display name
	if !strings.Contains(out, "Full Name") {
		t.Errorf("expected 'Full Name' header, got:\n%s", out)
	}
	// Long values should be truncated by MaxWidth
	if strings.Contains(out, "Very Long Name That Should Be Capped") {
		t.Errorf("expected name to be capped by MaxWidth, got:\n%s", out)
	}
}

func TestRenderBorderedTable(t *testing.T) {
	node := map[string]any{"name": "test", "value": 42}
	out := RenderBorderedTable(node, BorderedTableOptions{
		Width:   80,
		NoColor: true,
	})
	if out == "" {
		t.Fatal("expected non-empty output")
	}
	if !strings.Contains(out, "name") {
		t.Errorf("expected key 'name' in output, got:\n%s", out)
	}
}

func TestRenderList(t *testing.T) {
	node := map[string]any{"name": "test", "items": []any{1, 2, 3}}
	out := RenderList(node, ListOptions{NoColor: true})
	if out == "" {
		t.Fatal("expected non-empty output")
	}
	if !strings.Contains(out, "name") {
		t.Errorf("expected 'name' in list output, got:\n%s", out)
	}
}

func TestRenderTree(t *testing.T) {
	node := map[string]any{"a": map[string]any{"b": 1}, "c": 2}
	out := RenderTree(node, TreeOptions{})
	if out == "" {
		t.Fatal("expected non-empty output")
	}
}

func TestRenderMermaid(t *testing.T) {
	node := map[string]any{"root": map[string]any{"child": "value"}}
	out := RenderMermaid(node, MermaidOptions{})
	if out == "" {
		t.Fatal("expected non-empty output")
	}
	if !strings.Contains(out, "graph") && !strings.Contains(out, "flowchart") {
		t.Errorf("expected mermaid diagram, got:\n%s", out)
	}
}

func TestRenderYAMLFormat(t *testing.T) {
	node := map[string]any{"key": "value"}
	out := Render(node, FormatYAML, TableOptions{})
	if !strings.Contains(out, "key") || !strings.Contains(out, "value") {
		t.Errorf("expected YAML output, got:\n%s", out)
	}
}

func TestRenderJSONFormat(t *testing.T) {
	node := map[string]any{"key": "value"}
	out := Render(node, FormatJSON, TableOptions{})
	if !strings.Contains(out, "\"key\"") || !strings.Contains(out, "\"value\"") {
		t.Errorf("expected JSON output, got:\n%s", out)
	}
}

func TestRenderTableFormat(t *testing.T) {
	node := map[string]any{"name": "test"}
	out := Render(node, FormatTable, TableOptions{NoColor: true, Width: 80})
	if !strings.Contains(out, "name") {
		t.Errorf("expected table output with 'name', got:\n%s", out)
	}
}

func TestRenderListFormat(t *testing.T) {
	node := []any{
		map[string]any{"id": 1, "name": "a"},
		map[string]any{"id": 2, "name": "b"},
	}
	out := Render(node, FormatList, TableOptions{NoColor: true})
	if !strings.Contains(out, "name") {
		t.Errorf("expected list output with 'name', got:\n%s", out)
	}
}

func TestRenderTreeFormat(t *testing.T) {
	node := map[string]any{"a": 1}
	out := Render(node, FormatTree, TableOptions{})
	if out == "" {
		t.Fatal("expected non-empty tree output")
	}
}

func TestRenderMermaidFormat(t *testing.T) {
	node := map[string]any{"a": 1}
	out := Render(node, FormatMermaid, TableOptions{})
	if out == "" {
		t.Fatal("expected non-empty mermaid output")
	}
}

func TestRenderDefaultFormat(t *testing.T) {
	node := map[string]any{"x": 1}
	out := Render(node, OutputFormat("unknown"), TableOptions{NoColor: true, Width: 80})
	if out == "" {
		t.Fatal("expected non-empty default output")
	}
}

func TestRenderTable_StandardTable(t *testing.T) {
	// Non-homogeneous data forces standard (non-columnar) rendering
	node := map[string]any{
		"name":   "test",
		"nested": map[string]any{"a": 1},
	}
	out := RenderTable(node, TableOptions{
		NoColor:      true,
		Width:        80,
		ColumnarMode: "never",
	})
	if !strings.Contains(out, "name") {
		t.Errorf("expected 'name' in output, got:\n%s", out)
	}
}

func TestRenderTable_Bordered(t *testing.T) {
	node := map[string]any{"name": "test"}
	out := RenderTable(node, TableOptions{
		Bordered: true,
		Width:    80,
		NoColor:  true,
	})
	if out == "" {
		t.Fatal("expected non-empty bordered output")
	}
}

func TestRenderTable_ScalarValue(t *testing.T) {
	out := RenderTable("just a string", TableOptions{
		NoColor: true,
		Width:   80,
	})
	if out == "" {
		t.Fatal("expected non-empty output for scalar")
	}
	if !strings.Contains(out, "just a string") {
		t.Errorf("expected scalar value in output, got:\n%s", out)
	}
}

func TestRenderTable_Array(t *testing.T) {
	node := []any{"alpha", "beta", "gamma"}
	out := RenderTable(node, TableOptions{
		NoColor: true,
		Width:   80,
	})
	if !strings.Contains(out, "alpha") {
		t.Errorf("expected 'alpha' in output, got:\n%s", out)
	}
}

func TestRenderTable_NestedMap(t *testing.T) {
	node := map[string]any{
		"user": map[string]any{
			"name": "test",
			"age":  42,
		},
	}
	out := RenderTable(node, TableOptions{
		NoColor:      true,
		Width:        80,
		ColumnarMode: "never",
	})
	if !strings.Contains(out, "user") {
		t.Errorf("expected 'user' in output, got:\n%s", out)
	}
}

func TestRenderTable_ArrayOfObjects_ColumnarAlways(t *testing.T) {
	node := []any{
		map[string]any{"id": 1, "name": "a"},
		map[string]any{"id": 2, "name": "b"},
	}
	out := RenderTable(node, TableOptions{
		NoColor:      true,
		Width:        80,
		ColumnarMode: "always",
	})
	if !strings.Contains(out, "a") || !strings.Contains(out, "b") {
		t.Errorf("expected data values in columnar output, got:\n%s", out)
	}
}

func TestRenderTable_WithColumnOrder(t *testing.T) {
	node := []any{
		map[string]any{"z": 1, "a": 2, "m": 3},
	}
	out := RenderTable(node, TableOptions{
		NoColor:      true,
		Width:        80,
		ColumnarMode: "always",
		ColumnOrder:  []string{"m", "a", "z"},
	})
	if out == "" {
		t.Fatal("expected non-empty output")
	}
}

func TestRenderTable_WithHiddenColumns(t *testing.T) {
	node := []any{
		map[string]any{"visible": "yes", "hidden": "no"},
	}
	out := RenderTable(node, TableOptions{
		NoColor:       true,
		Width:         80,
		ColumnarMode:  "always",
		HiddenColumns: []string{"hidden"},
	})
	if strings.Contains(out, "hidden") {
		t.Errorf("hidden column should not appear in output, got:\n%s", out)
	}
}

func TestRenderTable_EmptyMap(t *testing.T) {
	node := map[string]any{}
	out := RenderTable(node, TableOptions{
		NoColor: true,
		Width:   80,
	})
	assert.NotEmpty(t, out)
}

func TestRenderTable_NilNode(t *testing.T) {
	out := RenderTable(nil, TableOptions{
		NoColor: true,
		Width:   80,
	})
	assert.NotEmpty(t, out)
}

func TestRenderTable_IntegerValue(t *testing.T) {
	out := RenderTable(42, TableOptions{
		NoColor: true,
		Width:   80,
	})
	assert.Contains(t, out, "42")
}

func TestRenderTable_ArrayOfMixed(t *testing.T) {
	node := []any{
		map[string]any{"name": "a"},
		"scalar",
		42,
	}
	out := RenderTable(node, TableOptions{
		NoColor:      true,
		Width:        80,
		ColumnarMode: "never",
	})
	assert.NotEmpty(t, out)
}

func TestRenderBorderedTable_WithAppNameAndPath(t *testing.T) {
	node := map[string]any{"key": "value"}
	out := RenderBorderedTable(node, BorderedTableOptions{
		AppName: "myapp",
		Path:    "root.items",
		Width:   80,
		NoColor: true,
	})
	assert.Contains(t, out, "myapp")
}

func TestRenderTable_ColumnarBordered(t *testing.T) {
	node := []any{
		map[string]any{"id": 1, "name": "x"},
		map[string]any{"id": 2, "name": "y"},
	}
	out := RenderTable(node, TableOptions{
		Bordered:     true,
		NoColor:      true,
		Width:        80,
		ColumnarMode: "always",
		AppName:      "test",
		Path:         "items",
	})
	assert.Contains(t, out, "test")
}

func TestRenderTable_ArrayStyleVariants(t *testing.T) {
	node := []any{
		map[string]any{"id": 1, "name": "a"},
		map[string]any{"id": 2, "name": "b"},
	}

	for _, style := range []string{"index", "numbered", "bullet", "none"} {
		t.Run(style, func(t *testing.T) {
			out := RenderTable(node, TableOptions{
				NoColor:      true,
				Width:        80,
				ColumnarMode: "always",
				ArrayStyle:   style,
			})
			assert.NotEmpty(t, out)
		})
	}
}

func TestRenderTable_ColumnarAlwaysFallbackToStandard(t *testing.T) {
	// Non-homogeneous array with ColumnarMode "always" triggers
	// renderColumnarTable → ExtractColumnarData returns nil → renderStandardTable fallback
	node := []any{"scalar1", 42, true}
	out := RenderTable(node, TableOptions{
		NoColor:      true,
		Width:        80,
		ColumnarMode: "always",
	})
	assert.NotEmpty(t, out)
}

func TestRenderTable_ColumnarAlwaysFallbackBordered(t *testing.T) {
	// Same but with bordered mode to cover more of renderStandardTable
	node := []any{"a", "b", "c"}
	out := RenderTable(node, TableOptions{
		NoColor:      true,
		Width:        80,
		Bordered:     true,
		ColumnarMode: "always",
		AppName:      "test",
	})
	assert.NotEmpty(t, out)
}

func TestRenderTable_MapBordered(t *testing.T) {
	node := map[string]any{
		"name":    "test",
		"version": "1.0",
		"active":  true,
	}
	out := RenderTable(node, TableOptions{
		Bordered: true,
		NoColor:  true,
		Width:    80,
		AppName:  "app",
		Path:     "root",
	})
	assert.Contains(t, out, "app")
	assert.Contains(t, out, "name")
}

func TestRenderTable_MapBorderedFitContent(t *testing.T) {
	// Small map with wide terminal - should shrink to fit content
	node := map[string]any{"a": "b"}
	out := RenderTable(node, TableOptions{
		Bordered: true,
		NoColor:  true,
		Width:    200,
	})
	assert.NotEmpty(t, out)
	assert.Contains(t, out, "╭")
}

func TestRenderTable_EmptyArray(t *testing.T) {
	out := RenderTable([]any{}, TableOptions{
		NoColor: true,
		Width:   80,
	})
	assert.NotEmpty(t, out)
}

func TestRenderTable_LargeColumnarBordered(t *testing.T) {
	// Larger array to cover more columnar bordered rendering paths
	node := []any{
		map[string]any{"id": 1, "name": "Alice", "email": "alice@example.com", "active": true},
		map[string]any{"id": 2, "name": "Bob", "email": "bob@example.com", "active": false},
		map[string]any{"id": 3, "name": "Carol", "email": "carol@example.com", "active": true},
	}
	out := RenderTable(node, TableOptions{
		Bordered:     true,
		NoColor:      true,
		Width:        120,
		ColumnarMode: "always",
		AppName:      "myapp",
		Path:         "users",
	})
	assert.Contains(t, out, "myapp")
	assert.Contains(t, out, "Alice")
	assert.Contains(t, out, "users")
}

func TestRenderTable_ColumnarFallbackWhenUnreadable(t *testing.T) {
	// 8+ columns with long values in a narrow width should trigger list fallback
	data := []any{
		map[string]any{
			"category": "error", "code": "E001", "severity": "high",
			"message": "missing field", "file": "main.go", "line": 42,
			"column": 10, "suggestion": "add required field",
		},
	}

	// Narrow width forces aggressive truncation → should fall back to list
	out := RenderTable(data, TableOptions{
		NoColor:      true,
		Width:        60,
		ColumnarMode: "always",
	})

	// List format renders key: value lines, not columnar headers with truncation
	assert.Contains(t, out, "category")
	assert.Contains(t, out, "suggestion")
	// Verify list format is used (key: value pattern)
	assert.Contains(t, out, ": ")
}

func TestRenderTable_ColumnarFallbackBordered(t *testing.T) {
	data := []any{
		map[string]any{
			"category": "error", "code": "E001", "severity": "high",
			"message": "missing field", "file": "main.go", "line": 42,
			"column": 10, "suggestion": "add required field",
		},
	}

	out := RenderTable(data, TableOptions{
		Bordered:     true,
		NoColor:      true,
		Width:        60,
		ColumnarMode: "always",
	})

	// Should fall back to list format showing all fields readable
	assert.Contains(t, out, "category")
	assert.Contains(t, out, "suggestion")
	// Verify list format is used (key: value pattern)
	assert.Contains(t, out, ": ")
}

func TestRenderTable_ColumnarFallbackArrayStyle(t *testing.T) {
	data := []any{
		map[string]any{
			"category": "error", "code": "E001", "severity": "high",
			"message": "missing field", "file": "main.go", "line": 42,
			"column": 10, "suggestion": "add required field",
		},
	}

	out := RenderTable(data, TableOptions{
		NoColor:      true,
		Width:        60,
		ColumnarMode: "always",
		ArrayStyle:   "bullet",
	})

	// Bullet style should propagate to the list fallback
	assert.Contains(t, out, "•")
	assert.Contains(t, out, "category")
}

func TestRenderTable_ColumnarWithColor(t *testing.T) {
	node := []any{
		map[string]any{"name": "x", "val": 1},
		map[string]any{"name": "y", "val": 2},
	}
	out := RenderTable(node, TableOptions{
		NoColor:      false,
		Width:        80,
		ColumnarMode: "always",
	})
	assert.NotEmpty(t, out)
}

func TestRenderTable_StandardWithColor(t *testing.T) {
	node := map[string]any{"key": "value"}
	out := RenderTable(node, TableOptions{
		NoColor: false,
		Width:   80,
	})
	assert.NotEmpty(t, out)
}

func TestRenderTable_BorderedWithColor(t *testing.T) {
	node := map[string]any{"key": "value"}
	out := RenderTable(node, TableOptions{
		Bordered: true,
		NoColor:  false,
		Width:    80,
	})
	assert.Contains(t, out, "╭")
}

func TestRender_CSVFormat(t *testing.T) {
	data := []any{
		map[string]any{"name": "alice", "age": 30},
		map[string]any{"name": "bob", "age": 25},
	}
	out := Render(data, FormatCSV, TableOptions{})
	assert.Contains(t, out, "age,name")
	assert.Contains(t, out, "alice")
	assert.Contains(t, out, "bob")
}

func TestRender_TOMLFormat(t *testing.T) {
	data := map[string]any{"name": "test", "count": int64(42)}
	out := Render(data, FormatTOML, TableOptions{})
	assert.Contains(t, out, "count = 42")
	assert.Regexp(t, `name = ['"]test['"]`, out)
}

func TestRender_AutoFormat(t *testing.T) {
	data := map[string]any{"key": "value"}
	out := Render(data, FormatAuto, TableOptions{NoColor: true, Width: 80})
	assert.Contains(t, out, "key")
	assert.Contains(t, out, "value")
}

func TestSetMaxValueLines_RoundTrip(t *testing.T) {
	orig := MaxValueLines()
	t.Cleanup(func() { SetMaxValueLines(orig) })

	SetMaxValueLines(5)
	assert.Equal(t, 5, MaxValueLines())

	SetMaxValueLines(0)
	assert.Equal(t, 0, MaxValueLines())

	SetMaxValueLines(-1)
	assert.Equal(t, -1, MaxValueLines())
}

func TestRenderTable_PerCallMaxValueLines(t *testing.T) {
	orig := MaxValueLines()
	t.Cleanup(func() { SetMaxValueLines(orig) })

	SetMaxValueLines(10) // global default

	// Per-call override: disable multiline
	zero := 0
	node := map[string]any{"msg": "a\nb"}
	out := RenderTable(node, TableOptions{
		NoColor:       true,
		Width:         80,
		MaxValueLines: &zero,
	})
	// With maxValueLines=0, newlines should be escaped
	assert.Contains(t, out, `a\nb`)

	// Global should be restored after RenderTable returns
	assert.Equal(t, 10, MaxValueLines())
}

func TestRenderCardList(t *testing.T) {
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Fields: []string{"name", "desc"}, Layout: "table"},
			},
		},
	}

	t.Run("renders items", func(t *testing.T) {
		items := []map[string]any{
			{"name": "alpha", "desc": "First item"},
			{"name": "beta", "desc": "Second item"},
		}
		out := RenderCardList(items, CardListOptions{Width: 80, Schema: schema})
		// Title field is hidden from sections (used in header), but desc appears in content
		assert.Contains(t, out, "First item")
		assert.Contains(t, out, "Second item")
	})

	t.Run("nil schema falls back to table", func(t *testing.T) {
		items := []map[string]any{{"name": "x"}}
		out := RenderCardList(items, CardListOptions{Width: 80})
		assert.NotEmpty(t, out)
		assert.Contains(t, out, "x")
	})

	t.Run("empty items", func(t *testing.T) {
		out := RenderCardList(nil, CardListOptions{Width: 80, Schema: schema})
		assert.Empty(t, out)
	})
}

func TestRenderDetailView(t *testing.T) {
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Fields: []string{"status", "version"}, Layout: "table"},
			},
		},
	}

	t.Run("renders object", func(t *testing.T) {
		obj := map[string]any{"name": "test", "status": "ok", "version": "1.0"}
		out := RenderDetailView(obj, DetailViewOptions{Width: 80, Schema: schema})
		assert.Contains(t, out, "status")
		assert.Contains(t, out, "ok")
	})

	t.Run("non-map returns stringified", func(t *testing.T) {
		out := RenderDetailView("scalar", DetailViewOptions{Width: 80})
		assert.Equal(t, "scalar", out)
	})

	t.Run("nil schema returns fallback", func(t *testing.T) {
		obj := map[string]any{"key": "val"}
		out := RenderDetailView(obj, DetailViewOptions{Width: 80})
		// No schema -> BuildDetailView returns nil -> fallback to Sprintf
		assert.Contains(t, out, "val")
	})
}

func TestRenderSchemaView(t *testing.T) {
	detailSchema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Fields: []string{"status"}, Layout: "table"},
			},
		},
	}

	t.Run("map uses detail view", func(t *testing.T) {
		obj := map[string]any{"name": "single", "status": "ok"}
		out := RenderSchemaView(obj, detailSchema, 80)
		assert.NotEmpty(t, out)
		assert.Contains(t, out, "status")
	})

	t.Run("nil schema returns fallback", func(t *testing.T) {
		obj := map[string]any{"name": "x"}
		out := RenderSchemaView(obj, nil, 80)
		assert.NotEmpty(t, out)
	})

	t.Run("scalar returns stringified", func(t *testing.T) {
		out := RenderSchemaView("hello", detailSchema, 80)
		assert.Contains(t, out, "hello")
	})
}

func TestDeriveTableOptionsFromSchema(t *testing.T) {
	t.Run("nil schema returns nil", func(t *testing.T) {
		order, hidden := DeriveTableOptionsFromSchema(nil)
		assert.Nil(t, order)
		assert.Nil(t, hidden)
	})

	t.Run("list config derives column order", func(t *testing.T) {
		ds := &DisplaySchema{
			List: &ListDisplayConfig{
				TitleField:      "name",
				SubtitleField:   "description",
				BadgeFields:     []string{"version", "category"},
				SecondaryFields: []string{"status"},
			},
		}
		order, hidden := DeriveTableOptionsFromSchema(ds)
		assert.Equal(t, []string{"name", "version", "category", "status", "description"}, order)
		assert.Nil(t, hidden)
	})

	t.Run("detail config derives hidden columns", func(t *testing.T) {
		ds := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				HiddenFields: []string{"internal", "secret"},
			},
		}
		order, hidden := DeriveTableOptionsFromSchema(ds)
		assert.Nil(t, order)
		assert.Equal(t, []string{"internal", "secret"}, hidden)
	})

	t.Run("both list and detail", func(t *testing.T) {
		ds := &DisplaySchema{
			List: &ListDisplayConfig{
				TitleField:  "name",
				BadgeFields: []string{"version"},
			},
			Detail: &DetailDisplayConfig{
				HiddenFields: []string{"internal"},
			},
		}
		order, hidden := DeriveTableOptionsFromSchema(ds)
		assert.Equal(t, []string{"name", "version"}, order)
		assert.Equal(t, []string{"internal"}, hidden)
	})

	t.Run("empty list config returns nil order", func(t *testing.T) {
		ds := &DisplaySchema{List: &ListDisplayConfig{}}
		order, _ := DeriveTableOptionsFromSchema(ds)
		assert.Nil(t, order)
	})

	t.Run("duplicate fields deduplicated", func(t *testing.T) {
		ds := &DisplaySchema{
			List: &ListDisplayConfig{
				TitleField:      "name",
				BadgeFields:     []string{"name", "status"},
				SecondaryFields: []string{"status"},
			},
		}
		order, _ := DeriveTableOptionsFromSchema(ds)
		assert.Equal(t, []string{"name", "status"}, order)
	})
}

func TestRenderTable_WithSchema(t *testing.T) {
	schema := &DisplaySchema{
		List: &ListDisplayConfig{
			TitleField:  "name",
			BadgeFields: []string{"status"},
		},
		Detail: &DetailDisplayConfig{
			HiddenFields: []string{"internal"},
		},
	}

	data := []any{
		map[string]any{"name": "alpha", "status": "ok", "internal": "hidden", "extra": "val"},
		map[string]any{"name": "beta", "status": "fail", "internal": "hidden2", "extra": "val2"},
	}

	out := RenderTable(data, TableOptions{Width: 120, Schema: schema})
	assert.Contains(t, out, "alpha")
	assert.Contains(t, out, "beta")
	assert.NotContains(t, out, "hidden")
	assert.NotContains(t, out, "hidden2")
}

func TestRender_SchemaRoutesDetailView(t *testing.T) {
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Fields: []string{"status"}, Layout: "table"},
			},
		},
	}

	obj := map[string]any{"name": "test", "status": "ok"}

	for _, format := range []OutputFormat{FormatTable, FormatAuto} {
		t.Run(string(format), func(t *testing.T) {
			out := Render(obj, format, TableOptions{Width: 80, Schema: schema})
			assert.Contains(t, out, "status")
			assert.Contains(t, out, "ok")
		})
	}
}

func TestRender_SchemaArrayUsesColumnar(t *testing.T) {
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections:   []DetailSection{{Fields: []string{"status"}, Layout: "table"}},
		},
		List: &ListDisplayConfig{
			TitleField:  "name",
			BadgeFields: []string{"status"},
		},
	}

	data := []any{
		map[string]any{"name": "a", "status": "ok"},
		map[string]any{"name": "b", "status": "fail"},
	}

	out := Render(data, FormatTable, TableOptions{Width: 120, Schema: schema})
	// Arrays should NOT route to detail view -- should use columnar table
	assert.Contains(t, out, "a")
	assert.Contains(t, out, "b")
}

func TestRenderTable_StandardTableWithColumnOrder(t *testing.T) {
	node := map[string]any{
		"zebra": "z",
		"apple": "a",
		"mango": "m",
	}
	out := RenderTable(node, TableOptions{
		NoColor:      true,
		Width:        80,
		ColumnarMode: ColumnarModeNever,
		ColumnOrder:  []string{"mango", "apple"},
	})

	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	// lines[0] = header, lines[1] = separator, lines[2..] = data rows
	assert.GreaterOrEqual(t, len(lines), 5, "expected header + separator + 3 data rows")

	// First two data rows should follow ColumnOrder
	assert.Contains(t, lines[2], "mango")
	assert.Contains(t, lines[3], "apple")
	// Remaining row alphabetical
	assert.Contains(t, lines[4], "zebra")
}

func TestRenderList_WithColumnOrder(t *testing.T) {
	node := map[string]any{
		"zebra": "z",
		"apple": "a",
		"mango": "m",
	}
	out := RenderList(node, ListOptions{
		NoColor:     true,
		ColumnOrder: []string{"mango", "apple"},
	})

	lines := strings.Split(strings.TrimSpace(out), "\n")
	assert.Equal(t, 3, len(lines), "expected 3 lines for 3 keys")

	assert.Equal(t, "mango: m", lines[0])
	assert.Equal(t, "apple: a", lines[1])
	assert.Equal(t, "zebra: z", lines[2])
}

func TestRender_ListFormatPassesColumnOrder(t *testing.T) {
	node := map[string]any{
		"zebra": "z",
		"apple": "a",
		"mango": "m",
	}
	out := Render(node, FormatList, TableOptions{
		NoColor:     true,
		ColumnOrder: []string{"mango", "apple"},
	})

	lines := strings.Split(strings.TrimSpace(out), "\n")
	assert.Equal(t, 3, len(lines))
	assert.Equal(t, "mango: m", lines[0])
	assert.Equal(t, "apple: a", lines[1])
	assert.Equal(t, "zebra: z", lines[2])
}

func TestRenderTable_SparseObjectArraysAndDisjointGuard(t *testing.T) {
	t.Run("sparse array with empty first row renders columnar in auto mode", func(t *testing.T) {
		data := []any{
			map[string]any{},
			map[string]any{"catalog": "official", "name": "http", "displayName": "HTTP Provider"},
			map[string]any{"catalog": "official", "name": "exec"},
		}
		out := RenderTable(data, TableOptions{
			NoColor: true,
			Width:   100,
		})
		assert.Contains(t, out, "catalog")
		assert.Contains(t, out, "displayName")
		assert.Contains(t, out, "HTTP Provider")
		assert.NotContains(t, out, `{"catalog"`)
	})

	t.Run("completely disjoint schemaless map bag avoids columnar explosion in auto mode", func(t *testing.T) {
		disjoint := []any{
			map[string]any{"alpha": "one"},
			map[string]any{"beta": "two"},
		}
		autoOut := RenderTable(disjoint, TableOptions{
			NoColor: true,
			Width:   100,
		})
		assert.Contains(t, autoOut, "KEY")
		assert.Contains(t, autoOut, "VALUE")

		// Explicit ColumnarModeAlways or explicit hints/order renders columnar
		alwaysOut := RenderTable(disjoint, TableOptions{
			NoColor:      true,
			Width:        100,
			ColumnarMode: ColumnarModeAlways,
		})
		assert.Contains(t, alwaysOut, "alpha")
		assert.Contains(t, alwaysOut, "beta")

		hintedOut := RenderTable(disjoint, TableOptions{
			NoColor:     true,
			Width:       100,
			ColumnOrder: []string{"beta", "alpha"},
		})
		assert.Contains(t, hintedOut, "beta")
		assert.Contains(t, hintedOut, "alpha")
	})

	t.Run("typed slice narrow-width list fallback preserves semantic formatting", func(t *testing.T) {
		f0, f100 := 0.0, 100.0
		typedRows := []map[string]any{
			{
				"name": "service-alpha", "status": "healthy", "load": 80,
				"region": "us-east-1", "owner": "platform-team", "tier": "critical",
				"version": "2.4.1", "notes": "long notes forcing narrow fallback",
			},
		}
		out := RenderTable(typedRows, TableOptions{
			NoColor: true,
			Width:   35,
			ColumnHints: map[string]ColumnHint{
				"status": {Format: "status"},
				"load":   {Format: "bar", Min: &f0, Max: &f100},
			},
		})
		assert.NotContains(t, out, "\x1b")
		assert.NotContains(t, out, "value: [")
		assert.Contains(t, out, "########-- 80%")
	})
}

func TestRenderCard_FormatAuto_SemanticHintsAndSnapshot(t *testing.T) {
	schemaJSON := []byte(`{
		"type": "array",
		"x-kvx-icon": "*",
		"x-kvx-collectionTitle": "Providers",
		"x-kvx-list": {
			"titleField": "name",
			"subtitleField": "description",
			"badgeFields": ["status"]
		},
		"x-kvx-detail": {
			"titleField": "displayName",
			"hiddenFields": ["internalSecret"],
			"sections": [
				{"fields": ["name", "version", "status"], "layout": "inline"},
				{"title": "Summary", "fields": ["description"], "layout": "paragraph"},
				{"title": "Tags", "fields": ["tags"], "layout": "tags"},
				{"title": "Usage", "fields": ["examples"], "layout": "code"},
				{"title": "Telemetry", "fields": ["load", "latency"], "layout": "table"}
			]
		},
		"items": {
			"type": "object",
			"required": ["name", "status"],
			"properties": {
				"name": {"type": "string", "title": "Provider"},
				"displayName": {"type": "string"},
				"version": {"type": "string"},
				"status": {"type": "string", "x-kvx-format": "status"},
				"description": {"type": "string"},
				"tags": {"type": "array", "items": {"type": "string"}},
				"examples": {"type": "string"},
				"load": {"type": "number", "minimum": 0, "maximum": 100, "x-kvx-format": "bar"},
				"latency": {"type": "string", "x-kvx-format": "duration"}
			}
		}
	}`)

	hints, ds, err := ParseSchemaWithDisplay(schemaJSON)
	require.NoError(t, err)
	require.NotNil(t, ds)

	item := map[string]any{
		"name":           "http",
		"displayName":    "HTTP Client",
		"version":        "1.4.0",
		"status":         "authenticated",
		"internalSecret": "top-secret",
		"description":    "Invoke endpoints with `kvx -o card` in scripts.",
		"tags":           []string{"network", "rest"},
		"examples":       "# Run health check\n$ mycli get http --check",
		"load":           60,
		"latency":        "450ms",
	}

	t.Run("RenderCard and FormatCard render bordered card by default and support Borderless opt-out", func(t *testing.T) {
		plain := RenderCard(item, TableOptions{
			Width:       76,
			NoColor:     true,
			Schema:      ds,
			ColumnHints: hints,
			FooterHint:  "Run with -i to explore interactively",
		})
		assert.NotContains(t, plain, "\x1b")
		assert.Contains(t, plain, "╭")
		assert.Contains(t, plain, "│ ")
		assert.Contains(t, plain, "╰")
		assert.Contains(t, plain, "* HTTP Client")
		assert.Contains(t, plain, "kvx -o card")
		assert.Contains(t, plain, "# Run health check")
		assert.Contains(t, plain, "$ mycli get http --check")
		assert.Contains(t, plain, "######---- 60%")
		assert.Contains(t, plain, "450ms")
		assert.Contains(t, plain, "Run with -i to explore interactively")
		assert.NotContains(t, plain, "top-secret")

		viaRender := Render(item, FormatCard, TableOptions{
			Width:   76,
			NoColor: true,
			Schema:  ds,
		})
		assert.Contains(t, viaRender, "╭")
		assert.Contains(t, viaRender, "╰")
		assert.Contains(t, viaRender, "HTTP Client")
		assert.NotContains(t, viaRender, "\x1b")

		borderless := RenderCard(item, TableOptions{
			Width:       76,
			NoColor:     true,
			Borderless:  true,
			Schema:      ds,
			ColumnHints: hints,
			FooterHint:  "Run with -i to explore interactively",
		})
		assert.NotContains(t, borderless, "\x1b")
		assert.NotContains(t, borderless, "╭")
		assert.NotContains(t, borderless, "╰")
		assert.Contains(t, borderless, "* HTTP Client")
		assert.Contains(t, borderless, "────")
		assert.Contains(t, borderless, "Run with -i to explore interactively")
		assert.NotContains(t, borderless, "top-secret")

		sliceBordered := RenderCard([]any{item, item}, TableOptions{
			Width:   76,
			NoColor: true,
			Schema:  ds,
		})
		assert.Equal(t, 2, strings.Count(sliceBordered, "╭"))
		assert.Equal(t, 2, strings.Count(sliceBordered, "╰"))

		sliceBorderless := RenderCard([]any{item, item}, TableOptions{
			Width:      76,
			NoColor:    true,
			Borderless: true,
			Schema:     ds,
		})
		assert.NotContains(t, sliceBorderless, "╭")
		assert.NotContains(t, sliceBorderless, "╰")
	})

	t.Run("FormatAuto routes map to card and array to columnar table", func(t *testing.T) {
		autoMap := Render(item, FormatAuto, TableOptions{
			Width:   76,
			NoColor: true,
			Schema:  ds,
		})
		assert.Contains(t, autoMap, "╭")
		assert.Contains(t, autoMap, "╰")
		assert.Contains(t, autoMap, "HTTP Client")
		assert.Contains(t, autoMap, "Usage")

		autoMapBorderless := Render(item, FormatAuto, TableOptions{
			Width:      76,
			NoColor:    true,
			Borderless: true,
			Schema:     ds,
		})
		assert.NotContains(t, autoMapBorderless, "╭")
		assert.NotContains(t, autoMapBorderless, "╰")
		assert.Contains(t, autoMapBorderless, "HTTP Client")

		arr := []any{item}
		autoArr := Render(arr, FormatAuto, TableOptions{
			Width:         140,
			NoColor:       true,
			Schema:        ds,
			ColumnHints:   hints,
			SelectColumns: []string{"name", "status", "load", "latency"},
		})
		assert.NotContains(t, autoArr, "╭", "RenderTable keeps Bordered: false by default")
		assert.Contains(t, autoArr, "Provider")
		assert.Contains(t, autoArr, "authenticated")
		assert.Contains(t, autoArr, "######---- 60%")
	})

	t.Run("RenderSnapshot parity with core.LoadObject normalized slice", func(t *testing.T) {
		typedItems := []map[string]any{item}
		normalized, loadErr := core.LoadObject(typedItems)
		require.NoError(t, loadErr)

		snap := RenderSnapshot(normalized, Config{
			Width:         80,
			Height:        32,
			NoColor:       true,
			DisplaySchema: ds,
			ColumnHints:   hints,
			StartKeys:     []string{"<Right>"},
		})
		assert.Contains(t, snap, "HTTP Client")
		assert.Contains(t, snap, "$ mycli get http --check")
		assert.Contains(t, snap, "######---- 60%")
		assert.NotContains(t, snap, "top-secret")
	})

	t.Run("concurrent RenderCard and RenderTable under race", func(t *testing.T) {
		var wg sync.WaitGroup
		for i := range 12 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				nc := id%2 == 0
				borderless := id%3 == 0
				c := RenderCard(item, TableOptions{
					Width:       70,
					NoColor:     nc,
					Borderless:  borderless,
					Schema:      ds,
					ColumnHints: hints,
				})
				assert.NotEmpty(t, c)
				if nc {
					assert.NotContains(t, c, "\x1b")
					if borderless {
						assert.NotContains(t, c, "╭")
					} else {
						assert.Contains(t, c, "╭")
					}
				}
			}(i)
		}
		wg.Wait()
	})

	t.Run("single-object RenderTable projects hidden fields without mutating input", func(t *testing.T) {
		obj := map[string]any{
			"name":           "http",
			"status":         "authenticated",
			"internalSecret": "top-secret",
			"private":        "internal-only",
		}
		tableOut := RenderTable(obj, TableOptions{
			Width:   80,
			NoColor: true,
			Schema:  ds,
			ColumnHints: map[string]ColumnHint{
				"private": {Hidden: true},
			},
		})
		assert.Contains(t, tableOut, "http")
		assert.NotContains(t, tableOut, "top-secret")
		assert.NotContains(t, tableOut, "internal-only")
		assert.Equal(t, "top-secret", obj["internalSecret"])
		assert.Equal(t, "internal-only", obj["private"])
	})

	t.Run("all-hidden empty card does not fall back to unfiltered KEY VALUE table", func(t *testing.T) {
		hiddenOnlySchema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				HiddenFields: []string{"secret"},
			},
		}
		secretObj := map[string]any{"secret": "do-not-expose"}
		assert.Equal(t, "", RenderCard(secretObj, TableOptions{
			Width:   80,
			NoColor: true,
			Schema:  hiddenOnlySchema,
		}))
		assert.Equal(t, "", RenderCard([]any{secretObj}, TableOptions{
			Width:   80,
			NoColor: true,
			Schema:  hiddenOnlySchema,
		}))
	})

	t.Run("FormatList applies schema and explicit ColumnHints", func(t *testing.T) {
		listItem := map[string]any{
			"name":           "http",
			"status":         "authenticated",
			"internalSecret": "top-secret",
			"load":           60,
			"latency":        "90s",
			"extra":          "unexpected",
		}
		listOut := Render([]any{listItem}, FormatList, TableOptions{
			NoColor:     true,
			Schema:      ds,
			ColumnHints: hints,
		})
		assert.Contains(t, listOut, "######---- 60%")
		assert.Contains(t, listOut, "1m 30s")
		assert.NotContains(t, listOut, "top-secret")

		// RenderList directly accepts public tui.ColumnHint map (from ParseSchema) and SelectColumns.
		directListOut := RenderList([]any{listItem}, ListOptions{
			NoColor:       true,
			ColumnHints:   hints,
			SelectColumns: []string{"name", "latency"},
		})
		assert.Contains(t, directListOut, "name: http")
		assert.Contains(t, directListOut, "latency: 1m 30s")
		assert.NotContains(t, directListOut, "unexpected")

		// FormatList projects SelectColumns on both single maps and object slices.
		mapListOut := Render(map[string]any{"name": "svc", "extra": "unexpected"}, FormatList, TableOptions{
			NoColor:       true,
			SelectColumns: []string{"name"},
		})
		assert.Contains(t, mapListOut, "name: svc")
		assert.NotContains(t, mapListOut, "unexpected")

		sliceListOut := Render([]any{map[string]any{"name": "svc", "extra": "unexpected"}}, FormatList, TableOptions{
			NoColor:       true,
			SelectColumns: []string{"name"},
		})
		assert.Contains(t, sliceListOut, "name: svc")
		assert.NotContains(t, sliceListOut, "unexpected")
	})

	t.Run("applyColumnHintsToModel and RenderSnapshot retain and merge explicit hints", func(t *testing.T) {
		rawObj := map[string]any{"name": "alpha", "latency": "90s"}
		snapNoSchema := RenderSnapshot(rawObj, Config{
			Width:   80,
			Height:  20,
			NoColor: true,
			ColumnHints: map[string]ColumnHint{
				"latency": {Format: "duration"},
			},
		})
		assert.Contains(t, snapNoSchema, "1m 30s")

		mNoSchema := ui.InitialModel(rawObj)
		applyColumnHintsToModel(&mNoSchema, Config{
			ColumnHints: map[string]ColumnHint{
				"latency": {Format: "duration"},
			},
		})
		assert.Nil(t, mNoSchema.DisplaySchema)
		assert.Equal(t, "duration", mNoSchema.ColumnHints["latency"].Format)

		// Explicit Config.ColumnHints override schema ColumnHints in custom list/detail views.
		minZero, maxTwoHundred, maxHundred := 0.0, 200.0, 100.0
		dsWithWideMax := &DisplaySchema{
			List: &ListDisplayConfig{
				TitleField:      "name",
				SecondaryFields: []string{"load"},
			},
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Metrics", Fields: []string{"load"}, Layout: DisplayLayoutTable},
				},
			},
			ColumnHints: map[string]formatter.ColumnHint{
				"load": {Format: formatter.SemanticFormatBar, Min: &minZero, Max: &maxTwoHundred},
			},
		}
		overrideSnap := RenderSnapshot([]any{map[string]any{"name": "svc", "load": 60}}, Config{
			Width:         80,
			Height:        24,
			NoColor:       true,
			DisplaySchema: dsWithWideMax,
			ColumnHints: map[string]ColumnHint{
				"load": {Format: "bar", Min: &minZero, Max: &maxHundred},
			},
		})
		assert.Contains(t, overrideSnap, "######---- 60%")
	})
}
