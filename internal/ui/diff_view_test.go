package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oakwood-commons/kvx/pkg/core"
)

func sampleDiffReportNode(t testing.TB) any {
	t.Helper()
	raw := map[string]any{
		"kind":     "document",
		"leftRef":  "staging.yaml",
		"rightRef": "prod.yaml",
		"entries": []any{
			map[string]any{
				"group":  "metadata",
				"path":   "metadata.env",
				"kind":   "modified",
				"before": "staging",
				"after":  "prod",
			},
			map[string]any{
				"group": "spec",
				"path":  "spec.canary",
				"kind":  "added",
				"after": map[string]any{"enabled": true, "weight": 10},
			},
			map[string]any{
				"group":  "spec",
				"path":   "spec.legacyFlag",
				"kind":   "removed",
				"before": true,
			},
		},
		"summary": map[string]any{
			"total":    3,
			"added":    1,
			"modified": 1,
			"removed":  1,
		},
	}
	norm, err := core.LoadObject(raw)
	require.NoError(t, err)
	return norm
}

func sampleDiffSchema() *DisplaySchema {
	return &DisplaySchema{
		Version: "v1",
		Diff: &DiffDisplayConfig{
			Title: "Diff: staging.yaml -> prod.yaml",
		},
	}
}

func TestDiffView_SideBySideVsStackedSnapshot(t *testing.T) {
	t.Parallel()

	node := sampleDiffReportNode(t)
	schema := sampleDiffSchema()

	// Wide >= 90 cols: Before and After render side-by-side on the same header row.
	wide := RenderModelSnapshot(node, ModelSnapshotConfig{
		Width:   100,
		Height:  26,
		NoColor: true,
		Configure: func(m *Model) {
			m.DisplaySchema = schema
		},
	})
	assert.Contains(t, wide, "Diff: staging.yaml -> prod.yaml")
	assert.Contains(t, wide, "metadata.env")
	assert.Contains(t, wide, "spec.canary")
	assert.Contains(t, wide, "spec.legacyFlag")
	assert.Contains(t, wide, "diff: 1/3")

	foundSideBySideHeader := false
	for line := range strings.SplitSeq(wide, "\n") {
		if strings.Contains(line, "Before") && strings.Contains(line, "After") && strings.Contains(line, "│") {
			foundSideBySideHeader = true
		}
		assert.LessOrEqual(t, ansiVisibleWidth(line), 100)
	}
	assert.True(t, foundSideBySideHeader, "expected Before | After side-by-side header when width >= 90")

	// Narrow < 90 cols: Before: and After: stack vertically on separate rows.
	narrow := RenderModelSnapshot(node, ModelSnapshotConfig{
		Width:   72,
		Height:  28,
		NoColor: true,
		Configure: func(m *Model) {
			m.DisplaySchema = schema
		},
	})
	beforeLine := -1
	afterLine := -1
	idx := 0
	for line := range strings.SplitSeq(narrow, "\n") {
		if strings.Contains(line, "Before:") {
			beforeLine = idx
		}
		if strings.Contains(line, "After:") {
			afterLine = idx
		}
		assert.LessOrEqual(t, ansiVisibleWidth(line), 72)
		idx++
	}
	require.GreaterOrEqual(t, beforeLine, 0)
	require.Greater(t, afterLine, beforeLine, "expected After: stacked below Before: when width < 90")

	// Tiny resize dimensions do not panic or overflow.
	tiny := RenderModelSnapshot(node, ModelSnapshotConfig{
		Width:   12,
		Height:  6,
		NoColor: true,
		Configure: func(m *Model) {
			m.DisplaySchema = schema
		},
	})
	assert.NotEmpty(t, tiny)
}

func TestDiffView_KindFilterCycleAcrossKeyModes(t *testing.T) {
	t.Parallel()

	node := sampleDiffReportNode(t)
	schema := sampleDiffSchema()

	t.Run("vim mode c cycles all -> modified -> added -> removed -> all", func(t *testing.T) {
		t.Parallel()
		steps := []struct {
			press    string
			wantTag  string
			wantFoot string
		}{
			{press: "c", wantTag: "[kind: modified]", wantFoot: "diff: 1/1 [modified]"},
			{press: "cc", wantTag: "[kind: added]", wantFoot: "diff: 1/1 [added]"},
			{press: "ccc", wantTag: "[kind: removed]", wantFoot: "diff: 1/1 [removed]"},
			{press: "cccc", wantTag: "[kind: all]", wantFoot: "diff: 1/3"},
		}
		for _, tc := range steps {
			snap := RenderModelSnapshot(node, ModelSnapshotConfig{
				Width:     100,
				Height:    24,
				NoColor:   true,
				StartKeys: []string{tc.press},
				Configure: func(m *Model) {
					m.KeyMode = KeyModeVim
					m.DisplaySchema = schema
				},
			})
			assert.Contains(t, snap, tc.wantTag)
			assert.Contains(t, snap, tc.wantFoot)
		}
	})

	t.Run("emacs mode Alt+c cycles while plain c does not", func(t *testing.T) {
		t.Parallel()
		unchanged := RenderModelSnapshot(node, ModelSnapshotConfig{
			Width:     100,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"c"},
			Configure: func(m *Model) {
				m.KeyMode = KeyModeEmacs
				m.DisplaySchema = schema
			},
		})
		assert.Contains(t, unchanged, "[kind: all]")

		cycled := RenderModelSnapshot(node, ModelSnapshotConfig{
			Width:     100,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"<Alt+c>"},
			Configure: func(m *Model) {
				m.KeyMode = KeyModeEmacs
				m.DisplaySchema = schema
			},
		})
		assert.Contains(t, cycled, "[kind: modified]")
		assert.Contains(t, cycled, "M-c")
	})

	t.Run("function mode F8 cycles while plain c and Alt+c do not", func(t *testing.T) {
		t.Parallel()
		unchanged := RenderModelSnapshot(node, ModelSnapshotConfig{
			Width:     100,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"c", "<Alt+c>"},
			Configure: func(m *Model) {
				m.KeyMode = KeyModeFunction
				m.DisplaySchema = schema
			},
		})
		assert.Contains(t, unchanged, "[kind: all]")

		cycled := RenderModelSnapshot(node, ModelSnapshotConfig{
			Width:     100,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"<F8><F8>"},
			Configure: func(m *Model) {
				m.KeyMode = KeyModeFunction
				m.DisplaySchema = schema
			},
		})
		assert.Contains(t, cycled, "[kind: added]")
		assert.Contains(t, cycled, "F8")
	})
}

func TestDiffView_InputFocusedAndSearchDoNotSwallowCycleKey(t *testing.T) {
	t.Parallel()

	node := sampleDiffReportNode(t)
	schema := sampleDiffSchema()

	// Guard 1: When InputFocused is true, c / Alt+c / F8 must not mutate DiffViewState.KindFilter.
	m := InitialModel(node)
	m.Root = node
	m.WinWidth = 100
	m.WinHeight = 24
	m.DisplaySchema = schema
	m.updateViewMode(node)
	require.Equal(t, "diff", m.ViewMode)
	require.NotNil(t, m.DiffViewState)

	m.InputFocused = true
	_ = m.PathInput.Focus()
	m.PathInput.SetValue("_.entries")
	m.PathInput.SetCursor(len("_.entries"))

	assert.False(t, m.isDiffCycleKey("c"))
	assert.False(t, m.isDiffCycleKey("alt+c"))
	assert.False(t, m.isDiffCycleKey("f8"))

	updated, _ := m.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	um := updated.(*Model)
	assert.Equal(t, DiffKindFilterAll, um.DiffViewState.KindFilter)
	assert.Contains(t, um.PathInput.Value(), "c")

	// Guard 2: Typing 'c' inside filter ('f') filters by text ("canary") instead of cycling KindFilter.
	searchSnap := RenderModelSnapshot(node, ModelSnapshotConfig{
		Width:     100,
		Height:    26,
		NoColor:   true,
		StartKeys: []string{"fcanary<Enter>"},
		Configure: func(m *Model) {
			m.KeyMode = KeyModeVim
			m.DisplaySchema = schema
		},
	})
	assert.Contains(t, searchSnap, "[kind: all]")
	assert.Contains(t, searchSnap, "f:canary")
	assert.Contains(t, searchSnap, "spec.canary")

	// Guard 3: View toggle ('v') switches to raw table and back while preserving selection & kind filter.
	toggleSnap := RenderModelSnapshot(node, ModelSnapshotConfig{
		Width:     100,
		Height:    26,
		NoColor:   true,
		StartKeys: []string{"cvv"},
		Configure: func(m *Model) {
			m.KeyMode = KeyModeVim
			m.DisplaySchema = schema
		},
	})
	assert.Contains(t, toggleSnap, "[kind: modified]")
	assert.Contains(t, toggleSnap, "diff: 1/1 [modified]")
}

func TestDiffView_ZeroMatchBucketCyclesCleanlyAndEmptyReport(t *testing.T) {
	t.Parallel()

	onlyModified, err := core.LoadObject(map[string]any{
		"kind": "document",
		"entries": []any{
			map[string]any{"path": "a", "kind": "modified", "before": 1, "after": 2},
		},
	})
	require.NoError(t, err)

	// Cycling past empty "added" and "removed" buckets returns cleanly to "all".
	snapAddedEmpty := RenderModelSnapshot(onlyModified, ModelSnapshotConfig{
		Width:     96,
		Height:    22,
		NoColor:   true,
		StartKeys: []string{"cc"},
		Configure: func(m *Model) {
			m.DisplaySchema = sampleDiffSchema()
		},
	})
	assert.Contains(t, snapAddedEmpty, `no "added" entries`)

	snapBackToAll := RenderModelSnapshot(onlyModified, ModelSnapshotConfig{
		Width:     96,
		Height:    22,
		NoColor:   true,
		StartKeys: []string{"cccc"},
		Configure: func(m *Model) {
			m.DisplaySchema = sampleDiffSchema()
		},
	})
	assert.Contains(t, snapBackToAll, "diff: 1/1")

	emptyReport, err := core.LoadObject(map[string]any{
		"kind":    "document",
		"entries": []any{},
	})
	require.NoError(t, err)
	emptySnap := RenderModelSnapshot(emptyReport, ModelSnapshotConfig{
		Width:   96,
		Height:  22,
		NoColor: true,
		Configure: func(m *Model) {
			m.DisplaySchema = sampleDiffSchema()
		},
	})
	assert.Contains(t, emptySnap, "No differences found.")
}

func TestDiffView_FilterNavigationAndCommitPreservesSelection(t *testing.T) {
	t.Parallel()

	threeMatchReport, err := core.LoadObject(map[string]any{
		"kind": "document",
		"entries": []any{
			map[string]any{"path": "spec.alpha", "kind": "modified", "before": "a1", "after": "a2"},
			map[string]any{"path": "spec.beta", "kind": "modified", "before": "b1", "after": "b2"},
			map[string]any{"path": "spec.gamma", "kind": "modified", "before": "g1", "after": "g2"},
			map[string]any{"path": "metadata.name", "kind": "added", "after": "svc"},
		},
	})
	require.NoError(t, err)

	// Filtering to the 3 "spec." entries, pressing Down twice to reach index 2, and
	// committing with Enter must keep the third match ("spec.gamma") selected.
	snap := RenderModelSnapshot(threeMatchReport, ModelSnapshotConfig{
		Width:     100,
		Height:    26,
		NoColor:   true,
		StartKeys: []string{"fspec<Down><Down><Enter>"},
		Configure: func(m *Model) {
			m.DisplaySchema = sampleDiffSchema()
		},
	})
	assert.Contains(t, snap, "diff: 3/3")
	assert.Contains(t, snap, `"g1"`)
	assert.Contains(t, snap, `"g2"`)
}

func TestDiffView_CopyActionsAcrossKeyModes(t *testing.T) {
	captured := withCapturedClipboard(t)
	node := sampleDiffReportNode(t)

	// Function mode F5 copies the selected entry path via handleMenuKey.
	fnSnap := RenderModelSnapshot(node, ModelSnapshotConfig{
		Width:     100,
		Height:    26,
		NoColor:   true,
		StartKeys: []string{"<F5>"},
		Configure: func(m *Model) {
			m.KeyMode = KeyModeFunction
			m.DisplaySchema = sampleDiffSchema()
		},
	})
	assert.Equal(t, "metadata.env", *captured)
	assert.Contains(t, fnSnap, "Copied path: metadata.env")

	// Vim mode y and Y copy path and structured JSON entry respectively.
	*captured = ""
	_ = RenderModelSnapshot(node, ModelSnapshotConfig{
		Width:     100,
		Height:    26,
		NoColor:   true,
		StartKeys: []string{"jy"},
		Configure: func(m *Model) {
			m.KeyMode = KeyModeVim
			m.DisplaySchema = sampleDiffSchema()
		},
	})
	assert.Equal(t, "spec.canary", *captured)

	*captured = ""
	_ = RenderModelSnapshot(node, ModelSnapshotConfig{
		Width:     100,
		Height:    26,
		NoColor:   true,
		StartKeys: []string{"Y"},
		Configure: func(m *Model) {
			m.KeyMode = KeyModeVim
			m.DisplaySchema = sampleDiffSchema()
		},
	})
	assert.Contains(t, *captured, `"path": "metadata.env"`)

	// Emacs mode Alt+w copies selected path.
	*captured = ""
	_ = RenderModelSnapshot(node, ModelSnapshotConfig{
		Width:     100,
		Height:    26,
		NoColor:   true,
		StartKeys: []string{"<Alt+w>"},
		Configure: func(m *Model) {
			m.KeyMode = KeyModeEmacs
			m.DisplaySchema = sampleDiffSchema()
		},
	})
	assert.Equal(t, "metadata.env", *captured)
}

func TestDiffView_EscapesControlCharactersInUntrustedFields(t *testing.T) {
	t.Parallel()

	untrusted, err := core.LoadObject(map[string]any{
		"kind":     "document",
		"leftRef":  "a\x1b[2J.json",
		"rightRef": "b.json",
		"entries": []any{
			map[string]any{
				"group":  "\x1b[2J",
				"path":   `["\x1b[2J"].msg`,
				"kind":   "modified",
				"before": "line1\n\x1b[2Jboom",
				"after":  "clean",
				"detail": "warn\x1b]52;c;ZGF0YQ==\x07",
			},
		},
	})
	require.NoError(t, err)

	snap := RenderModelSnapshot(untrusted, ModelSnapshotConfig{
		Width:   100,
		Height:  24,
		NoColor: true,
		Configure: func(m *Model) {
			m.DisplaySchema = &DisplaySchema{
				Version: "v1",
				Diff:    &DiffDisplayConfig{},
			}
		},
	})
	assert.NotContains(t, snap, "\x1b[2J")
	assert.NotContains(t, snap, "\x07")
	assert.Contains(t, snap, `\x1b[2J`)
}

func TestDiffView_ProjectedDrillDownQuitAndDeferredOutput(t *testing.T) {
	t.Parallel()

	node := sampleDiffReportNode(t)
	expr := `_.entries.filter(x, x.kind == "modified")`

	for _, quitSeq := range []string{"vlq", "vl<F10>"} {
		m := InitialModel(node)
		m.Root = node
		m.WinWidth = 100
		m.WinHeight = 24
		m.NoColor = true
		m.DisplaySchema = sampleDiffSchema()
		m.updateViewMode(node)

		applyInitialExpr(&m, expr)
		ApplyStartupKeys(&m, []string{quitSeq})

		assert.Empty(t, m.ErrMsg, "seq=%s should quit without error", quitSeq)
		assert.Empty(t, m.PendingCLIExpr, "seq=%s should quit silently without printing to stdout", quitSeq)
		require.NotEmpty(t, m.PendingStartupCmds, "seq=%s should emit quit command", quitSeq)
	}

	for _, printSeq := range []string{"vlp", "vl<F11>"} {
		m := InitialModel(node)
		m.Root = node
		m.WinWidth = 100
		m.WinHeight = 24
		m.NoColor = true
		m.DisplaySchema = sampleDiffSchema()
		m.updateViewMode(node)

		applyInitialExpr(&m, expr)
		ApplyStartupKeys(&m, []string{printSeq})

		assert.Empty(t, m.ErrMsg, "seq=%s should print-and-quit without error", printSeq)
		assert.Equal(t, `(_.entries.filter(x, x.kind == "modified"))[0]`, m.PendingCLIExpr, "seq=%s", printSeq)
		require.NotEmpty(t, m.PendingStartupCmds, "seq=%s should emit quit command", printSeq)

		outVal, evalErr := m.evaluateForOutput(m.PendingCLIExpr, m.PendingCLIUseProjection)
		require.NoError(t, evalErr, "seq=%s deferred output evaluation", printSeq)
		outMap, isMap := outVal.(map[string]any)
		require.True(t, isMap)
		assert.Equal(t, "prod", outMap["after"])
	}

	for _, printSeq := range []string{"vljp", "vlj<F11>"} {
		m := InitialModel(node)
		m.Root = node
		m.WinWidth = 100
		m.WinHeight = 24
		m.NoColor = true
		m.DisplaySchema = sampleDiffSchema()
		m.updateViewMode(node)

		applyInitialExpr(&m, expr)
		ApplyStartupKeys(&m, []string{printSeq})

		assert.Empty(t, m.ErrMsg, "seq=%s should print-and-quit without error", printSeq)
		assert.Equal(t, `(_.entries.filter(x, x.kind == "modified"))[0].before`, m.PendingCLIExpr, "seq=%s", printSeq)
		require.NotEmpty(t, m.PendingStartupCmds, "seq=%s should emit quit command", printSeq)

		outVal, evalErr := m.evaluateForOutput(m.PendingCLIExpr, m.PendingCLIUseProjection)
		require.NoError(t, evalErr, "seq=%s deferred output evaluation", printSeq)
		assert.Equal(t, "staging", outVal)
	}

	// Decoding a JSON-string element inside a projected result, navigating back, and quitting
	// preserves the decoded object rather than reverting to Root's raw encoded string, while
	// explicitly entered CEL expressions remain evaluated against Root.
	encodedReport, err := core.LoadObject(map[string]any{
		"kind": "document",
		"entries": []any{
			map[string]any{
				"path":  "cfg",
				"kind":  "added",
				"after": `{"decodedPort":8080}`,
			},
		},
	})
	require.NoError(t, err)

	mDecode := InitialModel(encodedReport)
	mDecode.Root = encodedReport
	mDecode.WinWidth = 100
	mDecode.WinHeight = 24
	mDecode.NoColor = true
	mDecode.AllowDecode = true
	mDecode.DisplaySchema = sampleDiffSchema()
	mDecode.updateViewMode(encodedReport)

	applyInitialExpr(&mDecode, `_.entries.map(x, x.after)`)
	// Drill into [0] ('l'), decode the JSON string scalar ('l'), navigate back ('h'), and print-and-quit ('p').
	ApplyStartupKeys(&mDecode, []string{"llhp"})

	assert.Empty(t, mDecode.ErrMsg)
	assert.True(t, mDecode.PendingCLIUseProjection)
	decodedOut, decErr := mDecode.evaluateForOutput(mDecode.PendingCLIExpr, mDecode.PendingCLIUseProjection)
	require.NoError(t, decErr)
	decodedMap, isDecodedMap := decodedOut.(map[string]any)
	require.True(t, isDecodedMap, "expected decoded map, got %T (%v)", decodedOut, decodedOut)
	assert.EqualValues(t, 8080, decodedMap["decodedPort"])

	// Explicitly entered CEL expressions (InputFocused == true -> preferProjection == false)
	// still evaluate against the original report Root.
	explicitVal, explicitErr := mDecode.evaluateForOutput(`_.entries[0].after`, false)
	require.NoError(t, explicitErr)
	assert.Equal(t, `{"decodedPort":8080}`, explicitVal)
}

func BenchmarkRenderDiffViewSnapshot(b *testing.B) {
	node := sampleDiffReportNode(b)
	schema := sampleDiffSchema()
	cfg := ModelSnapshotConfig{
		Width:   100,
		Height:  28,
		NoColor: false,
		Configure: func(m *Model) {
			m.DisplaySchema = schema
		},
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = RenderModelSnapshot(node, cfg)
	}
}

func TestDiffView_NilValueNonNullFallbacks(t *testing.T) {
	t.Parallel()

	t.Run("formatDiffEntryPaneLines uses Detail or added/removed labels instead of null", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name       string
			item       DiffViewItem
			wantBefore []string
			wantAfter  []string
		}{
			{
				name: "added nil payload without detail falls back to (added)",
				item: DiffViewItem{
					Path:      "items[new]",
					Kind:      DiffKindFilterAdded,
					HasBefore: false,
					HasAfter:  true,
					After:     nil,
				},
				wantBefore: []string{"(none)"},
				wantAfter:  []string{"(added)"},
			},
			{
				name: "added nil payload with detail uses Detail text and escapes controls",
				item: DiffViewItem{
					Path:      "items[new]",
					Kind:      DiffKindFilterAdded,
					HasBefore: false,
					HasAfter:  true,
					After:     nil,
					Detail:    "key added\x1b[31m",
				},
				wantBefore: []string{"(none)"},
				wantAfter:  []string{`key added\x1b[31m`},
			},
			{
				name: "removed nil payload without detail falls back to (removed)",
				item: DiffViewItem{
					Path:      "items[old]",
					Kind:      DiffKindFilterRemoved,
					HasBefore: true,
					Before:    nil,
					HasAfter:  false,
				},
				wantBefore: []string{"(removed)"},
				wantAfter:  []string{"(none)"},
			},
			{
				name: "removed nil payload with detail uses Detail text",
				item: DiffViewItem{
					Path:      "items[old]",
					Kind:      DiffKindFilterRemoved,
					HasBefore: true,
					Before:    nil,
					HasAfter:  false,
					Detail:    "key removed",
				},
				wantBefore: []string{"key removed"},
				wantAfter:  []string{"(none)"},
			},
			{
				name: "modified nil before keeps (none) while nil after uses Detail",
				item: DiffViewItem{
					Path:      "items.key",
					Kind:      DiffKindFilterModified,
					HasBefore: true,
					Before:    nil,
					HasAfter:  true,
					After:     nil,
					Detail:    "cleared value",
				},
				wantBefore: []string{"(none)"},
				wantAfter:  []string{"cleared value"},
			},
			{
				name: "modified nil after without detail falls back to (none)",
				item: DiffViewItem{
					Path:      "items.key",
					Kind:      DiffKindFilterModified,
					HasBefore: true,
					Before:    "old",
					HasAfter:  true,
					After:     nil,
				},
				wantBefore: []string{`"old"`},
				wantAfter:  []string{"(none)"},
			},
			{
				name: "unchanged nil before and after both fall back to (none)",
				item: DiffViewItem{
					Path:      "items.unchanged",
					Kind:      "unchanged",
					HasBefore: true,
					Before:    nil,
					HasAfter:  true,
					After:     nil,
				},
				wantBefore: []string{"(none)"},
				wantAfter:  []string{"(none)"},
			},
			{
				name: "multiline CRLF Detail normalizes across lines without raw null",
				item: DiffViewItem{
					Path:      "items.multi",
					Kind:      DiffKindFilterAdded,
					HasBefore: false,
					HasAfter:  true,
					After:     nil,
					Detail:    "line one\r\nline two\rline three",
				},
				wantBefore: []string{"(none)"},
				wantAfter:  []string{"line one", "line two", "line three"},
			},
			{
				name: "direct formatDiffPaneLines returns (none) when nil",
				item: DiffViewItem{
					Kind:      DiffKindFilterModified,
					HasBefore: true,
					Before:    nil,
					HasAfter:  true,
					After:     "ok",
				},
				wantBefore: []string{"(none)"},
				wantAfter:  []string{`"ok"`},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.wantBefore, formatDiffEntryPaneLines(tc.item, false))
				assert.Equal(t, tc.wantAfter, formatDiffEntryPaneLines(tc.item, true))
			})
		}
		assert.Equal(t, []string{"(none)"}, formatDiffPaneLines(nil, true))
	})

	t.Run("interactive snapshots never display raw null for nil key-only additions or removals", func(t *testing.T) {
		t.Parallel()

		report, err := core.LoadObject(map[string]any{
			"kind": "document",
			"entries": []any{
				map[string]any{"path": "labels.newKey", "kind": "added", "after": nil},
				map[string]any{"path": "labels.customAdd", "kind": "added", "after": nil, "detail": "added key"},
				map[string]any{"path": "labels.oldKey", "kind": "removed", "before": nil},
			},
		})
		require.NoError(t, err)
		schema := sampleDiffSchema()

		for _, width := range []int{100, 72} {
			snapAdded := RenderModelSnapshot(report, ModelSnapshotConfig{
				Width:   width,
				Height:  24,
				NoColor: true,
				Configure: func(m *Model) {
					m.DisplaySchema = schema
				},
			})
			assert.Contains(t, snapAdded, "(none)")
			assert.Contains(t, snapAdded, "(added)")
			assert.NotContains(t, snapAdded, "null")

			snapDetail := RenderModelSnapshot(report, ModelSnapshotConfig{
				Width:     width,
				Height:    24,
				NoColor:   true,
				StartKeys: []string{"j"},
				Configure: func(m *Model) {
					m.DisplaySchema = schema
				},
			})
			assert.Contains(t, snapDetail, "added key")
			assert.NotContains(t, snapDetail, "null")

			snapRemoved := RenderModelSnapshot(report, ModelSnapshotConfig{
				Width:     width,
				Height:    24,
				NoColor:   true,
				StartKeys: []string{"jj"},
				Configure: func(m *Model) {
					m.DisplaySchema = schema
				},
			})
			assert.Contains(t, snapRemoved, "(removed)")
			assert.NotContains(t, snapRemoved, "null")
		}
	})
}
