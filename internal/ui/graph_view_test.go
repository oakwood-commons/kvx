package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oakwood-commons/kvx/pkg/loader"
)

func sampleDAGWrapperData(t *testing.T) any {
	t.Helper()
	raw := map[string]any{
		"workflow": "deploy-pipeline",
		"actionPlan": []any{
			map[string]any{
				"id":        "validate",
				"title":     "Validate Schema",
				"status":    "succeeded",
				"duration":  "110ms",
				"wouldDo":   "Validate manifest structure",
				"dependsOn": []any{},
			},
			map[string]any{
				"id":        "build",
				"title":     "Build Artifact",
				"status":    "running",
				"duration":  "2.1s",
				"wouldDo":   "Compile release binary",
				"dependsOn": []any{"validate"},
			},
			map[string]any{
				"id":        "scan",
				"title":     "Security Scan",
				"status":    "pending",
				"duration":  "0s",
				"wouldDo":   "Scan dependencies and container",
				"dependsOn": []any{"validate"},
			},
			map[string]any{
				"id":        "deploy",
				"title":     "Deploy Canary",
				"status":    "pending",
				"duration":  "0s",
				"wouldDo":   "Roll out canary deployment",
				"dependsOn": []any{"build", "scan"},
			},
		},
	}
	norm, err := loader.LoadObject(raw)
	require.NoError(t, err)
	return norm
}

func sampleDAGSchema() *DisplaySchema {
	return &DisplaySchema{
		Version:         "v1",
		CollectionTitle: "Execution Plan",
		Graph: &GraphDisplayConfig{
			NodesField:     "actionPlan",
			IDField:        "id",
			LabelField:     "title",
			DependsOnField: "dependsOn",
			StatusField:    "status",
			SubtitleField:  "duration",
		},
		Detail: &DetailDisplayConfig{
			TitleField: "title",
			Sections: []DetailSection{
				{Fields: []string{"id", "status", "duration"}, Layout: DisplayLayoutInline},
				{Title: "Plan", Fields: []string{"wouldDo"}, Layout: DisplayLayoutParagraph},
			},
		},
	}
}

func TestGraphViewNavigationAcrossKeyModesAndDrillIn(t *testing.T) {
	data := sampleDAGWrapperData(t)
	schema := sampleDAGSchema()

	cases := []struct {
		name        string
		keyMode     KeyMode
		movePhase2  string
		moveDown    string
		enterDetail string
		backKey     string
	}{
		{
			name:        "vim mode navigates stages and nodes and returns on Esc",
			keyMode:     KeyModeVim,
			movePhase2:  "l",
			moveDown:    "j",
			enterDetail: "<Enter>",
			backKey:     "<Esc>",
		},
		{
			name:        "vim mode returns from detail on h and preserves selected node",
			keyMode:     KeyModeVim,
			movePhase2:  "l",
			moveDown:    "j",
			enterDetail: "<Enter>",
			backKey:     "h",
		},
		{
			name:        "emacs mode navigates with ctrl+f ctrl+n and returns on Backspace",
			keyMode:     KeyModeEmacs,
			movePhase2:  "<ctrl+f>",
			moveDown:    "<ctrl+n>",
			enterDetail: "<Enter>",
			backKey:     "<BS>",
		},
		{
			name:        "function mode navigates with arrows and returns on Left",
			keyMode:     KeyModeFunction,
			movePhase2:  "<Right>",
			moveDown:    "<Down>",
			enterDetail: "<Enter>",
			backKey:     "<Left>",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Initial frame selects Phase 1 ("validate").
			snapInit := RenderModelSnapshot(data, ModelSnapshotConfig{
				Width:   96,
				Height:  26,
				NoColor: true,
				Configure: func(m *Model) {
					m.DisplaySchema = schema
					m.KeyMode = tc.keyMode
				},
			})
			assert.Contains(t, snapInit, "Execution Plan")
			assert.Contains(t, snapInit, "▸ ✓ Validate Schema")
			assert.Contains(t, snapInit, "graph: 1/4")

			// Navigate to Phase 2, second node ("scan"), and drill into x-kvx-detail.
			snapDetail := RenderModelSnapshot(data, ModelSnapshotConfig{
				Width:     96,
				Height:    26,
				NoColor:   true,
				StartKeys: []string{tc.movePhase2 + tc.moveDown + tc.enterDetail},
				Configure: func(m *Model) {
					m.DisplaySchema = schema
					m.KeyMode = tc.keyMode
				},
			})
			assert.Contains(t, snapDetail, "Security Scan")
			assert.Contains(t, snapDetail, "Scan dependencies and container")
			assert.Contains(t, snapDetail, "detail")

			// Return from detail to graph and verify "scan" remains selected.
			snapBack := RenderModelSnapshot(data, ModelSnapshotConfig{
				Width:     96,
				Height:    26,
				NoColor:   true,
				StartKeys: []string{tc.movePhase2 + tc.moveDown + tc.enterDetail + tc.backKey},
				Configure: func(m *Model) {
					m.DisplaySchema = schema
					m.KeyMode = tc.keyMode
				},
			})
			assert.Contains(t, snapBack, "▸ ○ Security Scan")
			assert.Contains(t, snapBack, "graph: 3/4")
		})
	}
}

func TestGraphViewRawToggleAndSplitPreview(t *testing.T) {
	data := sampleDAGWrapperData(t)
	schema := sampleDAGSchema()

	t.Run("v raw toggle switches to raw table and back preserving selected node", func(t *testing.T) {
		rawSnap := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:     96,
			Height:    26,
			NoColor:   true,
			StartKeys: []string{"ljv"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, rawSnap, "KEY")
		assert.Contains(t, rawSnap, "actionPlan")

		restoredSnap := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:     96,
			Height:    26,
			NoColor:   true,
			StartKeys: []string{"ljvv"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, restoredSnap, "▸ ○ Security Scan")
		assert.Contains(t, restoredSnap, "graph: 3/4")
	})

	t.Run("wide terminal split preview shows live detail for selected DAG node", func(t *testing.T) {
		m := InitialModel(data)
		m.Root = data
		m.Node = data
		m.WinWidth = 128
		m.WinHeight = 28
		m.NoColor = true
		m.DisplaySchema = schema
		m.updateViewMode(data)
		m.syncSplitWidthState(128)

		assert.Equal(t, "graph", m.ViewMode)
		assert.True(t, m.isSplitPreviewApplicable())
		assert.Equal(t, SplitPreviewAuto, m.effectiveSplitPreviewMode())
		assert.True(t, m.isSplitPreviewActive())

		target, label, idx, ok := m.selectedSplitPreviewTarget()
		require.True(t, ok)
		assert.Equal(t, "Validate Schema", label)
		assert.Equal(t, 0, idx)
		assert.NotNil(t, target)

		snapSplit := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:     128,
			Height:    28,
			NoColor:   true,
			StartKeys: []string{"l"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
			},
		})
		// Left pane highlights Build Artifact; right split pane renders its x-kvx-detail section.
		assert.Contains(t, snapSplit, "Build Artifact")
		assert.Contains(t, snapSplit, "Compile release binary")
	})
}

type liveActionStruct struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Status    string   `json:"status"`
	Duration  string   `json:"duration"`
	DependsOn []string `json:"dependsOn"`
}

type liveWorkflowPayload struct {
	RunID      int64              `json:"runId"`
	ActionPlan []liveActionStruct `json:"actionPlan"`
}

func TestLiveUpdatesCoalescingCursorIdentityAndClose(t *testing.T) {
	t.Run("coalesces buffered updates normalizes structs and preserves exact 64-bit numbers and graph selection", func(t *testing.T) {
		initial := sampleDAGWrapperData(t)
		schema := sampleDAGSchema()

		updates := make(chan any, 4)
		m := InitialModel(initial)
		m.Root = initial
		m.Node = initial
		m.WinWidth = 100
		m.WinHeight = 26
		m.NoColor = true
		m.DisplaySchema = schema
		m.UpdatesChan = updates
		m.updateViewMode(initial)
		m.applyLayout(true)

		// Move selection to "scan" in Phase 2.
		ApplyStartupKeys(&m, []string{"lj"})
		require.Equal(t, "scan", m.GraphViewState.SelectedNodeID())

		// Push 3 buffered snapshots before reading once: waitForLiveUpdate must coalesce to snapshot #3.
		updates <- liveWorkflowPayload{
			ActionPlan: []liveActionStruct{
				{ID: "validate", Title: "Validate Schema", Status: "succeeded", Duration: "110ms"},
				{ID: "build", Title: "Build Artifact", Status: "succeeded", Duration: "2.5s", DependsOn: []string{"validate"}},
				{ID: "scan", Title: "Security Scan", Status: "running", Duration: "0.5s", DependsOn: []string{"validate"}},
				{ID: "deploy", Title: "Deploy Canary", Status: "pending", DependsOn: []string{"build", "scan"}},
			},
		}
		updates <- map[string]any{
			"actionPlan": []any{
				map[string]any{"id": "validate", "title": "Validate Schema", "status": "succeeded", "duration": "110ms"},
				map[string]any{"id": "scan", "title": "Security Scan", "status": "running", "duration": "1.1s", "dependsOn": []any{"validate"}},
				map[string]any{"id": "build", "title": "Build Artifact", "status": "succeeded", "duration": "2.5s", "dependsOn": []any{"validate"}},
				map[string]any{"id": "deploy", "title": "Deploy Canary", "status": "pending", "dependsOn": []any{"build", "scan"}},
			},
		}
		updates <- liveWorkflowPayload{
			RunID: 9007199254740993,
			ActionPlan: []liveActionStruct{
				// Reordered struct slice: "deploy" first, "scan" last.
				{ID: "deploy", Title: "Deploy Canary", Status: "running", Duration: "0.3s", DependsOn: []string{"build", "scan"}},
				{ID: "validate", Title: "Validate Schema", Status: "succeeded", Duration: "110ms"},
				{ID: "build", Title: "Build Artifact", Status: "succeeded", Duration: "2.5s", DependsOn: []string{"validate"}},
				{ID: "scan", Title: "Security Scan", Status: "succeeded", Duration: "1.8s", DependsOn: []string{"validate"}},
			},
		}

		initCmd := m.Init()
		require.NotNil(t, initCmd)

		// Execute waitForLiveUpdate directly to get the coalesced message.
		cmd := waitForLiveUpdate(updates, nil)
		msg := cmd()
		luMsg, ok := msg.(liveUpdateMsg)
		require.True(t, ok)
		require.True(t, luMsg.HasVal)
		assert.False(t, luMsg.Closed)

		// Verify exact 64-bit integer preservation above 2^53.
		rootMap, ok := luMsg.Root.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, int64(9007199254740993), rootMap["runId"])

		updatedModel, nextCmd := m.Update(luMsg)
		require.NotNil(t, updatedModel)
		assert.NotNil(t, nextCmd, "open channel must re-arm listener")

		// Cursor focus stays on "scan" despite slice reordering, and updated duration/status render.
		assert.Equal(t, "scan", m.GraphViewState.SelectedNodeID())
		rendered := m.GraphViewState.Render(96, 22, true)
		assert.Contains(t, rendered, "▸ ✓ Security Scan")
		assert.Contains(t, rendered, "1.8s")

		// Also verify json.Number > 2^53 inside map[string]any snapshots is preserved via PreserveExactJSONNumbers.
		updates <- map[string]any{
			"runId": json.Number("9007199254740995"),
			"actionPlan": []any{
				map[string]any{"id": "validate", "title": "Validate Schema", "status": "succeeded", "duration": "110ms"},
				map[string]any{"id": "scan", "title": "Security Scan", "status": "succeeded", "duration": "1.8s", "dependsOn": []any{"validate"}},
			},
		}
		numMsg := nextCmd().(liveUpdateMsg)
		numRoot, ok := numMsg.Root.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, int64(9007199254740995), numRoot["runId"])
		_, nextCmd = m.Update(numMsg)
		require.NotNil(t, nextCmd)

		// Closing the channel stops listening cleanly and keeps final state interactive (no quit).
		close(updates)
		closeMsg := nextCmd()
		luClose, ok := closeMsg.(liveUpdateMsg)
		require.True(t, ok)
		assert.True(t, luClose.Closed)

		_, afterCloseCmd := m.Update(luClose)
		assert.Nil(t, afterCloseCmd, "closed channel must neither re-arm nor auto-quit")
		assert.Nil(t, m.UpdatesChan)
		assert.Equal(t, "scan", m.GraphViewState.SelectedNodeID())
	})

	t.Run("preserves cursor identity in list and table views across live updates", func(t *testing.T) {
		listSchema := &DisplaySchema{
			Version: "v1",
			List:    &ListDisplayConfig{TitleField: "name", SubtitleField: "state"},
		}
		listInit, err := loader.LoadObject([]any{
			map[string]any{"id": "svc-a", "name": "Alpha", "state": "pending"},
			map[string]any{"id": "svc-b", "name": "Beta", "state": "running"},
		})
		require.NoError(t, err)

		mList := InitialModel(listInit)
		mList.Root = listInit
		mList.Node = listInit
		mList.WinWidth = 80
		mList.WinHeight = 24
		mList.DisplaySchema = listSchema
		mList.updateViewMode(listInit)
		ApplyStartupKeys(&mList, []string{"j"})
		require.Equal(t, 1, mList.ListViewState.Selected)

		// Prepend a new item so "svc-b" shifts from index 1 to index 2.
		listNext, err := loader.LoadObject([]any{
			map[string]any{"id": "svc-0", "name": "Zero", "state": "succeeded"},
			map[string]any{"id": "svc-a", "name": "Alpha", "state": "succeeded"},
			map[string]any{"id": "svc-b", "name": "Beta", "state": "succeeded"},
		})
		require.NoError(t, err)
		mList.applyLiveRootUpdate(listNext)
		assert.Equal(t, 2, mList.ListViewState.Selected)

		// Table view clamps row index when array shrinks.
		tblInit, err := loader.LoadObject(map[string]any{
			"steps": []any{"one", "two", "three"},
		})
		require.NoError(t, err)
		mTbl := InitialModel(tblInit)
		mTbl.Root = tblInit
		mTbl.Node = tblInit
		mTbl.WinWidth = 80
		mTbl.WinHeight = 24
		mTbl.applyLayout(true)
		ApplyStartupKeys(&mTbl, []string{"<Right>jj"})
		assert.Equal(t, "_.steps", mTbl.Path)
		assert.Equal(t, 2, mTbl.Tbl.Cursor())

		tblShrunk, err := loader.LoadObject(map[string]any{
			"steps": []any{"one", "two-updated"},
		})
		require.NoError(t, err)
		mTbl.applyLiveRootUpdate(tblShrunk)
		assert.Equal(t, "_.steps", mTbl.Path)
		assert.Equal(t, 1, mTbl.Tbl.Cursor())
	})

	t.Run("RenderModelSnapshot never blocks on open unbuffered UpdatesChan", func(t *testing.T) {
		unbuffered := make(chan any)
		data := sampleDAGWrapperData(t)
		out := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:   88,
			Height:  22,
			NoColor: true,
			Configure: func(m *Model) {
				m.DisplaySchema = sampleDAGSchema()
				m.UpdatesChan = unbuffered
			},
		})
		assert.Contains(t, out, "Validate Schema")
	})

	t.Run("live update while drilled into graph node refreshes detail or exits cleanly when node is removed", func(t *testing.T) {
		initial := sampleDAGWrapperData(t)
		schema := sampleDAGSchema()

		m := InitialModel(initial)
		m.Root = initial
		m.Node = initial
		m.WinWidth = 96
		m.WinHeight = 26
		m.NoColor = true
		m.DisplaySchema = schema
		m.updateViewMode(initial)
		m.applyLayout(true)

		// Drill into "scan" detail view.
		ApplyStartupKeys(&m, []string{"lj<Enter>"})
		require.Equal(t, "detail", m.ViewMode)
		require.True(t, m.hasDrillOrigin("graph"))
		require.Equal(t, "scan", m.GraphSelectedID)

		// Live update modifies "scan" status/duration and shifts its slice position.
		updatedSnap, err := loader.LoadObject(map[string]any{
			"workflow": "deploy-pipeline",
			"actionPlan": []any{
				map[string]any{"id": "scan", "title": "Security Scan", "status": "succeeded", "duration": "3.4s", "wouldDo": "Scan passed cleanly", "dependsOn": []any{"validate"}},
				map[string]any{"id": "validate", "title": "Validate Schema", "status": "succeeded", "duration": "110ms"},
			},
		})
		require.NoError(t, err)
		m.applyLiveRootUpdate(updatedSnap)
		assert.Equal(t, "detail", m.ViewMode)
		assert.True(t, m.hasDrillOrigin("graph"))
		assert.Contains(t, m.DetailViewState.Render(90, 20, true), "Scan passed cleanly")

		// Subsequent live update removes "scan" -> returns cleanly to parent graph view.
		removedSnap, err := loader.LoadObject(map[string]any{
			"workflow": "deploy-pipeline",
			"actionPlan": []any{
				map[string]any{"id": "validate", "title": "Validate Schema", "status": "succeeded", "duration": "110ms"},
			},
		})
		require.NoError(t, err)
		m.applyLiveRootUpdate(removedSnap)
		assert.Equal(t, "graph", m.ViewMode)
		assert.False(t, m.hasDrillOrigin("graph"))
		assert.Equal(t, "validate", m.GraphViewState.SelectedNodeID())
	})

	t.Run("quotes bracket-shaped map keys literally during graph navigation and live updates", func(t *testing.T) {
		initial, err := loader.LoadObject(map[string]any{
			"[0]": map[string]any{
				"label":  "Bracket Zero",
				"status": "running",
				"nested": map[string]any{"step": "init"},
			},
			`["a"]`: map[string]any{
				"label":     "Quoted Bracket",
				"status":    "pending",
				"dependsOn": []any{"[0]"},
			},
		})
		require.NoError(t, err)

		rawGraphSchema := &DisplaySchema{
			Version: "v1",
			Graph: &GraphDisplayConfig{
				LabelField:     "label",
				DependsOnField: "dependsOn",
				StatusField:    "status",
			},
		}

		m := InitialModel(initial)
		m.Root = initial
		m.Node = initial
		m.WinWidth = 96
		m.WinHeight = 24
		m.NoColor = true
		m.DisplaySchema = rawGraphSchema
		m.updateViewMode(initial)
		m.applyLayout(true)

		require.Equal(t, "graph", m.ViewMode)
		selNode, ok := m.GraphViewState.SelectedNode()
		require.True(t, ok)
		assert.Equal(t, `_["[0]"]`, m.GraphViewState.ChildNavPath("", selNode))

		// Check quoted bracket-shaped key as well.
		require.True(t, m.GraphViewState.SelectByID(`["a"]`))
		quotedNode, ok := m.GraphViewState.SelectedNode()
		require.True(t, ok)
		assert.Equal(t, `_["[\"a\"]"]`, m.GraphViewState.ChildNavPath("", quotedNode))

		// Reselect "[0]", drill in, then descend into nested map and verify path resolution.
		require.True(t, m.GraphViewState.SelectByID("[0]"))
		ApplyStartupKeys(&m, []string{"<Enter>"})
		assert.Equal(t, `_["[0]"]`, m.Path)

		// Live update modifies nested content under "[0]" while drilled in.
		updated, err := loader.LoadObject(map[string]any{
			"[0]": map[string]any{
				"label":  "Bracket Zero",
				"status": "succeeded",
				"nested": map[string]any{"step": "complete"},
			},
			`["a"]`: map[string]any{
				"label":     "Quoted Bracket",
				"status":    "running",
				"dependsOn": []any{"[0]"},
			},
		})
		require.NoError(t, err)
		m.applyLiveRootUpdate(updated)
		assert.Equal(t, `_["[0]"]`, m.Path)
		resolvedMap, isMap := m.Node.(map[string]any)
		require.True(t, isMap)
		assert.Equal(t, "succeeded", resolvedMap["status"])

		// Literal dotted nodesField wrapper ("action.plan") preserves exact key in ChildNavPath and live updates.
		dottedWrapper, err := loader.LoadObject(map[string]any{
			"action.plan": []any{
				map[string]any{"id": "compile", "label": "Compile", "status": "running"},
			},
		})
		require.NoError(t, err)
		dottedSchema := &DisplaySchema{
			Version: "v1",
			Graph: &GraphDisplayConfig{
				NodesField:  "action.plan",
				IDField:     "id",
				LabelField:  "label",
				StatusField: "status",
			},
		}
		mDotted := InitialModel(dottedWrapper)
		mDotted.Root = dottedWrapper
		mDotted.Node = dottedWrapper
		mDotted.WinWidth = 96
		mDotted.WinHeight = 24
		mDotted.NoColor = true
		mDotted.DisplaySchema = dottedSchema
		mDotted.updateViewMode(dottedWrapper)
		mDotted.applyLayout(true)

		ApplyStartupKeys(&mDotted, []string{"<Enter>"})
		assert.Equal(t, `_["action.plan"][0]`, mDotted.Path)

		dottedUpdated, err := loader.LoadObject(map[string]any{
			"action.plan": []any{
				map[string]any{"id": "lint", "label": "Lint", "status": "succeeded"},
				map[string]any{"id": "compile", "label": "Compile", "status": "succeeded"},
			},
		})
		require.NoError(t, err)
		mDotted.applyLiveRootUpdate(dottedUpdated)
		assert.Equal(t, `_["action.plan"][1]`, mDotted.Path)
	})

	t.Run("preserves drilled-in list detail item identity across live updates and falls back when removed", func(t *testing.T) {
		listDetailSchema := &DisplaySchema{
			Version: "v1",
			List:    &ListDisplayConfig{TitleField: "name", SubtitleField: "state"},
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Overview", Fields: []string{"id", "state", "summary"}, Layout: DisplayLayoutInline},
				},
			},
		}
		initial, err := loader.LoadObject([]any{
			map[string]any{"id": "a", "name": "Alpha", "state": "running", "summary": "alpha-v1"},
			map[string]any{"id": "b", "name": "Beta", "state": "running", "summary": "beta-v1"},
		})
		require.NoError(t, err)

		m := InitialModel(initial)
		m.Root = initial
		m.Node = initial
		m.WinWidth = 88
		m.WinHeight = 24
		m.NoColor = true
		m.DisplaySchema = listDetailSchema
		m.updateViewMode(initial)
		m.applyLayout(true)

		// Move to item "b" at index 1 and drill into detail view.
		ApplyStartupKeys(&m, []string{"j<Enter>"})
		require.Equal(t, "detail", m.ViewMode)
		require.Len(t, m.ListDrillStack, 1)
		require.Equal(t, "b", m.ListDrillStack[0].SelectedID)
		assert.Equal(t, "_[1]", m.Path)
		assert.Contains(t, m.DetailViewState.Render(80, 18, true), "beta-v1")

		// Prepend item "z" so item "b" shifts from _[1] to _[2].
		prepended, err := loader.LoadObject([]any{
			map[string]any{"id": "z", "name": "Zero", "state": "pending", "summary": "zero-v1"},
			map[string]any{"id": "a", "name": "Alpha", "state": "succeeded", "summary": "alpha-v2"},
			map[string]any{"id": "b", "name": "Beta", "state": "succeeded", "summary": "beta-v2"},
		})
		require.NoError(t, err)
		m.applyLiveRootUpdate(prepended)
		assert.Equal(t, "detail", m.ViewMode)
		assert.Equal(t, "_[2]", m.Path)
		renderedDetail := m.DetailViewState.Render(80, 18, true)
		assert.Contains(t, renderedDetail, "beta-v2")
		assert.NotContains(t, renderedDetail, "alpha-v2")

		// Remove item "b" -> exits detail cleanly back to parent list view.
		withoutB, err := loader.LoadObject([]any{
			map[string]any{"id": "z", "name": "Zero", "state": "succeeded", "summary": "zero-v2"},
			map[string]any{"id": "a", "name": "Alpha", "state": "succeeded", "summary": "alpha-v2"},
		})
		require.NoError(t, err)
		m.applyLiveRootUpdate(withoutB)
		assert.Equal(t, "list", m.ViewMode)
		assert.Empty(t, m.ListDrillStack)

		// List-only schema: drilling into parent "b" and then its nested "children" list
		// relocates the ancestor before refreshing the nested list without clobbering "b".
		listOnlySchema := &DisplaySchema{
			Version: "v1",
			List:    &ListDisplayConfig{TitleField: "name"},
		}
		nestedInit, err := loader.LoadObject([]any{
			map[string]any{
				"id":   "a",
				"name": "Alpha",
				"children": []any{
					map[string]any{"id": "a1", "name": "AlphaChild1"},
				},
			},
			map[string]any{
				"id":   "b",
				"name": "Beta",
				"children": []any{
					map[string]any{"id": "b1", "name": "BetaChild1"},
					map[string]any{"id": "b2", "name": "BetaChild2"},
				},
			},
		})
		require.NoError(t, err)

		mNested := InitialModel(nestedInit)
		mNested.Root = nestedInit
		mNested.Node = nestedInit
		mNested.WinWidth = 88
		mNested.WinHeight = 24
		mNested.NoColor = true
		mNested.DisplaySchema = listOnlySchema
		mNested.updateViewMode(nestedInit)
		mNested.applyLayout(true)

		// Open "b" at _[1] (table view: keys are "children", "id", "name"), enter "children", select "b2".
		ApplyStartupKeys(&mNested, []string{"j<Enter><Right>j"})
		require.Equal(t, "list", mNested.ViewMode)
		require.Equal(t, "_[1].children", mNested.Path)
		require.Equal(t, 1, mNested.ListViewState.Selected)
		require.Len(t, mNested.ListDrillStack, 1)
		assert.Equal(t, "b", mNested.ListDrillStack[0].SelectedID)

		// Prepend parent "z" at root -> nested list stays on "b"'s children at _[2].children with "b2" selected.
		nestedPrepended, err := loader.LoadObject([]any{
			map[string]any{
				"id":   "z",
				"name": "Zero",
				"children": []any{
					map[string]any{"id": "z1", "name": "ZeroChild1"},
				},
			},
			map[string]any{
				"id":   "a",
				"name": "Alpha",
				"children": []any{
					map[string]any{"id": "a1", "name": "AlphaChild1"},
				},
			},
			map[string]any{
				"id":   "b",
				"name": "Beta",
				"children": []any{
					map[string]any{"id": "b0", "name": "BetaChild0"},
					map[string]any{"id": "b1", "name": "BetaChild1"},
					map[string]any{"id": "b2", "name": "BetaChild2"},
				},
			},
		})
		require.NoError(t, err)
		mNested.applyLiveRootUpdate(nestedPrepended)
		assert.Equal(t, "list", mNested.ViewMode)
		assert.Equal(t, "_[2].children", mNested.Path)
		assert.Equal(t, 2, mNested.ListViewState.Selected)
		assert.Equal(t, "b2", mNested.ListViewState.Items[mNested.ListViewState.Selected].ID)
		require.Len(t, mNested.ListDrillStack, 1)
		assert.Equal(t, "b", mNested.ListDrillStack[0].SelectedID)
	})

	t.Run("re-evaluates graph view when empty map populates or refills while respecting raw override", func(t *testing.T) {
		schema := &DisplaySchema{
			Version: "v1",
			Graph:   &GraphDisplayConfig{StatusField: "status"},
		}
		emptyMap, err := loader.LoadObject(map[string]any{})
		require.NoError(t, err)

		m := InitialModel(emptyMap)
		m.Root = emptyMap
		m.Node = emptyMap
		m.WinWidth = 88
		m.WinHeight = 24
		m.NoColor = true
		m.DisplaySchema = schema
		m.updateViewMode(emptyMap)
		m.applyLayout(true)
		require.Equal(t, "", m.ViewMode, "empty ID-keyed map starts in table mode")

		populated, err := loader.LoadObject(map[string]any{
			"lint":  map[string]any{"status": "succeeded"},
			"build": map[string]any{"status": "running", "dependsOn": []any{"lint"}},
		})
		require.NoError(t, err)
		m.applyLiveRootUpdate(populated)
		assert.Equal(t, "graph", m.ViewMode)
		require.NotNil(t, m.GraphViewState)

		// Select "build", then empty the graph and refill it -> returns to graph mode with selection preserved.
		require.True(t, m.GraphViewState.SelectByID("build"))
		m.applyLiveRootUpdate(emptyMap)
		assert.Equal(t, "", m.ViewMode)

		m.applyLiveRootUpdate(populated)
		assert.Equal(t, "graph", m.ViewMode)
		assert.Equal(t, "build", m.GraphViewState.SelectedNodeID())

		// Toggle raw view on: subsequent live updates must keep raw table mode active.
		ApplyStartupKeys(&m, []string{"v"})
		require.True(t, m.ShowRawView)
		require.Equal(t, "", m.ViewMode)

		m.applyLiveRootUpdate(populated)
		assert.True(t, m.ShowRawView)
		assert.Equal(t, "", m.ViewMode)
	})

	t.Run("recomputes committed deep search results on live update and restores selection", func(t *testing.T) {
		initial, err := loader.LoadObject(map[string]any{
			"alpha": map[string]any{"state": "needle-old"},
			"beta":  map[string]any{"state": "needle-keep"},
			"gamma": map[string]any{"state": "idle"},
		})
		require.NoError(t, err)

		m := InitialModel(initial)
		m.Root = initial
		m.Node = initial
		m.WinWidth = 90
		m.WinHeight = 24
		m.NoColor = true
		m.applyLayout(true)

		// Commit deep search for "needle" and move cursor to "beta.state" (index 3).
		ApplyStartupKeys(&m, []string{"/needle<Enter><Down><Down><Down>"})
		require.True(t, m.AdvancedSearchActive)
		require.True(t, m.AdvancedSearchCommitted)
		require.Len(t, m.AdvancedSearchResults, 4)
		require.Equal(t, "beta.state", m.AdvancedSearchResults[m.Tbl.Cursor()].FullPath)

		// Update: "alpha" no longer matches, "beta" changes value, "gamma" newly matches.
		updated, err := loader.LoadObject(map[string]any{
			"alpha": map[string]any{"state": "done"},
			"beta":  map[string]any{"state": "needle-updated"},
			"gamma": map[string]any{"state": "needle-new"},
		})
		require.NoError(t, err)
		m.applyLiveRootUpdate(updated)

		require.Len(t, m.AdvancedSearchResults, 4)
		assert.Equal(t, "beta", m.AdvancedSearchResults[0].FullPath)
		assert.Equal(t, "beta.state", m.AdvancedSearchResults[1].FullPath)
		assert.Equal(t, "needle-updated", m.AdvancedSearchResults[1].Value)
		assert.Equal(t, "gamma", m.AdvancedSearchResults[2].FullPath)
		assert.Equal(t, "gamma.state", m.AdvancedSearchResults[3].FullPath)
		assert.Equal(t, "needle-new", m.AdvancedSearchResults[3].Value)
		assert.Equal(t, 1, m.Tbl.Cursor(), "selection follows beta.state from index 3 to index 1")
	})
}

func TestGraphViewSearchFilterRawDrillAndItemForm(t *testing.T) {
	t.Run("search filter zero-match isolation and raw drill Left return", func(t *testing.T) {
		data := sampleDAGWrapperData(t)
		rawOnlySchema := &DisplaySchema{
			Version: "v1",
			Graph: &GraphDisplayConfig{
				NodesField:     "actionPlan",
				IDField:        "id",
				LabelField:     "title",
				DependsOnField: "dependsOn",
				StatusField:    "status",
			},
		}

		// Drill into raw node table (Detail == nil) and return directly to graph via <Left>.
		rawDrillBack := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:     96,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"<Right><Enter><Left>"},
			Configure: func(m *Model) {
				m.DisplaySchema = rawOnlySchema
				m.KeyMode = KeyModeFunction
			},
		})
		assert.Contains(t, rawDrillBack, "▸ ● Build Artifact")
		assert.Contains(t, rawDrillBack, "graph: 2/4")

		// Deep search (/), zero-match filter isolation, and Esc recovery keep ViewMode == "graph".
		searchSnap := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:     96,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"/canary<Enter>"},
			Configure: func(m *Model) {
				m.DisplaySchema = sampleDAGSchema()
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, searchSnap, "▸ ○ Deploy Canary")
		assert.Contains(t, searchSnap, "graph: 1/1 /canary")

		zeroMatchRecovered := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:     96,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"fnomatch<Enter>j<Enter><Esc>"},
			Configure: func(m *Model) {
				m.DisplaySchema = sampleDAGSchema()
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, zeroMatchRecovered, "graph: 1/4")
		assert.Contains(t, zeroMatchRecovered, "▸ ✓ Validate Schema")
	})

	t.Run("per-item x-kvx-form opens from graph node and syncs pending live updates on close", func(t *testing.T) {
		data := sampleDAGWrapperData(t)
		schema := &DisplaySchema{
			Version: "v1",
			Graph: &GraphDisplayConfig{
				NodesField:     "actionPlan",
				IDField:        "id",
				LabelField:     "title",
				DependsOnField: "dependsOn",
				StatusField:    "status",
			},
			Form: &FormDisplayConfig{
				ActionLabel:   "Configure Step",
				CommandPrefix: "runner exec {target}",
				Fields: []FormFieldSchema{
					{Name: "timeout", Title: "Timeout", Type: "string", Default: "30s"},
				},
			},
		}

		m := InitialModel(data)
		m.Root = data
		m.Node = data
		m.WinWidth = 96
		m.WinHeight = 24
		m.NoColor = true
		m.DisplaySchema = schema
		m.updateViewMode(data)
		m.applyLayout(true)

		// Select "build" and press Ctrl+s to open its item form.
		ApplyStartupKeys(&m, []string{"l<ctrl+s>"})
		require.Equal(t, "form", m.ViewMode)
		require.NotNil(t, m.FormViewState)
		assert.Contains(t, m.FormViewState.Config.CommandPrefix, "Build")

		// Receive a live update while the modal item form is open.
		nextRoot, err := loader.LoadObject(map[string]any{
			"workflow": "deploy-pipeline",
			"actionPlan": []any{
				map[string]any{"id": "validate", "title": "Validate Schema", "status": "succeeded"},
				map[string]any{"id": "build", "title": "Build Artifact", "status": "succeeded", "dependsOn": []any{"validate"}},
			},
		})
		require.NoError(t, err)
		m.applyLiveRootUpdate(nextRoot)
		assert.Equal(t, "form", m.ViewMode, "live update must not clobber active item form")

		// Pressing Esc restores the graph and applies the queued live root update.
		ApplyStartupKeys(&m, []string{"<Esc>"})
		assert.Equal(t, "graph", m.ViewMode)
		assert.Equal(t, "build", m.GraphViewState.SelectedNodeID())
		assert.Contains(t, m.GraphViewState.Render(90, 20, true), "▸ ✓ Build Artifact")
	})

	t.Run("rebases committed search and search context paths when live updates relocate drilled graph or list items", func(t *testing.T) {
		rawGraphSchema := &DisplaySchema{
			Version: "v1",
			Graph: &GraphDisplayConfig{
				NodesField:     "actionPlan",
				IDField:        "id",
				LabelField:     "title",
				DependsOnField: "dependsOn",
			},
		}
		initGraph, err := loader.LoadObject(map[string]any{
			"actionPlan": []any{
				map[string]any{"id": "validate", "title": "Validate", "scanner": "jsonschema-v1"},
				map[string]any{"id": "scan", "title": "Scan", "dependsOn": []any{"validate"}, "scanner": "trivy-v1"},
			},
		})
		require.NoError(t, err)

		mg := InitialModel(initGraph)
		mg.Root = initGraph
		mg.Node = initGraph
		mg.WinWidth = 96
		mg.WinHeight = 24
		mg.NoColor = true
		mg.DisplaySchema = rawGraphSchema
		mg.updateViewMode(initGraph)
		mg.applyLayout(true)

		// Select "scan" at _.actionPlan[1], drill into raw table, and commit a deep search rooted at _.actionPlan[1].
		ApplyStartupKeys(&mg, []string{"l<Enter>/scanner<Enter>"})
		require.Equal(t, "_.actionPlan[1]", normalizePathForModel(mg.AdvancedSearchBasePath))
		require.Len(t, mg.AdvancedSearchResults, 1)
		assert.Contains(t, mg.AdvancedSearchResults[0].Value, "trivy-v1")

		// Prepend "prep" so "scan" relocates from _.actionPlan[1] to _.actionPlan[2].
		reorderedGraph, err := loader.LoadObject(map[string]any{
			"actionPlan": []any{
				map[string]any{"id": "prep", "title": "Prep", "scanner": "prep-other"},
				map[string]any{"id": "validate", "title": "Validate", "scanner": "jsonschema-v1"},
				map[string]any{"id": "scan", "title": "Scan", "dependsOn": []any{"validate"}, "scanner": "trivy-v2"},
			},
		})
		require.NoError(t, err)
		mg.applyLiveRootUpdate(reorderedGraph)
		assert.Equal(t, "_.actionPlan[2]", mg.AdvancedSearchBasePath)
		assert.Equal(t, "_.actionPlan[2]", mg.PreviousPath)
		require.Len(t, mg.AdvancedSearchResults, 1)
		assert.Contains(t, mg.AdvancedSearchResults[0].Value, "trivy-v2")

		// Pressing Esc exits search onto the relocated "scan" node rather than the stale sibling index.
		ApplyStartupKeys(&mg, []string{"<Esc>"})
		assert.Equal(t, "_.actionPlan[2]", mg.Path)
		scanMap, isMap := mg.Node.(map[string]any)
		require.True(t, isMap)
		assert.Equal(t, "trivy-v2", scanMap["scanner"])

		// Same relocation rebase for a raw drilled-in list item (Detail == nil) when SearchContextBasePath is active.
		listOnlySchema := &DisplaySchema{
			Version: "v1",
			List:    &ListDisplayConfig{TitleField: "name"},
		}
		initList, err := loader.LoadObject([]any{
			map[string]any{"id": "svc-a", "name": "Alpha", "meta": map[string]any{"owner": "team-alpha"}},
			map[string]any{"id": "svc-b", "name": "Beta", "meta": map[string]any{"owner": "team-beta-v1"}},
		})
		require.NoError(t, err)

		ml := InitialModel(initList)
		ml.Root = initList
		ml.Node = initList
		ml.WinWidth = 96
		ml.WinHeight = 24
		ml.NoColor = true
		ml.DisplaySchema = listOnlySchema
		ml.updateViewMode(initList)
		ml.applyLayout(true)

		// Select "svc-b" at _[1], drill into raw table, commit search "/owner", then press <Right> to enter search context.
		ApplyStartupKeys(&ml, []string{"j<Enter>/owner<Enter><Right>"})
		require.True(t, ml.SearchContextActive)
		require.Equal(t, "_[1]", normalizePathForModel(ml.SearchContextBasePath))

		reorderedList, err := loader.LoadObject([]any{
			map[string]any{"id": "svc-0", "name": "Zero", "meta": map[string]any{"owner": "team-zero"}},
			map[string]any{"id": "svc-a", "name": "Alpha", "meta": map[string]any{"owner": "team-alpha"}},
			map[string]any{"id": "svc-b", "name": "Beta", "meta": map[string]any{"owner": "team-beta-v2"}},
		})
		require.NoError(t, err)
		ml.applyLiveRootUpdate(reorderedList)
		assert.Equal(t, "_[2]", ml.SearchContextBasePath)
		require.NotEmpty(t, ml.SearchContextResults)
		for _, res := range ml.SearchContextResults {
			assert.Contains(t, res.Value, "team-beta-v2")
		}

		// Root-scoped search base ("_" / "") remains untouched by subtree rebasing.
		assert.Equal(t, "_", rebaseSubtreePath("_", "_[1]", "_[2]"))
		assert.Equal(t, "", rebaseSubtreePath("", "_[1]", "_[2]"))
	})
}

func BenchmarkGraphSnapshot(b *testing.B) {
	raw := map[string]any{
		"workflow": "bench-pipeline",
		"actionPlan": []any{
			map[string]any{"id": "validate", "title": "Validate Schema", "status": "succeeded", "duration": "110ms"},
			map[string]any{"id": "build", "title": "Build Artifact", "status": "running", "duration": "2.1s", "dependsOn": []any{"validate"}},
			map[string]any{"id": "scan", "title": "Security Scan", "status": "pending", "duration": "0s", "dependsOn": []any{"validate"}},
			map[string]any{"id": "deploy", "title": "Deploy Canary", "status": "pending", "duration": "0s", "dependsOn": []any{"build", "scan"}},
		},
	}
	data, err := loader.LoadObject(raw)
	if err != nil {
		b.Fatal(err)
	}
	schema := sampleDAGSchema()
	cfg := ModelSnapshotConfig{
		Width:     120,
		Height:    28,
		NoColor:   true,
		StartKeys: []string{"lj"},
		Configure: func(m *Model) {
			m.DisplaySchema = schema
		},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = RenderModelSnapshot(data, cfg)
	}
}

func TestLiveUpdates_ProjectionFailureInvalidatesStaleProjection(t *testing.T) {
	initial, err := loader.LoadObject(map[string]any{
		"items": []any{
			map[string]any{"name": "alpha", "enabled": true},
		},
	})
	require.NoError(t, err)

	m := InitialModel(initial)
	m.Root = initial
	m.Node = initial
	m.WinWidth = 96
	m.WinHeight = 24
	m.NoColor = true
	m.SnapshotMode = true

	applyInitialExpr(&m, "_.items.filter(x, x.enabled)")
	require.NotNil(t, m.ProjectionRoot)
	require.Equal(t, "_.items.filter(x, x.enabled)", m.ProjectionExpr)

	// Live snapshot without "items" fails projection: stale ProjectionRoot must be cleared and error surfaced.
	missingItems, err := loader.LoadObject(map[string]any{"status": "rebuilding"})
	require.NoError(t, err)
	m.applyLiveRootUpdate(missingItems)
	assert.Nil(t, m.ProjectionRoot)
	assert.Equal(t, missingItems, m.Node)
	assert.Equal(t, "error", m.StatusType)
	assert.Contains(t, m.ErrMsg, "projection error:")

	// Subsequent snapshot restoring "items" re-evaluates ProjectionExpr and clears the projection error.
	restoredItems, err := loader.LoadObject(map[string]any{
		"items": []any{
			map[string]any{"name": "beta", "enabled": true},
		},
	})
	require.NoError(t, err)
	m.applyLiveRootUpdate(restoredItems)
	require.NotNil(t, m.ProjectionRoot)
	assert.Empty(t, m.ErrMsg)
	projSlice, isSlice := m.Node.([]any)
	require.True(t, isSlice)
	require.Len(t, projSlice, 1)
	itemMap, isMap := projSlice[0].(map[string]any)
	require.True(t, isMap)
	assert.Equal(t, "beta", itemMap["name"])
}

func TestGraphViewStageLabelFieldNavigationAndFallback(t *testing.T) {
	raw := map[string]any{
		"steps": []any{
			map[string]any{
				"id":         "outputs",
				"title":      "Emit Outputs",
				"phase":      4,
				"stageLabel": "Outputs",
				"status":     "pending",
				"summary":    "Render terminal outputs",
			},
			map[string]any{
				"id":         "cleanup",
				"title":      "Cleanup Scratch",
				"phase":      3,
				"stageLabel": "Finally",
				"status":     "pending",
				"summary":    "Release temporary handles",
			},
			map[string]any{
				"id":         "deploy",
				"title":      "Deploy Workload",
				"phase":      2,
				"stageLabel": "Action Phase 1",
				"status":     "running",
				"summary":    "Roll out target workload",
				"dependsOn":  []any{"resolve"},
			},
			map[string]any{
				"id":         "resolve",
				"title":      "Resolve Parameters",
				"phase":      1,
				"stageLabel": "Resolvers",
				"status":     "succeeded",
				"summary":    "Load input parameters",
			},
		},
	}
	data, err := loader.LoadObject(raw)
	require.NoError(t, err)

	makeSchema := func(stageLabelField string) *DisplaySchema {
		return &DisplaySchema{
			Version:         "v1",
			CollectionTitle: "Multi-Stage Pipeline",
			Graph: &GraphDisplayConfig{
				NodesField:      "steps",
				IDField:         "id",
				LabelField:      "title",
				DependsOnField:  "dependsOn",
				PhaseField:      "phase",
				StageLabelField: stageLabelField,
				StatusField:     "status",
				SplitPreview:    SplitPreviewOff,
			},
			Detail: &DetailDisplayConfig{
				TitleField: "title",
				Sections: []DetailSection{
					{Fields: []string{"id", "status"}, Layout: DisplayLayoutInline},
					{Title: "Summary", Fields: []string{"summary"}, Layout: DisplayLayoutParagraph},
				},
			},
		}
	}

	// Wide LR snapshot navigates stages 1..4 in numeric phase order ("Resolvers" -> "Action Phase 1" -> "Finally" -> "Outputs").
	lrSnap := RenderModelSnapshot(data, ModelSnapshotConfig{
		Width:     140,
		Height:    24,
		NoColor:   true,
		StartKeys: []string{"ll"},
		Configure: func(m *Model) {
			m.DisplaySchema = makeSchema("stageLabel")
			m.KeyMode = KeyModeVim
		},
	})
	assert.Contains(t, lrSnap, "Resolvers")
	assert.Contains(t, lrSnap, "Action Phase 1")
	assert.Contains(t, lrSnap, "Finally")
	assert.Contains(t, lrSnap, "Outputs")
	assert.Contains(t, lrSnap, "▸ ○ Cleanup Scratch")
	assert.Contains(t, lrSnap, "graph: 3/4")

	// Narrow TD snapshot renders custom stage headers vertically and returns from detail drill-in cleanly.
	tdSnap := RenderModelSnapshot(data, ModelSnapshotConfig{
		Width:     52,
		Height:    34,
		NoColor:   true,
		StartKeys: []string{"lll<Enter><Esc>"},
		Configure: func(m *Model) {
			m.DisplaySchema = makeSchema("stageLabel")
			m.KeyMode = KeyModeVim
		},
	})
	assert.Contains(t, tdSnap, "Resolvers")
	assert.Contains(t, tdSnap, "Action Phase 1")
	assert.Contains(t, tdSnap, "Finally")
	assert.Contains(t, tdSnap, "Outputs")
	assert.Contains(t, tdSnap, "▸ ○ Emit Outputs")
	assert.Contains(t, tdSnap, "graph: 4/4")

	// Omitted stageLabelField preserves "Phase 1".."Phase 4" headers.
	omittedSnap := RenderModelSnapshot(data, ModelSnapshotConfig{
		Width:   140,
		Height:  24,
		NoColor: true,
		Configure: func(m *Model) {
			m.DisplaySchema = makeSchema("")
			m.KeyMode = KeyModeVim
		},
	})
	assert.Contains(t, omittedSnap, "Phase 1")
	assert.Contains(t, omittedSnap, "Phase 2")
	assert.Contains(t, omittedSnap, "Phase 3")
	assert.Contains(t, omittedSnap, "Phase 4")
	assert.NotContains(t, omittedSnap, "Action Phase 1")
}

func TestGraphViewUpDownStageWrappingAndFooterHints(t *testing.T) {
	// Stage 0 has 1 node ("validate"), Stage 1 has 2 nodes ("build", "scan"), Stage 2 has 1 node ("deploy").
	data := sampleDAGWrapperData(t)
	schema := sampleDAGSchema()

	t.Run("Down wraps forward across single-node and multi-node stages and Up wraps backward", func(t *testing.T) {
		cases := []struct {
			name    string
			keyMode KeyMode
			down    string
			up      string
			right   string
			left    string
		}{
			{name: "vim", keyMode: KeyModeVim, down: "j", up: "k", right: "l", left: "h"},
			{name: "emacs", keyMode: KeyModeEmacs, down: "<ctrl+n>", up: "<ctrl+p>", right: "<ctrl+f>", left: "<ctrl+b>"},
			{name: "function", keyMode: KeyModeFunction, down: "<Down>", up: "<Up>", right: "<Right>", left: "<Left>"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				m := InitialModel(data)
				m.Root = data
				m.Node = data
				m.WinWidth = 96
				m.WinHeight = 26
				m.NoColor = true
				m.DisplaySchema = schema
				m.KeyMode = tc.keyMode
				m.updateViewMode(data)
				m.applyLayout(true)

				require.Equal(t, "validate", m.GraphViewState.SelectedNodeID())

				// Up on (StageIdx=0, NodeIdx=0) stays at (0, 0).
				ApplyStartupKeys(&m, []string{tc.up})
				assert.Equal(t, 0, m.GraphViewState.StageIdx)
				assert.Equal(t, 0, m.GraphViewState.NodeIdx)
				assert.Equal(t, "validate", m.GraphViewState.SelectedNodeID())

				// Down on single-node Stage 0 wraps to Stage 1 Node 0 ("build").
				ApplyStartupKeys(&m, []string{tc.down})
				assert.Equal(t, 1, m.GraphViewState.StageIdx)
				assert.Equal(t, 0, m.GraphViewState.NodeIdx)
				assert.Equal(t, "build", m.GraphViewState.SelectedNodeID())

				// Down moves within Stage 1 to Node 1 ("scan").
				ApplyStartupKeys(&m, []string{tc.down})
				assert.Equal(t, 1, m.GraphViewState.StageIdx)
				assert.Equal(t, 1, m.GraphViewState.NodeIdx)
				assert.Equal(t, "scan", m.GraphViewState.SelectedNodeID())

				// Down on last node of Stage 1 wraps to Stage 2 Node 0 ("deploy").
				ApplyStartupKeys(&m, []string{tc.down})
				assert.Equal(t, 2, m.GraphViewState.StageIdx)
				assert.Equal(t, 0, m.GraphViewState.NodeIdx)
				assert.Equal(t, "deploy", m.GraphViewState.SelectedNodeID())

				// Down on last node of final stage stays at ("deploy").
				ApplyStartupKeys(&m, []string{tc.down})
				assert.Equal(t, 2, m.GraphViewState.StageIdx)
				assert.Equal(t, 0, m.GraphViewState.NodeIdx)
				assert.Equal(t, "deploy", m.GraphViewState.SelectedNodeID())

				// Up on Stage 2 Node 0 wraps backward to last node of Stage 1 ("scan").
				ApplyStartupKeys(&m, []string{tc.up})
				assert.Equal(t, 1, m.GraphViewState.StageIdx)
				assert.Equal(t, 1, m.GraphViewState.NodeIdx)
				assert.Equal(t, "scan", m.GraphViewState.SelectedNodeID())

				// Up moves to Stage 1 Node 0 ("build"), then wraps backward to Stage 0 ("validate").
				ApplyStartupKeys(&m, []string{tc.up})
				assert.Equal(t, "build", m.GraphViewState.SelectedNodeID())
				ApplyStartupKeys(&m, []string{tc.up})
				assert.Equal(t, 0, m.GraphViewState.StageIdx)
				assert.Equal(t, 0, m.GraphViewState.NodeIdx)
				assert.Equal(t, "validate", m.GraphViewState.SelectedNodeID())

				// Left/Right continue jumping directly across phase columns.
				ApplyStartupKeys(&m, []string{tc.right + tc.right})
				assert.Equal(t, 2, m.GraphViewState.StageIdx)
				assert.Equal(t, "deploy", m.GraphViewState.SelectedNodeID())
				ApplyStartupKeys(&m, []string{tc.left + tc.left})
				assert.Equal(t, 0, m.GraphViewState.StageIdx)
				assert.Equal(t, "validate", m.GraphViewState.SelectedNodeID())
			})
		}

		// Search/filter input bar arrow keys also wrap across stages cleanly.
		snapSearchWrap := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:     96,
			Height:    26,
			NoColor:   true,
			StartKeys: []string{"f<Down><Down><Up><Enter>"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapSearchWrap, "▸ ● Build Artifact")
		assert.Contains(t, snapSearchWrap, "graph: 2/4")
	})

	t.Run("graph footer bar distinguishes phase vs node navigation across modes and widths", func(t *testing.T) {
		for _, tc := range []struct {
			mode       KeyMode
			width      int
			wantSplit  bool
			wantModeKV string
		}{
			{mode: KeyModeVim, width: 120, wantSplit: true, wantModeKV: "s split"},
			{mode: KeyModeVim, width: 80, wantSplit: false, wantModeKV: "v view"},
			{mode: KeyModeEmacs, width: 120, wantSplit: true, wantModeKV: "M-s split"},
			{mode: KeyModeFunction, width: 120, wantSplit: true, wantModeKV: "F7 split"},
		} {
			snap := RenderModelSnapshot(data, ModelSnapshotConfig{
				Width:   tc.width,
				Height:  24,
				NoColor: true,
				Configure: func(m *Model) {
					m.DisplaySchema = schema
					m.KeyMode = tc.mode
				},
			})
			assert.Contains(t, snap, "←/→ phase  ↑/↓ node")
			assert.Contains(t, snap, tc.wantModeKV)
			if !tc.wantSplit {
				assert.NotContains(t, snap, "s split")
			}
		}

		// Per-item x-kvx-form footer hint stays visible before quit across wide and 80-col Function/Emacs bars.
		formSchema := &DisplaySchema{
			Version: "v1",
			Graph: &GraphDisplayConfig{
				NodesField:     "actionPlan",
				IDField:        "id",
				LabelField:     "title",
				DependsOnField: "dependsOn",
			},
			Form: &FormDisplayConfig{
				ActionLabel: "Configure Step",
				Fields:      []FormFieldSchema{{Name: "timeout", Type: "string"}},
			},
		}
		for _, tc := range []struct {
			mode     KeyMode
			width    int
			wantQuit string
		}{
			{mode: KeyModeVim, width: 120, wantQuit: "q quit"},
			{mode: KeyModeEmacs, width: 80, wantQuit: "C-q quit"},
			{mode: KeyModeFunction, width: 80, wantQuit: "F10 quit"},
		} {
			formSnap := RenderModelSnapshot(data, ModelSnapshotConfig{
				Width:   tc.width,
				Height:  24,
				NoColor: true,
				Configure: func(m *Model) {
					m.DisplaySchema = formSchema
					m.KeyMode = tc.mode
				},
			})
			assert.Contains(t, formSnap, "←/→ phase  ↑/↓ node")
			assert.Contains(t, formSnap, "Configure Step")
			idxHint := strings.Index(formSnap, "Configure Step")
			idxQuit := strings.Index(formSnap, tc.wantQuit)
			require.NotEqual(t, -1, idxHint)
			require.NotEqual(t, -1, idxQuit)
			assert.Less(t, idxHint, idxQuit, "item form hint must precede quit in %s %d-col footer", tc.mode, tc.width)
		}
	})

	t.Run("graph footer respects CurrentMenuConfig keys, labels, and enabled states", func(t *testing.T) {
		origMenu := CurrentMenuConfig()
		defer SetMenuConfig(origMenu)

		customItems := make(map[string]MenuItem, len(origMenu.Items))
		for k, v := range origMenu.Items {
			customItems[k] = v
		}
		customMenu := origMenu
		customMenu.Items = customItems

		quitItem := customMenu.Items["quit"]
		quitItem.Keys.Vim = "x"
		quitItem.Label = "exit"
		customMenu.Items["quit"] = quitItem

		filterItem := customMenu.Items["filter"]
		filterItem.Enabled = false
		customMenu.Items["filter"] = filterItem
		SetMenuConfig(customMenu)

		formSchema := &DisplaySchema{
			Version: "v1",
			Graph: &GraphDisplayConfig{
				NodesField:     "actionPlan",
				IDField:        "id",
				LabelField:     "title",
				DependsOnField: "dependsOn",
			},
			Form: &FormDisplayConfig{
				ActionLabel: "Configure Step",
				Fields:      []FormFieldSchema{{Name: "timeout", Type: "string"}},
			},
		}

		snap := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:   120,
			Height:  24,
			NoColor: true,
			Configure: func(m *Model) {
				m.DisplaySchema = formSchema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snap, "←/→ phase  ↑/↓ node")
		assert.Contains(t, snap, "x exit")
		assert.NotContains(t, snap, "q quit")
		assert.NotContains(t, snap, "f filter")
		assert.Contains(t, snap, "Configure Step")
		assert.Less(t, strings.Index(snap, "Configure Step"), strings.Index(snap, "x exit"))
	})
}
