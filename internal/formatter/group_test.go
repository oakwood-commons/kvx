package formatter

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPartitionColumnarGroups_FirstSeenOrderAndEmptyLabel(t *testing.T) {
	t.Parallel()

	columns := []string{"category", "check", "status"}
	rows := [][]string{
		{"CLI", "binary", "pass"},
		{"Config", "schema", "pass"},
		{"CLI", "version", "pass"},
		{"Auth\x1b[31m", "token", "warn"},
		{"   ", "misc", "pass"},
	}

	groups, ok := PartitionColumnarGroups(columns, rows, "category")
	require.True(t, ok)
	require.Len(t, groups, 4)

	assert.Equal(t, "CLI", groups[0].Label)
	assert.Equal(t, []int{0, 2}, groups[0].Indices)
	assert.Equal(t, "Config", groups[1].Label)
	assert.Equal(t, []int{1}, groups[1].Indices)
	assert.Equal(t, `Auth\x1b[31m`, groups[2].Label)
	assert.Equal(t, []int{3}, groups[2].Indices)
	assert.Equal(t, DefaultEmptyGroupLabel, groups[3].Label)
	assert.Equal(t, []int{4}, groups[3].Indices)

	nilGroups, ok := PartitionColumnarGroups(columns, rows, "missing")
	assert.False(t, ok)
	assert.Nil(t, nilGroups)

	nilGroups, ok = PartitionColumnarGroups(columns, rows, "")
	assert.False(t, ok)
	assert.Nil(t, nilGroups)
}

func TestRenderColumnarTableWith_GroupedAlignmentAndKeepColumn(t *testing.T) {
	t.Parallel()

	columns := []string{"category", "check", "status", "detail"}
	rows := [][]string{
		{"CLI", "bin", "pass", "found at /usr/local/bin/kvx"},
		{"Auth", "oidc-session-token-refresh", "warn", "ok"},
		{"CLI", "cfg", "pass", "loaded defaults"},
	}

	t.Run("shared column widths align across groups and hide groupBy column by default", func(t *testing.T) {
		t.Parallel()
		out := RenderColumnarTableWith(columns, rows, ColumnarOptions{
			NoColor:        true,
			TotalWidth:     90,
			RowNumberStyle: "numbered",
			GroupByField:   "category",
			SummaryFooter:  "2 passed, 1 warning, 0 failed (42ms)",
		}, CurrentRenderStyles())

		assert.NotContains(t, out, "\x1b")
		assert.Contains(t, out, "── CLI ")
		assert.Contains(t, out, "── Auth ")
		assert.Contains(t, out, "2 passed, 1 warning, 0 failed (42ms)")
		assert.NotContains(t, strings.Split(out, "\n")[0], "category")

		// Verify first-seen group order: CLI header appears before Auth header.
		assert.Less(t, strings.Index(out, "── CLI "), strings.Index(out, "── Auth "))

		// Verify shared column alignment across groups: "pass" in CLI rows and "warn" in Auth row
		// start at the exact same horizontal column offset.
		var statusOffsets []int
		for _, line := range strings.Split(out, "\n") {
			if strings.Contains(line, "passed") {
				continue
			}
			for _, token := range []string{"pass", "warn"} {
				if idx := strings.Index(line, token); idx >= 0 {
					statusOffsets = append(statusOffsets, idx)
				}
			}
		}
		require.Len(t, statusOffsets, 3)
		assert.Equal(t, statusOffsets[0], statusOffsets[1], "status column must align within group")
		assert.Equal(t, statusOffsets[0], statusOffsets[2], "status column must align across groups")
	})

	t.Run("KeepGroupColumn and explicit ColumnOrder keep groupBy column", func(t *testing.T) {
		t.Parallel()
		keptByFlag := RenderColumnarTableWith(columns, rows, ColumnarOptions{
			NoColor:         true,
			TotalWidth:      90,
			RowNumberStyle:  "none",
			GroupByField:    "category",
			KeepGroupColumn: true,
		}, CurrentRenderStyles())
		assert.Contains(t, strings.Split(keptByFlag, "\n")[0], "category")

		keptByOrder := RenderColumnarTableWith(columns, rows, ColumnarOptions{
			NoColor:        true,
			TotalWidth:     90,
			RowNumberStyle: "index",
			ColumnOrder:    []string{"category", "check", "status"},
			GroupByField:   "category",
		}, CurrentRenderStyles())
		assert.Contains(t, strings.Split(keptByOrder, "\n")[0], "category")
		assert.Contains(t, keptByOrder, "[0]")
		assert.Contains(t, keptByOrder, "[2]")
		assert.Contains(t, keptByOrder, "[1]")
	})

	t.Run("sole visible column is preserved even when matching GroupByField", func(t *testing.T) {
		t.Parallel()
		singleColOut := RenderColumnarTableWith(
			[]string{"category"},
			[][]string{{"CLI"}, {"Auth"}},
			ColumnarOptions{
				NoColor:        true,
				TotalWidth:     40,
				RowNumberStyle: "none",
				GroupByField:   "category",
			},
			CurrentRenderStyles(),
		)
		assert.Contains(t, singleColOut, "category")
		assert.Contains(t, singleColOut, "── CLI ")
		assert.Contains(t, singleColOut, "── Auth ")
	})

	t.Run("colored output styles group headers and summary footer", func(t *testing.T) {
		t.Parallel()
		styles := StylesFromColors(TableColors{
			StatusColor:    lipgloss.Color("81"),
			SeparatorColor: lipgloss.Color("240"),
			FooterFG:       lipgloss.Color("244"),
		})
		colored := RenderColumnarTableWith(columns, rows, ColumnarOptions{
			NoColor:        false,
			TotalWidth:     80,
			RowNumberStyle: "none",
			GroupByField:   "category",
			SummaryFooter:  "3 checks completed",
		}, styles)
		assert.Contains(t, colored, "CLI")
		assert.Contains(t, colored, "Auth")
		assert.Contains(t, colored, "3 checks completed")
	})

	t.Run("long group label widens headerBound past narrow non-flex columns without premature truncation", func(t *testing.T) {
		t.Parallel()
		narrowColsOut := RenderColumnarTableWith(
			[]string{"category", "ok"},
			[][]string{
				{"Authentication & Identity", "y"},
				{"Networking", "n"},
			},
			ColumnarOptions{
				NoColor:        true,
				TotalWidth:     60,
				RowNumberStyle: "none",
				GroupByField:   "category",
			},
			CurrentRenderStyles(),
		)
		assert.Contains(t, narrowColsOut, "── Authentication & Identity")
	})
}

func TestCalculateColumnWidths_SurplusReclaimedByPriorityBeforeFlexPadding(t *testing.T) {
	t.Parallel()

	t.Run("high-priority MaxWidth column reclaims unused flex width without clipping", func(t *testing.T) {
		t.Parallel()
		columns := []string{"check", "status", "message"}
		rows := [][]string{
			{"authentication-token-issuer", "pass", "valid session"},
		}
		hints := []ColumnHint{
			{MaxWidth: 18, Priority: 20},
			{MaxWidth: 6, Priority: 15},
			{Flex: true, Priority: 5},
		}

		// Available width 84 -> usableWidth = 80.
		// Natural widths: check=27, status=6, message=13 (total=46 <= 80).
		// check should reclaim 9 chars from unused flex padding to reach full 27!
		widths := calculateColumnWidths(columns, rows, 84, hints)
		require.Len(t, widths, 3)
		assert.Equal(t, 27, widths[0], "MaxWidth-clipped high-priority column should reclaim unused width")
		assert.Equal(t, 6, widths[1])
		assert.Equal(t, 47, widths[2], "flex column absorbs remaining trailing width")
	})

	t.Run("multiple MaxWidth-clipped columns reclaim surplus in descending Priority order", func(t *testing.T) {
		t.Parallel()
		columns := []string{"primary", "secondary", "notes"}
		rows := [][]string{
			{"primary-identifier-twenty-eight!", "secondary-long-value-here", "short note"},
		}
		// Natural widths: primary=32, secondary=25, notes=10.
		// Initial capped: primary=15 (deficit 17), secondary=12 (deficit 13), notes=5 (needs +5 for natural=10).
		// With availableWidth=52 -> sep=4 -> usableWidth=48.
		// Initial sum = 32 -> surplus = 16.
		// Stage 1: notes gets +5 -> 10 (remaining = 11).
		// Stage 2: primary (Priority 30 > 10) gets all +11 -> 26; secondary stays at 12.
		hints := []ColumnHint{
			{MaxWidth: 15, Priority: 30},
			{MaxWidth: 12, Priority: 10},
			{Flex: true, Priority: 1},
		}
		widths := calculateColumnWidths(columns, rows, 52, hints)
		require.Len(t, widths, 3)
		assert.Equal(t, 26, widths[0], "higher-priority clipped column must reclaim surplus first")
		assert.Equal(t, 12, widths[1], "lower-priority clipped column waits until higher-priority reaches natural width")
		assert.Equal(t, 10, widths[2], "flex column retains its natural content width")
	})

	t.Run("flex column with genuinely wide content is not starved by MaxWidth reclaim", func(t *testing.T) {
		t.Parallel()
		columns := []string{"check", "message"}
		rows := [][]string{
			{"authentication-token-issuer", strings.Repeat("x", 90)},
		}
		hints := []ColumnHint{
			{MaxWidth: 18, Priority: 20},
			{Flex: true, Priority: 5},
		}
		// usableWidth = 78; message needs 90, so zero unused width remains after Stage 1.
		widths := calculateColumnWidths(columns, rows, 80, hints)
		require.Len(t, widths, 2)
		assert.Equal(t, 18, widths[0], "MaxWidth still caps column when flex content fills row")
		assert.Equal(t, 60, widths[1])
	})

	t.Run("HardMaxWidth prevents surplus reclamation even when flex column leaves unused space", func(t *testing.T) {
		t.Parallel()
		columns := []string{"artifact", "digest"}
		rows := [][]string{
			{"cli-darwin-arm64.tar.gz", "sha256:abc"},
		}
		hints := []ColumnHint{
			{MaxWidth: 16, HardMaxWidth: true, Priority: 20},
			{Flex: true, Priority: 5},
		}
		widths := calculateColumnWidths(columns, rows, 80, hints)
		require.Len(t, widths, 2)
		assert.Equal(t, 16, widths[0], "HardMaxWidth must stay capped at 16")
		assert.Equal(t, 62, widths[1], "flex column absorbs remaining width")
	})

	t.Run("HardMaxWidth column shrunk proportionally never reclaims past MaxWidth", func(t *testing.T) {
		t.Parallel()
		columns := []string{"first", "second", "third"}
		rows := [][]string{
			{strings.Repeat("a", 100), strings.Repeat("b", 200), "c"},
		}
		hints := []ColumnHint{
			{MaxWidth: 80, HardMaxWidth: true},
			{},
			{Flex: true},
		}
		widths := calculateColumnWidths(columns, rows, 200, hints)
		require.Len(t, widths, 3)
		assert.LessOrEqual(t, widths[0], 80, "HardMaxWidth column must never exceed MaxWidth after proportional shrink")
	})
}

func TestFormatAsListWith_GroupedAndSummaryFooter(t *testing.T) {
	t.Parallel()

	items := []any{
		map[string]any{"category": "CLI", "check": "binary", "status": "pass"},
		map[string]any{"category": "Auth", "check": "token", "status": "warn"},
		map[string]any{"category": "CLI", "check": "version", "status": "pass"},
	}

	out := FormatAsListWith(items, ListOptions{
		NoColor:       true,
		ArrayStyle:    "numbered",
		GroupByField:  "category",
		SummaryFooter: "2 passed, 1 warning",
		Width:         50,
	}, CurrentRenderStyles())

	assert.NotContains(t, out, "\x1b")
	assert.Contains(t, out, "── CLI ")
	assert.Contains(t, out, "── Auth ")
	assert.Less(t, strings.Index(out, "── CLI "), strings.Index(out, "── Auth "))
	assert.NotContains(t, out, "category: ")
	assert.Contains(t, out, "2 passed, 1 warning")

	// Scalar and scalar-array inputs never append SummaryFooter.
	scalarOut := FormatAsListWith("plain-scalar", ListOptions{
		NoColor:       true,
		SummaryFooter: "should-not-appear",
	}, CurrentRenderStyles())
	assert.NotContains(t, scalarOut, "should-not-appear")

	scalarSliceOut := FormatAsListWith([]any{"one", "two"}, ListOptions{
		NoColor:       true,
		SummaryFooter: "should-not-appear",
	}, CurrentRenderStyles())
	assert.NotContains(t, scalarSliceOut, "should-not-appear")

	assert.Empty(t, FormatAsListWith([]string{}, ListOptions{
		NoColor:       true,
		SummaryFooter: "should-not-appear",
	}, CurrentRenderStyles()))
	assert.Empty(t, FormatAsListWith([0]int{}, ListOptions{
		NoColor:       true,
		SummaryFooter: "should-not-appear",
	}, CurrentRenderStyles()))
	assert.Empty(t, FormatAsListWith([]*string{}, ListOptions{
		NoColor:       true,
		SummaryFooter: "should-not-appear",
	}, CurrentRenderStyles()))
	assert.Equal(t, "0 items\n", FormatAsListWith([]map[string]any{}, ListOptions{
		NoColor:       true,
		SummaryFooter: "0 items",
	}, CurrentRenderStyles()))

	// Under OmitEmpty: true, an item whose only non-empty property is GroupByField
	// falls back to rendering that property rather than silently dropping the item/group.
	sparseItems := []any{
		map[string]any{"category": "CLI", "detail": ""},
		map[string]any{"category": "Auth", "detail": "token ok"},
	}
	sparseOut := FormatAsListWith(sparseItems, ListOptions{
		NoColor:         true,
		ArrayStyle:      "numbered",
		GroupByField:    "category",
		ExplicitKeepSet: true,
		KeepGroupColumn: false,
		OmitEmpty:       true,
	}, CurrentRenderStyles())
	assert.Contains(t, sparseOut, "── CLI")
	assert.Contains(t, sparseOut, "category: CLI")
	assert.Contains(t, sparseOut, "── Auth")
	assert.Contains(t, sparseOut, "detail: token ok")
	assert.NotContains(t, sparseOut, "category: Auth")

	// ExplicitKeepSet: true with KeepGroupColumn: false ignores schema-derived ColumnOrder/SelectColumns.
	derivedOrderOut := FormatAsListWith(items, ListOptions{
		NoColor:         true,
		ArrayStyle:      "numbered",
		ColumnOrder:     []string{"check", "category", "status"},
		SelectColumns:   []string{"check", "category", "status"},
		GroupByField:    "category",
		ExplicitKeepSet: true,
		KeepGroupColumn: false,
	}, CurrentRenderStyles())
	assert.NotContains(t, derivedOrderOut, "category: ")
}

func TestAppendSummaryFooter_WrappingAndControlCharEscaping(t *testing.T) {
	t.Parallel()

	styles := CurrentRenderStyles()
	wrapped := AppendSummaryFooter(
		"╭─ kvx ─╮\n│ ok    │\n╰───────╯\n",
		"12 passed, 1 warning, 0 failed\x1b]52;c;evil\x07 (supercalifragilistic)",
		true,
		18,
		true,
		styles,
	)
	assert.NotContains(t, wrapped, "\x1b]52;")
	assert.Contains(t, strings.ReplaceAll(wrapped, "\n", ""), `\x1b]52;c;evil\a`)
	lines := strings.Split(strings.TrimRight(wrapped, "\n"), "\n")
	for _, line := range lines[3:] {
		assert.LessOrEqual(t, lipgloss.Width(line), 18, "wrapped footer line exceeded width: %q", line)
	}
}

func BenchmarkRenderColumnarTableWith_Grouped(b *testing.B) {
	columns := []string{"category", "check", "status", "duration"}
	rows := [][]string{
		{"CLI", "binary", "pass", "12ms"},
		{"Config", "schema", "pass", "8ms"},
		{"CLI", "plugins", "pass", "19ms"},
		{"Auth", "oidc-token", "warn", "45ms"},
	}
	opts := ColumnarOptions{
		NoColor:        false,
		TotalWidth:     90,
		RowNumberStyle: "numbered",
		GroupByField:   "category",
		SummaryFooter:  "3 passed, 1 warning (84ms)",
	}
	styles := CurrentRenderStyles()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = RenderColumnarTableWith(columns, rows, opts, styles)
	}
}
