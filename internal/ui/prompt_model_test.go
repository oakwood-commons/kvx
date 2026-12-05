package ui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfirmPromptModel_TransitionsPostQuitGuardAndNoAltScreen(t *testing.T) {
	t.Parallel()

	cfg := DefaultPromptConfig()
	cfg.NoColor = true
	m := NewConfirmPromptModel("Delete cluster?", cfg)

	v := m.View()
	assert.False(t, v.AltScreen)
	assert.Nil(t, v.Cursor)
	assert.Contains(t, v.Content, "Delete cluster?")
	assert.Contains(t, v.Content, "[y/N] No")
	assert.NotContains(t, v.Content, "\x1b")

	// Toggle via right arrow, vim h/l, and space.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	assert.True(t, m.Value())
	assert.Contains(t, m.RenderActive(), "[y/N] Yes")

	_, _ = m.Update(tea.KeyPressMsg{Code: 'h', Text: "h"})
	assert.False(t, m.Value())

	_, _ = m.Update(tea.KeyPressMsg{Code: ' ', Text: " "})
	assert.True(t, m.Value())

	// Submit via Enter keeps toggled value and freezes further queued events before Quit executes.
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, cmd)
	_, postCmd := m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	assert.Nil(t, postCmd)
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	assert.True(t, m.IsDone())
	assert.False(t, m.IsCancelled())
	assert.True(t, m.Value())
	assert.Equal(t, "✓ Delete cluster?: Yes", m.FinalSummary())
	assert.Equal(t, "✓ Delete cluster?: Yes\n", m.View().Content)
	assert.NotContains(t, m.View().Content, "\x1b")
}

func TestConfirmPromptModel_DefaultYesAndCancel(t *testing.T) {
	t.Parallel()

	cfg := DefaultPromptConfig()
	cfg.DefaultConfirm = true
	cfg.NoColor = true
	m := NewConfirmPromptModel("Continue?", cfg)

	assert.True(t, m.Value())
	assert.Contains(t, m.RenderActive(), "[Y/n] Yes")

	// Esc clears view, marks cancelled, and ignores subsequent queued keys.
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	require.NotNil(t, cmd)
	_, _ = m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	assert.True(t, m.IsCancelled())
	assert.False(t, m.IsDone())
	assert.Empty(t, m.View().Content)
}

func TestSecretPromptModel_MaskingCharCountConfirmAndRedaction(t *testing.T) {
	t.Parallel()

	cfg := DefaultPromptConfig()
	cfg.NoColor = true
	cfg.RequireConfirm = true
	cfg.MaskRune = '*'
	cfg.Validate = func(v string) error {
		if len([]rune(v)) < 5 {
			return errors.New("secret must be at least 5 characters")
		}
		return nil
	}

	m := NewSecretPromptModel("API Token", cfg)
	v0 := m.View()
	assert.False(t, v0.AltScreen)
	require.NotNil(t, v0.Cursor)
	// "? API Token: " is 13 columns -> cursor starts at (13, 0).
	assert.Equal(t, 13, v0.Cursor.X)
	assert.Equal(t, 0, v0.Cursor.Y)

	// Type short value -> live count shown, secret masked, hardware cursor advances.
	for _, r := range "abc" {
		_, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	vTyped := m.View()
	require.NotNil(t, vTyped.Cursor)
	assert.Equal(t, 16, vTyped.Cursor.X)
	assert.Contains(t, vTyped.Content, "***")
	assert.Contains(t, vTyped.Content, "(3 chars)")
	assert.NotContains(t, vTyped.Content, "abc")
	assert.NotContains(t, vTyped.Content, "\x1b")

	// Submit fails validation and stays in initial phase.
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.Nil(t, cmd)
	assert.False(t, m.IsConfirming())
	assert.Contains(t, m.RenderActive(), "! secret must be at least 5 characters")

	// Paste valid UTF-8 secret with CRLF stripped -> advances to confirmation step.
	_, _ = m.Update(tea.PasteMsg{Content: "s3cr3t🔑\r\n"})
	active := m.RenderActive()
	assert.Contains(t, active, "******** (7 chars)")
	assert.NotContains(t, active, "s3cr3t")

	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.Nil(t, cmd)
	assert.True(t, m.IsConfirming())
	assert.Contains(t, m.RenderActive(), "Confirm API Token:")

	// Mismatched confirmation resets back to first entry with inline error.
	_, _ = m.Update(tea.PasteMsg{Content: "wrong99"})
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.Nil(t, cmd)
	assert.False(t, m.IsConfirming())
	assert.Contains(t, m.RenderActive(), "values do not match")

	// Matching first + second entries complete, redact summary, and ignore trailing Enter events.
	_, _ = m.Update(tea.PasteMsg{Content: "s3cr3t🔑"})
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.True(t, m.IsConfirming())

	_, _ = m.Update(tea.PasteMsg{Content: "s3cr3t🔑"})
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, cmd)
	_, postCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.Nil(t, postCmd)
	assert.True(t, m.IsDone())
	assert.Nil(t, m.View().Cursor)
	assert.Equal(t, "s3cr3t🔑", m.Value())
	assert.Equal(t, "✓ API Token: ********", m.FinalSummary())
	assert.NotContains(t, m.FinalSummary(), "s3cr3t")
}

func TestTextPromptModel_DefaultTabEditCursorAndPostQuitGuard(t *testing.T) {
	t.Parallel()

	cfg := DefaultPromptConfig()
	cfg.NoColor = true
	cfg.DefaultValue = "us-east-1"
	cfg.Placeholder = "region"
	cfg.Validate = func(v string) error {
		if strings.TrimSpace(v) == "" {
			return errors.New("region is required")
		}
		return nil
	}

	m := NewTextPromptModel("Region", cfg)
	v0 := m.View()
	assert.False(t, v0.AltScreen)
	require.NotNil(t, v0.Cursor)
	assert.Equal(t, 0, v0.Cursor.Y)
	assert.Contains(t, v0.Content, "(us-east-1)")

	// Tab fills default so user can edit in place; Ctrl+U clears it so empty Enter triggers validation.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	assert.Contains(t, m.RenderActive(), "us-east-1")

	_, _ = m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.Nil(t, cmd)
	assert.Contains(t, m.RenderActive(), "! region is required")

	// After validation reset, empty Enter accepts the restored default and ignores queued input.
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, cmd)
	_, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.True(t, m.IsDone())
	assert.Equal(t, "us-east-1", m.Value())
	assert.Equal(t, "✓ Region: us-east-1", m.FinalSummary())
}

func TestSelectPromptModel_ScrollingFilterModeHeightBudgetAndEscHygiene(t *testing.T) {
	t.Parallel()

	options := []PromptSelectOption{
		{Label: "Alpha", Value: "a", Description: "first"},
		{Label: "Bravo", Value: "b", Description: "second"},
		{Label: "Charlie", Value: "c", Description: "third"},
		{Label: "Delta", Value: "d", Description: "fourth"},
		{Label: "Echo", Value: "e", Description: "fifth"},
		{Label: "Foxtrot", Value: "f", Description: "sixth"},
		{Label: "Golf", Value: "g", Description: "seventh"},
		{Label: "Hotel", Value: "h", Description: "eighth"},
		{Label: "India", Value: "i", Description: "ninth"},
		{Label: "Juliet", Value: "j", Description: "tenth quiet"},
	}

	cfg := DefaultPromptConfig()
	cfg.NoColor = true
	cfg.MaxVisible = 4
	cfg.DefaultValue = "b"

	m := NewSelectPromptModel("Choose profile", options, cfg)
	vInit := m.View()
	assert.False(t, vInit.AltScreen)
	assert.Nil(t, vInit.Cursor)
	assert.Contains(t, vInit.Content, "❯ Bravo — second")
	assert.Contains(t, vInit.Content, "(1-4 of 10)")
	assert.NotContains(t, vInit.Content, "\x1b")

	// Verify intermediate scroll window indicator transitions on pgdown, G, pgup, and g.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	assert.Contains(t, m.RenderActive(), "(3-6 of 10)")

	_, _ = m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	assert.Contains(t, m.RenderActive(), "❯ Juliet — tenth quiet")
	assert.Contains(t, m.RenderActive(), "(7-10 of 10)")

	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
	assert.Contains(t, m.RenderActive(), "(6-9 of 10)")

	_, _ = m.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	assert.Contains(t, m.RenderActive(), "❯ Alpha — first")
	assert.Contains(t, m.RenderActive(), "(1-4 of 10)")

	// Enter filter mode with '/' -> hardware cursor sits on row Y=1 ("  Filter: " = 10 cols).
	_, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	assert.True(t, m.IsFiltering())
	vFilter := m.View()
	require.NotNil(t, vFilter.Cursor)
	assert.Equal(t, 10, vFilter.Cursor.X)
	assert.Equal(t, 1, vFilter.Cursor.Y)

	for _, r := range "jq" {
		_, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	assert.False(t, m.IsCancelled())
	assert.Contains(t, m.RenderActive(), "(no matching options)")

	// Clear filter with Ctrl+U and type "quiet" to match Juliet by description.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	for _, r := range "quiet" {
		_, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	assert.Contains(t, m.RenderActive(), "❯ Juliet — tenth quiet")

	// Esc exits transient '/' filter mode without cancelling or leaving stale filter state.
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	assert.Nil(t, cmd)
	assert.False(t, m.IsFiltering())
	assert.Nil(t, m.View().Cursor)
	assert.False(t, m.IsCancelled())
	assert.Contains(t, m.RenderActive(), "(7-10 of 10)")

	// Enter selects highlighted Juliet, freezes state against queued keys, and collapses to 1-line summary.
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, cmd)
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.True(t, m.IsDone())
	assert.Equal(t, "j", m.Value())
	assert.Equal(t, "✓ Choose profile: Juliet", m.FinalSummary())

	// Short terminal height (via config and WindowSizeMsg) bounds rendered lines and keeps selected row visible.
	shortCfg := DefaultPromptConfig()
	shortCfg.NoColor = true
	shortModel := NewSelectPromptModel("Choose profile", options, shortCfg)
	_, _ = shortModel.Update(tea.WindowSizeMsg{Width: 60, Height: 5})
	// Move down to 6th item (Foxtrot) and toggle '/' filter on a 5-row terminal.
	for range 5 {
		_, _ = shortModel.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	shortLines := strings.Split(shortModel.RenderActive(), "\n")
	assert.LessOrEqual(t, len(shortLines), 5)
	assert.Contains(t, shortModel.RenderActive(), "❯ Foxtrot")

	_, _ = shortModel.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	filteredShortLines := strings.Split(shortModel.RenderActive(), "\n")
	assert.LessOrEqual(t, len(filteredShortLines), 5)
	assert.Contains(t, shortModel.RenderActive(), "❯ Foxtrot")

	// Colored mode returns cursor blink command when activating '/' filter.
	coloredCfg := DefaultPromptConfig()
	coloredSelect := NewSelectPromptModel("Choose profile", options, coloredCfg)
	_, blinkCmd := coloredSelect.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	assert.NotNil(t, blinkCmd)

	// Always-filter mode: first Esc clears non-empty filter query; second Esc cancels.
	alwaysCfg := DefaultPromptConfig()
	alwaysCfg.NoColor = true
	alwaysCfg.FilterActive = true
	af := NewSelectPromptModel("Choose profile", options, alwaysCfg)
	assert.Contains(t, af.RenderActive(), "Filter: Type to filter...")
	_, _ = af.Update(tea.KeyPressMsg{Code: 'z', Text: "z"})
	assert.Contains(t, af.RenderActive(), "(no matching options)")
	_, cmd = af.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	assert.Nil(t, cmd)
	assert.False(t, af.IsCancelled())
	assert.Contains(t, af.RenderActive(), "❯ Alpha — first")
	_, cmd = af.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	require.NotNil(t, cmd)
	assert.True(t, af.IsCancelled())

	// Function key mode ignores single-letter vim shortcuts ('j', 'q').
	fnCfg := DefaultPromptConfig()
	fnCfg.NoColor = true
	fnCfg.KeyMode = KeyModeFunction
	fnModel := NewSelectPromptModel("Choose profile", options, fnCfg)
	_, _ = fnModel.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	assert.False(t, fnModel.IsCancelled())
	_, _ = fnModel.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	assert.Contains(t, fnModel.RenderActive(), "❯ Alpha — first")
}

func TestPromptInputs_HorizontalScrollingAndNarrowCounterVisibility(t *testing.T) {
	t.Parallel()

	// 100-char secret across 80, 28, 20, and 18-col terminals collapses label as needed so
	// both masked stars and "(100 chars)" remain visible with an in-bounds hardware cursor.
	longSecret := strings.Repeat("x", 100)
	for _, width := range []int{80, 28, 20, 18} {
		cfg := DefaultPromptConfig()
		cfg.NoColor = true
		cfg.Width = width
		cfg.MaskRune = '*'

		sm := NewSecretPromptModel("API Token", cfg)
		_, _ = sm.Update(tea.PasteMsg{Content: longSecret})
		v := sm.View()
		assert.Contains(t, v.Content, "*", "width=%d", width)
		assert.Contains(t, v.Content, "(100 chars)", "width=%d", width)
		assert.NotContains(t, v.Content, longSecret)
		assert.LessOrEqual(t, lipgloss.Width(v.Content), width, "width=%d", width)
		require.NotNil(t, v.Cursor, "width=%d", width)
		assert.Less(t, v.Cursor.X, width, "width=%d", width)
	}

	// Long TextPromptModel input on a narrow terminal scrolls horizontally so the tail stays visible.
	textCfg := DefaultPromptConfig()
	textCfg.NoColor = true
	textCfg.Width = 28
	tm := NewTextPromptModel("Service", textCfg)
	_, _ = tm.Update(tea.PasteMsg{Content: "extremely-long-service-name-tail99"})
	textRendered := tm.RenderActive()
	assert.Contains(t, textRendered, "tail99")
	assert.LessOrEqual(t, lipgloss.Width(textRendered), 28)

	// Long SelectPromptModel filter on a narrow terminal scrolls horizontally so the tail stays visible.
	selCfg := DefaultPromptConfig()
	selCfg.NoColor = true
	selCfg.Width = 28
	selCfg.FilterActive = true
	sm := NewSelectPromptModel("Env", []PromptSelectOption{{Label: "prod", Value: "prod"}}, selCfg)
	_, _ = sm.Update(tea.PasteMsg{Content: "very-long-filter-query-end42"})
	selLines := strings.Split(sm.RenderActive(), "\n")
	require.GreaterOrEqual(t, len(selLines), 2)
	assert.Contains(t, selLines[1], "end42")
	for _, line := range selLines {
		assert.LessOrEqual(t, lipgloss.Width(line), 28)
	}

	// Navigating back into a 30-char overflowing NoColor input aligns hardware Cursor.X
	// with the exact character under the cursor inside the visible 10-column viewport.
	// Width=16 with "? V: " (5 cols) yields bodyW = 16 - 5 - 1 = 10.
	navCfg := DefaultPromptConfig()
	navCfg.NoColor = true
	navCfg.Width = 16
	nav := NewTextPromptModel("V", navCfg)
	_, _ = nav.Update(tea.PasteMsg{Content: "0123456789abcdefghijABCDEFGHIJ"})

	for _, tc := range []struct {
		pos      int
		expected rune
	}{
		{pos: 25, expected: 'F'},
		{pos: 15, expected: 'f'},
		{pos: 5, expected: '5'},
		{pos: 0, expected: '0'},
	} {
		nav.input.SetCursor(tc.pos)
		v := nav.View()
		require.NotNil(t, v.Cursor, "pos=%d", tc.pos)
		runes := []rune(v.Content)
		require.Less(t, v.Cursor.X, len(runes), "pos=%d", tc.pos)
		assert.Equal(t, tc.expected, runes[v.Cursor.X], "pos=%d content=%q", tc.pos, v.Content)
	}

	// Combining marks ("e\u0301" x 6 = 6 display columns, 12 runes) emit 6 masks rather than 12,
	// keeping "(12 chars)" visible inside a 24-column secret prompt.
	combCfg := DefaultPromptConfig()
	combCfg.NoColor = true
	combCfg.Width = 24
	combCfg.MaskRune = '*'
	combSecret := NewSecretPromptModel("V", combCfg)
	_, _ = combSecret.Update(tea.PasteMsg{Content: strings.Repeat("e\u0301", 6)})
	combView := combSecret.View()
	assert.Equal(t, "? V: ****** (12 chars)", combView.Content)
	assert.LessOrEqual(t, lipgloss.Width(combView.Content), 24)

	// Multi-rune ZWJ emoji ("👩‍💻" = 3 runes, 2 display columns) places hardware Cursor.X
	// at prefixW + 2 (col 7) rather than summing individual rune widths (4).
	zwjCfg := DefaultPromptConfig()
	zwjCfg.NoColor = true
	zwjCfg.Width = 40
	zwjModel := NewTextPromptModel("V", zwjCfg)
	_, _ = zwjModel.Update(tea.PasteMsg{Content: "👩‍💻abc"})
	zwjModel.input.SetCursor(len([]rune("👩‍💻")))
	zwjView := zwjModel.View()
	require.NotNil(t, zwjView.Cursor)
	assert.Equal(t, 7, zwjView.Cursor.X)

	// Colored empty inputs with ASCII, wide CJK, combining, and ZWJ placeholders preserve
	// Bubbles' virtual cursor and full placeholder text without NUL padding or truncation.
	for _, ph := range []string{"Type to filter...", "日本語の入力", "e\u0301xample", "👩‍💻 search"} {
		coloredPhCfg := DefaultPromptConfig()
		coloredPhCfg.Placeholder = ph
		coloredPh := NewTextPromptModel("Query", coloredPhCfg)
		coloredView := coloredPh.View().Content
		assert.Contains(t, coloredView, "\x1b[", "ph=%q", ph)
		assert.NotContains(t, coloredView, "\x00", "ph=%q", ph)
		assert.Contains(t, ansi.Strip(coloredView), ph, "ph=%q", ph)
	}

	// Scrolling past a leading combining-mark cluster ("e\u0301abc" with bodyW=3 -> Width=9 for "? V: ")
	// steps by whole grapheme clusters so an orphaned '\u0301' never attaches to the prompt colon.
	scrollCombCfg := DefaultPromptConfig()
	scrollCombCfg.NoColor = true
	scrollCombCfg.Width = 9
	scrollComb := NewTextPromptModel("V", scrollCombCfg)
	_, _ = scrollComb.Update(tea.PasteMsg{Content: "e\u0301abc"})
	assert.Equal(t, "? V: abc", scrollComb.View().Content)

	clusters := splitGraphemeClusters("e\u0301👩‍💻🇺🇸🇬🇧a\tb")
	require.Len(t, clusters, 7)
	assert.Equal(t, "e\u0301", clusters[0].text)
	assert.Equal(t, "👩‍💻", clusters[1].text)
	assert.Equal(t, "🇺🇸", clusters[2].text)
	assert.Equal(t, "🇬🇧", clusters[3].text)
	assert.Equal(t, "a", clusters[4].text)
	assert.Equal(t, "\t", clusters[5].text)
	assert.Equal(t, "b", clusters[6].text)

	// When bodyW is narrower than a wide cluster (bodyW=1 at Width=3 with CJK text, or wide mask
	// rune on SecretPromptModel at Width=14) and cursor sits mid-input, rendered slice is empty
	// and Cursor.X stays anchored at prefixW (2) rather than drifting into the suffix.
	ultraNarrowCfg := DefaultPromptConfig()
	ultraNarrowCfg.NoColor = true
	ultraNarrowCfg.Width = 3
	ultraNarrow := NewTextPromptModel("V", ultraNarrowCfg)
	_, _ = ultraNarrow.Update(tea.PasteMsg{Content: "中文"})
	ultraNarrow.input.SetCursor(1)
	ultraView := ultraNarrow.View()
	require.NotNil(t, ultraView.Cursor)
	assert.Equal(t, "? ", ultraView.Content)
	assert.Equal(t, 2, ultraView.Cursor.X)

	wideMaskCfg := DefaultPromptConfig()
	wideMaskCfg.NoColor = true
	wideMaskCfg.Width = 14
	wideMaskCfg.MaskRune = '🔒'
	wideMask := NewSecretPromptModel("V", wideMaskCfg)
	_, _ = wideMask.Update(tea.PasteMsg{Content: "ab"})
	wideMask.input.SetCursor(1)
	wideMaskView := wideMask.View()
	require.NotNil(t, wideMaskView.Cursor)
	assert.Equal(t, "?  (2 chars)", wideMaskView.Content)
	assert.Equal(t, 2, wideMaskView.Cursor.X)
}

func TestPromptStyles_ThemedVsNoColorAndThemeNameColdStart(t *testing.T) {
	t.Parallel()

	beforeGlobal := CurrentTheme()

	themedCfg := DefaultPromptConfig()
	themedCfg.HasTheme = true
	themedCfg.Theme = Theme{
		HeaderFG:      lipgloss.Color("81"),
		KeyColor:      lipgloss.Color("81"),
		ValueColor:    lipgloss.Color("246"),
		StatusColor:   lipgloss.Color("81"),
		StatusSuccess: lipgloss.Color("114"),
		StatusError:   lipgloss.Color("203"),
		HelpValue:     lipgloss.Color("245"),
	}
	themed := NewConfirmPromptModel("Apply plan?", themedCfg)
	assert.Contains(t, themed.RenderActive(), "\x1b[")
	assert.Contains(t, themed.FinalSummary(), "\x1b[")

	// Named preset themes apply distinct palettes without mutating CurrentTheme().
	warmCfg := DefaultPromptConfig()
	warmCfg.ThemeName = "warm"
	warmModel := NewConfirmPromptModel("Apply plan?", warmCfg)

	coolCfg := DefaultPromptConfig()
	coolCfg.ThemeName = "cool"
	coolModel := NewConfirmPromptModel("Apply plan?", coolCfg)

	assert.Contains(t, warmModel.RenderActive(), "\x1b[")
	assert.Contains(t, coolModel.RenderActive(), "\x1b[")
	assert.NotEqual(t, warmModel.RenderActive(), coolModel.RenderActive())
	assert.Equal(t, beforeGlobal, CurrentTheme())

	narrowCfg := DefaultPromptConfig()
	narrowCfg.NoColor = true
	narrowCfg.Width = 24
	narrow := NewSelectPromptModel("Environment", []PromptSelectOption{
		{Label: "Production Cluster East", Value: "prod-east", Description: "Very long region description that must not wrap"},
	}, narrowCfg)
	for _, line := range strings.Split(narrow.RenderActive(), "\n") {
		assert.LessOrEqual(t, lipgloss.Width(line), 24)
		assert.NotContains(t, line, "\x1b")
	}

	// Control characters and injected ANSI in untrusted option text are stripped, and extreme MaxVisible is clamped safely.
	narrowCfg.MaxVisible = math.MaxInt
	sanitized := NewSelectPromptModel("Target\nLine2", []PromptSelectOption{
		{Label: "bad\x1b[31m\nlabel", Value: "raw-val", Description: "desc\r\nline"},
	}, narrowCfg)
	assert.NotContains(t, sanitized.RenderActive(), "\x1b")
	assert.Equal(t, 2, len(strings.Split(sanitized.RenderActive(), "\n")))
}

func TestWrapPromptNonTTYInput_RegularFileVsPipe(t *testing.T) {
	t.Parallel()

	// Regular disk files must NOT be wrapped as cancelreader.File (avoids Linux epoll EPERM).
	ansPath := filepath.Join(t.TempDir(), "answers.txt")
	require.NoError(t, os.WriteFile(ansPath, []byte("hello\n"), 0o600))
	f, err := os.Open(ansPath)
	require.NoError(t, err)
	defer func() { _ = f.Close() }()

	_, wrappedReg := wrapPromptNonTTYInput(f)
	_, isFileWrapper := wrappedReg.(*promptEOFFileReader)
	assert.False(t, isFileWrapper, "regular files must stay behind plain promptEOFReader")

	// Pollable OS pipes preserve promptEOFFileReader on Unix and stay plain on Windows.
	pr, pw, err := os.Pipe()
	require.NoError(t, err)
	defer func() {
		_ = pr.Close()
		_ = pw.Close()
	}()
	_, wrappedPipe := wrapPromptNonTTYInput(pr)
	_, isPipeWrapper := wrappedPipe.(*promptEOFFileReader)
	assert.Equal(t, runtime.GOOS != "windows", isPipeWrapper)
}

func TestResolvePromptStreams_PipedStdoutFallbackAndHeadlessReject(t *testing.T) {
	t.Parallel()

	fakeStdin, fakeStdinW, err := os.Pipe()
	require.NoError(t, err)
	defer func() {
		_ = fakeStdin.Close()
		_ = fakeStdinW.Close()
	}()
	fakeStdout, fakeStdoutW, err := os.Pipe()
	require.NoError(t, err)
	defer func() {
		_ = fakeStdout.Close()
		_ = fakeStdoutW.Close()
	}()
	fakeStderr, fakeStderrW, err := os.Pipe()
	require.NoError(t, err)
	defer func() {
		_ = fakeStderr.Close()
		_ = fakeStderrW.Close()
	}()

	// Subshell capture (val=$(mycli)): stdin and stderr are TTYs while stdout is piped -> renders on stderr.
	in, out, err := resolvePromptStreams(nil, nil, fakeStdin, fakeStdout, fakeStderr, func(f *os.File) bool {
		return f == fakeStdin || f == fakeStderr
	})
	require.NoError(t, err)
	assert.Equal(t, fakeStdin, in)
	assert.Equal(t, fakeStderr, out)

	// Fully redirected output (mycli > out.log 2>&1) with no custom input fails fast with ErrPromptNonInteractive.
	_, _, err = resolvePromptStreams(nil, nil, fakeStdin, fakeStdout, fakeStderr, func(f *os.File) bool {
		return f == fakeStdin
	})
	require.ErrorIs(t, err, ErrPromptNonInteractive)
}

type singleChunkEOFReader struct {
	data []byte
	read bool
}

func (r *singleChunkEOFReader) Read(p []byte) (int, error) {
	if r.read {
		return 0, io.EOF
	}
	r.read = true
	n := copy(p, r.data)
	return n, io.EOF
}

func TestRunInlinePrompt_EOFQuiescenceAndValidationBeforeEOF(t *testing.T) {
	t.Parallel()

	// Reader returning (n > 0, io.EOF) in a single Read must still deliver all bytes.
	var out bytes.Buffer
	cfg := DefaultPromptConfig()
	cfg.NoColor = true
	cfg.Input = &singleChunkEOFReader{data: []byte("y")}
	cfg.Output = &out

	ok, err := RunConfirmPrompt(context.Background(), "Proceed?", cfg)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "✓ Proceed?: Yes\n", out.String())

	// Multi-kilobyte input followed by newline + EOF completes cleanly without racing EOF fallback timer.
	largePayload := strings.Repeat("a", 2048)
	cfgLarge := DefaultPromptConfig()
	cfgLarge.NoColor = true
	cfgLarge.Input = strings.NewReader(largePayload + "\n")
	cfgLarge.Output = &bytes.Buffer{}
	gotLarge, err := RunTextPrompt(context.Background(), "Payload", cfgLarge)
	require.NoError(t, err)
	assert.Equal(t, largePayload, gotLarge)

	// Empty reader reaching EOF without answering fails fast with io.ErrUnexpectedEOF instead of hanging.
	cfgEmpty := DefaultPromptConfig()
	cfgEmpty.NoColor = true
	cfgEmpty.Input = strings.NewReader("")
	cfgEmpty.Output = &bytes.Buffer{}

	done := make(chan error, 1)
	go func() {
		_, runErr := RunTextPrompt(context.Background(), "Name", cfgEmpty)
		done <- runErr
	}()

	select {
	case runErr := <-done:
		require.Error(t, runErr)
		assert.ErrorIs(t, runErr, io.ErrUnexpectedEOF)
	case <-time.After(2 * time.Second):
		t.Fatal("RunTextPrompt hung on empty EOF reader")
	}

	// Failed validation followed by EOF includes the validation error message and wraps io.ErrUnexpectedEOF.
	var errOut bytes.Buffer
	cfgInvalidEOF := DefaultPromptConfig()
	cfgInvalidEOF.NoColor = true
	cfgInvalidEOF.Input = strings.NewReader("bad\n")
	cfgInvalidEOF.Output = &errOut
	cfgInvalidEOF.Validate = func(v string) error {
		if v == "bad" {
			return errors.New("must be alphanumeric slug")
		}
		return nil
	}
	_, valErr := RunTextPrompt(context.Background(), "Slug", cfgInvalidEOF)
	require.ErrorIs(t, valErr, io.ErrUnexpectedEOF)
	assert.Contains(t, valErr.Error(), "must be alphanumeric slug")
	assert.Contains(t, errOut.String(), "! must be alphanumeric slug")
}
