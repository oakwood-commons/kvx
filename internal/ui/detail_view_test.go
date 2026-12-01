package ui

import (
	"fmt"
	"strings"
	"sync"
	"testing"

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
