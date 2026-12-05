package tui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oakwood-commons/kvx/pkg/core"
)

func TestParseSchema_BasicProperties(t *testing.T) {
	schema := `{
		"type": "object",
		"required": ["name", "id"],
		"properties": {
			"name": {
				"type": "string",
				"title": "Full Name",
				"maxLength": 30
			},
			"id": {
				"type": "integer"
			},
			"description": {
				"type": "string",
				"deprecated": true
			},
			"status": {
				"type": "string",
				"enum": ["active", "inactive", "pending"]
			}
		}
	}`

	hints, err := ParseSchema([]byte(schema))
	require.NoError(t, err)
	require.Len(t, hints, 4)

	// name: title→DisplayName, maxLength→MaxWidth, required→Priority+10
	assert.Equal(t, "Full Name", hints["name"].DisplayName)
	assert.Equal(t, 30, hints["name"].MaxWidth)
	assert.True(t, hints["name"].Priority >= 10, "required field should have priority >= 10")

	// id: integer→Align right, required→Priority+10
	assert.Equal(t, "right", hints["id"].Align)
	assert.True(t, hints["id"].Priority >= 10, "required field should have priority >= 10")

	// description: deprecated→Hidden
	assert.True(t, hints["description"].Hidden)

	// status: enum→MaxWidth (longest value "inactive" = 8)
	assert.Equal(t, 8, hints["status"].MaxWidth)
}

func TestParseSchema_NumberType(t *testing.T) {
	schema := `{
		"type": "object",
		"properties": {
			"price": {"type": "number"},
			"count": {"type": "integer"}
		}
	}`

	hints, err := ParseSchema([]byte(schema))
	require.NoError(t, err)

	assert.Equal(t, "right", hints["price"].Align)
	assert.Equal(t, "right", hints["count"].Align)
}

func TestParseSchema_FormatWidth(t *testing.T) {
	schema := `{
		"type": "object",
		"properties": {
			"created_at": {"type": "string", "format": "date-time"},
			"birthday": {"type": "string", "format": "date"},
			"email": {"type": "string", "format": "email"},
			"website": {"type": "string", "format": "uri"},
			"uid": {"type": "string", "format": "uuid"},
			"ip": {"type": "string", "format": "ipv4"}
		}
	}`

	hints, err := ParseSchema([]byte(schema))
	require.NoError(t, err)

	assert.Equal(t, 26, hints["created_at"].MaxWidth)
	assert.Equal(t, 10, hints["birthday"].MaxWidth)
	assert.Equal(t, 40, hints["email"].MaxWidth)
	assert.Equal(t, 60, hints["website"].MaxWidth)
	assert.Equal(t, 36, hints["uid"].MaxWidth)
	assert.Equal(t, 15, hints["ip"].MaxWidth)
}

func TestParseSchema_PropertyOrder(t *testing.T) {
	schema := `{
		"type": "object",
		"properties": {
			"a": {"type": "string"},
			"b": {"type": "string"},
			"c": {"type": "string"}
		}
	}`

	hints, err := ParseSchema([]byte(schema))
	require.NoError(t, err)

	// Properties listed first should have higher priority
	assert.Greater(t, hints["a"].Priority, hints["b"].Priority)
	assert.Greater(t, hints["b"].Priority, hints["c"].Priority)
}

func TestParseSchema_EmptySchema(t *testing.T) {
	hints, err := ParseSchema([]byte(`{}`))
	require.NoError(t, err)
	assert.Empty(t, hints)
}

func TestParseSchema_InvalidJSON(t *testing.T) {
	_, err := ParseSchema([]byte(`not json`))
	assert.Error(t, err)
}

func TestParseSchema_ArrayItems(t *testing.T) {
	// Schema for an array of objects - properties come from "items"
	schema := `{
		"type": "array",
		"items": {
			"type": "object",
			"required": ["id"],
			"properties": {
				"id": {"type": "integer"},
				"label": {"type": "string", "maxLength": 20}
			}
		}
	}`

	hints, err := ParseSchema([]byte(schema))
	require.NoError(t, err)
	require.Len(t, hints, 2)

	assert.Equal(t, "right", hints["id"].Align)
	assert.Equal(t, 20, hints["label"].MaxWidth)
}

func TestParseSchema_MaxLengthWithHeaderFloor(t *testing.T) {
	// When both maxLength and enum are present, maxLength takes precedence.
	// The result is then floored at the header width to prevent truncation.
	schema := `{
		"type": "object",
		"properties": {
			"status": {
				"type": "string",
				"maxLength": 5,
				"enum": ["active", "inactive"]
			}
		}
	}`

	hints, err := ParseSchema([]byte(schema))
	require.NoError(t, err)

	// maxLength=5 would win over enum ("inactive"=8), but header
	// "status" (6 chars) is wider, so MaxWidth floors at 6.
	assert.Equal(t, 6, hints["status"].MaxWidth)
}

func TestParseSchema_MaxWidthFloorsAtHeaderWidth(t *testing.T) {
	// When enum-derived MaxWidth is narrower than the header (title or key),
	// MaxWidth should be bumped to the header width so the header is not truncated.
	schema := `{
		"type": "object",
		"properties": {
			"severity": {
				"type": "string",
				"title": "Severity",
				"enum": ["error", "warn", "info"]
			},
			"short": {
				"type": "string",
				"title": "S",
				"enum": ["longvalue"]
			}
		}
	}`

	hints, err := ParseSchema([]byte(schema))
	require.NoError(t, err)

	// "Severity" (8 chars) > max enum "error" (5 chars) → MaxWidth = 8
	assert.Equal(t, 8, hints["severity"].MaxWidth)
	// "S" (1 char) < max enum "longvalue" (9 chars) → MaxWidth stays 9
	assert.Equal(t, 9, hints["short"].MaxWidth)
}

func TestParseSchema_FlexAutoSet(t *testing.T) {
	schema := `{
		"type": "object",
		"properties": {
			"severity": {
				"type": "string",
				"enum": ["error", "warn", "info"]
			},
			"message": {
				"type": "string"
			},
			"count": {
				"type": "integer"
			},
			"timestamp": {
				"type": "string",
				"format": "date-time"
			}
		}
	}`

	hints, err := ParseSchema([]byte(schema))
	require.NoError(t, err)

	// severity has enum → MaxWidth set → not flex
	assert.False(t, hints["severity"].Flex, "enum column should not be flex")
	assert.Greater(t, hints["severity"].MaxWidth, 0)

	// message has no maxLength/enum/format → MaxWidth=0 → flex
	assert.True(t, hints["message"].Flex, "unconstrained string column should be flex")
	assert.Equal(t, 0, hints["message"].MaxWidth)

	// count is integer with no constraints → MaxWidth=0 → flex
	assert.True(t, hints["count"].Flex, "unconstrained integer column should be flex")

	// timestamp has format → MaxWidth set → not flex
	assert.False(t, hints["timestamp"].Flex, "format-constrained column should not be flex")
	assert.Greater(t, hints["timestamp"].MaxWidth, 0)
}

func TestParseSchema_HiddenColumnNotFlex(t *testing.T) {
	schema := `{
		"type": "object",
		"properties": {
			"name": { "type": "string" },
			"internal_code": {
				"type": "string",
				"deprecated": true
			}
		}
	}`

	hints, err := ParseSchema([]byte(schema))
	require.NoError(t, err)

	// name: no constraints, not hidden → flex
	assert.True(t, hints["name"].Flex, "visible unconstrained column should be flex")

	// internal_code: deprecated (hidden), no constraints → should NOT be flex
	assert.True(t, hints["internal_code"].Hidden, "deprecated column should be hidden")
	assert.False(t, hints["internal_code"].Flex, "hidden column should not be flex")
}

func TestParseSchema_SemanticFormatAndBounds(t *testing.T) {
	schema := `{
		"type": "array",
		"x-kvx-detail": {
			"titleField": "name",
			"sections": [
				{"fields": ["status", "cpu", "duration", "updatedAt"], "layout": "table"}
			]
		},
		"items": {
			"type": "object",
			"required": ["name"],
			"properties": {
				"name": {"type": "string"},
				"status": {"type": "string", "x-kvx-format": "status"},
				"cpu": {"type": "number", "minimum": 0, "maximum": 100, "x-kvx-format": "bar"},
				"duration": {"type": "string", "x-kvx-format": "duration"},
				"updatedAt": {"type": "string", "x-kvx-format": "relative-time"}
			}
		}
	}`

	hints, ds, err := ParseSchemaWithDisplay([]byte(schema))
	require.NoError(t, err)
	require.NotNil(t, ds)

	assert.Equal(t, "status", hints["status"].Format)
	assert.False(t, hints["status"].Flex)

	assert.Equal(t, "bar", hints["cpu"].Format)
	require.NotNil(t, hints["cpu"].Min)
	require.NotNil(t, hints["cpu"].Max)
	assert.InDelta(t, 0.0, *hints["cpu"].Min, 1e-9)
	assert.InDelta(t, 100.0, *hints["cpu"].Max, 1e-9)
	assert.False(t, hints["cpu"].Flex)

	assert.Equal(t, "duration", hints["duration"].Format)
	assert.Equal(t, "relative-time", hints["updatedAt"].Format)

	// DisplaySchema should also carry bridged ColumnHints for detail/list views
	require.NotEmpty(t, ds.ColumnHints)
	assert.Equal(t, "bar", ds.ColumnHints["cpu"].Format)
}

func TestParseSchema_SemanticFormatClearsRawMaxWidthCap(t *testing.T) {
	schemaJSON := []byte(`{
		"type": "object",
		"properties": {
			"load": {
				"type": "integer",
				"enum": [0, 50, 100],
				"minimum": 0,
				"maximum": 100,
				"x-kvx-format": "bar"
			}
		}
	}`)
	hints, err := ParseSchema(schemaJSON)
	require.NoError(t, err)
	assert.Equal(t, "bar", hints["load"].Format)
	assert.Equal(t, 0, hints["load"].MaxWidth, "expanding semantic format must not inherit narrow raw enum cap")
	assert.False(t, hints["load"].Flex)

	rendered := RenderTable([]map[string]any{{"load": 50}}, TableOptions{
		Width:       80,
		NoColor:     true,
		ColumnHints: hints,
	})
	assert.Contains(t, rendered, "50%")
	assert.NotContains(t, rendered, "#...")
}

func TestParseSchema_VendorColumnExtensions(t *testing.T) {
	tests := []struct {
		name   string
		schema string
		prop   string
		check  func(t *testing.T, hint ColumnHint)
	}{
		{
			name: "x-kvx-header overrides title",
			schema: `{
				"type": "object",
				"properties": {
					"id": {
						"type": "string",
						"title": "Identifier",
						"x-kvx-header": "ID"
					}
				}
			}`,
			prop: "id",
			check: func(t *testing.T, hint ColumnHint) {
				assert.Equal(t, "ID", hint.DisplayName)
			},
		},
		{
			name: "empty x-kvx-header keeps title",
			schema: `{
				"type": "object",
				"properties": {
					"id": {
						"type": "string",
						"title": "Identifier",
						"x-kvx-header": ""
					}
				}
			}`,
			prop: "id",
			check: func(t *testing.T, hint ColumnHint) {
				assert.Equal(t, "Identifier", hint.DisplayName)
			},
		},
		{
			name: "non-string x-kvx-header keeps title",
			schema: `{
				"type": "object",
				"properties": {
					"id": {
						"type": "string",
						"title": "Identifier",
						"x-kvx-header": 42
					}
				}
			}`,
			prop: "id",
			check: func(t *testing.T, hint ColumnHint) {
				assert.Equal(t, "Identifier", hint.DisplayName)
			},
		},
		{
			name: "x-kvx-maxWidth sets MaxWidth and clears auto-Flex",
			schema: `{
				"type": "object",
				"properties": {
					"summary": {
						"type": "string",
						"x-kvx-maxWidth": 24
					}
				}
			}`,
			prop: "summary",
			check: func(t *testing.T, hint ColumnHint) {
				assert.Equal(t, 24, hint.MaxWidth)
				assert.False(t, hint.Flex, "x-kvx-maxWidth > 0 must clear auto-Flex")
			},
		},
		{
			name: "x-kvx-maxWidth overrides maxLength format and semantic format reset",
			schema: `{
				"type": "object",
				"properties": {
					"elapsed": {
						"type": "string",
						"maxLength": 64,
						"x-kvx-format": "duration",
						"x-kvx-maxWidth": 12
					}
				}
			}`,
			prop: "elapsed",
			check: func(t *testing.T, hint ColumnHint) {
				assert.Equal(t, "duration", hint.Format)
				assert.Equal(t, 12, hint.MaxWidth)
				assert.False(t, hint.Flex)
			},
		},
		{
			name: "header min-width guard runs after x-kvx-header and x-kvx-maxWidth",
			schema: `{
				"type": "object",
				"properties": {
					"code": {
						"type": "string",
						"title": "Short",
						"x-kvx-header": "Status Classification",
						"x-kvx-maxWidth": 6
					}
				}
			}`,
			prop: "code",
			check: func(t *testing.T, hint ColumnHint) {
				assert.Equal(t, "Status Classification", hint.DisplayName)
				assert.Equal(t, len("Status Classification"), hint.MaxWidth)
				assert.False(t, hint.Flex)
			},
		},
		{
			name: "zero x-kvx-maxWidth ignored",
			schema: `{
				"type": "object",
				"properties": {
					"zeroCap": {
						"type": "string",
						"maxLength": 18,
						"x-kvx-maxWidth": 0
					}
				}
			}`,
			prop: "zeroCap",
			check: func(t *testing.T, hint ColumnHint) {
				assert.Equal(t, 18, hint.MaxWidth)
				assert.False(t, hint.Flex)
			},
		},
		{
			name: "negative x-kvx-maxWidth ignored",
			schema: `{
				"type": "object",
				"properties": {
					"negCap": {
						"type": "string",
						"maxLength": 18,
						"x-kvx-maxWidth": -4
					}
				}
			}`,
			prop: "negCap",
			check: func(t *testing.T, hint ColumnHint) {
				assert.Equal(t, 18, hint.MaxWidth)
				assert.False(t, hint.Flex)
			},
		},
		{
			name: "fractional x-kvx-maxWidth ignored",
			schema: `{
				"type": "object",
				"properties": {
					"fracCap": {
						"type": "string",
						"maxLength": 18,
						"x-kvx-maxWidth": 12.5
					}
				}
			}`,
			prop: "fracCap",
			check: func(t *testing.T, hint ColumnHint) {
				assert.Equal(t, 18, hint.MaxWidth)
				assert.False(t, hint.Flex)
			},
		},
		{
			name: "x-kvx-visible false hides column and clears Flex",
			schema: `{
				"type": "object",
				"properties": {
					"internalToken": {
						"type": "string",
						"x-kvx-visible": false
					}
				}
			}`,
			prop: "internalToken",
			check: func(t *testing.T, hint ColumnHint) {
				assert.True(t, hint.Hidden)
				assert.False(t, hint.Flex, "hidden column via x-kvx-visible: false must not be Flex")
			},
		},
		{
			name: "x-kvx-visible true overrides deprecated true and enables Flex when unconstrained",
			schema: `{
				"type": "object",
				"properties": {
					"legacyField": {
						"type": "string",
						"deprecated": true,
						"x-kvx-visible": true
					}
				}
			}`,
			prop: "legacyField",
			check: func(t *testing.T, hint ColumnHint) {
				assert.False(t, hint.Hidden, "x-kvx-visible: true must unhide deprecated column")
				assert.True(t, hint.Flex, "unhidden unconstrained column should become Flex")
			},
		},
		{
			name: "x-kvx-priority overrides required and declaration priority including zero and negative",
			schema: `{
				"type": "object",
				"required": ["alpha"],
				"properties": {
					"alpha": {
						"type": "string",
						"x-kvx-priority": -5
					}
				}
			}`,
			prop: "alpha",
			check: func(t *testing.T, hint ColumnHint) {
				assert.Equal(t, -5, hint.Priority)
			},
		},
		{
			name: "x-kvx-priority zero overrides positive derived priority",
			schema: `{
				"type": "object",
				"required": ["alpha"],
				"properties": {
					"alpha": {
						"type": "string",
						"x-kvx-priority": 0
					}
				}
			}`,
			prop: "alpha",
			check: func(t *testing.T, hint ColumnHint) {
				assert.Equal(t, 0, hint.Priority)
			},
		},
		{
			name: "x-kvx-format bytes sets Format and right-aligns even without numeric schema type",
			schema: `{
				"type": "object",
				"properties": {
					"size": {
						"x-kvx-format": "bytes"
					}
				}
			}`,
			prop: "size",
			check: func(t *testing.T, hint ColumnHint) {
				assert.Equal(t, "bytes", hint.Format)
				assert.Equal(t, "right", hint.Align)
				assert.Equal(t, 0, hint.MaxWidth)
				assert.False(t, hint.Flex)
			},
		},
		{
			name: "non-boolean x-kvx-visible ignored",
			schema: `{
				"type": "object",
				"properties": {
					"deprecatedField": {
						"type": "string",
						"deprecated": true,
						"x-kvx-visible": "true"
					}
				}
			}`,
			prop: "deprecatedField",
			check: func(t *testing.T, hint ColumnHint) {
				assert.True(t, hint.Hidden)
				assert.False(t, hint.Flex)
			},
		},
		{
			name: "fractional x-kvx-priority ignored keeping derived priority",
			schema: `{
				"type": "object",
				"required": ["alpha"],
				"properties": {
					"alpha": {
						"type": "string",
						"x-kvx-priority": 1.5
					}
				}
			}`,
			prop: "alpha",
			check: func(t *testing.T, hint ColumnHint) {
				assert.Equal(t, 11, hint.Priority)
			},
		},
		{
			name: "x-kvx-format bytes preserves integer right-alignment",
			schema: `{
				"type": "object",
				"properties": {
					"sizeBytes": {
						"type": "integer",
						"x-kvx-format": "bytes"
					}
				}
			}`,
			prop: "sizeBytes",
			check: func(t *testing.T, hint ColumnHint) {
				assert.Equal(t, "bytes", hint.Format)
				assert.Equal(t, "right", hint.Align)
				assert.False(t, hint.Flex)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hints, ds, err := ParseSchemaWithDisplay([]byte(tt.schema))
			require.NoError(t, err)
			assert.Nil(t, ds, "property-only x-kvx-* hints without top-level display extensions should leave DisplaySchema nil")
			h, ok := hints[tt.prop]
			require.True(t, ok, "missing hint for %q", tt.prop)
			tt.check(t, h)
		})
	}
}

func TestSchemaVendorKeysAndBytesFormat_EndToEndViews(t *testing.T) {
	schemaJSON := []byte(`{
		"type": "array",
		"x-kvx-collectionTitle": "Artifacts",
		"x-kvx-list": {
			"titleField": "name",
			"badgeFields": ["sizeBytes", "internalPath"],
			"secondaryFields": ["legacyDigest", "internalPath"],
			"splitPreview": "off"
		},
		"x-kvx-detail": {
			"titleField": "name",
			"sections": [
				{"title": "Metadata", "fields": ["name", "sizeBytes", "legacyDigest"], "layout": "table"}
			]
		},
		"items": {
			"type": "object",
			"required": ["name"],
			"properties": {
				"name": {
					"type": "string",
					"title": "Artifact Name",
					"x-kvx-header": "ARTIFACT",
					"x-kvx-maxWidth": 16,
					"x-kvx-priority": 10
				},
				"sizeBytes": {
					"type": "integer",
					"title": "Bytes",
					"x-kvx-header": "SIZE",
					"x-kvx-format": "bytes",
					"x-kvx-priority": 100
				},
				"internalPath": {
					"type": "string",
					"x-kvx-visible": false
				},
				"legacyDigest": {
					"type": "string",
					"deprecated": true,
					"x-kvx-visible": true,
					"x-kvx-header": "DIGEST",
					"x-kvx-priority": 5
				}
			}
		}
	}`)

	hints, ds, err := ParseSchemaWithDisplay(schemaJSON)
	require.NoError(t, err)
	require.NotNil(t, ds)

	rawItems := []map[string]any{
		{
			"name":         "cli-darwin-arm64.tar.gz",
			"sizeBytes":    2500000,
			"internalPath": "/var/cache/blobs/1",
			"legacyDigest": "sha256:abc",
		},
		{
			"name":         "checksums.txt",
			"sizeBytes":    932,
			"internalPath": "/var/cache/blobs/2",
			"legacyDigest": "sha256:def",
		},
	}

	// 1. Columnar table: priority orders SIZE (100) before ARTIFACT (10) before DIGEST (5),
	// hides internalPath, shows unhidden legacyDigest, caps ARTIFACT at 16 chars, and formats bytes.
	tableOut := RenderTable(rawItems, TableOptions{
		Width:       80,
		NoColor:     true,
		ColumnHints: hints,
	})
	assert.Contains(t, tableOut, "SIZE")
	assert.Contains(t, tableOut, "ARTIFACT")
	assert.Contains(t, tableOut, "DIGEST")
	assert.NotContains(t, tableOut, "internalPath")
	assert.NotContains(t, tableOut, "/var/cache/blobs")
	assert.Contains(t, tableOut, "2.5 MB")
	assert.Contains(t, tableOut, "932 B")
	assert.Contains(t, tableOut, "cli-darwin-ar...")
	assert.Less(t, strings.Index(tableOut, "SIZE"), strings.Index(tableOut, "ARTIFACT"), "higher x-kvx-priority column should appear first")

	// 2. Static card (-o card): formats sizeBytes as 2.5 MB and omits hidden internalPath.
	cardOut := RenderCard(rawItems[0], TableOptions{
		Width:       80,
		NoColor:     true,
		Schema:      ds,
		ColumnHints: hints,
	})
	assert.Contains(t, cardOut, "2.5 MB")
	assert.NotContains(t, cardOut, "/var/cache/blobs/1")

	// 3. List output: formats sizeBytes as 2.5 MB / 932 B and hides x-kvx-visible: false via ColumnHints.
	listOut := RenderList(rawItems, ListOptions{
		NoColor:     true,
		ColumnHints: hints,
	})
	assert.Contains(t, listOut, "2.5 MB")
	assert.Contains(t, listOut, "932 B")
	assert.NotContains(t, listOut, "/var/cache/blobs")

	// 4. Interactive TUI snapshot (with and without DisplaySchema) + CEL numeric filtering.
	root, err := core.LoadObject(rawItems)
	require.NoError(t, err)

	plainTableSnap := RenderSnapshot(root, Config{
		Width:       90,
		Height:      24,
		NoColor:     true,
		StartKeys:   []string{"<Right>"},
		ColumnHints: hints,
	})
	assert.Contains(t, plainTableSnap, "sizeBytes")
	assert.Contains(t, plainTableSnap, "2.5 MB")

	listSnap := RenderSnapshot(root, Config{
		Width:         90,
		Height:        24,
		NoColor:       true,
		DisplaySchema: ds,
		ColumnHints:   hints,
	})
	assert.Contains(t, listSnap, "2.5 MB")
	assert.Contains(t, listSnap, "932 B")
	assert.Contains(t, listSnap, "sha256:abc")
	assert.NotContains(t, listSnap, "/var/cache/blobs", "x-kvx-visible: false must hide badgeFields and secondaryFields in card-list snapshot")

	detailSnap := RenderSnapshot(root, Config{
		Width:         90,
		Height:        24,
		NoColor:       true,
		StartKeys:     []string{"<Right>"},
		DisplaySchema: ds,
		ColumnHints:   hints,
	})
	assert.Contains(t, detailSnap, "SIZE")
	assert.Contains(t, detailSnap, "2.5 MB")
	assert.NotContains(t, detailSnap, "/var/cache/blobs/1")

	engine, err := core.New()
	require.NoError(t, err)
	filtered, err := engine.EvaluateWhere("_.sizeBytes > 1000000", root)
	require.NoError(t, err)

	filteredSnap := RenderSnapshot(filtered, Config{
		Width:         90,
		Height:        24,
		NoColor:       true,
		InitialExpr:   "_.filter(x, x.sizeBytes > 1000000)",
		DisplaySchema: ds,
		ColumnHints:   hints,
	})
	assert.Contains(t, filteredSnap, "cli-darwin-arm64.tar.gz")
	assert.Contains(t, filteredSnap, "2.5 MB")
	assert.NotContains(t, filteredSnap, "checksums.txt")

	// Underlying JSON serialization remains numeric.
	encoded, err := json.Marshal(root)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"sizeBytes":2500000`)

	// Subtitle and graph optional display fields referencing x-kvx-visible: false are pruned.
	graphSchemaJSON := []byte(`{
		"type": "array",
		"x-kvx-list": {
			"titleField": "id",
			"subtitleField": "secretNote"
		},
		"x-kvx-graph": {
			"idField": "id",
			"statusField": "secretStatus",
			"subtitleField": "secretNote"
		},
		"items": {
			"type": "object",
			"properties": {
				"id": {"type": "string"},
				"secretNote": {"type": "string", "x-kvx-visible": false},
				"secretStatus": {"type": "string", "x-kvx-visible": false}
			}
		}
	}`)
	_, gds, err := ParseSchemaWithDisplay(graphSchemaJSON)
	require.NoError(t, err)
	require.NotNil(t, gds)
	assert.Empty(t, gds.List.SubtitleField)
	assert.Empty(t, gds.Graph.SubtitleField)
	assert.Empty(t, gds.Graph.StatusField)

	// Wrapped graph (nodesField) combined with x-kvx-list and x-kvx-detail retains
	// node-scoped visibility and format hints across both return values (hints and DisplaySchema)
	// rather than colliding wrapper properties, and trims whitespace around configured field names.
	wrappedGraphSchemaJSON := []byte(`{
		"type": "object",
		"x-kvx-list": {
			"titleField": "id",
			"badgeFields": ["sizeBytes", "status"]
		},
		"x-kvx-graph": {
			"nodesField": "actionPlan",
			"idField": "id",
			"statusField": " status ",
			"subtitleField": " summary "
		},
		"x-kvx-detail": {
			"titleField": "id",
			"sections": [
				{"title": "Node", "fields": ["id", "status", "summary", "sizeBytes"], "layout": "table"}
			]
		},
		"properties": {
			"status": {"type": "string"},
			"summary": {"type": "string", "x-kvx-visible": false},
			"sizeBytes": {"type": "string"},
			"wrapperSecret": {"type": "string", "x-kvx-visible": false},
			"actionPlan": {
				"type": "array",
				"items": {
					"type": "object",
					"properties": {
						"id": {"type": "string"},
						"status": {"type": "string", "x-kvx-visible": false},
						"summary": {"type": "string"},
						"sizeBytes": {"type": "integer", "x-kvx-format": "bytes"}
					}
				}
			}
		}
	}`)
	wrappedHints, wds, err := ParseSchemaWithDisplay(wrappedGraphSchemaJSON)
	require.NoError(t, err)
	require.NotNil(t, wds)
	// Both returned hints and DisplaySchema.ColumnHints stay strictly node-scoped even when x-kvx-list is also defined.
	assert.True(t, wrappedHints["status"].Hidden)
	assert.False(t, wrappedHints["summary"].Hidden)
	assert.Equal(t, "bytes", wrappedHints["sizeBytes"].Format)
	assert.NotContains(t, wrappedHints, "wrapperSecret")
	assert.Equal(t, []string{"sizeBytes"}, wds.List.BadgeFields)
	assert.Empty(t, wds.Graph.StatusField, "hidden node status (even padded with spaces) must be pruned despite visible root status")
	assert.Equal(t, " summary ", wds.Graph.SubtitleField, "visible node summary must not be pruned by hidden root summary")
	assert.True(t, wds.ColumnHints["status"].Hidden)
	assert.False(t, wds.ColumnHints["summary"].Hidden)
	assert.Equal(t, "bytes", wds.ColumnHints["sizeBytes"].Format)
	assert.NotContains(t, wds.ColumnHints, "wrapperSecret", "root-only wrapper hints must not leak into node-scoped DisplaySchema.ColumnHints")

	wrappedData, err := core.LoadObject(map[string]any{
		"status":        "wrapper-ok",
		"summary":       "wrapper-summary",
		"sizeBytes":     "raw-wrapper",
		"wrapperSecret": "top-secret",
		"actionPlan": []map[string]any{
			{
				"id":        "build",
				"status":    "secret-node-status",
				"summary":   "compile artifacts",
				"sizeBytes": 1500,
			},
		},
	})
	require.NoError(t, err)
	wrappedDetailSnap := RenderSnapshot(wrappedData, Config{
		Width:         90,
		Height:        24,
		NoColor:       true,
		StartKeys:     []string{"<Enter>"},
		DisplaySchema: wds,
		ColumnHints:   wrappedHints,
	})
	assert.Contains(t, wrappedDetailSnap, "1.5 KB", "node bytes format must survive Config{DisplaySchema, ColumnHints} merge")
	assert.Contains(t, wrappedDetailSnap, "compile artifacts")
	assert.NotContains(t, wrappedDetailSnap, "secret-node-status")

	// Wrapped graph with schemaless explicit nodesField ("tasks") must not fall back to a sibling
	// conventional wrapper ("nodes") or root properties.
	schemalessNodesJSON := []byte(`{
		"type": "object",
		"x-kvx-graph": {
			"nodesField": "tasks",
			"statusField": "status",
			"subtitleField": "summary"
		},
		"properties": {
			"status": {"type": "string", "x-kvx-visible": false},
			"summary": {"type": "string", "x-kvx-visible": false},
			"tasks": {"type": "array", "items": {"type": "object"}},
			"nodes": {
				"type": "array",
				"items": {
					"type": "object",
					"properties": {
						"status": {"type": "string", "x-kvx-visible": false},
						"summary": {"type": "string", "x-kvx-visible": false}
					}
				}
			}
		}
	}`)
	snHints, snds, err := ParseSchemaWithDisplay(schemalessNodesJSON)
	require.NoError(t, err)
	require.NotNil(t, snds)
	assert.Equal(t, "status", snds.Graph.StatusField)
	assert.Equal(t, "summary", snds.Graph.SubtitleField)
	assert.Empty(t, snHints)
	assert.Empty(t, snds.ColumnHints)
}
