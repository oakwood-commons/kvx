package ui

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSchemaDocExtractionAndRendering(t *testing.T) {
	t.Run("renders JSON Schema with properties required items defs and cyclic refs safely", func(t *testing.T) {
		schemaJSON := `{
			"$schema": "https://json-schema.org/draft/2020-12/schema",
			"type": "object",
			"required": ["endpoint", "tls"],
			"properties": {
				"endpoint": {
					"type": "string",
					"format": "uri",
					"minLength": 5,
					"maxLength": 255,
					"pattern": "^https://[a-z0-9.-]+$",
					"description": "Primary HTTPS endpoint for ` + "`remote`" + ` API requests.",
					"default": "https://api.example.com",
					"examples": ["https://staging.example.com"]
				},
				"retries": {
					"type": "integer",
					"minimum": 0,
					"maximum": 10,
					"default": 0,
					"description": "Maximum retry count when requests time out."
				},
				"verifyHost": {
					"type": "boolean",
					"default": false,
					"description": "Verify server hostname."
				},
				"mode": {
					"type": "string",
					"enum": ["strict", "permissive", "audit"],
					"description": "Validation mode."
				},
				"tls": {
					"$ref": "#/$defs/TLSConfig"
				},
				"backupTls": {
					"$ref": "#/$defs/TLSConfig"
				},
				"tree": {
					"$ref": "#/$defs/TreeNode"
				},
				"legacyFlag": {
					"type": "boolean",
					"deprecated": true
				}
			},
			"$defs": {
				"TLSConfig": {
					"type": "object",
					"required": ["certFile"],
					"properties": {
						"certFile": {
							"type": "string",
							"description": "PEM certificate path."
						},
						"cipherSuites": {
							"type": "array",
							"items": {
								"type": "string",
								"enum": ["TLS_AES_128_GCM_SHA256", "TLS_AES_256_GCM_SHA384"]
							},
							"uniqueItems": true
						}
					}
				},
				"TreeNode": {
					"type": "object",
					"required": ["id"],
					"properties": {
						"id": { "type": "string" },
						"parent": { "$ref": "#/$defs/TreeNode" },
						"children": {
							"type": "array",
							"items": { "$ref": "#/$defs/TreeNode" }
						}
					}
				}
			}
		}`

		out80 := RenderSchemaDocWith([]byte(schemaJSON), SchemaDocRenderOptions{
			Width:   80,
			NoColor: true,
			Title:   "Provider Input Schema",
		})
		assert.NotContains(t, out80, "\x1b")
		assert.Contains(t, out80, "Provider Input Schema")
		assert.Contains(t, out80, "endpoint <string> *")
		assert.Contains(t, out80, "Default: https://api.example.com")
		assert.Contains(t, out80, "Validation: format: uri, minLength: 5, maxLength: 255, pattern:")
		assert.Contains(t, out80, "Example: https://staging.example.com")
		assert.Contains(t, out80, "retries <integer>")
		assert.Contains(t, out80, "Default: 0")
		assert.Contains(t, out80, "verifyHost <boolean>")
		assert.Contains(t, out80, "Default: false")
		assert.Contains(t, out80, "Enum: strict, permissive, audit")
		assert.Contains(t, out80, "legacyFlag <boolean> (deprecated)")

		// Both sibling $refs to TLSConfig expand certFile, while cyclic TreeNode stops cleanly.
		assert.Equal(t, 2, strings.Count(out80, "certFile <string> *"))
		assert.Contains(t, out80, "parent <TreeNode (recursive)>")
		assert.Contains(t, out80, "children <[]TreeNode (recursive)>")

		for _, line := range strings.Split(strings.TrimRight(out80, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(line), 80, "line exceeded 80 cols: %q", line)
		}

		// Colored 120-column render
		out120 := RenderSchemaDocWith(schemaJSON, SchemaDocRenderOptions{
			Width:   120,
			NoColor: false,
		})
		assert.Contains(t, out120, "\x1b[")
		for _, line := range strings.Split(strings.TrimRight(out120, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(line), 120, "line exceeded 120 cols: %q", line)
		}
	})

	t.Run("renders pre-normalized Go structs slices maps and enforces MaxDepth", func(t *testing.T) {
		type FieldSpec struct {
			Name        string      `json:"name"`
			Type        string      `json:"type"`
			Required    bool        `json:"required"`
			Description string      `json:"description"`
			Default     any         `json:"default,omitempty"`
			Enum        []string    `json:"enum,omitempty"`
			Validation  string      `json:"validation,omitempty"`
			Example     any         `json:"example,omitempty"`
			Fields      []FieldSpec `json:"fields,omitempty"`
		}

		specs := []FieldSpec{
			{
				Name:        "host",
				Type:        "string",
				Required:    true,
				Description: "Target server hostname.",
				Default:     "localhost",
				Validation:  "non-empty hostname",
				Example:     "db.internal",
			},
			{
				Name:        "auth",
				Type:        "object",
				Description: "Authentication settings.",
				Fields: []FieldSpec{
					{
						Name: "method",
						Type: "string",
						Enum: []string{"token", "mtls"},
						Fields: []FieldSpec{
							{Name: "deepLeaf", Type: "string"},
						},
					},
				},
			},
		}

		// MaxDepth=1 truncates grandchildren cleanly.
		out := RenderSchemaDocWith(specs, SchemaDocRenderOptions{
			Width:    60,
			NoColor:  true,
			MaxDepth: 1,
		})
		assert.Contains(t, out, "host <string> *")
		assert.Contains(t, out, "Default: localhost")
		assert.Contains(t, out, "Validation: non-empty hostname")
		assert.Contains(t, out, "Example: db.internal")
		assert.Contains(t, out, "auth <object>")
		assert.Contains(t, out, "method <string>")
		assert.Contains(t, out, "Enum: token, mtls")
		assert.Contains(t, out, "... (nested properties omitted at max depth)")
		assert.NotContains(t, out, "deepLeaf")

		// MaxTextLines caps emitted body lines and appends a truncation notice with the remaining count.
		capped := RenderSchemaDocWith(specs, SchemaDocRenderOptions{
			Width:        60,
			NoColor:      true,
			MaxDepth:     1,
			MaxTextLines: 3,
		})
		cappedLines := strings.Split(strings.TrimRight(capped, "\n"), "\n")
		assert.Equal(t, 4, len(cappedLines))
		assert.Contains(t, cappedLines[len(cappedLines)-1], "more lines")

		// Direct map of property descriptors (without top-level "properties" wrapper).
		var propMap map[string]any
		require.NoError(t, json.Unmarshal([]byte(`{
			"timeout": {"type": "string", "default": "30s", "description": "Request timeout"},
			"port": {"type": "integer", "required": true, "minimum": 1, "maximum": 65535}
		}`), &propMap))
		mapOut := RenderSchemaDocWith(propMap, SchemaDocRenderOptions{Width: 80, NoColor: true})
		assert.Contains(t, mapOut, "port <integer> *")
		assert.Contains(t, mapOut, "Validation: min: 1, max: 65535")
		assert.Contains(t, mapOut, "timeout <string>")
	})

	t.Run("x-kvx-detail layout schema works in static card and interactive search and fold", func(t *testing.T) {
		schema := &DisplaySchema{
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Fields: []string{"version"}, Layout: DisplayLayoutInline},
					{Title: "Schema Properties", Fields: []string{"inputSchema"}, Layout: DisplayLayoutSchema},
				},
			},
		}
		providerObj := map[string]any{
			"name":    "http-provider",
			"version": "1.2.0",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []any{"url"},
				"properties": map[string]any{
					"url": map[string]any{
						"type":        "string",
						"description": "Request URL",
					},
					"headers": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"authorization": map[string]any{"type": "string"},
						},
					},
				},
			},
		}

		card := RenderDetailCard(providerObj, schema, StaticCardOptions{
			Width:    80,
			NoColor:  true,
			Bordered: true,
		})
		assert.Contains(t, card, "http-provider")
		assert.Contains(t, card, "Schema Properties")
		assert.Contains(t, card, "url <string> *")
		assert.Contains(t, card, "headers <object>")
		assert.Contains(t, card, "authorization <string>")

		// Standalone detail schema activates interactive detail mode at root and supports / search + Space fold.
		m := InitialModel(providerObj)
		m.Root = providerObj
		m.Node = providerObj
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 80
		m.WinHeight = 24
		m.DisplaySchema = schema
		m.updateViewMode(providerObj)
		m.applyLayout(true)

		require.Equal(t, "detail", m.ViewMode)
		require.NotNil(t, m.DetailViewState)
		assert.True(t, m.DetailViewState.HandlesSearch())

		// Space collapses nested headers.authorization, second Space expands it back.
		_, resModel, _ := m.handleDetailViewKey(" ")
		m = *resModel.(*Model)
		foldedView := m.DetailViewState.Render(80, 20, true)
		assert.Contains(t, foldedView, "▸ headers <object> [1 fields]")
		assert.NotContains(t, foldedView, "authorization <string>")

		_, resModel, _ = m.handleDetailViewKey(" ")
		m = *resModel.(*Model)
		expandedView := m.DetailViewState.Render(80, 20, true)
		assert.Contains(t, expandedView, "authorization <string>")

		// / search filters properties and Esc clears search without leaving detail mode.
		_, resModel, _ = m.handleDetailViewKey("/")
		m = *resModel.(*Model)
		require.True(t, m.AdvancedSearchActive)
		for _, r := range "authorization" {
			updated, _ := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			m = *updated.(*Model)
		}
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = *updated.(*Model)
		assert.False(t, m.AdvancedSearchActive)
		filteredView := m.DetailViewState.Render(80, 20, true)
		assert.Contains(t, filteredView, "authorization <string>")
		assert.NotContains(t, filteredView, "url <string> *")

		_, resModel, _ = m.handleDetailViewKey("esc")
		m = *resModel.(*Model)
		assert.Equal(t, "detail", m.ViewMode)
		assert.Empty(t, m.DetailViewState.SearchQuery)
	})

	t.Run("cyclic nullable anyOf ref terminates and narrow colored vs plain headers wrap identically", func(t *testing.T) {
		cyclicNullable := map[string]any{
			"type": "object",
			"properties": map[string]any{
				"node": map[string]any{
					"anyOf": []any{
						map[string]any{"$ref": "#/$defs/LoopNode"},
						map[string]any{"type": "null"},
					},
					"description": "Nullable recursive node.",
				},
			},
			"$defs": map[string]any{
				"LoopNode": map[string]any{
					"anyOf": []any{
						map[string]any{"$ref": "#/$defs/LoopNode"},
						map[string]any{"type": "null"},
					},
				},
			},
		}
		plainCyclic := RenderSchemaDocWith(cyclicNullable, SchemaDocRenderOptions{Width: 60, NoColor: true})
		assert.Contains(t, plainCyclic, "node")
		assert.Contains(t, plainCyclic, "Nullable recursive node.")

		narrowSchema := map[string]any{
			"type":     "object",
			"required": []any{"configurationIdentifier"},
			"properties": map[string]any{
				"configurationIdentifier": map[string]any{
					"type":        "string",
					"deprecated":  true,
					"description": "Long identifier property to verify narrow token wrapping.",
				},
			},
		}
		plainNarrow := RenderSchemaDocWith(narrowSchema, SchemaDocRenderOptions{Width: 22, NoColor: true})
		colorNarrow := RenderSchemaDocWith(narrowSchema, SchemaDocRenderOptions{Width: 22, NoColor: false})
		plainLines := strings.Split(strings.TrimRight(plainNarrow, "\n"), "\n")
		colorLines := strings.Split(strings.TrimRight(colorNarrow, "\n"), "\n")
		assert.Equal(t, len(plainLines), len(colorLines))
		for _, ln := range colorLines {
			assert.LessOrEqual(t, lipgloss.Width(ln), 22, "colored line exceeded 22 cols: %q", ln)
		}
	})

	t.Run("80 and 120 column snapshots intersect search and filter and preserve folds across raw toggle", func(t *testing.T) {
		providerObj := map[string]any{
			"name":    "http-client",
			"version": "v2.1.0",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []any{"url"},
				"properties": map[string]any{
					"url": map[string]any{
						"type":        "string",
						"description": "Endpoint URL",
					},
					"headers": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"authorization": map[string]any{
								"type":        "string",
								"description": "Auth header token",
							},
							"userAgent": map[string]any{
								"type":        "string",
								"description": "Custom user agent string",
							},
						},
					},
				},
			},
		}
		schema := &DisplaySchema{
			Version: "v1",
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Fields: []string{"version"}, Layout: DisplayLayoutInline},
					{Title: "Inputs", Fields: []string{"inputSchema"}, Layout: DisplayLayoutSchema},
				},
			},
		}

		// Intersect /headers<Enter> with fuser<Enter> -> keeps userAgent, excludes authorization and url!
		snap80 := RenderModelSnapshot(providerObj, ModelSnapshotConfig{
			Width:     80,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"/string<Enter>fuser<Enter>"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snap80, "userAgent <string>")
		assert.NotContains(t, snap80, "url <string> *")
		assert.Contains(t, snap80, "detail: 1/2 /string f:user")
		for _, ln := range strings.Split(strings.TrimRight(snap80, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(ln), 80)
		}

		// Fold with Space, toggle raw view twice (vv), and verify fold stays intact at 120 columns.
		snap120 := RenderModelSnapshot(providerObj, ModelSnapshotConfig{
			Width:     120,
			Height:    24,
			NoColor:   true,
			StartKeys: []string{"<Space>vvG"},
			Configure: func(m *Model) {
				m.DisplaySchema = schema
				m.KeyMode = KeyModeVim
			},
		})
		assert.Contains(t, snap120, "▸ headers <object> [2 fields]")
		assert.NotContains(t, snap120, "authorization <string>")
		for _, ln := range strings.Split(strings.TrimRight(snap120, "\n"), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(ln), 120)
		}
	})
}

func TestRenderSchemaDoc_MultiBranchObjectUnions(t *testing.T) {
	t.Run("renders root oneOf and nested anyOf object unions while intersecting required fields", func(t *testing.T) {
		var raw map[string]any
		err := json.Unmarshal([]byte(`{
			"oneOf": [
				{
					"type": "object",
					"required": ["kind", "host", "auth"],
					"properties": {
						"kind": {"type": "string", "description": "Endpoint transport kind"},
						"host": {"type": "string", "description": "TCP hostname"},
						"auth": {
							"anyOf": [
								{
									"type": "object",
									"required": ["scope", "token"],
									"properties": {
										"scope": {"type": "string", "description": "Authorization scope"},
										"token": {"type": "string", "description": "Bearer credential"}
									}
								},
								{
									"type": "object",
									"required": ["scope", "clientId"],
									"properties": {
										"scope": {"type": "string", "description": "Authorization scope"},
										"clientId": {"type": "string", "description": "OAuth client identifier"}
									}
								},
								{"type": "null"}
							]
						}
					}
				},
				{
					"type": "object",
					"required": ["kind", "socket"],
					"properties": {
						"kind": {"type": "string", "description": "Endpoint transport kind"},
						"socket": {"type": "string", "description": "Unix domain socket path"}
					}
				}
			]
		}`), &raw)
		require.NoError(t, err)

		rendered := RenderSchemaDocWith(raw, SchemaDocRenderOptions{Width: 90, NoColor: true})

		// Shared required field across all non-null root oneOf branches keeps '*'.
		assert.Contains(t, rendered, "kind <string> *")
		// Branch-specific required fields are NOT marked universally required.
		assert.Contains(t, rendered, "host <string>")
		assert.NotContains(t, rendered, "host <string> *")
		assert.Contains(t, rendered, "socket <string>")
		assert.NotContains(t, rendered, "socket <string> *")
		assert.Contains(t, rendered, "auth <object>")
		assert.NotContains(t, rendered, "auth <object> *")

		// Nested multi-branch anyOf (plus null) renders all union children and intersects required.
		assert.Contains(t, rendered, "scope <string> *")
		assert.Contains(t, rendered, "token <string>")
		assert.NotContains(t, rendered, "token <string> *")
		assert.Contains(t, rendered, "clientId <string>")
		assert.NotContains(t, rendered, "clientId <string> *")
	})
}

func BenchmarkRenderSchemaDoc(b *testing.B) {
	var raw map[string]any
	_ = json.Unmarshal([]byte(`{
		"type": "object",
		"required": ["endpoint", "tls"],
		"properties": {
			"endpoint": {"type": "string", "format": "uri", "description": "Primary HTTPS endpoint"},
			"retries": {"type": "integer", "minimum": 0, "maximum": 10, "default": 3},
			"tls": {
				"type": "object",
				"required": ["caBundle"],
				"properties": {
					"caBundle": {"type": "string", "description": "PEM bundle"},
					"cipherSuites": {"type": "array", "items": {"type": "string"}}
				}
			}
		}
	}`), &raw)
	opts := SchemaDocRenderOptions{Width: 80, NoColor: true, Title: "Provider Inputs"}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = RenderSchemaDocWith(raw, opts)
	}
}

func TestExtractSchemaDoc_NullableArrayAndMapUnionBranches(t *testing.T) {
	raw := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"itemsList": map[string]any{
				"anyOf": []any{
					map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"name": map[string]any{"type": "string"},
							},
						},
					},
					map[string]any{"type": "null"},
				},
			},
			"envMap": map[string]any{
				"oneOf": []any{
					map[string]any{
						"type": "object",
						"additionalProperties": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"endpoint": map[string]any{"type": "string"},
							},
						},
					},
					map[string]any{"type": "null"},
				},
			},
		},
	}

	fields := ExtractSchemaDocFields(raw, 4, nil)
	if len(fields) == 0 {
		t.Fatal("expected ExtractSchemaDocFields to return fields")
	}
	byName := make(map[string]SchemaDocField, len(fields))
	for _, f := range fields {
		byName[f.Name] = f
	}
	if len(byName["itemsList"].Children) != 1 || byName["itemsList"].Children[0].Name != "name" {
		t.Fatalf("expected nullable array branch child 'name', got %+v", byName["itemsList"].Children)
	}
	if len(byName["envMap"].Children) != 1 || byName["envMap"].Children[0].Name != "endpoint" {
		t.Fatalf("expected nullable map branch child 'endpoint', got %+v", byName["envMap"].Children)
	}
}
