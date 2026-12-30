package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	runewidth "github.com/mattn/go-runewidth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oakwood-commons/kvx/internal/formatter"
)

func splitTestServicesData() []interface{} {
	return []interface{}{
		map[string]interface{}{
			"name":        "api-gateway",
			"displayName": "API Edge Gateway",
			"status":      "running",
			"region":      "us-east-1",
			"version":     "2.4.1",
			"replicas":    4,
			"description": "Routes external HTTPS traffic and enforces rate limits.\nSupports mutual TLS and JWT verification.\nHandles regional failover.",
			"tags":        []interface{}{"http2", "mtls", "jwt"},
			"notes":       "Line 1\nLine 2\nLine 3\nLine 4\nLine 5\nLine 6\nLine 7\nLine 8\nLine 9\nLine 10\nLine 11\nLine 12",
		},
		map[string]interface{}{
			"name":        "auth-issuer",
			"displayName": "Auth Token Issuer",
			"status":      "running",
			"region":      "eu-west-1",
			"version":     "2.4.0",
			"replicas":    2,
			"description": "Issues short-lived workload credentials with automatic key rotation.",
			"tags":        []interface{}{"oidc", "jwks"},
			"notes":       "Issuer detail line A\nIssuer detail line B",
		},
		map[string]interface{}{
			"name":        "billing-worker",
			"displayName": "Billing Reconciler",
			"status":      "degraded",
			"region":      "us-west-2",
			"version":     "2.3.8",
			"replicas":    1,
			"description": "Aggregates metered API usage events.",
			"tags":        []interface{}{"batch"},
			"notes":       "Worker note",
		},
	}
}

func splitTestSchema() *DisplaySchema {
	return &DisplaySchema{
		Version:         "v1",
		Icon:            "*",
		CollectionTitle: "Services",
		List: &ListDisplayConfig{
			TitleField:    "name",
			SubtitleField: "description",
			BadgeFields:   []string{"status", "region"},
		},
		Detail: &DetailDisplayConfig{
			TitleField: "displayName",
			Sections: []DetailSection{
				{Fields: []string{"name", "version", "region", "status"}, Layout: DisplayLayoutInline},
				{Title: "Summary", Fields: []string{"description"}, Layout: DisplayLayoutParagraph},
				{Title: "Tags", Fields: []string{"tags"}, Layout: DisplayLayoutTags},
				{Title: "Notes", Fields: []string{"notes"}, Layout: DisplayLayoutParagraph},
				{Title: "Runtime", Fields: []string{"replicas"}, Layout: DisplayLayoutTable},
			},
		},
	}
}

func TestSplitPreview_ApplicabilityNonInterference(t *testing.T) {
	data := splitTestServicesData()
	schema := splitTestSchema()

	tests := []struct {
		name     string
		node     interface{}
		viewMode string
		hasLV    bool
		want     bool
	}{
		{"list view mode", data, "list", true, true},
		{"list view without state", data, "list", false, false},
		{"table slice node", data, "", false, true},
		{"table map node", map[string]interface{}{"k": "v"}, "", false, true},
		{"scalar string leaf", "plain-scalar", "", false, false},
		{"scalar int leaf", 42, "", false, false},
		{"status custom view", map[string]interface{}{"title": "Waiting"}, "status", false, false},
		{"diff custom view", data, "diff", false, false},
		{"detail custom view", data[0], "detail", false, false},
		{"form custom view", data[0], "form", false, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := &Model{
				Node:          tc.node,
				ViewMode:      tc.viewMode,
				DisplaySchema: schema,
				WinWidth:      120,
				WinHeight:     28,
			}
			if tc.hasLV {
				m.ListViewState = buildListViewModel(data, schema, 120, 28)
			}
			assert.Equal(t, tc.want, m.isSplitPreviewApplicable())
			if !tc.want {
				assert.False(t, m.isSplitPreviewActive())
			}
		})
	}
}

func TestSplitPreview_AutoActivationAndResizeHysteresis(t *testing.T) {
	data := splitTestServicesData()
	schema := splitTestSchema()

	// Start at 92 cols (< 110): auto split stays inactive.
	m := InitialModel(data)
	m.Root = data
	m.Node = data
	m.DisplaySchema = schema
	m.WinWidth = 92
	m.WinHeight = 26
	m.updateViewMode(data)
	m.syncSplitWidthState(92)
	assert.False(t, m.isSplitPreviewActive(), "92 cols fresh start should remain single-pane in auto mode")

	// Widen to 120 cols (>= 110): auto split activates.
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 26})
	m2 := updated.(*Model)
	assert.True(t, m2.isSplitPreviewActive(), "120 cols should auto-activate split preview on list")

	// Focus right pane, then shrink to 96 cols (>= 90): hysteresis keeps split active.
	m2.SplitFocusedRight = true
	updated, _ = m2.Update(tea.WindowSizeMsg{Width: 96, Height: 26})
	m3 := updated.(*Model)
	assert.True(t, m3.isSplitPreviewActive(), "96 cols should keep split active via hysteresis")
	assert.True(t, m3.SplitFocusedRight)

	// Shrink below minimum readable threshold (< 90): collapses to single-pane and clears right focus.
	updated, _ = m3.Update(tea.WindowSizeMsg{Width: 84, Height: 26})
	m4 := updated.(*Model)
	assert.False(t, m4.isSplitPreviewActive(), "84 cols (< 90) must collapse to single-pane")
	assert.False(t, m4.SplitFocusedRight, "narrow collapse must reset SplitFocusedRight")

	// Widen slightly to 100 cols (< 110 after collapse): stays single-pane until >= 110.
	updated, _ = m4.Update(tea.WindowSizeMsg{Width: 100, Height: 26})
	m5 := updated.(*Model)
	assert.False(t, m5.isSplitPreviewActive())
}

func TestSplitPreview_ConfigAndSchemaModes(t *testing.T) {
	mapNode := map[string]interface{}{
		"alpha": map[string]interface{}{"host": "acme.example.com", "port": 443},
		"beta":  map[string]interface{}{"host": "beta.example.com", "port": 8443},
	}

	// Default auto mode on a map at 120 cols stays off until toggled.
	mAuto := InitialModel(mapNode)
	mAuto.Root = mapNode
	mAuto.Node = mapNode
	mAuto.WinWidth = 120
	mAuto.WinHeight = 24
	mAuto.syncSplitWidthState(120)
	assert.False(t, mAuto.isSplitPreviewActive())

	// "always" mode activates automatically on maps at >= 90 cols.
	mAlways := mAuto
	mAlways.SplitPreviewMode = SplitPreviewAlways
	assert.True(t, mAlways.isSplitPreviewActive())

	// "off" mode on x-kvx-list suppresses auto-activation at 120 cols, but manual toggle still works.
	data := splitTestServicesData()
	schemaOff := splitTestSchema()
	schemaOff.List.SplitPreview = SplitPreviewOff
	schemaOff.List.SplitRatio = 0.35

	mOff := InitialModel(data)
	mOff.Root = data
	mOff.Node = data
	mOff.DisplaySchema = schemaOff
	mOff.WinWidth = 120
	mOff.WinHeight = 28
	mOff.updateViewMode(data)
	mOff.syncSplitWidthState(120)
	assert.False(t, mOff.isSplitPreviewActive(), "schema splitPreview=off should suppress auto-split")
	assert.InDelta(t, 0.35, mOff.effectiveSplitLeftRatio(), 0.001)

	menuActionToggleSplit(&mOff)
	assert.True(t, mOff.isSplitPreviewActive(), "manual toggle should enable split even when mode is off")
}

func TestSplitPreview_ToggleAcrossAllKeyModesAndInputSafety(t *testing.T) {
	mapNode := map[string]interface{}{
		"services": splitTestServicesData(),
		"version":  "1.0.0",
	}

	t.Run("vim s toggles split on map and updates on j/k without intercepting input", func(t *testing.T) {
		m := InitialModel(mapNode)
		m.Root = mapNode
		m.Node = mapNode
		m.KeyMode = KeyModeVim
		m.WinWidth = 120
		m.WinHeight = 24
		m.applyLayout(true)

		require.False(t, m.isSplitPreviewActive())
		updated, _ := m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
		m2 := updated.(*Model)
		assert.True(t, m2.isSplitPreviewActive(), "vim 's' should enable split preview")

		// Move selection down with 'j' and verify preview updates, then focus right pane and toggle OFF ('s').
		updated, _ = m2.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
		mMoved := updated.(*Model)
		entry := mMoved.ensureSplitPreviewCached(60, true, nil)
		assert.Contains(t, strings.Join(entry.lines, "\n"), "1.0.0")

		updated, _ = mMoved.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		mFocused := updated.(*Model)
		require.True(t, mFocused.SplitFocusedRight)
		updated, _ = mFocused.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
		mOff := updated.(*Model)
		assert.False(t, mOff.isSplitPreviewActive(), "pressing 's' again should toggle split preview off")
		assert.False(t, mOff.SplitFocusedRight, "toggling split off must clear SplitFocusedRight")

		// Re-enable split and enter expression mode (':'): typing 's' + Tab must NOT toggle split or steal Tab completion.
		updated, _ = mOff.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
		m2 = updated.(*Model)
		updated, _ = m2.Update(tea.KeyPressMsg{Code: ':', Text: ":"})
		m3 := updated.(*Model)
		require.True(t, m3.InputFocused)
		updated, _ = m3.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
		m4 := updated.(*Model)
		assert.True(t, m4.isSplitPreviewActive(), "typing 's' in expression input must not toggle split")
		assert.Contains(t, m4.PathInput.Value(), "s")

		updated, _ = m4.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		m5 := updated.(*Model)
		assert.False(t, m5.SplitFocusedRight, "Tab inside focused expression input must not focus split pane")
	})

	t.Run("emacs alt+s toggles split while plain s stays type-ahead in list view", func(t *testing.T) {
		data := splitTestServicesData()
		schema := splitTestSchema()
		schema.List.SplitPreview = SplitPreviewOff

		m := InitialModel(data)
		m.Root = data
		m.Node = data
		m.DisplaySchema = schema
		m.KeyMode = KeyModeEmacs
		m.WinWidth = 120
		m.WinHeight = 26
		m.updateViewMode(data)
		m.applyLayout(true)

		// Plain 's' in emacs list view filters items instead of toggling split.
		updated, _ := m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
		m2 := updated.(*Model)
		assert.False(t, m2.isSplitPreviewActive())
		assert.Equal(t, "s", m2.ListViewState.Filter)

		// Alt+s toggles split on.
		updated, _ = m2.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModAlt})
		m3 := updated.(*Model)
		assert.True(t, m3.isSplitPreviewActive(), "emacs Alt+s should toggle split preview")
	})

	t.Run("function mode F7 toggles split while plain s filters", func(t *testing.T) {
		m := InitialModel(mapNode)
		m.Root = mapNode
		m.Node = mapNode
		m.KeyMode = KeyModeFunction
		m.WinWidth = 120
		m.WinHeight = 24
		m.applyLayout(true)

		updated, _ := m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
		m2 := updated.(*Model)
		assert.False(t, m2.isSplitPreviewActive())
		assert.Equal(t, "s", m2.FilterBuffer)

		updated, _ = m2.Update(tea.KeyPressMsg{Code: tea.KeyF7})
		m3 := updated.(*Model)
		assert.True(t, m3.isSplitPreviewActive(), "function mode F7 should toggle split preview")
	})

	t.Run("status view falls through F7 to status actions", func(t *testing.T) {
		node := map[string]interface{}{"title": "Device Auth", "code": "ABCD-1234"}
		m := InitialModel(node)
		m.Root = node
		m.Node = node
		m.WinWidth = 120
		m.WinHeight = 24
		m.KeyMode = KeyModeFunction
		m.DisplaySchema = &DisplaySchema{
			Status: &StatusDisplayConfig{TitleField: "title"},
		}
		m.updateViewMode(node)
		require.Equal(t, "status", m.ViewMode)

		handled, cmd := m.handleMenuKey("f7")
		assert.False(t, handled, "F7 must fall through in status view mode")
		assert.Nil(t, cmd)
	})

	t.Run("F7 does not toggle split while expression, search, or map-filter input is active", func(t *testing.T) {
		// Expression input active (F6).
		mExpr := InitialModel(mapNode)
		mExpr.Root = mapNode
		mExpr.Node = mapNode
		mExpr.KeyMode = KeyModeFunction
		mExpr.WinWidth = 120
		mExpr.WinHeight = 24
		mExpr.applyLayout(true)

		updated, _ := mExpr.Update(tea.KeyPressMsg{Code: tea.KeyF6})
		mExpr2 := updated.(*Model)
		require.True(t, mExpr2.InputFocused)
		require.False(t, mExpr2.isSplitPreviewActive())

		updated, _ = mExpr2.Update(tea.KeyPressMsg{Code: tea.KeyF7})
		mExpr3 := updated.(*Model)
		assert.False(t, mExpr3.isSplitPreviewActive(), "F7 must not toggle split while expression input is focused")
		assert.False(t, mExpr3.SplitUserSet)

		// Search input active (F3) on list view where auto-split is active.
		listData := splitTestServicesData()
		listSchema := splitTestSchema()
		mSearch := InitialModel(listData)
		mSearch.Root = listData
		mSearch.Node = listData
		mSearch.DisplaySchema = listSchema
		mSearch.KeyMode = KeyModeFunction
		mSearch.WinWidth = 120
		mSearch.WinHeight = 26
		mSearch.updateViewMode(listData)
		mSearch.syncSplitWidthState(120)
		mSearch.applyLayout(true)
		require.True(t, mSearch.isSplitPreviewActive())

		updated, _ = mSearch.Update(tea.KeyPressMsg{Code: tea.KeyF3})
		mSearch2 := updated.(*Model)
		require.True(t, mSearch2.AdvancedSearchActive)

		updated, _ = mSearch2.Update(tea.KeyPressMsg{Code: tea.KeyF7})
		mSearch3 := updated.(*Model)
		assert.True(t, mSearch3.isSplitPreviewActive(), "F7 must not collapse split while search input is active")
		assert.False(t, mSearch3.SplitUserSet)

		// Map filter input active (F4).
		mMapFilter := InitialModel(mapNode)
		mMapFilter.Root = mapNode
		mMapFilter.Node = mapNode
		mMapFilter.KeyMode = KeyModeFunction
		mMapFilter.WinWidth = 120
		mMapFilter.WinHeight = 24
		mMapFilter.applyLayout(true)

		updated, _ = mMapFilter.Update(tea.KeyPressMsg{Code: tea.KeyF4})
		mMapFilter2 := updated.(*Model)
		require.True(t, mMapFilter2.MapFilterActive)

		updated, _ = mMapFilter2.Update(tea.KeyPressMsg{Code: tea.KeyF7})
		mMapFilter3 := updated.(*Model)
		assert.False(t, mMapFilter3.isSplitPreviewActive(), "F7 must not toggle split while map-filter input is active")
		assert.False(t, mMapFilter3.SplitUserSet)
	})
}

func TestSplitPreview_FocusScrollAndBackStateMachine(t *testing.T) {
	data := splitTestServicesData()
	schema := splitTestSchema()

	// Snapshot with startup keys: auto-split on at 120x16, Enter focuses right detail pane,
	// j and PgDn scroll right pane, h returns focus to left list without popping history,
	// j moves to second service ("Auth Token Issuer") and resets right scroll to 0.
	frameFocusedScrolled := RenderModelSnapshot(data, ModelSnapshotConfig{
		Width:     120,
		Height:    16,
		NoColor:   true,
		StartKeys: []string{"<Tab>", "j", "<PgDn>"},
		Configure: func(m *Model) {
			m.DisplaySchema = schema
		},
	})
	assert.Contains(t, frameFocusedScrolled, "API Edge Gateway")
	assert.Contains(t, frameFocusedScrolled, "Esc: list", "right pane should display focus return hint when focused")
	assert.NotContains(t, frameFocusedScrolled, " 1-", "scrolling down should advance past line 1")

	frameReturnAndMove := RenderModelSnapshot(data, ModelSnapshotConfig{
		Width:     120,
		Height:    16,
		NoColor:   true,
		StartKeys: []string{"<Enter>", "<PgDn>", "h", "j"},
		Configure: func(m *Model) {
			m.DisplaySchema = schema
		},
	})
	assert.Contains(t, frameReturnAndMove, "Auth Token Issuer", "after returning focus with h, j should select second item")
	assert.NotContains(t, frameReturnAndMove, "Esc: list", "h should return focus to left pane")

	// Verify Shift+Tab (<S-Tab>) and Esc also toggle/return focus cleanly.
	frameShiftTabEsc := RenderModelSnapshot(data, ModelSnapshotConfig{
		Width:     120,
		Height:    18,
		NoColor:   true,
		StartKeys: []string{"<S-Tab>", "G", "<Esc>"},
		Configure: func(m *Model) {
			m.DisplaySchema = schema
		},
	})
	assert.NotContains(t, frameShiftTabEsc, "Esc: list", "Esc should return focus from right preview pane to left list")
}

func TestSplitPreview_ActiveBorderColorsAndFullWidthChrome(t *testing.T) {
	prevTheme := CurrentTheme()
	defer SetTheme(prevTheme)
	SetTheme(Theme{
		KeyColor:       lipgloss.Color("81"),
		ValueColor:     lipgloss.Color("250"),
		HeaderFG:       lipgloss.Color("#00ffaa"),
		HeaderBG:       lipgloss.Color("234"),
		BorderStyle:    "rounded",
		SelectedFG:     lipgloss.Color("254"),
		SelectedBG:     lipgloss.Color("24"),
		SeparatorColor: lipgloss.Color("#445566"),
		StatusColor:    lipgloss.Color("81"),
		StatusError:    lipgloss.Color("203"),
		StatusSuccess:  lipgloss.Color("114"),
		FooterFG:       lipgloss.Color("245"),
		FooterBG:       lipgloss.Color("234"),
		HelpKey:        lipgloss.Color("81"),
		HelpValue:      lipgloss.Color("248"),
	})

	data := splitTestServicesData()
	schema := splitTestSchema()

	leftFocused := RenderModelSnapshot(data, ModelSnapshotConfig{
		Width:   120,
		Height:  24,
		NoColor: false,
		Configure: func(m *Model) {
			m.DisplaySchema = schema
		},
	})
	rightFocused := RenderModelSnapshot(data, ModelSnapshotConfig{
		Width:     120,
		Height:    24,
		NoColor:   false,
		StartKeys: []string{"<Tab>"},
		Configure: func(m *Model) {
			m.DisplaySchema = schema
		},
	})
	assert.NotEqual(t, leftFocused, rightFocused, "focusing right pane must swap active/unfocused border styling")

	// Open search bar ('/') while split is active: search bar and footer must span full 120 columns.
	withSearch := RenderModelSnapshot(data, ModelSnapshotConfig{
		Width:     120,
		Height:    24,
		NoColor:   true,
		StartKeys: []string{"/gateway"},
		Configure: func(m *Model) {
			m.DisplaySchema = schema
		},
	})
	lines := strings.Split(strings.TrimRight(withSearch, "\n"), "\n")
	require.Equal(t, 24, len(lines))
	for i, line := range lines {
		visW := runewidth.StringWidth(ansiRegexp.ReplaceAllString(line, ""))
		assert.LessOrEqualf(t, visW, 120, "line %d exceeded window width 120 (got %d)", i, visW)
	}
	// Search input top border should be a single full-width border (one ╭ and one ╮), whereas split data top line has two ╭╭.
	assert.Equal(t, 2, strings.Count(lines[0], "╭"), "data panel top line should have left and right split borders")
	searchTopLine := ""
	for _, ln := range lines {
		if strings.Contains(ln, "Search") && strings.Contains(ln, "╭") {
			searchTopLine = ln
			break
		}
	}
	require.NotEmpty(t, searchTopLine, "expected full-width Search input panel")
	assert.Equal(t, 1, strings.Count(searchTopLine, "╭"), "Search input bar must remain full-width (unsplit)")
	assert.Equal(t, 120, runewidth.StringWidth(ansiRegexp.ReplaceAllString(searchTopLine, "")))
}

func TestSplitPreview_DecodedScalarAndNarrowGracefulDegradation(t *testing.T) {
	node := map[string]interface{}{
		"payload": `{"issuer":"https://auth.example.com","aud":"kvx-cli","exp":1893456000}`,
		"plain":   "hello world",
	}

	decodedPreview := RenderModelSnapshot(node, ModelSnapshotConfig{
		Width:     120,
		Height:    20,
		NoColor:   true,
		StartKeys: []string{"s"},
	})
	assert.Contains(t, decodedPreview, "decoded preview")
	assert.Contains(t, decodedPreview, "https://auth.example.com")

	// Narrow widths (< 90 cols) degrade gracefully without clipped borders or panics.
	for _, narrowW := range []int{89, 80, 60, 40, 20} {
		out := RenderModelSnapshot(splitTestServicesData(), ModelSnapshotConfig{
			Width:     narrowW,
			Height:    18,
			NoColor:   true,
			StartKeys: []string{"s", "j"},
			Configure: func(m *Model) {
				m.DisplaySchema = splitTestSchema()
			},
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.NotEmpty(t, lines)
		assert.Equal(t, 1, strings.Count(lines[0], "╭"), "width %d (< 90) should collapse to single-pane", narrowW)
	}
}

func TestSplitPreview_LargeNestedCollectionCap(t *testing.T) {
	huge := make([]interface{}, 2000)
	for i := range huge {
		huge[i] = map[string]interface{}{
			"id":     i,
			"name":   fmt.Sprintf("item-%04d", i),
			"status": "ready",
		}
	}
	root := map[string]interface{}{
		"catalog": huge,
	}

	out := RenderModelSnapshot(root, ModelSnapshotConfig{
		Width:     120,
		Height:    24,
		NoColor:   true,
		StartKeys: []string{"s"},
	})
	assert.Contains(t, out, "item-0000")
	assert.Contains(t, out, "/42", "unfocused preview should cap 2000 items to 40 rows + header + notice (42 lines)")

	// Focusing right pane expands preview cap to 500 items and scrolling to bottom shows truncation notice.
	focusedBottom := RenderModelSnapshot(root, ModelSnapshotConfig{
		Width:     120,
		Height:    24,
		NoColor:   true,
		StartKeys: []string{"s", "<Tab>", "G"},
	})
	assert.Contains(t, focusedBottom, "... (1500 more items)")
}

func TestSplitPreview_SchemalessHomogeneousArrayRawExprAndSafety(t *testing.T) {
	t.Run("schemaless homogeneous object-array auto-splits at >= 110 cols and drills in on Enter", func(t *testing.T) {
		arr := splitTestServicesData()
		snap := RenderModelSnapshot(arr, ModelSnapshotConfig{
			Width:     120,
			Height:    20,
			NoColor:   true,
			StartKeys: []string{"j"},
		})
		lines := strings.Split(strings.TrimRight(snap, "\n"), "\n")
		require.NotEmpty(t, lines)
		assert.Equal(t, 2, strings.Count(lines[0], "╭"), "schemaless object-array should auto-split at 120 cols")
		assert.Contains(t, snap, "auth-issuer", "right pane should preview highlighted object row")

		drilled := RenderModelSnapshot(arr, ModelSnapshotConfig{
			Width:     120,
			Height:    20,
			NoColor:   true,
			StartKeys: []string{"j", "<Enter>"},
		})
		assert.Contains(t, drilled, "_[1]", "Enter on schemaless object-array should drill into selected object")
	})

	t.Run("raw view toggle survives expression evaluation and Esc back to schema view", func(t *testing.T) {
		data := splitTestServicesData()
		schema := splitTestSchema()
		snap := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:     120,
			Height:    22,
			NoColor:   true,
			StartKeys: []string{"v", ":", "_[0]", "<Enter>", "<Esc>", "v"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
			},
		})
		assert.Contains(t, snap, "API Edge Gateway", "pressing v after expression evaluation should restore schema detail view")
	})

	t.Run("zero-match filter shows no matches and control chars do not break borders", func(t *testing.T) {
		arr := splitTestServicesData()
		zeroMatch := RenderModelSnapshot(arr, ModelSnapshotConfig{
			Width:     120,
			Height:    18,
			NoColor:   true,
			StartKeys: []string{"z", "z", "z"},
			Configure: func(m *Model) {
				m.KeyMode = KeyModeFunction
			},
		})
		assert.Contains(t, zeroMatch, "(no matches)")

		untrusted := map[string]interface{}{
			"bad\nkey": "line1\nline2\x1b]52;c;dGVzdA==\x07\x1b[31mred",
		}
		mUntrusted := InitialModel(untrusted)
		mUntrusted.Root = untrusted
		mUntrusted.Node = untrusted
		mUntrusted.WinWidth = 120
		mUntrusted.WinHeight = 18
		mUntrusted.NoColor = true
		entry := mUntrusted.ensureSplitPreviewCached(72, true, nil)
		joinedRight := strings.Join(entry.lines, "\n")
		assert.NotContains(t, entry.title, "\n")
		assert.NotContains(t, joinedRight, "\x1b]52;", "OSC escape sequence from untrusted scalar must be escaped in split preview")
		assert.Contains(t, joinedRight, "line1")
		assert.Contains(t, joinedRight, "line2\\x1b]52;")

		multiLineMap := map[string]interface{}{
			"multi_line": "line1\nline2\nline3",
		}
		safeSnap := RenderModelSnapshot(multiLineMap, ModelSnapshotConfig{
			Width:     120,
			Height:    18,
			NoColor:   true,
			StartKeys: []string{"s"},
		})
		safeLines := strings.Split(strings.TrimRight(safeSnap, "\n"), "\n")
		require.Equal(t, 18, len(safeLines))
		assert.Contains(t, safeSnap, "line1")
		assert.Contains(t, safeSnap, "line2")
		for i, ln := range safeLines {
			plain := ansiRegexp.ReplaceAllString(ln, "")
			assert.LessOrEqualf(t, runewidth.StringWidth(plain), 120, "line %d overflowed width 120", i)
		}

		// Direct border title/footer sanitization check for multi-line and OSC payloads in keys/labels.
		panel := panelWithTitleAndBorderColor("bad\nkey\x1b]52;c;dGVzdA==\x07", "body", 40, 5, lipgloss.RoundedBorder(), nil, true)
		panel = addBottomLabelWithBorderColor(panel, "left\ntext", "very-long-right-footer-label-exceeding-forty-columns", 40, nil)
		assert.NotContains(t, panel, "\x1b]52;")
		panelLines := strings.Split(panel, "\n")
		require.Equal(t, 5, len(panelLines))
		for i, ln := range panelLines {
			plain := ansiRegexp.ReplaceAllString(ln, "")
			assert.Equal(t, 40, runewidth.StringWidth(plain), "panel line %d must stay exact width 40", i)
		}
	})
}

func TestSplitPreview_EscapesControlsBeforeStylingAcrossAllPreviewRenderers(t *testing.T) {
	osc := "\x1b]52;c;dGVzdA==\x07"
	csiClear := "\x1b[2J"
	c1Osc := "\u009d52;c;dGVzdA==\x07"

	t.Run("detail preview escapes headings, keys, and values while preserving paragraph newlines, hints, and styling", func(t *testing.T) {
		item := map[string]interface{}{
			"displayName": "Gateway " + osc,
			"status":      "running",
			"region":      "us-east-1 " + csiClear,
			"summary":     "First paragraph " + osc + "\nSecond paragraph with `code " + c1Osc + "` span",
			"tags":        []interface{}{"edge" + osc, "mtls"},
			"snippet":     "# comment " + osc + "\n$ echo ok",
			"bad\x07key":  "secret-val-" + osc,
			"instances": []interface{}{
				map[string]interface{}{
					"pod" + osc: "gw-0-" + osc,
					"health":    "healthy",
				},
			},
		}
		data := []interface{}{item}
		schema := &DisplaySchema{
			Version: "v1",
			Icon:    "*" + osc,
			List:    &ListDisplayConfig{TitleField: "displayName"},
			Detail: &DetailDisplayConfig{
				TitleField: "displayName",
				Sections: []DetailSection{
					{Fields: []string{"status", "region"}, Layout: DisplayLayoutInline},
					{Title: "Summary " + osc, Fields: []string{"summary"}, Layout: DisplayLayoutParagraph},
					{Title: "Tags", Fields: []string{"tags"}, Layout: DisplayLayoutTags},
					{Title: "Commands", Fields: []string{"snippet"}, Layout: DisplayLayoutCode},
					{Title: "Metadata", Fields: []string{"bad\x07key", "instances"}, Layout: DisplayLayoutTable},
				},
			},
			ColumnHints: map[string]formatter.ColumnHint{
				"status":     {Format: formatter.SemanticFormatStatus},
				"health":     {Format: formatter.SemanticFormatStatus},
				"bad\x07key": {DisplayName: "Clean Label " + osc},
			},
		}

		m := InitialModel(data)
		m.Root = data
		m.Node = data
		m.DisplaySchema = schema
		m.WinWidth = 130
		m.WinHeight = 32
		m.NoColor = false
		m.updateViewMode(data)
		m.syncSplitWidthState(130)

		entry := m.ensureSplitPreviewCached(78, false, nil)
		joined := strings.Join(entry.lines, "\n")

		assert.NotContains(t, entry.title, "\x1b]52;")
		assert.NotContains(t, joined, "\x1b]52;", "detail preview must escape OSC 52 payloads")
		assert.NotContains(t, joined, "\x1b[2J", "detail preview must escape CSI clear-screen sequences")
		assert.NotContains(t, joined, "\u009d52;", "detail preview must escape C1 control sequences")
		assert.Contains(t, joined, "\x1b[", "legitimate theme ANSI SGR styling must remain intact")

		plain := ansiRegexp.ReplaceAllString(joined, "")
		assert.Contains(t, plain, "First paragraph \\x1b]52;")
		assert.Contains(t, plain, "\nSecond paragraph with code \\u009d52;")
		assert.Contains(t, plain, "Clean Label \\x1b]52;", "column hint lookup by raw key must survive control escaping")
	})

	t.Run("fallback collection and decoded collection previews escape controls before styling", func(t *testing.T) {
		decodedMapJSON := `{"evil\u001b]52;c;dGVzdA==\u0007key":"val\u001b]52;c;dGVzdA==\u0007","status":"healthy"}`
		decodedTableJSON := `[{"col\u001b]52;c;dGVzdA==\u0007":"cell\u001b]52;c;dGVzdA==\u0007"}]`
		root := map[string]interface{}{
			"a_homog": []interface{}{
				map[string]interface{}{"name": "row-" + osc, "status": "running"},
			},
			"b_hetero": []interface{}{
				"elem-" + osc,
				42,
			},
			"c_map": map[string]interface{}{
				"k" + osc: "lineA\nlineB" + osc,
			},
			"d_decoded_map":   decodedMapJSON,
			"e_decoded_table": decodedTableJSON,
		}

		m := InitialModel(root)
		m.Root = root
		m.Node = root
		m.WinWidth = 130
		m.WinHeight = 26
		m.NoColor = false
		m.SplitPreviewMode = SplitPreviewAlways
		m.ColumnHints = map[string]formatter.ColumnHint{
			"status": {Format: formatter.SemanticFormatStatus},
		}
		m.applyLayout(true)

		for rowIdx := range 5 {
			m.Tbl.SetCursor(rowIdx)
			m.splitPreviewCache = nil
			entry := m.ensureSplitPreviewCached(78, false, m.ColumnHints)
			joined := strings.Join(entry.lines, "\n")
			assert.NotContainsf(t, joined, "\x1b]52;", "row %d preview leaked raw OSC 52 sequence", rowIdx)
			assert.Containsf(t, joined, "\x1b[", "row %d preview should retain legitimate ANSI styling", rowIdx)
		}
	})
}

func TestSplitPreview_ExactMapKeysBeforeSentinelAndIndexParsing(t *testing.T) {
	trickyMap := map[string]interface{}{
		"":        "empty-key-value",
		"(value)": "literal-sentinel-value",
		"0":       "plain-zero-value",
		"[0]":     "bracket-zero-value",
	}

	m := InitialModel(trickyMap)
	m.Root = trickyMap
	m.Node = trickyMap
	m.WinWidth = 120
	m.WinHeight = 20
	m.NoColor = true
	m.SplitPreviewMode = SplitPreviewAlways
	m.applyLayout(true)

	expectedByKey := map[string]string{
		"":        "empty-key-value",
		"(value)": "literal-sentinel-value",
		"0":       "plain-zero-value",
		"[0]":     "bracket-zero-value",
	}

	require.Equal(t, len(expectedByKey), len(m.AllRowKeys))
	for i, key := range m.AllRowKeys {
		m.Tbl.SetCursor(i)
		m.splitPreviewCache = nil
		entry := m.ensureSplitPreviewCached(70, true, nil)
		joined := strings.Join(entry.lines, "\n")
		assert.Containsf(t, joined, expectedByKey[key], "highlighting map key %q must preview its exact value", key)
	}

	// Truly empty map still renders (empty) preview.
	emptyMap := map[string]interface{}{}
	mEmpty := InitialModel(emptyMap)
	mEmpty.Root = emptyMap
	mEmpty.Node = emptyMap
	mEmpty.WinWidth = 120
	mEmpty.WinHeight = 20
	entryEmpty := mEmpty.ensureSplitPreviewCached(70, true, nil)
	assert.Contains(t, strings.Join(entryEmpty.lines, "\n"), "(empty)")
}

func TestSplitPreview_DetailPreviewCollectionAndTextCaps(t *testing.T) {
	const totalCount = 620
	nestedRows := make([]interface{}, totalCount)
	paraLines := make([]string, totalCount)
	codeLines := make([]string, totalCount)
	tags := make([]interface{}, totalCount)
	for i := range totalCount {
		nestedRows[i] = map[string]interface{}{
			"id":   i,
			"name": fmt.Sprintf("pod-%04d", i),
		}
		paraLines[i] = fmt.Sprintf("Paragraph line %04d", i)
		codeLines[i] = fmt.Sprintf("$ run-step-%04d", i)
		tags[i] = fmt.Sprintf("tag-%04d", i)
	}

	item := map[string]interface{}{
		"name":      "mega-service",
		"summary":   strings.Join(paraLines, "\n"),
		"tags":      tags,
		"commands":  strings.Join(codeLines, "\n"),
		"instances": nestedRows,
		"replicas":  6,
	}
	data := []interface{}{item}
	schema := &DisplaySchema{
		Version: "v1",
		List:    &ListDisplayConfig{TitleField: "name"},
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Title: "Summary", Fields: []string{"summary"}, Layout: DisplayLayoutParagraph},
				{Title: "Tags", Fields: []string{"tags"}, Layout: DisplayLayoutTags},
				{Title: "Commands", Fields: []string{"commands"}, Layout: DisplayLayoutCode},
				{Title: "Instances", Fields: []string{"instances"}, Layout: DisplayLayoutTable},
				{Title: "Runtime", Fields: []string{"replicas"}, Layout: DisplayLayoutTable},
			},
		},
	}

	m := InitialModel(data)
	m.Root = data
	m.Node = data
	m.DisplaySchema = schema
	m.WinWidth = 130
	m.WinHeight = 28
	m.NoColor = true
	m.updateViewMode(data)
	m.syncSplitWidthState(130)

	// Unfocused split preview caps collections and text blocks at 40 items/lines with truncation notices,
	// while still rendering trailing sections ("Runtime").
	unfocusedEntry := m.ensureSplitPreviewCached(78, true, nil)
	unfocusedJoined := strings.Join(unfocusedEntry.lines, "\n")
	assert.Contains(t, unfocusedJoined, "Paragraph line 0039")
	assert.NotContains(t, unfocusedJoined, "Paragraph line 0040")
	assert.Contains(t, unfocusedJoined, "... (580 more lines)")
	assert.Contains(t, unfocusedJoined, "pod-0039")
	assert.NotContains(t, unfocusedJoined, "pod-0040")
	assert.Contains(t, unfocusedJoined, "... (580 more items)")
	assert.Contains(t, unfocusedJoined, "Runtime", "trailing sections must remain visible below capped sections")

	// Focusing the right pane expands preview caps to 500 items/lines.
	m.SplitFocusedRight = true
	focusedEntry := m.ensureSplitPreviewCached(78, true, nil)
	focusedJoined := strings.Join(focusedEntry.lines, "\n")
	assert.Contains(t, focusedJoined, "Paragraph line 0499")
	assert.NotContains(t, focusedJoined, "Paragraph line 0500")
	assert.Contains(t, focusedJoined, "... (120 more lines)")
	assert.Contains(t, focusedJoined, "pod-0499")
	assert.NotContains(t, focusedJoined, "pod-0500")
	assert.Contains(t, focusedJoined, "... (120 more items)")

	// Full-screen detail view and static cards remain uncapped.
	fullDV := BuildDetailView(item, schema, 120, 40)
	require.NotNil(t, fullDV)
	var fullLines []string
	for _, sec := range fullDV.Sections {
		fullLines = append(fullLines, sec.Lines...)
	}
	fullJoined := stripANSI(strings.Join(fullLines, "\n"))
	assert.Contains(t, fullJoined, "Paragraph line 0619")
	assert.Contains(t, fullJoined, "pod-0619")
	assert.NotContains(t, fullJoined, "more items)")
	assert.NotContains(t, fullJoined, "more lines)")

	// Inline collections, oversized collection cells, and scroll cache key consistency with ColumnHints.
	inlineSlice := make([]interface{}, 120)
	inlineMap := make(map[string]interface{}, 120)
	for i := range 120 {
		inlineSlice[i] = fmt.Sprintf("member-%03d", i)
		inlineMap[fmt.Sprintf("k%03d", i)] = i
	}
	inlineItem := map[string]interface{}{
		"name":    "inline-heavy",
		"members": inlineSlice,
		"labels":  inlineMap,
	}
	inlineSchema := &DisplaySchema{
		Version: "v1",
		List:    &ListDisplayConfig{TitleField: "name"},
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Fields: []string{"members", "labels"}, Layout: DisplayLayoutInline},
			},
		},
	}
	mInline := InitialModel([]interface{}{inlineItem})
	mInline.Root = []interface{}{inlineItem}
	mInline.Node = []interface{}{inlineItem}
	mInline.DisplaySchema = inlineSchema
	mInline.WinWidth = 130
	mInline.WinHeight = 24
	mInline.NoColor = true
	mInline.updateViewMode([]interface{}{inlineItem})
	mInline.syncSplitWidthState(130)
	inlineEntry := mInline.ensureSplitPreviewCached(0, true, nil)
	assert.Contains(t, strings.Join(inlineEntry.lines, "\n"), "... (160 more items)", "inline slice and map exceeding 40 items must emit truncation notice")

	fullInlineLines := renderInlineSectionWith(inlineItem, []string{"members"}, 4000, nil, DetailRenderConfig{Theme: CurrentTheme(), NoColor: true})
	require.Len(t, fullInlineLines, 1)
	assert.Contains(t, fullInlineLines[0], "member-119", "full-screen inline rendering must remain uncapped")

	// Schemaless collection with a 1 MiB cell string and nonempty m.ColumnHints preserves cache identity across scrolling.
	oneMiB := strings.Repeat("x", 1<<20)
	bigCollectionRoot := map[string]interface{}{
		"records": []interface{}{
			map[string]interface{}{"id": 1, "blob": oneMiB, "status": "healthy"},
			map[string]interface{}{"id": 2, "blob": "short", "status": "running"},
		},
	}
	mBig := InitialModel(bigCollectionRoot)
	mBig.Root = bigCollectionRoot
	mBig.Node = bigCollectionRoot
	mBig.WinWidth = 120
	mBig.WinHeight = 20
	mBig.NoColor = true
	mBig.SplitPreviewMode = SplitPreviewAlways
	mBig.SplitFocusedRight = true
	mBig.ColumnHints = map[string]formatter.ColumnHint{
		"status": {Format: formatter.SemanticFormatStatus},
	}
	mBig.applyLayout(true)

	stateBefore := panelLayoutStateFromModel(&mBig, PanelLayoutModelOptions{AppName: "kvx"})
	require.True(t, stateBefore.SplitActive)
	cachedBeforeScroll := mBig.splitPreviewCache
	require.NotNil(t, cachedBeforeScroll)

	mBig.scrollSplitRightBy(1)
	assert.Same(t, cachedBeforeScroll, mBig.splitPreviewCache, "scrolling with nonempty ColumnHints must hit existing preview cache")
	mBig.scrollSplitRightToBottom()
	assert.Same(t, cachedBeforeScroll, mBig.splitPreviewCache, "scrolling to bottom with nonempty ColumnHints must hit existing preview cache")
}

func TestSplitPreview_DetailTitleIconSinglePrefixAndFallback(t *testing.T) {
	schema := &DisplaySchema{
		Version:         "v1",
		Icon:            "📐",
		CollectionTitle: "Services",
		List: &ListDisplayConfig{
			TitleField: "name",
		},
		Detail: &DetailDisplayConfig{
			TitleField: "displayName",
			Sections: []DetailSection{
				{Fields: []string{"name"}, Layout: DisplayLayoutInline},
			},
		},
	}

	items := []interface{}{
		map[string]interface{}{"name": "transform", "displayName": "Transform Step"},
		map[string]interface{}{"name": "fallback-svc"},
	}

	m := InitialModel(items)
	m.Root = items
	m.Node = items
	m.WinWidth = 120
	m.WinHeight = 24
	m.NoColor = true
	m.DisplaySchema = schema
	m.updateViewMode(items)
	m.syncSplitWidthState(120)

	entry0 := m.ensureSplitPreviewCached(70, true, nil)
	assert.Equal(t, "📐 Transform Step", entry0.title, "icon must be prepended exactly once")

	// When detail.TitleField is absent on the item, fall back to list item title with a single icon,
	// and to CollectionTitle when no fallback title is available.
	m.ListViewState.Selected = 1
	m.splitPreviewCache = nil
	entry1 := m.ensureSplitPreviewCached(70, true, nil)
	assert.Equal(t, "📐 fallback-svc", entry1.title)

	fallbackTitle, _, isDetail := m.buildSplitPreviewContent(items[1], "", 70, true, nil)
	assert.True(t, isDetail)
	assert.Equal(t, "📐 Services", fallbackTitle)
}

func BenchmarkSplitPreviewCursorMove_LargeArray(b *testing.B) {
	items := make([]interface{}, 5000)
	for i := range items {
		items[i] = map[string]interface{}{
			"name":        fmt.Sprintf("svc-%04d", i),
			"displayName": fmt.Sprintf("Service %04d", i),
			"status":      "running",
			"region":      "us-east-1",
			"version":     "1.0.0",
			"replicas":    3,
			"description": "High-throughput service instance in catalog.",
		}
	}
	schema := splitTestSchema()
	m := InitialModel(items)
	m.Root = items
	m.Node = items
	m.NoColor = true
	m.DisplaySchema = schema
	m.WinWidth = 120
	m.WinHeight = 28
	m.updateViewMode(items)
	m.syncSplitWidthState(120)
	m.applyLayout(true)

	downMsg := tea.KeyPressMsg{Code: 'j', Text: "j"}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if m.ListViewState.Selected >= len(m.ListViewState.Items)-1 {
			m.ListViewState.Selected = 0
		}
		_, _ = m.Update(downMsg)
		state := panelLayoutStateFromModel(&m, PanelLayoutModelOptions{
			AppName:        "kvx",
			SnapshotHeader: true,
		})
		_ = RenderPanelLayout(state)
	}
}
