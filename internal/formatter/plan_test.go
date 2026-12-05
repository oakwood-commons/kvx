package formatter

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildAndRenderExecutionPlan(t *testing.T) {
	t.Run("phased topological plan with badges metadata inputs children and warnings", func(t *testing.T) {
		node := map[string]any{
			"actions": []any{
				map[string]any{
					"id":          "fetch-config",
					"label":       "fetch-config",
					"status":      "run",
					"whatIf":      "Fetch environment configuration from remote configuration service endpoint",
					"when":        `_.env != "local"`,
					"fingerprint": "sha256:8f3a1b2c",
					"inputs": map[string]any{
						"endpoint": "https://config.example.com/v1",
						"timeout":  "30s",
					},
				},
				map[string]any{
					"id":        "deploy-service",
					"status":    "create",
					"whatIf":    "Create workload deployment and service routes in target namespace",
					"dependsOn": []any{"fetch-config"},
					"when":      "_.deploy.enabled == true",
					"deferred":  []any{"imageDigest", "replicaCount"},
					"inputs": map[string]any{
						"namespace": "apps",
						"replicas":  3,
						"labels": map[string]any{
							"tier": "backend",
						},
					},
					"children": []any{
						map[string]any{
							"id":        "verify-rollout",
							"status":    "update",
							"whatIf":    "Wait for readiness probe convergence across pods",
							"dependsOn": []any{"deploy-service"},
						},
					},
				},
				map[string]any{
					"id":        "cleanup-legacy",
					"status":    "delete",
					"whatIf":    "Delete deprecated v1 ingress route",
					"dependsOn": []any{"deploy-service"},
				},
				map[string]any{
					"id":        "audit-noop",
					"status":    "noop",
					"whatIf":    "Audit policy already matches desired state",
					"dependsOn": []any{"fetch-config"},
				},
				map[string]any{
					"id":        "notify-webhook",
					"status":    "skip",
					"whatIf":    "Skip notification webhook because notifications are disabled",
					"when":      "_.notify == true",
					"dependsOn": []any{"deploy-service"},
				},
			},
			"warnings": []any{
				"Secret input \"apiToken\" will be resolved at execution time",
				map[string]any{
					"action":  "notify-webhook",
					"message": "Skipped because when expression evaluated to false",
				},
			},
		}

		// Verify 80-column NoColor rendering wraps cleanly and emits zero ANSI escapes.
		out80 := FormatAsPlanWith(node, PlanOptions{
			Width:   80,
			NoColor: true,
		}, CurrentRenderStyles())
		assert.NotContains(t, out80, "\x1b")
		assert.Contains(t, out80, "Phase 1")
		assert.Contains(t, out80, "Phase 2")
		assert.Contains(t, out80, "Phase 3")
		assert.Contains(t, out80, "[run] fetch-config:")
		assert.Contains(t, out80, "[create] deploy-service:")
		assert.Contains(t, out80, "[update] verify-rollout:")
		assert.Contains(t, out80, "[delete] cleanup-legacy:")
		assert.Contains(t, out80, "[noop] audit-noop:")
		assert.Contains(t, out80, "[skip] notify-webhook:")
		assert.Contains(t, out80, `when: _.env != "local"`)
		assert.Contains(t, out80, "dependsOn: fetch-config")
		assert.Contains(t, out80, "deferred: imageDigest, replicaCount")
		assert.Contains(t, out80, "fingerprint: sha256:8f3a1b2c")
		assert.Contains(t, out80, "inputs:")
		assert.Contains(t, out80, "endpoint: https://config.example.com/v1")
		assert.Contains(t, out80, "tier: backend")
		assert.Contains(t, out80, "Warnings")
		assert.Contains(t, out80, "! Secret input \"apiToken\" will be resolved at execution time")
		assert.Contains(t, out80, "! notify-webhook: Skipped because when expression evaluated to false")

		for _, line := range strings.Split(strings.TrimRight(out80, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(line), 80, "line exceeded 80 cols: %q", line)
		}

		// Verify 120-column colored rendering applies semantic styles and stays within 120 cols.
		out120Color := FormatAsPlanWith(node, PlanOptions{
			Width:   120,
			NoColor: false,
		}, CurrentRenderStyles())
		assert.Contains(t, out120Color, "\x1b[")
		assert.Contains(t, out120Color, "[run]")
		assert.Contains(t, out120Color, "[create]")
		assert.Contains(t, out120Color, "Warnings")
		for _, line := range strings.Split(strings.TrimRight(out120Color, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(line), 120, "colored line exceeded 120 cols: %q", line)
		}
	})

	t.Run("pre-grouped phases ShowInputs false MaxInputLines cap and duplicate child IDs", func(t *testing.T) {
		showInputs := true
		cfg := &PlanDisplayConfig{
			PhasesField:   "phases",
			ActionsField:  "steps",
			ShowInputs:    &showInputs,
			MaxInputLines: 2,
		}
		node := map[string]any{
			"phases": []any{
				map[string]any{
					"name": "Phase 1: Bootstrap",
					"steps": []any{
						map[string]any{
							"name":   "svc-a",
							"status": "run",
							"inputs": map[string]any{"a": 1, "b": 2, "c": 3, "d": 4},
							"children": []any{
								map[string]any{"name": "check", "status": "run"},
							},
						},
						map[string]any{
							"name":   "svc-b",
							"status": "run",
							"children": []any{
								map[string]any{"name": "check", "status": "skip"},
							},
						},
					},
				},
			},
		}

		plan, ok := BuildExecutionPlan(node, cfg, nil, true)
		require.True(t, ok)
		require.Len(t, plan.Stages, 1)
		assert.Equal(t, "Phase 1: Bootstrap", plan.Stages[0].Name)
		assert.Equal(t, 4, plan.TotalActions)
		flat := FlattenStageActions(plan.Stages[0].Actions)
		require.Len(t, flat, 4)
		assert.Equal(t, "svc-a/check", flat[1].ID)
		assert.Equal(t, "svc-b/check", flat[3].ID)

		rendered, ranges := RenderExecutionPlanWith(plan, PlanOptions{
			Width:      80,
			NoColor:    true,
			Config:     cfg,
			SelectedID: "svc-b/check",
		}, CurrentRenderStyles())
		assert.Contains(t, rendered, "... (2 more lines)")
		assert.Contains(t, rendered, "▸ [skip] check")
		assert.NotContains(t, rendered, "▸ [run] check")
		assert.Contains(t, ranges, "svc-a/check")
		assert.Contains(t, ranges, "svc-b/check")

		hideInputs := false
		cfgNoInputs := &PlanDisplayConfig{
			PhasesField:  "phases",
			ActionsField: "steps",
			ShowInputs:   &hideInputs,
		}
		renderedNoInputs, _ := RenderExecutionPlanWith(plan, PlanOptions{
			Width:   80,
			NoColor: true,
			Config:  cfgNoInputs,
		}, CurrentRenderStyles())
		assert.NotContains(t, renderedNoInputs, "inputs:")
	})

	t.Run("handles dependency cycles map-keyed plans and typed Go structs safely", func(t *testing.T) {
		type ActionSpec struct {
			ID        string   `json:"id"`
			Operation string   `json:"operation"`
			WhatIf    string   `json:"whatIf"`
			DependsOn []string `json:"dependsOn,omitempty"`
		}
		type PlanDoc struct {
			Actions  []ActionSpec `json:"actions"`
			Warnings []string     `json:"warnings"`
		}
		doc := PlanDoc{
			Actions: []ActionSpec{
				{ID: "init", Operation: "run", WhatIf: "Initialize workspace"},
				{ID: "alpha", Operation: "update", WhatIf: "Update alpha", DependsOn: []string{"init", "beta"}},
				{ID: "beta", Operation: "update", WhatIf: "Update beta", DependsOn: []string{"alpha"}},
			},
			Warnings: []string{"Detected circular dependency between alpha and beta"},
		}
		out := FormatAsPlanWith(doc, PlanOptions{Width: 80, NoColor: true}, CurrentRenderStyles())
		assert.Contains(t, out, "Phase 1")
		assert.Contains(t, out, "⚠ [cycle]")
		assert.Contains(t, out, "[update] alpha: Update alpha")
		assert.Contains(t, out, "[update] beta: Update beta")
		assert.Contains(t, out, "Warnings")

		// Map-keyed actions
		mapPlan := map[string]any{
			"actions": map[string]any{
				"deploy":  map[string]any{"action": "create", "dependsOn": []string{"compile"}, "whatIf": "Deploy binary"},
				"compile": map[string]any{"action": "run", "whatIf": "Compile source"},
			},
		}
		mapOut := FormatAsPlanWith(mapPlan, PlanOptions{Width: 80, NoColor: true}, CurrentRenderStyles())
		assert.Contains(t, mapOut, "[run] compile: Compile source")
		assert.Contains(t, mapOut, "[create] deploy: Deploy binary")
	})

	t.Run("IsPlanCollection preserves scalar and scalar-slice plain-text rules", func(t *testing.T) {
		cfg := &PlanDisplayConfig{ActionsField: "actions"}
		assert.False(t, IsPlanCollection(nil, cfg, true))
		assert.False(t, IsPlanCollection("plain-scalar", cfg, true))
		assert.False(t, IsPlanCollection(42, cfg, true))
		assert.False(t, IsPlanCollection(true, cfg, true))
		assert.False(t, IsPlanCollection([]byte("bytes"), cfg, true))
		assert.False(t, IsPlanCollection([]string{"a", "b"}, cfg, true))
		assert.False(t, IsPlanCollection([]any{"a", 1, true}, cfg, true))
		assert.False(t, IsPlanCollection([]any{}, cfg, true))

		assert.True(t, IsPlanCollection([]any{
			map[string]any{"id": "step1", "status": "run"},
		}, cfg, true))
		assert.True(t, IsPlanCollection(map[string]any{
			"actions":  []any{},
			"warnings": []any{"dry-run warning"},
		}, cfg, true))
	})

	t.Run("FilterPlanNodeWhere filters wrapped actions phases map-keyed items and children", func(t *testing.T) {
		onlyRun := func(items []any) ([]any, error) {
			var out []any
			for _, it := range items {
				if m, ok := it.(map[string]any); ok && m["status"] == "run" {
					out = append(out, it)
				}
			}
			return out, nil
		}

		wrapped := map[string]any{
			"actions": []any{
				map[string]any{"id": "a", "status": "run"},
				map[string]any{
					"id":     "b",
					"status": "skip",
					"children": []any{
						map[string]any{"id": "b-child", "status": "run"},
						map[string]any{"id": "b-skip", "status": "skip"},
					},
				},
			},
			"warnings": []any{"keep warning"},
		}
		filtered, handled, err := FilterPlanNodeWhere(wrapped, nil, true, onlyRun)
		require.NoError(t, err)
		require.True(t, handled)

		out := FormatAsPlanWith(filtered, PlanOptions{Width: 80, NoColor: true}, CurrentRenderStyles())
		assert.Contains(t, out, "[run] a")
		assert.Contains(t, out, "[run] b-child")
		assert.NotContains(t, out, "b-skip")
		assert.Contains(t, out, "keep warning")

		// Error propagation
		_, handled, err = FilterPlanNodeWhere(wrapped, nil, true, func([]any) ([]any, error) {
			return nil, fmt.Errorf("bad cel expr")
		})
		require.True(t, handled)
		require.Error(t, err)
	})

	t.Run("FilterPlanNodeWhere handles explicit phases nested plan wrappers and map-keyed actions", func(t *testing.T) {
		onlyCreate := func(items []any) ([]any, error) {
			var out []any
			for _, it := range items {
				if m, ok := it.(map[string]any); ok && m["status"] == "create" {
					out = append(out, it)
				}
			}
			return out, nil
		}

		phasedDoc := map[string]any{
			"phases": []any{
				map[string]any{
					"name": "Phase Alpha",
					"actions": []any{
						map[string]any{"id": "skip-me", "status": "skip"},
						map[string]any{"id": "create-net", "status": "create"},
					},
				},
				map[string]any{
					"name": "Phase Beta",
					"actions": []any{
						map[string]any{"id": "noop-me", "status": "noop"},
					},
				},
			},
			"warnings": []any{"phased warning"},
		}
		filteredPhases, handled, err := FilterPlanNodeWhere(phasedDoc, nil, true, onlyCreate)
		require.NoError(t, err)
		require.True(t, handled)
		outPhases := FormatAsPlanWith(filteredPhases, PlanOptions{Width: 80, NoColor: true}, CurrentRenderStyles())
		assert.Contains(t, outPhases, "Phase Alpha")
		assert.Contains(t, outPhases, "[create] create-net")
		assert.NotContains(t, outPhases, "skip-me")
		assert.NotContains(t, outPhases, "Phase Beta")
		assert.Contains(t, outPhases, "phased warning")

		nestedPlanDoc := map[string]any{
			"plan": map[string]any{
				"actions": []any{
					map[string]any{"id": "create-bucket", "status": "create"},
					map[string]any{"id": "skip-bucket", "status": "skip"},
				},
			},
		}
		filteredNested, handled, err := FilterPlanNodeWhere(nestedPlanDoc, nil, true, onlyCreate)
		require.NoError(t, err)
		require.True(t, handled)
		outNested := FormatAsPlanWith(filteredNested, PlanOptions{Width: 80, NoColor: true}, CurrentRenderStyles())
		assert.Contains(t, outNested, "[create] create-bucket")
		assert.NotContains(t, outNested, "skip-bucket")

		mapKeyedDoc := map[string]any{
			"actions": map[string]any{
				"svc-a": map[string]any{"status": "create", "whatIf": "Create svc-a"},
				"svc-b": map[string]any{"status": "skip", "whatIf": "Skip svc-b"},
			},
		}
		filteredMap, handled, err := FilterPlanNodeWhere(mapKeyedDoc, nil, true, onlyCreate)
		require.NoError(t, err)
		require.True(t, handled)
		outMap := FormatAsPlanWith(filteredMap, PlanOptions{Width: 80, NoColor: true}, CurrentRenderStyles())
		assert.Contains(t, outMap, "[create] svc-a")
		assert.NotContains(t, outMap, "svc-b")
	})

	t.Run("clamps narrow ANSI lines within width budget", func(t *testing.T) {
		doc := map[string]any{
			"actions": []any{
				map[string]any{
					"id":     "very-long-action-identifier-for-narrow-ansi-truncation",
					"status": "update",
					"whatIf": "Supercalifragilisticexpialidociousunbrokenplanword",
					"inputs": map[string]any{
						"nested": map[string]any{
							"publicEndpoint": "https://service.example.com/extremely/long/url/path",
						},
					},
				},
			},
		}

		narrowANSI := FormatAsPlanWith(doc, PlanOptions{Width: 20, NoColor: false}, CurrentRenderStyles())
		assert.Contains(t, narrowANSI, "\x1b[")
		for _, ln := range strings.Split(strings.TrimRight(narrowANSI, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(ln), 20, "line exceeded 20 cols: %q", ln)
		}
	})
}

func BenchmarkFormatAsPlan(b *testing.B) {
	actions := make([]any, 0, 24)
	for i := range 24 {
		var deps []any
		if i > 0 {
			deps = []any{fmt.Sprintf("step-%02d", i-1)}
		}
		actions = append(actions, map[string]any{
			"id":        fmt.Sprintf("step-%02d", i),
			"status":    "update",
			"whatIf":    "Reconcile target service deployment configuration and verify health probes",
			"dependsOn": deps,
			"when":      "_.enabled == true",
			"inputs": map[string]any{
				"replicas":  3,
				"namespace": "workloads",
			},
		})
	}
	doc := map[string]any{
		"actions":  actions,
		"warnings": []any{"Dry-run preview mode"},
	}
	opts := PlanOptions{
		Width:   100,
		NoColor: true,
		Config:  &PlanDisplayConfig{},
	}
	styles := CurrentRenderStyles()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = FormatAsPlanWith(doc, opts, styles)
	}
}

func TestExtractExecutionPlan_HiddenWarningsFieldOmitted(t *testing.T) {
	node := map[string]any{
		"warnings": []any{"root-hidden"},
		"actions": []any{
			map[string]any{
				"name":     "deploy",
				"warnings": []any{"action-hidden"},
			},
		},
	}
	hints := map[string]ColumnHint{
		"warnings": {Hidden: true},
	}
	plan, ok := BuildExecutionPlan(node, nil, hints, true)
	if !ok {
		t.Fatal("expected execution plan to be extracted")
	}
	if len(plan.Warnings) != 0 {
		t.Fatalf("expected hidden warnings to be omitted, got %v", plan.Warnings)
	}
}
