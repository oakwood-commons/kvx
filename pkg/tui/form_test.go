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
		cfg.StartKeys = []string{
			"billing-svc<Tab><Right><Tab>4<Tab>super-secret-token<Tab><Space><Tab>web, api<Ctrl+s>",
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
