package tui

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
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

	t.Run("composite fields omit interactive cursor gutter", func(t *testing.T) {
		nestedSchema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Fields: []string{"meta", "steps"}, Layout: "table"},
				},
			},
		}
		items := []map[string]any{
			{
				"name": "alpha",
				"meta": map[string]any{"env": "prod"},
				"steps": []any{
					map[string]any{"step": "build", "state": "ok"},
				},
			},
		}
		cardList := RenderCardList(items, CardListOptions{Width: 80, Schema: nestedSchema, NoColor: true})
		assert.Contains(t, cardList, "meta")
		assert.NotContains(t, cardList, "▸")

		single := RenderDetailView(items[0], DetailViewOptions{Width: 80, Schema: nestedSchema, NoColor: true})
		assert.Contains(t, single, "meta")
		assert.NotContains(t, single, "▸")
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

type testPtrScalarCode int

func (c *testPtrScalarCode) String() string {
	if c == nil {
		return "none"
	}
	return fmt.Sprintf("CODE-%03d", int(*c))
}

func TestFormatAuto_StringerContainerAndPointerReceiver(t *testing.T) {
	ip := net.ParseIP("192.0.2.1")
	assert.Equal(t, "192.0.2.1\n", Render(ip, FormatAuto, TableOptions{Bordered: true, NoColor: true}))
	assert.Equal(t, "192.0.2.1\n2001:db8::1\n", Render([]net.IP{ip, net.ParseIP("2001:db8::1")}, FormatAuto, TableOptions{NoColor: true}))

	code := testPtrScalarCode(7)
	assert.Equal(t, "CODE-007\n", Render(&code, FormatAuto, TableOptions{NoColor: true}))
	var nilCode *testPtrScalarCode
	assert.Equal(t, "<nil>\n", Render(nilCode, FormatAuto, TableOptions{NoColor: true}))
}

func TestFormatAuto_PlainTextScalarsAndScalarSlices(t *testing.T) {
	borderedOpts := TableOptions{
		Bordered: true,
		NoColor:  true,
		Width:    80,
		AppName:  "hostcli",
		Path:     "_",
	}

	t.Run("scalars emit unadorned plain text without borders or table headers", func(t *testing.T) {
		strVal := "ready"
		var nilStrPtr *string
		parsedURL, err := url.Parse("https://api.example.com/v1")
		require.NoError(t, err)
		fixedTime := time.Date(2026, time.January, 15, 10, 30, 0, 0, time.UTC)

		cases := []struct {
			name string
			node any
			want string
		}{
			{name: "string", node: "hello world", want: "hello world\n"},
			{name: "empty string", node: "", want: "\n"},
			{name: "integer", node: 42, want: "42\n"},
			{name: "float", node: 3.5, want: "3.5\n"},
			{name: "bool true", node: true, want: "true\n"},
			{name: "bool false", node: false, want: "false\n"},
			{name: "nil", node: nil, want: "<nil>\n"},
			{name: "typed nil pointer", node: nilStrPtr, want: "<nil>\n"},
			{name: "json.Number", node: json.Number("9001"), want: "9001\n"},
			{name: "pointer to string", node: &strVal, want: "ready\n"},
			{name: "pointer receiver Stringer (*url.URL)", node: parsedURL, want: "https://api.example.com/v1\n"},
			{name: "value receiver Stringer (time.Time)", node: fixedTime, want: fixedTime.String() + "\n"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got := Render(tc.node, FormatAuto, borderedOpts)
				assert.Equal(t, tc.want, got)
				assert.NotContains(t, got, "╭")
				assert.NotContains(t, got, "KEY")
				assert.NotContains(t, got, "(value)")
			})
		}

		// Non-Stringer structs and *any wrapping a map are not plain scalars.
		type plainStruct struct {
			Port int `json:"port"`
		}
		structOut := Render(plainStruct{Port: 8080}, FormatAuto, borderedOpts)
		assert.Contains(t, structOut, "(value)")

		var ifaceMap any = map[string]any{"host": "localhost"}
		ptrIfaceOut := Render(&ifaceMap, FormatAuto, borderedOpts)
		assert.NotEqual(t, "map[host:localhost]\n", ptrIfaceOut)
	})

	t.Run("scalar slices and arrays emit one bare line per element and empty string when empty", func(t *testing.T) {
		a, b := "first", "third"
		assert.Equal(t, "alpha\nbeta\ngamma\n", Render([]string{"alpha", "beta", "gamma"}, FormatAuto, borderedOpts))
		assert.Equal(t, "10\n20\n30\n", Render([]int{10, 20, 30}, FormatAuto, borderedOpts))
		assert.Equal(t, "one\n2\ntrue\n", Render([]any{"one", 2, true}, FormatAuto, borderedOpts))
		assert.Equal(t, "first\n<nil>\nthird\n", Render([]*string{&a, nil, &b}, FormatAuto, borderedOpts))
		assert.Equal(t, "x\ny\n", Render([2]string{"x", "y"}, FormatAuto, borderedOpts))
		assert.Equal(t, "", Render([]string{}, FormatAuto, borderedOpts))
		assert.Equal(t, "", Render([]int{}, FormatAuto, borderedOpts))
		assert.Equal(t, "", Render([]any{}, FormatAuto, borderedOpts))
	})

	t.Run("explicit FormatTable preserves RenderTable chrome on scalars and scalar slices", func(t *testing.T) {
		scalarTbl := Render("hello world", FormatTable, borderedOpts)
		assert.Contains(t, scalarTbl, "╭")
		assert.Contains(t, scalarTbl, "KEY")
		assert.Contains(t, scalarTbl, "(value)")
		assert.Contains(t, scalarTbl, "hello world")

		sliceTbl := Render([]string{"alpha", "beta"}, FormatTable, borderedOpts)
		assert.Contains(t, sliceTbl, "╭")
		assert.Contains(t, sliceTbl, "[0]")
		assert.Contains(t, sliceTbl, "alpha")
	})
}

func TestFormatAuto_NestedMapRoutesToTree(t *testing.T) {
	nestedCfg := map[string]any{
		"apiServer": map[string]any{
			"audit": map[string]any{},
			"auth": map[string]any{
				"oidc": map[string]any{
					"issuer":   "https://auth.example.com",
					"clientId": "cli-public",
				},
			},
		},
		"port": 8443,
	}

	t.Run("nested map without detail or graph schema renders as tree", func(t *testing.T) {
		out := Render(nestedCfg, FormatAuto, TableOptions{NoColor: true, Width: 80})
		assert.True(t, strings.HasPrefix(out, "."), "expected tree root marker, got:\n%s", out)
		assert.Contains(t, out, "apiServer")
		assert.Contains(t, out, "issuer: https://auth.example.com")
		assert.Contains(t, out, "audit: {}")
		assert.NotContains(t, out, `{"audit"`)

		// OmitEmpty suppresses empty containers in both FormatAuto and direct FormatTree.
		omitted := Render(nestedCfg, FormatAuto, TableOptions{NoColor: true, Width: 80, OmitEmpty: true})
		assert.Contains(t, omitted, "issuer: https://auth.example.com")
		assert.NotContains(t, omitted, "audit")

		directTreeOmitted := Render(nestedCfg, FormatTree, TableOptions{
			NoColor:     true,
			OmitEmpty:   true,
			ColumnOrder: []string{"port", "apiServer"},
		})
		assert.Contains(t, directTreeOmitted, "issuer: https://auth.example.com")
		assert.NotContains(t, directTreeOmitted, "audit")
		assert.Less(t, strings.Index(directTreeOmitted, "port: 8443"), strings.Index(directTreeOmitted, "apiServer"))

		// Root pointers to nested maps route to FormatTree identically to map values,
		// and container-backed Stringer leaves (net.IP) preserve their String() value.
		rootCfgWithIP := map[string]any{
			"service": map[string]any{
				"host": "localhost",
				"ip":   net.ParseIP("192.0.2.1"),
			},
		}
		rootPtrTree := Render(&rootCfgWithIP, FormatAuto, TableOptions{NoColor: true, Width: 80})
		assert.True(t, strings.HasPrefix(rootPtrTree, "."), "expected tree output for *map[string]any, got:\n%s", rootPtrTree)
		assert.Contains(t, rootPtrTree, "ip: 192.0.2.1")
		assert.NotContains(t, rootPtrTree, "[16 items]")
		// Pointers to child string-keyed maps also render as branches rather than fmt pointer strings.
		childMap := map[string]any{"endpoint": "https://service.example.com"}
		ptrChild := map[string]any{"upstream": &childMap}
		ptrTree := Render(ptrChild, FormatAuto, TableOptions{NoColor: true, Width: 80})
		assert.Contains(t, ptrTree, "endpoint: https://service.example.com")
		assert.NotContains(t, ptrTree, "&map[")
	})

	t.Run("map with slice of maps routes to tree while flat scalar map stays KEY VALUE table", func(t *testing.T) {
		withObjSlice := map[string]any{
			"service": "catalog",
			"endpoints": []any{
				map[string]any{"name": "primary", "url": "https://api.example.com"},
			},
		}
		treeOut := Render(withObjSlice, FormatAuto, TableOptions{NoColor: true, Width: 80})
		assert.True(t, strings.HasPrefix(treeOut, "."))
		assert.Contains(t, treeOut, "url: https://api.example.com")

		flatWithScalarSlice := map[string]any{
			"service": "catalog",
			"tags":    []string{"v1", "stable"},
			"empty":   []any{},
		}
		flatOut := Render(flatWithScalarSlice, FormatAuto, TableOptions{NoColor: true, Width: 80})
		assert.Contains(t, flatOut, "KEY")
		assert.Contains(t, flatOut, "VALUE")
		assert.Contains(t, flatOut, "service")

		// If the only child map is hidden, FormatAuto keeps the flat KEY | VALUE table and hides the secret branch.
		hiddenNested := map[string]any{
			"service":       "catalog",
			"status":        "healthy",
			"internalState": map[string]any{"token": "redacted"},
		}
		projectedFlat := Render(hiddenNested, FormatAuto, TableOptions{
			NoColor:       true,
			Width:         80,
			HiddenColumns: []string{"internalState"},
		})
		assert.Contains(t, projectedFlat, "KEY")
		assert.Contains(t, projectedFlat, "VALUE")
		assert.NotContains(t, projectedFlat, "redacted")
		assert.NotContains(t, projectedFlat, "internalState")
	})

	t.Run("explicit FormatTable on nested map keeps RenderTable", func(t *testing.T) {
		tblOut := Render(nestedCfg, FormatTable, TableOptions{NoColor: true, Width: 80})
		assert.Contains(t, tblOut, "KEY")
		assert.Contains(t, tblOut, "VALUE")
		assert.Contains(t, tblOut, "apiServer")
	})
}

func TestRenderTable_PriorityElisionAndNarrowFallback(t *testing.T) {
	rows := []any{
		map[string]any{
			"name":        "http-provider",
			"kind":        "provider",
			"version":     "1.4.2",
			"platform":    "linux/amd64",
			"displayName": "HTTP Request Provider",
			"expiresIn":   "2026-12-31T23:59:59Z",
		},
		map[string]any{
			"name":        "exec-runner",
			"kind":        "provider",
			"version":     "2.1.0",
			"platform":    "darwin/arm64",
			"displayName": "Command Execution Provider",
			"expiresIn":   "",
		},
	}
	hints := map[string]ColumnHint{
		"name":        {Priority: 20},
		"kind":        {Priority: 18},
		"version":     {Priority: 16},
		"platform":    {Priority: 5},
		"displayName": {Priority: 3},
		"expiresIn":   {Priority: 1},
	}
	order := []string{"name", "kind", "version", "platform", "displayName", "expiresIn"}

	t.Run("120, 100, and 80 column progressive elision keeps core table readable", func(t *testing.T) {
		out120 := Render(rows, FormatAuto, TableOptions{
			NoColor:     true,
			Width:       120,
			ColumnOrder: order,
			ColumnHints: hints,
		})
		header120 := strings.Split(out120, "\n")[0]
		for _, h := range []string{"Name", "Kind", "Version", "Platform", "Display Name", "Expires In"} {
			assert.Contains(t, header120, h)
		}

		out100 := Render(rows, FormatAuto, TableOptions{
			NoColor:     true,
			Width:       100,
			ColumnOrder: order,
			ColumnHints: hints,
		})
		header100 := strings.Split(out100, "\n")[0]
		assert.Contains(t, header100, "Name")
		assert.Contains(t, header100, "Kind")
		assert.Contains(t, header100, "Version")

		// At 62 cols, all 6 columns cannot fit readably; lowest-priority columns
		// ("expiresIn", "displayName") are elided so core columns stay tabular!
		out62 := Render(rows, FormatAuto, TableOptions{
			Bordered:    true,
			NoColor:     true,
			Width:       62,
			ColumnOrder: order,
			ColumnHints: hints,
		})
		assert.Contains(t, out62, "╭")
		assert.Contains(t, out62, "Name")
		assert.Contains(t, out62, "Kind")
		assert.Contains(t, out62, "Version")
		assert.NotContains(t, out62, "Expires In")
		assert.NotContains(t, out62, "Display Name")
		for _, line := range strings.Split(strings.TrimRight(out62, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(line), 62)
		}
	})

	t.Run("SelectColumns are never dropped during narrow-width elision", func(t *testing.T) {
		selectedOut := RenderTable(rows, TableOptions{
			NoColor:       true,
			Width:         34,
			SelectColumns: []string{"name", "displayName", "expiresIn"},
			ColumnHints:   hints,
		})
		// Must fall back to list rather than silently dropping a selected column.
		assert.Contains(t, selectedOut, "name: http-provider")
		assert.Contains(t, selectedOut, "displayName: HTTP Request Provider")

		// ColumnarModeAlways bypasses auto column elision and falls back to list with all columns intact.
		alwaysOut := RenderTable(rows, TableOptions{
			NoColor:      true,
			Width:        50,
			ColumnarMode: ColumnarModeAlways,
			ColumnOrder:  order,
			ColumnHints:  hints,
		})
		assert.Contains(t, alwaysOut, "name: http-provider")
		assert.Contains(t, alwaysOut, "displayName: HTTP Request Provider")
	})

	t.Run("narrow fallback without Schema.List preserves ColumnOrder and omits empty fields", func(t *testing.T) {
		sparseRows := []any{
			map[string]any{
				"alphaEmpty": "",
				"betaNil":    nil,
				"emptySlice": []string{},
				"emptyMap":   map[string]any{},
				"version":    "1.4.2",
				"kind":       "provider",
				"name":       "http-provider-with-long-identifier",
			},
		}
		narrowList := Render(sparseRows, FormatAuto, TableOptions{
			NoColor:     true,
			Width:       26,
			ColumnOrder: []string{"name", "kind", "version"},
		})
		assert.Contains(t, narrowList, "name: http-provider-with-long-identifier")
		assert.Contains(t, narrowList, "kind: provider")
		assert.Contains(t, narrowList, "version: 1.4.2")
		assert.NotContains(t, narrowList, "alphaEmpty")
		assert.NotContains(t, narrowList, "betaNil")
		assert.NotContains(t, narrowList, "emptySlice")
		assert.NotContains(t, narrowList, "emptyMap")

		namePos := strings.Index(narrowList, "name:")
		kindPos := strings.Index(narrowList, "kind:")
		verPos := strings.Index(narrowList, "version:")
		assert.True(t, namePos < kindPos && kindPos < verPos, "expected ColumnOrder in narrow fallback:\n%s", narrowList)
	})

	t.Run("narrow fallback with Schema.List renders compact list items with badges and wrapped subtitle", func(t *testing.T) {
		schema := &DisplaySchema{
			List: &ListDisplayConfig{
				TitleField:      "name",
				BadgeFields:     []string{"kind", "version", "tags"},
				SubtitleField:   "description",
				SecondaryFields: []string{"status", "region", "owner"},
			},
			Detail: &DetailDisplayConfig{
				HiddenFields: []string{"secretToken"},
			},
		}
		catalogItems := []map[string]any{
			{
				"name":        "http-provider-gateway",
				"kind":        "provider",
				"version":     "1.4.2",
				"tags":        []string{"core", "tls"},
				"status":      "healthy",
				"region":      "us-east-1",
				"owner":       "platform-networking",
				"description": "1234567890123456789012345678 more words that wrap onto line two",
				"secretToken": "top-secret-token",
			},
			{
				"name":        "",
				"kind":        "action",
				"version":     "2.0.0",
				"status":      "degraded",
				"description": "Runs local commands.",
			},
		}

		// Width 28 exercises first-badge wrapping ("http-provider-gateway [provider]" = 32 > 28),
		// boundary-width subtitle ellipsis (28-char word at subWidth = 28 -> 26),
		// multi-field SecondaryFields wrapping, and "[1]" missing-title fallback.
		compactPlain := Render(catalogItems, FormatAuto, TableOptions{
			NoColor: true,
			Width:   28,
			Schema:  schema,
			ColumnHints: map[string]ColumnHint{
				"status": {Format: "status"},
			},
		})
		assert.NotContains(t, compactPlain, "\x1b")
		assert.Contains(t, compactPlain, "http-provider-gateway")
		assert.Contains(t, compactPlain, "[provider]")
		assert.Contains(t, compactPlain, "[1.4.2]")
		assert.Contains(t, compactPlain, "[core]")
		assert.Contains(t, compactPlain, "...")
		assert.Contains(t, compactPlain, "healthy · us-east-1")
		assert.Contains(t, compactPlain, "platform-networking")
		assert.Contains(t, compactPlain, "[1]")
		assert.NotContains(t, compactPlain, "top-secret-token")
		for _, line := range strings.Split(strings.TrimRight(compactPlain, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(line), 28, "line exceeded narrow width: %q", line)
		}

		// Also verify boundary-width ellipsis directly when the last wrapped subtitle line is width-1 columns.
		wrapped := wrapAndCapLines("12345678901234567 extra", 18, 1)
		require.Len(t, wrapped, 1)
		assert.True(t, strings.HasSuffix(wrapped[0], "..."), "expected ellipsis on boundary-width line, got %q", wrapped[0])
		assert.LessOrEqual(t, lipgloss.Width(wrapped[0]), 18)

		compactColored := Render(catalogItems, FormatAuto, TableOptions{
			NoColor: false,
			Width:   32,
			Schema:  schema,
			ColumnHints: map[string]ColumnHint{
				"status": {Format: "status"},
			},
		})
		assert.Contains(t, compactColored, "http-provider-gateway")
		assert.NotContains(t, compactColored, "top-secret-token")

		// Also verify ParseSchemaWithDisplay (Schema.List + Priority hints together)
		// elides optional columns at medium width and falls back to compact Schema.List at extreme narrow width.
		rawSchemaJSON := []byte(`{
			"type": "array",
			"x-kvx-list": {
				"titleField": "name",
				"badgeFields": ["kind", "version"],
				"subtitleField": "description"
			},
			"items": {
				"type": "object",
				"required": ["name", "kind"],
				"properties": {
					"name": {"type": "string", "maxLength": 24},
					"kind": {"type": "string", "maxLength": 10},
					"version": {"type": "string", "maxLength": 10},
					"description": {"type": "string", "maxLength": 60}
				}
			}
		}`)
		parsedHints, parsedDS, err := ParseSchemaWithDisplay(rawSchemaJSON)
		require.NoError(t, err)
		require.NotNil(t, parsedDS)

		// At width 50, lowest-priority optional column ("version", priority 1) is elided first.
		midOut := Render(catalogItems, FormatAuto, TableOptions{
			NoColor:     true,
			Width:       50,
			Schema:      parsedDS,
			ColumnHints: parsedHints,
		})
		assert.Contains(t, midOut, "Name")
		assert.Contains(t, midOut, "Kind")
		assert.NotContains(t, midOut, "Version", "lowest-priority optional column elided first at width 50")

		// At width 42, second optional column ("description", priority 4) is also elided, keeping required Name + Kind.
		tighterOut := Render(catalogItems, FormatAuto, TableOptions{
			NoColor:     true,
			Width:       42,
			Schema:      parsedDS,
			ColumnHints: parsedHints,
		})
		assert.Contains(t, tighterOut, "Name")
		assert.Contains(t, tighterOut, "Kind")
		assert.NotContains(t, tighterOut, "Version")
		assert.NotContains(t, tighterOut, "Description", "optional Description column also elided at width 42")

		extremeNarrowOut := Render(catalogItems, FormatAuto, TableOptions{
			NoColor:     true,
			Width:       20,
			Schema:      parsedDS,
			ColumnHints: parsedHints,
		})
		assert.Contains(t, extremeNarrowOut, "http-provider-gat...")
		assert.Contains(t, extremeNarrowOut, "[provider]")
		assert.Contains(t, extremeNarrowOut, "[1.4.2]")
		assert.NotContains(t, extremeNarrowOut, "top-secret-token")
		for _, line := range strings.Split(strings.TrimRight(extremeNarrowOut, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(line), 20, "line exceeded width 20: %q", line)
		}

		// Ultra-narrow width (< 12 cols) clamps title, long badge, subtitle, and secondary lines within Width.
		ultraNarrowOut := Render(catalogItems, FormatAuto, TableOptions{
			NoColor: true,
			Width:   10,
			Schema:  schema,
		})
		assert.NotEmpty(t, ultraNarrowOut)
		for _, line := range strings.Split(strings.TrimRight(ultraNarrowOut, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(line), 10, "line exceeded width 10: %q", line)
		}

		// Ultra-narrow bordered fallback (Width: 2, Bordered: true) passes terminal width 2 rather than 0,
		// keeping every fallback line strictly within 2 columns.
		borderedWidth2 := Render(catalogItems, FormatAuto, TableOptions{
			Bordered: true,
			NoColor:  true,
			Width:    2,
			Schema:   schema,
		})
		assert.NotEmpty(t, borderedWidth2)
		for _, line := range strings.Split(strings.TrimRight(borderedWidth2, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(line), 2, "line exceeded width 2: %q", line)
		}

		// Schema with boolean property definition ("z": true) + 3 required fields (one empty string)
		// protects all 3 required columns from elision and preserves required empty fields in list fallback.
		boolPropSchema := []byte(`{
			"type": "array",
			"items": {
				"type": "object",
				"required": ["name", "kind", "version"],
				"properties": {
					"name": {"type": "string", "maxLength": 24},
					"kind": {"type": "string", "maxLength": 10},
					"version": {"type": "string", "maxLength": 10},
					"description": {"type": "string", "maxLength": 60},
					"z": true
				}
			}
		}`)
		boolHints, _, boolErr := ParseSchemaWithDisplay(boolPropSchema)
		require.NoError(t, boolErr)
		boolOut := RenderTable(catalogItems, TableOptions{
			NoColor:     true,
			Width:       40,
			ColumnHints: boolHints,
		})
		assert.Contains(t, boolOut, "name: http-provider-gateway")
		assert.Contains(t, boolOut, "name: \n", "required empty 'name' on second item remains visible in list fallback")
		assert.Contains(t, boolOut, "kind: action")
		assert.Contains(t, boolOut, "version: 2.0.0")

		// Manual priority-ranked hints with MaxWidth > 0 and no schema elide lowest-priority columns rather than blocking elision.
		manualRows := []any{
			map[string]any{"name": "gateway-service", "status": "healthy", "version": "v1.14.2"},
		}
		manualElided := RenderTable(manualRows, TableOptions{
			NoColor: true,
			Width:   34,
			ColumnHints: map[string]ColumnHint{
				"name":    {Priority: 13, MaxWidth: 20},
				"status":  {Priority: 12, MaxWidth: 10},
				"version": {Priority: 11, MaxWidth: 10},
			},
		})
		assert.Contains(t, manualElided, "name")
		assert.Contains(t, manualElided, "status")
		assert.NotContains(t, manualElided, "version", "lowest-priority manual column elides cleanly when no schema is active")

		// Explicit RequiredColumns protects boolean-schema properties that emit no ColumnHint in ParseSchema.
		boolReqSchema := []byte(`{
			"type": "array",
			"items": {
				"type": "object",
				"required": ["a"],
				"properties": {
					"a": true,
					"b": {"type": "string", "maxLength": 12},
					"c": {"type": "string", "maxLength": 30}
				}
			}
		}`)
		boolReqHints, err := ParseSchema(boolReqSchema)
		require.NoError(t, err)
		boolReqRows := []any{
			map[string]any{"a": "must-keep", "b": "short", "c": "very-long-optional-description"},
			map[string]any{"a": "", "b": "ok", "c": "another-long-optional-description"},
		}
		boolReqTable := RenderTable(boolReqRows, TableOptions{
			NoColor:         true,
			Width:           26,
			ColumnHints:     boolReqHints,
			RequiredColumns: []string{"a"},
		})
		assert.Contains(t, boolReqTable, "must-keep")
		assert.NotContains(t, boolReqTable, "very-long-optional-description")

		boolReqNarrow := RenderTable(boolReqRows, TableOptions{
			NoColor:         true,
			Width:           12,
			ColumnHints:     boolReqHints,
			RequiredColumns: []string{"a"},
		})
		assert.Contains(t, boolReqNarrow, "a: \n", "required empty boolean-schema property remains visible in narrow list fallback")

		// Compact list escapes terminal control sequences across titles, ordinary badges, subtitles, and secondary fields,
		// and uses grapheme-aware truncation so multi-codepoint keycap emoji sequences stay strictly within Width.
		untrustedCompactItems := []any{
			map[string]any{
				"name":        "item\x1b[2J",
				"kind":        "bad\x1b[31mge",
				"description": "sub\x1b]0;title\x07text",
				"version":     "v1\x1b[0m",
			},
			map[string]any{
				"name":        "1️⃣1️⃣1️⃣1️⃣",
				"kind":        "2️⃣2️⃣2️⃣2️⃣",
				"description": "3️⃣3️⃣3️⃣3️⃣",
				"version":     "4️⃣4️⃣4️⃣4️⃣",
			},
		}
		compactSchema := &DisplaySchema{
			List: &ListDisplayConfig{
				TitleField:      "name",
				BadgeFields:     []string{"kind"},
				SubtitleField:   "description",
				SecondaryFields: []string{"version"},
				ArrayStyle:      ArrayStyleNone,
			},
		}
		compactEscaped := Render(untrustedCompactItems[:1], FormatAuto, TableOptions{
			NoColor: true,
			Width:   24,
			Schema:  compactSchema,
		})
		assert.NotContains(t, compactEscaped, "\x1b")
		assert.NotContains(t, compactEscaped, "\x07")
		assert.Contains(t, compactEscaped, `item\x1b[2J`)
		assert.Contains(t, compactEscaped, `[bad\x1b[31mge]`)
		assert.Contains(t, compactEscaped, `sub\x1b]0;title\atext`)
		assert.Contains(t, compactEscaped, `v1\x1b[0m`)

		compactSafe := Render(untrustedCompactItems, FormatAuto, TableOptions{
			NoColor: true,
			Width:   6,
			Schema:  compactSchema,
		})
		assert.NotContains(t, compactSafe, "\x1b")
		assert.NotContains(t, compactSafe, "\x07")
		for _, line := range strings.Split(strings.TrimRight(compactSafe, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(line), 6, "grapheme-truncated compact line exceeded width 6: %q", line)
		}

		// FormatAuto routes maps with cyclic slices safely to guarded tree traversal without stack overflow,
		// and dereferences nested scalar pointers instead of printing pointer addresses.
		cyclicArr := make([]any, 1)
		cyclicArr[0] = cyclicArr
		assert.NotPanics(t, func() {
			autoCyclic := Render(map[string]any{"arr": cyclicArr, "ok": "yes"}, FormatAuto, TableOptions{
				NoColor:   true,
				OmitEmpty: true,
			})
			assert.Contains(t, autoCyclic, "ok: yes")
			assert.NotContains(t, autoCyclic, "arr")

			autoCyclicFull := Render(map[string]any{"arr": cyclicArr, "ok": "yes"}, FormatAuto, TableOptions{
				NoColor: true,
			})
			assert.Contains(t, autoCyclicFull, "[cycle]")
			assert.Contains(t, autoCyclicFull, "ok: yes")
		})

		// Self-referential maps filtered by HiddenColumns or SelectColumns treat back-references to the
		// original unprojected root as cycles so hidden fields never leak through self/nested cycles.
		secretSelf := map[string]any{
			"token": "top-secret-value",
			"name":  "gateway",
		}
		secretSelf["self"] = secretSelf
		secretSelf["nested"] = map[string]any{"back": secretSelf}
		filteredSelf := Render(secretSelf, FormatAuto, TableOptions{
			NoColor:       true,
			HiddenColumns: []string{"token"},
		})
		assert.NotContains(t, filteredSelf, "top-secret-value")
		assert.NotContains(t, filteredSelf, "token")
		assert.Contains(t, filteredSelf, "name: gateway")
		assert.Contains(t, filteredSelf, "self: [cycle]")
		assert.Contains(t, filteredSelf, "back: [cycle]")

		hostVal := "cache.internal"
		autoScalarPtrs := Render(map[string]any{
			"endpoint": map[string]*string{"host": &hostVal},
			"mirrors":  []*string{&hostVal},
		}, FormatAuto, TableOptions{NoColor: true})
		assert.Contains(t, autoScalarPtrs, "host: cache.internal")
		assert.Contains(t, autoScalarPtrs, "mirrors: [cache.internal]")
		assert.NotContains(t, autoScalarPtrs, "0x")
	})

	t.Run("HeaderCase options on FormatAuto and RenderTable", func(t *testing.T) {
		sample := []any{
			map[string]any{"createdAt": "2026-01-15", "byteSize": "12MB"},
		}
		hintsWithOverride := map[string]ColumnHint{
			"byteSize": {DisplayName: "SIZE"},
		}

		// RenderTable defaults to raw headers unless HeaderCase is set.
		rawTbl := RenderTable(sample, TableOptions{NoColor: true, Width: 80, ColumnHints: hintsWithOverride})
		assert.Contains(t, strings.Split(rawTbl, "\n")[0], "createdAt")
		assert.Contains(t, strings.Split(rawTbl, "\n")[0], "SIZE")

		// Explicit HeaderCaseUpper on RenderTable normalizes unhinted headers to UPPER CASE.
		upperTbl := RenderTable(sample, TableOptions{
			NoColor:     true,
			Width:       80,
			ColumnHints: hintsWithOverride,
			HeaderCase:  HeaderCaseUpper,
		})
		assert.Contains(t, strings.Split(upperTbl, "\n")[0], "CREATED AT")
		assert.Contains(t, strings.Split(upperTbl, "\n")[0], "SIZE")

		// FormatAuto defaults to HeaderCaseTitle and honors HeaderCaseRaw opt-out.
		autoTitle := Render(sample, FormatAuto, TableOptions{NoColor: true, Width: 80, ColumnHints: hintsWithOverride})
		assert.Contains(t, strings.Split(autoTitle, "\n")[0], "Created At")
		assert.Contains(t, strings.Split(autoTitle, "\n")[0], "SIZE")

		autoRaw := Render(sample, FormatAuto, TableOptions{
			NoColor:     true,
			Width:       80,
			ColumnHints: hintsWithOverride,
			HeaderCase:  HeaderCaseRaw,
		})
		assert.Contains(t, strings.Split(autoRaw, "\n")[0], "createdAt")
	})

	t.Run("concurrent FormatAuto across scalars, trees, elided tables, and compact lists is race-free", func(t *testing.T) {
		schema := &DisplaySchema{
			List: &ListDisplayConfig{
				TitleField:    "name",
				BadgeFields:   []string{"kind"},
				SubtitleField: "displayName",
			},
		}
		nested := map[string]any{"cfg": map[string]any{"host": "localhost"}}

		var wg sync.WaitGroup
		for i := range 16 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				nc := id%2 == 0
				assert.Equal(t, "ok\n", Render("ok", FormatAuto, TableOptions{NoColor: nc, Bordered: true}))
				assert.Contains(t, Render(nested, FormatAuto, TableOptions{NoColor: nc}), "host: localhost")
				assert.NotEmpty(t, Render(rows, FormatAuto, TableOptions{
					NoColor:     nc,
					Width:       30 + (id%4)*25,
					Schema:      schema,
					ColumnHints: hints,
				}))
			}(i)
		}
		wg.Wait()
	})
}

func TestRenderTable_AllRequiredSchemaProtectsEveryColumn(t *testing.T) {
	schemaJSON := []byte(`{
		"type": "array",
		"items": {
			"type": "object",
			"required": ["alpha", "beta", "gamma"],
			"properties": {
				"alpha": {"type": "string", "maxLength": 20},
				"beta":  {"type": "string", "maxLength": 20},
				"gamma": {"type": "string", "maxLength": 20}
			}
		}
	}`)
	hints, ds, err := ParseSchemaWithDisplay(schemaJSON)
	require.NoError(t, err)

	rows := []any{
		map[string]any{"alpha": "aaaaaaaaaaaaaaaaaa", "beta": "bbbbbbbbbbbbbbbbbb", "gamma": ""},
	}
	out := RenderTable(rows, TableOptions{
		Width:       42,
		NoColor:     true,
		ColumnHints: hints,
		Schema:      ds,
	})
	assert.Contains(t, out, "alpha")
	assert.Contains(t, out, "beta")
	assert.Contains(t, out, "gamma")
}

func TestGroupedTableAndSummaryFooter_OutputModesAndSnapshots(t *testing.T) {
	schemaJSON := []byte(`{
		"$schema": "https://json-schema.org/draft/2020-12/schema",
		"type": "array",
		"x-kvx-collectionTitle": "Diagnostics",
		"x-kvx-groupBy": "category",
		"x-kvx-summaryFooter": "3 passed, 1 warning, 0 failed (84ms)",
		"x-kvx-list": {
			"titleField": "check",
			"subtitleField": "message",
			"badgeFields": ["status"]
		},
		"x-kvx-detail": {
			"titleField": "check",
			"sections": [
				{"fields": ["category", "status"], "layout": "inline"},
				{"title": "Result", "fields": ["message"], "layout": "paragraph"}
			]
		},
		"items": {
			"type": "object",
			"required": ["check", "status"],
			"properties": {
				"category": {"type": "string"},
				"check": {"type": "string", "maxLength": 14},
				"status": {"type": "string", "x-kvx-format": "status"},
				"message": {"type": "string"}
			}
		}
	}`)

	hints, ds, err := ParseSchemaWithDisplay(schemaJSON)
	require.NoError(t, err)
	require.NotNil(t, ds)

	checks := []any{
		map[string]any{"category": "CLI", "check": "binary-path-verification", "status": "pass", "message": "found on PATH"},
		map[string]any{"category": "Auth", "check": "oidc-token", "status": "warning", "message": "expires in 15m"},
		map[string]any{"category": "CLI", "check": "config-file", "status": "pass", "message": "loaded v1 config"},
		map[string]any{"category": "Config", "check": "schema-lint", "status": "pass", "message": "0 schema warnings"},
	}

	t.Run("bordered and unbordered table align columns, reclaim MaxWidth, and append SummaryFooter", func(t *testing.T) {
		bordered := Render(checks, FormatTable, TableOptions{
			Bordered:    true,
			NoColor:     true,
			Width:       96,
			Schema:      ds,
			ColumnHints: hints,
		})
		assert.NotContains(t, bordered, "\x1b")
		assert.Contains(t, bordered, "── CLI ")
		assert.Contains(t, bordered, "── Auth ")
		assert.Contains(t, bordered, "── Config ")
		assert.Less(t, strings.Index(bordered, "── CLI "), strings.Index(bordered, "── Auth "))
		assert.Less(t, strings.Index(bordered, "── Auth "), strings.Index(bordered, "── Config "))
		// High-priority check column (maxLength: 14) reclaims unused flex width so "binary-path-verification" is unclipped.
		assert.Contains(t, bordered, "binary-path-verification")
		assert.True(t, strings.HasSuffix(bordered, "╯\n3 passed, 1 warning, 0 failed (84ms)\n"))

		unbordered := RenderTable(checks, TableOptions{
			Bordered:      false,
			NoColor:       true,
			Width:         96,
			GroupByField:  "category",
			SummaryFooter: "Custom override footer",
			ColumnHints:   hints,
		})
		assert.Contains(t, unbordered, "── CLI ")
		assert.True(t, strings.HasSuffix(unbordered, "\n\nCustom override footer\n"))
		assert.NotContains(t, strings.Split(unbordered, "\n")[0], "category")
	})

	t.Run("list, card, and narrow auto fallback render groups and SummaryFooter", func(t *testing.T) {
		listOut := Render(checks, FormatList, TableOptions{
			NoColor:     true,
			Width:       70,
			Schema:      ds,
			ColumnHints: hints,
		})
		assert.Contains(t, listOut, "── CLI ")
		assert.Contains(t, listOut, "── Auth ")
		assert.True(t, strings.HasSuffix(listOut, "\n\n3 passed, 1 warning, 0 failed (84ms)\n"))

		narrowAuto := Render(checks, FormatAuto, TableOptions{
			NoColor:     true,
			Width:       22,
			Schema:      ds,
			ColumnHints: hints,
		})
		assert.Contains(t, narrowAuto, "── CLI ")
		assert.Contains(t, narrowAuto, "3 passed, 1 warning")
		assert.Contains(t, narrowAuto, "failed (84ms)")

		cardOut := Render(checks[0], FormatCard, TableOptions{
			NoColor:     true,
			Width:       72,
			Schema:      ds,
			ColumnHints: hints,
			FooterHint:  "Press -i to explore",
		})
		assert.Contains(t, cardOut, "Press -i to explore")
		assert.True(t, strings.HasSuffix(cardOut, "╯\n3 passed, 1 warning, 0 failed (84ms)\n"))

		// Direct RenderList with ListOptions (auto-hiding groupBy vs explicit SelectColumns keep).
		directList := RenderList(checks, ListOptions{
			NoColor:       true,
			GroupByField:  "category",
			SummaryFooter: "Direct list footer",
			Width:         70,
		})
		assert.Contains(t, directList, "── CLI ")
		assert.NotContains(t, directList, "category: ")
		assert.True(t, strings.HasSuffix(directList, "\n\nDirect list footer\n"))

		directListKept := RenderList(checks, ListOptions{
			NoColor:       true,
			GroupByField:  "category",
			SelectColumns: []string{"category", "check"},
			Width:         70,
		})
		assert.Contains(t, directListKept, "category: CLI")

		// Schema with groupBy also listed in x-kvx-list.secondaryFields still auto-hides category in FormatList,
		// and narrow fallback preserves sparse items where only category is non-empty.
		secSchema := &DisplaySchema{
			Version: "v1",
			GroupBy: "category",
			List: &ListDisplayConfig{
				TitleField:      "check",
				SecondaryFields: []string{"category", "status"},
			},
		}
		secListOut := Render(checks, FormatList, TableOptions{
			NoColor: true,
			Width:   70,
			Schema:  secSchema,
		})
		assert.NotContains(t, secListOut, "category: ")

		sparseNarrow := Render([]any{
			map[string]any{"category": "CLI", "detail": ""},
			map[string]any{"category": "Auth", "detail": "extremely-long-unreadable-detail-forcing-narrow-list-fallback"},
		}, FormatTable, TableOptions{
			NoColor:      true,
			Width:        16,
			GroupByField: "category",
		})
		assert.Contains(t, sparseNarrow, "── CLI")
		assert.Contains(t, sparseNarrow, "── Auth")

		// SummaryFooter also renders on 2-column map tables, nested-map FormatAuto trees, and FormatGraph.
		mapTbl := RenderTable(map[string]any{"status": "healthy"}, TableOptions{
			Bordered:      true,
			NoColor:       true,
			Width:         60,
			SummaryFooter: "Map summary",
		})
		assert.True(t, strings.HasSuffix(mapTbl, "╯\nMap summary\n"))

		nestedAuto := Render(map[string]any{"svc": map[string]any{"port": 8080}}, FormatAuto, TableOptions{
			NoColor:       true,
			Width:         60,
			SummaryFooter: "Tree summary",
		})
		assert.Contains(t, nestedAuto, "Tree summary")

		graphOut := Render([]any{
			map[string]any{"id": "lint"},
			map[string]any{"id": "test", "dependsOn": []any{"lint"}},
		}, FormatGraph, TableOptions{
			NoColor:       true,
			Width:         80,
			SummaryFooter: "DAG summary",
		})
		assert.Contains(t, graphOut, "DAG summary")
	})

	t.Run("structured formats and scalar plain-text outputs are never altered", func(t *testing.T) {
		opts := TableOptions{
			NoColor:       true,
			Schema:        ds,
			ColumnHints:   hints,
			GroupByField:  "category",
			SummaryFooter: "3 passed, 1 warning, 0 failed (84ms)",
		}
		for _, fmtMode := range []OutputFormat{FormatJSON, FormatYAML, FormatCSV, FormatTOML} {
			serialized := Render(checks, fmtMode, opts)
			assert.NotContains(t, serialized, "3 passed, 1 warning", "format %s must not include SummaryFooter", fmtMode)
			assert.NotContains(t, serialized, "── CLI", "format %s must not include group headers", fmtMode)
		}

		assert.Equal(t, "pass\n", Render("pass", FormatAuto, opts))
		assert.Equal(t, "a\nb\n", Render([]string{"a", "b"}, FormatAuto, opts))
		assert.Equal(t, "", Render([]string{}, FormatAuto, opts))
		assert.Equal(t, "", Render([]string{}, FormatList, opts))
		assert.Equal(t, "", RenderList([]string{}, ListOptions{NoColor: true, SummaryFooter: "done"}))
		assert.Equal(t, "3 passed, 1 warning, 0 failed (84ms)\n", Render([]map[string]any{}, FormatAuto, opts))
	})

	t.Run("Compact schema-list fallback numbers sequentially in grouped order and keeps original index style", func(t *testing.T) {
		narrowNumbered := renderCompactSchemaList(checks, ds.List, nil, 40, TableOptions{
			NoColor:      true,
			ArrayStyle:   ArrayStyleNumbered,
			GroupByField: "category",
			Schema:       ds,
		}, nil, formatter.CurrentRenderStyles())
		assert.Contains(t, narrowNumbered, "1 binary-path-verification")
		assert.Contains(t, narrowNumbered, "2 config-file")
		assert.Contains(t, narrowNumbered, "3 oidc-token")
		assert.Contains(t, narrowNumbered, "4 schema-lint")

		narrowIndexed := renderCompactSchemaList(checks, ds.List, nil, 40, TableOptions{
			NoColor:      true,
			ArrayStyle:   ArrayStyleIndex,
			GroupByField: "category",
			Schema:       ds,
		}, nil, formatter.CurrentRenderStyles())
		assert.Contains(t, narrowIndexed, "[0] binary-path-verification")
		assert.Contains(t, narrowIndexed, "[2] config-file")
		assert.Contains(t, narrowIndexed, "[1] oidc-token")
		assert.Contains(t, narrowIndexed, "[3] schema-lint")
	})

	t.Run("RenderSnapshot renders grouped card-list dividers and SummaryFooter in status area", func(t *testing.T) {
		snapCfg := DefaultConfig()
		snapCfg.Width = 90
		snapCfg.Height = 24
		snapCfg.NoColor = true
		snapCfg.DisplaySchema = ds
		snapCfg.ColumnHints = hints
		snapCfg.SplitPreview = SplitPreviewOff

		snap := RenderSnapshot(checks, snapCfg)
		plainSnap := ansi.Strip(snap)
		assert.Contains(t, plainSnap, "── CLI (2)")
		assert.Contains(t, plainSnap, "── Auth (1)")
		assert.Contains(t, plainSnap, "── Config (1)")
		assert.Contains(t, plainSnap, "3 passed, 1 warning, 0 failed (84ms)")

		// Filtering via "/" commits deep search and updates group counts cleanly.
		snapCfg.StartKeys = []string{"/", "expires", "<Enter>"}
		filteredSnap := ansi.Strip(RenderSnapshot(checks, snapCfg))
		assert.Contains(t, filteredSnap, "── Auth (1)")
		assert.NotContains(t, filteredSnap, "── CLI")
		assert.Contains(t, filteredSnap, "list: 1/1 /expires")

		// Schema with only groupBy/summaryFooter (no custom view) preserves ":" expr mode.
		_, groupOnlyDS, err := ParseSchemaWithDisplay([]byte(`{
			"type": "array",
			"x-kvx-groupBy": "category",
			"x-kvx-summaryFooter": "4 checks",
			"items": {"type": "object", "properties": {"category": {"type": "string"}, "check": {"type": "string"}}}
		}`))
		require.NoError(t, err)
		rawSnapCfg := DefaultConfig()
		rawSnapCfg.Width = 90
		rawSnapCfg.Height = 20
		rawSnapCfg.NoColor = true
		rawSnapCfg.DisplaySchema = groupOnlyDS
		rawSnap := ansi.Strip(RenderSnapshot(checks, rawSnapCfg))
		assert.Contains(t, rawSnap, "4 checks")
		assert.Contains(t, rawSnap, ": expr")

		// Programmatic Config.SummaryFooter overrides DisplaySchema.SummaryFooter and survives ":" + "<Enter>".
		overrideCfg := DefaultConfig()
		overrideCfg.Width = 90
		overrideCfg.Height = 20
		overrideCfg.NoColor = true
		overrideCfg.DisplaySchema = groupOnlyDS
		overrideCfg.SummaryFooter = "Programmatic footer override"
		overrideCfg.StartKeys = []string{":", "<Enter>"}
		overrideSnap := ansi.Strip(RenderSnapshot(checks, overrideCfg))
		assert.Contains(t, overrideSnap, "Programmatic footer override")
		assert.NotContains(t, overrideSnap, "4 checks")

		// Narrow unsplit window with a multi-line wrapped summary keeps bottom selection visible.
		narrowWrapCfg := DefaultConfig()
		narrowWrapCfg.Width = 34
		narrowWrapCfg.Height = 13
		narrowWrapCfg.NoColor = true
		narrowWrapCfg.DisplaySchema = ds
		narrowWrapCfg.ColumnHints = hints
		narrowWrapCfg.SplitPreview = SplitPreviewOff
		narrowWrapCfg.SummaryFooter = "Summary line wraps across multiple narrow rows cleanly without clipping selection"
		narrowWrapCfg.StartKeys = []string{"<Down>", "<Down>", "<Down>"}
		narrowWrapSnap := ansi.Strip(RenderSnapshot(checks, narrowWrapCfg))
		assert.Contains(t, narrowWrapSnap, "│ schema")
		assert.Contains(t, narrowWrapSnap, "list: 4/4")

		// Overflow boundary (34x10 with 5-row wrapped summary + visible search input panel)
		// bounds summary rows so the selected item, search input, and footer remain visible.
		overflowCfg := narrowWrapCfg
		overflowCfg.Height = 10
		overflowCfg.SummaryFooter = "Long summary message that wraps onto five narrow terminal lines so the status bar must be bounded cleanly"
		overflowCfg.StartKeys = []string{"<Down>", "<Down>", "/"}
		overflowSnap := ansi.Strip(RenderSnapshot(checks, overflowCfg))
		assert.Len(t, strings.Split(strings.TrimRight(overflowSnap, "\n"), "\n"), 10)
		assert.Contains(t, overflowSnap, "│ oidc-token")
		assert.Contains(t, overflowSnap, "Search")
		assert.Contains(t, overflowSnap, "...")
	})
}

func TestRenderTable_BorderedColumnarPhantomFlexShrinksToContent(t *testing.T) {
	t.Run("absent flex column does not stretch bordered table to termWidth", func(t *testing.T) {
		data := []any{
			map[string]any{"name": "alpha", "status": "ok"},
			map[string]any{"name": "beta", "status": "warn"},
		}
		out := RenderTable(data, TableOptions{
			Bordered: true,
			NoColor:  true,
			Width:    140,
			AppName:  "kvx",
			Path:     "_",
			ColumnHints: map[string]ColumnHint{
				"name":        {Priority: 10},
				"status":      {Priority: 5},
				"description": {Flex: true, Priority: 1}, // absent from data rows
			},
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 5)
		boxW := lipgloss.Width(lines[0])
		assert.Less(t, boxW, 60, "bordered table with absent flex column must shrink to natural content width, got %d:\n%s", boxW, out)
		for _, ln := range lines {
			assert.Equal(t, boxW, lipgloss.Width(ln), "every bordered line must match box width")
		}
	})

	t.Run("present visible flex column still expands bordered table to termWidth", func(t *testing.T) {
		data := []any{
			map[string]any{"name": "alpha", "status": "ok", "description": "short note"},
			map[string]any{"name": "beta", "status": "warn", "description": "another note"},
		}
		out := RenderTable(data, TableOptions{
			Bordered: true,
			NoColor:  true,
			Width:    100,
			AppName:  "kvx",
			Path:     "_",
			ColumnHints: map[string]ColumnHint{
				"name":        {Priority: 10},
				"status":      {Priority: 5},
				"description": {Flex: true, Priority: 1},
			},
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 5)
		assert.Equal(t, 100, lipgloss.Width(lines[0]), "present visible flex column should expand bordered table to termWidth")
	})

	t.Run("flex column excluded by SelectColumns shrinks bordered table", func(t *testing.T) {
		data := []any{
			map[string]any{"name": "alpha", "status": "ok", "description": "long description text"},
			map[string]any{"name": "beta", "status": "warn", "description": "more description text"},
		}
		out := RenderTable(data, TableOptions{
			Bordered:      true,
			NoColor:       true,
			Width:         140,
			SelectColumns: []string{"name", "status"},
			ColumnHints: map[string]ColumnHint{
				"name":        {Priority: 10},
				"status":      {Priority: 5},
				"description": {Flex: true, Priority: 1},
			},
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 5)
		assert.Less(t, lipgloss.Width(lines[0]), 60, "flex column excluded by SelectColumns must shrink box")
	})

	t.Run("flex column auto-hidden by GroupByField shrinks bordered table", func(t *testing.T) {
		data := []any{
			map[string]any{"group": "core", "name": "alpha", "status": "ok"},
			map[string]any{"group": "edge", "name": "beta", "status": "warn"},
		}
		out := RenderTable(data, TableOptions{
			Bordered:     true,
			NoColor:      true,
			Width:        140,
			GroupByField: "group",
			ColumnHints: map[string]ColumnHint{
				"group":  {Flex: true},
				"name":   {Priority: 10},
				"status": {Priority: 5},
			},
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 5)
		assert.Less(t, lipgloss.Width(lines[0]), 60, "auto-hidden grouped flex column must shrink box")
	})
}

func TestRenderTable_BorderedColumnarHeaderDividerFillsInnerWidth(t *testing.T) {
	t.Run("widened by minTableWidth for long AppName and Path", func(t *testing.T) {
		data := []any{
			map[string]any{"id": 1, "ok": true},
			map[string]any{"id": 2, "ok": false},
		}
		out := RenderTable(data, TableOptions{
			Bordered:   true,
			NoColor:    true,
			Width:      120,
			ArrayStyle: ArrayStyleNone,
			AppName:    "very-long-application-banner-title",
			Path:       "_.services.health",
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 5)
		boxW := lipgloss.Width(lines[0])
		innerW := boxW - 2
		// Line 0: top border, Line 1: column headers, Line 2: header divider
		assert.Equal(t, "│"+strings.Repeat("─", innerW)+"│", lines[2],
			"header divider must span full inner width without trailing spaces:\n%s", out)
		for _, ln := range lines {
			assert.Equal(t, boxW, lipgloss.Width(ln))
		}
	})

	t.Run("capped non-flex columns wider than termWidth still fill divider", func(t *testing.T) {
		data := []any{
			map[string]any{
				"id":      "1",
				"payload": strings.Repeat("x", 90),
			},
		}
		out := RenderTable(data, TableOptions{
			Bordered:   true,
			NoColor:    true,
			Width:      70,
			AppName:    "capped-columns-app-title",
			Path:       "_.items.payloads",
			ArrayStyle: ArrayStyleNone,
			ColumnHints: map[string]ColumnHint{
				"payload": {MaxWidth: 20},
			},
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 4)
		boxW := lipgloss.Width(lines[0])
		innerW := boxW - 2
		assert.Greater(t, innerW, 25, "box inner width should exceed capped column sum")
		assert.Equal(t, "│"+strings.Repeat("─", innerW)+"│", lines[2],
			"header divider must fill full inner width when columns are capped:\n%s", out)
	})

	t.Run("grouped bordered table fills divider and group rule", func(t *testing.T) {
		data := []any{
			map[string]any{"category": "a-very-long-category-section-heading", "id": 1},
			map[string]any{"category": "short", "id": 2},
		}
		out := RenderTable(data, TableOptions{
			Bordered:     true,
			NoColor:      true,
			Width:        100,
			ArrayStyle:   ArrayStyleNone,
			GroupByField: "category",
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 6)
		boxW := lipgloss.Width(lines[0])
		innerW := boxW - 2
		assert.Equal(t, "│"+strings.Repeat("─", innerW)+"│", lines[2],
			"grouped bordered table header divider must fill full inner width:\n%s", out)
	})
}

func TestRenderTable_BorderedMapHeaderDividerFillsInnerWidth(t *testing.T) {
	narrowMap := map[string]any{
		"a": 1,
		"b": 2,
		"c": 3,
	}

	t.Run("widened by AppName NoColor", func(t *testing.T) {
		out := RenderTable(narrowMap, TableOptions{
			Bordered: true,
			NoColor:  true,
			Width:    80,
			AppName:  "scafctl eval cel",
			Path:     "_",
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 6)
		boxW := lipgloss.Width(lines[0])
		innerW := boxW - 2
		assert.LessOrEqual(t, boxW, 80, "bordered table must not overflow termWidth")
		assert.Greater(t, innerW, 10, "box inner width should widen for AppName")
		assert.Equal(t, "│"+strings.Repeat("─", innerW)+"│", lines[2],
			"header divider must fill full inner width without trailing spaces:\n%s", out)
		for _, ln := range lines {
			assert.Equal(t, boxW, lipgloss.Width(ln))
		}
	})

	t.Run("widened by AppName Color", func(t *testing.T) {
		out := RenderTable(narrowMap, TableOptions{
			Bordered: true,
			NoColor:  false,
			Width:    80,
			AppName:  "scafctl eval cel",
			Path:     "_",
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 6)
		boxW := lipgloss.Width(lines[0])
		innerW := boxW - 2
		assert.LessOrEqual(t, boxW, 80, "bordered table must not overflow termWidth")
		assert.Equal(t, "│"+strings.Repeat("─", innerW)+"│", ansi.Strip(lines[2]),
			"colored header divider must fill full inner width without trailing spaces:\n%s", ansi.Strip(out))
		for _, ln := range lines {
			assert.Equal(t, boxW, lipgloss.Width(ln))
		}
	})

	t.Run("widened by footer Path NoColor and Color", func(t *testing.T) {
		for _, noColor := range []bool{true, false} {
			out := RenderTable(narrowMap, TableOptions{
				Bordered: true,
				NoColor:  noColor,
				Width:    80,
				AppName:  "kvx",
				Path:     "_.services.gateway.endpoints",
			})
			lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
			require.GreaterOrEqual(t, len(lines), 6)
			boxW := lipgloss.Width(lines[0])
			innerW := boxW - 2
			assert.LessOrEqual(t, boxW, 80)
			assert.Equal(t, "│"+strings.Repeat("─", innerW)+"│", ansi.Strip(lines[2]),
				"footer-widened divider must fill full inner width (noColor=%v):\n%s", noColor, ansi.Strip(out))
			for _, ln := range lines {
				assert.Equal(t, boxW, lipgloss.Width(ln))
			}
		}
	})

	t.Run("empty map widened by AppName fills divider", func(t *testing.T) {
		out := RenderTable(map[string]any{}, TableOptions{
			Bordered: true,
			NoColor:  true,
			Width:    80,
			AppName:  "scafctl eval cel",
			Path:     "_",
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 4)
		boxW := lipgloss.Width(lines[0])
		innerW := boxW - 2
		assert.LessOrEqual(t, boxW, 80)
		assert.Equal(t, "│"+strings.Repeat("─", innerW)+"│", lines[2],
			"empty map divider must fill full inner width:\n%s", out)
		for _, ln := range lines {
			assert.Equal(t, boxW, lipgloss.Width(ln))
		}
	})

	t.Run("non-fitContent bordered path fills divider when ValueColWidth is narrower than box", func(t *testing.T) {
		wideMap := map[string]any{
			"name":        "service-alpha",
			"description": strings.Repeat("x", 100),
		}
		for _, noColor := range []bool{true, false} {
			out := RenderTable(wideMap, TableOptions{
				Bordered:      true,
				NoColor:       noColor,
				Width:         80,
				ValueColWidth: 25,
				AppName:       "kvx",
				Path:          "_",
			})
			lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
			require.GreaterOrEqual(t, len(lines), 5)
			boxW := lipgloss.Width(lines[0])
			assert.Equal(t, 80, boxW)
			innerW := boxW - 2
			assert.Equal(t, "│"+strings.Repeat("─", innerW)+"│", ansi.Strip(lines[2]),
				"non-fitContent bordered divider must fill full inner width (noColor=%v):\n%s", noColor, ansi.Strip(out))
			for _, ln := range lines {
				assert.Equal(t, boxW, lipgloss.Width(ln))
			}
		}
	})

	t.Run("narrow terminal width boundary does not overflow termWidth", func(t *testing.T) {
		wideMap := map[string]any{
			"name":        "service-alpha",
			"description": strings.Repeat("x", 100),
		}
		out := RenderTable(wideMap, TableOptions{
			Bordered: true,
			NoColor:  true,
			Width:    40,
			AppName:  "kvx",
			Path:     "_",
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 5)
		boxW := lipgloss.Width(lines[0])
		assert.Equal(t, 40, boxW)
		assert.Equal(t, "│"+strings.Repeat("─", boxW-2)+"│", lines[2],
			"narrow bordered table divider must fill full inner width without overflowing:\n%s", out)
		for _, ln := range lines {
			assert.Equal(t, boxW, lipgloss.Width(ln))
		}
	})

	t.Run("borderless mode preserves header-matched divider without borders", func(t *testing.T) {
		out := RenderTable(narrowMap, TableOptions{
			Bordered: false,
			NoColor:  true,
			Width:    80,
			AppName:  "scafctl eval cel",
			Path:     "_",
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 5)
		assert.NotContains(t, out, "│")
		assert.Equal(t, strings.Repeat("─", lipgloss.Width(lines[0])), lines[1],
			"borderless divider should match header width exactly:\n%s", out)
	})
}
