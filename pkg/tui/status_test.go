package tui

import (
	"strings"
	"sync"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oakwood-commons/kvx/internal/ui"
)

func TestStatusGlyph_SingleCellUnicodeAndASCIIFallbacks(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		kind      StatusKind
		wantGlyph string
		wantASCII string
	}{
		{name: "ok", kind: StatusOK, wantGlyph: "✓", wantASCII: "[ok]"},
		{name: "fail", kind: StatusFail, wantGlyph: "✗", wantASCII: "[fail]"},
		{name: "warn", kind: StatusWarn, wantGlyph: "!", wantASCII: "[warn]"},
		{name: "skip", kind: StatusSkip, wantGlyph: "○", wantASCII: "[skip]"},
		{name: "info", kind: StatusInfo, wantGlyph: "i", wantASCII: "[info]"},
		{name: "unknown", kind: StatusKind("custom"), wantGlyph: "?", wantASCII: "[?]"},
		{name: "empty", kind: StatusKind(""), wantGlyph: "?", wantASCII: "[?]"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			unicodeGlyph := StatusGlyph(tc.kind, false)
			assert.Equal(t, tc.wantGlyph, unicodeGlyph)
			assert.Equal(t, 1, lipgloss.Width(unicodeGlyph), "Unicode glyph %q must have single-cell width", unicodeGlyph)
			assert.NotContains(t, unicodeGlyph, "\x1b")

			asciiGlyph := StatusGlyph(tc.kind, true)
			assert.Equal(t, tc.wantASCII, asciiGlyph)
			assert.NotContains(t, asciiGlyph, "\x1b")
			for _, r := range asciiGlyph {
				assert.True(t, r >= 0x20 && r < 0x7f, "NoColor fallback %q must be printable 7-bit ASCII, got %U", asciiGlyph, r)
			}
		})
	}
}

func TestRenderEmptyState_BasicNoColorAndDefaults(t *testing.T) {
	t.Parallel()

	t.Run("noColor renders plain title and indented hint with zero ANSI", func(t *testing.T) {
		t.Parallel()

		out := RenderEmptyState("No solutions found", "Run 'mycli init' to create one.", WithEmptyStateNoColor(true))
		assert.Equal(t, "No solutions found\n  Run 'mycli init' to create one.\n", out)
		assert.NotContains(t, out, "\x1b")
	})

	t.Run("noColor strips embedded ANSI from caller inputs", func(t *testing.T) {
		t.Parallel()

		out := RenderEmptyState("\x1b[31mNo items\x1b[0m", "\x1b[32mTry again\x1b[0m", WithEmptyStateNoColor(true))
		assert.Equal(t, "No items\n  Try again\n", out)
		assert.NotContains(t, out, "\x1b")
	})

	t.Run("empty title falls back to No items and empty hint omits second line", func(t *testing.T) {
		t.Parallel()

		out := RenderEmptyState("   ", "", WithEmptyStateNoColor(true))
		assert.Equal(t, "No items\n", out)

		outWithHint := RenderEmptyState("", "Create a record first.", WithEmptyStateNoColor(true))
		assert.Equal(t, "No items\n  Create a record first.\n", outWithHint)
	})

	t.Run("nil option is ignored safely", func(t *testing.T) {
		t.Parallel()

		out := RenderEmptyState("Nothing here", "", nil, WithEmptyStateNoColor(true))
		assert.Equal(t, "Nothing here\n", out)
	})
}

func TestRenderEmptyState_ThemesStatusGlyphAndWrapping(t *testing.T) {
	t.Parallel()

	t.Run("themed output via Theme and ThemeName does not mutate global theme", func(t *testing.T) {
		t.Parallel()

		customTheme := Theme{
			KeyColor:      lipgloss.Color("81"),
			HelpValue:     lipgloss.Color("245"),
			StatusSuccess: lipgloss.Color("114"),
			StatusError:   lipgloss.Color("203"),
			StatusColor:   lipgloss.Color("214"),
		}

		styled := RenderEmptyState("No results", "Broaden your filter.", WithEmptyStateTheme(customTheme))
		assert.Contains(t, styled, "\x1b[")
		assert.Equal(t, "No results\n  Broaden your filter.\n", ansi.Strip(styled))

		warm := RenderEmptyState("No results", "Broaden your filter.", WithEmptyStateThemeName("warm"))
		cool := RenderEmptyState("No results", "Broaden your filter.", WithEmptyStateThemeName("cool"))
		assert.Contains(t, warm, "\x1b[")
		assert.Contains(t, cool, "\x1b[")
		assert.NotEqual(t, warm, cool)
		assert.Equal(t, ansi.Strip(warm), ansi.Strip(cool))
	})

	t.Run("theme fallback colors apply when KeyColor and HelpValue are nil", func(t *testing.T) {
		t.Parallel()

		minimalTheme := Theme{
			HeaderFG: lipgloss.Color("81"),
			FooterFG: lipgloss.Color("244"),
		}
		out := RenderEmptyState("Empty", "Hint", WithEmptyStateTheme(minimalTheme), WithEmptyStateStatus(StatusSkip))
		assert.Contains(t, out, "\x1b[")
		assert.Equal(t, "○ Empty\n  Hint\n", ansi.Strip(out))
	})

	t.Run("status glyph prefix in color and NoColor modes", func(t *testing.T) {
		t.Parallel()

		for _, kind := range []StatusKind{StatusOK, StatusFail, StatusWarn, StatusSkip, StatusInfo} {
			colored := RenderEmptyState("Empty list", "Add an item.", WithEmptyStateStatus(kind))
			plain := ansi.Strip(colored)
			assert.True(t, strings.HasPrefix(plain, StatusGlyph(kind, false)+" Empty list\n"),
				"expected Unicode glyph prefix for %q, got %q", kind, plain)

			noColor := RenderEmptyState("Empty list", "Add an item.", WithEmptyStateStatus(kind), WithEmptyStateNoColor(true))
			assert.NotContains(t, noColor, "\x1b")
			assert.True(t, strings.HasPrefix(noColor, StatusGlyph(kind, true)+" Empty list\n"),
				"expected ASCII glyph prefix for %q, got %q", kind, noColor)
		}
	})

	t.Run("width wraps title and multiline hint cleanly within column budget", func(t *testing.T) {
		t.Parallel()

		const maxW = 24
		out := RenderEmptyState(
			"No matching catalog entries found",
			"Run 'kvx --where ...' to adjust filters.\n\nOr pass -o json for raw output.",
			WithEmptyStateNoColor(true),
			WithEmptyStateStatus(StatusInfo),
			WithEmptyStateWidth(maxW),
		)
		require.True(t, strings.HasSuffix(out, "\n"))
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		require.Greater(t, len(lines), 3)
		for _, line := range lines {
			assert.LessOrEqual(t, lipgloss.Width(line), maxW, "line exceeded width %d: %q", maxW, line)
		}
		assert.Contains(t, out, "[info]")
		assert.Contains(t, out, "Or pass -o json")
	})

	t.Run("very narrow width handles status prefix, hint, and wide Unicode without panic or overflow", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name  string
			title string
			hint  string
			kind  StatusKind
			width int
		}{
			{name: "ascii width 2", title: "Empty", hint: "Hint", kind: StatusSkip, width: 2},
			{name: "ascii width 4", title: "Empty", hint: "Hint", kind: StatusSkip, width: 4},
			{name: "wide CJK title with status at width 8", title: "空", hint: "詳細", kind: StatusInfo, width: 8},
			{name: "wide CJK hint at width 3", title: "Empty", hint: "空", kind: StatusSkip, width: 3},
			{name: "wide CJK title at width 1", title: "空", hint: "空", kind: StatusOK, width: 1},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				out := RenderEmptyState(
					tc.title,
					tc.hint,
					WithEmptyStateNoColor(true),
					WithEmptyStateStatus(tc.kind),
					WithEmptyStateWidth(tc.width),
				)
				for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
					assert.LessOrEqual(t, lipgloss.Width(line), tc.width, "width=%d exceeded on %q", tc.width, line)
					assert.False(t, strings.HasSuffix(line, " "), "unexpected trailing space on %q", line)
				}
			})
		}
	})

	t.Run("sanitizes ANSI, CRLF, tabs, control chars, and blank title paragraphs", func(t *testing.T) {
		t.Parallel()

		// ANSI-only whitespace title in color mode falls back to "No items".
		ansiBlank := RenderEmptyState("\x1b[31m   \x1b[0m", "\x1b[32mNext\x07\x08 step\x1b[0m")
		assert.Equal(t, "No items\n  Next step\n", ansi.Strip(ansiBlank))

		// CRLF, bare CR, tabs, and control characters normalize cleanly within width budget.
		const maxW = 20
		normalized := RenderEmptyState(
			"Line 1\r\n\r\nLine\t2\x00",
			"Run\twith\r\n\rnext\x07flag",
			WithEmptyStateNoColor(true),
			WithEmptyStateStatus(StatusInfo),
			WithEmptyStateWidth(maxW),
		)
		assert.NotContains(t, normalized, "\r")
		assert.NotContains(t, normalized, "\t")
		assert.NotContains(t, normalized, "\x00")
		assert.NotContains(t, normalized, "\x07")
		lines := strings.Split(strings.TrimSuffix(normalized, "\n"), "\n")
		// Blank paragraph line inside multiline title must not emit trailing continuation spaces.
		assert.Equal(t, "[info] Line 1", lines[0])
		assert.Equal(t, "", lines[1])
		assert.Equal(t, "       Line 2", lines[2])
		for _, line := range lines {
			assert.LessOrEqual(t, lipgloss.Width(line), maxW, "line exceeded width %d: %q", maxW, line)
		}
	})

	t.Run("unknown ThemeName falls back cleanly and explicit Theme overrides ThemeName", func(t *testing.T) {
		t.Parallel()

		fallback := RenderEmptyState("Empty", "Hint", WithEmptyStateThemeName("nonexistent-theme"))
		assert.Equal(t, "Empty\n  Hint\n", ansi.Strip(fallback))

		custom := Theme{
			KeyColor:  lipgloss.Color("42"),
			HelpValue: lipgloss.Color("244"),
		}
		withPrecedence := RenderEmptyState("Empty", "Hint", WithEmptyStateThemeName("warm"), WithEmptyStateTheme(custom))
		withCustomOnly := RenderEmptyState("Empty", "Hint", WithEmptyStateTheme(custom))
		assert.Equal(t, withCustomOnly, withPrecedence)
	})

	t.Run("concurrent calls with distinct themes do not race or clobber global theme", func(t *testing.T) {
		t.Parallel()

		_ = ui.DefaultTheme()
		before := ui.CurrentTheme()
		var wg sync.WaitGroup
		for i := range 16 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				name := "warm"
				if idx%2 == 0 {
					name = "cool"
				}
				out := RenderEmptyState(
					"No items",
					"Try adding one",
					WithEmptyStateThemeName(name),
					WithEmptyStateNoColor(idx%3 == 0),
					WithEmptyStateStatus(StatusInfo),
					WithEmptyStateWidth(40),
				)
				assert.Contains(t, ansi.Strip(out), "No items")
			}(i)
		}
		wg.Wait()
		assert.Equal(t, before, ui.CurrentTheme())
	})
}
