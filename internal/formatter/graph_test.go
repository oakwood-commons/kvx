package formatter

import (
	"strings"
	"sync"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildGraphPlanAndFormatAsGraph(t *testing.T) {
	t.Parallel()

	t.Run("diamond array DAG computes deterministic Kahn phases and chips", func(t *testing.T) {
		t.Parallel()
		nodes := []any{
			map[string]any{"id": "deploy", "label": "Deploy App", "status": "pending", "dependsOn": []any{"package", "init"}},
			map[string]any{"id": "test", "label": "Run Tests", "status": "running", "duration": "1.4s", "dependsOn": []any{"init"}},
			map[string]any{"id": "lint", "label": "Run Linter", "status": "succeeded", "duration": "420ms", "dependsOn": []any{"init"}},
			map[string]any{"id": "package", "label": "Build Image", "status": "queued", "dependsOn": []any{"lint", "test"}},
			map[string]any{"id": "init", "label": "Initialize", "status": "succeeded", "duration": "80ms"},
		}
		cfg := &GraphDisplayConfig{
			IDField:        "id",
			LabelField:     "label",
			DependsOnField: "dependsOn",
			StatusField:    "status",
			SubtitleField:  "duration",
		}

		plan, ok := BuildGraphPlan(nodes, cfg, nil, true)
		require.True(t, ok)
		require.Len(t, plan.Stages, 4)

		assert.Equal(t, "Phase 1", plan.Stages[0].Name)
		assert.Equal(t, []string{"init"}, stageNodeIDs(plan.Stages[0]))

		// Intra-phase ties sort deterministically by node ID: "lint" before "test".
		assert.Equal(t, "Phase 2", plan.Stages[1].Name)
		assert.Equal(t, []string{"lint", "test"}, stageNodeIDs(plan.Stages[1]))

		assert.Equal(t, "Phase 3", plan.Stages[2].Name)
		assert.Equal(t, []string{"package"}, stageNodeIDs(plan.Stages[2]))

		assert.Equal(t, "Phase 4", plan.Stages[3].Name)
		assert.Equal(t, []string{"deploy"}, stageNodeIDs(plan.Stages[3]))

		wide := FormatAsGraph(nodes, GraphOptions{
			Width:   120,
			NoColor: true,
			Config:  cfg,
		})
		assert.NotContains(t, wide, "\x1b")
		assert.Contains(t, wide, "Phase 1")
		assert.Contains(t, wide, "Phase 2")
		assert.Contains(t, wide, "Phase 3")
		assert.Contains(t, wide, "Phase 4")
		assert.Contains(t, wide, "──▶")
		assert.Contains(t, wide, "dependsOn: init")
		assert.Contains(t, wide, "dependsOn: lint, test")
		assert.Contains(t, wide, "dependsOn: package, init")
		assert.Contains(t, wide, "✓ Initialize")
		assert.Contains(t, wide, "● Run Tests")
	})

	t.Run("map keyed by node ID uses map key when idField is absent and is 100 percent deterministic", func(t *testing.T) {
		t.Parallel()
		data := map[string]any{
			"release": map[string]any{"dependsOn": []any{"build", "verify"}, "status": "pending"},
			"verify":  map[string]any{"dependsOn": []any{"fmt"}, "status": "succeeded"},
			"build":   map[string]any{"dependsOn": []any{"fmt"}, "status": "running", "provider": "exec"},
			"fmt":     map[string]any{"status": "succeeded"},
		}
		cfg := &GraphDisplayConfig{
			StatusField:   "status",
			SubtitleField: "provider",
		}

		baseline := FormatAsGraph(data, GraphOptions{Width: 100, NoColor: true, Config: cfg})
		assert.Contains(t, baseline, "fmt")
		assert.Contains(t, baseline, "dependsOn: build, verify")

		for range 50 {
			got := FormatAsGraph(data, GraphOptions{Width: 100, NoColor: true, Config: cfg})
			assert.Equal(t, baseline, got)
		}
	})

	t.Run("nodesField wrapper and zero-schema auto-detection unwrap nodes actions and actionPlan", func(t *testing.T) {
		t.Parallel()
		wrapped := map[string]any{
			"workflow": "ci",
			"actionPlan": []any{
				map[string]any{"name": "compile", "dependsOn": []any{"vet"}, "status": "running", "duration": "2s"},
				map[string]any{"name": "vet", "status": "succeeded", "duration": "500ms"},
			},
		}

		// Zero-schema auto-detection (Config == nil).
		zeroSchemaOut := FormatAsGraph(wrapped, GraphOptions{Width: 90, NoColor: true})
		assert.Contains(t, zeroSchemaOut, "Phase 1")
		assert.Contains(t, zeroSchemaOut, "Phase 2")
		assert.Contains(t, zeroSchemaOut, "vet")
		assert.Contains(t, zeroSchemaOut, "compile")
		assert.Contains(t, zeroSchemaOut, "dependsOn: vet")

		// Nested dotted nodesField with explicit schema.
		nested := map[string]any{
			"execution": map[string]any{
				"steps": map[string]any{
					"b": map[string]any{"dependsOn": []any{"a"}},
					"a": map[string]any{},
				},
			},
		}
		nestedCfg := &GraphDisplayConfig{NodesField: "execution.steps"}
		nestedOut := FormatAsGraph(nested, GraphOptions{Width: 90, NoColor: true, Config: nestedCfg})
		assert.Contains(t, nestedOut, "Phase 1")
		assert.Contains(t, nestedOut, "Phase 2")
		assert.Contains(t, nestedOut, "dependsOn: a")
	})

	t.Run("narrow terminal width automatically falls back from LR to vertical TD blocks", func(t *testing.T) {
		t.Parallel()
		nodes := []any{
			map[string]any{"id": "step-1"},
			map[string]any{"id": "step-2", "dependsOn": []any{"step-1"}},
			map[string]any{"id": "step-3", "dependsOn": []any{"step-2"}},
		}
		plan, ok := BuildGraphPlan(nodes, &GraphDisplayConfig{}, nil, true)
		require.True(t, ok)

		styles := CurrentRenderStyles()
		lrText, _, lrDir := RenderGraphPlanWith(plan, GraphOptions{Width: 100, NoColor: true}, styles)
		assert.Equal(t, "LR", lrDir)
		assert.Contains(t, lrText, "──▶")
		assert.NotContains(t, lrText, "▼")

		tdText, _, tdDir := RenderGraphPlanWith(plan, GraphOptions{Width: 42, NoColor: true}, styles)
		assert.Equal(t, "TD", tdDir)
		assert.Contains(t, tdText, "▼")
		assert.NotContains(t, tdText, "──▶")
		for _, ln := range strings.Split(strings.TrimRight(tdText, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(ln), 42)
		}
	})

	t.Run("cycle nodes are isolated in trailing cycle stage with warning indicator", func(t *testing.T) {
		t.Parallel()
		nodes := []any{
			map[string]any{"id": "setup", "status": "succeeded"},
			map[string]any{"id": "alpha", "dependsOn": []any{"setup", "beta"}},
			map[string]any{"id": "beta", "dependsOn": []any{"alpha"}},
			map[string]any{"id": "self", "dependsOn": []any{"self"}},
		}

		plan, ok := BuildGraphPlan(nodes, &GraphDisplayConfig{StatusField: "status"}, nil, true)
		require.True(t, ok)
		require.Len(t, plan.Stages, 2)

		assert.Equal(t, "Phase 1", plan.Stages[0].Name)
		assert.False(t, plan.Stages[0].IsCycle)
		assert.Equal(t, []string{"setup"}, stageNodeIDs(plan.Stages[0]))

		assert.Equal(t, "[cycle]", plan.Stages[1].Name)
		assert.True(t, plan.Stages[1].IsCycle)
		assert.Equal(t, []string{"alpha", "beta", "self"}, stageNodeIDs(plan.Stages[1]))

		rendered := FormatAsGraph(nodes, GraphOptions{Width: 100, NoColor: true})
		assert.Contains(t, rendered, "⚠ [cycle]")
		assert.Contains(t, rendered, "⚠ alpha")
		assert.Contains(t, rendered, "dependsOn: setup, beta")
	})

	t.Run("explicit phaseField orders numeric phases numerically and handles external deps", func(t *testing.T) {
		t.Parallel()
		nodes := []any{
			map[string]any{"id": "tenth", "phase": 10, "dependsOn": []any{"external-filtered"}},
			map[string]any{"id": "second", "phase": 2},
			map[string]any{"id": "first", "phase": 1},
		}
		cfg := &GraphDisplayConfig{PhaseField: "phase"}
		plan, ok := BuildGraphPlan(nodes, cfg, nil, true)
		require.True(t, ok)
		require.Len(t, plan.Stages, 3)
		assert.Equal(t, "Phase 1", plan.Stages[0].Name)
		assert.Equal(t, "Phase 2", plan.Stages[1].Name)
		assert.Equal(t, "Phase 10", plan.Stages[2].Name)

		out := FormatAsGraph(nodes, GraphOptions{Width: 100, NoColor: true, Config: cfg})
		assert.Contains(t, out, "dependsOn: external-filtered")
		assert.NotContains(t, out, "[cycle]")
	})

	t.Run("semantic theme styling and control char escaping", func(t *testing.T) {
		t.Parallel()
		nodes := []any{
			map[string]any{
				"id":       "step\x1b]52;c;bad\x07",
				"status":   "failed",
				"duration": "90s",
			},
		}
		hints := map[string]ColumnHint{
			"duration": {Format: SemanticFormatDuration},
		}
		styles := StylesFromColors(TableColors{
			StatusError: lipgloss.Color("196"),
		})
		colored := FormatAsGraphWith(nodes, GraphOptions{
			Width:       80,
			NoColor:     false,
			Config:      &GraphDisplayConfig{StatusField: "status", SubtitleField: "duration"},
			ColumnHints: hints,
		}, styles)
		assert.NotContains(t, colored, "\x1b]52;")
		assert.Contains(t, colored, "1m 30s")
		assert.Contains(t, colored, "✗ ")

		plain := FormatAsGraphWith(nodes, GraphOptions{
			Width:       80,
			NoColor:     true,
			Config:      &GraphDisplayConfig{StatusField: "status", SubtitleField: "duration"},
			ColumnHints: hints,
		}, styles)
		assert.NotContains(t, plain, "\x1b")
		assert.Contains(t, plain, "1m 30s")
	})

	t.Run("concurrent FormatAsGraphWith is race-free", func(t *testing.T) {
		t.Parallel()
		nodes := []any{
			map[string]any{"id": "a", "status": "succeeded"},
			map[string]any{"id": "b", "status": "running", "dependsOn": []any{"a"}},
			map[string]any{"id": "c", "status": "failed", "dependsOn": []any{"a"}},
			map[string]any{"id": "d", "status": "skipped", "dependsOn": []any{"b", "c"}},
		}
		styles := StylesFromColors(TableColors{})
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Add(1)
			go func(width int) {
				defer wg.Done()
				out := FormatAsGraphWith(nodes, GraphOptions{
					Width:   width,
					NoColor: width%2 == 0,
				}, styles)
				assert.NotEmpty(t, out)
			}(40 + i*15)
		}
		wg.Wait()
	})

	t.Run("ultra-narrow widths 1..12 and forced LR never overflow Width or blank short labels", func(t *testing.T) {
		t.Parallel()
		nodes := []any{
			map[string]any{"id": "alpha", "label": "Alpha Step", "status": "succeeded"},
			map[string]any{"id": "beta", "label": "Beta Step", "status": "running", "dependsOn": []any{"alpha"}},
		}
		styles := CurrentRenderStyles()
		plan, ok := BuildGraphPlan(nodes, &GraphDisplayConfig{LabelField: "label", StatusField: "status"}, nil, true)
		require.True(t, ok)

		for w := 1; w <= 12; w++ {
			emptyOut, _, _ := RenderGraphPlanWith(GraphPlan{}, GraphOptions{Width: w, NoColor: true}, styles)
			for _, ln := range strings.Split(strings.TrimRight(emptyOut, "\n"), "\n") {
				assert.LessOrEqual(t, lipgloss.Width(ln), w, "empty graph overflowed width %d", w)
			}

			tdOut, _, _ := RenderGraphPlanWith(plan, GraphOptions{Width: w, NoColor: true, SelectedID: "alpha"}, styles)
			for _, ln := range strings.Split(strings.TrimRight(tdOut, "\n"), "\n") {
				assert.LessOrEqual(t, lipgloss.Width(ln), w, "TD graph overflowed width %d: %q", w, ln)
			}
			if w >= 8 {
				assert.Contains(t, tdOut, "A", "short label budget at width %d must not blank label", w)
			}

			lrOut, _, dir := RenderGraphPlanWith(plan, GraphOptions{Width: w, NoColor: true, Direction: "LR"}, styles)
			assert.Equal(t, "LR", dir)
			for _, ln := range strings.Split(strings.TrimRight(lrOut, "\n"), "\n") {
				assert.LessOrEqual(t, lipgloss.Width(ln), w, "forced LR graph overflowed width %d: %q", w, ln)
			}
		}
	})

	t.Run("mixed numeric and named phaseField buckets sort transitively and deterministically", func(t *testing.T) {
		t.Parallel()
		nodes := []any{
			map[string]any{"id": "a", "phase": "1"},
			map[string]any{"id": "b", "phase": "Build", "dependsOn": []any{"a"}},
			map[string]any{"id": "c", "phase": "2", "dependsOn": []any{"a"}},
			map[string]any{"id": "d", "phase": "3", "dependsOn": []any{"b", "c"}},
		}
		cfg := &GraphDisplayConfig{PhaseField: "phase"}
		baseline := FormatAsGraph(nodes, GraphOptions{Width: 120, NoColor: true, Config: cfg})
		for range 50 {
			got := FormatAsGraph(nodes, GraphOptions{Width: 120, NoColor: true, Config: cfg})
			assert.Equal(t, baseline, got)
		}
	})

	t.Run("duplicate IDs disambiguate without colliding with pre-existing suffixed IDs", func(t *testing.T) {
		t.Parallel()
		seqA := []any{
			map[string]any{"id": "foo"},
			map[string]any{"id": "foo"},
			map[string]any{"id": "foo#2"},
		}
		planA, ok := BuildGraphPlan(seqA, &GraphDisplayConfig{}, nil, true)
		require.True(t, ok)
		require.Len(t, planA.Stages, 1)
		assert.Equal(t, []string{"foo", "foo#2", "foo#2#2"}, stageNodeIDs(planA.Stages[0]))

		seqB := []any{
			map[string]any{"id": "foo#2"},
			map[string]any{"id": "foo"},
			map[string]any{"id": "foo"},
		}
		planB, ok := BuildGraphPlan(seqB, &GraphDisplayConfig{}, nil, true)
		require.True(t, ok)
		require.Len(t, planB.Stages, 1)
		assert.Equal(t, []string{"foo", "foo#2", "foo#3"}, stageNodeIDs(planB.Stages[0]))
	})
}

func TestGraphStageLabelField(t *testing.T) {
	t.Parallel()

	pipelineNodes := func() []any {
		// Unconnected bookend stages ("Resolvers" in phase 1, "Finally" in phase 3,
		// "Outputs" in phase 4) have empty dependsOn; numeric phaseField preserves
		// pipeline order instead of sorting stage labels alphabetically.
		return []any{
			map[string]any{"id": "emit-url", "label": "Emit Endpoint", "phase": 4, "stageLabel": "Outputs", "status": "pending"},
			map[string]any{"id": "cleanup-temp", "label": "Cleanup Temp", "phase": 3, "stageLabel": "Finally", "status": "pending"},
			map[string]any{"id": "deploy-svc", "label": "Deploy Service", "phase": 2, "stageLabel": "Action Phase 1", "status": "running", "dependsOn": []any{"resolve-env"}},
			map[string]any{"id": "resolve-env", "label": "Resolve Env", "phase": 1, "stageLabel": "Resolvers", "status": "succeeded"},
		}
	}

	cases := []struct {
		name           string
		nodes          any
		cfg            *GraphDisplayConfig
		wantStageNames []string
		wantStageNodes [][]string
	}{
		{
			name:  "numeric phaseField with stageLabelField preserves numeric order across unconnected bookends",
			nodes: pipelineNodes(),
			cfg: &GraphDisplayConfig{
				IDField:         "id",
				LabelField:      "label",
				DependsOnField:  "dependsOn",
				PhaseField:      "phase",
				StageLabelField: "stageLabel",
				StatusField:     "status",
			},
			wantStageNames: []string{"Resolvers", "Action Phase 1", "Finally", "Outputs"},
			wantStageNodes: [][]string{
				{"resolve-env"},
				{"deploy-svc"},
				{"cleanup-temp"},
				{"emit-url"},
			},
		},
		{
			name: "partial stageLabelField falls back to Phase N on unlabeled stages",
			nodes: []any{
				map[string]any{"id": "resolve", "phase": 1, "stageLabel": "Resolvers"},
				map[string]any{"id": "build", "phase": 2, "stageLabel": "   ", "dependsOn": []any{"resolve"}},
				map[string]any{"id": "verify", "phase": 3, "stageLabel": []any{"non-scalar-ignored"}, "dependsOn": []any{"build"}},
				map[string]any{"id": "outputs", "phase": 4, "stageLabel": "Outputs"},
			},
			cfg: &GraphDisplayConfig{
				IDField:         "id",
				PhaseField:      "phase",
				StageLabelField: " stageLabel ",
			},
			wantStageNames: []string{"Resolvers", "Phase 2", "Phase 3", "Outputs"},
			wantStageNodes: [][]string{
				{"resolve"},
				{"build"},
				{"verify"},
				{"outputs"},
			},
		},
		{
			name: "omitted stageLabelField keeps Phase N headers unchanged",
			nodes: []any{
				map[string]any{"id": "resolve", "phase": 1, "stageLabel": "Resolvers", "": "ignored-empty-key"},
				map[string]any{"id": "deploy", "phase": 2, "stageLabel": "Action Phase 1"},
			},
			cfg: &GraphDisplayConfig{
				IDField:    "id",
				PhaseField: "phase",
			},
			wantStageNames: []string{"Phase 1", "Phase 2"},
			wantStageNodes: [][]string{
				{"resolve"},
				{"deploy"},
			},
		},
		{
			name: "deterministic first non-empty stageLabel in ID-sorted node order",
			nodes: []any{
				map[string]any{"id": "c-step", "phase": 1, "stageLabel": "Later Label"},
				map[string]any{"id": "a-step", "phase": 1, "stageLabel": ""},
				map[string]any{"id": "b-step", "phase": 1, "stageLabel": "Action Phase 1"},
			},
			cfg: &GraphDisplayConfig{
				IDField:         "id",
				PhaseField:      "phase",
				StageLabelField: "stageLabel",
			},
			wantStageNames: []string{"Action Phase 1"},
			wantStageNodes: [][]string{
				{"a-step", "b-step", "c-step"},
			},
		},
		{
			name: "topological Kahn waves without phaseField apply stageLabelField and Phase N fallback",
			nodes: []any{
				map[string]any{"id": "init", "stageLabel": "Bootstrap"},
				map[string]any{"id": "compile", "dependsOn": []any{"init"}},
				map[string]any{"id": "publish", "dependsOn": []any{"compile"}, "stageLabel": "Release"},
			},
			cfg: &GraphDisplayConfig{
				IDField:         "id",
				DependsOnField:  "dependsOn",
				StageLabelField: "stageLabel",
			},
			wantStageNames: []string{"Bootstrap", "Phase 2", "Release"},
			wantStageNodes: [][]string{
				{"init"},
				{"compile"},
				{"publish"},
			},
		},
		{
			name: "cycle stage keeps cycle warning header even when cyclic nodes carry stageLabelField",
			nodes: []any{
				map[string]any{"id": "init", "phase": 1, "stageLabel": "Resolvers"},
				map[string]any{"id": "loop-a", "phase": 2, "stageLabel": "HiddenCycleLabel", "dependsOn": []any{"loop-b"}},
				map[string]any{"id": "loop-b", "phase": 2, "stageLabel": "HiddenCycleLabel", "dependsOn": []any{"loop-a"}},
			},
			cfg: &GraphDisplayConfig{
				IDField:         "id",
				PhaseField:      "phase",
				StageLabelField: "stageLabel",
			},
			wantStageNames: []string{"Resolvers", "[cycle]"},
			wantStageNodes: [][]string{
				{"init"},
				{"loop-a", "loop-b"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			plan, ok := BuildGraphPlan(tc.nodes, tc.cfg, nil, true)
			require.True(t, ok)
			require.Len(t, plan.Stages, len(tc.wantStageNames))
			for i, wantName := range tc.wantStageNames {
				assert.Equal(t, wantName, plan.Stages[i].Name)
				assert.Equal(t, tc.wantStageNodes[i], stageNodeIDs(plan.Stages[i]))
			}
		})
	}

	t.Run("renders custom stage headers cleanly in both LR and TD layouts and single-object fallback", func(t *testing.T) {
		t.Parallel()
		cfg := &GraphDisplayConfig{
			IDField:         "id",
			LabelField:      "label",
			DependsOnField:  "dependsOn",
			PhaseField:      "phase",
			StageLabelField: "stageLabel",
			StatusField:     "status",
		}
		plan, ok := BuildGraphPlan(pipelineNodes(), cfg, nil, true)
		require.True(t, ok)

		styles := CurrentRenderStyles()
		lrOut, _, lrDir := RenderGraphPlanWith(plan, GraphOptions{Width: 140, NoColor: true, Config: cfg}, styles)
		assert.Equal(t, "LR", lrDir)
		assert.Contains(t, lrOut, "──▶")
		headerLine := strings.SplitN(lrOut, "\n", 2)[0]
		idxResolvers := strings.Index(headerLine, "Resolvers")
		idxActions := strings.Index(headerLine, "Action Phase 1")
		idxFinally := strings.Index(headerLine, "Finally")
		idxOutputs := strings.Index(headerLine, "Outputs")
		require.NotEqual(t, -1, idxResolvers)
		require.NotEqual(t, -1, idxActions)
		require.NotEqual(t, -1, idxFinally)
		require.NotEqual(t, -1, idxOutputs)
		assert.Less(t, idxResolvers, idxActions)
		assert.Less(t, idxActions, idxFinally)
		assert.Less(t, idxFinally, idxOutputs)

		tdOut, _, tdDir := RenderGraphPlanWith(plan, GraphOptions{Width: 50, NoColor: true, Config: cfg}, styles)
		assert.Equal(t, "TD", tdDir)
		assert.Contains(t, tdOut, "▼")
		tdPosResolvers := strings.Index(tdOut, "Resolvers")
		tdPosActions := strings.Index(tdOut, "Action Phase 1")
		tdPosFinally := strings.Index(tdOut, "Finally")
		tdPosOutputs := strings.Index(tdOut, "Outputs")
		require.NotEqual(t, -1, tdPosResolvers)
		assert.Less(t, tdPosResolvers, tdPosActions)
		assert.Less(t, tdPosActions, tdPosFinally)
		assert.Less(t, tdPosFinally, tdPosOutputs)
		for _, ln := range strings.Split(strings.TrimRight(tdOut, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(ln), 50)
		}

		// Single-object fallback uses StageLabel when non-empty and "Phase 1" when empty, escaping control chars.
		singleCustom := FormatAsGraph(map[string]any{
			"id":         "solo",
			"stageLabel": "Resolvers\x1b]52;c;bad\x07",
		}, GraphOptions{
			Width:   80,
			NoColor: true,
			Config:  &GraphDisplayConfig{StageLabelField: "stageLabel"},
		})
		assert.NotContains(t, singleCustom, "\x1b]52;")
		assert.Contains(t, singleCustom, "Resolvers")
		assert.NotContains(t, singleCustom, "Phase 1")

		singleFallback := FormatAsGraph(map[string]any{
			"id": "solo",
		}, GraphOptions{
			Width:   80,
			NoColor: true,
			Config:  &GraphDisplayConfig{StageLabelField: "stageLabel"},
		})
		assert.Contains(t, singleFallback, "Phase 1")

		// Schemaless explicit-config slice detection recognizes stageLabelField when dependsOn/phaseField are absent.
		labelOnlySlice := []any{
			map[string]any{"id": "step-a", "stageLabel": "Discovery"},
		}
		assert.True(t, IsGraphCollection(labelOnlySlice, &GraphDisplayConfig{StageLabelField: "stageLabel"}, false))
	})
}

func stageNodeIDs(st GraphStage) []string {
	out := make([]string, len(st.Nodes))
	for i, n := range st.Nodes {
		out[i] = n.ID
	}
	return out
}

func TestFormatDepChip(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		deps     []string
		maxWidth int
		want     string
	}{
		{
			name:     "empty dependencies returns empty string",
			deps:     nil,
			maxWidth: 40,
			want:     "",
		},
		{
			name:     "single dependency renders dependsOn prefix",
			deps:     []string{"init"},
			maxWidth: 40,
			want:     "dependsOn: init",
		},
		{
			name:     "multiple dependencies join with comma and space",
			deps:     []string{"lint", "test"},
			maxWidth: 40,
			want:     "dependsOn: lint, test",
		},
		{
			name:     "exact fit width avoids ellipsis",
			deps:     []string{"lint", "test"},
			maxWidth: len("dependsOn: lint, test"),
			want:     "dependsOn: lint, test",
		},
		{
			name:     "overflow width truncates dependency list with ellipsis",
			deps:     []string{"lint", "test", "security-scan"},
			maxWidth: 22,
			want:     "dependsOn: lint, te...",
		},
		{
			name:     "tiny inner budget truncates without exceeding maxWidth",
			deps:     []string{"alpha", "beta"},
			maxWidth: 14,
			want:     "dependsOn: alp",
		},
		{
			name:     "very narrow budget below prefix length truncates cleanly",
			deps:     []string{"alpha"},
			maxWidth: 6,
			want:     "dep...",
		},
		{
			name:     "below minimum width returns empty string",
			deps:     []string{"alpha"},
			maxWidth: 3,
			want:     "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := formatDepChip(tc.deps, tc.maxWidth)
			assert.Equal(t, tc.want, got)
			assert.LessOrEqual(t, lipgloss.Width(got), tc.maxWidth)
		})
	}
}

func BenchmarkFormatAsGraph(b *testing.B) {
	nodes := []any{
		map[string]any{"id": "validate", "status": "succeeded", "duration": "120ms"},
		map[string]any{"id": "lint", "status": "succeeded", "duration": "450ms", "dependsOn": []any{"validate"}},
		map[string]any{"id": "unit-test", "status": "running", "duration": "1.8s", "dependsOn": []any{"validate"}},
		map[string]any{"id": "build-linux", "status": "pending", "dependsOn": []any{"lint", "unit-test"}},
		map[string]any{"id": "build-windows", "status": "pending", "dependsOn": []any{"lint", "unit-test"}},
		map[string]any{"id": "publish", "status": "pending", "dependsOn": []any{"build-linux", "build-windows"}},
	}
	cfg := &GraphDisplayConfig{
		IDField:        "id",
		DependsOnField: "dependsOn",
		StatusField:    "status",
		SubtitleField:  "duration",
	}
	styles := StylesFromColors(TableColors{})
	opts := GraphOptions{Width: 120, NoColor: true, Config: cfg}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = FormatAsGraphWith(nodes, opts, styles)
	}
}
