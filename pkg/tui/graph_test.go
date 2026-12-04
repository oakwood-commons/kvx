package tui

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseGraphDisplaySchemaAndRenderFormatGraph(t *testing.T) {
	t.Run("ParseSchemaWithDisplay extracts x-kvx-graph and validates split options", func(t *testing.T) {
		schemaJSON := []byte(`{
			"$schema": "https://json-schema.org/draft/2020-12/schema",
			"type": "object",
			"x-kvx-collectionTitle": "Action Plan",
			"x-kvx-graph": {
				"nodesField": "actionPlan",
				"idField": "id",
				"labelField": "label",
				"dependsOnField": "dependsOn",
				"statusField": "status",
				"subtitleField": "duration",
				"splitPreview": "always",
				"splitRatio": 0.45
			},
			"properties": {
				"actionPlan": {
					"type": "array",
					"items": {
						"type": "object",
						"properties": {
							"status": { "type": "string", "x-kvx-format": "status" },
							"duration": { "type": "string", "x-kvx-format": "duration" }
						}
					}
				}
			}
		}`)

		hints, ds, err := ParseSchemaWithDisplay(schemaJSON)
		require.NoError(t, err)
		require.NotNil(t, ds)
		require.NotNil(t, ds.Graph)
		assert.Equal(t, "actionPlan", ds.Graph.NodesField)
		assert.Equal(t, "id", ds.Graph.IDField)
		assert.Equal(t, "label", ds.Graph.LabelField)
		assert.Equal(t, "dependsOn", ds.Graph.DependsOnField)
		assert.Equal(t, "status", ds.Graph.StatusField)
		assert.Equal(t, "duration", ds.Graph.SubtitleField)
		assert.Equal(t, SplitPreviewAlways, ds.Graph.SplitPreview)
		assert.InDelta(t, 0.45, ds.Graph.SplitRatio, 0.001)
		assert.Equal(t, "duration", hints["duration"].Format)
		assert.Equal(t, "status", hints["status"].Format)

		node := map[string]any{
			"actionPlan": []any{
				map[string]any{"id": "lint", "label": "Lint Code", "status": "succeeded", "duration": "90s"},
				map[string]any{"id": "build", "label": "Build Binary", "status": "running", "duration": "4s", "dependsOn": []any{"lint"}},
			},
		}
		rendered := Render(node, FormatGraph, TableOptions{
			Width:   96,
			NoColor: true,
			Schema:  ds,
		})
		assert.Contains(t, rendered, "Phase 1")
		assert.Contains(t, rendered, "Phase 2")
		assert.Contains(t, rendered, "Lint Code")
		assert.Contains(t, rendered, "1m 30s")
		assert.Contains(t, rendered, "[<- lint]")

		// Direct RenderGraph accepts public ColumnHint map from ParseSchemaWithDisplay, and FormatAuto selects graph.
		directRendered := RenderGraph(node, GraphOptions{
			Width:       96,
			NoColor:     true,
			Config:      ds.Graph,
			ColumnHints: hints,
		})
		assert.Equal(t, rendered, directRendered)

		autoRendered := Render(node, FormatAuto, TableOptions{
			Width:   96,
			NoColor: true,
			Schema:  ds,
		})
		assert.Equal(t, rendered, autoRendered)
	})

	t.Run("ParseDisplaySchema parses standalone graph and rejects invalid splitRatio", func(t *testing.T) {
		validDoc := []byte(`{
			"displaySchema": "v1",
			"graph": {
				"nodesField": "nodes",
				"statusField": "status"
			}
		}`)
		ds, err := ParseDisplaySchema(validDoc)
		require.NoError(t, err)
		require.NotNil(t, ds.Graph)
		assert.Equal(t, "nodes", ds.Graph.NodesField)

		badRatio := []byte(`{
			"displaySchema": "v1",
			"graph": { "splitRatio": 0.95 }
		}`)
		_, err = ParseDisplaySchema(badRatio)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "graph.splitRatio")

		badPreview := []byte(`{
			"displaySchema": "v1",
			"x-kvx-graph": { "splitPreview": "invalid" }
		}`)
		_, err = ParseDisplaySchema(badPreview)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "graph.splitPreview")
	})

	t.Run("Render FormatGraph supports zero-schema auto-detection", func(t *testing.T) {
		node := map[string]any{
			"nodes": map[string]any{
				"package": map[string]any{"dependsOn": []any{"compile"}, "status": "pending"},
				"compile": map[string]any{"status": "succeeded"},
			},
		}
		out := Render(node, FormatGraph, TableOptions{
			Width:   90,
			NoColor: true,
		})
		assert.Contains(t, out, "Phase 1")
		assert.Contains(t, out, "Phase 2")
		assert.Contains(t, out, "compile")
		assert.Contains(t, out, "package")
		assert.Contains(t, out, "[<- compile]")
	})

	t.Run("RunForm clears dsCopy.Graph so root form activates cleanly", func(t *testing.T) {
		schemaJSON := []byte(`{
			"$schema": "https://json-schema.org/draft/2020-12/schema",
			"type": "object",
			"x-kvx-graph": { "nodesField": "nodes" },
			"x-kvx-form": {
				"title": "Configure Workflow",
				"target": "run-workflow",
				"commandPrefix": "demo run"
			},
			"properties": {
				"env": { "type": "string", "default": "dev" }
			}
		}`)

		cfg := DefaultConfig()
		cfg.Width = 80
		cfg.Height = 24
		cfg.NoColor = true
		cfg.StartKeys = []string{"<Esc>"}

		var outBuf bytes.Buffer
		res, err := RunForm(map[string]any{"env": "prod"}, schemaJSON, cfg, WithIO(strings.NewReader(""), &outBuf)...)
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.False(t, res.Submitted)
		assert.Equal(t, "run-workflow", res.Target)
	})

	t.Run("wrapped graph schema extracts implicit form fields from node subschema before wrapper fallback", func(t *testing.T) {
		schemaJSON := []byte(`{
			"$schema": "https://json-schema.org/draft/2020-12/schema",
			"type": "object",
			"x-kvx-graph": { "nodesField": "actionPlan" },
			"x-kvx-detail": {
				"titleField": "id",
				"x-kvx-form": { "title": "Configure Detail Node" }
			},
			"x-kvx-form": { "title": "Configure Graph Node" },
			"properties": {
				"actionPlan": {
					"type": "array",
					"items": {
						"type": "object",
						"properties": {
							"timeout": { "type": "integer", "default": 30 },
							"retries": { "type": "integer", "default": 3 }
						}
					}
				}
			}
		}`)

		_, ds, err := ParseSchemaWithDisplay(schemaJSON)
		require.NoError(t, err)
		require.NotNil(t, ds)
		require.NotNil(t, ds.Form)
		require.Len(t, ds.Form.Fields, 2)
		assert.Equal(t, []string{"retries", "timeout"}, []string{ds.Form.Fields[0].Name, ds.Form.Fields[1].Name})

		require.NotNil(t, ds.Detail)
		require.NotNil(t, ds.Detail.Form)
		require.Len(t, ds.Detail.Form.Fields, 2)
		assert.Equal(t, []string{"retries", "timeout"}, []string{ds.Detail.Form.Fields[0].Name, ds.Detail.Form.Fields[1].Name})

		// Explicitly declared form fields must not be overwritten by node subschema properties.
		explicitSchemaJSON := []byte(`{
			"$schema": "https://json-schema.org/draft/2020-12/schema",
			"type": "object",
			"x-kvx-graph": { "nodesField": "actionPlan" },
			"x-kvx-form": {
				"title": "Explicit Form",
				"fields": [
					{ "name": "overrideFlag", "type": "boolean" }
				]
			},
			"properties": {
				"actionPlan": {
					"type": "array",
					"items": {
						"type": "object",
						"properties": {
							"timeout": { "type": "integer" }
						}
					}
				}
			}
		}`)

		_, explicitDS, err := ParseSchemaWithDisplay(explicitSchemaJSON)
		require.NoError(t, err)
		require.NotNil(t, explicitDS)
		require.NotNil(t, explicitDS.Form)
		require.Len(t, explicitDS.Form.Fields, 1)
		assert.Equal(t, "overrideFlag", explicitDS.Form.Fields[0].Name)

		// Literal dotted wrapper key ("action.plan") preserves node hints and implicit form fields.
		dottedSchemaJSON := []byte(`{
			"$schema": "https://json-schema.org/draft/2020-12/schema",
			"type": "object",
			"x-kvx-graph": {
				"nodesField": "action.plan",
				"statusField": "status",
				"subtitleField": "duration"
			},
			"x-kvx-form": { "title": "Configure Dotted Node" },
			"properties": {
				"action.plan": {
					"type": "array",
					"items": {
						"type": "object",
						"properties": {
							"status": { "type": "string", "x-kvx-format": "status" },
							"duration": { "type": "string", "x-kvx-format": "duration" },
							"timeout": { "type": "integer", "default": 45 }
						}
					}
				}
			}
		}`)
		dottedHints, dottedDS, err := ParseSchemaWithDisplay(dottedSchemaJSON)
		require.NoError(t, err)
		require.NotNil(t, dottedDS)
		assert.Equal(t, "status", dottedHints["status"].Format)
		assert.Equal(t, "duration", dottedHints["duration"].Format)
		require.NotNil(t, dottedDS.Form)
		require.Len(t, dottedDS.Form.Fields, 3)
		assert.Equal(t, []string{"duration", "status", "timeout"}, []string{
			dottedDS.Form.Fields[0].Name,
			dottedDS.Form.Fields[1].Name,
			dottedDS.Form.Fields[2].Name,
		})
	})

	t.Run("Config.Updates streams live snapshots in tui.Run and RenderSnapshot never blocks", func(t *testing.T) {
		unbuffered := make(chan any)
		cfgSnap := DefaultConfig()
		cfgSnap.Width = 84
		cfgSnap.Height = 20
		cfgSnap.NoColor = true
		cfgSnap.Updates = unbuffered
		cfgSnap.DisplaySchema = &DisplaySchema{
			Version: "v1",
			Graph:   &GraphDisplayConfig{StatusField: "status"},
		}
		initial := []any{
			map[string]any{"id": "lint", "status": "running"},
			map[string]any{"id": "build", "status": "pending", "dependsOn": []any{"lint"}},
		}
		snap := RenderSnapshot(initial, cfgSnap)
		assert.Contains(t, snap, "lint")
		assert.Contains(t, snap, "build")

		// Interactive tui.Run via pipe I/O receives live update, handles channel close, then quits on 'q'.
		inR, inW := io.Pipe()
		var outBuf bytes.Buffer
		updates := make(chan any, 2)

		cfgRun := DefaultConfig()
		cfgRun.Width = 84
		cfgRun.Height = 20
		cfgRun.NoColor = true
		cfgRun.Updates = updates
		cfgRun.DisplaySchema = cfgSnap.DisplaySchema

		doneErr := make(chan error, 1)
		go func() {
			doneErr <- Run(initial, cfgRun, WithIO(inR, &outBuf)...)
		}()

		updates <- []any{
			map[string]any{"id": "lint", "status": "succeeded"},
			map[string]any{"id": "build", "status": "succeeded", "dependsOn": []any{"lint"}},
		}
		close(updates)
		time.Sleep(40 * time.Millisecond)
		_, _ = inW.Write([]byte("q"))
		_ = inW.Close()

		select {
		case runErr := <-doneErr:
			require.NoError(t, runErr)
		case <-time.After(5 * time.Second):
			t.Fatal("tui.Run timed out after Updates channel closed")
		}
	})
}
