package formatter

import (
	"encoding/json"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFormatSemanticValue_Bytes(t *testing.T) {
	bytesHint := ColumnHint{Format: SemanticFormatBytes}

	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "zero bytes", raw: "0", want: "0 B"},
		{name: "zero float bytes", raw: "0.0", want: "0 B"},
		{name: "single byte", raw: "1", want: "1 B"},
		{name: "sub-kilobyte integer", raw: "932", want: "932 B"},
		{name: "999 bytes", raw: "999", want: "999 B"},
		{name: "fractional bytes round down", raw: "999.4", want: "999 B"},
		{name: "fractional bytes rollover to KB", raw: "999.5", want: "1.0 KB"},
		{name: "exact 1 KB", raw: "1000", want: "1.0 KB"},
		{name: "1.5 KB", raw: "1500", want: "1.5 KB"},
		{name: "upper KB boundary before rollover", raw: "999949", want: "999.9 KB"},
		{name: "KB rollover to 1.0 MB", raw: "999950", want: "1.0 MB"},
		{name: "2.5 MB", raw: "2500000", want: "2.5 MB"},
		{name: "1.2 GB", raw: "1200000000", want: "1.2 GB"},
		{name: "1.0 TB", raw: "1000000000000", want: "1.0 TB"},
		{name: "1.0 PB", raw: "1000000000000000", want: "1.0 PB"},
		{name: "1.0 EB", raw: "1000000000000000000", want: "1.0 EB"},
		{name: "scientific notation float", raw: "1.5e6", want: "1.5 MB"},
		{name: "json.Number string", raw: json.Number("2500000").String(), want: "2.5 MB"},
		{name: "surrounding whitespace trimmed", raw: " 932 ", want: "932 B"},
		{name: "positive sign accepted", raw: "+1500", want: "1.5 KB"},
		{name: "negative integer falls back to raw", raw: "-1", want: "-1"},
		{name: "negative zero falls back to raw", raw: "-0", want: "-0"},
		{name: "negative float falls back to raw", raw: "-1024.5", want: "-1024.5"},
		{name: "NaN falls back to raw", raw: "NaN", want: "NaN"},
		{name: "lowercase nan falls back to raw", raw: "nan", want: "nan"},
		{name: "positive Inf falls back to raw", raw: "+Inf", want: "+Inf"},
		{name: "bare Inf falls back to raw", raw: "Inf", want: "Inf"},
		{name: "negative Inf falls back to raw", raw: "-Inf", want: "-Inf"},
		{name: "hex float rejected", raw: "0x1p10", want: "0x1p10"},
		{name: "underscore literal rejected", raw: "1_000", want: "1_000"},
		{name: "overflowing exponent falls back to raw", raw: "1e300", want: "1e300"},
		{name: "non-numeric text falls back to raw", raw: "n/a", want: "n/a"},
		{name: "already formatted text falls back to raw", raw: "1.5 KB", want: "1.5 KB"},
		{name: "empty string returns empty", raw: "", want: ""},
		{name: "whitespace-only string returns unchanged", raw: "   ", want: "   "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, FormatSemanticValue(tt.raw, bytesHint, true))
			assert.Equal(t, tt.want, FormatSemanticValue(tt.raw, bytesHint, false))
		})
	}
}

func TestSemanticFormatBytes_StylingAndColumnarAlignment(t *testing.T) {
	styles := StylesFromColors(TableColors{
		ValueColor: lipgloss.Color("252"),
	})
	bytesHint := ColumnHint{
		Format: SemanticFormatBytes,
		Align:  "right",
	}

	plain := StyleSemanticCell("  1.5 KB", "1500", bytesHint, true, styles)
	assert.Equal(t, "  1.5 KB", plain)
	assert.NotContains(t, plain, "\x1b")

	colored := StyleSemanticCell("  1.5 KB", "1500", bytesHint, false, styles)
	assert.Equal(t, styles.Value.Render("  1.5 KB"), colored)

	columns := []string{"artifact", "size"}
	rows := [][]string{
		{"alpha.tar.gz", "932"},
		{"bundle.tar.gz", "2500000"},
		{"corrupt.tar.gz", "-1"},
	}
	hints := map[string]ColumnHint{
		"size": bytesHint,
	}

	naturalW := CalculateNaturalColumnarWidthWithHints(columns, rows, false, len(rows), hints, nil)
	// "corrupt.tar.gz" (14) + sep (2) + "2.5 MB" (6) = 22
	assert.Equal(t, 22, naturalW)

	out := RenderColumnarTableWith(columns, rows, ColumnarOptions{
		NoColor:        true,
		TotalWidth:     40,
		RowNumberStyle: "none",
		ColumnHints:    hints,
	}, styles)

	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	require.Len(t, lines, 5)
	// "2.5 MB" is 6 chars, so "932 B" (5 chars) and "-1" (2 chars) are left-padded to right-align.
	assert.True(t, strings.HasSuffix(lines[2], "  932 B"), "expected right-aligned '932 B', got %q", lines[2])
	assert.True(t, strings.HasSuffix(lines[3], "2.5 MB"), "expected right-aligned '2.5 MB', got %q", lines[3])
	assert.True(t, strings.HasSuffix(lines[4], "    -1"), "expected right-aligned fallback '-1', got %q", lines[4])
}
