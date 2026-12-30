package tui

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sampleDeployFormSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "required": ["service", "environment"],
  "x-kvx-form": {
    "title": "Deploy Service",
    "description": "Configure deployment parameters and preview the command.",
    "target": "deploy-service",
    "commandPrefix": "acme-cli deploy run",
    "argStyle": "flags",
    "fieldOrder": ["service", "environment", "replicas"]
  },
  "properties": {
    "service": {
      "type": "string",
      "title": "Service Name",
      "description": "Kebab-case identifier",
      "minLength": 3,
      "maxLength": 20,
      "pattern": "^[a-z][a-z0-9-]*$"
    },
    "environment": {
      "type": "string",
      "title": "Environment",
      "default": "dev",
      "enum": ["dev", "staging", "prod"]
    },
    "replicas": {
      "type": "integer",
      "title": "Replicas",
      "default": 2,
      "minimum": -2,
      "maximum": 10
    },
    "dryRun": {
      "type": "boolean",
      "title": "Dry Run",
      "default": false
    },
    "tags": {
      "type": "array",
      "title": "Tags",
      "minItems": 1,
      "maxItems": 3,
      "items": {
        "type": "string",
        "enum": ["web", "api", "batch", "critical"]
      }
    },
    "apiToken": {
      "type": "string",
      "title": "API Token",
      "format": "password",
      "writeOnly": true
    }
  }
}`

func TestParseSchemaWithDisplay_FormExtension(t *testing.T) {
	t.Parallel()

	hints, ds, err := ParseSchemaWithDisplay([]byte(sampleDeployFormSchema))
	require.NoError(t, err)
	require.NotNil(t, ds)
	require.NotNil(t, ds.Form)
	assert.NotEmpty(t, hints)

	fc := ds.Form
	assert.Equal(t, "Deploy Service", fc.Title)
	assert.Equal(t, "Configure deployment parameters and preview the command.", fc.Description)
	assert.Equal(t, "deploy-service", fc.Target)
	assert.Equal(t, "acme-cli deploy run", fc.CommandPrefix)
	assert.Equal(t, FormArgStyleFlags, fc.ArgStyle)
	assert.True(t, fc.EffectiveOmitDefaults())

	// FieldOrder puts service, environment, replicas first; remaining optional fields sorted alphabetically.
	require.Len(t, fc.Fields, 6)
	assert.Equal(t, "service", fc.Fields[0].Name)
	assert.True(t, fc.Fields[0].Required)
	require.NotNil(t, fc.Fields[0].MinLength)
	assert.Equal(t, 3, *fc.Fields[0].MinLength)
	require.NotNil(t, fc.Fields[0].MaxLength)
	assert.Equal(t, 20, *fc.Fields[0].MaxLength)
	assert.Equal(t, "^[a-z][a-z0-9-]*$", fc.Fields[0].Pattern)

	assert.Equal(t, "environment", fc.Fields[1].Name)
	assert.Equal(t, []string{"dev", "staging", "prod"}, fc.Fields[1].Enum)
	assert.Equal(t, "dev", fc.Fields[1].Default)

	assert.Equal(t, "replicas", fc.Fields[2].Name)
	assert.Equal(t, "integer", fc.Fields[2].Type)
	require.NotNil(t, fc.Fields[2].Minimum)
	assert.Equal(t, -2.0, *fc.Fields[2].Minimum)
	require.NotNil(t, fc.Fields[2].Maximum)
	assert.Equal(t, 10.0, *fc.Fields[2].Maximum)

	assert.Equal(t, "apiToken", fc.Fields[3].Name)
	assert.True(t, fc.Fields[3].IsSecret())
	assert.True(t, fc.Fields[3].WriteOnly)
	assert.Equal(t, "password", fc.Fields[3].Format)

	assert.Equal(t, "dryRun", fc.Fields[4].Name)
	assert.Equal(t, "boolean", fc.Fields[4].Type)

	assert.Equal(t, "tags", fc.Fields[5].Name)
	assert.Equal(t, "array", fc.Fields[5].Type)
	assert.Equal(t, []string{"web", "api", "batch", "critical"}, fc.Fields[5].ItemsEnum)
}

func TestParseSchemaWithDisplay_FormDefaultFieldOrdering(t *testing.T) {
	t.Parallel()

	raw := `{
	  "type": "object",
	  "required": ["zeta", "beta"],
	  "x-kvx-form": {
	    "title": "Order Test",
	    "omitDefaults": false
	  },
	  "properties": {
	    "omega": { "type": "string" },
	    "zeta": { "type": "string" },
	    "alpha": { "type": "string" },
	    "beta": { "type": "string" }
	  }
	}`

	_, ds, err := ParseSchemaWithDisplay([]byte(raw))
	require.NoError(t, err)
	require.NotNil(t, ds)
	require.NotNil(t, ds.Form)
	assert.False(t, ds.Form.EffectiveOmitDefaults())

	names := make([]string, 0, len(ds.Form.Fields))
	for _, f := range ds.Form.Fields {
		names = append(names, f.Name)
	}
	assert.Equal(t, []string{"beta", "zeta", "alpha", "omega"}, names)
}

func TestParseSchemaWithDisplay_FormValidationErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		schema string
		errSub string
	}{
		{
			name:   "unknown argStyle",
			schema: `{"type":"object","x-kvx-form":{"argStyle":"xml"},"properties":{"a":{"type":"string"}}}`,
			errSub: "unknown style",
		},
		{
			name:   "invalid regex pattern",
			schema: `{"type":"object","x-kvx-form":{"title":"Bad"},"properties":{"a":{"type":"string","pattern":"["}}}`,
			errSub: "invalid pattern",
		},
		{
			name:   "minLength exceeds maxLength",
			schema: `{"type":"object","x-kvx-form":{"title":"Bad"},"properties":{"a":{"type":"string","minLength":10,"maxLength":3}}}`,
			errSub: "minLength (10) exceeds maxLength (3)",
		},
		{
			name:   "minimum exceeds maximum",
			schema: `{"type":"object","x-kvx-form":{"title":"Bad"},"properties":{"a":{"type":"integer","minimum":10,"maximum":2}}}`,
			errSub: "minimum (10) exceeds maximum (2)",
		},
		{
			name:   "minItems exceeds maxItems",
			schema: `{"type":"object","x-kvx-form":{"title":"Bad"},"properties":{"a":{"type":"array","minItems":4,"maxItems":1}}}`,
			errSub: "minItems (4) exceeds maxItems (1)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := ParseSchemaWithDisplay([]byte(tc.schema))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.errSub)
		})
	}
}

func TestRunForm_SubmitAndCancel(t *testing.T) {
	t.Run("submit returns typed values and masked command", func(t *testing.T) {
		cfg := DefaultConfig()
		cfg.Width = 100
		cfg.Height = 28
		cfg.NoColor = true
		cfg.ShellDialect = ShellDialectPOSIX
		cfg.StartKeys = []string{
			"billing-svc<Tab><Right><Tab>4<Tab>super-secret-token<Tab><Space><Tab><Enter><Space><Down><Space><Enter><Ctrl+s>",
		}

		res, err := RunForm(
			nil,
			[]byte(sampleDeployFormSchema),
			cfg,
			tea.WithoutRenderer(),
			tea.WithInput(bytes.NewReader(nil)),
		)
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.True(t, res.Submitted)
		assert.Equal(t, "deploy-service", res.Target)
		assert.Equal(t, "billing-svc", res.Values["service"])
		assert.Equal(t, "staging", res.Values["environment"])
		assert.Equal(t, 4, res.Values["replicas"])
		assert.Equal(t, "super-secret-token", res.Values["apiToken"])
		assert.Equal(t, true, res.Values["dryRun"])
		assert.Equal(t, []string{"web", "api"}, res.Values["tags"])
		assert.Equal(
			t,
			"acme-cli deploy run --service billing-svc --environment staging --replicas 4 --apiToken '********' --dryRun --tags web,api",
			res.Command,
		)
		assert.NotContains(t, res.Command, "super-secret-token")
	})

	t.Run("esc cancels cleanly with Submitted false", func(t *testing.T) {
		cfg := DefaultConfig()
		cfg.Width = 90
		cfg.Height = 24
		cfg.NoColor = true
		cfg.StartKeys = []string{"billing-svc<Esc>"}

		res, err := RunForm(
			nil,
			[]byte(sampleDeployFormSchema),
			cfg,
			tea.WithoutRenderer(),
			tea.WithInput(bytes.NewReader(nil)),
		)
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.False(t, res.Submitted)
	})

	t.Run("missing x-kvx-form returns error", func(t *testing.T) {
		cfg := DefaultConfig()
		_, err := RunForm(nil, []byte(`{"type":"object","properties":{"a":{"type":"string"}}}`), cfg)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "x-kvx-form is required")
	})
}

func TestRenderSnapshot_FormPreviewAndSubmitCallbacks(t *testing.T) {
	_, ds, err := ParseSchemaWithDisplay([]byte(sampleDeployFormSchema))
	require.NoError(t, err)

	t.Run("preview callback settles and esc restores form state", func(t *testing.T) {
		var previewSeen map[string]any
		cfg := DefaultConfig()
		cfg.Width = 100
		cfg.Height = 28
		cfg.NoColor = true
		cfg.ShellDialect = ShellDialectPOSIX
		cfg.DisplaySchema = ds
		cfg.OnFormPreview = func(values map[string]any) (any, error) {
			previewSeen = values
			return map[string]any{
				"plan":   "create-deployment",
				"target": values["service"],
			}, nil
		}

		// First snapshot: stay inside preview screen.
		cfg.StartKeys = []string{"orders-api<Alt+d>"}
		previewSnap := RenderSnapshot(map[string]any{}, cfg)
		assert.Equal(t, "orders-api", previewSeen["service"])
		assert.Contains(t, previewSnap, "create-deployment")
		assert.Contains(t, previewSnap, "orders-api")

		// Second snapshot: preview then press Esc to verify typed value survives round-trip.
		cfg.StartKeys = []string{"orders-api<Alt+d><Esc>"}
		returnSnap := RenderSnapshot(map[string]any{}, cfg)
		assert.Contains(t, returnSnap, "Deploy Service")
		assert.Contains(t, returnSnap, "acme-cli deploy run --service orders-api")
	})

	t.Run("submit callback error keeps form open and shows warning flash", func(t *testing.T) {
		cfg := DefaultConfig()
		cfg.Width = 100
		cfg.Height = 28
		cfg.NoColor = true
		cfg.ShellDialect = ShellDialectPOSIX
		cfg.DisplaySchema = ds
		cfg.OnFormSubmit = func(res FormResult) error {
			return errors.New("cluster quota exceeded")
		}
		cfg.StartKeys = []string{"orders-api<Ctrl+s>"}

		snap := RenderSnapshot(map[string]any{}, cfg)
		assert.Contains(t, snap, "cluster quota exceeded")
		assert.Contains(t, snap, "Deploy Service")
	})
}

func TestParseDisplaySchema_StandaloneAndNestedFormAndRedaction(t *testing.T) {
	t.Parallel()

	t.Run("standalone displaySchema v1 with form and nested list/detail form", func(t *testing.T) {
		t.Parallel()
		doc := `{
		  "displaySchema": "v1",
		  "list": {
		    "titleField": "name",
		    "form": {
		      "actionLabel": "run",
		      "commandPrefix": "runner exec"
		    }
		  },
		  "detail": {
		    "titleField": "name",
		    "sections": [{"title": "Main", "fields": ["name"]}],
		    "form": {
		      "actionLabel": "deploy",
		      "argStyle": "positional-kv"
		    }
		  },
		  "form": {
		    "title": "Root Form",
		    "commandPrefix": "runner root"
		  },
		  "properties": {
		    "secretList": {
		      "type": "array",
		      "items": { "type": "string", "writeOnly": true }
		    },
		    "env": { "type": "string", "default": "dev" }
		  }
		}`
		ds, err := ParseDisplaySchema([]byte(doc))
		require.NoError(t, err)
		require.NotNil(t, ds.Form)
		require.NotNil(t, ds.List.Form)
		require.NotNil(t, ds.Detail.Form)
		assert.Equal(t, "run", ds.List.Form.ActionLabel)
		assert.Equal(t, "deploy", ds.Detail.Form.ActionLabel)
		require.Len(t, ds.Form.Fields, 2)

		redacted := RedactFormSecrets(ds.Form, map[string]any{
			"secretList": []string{"s1", "s2"},
			"env":        "prod",
		})
		assert.Equal(t, MaskedSecretPlaceholder, redacted["secretList"])
		assert.Equal(t, "prod", redacted["env"])
	})

	t.Run("rejects control characters in commandPrefix", func(t *testing.T) {
		t.Parallel()
		bad := `{"displaySchema":"v1","form":{"commandPrefix":"bad\u001b[31m"}}`
		_, err := ParseDisplaySchema([]byte(bad))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "control characters")
	})

	t.Run("standalone displaySchema populates nested list.form and detail.form fields", func(t *testing.T) {
		t.Parallel()
		rawList := `{
		  "displaySchema": "v1",
		  "list": {
		    "titleField": "name",
		    "form": {
		      "actionLabel": "scale",
		      "commandPrefix": "ctl scale {target}"
		    }
		  },
		  "items": {
		    "required": ["replicas"],
		    "properties": {
		      "replicas": { "type": "integer", "minimum": 1 },
		      "note": { "type": "string" }
		    }
		  }
		}`
		dsList, err := ParseDisplaySchema([]byte(rawList))
		require.NoError(t, err)
		require.NotNil(t, dsList.List)
		require.NotNil(t, dsList.List.Form)
		require.Len(t, dsList.List.Form.Fields, 2)
		assert.Equal(t, "replicas", dsList.List.Form.Fields[0].Name)
		assert.True(t, dsList.List.Form.Fields[0].Required)
		assert.Equal(t, "note", dsList.List.Form.Fields[1].Name)

		rawDetail := `{
		  "displaySchema": "v1",
		  "detail": {
		    "titleField": "name",
		    "form": {
		      "actionLabel": "deploy",
		      "commandPrefix": "ctl deploy {target}"
		    }
		  },
		  "required": ["env"],
		  "properties": {
		    "env": { "type": "string", "enum": ["dev", "prod"] },
		    "dryRun": { "type": "boolean", "default": false }
		  }
		}`
		dsDetail, err := ParseDisplaySchema([]byte(rawDetail))
		require.NoError(t, err)
		require.NotNil(t, dsDetail.Detail)
		require.NotNil(t, dsDetail.Detail.Form)
		require.Len(t, dsDetail.Detail.Form.Fields, 2)
		assert.Equal(t, "env", dsDetail.Detail.Form.Fields[0].Name)
		assert.True(t, dsDetail.Detail.Form.Fields[0].Required)
		assert.Equal(t, "dryRun", dsDetail.Detail.Form.Fields[1].Name)
	})
}

func TestRunForm_SubmitRetryAndPreviewRoundTrip(t *testing.T) {
	attempts := 0
	previewed := false
	cfg := DefaultConfig()
	cfg.Width = 100
	cfg.Height = 28
	cfg.NoColor = true
	cfg.OnFormPreview = func(values map[string]any) (any, error) {
		previewed = true
		return map[string]any{"service": values["service"]}, nil
	}
	cfg.OnFormSubmit = func(res FormResult) error {
		attempts++
		if attempts == 1 {
			return errors.New("temporary conflict")
		}
		return nil
	}
	// Type service -> preview -> Esc back -> first Ctrl+s fails -> second Ctrl+s succeeds.
	cfg.StartKeys = []string{"payments-svc<Alt+d><Esc><Ctrl+s><Ctrl+s>"}

	res, err := RunForm(
		nil,
		[]byte(sampleDeployFormSchema),
		cfg,
		tea.WithoutRenderer(),
		tea.WithInput(bytes.NewReader(nil)),
	)
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.True(t, previewed)
	assert.Equal(t, 2, attempts)
	assert.True(t, res.Submitted)
	assert.Equal(t, "payments-svc", res.Values["service"])
}

func TestFormSchema_LargeInt64AndTypedEnumDecoding(t *testing.T) {
	t.Run("ParseSchemaWithDisplay and RunForm preserve exact integers above 2^53 and MaxInt64", func(t *testing.T) {
		schemaJSON := []byte(`{
		  "type": "object",
		  "required": ["shardId", "maxId"],
		  "x-kvx-form": {
		    "title": "64-Bit IDs",
		    "argStyle": "json",
		    "fieldOrder": ["shardId", "maxId"],
		    "omitDefaults": false
		  },
		  "properties": {
		    "shardId": {
		      "type": "integer",
		      "enum": [9007199254740993, -9223372036854775808]
		    },
		    "maxId": {
		      "type": "integer",
		      "enum": [42, 9223372036854775807]
		    }
		  }
		}`)

		cfg := DefaultConfig()
		cfg.Width = 100
		cfg.Height = 24
		cfg.NoColor = true
		cfg.StartKeys = []string{"<Tab><Right><Ctrl+s>"}

		res, err := RunForm(
			map[string]any{
				"shardId": json.Number("9007199254740993"),
			},
			schemaJSON,
			cfg,
			tea.WithoutRenderer(),
			tea.WithInput(bytes.NewReader(nil)),
		)
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.True(t, res.Submitted)
		assert.EqualValues(t, int64(9007199254740993), res.Values["shardId"])
		assert.EqualValues(t, int64(9223372036854775807), res.Values["maxId"])
		if strconv.IntSize == 64 {
			assert.IsType(t, int(0), res.Values["maxId"])
		} else {
			assert.IsType(t, int64(0), res.Values["maxId"])
		}
		assert.Equal(t, `{"shardId":9007199254740993,"maxId":9223372036854775807}`, res.Command)
	})

	t.Run("ParseDisplaySchema decodes numeric and boolean enums in root list and detail forms", func(t *testing.T) {
		doc := []byte(`{
		  "displaySchema": "v1",
		  "list": {
		    "titleField": "name",
		    "form": {
		      "actionLabel": "scale",
		      "fields": [
		        { "name": "replicas", "type": "integer", "enum": [1, 2, 9007199254740993] },
		        { "name": "strict", "type": "boolean", "enum": [true, false] }
		      ]
		    }
		  },
		  "detail": {
		    "titleField": "name",
		    "sections": [{"title": "Main", "fields": ["name"]}],
		    "form": {
		      "actionLabel": "verify",
		      "fields": [
		        { "name": "limit", "type": "integer", "enum": [9223372036854775807] }
		      ]
		    }
		  },
		  "form": {
		    "title": "Typed Standalone Enums",
		    "commandPrefix": "acme-cli tune",
		    "argStyle": "flags",
		    "omitDefaults": false,
		    "fields": [
		      { "name": "epoch", "type": "integer", "default": 9007199254740993, "enum": [9007199254740993, 9223372036854775807] },
		      { "name": "enabled", "type": "boolean", "default": true, "enum": [true, false] }
		    ]
		  }
		}`)

		ds, err := ParseDisplaySchema(doc)
		require.NoError(t, err)
		require.NotNil(t, ds.Form)
		require.NotNil(t, ds.List.Form)
		require.NotNil(t, ds.Detail.Form)
		assert.Equal(t, []string{"1", "2", "9007199254740993"}, ds.List.Form.Fields[0].Enum)
		assert.Equal(t, []string{"true", "false"}, ds.List.Form.Fields[1].Enum)
		assert.Equal(t, []string{"9223372036854775807"}, ds.Detail.Form.Fields[0].Enum)
		assert.Equal(t, []string{"9007199254740993", "9223372036854775807"}, ds.Form.Fields[0].Enum)

		cfg := DefaultConfig()
		cfg.Width = 100
		cfg.Height = 24
		cfg.NoColor = true
		cfg.StartKeys = []string{"<Right><Ctrl+s>"}

		res, err := RunForm(
			nil,
			doc,
			cfg,
			tea.WithoutRenderer(),
			tea.WithInput(bytes.NewReader(nil)),
		)
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.True(t, res.Submitted)
		assert.EqualValues(t, int64(9223372036854775807), res.Values["epoch"])
		assert.Equal(t, true, res.Values["enabled"])
		assert.Equal(t, "acme-cli tune --epoch 9223372036854775807 --enabled", res.Command)
	})

	t.Run("accepts integral decimal and exponent tokens while rejecting fractions and overflow", func(t *testing.T) {
		schemaJSON := []byte(`{
		  "type": "array",
		  "x-kvx-list": {
		    "titleField": "name",
		    "subtitleMaxLines": 2.0
		  },
		  "x-kvx-status": {
		    "titleField": "name",
		    "input": { "maxLength": 16.0 }
		  },
		  "x-kvx-diff": {
		    "splitWidthThreshold": 1.0e2
		  },
		  "x-kvx-form": {
		    "title": "Decimal Int Constraints"
		  },
		  "items": {
		    "type": "object",
		    "properties": {
		      "name": { "type": "string", "minLength": 1e1, "maxLength": 24.0 },
		      "tags": { "type": "array", "maxItems": 1.2e1 }
		    }
		  }
		}`)

		hints, ds, err := ParseSchemaWithDisplay(schemaJSON)
		require.NoError(t, err)
		require.NotNil(t, ds)
		assert.Equal(t, 24, hints["name"].MaxWidth)
		assert.Equal(t, 2, ds.List.SubtitleMaxLines)
		assert.Equal(t, 16, ds.Status.Input.MaxLength)
		assert.Equal(t, 100, ds.Diff.SplitWidthThreshold)
		require.Len(t, ds.Form.Fields, 2)
		assert.Equal(t, 10, *ds.Form.Fields[0].MinLength)
		assert.Equal(t, 24, *ds.Form.Fields[0].MaxLength)
		assert.Equal(t, 12, *ds.Form.Fields[1].MaxItems)

		_, _, err = ParseSchemaWithDisplay([]byte(`{"type":"object","x-kvx-form":{"title":"Bad"},"properties":{"a":{"type":"string","maxLength":12.5}}}`))
		require.Error(t, err)
		_, _, err = ParseSchemaWithDisplay([]byte(`{"type":"object","x-kvx-form":{"title":"Bad"},"properties":{"a":{"type":"string","maxLength":1e30}}}`))
		require.Error(t, err)
	})

	t.Run("preserves exact adjacent integer bounds above 2^53 in validation and stepping", func(t *testing.T) {
		_, _, err := ParseSchemaWithDisplay([]byte(`{
		  "type": "object",
		  "x-kvx-form": { "title": "Inverted 64-Bit Bounds" },
		  "properties": {
		    "seq": { "type": "integer", "minimum": 9007199254740993, "maximum": 9007199254740992 }
		  }
		}`))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "minimum (9007199254740993) exceeds maximum (9007199254740992)")

		boundedSchema := []byte(`{
		  "type": "object",
		  "required": ["seq"],
		  "x-kvx-form": {
		    "title": "Exact Bounds",
		    "argStyle": "json"
		  },
		  "properties": {
		    "seq": {
		      "type": "integer",
		      "minimum": 9007199254740993,
		      "maximum": 9007199254740995
		    }
		  }
		}`)
		_, ds, err := ParseSchemaWithDisplay(boundedSchema)
		require.NoError(t, err)

		snapCfg := DefaultConfig()
		snapCfg.Width = 90
		snapCfg.Height = 20
		snapCfg.NoColor = true
		snapCfg.DisplaySchema = ds

		// 9007199254740992 is rejected as below 9007199254740993; 9007199254740996 is rejected as above 9007199254740995.
		snapCfg.StartKeys = []string{"9007199254740992<Ctrl+s>"}
		lowSnap := RenderSnapshot(map[string]any{}, snapCfg)
		assert.Contains(t, lowSnap, "must be >= 9007199254740993")

		snapCfg.StartKeys = []string{"9007199254740996<Ctrl+s>"}
		highSnap := RenderSnapshot(map[string]any{}, snapCfg)
		assert.Contains(t, highSnap, "must be <= 9007199254740995")

		// Stepping from empty initializes at 9007199254740993, Alt+Down clamps at 9007199254740993, and three Alt+Ups clamp at 9007199254740995.
		runCfg := DefaultConfig()
		runCfg.Width = 90
		runCfg.Height = 20
		runCfg.NoColor = true
		runCfg.StartKeys = []string{"<Alt+Up><Alt+Down><Alt+Up><Alt+Up><Alt+Up><Ctrl+s>"}
		res, err := RunForm(
			nil,
			boundedSchema,
			runCfg,
			tea.WithoutRenderer(),
			tea.WithInput(bytes.NewReader(nil)),
		)
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.True(t, res.Submitted)
		assert.EqualValues(t, int64(9007199254740995), res.Values["seq"])
		assert.Equal(t, `{"seq":9007199254740995}`, res.Command)
	})
}

func TestFormMultiEnum_TypedSlicesUniqueItemsAndSerialization(t *testing.T) {
	t.Run("JSON Schema items.enum preserves exact 64-bit integer float boolean and string slices", func(t *testing.T) {
		schemaJSON := []byte(`{
		  "type": "object",
		  "required": ["features", "shardIds"],
		  "x-kvx-form": {
		    "title": "Typed Multi-Select",
		    "commandPrefix": "acme-cli apply",
		    "argStyle": "json",
		    "fieldOrder": ["features", "shardIds", "weights", "flags"],
		    "omitDefaults": false
		  },
		  "properties": {
		    "features": {
		      "type": "array",
		      "minItems": 1,
		      "maxItems": 3,
		      "uniqueItems": true,
		      "default": ["parameters", "actions"],
		      "items": {
		        "type": "string",
		        "enum": ["parameters", "resolvers", "actions", "tests"]
		      }
		    },
		    "shardIds": {
		      "type": "array",
		      "uniqueItems": true,
		      "items": {
		        "type": "integer",
		        "enum": [42, 9007199254740993, 9223372036854775807]
		      }
		    },
		    "weights": {
		      "type": "array",
		      "default": [0.25, 0.75],
		      "items": {
		        "type": "number",
		        "enum": [0.25, 0.5, 0.75]
		      }
		    },
		    "flags": {
		      "type": "array",
		      "default": [true],
		      "items": {
		        "type": "boolean",
		        "enum": [true, false]
		      }
		    }
		  }
		}`)

		_, ds, err := ParseSchemaWithDisplay(schemaJSON)
		require.NoError(t, err)
		require.NotNil(t, ds)
		require.NotNil(t, ds.Form)
		require.Len(t, ds.Form.Fields, 4)
		assert.True(t, ds.Form.Fields[0].UniqueItems)
		assert.Equal(t, "string", ds.Form.Fields[0].ItemsType)
		assert.True(t, ds.Form.Fields[1].UniqueItems)
		assert.Equal(t, "integer", ds.Form.Fields[1].ItemsType)
		assert.Equal(t, []string{"42", "9007199254740993", "9223372036854775807"}, ds.Form.Fields[1].ItemsEnum)

		cfg := DefaultConfig()
		cfg.Width = 100
		cfg.Height = 28
		cfg.NoColor = true
		cfg.ShellDialect = ShellDialectPOSIX
		// Tab to shardIds, open popup, check 9007199254740993 and 9223372036854775807, confirm, and submit.
		cfg.StartKeys = []string{"<Tab><Enter><Down><Space><Down><Space><Enter><Ctrl+s>"}

		res, err := RunForm(
			nil,
			schemaJSON,
			cfg,
			tea.WithoutRenderer(),
			tea.WithInput(bytes.NewReader(nil)),
		)
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.True(t, res.Submitted)
		assert.Equal(t, []string{"parameters", "actions"}, res.Values["features"])
		expectedShards64 := []int64{9007199254740993, 9223372036854775807}
		if strconv.IntSize == 64 {
			assert.Equal(t, []int{int(expectedShards64[0]), int(expectedShards64[1])}, res.Values["shardIds"])
		} else {
			assert.Equal(t, expectedShards64, res.Values["shardIds"])
		}
		assert.Equal(t, []float64{0.25, 0.75}, res.Values["weights"])
		assert.Equal(t, []bool{true}, res.Values["flags"])
		assert.Equal(
			t,
			`acme-cli apply '{"features":["parameters","actions"],"shardIds":[9007199254740993,9223372036854775807],"weights":[0.25,0.75],"flags":[true]}'`,
			res.Command,
		)
	})

	t.Run("standalone displaySchema form.fields extracts items.enum uniqueItems and enforces duplicate validation", func(t *testing.T) {
		doc := []byte(`{
		  "displaySchema": "v1",
		  "form": {
		    "title": "Standalone Multi-Enum",
		    "commandPrefix": "catalog remote add",
		    "argStyle": "flags",
		    "omitDefaults": false,
		    "fields": [
		      {
		        "name": "kinds",
		        "type": "array",
		        "required": true,
		        "minItems": 1,
		        "maxItems": 2,
		        "uniqueItems": true,
		        "items": {
		          "enum": ["solution", "provider", "plugin"]
		        }
		      },
		      {
		        "name": "ports",
		        "type": "array",
		        "uniqueItems": true,
		        "itemsEnum": [80, 443, 8443]
		      }
		    ]
		  }
		}`)

		ds, err := ParseDisplaySchema(doc)
		require.NoError(t, err)
		require.NotNil(t, ds.Form)
		require.Len(t, ds.Form.Fields, 2)
		assert.True(t, ds.Form.Fields[0].UniqueItems)
		assert.Equal(t, "string", ds.Form.Fields[0].ItemsType)
		assert.Equal(t, []string{"solution", "provider", "plugin"}, ds.Form.Fields[0].ItemsEnum)
		assert.Equal(t, "integer", ds.Form.Fields[1].ItemsType)
		assert.Equal(t, []string{"80", "443", "8443"}, ds.Form.Fields[1].ItemsEnum)

		// Snapshot with duplicate initial values surfaces uniqueItems error on submit attempt.
		snapCfg := DefaultConfig()
		snapCfg.Width = 96
		snapCfg.Height = 24
		snapCfg.NoColor = true
		snapCfg.DisplaySchema = ds
		snapCfg.StartKeys = []string{"<Ctrl+s>"}
		dupSnap := RenderSnapshot(map[string]any{
			"kinds": []any{"solution", "solution"},
		}, snapCfg)
		assert.Contains(t, dupSnap, "items must be unique")

		// Snapshot while multi-select popup is open renders checkboxes and footer hints.
		popupSnapCfg := DefaultConfig()
		popupSnapCfg.Width = 96
		popupSnapCfg.Height = 24
		popupSnapCfg.NoColor = true
		popupSnapCfg.DisplaySchema = ds
		popupSnapCfg.StartKeys = []string{"<Enter><Space>"}
		openPopupSnap := RenderSnapshot(map[string]any{}, popupSnapCfg)
		assert.Contains(t, openPopupSnap, "Select kinds (1 selected)")
		assert.Contains(t, openPopupSnap, "[x] solution")
		assert.Contains(t, openPopupSnap, "[ ] provider")
		assert.Contains(t, openPopupSnap, "Space toggle  Enter confirm  Esc cancel")

		// Confirming valid multi-select choices in both fields submits typed slices and flag command across vim, emacs, and function keymaps.
		for _, tc := range []struct {
			keyMode   string
			startKeys string
		}{
			{keyMode: "vim", startKeys: "<Enter><Space>j<Space><Enter><Tab><Space><Space><Down><Space><Enter><Ctrl+s>"},
			{keyMode: "emacs", startKeys: "<Enter><Space><C-n><Space><Enter><Tab><Space><Space><C-n><Space><Enter><C-s>"},
			{keyMode: "function", startKeys: "<Enter><Space><Down><Space><Enter><Tab><Space><Space><Down><Space><Enter><F9>"},
		} {
			runCfg := DefaultConfig()
			runCfg.KeyMode = tc.keyMode
			runCfg.Width = 96
			runCfg.Height = 24
			runCfg.NoColor = true
			runCfg.ShellDialect = ShellDialectPOSIX
			runCfg.StartKeys = []string{tc.startKeys}
			res, err := RunForm(
				nil,
				doc,
				runCfg,
				tea.WithoutRenderer(),
				tea.WithInput(bytes.NewReader(nil)),
			)
			require.NoError(t, err, "keyMode=%s", tc.keyMode)
			require.NotNil(t, res, "keyMode=%s", tc.keyMode)
			assert.True(t, res.Submitted, "keyMode=%s", tc.keyMode)
			assert.Equal(t, []string{"solution", "provider"}, res.Values["kinds"], "keyMode=%s", tc.keyMode)
			assert.Equal(t, []int{80, 443}, res.Values["ports"], "keyMode=%s", tc.keyMode)
			assert.Equal(t, "catalog remote add --kinds solution,provider --ports 80,443", res.Command, "keyMode=%s", tc.keyMode)
		}
	})

	t.Run("preserves empty-string defaults array order mixed-label types and lossless large ints in mixed numbers", func(t *testing.T) {
		schemaJSON := []byte(`{
		  "type": "object",
		  "required": ["emptyAllowed"],
		  "x-kvx-form": {
		    "title": "Edge Fidelity",
		    "commandPrefix": "acme-cli check",
		    "argStyle": "json",
		    "fieldOrder": ["emptyAllowed", "ordered", "sameLabel", "mixedNums"],
		    "omitDefaults": true
		  },
		  "properties": {
		    "emptyAllowed": {
		      "type": "array",
		      "default": [""],
		      "items": { "type": "string", "enum": ["", "x"] }
		    },
		    "ordered": {
		      "type": "array",
		      "default": ["b", "a"],
		      "items": { "type": "string", "enum": ["a", "b", "c"] }
		    },
		    "sameLabel": {
		      "type": "array",
		      "uniqueItems": true,
		      "items": { "enum": [true, "true"] }
		    },
		    "mixedNums": {
		      "type": "array",
		      "items": { "enum": [9007199254740993, 0.5] }
		    }
		  }
		}`)

		// 1) Initial ["a", "b"] differs in order from default ["b", "a"] (so not omitted),
		//    and initial ["true"] selects string "true" rather than boolean true.
		cfg := DefaultConfig()
		cfg.Width = 100
		cfg.Height = 26
		cfg.NoColor = true
		// Tab to sameLabel (cursor opens on checked index 1 "true"), move Up to index 0 (bool true) and toggle so both [true, "true"] are selected;
		// Tab to mixedNums, open popup, check both 9007199254740993 and 0.5; submit.
		cfg.StartKeys = []string{"<Tab><Tab><Enter><Up><Space><Enter><Tab><Enter><Space><Down><Space><Enter><Ctrl+s>"}

		res, err := RunForm(
			map[string]any{
				"ordered":   []any{"a", "b"},
				"sameLabel": []any{"true"},
			},
			schemaJSON,
			cfg,
			tea.WithoutRenderer(),
			tea.WithInput(bytes.NewReader(nil)),
		)
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.True(t, res.Submitted)
		assert.Equal(t, []string{""}, res.Values["emptyAllowed"])
		assert.Equal(t, []string{"a", "b"}, res.Values["ordered"])
		assert.Equal(t, []any{true, "true"}, res.Values["sameLabel"])
		expectedBig := int64(9007199254740993)
		if strconv.IntSize == 64 {
			assert.Equal(t, []any{int(expectedBig), 0.5}, res.Values["mixedNums"])
		} else {
			assert.Equal(t, []any{expectedBig, 0.5}, res.Values["mixedNums"])
		}
		assert.Equal(
			t,
			`acme-cli check '{"ordered":["a","b"],"sameLabel":[true,"true"],"mixedNums":[9007199254740993,0.5]}'`,
			res.Command,
		)

		// 2) Untouched default ["b", "a"] preserves ["b", "a"] order in Values and omits all defaults in Command.
		untouchedCfg := DefaultConfig()
		untouchedCfg.Width = 100
		untouchedCfg.Height = 26
		untouchedCfg.NoColor = true
		untouchedCfg.StartKeys = []string{"<Ctrl+s>"}
		untouchedRes, err := RunForm(
			nil,
			schemaJSON,
			untouchedCfg,
			tea.WithoutRenderer(),
			tea.WithInput(bytes.NewReader(nil)),
		)
		require.NoError(t, err)
		require.NotNil(t, untouchedRes)
		assert.True(t, untouchedRes.Submitted)
		assert.Equal(t, []string{""}, untouchedRes.Values["emptyAllowed"])
		assert.Equal(t, []string{"b", "a"}, untouchedRes.Values["ordered"])
		assert.Equal(t, `acme-cli check "{}"`, untouchedRes.Command)

		// 3) []float64{0.1} round-trips cleanly against json.Number("0.1"), explicit empty slice []
		//    is preserved in Values/JSON command (and enforces minItems when set), and string "9007199254740992"
		//    does not falsely match integer enum 9007199254740993 via float64 rounding.
		roundTripSchema := []byte(`{
		  "type": "object",
		  "x-kvx-form": {
		    "title": "Float & Empty Round-Trip",
		    "argStyle": "json",
		    "omitDefaults": false
		  },
		  "properties": {
		    "alphas": {
		      "type": "array",
		      "items": { "type": "number", "enum": [0.1, 0.2] }
		    },
		    "emptyDef": {
		      "type": "array",
		      "default": [],
		      "items": { "type": "string", "enum": ["x", "y"] }
		    },
		    "cleared": {
		      "type": "array",
		      "items": { "type": "string", "enum": ["x", "y"] }
		    }
		  }
		}`)
		rtCfg := DefaultConfig()
		rtCfg.Width = 90
		rtCfg.Height = 22
		rtCfg.NoColor = true
		rtCfg.StartKeys = []string{"<Ctrl+s>"}
		rtRes, err := RunForm(
			map[string]any{
				"alphas":  []float64{0.1},
				"cleared": []string{},
			},
			roundTripSchema,
			rtCfg,
			tea.WithoutRenderer(),
			tea.WithInput(bytes.NewReader(nil)),
		)
		require.NoError(t, err)
		require.NotNil(t, rtRes)
		assert.True(t, rtRes.Submitted)
		assert.Equal(t, []float64{0.1}, rtRes.Values["alphas"])
		assert.Equal(t, []string{}, rtRes.Values["emptyDef"])
		assert.Equal(t, []string{}, rtRes.Values["cleared"])
		assert.Equal(t, `{"alphas":[0.1],"cleared":[],"emptyDef":[]}`, rtRes.Command)

		// Explicit empty initial slice on minItems=1 field triggers validation error, and "9007199254740992" is rejected against [9007199254740993, 0.5].
		_, edgeDS, err := ParseSchemaWithDisplay(schemaJSON)
		require.NoError(t, err)
		badSnapCfg := DefaultConfig()
		badSnapCfg.Width = 100
		badSnapCfg.Height = 24
		badSnapCfg.NoColor = true
		badSnapCfg.DisplaySchema = edgeDS
		badSnapCfg.StartKeys = []string{"<Ctrl+s>"}
		badSnap := RenderSnapshot(map[string]any{
			"mixedNums": []string{"9007199254740992"},
		}, badSnapCfg)
		assert.Contains(t, badSnap, `invalid item "9007199254740992"`)

		_, deployDS, err := ParseSchemaWithDisplay([]byte(sampleDeployFormSchema))
		require.NoError(t, err)
		emptyMinSnapCfg := DefaultConfig()
		emptyMinSnapCfg.Width = 100
		emptyMinSnapCfg.Height = 26
		emptyMinSnapCfg.NoColor = true
		emptyMinSnapCfg.DisplaySchema = deployDS
		emptyMinSnapCfg.StartKeys = []string{"orders-api<Ctrl+s>"}
		emptyMinSnap := RenderSnapshot(map[string]any{
			"tags": []string{},
		}, emptyMinSnapCfg)
		assert.Contains(t, emptyMinSnap, "must have at least 1 item(s)")

		// 4) Exact integral float64 values (e.g. 1000000000000000128) match their exact option rather than
		//    rounding to 1e18/1000000000000000100, and opening+confirming an unchanged popup preserves valid
		//    repeated default items when uniqueItems is false.
		integralAndRepeatSchema := []byte(`{
		  "type": "object",
		  "x-kvx-form": {
		    "title": "Integral Float & Repeat",
		    "argStyle": "json",
		    "fieldOrder": ["repeated", "bigNums"],
		    "omitDefaults": false
		  },
		  "properties": {
		    "repeated": {
		      "type": "array",
		      "minItems": 2,
		      "default": ["a", "a"],
		      "items": { "type": "string", "enum": ["a", "b"] }
		    },
		    "bigNums": {
		      "type": "array",
		      "items": { "type": "integer", "enum": [1000000000000000100, 1000000000000000128] }
		    }
		  }
		}`)
		irCfg := DefaultConfig()
		irCfg.Width = 96
		irCfg.Height = 22
		irCfg.NoColor = true
		// Open popup on repeated and confirm without toggling (<Enter><Enter>), then submit (<Ctrl+s>).
		irCfg.StartKeys = []string{"<Enter><Enter><Ctrl+s>"}
		irRes, err := RunForm(
			map[string]any{
				"bigNums": []float64{float64(1000000000000000128)},
			},
			integralAndRepeatSchema,
			irCfg,
			tea.WithoutRenderer(),
			tea.WithInput(bytes.NewReader(nil)),
		)
		require.NoError(t, err)
		require.NotNil(t, irRes)
		assert.True(t, irRes.Submitted)
		assert.Equal(t, []string{"a", "a"}, irRes.Values["repeated"])
		expectedExact := int64(1000000000000000128)
		if strconv.IntSize == 64 {
			assert.Equal(t, []int{int(expectedExact)}, irRes.Values["bigNums"])
		} else {
			assert.Equal(t, []int64{expectedExact}, irRes.Values["bigNums"])
		}
		assert.Equal(t, `{"repeated":["a","a"],"bigNums":[1000000000000000128]}`, irRes.Command)
	})
}

func BenchmarkFormRenderSnapshot(b *testing.B) {
	_, ds, err := ParseSchemaWithDisplay([]byte(sampleDeployFormSchema))
	require.NoError(b, err)

	cfg := DefaultConfig()
	cfg.Width = 100
	cfg.Height = 28
	cfg.NoColor = true
	cfg.DisplaySchema = ds
	cfg.StartKeys = []string{"orders-api<Tab><Right>"}

	root := map[string]any{}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = RenderSnapshot(root, cfg)
	}
}

func TestForm_MultiEnumNonUniqueRepeatedItemsAndPreservedMultiplicity(t *testing.T) {
	schemaSingleEnumMin2 := []byte(`{
		"type": "object",
		"required": ["tags"],
		"x-kvx-form": {"title": "Repeat Form", "commandPrefix": "demo"},
		"properties": {
			"tags": {
				"type": "array",
				"minItems": 2,
				"items": {"type": "string", "enum": ["a"]}
			}
		}
	}`)

	cfg1 := DefaultConfig()
	cfg1.Width = 96
	cfg1.Height = 22
	cfg1.NoColor = true
	cfg1.StartKeys = []string{"<Enter>++<Enter><Ctrl+s>"}
	res, err := RunForm(
		nil,
		schemaSingleEnumMin2,
		cfg1,
		tea.WithoutRenderer(),
		tea.WithInput(bytes.NewReader(nil)),
	)
	require.NoError(t, err)
	require.NotNil(t, res)
	require.True(t, res.Submitted)
	assert.Equal(t, []string{"a", "a"}, res.Values["tags"])

	schemaPreservedDefault := []byte(`{
		"type": "object",
		"x-kvx-form": {"title": "Repeat Default", "commandPrefix": "demo"},
		"properties": {
			"tags": {
				"type": "array",
				"default": ["a", "a"],
				"items": {"type": "string", "enum": ["a", "b"]}
			}
		}
	}`)

	cfg2 := DefaultConfig()
	cfg2.Width = 96
	cfg2.Height = 22
	cfg2.NoColor = true
	cfg2.StartKeys = []string{"<Enter><Down> <Enter><Ctrl+s>"}
	res2, err := RunForm(
		nil,
		schemaPreservedDefault,
		cfg2,
		tea.WithoutRenderer(),
		tea.WithInput(bytes.NewReader(nil)),
	)
	require.NoError(t, err)
	require.NotNil(t, res2)
	require.True(t, res2.Submitted)
	assert.Equal(t, []string{"a", "a", "b"}, res2.Values["tags"])
}

func TestForm_ShellDialectPublicAPIAndValidation(t *testing.T) {
	t.Run("DetectShellDialect and ShellQuote re-exports", func(t *testing.T) {
		t.Setenv("MSYSTEM", "")
		t.Setenv("PSModulePath", "/tmp/psmodules")
		assert.Equal(t, ShellDialectPowerShell, DetectShellDialect())
		assert.Equal(t, `"my world is 'cool'"`, ShellQuote("my world is 'cool'", ShellDialectAuto))
		assert.Equal(t, `'it''s $HOME'`, ShellQuote("it's $HOME", ShellDialectPowerShell))
		assert.Equal(t, `'it'\''s $HOME'`, ShellQuote("it's $HOME", ShellDialectPOSIX))
	})

	t.Run("ParseSchemaWithDisplay and ParseDisplaySchema validate shellDialect", func(t *testing.T) {
		for _, dialect := range []string{"auto", "posix", "powershell"} {
			raw := `{"type":"object","x-kvx-form":{"title":"Shell","shellDialect":"` + dialect + `"},"properties":{"msg":{"type":"string"}}}`
			_, ds, err := ParseSchemaWithDisplay([]byte(raw))
			require.NoError(t, err)
			require.NotNil(t, ds.Form)
			assert.Equal(t, ShellDialect(dialect), ds.Form.ShellDialect)
		}

		_, _, err := ParseSchemaWithDisplay([]byte(`{"type":"object","x-kvx-form":{"shellDialect":"fish"},"properties":{"msg":{"type":"string"}}}`))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown dialect")

		_, err = ParseDisplaySchema([]byte(`{"displaySchema":"v1","form":{"shellDialect":42}}`))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "shellDialect must be a string")
	})

	t.Run("Config.ShellDialect overrides schema dialect in RunForm and RenderSnapshot", func(t *testing.T) {
		schema := []byte(`{
		  "type": "object",
		  "x-kvx-form": {
		    "title": "Quoting Demo",
		    "commandPrefix": "acme-cli say",
		    "shellDialect": "posix"
		  },
		  "properties": {
		    "msg": { "type": "string" }
		  }
		}`)

		cfg := DefaultConfig()
		cfg.Width = 96
		cfg.Height = 20
		cfg.NoColor = true
		cfg.ShellDialect = ShellDialectPowerShell
		cfg.StartKeys = []string{"it's $HOME<Ctrl+s>"}

		res, err := RunForm(
			nil,
			schema,
			cfg,
			tea.WithoutRenderer(),
			tea.WithInput(bytes.NewReader(nil)),
		)
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.True(t, res.Submitted)
		assert.Equal(t, `acme-cli say --msg 'it''s $HOME'`, res.Command)

		snapCfg := DefaultConfig()
		snapCfg.Width = 96
		snapCfg.Height = 20
		snapCfg.NoColor = true
		snapCfg.ShellDialect = ShellDialectPowerShell
		_, ds, err := ParseSchemaWithDisplay(schema)
		require.NoError(t, err)
		snapCfg.DisplaySchema = ds
		snap := RenderSnapshot(map[string]any{"msg": "it's $HOME"}, snapCfg)
		assert.Contains(t, snap, "[ Shell: PowerShell ]")
		assert.Contains(t, snap, `acme-cli say --msg 'it''s $HOME'`)

		t.Setenv("MSYSTEM", "")
		t.Setenv("PSModulePath", "/tmp/psmodules")

		autoCfg := DefaultConfig()
		autoCfg.Width = 96
		autoCfg.Height = 20
		autoCfg.NoColor = true
		autoCfg.ShellDialect = ShellDialectAuto
		autoCfg.StartKeys = []string{"it's $HOME<Ctrl+s>"}
		autoRes, err := RunForm(
			nil,
			schema,
			autoCfg,
			tea.WithoutRenderer(),
			tea.WithInput(bytes.NewReader(nil)),
		)
		require.NoError(t, err)
		require.NotNil(t, autoRes)
		assert.True(t, autoRes.Submitted)
		assert.Equal(t, `acme-cli say --msg 'it''s $HOME'`, autoRes.Command)

		autoSnapCfg := DefaultConfig()
		autoSnapCfg.Width = 96
		autoSnapCfg.Height = 20
		autoSnapCfg.NoColor = true
		autoSnapCfg.ShellDialect = ShellDialectAuto
		autoSnapCfg.DisplaySchema = ds
		autoSnap := RenderSnapshot(map[string]any{"msg": "it's $HOME"}, autoSnapCfg)
		assert.Contains(t, autoSnap, "[ Shell: PowerShell ]")
		assert.Contains(t, autoSnap, `acme-cli say --msg 'it''s $HOME'`)
	})

	t.Run("RunForm preserves object-array defaults and edits as JSON", func(t *testing.T) {
		schema := []byte(`{
		  "$schema": "https://json-schema.org/draft/2020-12/schema",
		  "type": "object",
		  "x-kvx-form": {
		    "title": "Package Setup",
		    "commandPrefix": "acme-cli setup",
		    "argStyle": "flags",
		    "shellDialect": "posix",
		    "omitDefaults": false
		  },
		  "properties": {
		    "packages": {
		      "type": "array",
		      "items": {
		        "type": "object",
		        "properties": {
		          "apt": { "type": "string" }
		        }
		      },
		      "default": [{"apt": "git"}]
		    }
		  }
		}`)

		_, ds, err := ParseSchemaWithDisplay(schema)
		require.NoError(t, err)

		snapCfg := DefaultConfig()
		snapCfg.Width = 96
		snapCfg.Height = 20
		snapCfg.NoColor = true
		snapCfg.DisplaySchema = ds
		snap := RenderSnapshot(map[string]any{}, snapCfg)
		assert.Contains(t, snap, `[{"apt":"git"}]`)
		assert.NotContains(t, snap, "map[")

		runCfg := DefaultConfig()
		runCfg.Width = 96
		runCfg.Height = 20
		runCfg.NoColor = true
		runCfg.StartKeys = []string{`[{"apt":"curl"}]<Ctrl+s>`}

		res, err := RunForm(
			nil,
			schema,
			runCfg,
			tea.WithoutRenderer(),
			tea.WithInput(bytes.NewReader(nil)),
		)
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.True(t, res.Submitted)
		assert.Equal(t, []any{map[string]any{"apt": "curl"}}, res.Values["packages"])
		assert.Equal(t, `acme-cli setup --packages '[{"apt":"curl"}]'`, res.Command)
	})
}
