package ui

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func intPtr(n int) *int           { return &n }
func floatPtr(f float64) *float64 { return &f }
func boolPtr(b bool) *bool        { return &b }

func newTestFormModel(t *testing.T, keyMode KeyMode, fc *FormDisplayConfig, initData map[string]any) *Model {
	t.Helper()
	if initData == nil {
		initData = map[string]any{}
	}
	ds := &DisplaySchema{
		Version: "v1",
		Form:    fc,
	}
	m := InitialModel(initData)
	m.Root = initData
	m.Node = initData
	m.NoColor = true
	m.KeyMode = keyMode
	m.WinWidth = 110
	m.WinHeight = 30
	m.DisplaySchema = ds
	m.updateViewMode(initData)
	require.Equal(t, "form", m.ViewMode)
	require.NotNil(t, m.FormViewState)
	return &m
}

func TestFormView_TextEntryNeverCapturesGlobalKeysAcrossKeymaps(t *testing.T) {
	for _, mode := range []KeyMode{KeyModeVim, KeyModeEmacs, KeyModeFunction} {
		t.Run(string(mode), func(t *testing.T) {
			fc := &FormDisplayConfig{
				Title:         "Text Safety",
				CommandPrefix: "demo run",
				ArgStyle:      FormArgStyleFlags,
				Fields: []FormFieldSchema{
					{Name: "label", Type: "string", Required: true},
					{Name: "offset", Type: "integer", Minimum: floatPtr(-10), Maximum: floatPtr(10)},
				},
			}
			m := newTestFormModel(t, mode, fc, nil)

			// Type characters that normally trigger vim/menu shortcuts (y, d, s, h, j, k, l, q, v, /, ?, :, -)
			// plus negative number -5 in the integer field.
			ApplyStartupKeys(m, []string{"ydshjklqv/?:- test<Tab>-5"})

			require.Equal(t, "form", m.ViewMode)
			assert.False(t, m.AdvancedSearchActive, "search must never steal keys in form mode")
			assert.False(t, m.MapFilterActive, "map filter must never steal keys in form mode")
			assert.False(t, m.InputFocused, "expr input must never steal keys in form mode")
			assert.False(t, m.isSplitPreviewApplicable(), "split preview must be inapplicable in form mode")

			res := m.FormViewState.BuildResult(false)
			assert.Equal(t, "ydshjklqv/?:- test", res.Values["label"])
			assert.Equal(t, -5, res.Values["offset"])
			assert.Equal(t, `demo run --label "ydshjklqv/?:- test" --offset=-5`, res.Command)
		})
	}
}

func TestFormView_NumericStepperAndValidation(t *testing.T) {
	fc := &FormDisplayConfig{
		Title:         "Numeric Test",
		CommandPrefix: "scale",
		ArgStyle:      FormArgStylePositionalKV,
		Fields: []FormFieldSchema{
			{Name: "count", Type: "integer", Default: 2, Minimum: floatPtr(-2), Maximum: floatPtr(3)},
			{Name: "ratio", Type: "number", Minimum: floatPtr(0.5), Maximum: floatPtr(2.5)},
		},
	}
	m := newTestFormModel(t, KeyModeVim, fc, nil)

	// Alt+Up twice from default 2 clamps at maximum 3.
	ApplyStartupKeys(m, []string{"<Alt+Up><Alt+Up>"})
	assert.Equal(t, "3", m.FormViewState.Fields[0].Input.Value())

	// Alt+Down six times clamps at minimum -2.
	ApplyStartupKeys(m, []string{"<Alt+Down><Alt+Down><Alt+Down><Alt+Down><Alt+Down><Alt+Down>"})
	assert.Equal(t, "-2", m.FormViewState.Fields[0].Input.Value())

	// Up/Down moves focus across fields rather than mutating numbers.
	ApplyStartupKeys(m, []string{"<Down>not-a-number"})
	assert.Equal(t, 1, m.FormViewState.FocusIdx)
	assert.Equal(t, "must be a number", m.FormViewState.Fields[1].Err)

	// Clear with Ctrl+u and enter out-of-range float.
	ApplyStartupKeys(m, []string{"<C-u>0.1"})
	assert.Contains(t, m.FormViewState.Fields[1].Err, "must be >= 0.5")

	ApplyStartupKeys(m, []string{"<C-u>1.25"})
	assert.Empty(t, m.FormViewState.Fields[1].Err)
	assert.Equal(t, "scale count=-2 ratio=1.25", m.FormViewState.CurrentCommand())

	// NormalizeJSONIntegerString rejects huge exponents and non-JSON rational/hex syntax in O(1).
	_, ok := NormalizeJSONIntegerString("1e9999999999", 20)
	assert.False(t, ok)
	_, ok = NormalizeJSONIntegerString("6/3", 20)
	assert.False(t, ok)
	_, ok = NormalizeJSONIntegerString("0x10", 20)
	assert.False(t, ok)
	canon, ok := NormalizeJSONIntegerString("1.5e2", 20)
	assert.True(t, ok)
	assert.Equal(t, "150", canon)
}

func TestFormView_EnumInlineAndFilterablePopup(t *testing.T) {
	fc := &FormDisplayConfig{
		Title:         "Region Picker",
		CommandPrefix: "deploy",
		ArgStyle:      FormArgStyleFlags,
		Fields: []FormFieldSchema{
			{
				Name:    "tier",
				Type:    "string",
				Default: "standard",
				Enum:    []string{"free", "standard", "enterprise"},
			},
			{
				Name:     "region",
				Type:     "string",
				Required: true,
				Enum: []string{
					"us-east-1", "us-east-2", "us-west-1",
					"us-west-2", "eu-west-1", "eu-central-1", "ap-southeast-1",
				},
			},
		},
	}
	m := newTestFormModel(t, KeyModeVim, fc, nil)

	// Inline <= 5 enum cycles with Right; Enter advances focus to the >5 enum field.
	ApplyStartupKeys(m, []string{"<Right><Enter>"})
	assert.Equal(t, 1, m.FormViewState.FocusIdx)
	assert.False(t, m.FormViewState.EnumPopupOpen)

	// Enter on >5 enum opens filterable popup; Esc cancels popup without leaving form.
	ApplyStartupKeys(m, []string{"<Enter>central<Esc>"})
	assert.Equal(t, "form", m.ViewMode)
	assert.False(t, m.FormViewState.EnumPopupOpen)
	assert.Equal(t, "us-east-1", m.FormViewState.Fields[1].Schema.Enum[m.FormViewState.Fields[1].EnumIdx])

	// Re-open popup, filter "central", and press Enter to select "eu-central-1".
	ApplyStartupKeys(m, []string{"<Enter>central<Enter>"})
	assert.False(t, m.FormViewState.EnumPopupOpen)
	res := m.FormViewState.BuildResult(false)
	assert.Equal(t, "enterprise", res.Values["tier"])
	assert.Equal(t, "eu-central-1", res.Values["region"])
	assert.Equal(t, "deploy --tier enterprise --region eu-central-1", res.Command)
}

func TestFormView_StringArrayBooleanValidationAndSecretMasking(t *testing.T) {
	fc := &FormDisplayConfig{
		Title:         "Security & Validation",
		CommandPrefix: "auth login",
		ArgStyle:      FormArgStylePositionalKV,
		ShellDialect:  ShellDialectPOSIX,
		Fields: []FormFieldSchema{
			{
				Name:      "username",
				Type:      "string",
				Required:  true,
				MinLength: intPtr(4),
				MaxLength: intPtr(8),
				Pattern:   "^[a-z]+$",
			},
			{
				Name:      "secret",
				Type:      "string",
				Format:    "password",
				WriteOnly: true,
				Required:  true,
			},
			{
				Name:      "scopes",
				Type:      "array",
				MinItems:  intPtr(2),
				MaxItems:  intPtr(3),
				ItemsEnum: []string{"read", "write", "admin"},
			},
			{
				Name:        "labels",
				Type:        "array",
				MinItems:    intPtr(1),
				MaxItems:    intPtr(2),
				UniqueItems: true,
			},
			{
				Name:    "verify",
				Type:    "boolean",
				Default: true,
			},
		},
	}
	m := newTestFormModel(t, KeyModeVim, fc, nil)
	m.DebugMode = true

	// Short string triggers minLength error; uppercase triggers pattern error; >8 triggers maxLength.
	ApplyStartupKeys(m, []string{"ab"})
	assert.Contains(t, m.FormViewState.Fields[0].Err, "at least 4")
	ApplyStartupKeys(m, []string{"<C-u>ABCD"})
	assert.Contains(t, m.FormViewState.Fields[0].Err, "must match pattern")
	ApplyStartupKeys(m, []string{"<C-u>abcdefghi"})
	assert.Contains(t, m.FormViewState.Fields[0].Err, "at most 8")
	ApplyStartupKeys(m, []string{"<C-u>alice"})
	assert.Empty(t, m.FormViewState.Fields[0].Err)

	// Move to secret field and verify keystrokes are NOT recorded in debug events or LastKey.
	ApplyStartupKeys(m, []string{"<Tab>"})
	require.True(t, m.FormViewState.IsMaskedInput())
	eventsBefore := len(m.DebugEvents)
	ApplyStartupKeys(m, []string{"s3cr3t!"})
	assert.Equal(t, eventsBefore, len(m.DebugEvents), "masked field must suppress keystroke debug logging")
	for _, ev := range m.DebugEvents {
		assert.NotContains(t, ev.Message, "s3cr3t!")
	}

	// Move to multi-enum array field (scopes): selecting 1 item fails minItems=2; selecting 2 items passes.
	ApplyStartupKeys(m, []string{"<Tab><Enter><Space><Enter>"})
	assert.Contains(t, m.FormViewState.Fields[2].Err, "at least 2")
	ApplyStartupKeys(m, []string{"<Space><Down><Space><Enter>"})
	assert.Empty(t, m.FormViewState.Fields[2].Err)

	// Move to free-form array field (labels): test uniqueItems and maxItems on comma-separated textinput.
	ApplyStartupKeys(m, []string{"<Tab>alpha, alpha"})
	assert.Contains(t, m.FormViewState.Fields[3].Err, "duplicate item")
	ApplyStartupKeys(m, []string{"<C-u>alpha, beta, gamma"})
	assert.Contains(t, m.FormViewState.Fields[3].Err, "at most 2")
	ApplyStartupKeys(m, []string{"<C-u>alpha, beta"})
	assert.Empty(t, m.FormViewState.Fields[3].Err)

	// Toggle boolean default=true -> false so omitDefaults includes verify=false.
	ApplyStartupKeys(m, []string{"<Tab><Space>"})
	rendered := m.FormViewState.Render(100, 26, true)
	assert.NotContains(t, rendered, "s3cr3t!")
	assert.Contains(t, rendered, "(7 chars)")
	assert.Contains(t, rendered, "[read, write] (2 selected)")
	assert.Contains(t, rendered, "secret='********'")
	assert.Equal(t, "auth login username=alice secret='********' scopes=read,write labels=alpha,beta verify=false", m.FormViewState.CurrentCommand())
}

func TestFormView_ArgStylesAndPOSIXQuoting(t *testing.T) {
	fields := []FormFieldSchema{
		{Name: "msg", Type: "string"},
		{Name: "token", Type: "string", WriteOnly: true},
		{Name: "force", Type: "boolean", Default: false},
		{Name: "env", Type: "string", Default: "dev"},
	}
	initVals := map[string]any{
		"msg":   "it's $HOME * here",
		"token": "top-secret",
		"force": true,
	}

	t.Run("positional-kv omitDefaults true", func(t *testing.T) {
		m := newTestFormModel(t, KeyModeVim, &FormDisplayConfig{
			CommandPrefix: "cli exec",
			ArgStyle:      FormArgStylePositionalKV,
			ShellDialect:  ShellDialectPOSIX,
			Fields:        fields,
		}, initVals)
		assert.Equal(t, `cli exec msg='it'\''s $HOME * here' token='********' force=true`, m.FormViewState.CurrentCommand())
	})

	t.Run("positional-kv powershell dialect", func(t *testing.T) {
		m := newTestFormModel(t, KeyModeVim, &FormDisplayConfig{
			CommandPrefix: "cli exec",
			ArgStyle:      FormArgStylePositionalKV,
			ShellDialect:  ShellDialectPowerShell,
			Fields:        fields,
		}, initVals)
		assert.Equal(t, `cli exec 'msg=it''s $HOME * here' token='********' force=true`, m.FormViewState.CurrentCommand())
	})

	t.Run("flags omitDefaults false", func(t *testing.T) {
		m := newTestFormModel(t, KeyModeVim, &FormDisplayConfig{
			CommandPrefix: "cli exec",
			ArgStyle:      FormArgStyleFlags,
			OmitDefaults:  boolPtr(false),
			Fields:        fields,
		}, map[string]any{"msg": "hello world"})
		assert.Equal(t, `cli exec --msg "hello world" --force=false --env dev`, m.FormViewState.CurrentCommand())
	})

	t.Run("json with commandPrefix", func(t *testing.T) {
		m := newTestFormModel(t, KeyModeVim, &FormDisplayConfig{
			CommandPrefix: "cli apply -p",
			ArgStyle:      FormArgStyleJSON,
			ShellDialect:  ShellDialectPOSIX,
			Fields:        fields,
		}, initVals)
		assert.Equal(t, `cli apply -p '{"msg":"it'\''s $HOME * here","token":"********","force":true}'`, m.FormViewState.CurrentCommand())
	})

	t.Run("json with commandPrefix powershell dialect", func(t *testing.T) {
		m := newTestFormModel(t, KeyModeVim, &FormDisplayConfig{
			CommandPrefix: "cli apply -p",
			ArgStyle:      FormArgStyleJSON,
			ShellDialect:  ShellDialectPowerShell,
			Fields:        fields,
		}, initVals)
		assert.Equal(t, `cli apply -p '{"msg":"it''s $HOME * here","token":"********","force":true}'`, m.FormViewState.CurrentCommand())
	})

	t.Run("json standalone without commandPrefix", func(t *testing.T) {
		m := newTestFormModel(t, KeyModeVim, &FormDisplayConfig{
			ArgStyle: FormArgStyleJSON,
			Fields:   fields,
		}, initVals)
		assert.Equal(t, `{"msg":"it's $HOME * here","token":"********","force":true}`, m.FormViewState.CurrentCommand())
	})
}

func TestFormView_ShortcutsAndActionButtonsAcrossModes(t *testing.T) {
	var copied string
	origCopy := copyToClipboardFn
	copyToClipboardFn = func(text string) error {
		copied = text
		return nil
	}
	defer func() { copyToClipboardFn = origCopy }()

	makeFields := func() []FormFieldSchema {
		return []FormFieldSchema{
			{Name: "enabled", Type: "boolean", Default: false},
			{Name: "name", Type: "string", Default: "svc"},
		}
	}

	t.Run("emacs shortcuts ctrl+s alt+d alt+w beat menu bindings", func(t *testing.T) {
		previewed := false
		m := newTestFormModel(t, KeyModeEmacs, &FormDisplayConfig{
			CommandPrefix: "run",
			Fields:        makeFields(),
		}, map[string]any{"enabled": true})
		m.OnFormPreview = func(vals map[string]any) (any, error) {
			previewed = true
			return map[string]any{"dryRun": vals["enabled"]}, nil
		}
		m.FormViewState.OnFormPreview = m.OnFormPreview

		copied = ""
		ApplyStartupKeys(m, []string{"<Alt+w>"})
		assert.Equal(t, "run --enabled", copied)

		m.SnapshotMode = true
		ApplyStartupKeys(m, []string{"<Alt+d>"})
		assert.True(t, previewed)
		assert.NotEqual(t, "form", m.ViewMode)

		// Left arrow at preview root restores form too.
		ApplyStartupKeys(m, []string{"<Left>"})
		assert.Equal(t, "form", m.ViewMode)

		ApplyStartupKeys(m, []string{"<C-s>"})
		require.NotNil(t, m.FormResult)
		assert.True(t, m.FormResult.Submitted)
		assert.False(t, m.AdvancedSearchActive)
	})

	t.Run("function mode f5 f8 f9 and action bar buttons", func(t *testing.T) {
		previewCalls := 0
		m := newTestFormModel(t, KeyModeFunction, &FormDisplayConfig{
			CommandPrefix: "run",
			Fields:        makeFields(),
		}, map[string]any{"enabled": true})
		m.OnFormPreview = func(vals map[string]any) (any, error) {
			previewCalls++
			return map[string]any{"ok": true}, nil
		}
		m.FormViewState.OnFormPreview = m.OnFormPreview
		m.SnapshotMode = true

		copied = ""
		ApplyStartupKeys(m, []string{"<F5>"})
		assert.Equal(t, "run --enabled", copied)

		ApplyStartupKeys(m, []string{"<F8><Esc>"})
		assert.Equal(t, 1, previewCalls)
		assert.Equal(t, "form", m.ViewMode)

		// Navigate via Tab onto [ Submit ], [ Preview ], [ Copy Command ] buttons and trigger with Enter.
		copied = ""
		ApplyStartupKeys(m, []string{"<Tab><Tab><Right><Right><Enter>"})
		assert.Equal(t, "run --enabled", copied)

		ApplyStartupKeys(m, []string{"<F9>"})
		require.NotNil(t, m.FormResult)
		assert.True(t, m.FormResult.Submitted)
	})

	t.Run("vim y copies on non-text widget but inserts literal y in text widget", func(t *testing.T) {
		m := newTestFormModel(t, KeyModeVim, &FormDisplayConfig{
			CommandPrefix: "run",
			Fields:        makeFields(),
		}, map[string]any{"enabled": true})

		copied = ""
		// FocusIdx 0 is boolean (non-text) -> 'y' copies command.
		ApplyStartupKeys(m, []string{"y"})
		assert.Equal(t, "run --enabled", copied)

		// FocusIdx 1 is string -> 'y' types literal "y".
		copied = ""
		ApplyStartupKeys(m, []string{"<Tab>yes"})
		assert.Empty(t, copied)
		assert.Equal(t, "yes", m.FormViewState.Fields[1].Input.Value())
	})
}

func TestFormView_NestedListAndDetailItemFormAction(t *testing.T) {
	items := []any{
		map[string]any{
			"name":        "deploy-api",
			"description": "Deploy API workload",
			"schema": map[string]any{
				"type":     "object",
				"required": []any{"env"},
				"x-kvx-form": map[string]any{
					"commandPrefix": "runner exec {target}",
					"argStyle":      "positional-kv",
				},
				"properties": map[string]any{
					"env": map[string]any{"type": "string", "enum": []any{"dev", "prod"}},
				},
			},
		},
	}
	ds := &DisplaySchema{
		Version: "v1",
		List: &ListDisplayConfig{
			TitleField:    "name",
			SubtitleField: "description",
			SplitPreview:  SplitPreviewOff,
		},
		Detail: &DetailDisplayConfig{
			TitleField:   "name",
			HiddenFields: []string{"schema"},
			Sections: []DetailSection{
				{Title: "Overview", Fields: []string{"description"}, Layout: DisplayLayoutParagraph},
			},
		},
	}

	m := InitialModel(items)
	m.Root = items
	m.Node = items
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.WinWidth = 100
	m.WinHeight = 26
	m.DisplaySchema = ds
	m.updateViewMode(items)
	require.Equal(t, "list", m.ViewMode)

	// Drill into detail view, press Enter (or 'r') to open item form, edit enum, then Esc back to detail.
	ApplyStartupKeys(&m, []string{"<Enter>"})
	require.Equal(t, "detail", m.ViewMode)

	ApplyStartupKeys(&m, []string{"r"})
	require.Equal(t, "form", m.ViewMode)
	require.NotNil(t, m.FormViewState)
	assert.Equal(t, "deploy-api", m.FormViewState.Config.Target)
	assert.Equal(t, "runner exec deploy-api env=dev", m.FormViewState.CurrentCommand())

	// Esc pops back to detail view, and second Esc pops back to list view.
	ApplyStartupKeys(&m, []string{"<Esc>"})
	assert.Equal(t, "detail", m.ViewMode)
	ApplyStartupKeys(&m, []string{"<Esc>"})
	assert.Equal(t, "list", m.ViewMode)
}

func TestFormView_ControlCharEscapingAndSnapshotTimeout(t *testing.T) {
	t.Run("escapes C0 and C1 control sequences in schema metadata", func(t *testing.T) {
		fc := &FormDisplayConfig{
			Title:         "Bad\x1b]52;c;evil\x07Title",
			Description:   "Desc\u009d52;c;evil",
			CommandPrefix: "cmd\x1b[31m",
			Fields: []FormFieldSchema{
				{
					Name:        "choice",
					Type:        "string",
					Title:       "Label\u009b2J",
					Description: "Help\x07bell",
					Enum:        []string{"opt\u009d1", "opt2"},
				},
			},
		}
		snap := RenderModelSnapshot(map[string]any{}, ModelSnapshotConfig{
			Width:   100,
			Height:  24,
			NoColor: true,
			Configure: func(m *Model) {
				m.DisplaySchema = &DisplaySchema{Version: "v1", Form: fc}
			},
		})
		assert.NotContains(t, snap, "\x1b]52;")
		assert.NotContains(t, snap, "\u009d52;")
		assert.NotContains(t, snap, "\u009b2J")
	})

	t.Run("snapshot bounds stalled OnFormPreview callback", func(t *testing.T) {
		prevTimeout := snapshotSubmitTimeout
		snapshotSubmitTimeout = 25 * time.Millisecond
		defer func() { snapshotSubmitTimeout = prevTimeout }()

		fc := &FormDisplayConfig{
			Title:  "Timeout Form",
			Fields: []FormFieldSchema{{Name: "name", Type: "string", Default: "ok"}},
		}
		blockCh := make(chan struct{})
		defer close(blockCh)

		snap := RenderModelSnapshot(map[string]any{}, ModelSnapshotConfig{
			Width:     90,
			Height:    20,
			NoColor:   true,
			StartKeys: []string{"<Alt+d>"},
			Configure: func(m *Model) {
				m.DisplaySchema = &DisplaySchema{Version: "v1", Form: fc}
				m.OnFormPreview = func(values map[string]any) (any, error) {
					<-blockCh
					return nil, nil
				}
			},
		})
		assert.Contains(t, snap, "timed out")
	})

	t.Run("paste strips CRLF and is blocked when modal help is open", func(t *testing.T) {
		fc := &FormDisplayConfig{
			Title:         "Paste Form",
			CommandPrefix: "run",
			Fields:        []FormFieldSchema{{Name: "note", Type: "string"}},
		}
		m := newTestFormModel(t, KeyModeVim, fc, nil)

		// While F1 help modal is open, paste is ignored.
		m.HelpVisible = true
		_, _ = m.Update(tea.PasteMsg{Content: "blocked\r\ntext"})
		assert.Empty(t, m.FormViewState.Fields[0].Input.Value())

		// Once modal closes, paste strips CR/LF and inserts cleanly.
		m.HelpVisible = false
		_, _ = m.Update(tea.PasteMsg{Content: "clean\r\npaste"})
		assert.Equal(t, "cleanpaste", m.FormViewState.Fields[0].Input.Value())
	})
}

func TestFormView_ColorWidthBoundsAndViewportScrolling(t *testing.T) {
	t.Run("styled NoColor false output never exceeds terminal width", func(t *testing.T) {
		fc := &FormDisplayConfig{
			Title:         "Styled Width Bounds",
			Description:   "Verify styled Bubbles textinputs with suffixes stay strictly inside borders.",
			CommandPrefix: "acme-cli deploy",
			ArgStyle:      FormArgStyleFlags,
			Fields: []FormFieldSchema{
				{Name: "service", Type: "string", Required: true},
				{Name: "replicas", Type: "integer", Default: 3},
				{Name: "token", Type: "string", WriteOnly: true},
			},
		}
		for _, width := range []int{80, 52, 32} {
			snap := RenderModelSnapshot(map[string]any{
				"service":  "checkout-gateway-service",
				"replicas": 3,
				"token":    "super-secret-value",
			}, ModelSnapshotConfig{
				Width:   width,
				Height:  20,
				NoColor: false,
				Configure: func(m *Model) {
					m.DisplaySchema = &DisplaySchema{Version: "v1", Form: fc}
				},
			})
			for i, line := range strings.Split(strings.TrimRight(snap, "\n"), "\n") {
				assert.LessOrEqual(t, ansiVisibleWidth(line), width, "width=%d line %d overflowed", width, i)
			}
		}
	})

	t.Run("ten fields scroll cleanly across odd even and compact heights", func(t *testing.T) {
		fields := make([]FormFieldSchema, 0, 10)
		for i := range 10 {
			fields = append(fields, FormFieldSchema{
				Name:  fmt.Sprintf("field_%02d", i+1),
				Title: fmt.Sprintf("Field %02d", i+1),
				Type:  "string",
			})
		}
		fc := &FormDisplayConfig{
			Title:         "Scrollable Form",
			CommandPrefix: "runner apply",
			Fields:        fields,
		}

		for _, h := range []int{14, 15, 8} {
			m := newTestFormModel(t, KeyModeVim, fc, nil)
			m.WinWidth = 72
			m.WinHeight = h
			// Tab down to field_09 and verify focused field and Submit button remain visible.
			ApplyStartupKeys(m, []string{"<Tab><Tab><Tab><Tab><Tab><Tab><Tab><Tab>"})
			require.Equal(t, 8, m.FormViewState.FocusIdx)
			rendered := m.FormViewState.Render(70, h, true)
			assert.Contains(t, rendered, "Field 09")
			assert.Contains(t, rendered, "Submit")
		}

		// Resize updates EnumFilterInput width without panic on narrow dimensions.
		enumOpts := make([]string, 0, 7)
		for i := range 7 {
			enumOpts = append(enumOpts, fmt.Sprintf("region-%d", i+1))
		}
		m := newTestFormModel(t, KeyModeVim, &FormDisplayConfig{
			Title:  "Resize Test",
			Fields: []FormFieldSchema{{Name: "region", Type: "string", Enum: enumOpts}},
		}, nil)
		_, _ = m.Update(tea.WindowSizeMsg{Width: 32, Height: 8})
		out := m.FormViewState.Render(30, 6, true)
		for _, line := range strings.Split(out, "\n") {
			assert.LessOrEqual(t, ansiVisibleWidth(line), 30)
		}
		assert.LessOrEqual(t, m.FormViewState.EnumFilterInput.Width(), 30)
	})
}

func TestFormView_EnumPopupZeroMatchAndLongListScroll(t *testing.T) {
	opts := make([]string, 0, 12)
	for i := range 12 {
		opts = append(opts, fmt.Sprintf("option-%02d", i+1))
	}
	fc := &FormDisplayConfig{
		Title:  "Long Enum",
		Fields: []FormFieldSchema{{Name: "choice", Type: "string", Default: "option-01", Enum: opts}},
	}
	m := newTestFormModel(t, KeyModeVim, fc, nil)

	// Open popup and scroll down to the 12th item (beyond 10-row popup window).
	ApplyStartupKeys(m, []string{"<Enter><Down><Down><Down><Down><Down><Down><Down><Down><Down><Down><Down>"})
	require.True(t, m.FormViewState.EnumPopupOpen)
	assert.Equal(t, 11, m.FormViewState.EnumPopupSelected)
	assert.Greater(t, m.FormViewState.EnumPopupScroll, 0)
	rendered := m.FormViewState.Render(80, 24, true)
	assert.Contains(t, rendered, "option-12")

	// Filter to zero matches: Enter does not close or overwrite selection; Esc preserves option-01.
	ApplyStartupKeys(m, []string{"no-such-match<Enter>"})
	assert.True(t, m.FormViewState.EnumPopupOpen)
	assert.Contains(t, m.FormViewState.Render(80, 24, true), "(no matching options)")
	ApplyStartupKeys(m, []string{"<Esc>"})
	assert.False(t, m.FormViewState.EnumPopupOpen)
	assert.Equal(t, 0, m.FormViewState.Fields[0].EnumIdx)
}

func TestFormView_ValidationEdgeCasesAndSecretWidgetTypes(t *testing.T) {
	fc := &FormDisplayConfig{
		Title:         "Edge Validation",
		CommandPrefix: "vault write",
		ArgStyle:      FormArgStylePositionalKV,
		Fields: []FormFieldSchema{
			{Name: "emptyDefaultReq", Type: "string", Required: true, Default: ""},
			{Name: "pin", Type: "integer", WriteOnly: true, Default: 1234},
			{
				Name:      "tokens",
				Type:      "array",
				WriteOnly: true,
				MaxItems:  intPtr(2),
				ItemsEnum: []string{"tok-a", "tok-b", "tok-c"},
			},
			{Name: "payload", Type: "string"},
		},
	}
	m := newTestFormModel(t, KeyModeVim, fc, map[string]any{
		"pin":     9876,
		"tokens":  []any{"tok-a", "bad-secret-tok", "tok-b"},
		"payload": "line\x1b]52;c;evil\x07end",
	})

	// Submitting while emptyDefaultReq is empty and tokens exceeds maxItems/enum blocks submission.
	ApplyStartupKeys(m, []string{"<Ctrl+s>"})
	assert.Nil(t, m.FormResult)
	assert.Equal(t, 0, m.FormViewState.FocusIdx)
	assert.Equal(t, "required", m.FormViewState.Fields[0].Err)
	// Secret array invalid item error redacts the secret value rather than echoing it.
	assert.NotContains(t, m.FormViewState.Fields[2].Err, "bad-secret-tok")
	assert.NotContains(t, m.FormViewState.Fields[2].Err, "tok-a")

	// Rendered view masks integer and multi-enum secret widgets as well.
	rendered := m.FormViewState.Render(100, 26, true)
	assert.NotContains(t, rendered, "9876")
	assert.NotContains(t, rendered, "bad-secret-tok")
	assert.NotContains(t, rendered, "tok-a")
	assert.Contains(t, rendered, "[********] (3 selected)")

	// Fix emptyDefaultReq and tokens; verify checking 3 secret options triggers maxItems=2, then unchecking 3rd submits cleanly.
	ApplyStartupKeys(m, []string{"ok<Tab><Tab><Enter><Down><Down><Space><Enter>"})
	assert.Contains(t, m.FormViewState.Fields[2].Err, "at most 2")
	ApplyStartupKeys(m, []string{"<Enter><Down><Down><Space><Enter><Ctrl+s>"})

	require.NotNil(t, m.FormResult)
	assert.True(t, m.FormResult.Submitted)
	assert.Equal(t, 9876, m.FormResult.Values["pin"])
	assert.Equal(t, []string{"tok-a", "tok-b"}, m.FormResult.Values["tokens"])
	assert.NotContains(t, m.FormResult.Command, "9876")
	assert.NotContains(t, m.FormResult.Command, "tok-a")
	assert.NotContains(t, m.FormResult.Command, "\x1b")
	assert.Contains(t, m.FormResult.Command, "pin='********'")
	assert.Contains(t, m.FormResult.Command, "tokens='********'")
}

func TestFormView_QuitPreviewCancelAndWideSplitItemForm(t *testing.T) {
	t.Run("F10 and Emacs Ctrl+g in form and preview never set PendingCLIExpr", func(t *testing.T) {
		fc := &FormDisplayConfig{
			Title:         "Quit Safety",
			CommandPrefix: "run",
			Fields:        []FormFieldSchema{{Name: "name", Type: "string", Default: "svc"}},
		}
		m := newTestFormModel(t, KeyModeEmacs, fc, nil)
		m.OnFormPreview = func(vals map[string]any) (any, error) {
			return map[string]any{"preview": vals["name"]}, nil
		}
		m.FormViewState.OnFormPreview = m.OnFormPreview
		m.SnapshotMode = true

		// Enter preview, press Ctrl+g in Emacs mode -> restores form.
		ApplyStartupKeys(m, []string{"<Alt+d><Ctrl+g>"})
		assert.Equal(t, "form", m.ViewMode)

		// Enter preview again, press F10 -> cancels cleanly without PendingCLIExpr.
		ApplyStartupKeys(m, []string{"<Alt+d><F10>"})
		assert.Empty(t, m.PendingCLIExpr)
		require.NotNil(t, m.FormResult)
		assert.False(t, m.FormResult.Submitted)
	})

	t.Run("wide SplitPreviewAuto list shows ActionLabel hint and opens item form via split focus or F9", func(t *testing.T) {
		items := []any{
			map[string]any{
				"name":        "deploy-edge",
				"description": "Edge proxy deployment",
			},
		}
		ds := &DisplaySchema{
			Version: "v1",
			List: &ListDisplayConfig{
				TitleField:    "name",
				SubtitleField: "description",
				SplitPreview:  SplitPreviewAuto,
				Form: &FormDisplayConfig{
					ActionLabel:   "configure",
					CommandPrefix: "edgectl apply {target}",
					Fields:        []FormFieldSchema{{Name: "region", Type: "string", Default: "us-east-1"}},
				},
			},
			Detail: &DetailDisplayConfig{
				TitleField: "name",
				Sections: []DetailSection{
					{Title: "Info", Fields: []string{"description"}, Layout: DisplayLayoutParagraph},
				},
			},
		}

		// Width 120 activates SplitPreviewAuto; footer includes custom ActionLabel "configure".
		snap := RenderModelSnapshot(items, ModelSnapshotConfig{
			Width:   120,
			Height:  26,
			NoColor: true,
			Configure: func(m *Model) {
				m.DisplaySchema = ds
			},
		})
		assert.Contains(t, snap, "configure")

		// Enter focuses right split detail pane; pressing 'r' opens item form; Ctrl+c hard-quits even from nested form.
		m := InitialModel(items)
		m.Root = items
		m.Node = items
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 120
		m.WinHeight = 26
		m.DisplaySchema = ds
		m.updateViewMode(items)
		require.Equal(t, "list", m.ViewMode)

		ApplyStartupKeys(&m, []string{"<Enter>r"})
		require.Equal(t, "form", m.ViewMode)
		assert.Equal(t, "deploy-edge", m.FormViewState.Config.Target)

		// Esc restores split-focused list state.
		ApplyStartupKeys(&m, []string{"<Esc>"})
		assert.Equal(t, "list", m.ViewMode)
		assert.True(t, m.SplitFocusedRight)

		// Function mode F9 opens item form directly from list view before menu key handling, and Ctrl+c hard-quits.
		m.SplitFocusedRight = false
		m.KeyMode = KeyModeFunction
		ApplyStartupKeys(&m, []string{"<F9>"})
		require.Equal(t, "form", m.ViewMode)
		ApplyStartupKeys(&m, []string{"<Ctrl+c>"})
		assert.Nil(t, m.FormParentState)
		require.NotNil(t, m.FormResult)
		assert.False(t, m.FormResult.Submitted)
	})
}

func TestFormView_SecretEnumPopupFilterMaskingAndReset(t *testing.T) {
	fc := &FormDisplayConfig{
		Title:         "Secret Enum Popup",
		CommandPrefix: "vault-cli rotate",
		Fields: []FormFieldSchema{
			{
				Name:      "secretKey",
				Type:      "string",
				WriteOnly: true,
				Format:    "password",
				Enum:      []string{"sec-alpha-1", "sec-alpha-2", "sec-beta-3", "sec-gamma-4", "sec-delta-5", "sec-omega-6"},
			},
			{
				Name: "region",
				Type: "string",
				Enum: []string{"us-east-1", "us-east-2", "us-west-1", "us-west-2", "eu-west-1", "ap-south-1"},
			},
		},
	}

	m := newTestFormModel(t, KeyModeVim, fc, nil)
	m.DebugMode = true
	m.SnapshotMode = true

	// Open secret enum popup (> 5 options) and type secret filter characters.
	ApplyStartupKeys(m, []string{"<Enter>omega"})
	require.True(t, m.FormViewState.EnumPopupOpen)
	assert.True(t, m.FormViewState.IsMaskedInput())

	renderedSecretPopup := m.FormViewState.Render(90, 22, true)
	assert.NotContains(t, renderedSecretPopup, "omega")
	assert.NotContains(t, renderedSecretPopup, "sec-omega-6")
	assert.Contains(t, renderedSecretPopup, "•")

	// Keystrokes typed into the secret enum filter must not leak into LastKey or debug events.
	assert.NotEqual(t, "a", m.LastKey)
	for _, ev := range m.DebugEvents {
		assert.NotContains(t, ev.Message, "omega")
	}

	// Select the filtered secret option, then advance to the non-secret >5 enum and open its popup.
	ApplyStartupKeys(m, []string{"<Enter><Tab><Enter>west"})
	require.True(t, m.FormViewState.EnumPopupOpen)
	assert.False(t, m.FormViewState.IsMaskedInput())

	renderedPlainPopup := m.FormViewState.Render(90, 22, true)
	assert.Contains(t, renderedPlainPopup, "west")
	assert.Contains(t, renderedPlainPopup, "us-west-1")
}

func TestFormView_LargeIntegerEnumPreservesNumericType(t *testing.T) {
	rawSchema := `{
	  "type": "object",
	  "required": ["quota"],
	  "properties": {
	    "quota": {
	      "type": "integer",
	      "default": 1000000,
	      "enum": [1000000, 2000000, 5000000]
	    }
	  }
	}`
	var rawMap map[string]any
	require.NoError(t, json.Unmarshal([]byte(rawSchema), &rawMap))

	fields, err := ExtractFormFieldsFromJSONSchema(rawMap, nil)
	require.NoError(t, err)
	require.Len(t, fields, 1)
	assert.Equal(t, []string{"1000000", "2000000", "5000000"}, fields[0].Enum)

	omitFalse := false
	fc := &FormDisplayConfig{
		ArgStyle:     FormArgStyleJSON,
		OmitDefaults: &omitFalse,
		Fields:       fields,
	}

	// Initial selection decoded from JSON as float64(2000000) resolves as int(2000000).
	var initData map[string]any
	require.NoError(t, json.Unmarshal([]byte(`{"quota":2000000}`), &initData))

	m := newTestFormModel(t, KeyModeVim, fc, initData)
	ApplyStartupKeys(m, []string{"<Ctrl+s>"})
	require.NotNil(t, m.FormResult)
	assert.True(t, m.FormResult.Submitted)
	assert.Equal(t, 2000000, m.FormResult.Values["quota"])
	assert.Equal(t, `{"quota":2000000}`, m.FormResult.Command)
}

func TestFormView_ProjectedListItemPreviewRestoresProjectionState(t *testing.T) {
	root := map[string]any{
		"items": []any{
			map[string]any{"name": "alpha", "enabled": true},
			map[string]any{"name": "beta", "enabled": false},
			map[string]any{"name": "gamma", "enabled": true},
		},
	}
	ds := &DisplaySchema{
		Version: "v1",
		List: &ListDisplayConfig{
			TitleField: "name",
			Form: &FormDisplayConfig{
				ActionLabel:   "run",
				CommandPrefix: "svcctl run {target}",
				Fields:        []FormFieldSchema{{Name: "region", Type: "string", Default: "us-east-1"}},
			},
		},
		Detail: &DetailDisplayConfig{
			TitleField: "name",
		},
	}

	m := InitialModel(root)
	m.Root = root
	m.Node = root
	m.NoColor = true
	m.KeyMode = KeyModeVim
	m.WinWidth = 100
	m.WinHeight = 26
	m.DisplaySchema = ds
	m.OnFormPreview = func(vals map[string]any) (any, error) {
		return map[string]any{"previewRegion": vals["region"]}, nil
	}
	m.SnapshotMode = true

	applyInitialExpr(&m, "_.items.filter(x, x.enabled)")
	require.Equal(t, "list", m.ViewMode)
	require.NotNil(t, m.ProjectionRoot)
	require.Equal(t, "_.items.filter(x, x.enabled)", m.ProjectionExpr)

	// Open item form (Ctrl+s in vim list mode), trigger preview (Alt+d), return to form (Esc), and cancel back to list (Esc).
	ApplyStartupKeys(&m, []string{"<Ctrl+s><Alt+d><Esc><Esc>"})
	assert.Equal(t, "list", m.ViewMode)
	require.NotNil(t, m.ProjectionRoot)
	assert.Equal(t, "_.items.filter(x, x.enabled)", m.ProjectionExpr)
	assert.Equal(t, "(_.items.filter(x, x.enabled))[0]", m.formatNavPathForDisplay("[0]"))
}

func TestFormView_StartupKeysTerminalStopAndInteractiveCallbackCompletion(t *testing.T) {
	t.Run("stops applying remaining startup keys after successful submit or cancel while allowing error retry", func(t *testing.T) {
		fc := &FormDisplayConfig{
			Title:         "Terminal Stop",
			CommandPrefix: "run",
			Fields:        []FormFieldSchema{{Name: "name", Type: "string", Required: true}},
		}

		// Duplicate <Ctrl+s><Ctrl+s> when first submit succeeds invokes OnFormSubmit once.
		submitCalls := 0
		m := newTestFormModel(t, KeyModeVim, fc, nil)
		m.OnFormSubmit = func(res FormResult) error {
			submitCalls++
			return nil
		}
		m.FormViewState.OnFormSubmit = m.OnFormSubmit
		ApplyStartupKeys(m, []string{"svc<Ctrl+s><Ctrl+s>"})
		assert.Equal(t, 1, submitCalls)
		require.NotNil(t, m.FormResult)
		assert.True(t, m.FormResult.Submitted)

		// <Esc><Ctrl+s> cancels the standalone form and ignores trailing <Ctrl+s>.
		cancelSubmitCalls := 0
		mCancel := newTestFormModel(t, KeyModeVim, fc, nil)
		mCancel.OnFormSubmit = func(res FormResult) error {
			cancelSubmitCalls++
			return nil
		}
		mCancel.FormViewState.OnFormSubmit = mCancel.OnFormSubmit
		ApplyStartupKeys(mCancel, []string{"svc<Esc><Ctrl+s>"})
		assert.Equal(t, 0, cancelSubmitCalls)
		require.NotNil(t, mCancel.FormResult)
		assert.False(t, mCancel.FormResult.Submitted)
	})

	t.Run("interactive startup does not enforce snapshotSubmitTimeout on slow callbacks", func(t *testing.T) {
		prevTimeout := snapshotSubmitTimeout
		snapshotSubmitTimeout = 15 * time.Millisecond
		defer func() { snapshotSubmitTimeout = prevTimeout }()

		fc := &FormDisplayConfig{
			Title:         "Slow Interactive Callback",
			CommandPrefix: "run",
			Fields:        []FormFieldSchema{{Name: "name", Type: "string", Default: "ok"}},
		}
		m := newTestFormModel(t, KeyModeVim, fc, nil)
		// SnapshotMode is false during interactive RunModelWithFormResult / RunForm startup.
		m.SnapshotMode = false
		m.OnFormSubmit = func(res FormResult) error {
			time.Sleep(45 * time.Millisecond)
			return nil
		}
		m.FormViewState.OnFormSubmit = m.OnFormSubmit

		ApplyStartupKeys(m, []string{"<Ctrl+s>"})
		require.NotNil(t, m.FormResult)
		assert.True(t, m.FormResult.Submitted)
		assert.NotContains(t, m.FormViewState.FlashMsg, "timed out")
	})
}

func TestFormView_EnumConstraintsAndInvalidInitialValues(t *testing.T) {
	t.Run("enum selection enforces numeric bounds and string constraints", func(t *testing.T) {
		minOne := 1.0
		minLenThree := 3
		fc := &FormDisplayConfig{
			Title:         "Enum Constraints",
			CommandPrefix: "run",
			Fields: []FormFieldSchema{
				{Name: "count", Type: "integer", Required: true, Enum: []string{"0", "1", "2"}, Minimum: &minOne},
				{Name: "code", Type: "string", Required: true, Enum: []string{"ab", "abc"}, MinLength: &minLenThree},
			},
		}
		submitted := 0
		m := newTestFormModel(t, KeyModeVim, fc, nil)
		m.OnFormSubmit = func(res FormResult) error {
			submitted++
			return nil
		}
		m.FormViewState.OnFormSubmit = m.OnFormSubmit

		// Initial options ("0" and "ab") violate minimum: 1 and minLength: 3 -> blocked.
		ApplyStartupKeys(m, []string{"<Ctrl+s>"})
		assert.Equal(t, 0, submitted)
		assert.Contains(t, m.FormViewState.Fields[0].Err, "must be >= 1")
		assert.Contains(t, m.FormViewState.Fields[1].Err, "at least 3")

		// Step both enums to valid choices ("1" and "abc") -> submits cleanly.
		m2 := newTestFormModel(t, KeyModeVim, fc, nil)
		m2.OnFormSubmit = m.OnFormSubmit
		m2.FormViewState.OnFormSubmit = m2.OnFormSubmit
		ApplyStartupKeys(m2, []string{"<Right><Tab><Right><Ctrl+s>"})
		assert.Equal(t, 1, submitted)
	})

	t.Run("invalid initial enum value blocks submit until user selects valid option", func(t *testing.T) {
		fc := &FormDisplayConfig{
			Title:         "Invalid Initial Enum",
			CommandPrefix: "deploy",
			Fields: []FormFieldSchema{
				{Name: "env", Type: "string", Required: true, Enum: []string{"prod", "staging"}},
			},
		}
		var got map[string]any
		m := newTestFormModel(t, KeyModeVim, fc, map[string]any{"env": "stagin"})
		m.OnFormSubmit = func(res FormResult) error {
			got = res.Values
			return nil
		}
		m.FormViewState.OnFormSubmit = m.OnFormSubmit

		ApplyStartupKeys(m, []string{"<Ctrl+s>"})
		assert.Nil(t, got, "invalid initial enum must not silently submit Enum[0]")
		assert.Contains(t, m.FormViewState.Fields[0].Err, "must be one of: prod, staging")

		m2 := newTestFormModel(t, KeyModeVim, fc, map[string]any{"env": "stagin"})
		m2.OnFormSubmit = m.OnFormSubmit
		m2.FormViewState.OnFormSubmit = m2.OnFormSubmit
		ApplyStartupKeys(m2, []string{"<Right><Ctrl+s>"})
		require.NotNil(t, got)
		assert.Equal(t, "prod", got["env"])
	})
}

func TestFormView_MultiEnumInlinePopupFilterAndCancel(t *testing.T) {
	fc := &FormDisplayConfig{
		Title:         "Solution Scaffold",
		CommandPrefix: "acme-cli new solution",
		ArgStyle:      FormArgStyleFlags,
		ShellDialect:  ShellDialectPOSIX,
		Fields: []FormFieldSchema{
			{
				Name:      "features",
				Title:     "Features",
				Type:      "array",
				Required:  true,
				Default:   []any{"parameters", "actions"},
				ItemsEnum: []string{"parameters", "resolvers", "actions", "tests"},
			},
			{
				Name:  "editors",
				Title: "Target Editors",
				Type:  "array",
				ItemsEnum: []string{
					"vscode", "cursor", "windsurf", "zed",
					"neovim", "jetbrains", "emacs",
				},
			},
			{
				Name:  "locations",
				Title: "Locations",
				Type:  "array",
				ItemsEnum: []string{
					"New York", "New Jersey", "San Francisco",
					"Los Angeles", "Chicago", "Seattle",
				},
			},
		},
	}

	t.Run("default pre-selection inline summary popup toggle and esc cancel restoration", func(t *testing.T) {
		m := newTestFormModel(t, KeyModeVim, fc, nil)
		rendered := m.FormViewState.Render(100, 24, true)
		assert.Contains(t, rendered, "[parameters, actions] (2 selected)")
		assert.Contains(t, rendered, "(none)")

		// Open <=5 popup via Space, navigate with vim j/k, toggle resolvers on and parameters off, then Esc to cancel.
		ApplyStartupKeys(m, []string{"<Space>j<Space>k<Space>"})
		require.True(t, m.FormViewState.EnumPopupOpen)
		popupView := m.FormViewState.Render(100, 24, true)
		assert.Contains(t, popupView, "[ ] parameters")
		assert.Contains(t, popupView, "[x] resolvers")
		assert.Contains(t, popupView, "[x] actions")

		ApplyStartupKeys(m, []string{"<Esc>"})
		assert.False(t, m.FormViewState.EnumPopupOpen)
		resAfterCancel := m.FormViewState.BuildResult(false)
		assert.Equal(t, []string{"parameters", "actions"}, resAfterCancel.Values["features"])
		assert.Equal(t, "acme-cli new solution", resAfterCancel.Command, "omitDefaults omits unchanged default selection")

		// Re-open via Enter, add "resolvers", confirm with Enter -> command emits --features parameters,resolvers,actions.
		ApplyStartupKeys(m, []string{"<Enter>j<Space><Enter>"})
		assert.False(t, m.FormViewState.EnumPopupOpen)
		assert.Contains(t, m.FormViewState.Render(100, 24, true), "[parameters, resolvers, actions] (3 selected)")
		assert.Equal(t, "acme-cli new solution --features parameters,resolvers,actions", m.FormViewState.CurrentCommand())
	})

	t.Run("filterable >5 popup supports Space toggle and multi-word filter with Tab or Ctrl+Space toggle", func(t *testing.T) {
		m := newTestFormModel(t, KeyModeVim, fc, nil)

		// Move to >5 editors field, open popup, type "neo", toggle with Space, clear filter with Ctrl+u, type "zed", toggle with Tab, confirm.
		ApplyStartupKeys(m, []string{"<Tab><Enter>neo<Space><C-u>zed<Tab><Enter>"})
		assert.False(t, m.FormViewState.EnumPopupOpen)
		assert.Equal(t, []string{"zed", "neovim"}, m.FormViewState.BuildResult(false).Values["editors"])

		// Move to >5 locations field containing spaces:
		// 1) Typing "New" then moving Down to "New Jersey" makes Space toggle "New Jersey" directly without resetting selection.
		// 2) Typing "San" + Space ("San ") + second Space toggles "San Francisco" instead of appending unbounded spaces.
		ApplyStartupKeys(m, []string{"<Tab><Enter>New<Down><Space><C-u>San<Space><Space><Enter>"})
		assert.False(t, m.FormViewState.EnumPopupOpen)
		res := m.FormViewState.BuildResult(false)
		assert.Equal(t, []string{"New Jersey", "San Francisco"}, res.Values["locations"])
		assert.Equal(
			t,
			`acme-cli new solution --editors zed,neovim --locations "New Jersey,San Francisco"`,
			res.Command,
		)

		// Also verify multi-word filter "New York" + C-Space toggle and Emacs popup keys (Ctrl+n, Ctrl+p, Ctrl+g, Home, End).
		m2 := newTestFormModel(t, KeyModeEmacs, fc, nil)
		// On <=5 features field: Home/End/Ctrl+n/Ctrl+p navigate; Ctrl+g cancels popup restoring default selection.
		ApplyStartupKeys(m2, []string{"<Enter><End><Space><Home><C-n><Space><C-p><C-g>"})
		assert.False(t, m2.FormViewState.EnumPopupOpen)
		assert.Equal(t, []string{"parameters", "actions"}, m2.FormViewState.BuildResult(false).Values["features"])

		// Re-open <=5 popup, End -> toggle "tests", confirm with Enter; then Tab to locations and toggle "New York" via C-Space.
		ApplyStartupKeys(m2, []string{"<Enter><End><Space><Enter><Tab><Tab><Enter>New York<C-Space><Enter>"})
		res2 := m2.FormViewState.BuildResult(false)
		assert.Equal(t, []string{"parameters", "actions", "tests"}, res2.Values["features"])
		assert.Equal(t, []string{"New York"}, res2.Values["locations"])
	})

	t.Run("clearing required multi-enum blocks submit with required error across keymaps", func(t *testing.T) {
		for _, mode := range []KeyMode{KeyModeVim, KeyModeEmacs, KeyModeFunction} {
			m := newTestFormModel(t, mode, fc, nil)
			// Ctrl+u clears inline selection on required multi-enum field.
			ApplyStartupKeys(m, []string{"<C-u>"})
			assert.Equal(t, "required", m.FormViewState.Fields[0].Err)
			assert.Contains(t, m.FormViewState.Render(90, 22, true), "(none)")

			submitKey := "<Ctrl+s>"
			if mode == KeyModeFunction {
				submitKey = "<F9>"
			}
			ApplyStartupKeys(m, []string{submitKey})
			assert.Nil(t, m.FormResult)

			// Select one item via popup and submit cleanly.
			ApplyStartupKeys(m, []string{"<Enter><Space><Enter>" + submitKey})
			require.NotNil(t, m.FormResult)
			assert.True(t, m.FormResult.Submitted)
			assert.Equal(t, []string{"parameters"}, m.FormResult.Values["features"])
		}
	})
}

func TestFormView_MultiEnumSecretPopupAndNarrowWidthBounds(t *testing.T) {
	fc := &FormDisplayConfig{
		Title:         "Secret Multi-Select",
		CommandPrefix: "vault-cli grant",
		ArgStyle:      FormArgStyleFlags,
		Fields: []FormFieldSchema{
			{
				Name:      "secretScopes",
				Title:     "Secret Scopes",
				Type:      "array",
				Format:    "password",
				WriteOnly: true,
				ItemsEnum: []string{
					"sec-read-alpha", "sec-write-beta", "sec-admin-gamma",
					"sec-audit-delta", "sec-rotate-eps", "sec-root-omega",
				},
			},
		},
	}

	m := newTestFormModel(t, KeyModeEmacs, fc, nil)
	m.DebugMode = true
	m.SnapshotMode = true

	// Open >5 secret multi-select popup, filter "omega", toggle via Tab, verify zero secret leakage in rendered output or debug logs.
	ApplyStartupKeys(m, []string{"<Enter>omega<Tab>"})
	require.True(t, m.FormViewState.EnumPopupOpen)
	assert.True(t, m.FormViewState.IsMaskedInput())

	popupOut := m.FormViewState.Render(90, 22, true)
	assert.NotContains(t, popupOut, "omega")
	assert.NotContains(t, popupOut, "sec-root-omega")
	assert.Contains(t, popupOut, "[x] ********")
	assert.Contains(t, popupOut, "•")
	for _, ev := range m.DebugEvents {
		assert.NotContains(t, ev.Message, "omega")
	}

	// Confirm selection and check narrow styled widths (80, 52, 32) never overflow terminal width.
	ApplyStartupKeys(m, []string{"<Enter>"})
	assert.False(t, m.FormViewState.EnumPopupOpen)
	for _, w := range []int{80, 52, 32} {
		rendered := m.FormViewState.Render(w, 16, false)
		for lineIdx, line := range strings.Split(rendered, "\n") {
			assert.LessOrEqual(t, ansiVisibleWidth(line), w+2, "width=%d line=%d overflowed", w, lineIdx)
		}
	}
	res := m.FormViewState.BuildResult(false)
	assert.Equal(t, []string{"sec-root-omega"}, res.Values["secretScopes"])
	assert.Equal(t, "vault-cli grant --secretScopes '********'", res.Command)
}

func TestFormView_MultiEnumEdgeCasesPlainTextAndLongScroll(t *testing.T) {
	t.Run("long >10 multi-enum scrolls zero-match blocks enter and paste filters cleanly", func(t *testing.T) {
		opts := make([]string, 12)
		for i := range 12 {
			opts[i] = fmt.Sprintf("choice-%02d", i+1)
		}
		fc := &FormDisplayConfig{
			Title:         "Long Multi-Enum",
			CommandPrefix: "runner exec",
			Fields: []FormFieldSchema{
				{
					Name:      "choices",
					Type:      "array",
					Default:   []any{"choice-01"},
					ItemsEnum: opts,
				},
			},
		}
		m := newTestFormModel(t, KeyModeVim, fc, nil)

		// Open popup, scroll down to 12th item, toggle it, then type zero-match filter and press Enter (must stay open).
		ApplyStartupKeys(m, []string{"<Enter><Down><Down><Down><Down><Down><Down><Down><Down><Down><Down><Down><Space>"})
		require.True(t, m.FormViewState.EnumPopupOpen)
		assert.Equal(t, 11, m.FormViewState.EnumPopupSelected)
		assert.Greater(t, m.FormViewState.EnumPopupScroll, 0)
		assert.Contains(t, m.FormViewState.Render(80, 20, true), "[x] choice-12")

		ApplyStartupKeys(m, []string{"zzz-none<Enter>"})
		assert.True(t, m.FormViewState.EnumPopupOpen)
		assert.Contains(t, m.FormViewState.Render(80, 20, true), "(no matching options)")

		// Clear filter via Ctrl+u, paste "choice-05", toggle via Space, and confirm with Enter.
		ApplyStartupKeys(m, []string{"<C-u>"})
		_, _ = m.Update(tea.PasteMsg{Content: "choice-05\r\n"})
		ApplyStartupKeys(m, []string{"<Space><Enter>"})
		assert.False(t, m.FormViewState.EnumPopupOpen)
		assert.Equal(t, []string{"choice-01", "choice-05", "choice-12"}, m.FormViewState.BuildResult(false).Values["choices"])
	})

	t.Run("clearing non-empty default emits empty slice and ResolvePlainTextForm formats typed multi-enums", func(t *testing.T) {
		rawSchema := []byte(`{
		  "type": "object",
		  "properties": {
		    "tags": {
		      "type": "array",
		      "default": ["web", "api"],
		      "items": { "type": "string", "enum": ["web", "api", "batch"] }
		    },
		    "ports": {
		      "type": "array",
		      "default": [80, 443],
		      "items": { "type": "integer", "enum": [80, 443, 8080] }
		    },
		    "mixed": {
		      "type": "array",
		      "default": ["auto", 1, true],
		      "items": { "enum": ["auto", 1, true] }
		    }
		  }
		}`)
		var schemaMap map[string]any
		require.NoError(t, UnmarshalJSONWithNumbers(rawSchema, &schemaMap))
		fields, err := ExtractFormFieldsFromJSONSchema(schemaMap, []string{"tags", "ports", "mixed"})
		require.NoError(t, err)

		omitFalse := false
		ds := &DisplaySchema{
			Version: "v1",
			Form: &FormDisplayConfig{
				Title:         "Plain Summary",
				CommandPrefix: "svc configure",
				ArgStyle:      FormArgStyleFlags,
				ShellDialect:  ShellDialectPOSIX,
				OmitDefaults:  &omitFalse,
				Fields:        fields,
			},
		}

		summary, cmd, ok := ResolvePlainTextForm(map[string]any{}, ds)
		require.True(t, ok)
		require.Len(t, summary, 3)
		assert.Equal(t, "web, api", summary[0].DisplayVal)
		assert.Equal(t, "80, 443", summary[1].DisplayVal)
		assert.Equal(t, "auto, 1, true", summary[2].DisplayVal)
		assert.Equal(t, "svc configure --tags web,api --ports 80,443 --mixed auto,1,true", cmd)

		// Unchecking all default tags overrides the non-empty default with an explicit empty []string{}.
		m := newTestFormModel(t, KeyModeVim, ds.Form, nil)
		ApplyStartupKeys(m, []string{"<Enter><Space><Down><Space><Enter>"})
		res := m.FormViewState.BuildResult(false)
		assert.Equal(t, []string{}, res.Values["tags"])
		assert.Equal(t, []any{"auto", 1, true}, res.Values["mixed"])

		// Invalid non-boolean uniqueItems and non-string itemsType fail schema extraction cleanly.
		_, err = ExtractFormFieldsFromJSONSchema(map[string]any{
			"properties": map[string]any{
				"bad": map[string]any{"type": "array", "uniqueItems": "yes"},
			},
		}, nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "uniqueItems must be a boolean")

		_, err = ExtractFormFieldsFromJSONSchema(map[string]any{
			"properties": map[string]any{
				"bad": map[string]any{"type": "array", "itemsType": 42},
			},
		}, nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "itemsType must be a string")

		// Non-JSON command & summary formatting for []int64, []float64, []bool, and empty-slice override on secret/non-secret defaults.
		typedSummaryDS := &DisplaySchema{
			Version: "v1",
			Form: &FormDisplayConfig{
				Title:         "Typed Flags Summary",
				CommandPrefix: "svc tune",
				ArgStyle:      FormArgStylePositionalKV,
				ShellDialect:  ShellDialectPOSIX,
				OmitDefaults:  &omitFalse,
				Fields: []FormFieldSchema{
					{Name: "ratios", Type: "array", ItemsType: "number", ItemsEnum: []string{"0.25", "1.5"}, Default: []float64{0.25, 1.5}},
					{Name: "toggles", Type: "array", ItemsType: "boolean", ItemsEnum: []string{"true", "false"}, Default: []bool{true, false}},
					{Name: "secretTags", Type: "array", WriteOnly: true, ItemsEnum: []string{"s1", "s2"}, Default: []string{"s1"}},
				},
			},
		}
		typedSummary, typedCmd, ok := ResolvePlainTextForm(map[string]any{
			"secretTags": []string{},
		}, typedSummaryDS)
		require.True(t, ok)
		assert.Equal(t, "0.25, 1.5", typedSummary[0].DisplayVal)
		assert.Equal(t, "true, false", typedSummary[1].DisplayVal)
		assert.False(t, typedSummary[2].HasValue, "explicit empty slice must not render dangling label or fake secret mask")
		assert.Empty(t, typedSummary[2].DisplayVal)
		assert.Equal(t, "svc tune ratios=0.25,1.5 toggles=true,false secretTags='********'", typedCmd)
		assert.Equal(t, "ids=10,20", BuildFormCommand(&FormDisplayConfig{ArgStyle: FormArgStylePositionalKV, ShellDialect: ShellDialectPOSIX}, []FormCommandArg{
			{Name: "ids", Type: "array", Value: []int64{10, 20}},
		}))
		assert.Equal(t, `"ids=10,20"`, BuildFormCommand(&FormDisplayConfig{ArgStyle: FormArgStylePositionalKV, ShellDialect: ShellDialectPowerShell}, []FormCommandArg{
			{Name: "ids", Type: "array", Value: []int64{10, 20}},
		}))

		// ResolvePlainTextForm respects PowerShell vs POSIX shellDialect.
		pwshPlainDS := &DisplaySchema{
			Version: "v1",
			Form: &FormDisplayConfig{
				CommandPrefix: "svc configure",
				ArgStyle:      FormArgStyleFlags,
				ShellDialect:  ShellDialectPowerShell,
				Fields: []FormFieldSchema{
					{Name: "msg", Type: "string"},
					{Name: "tags", Type: "array"},
				},
			},
		}
		_, pwshPlainCmd, ok := ResolvePlainTextForm(map[string]any{
			"msg":  "it's $HOME",
			"tags": []string{"web", "api"},
		}, pwshPlainDS)
		require.True(t, ok)
		assert.Equal(t, `svc configure --msg 'it''s $HOME' --tags "web,api"`, pwshPlainCmd)
	})
}

func TestShellQuote_DialectsAndCrossShell(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		input    string
		wantBash string
		wantPWSH string
	}{
		{
			name:     "empty string",
			input:    "",
			wantBash: "''",
			wantPWSH: "''",
		},
		{
			name:     "masked secret placeholder stays single-quoted",
			input:    MaskedSecretPlaceholder,
			wantBash: "'********'",
			wantPWSH: "'********'",
		},
		{
			name:     "safe bareword with internal at sign",
			input:    "bob@example.com",
			wantBash: "bob@example.com",
			wantPWSH: "bob@example.com",
		},
		{
			name:     "safe path and punctuation bareword",
			input:    "./path/to/file_1:v2+rc,3-4",
			wantBash: "./path/to/file_1:v2+rc,3-4",
			wantPWSH: `"./path/to/file_1:v2+rc,3-4"`,
		},
		{
			name:     "comma-separated list quoted in PowerShell",
			input:    "web,api",
			wantBash: "web,api",
			wantPWSH: `"web,api"`,
		},
		{
			name:     "leading at sign avoids PowerShell splatting",
			input:    "@alice",
			wantBash: `"@alice"`,
			wantPWSH: `"@alice"`,
		},
		{
			name:     "leading at sign with single quote and dollar",
			input:    "@it's $HOME",
			wantBash: `'@it'\''s $HOME'`,
			wantPWSH: `'@it''s $HOME'`,
		},
		{
			name:     "spaces and single quotes use cross-shell double quotes",
			input:    "my world is 'cool'",
			wantBash: `"my world is 'cool'"`,
			wantPWSH: `"my world is 'cool'"`,
		},
		{
			name:     "embedded double quote falls back to dialect single quotes",
			input:    `say "hello"`,
			wantBash: `'say "hello"'`,
			wantPWSH: `'say "hello"'`,
		},
		{
			name:     "dollar expansion and single quote",
			input:    "it's $HOME",
			wantBash: `'it'\''s $HOME'`,
			wantPWSH: `'it''s $HOME'`,
		},
		{
			name:     "backtick and single quote",
			input:    "val`n'x'",
			wantBash: "'val`n'\\''x'\\'''",
			wantPWSH: "'val`n''x'''",
		},
		{
			name:     "backslash path and single quote",
			input:    `C:\Users\o'connor\file\`,
			wantBash: `'C:\Users\o'\''connor\file\'`,
			wantPWSH: `'C:\Users\o''connor\file\'`,
		},
		{
			name:     "history expansion bang and percent env",
			input:    "ok! %TEMP%",
			wantBash: `'ok! %TEMP%'`,
			wantPWSH: `'ok! %TEMP%'`,
		},
		{
			name:     "smart double quotes fall back to single quotes",
			input:    "x\u201d; Write-Output PWN; #",
			wantBash: `'x` + "\u201d" + `; Write-Output PWN; #'`,
			wantPWSH: `'x` + "\u201d" + `; Write-Output PWN; #'`,
		},
		{
			name:     "smart single quotes escaped in PowerShell single-quote fallback",
			input:    "x\u2018a\u2019b\u201ac\u201bd $HOME",
			wantBash: "'x\u2018a\u2019b\u201ac\u201bd $HOME'",
			wantPWSH: "'x\u2018\u2018a\u2019\u2019b\u201a\u201ac\u201b\u201bd $HOME'",
		},
		{
			name:     "mixed ASCII and smart quotes",
			input:    "a\u2018b\u2019c\u201ad\u201be\u201cf\u201dg\u201eh'i\"j$k",
			wantBash: "'a\u2018b\u2019c\u201ad\u201be\u201cf\u201dg\u201eh'\\''i\"j$k'",
			wantPWSH: "'a\u2018\u2018b\u2019\u2019c\u201a\u201ad\u201b\u201be\u201cf\u201dg\u201eh''i\"j$k'",
		},
		{
			name:     "control characters stripped before quoting",
			input:    "hello\n\x1b[31m world",
			wantBash: `"hello[31m world"`,
			wantPWSH: `"hello[31m world"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.wantBash, ShellQuote(tc.input, ShellDialectPOSIX))
			assert.Equal(t, tc.wantPWSH, ShellQuote(tc.input, ShellDialectPowerShell))
		})
	}
}

func TestDetectShellDialect(t *testing.T) {
	t.Run("detectShellDialectFromEnv matrix", func(t *testing.T) {
		cases := []struct {
			name         string
			goos         string
			msystem      string
			psModulePath string
			shell        string
			want         ShellDialect
		}{
			{
				name: "linux default",
				goos: "linux",
				want: ShellDialectPOSIX,
			},
			{
				name:  "darwin zsh",
				goos:  "darwin",
				shell: "/bin/zsh",
				want:  ShellDialectPOSIX,
			},
			{
				name: "windows default",
				goos: "windows",
				want: ShellDialectPowerShell,
			},
			{
				name:         "windows git bash MSYSTEM wins over windows and PSModulePath",
				goos:         "windows",
				msystem:      "MINGW64",
				psModulePath: `C:\Program Files\PowerShell\Modules`,
				want:         ShellDialectPOSIX,
			},
			{
				name:         "macos pwsh session with PSModulePath",
				goos:         "darwin",
				psModulePath: "/Users/alice/.local/share/powershell/Modules",
				shell:        "/bin/zsh",
				want:         ShellDialectPowerShell,
			},
			{
				name:  "SHELL points to pwsh",
				goos:  "linux",
				shell: "/usr/local/bin/pwsh",
				want:  ShellDialectPowerShell,
			},
			{
				name:  "SHELL points to Windows powershell.exe",
				goos:  "linux",
				shell: `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`,
				want:  ShellDialectPowerShell,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				assert.Equal(t, tc.want, detectShellDialectFromEnv(tc.goos, tc.msystem, tc.psModulePath, tc.shell))
			})
		}
	})

	t.Run("DetectShellDialect reads process environment", func(t *testing.T) {
		t.Setenv("MSYSTEM", "")
		t.Setenv("PSModulePath", "/usr/local/share/powershell/Modules")
		t.Setenv("SHELL", "/bin/bash")
		assert.Equal(t, ShellDialectPowerShell, DetectShellDialect())

		t.Setenv("MSYSTEM", "UCRT64")
		assert.Equal(t, ShellDialectPOSIX, DetectShellDialect())

		t.Setenv("MSYSTEM", "")
		t.Setenv("PSModulePath", "")
		t.Setenv("SHELL", "/usr/local/bin/pwsh")
		assert.Equal(t, ShellDialectPowerShell, DetectShellDialect())

		t.Setenv("SHELL", "/bin/zsh")
		if runtime.GOOS == "windows" {
			assert.Equal(t, ShellDialectPowerShell, DetectShellDialect())
		} else {
			assert.Equal(t, ShellDialectPOSIX, DetectShellDialect())
		}
	})
}

func TestBuildFormCommandWithDialect_TargetAndArgStyles(t *testing.T) {
	t.Parallel()

	args := []FormCommandArg{
		{Name: "greeting", Type: "string", Value: "my world is 'cool'"},
		{Name: "expr", Type: "string", Value: "it's $HOME"},
		{Name: "neg", Type: "string", Value: "-it's $HOME"},
		{Name: "bad flag", Type: "string", Value: "v"},
		{Name: "dryRun", Type: "boolean", Value: false},
		{Name: "token", Type: "string", Value: "raw-secret", IsSecret: true},
	}

	flagsCfg := &FormDisplayConfig{
		Target:                "team's $app",
		CommandPrefix:         "acme-cli run {target}",
		commandPrefixTemplate: "acme-cli run {target}",
		ArgStyle:              FormArgStyleFlags,
	}

	assert.Equal(
		t,
		`acme-cli run 'team'\''s $app' --greeting "my world is 'cool'" --expr 'it'\''s $HOME' --neg='-it'\''s $HOME' "--bad flag" v --dryRun=false --token '********'`,
		BuildFormCommandWithDialect(flagsCfg, args, ShellDialectPOSIX),
	)
	assert.Equal(
		t,
		`acme-cli run 'team''s $app' --greeting "my world is 'cool'" --expr 'it''s $HOME' '--neg=-it''s $HOME' "--bad flag" v --dryRun=false --token '********'`,
		BuildFormCommandWithDialect(flagsCfg, args, ShellDialectPowerShell),
	)

	kvCfg := &FormDisplayConfig{
		CommandPrefix: "acme-cli exec",
		ArgStyle:      FormArgStylePositionalKV,
	}
	assert.Equal(
		t,
		`acme-cli exec greeting="my world is 'cool'" expr='it'\''s $HOME' neg='-it'\''s $HOME' "bad flag=v" dryRun=false token='********'`,
		BuildFormCommandWithDialect(kvCfg, args, ShellDialectPOSIX),
	)
	assert.Equal(
		t,
		`acme-cli exec "greeting=my world is 'cool'" 'expr=it''s $HOME' 'neg=-it''s $HOME' "bad flag=v" dryRun=false token='********'`,
		BuildFormCommandWithDialect(kvCfg, args, ShellDialectPowerShell),
	)
}

func TestFormView_InteractiveShellToggleAndShortcuts(t *testing.T) {
	t.Run("Alt+t and action bar toggle across vim and emacs", func(t *testing.T) {
		for _, mode := range []KeyMode{KeyModeVim, KeyModeEmacs} {
			t.Run(string(mode), func(t *testing.T) {
				fc := &FormDisplayConfig{
					Title:         "Shell Toggle",
					CommandPrefix: "acme-cli deploy",
					ShellDialect:  ShellDialectPOSIX,
					Fields: []FormFieldSchema{
						{Name: "note", Type: "string", Required: true},
					},
				}
				m := newTestFormModel(t, mode, fc, map[string]any{"note": "it's $HOME"})
				assert.Equal(t, `acme-cli deploy --note 'it'\''s $HOME'`, m.FormViewState.CurrentCommand())
				assert.Contains(t, m.FormViewState.Render(90, 20, true), "[ Shell: Bash ]")
				if mode == KeyModeEmacs {
					assert.Contains(t, m.FormViewState.FooterBar(), "M-t")
				} else {
					assert.Contains(t, m.FormViewState.FooterBar(), "Alt+t")
				}

				// Typing literal 't' in a focused text input must insert 't' rather than toggling shell.
				ApplyStartupKeys(m, []string{"t"})
				assert.Equal(t, ShellDialectPOSIX, m.FormViewState.effectiveShellDialect())
				assert.Equal(t, "it's $HOMEt", m.FormViewState.Fields[0].Input.Value())

				// Alt+t switches to PowerShell, flashes, updates preview, and updates BuildResult().Command.
				ApplyStartupKeys(m, []string{"<Alt+t>"})
				assert.Equal(t, ShellDialectPowerShell, m.FormViewState.effectiveShellDialect())
				assert.Equal(t, "✓ Command shell: PowerShell", m.FormViewState.FlashMsg)
				assert.Equal(t, `acme-cli deploy --note 'it''s $HOMEt'`, m.FormViewState.CurrentCommand())
				assert.Contains(t, m.FormViewState.Render(90, 20, true), "[ Shell: PowerShell ]")

				// Navigate to the [ Shell: PowerShell ] action button (Tab -> Right -> Right) and toggle back via Space.
				ApplyStartupKeys(m, []string{"<Tab><Right><Right><Space>"})
				assert.Equal(t, ShellDialectPOSIX, m.FormViewState.effectiveShellDialect())
				assert.Equal(t, "✓ Command shell: Bash", m.FormViewState.FlashMsg)
				assert.Equal(t, `acme-cli deploy --note 'it'\''s $HOMEt'`, m.FormViewState.BuildResult(true).Command)
			})
		}
	})

	t.Run("Function mode F6 toggle, compact narrow bar, and FooterBar width hiding", func(t *testing.T) {
		fc := &FormDisplayConfig{
			Title:         "Fn Toggle",
			CommandPrefix: "acme-cli run",
			ShellDialect:  ShellDialectPOSIX,
			Fields: []FormFieldSchema{
				{Name: "msg", Type: "string"},
			},
		}
		m := newTestFormModel(t, KeyModeFunction, fc, map[string]any{"msg": "it's $HOME"})
		m.OnFormPreview = func(vals map[string]any) (any, error) { return vals, nil }
		m.FormViewState.OnFormPreview = m.OnFormPreview

		assert.Contains(t, m.FormViewState.FooterBar(), "F6")

		ApplyStartupKeys(m, []string{"<F6>"})
		assert.Equal(t, ShellDialectPowerShell, m.FormViewState.effectiveShellDialect())
		assert.Equal(t, `acme-cli run --msg 'it''s $HOME'`, m.FormViewState.CurrentCommand())

		// Compact action bar (< 52 cols) shows [PWSH] / [Bash] and never overflows width.
		compactView := m.FormViewState.Render(46, 18, true)
		assert.Contains(t, compactView, "[PWSH]")
		for _, line := range strings.Split(compactView, "\n") {
			assert.LessOrEqual(t, ansiVisibleWidth(line), 46)
		}

		// Narrow width omits shell hint from FooterBar instead of clipping ANSI escapes.
		m.FormViewState.Width = 40
		narrowFooter := m.FormViewState.FooterBar()
		assert.NotContains(t, narrowFooter, "F6")
		assert.Contains(t, narrowFooter, "Esc")
	})

	t.Run("toggling shell re-quotes {target} in item forms", func(t *testing.T) {
		items := []any{
			map[string]any{
				"name": "app's $prod",
				"schema": map[string]any{
					"type": "object",
					"x-kvx-form": map[string]any{
						"commandPrefix": "acme-cli deploy {target}",
						"shellDialect":  "posix",
					},
					"properties": map[string]any{
						"env": map[string]any{"type": "string", "default": "dev"},
					},
				},
			},
		}
		ds := &DisplaySchema{
			Version: "v1",
			List: &ListDisplayConfig{
				TitleField:   "name",
				SplitPreview: SplitPreviewOff,
			},
		}
		m := InitialModel(items)
		m.Root = items
		m.Node = items
		m.NoColor = true
		m.KeyMode = KeyModeVim
		m.WinWidth = 100
		m.WinHeight = 24
		m.DisplaySchema = ds
		m.updateViewMode(items)

		ApplyStartupKeys(&m, []string{"<Enter>"})
		require.Equal(t, "form", m.ViewMode)
		assert.Equal(t, `acme-cli deploy 'app'\''s $prod'`, m.FormViewState.CurrentCommand())

		ApplyStartupKeys(&m, []string{"<Alt+t>"})
		assert.Equal(t, `acme-cli deploy 'app''s $prod'`, m.FormViewState.CurrentCommand())

		// Model.FormShellDialect overrides schema shellDialect ("posix") via openItemForm.
		mOverride := InitialModel(items)
		mOverride.Root = items
		mOverride.Node = items
		mOverride.NoColor = true
		mOverride.KeyMode = KeyModeVim
		mOverride.WinWidth = 100
		mOverride.WinHeight = 24
		mOverride.DisplaySchema = ds
		mOverride.FormShellDialect = ShellDialectPowerShell
		mOverride.updateViewMode(items)
		ApplyStartupKeys(&mOverride, []string{"<Enter>"})
		require.Equal(t, "form", mOverride.ViewMode)
		assert.Equal(t, ShellDialectPowerShell, mOverride.FormViewState.effectiveShellDialect())
		assert.Equal(t, `acme-cli deploy 'app''s $prod'`, mOverride.FormViewState.CurrentCommand())

		// Explicit ShellDialectAuto override resolves from environment before consulting schema.
		t.Setenv("MSYSTEM", "")
		t.Setenv("PSModulePath", "/tmp/psmodules")
		mAuto := InitialModel(items)
		mAuto.Root = items
		mAuto.Node = items
		mAuto.NoColor = true
		mAuto.KeyMode = KeyModeVim
		mAuto.WinWidth = 100
		mAuto.WinHeight = 24
		mAuto.DisplaySchema = ds
		mAuto.FormShellDialect = ShellDialectAuto
		mAuto.updateViewMode(items)
		ApplyStartupKeys(&mAuto, []string{"<Enter>"})
		require.Equal(t, "form", mAuto.ViewMode)
		assert.Equal(t, ShellDialectPowerShell, mAuto.FormViewState.effectiveShellDialect())
		assert.Equal(t, `acme-cli deploy 'app''s $prod'`, mAuto.FormViewState.CurrentCommand())

		// Expression result cloning preserves FormShellDialect before opening a form.
		exprItems := []any{
			map[string]any{
				"name": "app",
				"values": map[string]any{
					"env": "it's $HOME",
				},
				"schema": map[string]any{
					"type": "object",
					"x-kvx-form": map[string]any{
						"commandPrefix": "acme-cli deploy",
						"shellDialect":  "posix",
					},
					"properties": map[string]any{
						"env": map[string]any{"type": "string"},
					},
				},
			},
		}
		mExpr := InitialModel(exprItems)
		mExpr.Root = exprItems
		mExpr.Node = exprItems
		mExpr.NoColor = true
		mExpr.KeyMode = KeyModeVim
		mExpr.WinWidth = 100
		mExpr.WinHeight = 24
		mExpr.DisplaySchema = ds
		mExpr.FormShellDialect = ShellDialectPowerShell
		mExpr.updateViewMode(exprItems)
		cloned := mExpr.cloneExprResultModel(exprItems)
		assert.Equal(t, ShellDialectPowerShell, cloned.FormShellDialect)
		ApplyStartupKeys(&cloned, []string{"<Enter>"})
		require.Equal(t, "form", cloned.ViewMode)
		require.NotNil(t, cloned.FormViewState)
		assert.Equal(t, ShellDialectPowerShell, cloned.FormViewState.effectiveShellDialect())
		assert.Equal(t, `acme-cli deploy --env 'it''s $HOME'`, cloned.FormViewState.CurrentCommand())
	})
}

func TestShellQuoteEchoHelper(t *testing.T) {
	if os.Getenv("KVX_TEST_ECHO_ARGS") != "1" {
		return
	}
	encoded, err := json.Marshal(flag.Args())
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	_, _ = fmt.Fprintf(os.Stdout, "ARGS_JSON:%s\n", encoded)
}

func parseEchoedArgs(t *testing.T, out []byte) []string {
	t.Helper()
	for _, line := range strings.Split(string(out), "\n") {
		if raw, ok := strings.CutPrefix(strings.TrimSpace(line), "ARGS_JSON:"); ok {
			var args []string
			require.NoError(t, json.Unmarshal([]byte(raw), &args), "output=%q", string(out))
			return args
		}
	}
	t.Fatalf("missing ARGS_JSON marker in output: %q", string(out))
	return nil
}

func TestShellQuote_LiveShellRoundTrip(t *testing.T) {
	exe, err := os.Executable()
	require.NoError(t, err)

	values := []struct {
		name  string
		input string
	}{
		{name: "empty", input: ""},
		{name: "spaces and single quotes", input: "my world is 'cool'"},
		{name: "embedded double quotes", input: `say "hi"`},
		{name: "dollar expansion", input: "it's $HOME $(whoami) $env:PATH"},
		{name: "backticks and single quotes", input: "a`nb`t'c'"},
		{name: "windows path and trailing backslash", input: `C:\Users\alice\file\`},
		{name: "backslash double quote mix", input: `a\"b\c`},
		{name: "bang and percent", input: "ok! %TEMP%"},
		{name: "leading at sign", input: "@alice"},
		{name: "email bareword", input: "bob@example.com"},
		{name: "comma-separated array", input: "web,api"},
		{name: "json payload with embedded double quotes", input: `{"msg":"hi"}`},
		{name: "smart double quote injection", input: "x\u201d; Write-Output PWN; #"},
		{name: "smart single quote injection with dollar", input: "x\u2019; Write-Output PWN; # $HOME"},
		{name: "mixed ASCII and smart quotes", input: "a\u2018b\u2019c\u201ad\u201be\u201cf\u201dg\u201eh'i\"j$k"},
	}

	wantInputs := make([]string, len(values))
	for i, tc := range values {
		wantInputs[i] = tc.input
	}

	if shPath, err := exec.LookPath("sh"); err == nil {
		t.Run("posix sh", func(t *testing.T) {
			t.Run("ShellQuote batch", func(t *testing.T) {
				quotedArgs := make([]string, len(values))
				for i, tc := range values {
					quotedArgs[i] = ShellQuote(tc.input, ShellDialectPOSIX)
				}
				cmd := exec.CommandContext(
					t.Context(),
					shPath, "-c",
					`"$1" -test.run=^TestShellQuoteEchoHelper$ -- `+strings.Join(quotedArgs, " "),
					"sh", exe,
				)
				cmd.Env = append(os.Environ(), "KVX_TEST_ECHO_ARGS=1")
				out, err := cmd.CombinedOutput()
				require.NoError(t, err, "output=%s", string(out))
				assert.Equal(t, wantInputs, parseEchoedArgs(t, out))
			})

			t.Run("BuildFormCommandWithDialect flags end-to-end", func(t *testing.T) {
				cfg := &FormDisplayConfig{
					Target:                "app's $prod",
					CommandPrefix:         "mycli {target}",
					commandPrefixTemplate: "mycli {target}",
					ArgStyle:              FormArgStyleFlags,
				}
				formCmd := BuildFormCommandWithDialect(cfg, []FormCommandArg{
					{Name: "greeting", Type: "string", Value: "my world is 'cool'"},
					{Name: "expr", Type: "string", Value: "it's $HOME"},
					{Name: "neg", Type: "string", Value: "-it's $HOME"},
					{Name: "tags", Type: "array", Value: []string{"web", "api"}},
					{Name: "dryRun", Type: "boolean", Value: false},
				}, ShellDialectPOSIX)
				invoked := strings.Replace(formCmd, "mycli ", `"$KVX_TEST_EXE" -test.run=^TestShellQuoteEchoHelper$ -- `, 1)
				cmd := exec.CommandContext(t.Context(), shPath, "-c", invoked)
				cmd.Env = append(os.Environ(), "KVX_TEST_ECHO_ARGS=1", "KVX_TEST_EXE="+exe)
				out, err := cmd.CombinedOutput()
				require.NoError(t, err, "cmd=%s output=%s", formCmd, string(out))
				assert.Equal(t, []string{
					"app's $prod",
					"--greeting", "my world is 'cool'",
					"--expr", "it's $HOME",
					"--neg=-it's $HOME",
					"--tags", "web,api",
					"--dryRun=false",
				}, parseEchoedArgs(t, out))
			})

			t.Run("BuildFormCommandWithDialect positional-kv end-to-end", func(t *testing.T) {
				cfg := &FormDisplayConfig{
					CommandPrefix: "mycli",
					ArgStyle:      FormArgStylePositionalKV,
				}
				formCmd := BuildFormCommandWithDialect(cfg, []FormCommandArg{
					{Name: "greeting", Type: "string", Value: "my world is 'cool'"},
					{Name: "expr", Type: "string", Value: "it's $HOME $(whoami)"},
					{Name: "tags", Type: "array", Value: []string{"web", "api"}},
					{Name: "empty", Type: "string", Value: ""},
					{Name: "dryRun", Type: "boolean", Value: false},
				}, ShellDialectPOSIX)
				invoked := strings.Replace(formCmd, "mycli ", `"$KVX_TEST_EXE" -test.run=^TestShellQuoteEchoHelper$ -- `, 1)
				cmd := exec.CommandContext(t.Context(), shPath, "-c", invoked)
				cmd.Env = append(os.Environ(), "KVX_TEST_ECHO_ARGS=1", "KVX_TEST_EXE="+exe)
				out, err := cmd.CombinedOutput()
				require.NoError(t, err, "cmd=%s output=%s", formCmd, string(out))
				assert.Equal(t, []string{
					"greeting=my world is 'cool'",
					"expr=it's $HOME $(whoami)",
					"tags=web,api",
					"empty=",
					"dryRun=false",
				}, parseEchoedArgs(t, out))
			})
		})
	}

	if pwshPath, err := exec.LookPath("pwsh"); err == nil {
		t.Run("powershell pwsh", func(t *testing.T) {
			t.Run("ShellQuote batch", func(t *testing.T) {
				quotedArgs := make([]string, len(values))
				for i, tc := range values {
					quotedArgs[i] = ShellQuote(tc.input, ShellDialectPowerShell)
				}
				psCmd := `$PSNativeCommandArgumentPassing = 'Standard'; & $env:KVX_TEST_EXE '-test.run=^TestShellQuoteEchoHelper$' '--' ` + strings.Join(quotedArgs, " ")
				cmd := exec.CommandContext(t.Context(), pwshPath, "-NoProfile", "-NonInteractive", "-Command", psCmd)
				cmd.Env = append(os.Environ(), "KVX_TEST_ECHO_ARGS=1", "KVX_TEST_EXE="+exe)
				out, err := cmd.CombinedOutput()
				require.NoError(t, err, "output=%s", string(out))
				assert.Equal(t, wantInputs, parseEchoedArgs(t, out))
			})

			t.Run("BuildFormCommandWithDialect flags direct native invocation", func(t *testing.T) {
				cfg := &FormDisplayConfig{
					Target:                "app's $prod",
					CommandPrefix:         "mycli {target}",
					commandPrefixTemplate: "mycli {target}",
					ArgStyle:              FormArgStyleFlags,
				}
				formCmd := BuildFormCommandWithDialect(cfg, []FormCommandArg{
					{Name: "greeting", Type: "string", Value: "my world is 'cool'"},
					{Name: "expr", Type: "string", Value: "it's $HOME"},
					{Name: "neg", Type: "string", Value: "-it's $HOME"},
					{Name: "tags", Type: "array", Value: []string{"web", "api"}},
					{Name: "dryRun", Type: "boolean", Value: false},
				}, ShellDialectPowerShell)
				psCmd := `$PSNativeCommandArgumentPassing = 'Standard'; ` + strings.Replace(formCmd, "mycli ", `& $env:KVX_TEST_EXE '-test.run=^TestShellQuoteEchoHelper$' '--' `, 1)
				cmd := exec.CommandContext(t.Context(), pwshPath, "-NoProfile", "-NonInteractive", "-Command", psCmd)
				cmd.Env = append(os.Environ(), "KVX_TEST_ECHO_ARGS=1", "KVX_TEST_EXE="+exe)
				out, err := cmd.CombinedOutput()
				require.NoError(t, err, "cmd=%s output=%s", formCmd, string(out))
				assert.Equal(t, []string{
					"app's $prod",
					"--greeting", "my world is 'cool'",
					"--expr", "it's $HOME",
					"--neg=-it's $HOME",
					"--tags", "web,api",
					"--dryRun=false",
				}, parseEchoedArgs(t, out))
			})

			t.Run("BuildFormCommandWithDialect json direct native invocation", func(t *testing.T) {
				cfg := &FormDisplayConfig{
					CommandPrefix: "mycli",
					ArgStyle:      FormArgStyleJSON,
				}
				formCmd := BuildFormCommandWithDialect(cfg, []FormCommandArg{
					{Name: "msg", Type: "string", Value: "hi"},
					{Name: "note", Type: "string", Value: "x\u201d; Write-Output PWN; #"},
				}, ShellDialectPowerShell)
				psCmd := `$PSNativeCommandArgumentPassing = 'Standard'; ` + strings.Replace(formCmd, "mycli ", `& $env:KVX_TEST_EXE '-test.run=^TestShellQuoteEchoHelper$' '--' `, 1)
				cmd := exec.CommandContext(t.Context(), pwshPath, "-NoProfile", "-NonInteractive", "-Command", psCmd)
				cmd.Env = append(os.Environ(), "KVX_TEST_ECHO_ARGS=1", "KVX_TEST_EXE="+exe)
				out, err := cmd.CombinedOutput()
				require.NoError(t, err, "cmd=%s output=%s", formCmd, string(out))
				assert.Equal(t, []string{`{"msg":"hi","note":"x` + "\u201d" + `; Write-Output PWN; #"}`}, parseEchoedArgs(t, out))
			})

			t.Run("BuildFormCommandWithDialect positional-kv direct native invocation", func(t *testing.T) {
				cfg := &FormDisplayConfig{
					CommandPrefix: "mycli",
					ArgStyle:      FormArgStylePositionalKV,
				}
				formCmd := BuildFormCommandWithDialect(cfg, []FormCommandArg{
					{Name: "greeting", Type: "string", Value: "my world is 'cool'"},
					{Name: "expr", Type: "string", Value: "it's $HOME $(whoami)"},
					{Name: "tags", Type: "array", Value: []string{"web", "api"}},
					{Name: "empty", Type: "string", Value: ""},
					{Name: "dryRun", Type: "boolean", Value: false},
				}, ShellDialectPowerShell)
				psCmd := `$PSNativeCommandArgumentPassing = 'Standard'; ` + strings.Replace(formCmd, "mycli ", `& $env:KVX_TEST_EXE '-test.run=^TestShellQuoteEchoHelper$' '--' `, 1)
				cmd := exec.CommandContext(t.Context(), pwshPath, "-NoProfile", "-NonInteractive", "-Command", psCmd)
				cmd.Env = append(os.Environ(), "KVX_TEST_ECHO_ARGS=1", "KVX_TEST_EXE="+exe)
				out, err := cmd.CombinedOutput()
				require.NoError(t, err, "cmd=%s output=%s", formCmd, string(out))
				assert.Equal(t, []string{
					"greeting=my world is 'cool'",
					"expr=it's $HOME $(whoami)",
					"tags=web,api",
					"empty=",
					"dryRun=false",
				}, parseEchoedArgs(t, out))
			})
		})
	}
}

func TestFormView_StructuredObjectAndNestedArrays(t *testing.T) {
	t.Run("parses object and nested array defaults as JSON without map[] corruption", func(t *testing.T) {
		schemaMap := map[string]any{
			"type": "object",
			"properties": map[string]any{
				"packages": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"apt": map[string]any{"type": "string"},
						},
					},
					"default": []any{
						map[string]any{"apt": "git"},
					},
				},
				"matrix": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "string",
						},
					},
					"default": []any{
						[]any{"linux", "amd64"},
					},
				},
				"implicitObjects": map[string]any{
					"type": "array",
					"items": map[string]any{
						"properties": map[string]any{
							"name": map[string]any{"type": "string"},
						},
					},
				},
				"untypedDefault": map[string]any{
					"type": "array",
					"default": []any{
						map[string]any{"package": "git-core"},
						map[string]any{"package": "curl"},
						map[string]any{"package": "jq"},
						map[string]any{"package": "ripgrep"},
						map[string]any{"package": "fd-find"},
					},
				},
			},
		}

		fields, err := ExtractFormFieldsFromJSONSchema(schemaMap, []string{"packages", "matrix", "implicitObjects", "untypedDefault"})
		require.NoError(t, err)
		require.Len(t, fields, 4)
		assert.Equal(t, "object", fields[0].ItemsType)
		assert.Equal(t, "array", fields[1].ItemsType)
		assert.Equal(t, "object", fields[2].ItemsType)

		omitFalse := false
		fc := &FormDisplayConfig{
			Title:         "Structured Arrays",
			CommandPrefix: "tool run",
			ArgStyle:      FormArgStyleFlags,
			ShellDialect:  ShellDialectPOSIX,
			OmitDefaults:  &omitFalse,
			Fields:        fields,
		}
		m := newTestFormModel(t, KeyModeVim, fc, nil)

		rendered := m.FormViewState.Render(100, 28, true)
		assert.NotContains(t, rendered, "map[")
		assert.Contains(t, rendered, `[{"apt":"git"}]`)
		assert.Contains(t, rendered, `[["linux","amd64"]]`)
		assert.Contains(t, rendered, `[{"key":"value"}]`)
		assert.Contains(t, rendered, `[5 items] (JSON array)`)
		assert.Contains(t, rendered, `(JSON array)`)

		// Submitting untouched defaults preserves structured slices and formats CLI flags as JSON.
		resDefault := m.FormViewState.BuildResult(true)
		assert.Equal(t, []any{map[string]any{"apt": "git"}}, resDefault.Values["packages"])
		assert.Equal(t, []any{[]any{"linux", "amd64"}}, resDefault.Values["matrix"])
		assert.Contains(t, resDefault.Command, `--packages '[{"apt":"git"}]'`)
		assert.Contains(t, resDefault.Command, `--matrix '[["linux","amd64"]]'`)
		assert.NotContains(t, resDefault.Command, "map[")

		// Editing JSON array updates typed slice values cleanly even when objects contain commas.
		ApplyStartupKeys(m, []string{`[{"apt":"curl","ver":"8.0"},{"apt":"jq"}]`})
		resEdited := m.FormViewState.BuildResult(true)
		assert.Equal(t, []any{
			map[string]any{"apt": "curl", "ver": "8.0"},
			map[string]any{"apt": "jq"},
		}, resEdited.Values["packages"])
		assert.Contains(t, resEdited.Command, `--packages '[{"apt":"curl","ver":"8.0"},{"apt":"jq"}]'`)

		// Plain-text summary also outputs JSON without map[...] corruption.
		ds := &DisplaySchema{Version: "v1", Form: fc}
		summaryFields, summaryCmd, ok := ResolvePlainTextForm(map[string]any{}, ds)
		require.True(t, ok)
		assert.Equal(t, `[{"apt":"git"}]`, summaryFields[0].DisplayVal)
		assert.Equal(t, `[["linux","amd64"]]`, summaryFields[1].DisplayVal)
		assert.Contains(t, summaryCmd, `--packages '[{"apt":"git"}]'`)
		assert.NotContains(t, summaryCmd, "map[")
	})

	t.Run("validates JSON syntax, item types, and array bounds on structured array inputs", func(t *testing.T) {
		fc := &FormDisplayConfig{
			Title:         "Validate Structured Arrays",
			CommandPrefix: "tool run",
			Fields: []FormFieldSchema{
				{
					Name:        "objects",
					Type:        "array",
					ItemsType:   "object",
					Required:    true,
					MinItems:    intPtr(1),
					MaxItems:    intPtr(2),
					UniqueItems: true,
				},
				{
					Name:      "nested",
					Type:      "array",
					ItemsType: "array",
				},
			},
		}

		cases := []struct {
			name    string
			keys    string
			wantErr string
			field   int
		}{
			{
				name:    "invalid JSON syntax",
				keys:    "[{bad",
				wantErr: "must be a valid JSON array",
				field:   0,
			},
			{
				name:    "non-array JSON object",
				keys:    `{"apt":"git"}`,
				wantErr: "must be a valid JSON array",
				field:   0,
			},
			{
				name:    "scalar element in object array",
				keys:    `["git"]`,
				wantErr: "each item must be a JSON object",
				field:   0,
			},
			{
				name:    "empty array on required field",
				keys:    `[]`,
				wantErr: "required",
				field:   0,
			},
			{
				name:    "duplicate object violates uniqueItems",
				keys:    `[{"a":1},{"a":1}]`,
				wantErr: "items must be unique",
				field:   0,
			},
			{
				name:    "exceeds maxItems",
				keys:    `[{"a":1},{"a":2},{"a":3}]`,
				wantErr: "must have at most 2 item(s)",
				field:   0,
			},
			{
				name:    "object element in nested array field",
				keys:    `<Tab>[{"a":1}]`,
				wantErr: "each item must be a JSON array",
				field:   1,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				m := newTestFormModel(t, KeyModeVim, fc, nil)
				ApplyStartupKeys(m, []string{tc.keys})
				assert.Contains(t, m.FormViewState.Fields[tc.field].Err, tc.wantErr)
			})
		}

		// Valid nested array & json argStyle preserve exact integer numbers and structured types.
		mValid := newTestFormModel(t, KeyModeVim, &FormDisplayConfig{
			Title:         "Valid JSON Style",
			CommandPrefix: "tool run",
			ArgStyle:      FormArgStyleJSON,
			ShellDialect:  ShellDialectPOSIX,
			Fields: []FormFieldSchema{
				{Name: "objects", Type: "array", ItemsType: "object", Required: true},
				{Name: "nested", Type: "array", ItemsType: "array"},
			},
		}, nil)
		ApplyStartupKeys(mValid, []string{`[{"id":9007199254740993}]<Tab>[["a","b"]]`})
		res := mValid.FormViewState.BuildResult(true)
		assert.Equal(t, []any{map[string]any{"id": intOrInt64(9007199254740993)}}, res.Values["objects"])
		assert.Equal(t, []any{[]any{"a", "b"}}, res.Values["nested"])
		assert.Contains(t, res.Command, `"objects":[{"id":9007199254740993}]`)
		assert.Contains(t, res.Command, `"nested":[["a","b"]]`)
	})

	t.Run("explicit empty initial slice overrides non-nil structured default", func(t *testing.T) {
		fc := &FormDisplayConfig{
			Title:         "Empty Init Override",
			CommandPrefix: "tool run",
			OmitDefaults:  boolPtr(true),
			Fields: []FormFieldSchema{
				{
					Name:      "packages",
					Type:      "array",
					ItemsType: "object",
					Default:   []any{map[string]any{"apt": "git"}},
				},
			},
		}
		m := newTestFormModel(t, KeyModeVim, fc, map[string]any{
			"packages": []map[string]any{},
		})
		assert.Equal(t, "[]", m.FormViewState.Fields[0].Input.Value())
		res := m.FormViewState.BuildResult(true)
		assert.Equal(t, []any{}, res.Values["packages"])
		assert.Equal(t, `tool run --packages "[]"`, res.Command)
	})

	t.Run("handles minItems, secret masking, positional-kv/PowerShell, single-item long summary, and typed maps", func(t *testing.T) {
		longVal := strings.Repeat("x", 64)
		fc := &FormDisplayConfig{
			Title:         "Structured Edge Cases",
			CommandPrefix: "tool run",
			ArgStyle:      FormArgStylePositionalKV,
			ShellDialect:  ShellDialectPowerShell,
			OmitDefaults:  boolPtr(false),
			Fields: []FormFieldSchema{
				{
					Name:      "minCheck",
					Type:      "array",
					ItemsType: "object",
					MinItems:  intPtr(1),
				},
				{
					Name:      "secretItems",
					Type:      "array",
					ItemsType: "object",
					WriteOnly: true,
					Default:   []any{map[string]any{"token": "top-secret"}},
				},
				{
					Name:      "oneLong",
					Type:      "array",
					ItemsType: "object",
					Default:   []map[string]string{{"payload\x07": longVal}},
				},
			},
		}
		m := newTestFormModel(t, KeyModeVim, fc, nil)

		// Empty JSON array on non-required field with MinItems: 1 surfaces minItems error.
		ApplyStartupKeys(m, []string{"[]"})
		assert.Contains(t, m.FormViewState.Fields[0].Err, "must have at least 1 item(s)")

		// Valid edit clears minItems error and formats positional-kv PowerShell + masked secret.
		ApplyStartupKeys(m, []string{`<C-u>[{"k":"v\u0007"}]`})
		assert.Empty(t, m.FormViewState.Fields[0].Err)

		rendered := m.FormViewState.Render(100, 24, true)
		assert.Contains(t, rendered, MaskedSecretPlaceholder)
		assert.NotContains(t, rendered, "top-secret")
		assert.Contains(t, rendered, "[1 item] (JSON array)")

		res := m.FormViewState.BuildResult(true)
		assert.Contains(t, res.Command, `secretItems='********'`)
		assert.NotContains(t, res.Command, "top-secret")
		assert.Contains(t, res.Command, `minCheck=`)
		assert.Contains(t, res.Command, `oneLong=`)

		// Verify control-char stripping in typed Go map/slice formatting.
		formatted := formatFormArgString(FormCommandArg{
			Name:       "typed",
			Type:       "array",
			Structured: true,
			Value:      []map[string]string{{"k\x07": "v\x1b[31m"}},
		})
		assert.Equal(t, `[{"k":"v[31m"}]`, formatted)
	})

	t.Run("explicit empty initial slice preserved without default", func(t *testing.T) {
		fc := &FormDisplayConfig{
			Title:         "Empty Init Without Default",
			CommandPrefix: "tool run",
			Fields: []FormFieldSchema{
				{
					Name:      "packages",
					Type:      "array",
					ItemsType: "object",
				},
			},
		}
		m := newTestFormModel(t, KeyModeVim, fc, map[string]any{
			"packages": []any{},
		})
		assert.Equal(t, "[]", m.FormViewState.Fields[0].Input.Value())
		res := m.FormViewState.BuildResult(true)
		assert.Equal(t, []any{}, res.Values["packages"])
		assert.Equal(t, `tool run --packages "[]"`, res.Command)
	})

	t.Run("preserves JSON deeper than 64 levels and errors beyond max depth", func(t *testing.T) {
		fc := &FormDisplayConfig{
			Title:         "Deep JSON",
			CommandPrefix: "tool run",
			Fields: []FormFieldSchema{
				{
					Name:      "matrix",
					Type:      "array",
					ItemsType: "array",
				},
			},
		}
		m := newTestFormModel(t, KeyModeVim, fc, nil)

		deepJSON := strings.Repeat("[", 70) + `"leaf"` + strings.Repeat("]", 70)
		m.FormViewState.Fields[0].Input.SetValue(deepJSON)
		m.FormViewState.Fields[0].Touched = true
		m.FormViewState.revalidateFields()
		res := m.FormViewState.BuildResult(false)
		require.Empty(t, m.FormViewState.Fields[0].Err, "70-level nested JSON should be preserved without error")

		cur := res.Values["matrix"]
		for range 70 {
			arr, ok := cur.([]any)
			require.True(t, ok)
			require.Len(t, arr, 1)
			cur = arr[0]
		}
		assert.Equal(t, "leaf", cur)

		tooDeepJSON := strings.Repeat("[", maxStructuredJSONDepth+5) + `"leaf"` + strings.Repeat("]", maxStructuredJSONDepth+5)
		m.FormViewState.Fields[0].Input.SetValue(tooDeepJSON)
		m.FormViewState.Fields[0].Touched = true
		m.FormViewState.revalidateFields()
		errRes := m.FormViewState.BuildResult(false)
		assert.Equal(t, "JSON nesting exceeds maximum depth", m.FormViewState.Fields[0].Err)
		_, present := errRes.Values["matrix"]
		assert.False(t, present)
	})

	t.Run("preserves typed Go numeric defaults and unsigned integers", func(t *testing.T) {
		int32Val := int32(7)
		fc := &FormDisplayConfig{
			Title:         "Typed Numeric Defaults",
			CommandPrefix: "tool run",
			OmitDefaults:  boolPtr(false),
			Fields: []FormFieldSchema{
				{
					Name:      "counts",
					Type:      "array",
					ItemsType: "object",
					Default:   []map[string]int32{{"count": 3}},
				},
				{
					Name:      "nestedUints",
					Type:      "array",
					ItemsType: "array",
					Default:   []any{[]uint16{1, 2}, []uint64{math.MaxUint64}},
				},
				{
					Name:      "mixedPtrs",
					Type:      "array",
					ItemsType: "object",
					Default:   []map[string]any{{"ptr": &int32Val, "ratio": float32(1.5), "ok": true}},
				},
			},
		}
		m := newTestFormModel(t, KeyModeVim, fc, nil)
		assert.Contains(t, m.FormViewState.Fields[0].Input.Placeholder, `[{"count":3}]`)
		res := m.FormViewState.BuildResult(true)
		assert.Equal(t, []any{map[string]any{"count": 3}}, res.Values["counts"])
		assert.Equal(t, []any{
			[]any{1, 2},
			[]any{json.Number("18446744073709551615")},
		}, res.Values["nestedUints"])
		assert.Equal(t, []any{map[string]any{"ptr": 7, "ratio": float64(1.5), "ok": true}}, res.Values["mixedPtrs"])
		assert.Contains(t, res.Command, `--counts '[{"count":3}]'`)
	})

	t.Run("preserves control escapes in initial values while sanitizing command preview", func(t *testing.T) {
		fc := &FormDisplayConfig{
			Title:         "Control Escapes Init",
			CommandPrefix: "tool run",
			Fields: []FormFieldSchema{
				{
					Name:      "scripts",
					Type:      "array",
					ItemsType: "object",
				},
			},
		}
		m := newTestFormModel(t, KeyModeVim, fc, map[string]any{
			"scripts": []map[string]any{{"script": "first\nsecond", "k\x07": "v"}},
		})
		res := m.FormViewState.BuildResult(true)
		assert.Equal(t, []any{map[string]any{"script": "first\nsecond", "k\x07": "v"}}, res.Values["scripts"])
		assert.Contains(t, res.Command, `firstsecond`)
	})

	t.Run("preserves pre-populated initial depth error and clears on user edit", func(t *testing.T) {
		var nested any = "leaf"
		for range maxStructuredJSONDepth + 5 {
			nested = []any{nested}
		}
		fc := &FormDisplayConfig{
			Title:         "Initial Depth Error",
			CommandPrefix: "tool run",
			Fields: []FormFieldSchema{
				{
					Name:      "matrix",
					Type:      "array",
					ItemsType: "array",
					Default:   []any{[]any{"fallback"}},
				},
			},
		}
		m := newTestFormModel(t, KeyModeVim, fc, map[string]any{
			"matrix": nested,
		})
		assert.Equal(t, "JSON nesting exceeds maximum depth", m.FormViewState.Fields[0].Err)
		res := m.FormViewState.BuildResult(false)
		_, present := res.Values["matrix"]
		assert.False(t, present, "invalid initial depth should not fall back to default")

		ApplyStartupKeys(m, []string{"[]"})
		assert.Empty(t, m.FormViewState.Fields[0].Err)
		okRes := m.FormViewState.BuildResult(true)
		assert.Equal(t, []any{}, okRes.Values["matrix"])
	})

	t.Run("omits unchanged structured defaults across int64 and whole float64 representations", func(t *testing.T) {
		for _, defVal := range []any{
			[]map[string]any{{"count": int64(3)}},
			[]map[string]any{{"count": float64(3.0)}},
		} {
			fc := &FormDisplayConfig{
				Title:         "Omit Numeric Default",
				CommandPrefix: "tool run",
				OmitDefaults:  boolPtr(true),
				Fields: []FormFieldSchema{
					{
						Name:      "counts",
						Type:      "array",
						ItemsType: "object",
						Default:   defVal,
					},
				},
			}
			m := newTestFormModel(t, KeyModeVim, fc, nil)
			ApplyStartupKeys(m, []string{`[{"count":3}]`})
			res := m.FormViewState.BuildResult(true)
			assert.Equal(t, "tool run", res.Command)
		}
	})
}
