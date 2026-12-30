package ui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/oakwood-commons/kvx/internal/formatter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractNestedTable_HomogeneousArray(t *testing.T) {
	tests := []struct {
		name        string
		input       interface{}
		columnOrder []string
		wantRows    int
		wantCols    []string
	}{
		{
			name: "basic array of maps",
			input: []interface{}{
				map[string]interface{}{"name": "a", "status": "ok"},
				map[string]interface{}{"name": "b", "status": "fail"},
			},
			wantRows: 2,
			wantCols: []string{"name", "status"},
		},
		{
			name: "column order respected",
			input: []interface{}{
				map[string]interface{}{"name": "a", "status": "ok", "flow": "x"},
			},
			columnOrder: []string{"status", "name"},
			wantRows:    1,
			wantCols:    []string{"status", "name", "flow"},
		},
		{
			name: "column order with missing keys ignored",
			input: []interface{}{
				map[string]interface{}{"name": "a", "status": "ok"},
			},
			columnOrder: []string{"missing", "status"},
			wantRows:    1,
			wantCols:    []string{"status", "name"},
		},
		{
			name:     "nil input",
			input:    nil,
			wantRows: 0,
			wantCols: nil,
		},
		{
			name:     "empty array",
			input:    []interface{}{},
			wantRows: 0,
			wantCols: nil,
		},
		{
			name:     "non-array input",
			input:    "just a string",
			wantRows: 0,
			wantCols: nil,
		},
		{
			name: "heterogeneous array (mixed types)",
			input: []interface{}{
				map[string]interface{}{"name": "a"},
				"not a map",
			},
			wantRows: 0,
			wantCols: nil,
		},
		{
			name: "superset keys across rows",
			input: []interface{}{
				map[string]interface{}{"a": 1},
				map[string]interface{}{"a": 2, "b": 3},
			},
			wantRows: 2,
			wantCols: []string{"a", "b"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, cols := extractNestedTable(tt.input, tt.columnOrder)
			if tt.wantRows == 0 {
				assert.Nil(t, rows)
				assert.Nil(t, cols)
			} else {
				require.Len(t, rows, tt.wantRows)
				assert.Equal(t, tt.wantCols, cols)
			}
		})
	}
}

func TestRenderInlineColumnarTable(t *testing.T) {
	th := CurrentTheme()

	t.Run("basic rendering", func(t *testing.T) {
		cols := []string{"name", "status"}
		rows := []map[string]interface{}{
			{"name": "work", "status": "authenticated"},
			{"name": "personal", "status": "not authenticated"},
		}
		lines := renderInlineColumnarTable(cols, rows, 80, &th)
		require.Len(t, lines, 3) // header + 2 rows
		assert.Contains(t, stripANSI(lines[0]), "name")
		assert.Contains(t, stripANSI(lines[0]), "status")
		assert.Contains(t, stripANSI(lines[1]), "work")
		assert.Contains(t, stripANSI(lines[2]), "personal")
	})

	t.Run("empty input", func(t *testing.T) {
		lines := renderInlineColumnarTable(nil, nil, 80, &th)
		assert.Nil(t, lines)
	})

	t.Run("empty cols", func(t *testing.T) {
		lines := renderInlineColumnarTable([]string{}, []map[string]interface{}{{"a": 1}}, 80, &th)
		assert.Nil(t, lines)
	})

	t.Run("narrow width triggers shrink", func(t *testing.T) {
		cols := []string{"name", "very_long_status_column"}
		rows := []map[string]interface{}{
			{"name": "x", "very_long_status_column": "active"},
		}
		lines := renderInlineColumnarTable(cols, rows, 20, &th)
		require.NotNil(t, lines)
		for _, line := range lines {
			// All lines should be rendered (may be truncated but still present)
			assert.NotEmpty(t, stripANSI(line))
		}
	})

	t.Run("nil values in rows", func(t *testing.T) {
		cols := []string{"name", "status"}
		rows := []map[string]interface{}{
			{"name": "test", "status": nil},
		}
		lines := renderInlineColumnarTable(cols, rows, 80, &th)
		require.Len(t, lines, 2) // header + 1 row
	})
}

func TestBuildDetailViewModel(t *testing.T) {
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "displayName",
			Sections: []DetailSection{
				{Title: "Info", Fields: []string{"status"}, Layout: DisplayLayoutTable},
				{Title: "Tags", Fields: []string{"tags"}, Layout: DisplayLayoutTags},
			},
			HiddenFields: []string{"internal"},
		},
	}

	t.Run("basic object", func(t *testing.T) {
		obj := map[string]interface{}{
			"displayName": "Test Item",
			"status":      "active",
			"tags":        []interface{}{"a", "b"},
			"internal":    "should-be-hidden",
		}
		dv := buildDetailViewModel(obj, schema, 80, 40)
		require.NotNil(t, dv)
		assert.Equal(t, "Test Item", dv.TitleText)
		assert.NotEmpty(t, dv.Sections)
	})

	t.Run("nil object", func(t *testing.T) {
		dv := buildDetailViewModel(nil, schema, 80, 40)
		assert.Nil(t, dv)
	})

	t.Run("nil schema", func(t *testing.T) {
		obj := map[string]interface{}{"name": "test"}
		dv := buildDetailViewModel(obj, nil, 80, 40)
		assert.Nil(t, dv)
	})

	t.Run("nil detail config", func(t *testing.T) {
		obj := map[string]interface{}{"name": "test"}
		s := &DisplaySchema{Detail: nil}
		dv := buildDetailViewModel(obj, s, 80, 40)
		assert.Nil(t, dv)
	})

	t.Run("non-map input", func(t *testing.T) {
		dv := buildDetailViewModel("not a map", schema, 80, 40)
		assert.Nil(t, dv)
	})

	t.Run("with nested table field", func(t *testing.T) {
		nestedSchema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{
						Title:       "Profiles",
						Fields:      []string{"profiles"},
						Layout:      DisplayLayoutTable,
						ColumnOrder: []string{"name", "status"},
					},
				},
			},
		}
		obj := map[string]interface{}{
			"name": "GitHub",
			"profiles": []interface{}{
				map[string]interface{}{"name": "work", "status": "auth"},
				map[string]interface{}{"name": "personal", "status": "none"},
			},
		}
		dv := buildDetailViewModel(obj, nestedSchema, 80, 40)
		require.NotNil(t, dv)
		assert.Equal(t, "GitHub", dv.TitleText)
		// The profiles section should have lines containing column data
		require.NotEmpty(t, dv.Sections)
		profileSection := dv.Sections[0]
		assert.Equal(t, "Profiles", profileSection.Title)
		require.NotEmpty(t, profileSection.Lines)
		// Header + 2 rows
		assert.GreaterOrEqual(t, len(profileSection.Lines), 3)
	})

	t.Run("uncovered fields go to Other section", func(t *testing.T) {
		minSchema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections:   []DetailSection{},
			},
		}
		obj := map[string]interface{}{
			"name":  "Test",
			"extra": "uncovered",
		}
		dv := buildDetailViewModel(obj, minSchema, 80, 40)
		require.NotNil(t, dv)
		// extra should appear in a generated section
		assert.NotEmpty(t, dv.Sections)
	})
}

func TestRenderDetailView_Output(t *testing.T) {
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Title: "", Fields: []string{"status", "version"}, Layout: DisplayLayoutTable},
				{Title: "Description", Fields: []string{"desc"}, Layout: DisplayLayoutParagraph},
			},
		},
	}

	obj := map[string]interface{}{
		"name":    "GitHub",
		"status":  "authenticated",
		"version": "1.0",
		"desc":    "This is a description paragraph.",
	}

	dv := buildDetailViewModel(obj, schema, 80, 100)
	require.NotNil(t, dv)

	output := dv.Render(80, 100, true)
	assert.NotEmpty(t, output)
	assert.Contains(t, output, "status")
	assert.Contains(t, output, "authenticated")
	assert.Contains(t, output, "Description")
	assert.Contains(t, output, "This is a description paragraph.")
}

func TestRenderDetailView_NilModel(t *testing.T) {
	output := renderDetailView(nil, nil, false)
	assert.Equal(t, "  (no data)", output)
}

func TestRenderInlineSection(t *testing.T) {
	obj := map[string]interface{}{
		"a": "hello",
		"b": "world",
		"c": nil,
	}
	hidden := map[string]bool{}

	lines := renderInlineSection(obj, []string{"a", "b", "c"}, 80, hidden)
	require.Len(t, lines, 1)
	plain := stripANSI(lines[0])
	assert.Contains(t, plain, "hello")
	assert.Contains(t, plain, "world")
}

func TestRenderInlineSection_HiddenFields(t *testing.T) {
	obj := map[string]interface{}{
		"a": "visible",
		"b": "hidden",
	}
	hidden := map[string]bool{"b": true}

	lines := renderInlineSection(obj, []string{"a", "b"}, 80, hidden)
	require.Len(t, lines, 1)
	plain := stripANSI(lines[0])
	assert.Contains(t, plain, "visible")
	assert.NotContains(t, plain, "hidden")
}

func TestRenderInlineSection_AllNil(t *testing.T) {
	obj := map[string]interface{}{"a": nil}
	lines := renderInlineSection(obj, []string{"a"}, 80, map[string]bool{})
	assert.Nil(t, lines)
}

func TestRenderParagraphSection(t *testing.T) {
	obj := map[string]interface{}{
		"desc": "Short paragraph.",
	}
	lines := renderParagraphSection(obj, []string{"desc"}, 80, map[string]bool{})
	require.NotEmpty(t, lines)
	assert.Contains(t, lines[0], "Short paragraph.")
}

func TestRenderParagraphSection_MultiLineNewlines(t *testing.T) {
	obj := map[string]interface{}{
		"desc": "Line one\nLine two\nLine three",
	}
	lines := renderParagraphSection(obj, []string{"desc"}, 80, map[string]bool{})
	require.Len(t, lines, 3)
	assert.Equal(t, "Line one", lines[0])
	assert.Equal(t, "Line two", lines[1])
	assert.Equal(t, "Line three", lines[2])
}

func TestRenderParagraphSection_EscapedNewlines(t *testing.T) {
	obj := map[string]interface{}{
		"desc": "First line\\nSecond line",
	}
	lines := renderParagraphSection(obj, []string{"desc"}, 80, map[string]bool{})
	require.Len(t, lines, 2)
	assert.Equal(t, "First line", lines[0])
	assert.Equal(t, "Second line", lines[1])
}

func TestRenderTagsSection(t *testing.T) {
	obj := map[string]interface{}{
		"tags": []interface{}{"alpha", "beta", "gamma"},
	}
	lines := renderTagsSection(obj, []string{"tags"}, 200, map[string]bool{})
	require.NotEmpty(t, lines)
	plain := stripANSI(strings.Join(lines, " "))
	assert.Contains(t, plain, "alpha")
	assert.Contains(t, plain, "beta")
	assert.Contains(t, plain, "gamma")
}

func TestRenderTagsSection_StringValue(t *testing.T) {
	obj := map[string]interface{}{
		"label": "single",
	}
	lines := renderTagsSection(obj, []string{"label"}, 80, map[string]bool{})
	require.NotEmpty(t, lines)
	assert.Contains(t, stripANSI(strings.Join(lines, " ")), "single")
}

func TestRenderTagsSection_Hidden(t *testing.T) {
	obj := map[string]interface{}{
		"tags": []interface{}{"a"},
	}
	lines := renderTagsSection(obj, []string{"tags"}, 80, map[string]bool{"tags": true})
	assert.Nil(t, lines)
}

type testFlow string

func TestRenderTagsSection_TypedSlices(t *testing.T) {
	tests := []struct {
		name       string
		val        interface{}
		wantCount  int
		wantTexts  []string // each text must appear individually in the stripped output
		wantAbsent string   // must NOT appear (e.g. JSON-stringified array)
	}{
		{
			name:      "[]interface{} renders per-element badges",
			val:       []interface{}{"a", "b", "c"},
			wantCount: 3,
			wantTexts: []string{"a", "b", "c"},
		},
		{
			name:       "[]string renders per-element badges",
			val:        []string{"a", "b", "c"},
			wantCount:  3,
			wantTexts:  []string{"a", "b", "c"},
			wantAbsent: `["a","b","c"]`,
		},
		{
			name:       "named string-kind slice renders per-element badges",
			val:        []testFlow{"alpha", "beta"},
			wantCount:  2,
			wantTexts:  []string{"alpha", "beta"},
			wantAbsent: `["alpha","beta"]`,
		},
		{
			name:      "single string renders one badge",
			val:       "solo",
			wantCount: 1,
			wantTexts: []string{"solo"},
		},
		{
			name:      "scalar int renders one badge",
			val:       42,
			wantCount: 1,
			wantTexts: []string{"42"},
		},
		{
			name:      "scalar bool renders one badge",
			val:       true,
			wantCount: 1,
			wantTexts: []string{"true"},
		},
		{
			name:      "nil renders zero badges",
			val:       nil,
			wantCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			obj := map[string]interface{}{"field": tt.val}
			lines := renderTagsSection(obj, []string{"field"}, 200, map[string]bool{})

			if tt.wantCount == 0 {
				assert.Nil(t, lines)
				return
			}

			require.NotNil(t, lines)
			plain := stripANSI(strings.Join(lines, " "))

			gotCount := 0
			for _, text := range tt.wantTexts {
				c := strings.Count(plain, " "+text+" ")
				assert.Greater(t, c, 0, "expected badge %q in output", text)
				gotCount += c
			}
			assert.Equal(t, tt.wantCount, gotCount)

			if tt.wantAbsent != "" {
				assert.NotContains(t, plain, tt.wantAbsent)
			}
		})
	}
}

func TestRenderTableSection_WithNestedTable(t *testing.T) {
	obj := map[string]interface{}{
		"profiles": []interface{}{
			map[string]interface{}{"name": "work", "status": "active"},
			map[string]interface{}{"name": "home", "status": "inactive"},
		},
	}
	lines := renderTableSection(obj, []string{"profiles"}, 80, map[string]bool{}, []string{"name", "status"})
	require.NotEmpty(t, lines)
	// Should have header + 2 data rows
	assert.GreaterOrEqual(t, len(lines), 3)
	plain := stripANSI(strings.Join(lines, "\n"))
	assert.Contains(t, plain, "name")
	assert.Contains(t, plain, "status")
	assert.Contains(t, plain, "work")
}

func TestRenderTableSection_ScalarFields(t *testing.T) {
	obj := map[string]interface{}{
		"name":   "test",
		"status": "ok",
	}
	lines := renderTableSection(obj, []string{"name", "status"}, 80, map[string]bool{}, nil)
	require.Len(t, lines, 2)
	plain := stripANSI(strings.Join(lines, "\n"))
	assert.Contains(t, plain, "name")
	assert.Contains(t, plain, "test")
	assert.Contains(t, plain, "status")
	assert.Contains(t, plain, "ok")
}

func TestStringifyValue(t *testing.T) {
	tests := []struct {
		name     string
		input    interface{}
		maxWidth int
		want     string
	}{
		{"string", "hello", 80, "hello"},
		{"int", 42, 80, "42"},
		{"bool", true, 80, "true"},
		{"nil", nil, 80, ""},
		{"array", []interface{}{"a", "b"}, 80, "[a, b]"},
		{"map", map[string]interface{}{"a": 1, "b": 2}, 80, "{2 keys}"},
		{"empty map", map[string]interface{}{}, 80, "{}"},
		{"typed map", map[string]string{"a": "1", "b": "2"}, 80, "{2 keys}"},
		{"empty typed map", map[string]string{}, 80, "{}"},
		{"non-string-keyed map", map[int]string{200: "OK"}, 80, `{"200":"OK"}`},
		{"truncated map summary", map[string]interface{}{"a": 1, "b": 2}, 5, "{2..."},
		{"truncated string", "very long string that should be truncated", 10, "very lo..."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stringifyValue(tt.input, tt.maxWidth)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestBuildDetailView(t *testing.T) {
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Fields: []string{"status"}, Layout: DisplayLayoutTable},
			},
		},
	}
	obj := map[string]interface{}{
		"name":   "Test",
		"status": "ok",
	}
	dv := BuildDetailView(obj, schema, 80, 40)
	require.NotNil(t, dv)
	assert.Equal(t, "Test", dv.TitleText)
}

func TestRenderDetailCard_UnclippedAllLayoutsAndStyling(t *testing.T) {
	f0, f100 := 0.0, 100.0
	schema := &DisplaySchema{
		Icon:            "*",
		CollectionTitle: "Catalog",
		Detail: &DetailDisplayConfig{
			TitleField:   "displayName",
			HiddenFields: []string{"secretToken"},
			Sections: []DetailSection{
				{Fields: []string{"name", "version", "status"}, Layout: DisplayLayoutInline},
				{Title: "Summary", Fields: []string{"description"}, Layout: DisplayLayoutParagraph},
				{Title: "Capabilities", Fields: []string{"capabilities"}, Layout: DisplayLayoutTags},
				{Title: "Examples", Fields: []string{"examples"}, Layout: DisplayLayoutCode},
				{Title: "Metrics", Fields: []string{"coverage", "duration", "steps"}, Layout: DisplayLayoutTable, ColumnOrder: []string{"step", "state"}},
			},
		},
		ColumnHints: map[string]formatter.ColumnHint{
			"status":   {Format: formatter.SemanticFormatStatus},
			"state":    {Format: formatter.SemanticFormatStatus},
			"coverage": {Format: formatter.SemanticFormatBar, Min: &f0, Max: &f100},
			"duration": {Format: formatter.SemanticFormatDuration},
		},
	}

	// Build a tall examples block (>80 lines) to prove zero viewport clipping.
	exampleLines := make([]string, 0, 122)
	exampleLines = append(exampleLines, "# Inspect provider schema")
	exampleLines = append(exampleLines, "$ kvx provider.json --schema schema.json -o card")
	for i := range 60 {
		exampleLines = append(exampleLines, fmt.Sprintf("# Step %d", i+1))
		exampleLines = append(exampleLines, fmt.Sprintf("$ mytool run step-%d --verbose", i+1))
	}

	obj := map[string]any{
		"displayName":  "HTTP Provider",
		"name":         "http",
		"version":      "v2.1.0",
		"status":       "healthy",
		"secretToken":  "do-not-render",
		"description":  "Execute HTTP calls with `kvx -o card` and `inline_code_wrapping_example` support.",
		"capabilities": []string{"from", "action", "transform"},
		"examples":     strings.Join(exampleLines, "\n"),
		"coverage":     80,
		"duration":     "90s",
		"steps": []map[string]any{
			{"step": "init", "state": "succeeded"},
			{"step": "verify", "state": "running", "note": "sparse"},
		},
		"uncoveredField": "shown-in-other",
	}

	th := DefaultTheme()

	t.Run("colored unclipped borderless card", func(t *testing.T) {
		out := RenderDetailCard(obj, schema, StaticCardOptions{
			Width:      72,
			NoColor:    false,
			FooterHint: "Tip: pass -i for interactive mode",
			Theme:      &th,
		})
		require.NotEmpty(t, out)
		assert.Contains(t, out, "\x1b[", "colored card should contain ANSI styling")

		plain := stripANSI(out)
		assert.Contains(t, plain, "* HTTP Provider")
		assert.Contains(t, plain, "kvx -o card")
		assert.NotContains(t, plain, "`kvx -o card`", "inline code backticks should be stripped")
		assert.Contains(t, plain, "step-60", "all 60+ example blocks must render without viewport clipping")
		assert.Contains(t, plain, "1m 30s")
		assert.Contains(t, plain, "80%")
		assert.Contains(t, plain, "shown-in-other")
		assert.Contains(t, plain, "Tip: pass -i for interactive mode")
		assert.NotContains(t, plain, "do-not-render")
	})

	t.Run("noColor emits zero ANSI escapes in borderless and bordered modes", func(t *testing.T) {
		for _, bordered := range []bool{false, true} {
			out := RenderDetailCard(obj, schema, StaticCardOptions{
				Width:      64,
				NoColor:    true,
				Bordered:   bordered,
				FooterHint: "Static footer hint",
				Theme:      &th,
			})
			require.NotEmpty(t, out)
			assert.NotContains(t, out, "\x1b", "NoColor must emit zero ANSI escapes (bordered=%v)", bordered)
			assert.Contains(t, out, "HTTP Provider")
			assert.Contains(t, out, "# Inspect provider schema")
			assert.Contains(t, out, "$ kvx provider.json")
			assert.Contains(t, out, "########-- 80%")
			assert.Contains(t, out, "step-60")
			assert.Contains(t, out, "Static footer hint")
			if bordered {
				assert.Contains(t, out, "╭")
				assert.Contains(t, out, "╰")
			} else {
				assert.NotContains(t, out, "╭")
				assert.NotContains(t, out, "╰")
			}
		}
	})

	t.Run("interactive DetailViewModel Render with noColor emits zero ANSI", func(t *testing.T) {
		dv := BuildDetailView(obj, schema, 80, 30)
		require.NotNil(t, dv)
		rendered := dv.Render(80, 30, true)
		assert.NotContains(t, rendered, "\x1b")
	})
}

func TestRenderDetailCard_ConcurrentRace(t *testing.T) {
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "title",
			Sections: []DetailSection{
				{Fields: []string{"status"}, Layout: DisplayLayoutInline},
				{Title: "Notes", Fields: []string{"notes"}, Layout: DisplayLayoutParagraph},
				{Title: "Usage", Fields: []string{"usage"}, Layout: DisplayLayoutCode},
				{Title: "Info", Fields: []string{"owner"}, Layout: DisplayLayoutTable},
			},
		},
		ColumnHints: map[string]formatter.ColumnHint{
			"status": {Format: formatter.SemanticFormatStatus},
		},
	}
	obj := map[string]any{
		"title":  "Demo",
		"status": "ready",
		"notes":  "Use `demo run` to execute.",
		"usage":  []string{"# Run demo", "$ demo run --all"},
		"owner":  "platform",
	}

	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			th := DefaultTheme()
			if id%2 == 0 {
				th.StatusSuccess = lipgloss.Color("42")
			} else {
				th.StatusSuccess = lipgloss.Color("214")
			}
			noColor := id%3 == 0
			out := RenderDetailCard(obj, schema, StaticCardOptions{
				Width:    60,
				NoColor:  noColor,
				Bordered: id%2 == 1,
				Theme:    &th,
			})
			assert.NotEmpty(t, out)
			if noColor {
				assert.NotContains(t, out, "\x1b")
			}
		}(i)
	}
	wg.Wait()
}

func BenchmarkRenderDetailCard(b *testing.B) {
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Fields: []string{"version", "status"}, Layout: DisplayLayoutInline},
				{Title: "Summary", Fields: []string{"summary"}, Layout: DisplayLayoutParagraph},
				{Title: "Examples", Fields: []string{"examples"}, Layout: DisplayLayoutCode},
				{Title: "Details", Fields: []string{"owner"}, Layout: DisplayLayoutTable},
			},
		},
	}
	obj := map[string]any{
		"name":     "http-provider",
		"version":  "1.2.0",
		"status":   "ready",
		"summary":  "Send HTTP requests using `kvx -o card`.",
		"examples": "# Fetch endpoint\n$ mycli run http --url https://example.com",
		"owner":    "core",
	}
	th := DefaultTheme()
	opts := StaticCardOptions{Width: 80, Theme: &th}
	b.ResetTimer()
	for range b.N {
		_ = RenderDetailCard(obj, schema, opts)
	}
}

func TestRenderDetailCard_RespectsWidthBudgetOnLongLabels(t *testing.T) {
	longTitle := strings.Repeat("LongProviderHeaderTitle", 5)
	longSection := strings.Repeat("LongSectionHeadingLabel", 5)
	longFooter := strings.Repeat("PressKeyToNavigateFooterHint", 4)

	schema := &DisplaySchema{
		Icon: "P",
		Detail: &DetailDisplayConfig{
			TitleField: "title",
			Sections: []DetailSection{
				{Title: longSection, Fields: []string{"summary"}, Layout: DisplayLayoutParagraph},
			},
		},
	}
	obj := map[string]any{
		"title":   longTitle,
		"summary": "Short summary line.",
	}

	for _, bordered := range []bool{false, true} {
		for _, noColor := range []bool{false, true} {
			out := RenderDetailCard(obj, schema, StaticCardOptions{
				Width:      40,
				Bordered:   bordered,
				NoColor:    noColor,
				FooterHint: longFooter,
			})
			assert.NotEmpty(t, out)
			for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
				assert.LessOrEqual(t, lipgloss.Width(line), 40,
					"bordered=%v noColor=%v line exceeded width 40 (%d): %q",
					bordered, noColor, lipgloss.Width(line), line)
			}
		}
	}
}

func TestRenderDetailCard_CodePreservesEscapedNewlinesAndSignificantSpaces(t *testing.T) {
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "title",
			Sections: []DetailSection{
				{Title: "Notes", Fields: []string{"notes"}, Layout: DisplayLayoutParagraph},
				{Title: "ScalarCode", Fields: []string{"scalarCode"}, Layout: DisplayLayoutCode},
				{Title: "SliceCode", Fields: []string{"sliceCode"}, Layout: DisplayLayoutCode},
			},
		},
	}
	obj := map[string]any{
		"title":      "Whitespace Demo",
		"notes":      "Run `echo 'alpha    beta'` or `col1\tcol2` in your shell.",
		"scalarCode": "$ printf '%s\\n' 'alpha    beta'\r\n$ printf '%s\\r' done",
		"sliceCode": []string{
			"$ echo 'alpha    beta' --verbose --trace --flag",
			"colA\t\tcolB",
		},
	}

	wideOut := RenderDetailCard(obj, schema, StaticCardOptions{
		Width:   80,
		NoColor: true,
	})
	assert.Contains(t, wideOut, "echo 'alpha    beta'")
	assert.Contains(t, wideOut, "col1\tcol2")
	assert.Contains(t, wideOut, "$ printf '%s\\n' 'alpha    beta'")
	assert.Contains(t, wideOut, "$ printf '%s\\r' done")
	assert.Contains(t, wideOut, "colA\t\tcolB")

	// Force wrapping on the long command line and verify quoted multi-space arg stays intact.
	narrowOut := RenderDetailCard(obj, schema, StaticCardOptions{
		Width:   34,
		NoColor: true,
	})
	assert.Contains(t, narrowOut, "'alpha    beta'")
	for _, line := range strings.Split(strings.TrimRight(narrowOut, "\n"), "\n") {
		assert.LessOrEqual(t, lipgloss.Width(line), 34)
	}

	// Regression: hard cut inside a long quoted argument preserves trailing 4 spaces,
	// and escaped spaces (\ ) are not treated as unquoted break points.
	hardCutObj := map[string]any{
		"title":      "HardCut",
		"notes":      "Inline `$ echo 'abcdefghijklmnopqrstuvwxyz    beta' --verbose` and `cmd alpha\\ beta --flag`.",
		"scalarCode": "$ echo 'abcdefghijklmnopqrstuvwxyz    beta' --verbose --trace",
		"sliceCode": []string{
			"$ cmd alpha\\ beta --verbose",
		},
	}
	hardCutOut := RenderDetailCard(hardCutObj, schema, StaticCardOptions{
		Width:   22, // codeWidth = 20
		NoColor: true,
	})
	assert.Contains(t, hardCutOut, "    beta'")
	assert.Contains(t, hardCutOut, "alpha\\ beta")
	for _, line := range strings.Split(strings.TrimRight(hardCutOut, "\n"), "\n") {
		assert.LessOrEqual(t, lipgloss.Width(line), 22)
	}

	// Regression: inline code inside paragraph preserves literal \n and \r while prose expands \n.
	inlineEscObj := map[string]any{
		"title": "InlineEscape",
		"notes": "First paragraph\\nRun `printf '%s\\n' hello` and `printf '%s\\r' ok`.",
	}
	th := DefaultTheme()
	th.StatusSuccess = lipgloss.Color("42")
	inlineEscPlain := RenderDetailCard(inlineEscObj, schema, StaticCardOptions{
		Width:   80,
		NoColor: true,
		Theme:   &th,
	})
	assert.Contains(t, inlineEscPlain, "First paragraph\nRun printf '%s\\n' hello and printf '%s\\r' ok.")

	inlineEscColored := RenderDetailCard(inlineEscObj, schema, StaticCardOptions{
		Width:   80,
		NoColor: false,
		Theme:   &th,
	})
	expectedCode := lipgloss.NewStyle().Bold(true).Foreground(th.StatusSuccess).Render("printf '%s\\n' hello")
	assert.Contains(t, inlineEscColored, expectedCode)

	// Regression: unclosed literal backtick on one line followed by inline code on the next
	// does not duplicate the text preceding the first backtick.
	unclosedObj := map[string]any{
		"title": "UnclosedBacktick",
		"notes": "Use a literal ` here.\nRun `demo` next.",
	}
	unclosedPlain := RenderDetailCard(unclosedObj, schema, StaticCardOptions{
		Width:   80,
		NoColor: true,
		Theme:   &th,
	})
	assert.Contains(t, unclosedPlain, "Use a literal ` here.\nRun demo next.")
	assert.Equal(t, 1, strings.Count(unclosedPlain, "Use a literal "))

	unclosedColored := RenderDetailCard(unclosedObj, schema, StaticCardOptions{
		Width:   80,
		NoColor: false,
		Theme:   &th,
	})
	assert.Contains(t, unclosedColored, lipgloss.NewStyle().Bold(true).Foreground(th.StatusSuccess).Render("demo"))
}

func TestRenderDetailCard_HonorsHiddenColumnHints(t *testing.T) {
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Title: "Summary", Fields: []string{"visible", "secret_explicit"}, Layout: DisplayLayoutTable},
			},
		},
	}
	node := map[string]any{
		"name":            "svc-a",
		"visible":         "shown-val",
		"secret_explicit": "hidden-in-section",
		"secret_extra":    "hidden-in-remaining",
	}
	out := RenderDetailCard(node, schema, StaticCardOptions{
		Width:   72,
		NoColor: true,
		ColumnHints: map[string]formatter.ColumnHint{
			"secret_explicit": {Hidden: true},
			"secret_extra":    {Hidden: true},
		},
	})
	assert.Contains(t, out, "shown-val")
	assert.NotContains(t, out, "hidden-in-section")
	assert.NotContains(t, out, "hidden-in-remaining")
}

func TestRenderTableSection_NestedMapFields(t *testing.T) {
	t.Run("single-field map renders aligned KEY VALUE rows without duplicate field label", func(t *testing.T) {
		obj := map[string]any{
			"name": "http-call",
			"value": map[string]any{
				"status":  200,
				"headers": map[string]any{"content-type": "application/json"},
				"body":    map[string]any{"ok": true},
				"method":  "GET",
			},
		}
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Value", Fields: []string{"value"}, Layout: DisplayLayoutTable},
				},
			},
		}

		dv := buildDetailViewModelWithConfig(obj, schema, 80, 30, DetailRenderConfig{
			Theme:   DefaultTheme(),
			NoColor: true,
		})
		require.NotNil(t, dv)
		require.Len(t, dv.Sections, 1)
		sec := dv.Sections[0]
		assert.Equal(t, "Value", sec.Title)
		require.Equal(t, []string{
			"body     {1 keys}",
			"headers  {1 keys}",
			"method   GET",
			"status   200",
		}, sec.Lines)

		// No duplicate "value" subheading line emitted under "Value".
		for _, ln := range sec.Lines {
			assert.NotEqual(t, "value", strings.TrimSpace(ln))
		}

		// Only drillable children (body, headers) are targets; scalars (method, status) are excluded.
		require.Len(t, sec.Targets, 2)
		assert.Equal(t, "value.body", sec.Targets[0].RelPath)
		assert.Equal(t, 0, sec.Targets[0].LineStart)
		assert.Equal(t, "value.headers", sec.Targets[1].RelPath)
		assert.Equal(t, 1, sec.Targets[1].LineStart)

		// Static RenderDetailCard uses the exact same structured rendering.
		cardPlain := RenderDetailCard(obj, schema, StaticCardOptions{Width: 72, NoColor: true})
		assert.NotContains(t, cardPlain, "\x1b")
		assert.Contains(t, cardPlain, "Value\nbody     {1 keys}\nheaders  {1 keys}\nmethod   GET\nstatus   200")

		th := DefaultTheme()
		th.KeyColor = lipgloss.Color("39")
		cardColored := RenderDetailCard(obj, schema, StaticCardOptions{Width: 72, NoColor: false, Theme: &th})
		assert.Contains(t, cardColored, "\x1b[")
		assert.Contains(t, stripANSI(cardColored), "headers  {1 keys}")
	})

	t.Run("columnOrder controls key order with deterministic fallback for remaining keys", func(t *testing.T) {
		obj := map[string]any{
			"payload": map[string]any{
				"zeta":   "last",
				"alpha":  "first",
				"status": "ok",
				"method": "POST",
			},
		}
		lines, _ := renderTableSectionWith(obj, []string{"payload"}, 60, map[string]bool{}, []string{"method", "missing", "status", "method"}, DetailRenderConfig{
			Theme:   DefaultTheme(),
			NoColor: true,
		})
		require.Equal(t, []string{
			"method  POST",
			"status  ok",
			"alpha   first",
			"zeta    last",
		}, lines)
	})

	t.Run("multi-field section mixes scalar, nested map subheading, and array-of-objects table", func(t *testing.T) {
		obj := map[string]any{
			"env": "staging",
			"config": map[string]string{
				"region":  "us-east-1",
				"timeout": "30s",
			},
			"steps": []any{
				map[string]any{"step": "build", "state": "ok"},
				map[string]any{"step": "test", "state": "ok"},
			},
		}
		lines, targets := renderTableSectionWith(obj, []string{"env", "config", "steps"}, 60, map[string]bool{}, []string{"step", "state"}, DetailRenderConfig{
			Theme:   DefaultTheme(),
			NoColor: true,
		})
		require.Equal(t, []string{
			"env  staging",
			"config",
			"  region   us-east-1",
			"  timeout  30s",
			"step   state",
			"build  ok   ",
			"test   ok   ",
		}, lines)

		// Targets: config subheading + steps[0] + steps[1] (scalar env and scalar map entries excluded).
		require.Len(t, targets, 3)
		assert.Equal(t, "config", targets[0].RelPath)
		assert.Equal(t, 1, targets[0].LineStart)
		assert.Equal(t, "steps[0]", targets[1].RelPath)
		assert.Equal(t, "steps[1]", targets[2].RelPath)
	})

	t.Run("empty map and typed nil map render cleanly without stray blank lines", func(t *testing.T) {
		var nilMap map[string]any
		obj := map[string]any{
			"empty":    map[string]any{},
			"typedNil": nilMap,
			"scalar":   "ok",
		}
		lines, targets := renderTableSectionWith(obj, []string{"empty", "typedNil", "scalar"}, 60, map[string]bool{}, nil, DetailRenderConfig{
			Theme:   DefaultTheme(),
			NoColor: true,
		})
		require.Equal(t, []string{
			"empty     {}",
			"typedNil  {}",
			"scalar    ok",
		}, lines)
		// Only non-nil empty map is drillable; typed nil map and scalar are not.
		require.Len(t, targets, 1)
		assert.Equal(t, "empty", targets[0].RelPath)

		// Single-field empty map also renders cleanly as one line.
		singleLines, _ := renderTableSectionWith(map[string]any{"value": map[string]any{}}, []string{"value"}, 60, map[string]bool{}, nil, DetailRenderConfig{
			Theme:   DefaultTheme(),
			NoColor: true,
		})
		require.Equal(t, []string{"value  {}"}, singleLines)
	})

	t.Run("MaxCollectionItems truncates nested map entries with count notice", func(t *testing.T) {
		obj := map[string]any{
			"value": map[string]any{
				"k1": "v1",
				"k2": "v2",
				"k3": "v3",
				"k4": "v4",
				"k5": "v5",
			},
		}
		lines, _ := renderTableSectionWith(obj, []string{"value"}, 60, map[string]bool{}, nil, DetailRenderConfig{
			Theme:              DefaultTheme(),
			NoColor:            true,
			MaxCollectionItems: 2,
		})
		require.Equal(t, []string{
			"k1  v1",
			"k2  v2",
			"... (3 more keys)",
		}, lines)
	})

	t.Run("EscapeControls neutralizes ANSI and control chars in map keys, subheadings, and values", func(t *testing.T) {
		obj := map[string]any{
			"status": "ok",
			"bad\x07map": map[string]any{
				"hdr\x1b[31m": "val\x07line",
			},
		}
		lines, _ := renderTableSectionWith(obj, []string{"status", "bad\x07map"}, 60, map[string]bool{}, nil, DetailRenderConfig{
			Theme:          DefaultTheme(),
			NoColor:        true,
			EscapeControls: true,
		})
		joined := strings.Join(lines, "\n")
		assert.NotContains(t, joined, "\x1b")
		assert.NotContains(t, joined, "\x07")
		assert.Contains(t, joined, `bad\amap`)
		assert.Contains(t, joined, `hdr\x1b[31m`)
		assert.Contains(t, joined, `val\aline`)
	})

	t.Run("narrow split and wide widths keep every line within width budget", func(t *testing.T) {
		obj := map[string]any{
			"name": "response",
			"env":  "production",
			"value": map[string]any{
				"very-long-header-name-that-must-truncate": "a-very-long-header-value-exceeding-narrow-panes",
				"nested-object": map[string]any{"a": 1, "b": 2, "c": 3},
			},
		}
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Single", Fields: []string{"value"}, Layout: DisplayLayoutTable},
					{Title: "Mixed", Fields: []string{"env", "value"}, Layout: DisplayLayoutTable},
				},
			},
		}
		for _, w := range []int{20, 32, 48, 80, 120} {
			for _, noColor := range []bool{true, false} {
				card := RenderDetailCard(obj, schema, StaticCardOptions{
					Width:    w,
					NoColor:  noColor,
					Bordered: true,
				})
				require.NotEmpty(t, card)
				if noColor {
					assert.NotContains(t, card, "\x1b")
				}
				for _, ln := range strings.Split(strings.TrimRight(card, "\n"), "\n") {
					assert.LessOrEqual(t, lipgloss.Width(ln), w, "width=%d noColor=%v line=%q", w, noColor, ln)
				}
			}
		}
	})

	t.Run("untitled uncovered catch-all map and multi-field section with nil siblings keep subheading", func(t *testing.T) {
		obj := map[string]any{
			"name": "svc",
			"workflow": map[string]any{
				"steps": map[string]any{"build": "ok"},
			},
			"extra": map[string]any{
				"owner": "platform",
			},
		}
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					// Multi-field section where sibling "missing" is nil on this instance.
					{Title: "Metadata", Fields: []string{"missing", "workflow"}, Layout: DisplayLayoutTable},
				},
			},
		}

		dv := buildDetailViewModelWithConfig(obj, schema, 80, 30, DetailRenderConfig{
			Theme:   DefaultTheme(),
			NoColor: true,
		})
		require.NotNil(t, dv)
		require.Len(t, dv.Sections, 2)

		// Section 0 ("Metadata") retains "workflow" subheading and both "workflow" and "workflow.steps" targets.
		assert.Equal(t, []string{
			"workflow",
			"  steps  {1 keys}",
		}, dv.Sections[0].Lines)
		require.Len(t, dv.Sections[0].Targets, 2)
		assert.Equal(t, "workflow", dv.Sections[0].Targets[0].RelPath)
		assert.Equal(t, "workflow.steps", dv.Sections[0].Targets[1].RelPath)

		// Section 1 (untitled catch-all for uncovered "extra") retains "extra" subheading and target.
		assert.Empty(t, dv.Sections[1].Title)
		assert.Equal(t, []string{
			"extra",
			"  owner  platform",
		}, dv.Sections[1].Lines)
		require.Len(t, dv.Sections[1].Targets, 1)
		assert.Equal(t, "extra", dv.Sections[1].Targets[0].RelPath)
	})

	t.Run("embedded newlines in map keys stay single-line when EscapeControls is false", func(t *testing.T) {
		obj := map[string]any{
			"name": "multiline-key",
			"value": map[string]any{
				"line1\nline2": "val1",
				"nested\rkey":  map[string]any{"ok": true},
			},
		}
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Value", Fields: []string{"value"}, Layout: DisplayLayoutTable},
				},
			},
		}

		dv := buildDetailViewModelWithConfig(obj, schema, 80, 20, DetailRenderConfig{
			Theme:          DefaultTheme(),
			NoColor:        true,
			EscapeControls: false,
		})
		require.NotNil(t, dv)
		require.Len(t, dv.Sections, 1)
		require.Len(t, dv.Sections[0].Lines, 2)
		for _, ln := range dv.Sections[0].Lines {
			assert.NotContains(t, ln, "\n")
			assert.NotContains(t, ln, "\r")
		}
		assert.Contains(t, dv.Sections[0].Lines[0], `line1\nline2`)
		assert.Contains(t, dv.Sections[0].Lines[1], `nested\nkey`)

		card := RenderDetailCard(obj, schema, StaticCardOptions{
			Width:    50,
			NoColor:  true,
			Bordered: true,
		})
		for _, ln := range strings.Split(strings.TrimRight(card, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(ln), 50)
		}
	})

	t.Run("named string values stay single-line when EscapeControls is false", func(t *testing.T) {
		type detailText string
		obj := map[string]any{
			"name": "named-str",
			"value": map[string]any{
				"note":  detailText("first\nsecond"),
				"tags":  []detailText{"a\nb", "ok"},
				"child": map[string]any{"x": 1},
			},
		}
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Value", Fields: []string{"value"}, Layout: DisplayLayoutTable},
				},
			},
		}

		dv := buildDetailViewModelWithConfig(obj, schema, 80, 20, DetailRenderConfig{
			Theme:          DefaultTheme(),
			NoColor:        true,
			EscapeControls: false,
		})
		require.NotNil(t, dv)
		require.Len(t, dv.Sections, 1)
		require.Len(t, dv.Sections[0].Lines, 3)
		for _, ln := range dv.Sections[0].Lines {
			assert.NotContains(t, ln, "\n")
			assert.NotContains(t, ln, "\r")
		}
		assert.Contains(t, dv.Sections[0].Lines[1], `first\nsecond`)
		assert.Contains(t, dv.Sections[0].Lines[2], `a\nb`)
		require.Len(t, dv.Sections[0].Targets, 2)
		assert.Equal(t, 0, dv.Sections[0].Targets[0].LineStart)
		assert.Equal(t, 2, dv.Sections[0].Targets[1].LineStart)
	})

	t.Run("hidden ColumnHints filter nested map entries before cap, width, and targets", func(t *testing.T) {
		obj := map[string]any{
			"name": "auth-res",
			"value": map[string]any{
				"alpha":  "visible-a",
				"token":  map[string]any{"secret": "s3cr3t"},
				"z_item": "visible-z",
			},
			"allHidden": map[string]any{
				"token": "top-secret",
			},
		}
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Value", Fields: []string{"value"}, Layout: DisplayLayoutTable},
					{Title: "Secrets", Fields: []string{"allHidden"}, Layout: DisplayLayoutTable},
				},
			},
			ColumnHints: map[string]formatter.ColumnHint{
				"token": {Hidden: true},
			},
		}

		dv := buildDetailViewModelWithConfig(obj, schema, 80, 20, DetailRenderConfig{
			Theme:              DefaultTheme(),
			NoColor:            true,
			ColumnHints:        schema.ColumnHints,
			MaxCollectionItems: 2,
		})
		require.NotNil(t, dv)
		// allHidden section produces zero lines and is omitted; Value shows both visible entries without truncation.
		require.Len(t, dv.Sections, 1)
		assert.Equal(t, []string{
			"alpha   visible-a",
			"z_item  visible-z",
		}, dv.Sections[0].Lines)
		for _, target := range dv.Targets {
			assert.NotContains(t, target.RelPath, "token")
		}
	})

	t.Run("typed child slice is retained lazily without eager copy and normalized on drill", func(t *testing.T) {
		nums := []int{10, 20, 30}
		obj := map[string]any{
			"name": "typed-slice",
			"value": map[string]any{
				"nums": nums,
			},
		}
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Value", Fields: []string{"value"}, Layout: DisplayLayoutTable},
				},
			},
		}

		m := InitialModel(obj)
		m.Root = obj
		m.Node = obj
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 80
		m.WinHeight = 16
		m.DisplaySchema = schema
		m.updateViewMode(obj)
		m.applyLayout(true)

		require.NotNil(t, m.DetailViewState)
		require.Len(t, m.DetailViewState.Targets, 1)
		// Target holds original []int lazily rather than eagerly allocating []any during render.
		_, isTypedIntSlice := m.DetailViewState.Targets[0].Node.([]int)
		assert.True(t, isTypedIntSlice, "expected original []int slice to be retained lazily")

		// Drilling normalizes the slice so generic table exploration works cleanly.
		_, res, _ := m.handleDetailViewKey("enter")
		m = *res.(*Model)
		assert.Equal(t, "_.value.nums", m.Path)
		drilled, isAnySlice := m.Node.([]any)
		require.True(t, isAnySlice)
		assert.Equal(t, []any{10, 20, 30}, drilled)
	})

	t.Run("nested composite elements inside slice child are summarized without full serialization", func(t *testing.T) {
		largeInner := make([]int, 50000)
		items := []any{
			largeInner,
			map[string]any{"a": 1, "b": 2},
			[]any{},
			map[string]any{},
			"scalar",
		}
		obj := map[string]any{
			"name": "nested-collections",
			"value": map[string]any{
				"items": items,
			},
		}
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Value", Fields: []string{"value"}, Layout: DisplayLayoutTable},
				},
			},
		}

		dv := buildDetailViewModelWithConfig(obj, schema, 80, 20, DetailRenderConfig{
			Theme:              DefaultTheme(),
			NoColor:            true,
			MaxCollectionItems: 10,
		})
		require.NotNil(t, dv)
		require.Len(t, dv.Sections, 1)
		assert.Equal(t, []string{
			"items  [[50000 items], {2 keys}, [], {}, scalar]",
		}, dv.Sections[0].Lines)
		require.Len(t, dv.Sections[0].Targets, 1)
		assert.Equal(t, "value.items", dv.Sections[0].Targets[0].RelPath)
		targetItems, ok := dv.Sections[0].Targets[0].Node.([]any)
		require.True(t, ok)
		assert.Len(t, targetItems, len(items))
	})
}

func TestRenderTableSection_SingleFieldMatchingTitleScalarAndMultiline(t *testing.T) {
	t.Run("matching section title omits redundant left-hand label for scalar, scalar-array, and empty map", func(t *testing.T) {
		cases := []struct {
			name      string
			val       any
			wantLine  string
			wantDrill bool
		}{
			{name: "string scalar", val: "production", wantLine: "production"},
			{name: "int scalar", val: 8080, wantLine: "8080"},
			{name: "scalar array", val: []any{"a", "b"}, wantLine: "[a, b]", wantDrill: true},
			{name: "empty map", val: map[string]any{}, wantLine: "{}", wantDrill: true},
		}
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Value", Fields: []string{"value"}, Layout: DisplayLayoutTable},
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				obj := map[string]any{"name": "item", "value": tc.val}
				dv := buildDetailViewModelWithConfig(obj, schema, 60, 20, DetailRenderConfig{
					Theme:   DefaultTheme(),
					NoColor: true,
				})
				require.NotNil(t, dv)
				require.Len(t, dv.Sections, 1)
				assert.Equal(t, []string{tc.wantLine}, dv.Sections[0].Lines)
				if tc.wantDrill {
					require.Len(t, dv.Sections[0].Targets, 1)
					assert.Equal(t, "value", dv.Sections[0].Targets[0].RelPath)
				} else {
					assert.Empty(t, dv.Sections[0].Targets)
				}
			})
		}

		// Also matches via DisplayName column hint (case-insensitive).
		hintSchema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Value", Fields: []string{"raw_val"}, Layout: DisplayLayoutTable},
				},
			},
			ColumnHints: map[string]formatter.ColumnHint{
				"raw_val": {DisplayName: "value"},
			},
		}
		dv := buildDetailViewModelWithConfig(
			map[string]any{"name": "item", "raw_val": "production"},
			hintSchema,
			60,
			20,
			DetailRenderConfig{
				Theme:       DefaultTheme(),
				NoColor:     true,
				ColumnHints: hintSchema.ColumnHints,
			},
		)
		require.NotNil(t, dv)
		require.Len(t, dv.Sections, 1)
		assert.Equal(t, []string{"production"}, dv.Sections[0].Lines)
	})

	t.Run("non-matching section title preserves KEY VALUE label", func(t *testing.T) {
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Execution", Fields: []string{"provider_calls", "duration"}, Layout: DisplayLayoutTable},
				},
			},
			ColumnHints: map[string]formatter.ColumnHint{
				"provider_calls": {DisplayName: "Provider Calls"},
			},
		}
		obj := map[string]any{
			"name":           "run-1",
			"provider_calls": 1,
		}
		dv := buildDetailViewModelWithConfig(obj, schema, 60, 20, DetailRenderConfig{
			Theme:       DefaultTheme(),
			NoColor:     true,
			ColumnHints: schema.ColumnHints,
		})
		require.NotNil(t, dv)
		require.Len(t, dv.Sections, 1)
		assert.Equal(t, []string{"Provider Calls  1"}, dv.Sections[0].Lines)
	})

	t.Run("matching-title multiline string renders wrapped lines with EscapeControls and MaxTextLines cap", func(t *testing.T) {
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Value", Fields: []string{"value"}, Layout: DisplayLayoutTable},
				},
			},
		}
		obj := map[string]any{
			"name":  "script",
			"value": "first line\nsecond line with extra words to wrap\nthird\x07line\nfourth line",
		}

		// Full detail view (unbounded): preserves all lines wrapped cleanly to width.
		dvFull := buildDetailViewModelWithConfig(obj, schema, 32, 20, DetailRenderConfig{
			Theme:          DefaultTheme(),
			NoColor:        true,
			EscapeControls: true,
		})
		require.NotNil(t, dvFull)
		require.Len(t, dvFull.Sections, 1)
		linesFull := dvFull.Sections[0].Lines
		require.GreaterOrEqual(t, len(linesFull), 5)
		assert.Equal(t, "first line", linesFull[0])
		joinedFull := strings.Join(linesFull, "\n")
		assert.NotContains(t, joinedFull, `\n`, "newlines must render across lines rather than literal \\n")
		assert.Contains(t, joinedFull, `third\aline`)
		assert.NotContains(t, joinedFull, "\x07")
		assert.Contains(t, joinedFull, "fourth line")
		for _, ln := range linesFull {
			assert.LessOrEqual(t, lipgloss.Width(ln), 28) // contentWidth = 32 - 4
		}

		// Split preview (MaxTextLines cap): bounds emitted lines and appends truncation notice.
		dvCapped := buildDetailViewModelWithConfig(obj, schema, 60, 20, DetailRenderConfig{
			Theme:          DefaultTheme(),
			NoColor:        true,
			EscapeControls: true,
			MaxTextLines:   2,
		})
		require.NotNil(t, dvCapped)
		require.Len(t, dvCapped.Sections, 1)
		require.Equal(t, []string{
			"first line",
			"second line with extra words to wrap",
			"... (2 more lines)",
		}, dvCapped.Sections[0].Lines)

		// Colored mode renders without crashing and matches plain text when ANSI stripped.
		dvColored := buildDetailViewModelWithConfig(obj, schema, 60, 20, DetailRenderConfig{
			Theme:   DefaultTheme(),
			NoColor: false,
		})
		require.NotNil(t, dvColored)
		require.Len(t, dvColored.Sections, 1)
		assert.Equal(t, "first line", stripANSI(dvColored.Sections[0].Lines[0]))
		assert.Equal(t, "fourth line", stripANSI(dvColored.Sections[0].Lines[3]))
	})
}

func captureStdoutForTest(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w
	t.Cleanup(func() {
		os.Stdout = orig
		_ = r.Close()
	})

	outCh := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		outCh <- string(b)
	}()

	fn()

	_ = w.Close()
	os.Stdout = orig
	return <-outCh
}

type failingTestWriter struct {
	bytesWritten int
	err          error
}

func (f *failingTestWriter) Write(p []byte) (int, error) {
	n := f.bytesWritten
	if n > len(p) {
		n = len(p)
	}
	return n, f.err
}

func TestDetailViewOutputAction_HonorsSchemaAndModes(t *testing.T) {
	var codeLines []string
	for i := 1; i <= 55; i++ {
		codeLines = append(codeLines, fmt.Sprintf("step_%02d: echo line-%02d", i, i))
	}
	longCode := strings.Join(codeLines, "\n")
	longParagraph := "First paragraph line.\nSecond paragraph line.\n\nThird paragraph after blank line."

	items := []any{
		map[string]any{
			"name":        "first-item",
			"description": "First short description",
			"tags":        []any{"alpha"},
			"content":     "line-a\nline-b",
		},
		map[string]any{
			"name":        "second-item",
			"description": longParagraph,
			"tags":        []any{"beta", "gamma"},
			"content":     longCode,
		},
	}

	schema := &DisplaySchema{
		Version: "v1",
		List: &ListDisplayConfig{
			TitleField:    "name",
			SubtitleField: "description",
		},
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Title: "Description", Fields: []string{"description"}, Layout: DisplayLayoutParagraph},
				{Title: "Tags", Fields: []string{"tags"}, Layout: DisplayLayoutTags},
				{Title: "Solution", Fields: []string{"content"}, Layout: DisplayLayoutCode},
			},
		},
	}

	t.Run("p, Alt+p, and F11 in full-screen detail emit unclipped detail card without escaping newlines", func(t *testing.T) {
		cases := []struct {
			name    string
			keyMode KeyMode
			msg     tea.KeyPressMsg
		}{
			{name: "vim p", keyMode: KeyModeVim, msg: tea.KeyPressMsg{Code: 'p', Text: "p"}},
			{name: "emacs alt+p", keyMode: KeyModeEmacs, msg: tea.KeyPressMsg{Code: 'p', Mod: tea.ModAlt}},
			{name: "function f11", keyMode: KeyModeFunction, msg: tea.KeyPressMsg{Code: tea.KeyF11}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				obj := items[1].(map[string]any)
				m := InitialModel(obj)
				m.Root = obj
				m.Node = obj
				m.NoColor = true
				m.KeyMode = tc.keyMode
				m.WinWidth = 90
				m.WinHeight = 14 // smaller than the 55-line code block to verify unclipped output
				m.DisplaySchema = schema
				m.ViewMode = "detail"
				m.updateViewMode(obj)
				m.applyLayout(true)
				require.Equal(t, "detail", m.ViewMode)
				require.NotNil(t, m.DetailViewState)

				next, cmd := m.Update(tc.msg)
				require.NotNil(t, cmd)
				_ = cmd()
				fm := next.(*Model)
				assert.True(t, fm.HasPendingDetailCard)
				assert.Empty(t, fm.PendingCLIExpr)
				assert.False(t, fm.HasPendingCLINode)

				var (
					printed  bool
					printErr error
				)
				out := captureStdoutForTest(t, func() {
					printed, printErr = printPendingCLIExpr(fm)
				})
				require.NoError(t, printErr)
				assert.True(t, printed)
				assert.Contains(t, out, "second-item")
				assert.Contains(t, out, "First paragraph line.\nSecond paragraph line.")
				assert.Contains(t, out, "step_01: echo line-01")
				assert.Contains(t, out, "step_55: echo line-55")
				assert.NotContains(t, out, `\n`)
				assert.NotContains(t, out, "KEY")
			})
		}
	})

	t.Run("Enter then p in list+detail selects item across narrow detail and wide split preview", func(t *testing.T) {
		for _, width := range []int{80, 120} {
			t.Run(fmt.Sprintf("width_%d", width), func(t *testing.T) {
				m := InitialModel(items)
				m.Root = items
				m.Node = items
				m.NoColor = true
				m.KeyMode = KeyModeVim
				m.WinWidth = width
				m.WinHeight = 24
				m.DisplaySchema = schema
				m.syncSplitWidthState(width)
				m.updateViewMode(items)
				m.applyLayout(true)
				require.Equal(t, "list", m.ViewMode)

				ApplyStartupKeys(&m, []string{"j", "<Enter>", "p"})
				assert.True(t, m.HasPendingDetailCard, "width %d should queue detail card", width)

				var (
					printed  bool
					printErr error
				)
				out := captureStdoutForTest(t, func() {
					printed, printErr = printPendingCLIExpr(&m)
				})
				require.NoError(t, printErr)
				assert.True(t, printed)
				assert.Contains(t, out, "second-item")
				assert.Contains(t, out, "step_55: echo line-55")
				assert.NotContains(t, out, "first-item")
			})
		}
	})

	t.Run("raw view toggle v inside detail emits raw table instead of detail card", func(t *testing.T) {
		obj := items[1].(map[string]any)
		m := InitialModel(obj)
		m.Root = obj
		m.Node = obj
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 80
		m.WinHeight = 24
		m.DisplaySchema = schema
		m.ViewMode = "detail"
		m.updateViewMode(obj)
		m.applyLayout(true)

		next, _ := m.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
		rawModel := next.(*Model)
		require.True(t, rawModel.ShowRawView)
		require.Equal(t, "", rawModel.ViewMode)

		next, cmd := rawModel.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
		require.NotNil(t, cmd)
		_ = cmd()
		fm := next.(*Model)
		assert.False(t, fm.HasPendingDetailCard)
		assert.NotEmpty(t, fm.PendingCLIExpr)

		var (
			printed  bool
			printErr error
		)
		out := captureStdoutForTest(t, func() {
			printed, printErr = printPendingCLIExpr(fm)
		})
		require.NoError(t, printErr)
		assert.True(t, printed)
		assert.Contains(t, out, "KEY")
		assert.Contains(t, out, "VALUE")
	})

	t.Run("expression input mode bypasses detail card on F11", func(t *testing.T) {
		obj := items[1].(map[string]any)
		m := InitialModel(obj)
		m.Root = obj
		m.Node = obj
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 80
		m.WinHeight = 24
		m.DisplaySchema = schema
		m.ViewMode = "detail"
		m.updateViewMode(obj)
		m.applyLayout(true)
		m.InputFocused = true
		m.PathInput.SetValue("_.name")

		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyF11})
		require.NotNil(t, cmd)
		_ = cmd()
		fm := next.(*Model)
		assert.False(t, fm.HasPendingDetailCard)
		assert.Equal(t, "_.name", fm.PendingCLIExpr)

		var (
			printed  bool
			printErr error
		)
		out := captureStdoutForTest(t, func() {
			printed, printErr = printPendingCLIExpr(fm)
		})
		require.NoError(t, printErr)
		assert.True(t, printed)
		assert.Equal(t, "second-item\n", out)
	})

	t.Run("custom SetCLIOutputRenderer overrides detail card and nil restores it", func(t *testing.T) {
		t.Cleanup(func() { SetCLIOutputRenderer(nil) })

		SetCLIOutputRenderer(func(node interface{}, _ bool) string {
			return "CUSTOM-OUT\n"
		})

		obj := items[0].(map[string]any)
		m := InitialModel(obj)
		m.Root = obj
		m.Node = obj
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 80
		m.WinHeight = 24
		m.DisplaySchema = schema
		m.ViewMode = "detail"
		m.updateViewMode(obj)
		m.applyLayout(true)

		next, cmd := m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
		require.NotNil(t, cmd)
		_ = cmd()
		fm := next.(*Model)
		assert.False(t, fm.HasPendingDetailCard)

		var (
			printed  bool
			printErr error
		)
		out := captureStdoutForTest(t, func() {
			printed, printErr = printPendingCLIExpr(fm)
		})
		require.NoError(t, printErr)
		assert.True(t, printed)
		assert.Equal(t, "CUSTOM-OUT\n", out)

		SetCLIOutputRenderer(nil)
		m2 := InitialModel(obj)
		m2.Root = obj
		m2.Node = obj
		m2.NoColor = true
		m2.KeyMode = KeyModeVim
		m2.WinWidth = 80
		m2.WinHeight = 24
		m2.DisplaySchema = schema
		m2.ViewMode = "detail"
		m2.updateViewMode(obj)
		m2.applyLayout(true)

		next2, cmd2 := m2.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
		require.NotNil(t, cmd2)
		_ = cmd2()
		fm2 := next2.(*Model)
		assert.True(t, fm2.HasPendingDetailCard)
	})

	t.Run("silent quit q and F10 clear pending detail output and write nothing", func(t *testing.T) {
		for _, msg := range []tea.KeyPressMsg{
			{Code: 'q', Text: "q"},
			{Code: tea.KeyF10},
		} {
			obj := items[0].(map[string]any)
			m := InitialModel(obj)
			m.Root = obj
			m.Node = obj
			m.NoColor = true
			m.KeyMode = KeyModeVim
			m.WinWidth = 80
			m.WinHeight = 24
			m.DisplaySchema = schema
			m.ViewMode = "detail"
			m.updateViewMode(obj)
			m.applyLayout(true)
			m.PendingDetailNode = obj
			m.PendingDetailSchema = schema
			m.HasPendingDetailCard = true

			next, cmd := m.Update(msg)
			require.NotNil(t, cmd)
			_ = cmd()
			fm := next.(*Model)
			assert.False(t, fm.HasPendingDetailCard)
			assert.Nil(t, fm.PendingDetailNode)
			assert.Nil(t, fm.PendingDetailSchema)

			var (
				printed  bool
				printErr error
			)
			out := captureStdoutForTest(t, func() {
				printed, printErr = printPendingCLIExpr(fm)
			})
			require.NoError(t, printErr)
			assert.False(t, printed)
			assert.Empty(t, out)
		}
	})

	t.Run("hiddenFields and hidden ColumnHints omit secret fields and all-hidden returns false", func(t *testing.T) {
		obj := map[string]any{
			"name":   "hidden-demo",
			"secret": "top-secret-token",
			"note":   "visible-note",
			"credentials": []map[string]any{
				{"label": "primary", "token": "top-secret-token"},
			},
			"secretList": []map[string]any{
				{"token": "top-secret-token"},
			},
		}
		partialSchema := &DisplaySchema{
			Version: "v1",
			Detail: &DetailDisplayConfig{
				TitleField:   "name",
				HiddenFields: []string{"secret"},
				Sections: []DetailSection{
					{Title: "Details", Fields: []string{"secret", "note", "credentials", "secretList"}, Layout: DisplayLayoutTable},
				},
			},
			ColumnHints: map[string]formatter.ColumnHint{
				"note":  {Hidden: false},
				"token": {Hidden: true},
			},
		}

		m := InitialModel(obj)
		m.Root = obj
		m.Node = obj
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 80
		m.WinHeight = 24
		m.DisplaySchema = partialSchema
		m.ColumnHints = map[string]formatter.ColumnHint{
			"token": {Hidden: true},
		}
		m.ViewMode = "detail"
		m.updateViewMode(obj)
		m.applyLayout(true)

		next, cmd := m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
		require.NotNil(t, cmd)
		_ = cmd()
		fm := next.(*Model)
		assert.True(t, fm.HasPendingDetailCard)

		var (
			printed  bool
			printErr error
		)
		out := captureStdoutForTest(t, func() {
			printed, printErr = printPendingCLIExpr(fm)
		})
		require.NoError(t, printErr)
		assert.True(t, printed)
		assert.Contains(t, out, "visible-note")
		assert.Contains(t, out, "primary")
		assert.NotContains(t, out, "token")
		assert.NotContains(t, out, "top-secret-token")

		// HiddenFields-only exclusions (with zero ColumnHints) must also filter nested object-array columns.
		hiddenFieldsOnlySchema := &DisplaySchema{
			Version: "v1",
			Detail: &DetailDisplayConfig{
				TitleField:   "name",
				HiddenFields: []string{"secret", "token"},
				Sections: []DetailSection{
					{Title: "Details", Fields: []string{"note", "credentials"}, Layout: DisplayLayoutTable},
				},
			},
		}
		mHFOnly := InitialModel(obj)
		mHFOnly.Root = obj
		mHFOnly.Node = obj
		mHFOnly.NoColor = true
		mHFOnly.KeyMode = KeyModeVim
		mHFOnly.WinWidth = 80
		mHFOnly.WinHeight = 24
		mHFOnly.DisplaySchema = hiddenFieldsOnlySchema
		mHFOnly.ViewMode = "detail"
		mHFOnly.updateViewMode(obj)
		mHFOnly.applyLayout(true)

		nextHFOnly, cmdHFOnly := mHFOnly.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
		require.NotNil(t, cmdHFOnly)
		_ = cmdHFOnly()
		fmHFOnly := nextHFOnly.(*Model)
		var (
			printedHFOnly  bool
			printHFOnlyErr error
		)
		outHFOnly := captureStdoutForTest(t, func() {
			printedHFOnly, printHFOnlyErr = printPendingCLIExpr(fmHFOnly)
		})
		require.NoError(t, printHFOnlyErr)
		assert.True(t, printedHFOnly)
		assert.Contains(t, outHFOnly, "visible-note")
		assert.Contains(t, outHFOnly, "primary")
		assert.NotContains(t, outHFOnly, "token")
		assert.NotContains(t, outHFOnly, "top-secret-token")

		// A hidden TitleField (via HiddenFields or ColumnHints) must never leak into the card header.
		titleOnlyObj := map[string]any{
			"name":   "hidden-demo",
			"secret": "top-secret-token",
			"note":   "visible-note",
		}
		hiddenTitleSchema := &DisplaySchema{
			Version: "v1",
			Detail: &DetailDisplayConfig{
				TitleField:   "secret",
				HiddenFields: []string{"secret"},
				Sections: []DetailSection{
					{Title: "Details", Fields: []string{"note"}, Layout: DisplayLayoutTable},
				},
			},
		}
		mTitleHidden := InitialModel(titleOnlyObj)
		mTitleHidden.Root = titleOnlyObj
		mTitleHidden.Node = titleOnlyObj
		mTitleHidden.NoColor = true
		mTitleHidden.KeyMode = KeyModeVim
		mTitleHidden.WinWidth = 80
		mTitleHidden.WinHeight = 24
		mTitleHidden.DisplaySchema = hiddenTitleSchema
		mTitleHidden.ViewMode = "detail"
		mTitleHidden.updateViewMode(titleOnlyObj)
		mTitleHidden.applyLayout(true)

		nextTH, cmdTH := mTitleHidden.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
		require.NotNil(t, cmdTH)
		_ = cmdTH()
		fmTH := nextTH.(*Model)
		var (
			printedTH  bool
			printTHErr error
		)
		outTH := captureStdoutForTest(t, func() {
			printedTH, printTHErr = printPendingCLIExpr(fmTH)
		})
		require.NoError(t, printTHErr)
		assert.True(t, printedTH)
		assert.Contains(t, outTH, "visible-note")
		assert.NotContains(t, outTH, "top-secret-token")

		hintHiddenTitleSchema := &DisplaySchema{
			Version: "v1",
			Detail: &DetailDisplayConfig{
				TitleField: "secret",
				Sections: []DetailSection{
					{Title: "Details", Fields: []string{"note"}, Layout: DisplayLayoutTable},
				},
			},
		}
		mHintTH := InitialModel(titleOnlyObj)
		mHintTH.Root = titleOnlyObj
		mHintTH.Node = titleOnlyObj
		mHintTH.NoColor = true
		mHintTH.KeyMode = KeyModeVim
		mHintTH.WinWidth = 80
		mHintTH.WinHeight = 24
		mHintTH.DisplaySchema = hintHiddenTitleSchema
		mHintTH.ColumnHints = map[string]formatter.ColumnHint{
			"secret": {Hidden: true},
		}
		mHintTH.ViewMode = "detail"
		mHintTH.updateViewMode(titleOnlyObj)
		mHintTH.applyLayout(true)

		nextHTH, cmdHTH := mHintTH.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
		require.NotNil(t, cmdHTH)
		_ = cmdHTH()
		fmHTH := nextHTH.(*Model)
		var (
			printedHTH  bool
			printHTHErr error
		)
		outHTH := captureStdoutForTest(t, func() {
			printedHTH, printHTHErr = printPendingCLIExpr(fmHTH)
		})
		require.NoError(t, printHTHErr)
		assert.True(t, printedHTH)
		assert.Contains(t, outHTH, "visible-note")
		assert.NotContains(t, outHTH, "top-secret-token")

		// An all-hidden detail card (even with TitleField, CollectionTitle, and Icon)
		// must emit nothing and never fall back to a raw table exposing hidden fields.
		allHiddenSchema := &DisplaySchema{
			Version:         "v1",
			Icon:            "*",
			CollectionTitle: "Secrets",
			Detail: &DetailDisplayConfig{
				TitleField:   "secret",
				HiddenFields: []string{"name", "secret", "note", "credentials", "secretList"},
				Sections: []DetailSection{
					{Title: "Details", Fields: []string{"secret", "note", "credentials", "secretList"}, Layout: DisplayLayoutTable},
				},
			},
		}
		mAll := InitialModel(obj)
		mAll.Root = obj
		mAll.Node = obj
		mAll.NoColor = true
		mAll.KeyMode = KeyModeVim
		mAll.WinWidth = 80
		mAll.WinHeight = 24
		mAll.DisplaySchema = allHiddenSchema
		mAll.ColumnHints = map[string]formatter.ColumnHint{
			"secret": {Hidden: true},
			"note":   {Hidden: true},
		}
		mAll.ViewMode = "detail"
		mAll.updateViewMode(obj)
		mAll.applyLayout(true)

		nextAll, cmdAll := mAll.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
		require.NotNil(t, cmdAll)
		_ = cmdAll()
		fmAll := nextAll.(*Model)
		assert.True(t, fmAll.HasPendingDetailCard)

		var (
			printedAll  bool
			printAllErr error
		)
		outAll := captureStdoutForTest(t, func() {
			printedAll, printAllErr = printPendingCLIExpr(fmAll)
		})
		require.NoError(t, printAllErr)
		assert.False(t, printedAll)
		assert.Empty(t, outAll)
		assert.NotContains(t, outAll, "top-secret-token")
	})

	t.Run("escapes terminal control chars across color modes while preserving tabs and newlines", func(t *testing.T) {
		ctrlObj := map[string]any{
			"name":        "title\x1b[2J\x07",
			"description": "para\tcol\nline2\x1b[31m\u009b",
			"content":     "# comment\x1b[2J\n\tindented\tcode\x07",
		}
		for _, noColor := range []bool{true, false} {
			t.Run(fmt.Sprintf("noColor_%v", noColor), func(t *testing.T) {
				m := InitialModel(ctrlObj)
				m.Root = ctrlObj
				m.Node = ctrlObj
				m.NoColor = noColor
				m.KeyMode = KeyModeVim
				m.WinWidth = 80
				m.WinHeight = 24
				m.DisplaySchema = schema
				m.ViewMode = "detail"
				m.updateViewMode(ctrlObj)
				m.applyLayout(true)

				next, cmd := m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
				require.NotNil(t, cmd)
				_ = cmd()
				fm := next.(*Model)
				assert.True(t, fm.HasPendingDetailCard)

				var (
					printed  bool
					printErr error
				)
				out := captureStdoutForTest(t, func() {
					printed, printErr = printPendingCLIExpr(fm)
				})
				require.NoError(t, printErr)
				assert.True(t, printed)

				if noColor {
					assert.NotContains(t, out, "\x1b")
				} else {
					assert.Contains(t, out, "\x1b[", "colored output should retain theme styling")
				}
				assert.NotContains(t, out, "\x1b[2J")
				assert.NotContains(t, out, "\x1b[31m")
				assert.NotContains(t, out, "\x07")
				assert.NotContains(t, out, "\u009b")

				plain := stripANSI(out)
				assert.Contains(t, plain, `title\x1b[2J\a`)
				assert.Contains(t, plain, "para\tcol\n")
				assert.Contains(t, plain, `line2\x1b[31m\u009b`)
				assert.Contains(t, plain, "# comment\\x1b[2J\n")
				assert.NotContains(t, plain, `\t`)
				if noColor {
					assert.Contains(t, plain, "\tindented\tcode\\a")
				} else {
					assert.Contains(t, plain, "    indented    code\\a")
				}
			})
		}
	})

	t.Run("propagates stdout write errors and preserves partial writes across all branches", func(t *testing.T) {
		errBroken := errors.New("broken pipe")
		detailObj := items[0].(map[string]any)

		branches := []struct {
			name  string
			setup func() *Model
		}{
			{
				name: "detail card",
				setup: func() *Model {
					m := InitialModel(detailObj)
					m.NoColor = true
					m.WinWidth = 80
					m.PendingDetailNode = detailObj
					m.PendingDetailSchema = schema
					m.HasPendingDetailCard = true
					return &m
				},
			},
			{
				name: "filtered node",
				setup: func() *Model {
					m := InitialModel(detailObj)
					m.NoColor = true
					m.PendingCLINode = detailObj
					m.HasPendingCLINode = true
					return &m
				},
			},
			{
				name: "expression",
				setup: func() *Model {
					m := InitialModel(detailObj)
					m.Root = detailObj
					m.Node = detailObj
					m.NoColor = true
					m.PendingCLIExpr = "_.name"
					return &m
				},
			},
		}

		for _, br := range branches {
			for _, partial := range []int{0, 4} {
				t.Run(fmt.Sprintf("%s_partial_%d", br.name, partial), func(t *testing.T) {
					w := &failingTestWriter{bytesWritten: partial, err: errBroken}
					printed, err := printPendingCLIExprTo(br.setup(), w)
					require.Error(t, err)
					assert.ErrorIs(t, err, errBroken)
					assert.Equal(t, partial > 0, printed)
				})
			}
		}
	})

	t.Run("concurrent SetCLIOutputRenderer and output rendering is race-free", func(t *testing.T) {
		t.Cleanup(func() { SetCLIOutputRenderer(nil) })

		var wg sync.WaitGroup
		for i := range 8 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for iter := range 25 {
					if (id+iter)%2 == 0 {
						SetCLIOutputRenderer(func(_ interface{}, _ bool) string {
							return "custom\n"
						})
					} else {
						SetCLIOutputRenderer(nil)
					}
					_ = hasCustomCLIOutputRenderer()
					_ = renderCLIOutput(map[string]any{"k": "v"}, true)
				}
			}(i)
		}
		wg.Wait()
	})
}

func TestInteractiveDetailTitleMatchesStaticRenderDetailCard(t *testing.T) {
	schema := &DisplaySchema{
		Version:         "v1",
		Icon:            "📐",
		CollectionTitle: "Actions",
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Fields: []string{"kind", "status"}, Layout: DisplayLayoutInline},
			},
		},
	}

	t.Run("renders x-kvx-icon in interactive detail panel border identically to RenderDetailCard", func(t *testing.T) {
		obj := map[string]any{
			"name":   "transform",
			"kind":   "cel",
			"status": "ready",
		}
		staticCard := RenderDetailCard(obj, schema, StaticCardOptions{
			Width:    80,
			NoColor:  true,
			Bordered: true,
		})
		interactiveSnap := RenderModelSnapshot(obj, ModelSnapshotConfig{
			Width:   80,
			Height:  16,
			NoColor: true,
			Configure: func(m *Model) {
				m.DisplaySchema = schema
			},
		})
		assert.Contains(t, staticCard, "📐 transform")
		assert.Contains(t, interactiveSnap, "📐 transform")
	})

	t.Run("falls back to CollectionTitle with x-kvx-icon when TitleField value is empty", func(t *testing.T) {
		obj := map[string]any{
			"kind":   "cel",
			"status": "ready",
		}
		staticCard := RenderDetailCard(obj, schema, StaticCardOptions{
			Width:    80,
			NoColor:  true,
			Bordered: true,
		})
		interactiveSnap := RenderModelSnapshot(obj, ModelSnapshotConfig{
			Width:   80,
			Height:  16,
			NoColor: true,
			Configure: func(m *Model) {
				m.DisplaySchema = schema
			},
		})
		assert.Contains(t, staticCard, "📐 Actions")
		assert.Contains(t, interactiveSnap, "📐 Actions")
	})
}
