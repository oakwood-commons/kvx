//nolint:forcetypeassert
package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSearch_KeepsTableVisibleWhileTyping(t *testing.T) {
	root := map[string]any{
		"alpha": "first",
		"beta":  "second",
		"gamma": "third",
	}
	m := InitialModel(root)
	m.Root = root
	m.WinWidth = 80
	m.WinHeight = 20
	m.NoColor = true
	m.Tbl.Focus()
	m.applyLayout(true)

	// Open search with '/'
	next, _ := m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m1 := next.(*Model)
	require.True(t, m1.AdvancedSearchActive)
	require.False(t, m1.AdvancedSearchCommitted)
	require.NotEmpty(t, m1.AllRows, "table rows must stay populated while entering search")

	// Type a partial query without pressing Enter
	for _, ch := range "al" {
		next, _ = m1.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
		m1 = next.(*Model)
	}
	assert.Equal(t, "al", m1.AdvancedSearchQuery)
	assert.NotEmpty(t, m1.Tbl.Rows(), "table rows must remain visible while typing")

	rendered := fmt.Sprint(m1.View().Content)
	assert.Contains(t, rendered, "alpha", "rendered view must keep table visible while typing")
	assert.Contains(t, rendered, "beta", "rendered view must keep table visible while typing")
	assert.Contains(t, rendered, "Search", "search input panel must be shown")

	// Commit with Enter -> renders search results with real key name
	next, _ = m1.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m2 := next.(*Model)
	require.True(t, m2.AdvancedSearchCommitted)
	require.Len(t, m2.AdvancedSearchResults, 1)
	assert.Equal(t, "alpha", m2.AdvancedSearchResults[0].Key)

	committedView := fmt.Sprint(m2.View().Content)
	assert.Contains(t, committedView, "alpha")
	assert.NotContains(t, committedView, "(value)")
}

func TestSearch_RealKeyPathInRenderSearchTableAndSearchRows(t *testing.T) {
	node := map[string]any{
		"title": "root-title",
		"items": []any{
			map[string]any{"name": "alpha", "owner": "alice"},
			map[string]any{"name": "beta", "owner": "alice"},
		},
	}

	rows := SearchRows(node, "alice")
	require.Len(t, rows, 5) // items, items[0], items[0].owner, items[1], items[1].owner
	keys := make([]string, 0, len(rows))
	for _, r := range rows {
		keys = append(keys, r[0])
	}
	assert.Contains(t, keys, "items[0].owner")
	assert.Contains(t, keys, "items[1].owner")
	for _, k := range keys {
		assert.NotEqual(t, "(value)", k, "scalar hits must display real path, not (value)")
	}

	hits := []searchHit{
		{FullPath: "items[0].owner", Key: "owner", Value: "alice", Node: "alice"},
		{FullPath: "", Key: "fallback", Value: "val", Node: "val"},
	}
	rendered := renderSearchTable(hits, 20, 20, true)
	assert.Contains(t, rendered, "items[0].owner")
	assert.Contains(t, rendered, "fallback")
	assert.NotContains(t, rendered, "(value)")
}

func TestSearch_NextPrevCyclesSearchContextResults(t *testing.T) {
	root := map[string]any{
		"a": map[string]any{"tag": "needle"},
		"b": map[string]any{"tag": "needle"},
		"c": map[string]any{"tag": "needle"},
	}
	m := InitialModel(root)
	m.Root = root
	m.WinWidth = 80
	m.WinHeight = 24
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.Tbl.Focus()
	m.applyLayout(true)

	// Search for "needle" and commit
	next, _ := m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m1 := next.(*Model)
	for _, ch := range "needle" {
		next, _ = m1.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
		m1 = next.(*Model)
	}
	next, _ = m1.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m1 = next.(*Model)
	require.GreaterOrEqual(t, len(m1.AdvancedSearchResults), 3)

	// Drill into first match with Right (preserves SearchContextActive)
	next, _ = m1.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m2 := next.(*Model)
	require.True(t, m2.SearchContextActive)
	firstPath := m2.Path
	firstIdx := m2.SearchContextIndex

	// Press 'n' to cycle to second match
	next, _ = m2.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m3 := next.(*Model)
	require.True(t, m3.SearchContextActive)
	assert.Equal(t, firstIdx+1, m3.SearchContextIndex)
	assert.NotEqual(t, firstPath, m3.Path)
	assert.Contains(t, m3.ErrMsg, "Match 2/")

	// Press 'N' to cycle back to first match
	next, _ = m3.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
	m4 := next.(*Model)
	assert.Equal(t, firstIdx, m4.SearchContextIndex)
	assert.Equal(t, firstPath, m4.Path)

	// Press 'N' from first match -> wraps around to last match
	next, _ = m4.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
	m5 := next.(*Model)
	assert.Equal(t, len(m5.SearchContextResults)-1, m5.SearchContextIndex)
	assert.Contains(t, m5.ErrMsg, "(wrapped)")

	// Press 'n' from last match -> wraps back to index 0
	next, _ = m5.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m6 := next.(*Model)
	assert.Equal(t, 0, m6.SearchContextIndex)
	assert.Contains(t, m6.ErrMsg, "(wrapped)")
}

func TestScalarView_OpenLongStringAndScroll(t *testing.T) {
	var lines []string
	for i := 1; i <= 40; i++ {
		lines = append(lines, fmt.Sprintf("line-%02d: payload content", i))
	}
	longText := strings.Join(lines, "\n")

	root := map[string]any{
		"log": longText,
	}
	m := InitialModel(root)
	m.Root = root
	m.WinWidth = 80
	m.WinHeight = 16
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.Tbl.Focus()
	m.applyLayout(true)

	// Press Enter on truncated long string row -> opens scrollable full-screen scalar view
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m1 := next.(*Model)
	assert.Equal(t, longText, m1.Node)
	assert.True(t, m1.isFullScreenScalarView())
	assert.Equal(t, 0, m1.ScalarScroll)

	topView := fmt.Sprint(m1.View().Content)
	assert.Contains(t, topView, "line-01:")
	assert.NotContains(t, topView, "line-40:")

	// Scroll down with 'j' and 'down'
	next, _ = m1.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	m1 = next.(*Model)
	assert.Equal(t, 1, m1.ScalarScroll)

	next, _ = m1.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m1 = next.(*Model)
	assert.Equal(t, 2, m1.ScalarScroll)

	// Scroll up with 'k' and 'up'
	next, _ = m1.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	m1 = next.(*Model)
	assert.Equal(t, 1, m1.ScalarScroll)

	next, _ = m1.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m1 = next.(*Model)
	assert.Equal(t, 0, m1.ScalarScroll)

	// Page down with PgDn
	next, _ = m1.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	m1 = next.(*Model)
	assert.Greater(t, m1.ScalarScroll, 1)

	// Page up with PgUp
	next, _ = m1.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
	m1 = next.(*Model)
	assert.Equal(t, 0, m1.ScalarScroll)

	// Jump to bottom with 'G' -> last line becomes visible
	next, _ = m1.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	m1 = next.(*Model)
	assert.Greater(t, m1.ScalarScroll, 0)
	bottomView := fmt.Sprint(m1.View().Content)
	assert.Contains(t, bottomView, "line-40:")
	assert.NotContains(t, bottomView, "line-01:")

	// Jump back to top with 'g'
	next, _ = m1.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	m1 = next.(*Model)
	assert.Equal(t, 0, m1.ScalarScroll)
	assert.Contains(t, fmt.Sprint(m1.View().Content), "line-01:")

	// Navigate back with 'h' resets scroll and returns to parent map
	next, _ = m1.Update(tea.KeyPressMsg{Code: 'h', Text: "h"})
	m2 := next.(*Model)
	assert.Equal(t, 0, m2.ScalarScroll)
	assert.False(t, m2.isFullScreenScalarView())
}

func TestScalarView_EnterOnLiteralValueMapKey(t *testing.T) {
	root := map[string]any{
		"(value)": "real-map-entry",
	}
	m := InitialModel(root)
	m.Root = root
	m.WinWidth = 80
	m.WinHeight = 16
	m.NoColor = true
	m.Tbl.Focus()
	m.applyLayout(true)

	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m1 := next.(*Model)
	assert.Equal(t, "real-map-entry", m1.Node)
}

func TestWrapScalarLine_PreservesIndentationAndUnbrokenTokens(t *testing.T) {
	indented := "    indented text that wraps cleanly"
	parts := wrapScalarLine(indented, 18)
	require.Greater(t, len(parts), 1)
	assert.True(t, strings.HasPrefix(parts[0], "    "))

	token := strings.Repeat("a", 50)
	tokenParts := wrapScalarLine(token, 20)
	require.Len(t, tokenParts, 3)
	assert.Equal(t, token, strings.Join(tokenParts, ""))
}

func TestFilter_SubstringMatchOnMapAndArray(t *testing.T) {
	t.Run("map case-insensitive substring match", func(t *testing.T) {
		root := map[string]any{
			"firstName": "Alice",
			"lastName":  "Smith",
			"age":       30,
		}
		m := InitialModel(root)
		m.Root = root
		m.WinWidth = 80
		m.WinHeight = 20
		m.NoColor = true
		m.Tbl.Focus()
		m.applyLayout(true)

		next, _ := m.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
		m1 := next.(*Model)
		require.True(t, m1.MapFilterActive)

		for _, ch := range "NAME" {
			next, _ = m1.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
			m1 = next.(*Model)
		}

		assert.Equal(t, []string{"firstName", "lastName"}, m1.AllRowKeys)
		view := fmt.Sprint(m1.View().Content)
		assert.Contains(t, view, "firstName")
		assert.Contains(t, view, "lastName")
		assert.NotContains(t, view, "age")
	})

	t.Run("array filter preserves original indices and drills into matching element", func(t *testing.T) {
		root := []any{
			map[string]any{"name": "alpha", "role": "web"},
			map[string]any{"name": "beta", "role": "db"},
			map[string]any{"name": "gamma", "role": "cache"},
		}
		m := InitialModel(root)
		m.Root = root
		m.WinWidth = 80
		m.WinHeight = 20
		m.NoColor = true
		m.Tbl.Focus()
		m.applyLayout(true)

		next, _ := m.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
		m1 := next.(*Model)
		require.True(t, m1.MapFilterActive)

		for _, ch := range "gamma" {
			next, _ = m1.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
			m1 = next.(*Model)
		}

		require.Equal(t, []string{"[2]"}, m1.AllRowKeys)
		view := fmt.Sprint(m1.View().Content)
		assert.Contains(t, view, "[2] gamma")
		assert.NotContains(t, view, "[0]")

		// Pressing Enter drills into original element [2], not [0]
		next, _ = m1.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m2 := next.(*Model)
		assert.False(t, m2.MapFilterActive)
		drilled, ok := m2.Node.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "gamma", drilled["name"])
	})
}

func TestArrayRowSummaries(t *testing.T) {
	assert.Equal(t, "[0] alpha", arrayElementDisplayKey(0, map[string]any{"name": "alpha", "id": "1"}))
	assert.Equal(t, "[1] svc-42", arrayElementDisplayKey(1, map[string]any{"id": "svc-42", "title": "ignored"}))
	assert.Equal(t, "[2] My Title", arrayElementDisplayKey(2, map[string]any{"title": "My Title"}))
	assert.Equal(t, "[3]", arrayElementDisplayKey(3, map[string]any{"count": 7}))
	assert.Equal(t, "[4]", arrayElementDisplayKey(4, "plain-string"))

	root := []any{
		map[string]any{"name": "chamomile", "origin": "egypt"},
		map[string]any{"id": "tea-02", "origin": "england"},
	}
	rendered := RenderModelSnapshot(root, ModelSnapshotConfig{
		Width:   80,
		Height:  16,
		NoColor: true,
	})
	assert.Contains(t, rendered, "[0] chamomile")
	assert.Contains(t, rendered, "[1] tea-02")
}

func TestHelp_QuestionMarkTogglesAndVisibleWidth(t *testing.T) {
	root := map[string]any{"k": "v"}
	m := InitialModel(root)
	m.Root = root
	m.WinWidth = 80
	m.WinHeight = 24
	m.KeyMode = KeyModeVim
	m.Tbl.Focus()
	m.applyLayout(true)

	// Open with '?'
	next, _ := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m1 := next.(*Model)
	require.True(t, m1.HelpVisible)

	// Close with '?'
	next, _ = m1.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m2 := next.(*Model)
	assert.False(t, m2.HelpVisible)

	// Help text documents f, Space, PgUp/PgDn, and p
	vimHelp := GenerateHelpText(CurrentMenuConfig(), true, nil, KeyModeVim)
	assert.Contains(t, vimHelp, "/ / f")
	assert.Contains(t, vimHelp, "Space")
	assert.Contains(t, vimHelp, "PgUp/PgDn")
	assert.Contains(t, vimHelp, "p / q")

	// HelpModel.View uses visible width (lipgloss.Width), not raw ANSI byte length
	hm := NewHelpModel()
	hm.Visible = true
	hm.NoColor = false
	hm.Width = 100
	box := hm.View()
	// Because the content is narrower than 100 visible cols, box width must remain well under 98
	// (if raw ANSI byte length were checked, it would be forced wide to 98 cols).
	assert.Less(t, lipgloss.Width(box), 90)
}

func TestExprMode_PreservesCursorMemoryAndHintsFromCustomView(t *testing.T) {
	t.Run("Enter preserves CursorByPath", func(t *testing.T) {
		root := map[string]any{
			"alpha": map[string]any{"x": 1},
			"beta":  map[string]any{"y": 2},
			"gamma": map[string]any{"z": 3},
		}
		m := InitialModel(root)
		m.Root = root
		m.WinWidth = 80
		m.WinHeight = 20
		m.CursorByPath[""] = 2
		m.CursorByPath["_.alpha"] = 1
		m.InputFocused = true
		m.PathInput.Focus()
		m.PathInput.SetValue("_.beta")

		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m2 := next.(*Model)
		assert.Equal(t, 2, m2.CursorByPath[""])
		assert.Equal(t, 1, m2.CursorByPath["_.alpha"])
	})

	t.Run("colon in custom view shows clear status hint without entering expr mode", func(t *testing.T) {
		m := newSchemaModel(t, listOfObjects(), listSchema())
		require.Equal(t, "list", m.ViewMode)

		next, _ := m.Update(tea.KeyPressMsg{Code: ':', Text: ":"})
		m1 := next.(*Model)
		assert.False(t, m1.InputFocused)
		assert.Contains(t, m1.CustomViewHint, "press v to switch")

		view := fmt.Sprint(m1.View().Content)
		assert.Contains(t, view, "press v to switch")

		// Next navigation key clears the transient hint
		next, _ = m1.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
		m2 := next.(*Model)
		assert.Empty(t, m2.CustomViewHint)
	})
}

func TestExitSplit_QSilentVsPPrintAndExit(t *testing.T) {
	root := map[string]any{"name": "demo", "count": 3}

	// 'q' quits silently
	mQuit := InitialModel(root)
	mQuit.Root = root
	mQuit.WinWidth = 80
	mQuit.WinHeight = 20
	mQuit.NoColor = true
	mQuit.Tbl.Focus()
	mQuit.applyLayout(true)
	mQuit.syncPathInputWithCursor()

	_, cmd := mQuit.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	require.NotNil(t, cmd)
	_ = cmd()
	assert.Empty(t, mQuit.PendingCLIExpr)

	// 'p' sets PendingCLIExpr and quits
	mPrint := InitialModel(root)
	mPrint.Root = root
	mPrint.WinWidth = 80
	mPrint.WinHeight = 20
	mPrint.NoColor = true
	mPrint.Tbl.Focus()
	mPrint.applyLayout(true)
	mPrint.syncPathInputWithCursor()

	_, cmd = mPrint.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	require.NotNil(t, cmd)
	_ = cmd()
	assert.Equal(t, "_.count", mPrint.PendingCLIExpr)

	// Footer advertises both 'p output' and 'q quit' at 80 cols
	rendered := RenderModelSnapshot(root, ModelSnapshotConfig{
		Width:   80,
		Height:  16,
		NoColor: true,
	})
	assert.Contains(t, rendered, "p output")
	assert.Contains(t, rendered, "q quit")
}

func TestEmptyCollections_EnterAndForwardAreCleanNoOps(t *testing.T) {
	for _, tc := range []struct {
		name string
		node any
	}{
		{"empty map", map[string]any{}},
		{"empty array", []any{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := InitialModel(tc.node)
			m.Root = tc.node
			m.WinWidth = 80
			m.WinHeight = 16
			m.NoColor = true
			m.Tbl.Focus()
			m.applyLayout(true)

			for _, msg := range []tea.KeyPressMsg{
				{Code: tea.KeyEnter},
				{Code: tea.KeyRight},
				{Code: 'l', Text: "l"},
			} {
				next, _ := m.Update(msg)
				m = *next.(*Model)
				assert.Empty(t, m.ErrMsg, "pressing %q on %s must not produce an error", msg.String(), tc.name)
			}
		})
	}
}

func TestLiteralValueMapKey_CopyPathAndCopyValue(t *testing.T) {
	root := map[string]any{
		"(value)": "real-map-entry",
	}
	m := InitialModel(root)
	m.Root = root
	m.WinWidth = 80
	m.WinHeight = 16
	m.NoColor = true
	m.Tbl.Focus()
	m.applyLayout(true)

	assert.Equal(t, `_["(value)"]`, m.selectedRowPath())

	val, err := m.resolveCopyValue()
	require.NoError(t, err)
	assert.Equal(t, "real-map-entry", val)
}

func TestFilter_ZeroMatchEnterDoesNotFreezeTable(t *testing.T) {
	root := map[string]any{
		"alpha": 1,
		"beta":  2,
	}
	m := InitialModel(root)
	m.Root = root
	m.WinWidth = 80
	m.WinHeight = 16
	m.NoColor = true
	m.Tbl.Focus()
	m.applyLayout(true)

	next, _ := m.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
	m1 := next.(*Model)
	for _, ch := range "zzz" {
		next, _ = m1.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
		m1 = next.(*Model)
	}
	require.True(t, m1.MapFilterActive)
	require.Empty(t, m1.AllRows)

	// Pressing Enter/Right on 0 matches must keep filter active instead of freezing the table
	next, _ = m1.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m2 := next.(*Model)
	assert.True(t, m2.MapFilterActive)

	// Esc cleanly exits filter and restores all rows for navigation
	next, _ = m2.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m3 := next.(*Model)
	assert.False(t, m3.MapFilterActive)
	assert.Len(t, m3.AllRows, 2)
}

func TestSearch_CommittedResultsAllowNAndRestoreCursorOnLeft(t *testing.T) {
	root := map[string]any{
		"a": map[string]any{"tag": "needle"},
		"b": map[string]any{"tag": "needle"},
		"c": map[string]any{"tag": "needle"},
	}
	m := InitialModel(root)
	m.Root = root
	m.WinWidth = 80
	m.WinHeight = 24
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.Tbl.Focus()
	m.applyLayout(true)

	// Search for "needle" and commit
	next, _ := m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m1 := next.(*Model)
	for _, ch := range "needle" {
		next, _ = m1.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
		m1 = next.(*Model)
	}
	next, _ = m1.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m1 = next.(*Model)
	require.True(t, m1.AdvancedSearchCommitted)
	require.GreaterOrEqual(t, len(m1.AdvancedSearchResults), 3)
	assert.Equal(t, 0, m1.Tbl.Cursor())

	// Press 'n' directly in committed search results table -> advances cursor without editing query
	next, _ = m1.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m2 := next.(*Model)
	assert.Equal(t, "needle", m2.AdvancedSearchQuery)
	assert.True(t, m2.AdvancedSearchCommitted)
	assert.Equal(t, 1, m2.Tbl.Cursor())

	// Press 'N' -> moves back to 0
	next, _ = m2.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
	m2 = next.(*Model)
	assert.Equal(t, 0, m2.Tbl.Cursor())

	// Drill into match 0 with Right, cycle to match 2 via 'n' twice, then Left back -> cursor restored to 2
	next, _ = m2.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m3 := next.(*Model)
	next, _ = m3.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m3 = next.(*Model)
	next, _ = m3.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m3 = next.(*Model)
	require.Equal(t, 2, m3.SearchContextIndex)

	next, _ = m3.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m4 := next.(*Model)
	require.True(t, m4.AdvancedSearchActive)
	assert.Equal(t, 2, m4.Tbl.Cursor())
}

func TestScalarScroll_DoesNotStallAfterTransientBannerOrResize(t *testing.T) {
	var lines []string
	for i := 1; i <= 40; i++ {
		lines = append(lines, fmt.Sprintf("line-%02d", i))
	}
	longText := strings.Join(lines, "\n")
	m := InitialModel(longText)
	m.Root = longText
	m.WinWidth = 80
	m.WinHeight = 16
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.ErrMsg = "line1\nline2\nline3"
	m.StatusType = "success"
	m.applyLayout(true)

	// Press G: clears non-sticky banner first so ScalarScroll matches post-clear maxScroll
	next, _ := m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	m1 := next.(*Model)
	bottomScroll := m1.ScalarScroll
	require.Greater(t, bottomScroll, 0)

	// Enlarge window so maxScroll shrinks below bottomScroll, then press 'k' -> must immediately scroll up
	m1.WinHeight = 22
	_, newMax := m1.scalarViewportMetrics()
	require.Less(t, newMax, bottomScroll)

	next, _ = m1.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	m2 := next.(*Model)
	assert.Equal(t, newMax-1, m2.ScalarScroll)
}

func TestEmacsCtrlG_CancelsHelpExprSearchAndFilter(t *testing.T) {
	root := map[string]any{"alpha": "one", "beta": "two"}

	// Help modal
	m := InitialModel(root)
	m.Root = root
	m.KeyMode = KeyModeEmacs
	m.WinWidth = 80
	m.WinHeight = 24
	m.HelpVisible = true
	next, _ := m.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	assert.False(t, next.(*Model).HelpVisible)

	// Expr input
	m2 := InitialModel(root)
	m2.Root = root
	m2.KeyMode = KeyModeEmacs
	m2.InputFocused = true
	m2.PathInput.Focus()
	next, _ = m2.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	assert.False(t, next.(*Model).InputFocused)

	// Search mode
	m3 := InitialModel(root)
	m3.Root = root
	m3.KeyMode = KeyModeEmacs
	m3.AdvancedSearchActive = true
	next, _ = m3.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	assert.False(t, next.(*Model).AdvancedSearchActive)

	// Filter mode
	m4 := InitialModel(root)
	m4.Root = root
	m4.KeyMode = KeyModeEmacs
	m4.MapFilterActive = true
	next, _ = m4.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	assert.False(t, next.(*Model).MapFilterActive)
}

func TestHelpOverlay_80x24PreservesCtrlSpaceHint(t *testing.T) {
	root := map[string]any{"name": "demo"}
	rendered := RenderModelSnapshot(root, ModelSnapshotConfig{
		Width:       80,
		Height:      24,
		NoColor:     true,
		HelpVisible: true,
		HelpTitle:   "Help",
		HelpText:    GenerateHelpText(CurrentMenuConfig(), true, nil, KeyModeVim),
	})
	assert.Contains(t, rendered, "Ctrl+Space")
	assert.Contains(t, rendered, "p / q")
}

func TestPrintFilteredArrayAndMap_PrintsAllMatches(t *testing.T) {
	t.Run("filtered array prints all matched elements", func(t *testing.T) {
		root := []any{
			map[string]any{"name": "alpha-svc", "env": "prod"},
			map[string]any{"name": "beta-db", "env": "dev"},
			map[string]any{"name": "gamma-svc", "env": "prod"},
		}
		m := InitialModel(root)
		m.Root = root
		m.WinWidth = 80
		m.WinHeight = 20
		m.NoColor = true
		m.Tbl.Focus()
		m.applyLayout(true)

		next, _ := m.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
		m1 := next.(*Model)
		for _, ch := range "svc" {
			next, _ = m1.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
			m1 = next.(*Model)
		}

		next, cmd := m1.Update(tea.KeyPressMsg{Code: tea.KeyF11})
		m2 := next.(*Model)
		require.NotNil(t, cmd)
		_ = cmd()
		require.True(t, m2.HasPendingCLINode)
		out := renderCLIOutput(m2.PendingCLINode, true)
		assert.Contains(t, out, "alpha-svc")
		assert.Contains(t, out, "gamma-svc")
		assert.NotContains(t, out, "beta-db")
	})

	t.Run("filtered map prints all matched entries", func(t *testing.T) {
		root := map[string]any{
			"firstName": "Alice",
			"lastName":  "Smith",
			"age":       30,
		}
		m := InitialModel(root)
		m.Root = root
		m.WinWidth = 80
		m.WinHeight = 20
		m.NoColor = true
		m.Tbl.Focus()
		m.applyLayout(true)

		next, _ := m.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
		m1 := next.(*Model)
		for _, ch := range "name" {
			next, _ = m1.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
			m1 = next.(*Model)
		}

		next, cmd := m1.Update(tea.KeyPressMsg{Code: tea.KeyF11})
		m2 := next.(*Model)
		require.NotNil(t, cmd)
		_ = cmd()
		require.True(t, m2.HasPendingCLINode)
		out := renderCLIOutput(m2.PendingCLINode, true)
		assert.Contains(t, out, "firstName")
		assert.Contains(t, out, "lastName")
		assert.NotContains(t, out, "age")
	})

	t.Run("function mode array type-ahead filter prints all matching indices", func(t *testing.T) {
		root := make([]any, 12)
		for i := range root {
			root[i] = fmt.Sprintf("item-%02d", i)
		}
		m := InitialModel(root)
		m.Root = root
		m.KeyMode = KeyModeFunction
		m.AllowFilter = true
		m.WinWidth = 80
		m.WinHeight = 20
		m.NoColor = true
		m.Tbl.Focus()
		m.applyLayout(true)

		next, _ := m.Update(tea.KeyPressMsg{Code: '1', Text: "1"})
		m1 := next.(*Model)
		require.True(t, m1.FilterActive)
		require.Equal(t, "1", m1.FilterBuffer)
		require.Len(t, m1.Tbl.Rows(), 3)

		view := m1.View().Content
		assert.Contains(t, view, "item-01")
		assert.Contains(t, view, "item-10")
		assert.Contains(t, view, "item-11")
		assert.NotContains(t, view, "item-00")
		assert.NotContains(t, view, "item-02")

		next, cmd := m1.Update(tea.KeyPressMsg{Code: tea.KeyF11})
		m2 := next.(*Model)
		require.NotNil(t, cmd)
		_ = cmd()
		require.True(t, m2.HasPendingCLINode)
		out := renderCLIOutput(m2.PendingCLINode, true)
		assert.Contains(t, out, "item-01")
		assert.Contains(t, out, "item-10")
		assert.Contains(t, out, "item-11")
		assert.NotContains(t, out, "item-00")
		assert.NotContains(t, out, "item-02")
	})

	t.Run("advanced search selection overrides hidden map filter on F11", func(t *testing.T) {
		root := map[string]any{
			"alpha": 1,
			"beta":  2,
		}
		m := InitialModel(root)
		m.Root = root
		m.KeyMode = KeyModeFunction
		m.WinWidth = 80
		m.WinHeight = 20
		m.NoColor = true
		m.Tbl.Focus()
		m.applyLayout(true)

		// Apply F4 filter for "alpha"
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyF4})
		m1 := next.(*Model)
		for _, ch := range "alpha" {
			next, _ = m1.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
			m1 = next.(*Model)
		}
		require.True(t, m1.MapFilterActive)
		require.Equal(t, "alpha", m1.MapFilterQuery)

		// Open F3 search for "beta" and commit with Enter
		next, _ = m1.Update(tea.KeyPressMsg{Code: tea.KeyF3})
		m2 := next.(*Model)
		for _, ch := range "beta" {
			next, _ = m2.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
			m2 = next.(*Model)
		}
		next, _ = m2.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m3 := next.(*Model)
		require.True(t, m3.AdvancedSearchActive)
		require.True(t, m3.AdvancedSearchCommitted)

		// F11 must print the selected search result (_.beta -> 2), not the hidden alpha filter
		next, cmd := m3.Update(tea.KeyPressMsg{Code: tea.KeyF11})
		m4 := next.(*Model)
		require.NotNil(t, cmd)
		_ = cmd()
		assert.False(t, m4.HasPendingCLINode)
		assert.Equal(t, "_.beta", m4.PendingCLIExpr)
		val, err := m4.evaluateForOutput(m4.PendingCLIExpr, m4.PendingCLIUseProjection)
		require.NoError(t, err)
		assert.EqualValues(t, 2, val)

		// Drilling into the search hit clears any hidden parent MapFilterActive.
		next, _ = m3.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m5 := next.(*Model)
		assert.False(t, m5.AdvancedSearchActive)
		assert.False(t, m5.MapFilterActive)
		assert.Empty(t, m5.MapFilterQuery)
	})
}

func TestSearch_NextInRestoredResultsMovesCursorWithoutDrilling(t *testing.T) {
	root := map[string]any{
		"a": map[string]any{"tag": "needle"},
		"b": map[string]any{"tag": "needle"},
		"c": map[string]any{"tag": "needle"},
	}
	m := InitialModel(root)
	m.Root = root
	m.WinWidth = 80
	m.WinHeight = 24
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.Tbl.Focus()
	m.applyLayout(true)

	next, _ := m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m1 := next.(*Model)
	for _, ch := range "needle" {
		next, _ = m1.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
		m1 = next.(*Model)
	}
	next, _ = m1.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m1 = next.(*Model)

	// Drill into hit 0 with Right, then press Left to restore search results table
	// (leaving both AdvancedSearchActive and SearchContextActive true).
	next, _ = m1.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m2 := next.(*Model)
	next, _ = m2.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m3 := next.(*Model)
	require.True(t, m3.AdvancedSearchActive)
	require.True(t, m3.SearchContextActive)
	require.Equal(t, 0, m3.Tbl.Cursor())

	// Pressing 'n' in the restored results table must move the cursor without drilling in.
	next, _ = m3.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m4 := next.(*Model)
	assert.True(t, m4.AdvancedSearchActive, "n in restored search results must stay in results table")
	assert.Equal(t, 1, m4.Tbl.Cursor())
}

func TestEmacsCtrlG_CleansUpCustomViewFilter(t *testing.T) {
	m := newSchemaModel(t, listOfObjects(), listSchema())
	m.KeyMode = KeyModeEmacs
	require.Equal(t, "list", m.ViewMode)

	// Activate list filter via Ctrl+L and type a query
	next, _ := m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
	m1 := next.(*Model)
	require.True(t, m1.AdvancedSearchActive)
	require.Equal(t, ListPanelModeFilter, m1.ListPanelMode)

	next, _ = m1.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	m1 = next.(*Model)
	require.Equal(t, "a", m1.ListViewState.Filter)

	// Emacs Ctrl+G must close the filter input AND clear the list filter & ListPanelMode.
	next, _ = m1.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	m2 := next.(*Model)
	assert.False(t, m2.AdvancedSearchActive)
	assert.Empty(t, m2.ListViewState.Filter)
	assert.Empty(t, m2.ListPanelMode)
}

func TestWrapScalarLine_PreservesCombiningMarks(t *testing.T) {
	// 'a' + combining acute accent (\u0301) is 1 display column; wrapping to 1 column
	// must keep the combining mark attached to 'a' and produce 2 lines, not 3.
	got := wrapScalarLine("a\u0301b", 1)
	assert.Equal(t, []string{"a\u0301", "b"}, got)
}
