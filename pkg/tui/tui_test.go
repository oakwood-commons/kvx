package tui

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/google/cel-go/cel"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oakwood-commons/kvx/internal/ui"
	"github.com/oakwood-commons/kvx/pkg/core"
)

func TestDefaultExpressionProvider_ReturnsNonNil(t *testing.T) {
	provider := DefaultExpressionProvider()
	if provider == nil {
		t.Fatal("DefaultExpressionProvider returned nil")
	}
}

func TestSetExpressionProvider_AcceptsCustomProvider(t *testing.T) {
	// Create a mock provider
	mockProvider := &mockExpressionProvider{
		suggestions: []string{"test1", "test2"},
	}

	// Reset after test to avoid polluting other tests
	defer ResetExpressionProvider()

	SetExpressionProvider(mockProvider)

	// Verify it was set (indirect - through UI layer)
	// We can't directly verify without exposing UI internals,
	// but this tests the function doesn't panic
}

func TestNewCELExpressionProvider_CreatesValidProvider(t *testing.T) {
	env, err := cel.NewEnv(
		cel.Variable("_", cel.DynType),
	)
	if err != nil {
		t.Fatalf("failed to create CEL env: %v", err)
	}

	hints := map[string]string{
		"filter": "e.g. items.filter(x, x.active)",
	}

	provider := NewCELExpressionProvider(env, hints)
	if provider == nil {
		t.Fatal("NewCELExpressionProvider returned nil")
	}

	// Verify it can discover suggestions
	suggestions := provider.DiscoverSuggestions()
	if len(suggestions) == 0 {
		t.Error("expected some suggestions from CEL environment")
	}
}

func TestNewCELExpressionProvider_WithNilHints(t *testing.T) {
	env, err := cel.NewEnv(
		cel.Variable("_", cel.DynType),
	)
	if err != nil {
		t.Fatalf("failed to create CEL env: %v", err)
	}

	provider := NewCELExpressionProvider(env, nil)
	if provider == nil {
		t.Fatal("NewCELExpressionProvider returned nil with nil hints")
	}

	suggestions := provider.DiscoverSuggestions()
	if len(suggestions) == 0 {
		t.Error("expected suggestions even without hints")
	}
}

func TestWithIO_ReturnsOptions(t *testing.T) {
	in := bytes.NewBufferString("")
	out := bytes.NewBuffer(nil)

	opts := WithIO(in, out)
	if len(opts) == 0 {
		t.Error("expected WithIO to return options")
	}
}

func TestWithIO_NilInputsHandled(t *testing.T) {
	opts := WithIO(nil, nil)
	// Should return empty slice when both are nil
	if len(opts) != 0 {
		t.Errorf("expected 0 options for nil inputs, got %d", len(opts))
	}
}

func TestWithIO_OnlyInput(t *testing.T) {
	in := bytes.NewBufferString("")
	opts := WithIO(in, nil)
	if len(opts) != 1 {
		t.Errorf("expected 1 option for input only, got %d", len(opts))
	}
}

func TestWithIO_OnlyOutput(t *testing.T) {
	out := bytes.NewBuffer(nil)
	opts := WithIO(nil, out)
	if len(opts) != 1 {
		t.Errorf("expected 1 option for output only, got %d", len(opts))
	}
}

func TestDefaultNavigator_ReturnsNonNil(t *testing.T) {
	nav := DefaultNavigator()
	if nav == nil {
		t.Fatal("DefaultNavigator returned nil")
	}
}

func TestSetNavigator_AcceptsCustomNavigator(t *testing.T) {
	// Create mock navigator
	mockNav := &mockNavigator{}

	// Save and restore
	orig := DefaultNavigator()
	defer SetNavigator(orig)

	SetNavigator(mockNav)
	// Function should not panic
}

func TestRun_WithMinimalConfig(t *testing.T) {
	t.Skip("Skip Bubble Tea integration tests - requires proper terminal stdin handling")
	// This test verifies Run starts without panicking
	// We use WithIO to capture output and avoid interactive mode
	in := bytes.NewBufferString("q") // Send quit command
	out := bytes.NewBuffer(nil)

	cfg := Config{
		AppName: "test-app",
	}

	data := map[string]interface{}{"test": "value"}

	// Use a channel to signal test completion
	done := make(chan error, 1)
	go func() {
		// Run with test IO - this will start and quit immediately
		err := Run(data, cfg, WithIO(in, out)...)
		done <- err
	}()

	// Wait for Run to complete or timeout after 5 seconds
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("Run timed out - program did not exit cleanly")
	}
}

func TestRun_DefaultsAppName(t *testing.T) {
	t.Skip("Skip Bubble Tea integration tests - requires proper terminal stdin handling")
	in := bytes.NewBufferString("q")
	out := bytes.NewBuffer(nil)

	cfg := Config{
		AppName: "", // Empty - should default to "kvx"
	}

	data := map[string]interface{}{}
	done := make(chan error, 1)
	go func() {
		err := Run(data, cfg, WithIO(in, out)...)
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run with empty app name failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("Run timed out")
	}
}

func TestRun_WithDebugEnabled(t *testing.T) {
	t.Skip("Skip Bubble Tea integration tests - requires proper terminal stdin handling")
	in := bytes.NewBufferString("q")
	out := bytes.NewBuffer(nil)

	debugCalled := false
	cfg := Config{
		AppName:      "test",
		DebugEnabled: true,
		DebugSink: func(_ string) {
			debugCalled = true
		},
	}

	data := map[string]interface{}{}
	done := make(chan error, 1)
	go func() {
		err := Run(data, cfg, WithIO(in, out)...)
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run with debug failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("Run timed out")
	}

	// Debug sink may or may not be called depending on execution path
	// Just verify it doesn't crash
	_ = debugCalled
}

func TestRun_WithCustomMenu(t *testing.T) {
	t.Skip("Skip Bubble Tea integration tests - requires proper terminal stdin handling")
	in := bytes.NewBufferString("q")
	out := bytes.NewBuffer(nil)

	menu := ui.MenuConfig{
		F1:  ui.MenuItem{Enabled: true, Label: "Help"},
		F12: ui.MenuItem{Enabled: true, Label: "Quit"},
	}

	cfg := Config{
		AppName: "test",
		Menu:    &menu,
	}

	data := map[string]interface{}{}
	done := make(chan error, 1)
	go func() {
		err := Run(data, cfg, WithIO(in, out)...)
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run with custom menu failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("Run timed out")
	}
}

func TestRun_WithNoColor(t *testing.T) {
	t.Skip("Skip Bubble Tea integration tests - requires proper terminal stdin handling")
	in := bytes.NewBufferString("q")
	out := bytes.NewBuffer(nil)

	cfg := Config{
		AppName: "test",
		NoColor: true,
	}

	data := map[string]interface{}{}
	done := make(chan error, 1)
	go func() {
		err := Run(data, cfg, WithIO(in, out)...)
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run with no color failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("Run timed out")
	}

	// Verify output is plain (no ANSI codes)
	output := out.String()
	if strings.Contains(output, "\x1b[") {
		t.Log("output contains ANSI escape sequences; Bubble Tea may inject codes even in no-color mode")
	}
}

func TestRun_WithInitialExpression(t *testing.T) {
	t.Skip("Skip Bubble Tea integration tests - requires proper terminal stdin handling")
	in := bytes.NewBufferString("q")
	out := bytes.NewBuffer(nil)

	cfg := Config{
		AppName:     "test",
		InitialExpr: "_.test",
	}

	data := map[string]interface{}{"test": "value"}
	done := make(chan error, 1)
	go func() {
		err := Run(data, cfg, WithIO(in, out)...)
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run with initial expression failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("Run timed out")
	}
}

func TestRun_WithCustomDimensions(t *testing.T) {
	t.Skip("Skip Bubble Tea integration tests - requires proper terminal stdin handling")
	in := bytes.NewBufferString("q")
	out := bytes.NewBuffer(nil)

	cfg := Config{
		AppName: "test",
		Width:   100,
		Height:  40,
	}

	data := map[string]interface{}{}
	done := make(chan error, 1)
	go func() {
		err := Run(data, cfg, WithIO(in, out)...)
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run with custom dimensions failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("Run timed out")
	}
}

func TestRun_WithStartKeys(t *testing.T) {
	t.Skip("Skip Bubble Tea integration tests - requires proper terminal stdin handling")
	in := bytes.NewBufferString("")
	out := bytes.NewBuffer(nil)

	cfg := Config{
		AppName:   "test",
		StartKeys: []string{"q"}, // Quit immediately via start keys
	}

	data := map[string]interface{}{}
	done := make(chan error, 1)
	go func() {
		err := Run(data, cfg, WithIO(in, out)...)
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run with start keys failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("Run timed out")
	}
}

// Mock types for testing

type mockExpressionProvider struct {
	suggestions []string
}

func (m *mockExpressionProvider) Evaluate(expr string, root interface{}) (interface{}, error) {
	return root, nil
}

func (m *mockExpressionProvider) DiscoverSuggestions() []string {
	return m.suggestions
}

func (m *mockExpressionProvider) IsExpression(expr string) bool {
	return strings.Contains(expr, "[") || strings.Contains(expr, ".")
}

type mockNavigator struct{}

func (m *mockNavigator) NodeAtPath(root interface{}, path string) (interface{}, error) {
	return root, nil
}

func TestRenderSnapshot_StatusInputAndCustomOpenURL(t *testing.T) {
	data := map[string]any{
		"title": "Verify Session",
		"url":   "https://example.com/verify",
		"messages": []any{
			"Complete verification in your browser.",
		},
	}
	schema := &DisplaySchema{
		Version: "v1",
		Status: &StatusDisplayConfig{
			TitleField:   "title",
			MessageField: "messages",
			WaitMessage:  "Waiting for callback...",
			DisplayFields: []StatusFieldDisplay{
				{Label: "Endpoint", Field: "url"},
			},
			Actions: []StatusActionConfig{
				{
					Label: "Copy URL",
					Type:  "copy-value",
					Field: "url",
					Keys:  StatusKeyBindings{Vim: "c", Emacs: "alt+c", Function: "f2"},
				},
				{
					Label: "Open",
					Type:  "open-url",
					Field: "url",
					Keys:  StatusKeyBindings{Vim: "o", Emacs: "alt+o", Function: "f3"},
				},
			},
			Input: &StatusInputConfig{
				Label:       "Paste callback URL from browser:",
				Placeholder: "http://localhost:45189/?token=...",
				Masked:      true,
			},
		},
	}

	done := make(chan StatusResult, 1)
	var openedURL string

	cfg := DefaultConfig()
	cfg.AppName = "demo"
	cfg.Width = 100
	cfg.Height = 24
	cfg.NoColor = true
	cfg.DisplaySchema = schema
	cfg.Done = done
	cfg.OpenURL = func(u string) error {
		openedURL = u
		return nil
	}

	// Frame-1 snapshot: shows helper label, placeholder, waiting message, and safe footer hints.
	frame1 := RenderSnapshot(data, cfg)
	if !strings.Contains(frame1, "Paste callback URL from browser:") {
		t.Fatalf("expected input label in snapshot, got:\n%s", frame1)
	}
	if !strings.Contains(frame1, "http://localhost:45189/?token=...") {
		t.Fatalf("expected input placeholder in snapshot, got:\n%s", frame1)
	}
	if !strings.Contains(frame1, "Waiting for callback...") {
		t.Fatalf("expected wait message in snapshot, got:\n%s", frame1)
	}
	if !strings.Contains(frame1, "Enter submit") || !strings.Contains(frame1, "F2/Alt+c") || !strings.Contains(frame1, "F3/Alt+o") {
		t.Fatalf("expected active-input footer hints in snapshot, got:\n%s", frame1)
	}

	// Simulated raw-keystroke paste containing q, c, o, /, ?, f, e, v + F3 custom OpenURL trigger.
	rawURL := "http://localhost:45189/verify?req=foo&token=qcovef"
	cfg.StartKeys = []string{rawURL, "<F3>"}
	afterPaste := RenderSnapshot(data, cfg)

	if openedURL != "https://example.com/verify" {
		t.Fatalf("expected custom OpenURL to receive https://example.com/verify, got %q", openedURL)
	}
	if strings.Contains(afterPaste, "qcovef") {
		t.Fatalf("masked snapshot must not leak raw input text:\n%s", afterPaste)
	}
	if !strings.Contains(afterPaste, "(50 chars)") {
		t.Fatalf("expected masked char counter (50 chars) in snapshot, got:\n%s", afterPaste)
	}
	if !strings.Contains(afterPaste, "•") {
		t.Fatalf("expected bullet masking in snapshot, got:\n%s", afterPaste)
	}
	if !strings.Contains(afterPaste, "Opened in browser") {
		t.Fatalf("expected open-url flash message in snapshot, got:\n%s", afterPaste)
	}
}

func TestRenderSnapshot_StatusInputRejectedSubmissionShowsWarning(t *testing.T) {
	data := map[string]any{
		"title": "Verify Session",
	}
	schema := &DisplaySchema{
		Version: "v1",
		Status: &StatusDisplayConfig{
			TitleField:  "title",
			WaitMessage: "Waiting for callback...",
			Input: &StatusInputConfig{
				Label:  "Paste callback URL:",
				Masked: true,
			},
		},
	}

	done := make(chan StatusResult, 1)
	cfg := DefaultConfig()
	cfg.AppName = "demo"
	cfg.Width = 100
	cfg.Height = 20
	cfg.NoColor = true
	cfg.DisplaySchema = schema
	cfg.Done = done
	cfg.StartKeys = []string{"bad-callback-url", "<CR>"}
	cfg.OnStatusInput = func(string) error {
		return errors.New("missing token query parameter")
	}

	snap := RenderSnapshot(data, cfg)
	if !strings.Contains(snap, "missing token query parameter") {
		t.Fatalf("expected rejected submission warning flash in snapshot, got:\n%s", snap)
	}
	if !strings.Contains(snap, "Paste callback URL:") {
		t.Fatalf("expected input to remain visible for retry after rejected submission, got:\n%s", snap)
	}
}

func TestRenderSnapshot_SplitPreviewAndStartKeys(t *testing.T) {
	longNotes := strings.Repeat("Detailed operational paragraph line.\n", 20)
	items := []any{
		map[string]any{"name": "gateway", "displayName": "Gateway Service", "status": "running", "notes": "Gateway summary"},
		map[string]any{"name": "worker", "displayName": "Worker Service", "status": "ready", "notes": longNotes},
	}
	schema := &DisplaySchema{
		Version:         "v1",
		CollectionTitle: "Catalog",
		List: &ListDisplayConfig{
			TitleField: "name",
		},
		Detail: &DetailDisplayConfig{
			TitleField: "displayName",
			Sections: []DetailSection{
				{Title: "Notes", Fields: []string{"notes"}, Layout: DisplayLayoutParagraph},
			},
		},
	}

	cfg := DefaultConfig()
	cfg.Width = 120
	cfg.Height = 14
	cfg.NoColor = true
	cfg.SplitPreview = SplitPreviewAlways
	cfg.SplitRatio = 0.25
	cfg.DisplaySchema = schema
	cfg.StartKeys = []string{"j", "<Tab>", "<PgDn>"}

	snap := RenderSnapshot(items, cfg)
	if !strings.Contains(snap, "Catalog") || !strings.Contains(snap, "Worker Service") {
		t.Fatalf("expected master-detail split panes in snapshot, got:\n%s", snap)
	}
	if !strings.Contains(snap, "Esc: list") || strings.Contains(snap, " 1-") {
		t.Fatalf("expected focused and scrolled right pane in snapshot, got:\n%s", snap)
	}
	lines := strings.Split(strings.TrimRight(snap, "\n"), "\n")
	if len(lines) == 0 {
		t.Fatal("expected non-empty snapshot")
	}
	// With Width=120 and SplitRatio=0.25, left pane is 30 cols wide, so the second top-left corner sits at rune index 30.
	plainTop := strings.ReplaceAll(lines[0], "\x1b[m", "")
	runes := []rune(plainTop)
	if len(runes) <= 30 || (runes[30] != '┌' && runes[30] != '╭') {
		t.Fatalf("expected SplitRatio=0.25 to place right pane border at col 30, got top border: %q", plainTop)
	}
}

func TestRenderSnapshot_DefaultExplorerPolish(t *testing.T) {
	var logLines []string
	for i := 1; i <= 35; i++ {
		logLines = append(logLines, fmt.Sprintf("entry-%02d: payload line", i))
	}
	raw := map[string]any{
		"items": []map[string]any{
			{"name": "chamomile", "origin": "egypt"},
			{"name": "earl-grey", "origin": "england"},
			{"name": "matcha", "origin": "japan"},
		},
		"longLog": strings.Join(logLines, "\n"),
		"meta":    "info",
	}
	data, err := core.LoadObject(raw)
	if err != nil {
		t.Fatalf("core.LoadObject failed: %v", err)
	}

	baseCfg := func(keys ...string) Config {
		cfg := DefaultConfig()
		cfg.Width = 80
		cfg.Height = 16
		cfg.NoColor = true
		cfg.StartKeys = keys
		return cfg
	}

	// 1. Typing in '/' keeps the table visible and footer advertises 'p print' and 'q quit'.
	typingSnap := RenderSnapshot(data, baseCfg("/mat"))
	if !strings.Contains(typingSnap, "items") || !strings.Contains(typingSnap, "longLog") {
		t.Fatalf("expected table rows to remain visible while typing search query, got:\n%s", typingSnap)
	}
	if !strings.Contains(typingSnap, "p print") || !strings.Contains(typingSnap, "q quit") {
		t.Fatalf("expected footer to advertise 'p print' and 'q quit', got:\n%s", typingSnap)
	}

	// 2. Committed search shows real paths (items[2].name) instead of (value).
	searchSnap := RenderSnapshot(data, baseCfg("/matcha<Enter>"))
	if !strings.Contains(searchSnap, "items[2].name") {
		t.Fatalf("expected real path in search results KEY column, got:\n%s", searchSnap)
	}
	if strings.Contains(searchSnap, "(value)") {
		t.Fatalf("search results must not overwrite scalar keys with (value), got:\n%s", searchSnap)
	}

	// 3. Raw array view shows '[0] chamomile' summaries and 'f' filters preserving original index '[2] matcha'.
	arrSnap := RenderSnapshot(data, baseCfg("<Enter>"))
	if !strings.Contains(arrSnap, "[0] chamomile") || !strings.Contains(arrSnap, "[2] matcha") {
		t.Fatalf("expected array row summaries in raw mode, got:\n%s", arrSnap)
	}
	arrFilterSnap := RenderSnapshot(data, baseCfg("<Enter>fmatcha"))
	if !strings.Contains(arrFilterSnap, "[2] matcha") || strings.Contains(arrFilterSnap, "[0] chamomile") {
		t.Fatalf("expected filtered array to preserve index [2] matcha, got:\n%s", arrFilterSnap)
	}

	// 4. Opening long string row (items -> j -> longLog -> Enter) and pressing G scrolls to the bottom.
	scalarSnap := RenderSnapshot(data, baseCfg("j<Enter>G"))
	if !strings.Contains(scalarSnap, "entry-35:") || strings.Contains(scalarSnap, "entry-01:") {
		t.Fatalf("expected scalar view scrolled to bottom with G, got:\n%s", scalarSnap)
	}

	// 5. '?' toggles help open and second '?' closes it again.
	helpCfg := baseCfg("?")
	helpCfg.Height = 24
	helpOpenSnap := RenderSnapshot(data, helpCfg)
	if !strings.Contains(helpOpenSnap, "Help") || !strings.Contains(helpOpenSnap, "p / q") {
		t.Fatalf("expected help overlay on first '?', got:\n%s", helpOpenSnap)
	}
	helpCfg.StartKeys = []string{"??"}
	helpClosedSnap := RenderSnapshot(data, helpCfg)
	if strings.Contains(helpClosedSnap, "p / q") || !strings.Contains(helpClosedSnap, "longLog") {
		t.Fatalf("expected second '?' to close help overlay, got:\n%s", helpClosedSnap)
	}
}

func TestTTYGuard_RunAndRunForm(t *testing.T) {
	origIsTTY := isTerminalFileFn
	origCanOpenTTY := canOpenTTYFn
	t.Cleanup(func() {
		isTerminalFileFn = origIsTTY
		canOpenTTYFn = origCanOpenTTY
	})

	formSchema := []byte(`{
		"type": "object",
		"x-kvx-form": { "title": "Guard Test" },
		"properties": { "name": { "type": "string" } }
	}`)

	t.Run("fails fast with ErrNonInteractive when stdout is not a terminal", func(t *testing.T) {
		isTerminalFileFn = func(_ *os.File) bool { return false }
		canOpenTTYFn = func() bool { return true }

		err := Run(map[string]any{"k": "v"}, DefaultConfig())
		require.ErrorIs(t, err, ErrNonInteractive)

		res, err := RunForm(nil, formSchema, DefaultConfig())
		require.ErrorIs(t, err, ErrNonInteractive)
		assert.Nil(t, res)
	})

	t.Run("nil ProgramOption alone does not bypass TTY guard", func(t *testing.T) {
		isTerminalFileFn = func(_ *os.File) bool { return false }
		canOpenTTYFn = func() bool { return false }

		err := Run(map[string]any{"k": "v"}, DefaultConfig(), nil)
		require.ErrorIs(t, err, ErrNonInteractive)
	})

	t.Run("allows piped stdin when stdout is a TTY and controlling TTY can be opened", func(t *testing.T) {
		openCalls := 0
		isTerminalFileFn = func(f *os.File) bool { return f == os.Stdout }
		canOpenTTYFn = func() bool {
			openCalls++
			return true
		}

		require.NoError(t, checkInteractiveTTY(DefaultConfig(), nil))
		assert.Equal(t, 1, openCalls)
	})

	t.Run("rejects piped stdin when stdout is a TTY but controlling TTY cannot be opened", func(t *testing.T) {
		isTerminalFileFn = func(f *os.File) bool { return f == os.Stdout }
		canOpenTTYFn = func() bool { return false }

		err := Run(map[string]any{"k": "v"}, DefaultConfig())
		require.ErrorIs(t, err, ErrNonInteractive)

		_, err = RunForm(nil, formSchema, DefaultConfig())
		require.ErrorIs(t, err, ErrNonInteractive)
	})

	t.Run("allows normal interactive session when both stdin and stdout are TTYs", func(t *testing.T) {
		openCalls := 0
		isTerminalFileFn = func(f *os.File) bool { return f == os.Stdout || f == os.Stdin }
		canOpenTTYFn = func() bool {
			openCalls++
			return false
		}

		require.NoError(t, checkInteractiveTTY(DefaultConfig(), nil))
		assert.Equal(t, 0, openCalls)
	})

	t.Run("Config.NoTTYGuard bypasses guard even when neither stream is a TTY", func(t *testing.T) {
		isTerminalFileFn = func(_ *os.File) bool { return false }
		canOpenTTYFn = func() bool { return false }

		cfg := DefaultConfig()
		cfg.NoTTYGuard = true
		require.NoError(t, checkInteractiveTTY(cfg, nil))
	})

	t.Run("headless ProgramOptions bypass guard and run cleanly in non-TTY environment", func(t *testing.T) {
		isTerminalFileFn = func(_ *os.File) bool { return false }
		canOpenTTYFn = func() bool { return false }

		cfg := DefaultConfig()
		cfg.NoColor = true
		cfg.Width = 80
		cfg.Height = 24
		cfg.StartKeys = []string{"q"}

		err := Run(
			map[string]any{"hello": "world"},
			cfg,
			tea.WithoutRenderer(),
			tea.WithInput(bytes.NewReader(nil)),
		)
		require.NoError(t, err)
	})
}
