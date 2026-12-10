//nolint:forcetypeassert
package ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oakwood-commons/kvx/internal/navigator"
)

func sampleRecursiveResource() (map[string]any, *DisplaySchema) {
	data := map[string]any{
		"name":        "deploy-solution",
		"summary":     "Top-level solution manifest",
		"environment": "staging",
		"spec": map[string]any{
			"name":    "solution-spec",
			"summary": "Core specification object",
			"workflow": map[string]any{
				"name":    "release-workflow",
				"summary": "Ordered deployment actions",
				"actions": []any{
					map[string]any{"name": "build", "status": "succeeded"},
					map[string]any{"name": "verify", "status": "running"},
				},
			},
			"labels": map[string]any{
				"env":  "prod",
				"tier": "backend",
			},
		},
		"my-config": map[string]any{
			"retries": 3,
			"timeout": "30s",
		},
		"steps": []any{
			map[string]any{"step": "init", "state": "ok"},
			map[string]any{"step": "deploy", "state": "pending"},
		},
	}

	schema := &DisplaySchema{
		Version: "v1",
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Title: "Summary", Fields: []string{"summary"}, Layout: DisplayLayoutParagraph},
				{Title: "Metadata", Fields: []string{"environment", "spec", "my-config", "workflow", "labels"}, Layout: DisplayLayoutTable},
				{Title: "Steps", Fields: []string{"steps", "actions"}, Layout: DisplayLayoutTable, ColumnOrder: []string{"step", "state", "name", "status"}},
			},
		},
	}
	return data, schema
}

func TestDetailView_TargetExtractionAndStepping(t *testing.T) {
	data, schema := sampleRecursiveResource()

	m := InitialModel(data)
	m.Root = data
	m.Node = data
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.WinWidth = 80
	m.WinHeight = 14
	m.DisplaySchema = schema
	m.updateViewMode(data)
	m.applyLayout(true)

	require.Equal(t, "detail", m.ViewMode)
	require.NotNil(t, m.DetailViewState)

	// Scalar "environment" is excluded; composite fields ("spec", "my-config"),
	// drillable nested map children ("spec.labels", "spec.workflow"), and inline
	// table rows ("steps[0]", "steps[1]") are targets in visual order.
	dv := m.DetailViewState
	require.Len(t, dv.Targets, 6)
	assert.Equal(t, "spec", dv.Targets[0].RelPath)
	assert.Equal(t, "spec.labels", dv.Targets[1].RelPath)
	assert.Equal(t, "spec.workflow", dv.Targets[2].RelPath)
	assert.Equal(t, `["my-config"]`, dv.Targets[3].RelPath)
	assert.Equal(t, "steps[0]", dv.Targets[4].RelPath)
	assert.Equal(t, "steps[1]", dv.Targets[5].RelPath)

	count, sel, label := dv.RowCount()
	assert.Equal(t, 6, count)
	assert.Equal(t, 1, sel)
	assert.Equal(t, "detail: 1/6", label)

	// Cursor indicator appears on target 0.
	rendered0 := dv.Render(80, 12, true)
	assert.Contains(t, rendered0, "▸ spec")

	// Step down through nested map targets and inline table rows with j/Down and back up with k/Up.
	_, res, _ := m.handleDetailViewKey("j")
	m = *res.(*Model)
	assert.Equal(t, 1, m.DetailViewState.SelectedTarget)
	assert.Contains(t, m.DetailViewState.Render(80, 12, true), "▸   labels")

	_, res, _ = m.handleDetailViewKey("down")
	m = *res.(*Model)
	assert.Equal(t, 2, m.DetailViewState.SelectedTarget)
	assert.Contains(t, m.DetailViewState.Render(80, 12, true), "▸   workflow")

	_, res, _ = m.handleDetailViewKey("down")
	m = *res.(*Model)
	assert.Equal(t, 3, m.DetailViewState.SelectedTarget)
	assert.Contains(t, m.DetailViewState.Render(80, 12, true), "▸ my-config")

	_, res, _ = m.handleDetailViewKey("down")
	m = *res.(*Model)
	assert.Equal(t, 4, m.DetailViewState.SelectedTarget)
	assert.Contains(t, m.DetailViewState.Render(80, 12, true), "▸ init")

	_, res, _ = m.handleDetailViewKey("G")
	m = *res.(*Model)
	assert.Equal(t, 5, m.DetailViewState.SelectedTarget)

	_, res, _ = m.handleDetailViewKey("k")
	m = *res.(*Model)
	assert.Equal(t, 4, m.DetailViewState.SelectedTarget)

	_, res, _ = m.handleDetailViewKey("g")
	m = *res.(*Model)
	assert.Equal(t, 0, m.DetailViewState.SelectedTarget)
	assert.Equal(t, 0, m.DetailViewState.ScrollTop)
}

func TestDetailView_ZeroTargetsKeepLineScrolling(t *testing.T) {
	lines := make([]string, 30)
	for i := range lines {
		lines[i] = "paragraph line content"
	}
	obj := map[string]any{
		"name":        "plain-card",
		"description": strings.Join(lines, "\n"),
		"uptime":      "99.9%",
	}
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Title: "Description", Fields: []string{"description"}, Layout: DisplayLayoutParagraph},
				{Title: "Metrics", Fields: []string{"uptime"}, Layout: DisplayLayoutTable},
			},
		},
	}

	m := InitialModel(obj)
	m.Root = obj
	m.Node = obj
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.WinWidth = 80
	m.WinHeight = 12
	m.DisplaySchema = schema
	m.updateViewMode(obj)
	m.applyLayout(true)

	require.NotNil(t, m.DetailViewState)
	assert.Empty(t, m.DetailViewState.Targets)
	assert.NotContains(t, m.DetailViewState.Render(80, 10, true), "▸")

	_, res, _ := m.handleDetailViewKey("j")
	m = *res.(*Model)
	assert.Equal(t, 1, m.DetailViewState.ScrollTop)

	_, res, _ = m.handleDetailViewKey("j")
	m = *res.(*Model)
	assert.Equal(t, 2, m.DetailViewState.ScrollTop)

	_, res, _ = m.handleDetailViewKey("k")
	m = *res.(*Model)
	assert.Equal(t, 1, m.DetailViewState.ScrollTop)

	// Enter is a safe no-op when there are no drillable targets or forms.
	_, res, _ = m.handleDetailViewKey("enter")
	m = *res.(*Model)
	assert.Equal(t, "detail", m.ViewMode)
	assert.Empty(t, m.DetailDrillStack)
}

func TestDetailView_MultiLevelDrillHeuristicAndBackRestoration(t *testing.T) {
	data, schema := sampleRecursiveResource()

	m := InitialModel(data)
	m.Root = data
	m.Node = data
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.WinWidth = 90
	m.WinHeight = 22
	m.DisplaySchema = schema
	m.updateViewMode(data)
	m.applyLayout(true)

	// Root detail card has empty breadcrumb PathLabel.
	rootState := panelLayoutStateFromModel(&m, PanelLayoutModelOptions{})
	assert.Empty(t, rootState.PathLabel)
	assert.False(t, rootState.HideCopy)

	// Drill into "spec" (matches schema: has name/summary/workflow/labels -> stays detail view).
	_, res, _ := m.handleDetailViewKey("enter")
	m = *res.(*Model)
	require.Equal(t, "detail", m.ViewMode)
	assert.Equal(t, "_.spec", m.Path)
	require.NotNil(t, m.DetailViewState)
	assert.Equal(t, "solution-spec", m.DetailViewState.TitleText)
	require.Len(t, m.DetailDrillStack, 1)

	specState := panelLayoutStateFromModel(&m, PanelLayoutModelOptions{})
	assert.Equal(t, "_.spec", specState.PathLabel)
	renderedSpec := RenderPanelLayout(specState)
	assert.Contains(t, renderedSpec, "_.spec")

	// Move selection inside spec from "workflow" (0) past "workflow.actions" (1) to "labels" (2) and drill in.
	// "labels" has only {"env", "tier"} which match no schema field -> generic table view.
	_, res, _ = m.handleDetailViewKey("j")
	m = *res.(*Model)
	_, res, _ = m.handleDetailViewKey("j")
	m = *res.(*Model)
	require.Equal(t, 2, m.DetailViewState.SelectedTarget)
	selTarget, ok := m.DetailViewState.selectedNavTarget()
	require.True(t, ok)
	assert.Equal(t, "labels", selTarget.RelPath)

	_, res, _ = m.handleDetailViewKey("l")
	m = *res.(*Model)
	assert.Equal(t, "", m.ViewMode, "arbitrary nested map must fall back to generic table view")
	assert.Nil(t, m.DetailViewState)
	assert.Equal(t, "_.spec.labels", m.Path)
	require.Len(t, m.DetailDrillStack, 2)

	// Press Esc from the generic table at the drilled child path -> pops back to _.spec
	// with SelectedTarget == 2 ("labels") preserved.
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = *updated.(*Model)
	require.Equal(t, "detail", m.ViewMode)
	assert.Equal(t, "_.spec", m.Path)
	require.NotNil(t, m.DetailViewState)
	assert.Equal(t, 2, m.DetailViewState.SelectedTarget)
	require.Len(t, m.DetailDrillStack, 1)

	// Step back up to "workflow" (0) and drill in -> recursive detail card!
	_, res, _ = m.handleDetailViewKey("k")
	m = *res.(*Model)
	_, res, _ = m.handleDetailViewKey("k")
	m = *res.(*Model)
	require.Equal(t, 0, m.DetailViewState.SelectedTarget)
	_, res, _ = m.handleDetailViewKey("right")
	m = *res.(*Model)
	require.Equal(t, "detail", m.ViewMode)
	assert.Equal(t, "_.spec.workflow", m.Path)
	assert.Equal(t, "release-workflow", m.DetailViewState.TitleText)
	require.Len(t, m.DetailDrillStack, 2)

	// Breadcrumb shows full nested path _.spec.workflow.
	wfState := panelLayoutStateFromModel(&m, PanelLayoutModelOptions{})
	assert.Equal(t, "_.spec.workflow", wfState.PathLabel)

	// Drill into inline table row actions[1] ("verify") -> matches TitleField "name" -> detail card!
	_, res, _ = m.handleDetailViewKey("j")
	m = *res.(*Model)
	_, res, _ = m.handleDetailViewKey("enter")
	m = *res.(*Model)
	require.Equal(t, "detail", m.ViewMode)
	assert.Equal(t, "_.spec.workflow.actions[1]", m.Path)
	assert.Equal(t, "verify", m.DetailViewState.TitleText)
	require.Len(t, m.DetailDrillStack, 3)

	// Pop back all 3 levels via h, backspace, esc.
	_, res, _ = m.handleDetailViewKey("h")
	m = *res.(*Model)
	assert.Equal(t, "detail", m.ViewMode)
	assert.Equal(t, "_.spec.workflow", m.Path)
	assert.Equal(t, 1, m.DetailViewState.SelectedTarget)

	_, res, _ = m.handleDetailViewKey("backspace")
	m = *res.(*Model)
	assert.Equal(t, "detail", m.ViewMode)
	assert.Equal(t, "_.spec", m.Path)
	assert.Equal(t, 0, m.DetailViewState.SelectedTarget)

	_, res, _ = m.handleDetailViewKey("esc")
	m = *res.(*Model)
	assert.Equal(t, "detail", m.ViewMode)
	assert.Equal(t, "", m.Path)
	assert.Equal(t, 0, m.DetailViewState.SelectedTarget)
	assert.Empty(t, m.DetailDrillStack)
}

func TestDetailView_CopyPathAndValueForSelectedTargetAndFallback(t *testing.T) {
	captured := withCapturedClipboard(t)
	data, schema := sampleRecursiveResource()

	m := InitialModel(data)
	m.Root = data
	m.Node = data
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.WinWidth = 90
	m.WinHeight = 22
	m.DisplaySchema = schema
	m.updateViewMode(data)
	m.applyLayout(true)

	// Target 0: "spec" -> y copies _.spec, Y copies spec JSON.
	_, res, _ := m.handleDetailViewKey("y")
	m = *res.(*Model)
	assert.Equal(t, "_.spec", *captured)
	flashMsg, flashErr := m.DetailViewState.FlashMessage()
	assert.Contains(t, flashMsg, "Copied: _.spec")
	assert.False(t, flashErr)

	_, res, _ = m.handleDetailViewKey("Y")
	m = *res.(*Model)
	var copiedMap map[string]any
	require.NoError(t, json.Unmarshal([]byte(*captured), &copiedMap))
	assert.Equal(t, "solution-spec", copiedMap["name"])

	// Target 3: "my-config" (bracket-quoted special key) -> CLI-safe path copied.
	_, res, _ = m.handleDetailViewKey("j")
	m = *res.(*Model)
	// Next keypress clears prior flash feedback.
	flashMsg, _ = m.DetailViewState.FlashMessage()
	assert.Empty(t, flashMsg)

	_, res, _ = m.handleDetailViewKey("j")
	m = *res.(*Model)
	_, res, _ = m.handleDetailViewKey("j")
	m = *res.(*Model)

	_, res, _ = m.handleDetailViewKey("y")
	m = *res.(*Model)
	assert.Contains(t, *captured, `_["my-config"]`)

	// Target 5: inline table row steps[1] -> y copies steps[1], Y copies that row object.
	_, res, _ = m.handleDetailViewKey("G")
	m = *res.(*Model)
	_, res, _ = m.handleDetailViewKey("y")
	m = *res.(*Model)
	assert.Contains(t, *captured, "_.steps[1]")

	_, res, _ = m.handleDetailViewKey("Y")
	m = *res.(*Model)
	var stepObj map[string]any
	require.NoError(t, json.Unmarshal([]byte(*captured), &stepObj))
	assert.Equal(t, "deploy", stepObj["step"])
	assert.Equal(t, "pending", stepObj["state"])

	// Clipboard error sets FlashIsError = true cleanly.
	withFailingClipboard(t)
	_, res, _ = m.handleDetailViewKey("y")
	m = *res.(*Model)
	flashMsg, flashErr = m.DetailViewState.FlashMessage()
	assert.Contains(t, flashMsg, "Clipboard unavailable")
	assert.True(t, flashErr)
}

func TestDetailView_SchemaSectionDrillAndCopy(t *testing.T) {
	captured := withCapturedClipboard(t)
	providerObj := map[string]any{
		"name":    "http-provider",
		"version": "2.0.0",
		"inputSchema": map[string]any{
			"type":     "object",
			"required": []any{"url"},
			"properties": map[string]any{
				"url": map[string]any{
					"type":        "string",
					"description": "Target endpoint URL",
				},
				"headers": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"authorization": map[string]any{
							"type":        "string",
							"description": "Bearer token",
						},
					},
				},
			},
		},
	}
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Fields: []string{"version"}, Layout: DisplayLayoutInline},
				{Title: "Inputs", Fields: []string{"inputSchema"}, Layout: DisplayLayoutSchema},
			},
		},
	}

	m := InitialModel(providerObj)
	m.Root = providerObj
	m.Node = providerObj
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.WinWidth = 80
	m.WinHeight = 20
	m.DisplaySchema = schema
	m.updateViewMode(providerObj)
	m.applyLayout(true)

	require.NotNil(t, m.DetailViewState)
	require.Len(t, m.DetailViewState.Targets, 3)
	assert.Equal(t, "inputSchema.properties.url", m.DetailViewState.Targets[0].RelPath)
	assert.Equal(t, "inputSchema.properties.headers", m.DetailViewState.Targets[1].RelPath)
	assert.Equal(t, "inputSchema.properties.headers.properties.authorization", m.DetailViewState.Targets[2].RelPath)

	// Select "headers", copy path, then drill in -> falls back to generic table for schema node.
	_, res, _ := m.handleDetailViewKey("j")
	m = *res.(*Model)
	_, res, _ = m.handleDetailViewKey("y")
	m = *res.(*Model)
	assert.Equal(t, "_.inputSchema.properties.headers", *captured)

	_, res, _ = m.handleDetailViewKey("enter")
	m = *res.(*Model)
	assert.Equal(t, "", m.ViewMode)
	assert.Equal(t, "_.inputSchema.properties.headers", m.Path)

	// Esc pops back to provider detail card with "headers" still selected.
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = *updated.(*Model)
	require.Equal(t, "detail", m.ViewMode)
	assert.Equal(t, "", m.Path)
	assert.Equal(t, 1, m.DetailViewState.SelectedTarget)

	// Space folds headers -> authorization removed from Targets; headers stays selected.
	_, res, _ = m.handleDetailViewKey(" ")
	m = *res.(*Model)
	_ = m.DetailViewState.Render(80, 18, true)
	assert.Len(t, m.DetailViewState.Targets, 2)
	assert.Equal(t, 1, m.DetailViewState.SelectedTarget)
}

func TestDetailView_PlanToDetailToChildTableAndBack(t *testing.T) {
	data := samplePlanData()
	schema := samplePlanSchema()
	schema.Detail = &DetailDisplayConfig{
		TitleField: "id",
		Sections: []DetailSection{
			{Title: "Summary", Fields: []string{"status", "whatIf"}, Layout: DisplayLayoutInline},
			{Title: "Inputs", Fields: []string{"inputs"}, Layout: DisplayLayoutTable},
		},
	}

	m := InitialModel(data)
	m.Root = data
	m.Node = data
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.WinWidth = 90
	m.WinHeight = 24
	m.DisplaySchema = schema
	m.updateViewMode(data)
	m.applyLayout(true)

	// Move to provision-db and drill into detail view.
	ApplyStartupKeys(&m, []string{"l<Enter>"})
	require.Equal(t, "detail", m.ViewMode)
	require.True(t, m.hasDrillOrigin("plan"))
	require.NotNil(t, m.DetailViewState)
	require.NotEmpty(t, m.DetailViewState.Targets)

	// Drill into "inputs" map inside provision-db -> generic table (non-matching map).
	_, res, _ := m.handleDetailViewKey("enter")
	m = *res.(*Model)
	assert.Equal(t, "", m.ViewMode)
	assert.True(t, strings.HasSuffix(m.Path, ".inputs"))
	require.Len(t, m.DetailDrillStack, 2)

	// Esc returns to provision-db detail card.
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = *updated.(*Model)
	assert.Equal(t, "detail", m.ViewMode)
	require.Len(t, m.DetailDrillStack, 1)

	// Second Esc returns to execution plan view with provision-db still selected.
	_, res, _ = m.handleDetailViewKey("esc")
	m = *res.(*Model)
	assert.Equal(t, "plan", m.ViewMode)
	assert.Empty(t, m.DetailDrillStack)
	assert.Equal(t, "provision-db", m.PlanViewState.SelectedActionID())
}

func TestDetailView_NarrowAndWideSnapshotsRespectWidthBudget(t *testing.T) {
	data, schema := sampleRecursiveResource()

	for _, width := range []int{60, 80, 120} {
		snap := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:     width,
			Height:    20,
			NoColor:   true,
			StartKeys: []string{"<Enter>"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snap, "solution-spec", "width=%d", width)
		assert.Contains(t, snap, "_.spec", "width=%d", width)
		assert.Contains(t, snap, "▸", "width=%d", width)
		for _, ln := range strings.Split(strings.TrimRight(snap, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(ln), width, "width=%d line=%q", width, ln)
		}
	}
}

func TestDetailView_FormActionEnterPreservedAndRestoresDrillStack(t *testing.T) {
	data, schema := sampleRecursiveResource()
	schema.Detail.Form = &FormDisplayConfig{
		Title: "Edit Resource",
		Fields: []FormFieldSchema{
			{Name: "name", Title: "Name", Type: "string"},
		},
	}

	m := InitialModel(data)
	m.Root = data
	m.Node = data
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.WinWidth = 90
	m.WinHeight = 22
	m.DisplaySchema = schema
	m.updateViewMode(data)
	m.applyLayout(true)

	// 'l' drills into "spec" even when a form action is attached.
	_, res, _ := m.handleDetailViewKey("l")
	m = *res.(*Model)
	require.Equal(t, "detail", m.ViewMode)
	assert.Equal(t, "_.spec", m.Path)
	require.Len(t, m.DetailDrillStack, 1)

	// Enter opens the attached form (existing form-action behavior unchanged).
	_, res, _ = m.handleDetailViewKey("enter")
	m = *res.(*Model)
	require.Equal(t, "form", m.ViewMode)

	// Canceling the form restores the drilled detail view and its DetailDrillStack.
	restored, _ := m.restoreParentFromForm()
	m = *restored.(*Model)
	assert.Equal(t, "detail", m.ViewMode)
	assert.Equal(t, "_.spec", m.Path)
	require.Len(t, m.DetailDrillStack, 1)
}

func TestDetailView_RawTogglePreservesSelectedTarget(t *testing.T) {
	data, schema := sampleRecursiveResource()

	m := InitialModel(data)
	m.Root = data
	m.Node = data
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.WinWidth = 90
	m.WinHeight = 22
	m.DisplaySchema = schema
	m.updateViewMode(data)
	m.applyLayout(true)

	// Move to target 2 (steps[0]).
	_, res, _ := m.handleDetailViewKey("j")
	m = *res.(*Model)
	_, res, _ = m.handleDetailViewKey("j")
	m = *res.(*Model)
	require.Equal(t, 2, m.DetailViewState.SelectedTarget)

	// Toggle raw view and back.
	menuActionToggleView(&m)
	require.True(t, m.ShowRawView)
	require.Equal(t, "", m.ViewMode)

	menuActionToggleView(&m)
	require.False(t, m.ShowRawView)
	require.Equal(t, "detail", m.ViewMode)
	require.NotNil(t, m.DetailViewState)
	assert.Equal(t, 2, m.DetailViewState.SelectedTarget)
}

func TestDetailView_FunctionModeCopyAndBuildSnapshotFooter(t *testing.T) {
	captured := withCapturedClipboard(t)
	data, schema := sampleRecursiveResource()

	m := InitialModel(data)
	m.Root = data
	m.Node = data
	m.NoColor = true
	m.KeyMode = KeyModeFunction
	m.WinWidth = 120
	m.WinHeight = 24
	m.DisplaySchema = schema
	m.updateViewMode(data)
	m.applyLayout(true)

	// buildViewSnapshot advertises copy bindings in detail view.
	snap := m.buildViewSnapshot()
	assert.Contains(t, snap.Footer, "copy")

	// F5 copies the selected target path through handleMenuKey.
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyF5})
	m = *updated.(*Model)
	assert.Equal(t, "_.spec", *captured)

	// Shift+F5 (or direct copy_value menu action) copies the selected target JSON value.
	menuActionCopyValue(&m)
	var copiedMap map[string]any
	require.NoError(t, json.Unmarshal([]byte(*captured), &copiedMap))
	assert.Equal(t, "solution-spec", copiedMap["name"])
}

func TestDetailView_SchemaRefAndCombinatorPathsResolveInRoot(t *testing.T) {
	captured := withCapturedClipboard(t)
	doc := map[string]any{
		"name": "auth-provider",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"auth": map[string]any{"$ref": "#/$defs/AuthConfig"},
			},
			"allOf": []any{
				map[string]any{
					"properties": map[string]any{
						"retries": map[string]any{"type": "integer", "description": "Retry attempts"},
					},
				},
			},
			"oneOf": []any{
				map[string]any{"type": "null"},
				map[string]any{
					"properties": map[string]any{
						"endpoint": map[string]any{"type": "string", "description": "Remote URL"},
					},
				},
			},
			"$defs": map[string]any{
				"AuthConfig": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"token": map[string]any{"type": "string", "description": "API token"},
					},
				},
			},
		},
	}
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Title: "Inputs", Fields: []string{"inputSchema"}, Layout: DisplayLayoutSchema},
			},
		},
	}

	m := InitialModel(doc)
	m.Root = doc
	m.Node = doc
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.WinWidth = 90
	m.WinHeight = 24
	m.DisplaySchema = schema
	m.updateViewMode(doc)
	m.applyLayout(true)

	require.NotNil(t, m.DetailViewState)
	require.GreaterOrEqual(t, len(m.DetailViewState.Targets), 4)

	// Every target's RelPath must resolve cleanly against doc via navigator.Resolve.
	for _, target := range m.DetailViewState.Targets {
		fullPath := appendDetailRelPath("", target.RelPath)
		resolved, err := navigator.Resolve(doc, fullPath)
		require.NoError(t, err, "target %q path %q must resolve in root", target.Label, fullPath)
		assert.Equal(t, target.Node, resolved, "target %q node must match root value at %q", target.Label, fullPath)
	}

	// Copy and drill into $ref target "auth", then sub-drill into its "properties" child and back.
	authIdx := -1
	for i, target := range m.DetailViewState.Targets {
		if target.Label == "auth" {
			authIdx = i
			break
		}
	}
	require.GreaterOrEqual(t, authIdx, 0)
	m.DetailViewState.SelectedTarget = authIdx
	_, res, _ := m.handleDetailViewKey("y")
	m = *res.(*Model)
	assert.Contains(t, *captured, `["$defs"].AuthConfig`)

	_, res, _ = m.handleDetailViewKey("enter")
	m = *res.(*Model)
	assert.Equal(t, "", m.ViewMode)
	assert.Equal(t, `_.inputSchema["$defs"].AuthConfig`, m.Path)

	// Sub-drill into "properties" inside the generic table and navigate back cleanly.
	propsPath := buildPathWithKey(m.Path, "properties")
	propsNode, err := navigator.Resolve(m.navRoot(), propsPath)
	require.NoError(t, err)
	m = *m.NavigateTo(propsNode, propsPath)
	assert.Equal(t, `_.inputSchema["$defs"].AuthConfig.properties`, m.Path)

	back1, _ := m.navigateBack()
	m = *back1.(*Model)
	assert.Equal(t, `_.inputSchema["$defs"].AuthConfig`, m.Path)

	back2, _ := m.navigateBack()
	m = *back2.(*Model)
	assert.Equal(t, "detail", m.ViewMode)
	assert.Equal(t, "", m.Path)
}

func TestDetailView_StepTargetScrollsSmoothlyAcrossNonTargetSections(t *testing.T) {
	leading := make([]string, 10)
	for i := range leading {
		leading[i] = "leading prose line"
	}
	middle := make([]string, 10)
	for i := range middle {
		middle[i] = "middle prose line"
	}
	trailing := make([]string, 10)
	for i := range trailing {
		trailing[i] = "trailing prose line"
	}

	obj := map[string]any{
		"name":     "long-card",
		"lead":     strings.Join(leading, "\n"),
		"first":    map[string]any{"a": 1},
		"mid":      strings.Join(middle, "\n"),
		"second":   map[string]any{"b": 2},
		"trailing": strings.Join(trailing, "\n"),
	}
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Title: "Intro", Fields: []string{"lead"}, Layout: DisplayLayoutParagraph},
				{Title: "First", Fields: []string{"first"}, Layout: DisplayLayoutTable},
				{Title: "Middle", Fields: []string{"mid"}, Layout: DisplayLayoutParagraph},
				{Title: "Second", Fields: []string{"second"}, Layout: DisplayLayoutTable},
				{Title: "Footer", Fields: []string{"trailing"}, Layout: DisplayLayoutParagraph},
			},
		},
	}

	dv := buildDetailViewModel(obj, schema, 80, 10) // visibleHeight = 8
	require.NotNil(t, dv)
	require.Len(t, dv.Targets, 2)
	require.GreaterOrEqual(t, dv.Targets[0].LineStart, 8, "target 0 should start below initial viewport")

	// First 'j' scrolls ScrollTop down by 1 without skipping target 0 to target 1.
	dv.stepTarget(1)
	assert.Equal(t, 0, dv.SelectedTarget, "must not skip unseen target 0")
	assert.Equal(t, 1, dv.ScrollTop)

	// Scroll to bottom into trailing content past target 1, then press 'k':
	// must scroll up smoothly rather than teleporting to target 0.
	dv.SelectedTarget = 1
	dv.ScrollTop = dv.MaxScroll()
	require.Less(t, dv.Targets[1].LineEnd, dv.ScrollTop)

	prevScroll := dv.ScrollTop
	dv.stepTarget(-1)
	assert.Equal(t, 1, dv.SelectedTarget, "must not teleport past trailing content")
	assert.Equal(t, prevScroll-1, dv.ScrollTop)
}

func TestDetailView_LiveUpdatePrunesStackWhenDrilledChildRemoved(t *testing.T) {
	t.Run("child removed while in generic table fallback restores parent detail view", func(t *testing.T) {
		data, schema := sampleRecursiveResource()
		m := InitialModel(data)
		m.Root = data
		m.Node = data
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 90
		m.WinHeight = 22
		m.DisplaySchema = schema
		m.updateViewMode(data)
		m.applyLayout(true)

		// Drill into _.spec (detail) -> _.spec.labels (generic table).
		_, res, _ := m.handleDetailViewKey("enter")
		m = *res.(*Model)
		_, res, _ = m.handleDetailViewKey("j")
		m = *res.(*Model)
		_, res, _ = m.handleDetailViewKey("j")
		m = *res.(*Model)
		_, res, _ = m.handleDetailViewKey("enter")
		m = *res.(*Model)
		require.Equal(t, "", m.ViewMode)
		require.Equal(t, "_.spec.labels", m.Path)
		require.Len(t, m.DetailDrillStack, 2)

		// Live update drops _.spec.labels; parent _.spec survives.
		updated := map[string]any{
			"name": "deploy-solution",
			"spec": map[string]any{
				"name":    "solution-spec",
				"summary": "Updated spec without labels",
				"workflow": map[string]any{
					"name": "release-workflow",
				},
			},
		}
		m.applyLiveRootUpdate(updated)

		assert.Equal(t, "detail", m.ViewMode)
		assert.Equal(t, "_.spec", m.Path)
		require.Len(t, m.DetailDrillStack, 1)
		require.NotNil(t, m.DetailViewState)
		assert.Equal(t, "solution-spec", m.DetailViewState.TitleText)
	})

	t.Run("child removed while in nested detail card restores parent detail view and stack", func(t *testing.T) {
		data, schema := sampleRecursiveResource()
		m := InitialModel(data)
		m.Root = data
		m.Node = data
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 90
		m.WinHeight = 22
		m.DisplaySchema = schema
		m.updateViewMode(data)
		m.applyLayout(true)

		// Drill into _.spec (detail) -> _.spec.workflow (detail).
		_, res, _ := m.handleDetailViewKey("enter")
		m = *res.(*Model)
		_, res, _ = m.handleDetailViewKey("enter")
		m = *res.(*Model)
		require.Equal(t, "detail", m.ViewMode)
		require.Equal(t, "_.spec.workflow", m.Path)
		require.Len(t, m.DetailDrillStack, 2)

		// Live update drops _.spec.workflow; _.spec survives.
		updated := map[string]any{
			"name": "deploy-solution",
			"spec": map[string]any{
				"name":    "solution-spec",
				"summary": "Updated spec without workflow",
				"labels":  map[string]any{"env": "prod"},
			},
		}
		m.applyLiveRootUpdate(updated)

		assert.Equal(t, "detail", m.ViewMode)
		assert.Equal(t, "_.spec", m.Path)
		require.Len(t, m.DetailDrillStack, 1)

		// Subsequent Esc cleanly returns from _.spec to root detail view.
		_, res, _ = m.handleDetailViewKey("esc")
		m = *res.(*Model)
		assert.Equal(t, "detail", m.ViewMode)
		assert.Equal(t, "", m.Path)
		assert.Empty(t, m.DetailDrillStack)
	})

	t.Run("live update while viewing nested list refreshes parent detail and restores when list removed", func(t *testing.T) {
		schema := &DisplaySchema{
			List: &ListDisplayConfig{TitleField: "name"},
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Summary", Fields: []string{"summary"}, Layout: DisplayLayoutParagraph},
					{Title: "Workloads", Fields: []string{"items"}, Layout: DisplayLayoutTable},
				},
			},
		}
		initial := map[string]any{
			"name":    "root-app",
			"summary": "initial summary",
			"items": []any{
				map[string]any{"name": "svc-a"},
				map[string]any{"name": "svc-b"},
			},
		}

		m := InitialModel(initial)
		m.Root = initial
		m.Node = initial
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 90
		m.WinHeight = 22
		m.DisplaySchema = schema
		m.ViewMode = "detail"
		m.updateViewMode(initial)
		m.applyLayout(true)

		// Push a detail->list drill frame into _.items.
		m.DetailDrillStack = append(m.DetailDrillStack, detailDrillFrame{
			ParentNode:     initial,
			ParentPath:     "",
			ParentViewMode: "detail",
			ChildPath:      "_.items",
			SelectedTarget: 0,
		})
		m = *m.NavigateTo(initial["items"], "_.items")
		require.Equal(t, "list", m.ViewMode)
		require.Equal(t, "_.items", m.Path)

		// Live update modifies parent summary while user stays on _.items list.
		updated := map[string]any{
			"name":    "root-app",
			"summary": "fresh live summary",
			"items": []any{
				map[string]any{"name": "svc-a"},
			},
		}
		m.applyLiveRootUpdate(updated)
		require.Equal(t, "list", m.ViewMode)

		// Navigating back resolves the fresh parent summary from m.navRoot().
		backRes, _ := m.navigateBack()
		backModel := backRes.(*Model)
		require.Equal(t, "detail", backModel.ViewMode)
		assert.Contains(t, backModel.DetailViewState.Render(90, 20, true), "fresh live summary")

		// Now drill into _.items again and remove _.items completely via live update.
		m.DetailDrillStack = append(m.DetailDrillStack, detailDrillFrame{
			ParentNode:     updated,
			ParentPath:     "",
			ParentViewMode: "detail",
			ChildPath:      "_.items",
			SelectedTarget: 0,
		})
		m = *m.NavigateTo(updated["items"], "_.items")
		require.Equal(t, "list", m.ViewMode)

		removedList := map[string]any{
			"name":    "root-app",
			"summary": "after list removal",
		}
		m.applyLiveRootUpdate(removedList)
		assert.Equal(t, "detail", m.ViewMode)
		assert.Empty(t, normalizePathForModel(m.Path))
		assert.Empty(t, m.DetailDrillStack)
		assert.Contains(t, m.DetailViewState.Render(90, 20, true), "after list removal")
	})

	t.Run("drilled child losing schema fields during live update falls back to generic view", func(t *testing.T) {
		data, schema := sampleRecursiveResource()
		m := InitialModel(data)
		m.Root = data
		m.Node = data
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 90
		m.WinHeight = 22
		m.DisplaySchema = schema
		m.updateViewMode(data)
		m.applyLayout(true)

		// Drill into _.spec (matches schema -> detail mode).
		_, res, _ := m.handleDetailViewKey("enter")
		m = *res.(*Model)
		require.Equal(t, "detail", m.ViewMode)
		require.Equal(t, "_.spec", m.Path)

		// Live update keeps _.spec at the same path but removes all schema-referenced fields.
		updated := map[string]any{
			"name": "deploy-solution",
			"spec": map[string]any{
				"rawOnly": "plain-value",
			},
		}
		m.applyLiveRootUpdate(updated)
		assert.Equal(t, "", m.ViewMode, "drilled child without schema fields must fall back to generic table view")
		assert.Nil(t, m.DetailViewState)
		assert.Equal(t, "_.spec", m.Path)
	})
}

func TestDetailView_StepTargetMonotonicOnTallTarget(t *testing.T) {
	longDesc := strings.Repeat("detailed property description line\n", 25)
	doc := map[string]any{
		"name": "tall-schema",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"first": map[string]any{"type": "string", "description": "short"},
				"tall":  map[string]any{"type": "string", "description": longDesc},
			},
		},
	}
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Title: "Inputs", Fields: []string{"inputSchema"}, Layout: DisplayLayoutSchema},
			},
		},
	}

	dv := buildDetailViewModel(doc, schema, 80, 10) // visibleHeight = 8
	require.NotNil(t, dv)
	require.Len(t, dv.Targets, 2)
	require.Greater(t, dv.Targets[1].LineEnd-dv.Targets[1].LineStart, 10)

	prevScroll := dv.ScrollTop
	for range 20 {
		dv.stepTarget(1)
		assert.GreaterOrEqual(t, dv.ScrollTop, prevScroll, "downward stepping must remain monotonic")
		prevScroll = dv.ScrollTop
	}
	assert.Equal(t, 1, dv.SelectedTarget)
}

func TestDetailView_SerializedSchemaSuppressesUnresolvableTargets(t *testing.T) {
	serialized := `{"type":"object","properties":{"url":{"type":"string","description":"Endpoint"}}}`
	doc := map[string]any{
		"name":        "serialized-provider",
		"inputSchema": serialized,
	}
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Title: "Inputs", Fields: []string{"inputSchema"}, Layout: DisplayLayoutSchema},
			},
		},
	}

	dv := buildDetailViewModel(doc, schema, 80, 20)
	require.NotNil(t, dv)
	rendered := dv.Render(80, 20, true)
	assert.Contains(t, rendered, "url <string>")
	assert.Empty(t, dv.Targets, "serialized string schema must not emit unresolvable targets")
}

func TestDetailView_SchemaUnionMergeAndRefSiblingPathsResolve(t *testing.T) {
	doc := map[string]any{
		"name": "union-and-sibling",
		"inputSchema": map[string]any{
			"type": "object",
			"oneOf": []any{
				map[string]any{
					"properties": map[string]any{
						"cfg": map[string]any{
							"type":     "object",
							"required": []any{"x", "a"},
							"properties": map[string]any{
								"x": map[string]any{"type": "string"},
								"a": map[string]any{"type": "string"},
								"nested": map[string]any{
									"type": "object",
									"properties": map[string]any{
										"left": map[string]any{"type": "string"},
									},
								},
							},
						},
					},
				},
				map[string]any{
					"properties": map[string]any{
						"cfg": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"x": map[string]any{"type": "integer"},
								"b": map[string]any{"type": "integer"},
								"nested": map[string]any{
									"type": "object",
									"properties": map[string]any{
										"right": map[string]any{"type": "boolean"},
									},
								},
							},
						},
					},
				},
			},
			"properties": map[string]any{
				`quote"key`: map[string]any{"type": "string"},
				`bracket]k`: map[string]any{"type": "string"},
				"extended": map[string]any{
					"$ref": "#/$defs/Base",
					"properties": map[string]any{
						"localOnly": map[string]any{"type": "boolean"},
					},
				},
			},
			"$defs": map[string]any{
				"Base": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"shared": map[string]any{"type": "string"},
					},
				},
			},
		},
	}
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Title: "Inputs", Fields: []string{"inputSchema"}, Layout: DisplayLayoutSchema},
			},
		},
	}

	dv := buildDetailViewModel(doc, schema, 90, 30)
	require.NotNil(t, dv)

	byLabel := make(map[string]detailNavTarget, len(dv.Targets))
	for _, target := range dv.Targets {
		byLabel[target.Label] = target
		fullPath := appendDetailRelPath("", target.RelPath)
		resolved, err := navigator.Resolve(doc, fullPath)
		require.NoError(t, err, "target %q path %q must resolve in root", target.Label, fullPath)
		assert.Equal(t, target.Node, resolved, "target %q value must match resolved node", target.Label)
	}

	assert.Contains(t, byLabel, "a")
	assert.Contains(t, byLabel, "b")
	assert.Contains(t, byLabel, "x")
	assert.Contains(t, byLabel, "left")
	assert.Contains(t, byLabel, "right")
	assert.Contains(t, byLabel, `quote"key`)
	assert.Contains(t, byLabel, `bracket]k`)
	assert.Contains(t, byLabel, "localOnly")
	assert.Contains(t, byLabel, "shared")
	assert.Equal(t, "inputSchema.oneOf[1].properties.cfg.properties.b", byLabel["b"].RelPath)
	assert.Equal(t, "inputSchema.oneOf[1].properties.cfg.properties.nested.properties.right", byLabel["right"].RelPath)
	assert.Equal(t, "inputSchema.properties.extended.properties.localOnly", byLabel["localOnly"].RelPath)
	assert.Equal(t, `inputSchema["$defs"].Base.properties.shared`, byLabel["shared"].RelPath)

	// Union-merged nested child preserves union type (string | integer) and intersects required (false).
	rendered := dv.Render(90, 30, true)
	assert.Contains(t, rendered, "x <string | integer>")
	assert.NotContains(t, rendered, "x <string | integer> *")
	assert.NotContains(t, rendered, "a <string> *")
}

func TestDetailView_SchemaTargets_DistinguishesDottedKeyFromNestedPathInMergedBranches(t *testing.T) {
	doc := map[string]any{
		"name": "merged-dotted-vs-nested",
		"inputSchema": map[string]any{
			"oneOf": []any{
				map[string]any{
					"properties": map[string]any{
						"cfg": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"a.b": map[string]any{
									"type":        "string",
									"description": "literal dotted property",
								},
							},
						},
					},
				},
				map[string]any{
					"properties": map[string]any{
						"cfg": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"a": map[string]any{
									"type": "object",
									"properties": map[string]any{
										"b": map[string]any{
											"type":        "integer",
											"description": "nested property",
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}
	schema := &DisplaySchema{
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Title: "Inputs", Fields: []string{"inputSchema"}, Layout: DisplayLayoutSchema},
			},
		},
	}

	dv := buildDetailViewModel(doc, schema, 90, 30)
	require.NotNil(t, dv)

	byLabel := make(map[string]detailNavTarget, len(dv.Targets))
	for _, target := range dv.Targets {
		byLabel[target.Label] = target
		fullPath := appendDetailRelPath("", target.RelPath)
		resolved, err := navigator.Resolve(doc, fullPath)
		require.NoError(t, err, "target %q path %q must resolve in root", target.Label, fullPath)
		assert.Equal(t, target.Node, resolved, "target %q value must match resolved node", target.Label)
	}

	require.Contains(t, byLabel, "a.b")
	require.Contains(t, byLabel, "b")
	assert.Equal(t, `inputSchema.oneOf[0].properties.cfg.properties["a.b"]`, byLabel["a.b"].RelPath)
	assert.Equal(t, "inputSchema.oneOf[1].properties.cfg.properties.a.properties.b", byLabel["b"].RelPath)

	dottedNode, ok := byLabel["a.b"].Node.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "literal dotted property", dottedNode["description"])

	nestedNode, ok := byLabel["b"].Node.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "nested property", nestedNode["description"])
}

func TestSchemaDocRefSiblingRequiredPreserved(t *testing.T) {
	t.Run("object ref applies direct and local allOf sibling required and preserves dataPath", func(t *testing.T) {
		schema := map[string]any{
			"type": "object",
			"$defs": map[string]any{
				"Base": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name":  map[string]any{"type": "string"},
						"title": map[string]any{"type": "string"},
						"note":  map[string]any{"type": "string"},
					},
				},
			},
			"properties": map[string]any{
				"item": map[string]any{
					"$ref":     "#/$defs/Base",
					"required": []any{"name"},
					"allOf": []any{
						map[string]any{
							"required": []any{"title"},
						},
					},
				},
			},
		}

		fields := ExtractSchemaDocFields(schema, 4, nil)
		require.Len(t, fields, 1)
		item := fields[0]
		assert.Equal(t, "item", item.Name)
		require.Len(t, item.Children, 3)

		byName := make(map[string]SchemaDocField, len(item.Children))
		for _, c := range item.Children {
			byName[c.Name] = c
		}
		assert.True(t, byName["name"].Required, "direct sibling required constraint must mark referenced object property required")
		assert.True(t, byName["title"].Required, "local allOf required constraint must mark referenced object property required")
		assert.False(t, byName["note"].Required)
		assert.Equal(t, `["$defs"].Base.properties.name`, byName["name"].dataPath)
		assert.Equal(t, `["$defs"].Base.properties.title`, byName["title"].dataPath)
		assert.Equal(t, `["$defs"].Base.properties.note`, byName["note"].dataPath)
	})

	t.Run("map ref does not apply sibling required to flattened additionalProperties fields", func(t *testing.T) {
		schema := map[string]any{
			"type": "object",
			"$defs": map[string]any{
				"EntryMap": map[string]any{
					"type": "object",
					"additionalProperties": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name":  map[string]any{"type": "string"},
							"value": map[string]any{"type": "string"},
						},
					},
				},
			},
			"properties": map[string]any{
				"entries": map[string]any{
					"$ref":     "#/$defs/EntryMap",
					"required": []any{"name"},
					"allOf": []any{
						map[string]any{
							"required": []any{"value"},
						},
					},
				},
			},
		}

		fields := ExtractSchemaDocFields(schema, 4, nil)
		require.Len(t, fields, 1)
		entries := fields[0]
		assert.Equal(t, "entries", entries.Name)
		require.Len(t, entries.Children, 2)

		byName := make(map[string]SchemaDocField, len(entries.Children))
		for _, c := range entries.Children {
			byName[c.Name] = c
		}
		assert.False(t, byName["name"].Required, "sibling required on map ref must not mark nested additionalProperties field required")
		assert.False(t, byName["value"].Required, "local allOf required on map ref must not mark nested additionalProperties field required")
		assert.Equal(t, `["$defs"].EntryMap.additionalProperties.properties.name`, byName["name"].dataPath)
	})

	t.Run("array ref does not apply sibling required to flattened items fields", func(t *testing.T) {
		schema := map[string]any{
			"type": "object",
			"$defs": map[string]any{
				"EntryList": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name":  map[string]any{"type": "string"},
							"value": map[string]any{"type": "string"},
						},
					},
				},
			},
			"properties": map[string]any{
				"entries": map[string]any{
					"$ref":     "#/$defs/EntryList",
					"required": []any{"name"},
					"allOf": []any{
						map[string]any{
							"required": []any{"value"},
						},
					},
				},
			},
		}

		fields := ExtractSchemaDocFields(schema, 4, nil)
		require.Len(t, fields, 1)
		entries := fields[0]
		assert.Equal(t, "entries", entries.Name)
		require.Len(t, entries.Children, 2)

		byName := make(map[string]SchemaDocField, len(entries.Children))
		for _, c := range entries.Children {
			byName[c.Name] = c
		}
		assert.False(t, byName["name"].Required, "sibling required on array ref must not mark nested items field required")
		assert.False(t, byName["value"].Required, "local allOf required on array ref must not mark nested items field required")
		assert.Equal(t, `["$defs"].EntryList.items.properties.name`, byName["name"].dataPath)
	})

	t.Run("sibling properties merge preserves ref required, local required, ordering, and dataPaths", func(t *testing.T) {
		schema := map[string]any{
			"type": "object",
			"$defs": map[string]any{
				"Base": map[string]any{
					"type":     "object",
					"required": []any{"kind"},
					"properties": map[string]any{
						"alpha": map[string]any{"type": "string"},
						"kind":  map[string]any{"type": "string"},
					},
				},
			},
			"properties": map[string]any{
				"item": map[string]any{
					"$ref":     "#/$defs/Base",
					"required": []any{"alpha"},
					"properties": map[string]any{
						"kind":  map[string]any{"type": "string", "description": "refined locally"},
						"zebra": map[string]any{"type": "string"},
					},
				},
			},
		}

		fields := ExtractSchemaDocFields(schema, 4, nil)
		require.Len(t, fields, 1)
		item := fields[0]
		require.Len(t, item.Children, 3)

		assert.Equal(t, []string{"alpha", "kind", "zebra"}, []string{
			item.Children[0].Name,
			item.Children[1].Name,
			item.Children[2].Name,
		})
		assert.True(t, item.Children[0].Required)
		assert.Equal(t, `["$defs"].Base.properties.alpha`, item.Children[0].dataPath)
		assert.True(t, item.Children[1].Required, "ref required must apply to locally refined sibling property")
		assert.Equal(t, "properties.item.properties.kind", item.Children[1].dataPath)
		assert.False(t, item.Children[2].Required)
		assert.Equal(t, "properties.item.properties.zebra", item.Children[2].dataPath)
	})

	t.Run("nullable combinator ref wrapping array items does not leak sibling required", func(t *testing.T) {
		schema := map[string]any{
			"type": "object",
			"$defs": map[string]any{
				"NullableEntryList": map[string]any{
					"anyOf": []any{
						map[string]any{"type": "null"},
						map[string]any{
							"type": "array",
							"items": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"name": map[string]any{"type": "string"},
								},
							},
						},
					},
				},
			},
			"properties": map[string]any{
				"entries": map[string]any{
					"$ref":     "#/$defs/NullableEntryList",
					"required": []any{"name"},
				},
			},
		}

		fields := ExtractSchemaDocFields(schema, 4, nil)
		require.Len(t, fields, 1)
		entries := fields[0]
		require.Len(t, entries.Children, 1)
		assert.Equal(t, "name", entries.Children[0].Name)
		assert.False(t, entries.Children[0].Required)
		assert.Equal(t, `["$defs"].NullableEntryList.anyOf[1].items.properties.name`, entries.Children[0].dataPath)
	})

	t.Run("referenced object property wins over colliding sibling additionalProperties field", func(t *testing.T) {
		schema := map[string]any{
			"type": "object",
			"$defs": map[string]any{
				"Base": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{"type": "string"},
					},
				},
			},
			"properties": map[string]any{
				"item": map[string]any{
					"$ref":     "#/$defs/Base",
					"required": []any{"name"},
					"additionalProperties": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"nested": map[string]any{"type": "string"},
								},
							},
							"extra": map[string]any{"type": "string"},
						},
					},
				},
			},
		}

		fields := ExtractSchemaDocFields(schema, 4, nil)
		require.Len(t, fields, 1)
		item := fields[0]
		require.Len(t, item.Children, 2)

		assert.Equal(t, "name", item.Children[0].Name)
		assert.Equal(t, "string", item.Children[0].Type)
		assert.True(t, item.Children[0].Required, "direct referenced property must keep sibling required flag")
		assert.Equal(t, `["$defs"].Base.properties.name`, item.Children[0].dataPath)
		assert.Empty(t, item.Children[0].Children, "colliding flattened additionalProperties child must not graft nested children onto direct property")

		assert.Equal(t, "extra", item.Children[1].Name)
		assert.False(t, item.Children[1].Required)
		assert.Equal(t, "properties.item.additionalProperties.properties.extra", item.Children[1].dataPath)
	})
}

func TestDetailView_NestedMapChildDrillBreadcrumbsCopyAndSplitPreview(t *testing.T) {
	t.Run("single-field nested map drills into composite children with special keys, breadcrumbs, Esc back, and y/Y copy", func(t *testing.T) {
		captured := withCapturedClipboard(t)
		doc := map[string]any{
			"name": "fetch-user",
			"value": map[string]any{
				"status": 200,
				"headers": map[string]any{
					"content-type": "application/json",
					"x-request-id": "req-42",
				},
				"special-key": map[string]any{
					"enabled": true,
					"retries": 3,
				},
				"items": []any{"alpha", "beta"},
			},
		}
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{
						Title:       "Value",
						Fields:      []string{"value"},
						Layout:      DisplayLayoutTable,
						ColumnOrder: []string{"status", "headers", "special-key", "items"},
					},
				},
			},
		}

		m := InitialModel(doc)
		m.Root = doc
		m.Node = doc
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 90
		m.WinHeight = 20
		m.DisplaySchema = schema
		m.updateViewMode(doc)
		m.applyLayout(true)

		require.Equal(t, "detail", m.ViewMode)
		require.NotNil(t, m.DetailViewState)
		dv := m.DetailViewState

		// Scalar "status" is excluded; drillable children follow ColumnOrder.
		require.Len(t, dv.Targets, 3)
		assert.Equal(t, "value.headers", dv.Targets[0].RelPath)
		assert.Equal(t, `value["special-key"]`, dv.Targets[1].RelPath)
		assert.Equal(t, "value.items", dv.Targets[2].RelPath)

		// Every target RelPath must resolve to the exact child value via navigator.Resolve.
		for _, target := range dv.Targets {
			fullPath := appendDetailRelPath("", target.RelPath)
			resolved, err := navigator.Resolve(doc, fullPath)
			require.NoError(t, err, "target %q path %q must resolve", target.Label, fullPath)
			assert.Equal(t, target.Node, resolved)
		}

		// Target 0 ("headers"): Enter drills into _.value.headers with breadcrumb, Esc pops back.
		_, res, _ := m.handleDetailViewKey("enter")
		m = *res.(*Model)
		assert.Equal(t, "", m.ViewMode)
		assert.Equal(t, "_.value.headers", m.Path)
		require.Len(t, m.DetailDrillStack, 1)

		hdrState := panelLayoutStateFromModel(&m, PanelLayoutModelOptions{})
		assert.True(t, strings.HasPrefix(hdrState.PathLabel, "_.value.headers"), "got breadcrumb %q", hdrState.PathLabel)

		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		m = *updated.(*Model)
		require.Equal(t, "detail", m.ViewMode)
		assert.Equal(t, "", m.Path)
		assert.Equal(t, 0, m.DetailViewState.SelectedTarget)
		assert.Empty(t, m.DetailDrillStack)

		// Target 1 ("special-key"): y copies CLI-safe bracket path, Y copies JSON, Enter drills and Esc returns.
		_, res, _ = m.handleDetailViewKey("j")
		m = *res.(*Model)
		require.Equal(t, 1, m.DetailViewState.SelectedTarget)

		_, res, _ = m.handleDetailViewKey("y")
		m = *res.(*Model)
		assert.Contains(t, *captured, `_.value["special-key"]`)

		_, res, _ = m.handleDetailViewKey("Y")
		m = *res.(*Model)
		var copied map[string]any
		require.NoError(t, json.Unmarshal([]byte(*captured), &copied))
		assert.Equal(t, true, copied["enabled"])
		assert.Equal(t, float64(3), copied["retries"])

		_, res, _ = m.handleDetailViewKey("enter")
		m = *res.(*Model)
		assert.Equal(t, "", m.ViewMode)
		assert.Equal(t, `_.value["special-key"]`, m.Path)

		updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		m = *updated.(*Model)
		require.Equal(t, "detail", m.ViewMode)
		assert.Equal(t, 1, m.DetailViewState.SelectedTarget)

		// Target 2 ("items"): Enter drills into slice child _.value.items and Esc returns.
		_, res, _ = m.handleDetailViewKey("j")
		m = *res.(*Model)
		_, res, _ = m.handleDetailViewKey("enter")
		m = *res.(*Model)
		assert.Equal(t, "", m.ViewMode)
		assert.Equal(t, "_.value.items", m.Path)

		updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		m = *updated.(*Model)
		require.Equal(t, "detail", m.ViewMode)
		assert.Equal(t, 2, m.DetailViewState.SelectedTarget)
	})

	t.Run("single-field scalar-only map exposes map itself as one selectable target", func(t *testing.T) {
		captured := withCapturedClipboard(t)
		doc := map[string]any{
			"name": "db-action",
			"inputs": map[string]any{
				"engine":  "postgres",
				"version": "16",
			},
		}
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Inputs", Fields: []string{"inputs"}, Layout: DisplayLayoutTable},
				},
			},
		}

		m := InitialModel(doc)
		m.Root = doc
		m.Node = doc
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 80
		m.WinHeight = 16
		m.DisplaySchema = schema
		m.updateViewMode(doc)
		m.applyLayout(true)

		require.NotNil(t, m.DetailViewState)
		require.Len(t, m.DetailViewState.Targets, 1)
		assert.Equal(t, "inputs", m.DetailViewState.Targets[0].RelPath)

		rendered := m.DetailViewState.Render(80, 14, true)
		assert.Contains(t, rendered, "▸ engine   postgres")
		assert.Contains(t, rendered, "version  16")
		assert.NotContains(t, rendered, "\n  inputs\n")

		_, res, _ := m.handleDetailViewKey("y")
		m = *res.(*Model)
		assert.Equal(t, "_.inputs", *captured)

		_, res, _ = m.handleDetailViewKey("enter")
		m = *res.(*Model)
		assert.Equal(t, "", m.ViewMode)
		assert.Equal(t, "_.inputs", m.Path)
	})

	t.Run("bracket-quoted map field and bracket-quoted child key resolve cleanly", func(t *testing.T) {
		doc := map[string]any{
			"name": "special-nested",
			"env":  "dev",
			"my-data": map[string]any{
				"special-key": map[string]any{"nested": 1},
				"plain":       "ok",
			},
		}
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Details", Fields: []string{"env", "my-data"}, Layout: DisplayLayoutTable},
				},
			},
		}

		dv := buildDetailViewModel(doc, schema, 80, 20)
		require.NotNil(t, dv)
		require.Len(t, dv.Targets, 2)
		assert.Equal(t, `["my-data"]`, dv.Targets[0].RelPath)
		assert.Equal(t, `["my-data"]["special-key"]`, dv.Targets[1].RelPath)

		for _, target := range dv.Targets {
			fullPath := appendDetailRelPath("", target.RelPath)
			resolved, err := navigator.Resolve(doc, fullPath)
			require.NoError(t, err, "target %q path %q must resolve", target.Label, fullPath)
			assert.Equal(t, target.Node, resolved)
		}
	})

	t.Run("split preview renders nested map rows and truncates above cap", func(t *testing.T) {
		totalKeys := unfocusedCollectionPreviewCap + 12
		manyKeys := make(map[string]any, totalKeys)
		for i := range totalKeys {
			manyKeys[fmt.Sprintf("key_%03d", i)] = i
		}
		items := []any{
			map[string]any{
				"name":   "resolver-output",
				"status": "succeeded",
				"value":  manyKeys,
			},
		}
		schema := &DisplaySchema{
			List: &ListDisplayConfig{
				TitleField: "name",
			},
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Status", Fields: []string{"status"}, Layout: DisplayLayoutInline},
					{Title: "Value", Fields: []string{"value"}, Layout: DisplayLayoutTable},
				},
			},
		}

		// Direct split preview content verifies the exact unfocusedCollectionPreviewCap truncation.
		m := InitialModel(items)
		m.Root = items
		m.Node = items
		m.NoColor = true
		m.DisplaySchema = schema
		_, previewLines, isDetail := m.buildSplitPreviewContent(items[0], "resolver-output", 60, true, nil)
		require.True(t, isDetail)
		joinedPreview := strings.Join(previewLines, "\n")
		assert.Contains(t, joinedPreview, "key_000  0")
		assert.Contains(t, joinedPreview, "... (12 more keys)")
		assert.NotContains(t, joinedPreview, fmt.Sprintf("{%d keys}", totalKeys))

		// Full split-pane snapshot renders the map rows cleanly within width budget.
		snap := RenderModelSnapshot(items, ModelSnapshotConfig{
			Width:   120,
			Height:  28,
			NoColor: true,
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snap, "Value")
		assert.Contains(t, snap, "key_000  0")
		assert.NotContains(t, snap, fmt.Sprintf("{%d keys}", totalKeys))
		for _, ln := range strings.Split(strings.TrimRight(snap, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(ln), 120)
		}
	})
}
