package tui

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// ParseDisplaySchema (standalone document)
// ---------------------------------------------------------------------------

func TestParseDisplaySchema_Full(t *testing.T) {
	doc := `{
		"displaySchema": "v1",
		"icon": "📦",
		"collectionTitle": "Providers",
		"list": {
			"titleField": "name",
			"subtitleField": "description",
			"subtitleMaxLines": 2,
			"badgeFields": ["status", "type"],
			"secondaryFields": ["version", "maintainer"],
			"arrayStyle": "bullet"
		},
		"detail": {
			"titleField": "name",
			"hiddenFields": ["internal_id"],
			"sections": [
				{
					"title": "",
					"fields": ["version", "type", "status"],
					"layout": "inline"
				},
				{
					"title": "Description",
					"fields": ["description"],
					"layout": "paragraph"
				},
				{
					"title": "Tags",
					"fields": ["tags"],
					"layout": "tags"
				},
				{
					"title": "Details",
					"fields": ["maintainer", "resources"],
					"layout": "table"
				}
			]
		}
	}`

	ds, err := ParseDisplaySchema([]byte(doc))
	require.NoError(t, err)
	require.NotNil(t, ds)

	assert.Equal(t, "v1", ds.Version)
	assert.Equal(t, "📦", ds.Icon)
	assert.Equal(t, "Providers", ds.CollectionTitle)

	// List config
	require.NotNil(t, ds.List)
	assert.Equal(t, "name", ds.List.TitleField)
	assert.Equal(t, "description", ds.List.SubtitleField)
	assert.Equal(t, 2, ds.List.SubtitleMaxLines)
	assert.Equal(t, []string{"status", "type"}, ds.List.BadgeFields)
	assert.Equal(t, []string{"version", "maintainer"}, ds.List.SecondaryFields)
	assert.Equal(t, "bullet", ds.List.ArrayStyle)

	// Detail config
	require.NotNil(t, ds.Detail)
	assert.Equal(t, "name", ds.Detail.TitleField)
	assert.Equal(t, []string{"internal_id"}, ds.Detail.HiddenFields)
	require.Len(t, ds.Detail.Sections, 4)
	assert.Equal(t, "inline", ds.Detail.Sections[0].Layout)
	assert.Equal(t, "paragraph", ds.Detail.Sections[1].Layout)
	assert.Equal(t, "tags", ds.Detail.Sections[2].Layout)
	assert.Equal(t, "table", ds.Detail.Sections[3].Layout)
}

func TestParseDisplaySchema_Minimal(t *testing.T) {
	doc := `{
		"displaySchema": "v1",
		"list": {
			"titleField": "name"
		}
	}`

	ds, err := ParseDisplaySchema([]byte(doc))
	require.NoError(t, err)
	require.NotNil(t, ds)
	assert.Equal(t, "name", ds.List.TitleField)
	assert.Nil(t, ds.Detail)
	assert.Empty(t, ds.Icon)
}

func TestParseDisplaySchema_MissingKey(t *testing.T) {
	_, err := ParseDisplaySchema([]byte(`{"icon": "📦"}`))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "displaySchema")
}

func TestParseDisplaySchema_InvalidJSON(t *testing.T) {
	_, err := ParseDisplaySchema([]byte(`not json`))
	assert.Error(t, err)
}

func TestParseDisplaySchema_ListMissingTitleField(t *testing.T) {
	doc := `{
		"displaySchema": "v1",
		"list": {
			"subtitleField": "desc"
		}
	}`
	_, err := ParseDisplaySchema([]byte(doc))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "titleField")
}

func TestParseDisplaySchema_InvalidLayout(t *testing.T) {
	doc := `{
		"displaySchema": "v1",
		"detail": {
			"titleField": "name",
			"sections": [
				{"fields": ["a"], "layout": "fancy"}
			]
		}
	}`
	_, err := ParseDisplaySchema([]byte(doc))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "fancy")
}

func TestParseDisplaySchema_EmptySectionFields(t *testing.T) {
	doc := `{
		"displaySchema": "v1",
		"detail": {
			"titleField": "name",
			"sections": [
				{"fields": [], "layout": "table"}
			]
		}
	}`
	_, err := ParseDisplaySchema([]byte(doc))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "fields")
}

// ---------------------------------------------------------------------------
// ParseSchemaWithDisplay (JSON Schema with x-kvx-* extensions)
// ---------------------------------------------------------------------------

func TestParseSchemaWithDisplay_XKvxExtensions(t *testing.T) {
	schema := `{
		"type": "array",
		"x-kvx-icon": "🔧",
		"x-kvx-collectionTitle": "Services",
		"x-kvx-list": {
			"titleField": "name",
			"subtitleField": "desc",
			"badgeFields": ["status"]
		},
		"x-kvx-detail": {
			"titleField": "name",
			"sections": [
				{"fields": ["desc"], "layout": "paragraph"},
				{"fields": ["version", "status"], "layout": "inline"}
			]
		},
		"items": {
			"type": "object",
			"required": ["name"],
			"properties": {
				"name": {"type": "string", "title": "Service Name"},
				"desc": {"type": "string"},
				"version": {"type": "string"},
				"status": {"type": "string", "enum": ["active", "inactive"]}
			}
		}
	}`

	hints, ds, err := ParseSchemaWithDisplay([]byte(schema))
	require.NoError(t, err)

	// Column hints still work
	require.NotEmpty(t, hints)
	assert.Equal(t, "Service Name", hints["name"].DisplayName)
	assert.Equal(t, 8, hints["status"].MaxWidth) // "inactive" = 8

	// Display schema extracted
	require.NotNil(t, ds)
	assert.Equal(t, "🔧", ds.Icon)
	assert.Equal(t, "Services", ds.CollectionTitle)
	require.NotNil(t, ds.List)
	assert.Equal(t, "name", ds.List.TitleField)
	assert.Equal(t, "desc", ds.List.SubtitleField)
	assert.Equal(t, []string{"status"}, ds.List.BadgeFields)
	require.NotNil(t, ds.Detail)
	require.Len(t, ds.Detail.Sections, 2)
}

func TestParseSchemaWithDisplay_NoExtensions(t *testing.T) {
	schema := `{
		"type": "object",
		"properties": {
			"id": {"type": "integer"},
			"name": {"type": "string"}
		}
	}`

	hints, ds, err := ParseSchemaWithDisplay([]byte(schema))
	require.NoError(t, err)
	require.NotEmpty(t, hints)
	assert.Nil(t, ds, "no x-kvx-* extensions → nil display schema")
}

func TestParseSchemaWithDisplay_BackwardCompatible(t *testing.T) {
	// ParseSchema should still work and return same hints
	schema := `{
		"type": "object",
		"required": ["id"],
		"properties": {
			"id": {"type": "integer"},
			"label": {"type": "string", "maxLength": 20}
		}
	}`

	hintsOld, err := ParseSchema([]byte(schema))
	require.NoError(t, err)

	hintsNew, ds, err := ParseSchemaWithDisplay([]byte(schema))
	require.NoError(t, err)
	assert.Nil(t, ds)
	assert.Equal(t, hintsOld, hintsNew)
}

func TestParseSchemaWithDisplay_ObjectLevelExtensions(t *testing.T) {
	// x-kvx-* on a type=object schema (not array)
	schema := `{
		"type": "object",
		"x-kvx-icon": "👤",
		"x-kvx-collectionTitle": "User",
		"x-kvx-detail": {
			"titleField": "fullName",
			"sections": [
				{"fields": ["email", "phone"], "layout": "table"}
			]
		},
		"properties": {
			"fullName": {"type": "string"},
			"email": {"type": "string"},
			"phone": {"type": "string"}
		}
	}`

	_, ds, err := ParseSchemaWithDisplay([]byte(schema))
	require.NoError(t, err)
	require.NotNil(t, ds)
	assert.Equal(t, "👤", ds.Icon)
	assert.Equal(t, "User", ds.CollectionTitle)
	require.NotNil(t, ds.Detail)
	assert.Equal(t, "fullName", ds.Detail.TitleField)
}

// ---------------------------------------------------------------------------
// ParseDisplaySchema – x-kvx-status (standalone)
// ---------------------------------------------------------------------------

func TestParseDisplaySchema_Status(t *testing.T) {
	doc := `{
		"displaySchema": "v1",
		"x-kvx-status": {
			"titleField": "title",
			"messageField": "messages",
			"waitMessage": "Waiting...",
			"successMessage": "Done!",
			"timeout": "30s",
			"doneBehavior": "wait-for-key",
			"doneDelay": "3s",
			"displayFields": [
				{"label": "URL", "field": "url"},
				{"label": "Code", "field": "code"}
			],
			"actions": [
				{
					"label": "Copy code",
					"type": "copy-value",
					"field": "code",
					"keys": {"vim": "c", "emacs": "alt+c", "function": "f2"}
				},
				{
					"label": "Open URL",
					"type": "open-url",
					"field": "url",
					"keys": {"vim": "o", "emacs": "alt+o", "function": "f3"}
				}
			]
		}
	}`

	ds, err := ParseDisplaySchema([]byte(doc))
	require.NoError(t, err)
	require.NotNil(t, ds)
	require.NotNil(t, ds.Status)

	assert.Equal(t, "title", ds.Status.TitleField)
	assert.Equal(t, "messages", ds.Status.MessageField)
	assert.Equal(t, "Waiting...", ds.Status.WaitMessage)
	assert.Equal(t, "Done!", ds.Status.SuccessMessage)
	assert.Equal(t, "30s", ds.Status.Timeout)
	assert.Equal(t, DoneBehaviorWaitForKey, ds.Status.DoneBehavior)
	assert.Equal(t, "3s", ds.Status.DoneDelay)

	require.Len(t, ds.Status.DisplayFields, 2)
	assert.Equal(t, "URL", ds.Status.DisplayFields[0].Label)
	assert.Equal(t, "url", ds.Status.DisplayFields[0].Field)
	assert.Equal(t, "Code", ds.Status.DisplayFields[1].Label)
	assert.Equal(t, "code", ds.Status.DisplayFields[1].Field)

	require.Len(t, ds.Status.Actions, 2)

	assert.Equal(t, "Copy code", ds.Status.Actions[0].Label)
	assert.Equal(t, "copy-value", ds.Status.Actions[0].Type)
	assert.Equal(t, "code", ds.Status.Actions[0].Field)
	assert.Equal(t, "c", ds.Status.Actions[0].Keys.Vim)
	assert.Equal(t, "alt+c", ds.Status.Actions[0].Keys.Emacs)
	assert.Equal(t, "f2", ds.Status.Actions[0].Keys.Function)

	assert.Equal(t, "Open URL", ds.Status.Actions[1].Label)
	assert.Equal(t, "open-url", ds.Status.Actions[1].Type)
	assert.Equal(t, "url", ds.Status.Actions[1].Field)
}

func TestParseDisplaySchema_StatusInput_StandaloneStatusKey(t *testing.T) {
	doc := `{
		"displaySchema": "v1",
		"status": {
			"titleField": "title",
			"waitMessage": "Waiting for callback...",
			"input": {
				"label": "Paste callback URL:",
				"placeholder": "http://localhost:8080/callback?token=...",
				"prompt": "> ",
				"masked": true,
				"maxLength": 4096
			}
		}
	}`

	ds, err := ParseDisplaySchema([]byte(doc))
	require.NoError(t, err)
	require.NotNil(t, ds.Status)
	require.NotNil(t, ds.Status.Input)
	assert.Equal(t, "Paste callback URL:", ds.Status.Input.Label)
	assert.Equal(t, "http://localhost:8080/callback?token=...", ds.Status.Input.Placeholder)
	assert.Equal(t, "> ", ds.Status.Input.Prompt)
	assert.True(t, ds.Status.Input.Masked)
	assert.Equal(t, 4096, ds.Status.Input.MaxLength)
}

func TestParseDisplaySchema_StatusInput_StandaloneXKvxStatus(t *testing.T) {
	doc := `{
		"displaySchema": "v1",
		"x-kvx-status": {
			"titleField": "title",
			"input": {
				"label": "Enter verification code:",
				"placeholder": "XXXX-XXXX",
				"masked": false,
				"maxLength": 64
			}
		}
	}`

	ds, err := ParseDisplaySchema([]byte(doc))
	require.NoError(t, err)
	require.NotNil(t, ds.Status)
	require.NotNil(t, ds.Status.Input)
	assert.Equal(t, "Enter verification code:", ds.Status.Input.Label)
	assert.Equal(t, "XXXX-XXXX", ds.Status.Input.Placeholder)
	assert.False(t, ds.Status.Input.Masked)
	assert.Equal(t, 64, ds.Status.Input.MaxLength)
}

func TestParseDisplaySchema_StatusInput_NegativeMaxLength(t *testing.T) {
	doc := `{
		"displaySchema": "v1",
		"status": {
			"titleField": "title",
			"input": {
				"maxLength": -1
			}
		}
	}`

	_, err := ParseDisplaySchema([]byte(doc))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "status.input.maxLength")
}

func TestParseDisplaySchema_StatusMissingTitleField(t *testing.T) {
	doc := `{
		"displaySchema": "v1",
		"x-kvx-status": {
			"messageField": "messages"
		}
	}`
	_, err := ParseDisplaySchema([]byte(doc))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "titleField")
}

func TestParseDisplaySchema_StatusInvalidActionType(t *testing.T) {
	doc := `{
		"displaySchema": "v1",
		"x-kvx-status": {
			"titleField": "title",
			"actions": [
				{"label": "Do thing", "type": "unknown-action", "field": "x"}
			]
		}
	}`
	_, err := ParseDisplaySchema([]byte(doc))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "unknown-action")
}

func TestParseDisplaySchema_StatusActionMissingLabel(t *testing.T) {
	doc := `{
		"displaySchema": "v1",
		"x-kvx-status": {
			"titleField": "title",
			"actions": [
				{"type": "copy-value", "field": "code"}
			]
		}
	}`
	_, err := ParseDisplaySchema([]byte(doc))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "label")
}

func TestParseDisplaySchema_StatusMinimal(t *testing.T) {
	doc := `{
		"displaySchema": "v1",
		"x-kvx-status": {
			"titleField": "title"
		}
	}`
	ds, err := ParseDisplaySchema([]byte(doc))
	require.NoError(t, err)
	require.NotNil(t, ds.Status)
	assert.Equal(t, "title", ds.Status.TitleField)
	assert.Empty(t, ds.Status.Actions)
}

// ---------------------------------------------------------------------------
// ParseSchemaWithDisplay – x-kvx-status in JSON Schema
// ---------------------------------------------------------------------------

func TestParseSchemaWithDisplay_StatusExtension(t *testing.T) {
	schema := `{
		"type": "object",
		"x-kvx-status": {
			"titleField": "title",
			"messageField": "msg",
			"waitMessage": "Please wait...",
			"actions": [
				{
					"label": "Copy token",
					"type": "copy-value",
					"field": "token",
					"keys": {"vim": "c", "emacs": "alt+c", "function": "f2"}
				}
			]
		},
		"properties": {
			"title": {"type": "string"},
			"msg": {"type": "string"},
			"token": {"type": "string"}
		}
	}`

	_, ds, err := ParseSchemaWithDisplay([]byte(schema))
	require.NoError(t, err)
	require.NotNil(t, ds)
	require.NotNil(t, ds.Status)
	assert.Equal(t, "title", ds.Status.TitleField)
	assert.Equal(t, "msg", ds.Status.MessageField)
	assert.Equal(t, "Please wait...", ds.Status.WaitMessage)
	require.Len(t, ds.Status.Actions, 1)
	assert.Equal(t, "Copy token", ds.Status.Actions[0].Label)
}

func TestParseSchemaWithDisplay_StatusInputExtension(t *testing.T) {
	schema := `{
		"type": "object",
		"x-kvx-status": {
			"titleField": "title",
			"waitMessage": "Waiting for callback...",
			"input": {
				"label": "Paste callback URL:",
				"placeholder": "http://localhost:8080/callback",
				"prompt": ">> ",
				"masked": true,
				"maxLength": 2048
			}
		},
		"properties": {
			"title": {"type": "string"}
		}
	}`

	_, ds, err := ParseSchemaWithDisplay([]byte(schema))
	require.NoError(t, err)
	require.NotNil(t, ds)
	require.NotNil(t, ds.Status)
	require.NotNil(t, ds.Status.Input)
	assert.Equal(t, "Paste callback URL:", ds.Status.Input.Label)
	assert.Equal(t, "http://localhost:8080/callback", ds.Status.Input.Placeholder)
	assert.Equal(t, ">> ", ds.Status.Input.Prompt)
	assert.True(t, ds.Status.Input.Masked)
	assert.Equal(t, 2048, ds.Status.Input.MaxLength)
}

func TestParseSchemaWithDisplay_StatusInputNegativeMaxLength(t *testing.T) {
	tests := []struct {
		name      string
		maxLength string
	}{
		{name: "negative integer", maxLength: "-10"},
		{name: "negative fraction -0.5", maxLength: "-0.5"},
		{name: "positive fraction 12.5", maxLength: "12.5"},
		{name: "non-numeric string", maxLength: `"64"`},
		{name: "boolean", maxLength: "true"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			schema := `{
				"type": "object",
				"x-kvx-status": {
					"titleField": "title",
					"input": {
						"maxLength": ` + tt.maxLength + `
					}
				},
				"properties": {
					"title": {"type": "string"}
				}
			}`

			_, _, err := ParseSchemaWithDisplay([]byte(schema))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "status.input.maxLength")

			standalone := `{
				"displaySchema": "v1",
				"x-kvx-status": {
					"titleField": "title",
					"input": {
						"maxLength": ` + tt.maxLength + `
					}
				}
			}`
			_, err = ParseDisplaySchema([]byte(standalone))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "status.input.maxLength")
		})
	}
}

func TestParseStatusInputMaxLength_EdgeCases(t *testing.T) {
	n, err := parseStatusInputMaxLength(float64(0))
	require.NoError(t, err)
	assert.Equal(t, 0, n)

	n, err = parseStatusInputMaxLength(256)
	require.NoError(t, err)
	assert.Equal(t, 256, n)

	n, err = parseStatusInputMaxLength(int64(512))
	require.NoError(t, err)
	assert.Equal(t, 512, n)

	n, err = parseStatusInputMaxLength(json.Number("1024"))
	require.NoError(t, err)
	assert.Equal(t, 1024, n)

	for _, bad := range []any{
		-1,
		int64(-5),
		-0.5,
		12.5,
		math.NaN(),
		math.Inf(1),
		float64(math.MaxInt64),
		json.Number("-3"),
		json.Number("12.5"),
		"64",
	} {
		_, err = parseStatusInputMaxLength(bad)
		assert.Error(t, err, "expected error for %v (%T)", bad, bad)
	}
}

func TestParseStatusExtension_RejectsInvalidInputFieldTypes(t *testing.T) {
	tests := []struct {
		name  string
		input string
		field string
	}{
		{name: "non-boolean masked string", input: `{"masked": "true"}`, field: "status.input.masked"},
		{name: "non-boolean masked number", input: `{"masked": 1}`, field: "status.input.masked"},
		{name: "non-string label", input: `{"label": 42}`, field: "status.input.label"},
		{name: "non-string placeholder", input: `{"placeholder": false}`, field: "status.input.placeholder"},
		{name: "non-string prompt", input: `{"prompt": []}`, field: "status.input.prompt"},
		{name: "non-object input", input: `"not-an-object"`, field: "status.input"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			schema := `{
				"type": "object",
				"x-kvx-status": {
					"titleField": "title",
					"input": ` + tt.input + `
				},
				"properties": {"title": {"type": "string"}}
			}`
			_, _, err := ParseSchemaWithDisplay([]byte(schema))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.field)

			standalone := `{
				"displaySchema": "v1",
				"x-kvx-status": {
					"titleField": "title",
					"input": ` + tt.input + `
				}
			}`
			_, err = ParseDisplaySchema([]byte(standalone))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.field)
		})
	}
}

// ---------------------------------------------------------------------------
// Layout constants
// ---------------------------------------------------------------------------

func TestDisplaySchemaLayoutConstants(t *testing.T) {
	assert.Equal(t, "inline", DisplaySchemaLayoutInline)
	assert.Equal(t, "paragraph", DisplaySchemaLayoutParagraph)
	assert.Equal(t, "tags", DisplaySchemaLayoutTags)
	assert.Equal(t, "table", DisplaySchemaLayoutTable)
	assert.Equal(t, "code", DisplaySchemaLayoutCode)
	assert.Equal(t, "code", DisplayLayoutCode)

	doc := `{
		"displaySchema": "v1",
		"detail": {
			"titleField": "name",
			"sections": [
				{"title": "Examples", "fields": ["examples"], "layout": "code"}
			]
		}
	}`
	ds, err := ParseDisplaySchema([]byte(doc))
	require.NoError(t, err)
	require.NotNil(t, ds)
	require.NotNil(t, ds.Detail)
	require.Len(t, ds.Detail.Sections, 1)
	assert.Equal(t, DisplayLayoutCode, ds.Detail.Sections[0].Layout)
}

// ---------------------------------------------------------------------------
// DoneBehavior constants
// ---------------------------------------------------------------------------

func TestDoneBehaviorConstants(t *testing.T) {
	assert.Equal(t, "exit-after-delay", DoneBehaviorExitAfterDelay)
	assert.Equal(t, "wait-for-key", DoneBehaviorWaitForKey)
}

func TestParseDisplaySchema_DiffExtensionAndStandalone(t *testing.T) {
	standalone := `{
		"displaySchema": "v1",
		"diff": {
			"title": "Service Diff",
			"entriesField": "changes",
			"pathField": "fieldPath",
			"kindField": "changeType",
			"beforeField": "oldValue",
			"afterField": "newValue",
			"groupField": "section",
			"detailField": "note",
			"splitWidthThreshold": 100
		}
	}`
	ds, err := ParseDisplaySchema([]byte(standalone))
	require.NoError(t, err)
	require.NotNil(t, ds.Diff)
	assert.Equal(t, "Service Diff", ds.Diff.Title)
	assert.Equal(t, "changes", ds.Diff.EntriesField)
	assert.Equal(t, "fieldPath", ds.Diff.PathField)
	assert.Equal(t, "changeType", ds.Diff.KindField)
	assert.Equal(t, "oldValue", ds.Diff.BeforeField)
	assert.Equal(t, "newValue", ds.Diff.AfterField)
	assert.Equal(t, "section", ds.Diff.GroupField)
	assert.Equal(t, "note", ds.Diff.DetailField)
	assert.Equal(t, 100, ds.Diff.SplitWidthThreshold)

	jsonSchema := `{
		"type": "object",
		"x-kvx-diff": {
			"title": "Manifest Diff",
			"splitWidthThreshold": 88
		},
		"properties": {
			"entries": {"type": "array"}
		}
	}`
	_, extDS, err := ParseSchemaWithDisplay([]byte(jsonSchema))
	require.NoError(t, err)
	require.NotNil(t, extDS)
	require.NotNil(t, extDS.Diff)
	assert.Equal(t, "Manifest Diff", extDS.Diff.Title)
	assert.Equal(t, 88, extDS.Diff.SplitWidthThreshold)

	_, _, err = ParseSchemaWithDisplay([]byte(`{"type":"object","x-kvx-diff":"invalid"}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "x-kvx-diff")

	_, err = ParseDisplaySchema([]byte(`{"displaySchema":"v1","x-kvx-diff":{"splitWidthThreshold":-5}}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "diff.splitWidthThreshold")
}

func TestParseDisplaySchema_ListSplitPreviewAndRatio(t *testing.T) {
	standalone := `{
		"displaySchema": "v1",
		"collectionTitle": "Services",
		"list": {
			"titleField": "name",
			"splitPreview": "always",
			"splitRatio": 0.35
		}
	}`
	ds, err := ParseDisplaySchema([]byte(standalone))
	require.NoError(t, err)
	require.NotNil(t, ds.List)
	assert.Equal(t, SplitPreviewAlways, ds.List.SplitPreview)
	assert.InDelta(t, 0.35, ds.List.SplitRatio, 0.001)

	jsonSchema := `{
		"type": "array",
		"x-kvx-list": {
			"titleField": "name",
			"splitPreview": "off",
			"splitRatio": 0.45
		},
		"items": {
			"type": "object",
			"properties": {
				"name": {"type": "string"}
			}
		}
	}`
	_, extDS, err := ParseSchemaWithDisplay([]byte(jsonSchema))
	require.NoError(t, err)
	require.NotNil(t, extDS)
	require.NotNil(t, extDS.List)
	assert.Equal(t, SplitPreviewOff, extDS.List.SplitPreview)
	assert.InDelta(t, 0.45, extDS.List.SplitRatio, 0.001)

	// Reject unknown splitPreview modes and out-of-range ratios.
	_, err = ParseDisplaySchema([]byte(`{"displaySchema":"v1","list":{"titleField":"name","splitPreview":"bogus"}}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "list.splitPreview")

	_, _, err = ParseSchemaWithDisplay([]byte(`{"type":"array","x-kvx-list":{"titleField":"name","splitPreview":123}}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "list.splitPreview")

	_, err = ParseDisplaySchema([]byte(`{"displaySchema":"v1","list":{"titleField":"name","splitRatio":0.95}}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "list.splitRatio")

	// Reject explicit zero splitRatio in both standalone and JSON Schema forms.
	_, err = ParseDisplaySchema([]byte(`{"displaySchema":"v1","list":{"titleField":"name","splitRatio":0}}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "list.splitRatio")

	_, _, err = ParseSchemaWithDisplay([]byte(`{"type":"array","x-kvx-list":{"titleField":"name","splitRatio":0.0}}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "list.splitRatio")
}

func TestParseDisplaySchema_GroupByAndSummaryFooter(t *testing.T) {
	// JSON Schema with top-level x-kvx-groupBy + x-kvx-summaryFooter and no x-kvx-list.
	groupOnlySchema := `{
		"type": "array",
		"x-kvx-groupBy": "category",
		"x-kvx-summaryFooter": "12 passed, 1 warning, 0 failed (84ms)",
		"items": {
			"type": "object",
			"properties": {
				"category": {"type": "string"},
				"check": {"type": "string"}
			}
		}
	}`
	hints, ds, err := ParseSchemaWithDisplay([]byte(groupOnlySchema))
	require.NoError(t, err)
	require.NotEmpty(t, hints)
	require.NotNil(t, ds)
	assert.Equal(t, "category", ds.GroupBy)
	assert.Equal(t, "category", ds.EffectiveGroupBy())
	assert.Equal(t, "12 passed, 1 warning, 0 failed (84ms)", ds.SummaryFooter)
	assert.False(t, ds.HasCustomView(), "groupBy/summaryFooter alone should not mark custom interactive view")

	// JSON Schema with x-kvx-list.groupBy.
	listGroupSchema := `{
		"type": "array",
		"x-kvx-list": {
			"titleField": "check",
			"groupBy": "suite"
		},
		"items": {
			"type": "object",
			"properties": {
				"suite": {"type": "string"},
				"check": {"type": "string"}
			}
		}
	}`
	_, listDS, err := ParseSchemaWithDisplay([]byte(listGroupSchema))
	require.NoError(t, err)
	require.NotNil(t, listDS)
	require.NotNil(t, listDS.List)
	assert.Equal(t, "suite", listDS.List.GroupBy)
	assert.Equal(t, "suite", listDS.EffectiveGroupBy())
	assert.True(t, listDS.HasCustomView())

	// Standalone displaySchema v1 with groupBy, list.groupBy inheritance, and summaryFooter.
	standalone := `{
		"displaySchema": "v1",
		"groupBy": "category",
		"summaryFooter": "All checks green",
		"list": {
			"titleField": "name"
		}
	}`
	stdDS, err := ParseDisplaySchema([]byte(standalone))
	require.NoError(t, err)
	require.NotNil(t, stdDS)
	assert.Equal(t, "category", stdDS.GroupBy)
	assert.Equal(t, "category", stdDS.List.GroupBy)
	assert.Equal(t, "All checks green", stdDS.SummaryFooter)

	// Valid items.x-kvx-groupBy fallback and HardMaxWidth distinction (x-kvx-maxWidth vs maxLength).
	itemsGroupSchema := `{
		"type": "array",
		"items": {
			"type": "object",
			"x-kvx-groupBy": "domain",
			"properties": {
				"domain": {"type": "string", "maxLength": 12},
				"code": {"type": "string", "x-kvx-maxWidth": 8}
			}
		}
	}`
	itemHints, itemsDS, err := ParseSchemaWithDisplay([]byte(itemsGroupSchema))
	require.NoError(t, err)
	require.NotNil(t, itemsDS)
	assert.Equal(t, "domain", itemsDS.GroupBy)
	assert.False(t, itemHints["domain"].HardMaxWidth, "maxLength is a soft cap")
	assert.True(t, itemHints["code"].HardMaxWidth, "x-kvx-maxWidth is an explicit hard cap")

	// Reject non-string groupBy and summaryFooter values.
	for _, bad := range []string{
		`{"type":"array","x-kvx-groupBy":123}`,
		`{"type":"array","x-kvx-summaryFooter":true}`,
		`{"type":"array","x-kvx-list":{"titleField":"name","groupBy":["a"]}}`,
		`{"type":"array","items":{"type":"object","x-kvx-groupBy":99}}`,
	} {
		_, _, err = ParseSchemaWithDisplay([]byte(bad))
		require.Error(t, err, "expected validation error for %s", bad)
	}
	for _, bad := range []string{
		`{"displaySchema":"v1","x-kvx-groupBy":123}`,
		`{"displaySchema":"v1","x-kvx-summaryFooter":false}`,
		`{"displaySchema":"v1","list":{"titleField":"name","x-kvx-groupBy":42}}`,
	} {
		_, err = ParseDisplaySchema([]byte(bad))
		require.Error(t, err, "expected validation error for %s", bad)
	}
}
