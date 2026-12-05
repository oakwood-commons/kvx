package tui

import (
	"bytes"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlanAndSchemaDocPublicAPI(t *testing.T) {
	t.Run("ParseSchemaWithDisplay extracts x-kvx-plan and layout schema", func(t *testing.T) {
		schemaJSON := []byte(`{
			"$schema": "https://json-schema.org/draft/2020-12/schema",
			"type": "object",
			"x-kvx-collectionTitle": "Dry-Run Plan",
			"x-kvx-plan": {
				"actionsField": "actions",
				"idField": "id",
				"labelField": "title",
				"statusField": "status",
				"summaryField": "whatIf",
				"whenField": "when",
				"dependsOnField": "dependsOn",
				"deferredField": "deferred",
				"fingerprintField": "fingerprint",
				"inputsField": "inputs",
				"childrenField": "children",
				"warningsField": "warnings",
				"showInputs": true,
				"maxInputLines": 6,
				"splitPreview": "always",
				"splitRatio": 0.45
			},
			"x-kvx-detail": {
				"titleField": "title",
				"sections": [
					{ "title": "Schema", "fields": ["inputSchema"], "layout": "schema" }
				]
			},
			"properties": {
				"actions": {
					"type": "array",
					"items": {
						"type": "object",
						"properties": {
							"status": { "type": "string", "x-kvx-format": "status" }
						}
					}
				}
			}
		}`)

		hints, ds, err := ParseSchemaWithDisplay(schemaJSON)
		require.NoError(t, err)
		require.NotNil(t, ds)
		require.NotNil(t, ds.Plan)
		assert.Equal(t, "actions", ds.Plan.ActionsField)
		assert.Equal(t, "title", ds.Plan.LabelField)
		assert.Equal(t, SplitPreviewAlways, ds.Plan.SplitPreview)
		assert.InDelta(t, 0.45, ds.Plan.SplitRatio, 0.001)
		assert.Equal(t, 6, ds.Plan.MaxInputLines)
		assert.Equal(t, "status", hints["status"].Format)
		require.NotNil(t, ds.Detail)
		assert.Equal(t, DisplayLayoutSchema, ds.Detail.Sections[0].Layout)

		planNode := map[string]any{
			"actions": []any{
				map[string]any{
					"id":          "step-1",
					"title":       "Prepare Environment",
					"status":      "run",
					"whatIf":      "Create temporary staging directory and validate credentials",
					"when":        "_.enabled == true",
					"fingerprint": "sha256:abcd",
					"inputs": map[string]any{
						"region": "us-east-1",
					},
				},
				map[string]any{
					"id":        "step-2",
					"title":     "Apply Deployment",
					"status":    "create",
					"whatIf":    "Roll out container image to cluster",
					"dependsOn": []any{"step-1"},
					"deferred":  "digest",
				},
			},
			"warnings": []any{"Dry-run mode: no cluster resources were mutated"},
		}

		outPlan := Render(planNode, FormatPlan, TableOptions{
			Width:   80,
			NoColor: true,
			Schema:  ds,
		})
		assert.NotContains(t, outPlan, "\x1b")
		assert.Contains(t, outPlan, "Phase 1")
		assert.Contains(t, outPlan, "Phase 2")
		assert.Contains(t, outPlan, "[run] Prepare Environment:")
		assert.Contains(t, outPlan, "[create] Apply Deployment:")
		assert.Contains(t, outPlan, "Warnings")

		directPlan := RenderPlan(planNode, PlanOptions{
			Width:       80,
			NoColor:     true,
			Config:      ds.Plan,
			ColumnHints: hints,
		})
		assert.Equal(t, outPlan, directPlan)

		// FormatAuto dispatches to FormatPlan when Schema.Plan matches, while keeping scalar/scalar-slice plain text intact!
		autoPlan := Render(planNode, FormatAuto, TableOptions{
			Width:   80,
			NoColor: true,
			Schema:  ds,
		})
		assert.Equal(t, outPlan, autoPlan)

		assert.Equal(t, "hello\n", Render("hello", FormatAuto, TableOptions{NoColor: true, Schema: ds}))
		assert.Equal(t, "42\n", Render(42, FormatAuto, TableOptions{NoColor: true, Schema: ds}))
		assert.Equal(t, "warn-a\nwarn-b\n", Render([]string{"warn-a", "warn-b"}, FormatAuto, TableOptions{NoColor: true, Schema: ds}))
		assert.Equal(t, "", Render([]any{}, FormatAuto, TableOptions{NoColor: true, Schema: ds}))

		// RenderSnapshot at 80 and 120 columns
		cfg80 := DefaultConfig()
		cfg80.Width = 80
		cfg80.Height = 22
		cfg80.NoColor = true
		cfg80.DisplaySchema = &DisplaySchema{
			Version:         "v1",
			CollectionTitle: "Dry-Run Plan",
			Plan:            ds.Plan,
		}
		snap80 := RenderSnapshot(planNode, cfg80)
		assert.Contains(t, snap80, "Dry-Run Plan")
		assert.Contains(t, snap80, "plan: 1/2")
		for _, ln := range strings.Split(strings.TrimRight(snap80, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(ln), 80)
		}

		cfg120 := cfg80
		cfg120.Width = 120
		cfg120.StartKeys = []string{"<Tab>"}
		snap120 := RenderSnapshot(planNode, cfg120)
		assert.Contains(t, snap120, "Materialized Inputs")
		assert.Contains(t, snap120, "Esc: plan")
		for _, ln := range strings.Split(strings.TrimRight(snap120, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(ln), 120)
		}
	})

	t.Run("ParseDisplaySchema validates plan options and RunForm clears Plan", func(t *testing.T) {
		validDoc := []byte(`{
			"displaySchema": "v1",
			"plan": {
				"actionsField": "actions",
				"splitPreview": "auto",
				"splitRatio": 0.5
			}
		}`)
		ds, err := ParseDisplaySchema(validDoc)
		require.NoError(t, err)
		require.NotNil(t, ds.Plan)
		assert.Equal(t, "actions", ds.Plan.ActionsField)

		_, err = ParseDisplaySchema([]byte(`{"displaySchema": "v1", "plan": {"splitRatio": 0.95}}`))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "plan.splitRatio")

		_, err = ParseDisplaySchema([]byte(`{"displaySchema": "v1", "x-kvx-plan": {"splitPreview": "bad"}}`))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "plan.splitPreview")

		// RunForm activates cleanly even if schema also declares x-kvx-plan.
		formAndPlan := []byte(`{
			"type": "object",
			"x-kvx-plan": { "actionsField": "actions" },
			"x-kvx-form": { "title": "Configure Plan", "target": "plan" },
			"properties": { "env": { "type": "string", "default": "dev" } }
		}`)
		cfg := DefaultConfig()
		cfg.Width = 80
		cfg.Height = 20
		cfg.NoColor = true
		cfg.StartKeys = []string{"<Esc>"}
		var outBuf bytes.Buffer
		res, err := RunForm(map[string]any{"env": "dev"}, formAndPlan, cfg, WithIO(strings.NewReader(""), &outBuf)...)
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.Equal(t, "plan", res.Target)
	})

	t.Run("RenderSchemaDoc renders JSON Schema and normalized descriptors", func(t *testing.T) {
		doc := RenderSchemaDoc(map[string]any{
			"type":     "object",
			"required": []any{"name"},
			"properties": map[string]any{
				"name": map[string]any{
					"type":        "string",
					"description": "Unique resource identifier.",
					"example":     "svc-prod",
				},
			},
		}, SchemaDocOptions{
			Width:   80,
			NoColor: true,
			Title:   "Resource Fields",
		})
		assert.NotContains(t, doc, "\x1b")
		assert.Contains(t, doc, "Resource Fields")
		assert.Contains(t, doc, "name <string> *")
		assert.Contains(t, doc, "Unique resource identifier.")
		assert.Contains(t, doc, "Example: svc-prod")
	})

	t.Run("snapshots schema detail at 80 and 120 cols", func(t *testing.T) {
		detailSchemaJSON := []byte(`{
			"type": "object",
			"x-kvx-detail": {
				"titleField": "name",
				"sections": [
					{ "title": "Parameters", "fields": ["inputSchema"], "layout": "schema" }
				]
			}
		}`)
		_, dsDetail, err := ParseSchemaWithDisplay(detailSchemaJSON)
		require.NoError(t, err)
		providerDoc := map[string]any{
			"name": "storage-provider",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []any{"bucket"},
				"properties": map[string]any{
					"bucket": map[string]any{"type": "string", "description": "Target bucket name"},
					"tls": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"caFile": map[string]any{"type": "string"},
						},
					},
				},
			},
		}
		for _, w := range []int{80, 120} {
			cfg := DefaultConfig()
			cfg.Width = w
			cfg.Height = 22
			cfg.NoColor = true
			cfg.DisplaySchema = dsDetail
			cfg.StartKeys = []string{"<Space>"}
			snap := RenderSnapshot(providerDoc, cfg)
			assert.Contains(t, snap, "bucket <string> *")
			assert.Contains(t, snap, "▸ tls <object> [1 fields]")
			for _, ln := range strings.Split(strings.TrimRight(snap, "\n"), "\n") {
				assert.LessOrEqual(t, lipgloss.Width(ln), w)
			}
		}
	})

	t.Run("coexisting graph and plan composed refs implicit phase wrappers and hidden fields", func(t *testing.T) {
		combinedSchema := []byte(`{
			"type": "object",
			"x-kvx-graph": { "nodesField": "nodes" },
			"x-kvx-plan": {
				"phasesField": "deploymentPhases",
				"statusField": "status",
				"summaryField": "whatIf"
			},
			"properties": {
				"deploymentPhases": {
					"type": "array",
					"items": {
						"type": "object",
						"properties": {
							"steps": {
								"type": "array",
								"items": {
									"type": "object",
									"properties": {
										"id": { "type": "string" },
										"title": { "type": "string", "x-kvx-visible": false },
										"status": { "type": "string", "x-kvx-visible": false },
										"whatIf": { "type": "string", "x-kvx-visible": false }
									}
								}
							}
						}
					}
				}
			}
		}`)

		hints, ds, err := ParseSchemaWithDisplay(combinedSchema)
		require.NoError(t, err)
		require.NotNil(t, ds)
		require.NotNil(t, ds.Plan)
		assert.True(t, hints["status"].Hidden)
		assert.True(t, hints["whatIf"].Hidden)

		planDoc := map[string]any{
			"deploymentPhases": []any{
				map[string]any{
					"name": "Phase One",
					"steps": []any{
						map[string]any{
							"id":     "sync-auth",
							"title":  "Hidden label sentinel",
							"status": "create",
							"whatIf": "Hidden summary sentinel",
							"inputs": map[string]any{
								"region": "us-west-2",
							},
						},
					},
				},
			},
		}

		rendered := Render(planDoc, FormatAuto, TableOptions{
			Width:   80,
			NoColor: true,
			Schema:  ds,
		})
		assert.Contains(t, rendered, "sync-auth")
		assert.Contains(t, rendered, "region: us-west-2")
		assert.NotContains(t, rendered, "Hidden summary sentinel")
		assert.NotContains(t, rendered, "Hidden label sentinel")
		assert.NotContains(t, rendered, "[create]")

		// Hidden whatIf/status must not be indexed into interactive search text either.
		cfg := DefaultConfig()
		cfg.Width = 80
		cfg.Height = 20
		cfg.NoColor = true
		cfg.DisplaySchema = ds
		cfg.StartKeys = []string{"/Hidden summary sentinel<Enter>"}
		snap := RenderSnapshot(planDoc, cfg)
		assert.Contains(t, snap, "(no matches)")
	})

	t.Run("chained refs explicit actionsField phase-array and direct-array action hint discovery", func(t *testing.T) {
		schemaJSON := []byte(`{
			"type": "object",
			"x-kvx-plan": {
				"actionsField": "actions",
				"statusField": "status"
			},
			"$defs": {
				"ActionAlias": {
					"$ref": "#/$defs/ActionBase"
				},
				"ActionBase": {
					"allOf": [
						{
							"properties": {
								"id": { "type": "string" },
								"status": { "type": "string" }
							}
						},
						{
							"properties": {
								"status": { "x-kvx-visible": false }
							}
						}
					]
				}
			},
			"properties": {
				"phases": {
					"type": "array",
					"items": {
						"type": "object",
						"properties": {
							"actions": {
								"type": "array",
								"items": {
									"type": "object",
									"properties": {
										"phaseOnlyField": { "type": "string" }
									}
								}
							}
						}
					}
				},
				"actions": {
					"type": "array",
					"items": { "$ref": "#/$defs/ActionAlias" }
				}
			}
		}`)

		hints, ds, err := ParseSchemaWithDisplay(schemaJSON)
		require.NoError(t, err)
		require.NotNil(t, ds)
		require.NotNil(t, ds.Plan)
		assert.True(t, hints["status"].Hidden)
		_, hasPhaseOnly := hints["phaseOnlyField"]
		assert.False(t, hasPhaseOnly)

		planDoc := map[string]any{
			"actions": []any{
				map[string]any{
					"id":     "deploy-api",
					"status": "update",
					"inputs": map[string]any{
						"replicas": 2,
					},
				},
			},
		}
		rendered := RenderPlan(planDoc, PlanOptions{
			Width:       80,
			NoColor:     true,
			Config:      ds.Plan,
			ColumnHints: hints,
		})
		assert.Contains(t, rendered, "deploy-api")
		assert.NotContains(t, rendered, "[update]")

		// Root phase-array schema both WITH actionsField: "actions" and WITHOUT actionsField.
		for _, planExt := range []string{`{"actionsField": "actions"}`, `{}`} {
			rootPhaseArraySchema := []byte(`{
				"type": "array",
				"x-kvx-plan": ` + planExt + `,
				"items": {
					"type": "object",
					"properties": {
						"name": { "type": "string" },
						"actions": {
							"type": "array",
							"items": {
								"type": "object",
								"properties": {
									"id": { "type": "string" },
									"whatIf": { "type": "string", "x-kvx-visible": false }
								}
							}
						}
					}
				}
			}`)
			phaseHints, dsPhase, pErr := ParseSchemaWithDisplay(rootPhaseArraySchema)
			require.NoError(t, pErr, planExt)
			require.NotNil(t, dsPhase, planExt)
			assert.True(t, phaseHints["whatIf"].Hidden, planExt)

			phaseData := []any{
				map[string]any{
					"name": "Phase 1",
					"actions": []any{
						map[string]any{
							"id":     "apply-bundle",
							"whatIf": "Hidden phase summary",
						},
					},
				},
			}
			phaseRendered := Render(phaseData, FormatAuto, TableOptions{Width: 80, NoColor: true, Schema: dsPhase})
			assert.NotContains(t, phaseRendered, "Hidden phase summary", planExt)
		}

		// Direct action-array schema with x-kvx-plan.actionsField: "actions" retains direct action hints.
		directArrayWithActionsField := []byte(`{
			"type": "array",
			"x-kvx-plan": { "actionsField": "actions" },
			"items": {
				"type": "object",
				"properties": {
					"id": { "type": "string" },
					"whatIf": {
						"allOf": [
							{ "$ref": "https://schemas.example.org/common.json#/$defs/Summary" },
							{ "type": "string", "x-kvx-visible": false }
						]
					}
				}
			}
		}`)
		directHints, dsDirect, dErr := ParseSchemaWithDisplay(directArrayWithActionsField)
		require.NoError(t, dErr)
		require.NotNil(t, dsDirect)
		assert.True(t, directHints["whatIf"].Hidden)

		// Map-keyed actions declared via explicit properties (actions.properties.<actionKey>) rather than additionalProperties.
		declaredPropsPlanSchema := []byte(`{
			"type": "object",
			"x-kvx-plan": { "actionsField": "actions" },
			"properties": {
				"actions": {
					"type": "object",
					"properties": {
						"deploy": {
							"type": "object",
							"properties": {
								"status": { "type": "string", "x-kvx-visible": false },
								"whatIf": { "type": "string" }
							}
						},
						"migrate": {
							"type": "object",
							"properties": {
								"status": { "type": "string", "x-kvx-visible": false },
								"whatIf": { "type": "string" }
							}
						}
					}
				}
			}
		}`)
		propMapHints, dsPropMap, pmErr := ParseSchemaWithDisplay(declaredPropsPlanSchema)
		require.NoError(t, pmErr)
		require.NotNil(t, dsPropMap)
		assert.True(t, propMapHints["status"].Hidden)

		propMapData := map[string]any{
			"actions": map[string]any{
				"deploy": map[string]any{
					"status": "create",
					"whatIf": "Deploy API service",
				},
				"migrate": map[string]any{
					"status": "update",
					"whatIf": "Run schema migrations",
				},
			},
		}
		propMapOut := RenderPlan(propMapData, PlanOptions{
			Width:       80,
			NoColor:     true,
			Config:      dsPropMap.Plan,
			ColumnHints: propMapHints,
		})
		assert.Contains(t, propMapOut, "deploy")
		assert.Contains(t, propMapOut, "Deploy API service")
		assert.NotContains(t, propMapOut, "[create]")
		assert.NotContains(t, propMapOut, "[update]")

		autoOut := Render(propMapData, FormatAuto, TableOptions{
			Width:   80,
			NoColor: true,
			Schema:  dsPropMap,
		})
		assert.Contains(t, autoOut, "deploy")
		assert.NotContains(t, autoOut, "[create]")
		assert.NotContains(t, autoOut, "[update]")

		snapCfg := DefaultConfig()
		snapCfg.Width = 80
		snapCfg.Height = 20
		snapCfg.NoColor = true
		snapCfg.DisplaySchema = dsPropMap
		snapCfg.ColumnHints = propMapHints
		snapCfg.StartKeys = []string{"/create<Enter>"}
		snapSearch := RenderSnapshot(propMapData, snapCfg)
		assert.Contains(t, snapSearch, "(no matches)")

		// Direct map-keyed plan (no actionsField) whose root includes an action named "steps"
		// with hidden status and an "inputs" object must not treat "steps" as a collection wrapper
		// or drop sibling action schemas.
		directMapWithStepsActionSchema := []byte(`{
			"type": "object",
			"x-kvx-plan": {},
			"properties": {
				"steps": {
					"type": "object",
					"properties": {
						"status": { "type": "string", "x-kvx-visible": false },
						"inputs": {
							"type": "object",
							"properties": {
								"region": { "type": "string" }
							}
						}
					}
				},
				"deploy": {
					"type": "object",
					"properties": {
						"status": { "type": "string", "x-kvx-visible": false },
						"whatIf": { "type": "string", "x-kvx-visible": false }
					}
				}
			}
		}`)
		directMapHints, dsDirectMap, dmErr := ParseSchemaWithDisplay(directMapWithStepsActionSchema)
		require.NoError(t, dmErr)
		require.NotNil(t, dsDirectMap)
		assert.True(t, directMapHints["status"].Hidden)
		assert.True(t, directMapHints["whatIf"].Hidden)

		directMapData := map[string]any{
			"steps": map[string]any{
				"status": "create",
				"inputs": map[string]any{
					"region": "us-east-1",
				},
			},
			"deploy": map[string]any{
				"status": "update",
				"whatIf": "HiddenSiblingSummaryToken",
			},
		}
		directMapAuto := Render(directMapData, FormatAuto, TableOptions{
			Width:   80,
			NoColor: true,
			Schema:  dsDirectMap,
		})
		assert.Contains(t, directMapAuto, "steps")
		assert.Contains(t, directMapAuto, "deploy")
		assert.Contains(t, directMapAuto, "region: us-east-1")
		assert.NotContains(t, directMapAuto, "[create]")
		assert.NotContains(t, directMapAuto, "[update]")
		assert.NotContains(t, directMapAuto, "HiddenSiblingSummaryToken")

		dmSnapCfg := DefaultConfig()
		dmSnapCfg.Width = 80
		dmSnapCfg.Height = 20
		dmSnapCfg.NoColor = true
		dmSnapCfg.DisplaySchema = dsDirectMap
		dmSnapCfg.ColumnHints = directMapHints
		dmSnapCfg.StartKeys = []string{"/create<Enter>"}
		dmSnap := RenderSnapshot(directMapData, dmSnapCfg)
		assert.Contains(t, dmSnap, "(no matches)")
	})
}
