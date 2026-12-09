package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/oakwood-commons/kvx/internal/formatter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func samplePlanData() map[string]any {
	return map[string]any{
		"actions": []any{
			map[string]any{
				"id":          "validate-config",
				"status":      "run",
				"whatIf":      "Validate cluster configuration manifest",
				"fingerprint": "sha256:1111",
				"inputs": map[string]any{
					"manifestPath": "deploy/cluster.yaml",
					"strict":       true,
				},
			},
			map[string]any{
				"id":        "provision-db",
				"status":    "create",
				"whatIf":    "Provision primary database instance",
				"dependsOn": []any{"validate-config"},
				"when":      `_.tier == "prod"`,
				"deferred":  "connectionEndpoint",
				"inputs": map[string]any{
					"engine":    "postgres",
					"version":   "16",
					"storageGB": 100,
				},
				"children": []any{
					map[string]any{
						"id":     "seed-schema",
						"status": "update",
						"whatIf": "Apply initial SQL schema migrations",
						"inputs": map[string]any{
							"migrationDir": "migrations/",
						},
					},
				},
			},
			map[string]any{
				"id":        "legacy-cache",
				"status":    "skip",
				"whatIf":    "Skip legacy cache teardown",
				"dependsOn": []any{"provision-db"},
			},
		},
		"warnings": []any{
			"Database connectionEndpoint is deferred until apply",
		},
	}
}

func samplePlanSchema() *DisplaySchema {
	return &DisplaySchema{
		Version:         "v1",
		CollectionTitle: "Execution Plan",
		Plan: &PlanDisplayConfig{
			ActionsField: "actions",
			StatusField:  "status",
			SummaryField: "whatIf",
			SplitPreview: SplitPreviewAuto,
			SplitRatio:   0.45,
		},
	}
}

func TestPlanViewModel_NavigationSearchSplitAndDrill(t *testing.T) {
	t.Run("stage and action navigation including child actions and split-pane input preview", func(t *testing.T) {
		data := samplePlanData()
		schema := samplePlanSchema()

		m := InitialModel(data)
		m.Root = data
		m.Node = data
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 120
		m.WinHeight = 26
		m.DisplaySchema = schema
		m.syncSplitWidthState(120)
		m.updateViewMode(data)
		m.applyLayout(true)

		require.Equal(t, "plan", m.ViewMode)
		require.NotNil(t, m.PlanViewState)
		assert.Equal(t, 4, m.PlanViewState.ActionCount())
		assert.Equal(t, "validate-config", m.PlanViewState.SelectedActionID())
		assert.True(t, m.isSplitPreviewActive())

		// Initial split preview shows validate-config materialized inputs.
		entry := m.ensureSplitPreviewCached(66, true, nil)
		assert.Equal(t, "validate-config · inputs", entry.title)
		assert.Contains(t, joinLines(entry.lines), "manifestPath: deploy/cluster.yaml")

		// 'l' jumps to Phase 2 (provision-db), rendering materialized inputs in preview.
		_, res, _ := m.handlePlanViewKey("l")
		m = *res.(*Model)
		assert.Equal(t, "provision-db", m.PlanViewState.SelectedActionID())
		entry2 := m.ensureSplitPreviewCached(66, true, nil)
		assert.Equal(t, "provision-db · inputs", entry2.title)
		joined2 := joinLines(entry2.lines)
		assert.Contains(t, joined2, "engine: postgres")
		assert.Contains(t, joined2, "storageGB: 100")

		// 'j' steps into recursive child action (provision-db/seed-schema).
		_, res, _ = m.handlePlanViewKey("j")
		m = *res.(*Model)
		assert.Equal(t, "provision-db/seed-schema", m.PlanViewState.SelectedActionID())
		selChild, ok := m.PlanViewState.SelectedAction()
		require.True(t, ok)
		assert.Equal(t, "_.actions[1].children[0]", m.PlanViewState.ChildNavPath("", selChild))

		// Another 'j' crosses into Phase 3 (legacy-cache), which has no inputs.
		_, res, _ = m.handlePlanViewKey("j")
		m = *res.(*Model)
		assert.Equal(t, "legacy-cache", m.PlanViewState.SelectedActionID())
		entry3 := m.ensureSplitPreviewCached(66, true, nil)
		assert.Contains(t, joinLines(entry3.lines), "(no materialized inputs)")

		// 'g' returns to top; 'G' jumps to bottom.
		_, res, _ = m.handlePlanViewKey("g")
		m = *res.(*Model)
		assert.Equal(t, "validate-config", m.PlanViewState.SelectedActionID())
		_, res, _ = m.handlePlanViewKey("G")
		m = *res.(*Model)
		assert.Equal(t, "legacy-cache", m.PlanViewState.SelectedActionID())
	})

	t.Run("deep search filter raw toggle and drill-in recovery", func(t *testing.T) {
		data := samplePlanData()
		schema := samplePlanSchema()

		m := InitialModel(data)
		m.Root = data
		m.Node = data
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 100
		m.WinHeight = 24
		m.DisplaySchema = schema
		m.updateViewMode(data)
		m.applyLayout(true)

		// Deep search '/' matches nested migrationDir input on child action.
		_, res, _ := m.handlePlanViewKey("/")
		m = *res.(*Model)
		require.True(t, m.AdvancedSearchActive)
		for _, r := range "migrations/" {
			updated, _ := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			m = *updated.(*Model)
		}
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = *updated.(*Model)
		assert.False(t, m.AdvancedSearchActive)
		rendered := m.PlanViewState.Render(96, 20, true)
		assert.Contains(t, rendered, "seed-schema")
		assert.NotContains(t, rendered, "[run] validate-config")

		// Esc clears search query while staying in plan view.
		_, res, _ = m.handlePlanViewKey("esc")
		m = *res.(*Model)
		assert.Equal(t, "plan", m.ViewMode)
		assert.Equal(t, 4, m.PlanViewState.ActionCount())

		// Move to provision-db/seed-schema, toggle raw view 'v' and back, verifying selection survives.
		_, res, _ = m.handlePlanViewKey("l")
		m = *res.(*Model)
		_, res, _ = m.handlePlanViewKey("j")
		m = *res.(*Model)
		require.Equal(t, "provision-db/seed-schema", m.PlanViewState.SelectedActionID())

		menuActionToggleView(&m)
		assert.True(t, m.ShowRawView)
		assert.Equal(t, "", m.ViewMode)

		menuActionToggleView(&m)
		assert.False(t, m.ShowRawView)
		assert.Equal(t, "plan", m.ViewMode)
		assert.Equal(t, "provision-db/seed-schema", m.PlanViewState.SelectedActionID())

		// Enter drills into child action raw table; Esc returns to plan with same selection.
		_, res, _ = m.handlePlanViewKey("enter")
		m = *res.(*Model)
		assert.True(t, m.hasDrillOrigin("plan"))
		assert.Equal(t, "_.actions[1].children[0]", m.Path)

		backRes, _ := m.navigateBack()
		m = *backRes.(*Model)
		assert.False(t, m.hasDrillOrigin("plan"))
		assert.Equal(t, "plan", m.ViewMode)
		assert.Equal(t, "provision-db/seed-schema", m.PlanViewState.SelectedActionID())
	})

	t.Run("live updates preserve selected plan action", func(t *testing.T) {
		data := samplePlanData()
		schema := samplePlanSchema()

		m := InitialModel(data)
		m.Root = data
		m.Node = data
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 100
		m.WinHeight = 24
		m.DisplaySchema = schema
		m.updateViewMode(data)
		m.applyLayout(true)

		require.True(t, m.PlanViewState.SelectByID("provision-db"))
		updatedData := samplePlanData()
		m.applyLiveRootUpdate(updatedData)
		require.Equal(t, "plan", m.ViewMode)
		assert.Equal(t, "provision-db", m.PlanViewState.SelectedActionID())
	})

	t.Run("80 and 120 column snapshots keymap parity filter and drill-in", func(t *testing.T) {
		data := samplePlanData()
		schema := samplePlanSchema()
		schema.Detail = &DetailDisplayConfig{
			TitleField: "id",
			Sections: []DetailSection{
				{Title: "Summary", Fields: []string{"status", "whatIf"}, Layout: DisplayLayoutInline},
				{Title: "Inputs", Fields: []string{"inputs"}, Layout: DisplayLayoutTable},
			},
		}

		snap80 := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:   80,
			Height:  24,
			NoColor: true,
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snap80, "Execution Plan")
		assert.Contains(t, snap80, "plan: 1/4")
		for _, ln := range strings.Split(strings.TrimRight(snap80, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(ln), 80)
		}

		// 120-column split preview with Detail != nil renders detail sections.
		snap120 := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:     120,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"l<Tab>j"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snap120, "Summary")
		assert.Contains(t, snap120, "engine: postgres")
		for _, ln := range strings.Split(strings.TrimRight(snap120, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(ln), 120)
		}

		// Real-time f filter narrows actions to matching child + parent container.
		snapFilter := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:     96,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"fseed<Enter>"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapFilter, "seed-schema")
		assert.NotContains(t, snapFilter, "[run] validate-config")
		assert.Contains(t, snapFilter, "plan: 1/2 f:seed")

		// Drill into provision-db detail and toggle raw table.
		snapDrilledDetail := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:     96,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"l<Enter>"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapDrilledDetail, "provision-db")
		assert.Contains(t, snapDrilledDetail, "Provision primary database instance")

		snapDrilledRaw := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:     96,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"l<Enter>v"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapDrilledRaw, "whatIf")

		// KeyModeEmacs and KeyModeFunction navigation parity.
		for _, tc := range []struct {
			name    string
			mode    KeyMode
			keys    string
			wantSub string
		}{
			{name: "emacs", mode: KeyModeEmacs, keys: "<Right><Ctrl+N><Enter><Left>", wantSub: "plan: 3/4"},
			{name: "function", mode: KeyModeFunction, keys: "<Right><Down><Enter><Left>", wantSub: "plan: 3/4"},
		} {
			snap := RenderModelSnapshot(data, ModelSnapshotConfig{
				Width:     96,
				Height:    24,
				NoColor:   true,
				StartKeys: []string{tc.keys},
				Configure: func(m *Model) {
					m.DisplaySchema = schema
					m.KeyMode = tc.mode
				},
			})
			assert.Contains(t, snap, tc.wantSub, tc.name)
			assert.Contains(t, snap, "seed-schema", tc.name)
		}
	})

	t.Run("filtering parent action with non-matching children does not mutate base plan FlatIndex", func(t *testing.T) {
		data := samplePlanData()
		schema := samplePlanSchema()

		// Filter to provision-db (whose child seed-schema does not match "provision-db"),
		// then clear the filter and advance to seed-schema: selection count must remain 3/4.
		snapAfterFilterClear := RenderModelSnapshot(data, ModelSnapshotConfig{
			Width:     96,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"fprovision-db<Enter><Esc>lj"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapAfterFilterClear, "seed-schema")
		assert.Contains(t, snapAfterFilterClear, "plan: 3/4")
	})

	t.Run("viewport scrolls independently through tall actions and trailing warnings", func(t *testing.T) {
		tallData := map[string]any{
			"actions": []any{
				map[string]any{
					"id":     "tall-step",
					"status": "update",
					"whatIf": "Apply multi-line configuration bundle",
					"inputs": map[string]any{
						"k01": "v01", "k02": "v02", "k03": "v03", "k04": "v04",
						"k05": "v05", "k06": "v06", "k07": "v07", "k08": "v08",
						"k09": "v09", "k10": "v10",
					},
				},
				map[string]any{
					"id":        "second-step",
					"status":    "run",
					"dependsOn": []any{"tall-step"},
					"whatIf":    "Run post-configuration check",
				},
			},
			"warnings": []any{
				"Warning line one",
				"Warning line two",
				"Warning line three",
				"Warning line four",
				"FINAL-WARNING-SENTINEL",
			},
		}
		schema := &DisplaySchema{
			Version:         "v1",
			CollectionTitle: "Tall Plan",
			Plan: &PlanDisplayConfig{
				ActionsField:  "actions",
				MaxInputLines: 20,
			},
		}

		// Initial compact viewport shows Phase 1 header, not the final warning at the bottom.
		snapTop := RenderModelSnapshot(tallData, ModelSnapshotConfig{
			Width:   80,
			Height:  14,
			NoColor: true,
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapTop, "Phase 1")
		assert.NotContains(t, snapTop, "FINAL-WARNING-SENTINEL")

		// Pre-render startup key j scrolls within the tall first action before advancing to action 2.
		snapStepWithinTall := RenderModelSnapshot(tallData, ModelSnapshotConfig{
			Width:     80,
			Height:    14,
			NoColor:   true,
			StartKeys: []string{"j"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapStepWithinTall, "plan: 1/2")

		// Pressing G scrolls all the way to the bottom so the final warning is visible,
		// and Gh steps back to Phase 1 without staying pinned to maxScroll.
		snapBottom := RenderModelSnapshot(tallData, ModelSnapshotConfig{
			Width:     80,
			Height:    14,
			NoColor:   true,
			StartKeys: []string{"G"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapBottom, "FINAL-WARNING-SENTINEL")

		snapBackToTop := RenderModelSnapshot(tallData, ModelSnapshotConfig{
			Width:     80,
			Height:    14,
			NoColor:   true,
			StartKeys: []string{"Gh"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapBackToTop, "Phase 1")
		assert.Contains(t, snapBackToTop, "plan: 1/2")
		assert.NotContains(t, snapBackToTop, "FINAL-WARNING-SENTINEL")

		// PgDn also scrolls the viewport down without snapping back to line 0.
		snapPgDn := RenderModelSnapshot(tallData, ModelSnapshotConfig{
			Width:     80,
			Height:    14,
			NoColor:   true,
			StartKeys: []string{"<PgDn><PgDn><PgDn><PgDn><PgDn>"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapPgDn, "FINAL-WARNING-SENTINEL")
	})

	t.Run("item form opening from plan and detail views and scalar decoding", func(t *testing.T) {
		data := map[string]any{
			"actions": []any{
				map[string]any{
					"id":     "configure-db",
					"status": "update",
					"inputs": map[string]any{
						"apiToken": "real-credential-token",
						"payload":  `{"nestedKey":"nestedVal"}`,
					},
				},
			},
		}
		formCfg := &FormDisplayConfig{
			Title:       "Edit Action Inputs",
			ValuesField: "inputs",
			Fields: []FormFieldSchema{
				{Name: "apiToken", Type: "string", WriteOnly: true},
				{Name: "payload", Type: "string"},
			},
		}

		// 1. Enter path (Detail == nil) opens item form while masking writeOnly input in the form UI.
		schemaNoDetail := &DisplaySchema{
			Version: "v1",
			Plan: &PlanDisplayConfig{
				ActionsField: "actions",
			},
			Form: formCfg,
		}
		mEnter := InitialModel(data)
		mEnter.Root = data
		mEnter.Node = data
		mEnter.NoColor = true
		mEnter.KeyMode = KeyModeVim
		mEnter.WinWidth = 96
		mEnter.WinHeight = 24
		mEnter.DisplaySchema = schemaNoDetail
		mEnter.updateViewMode(data)
		mEnter.applyLayout(true)
		ApplyStartupKeys(&mEnter, []string{"<Enter><Ctrl+s>"})
		require.NotNil(t, mEnter.FormResult)
		assert.Equal(t, "real-credential-token", mEnter.FormResult.Values["apiToken"])

		// 2. Plan hotkey path (<Ctrl+s> from plan when Detail != nil) opens item form.
		schemaWithDetail := &DisplaySchema{
			Version: "v1",
			Plan: &PlanDisplayConfig{
				ActionsField: "actions",
			},
			Detail: &DetailDisplayConfig{
				TitleField: "id",
			},
			Form: formCfg,
		}
		mHotkey := InitialModel(data)
		mHotkey.Root = data
		mHotkey.Node = data
		mHotkey.NoColor = true
		mHotkey.KeyMode = KeyModeVim
		mHotkey.WinWidth = 96
		mHotkey.WinHeight = 24
		mHotkey.DisplaySchema = schemaWithDetail
		mHotkey.updateViewMode(data)
		mHotkey.applyLayout(true)
		ApplyStartupKeys(&mHotkey, []string{"<Ctrl+s>"})
		require.Equal(t, "form", mHotkey.ViewMode)
		require.NotNil(t, mHotkey.FormViewState)
		formRendered := mHotkey.FormViewState.Render(96, 20, true)
		assert.NotContains(t, formRendered, "real-credential-token")
		ApplyStartupKeys(&mHotkey, []string{"<Ctrl+s>"})
		require.NotNil(t, mHotkey.FormResult)
		assert.Equal(t, "real-credential-token", mHotkey.FormResult.Values["apiToken"])

		// 3. Decoding JSON scalar leaf inputs.payload mutates Root so child navigation enters nestedKey.
		decodeData := map[string]any{
			"actions": []any{
				map[string]any{
					"id":     "configure-db",
					"status": "update",
					"inputs": map[string]any{
						"payload": `{"nestedKey":"nestedVal"}`,
					},
				},
			},
		}
		snapDecoded := RenderModelSnapshot(decodeData, ModelSnapshotConfig{
			Width:     96,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"<Enter>/payload<Enter><Right>j<Enter><Enter>"},
			Configure: func(m *Model) {
				m.DisplaySchema = &DisplaySchema{
					Version: "v1",
					Plan: &PlanDisplayConfig{
						ActionsField: "actions",
					},
				}
				m.KeyMode = KeyModeVim
				m.AllowDecode = true
			},
		})
		assert.Contains(t, snapDecoded, "nestedVal")
	})
}

func TestPlanView_HiddenChildFieldExcludedFromParentRawSearch(t *testing.T) {
	t.Run("default children and custom nested childrenField do not leak hidden child fields via parent raw search", func(t *testing.T) {
		hints := map[string]formatter.ColumnHint{
			"whatIf": {Hidden: true},
		}

		// Case 1: default children container.
		defaultChildData := map[string]any{
			"actions": []any{
				map[string]any{
					"id":     "parent-deploy",
					"status": "update",
					"whatIf": "Hidden parent summary token",
					"children": []any{
						map[string]any{
							"id":     "child-migrate",
							"status": "run",
							"whatIf": "HiddenChildDefaultSentinel",
						},
					},
				},
			},
		}
		snapDefault := RenderModelSnapshot(defaultChildData, ModelSnapshotConfig{
			Width:     96,
			Height:    20,
			NoColor:   true,
			StartKeys: []string{"/HiddenChildDefaultSentinel<Enter>"},
			Configure: func(m *Model) {
				m.DisplaySchema = &DisplaySchema{
					Version: "v1",
					Plan:    &PlanDisplayConfig{ActionsField: "actions"},
				}
				m.ColumnHints = hints
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapDefault, "(no matches)")
		assert.Contains(t, snapDefault, "plan: 0/0")
		assert.NotContains(t, snapDefault, "parent-deploy")
		assert.NotContains(t, snapDefault, "child-migrate")

		// Case 2: custom nested childrenField ("spec.subSteps") omits subSteps from parent raw search
		// while preserving sibling fields under "spec" (e.g. spec.owner).
		customChildData := map[string]any{
			"actions": []any{
				map[string]any{
					"id":     "parent-orchestrate",
					"status": "update",
					"spec": map[string]any{
						"owner": "platform-runtime",
						"subSteps": []any{
							map[string]any{
								"id":     "substep-seed",
								"status": "create",
								"whatIf": "HiddenChildNestedSentinel",
							},
						},
					},
				},
			},
		}
		customSchema := &DisplaySchema{
			Version: "v1",
			Plan: &PlanDisplayConfig{
				ActionsField:  "actions",
				ChildrenField: "spec.subSteps",
			},
		}
		snapHidden := RenderModelSnapshot(customChildData, ModelSnapshotConfig{
			Width:     96,
			Height:    20,
			NoColor:   true,
			StartKeys: []string{"/HiddenChildNestedSentinel<Enter>"},
			Configure: func(m *Model) {
				m.DisplaySchema = customSchema
				m.ColumnHints = hints
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapHidden, "(no matches)")
		assert.Contains(t, snapHidden, "plan: 0/0")
		assert.NotContains(t, snapHidden, "parent-orchestrate")
		assert.NotContains(t, snapHidden, "substep-seed")

		snapSibling := RenderModelSnapshot(customChildData, ModelSnapshotConfig{
			Width:     96,
			Height:    20,
			NoColor:   true,
			StartKeys: []string{"/platform-runtime<Enter>"},
			Configure: func(m *Model) {
				m.DisplaySchema = customSchema
				m.ColumnHints = hints
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapSibling, "parent-orchestrate")
		assert.NotContains(t, snapSibling, "(no matches)")
	})

	t.Run("hidden dependsOn preserves topological phases and cycle detection while omitting metadata and search text", func(t *testing.T) {
		hints := map[string]formatter.ColumnHint{
			"dependsOn": {Hidden: true},
		}
		planCfg := &PlanDisplayConfig{
			ActionsField: "actions",
			SplitPreview: SplitPreviewAuto,
			SplitRatio:   0.45,
		}
		depData := map[string]any{
			"actions": []any{
				map[string]any{
					"id":     "prepare-stage-one",
					"status": "create",
					"whatIf": "Bootstrap prerequisites",
				},
				map[string]any{
					"id":        "deploy-stage-two",
					"status":    "update",
					"whatIf":    "Roll out workload",
					"dependsOn": []any{"prepare-stage-one"},
					"inputs": map[string]any{
						"replicas": 2,
					},
				},
			},
		}

		staticOut := formatter.FormatAsPlan(depData, formatter.PlanOptions{
			Width:       80,
			NoColor:     true,
			Config:      planCfg,
			ColumnHints: hints,
		})
		assert.Contains(t, staticOut, "Phase 1")
		assert.Contains(t, staticOut, "Phase 2")
		assert.NotContains(t, staticOut, "dependsOn:")

		// Cycle detection also stays active when dependsOn is hidden.
		cycleData := map[string]any{
			"actions": []any{
				map[string]any{"id": "step-a", "status": "run", "dependsOn": []any{"step-b"}},
				map[string]any{"id": "step-b", "status": "run", "dependsOn": []any{"step-a"}},
			},
		}
		cyclePlan, cOK := formatter.BuildExecutionPlan(cycleData, planCfg, hints, true)
		require.True(t, cOK)
		require.NotEmpty(t, cyclePlan.Stages)
		assert.True(t, cyclePlan.Stages[len(cyclePlan.Stages)-1].Actions[0].IsCycle)

		// Split preview on Phase 2 action (j moves to deploy-stage-two) omits dependsOn.
		snapSplit := RenderModelSnapshot(depData, ModelSnapshotConfig{
			Width:     120,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"j"},
			Configure: func(m *Model) {
				m.DisplaySchema = &DisplaySchema{Version: "v1", Plan: planCfg}
				m.ColumnHints = hints
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapSplit, "Phase 1")
		assert.Contains(t, snapSplit, "Phase 2")
		assert.Contains(t, snapSplit, "deploy-stage-two · inputs")
		assert.NotContains(t, snapSplit, "dependsOn:")

		// Searching for "prepare-stage-one" matches only the Phase 1 action (plan: 1/1), not deploy-stage-two via hidden dependsOn.
		snapSearch := RenderModelSnapshot(depData, ModelSnapshotConfig{
			Width:     100,
			Height:    20,
			NoColor:   true,
			StartKeys: []string{"/prepare-stage-one<Enter>"},
			Configure: func(m *Model) {
				m.DisplaySchema = &DisplaySchema{Version: "v1", Plan: planCfg}
				m.ColumnHints = hints
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snapSearch, "prepare-stage-one")
		assert.NotContains(t, snapSearch, "deploy-stage-two")
	})

	t.Run("hidden name or explicit idField uses positional fallback for display and search while keeping internal IDs", func(t *testing.T) {
		// Case 1: {name: "hidden-name-sentinel", status: "run"} with name.Hidden = true.
		nameHints := map[string]formatter.ColumnHint{
			"name": {Hidden: true},
		}
		nameData := map[string]any{
			"actions": []any{
				map[string]any{
					"name":   "hidden-name-sentinel",
					"status": "run",
				},
			},
		}
		nameCfg := &PlanDisplayConfig{ActionsField: "actions"}
		staticName := formatter.FormatAsPlan(nameData, formatter.PlanOptions{
			Width:       80,
			NoColor:     true,
			Config:      nameCfg,
			ColumnHints: nameHints,
		})
		assert.Contains(t, staticName, "[run] action-1")
		assert.NotContains(t, staticName, "hidden-name-sentinel")

		for _, keySeq := range []string{"/hidden-name-sentinel<Enter>", "fhidden-name-sentinel<Enter>"} {
			snap := RenderModelSnapshot(nameData, ModelSnapshotConfig{
				Width:     96,
				Height:    18,
				NoColor:   true,
				StartKeys: []string{keySeq},
				Configure: func(m *Model) {
					m.DisplaySchema = &DisplaySchema{Version: "v1", Plan: nameCfg}
					m.ColumnHints = nameHints
					m.KeyMode = KeyModeVim
				},
			})
			assert.Contains(t, snap, "(no matches)", keySeq)
			assert.Contains(t, snap, "plan: 0/0", keySeq)
			assert.NotContains(t, snap, "[run] action-1", keySeq)
		}

		// Case 2: hidden explicit idField keeps internal dependency resolution while suppressing display, search, and filter.
		idHints := map[string]formatter.ColumnHint{
			"internalId": {Hidden: true},
			"dependsOn":  {Hidden: true},
		}
		idCfg := &PlanDisplayConfig{
			ActionsField: "actions",
			IDField:      "internalId",
		}
		idData := map[string]any{
			"actions": []any{
				map[string]any{
					"internalId": "hidden-explicit-id",
					"status":     "create",
					"whatIf":     "Provision network",
				},
				map[string]any{
					"internalId": "hidden-second-id",
					"label":      "deploy-app",
					"status":     "update",
					"dependsOn":  []any{"hidden-explicit-id"},
				},
			},
		}
		staticID := formatter.FormatAsPlan(idData, formatter.PlanOptions{
			Width:       80,
			NoColor:     true,
			Config:      idCfg,
			ColumnHints: idHints,
		})
		assert.Contains(t, staticID, "Phase 1")
		assert.Contains(t, staticID, "Phase 2")
		assert.Contains(t, staticID, "[create] action-1")
		assert.Contains(t, staticID, "[update] deploy-app")
		assert.NotContains(t, staticID, "hidden-explicit-id")
		assert.NotContains(t, staticID, "hidden-second-id")

		for _, keySeq := range []string{"/hidden-explicit-id<Enter>", "fhidden-explicit-id<Enter>"} {
			snap := RenderModelSnapshot(idData, ModelSnapshotConfig{
				Width:     96,
				Height:    18,
				NoColor:   true,
				StartKeys: []string{keySeq},
				Configure: func(m *Model) {
					m.DisplaySchema = &DisplaySchema{Version: "v1", Plan: idCfg}
					m.ColumnHints = idHints
					m.KeyMode = KeyModeVim
				},
			})
			assert.Contains(t, snap, "(no matches)", keySeq)
			assert.Contains(t, snap, "plan: 0/0", keySeq)
		}
	})
}

func BenchmarkPlanSnapshot(b *testing.B) {
	data := samplePlanData()
	schema := samplePlanSchema()
	cfg := ModelSnapshotConfig{
		Width:   120,
		Height:  26,
		NoColor: true,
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

func joinLines(lines []string) string {
	out := ""
	for i, l := range lines {
		if i > 0 {
			out += "\n"
		}
		out += l
	}
	return out
}
