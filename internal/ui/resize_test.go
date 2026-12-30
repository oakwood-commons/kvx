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

func sendResizeAndRender(t *testing.T, m *Model, width, height int) (*Model, string) {
	t.Helper()
	updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	um, ok := updated.(*Model)
	require.True(t, ok, "Update(WindowSizeMsg) must return *Model")
	view := stripANSI(um.View().Content)
	return um, view
}

// assertPanelFrame verifies that a rendered TUI frame fits exact width/height
// bounds and preserves intact top, side, and bottom panel borders.
func assertPanelFrame(t *testing.T, view string, wantW, wantH int) {
	t.Helper()
	lines := strings.Split(view, "\n")
	require.Len(t, lines, wantH, "frame line count must equal window height %d:\n%s", wantH, view)

	for i, ln := range lines {
		w := lipgloss.Width(ln)
		assert.LessOrEqual(t, w, wantW, "line %d exceeds window width %d (got %d): %q", i, wantW, w, ln)
	}

	// Top border must be intact and match window width.
	require.NotEmpty(t, lines)
	assert.True(t, strings.HasPrefix(lines[0], "╭"), "top border must start with ╭: %q", lines[0])
	assert.True(t, strings.HasSuffix(lines[0], "╮"), "top border must end with ╮: %q", lines[0])
	assert.Equal(t, wantW, lipgloss.Width(lines[0]), "top border width must equal %d: %q", wantW, lines[0])

	// Find the matching bottom border of the main data panel and verify every
	// interior data row has intact side borders matching wantW.
	bottomIdx := -1
	for i := 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "╰") && strings.HasSuffix(lines[i], "╯") {
			bottomIdx = i
			assert.Equal(t, wantW, lipgloss.Width(lines[i]), "bottom border width must equal %d: %q", wantW, lines[i])
			break
		}
	}
	require.Greater(t, bottomIdx, 0, "expected intact bottom border ╰...╯ in view:\n%s", view)
	for i := 1; i < bottomIdx; i++ {
		assert.True(t, strings.HasPrefix(lines[i], "│"), "data row %d must start with │: %q", i, lines[i])
		assert.True(t, strings.HasSuffix(lines[i], "│"), "data row %d must end with │: %q", i, lines[i])
		assert.Equal(t, wantW, lipgloss.Width(lines[i]), "data row %d width must equal %d: %q", i, wantW, lines[i])
	}
}

func TestWindowSizeMsg_StandardTableMode(t *testing.T) {
	longVal := "alpha-beta-gamma-delta-epsilon-zeta-eta-theta-iota-kappa-lambda-mu-nu-xi-omicron-pi"
	data := map[string]any{
		"name":        "service-api",
		"description": longVal,
		"status":      "healthy",
	}

	mVal := InitialModel(data)
	m := &mVal
	m.NoColor = true
	m.Root = data
	m.Node = data

	m, wide1 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide1, 140, 40)
	assert.Contains(t, wide1, longVal, "wide table should show full value")
	assert.Contains(t, wide1, "│"+strings.Repeat("─", 138)+"│", "header divider should fill inner width at 140")

	m, narrow := sendResizeAndRender(t, m, 60, 20)
	assertPanelFrame(t, narrow, 60, 20)
	assert.Contains(t, narrow, "│"+strings.Repeat("─", 58)+"│", "header divider should fill inner width at 60")
	assert.NotContains(t, narrow, longVal, "narrow table should truncate long value to fit")

	_, wide2 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide2, 140, 40)
	assert.Contains(t, wide2, longVal, "widening back to 140 must restore untruncated value")
	assert.Contains(t, wide2, "│"+strings.Repeat("─", 138)+"│", "header divider must restore to full width 138")
}

func TestWindowSizeMsg_StandardTableSplitPreviewResize(t *testing.T) {
	items := []any{
		map[string]any{"name": "alpha", "status": "ok", "summary": "first service details"},
		map[string]any{"name": "beta", "status": "warn", "summary": "second service details"},
	}

	mVal := InitialModel(items)
	m := &mVal
	m.NoColor = true
	m.Root = items
	m.Node = items

	// 140x40 activates auto split preview (two side-by-side panels).
	m, wide1 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide1, 140, 40)
	assert.True(t, m.isSplitPreviewActive(), "140 cols should enable auto split preview")
	assert.Equal(t, 2, strings.Count(strings.Split(wide1, "\n")[0], "╭"), "split top border should have two panels")

	// Shrink to 80x24 collapses split preview to single panel.
	m, narrow := sendResizeAndRender(t, m, 80, 24)
	assertPanelFrame(t, narrow, 80, 24)
	assert.False(t, m.isSplitPreviewActive(), "80 cols must collapse split preview")
	assert.Equal(t, 1, strings.Count(strings.Split(narrow, "\n")[0], "╭"), "collapsed top border should have one panel")

	// Widen back to 140x40 restores split preview cleanly.
	m, wide2 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide2, 140, 40)
	assert.True(t, m.isSplitPreviewActive(), "140 cols must re-enable split preview")
	assert.Equal(t, 2, strings.Count(strings.Split(wide2, "\n")[0], "╭"))
}

func TestWindowSizeMsg_ListViewMode(t *testing.T) {
	items := make([]any, 10)
	for i := range items {
		items[i] = map[string]any{
			"name":        fmt.Sprintf("item-%02d", i),
			"description": fmt.Sprintf("Detailed subtitle for item %02d that wraps cleanly when terminal width narrows", i),
			"kind":        "service",
		}
	}
	schema := &DisplaySchema{
		Version:         "v1",
		CollectionTitle: "Services",
		List: &ListDisplayConfig{
			TitleField:       "name",
			SubtitleField:    "description",
			SubtitleMaxLines: 2,
			BadgeFields:      []string{"kind"},
			SplitPreview:     SplitPreviewOff,
		},
	}

	mVal := InitialModel(items)
	m := &mVal
	m.NoColor = true
	m.Root = items
	m.Node = items
	m.DisplaySchema = schema
	m.updateViewMode(items)
	require.NotNil(t, m.ListViewState)

	// Start at 140x40.
	m, wide1 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide1, 140, 40)
	assert.Equal(t, 140, m.ListViewState.Width)
	assert.Contains(t, wide1, "item-00")

	// Shrink to short 60x14 and select last item so ScrollTop advances.
	m.ListViewState.Selected = 9
	m, narrow := sendResizeAndRender(t, m, 60, 14)
	assertPanelFrame(t, narrow, 60, 14)
	assert.Equal(t, 60, m.ListViewState.Width)
	assert.Greater(t, m.ListViewState.ScrollTop, 0, "short viewport must scroll down to keep item-09 visible")
	assert.Contains(t, narrow, "item-09")

	// Widen & grow back to 140x40: ScrollTop must pull back so top items reappear.
	m, wide2 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide2, 140, 40)
	assert.Equal(t, 140, m.ListViewState.Width)
	assert.Equal(t, 0, m.ListViewState.ScrollTop, "growing viewport tall enough for all items must reset ScrollTop to 0")
	assert.Contains(t, wide2, "item-00")
	assert.Contains(t, wide2, "item-09")
}

func TestWindowSizeMsg_DetailViewMode(t *testing.T) {
	longParagraph := "This is a comprehensive paragraph describing a production service deployment across multiple availability zones with automated health checks and graceful failover."
	obj := map[string]any{
		"name":        "gateway-service",
		"summary":     longParagraph,
		"environment": "production",
		"tags":        []any{"edge", "http", "tls", "observability", "autoscaling"},
		"endpoints": []any{
			map[string]any{"host": "api.example.com", "port": 443, "protocol": "https"},
			map[string]any{"host": "metrics.example.com", "port": 9090, "protocol": "http"},
		},
	}
	schema := &DisplaySchema{
		Version: "v1",
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Title: "Summary", Fields: []string{"summary"}, Layout: DisplayLayoutParagraph},
				{Title: "Tags", Fields: []string{"tags"}, Layout: DisplayLayoutTags},
				{Title: "Endpoints", Fields: []string{"endpoints"}, Layout: DisplayLayoutTable},
			},
		},
	}

	mVal := InitialModel(obj)
	m := &mVal
	m.NoColor = true
	m.Root = obj
	m.Node = obj
	m.DisplaySchema = schema
	m.updateViewMode(obj)
	require.NotNil(t, m.DetailViewState)

	m, wide1 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide1, 140, 40)
	assert.Equal(t, 140, m.DetailViewState.Width)
	wideMaxScroll := m.DetailViewState.MaxScroll()

	// Shrink to narrow 50x18: sections must re-wrap immediately upon WindowSizeMsg.
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 50, Height: 18})
	m = updated.(*Model)
	assert.Equal(t, 50, m.DetailViewState.Width)
	assert.Equal(t, 46, m.DetailViewState.renderedWidth, "WindowSizeMsg must rebuild DetailViewModel sections at new contentWidth")
	assert.Greater(t, m.DetailViewState.MaxScroll(), wideMaxScroll, "narrower detail view must recompute taller scroll range immediately")
	narrow := stripANSI(m.View().Content)
	assertPanelFrame(t, narrow, 50, 18)

	// Widen back to 140x40: paragraph must un-wrap back to wider layout without stale 50-col breaks.
	m, wide2 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide2, 140, 40)
	assert.Equal(t, 136, m.DetailViewState.renderedWidth)
	assert.Contains(t, wide2, "production service deployment across multiple availability zones with automated health")
}

func TestWindowSizeMsg_DiffViewMode(t *testing.T) {
	entries := make([]any, 8)
	for i := range entries {
		entries[i] = map[string]any{
			"path":   fmt.Sprintf("spec.services[%d].replicas", i),
			"kind":   "modified",
			"before": fmt.Sprintf("replicas: %d\nimage: app:v1.%d", i+1, i),
			"after":  fmt.Sprintf("replicas: %d\nimage: app:v2.%d", i+2, i),
		}
	}
	report := map[string]any{"entries": entries}
	schema := &DisplaySchema{
		Version: "v1",
		Diff: &DiffDisplayConfig{
			Title:               "Config Diff",
			SplitWidthThreshold: 90,
		},
	}

	mVal := InitialModel(report)
	m := &mVal
	m.NoColor = true
	m.Root = report
	m.Node = report
	m.DisplaySchema = schema
	m.updateViewMode(report)
	require.NotNil(t, m.DiffViewState)

	// 140x40 -> side-by-side Before | After layout.
	m, wide1 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide1, 140, 40)
	assert.Equal(t, 140, m.DiffViewState.Width)
	assert.Contains(t, wide1, "─┼─", "wide diff view must render side-by-side separator")

	// Shrink below SplitWidthThreshold (80x16) and select last entry so ScrollTop advances.
	m.DiffViewState.Selected = 7
	m, narrow := sendResizeAndRender(t, m, 80, 16)
	assertPanelFrame(t, narrow, 80, 16)
	assert.Equal(t, 80, m.DiffViewState.Width)
	assert.NotContains(t, narrow, "─┼─", "narrow diff view must switch to stacked layout")
	assert.Contains(t, narrow, "Before:")
	assert.Contains(t, narrow, "After:")
	assert.Greater(t, m.DiffViewState.ScrollTop, 0)

	// Widen back to 140x40 -> restores side-by-side layout and pulls ScrollTop up.
	m, wide2 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide2, 140, 40)
	assert.Contains(t, wide2, "─┼─", "widened diff view must restore side-by-side layout")
	assert.Equal(t, 0, m.DiffViewState.ScrollTop, "growing diff viewport must pull ScrollTop back to 0")
}

func TestWindowSizeMsg_GraphViewMode(t *testing.T) {
	nodes := []any{
		map[string]any{"id": "fetch", "phase": 1, "status": "ok", "dependsOn": []any{}, "summary": "Fetch remote metadata"},
		map[string]any{"id": "validate", "phase": 2, "status": "ok", "dependsOn": []any{"fetch"}, "summary": "Validate manifest schema"},
		map[string]any{"id": "render", "phase": 3, "status": "pending", "dependsOn": []any{"validate"}, "summary": "Render target artifacts"},
		map[string]any{"id": "deploy", "phase": 4, "status": "pending", "dependsOn": []any{"render"}, "summary": "Apply release changes"},
	}
	schema := &DisplaySchema{
		Version:         "v1",
		CollectionTitle: "Workflow DAG",
		Graph: &GraphDisplayConfig{
			Title:          "Workflow DAG",
			IDField:        "id",
			PhaseField:     "phase",
			DependsOnField: "dependsOn",
			StatusField:    "status",
			SubtitleField:  "summary",
			SplitPreview:   SplitPreviewOff,
		},
	}

	mVal := InitialModel(nodes)
	m := &mVal
	m.NoColor = true
	m.Root = nodes
	m.Node = nodes
	m.DisplaySchema = schema
	m.updateViewMode(nodes)
	require.NotNil(t, m.GraphViewState)

	m, wide1 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide1, 140, 40)
	assert.Equal(t, 140, m.GraphViewState.Width)
	assert.Equal(t, 140, m.GraphViewState.WindowWidth)
	assert.Contains(t, wide1, "fetch")
	assert.Contains(t, wide1, "s split")

	m, narrow := sendResizeAndRender(t, m, 64, 16)
	assertPanelFrame(t, narrow, 64, 16)
	assert.Equal(t, 64, m.GraphViewState.Width)
	assert.Equal(t, 64, m.GraphViewState.WindowWidth)
	assert.NotContains(t, narrow, "s split")

	m, wide2 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide2, 140, 40)
	assert.Equal(t, 140, m.GraphViewState.Width)
	assert.Equal(t, 140, m.GraphViewState.WindowWidth)
	assert.Contains(t, wide2, "deploy")
	assert.Contains(t, wide2, "s split")
}

func TestWindowSizeMsg_PlanViewMode(t *testing.T) {
	actions := []any{
		map[string]any{"name": "init", "phase": 1, "provider": "exec", "status": "planned", "summary": "Initialize workspace"},
		map[string]any{"name": "build", "phase": 2, "provider": "exec", "status": "planned", "dependsOn": []any{"init"}, "summary": "Compile binaries"},
		map[string]any{"name": "verify", "phase": 3, "provider": "http", "status": "planned", "dependsOn": []any{"build"}, "summary": "Run smoke checks"},
		map[string]any{"name": "publish", "phase": 4, "provider": "oci", "status": "planned", "dependsOn": []any{"verify"}, "summary": "Push release artifact"},
	}
	schema := &DisplaySchema{
		Version:         "v1",
		CollectionTitle: "Execution Plan",
		Plan: &PlanDisplayConfig{
			Title:          "Execution Plan",
			IDField:        "name",
			PhaseField:     "phase",
			StatusField:    "status",
			DependsOnField: "dependsOn",
			SummaryField:   "summary",
			SplitPreview:   SplitPreviewOff,
		},
	}

	mVal := InitialModel(actions)
	m := &mVal
	m.NoColor = true
	m.Root = actions
	m.Node = actions
	m.DisplaySchema = schema
	m.updateViewMode(actions)
	require.NotNil(t, m.PlanViewState)

	m, wide1 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide1, 140, 40)
	assert.Equal(t, 140, m.PlanViewState.Width)
	assert.Contains(t, wide1, "publish")

	// Select last action and shrink vertically so auto-scroll must re-track it.
	m.PlanViewState.SelectByID("publish")
	m, narrow := sendResizeAndRender(t, m, 64, 12)
	assertPanelFrame(t, narrow, 64, 12)
	assert.Equal(t, 64, m.PlanViewState.Width)
	assert.Contains(t, narrow, "publish", "shrinking viewport must auto-scroll to keep selected plan action visible")

	m, wide2 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide2, 140, 40)
	assert.Equal(t, 140, m.PlanViewState.Width)
	assert.Contains(t, wide2, "init")
	assert.Contains(t, wide2, "publish")

	// Vertical-only resize where newWinHeight equals the previous content height
	// (e.g. 140x40 has content height ~36 -> resize to 140x36) must still re-sync.
	prevContentH := m.PlanViewState.Height
	_, verticalShrink := sendResizeAndRender(t, m, 140, prevContentH)
	assertPanelFrame(t, verticalShrink, 140, prevContentH)
	assert.Contains(t, verticalShrink, "publish")
}

func TestWindowSizeMsg_StatusViewMode(t *testing.T) {
	data := map[string]any{
		"title":   "Device Login",
		"message": "Enter the verification code in your browser to authorize this CLI session.",
		"code":    "ABCD-1234",
		"url":     "https://auth.example.com/device",
	}
	schema := &DisplaySchema{
		Version: "v1",
		Status: &StatusDisplayConfig{
			TitleField:   "title",
			MessageField: "message",
			WaitMessage:  "Waiting for authorization...",
			DisplayFields: []StatusFieldDisplay{
				{Label: "Code", Field: "code"},
				{Label: "URL", Field: "url"},
			},
			Input: &StatusInputConfig{
				Label:       "Paste token",
				Placeholder: "enter token here",
				Masked:      true,
			},
		},
	}

	mVal := InitialModel(data)
	m := &mVal
	m.NoColor = true
	m.Root = data
	m.Node = data
	m.DisplaySchema = schema
	m.DoneChan = make(chan StatusResult, 1)
	m.updateViewMode(data)
	require.NotNil(t, m.StatusViewState)

	m, wide1 := sendResizeAndRender(t, m, 140, 30)
	assertPanelFrame(t, wide1, 140, 30)
	assert.Equal(t, 140, m.StatusViewState.Width)
	wideInputW := m.StatusViewState.Input.Width()

	m, narrow := sendResizeAndRender(t, m, 52, 14)
	assertPanelFrame(t, narrow, 52, 14)
	assert.Equal(t, 52, m.StatusViewState.Width)
	assert.Less(t, m.StatusViewState.Input.Width(), wideInputW, "status input width must shrink on narrower terminal")
	assert.Contains(t, narrow, "Paste token")

	m, wide2 := sendResizeAndRender(t, m, 140, 30)
	assertPanelFrame(t, wide2, 140, 30)
	assert.Equal(t, 140, m.StatusViewState.Width)
	assert.Equal(t, wideInputW, m.StatusViewState.Input.Width(), "status input width must restore when widened")
}

func TestWindowSizeMsg_FormViewMode(t *testing.T) {
	fields := []FormFieldSchema{
		{Name: "service", Title: "Service Name", Type: "string", Required: true, Default: "api"},
		{Name: "env", Title: "Environment", Type: "string", Enum: []string{"dev", "staging", "prod"}, Default: "dev"},
		{Name: "region", Title: "Region", Type: "string", Default: "us-east-1"},
		{Name: "replicas", Title: "Replicas", Type: "integer", Default: 3},
		{Name: "timeout", Title: "Timeout", Type: "string", Default: "30s"},
		{Name: "notes", Title: "Release Notes", Type: "string", Default: "initial rollout"},
	}
	schema := &DisplaySchema{
		Version: "v1",
		Form: &FormDisplayConfig{
			Title:         "Deploy Service",
			Description:   "Configure deployment parameters and preview the generated CLI command.",
			CommandPrefix: "cli deploy",
			Fields:        fields,
		},
	}

	mVal := InitialModel(map[string]any{})
	m := &mVal
	m.NoColor = true
	m.Root = map[string]any{}
	m.Node = map[string]any{}
	m.DisplaySchema = schema
	m.updateViewMode(m.Node)
	require.NotNil(t, m.FormViewState)

	longServiceVal := "production-gateway-service-us-east-primary-cluster-node-01"
	m.FormViewState.Fields[0].Input.SetValue(longServiceVal)
	m.FormViewState.Fields[0].Input.SetCursor(len(longServiceVal))

	m, wide1 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide1, 140, 40)
	assert.Equal(t, 140, m.FormViewState.Width)
	wideFieldW := m.FormViewState.Fields[0].Input.Width()
	assert.Contains(t, wide1, longServiceVal, "wide form should show full text input value")

	// Focus last field and shrink vertically so ScrollTop advances and field 0 clips.
	m.FormViewState.FocusIdx = len(fields) - 1
	m, narrow := sendResizeAndRender(t, m, 56, 14)
	assertPanelFrame(t, narrow, 56, 14)
	assert.Equal(t, 56, m.FormViewState.Width)
	assert.Less(t, m.FormViewState.Fields[0].Input.Width(), wideFieldW, "form field input width must shrink")
	assert.Greater(t, m.FormViewState.ScrollTop, 0, "short viewport must scroll down to focused field")
	assert.Contains(t, narrow, "Release Notes")

	// Grow back to 140x40: ScrollTop must pull back to 0 and text input must un-clip completely.
	m, wide2 := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide2, 140, 40)
	assert.Equal(t, 140, m.FormViewState.Width)
	assert.Equal(t, wideFieldW, m.FormViewState.Fields[0].Input.Width())
	assert.Equal(t, 0, m.FormViewState.ScrollTop, "growing form viewport must pull ScrollTop back to 0")
	assert.Contains(t, wide2, "Service Name")
	assert.Contains(t, wide2, longServiceVal, "widening form back must recompute textinput horizontal offset without left-clipping")
	assert.Contains(t, wide2, "Release Notes")
}

func TestWindowSizeMsg_ResizeDuringItemFormRestoresParentSynced(t *testing.T) {
	items := []any{
		map[string]any{
			"name":        "service-alpha",
			"description": "Long description explaining how this service handles regional traffic failover across zones.",
		},
	}
	itemForm := &FormDisplayConfig{
		Title:         "Run Service",
		CommandPrefix: "cli run",
		Fields:        []FormFieldSchema{{Name: "env", Title: "Environment", Type: "string", Default: "dev"}},
	}
	schema := &DisplaySchema{
		Version:         "v1",
		CollectionTitle: "Services",
		List: &ListDisplayConfig{
			TitleField:    "name",
			SubtitleField: "description",
			SplitPreview:  SplitPreviewAuto,
			Form:          itemForm,
		},
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections: []DetailSection{
				{Title: "Summary", Fields: []string{"description"}, Layout: DisplayLayoutParagraph},
			},
		},
	}

	mVal := InitialModel(items)
	m := &mVal
	m.NoColor = true
	m.Root = items
	m.Node = items
	m.DisplaySchema = schema
	m.updateViewMode(items)

	// Start wide with split preview active and focus on right preview pane.
	m, wide := sendResizeAndRender(t, m, 140, 40)
	assertPanelFrame(t, wide, 140, 40)
	require.True(t, m.isSplitPreviewActive())
	m.SplitFocusedRight = true

	// Open item form, then shrink terminal below split threshold while form is open.
	formSchema := &DisplaySchema{Version: "v1", Form: itemForm}
	opened, _ := m.openItemForm(formSchema, map[string]any{"env": "dev"})
	m = opened.(*Model)
	require.Equal(t, "form", m.ViewMode)

	m, narrowForm := sendResizeAndRender(t, m, 64, 18)
	assertPanelFrame(t, narrowForm, 64, 18)

	// Close form and verify restored parent view synced to 64x18 and cleared SplitFocusedRight.
	restored, _ := m.restoreParentFromForm()
	m = restored.(*Model)
	assert.Equal(t, "list", m.ViewMode)
	require.NotNil(t, m.ListViewState)
	assert.Equal(t, 64, m.ListViewState.Width)
	assert.Equal(t, 18, m.ListViewState.Height)
	assert.False(t, m.SplitFocusedRight, "SplitFocusedRight must be cleared when terminal shrank below split threshold")
	restoredView := stripANSI(m.View().Content)
	assertPanelFrame(t, restoredView, 64, 18)
}

func TestRestoreParentFromForm_PreservesManualPlanScrollWithoutResize(t *testing.T) {
	inputs := make(map[string]any, 20)
	for i := 1; i <= 20; i++ {
		inputs[fmt.Sprintf("k%02d", i)] = fmt.Sprintf("v%02d", i)
	}
	data := map[string]any{
		"actions": []any{
			map[string]any{
				"id":      "tall-step",
				"phase":   1,
				"status":  "update",
				"summary": "Apply multi-line configuration bundle",
				"inputs":  inputs,
			},
			map[string]any{
				"id":      "final-step",
				"phase":   2,
				"status":  "create",
				"summary": "Verify final state",
			},
		},
		"warnings": []any{"FINAL-WARNING-SENTINEL"},
	}
	itemForm := &FormDisplayConfig{
		Title:         "Run Step",
		CommandPrefix: "cli run",
		Fields:        []FormFieldSchema{{Name: "env", Title: "Environment", Type: "string", Default: "dev"}},
	}
	schema := &DisplaySchema{
		Version: "v1",
		Plan: &PlanDisplayConfig{
			Title:        "Tall Plan",
			ActionsField: "actions",
			SplitPreview: SplitPreviewOff,
		},
	}

	mVal := InitialModel(data)
	m := &mVal
	m.NoColor = true
	m.Root = data
	m.Node = data
	m.DisplaySchema = schema
	m.updateViewMode(data)
	require.NotNil(t, m.PlanViewState)

	// Render at 80x14 and manually scroll down to the bottom warning sentinel.
	m, _ = sendResizeAndRender(t, m, 80, 14)
	m.PlanViewState.ScrollTop = 100
	m.PlanViewState.markManualScroll()
	scrolledView := stripANSI(m.View().Content)
	require.Contains(t, scrolledView, "FINAL-WARNING-SENTINEL")
	savedScrollTop := m.PlanViewState.ScrollTop
	require.Greater(t, savedScrollTop, 0)

	// Open and close an item form without resizing the terminal.
	opened, _ := m.openItemForm(&DisplaySchema{Version: "v1", Form: itemForm}, map[string]any{"env": "dev"})
	m = opened.(*Model)
	require.Equal(t, "form", m.ViewMode)

	restored, _ := m.restoreParentFromForm()
	m = restored.(*Model)
	assert.Equal(t, "plan", m.ViewMode)
	require.NotNil(t, m.PlanViewState)
	restoredView := stripANSI(m.View().Content)
	assert.Equal(t, savedScrollTop, m.PlanViewState.ScrollTop, "closing item form without resize must preserve manual plan scroll")
	assert.Contains(t, restoredView, "FINAL-WARNING-SENTINEL")
}

func TestWindowSizeMsg_IgnoresNonPositiveDimensions(t *testing.T) {
	data := map[string]any{"name": "svc", "summary": "details"}
	schema := &DisplaySchema{
		Version: "v1",
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections:   []DetailSection{{Title: "Info", Fields: []string{"summary"}, Layout: DisplayLayoutParagraph}},
		},
	}
	mVal := InitialModel(data)
	m := &mVal
	m.NoColor = true
	m.Root = data
	m.Node = data
	m.DisplaySchema = schema
	m.updateViewMode(data)

	m, _ = sendResizeAndRender(t, m, 120, 32)
	require.Equal(t, 116, m.DetailViewState.renderedWidth)

	// Transient 0x0 or negative resize must be ignored without clobbering state.
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 0, Height: 0})
	m = updated.(*Model)
	assert.Equal(t, 120, m.WinWidth)
	assert.Equal(t, 32, m.WinHeight)
	assert.Equal(t, 116, m.DetailViewState.renderedWidth)
}

func TestRootModel_WindowSizeMsgPropagatesToStackAndOverlays(t *testing.T) {
	first := newMockChild("first", "First")
	second := newMockChild("second", "Second")
	help := newMockChild("help", "Help")
	prompt := newMockChild("prompt", "Prompt")

	root := NewRootModel(first, nil)
	root.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	assert.Equal(t, 120, first.width)
	assert.Equal(t, 36, first.height)

	// NavigateTo must size the new child immediately to current root dimensions.
	root.NavigateTo(second)
	assert.Equal(t, 120, second.width)
	assert.Equal(t, 36, second.height)

	// SetHelp / SetPrompt must size overlays immediately to current root dimensions.
	root.SetHelp(help)
	root.SetPrompt(prompt)
	assert.Equal(t, 120, help.width)
	assert.Equal(t, 36, help.height)
	assert.Equal(t, 120, prompt.width)
	assert.Equal(t, 36, prompt.height)

	// Resize while second is active: stacked first model must also resize.
	root.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	assert.Equal(t, 80, second.width)
	assert.Equal(t, 24, second.height)
	assert.Equal(t, 80, first.width)
	assert.Equal(t, 24, first.height)
	assert.Equal(t, 80, help.width)
	assert.Equal(t, 24, help.height)
	assert.Equal(t, 80, prompt.width)
	assert.Equal(t, 24, prompt.height)

	// Resize again and NavigateBack: restored model has latest dimensions.
	root.Update(tea.WindowSizeMsg{Width: 140, Height: 42})
	require.True(t, root.NavigateBack())
	assert.Equal(t, 140, first.width)
	assert.Equal(t, 42, first.height)
}

func TestSyncViewDimensions_InitializesAllViewStates(t *testing.T) {
	data := map[string]any{"name": "svc", "summary": "details"}
	schema := &DisplaySchema{
		Version: "v1",
		Detail: &DetailDisplayConfig{
			TitleField: "name",
			Sections:   []DetailSection{{Title: "Info", Fields: []string{"summary"}, Layout: DisplayLayoutParagraph}},
		},
	}
	m := InitialModel(data)
	m.Root = data
	m.Node = data
	m.DisplaySchema = schema
	// Simulate RunModel calling updateViewMode while WinWidth/WinHeight are still 0.
	m.updateViewMode(data)
	require.NotNil(t, m.DetailViewState)
	assert.Equal(t, 0, m.DetailViewState.Width)

	m.WinWidth = 100
	m.WinHeight = 30
	m.syncViewDimensions(100, 30)
	assert.Equal(t, 100, m.DetailViewState.Width)
	assert.Equal(t, 30, m.DetailViewState.Height)
	assert.Equal(t, 96, m.DetailViewState.renderedWidth)
	assert.Equal(t, 100, m.FunctionPalette.Width)
	assert.Equal(t, 30, m.FunctionPalette.Height)
}
