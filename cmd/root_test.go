package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-logr/logr"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	runewidth "github.com/mattn/go-runewidth"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/oakwood-commons/kvx/internal/formatter"
	"github.com/oakwood-commons/kvx/internal/navigator"
	ui "github.com/oakwood-commons/kvx/internal/ui"
	"github.com/oakwood-commons/kvx/pkg/tui"
)

//nolint:gochecknoinits // test setup to initialize theme presets
func init() {
	// Initialize themes with basic configuration for testing.
	// This populates ui.ThemePresets which tests reference.
	cfg := &ui.ThemeConfigFile{
		Themes: map[string]ui.ThemeConfig{
			"dark": {
				KeyColor:       "14",
				ValueColor:     "248",
				HeaderFG:       "15",
				HeaderBG:       "236",
				SelectedFG:     "16",
				SelectedBG:     "240",
				SeparatorColor: "240",
				InputBG:        "236",
				InputFG:        "15",
				StatusColor:    "240",
				StatusError:    "196",
				StatusSuccess:  "46",
				DebugColor:     "246",
				FooterFG:       "15",
				FooterBG:       "240",
				HelpKey:        "14",
				HelpValue:      "248",
			},
			"warm": {
				KeyColor:       "215",
				ValueColor:     "223",
				HeaderFG:       "16",
				HeaderBG:       "94",
				SelectedFG:     "16",
				SelectedBG:     "130",
				SeparatorColor: "130",
				InputBG:        "94",
				InputFG:        "16",
				StatusColor:    "130",
				StatusError:    "196",
				StatusSuccess:  "76",
				DebugColor:     "173",
				FooterFG:       "16",
				FooterBG:       "130",
				HelpKey:        "215",
				HelpValue:      "223",
			},
			"cool": {
				KeyColor:       "39",
				ValueColor:     "51",
				HeaderFG:       "16",
				HeaderBG:       "24",
				SelectedFG:     "16",
				SelectedBG:     "27",
				SeparatorColor: "27",
				InputBG:        "24",
				InputFG:        "16",
				StatusColor:    "27",
				StatusError:    "196",
				StatusSuccess:  "51",
				DebugColor:     "45",
				FooterFG:       "16",
				FooterBG:       "27",
				HelpKey:        "39",
				HelpValue:      "51",
			},
		},
	}
	_ = ui.InitializeThemes(cfg)
}

// captureOutput runs fn while capturing stdout into a string.
func captureOutput(t *testing.T, fn func()) string {
	t.Helper()
	// Save original stdout
	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = w
	// Drain the pipe in a goroutine to prevent deadlock when output
	// exceeds the OS pipe buffer (4 KB on Windows).
	var buf bytes.Buffer
	var copyErr error
	done := make(chan struct{})
	go func() {
		_, copyErr = io.Copy(&buf, r)
		close(done)
	}()
	// Run function
	fn()
	// Restore stdout and close writer so the reader goroutine sees EOF.
	_ = w.Close()
	os.Stdout = orig
	// Wait for the reader to finish.
	<-done
	if copyErr != nil {
		t.Fatalf("copy: %v", copyErr)
	}
	_ = r.Close()
	return buf.String()
}

func resetRootCmdState() {
	interactive = false
	output = "auto"
	expression = ""
	whereExpr = ""
	searchTerm = ""
	debug = false
	noColor = false
	renderSnapshot = false
	helpInteractive = false
	configMode = false
	columnOrder = nil
	startKeys = nil
	snapshotWidth = 0
	snapshotHeight = 0
	configFile = ""
	themeName = ""
	schemaFile = ""
	autoDecode = ""
	watchInterval = 0
	ui.SetMenuConfig(ui.DefaultMenuConfig())

	rootCmd.SetArgs(nil)
	rootCmd.Flags().VisitAll(func(f *pflag.Flag) {
		_ = f.Value.Set(f.DefValue)
		f.Changed = false
	})
	if f := configGetCmd.Flags().Lookup("interactive"); f != nil {
		_ = f.Value.Set(f.DefValue)
		f.Changed = false
	}
	// StringSliceVar flags reset to "[]" which cobra parses as []string{"[]"};
	// explicitly clear slice vars after VisitAll.
	columnOrder = nil
	startKeys = nil
}

func runCLI(t *testing.T, args []string) string {
	t.Helper()
	resetRootCmdState()
	// Isolate from user config by pointing XDG_CONFIG_HOME to a temp dir.
	origXDG := os.Getenv("XDG_CONFIG_HOME")
	tmpDir := t.TempDir()
	_ = os.Setenv("XDG_CONFIG_HOME", tmpDir)
	t.Cleanup(func() {
		if origXDG == "" {
			_ = os.Unsetenv("XDG_CONFIG_HOME")
		} else {
			_ = os.Setenv("XDG_CONFIG_HOME", origXDG)
		}
	})
	os.Args = args
	return captureOutput(t, func() {
		if err := Execute(); err != nil {
			t.Fatalf("Execute error: %v", err)
		}
	})
}

func TestCLI_TablePrintsScalarPlain(t *testing.T) {
	// kvx tests/sample.yaml --no-color -e '_.name'
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-e", "_.name"})
	expected := "kvx-catalog\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestCLI_TablePrintsSimpleArrayLines(t *testing.T) {
	// kvx tests/sample.yaml --no-color -e '_.items[0].tags'
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-e", "_.items[0].tags"})
	expected := "herbal\ncalming\ncaffeine-free\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestRenderBorderedTableWithOptionsColumnarNever(t *testing.T) {
	node := []interface{}{
		map[string]interface{}{"name": "Alice", "age": 30},
	}

	out := renderBorderedTableWithOptions(node, true, 0, 0, 80, "kvx", "_", formatter.TableFormatOptions{
		ColumnarMode: "never",
		ArrayStyle:   "index",
	})
	if !strings.Contains(out, "{\"") {
		t.Fatalf("expected key/value JSON string in output, got %q", out)
	}
}

func TestCLI_JSONScalarIsValid(t *testing.T) {
	// kvx tests/sample.yaml -o json -e '_.name'
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "-o", "json", "-e", "_.name"})
	expected := "\"kvx-catalog\"\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestCLI_YAMLArrayIsValid(t *testing.T) {
	// kvx tests/sample.yaml -o yaml -e '_.items[0].tags'
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "-o", "yaml", "-e", "_.items[0].tags"})
	expected := "- herbal\n- calming\n- caffeine-free\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestCLI_EvaluatesArrayLiteralExpression(t *testing.T) {
	// kvx --no-color -e '[1,2][0]'
	out := runCLI(t, []string{"kvx", "--no-color", "-e", "[1,2][0]"})
	expected := "1\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestCLI_EvaluatesFunctionCallExpression(t *testing.T) {
	// kvx tests/sample.yaml --no-color -e 'string(_.active)'
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-e", "string(_.active)"})
	expected := "true\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestCLI_EvaluatesComplexFunctionCallExpression(t *testing.T) {
	// kvx tests/sample.yaml --no-color -e 'string(_.items[0].name.contains("ch"))'
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-e", "string(_.items[0].name.contains(\"ch\"))"})
	expected := "true\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestCLI_EvaluatesMapLiteralExpression(t *testing.T) {
	// kvx --no-color -e '{"a":1,"b":2}.a'
	out := runCLI(t, []string{"kvx", "--no-color", "-e", "{\"a\":1,\"b\":2}.a"})
	expected := "1\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestTerminalDeviceNames(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		in  string
		out string
	}{
		"windows": {in: "CONIN$", out: "CONOUT$"},
		"linux":   {in: "/dev/tty", out: "/dev/tty"},
		"darwin":  {in: "/dev/tty", out: "/dev/tty"},
		"freebsd": {in: "/dev/tty", out: "/dev/tty"},
	}

	for goos, expected := range tests {
		goos := goos
		expected := expected
		t.Run(goos, func(t *testing.T) {
			t.Parallel()

			in, out := terminalDeviceNames(goos)
			require.Equal(t, expected.in, in)
			require.Equal(t, expected.out, out)
		})
	}
}

func TestConfigGetTableAllowsDuplicateKeys(t *testing.T) {
	// Prepare a config with a duplicate key to ensure lenient decoding doesn't error
	dupCfg := `app:
  about:
    name: test-kvx
    description: test app
ui:
  theme:
    default: dark
  themes: {}
  help:
    function_examples:
      string.toUpper:
        description: first
        examples: ["one"]
      string.toUpper:
        description: second
        examples: ["two"]
`
	root := t.TempDir()
	cfgDir := filepath.Join(root, "kvx")
	require.NoError(t, os.MkdirAll(cfgDir, 0o755))
	cfgPath := filepath.Join(cfgDir, "config.yaml")
	require.NoError(t, os.WriteFile(cfgPath, []byte(dupCfg), 0o644))
	// Point XDG_CONFIG_HOME at the temp dir so config get picks up this file
	origXDG := os.Getenv("XDG_CONFIG_HOME")
	require.NoError(t, os.Setenv("XDG_CONFIG_HOME", root))
	t.Cleanup(func() {
		if origXDG == "" {
			_ = os.Unsetenv("XDG_CONFIG_HOME")
		} else {
			_ = os.Setenv("XDG_CONFIG_HOME", origXDG)
		}
	})

	out := runCLI(t, []string{"kvx", "config", "get"})
	if out == "" {
		t.Fatalf("expected non-empty output for config get")
	}
	if strings.Contains(out, "failed to decode config") {
		t.Fatalf("unexpected decode error in output: %q", out)
	}
}

func TestConfigGetCustomConfigRawPreservesComments(t *testing.T) {
	// Write a custom config with a distinctive comment and value, ensure raw output matches
	cfg := `# custom kvx config
app:
  about:
    name: custom-kvx
    description: custom desc
ui:
  theme:
    default: dark
  themes: {}
`
	root := t.TempDir()
	cfgDir := filepath.Join(root, "kvx")
	require.NoError(t, os.MkdirAll(cfgDir, 0o755))
	cfgPath := filepath.Join(cfgDir, "config.yaml")
	require.NoError(t, os.WriteFile(cfgPath, []byte(cfg), 0o644))

	origXDG := os.Getenv("XDG_CONFIG_HOME")
	require.NoError(t, os.Setenv("XDG_CONFIG_HOME", root))
	t.Cleanup(func() {
		if origXDG == "" {
			_ = os.Unsetenv("XDG_CONFIG_HOME")
		} else {
			_ = os.Setenv("XDG_CONFIG_HOME", origXDG)
		}
	})

	out := runCLI(t, []string{"kvx", "config", "get", "-o", "yaml", "--config-file", cfgPath})
	if !strings.Contains(out, "# custom kvx config") {
		t.Fatalf("expected custom comment preserved, got: %q", out)
	}
	if !strings.Contains(out, "custom-kvx") {
		t.Fatalf("expected custom name in output, got: %q", out)
	}
}

func TestCLI_EvaluatesMapLiteralWithJSONOutput(t *testing.T) {
	// kvx -e '{"foo":"bar"}' -o json
	out := runCLI(t, []string{"kvx", "-e", "{\"foo\":\"bar\"}", "-o", "json"})
	// JSON output should contain the map structure
	if !strings.Contains(out, "\"foo\"") || !strings.Contains(out, "\"bar\"") {
		t.Fatalf("expected JSON output with foo:bar, got %q", out)
	}
}

func TestCLI_SchemaAppliesColumnHints(t *testing.T) {
	// Create temp directory with test data and schema
	tmpDir := t.TempDir()

	// Create test data file with array of objects
	dataFile := filepath.Join(tmpDir, "data.json")
	dataContent := `[
		{"user_id": "u001", "full_name": "Alice", "internal_code": "X123", "score": 95},
		{"user_id": "u002", "full_name": "Bob", "internal_code": "Y456", "score": 87}
	]`
	err := os.WriteFile(dataFile, []byte(dataContent), 0o644)
	require.NoError(t, err)

	// Create schema file with display hints
	schemaFile := filepath.Join(tmpDir, "schema.json")
	schemaContent := `{
		"type": "array",
		"items": {
			"type": "object",
			"required": ["user_id", "full_name"],
			"properties": {
				"user_id": {
					"type": "string",
					"title": "ID"
				},
				"full_name": {
					"type": "string",
					"title": "Name"
				},
				"internal_code": {
					"type": "string",
					"deprecated": true
				},
				"score": {
					"type": "integer"
				}
			}
		}
	}`
	err = os.WriteFile(schemaFile, []byte(schemaContent), 0o644)
	require.NoError(t, err)

	t.Run("title renames column headers", func(t *testing.T) {
		out := runCLI(t, []string{"kvx", dataFile, "--no-color", "--schema", schemaFile, "-o", "table"})
		// Schema title "ID" should replace "user_id"
		if !strings.Contains(out, "ID") {
			t.Errorf("expected column header 'ID' from schema title, got:\n%s", out)
		}
		// Schema title "Name" should replace "full_name"
		if !strings.Contains(out, "Name") {
			t.Errorf("expected column header 'Name' from schema title, got:\n%s", out)
		}
	})

	t.Run("deprecated hides column", func(t *testing.T) {
		out := runCLI(t, []string{"kvx", dataFile, "--no-color", "--schema", schemaFile, "-o", "table"})
		// deprecated: true should hide internal_code column
		if strings.Contains(out, "internal_code") || strings.Contains(out, "X123") || strings.Contains(out, "Y456") {
			t.Errorf("expected deprecated column 'internal_code' to be hidden, got:\n%s", out)
		}
	})

	t.Run("data values still present", func(t *testing.T) {
		out := runCLI(t, []string{"kvx", dataFile, "--no-color", "--schema", schemaFile, "-o", "table"})
		// Actual data values should be present
		if !strings.Contains(out, "Alice") || !strings.Contains(out, "Bob") {
			t.Errorf("expected data values Alice and Bob, got:\n%s", out)
		}
		if !strings.Contains(out, "u001") || !strings.Contains(out, "u002") {
			t.Errorf("expected user IDs u001 and u002, got:\n%s", out)
		}
	})

	t.Run("integer type right-aligns score column", func(t *testing.T) {
		out := runCLI(t, []string{"kvx", dataFile, "--no-color", "--schema", schemaFile, "-o", "table"})
		// "score" is type: integer → right-aligned.
		// Right-aligned "87" in a column that fits "score" (5 chars) should have leading space.
		lines := strings.Split(out, "\n")
		found := false
		for _, line := range lines {
			if strings.Contains(line, "Bob") && strings.Contains(line, "87") {
				idx := strings.Index(line, "87")
				if idx > 0 && line[idx-1] == ' ' {
					found = true
				}
			}
		}
		require.True(t, found, "score column should be right-aligned; output:\n%s", out)
	})

	t.Run("maxLength caps column width", func(t *testing.T) {
		// Create a schema with maxLength on full_name using a short title
		// so the header doesn't widen beyond the cap (MaxWidth floors at
		// header width to prevent header truncation).
		schemaWithMax := filepath.Join(tmpDir, "schema_max.json")
		err := os.WriteFile(schemaWithMax, []byte(`{
			"type": "array",
			"items": {
				"type": "object",
				"properties": {
					"full_name": {
						"type": "string",
						"title": "Name",
						"maxLength": 4
					}
				}
			}
		}`), 0o644)
		require.NoError(t, err)

		out := runCLI(t, []string{"kvx", dataFile, "--no-color", "--schema", schemaWithMax, "-o", "table"})
		// "Alice" (5 chars) should be truncated to 4 chars by maxLength cap
		// (title "Name" = 4 chars, so MaxWidth stays at 4)
		require.NotContains(t, out, "Alice", "full_name should be truncated by maxLength 4; output:\n%s", out)
	})
}

func TestGetProgramOptions_PipedUsesTTYAndCleansUp(t *testing.T) {
	origIsTerm := isTerminalFn
	origOpenTTY := openTerminalIOFn
	isTerminalFn = func(f *os.File) bool { return f == os.Stdout }

	// Create distinct temp files to stand in for CONIN$/CONOUT$
	inFile, err := os.CreateTemp(t.TempDir(), "tty-in-*")
	require.NoError(t, err)
	outFile, err := os.CreateTemp(t.TempDir(), "tty-out-*")
	require.NoError(t, err)

	openTerminalIOFn = func() (*os.File, *os.File, error) {
		return inFile, outFile, nil
	}

	defer func() {
		isTerminalFn = origIsTerm
		openTerminalIOFn = origOpenTTY
	}()

	opts, cleanup := getProgramOptions()
	require.NotNil(t, cleanup)
	require.GreaterOrEqual(t, len(opts), 1)

	// Cleanup should close both handles; second close should error
	cleanup()
	require.Error(t, inFile.Close())
	require.Error(t, outFile.Close())
}

func TestGetProgramOptions_NotPipedUsesDefaults(t *testing.T) {
	origIsTerm := isTerminalFn
	origOpenTTY := openTerminalIOFn
	isTerminalFn = func(f *os.File) bool { return f == os.Stdin || f == os.Stdout }
	openTerminalIOFn = func() (*os.File, *os.File, error) {
		return nil, nil, fmt.Errorf("should not be called")
	}
	defer func() {
		isTerminalFn = origIsTerm
		openTerminalIOFn = origOpenTTY
	}()

	opts, cleanup := getProgramOptions()
	require.NotNil(t, cleanup)
	require.Nil(t, opts)

	// Cleanup should be a no-op
	require.NotPanics(t, cleanup)
}

func TestEnsureInteractiveTerminal(t *testing.T) {
	origIsTerm := isTerminalFn
	t.Cleanup(func() { isTerminalFn = origIsTerm })

	t.Run("fails with actionable ErrNonInteractive when neither stream is a TTY", func(t *testing.T) {
		isTerminalFn = func(_ *os.File) bool { return false }
		err := ensureInteractiveTerminal(nil)
		require.ErrorIs(t, err, tui.ErrNonInteractive)
		assert.Contains(t, err.Error(), "-i")
		assert.Contains(t, err.Error(), "--snapshot")
	})

	t.Run("fails when stdout is piped even if stdin is a TTY", func(t *testing.T) {
		isTerminalFn = func(f *os.File) bool { return f == os.Stdin }
		err := ensureInteractiveTerminal(nil)
		require.ErrorIs(t, err, tui.ErrNonInteractive)
	})

	t.Run("fails when stdin is not a TTY and no custom tty options were opened", func(t *testing.T) {
		isTerminalFn = func(f *os.File) bool { return f == os.Stdout }
		err := ensureInteractiveTerminal(nil)
		require.ErrorIs(t, err, tui.ErrNonInteractive)
	})

	t.Run("nil option slice element does not bypass check", func(t *testing.T) {
		isTerminalFn = func(_ *os.File) bool { return false }
		err := ensureInteractiveTerminal([]tea.ProgramOption{nil})
		require.ErrorIs(t, err, tui.ErrNonInteractive)
	})

	t.Run("succeeds when both stdin and stdout are TTYs", func(t *testing.T) {
		isTerminalFn = func(f *os.File) bool { return f == os.Stdin || f == os.Stdout }
		require.NoError(t, ensureInteractiveTerminal(nil))
	})

	t.Run("succeeds when non-TTY stdin opened controlling TTY options", func(t *testing.T) {
		origOpenTTY := openTerminalIOFn
		t.Cleanup(func() { openTerminalIOFn = origOpenTTY })

		inFile, err := os.CreateTemp(t.TempDir(), "tty-in-*")
		require.NoError(t, err)
		outFile, err := os.CreateTemp(t.TempDir(), "tty-out-*")
		require.NoError(t, err)

		isTerminalFn = func(f *os.File) bool { return f == os.Stdout }
		openTerminalIOFn = func() (*os.File, *os.File, error) { return inFile, outFile, nil }

		opts, cleanup := getProgramOptions()
		defer cleanup()
		require.NotEmpty(t, opts)
		require.NoError(t, ensureInteractiveTerminal(opts))
	})

	t.Run("fails cleanly when non-TTY stdin cannot open controlling TTY", func(t *testing.T) {
		origOpenTTY := openTerminalIOFn
		t.Cleanup(func() { openTerminalIOFn = origOpenTTY })

		isTerminalFn = func(f *os.File) bool { return f == os.Stdout }
		openTerminalIOFn = func() (*os.File, *os.File, error) { return nil, nil, errors.New("no tty") }

		opts, cleanup := getProgramOptions()
		defer cleanup()
		err := ensureInteractiveTerminal(opts)
		require.ErrorIs(t, err, tui.ErrNonInteractive)
	})

	t.Run("fails cleanly without opening /dev/tty when both stdin and stdout are non-TTY", func(t *testing.T) {
		origOpenTTY := openTerminalIOFn
		t.Cleanup(func() { openTerminalIOFn = origOpenTTY })

		openCalls := 0
		isTerminalFn = func(_ *os.File) bool { return false }
		openTerminalIOFn = func() (*os.File, *os.File, error) {
			openCalls++
			return nil, nil, errors.New("should not be called when stdout is not a TTY")
		}

		opts, cleanup := getProgramOptions()
		defer cleanup()
		assert.Zero(t, openCalls)
		assert.Nil(t, opts)
		err := ensureInteractiveTerminal(opts)
		require.ErrorIs(t, err, tui.ErrNonInteractive)
	})

	t.Run("preflight runs for standalone form with lone F10 but skips non-form F10 and snapshot", func(t *testing.T) {
		standaloneForm := &tui.DisplaySchema{
			Form: &tui.FormDisplayConfig{Title: "Deploy"},
		}
		assert.True(t, shouldPreflightInteractiveTerminal(true, false, nil, nil))
		assert.False(t, shouldPreflightInteractiveTerminal(true, true, nil, standaloneForm))
		assert.False(t, shouldPreflightInteractiveTerminal(false, false, nil, standaloneForm))
		assert.False(t, shouldPreflightInteractiveTerminal(true, false, []string{"<F10>"}, nil))
		assert.True(t, shouldPreflightInteractiveTerminal(true, false, []string{"<F10>"}, standaloneForm))
	})
}

func TestCLI_ConfigGetAndDiffInteractiveNonTTYError(t *testing.T) {
	origIsTerm := isTerminalFn
	origOpenTTY := openTerminalIOFn
	t.Cleanup(func() {
		isTerminalFn = origIsTerm
		openTerminalIOFn = origOpenTTY
		resetRootCmdState()
	})

	isTerminalFn = func(_ *os.File) bool { return false }
	openTerminalIOFn = func() (*os.File, *os.File, error) { return nil, nil, errors.New("no tty") }

	t.Run("config get -i fails with actionable kvx --config --snapshot hint", func(t *testing.T) {
		resetRootCmdState()
		os.Args = []string{"kvx", "config", "get", "-i"}
		err := Execute()
		require.ErrorIs(t, err, tui.ErrNonInteractive)
		assert.Contains(t, err.Error(), "kvx --config --snapshot")
	})

	t.Run("diff -i fails fast before reading stdin with actionable --snapshot hint", func(t *testing.T) {
		dir := t.TempDir()
		f2 := filepath.Join(dir, "b.json")
		require.NoError(t, os.WriteFile(f2, []byte(`{"a":2}`), 0o600))

		// Use an open pipe with no writer EOF so reading stdin would block if terminal preflight did not run first.
		inR, inW := io.Pipe()
		defer func() {
			_ = inR.Close()
			_ = inW.Close()
		}()

		c := newDiffCmd()
		var stdout, stderr bytes.Buffer
		c.SetOut(&stdout)
		c.SetErr(&stderr)
		c.SetIn(inR)
		c.SetArgs([]string{"-", f2, "-i"})

		err := c.Execute()
		require.ErrorIs(t, err, tui.ErrNonInteractive)
		assert.Contains(t, err.Error(), "--snapshot")
		assert.Contains(t, stderr.String(), "--snapshot")
	})
}

// Verify resize watcher emits WindowSizeMsg on size change when stdin is piped.
func TestWithTTYResizeWatcherSendsOnSizeChange(t *testing.T) {
	origTermGetSize := termGetSize
	origTicker := newResizeTicker
	origSend := sendWindowSize
	termCalls := atomic.Int32{}

	termGetSize = func(_ int) (int, int, error) {
		switch termCalls.Add(1) {
		case 1:
			return 80, 24, nil
		default:
			return 81, 24, nil
		}
	}

	ticks := make(chan time.Time, 2)
	newResizeTicker = func(time.Duration) resizeTicker {
		return &fakeResizeTicker{ch: ticks}
	}

	msgs := make(chan tea.WindowSizeMsg, 2)
	sendWindowSize = func(_ *tea.Program, msg tea.WindowSizeMsg) {
		msgs <- msg
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer func() {
		termGetSize = origTermGetSize
		newResizeTicker = origTicker
		sendWindowSize = origSend
	}()

	_, out := makePipe(t)
	opt := withTTYResizeWatcher(ctx, out)
	var p tea.Program
	opt(&p)

	// Trigger two ticks: first sets baseline, second should emit change
	ticks <- time.Now()
	ticks <- time.Now()

	recv := func() tea.WindowSizeMsg {
		select {
		case m := <-msgs:
			return m
		case <-time.After(500 * time.Millisecond):
			t.Fatalf("timed out waiting for resize message")
			return tea.WindowSizeMsg{}
		}
	}

	first := recv()
	if first.Width != 80 || first.Height != 24 {
		t.Fatalf("unexpected first size: %+v", first)
	}
	second := recv()
	if second.Width != 81 || second.Height != 24 {
		t.Fatalf("expected width change to 81, got %+v", second)
	}
}

func TestWithTTYResizeWatcherSkipsUnchangedSize(t *testing.T) {
	origTermGetSize := termGetSize
	origTicker := newResizeTicker
	origSend := sendWindowSize
	termCalls := atomic.Int32{}

	termGetSize = func(_ int) (int, int, error) {
		switch termCalls.Add(1) {
		case 1, 2:
			return 80, 24, nil
		default:
			return 81, 24, nil
		}
	}

	ticks := make(chan time.Time, 3)
	newResizeTicker = func(time.Duration) resizeTicker {
		return &fakeResizeTicker{ch: ticks}
	}

	msgs := make(chan tea.WindowSizeMsg, 2)
	sendWindowSize = func(_ *tea.Program, msg tea.WindowSizeMsg) {
		msgs <- msg
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer func() {
		termGetSize = origTermGetSize
		newResizeTicker = origTicker
		sendWindowSize = origSend
	}()

	_, out := makePipe(t)
	opt := withTTYResizeWatcher(ctx, out)
	var p tea.Program
	opt(&p)

	recv := func() tea.WindowSizeMsg {
		select {
		case m := <-msgs:
			return m
		case <-time.After(500 * time.Millisecond):
			t.Fatalf("timed out waiting for resize message")
			return tea.WindowSizeMsg{}
		}
	}

	ticks <- time.Now()
	first := recv()
	if first.Width != 80 || first.Height != 24 {
		t.Fatalf("unexpected first size: %+v", first)
	}

	ticks <- time.Now()
	select {
	case m := <-msgs:
		t.Fatalf("unexpected resize message on unchanged size: %+v", m)
	case <-time.After(150 * time.Millisecond):
	}

	ticks <- time.Now()
	second := recv()
	if second.Width != 81 || second.Height != 24 {
		t.Fatalf("expected width change to 81 after size change, got %+v", second)
	}
}

type fakeResizeTicker struct {
	ch <-chan time.Time
}

func (f *fakeResizeTicker) C() <-chan time.Time { return f.ch }
func (f *fakeResizeTicker) Stop()               {}

func makePipe(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	return r, w
}

// Unit tests for suggestion logic (avoid testing os.Exit error path directly)
func TestSuggestion_NameKey(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "tests", "sample.yaml"))
	if err != nil {
		t.Fatalf("read sample: %v", err)
	}
	var root interface{}
	if err := yaml.Unmarshal(data, &root); err != nil {
		t.Fatalf("yaml: %v", err)
	}
	hint := buildSuggestion("name", root)
	if hint == "" || !bytes.Contains([]byte(hint), []byte("_.name")) {
		t.Fatalf("expected hint for _.name, got %q", hint)
	}
}

func TestSuggestion_ItemsNumericIndex(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "tests", "sample.yaml"))
	if err != nil {
		t.Fatalf("read sample: %v", err)
	}
	var root interface{}
	if err := yaml.Unmarshal(data, &root); err != nil {
		t.Fatalf("yaml: %v", err)
	}
	hint := buildSuggestion("items.0.name", root)
	if hint == "" || !bytes.Contains([]byte(hint), []byte("_.items[0].name")) {
		t.Fatalf("expected hint for _.items[0].name, got %q", hint)
	}
}

func TestValidateLimitingFlagsConflicts(t *testing.T) {
	resetRootCmdState()
	limitRecords = 1
	tailRecords = 1
	err := validateLimitingFlags()
	require.Error(t, err)
	require.Contains(t, err.Error(), "mutually exclusive")
}

func TestValidateLimitingFlagsNegative(t *testing.T) {
	resetRootCmdState()
	limitRecords = -1
	err := validateLimitingFlags()
	require.Error(t, err)
	require.Contains(t, err.Error(), "non-negative")
}

func TestCLI_LimitingJSON(t *testing.T) {
	// limit applies after expression
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "-o", "json", "-e", "_.items", "--limit", "2"})
	var arr []map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(out), &arr))
	require.Len(t, arr, 2)
	require.Equal(t, "chamomile", arr[0]["name"])
	require.Equal(t, "earl-grey", arr[1]["name"])
}

func TestCLI_LimitingOffsetJSON(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "-o", "json", "-e", "_.items", "--offset", "1", "--limit", "1"})
	var arr []map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(out), &arr))
	require.Len(t, arr, 1)
	require.Equal(t, "earl-grey", arr[0]["name"])
}

func TestCLI_LimitingTailIgnoresOffsetJSON(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "-o", "json", "-e", "_.items", "--tail", "1", "--offset", "2"})
	var arr []map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(out), &arr))
	require.Len(t, arr, 1)
	require.Equal(t, "matcha", arr[0]["name"])
}

func TestCLI_WhereFiltersNDJSON(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.ndjson"), "-o", "json", "-w", `_.level == "ERROR"`})
	var arr []map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(out), &arr))
	require.Len(t, arr, 1)
	assert.Equal(t, "ERROR", arr[0]["level"])
	assert.Equal(t, "payment-service", arr[0]["service"])
}

func TestCLI_WhereWithExpressionComposition(t *testing.T) {
	// --where filters first, then -e transforms
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.ndjson"), "-o", "json", "-w", `_.level == "INFO"`, "-e", `_.map(x, x.service)`})
	var arr []interface{}
	require.NoError(t, json.Unmarshal([]byte(out), &arr))
	require.Len(t, arr, 3)
	for _, v := range arr {
		assert.Contains(t, []string{"api-gateway", "database"}, v)
	}
}

func TestCLI_WhereWithLimit(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.ndjson"), "-o", "json", "-w", `_.level == "INFO"`, "--limit", "1"})
	var arr []map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(out), &arr))
	require.Len(t, arr, 1)
	assert.Equal(t, "INFO", arr[0]["level"])
}

func TestCLI_WhereEmptyResult(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.ndjson"), "-o", "json", "-w", `_.level == "NONEXISTENT"`})
	var arr []interface{}
	require.NoError(t, json.Unmarshal([]byte(out), &arr))
	assert.Empty(t, arr)
}

func TestBuildWhereHint(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		expr    string
		want    string
		wantNil bool
	}{
		{
			name: "no such key suggests has()",
			err:  fmt.Errorf("where filter eval error: no such key: user_id"),
			expr: "_.user_id > 200",
			want: `Hint: not all items have key "user_id". Try: has(_.user_id) && _.user_id > 200`,
		},
		{
			name: "special char key uses bracket notation",
			err:  fmt.Errorf(`no such key: "bad-key"`),
			expr: `_["bad-key"] == "x"`,
			want: `Hint: not all items have key "bad-key". Try: has(_["bad-key"]) && _["bad-key"] == "x"`,
		},
		{
			name: "key with dots uses bracket notation",
			err:  fmt.Errorf("no such key: my.field"),
			expr: `_["my.field"] == 1`,
			want: `Hint: not all items have key "my.field". Try: has(_["my.field"]) && _["my.field"] == 1`,
		},
		{
			name:    "unrelated error returns empty",
			err:     fmt.Errorf("some other error"),
			expr:    "_.x == 1",
			wantNil: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hint := buildWhereHint(tt.err, tt.expr)
			if tt.wantNil {
				assert.Empty(t, hint)
			} else {
				assert.Equal(t, tt.want, hint)
			}
		})
	}
}

func TestSuggestion_SpecialCharKey(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "tests", "sample.yaml"))
	if err != nil {
		t.Fatalf("read sample: %v", err)
	}
	var root interface{}
	if err := yaml.Unmarshal(data, &root); err != nil {
		t.Fatalf("yaml: %v", err)
	}
	hint := buildSuggestion("metadata.bad-key", root)
	if hint == "" || !bytes.Contains([]byte(hint), []byte("_.metadata[\"bad-key\"]")) {
		t.Fatalf("expected hint for _.metadata[\"bad-key\"], got %q", hint)
	}
}

func TestSetThemeExposedForExternalUse(t *testing.T) {
	orig := ui.CurrentTheme()
	defer ui.SetTheme(orig)

	lightTheme, _ := ui.GetTheme("light")
	ui.SetTheme(lightTheme)
	th := ui.CurrentTheme()
	if th.HeaderFG != lightTheme.HeaderFG {
		t.Fatalf("expected CurrentTheme to reflect SetTheme for external consumers")
	}
}

func TestCLI_NoInputShowsHelp(t *testing.T) {
	out := runCLI(t, []string{"kvx"})
	// With no input and no expression, kvx should show help text
	if !strings.Contains(out, "Usage:") || !strings.Contains(out, "kvx [file]") {
		t.Fatalf("expected help output, got %q", out)
	}
	// Should NOT show an empty table
	if strings.Contains(out, "(value)") && strings.Contains(out, "{}") {
		t.Fatalf("should not show empty table, got %q", out)
	}
	// Should contain command examples
	if !strings.Contains(out, "Examples:") {
		t.Fatalf("expected Examples section in help, got %q", out)
	}
	// Should contain flags
	if !strings.Contains(out, "Flags:") {
		t.Fatalf("expected Flags section in help, got %q", out)
	}
}

func TestCLI_NoInputWithExpressionUsesEmptyObject(t *testing.T) {
	// With expression but no input, should evaluate against empty object
	out := runCLI(t, []string{"kvx", "-o", "json", "-e", "type(_)"})
	expected := "\"map\"\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestCLI_NoInputWithExpressionEmptySize(t *testing.T) {
	// size({}) should return 0
	out := runCLI(t, []string{"kvx", "-o", "json", "-e", "size(_)"})
	expected := "0\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestCLI_SnapshotNoColorHasNoANSI(t *testing.T) {
	out := runCLI(t, []string{
		"kvx",
		filepath.Join("..", "tests", "sample.yaml"),
		"--snapshot",
		"--no-color",
		"--width", "40",
		"--height", "12",
	})
	// Strip inverse video codes (\x1b[7m, \x1b[m) which are allowed for highlight bar
	outNoInverse := strings.ReplaceAll(out, "\x1b[7m", "")
	outNoInverse = strings.ReplaceAll(outNoInverse, "\x1b[m", "")
	if strings.Contains(outNoInverse, "\x1b[") {
		t.Fatalf("expected no ANSI color codes (except inverse video) in snapshot output with --no-color, got:\n%s", out)
	}
	if !strings.Contains(out, "KEY") || !strings.Contains(out, "VALUE") {
		t.Fatalf("expected snapshot output to include table headers, got:\n%s", out)
	}
}

func TestConfigOutputsMenuPopup(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "cfg.yaml")
	content := `
default_theme: default
menu:
  f12:
    label: "custom"
    action: "custom"
    enabled: true
    popup:
      text: "Hello modal"
      anchor: top
      modal: true
`
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write cfg: %v", err)
	}

	mergedCfg, err := loadMergedConfig(cfgPath)
	if err != nil {
		t.Fatalf("load merged config: %v", err)
	}
	sanitized := sanitizeConfig(mergedCfg)
	outBytes, err := yaml.Marshal(sanitized)
	if err != nil {
		t.Fatalf("marshal sanitized config: %v", err)
	}
	out := string(outBytes)
	if !strings.Contains(out, "popup:") || !strings.Contains(out, "Hello modal") {
		t.Fatalf("expected popup object in config output, got: %s", out)
	}
}

func TestLoadMergedConfigUsesEmbeddedDefaults(t *testing.T) {
	cfg, err := loadMergedConfig("")
	require.NoError(t, err)

	require.NotEmpty(t, cfg.Themes, "embedded default config should include themes")
	if cfg.Theme.Default != "midnight" {
		t.Fatalf("expected default theme to come from embedded config (midnight), got %q", cfg.Theme.Default)
	}
	if _, ok := cfg.Themes["midnight"]; !ok {
		t.Fatalf("expected embedded themes to include midnight theme, got keys: %v", keys(cfg.Themes))
	}
}

func TestCLI_RenderSnapshotFlag(t *testing.T) {
	// kvx tests/sample.yaml --snapshot --no-color --width 40 --height 12
	out := runCLI(t, []string{
		"kvx",
		filepath.Join("..", "tests", "sample.yaml"),
		"--snapshot",
		"--no-color",
		"--width", "40",
		"--height", "12",
	})

	// Strip inverse video codes (\x1b[7m, \x1b[m) which are allowed for highlight bar
	outNoInverse := strings.ReplaceAll(out, "\x1b[7m", "")
	outNoInverse = strings.ReplaceAll(outNoInverse, "\x1b[m", "")
	if strings.Contains(outNoInverse, "\x1b[") {
		t.Fatalf("expected snapshot output to be colorless (except inverse video), got:\n%s", out)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 12 {
		t.Fatalf("expected snapshot output to use 12 lines, got %d\n%s", len(lines), out)
	}
	if !strings.Contains(out, "KEY") || !strings.Contains(out, "VALUE") {
		t.Fatalf("expected snapshot output to include data panel headers, got:\n%s", out)
	}
}

func TestSnapshotModeUsesMenuConfigFromDefaultConfig(t *testing.T) {
	out := runCLI(t, []string{
		"kvx",
		filepath.Join("..", "tests", "sample.yaml"),
		"--snapshot",
		"--width", "80",
		"--height", "30",
		"--no-color",
	})

	if !strings.Contains(out, "KEY") || !strings.Contains(out, "VALUE") {
		t.Fatalf("expected snapshot to include table headers, got:\n%s", out)
	}
	// Default is vim mode, check for vim-style keys or F-keys
	if !strings.Contains(strings.ToLower(out), "help") {
		t.Fatalf("expected footer to include help hint, got:\n%s", out)
	}
}

func TestSnapshotWidthHeightRespectFlags(t *testing.T) {
	out := runCLI(t, []string{
		"kvx",
		filepath.Join("..", "tests", "sample.yaml"),
		"--snapshot",
		"--no-color",
		"--width", "40",
		"--height", "8",
	})

	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	require.Equal(t, 8, len(lines))

	maxWidth := 0
	for _, line := range lines {
		// Strip ANSI escape codes before measuring width
		cleanLine := ansiStripRe.ReplaceAllString(line, "")
		if w := runewidth.StringWidth(cleanLine); w > maxWidth {
			maxWidth = w
		}
	}
	require.LessOrEqual(t, maxWidth, 40, "snapshot lines should not exceed requested width")
}

func TestSnapshotAndInteractiveUseSameMenuConfig(t *testing.T) {
	out := runCLI(t, []string{
		"kvx",
		filepath.Join("..", "tests", "sample.yaml"),
		"--snapshot",
		"--width", "80",
		"--height", "30",
		"--press", "<f1>",
		"--no-color",
	})

	if !strings.Contains(strings.ToLower(out), "help") {
		t.Fatalf("expected help panel in snapshot output, got:\n%s", out)
	}
	if !strings.Contains(out, "KEY") || !strings.Contains(out, "VALUE") {
		t.Fatalf("expected data panel headers in snapshot output, got:\n%s", out)
	}
}

func TestSnapshotStartKeyF1ShowsHelp(t *testing.T) {
	out := runCLI(t, []string{
		"kvx",
		filepath.Join("..", "tests", "sample.yaml"),
		"--snapshot",
		"--width", "80",
		"--height", "24",
		"--press", "<F1>",
		"--no-color",
	})

	if !strings.Contains(strings.ToLower(out), "help") {
		t.Fatalf("expected help text when start key includes F1, got:\n%s", out)
	}
	// Help overlay may occupy the main panel; no strict header requirement here.
}

// TestInteractiveHelpNoInputShowsTUIHelp is a regression test for the fix to
// the infinite recursion panic when running `kvx -i --help` with no input data.
// It verifies that the TUI starts with the F1 help overlay using empty data
// instead of recursing into cmd.Help().
func TestInteractiveHelpNoInputShowsTUIHelp(t *testing.T) {
	out := runCLI(t, []string{
		"kvx",
		"-i",
		"--help",
		"--snapshot",
		"--width", "80",
		"--height", "24",
		"--no-color",
	})

	// Should show TUI help overlay, not text help
	if !strings.Contains(strings.ToLower(out), "navigation") {
		t.Fatalf("expected TUI help overlay with Navigation section, got:\n%s", out)
	}
	// Help overlay typically contains keybinding hints
	if !strings.Contains(out, "j/k") || !strings.Contains(out, "h/l") {
		t.Fatalf("expected keybinding hints in TUI help overlay, got:\n%s", out)
	}
	// Should NOT contain text help markers (Usage:, Examples:)
	if strings.Contains(out, "Usage:") && strings.Contains(out, "Examples:") {
		t.Fatalf("expected TUI help overlay, not text help output, got:\n%s", out)
	}
}

// ansiStripRe strips ANSI escape sequences for width measurements.
var ansiStripRe = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]|\x1b\[m`)

func TestConfigSnapshotRespectsWidthHeight(t *testing.T) {
	out := runCLI(t, []string{
		"kvx",
		"--config",
		"--snapshot",
		"--no-color",
		"--width", "50",
		"--height", "8",
	})

	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	require.Equal(t, 8, len(lines))

	maxWidth := 0
	for _, line := range lines {
		// Strip ANSI escape codes before measuring width
		cleanLine := ansiStripRe.ReplaceAllString(line, "")
		if w := runewidth.StringWidth(cleanLine); w > maxWidth {
			maxWidth = w
		}
	}
	require.LessOrEqual(t, maxWidth, 50, "config snapshot lines should not exceed requested width")
	require.Contains(t, out, "app")
	require.Contains(t, out, "ui")
}

func TestStartKeysF10BypassesTUI_TableOutput(t *testing.T) {
	out := runCLI(t, []string{
		"kvx",
		filepath.Join("..", "tests", "sample.yaml"),
		"--press", "<F10>",
		"--no-color",
		"-e", "_.name",
	})

	require.Equal(t, "kvx-catalog\n", out)
}

func TestStartKeysF10RespectsJSONOutput(t *testing.T) {
	out := runCLI(t, []string{
		"kvx",
		filepath.Join("..", "tests", "sample.yaml"),
		"--press", "<F10>",
		"--no-color",
		"-o", "json",
		"-e", "_.name",
	})

	require.Equal(t, "\"kvx-catalog\"\n", out)
}

func TestVersionCommand(t *testing.T) {
	rootCmd.SetArgs([]string{"version"})
	out := captureOutput(t, func() {
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("Execute error: %v", err)
		}
	})
	if !strings.Contains(out, "kvx") {
		t.Fatalf("expected version output to contain kvx, got %q", out)
	}
}

func TestRootFlagVersion(t *testing.T) {
	rootCmd.SetArgs([]string{"--version"})
	out := captureOutput(t, func() {
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("Execute error: %v", err)
		}
	})
	if !strings.Contains(out, "kvx") {
		t.Fatalf("expected --version output to contain kvx, got %q", out)
	}
}

func TestClassifyNode(t *testing.T) {
	tests := []struct {
		name           string
		value          interface{}
		wantCollection bool
		wantSimpleArr  bool
	}{
		{name: "map", value: map[string]interface{}{"a": 1}, wantCollection: true},
		{name: "empty array", value: []interface{}{}, wantCollection: true},
		{name: "scalar array", value: []interface{}{1, 2}, wantSimpleArr: true},
		{name: "mixed array", value: []interface{}{1, map[string]interface{}{"a": 1}}, wantCollection: true},
		{name: "scalar", value: "x", wantCollection: false, wantSimpleArr: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotCollection, gotSimple := classifyNode(tt.value)
			if gotCollection != tt.wantCollection || gotSimple != tt.wantSimpleArr {
				t.Fatalf("classifyNode(%T) = (%v,%v), want (%v,%v)", tt.value, gotCollection, gotSimple, tt.wantCollection, tt.wantSimpleArr)
			}
		})
	}
}

func TestCLI_CSVFileParsing(t *testing.T) {
	// Test that CSV files are parsed correctly as array of objects
	out := runCLI(t, []string{"kvx", filepath.Join("..", "examples", "data", "sample_employees.csv"), "--no-color", "-e", "_[0].name"})
	expected := "Alice Johnson\n"
	if out != expected {
		t.Fatalf("expected first row name to be %q, got %q", expected, out)
	}
}

func TestCLI_CSVFileAccessingFields(t *testing.T) {
	// Test accessing fields from CSV row objects
	out := runCLI(t, []string{"kvx", filepath.Join("..", "examples", "data", "sample_employees.csv"), "--no-color", "-e", "_[0].department"})
	expected := "Engineering\n"
	if out != expected {
		t.Fatalf("expected first row department to be %q, got %q", expected, out)
	}
}

func TestCLI_CSVFileArrayLength(t *testing.T) {
	// Test that CSV file produces an array with correct length
	out := runCLI(t, []string{"kvx", filepath.Join("..", "examples", "data", "sample_employees.csv"), "--no-color", "-e", "size(_)"})
	expected := "8\n"
	if out != expected {
		t.Fatalf("expected CSV array length to be 8, got %q", out)
	}
}

func TestParseCSV(t *testing.T) {
	csvData := []byte("name,age,city\nAlice,30,New York\nBob,25,London")
	root, err := parseCSV(csvData)
	if err != nil {
		t.Fatalf("parseCSV failed: %v", err)
	}
	rows, ok := root.([]interface{})
	if !ok {
		t.Fatalf("expected []interface{}, got %T", root)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	row1, ok := rows[0].(map[string]interface{})
	if !ok {
		t.Fatalf("expected map[string]interface{}, got %T", rows[0])
	}
	if row1["name"] != "Alice" {
		t.Fatalf("expected name=Alice, got %v", row1["name"])
	}
	if row1["age"] != "30" {
		t.Fatalf("expected age=30, got %v", row1["age"])
	}
	if row1["city"] != "New York" {
		t.Fatalf("expected city=New York, got %v", row1["city"])
	}
}

func TestIsCSVFile(t *testing.T) {
	tests := []struct {
		filePath string
		want     bool
	}{
		{"test.csv", true},
		{"test.CSV", true},
		{"data.csv", true},
		{"test.yaml", false},
		{"test.json", false},
		{"test", false},
		{"/path/to/file.csv", true},
		{"/path/to/file.txt", false},
	}
	for _, tt := range tests {
		t.Run(tt.filePath, func(t *testing.T) {
			got := isCSVFile(tt.filePath)
			if got != tt.want {
				t.Fatalf("isCSVFile(%q) = %v, want %v", tt.filePath, got, tt.want)
			}
		})
	}
}

// TestIsTOMLFile and TestParseTOML removed — TOML extension/parsing
// is now handled inside the loader package with fallback support.

// Test debug collector basic functionality
func TestDebugCollector_Record(t *testing.T) {
	dc := newDebugCollector(true, 100)
	dc.Printf("test message %d", 1)
	dc.Println("test message 2")
	dc.Append("test message 3")

	if len(dc.events) != 3 {
		t.Errorf("expected 3 events, got %d", len(dc.events))
	}
}

func TestDebugCollector_Disabled(t *testing.T) {
	dc := newDebugCollector(false, 100)
	dc.Printf("test")
	dc.Println("test")
	dc.Append("test")

	if len(dc.events) != 0 {
		t.Errorf("expected 0 events when disabled, got %d", len(dc.events))
	}
}

func TestDebugCollector_MaxEvents(t *testing.T) {
	dc := newDebugCollector(true, 5)

	// Add 10 events
	for i := 0; i < 10; i++ {
		dc.Printf("event %d", i)
	}

	// Should only keep last 5
	if len(dc.events) != 5 {
		t.Errorf("expected 5 events (max), got %d", len(dc.events))
	}

	// Should keep the most recent ones (5-9)
	if !strings.Contains(dc.events[0].Message, "event 5") {
		t.Errorf("expected oldest kept event to be event 5, got %q", dc.events[0].Message)
	}
}

func TestDebugCollector_Writer(t *testing.T) {
	dc := newDebugCollector(true, 100)
	w := dc.Writer()

	n, err := w.Write([]byte("test message"))
	if err != nil {
		t.Errorf("Write failed: %v", err)
	}
	if n != 12 {
		t.Errorf("expected 12 bytes written, got %d", n)
	}
	if len(dc.events) != 1 {
		t.Errorf("expected 1 event, got %d", len(dc.events))
	}
}

func TestDebugCollector_WriterDisabled(t *testing.T) {
	dc := newDebugCollector(false, 100)
	w := dc.Writer()

	n, err := w.Write([]byte("test"))
	if err != nil {
		t.Errorf("Write should not fail when disabled: %v", err)
	}
	if n != 4 {
		t.Errorf("expected 4 bytes reported, got %d", n)
	}
	if len(dc.events) != 0 {
		t.Errorf("expected 0 events when disabled, got %d", len(dc.events))
	}
}

// Test isAlphaNumOrUnderscore helper
func TestIsAlphaNumOrUnderscore(t *testing.T) {
	tests := []struct {
		r    rune
		want bool
	}{
		{'a', true},
		{'Z', true},
		{'0', true},
		{'9', true},
		{'_', true},
		{'-', false},
		{'.', false},
		{' ', false},
		{'@', false},
	}

	for _, tt := range tests {
		t.Run(string(tt.r), func(t *testing.T) {
			got := isAlphaNumOrUnderscore(tt.r)
			if got != tt.want {
				t.Errorf("isAlphaNumOrUnderscore(%q) = %v, want %v", tt.r, got, tt.want)
			}
		})
	}
}

// Test loadInputData with no args and no stdin returns errShowHelp
func TestLoadInputData_NoInputShowsHelp(t *testing.T) {
	dc := newDebugCollector(false, 100)
	_, _, err := loadInputData([]string{}, "", false, dc, logr.Discard())
	if !errors.Is(err, errShowHelp) {
		t.Errorf("expected errShowHelp, got %v", err)
	}
}

// Test loadInputData with file argument
func TestLoadInputData_WithFile(t *testing.T) {
	// Create temp JSON file
	tmpFile, err := os.CreateTemp("", "test-*.json")
	if err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())

	testData := `{"test": "value"}`
	if _, err := tmpFile.WriteString(testData); err != nil {
		t.Fatalf("failed to write temp file: %v", err)
	}
	tmpFile.Close()

	dc := newDebugCollector(true, 100)
	root, fromStdin, err := loadInputData([]string{tmpFile.Name()}, "", true, dc, logr.Discard())
	if err != nil {
		t.Errorf("loadInputData with file failed: %v", err)
	}
	if fromStdin {
		t.Error("expected fromStdin to be false for file input")
	}
	m, ok := root.(map[string]interface{})
	if !ok {
		t.Errorf("expected map, got %T", root)
	}
	if m["test"] != "value" {
		t.Errorf("expected test=value, got %v", m["test"])
	}

	// Missing file returns wrapped read error.
	missingPath := filepath.Join(t.TempDir(), "does-not-exist.json")
	_, _, err = loadInputData([]string{missingPath}, "", true, dc, logr.Discard())
	if err == nil {
		t.Fatal("expected error for missing file, got nil")
	}
}

// Test loadInputData with CSV file
func TestLoadInputData_WithCSVFile(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "test-*.csv")
	if err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())

	csvData := "name,age\nAlice,30\nBob,25"
	if _, err := tmpFile.WriteString(csvData); err != nil {
		t.Fatalf("failed to write temp file: %v", err)
	}
	tmpFile.Close()

	dc := newDebugCollector(false, 100)
	root, fromStdin, err := loadInputData([]string{tmpFile.Name()}, "", false, dc, logr.Discard())
	if err != nil {
		t.Errorf("loadInputData with CSV failed: %v", err)
	}
	if fromStdin {
		t.Error("expected fromStdin to be false")
	}

	// Should be parsed as array of maps
	arr, ok := root.([]interface{})
	if !ok {
		t.Fatalf("expected array for CSV, got %T", root)
	}
	if len(arr) != 2 {
		t.Errorf("expected 2 rows, got %d", len(arr))
	}
}

// Test loadInputData with expression but no input
func TestLoadInputData_WithExpressionNoInput(t *testing.T) {
	dc := newDebugCollector(false, 100)
	root, fromStdin, err := loadInputData([]string{}, "_.test", false, dc, logr.Discard())
	if err != nil {
		t.Errorf("loadInputData with expression failed: %v", err)
	}
	if fromStdin {
		t.Error("expected fromStdin to be false")
	}
	// Should default to empty object
	m, ok := root.(map[string]interface{})
	if !ok {
		t.Errorf("expected map, got %T", root)
	}
	if len(m) != 0 {
		t.Errorf("expected empty map, got %d entries", len(m))
	}
}

// Test bracket notation on multi-doc YAML
func TestCLI_BracketNotationOnMultiDocYAML(t *testing.T) {
	// kvx tests/sample-multi.yaml --no-color -e '_[0].title'
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample-multi.yaml"), "--no-color", "-e", "_[0].title"})
	expected := "Log Entry 1\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

// Test bracket notation on array element in multi-doc YAML
func TestCLI_AccessArrayElementByIndex(t *testing.T) {
	// kvx tests/sample-multi.yaml --no-color -e '_[1].message'
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample-multi.yaml"), "--no-color", "-e", "_[1].message"})
	expected := "High memory usage detected\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

// Test that arrow keys work in expression input mode (requires F6 to activate)
// Note: -e evaluates an expression and navigates to it, but does not enter expression input mode.
// To edit the expression, press F6 first. Without F6, arrow keys are not captured by the input
// widget and terminal escape sequences will be echoed.
func TestSnapshotExpressionArrowKeysRequireF6(t *testing.T) {
	out := runCLI(t, []string{
		"kvx",
		filepath.Join("..", "tests", "sample-multi.yaml"),
		"--snapshot",
		"--no-color",
		"--width", "80",
		"--height", "30",
		"--press", "<F6><Home><Left><Left>",
	})

	// After F6 (enter expression mode), Home (go to start), and Left arrow twice,
	// the expression should show the modified input without arrow key escape sequences.
	// Note: We allow \x1b[7m (reverse video) and \x1b[m (reset) for selection highlighting.
	// We specifically check for arrow key escape codes that would indicate unhandled input.
	arrowCodes := []string{"^[[A", "^[[B", "^[[C", "^[[D", "\x1b[A", "\x1b[B", "\x1b[C", "\x1b[D"}
	for _, code := range arrowCodes {
		if strings.Contains(out, code) {
			t.Fatalf("expected no arrow key escape sequences in expression input after F6, found %q", code)
		}
	}
}

// TestSnapshotDetailTagsRendersPerElementBadges verifies that the tags layout
// in the detail view renders individual badges per array element via --snapshot.
func TestSnapshotDetailTagsRendersPerElementBadges(t *testing.T) {
	out := runCLI(t, []string{
		"kvx",
		filepath.Join("..", "tests", "multiline_detail.json"),
		"--schema", filepath.Join("..", "tests", "multiline_detail_schema.json"),
		"--snapshot",
		"--no-color",
		"--width", "80",
		"--height", "30",
		"--press", "<Right>",
	})

	// The first item has tags: ["security", "identity", "core"].
	// Each should appear as a separate badge, not as a single JSON array string.
	for _, tag := range []string{"security", "identity", "core"} {
		if !strings.Contains(out, tag) {
			t.Errorf("expected tag badge %q in detail view snapshot, got:\n%s", tag, out)
		}
	}
	// Must NOT contain the JSON-stringified form.
	if strings.Contains(out, `["security"`) {
		t.Errorf("tags rendered as JSON array instead of individual badges:\n%s", out)
	}
}

// List format tests
func TestCLI_ListOutputScalarValue(t *testing.T) {
	// kvx tests/sample.yaml --no-color -o list -e '_.name'
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "list", "-e", "_.name"})
	expected := "value: kvx-catalog\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestCLI_ListOutputScalarNumber(t *testing.T) {
	// kvx tests/sample.yaml --no-color -o list -e '_.items[0].price'
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "list", "-e", "_.items[0].price"})
	expected := "value: 12.99\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestCLI_ListOutputScalarArray(t *testing.T) {
	// kvx tests/sample.yaml --no-color -o list -e '_.items[0].tags'
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "list", "-e", "_.items[0].tags"})
	// Scalar arrays should be one per line (same as table)
	expected := "herbal\ncalming\ncaffeine-free\n"
	if out != expected {
		t.Fatalf("expected %q, got %q", expected, out)
	}
}

func TestCLI_ListOutputMap(t *testing.T) {
	// kvx tests/sample.yaml --no-color -o list -e '_.metadata'
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "list", "-e", "_.metadata"})

	// Map should have indented key/value pairs
	if !strings.Contains(out, "author: abaker9") {
		t.Fatalf("expected 'author: abaker9' in output, got %q", out)
	}
	if !strings.Contains(out, "created: 2025-12-10") {
		t.Fatalf("expected 'created: 2025-12-10' in output, got %q", out)
	}
	if !strings.Contains(out, "verified: true") {
		t.Fatalf("expected 'verified: true' in output, got %q", out)
	}
}

func TestCLI_ListOutputArrayOfObjects(t *testing.T) {
	// kvx tests/sample.yaml --no-color -o list --array-style index -e '_.items'
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "list", "--array-style", "index", "-e", "_.items"})

	// Should have index headers
	if !strings.Contains(out, "[0]") {
		t.Fatalf("expected '[0]' in output, got %q", out)
	}
	if !strings.Contains(out, "[1]") {
		t.Fatalf("expected '[1]' in output, got %q", out)
	}

	// Should have indented properties
	if !strings.Contains(out, "  name: chamomile") {
		t.Fatalf("expected '  name: chamomile' in output, got %q", out)
	}
	if !strings.Contains(out, "  price: 12.99") {
		t.Fatalf("expected '  price: 12.99' in output, got %q", out)
	}
	if !strings.Contains(out, "  origin: egypt") {
		t.Fatalf("expected '  origin: egypt' in output, got %q", out)
	}
}

func TestCLI_ListOutputEmptyArray(t *testing.T) {
	// kvx --no-color -o list -e '[]'
	out := runCLI(t, []string{"kvx", "--no-color", "-o", "list", "-e", "[]"})
	expected := ""
	if out != expected {
		t.Fatalf("expected empty output for empty array, got %q", out)
	}
}

func TestCLI_ListOutputEmptyMap(t *testing.T) {
	// kvx --no-color -o list -e '{}'
	out := runCLI(t, []string{"kvx", "--no-color", "-o", "list", "-e", "{}"})
	expected := ""
	if out != expected {
		t.Fatalf("expected empty output for empty map, got %q", out)
	}
}

func TestCLI_ListOutputSameAsTableForScalarArray(t *testing.T) {
	// For scalar arrays, list and table should produce identical output
	tableOut := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "table", "-e", "_.items[0].tags"})
	listOut := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "list", "-e", "_.items[0].tags"})

	if tableOut != listOut {
		t.Fatalf("expected list output to match table output for scalar array, table=%q, list=%q", tableOut, listOut)
	}
}

// Tree format tests
func TestCLI_TreeOutputBasic(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "-o", "tree"})
	// Should have tree structure markers
	if !strings.Contains(out, "├──") && !strings.Contains(out, "└──") {
		t.Fatalf("expected tree box-drawing characters, got %q", out)
	}
	// Should contain key-value data
	if !strings.Contains(out, "name: kvx-catalog") {
		t.Fatalf("expected 'name: kvx-catalog' in tree output, got %q", out)
	}
}

func TestCLI_TreeOutputNested(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "-o", "tree", "-e", "_.metadata"})
	// Should show metadata keys
	if !strings.Contains(out, "author: abaker9") {
		t.Fatalf("expected 'author: abaker9', got %q", out)
	}
	if !strings.Contains(out, "verified: true") {
		t.Fatalf("expected 'verified: true', got %q", out)
	}
}

func TestCLI_TreeOutputNoValues(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "-o", "tree", "--tree-no-values", "-e", "_.metadata"})
	// Should have keys but not values
	if !strings.Contains(out, "author") {
		t.Fatalf("expected 'author' key, got %q", out)
	}
	// Should NOT have the value
	if strings.Contains(out, "abaker9") {
		t.Fatalf("should not contain value 'abaker9' with --tree-no-values, got %q", out)
	}
}

func TestCLI_TreeOutputDepth(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "-o", "tree", "--tree-depth", "1"})
	// At depth 1, should truncate children with ...
	if !strings.Contains(out, "...") {
		t.Fatalf("expected '...' truncation at depth 1, got %q", out)
	}
}

func TestCLI_TreeOutputArrays(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "-o", "tree", "--array-style", "index", "-e", "_.items"})
	// Should have indexed array entries
	if !strings.Contains(out, "[0]") {
		t.Fatalf("expected '[0]' array index, got %q", out)
	}
	if !strings.Contains(out, "[1]") {
		t.Fatalf("expected '[1]' array index, got %q", out)
	}
}

func TestCLI_TreeOutputScalarArrayInline(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "-o", "tree", "-e", "_.regions.asia"})
	// Short scalar arrays should be inline
	if !strings.Contains(out, "countries: [japan, india, china]") {
		t.Fatalf("expected inline array 'countries: [japan, india, china]', got %q", out)
	}
}

func TestFormatAsCSV_ArrayOfMaps(t *testing.T) {
	data := []interface{}{
		map[string]interface{}{"name": "alice", "age": 30},
		map[string]interface{}{"name": "bob", "age": 25},
	}
	result := formatter.FormatAsCSV(data)
	assert.Contains(t, result, "age,name")
	assert.Contains(t, result, "alice")
	assert.Contains(t, result, "bob")
}

func TestFormatAsCSV_SimpleArray(t *testing.T) {
	data := []interface{}{"a", "b", "c"}
	result := formatter.FormatAsCSV(data)
	assert.Contains(t, result, "value")
	assert.Contains(t, result, "a\n")
	assert.Contains(t, result, "b\n")
	assert.Contains(t, result, "c\n")
}

func TestFormatAsCSV_Map(t *testing.T) {
	data := map[string]interface{}{"name": "test", "count": 42}
	result := formatter.FormatAsCSV(data)
	assert.Contains(t, result, "key,value")
	assert.Contains(t, result, "name,test")
}

func TestFormatAsCSV_Scalar(t *testing.T) {
	result := formatter.FormatAsCSV("hello")
	assert.Contains(t, result, "value")
	assert.Contains(t, result, "hello")
}

func TestFormatAsCSV_EmptyArray(t *testing.T) {
	result := formatter.FormatAsCSV([]interface{}{})
	assert.Empty(t, result)
}

func TestCliNodeTypeLabel(t *testing.T) {
	tests := []struct {
		input    interface{}
		expected string
	}{
		{[]interface{}{1, 2}, "list"},
		{map[string]interface{}{"a": 1}, "map"},
		{"hello", "string"},
		{true, "bool"},
		{42, "int"},
		{int64(42), "int"},
		{uint(42), "uint"},
		{uint64(42), "uint"},
		{3.14, "double"},
		{float32(3.14), "double"},
		{nil, "any"},
	}
	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			assert.Equal(t, tt.expected, cliNodeTypeLabel(tt.input))
		})
	}
}

func TestJoinSearchPath(t *testing.T) {
	assert.Equal(t, "name", joinSearchPath("", "name"))
	assert.Equal(t, "root.child", joinSearchPath("root", "child"))
	assert.Equal(t, "items[0]", joinSearchPath("items", "[0]"))
	assert.Equal(t, "root.items[0]", joinSearchPath("root.items", "[0]"))
}

func TestAutoKeyWidthFromRows(t *testing.T) {
	rows := [][]string{
		{"short", "value"},
		{"longerkey", "value"},
	}
	w := autoKeyWidthFromRows(rows, 30)
	assert.GreaterOrEqual(t, w, 8)
	assert.LessOrEqual(t, w, 30)
}

func TestAutoKeyWidthFromRows_Empty(t *testing.T) {
	w := autoKeyWidthFromRows(nil, 20)
	assert.Equal(t, 20, w)
}

func TestAutoKeyWidthFromRows_EmptyRows(t *testing.T) {
	rows := [][]string{{}, {}}
	w := autoKeyWidthFromRows(rows, 20)
	assert.Equal(t, 20, w)
}

func TestAutoKeyWidthFromRows_MinWidth(t *testing.T) {
	rows := [][]string{{"ab", "val"}}
	w := autoKeyWidthFromRows(rows, 30)
	assert.GreaterOrEqual(t, w, 8)
}

func TestAutoKeyWidthFromRows_ZeroPreset(t *testing.T) {
	rows := [][]string{{"key", "val"}}
	w := autoKeyWidthFromRows(rows, 0)
	assert.GreaterOrEqual(t, w, 8)
}

func TestYamlNodeToInterface_Scalar(t *testing.T) {
	var node yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("hello"), &node))
	result := yamlNodeToInterface(node.Content[0])
	assert.Equal(t, "hello", result)
}

func TestYamlNodeToInterface_Map(t *testing.T) {
	var node yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("name: test\ncount: 42"), &node))
	result := yamlNodeToInterface(node.Content[0])
	m, ok := result.(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "test", m["name"])
	assert.Equal(t, 42, m["count"])
}

func TestYamlNodeToInterface_Sequence(t *testing.T) {
	var node yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("- a\n- b\n- c"), &node))
	result := yamlNodeToInterface(node.Content[0])
	arr, ok := result.([]interface{})
	require.True(t, ok)
	assert.Len(t, arr, 3)
	assert.Equal(t, "a", arr[0])
}

func TestYamlNodeToInterface_Nested(t *testing.T) {
	var node yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("users:\n  - name: alice\n  - name: bob"), &node))
	result := yamlNodeToInterface(node.Content[0])
	m, ok := result.(map[string]interface{})
	require.True(t, ok)
	users, ok := m["users"].([]interface{})
	require.True(t, ok)
	assert.Len(t, users, 2)
}

func TestYamlNodeToInterface_Document(t *testing.T) {
	var node yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("value: 1"), &node))
	result := yamlNodeToInterface(&node)
	m, ok := result.(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, 1, m["value"])
}

func TestYamlNodeToInterface_EmptyDocument(t *testing.T) {
	node := &yaml.Node{Kind: yaml.DocumentNode}
	result := yamlNodeToInterface(node)
	assert.Nil(t, result)
}

func TestYamlNodeToInterface_Boolean(t *testing.T) {
	var node yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("true"), &node))
	result := yamlNodeToInterface(node.Content[0])
	assert.Equal(t, true, result)
}

func TestResolveSnapshotSize_ExplicitFlags(t *testing.T) {
	s := resolveSnapshotSize(120, 40, 0, 0)
	assert.Equal(t, 120, s.Width)
	assert.Equal(t, 40, s.Height)
}

func TestResolveSnapshotSize_Defaults(t *testing.T) {
	s := resolveSnapshotSize(0, 0, 0, 0)
	assert.GreaterOrEqual(t, s.Width, 80)
	assert.GreaterOrEqual(t, s.Height, 24)
}

func TestResolveSnapshotSize_DetectedValues(t *testing.T) {
	s := resolveSnapshotSize(0, 0, 100, 50)
	assert.Equal(t, 100, s.Width)
	assert.Equal(t, 50, s.Height)
}

func TestHasF10(t *testing.T) {
	assert.True(t, hasF10([]string{"<f10>"}))
	assert.True(t, hasF10([]string{"F10"}))
	assert.True(t, hasF10([]string{"other", " f10 "}))
	assert.False(t, hasF10([]string{"f1", "escape"}))
	assert.False(t, hasF10(nil))
	assert.False(t, hasF10([]string{}))
}

func TestKeysFromThemeConfigMap(t *testing.T) {
	m := map[string]ui.ThemeConfig{
		"dark":  {},
		"light": {},
	}
	result := keys(m)
	assert.Len(t, result, 2)
	assert.Contains(t, result, "dark")
	assert.Contains(t, result, "light")
}

func TestKeysFromThemeConfigMap_Empty(t *testing.T) {
	result := keys(map[string]ui.ThemeConfig{})
	assert.Empty(t, result)
}

func TestSearchCLI(t *testing.T) {
	data := map[string]interface{}{
		"name": "Alice",
		"age":  30,
		"nested": map[string]interface{}{
			"city": "Wonderland",
		},
		"items": []interface{}{"hat", "potion"},
	}

	t.Run("find by key", func(t *testing.T) {
		hits := searchCLI(data, "name")
		assert.NotEmpty(t, hits)
	})

	t.Run("find by value", func(t *testing.T) {
		hits := searchCLI(data, "Alice")
		assert.NotEmpty(t, hits)
	})

	t.Run("find in nested", func(t *testing.T) {
		hits := searchCLI(data, "Wonderland")
		assert.NotEmpty(t, hits)
	})

	t.Run("find in array", func(t *testing.T) {
		hits := searchCLI(data, "hat")
		assert.NotEmpty(t, hits)
	})

	t.Run("no results", func(t *testing.T) {
		hits := searchCLI(data, "zzz_not_found")
		assert.Empty(t, hits)
	})

	t.Run("empty query", func(t *testing.T) {
		hits := searchCLI(data, "")
		assert.Empty(t, hits)
	})
}

func TestPrintDebugEvents(t *testing.T) {
	// Just verify it doesn't panic
	events := []ui.DebugEvent{
		{Time: time.Now(), Message: "event1"},
		{Time: time.Now().Add(time.Millisecond), Message: "event2"},
	}
	printDebugEvents(events)
	printDebugEvents(nil)
	printDebugEvents([]ui.DebugEvent{})
}

func TestParseSortOrder(t *testing.T) {
	tests := []struct {
		input   string
		want    navigator.SortOrder
		wantErr bool
	}{
		{"", navigator.SortNone, false},
		{"none", navigator.SortNone, false},
		{"asc", navigator.SortAscending, false},
		{"ascending", navigator.SortAscending, false},
		{"ASC", navigator.SortAscending, false},
		{"desc", navigator.SortDescending, false},
		{"descending", navigator.SortDescending, false},
		{"DESC", navigator.SortDescending, false},
		{"invalid", navigator.SortNone, true},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := parseSortOrder(tt.input)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
			}
		})
	}
}

func TestRenderTableFromRows(t *testing.T) {
	rows := [][]string{
		{"name", "Alice"},
		{"age", "30"},
	}
	result := renderTableFromRows(rows, true, 10, 20, 80)
	assert.Contains(t, result, "name")
	assert.Contains(t, result, "Alice")
	assert.Contains(t, result, "age")
}

func TestRenderTableFromRows_AutoWidth(t *testing.T) {
	rows := [][]string{
		{"key", "value"},
	}
	// widthHint=0 triggers auto-detection
	result := renderTableFromRows(rows, true, 0, 0, 0)
	assert.Contains(t, result, "key")
}

func TestRenderBorderedTableRows(t *testing.T) {
	rows := [][]string{
		{"name", "test"},
		{"status", "ok"},
	}
	result := renderBorderedTableRows(rows, true, 10, 20, 80, "kvx", "_", nil)
	assert.Contains(t, result, "name")
	assert.Contains(t, result, "kvx")
}

func TestCLI_CSVOutput(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "csv", "-e", "_.items"})
	assert.Contains(t, out, "name")
}

func TestCLI_YAMLOutputWholeFile(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "yaml"})
	assert.Contains(t, out, "name")
	assert.Contains(t, out, "items")
}

func TestCLI_JSONOutputWholeFile(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "json"})
	assert.Contains(t, out, "name")
	assert.Contains(t, out, "items")
}

func TestCLI_MermaidFormat(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "mermaid", "-e", "_.items[0]"})
	assert.NotEmpty(t, out)
}

func TestCLI_TOMLOutput(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "toml", "-e", "_.metadata"})
	assert.NotEmpty(t, out)
}

func TestCLI_TOMLOutput_Slice(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "toml", "-e", "_.items"})
	assert.Contains(t, out, "[[items]]")
}

func TestCLI_TableWithLimit(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-e", "_.items", "--limit", "1"})
	assert.Contains(t, out, "name")
}

func TestCLI_TableWithSearchTerm(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "--search", "chamomile"})
	assert.Contains(t, out, "chamomile")
}

func TestCLI_TableColumnarAuto(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-e", "_.items"})
	assert.Contains(t, out, "name")
}

func TestCLI_NDJSONFile(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.ndjson"), "--no-color"})
	assert.NotEmpty(t, out)
}

func TestCLI_TOMLFile(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.toml"), "--no-color"})
	assert.NotEmpty(t, out)
}

// --- shouldUseColumnar tests ---

func TestShouldUseColumnar_Never(t *testing.T) {
	node := []interface{}{map[string]interface{}{"a": 1}}
	assert.False(t, shouldUseColumnar(node, "never"))
}

func TestShouldUseColumnar_AlwaysArray(t *testing.T) {
	node := []interface{}{"x", "y"}
	assert.True(t, shouldUseColumnar(node, "always"))
}

func TestShouldUseColumnar_AlwaysNonArray(t *testing.T) {
	node := map[string]interface{}{"a": 1}
	assert.False(t, shouldUseColumnar(node, "always"))
}

func TestShouldUseColumnar_AlwaysScalar(t *testing.T) {
	assert.False(t, shouldUseColumnar("hello", "always"))
}

func TestShouldUseColumnar_AutoHomogeneous(t *testing.T) {
	node := []interface{}{
		map[string]interface{}{"name": "a"},
		map[string]interface{}{"name": "b"},
	}
	assert.True(t, shouldUseColumnar(node, "auto"))
}

func TestShouldUseColumnar_AutoNonHomogeneous(t *testing.T) {
	node := []interface{}{"x", 42}
	assert.False(t, shouldUseColumnar(node, "auto"))
}

func TestShouldUseColumnar_EmptyMode(t *testing.T) {
	// Empty mode falls through to default (auto)
	node := map[string]interface{}{"a": 1}
	assert.False(t, shouldUseColumnar(node, ""))
}

// --- effectiveKeyMode tests ---

func TestEffectiveKeyMode_Default(t *testing.T) {
	// When no flag, no env, no config => default
	old := keyMode
	keyMode = ""
	defer func() { keyMode = old }()
	t.Setenv("KVX_KEY_MODE", "")
	cfg := ui.ThemeConfigFile{}
	assert.Equal(t, ui.DefaultKeyMode, effectiveKeyMode(cfg))
}

func TestEffectiveKeyMode_FromFlag(t *testing.T) {
	old := keyMode
	keyMode = "emacs"
	defer func() { keyMode = old }()
	cfg := ui.ThemeConfigFile{}
	assert.Equal(t, ui.KeyMode("emacs"), effectiveKeyMode(cfg))
}

func TestEffectiveKeyMode_FromEnv(t *testing.T) {
	old := keyMode
	keyMode = ""
	defer func() { keyMode = old }()
	t.Setenv("KVX_KEY_MODE", "function")
	cfg := ui.ThemeConfigFile{}
	assert.Equal(t, ui.KeyMode("function"), effectiveKeyMode(cfg))
}

func TestEffectiveKeyMode_FromConfig(t *testing.T) {
	old := keyMode
	keyMode = ""
	defer func() { keyMode = old }()
	t.Setenv("KVX_KEY_MODE", "")
	mode := "emacs"
	cfg := ui.ThemeConfigFile{
		Features: ui.FeaturesConfig{KeyMode: &mode},
	}
	assert.Equal(t, ui.KeyMode("emacs"), effectiveKeyMode(cfg))
}

func TestEffectiveKeyMode_InvalidFlag(t *testing.T) {
	old := keyMode
	keyMode = "nonsense"
	defer func() { keyMode = old }()
	t.Setenv("KVX_KEY_MODE", "")
	cfg := ui.ThemeConfigFile{}
	// Invalid flag falls through to default
	assert.Equal(t, ui.DefaultKeyMode, effectiveKeyMode(cfg))
}

// --- tableFormatOptionsFromConfig tests ---

func TestTableFormatOptionsFromConfig_Defaults(t *testing.T) {
	cfg := ui.ThemeConfigFile{}
	opts := tableFormatOptionsFromConfig(cfg)
	assert.Equal(t, formatter.DefaultTableFormatOptions().ColumnarMode, opts.ColumnarMode)
}

func TestTableFormatOptionsFromConfig_ArrayStyle(t *testing.T) {
	style := "numbered"
	cfg := ui.ThemeConfigFile{
		Formatting: ui.FormattingConfig{
			Table: ui.TableFormattingConfig{ArrayStyle: &style},
		},
	}
	opts := tableFormatOptionsFromConfig(cfg)
	assert.Equal(t, "numbered", opts.ArrayStyle)
}

func TestTableFormatOptionsFromConfig_ColumnarMode(t *testing.T) {
	mode := "always"
	cfg := ui.ThemeConfigFile{
		Formatting: ui.FormattingConfig{
			Table: ui.TableFormattingConfig{ColumnarMode: &mode},
		},
	}
	opts := tableFormatOptionsFromConfig(cfg)
	assert.Equal(t, "always", opts.ColumnarMode)
}

func TestTableFormatOptionsFromConfig_ColumnOrder(t *testing.T) {
	cfg := ui.ThemeConfigFile{
		Formatting: ui.FormattingConfig{
			Table: ui.TableFormattingConfig{
				ColumnOrder: []string{"name", "age"},
			},
		},
	}
	opts := tableFormatOptionsFromConfig(cfg)
	assert.Equal(t, []string{"name", "age"}, opts.ColumnOrder)
}

func TestTableFormatOptionsFromConfig_HiddenColumns(t *testing.T) {
	cfg := ui.ThemeConfigFile{
		Formatting: ui.FormattingConfig{
			Table: ui.TableFormattingConfig{
				HiddenColumns: []string{"secret"},
			},
		},
	}
	opts := tableFormatOptionsFromConfig(cfg)
	assert.Contains(t, opts.HiddenColumns, "secret")
}

// --- yamlFormatOptionsFromConfig tests ---

func TestYAMLFormatOptionsFromConfig_Defaults(t *testing.T) {
	cfg := ui.ThemeConfigFile{}
	opts := yamlFormatOptionsFromConfig(cfg)
	assert.Equal(t, 2, opts.Indent)
	assert.True(t, opts.LiteralBlockStrings)
	assert.False(t, opts.ExpandEscapedNewlines)
}

func TestYAMLFormatOptionsFromConfig_Custom(t *testing.T) {
	indent := 4
	literal := false
	expand := true
	cfg := ui.ThemeConfigFile{
		Formatting: ui.FormattingConfig{
			YAML: ui.YAMLFormattingConfig{
				Indent:                &indent,
				LiteralBlockStrings:   &literal,
				ExpandEscapedNewlines: &expand,
			},
		},
	}
	opts := yamlFormatOptionsFromConfig(cfg)
	assert.Equal(t, 4, opts.Indent)
	assert.False(t, opts.LiteralBlockStrings)
	assert.True(t, opts.ExpandEscapedNewlines)
}

// --- CLI integration: list & tree output ---

func TestCLI_ListOutput(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "list", "-e", "_.items"})
	assert.NotEmpty(t, out)
}

func TestCLI_TreeOutput(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "tree", "-e", "_.metadata"})
	assert.NotEmpty(t, out)
}

func TestCLI_AutoOutputScalar(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "auto", "-e", `_.version`})
	assert.NotEmpty(t, out)
}

func TestCLI_AutoOutputCollection(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "sample.yaml"), "--no-color", "-o", "auto", "-e", "_.items"})
	assert.NotEmpty(t, out)
}

func TestCLI_EmbeddedJSON(t *testing.T) {
	out := runCLI(t, []string{"kvx", filepath.Join("..", "tests", "embedded_json.json"), "--no-color"})
	assert.NotEmpty(t, out)
}

func TestCLI_MultilineValueRendersMultipleRows(t *testing.T) {
	out := runCLI(t, []string{
		"kvx", filepath.Join("..", "tests", "multiline.json"),
		"--no-color", "-o", "table",
	})
	// "description" value should span 3 rows: first with key, two continuation lines
	assert.Contains(t, out, "description")
	assert.Contains(t, out, "line one")
	assert.Contains(t, out, "line two")
	assert.Contains(t, out, "line three")

	// Continuation lines should have blank key column (indented under value)
	lines := strings.Split(out, "\n")
	var descIdx int
	for i, l := range lines {
		if strings.Contains(l, "description") && strings.Contains(l, "line one") {
			descIdx = i
			break
		}
	}
	require.Greater(t, descIdx, 0, "should find 'description  line one' row")
	// Next line should be a continuation (no key, just indented value)
	require.Contains(t, lines[descIdx+1], "line two")
	assert.NotContains(t, lines[descIdx+1], "description", "continuation line should not repeat key")
}

func TestCLI_MultilineTruncatesAtMaxValueLines(t *testing.T) {
	out := runCLI(t, []string{
		"kvx", filepath.Join("..", "tests", "multiline.json"),
		"--no-color", "-o", "table",
	})
	// "config" has 12 lines; default maxValueLines=10, so it should truncate
	assert.Contains(t, out, "config")
	// First 10 lines (a through j) should appear
	for _, ch := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		assert.Contains(t, out, ch)
	}
	// Truncation indicator
	assert.Contains(t, out, "...")
	// Lines beyond the cap (k, l) should NOT appear as standalone values
	lines := strings.Split(out, "\n")
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		// Skip lines that contain these letters as part of other words
		if trimmed == "k" || trimmed == "l" {
			t.Errorf("line %q should be truncated, but appeared in output", trimmed)
		}
	}
}

func TestCLI_MultilineDisabledEscapesNewlines(t *testing.T) {
	// Temporarily disable multi-line rendering
	orig := formatter.MaxValueLines()
	formatter.SetMaxValueLines(0)
	t.Cleanup(func() { formatter.SetMaxValueLines(orig) })

	out := runCLI(t, []string{
		"kvx", filepath.Join("..", "tests", "multiline.json"),
		"--no-color", "-o", "table",
	})
	// With multi-line disabled, description should appear on a single row
	// (value may be truncated by column width, but no continuation rows)
	lines := strings.Split(out, "\n")
	// Count how many lines contain "description" — should be exactly one
	descCount := 0
	for _, l := range lines {
		if strings.Contains(l, "description") {
			descCount++
		}
	}
	assert.Equal(t, 1, descCount, "description should appear on exactly one row")
	// "line two" should NOT appear on its own continuation row
	var hasContinuation bool
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if trimmed == "line two" {
			hasContinuation = true
		}
	}
	assert.False(t, hasContinuation, "with multi-line disabled, 'line two' should not be a continuation row")
}

func TestCLI_MultilineUnlimitedShowsAllLines(t *testing.T) {
	// Set unlimited mode
	orig := formatter.MaxValueLines()
	formatter.SetMaxValueLines(-1)
	t.Cleanup(func() { formatter.SetMaxValueLines(orig) })

	out := runCLI(t, []string{
		"kvx", filepath.Join("..", "tests", "multiline.json"),
		"--no-color", "-o", "table",
	})
	// "config" has 12 lines; unlimited should show all without "..."
	assert.Contains(t, out, "config")
	// All 12 lines should appear
	for _, ch := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		assert.Contains(t, out, ch)
	}
	// No truncation indicator
	lines := strings.Split(out, "\n")
	var hasTruncation bool
	for _, l := range lines {
		if strings.TrimSpace(l) == "..." {
			hasTruncation = true
		}
	}
	assert.False(t, hasTruncation, "unlimited mode should not show truncation indicator")
}

func TestCLI_MultilineScalarExpression(t *testing.T) {
	// When extracting a single multi-line scalar via expression, it should render
	// with line breaks (raw scalar output)
	out := runCLI(t, []string{
		"kvx", filepath.Join("..", "tests", "multiline.json"),
		"--no-color", "-e", "_.description",
	})
	expected := "line one\nline two\nline three\n"
	assert.Equal(t, expected, out)
}

func TestCLI_MultilineConfigResetToDefault(t *testing.T) {
	// When config omits max_value_lines, the global should reset to the default
	// so a stale value from a previous run doesn't leak.
	orig := formatter.MaxValueLines()
	formatter.SetMaxValueLines(3) // simulate a previous run setting a custom cap
	t.Cleanup(func() { formatter.SetMaxValueLines(orig) })

	// Running the CLI without a config file should reset to the default (10)
	out := runCLI(t, []string{
		"kvx", filepath.Join("..", "tests", "multiline.json"),
		"--no-color", "-o", "table",
	})
	assert.NotEmpty(t, out)
	// After the CLI run, the global should have been reset to default
	assert.Equal(t, formatter.DefaultMaxValueLines(), formatter.MaxValueLines())
}

func TestCLI_AutoDropsColumnsNarrowWidth(t *testing.T) {
	// At narrow width with schema hints, auto mode renders a table.
	// full_name has no maxLength, so ParseSchema marks it Flex — the flex
	// column absorbs the squeeze and non-flex columns retain their width.
	out := runCLI(t, []string{
		"kvx", filepath.Join("..", "examples", "data", "users.json"),
		"--schema", filepath.Join("..", "examples", "data", "users_schema.json"),
		"--no-color", "-o", "auto", "--width", "30",
	})
	// High-priority columns (required: user_id, full_name) should survive
	assert.Contains(t, out, "ID")
	assert.Contains(t, out, "Name")
	// With flex, Dept (non-flex, enum-constrained) also survives because
	// the flex column (Name) absorbs the width squeeze.
	assert.Contains(t, out, "Dept")
}

func TestCLI_AutoFallsBackToListExtremeNarrow(t *testing.T) {
	// At extremely narrow width, even after dropping columns the table
	// can't be readable, so auto mode should fall back to list view.
	out := runCLI(t, []string{
		"kvx", filepath.Join("..", "examples", "data", "users.json"),
		"--schema", filepath.Join("..", "examples", "data", "users_schema.json"),
		"--no-color", "-o", "auto", "--width", "10",
	})
	// Should still produce output
	assert.NotEmpty(t, out)
}

func TestCLI_ColumnOrderFlag_Table(t *testing.T) {
	out := runCLI(t, []string{
		"kvx", filepath.Join("..", "tests", "sample.yaml"),
		"--no-color", "-e", "_.items[0]", "-o", "table",
		"--column-order", "name,price,stock",
	})
	// Extract keys from the first column of bordered output (│KEY  VALUE│ format).
	// Only consider data rows — skip header, separator, and footer lines.
	knownKeys := map[string]bool{
		"name": true, "price": true, "stock": true,
		"available": true, "origin": true, "tags": true, "vendor": true,
	}
	lines := strings.Split(out, "\n")
	var keyOrder []string
	for _, line := range lines {
		// Strip border character and leading space to get "KEY  VALUE..." content
		trimmed := strings.TrimLeft(line, "│ ")
		if trimmed == "" {
			continue
		}
		// First whitespace-delimited token is the key
		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			continue
		}
		candidate := fields[0]
		if knownKeys[candidate] {
			keyOrder = append(keyOrder, candidate)
		}
	}
	assert.GreaterOrEqual(t, len(keyOrder), 3)
	assert.Equal(t, "name", keyOrder[0])
	assert.Equal(t, "price", keyOrder[1])
	assert.Equal(t, "stock", keyOrder[2])
}

func TestCLI_ColumnOrderFlag_List(t *testing.T) {
	out := runCLI(t, []string{
		"kvx", filepath.Join("..", "tests", "sample.yaml"),
		"--no-color", "-e", "_.items[0]", "-o", "list",
		"--column-order", "name,price,stock",
	})
	lines := strings.Split(strings.TrimSpace(out), "\n")
	assert.GreaterOrEqual(t, len(lines), 3)
	assert.True(t, strings.HasPrefix(lines[0], "name:"))
	assert.True(t, strings.HasPrefix(lines[1], "price:"))
	assert.True(t, strings.HasPrefix(lines[2], "stock:"))
}

func TestCLI_CardOutputAutoAndSparseSemanticTable(t *testing.T) {
	dir := t.TempDir()
	schemaPath := filepath.Join(dir, "catalog_schema.json")
	dataPath := filepath.Join(dir, "catalog.json")

	schemaJSON := `{
  "type": "array",
  "x-kvx-collectionTitle": "Catalog",
  "x-kvx-detail": {
    "titleField": "displayName",
    "hiddenFields": ["internalToken"],
    "sections": [
      {"fields": ["name", "status"], "layout": "inline"},
      {"title": "Summary", "fields": ["summary"], "layout": "paragraph"},
      {"title": "Examples", "fields": ["examples"], "layout": "code"},
      {"title": "Metrics", "fields": ["usage", "duration"], "layout": "table"}
    ]
  },
  "items": {
    "type": "object",
    "required": ["name"],
    "properties": {
      "name": {"type": "string", "title": "Name"},
      "displayName": {"type": "string", "title": "Display Name"},
      "status": {"type": "string", "title": "Status", "x-kvx-format": "status"},
      "usage": {"type": "number", "title": "Usage", "minimum": 0, "maximum": 100, "x-kvx-format": "bar"},
      "duration": {"type": "string", "title": "Duration", "x-kvx-format": "duration"}
    }
  }
}`
	dataJSON := `[
  {},
  {
    "name": "http",
    "displayName": "HTTP Provider",
    "status": "healthy",
    "summary": "Run HTTP actions via ` + "`kvx -o card`" + `.",
    "examples": "# Execute provider\n$ demo run http --check",
    "usage": 70,
    "duration": "90s",
    "internalToken": "secret-value"
  },
  {
    "name": "exec",
    "status": "running",
    "usage": 30,
    "duration": "250ms"
  }
]`
	if err := os.WriteFile(schemaPath, []byte(schemaJSON), 0o600); err != nil {
		t.Fatalf("write schema: %v", err)
	}
	if err := os.WriteFile(dataPath, []byte(dataJSON), 0o600); err != nil {
		t.Fatalf("write data: %v", err)
	}

	t.Run("sparse array renders as columnar table with semantic cells", func(t *testing.T) {
		out := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "--width", "160", "-o", "table"})
		assert.NotContains(t, out, "\x1b")
		assert.Contains(t, out, "HTTP Provider")
		assert.Contains(t, out, "#######--- 70%")
		assert.Contains(t, out, "1m 30s")
		assert.NotContains(t, out, `{"name"`)
	})

	t.Run("card output and auto output render unclipped bordered detail card for single object", func(t *testing.T) {
		cardOut := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "--width", "80", "-e", "_[1]", "-o", "card"})
		assert.NotContains(t, cardOut, "\x1b")
		assert.Contains(t, cardOut, "╭")
		assert.Contains(t, cardOut, "│ ")
		assert.Contains(t, cardOut, "╰")
		assert.Contains(t, cardOut, "HTTP Provider")
		assert.Contains(t, cardOut, "kvx -o card")
		assert.Contains(t, cardOut, "# Execute provider")
		assert.Contains(t, cardOut, "$ demo run http --check")
		assert.Contains(t, cardOut, "#######--- 70%")
		assert.NotContains(t, cardOut, "secret-value")

		autoOut := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "--width", "80", "-e", "_[1]", "-o", "auto"})
		assert.Equal(t, cardOut, autoOut)

		// Explicit -o table still renders bordered KEY/VALUE table for single object without leaking hiddenFields
		tableOut := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "--width", "80", "-e", "_[1]", "-o", "table"})
		assert.Contains(t, tableOut, "KEY")
		assert.Contains(t, tableOut, "VALUE")
		assert.NotContains(t, tableOut, "secret-value")
		assert.NotContains(t, tableOut, "internalToken")

		// Narrow single-object -o table (wide-data non-fitContent path) also omits hiddenFields
		narrowTableOut := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "--width", "24", "-e", "_[1]", "-o", "table"})
		assert.NotContains(t, narrowTableOut, "secret-value")
		assert.NotContains(t, narrowTableOut, "internalToken")
	})

	t.Run("list output and narrow auto fallback apply schema semantic hints and hide hiddenFields", func(t *testing.T) {
		listOut := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "-o", "list"})
		assert.Contains(t, listOut, "#######--- 70%")
		assert.Contains(t, listOut, "1m 30s")
		assert.NotContains(t, listOut, "secret-value")

		// Schema with items.properties hints (no x-kvx-list SelectColumns) triggers narrow auto -> list fallback.
		hintsOnlySchemaPath := filepath.Join(dir, "hints_only_schema.json")
		hintsOnlySchema := `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "array",
  "items": {
    "type": "object",
    "required": ["name", "status", "usage", "duration"],
    "properties": {
      "name": {"type": "string"},
      "status": {"type": "string", "x-kvx-format": "status"},
      "usage": {"type": "number", "minimum": 0, "maximum": 100, "x-kvx-format": "bar"},
      "duration": {"type": "string", "x-kvx-format": "duration"},
      "internalToken": {"type": "string", "deprecated": true}
    }
  }
}`
		assert.NoError(t, os.WriteFile(hintsOnlySchemaPath, []byte(hintsOnlySchema), 0o600))
		autoFallbackOut := runCLI(t, []string{"kvx", dataPath, "--schema", hintsOnlySchemaPath, "--no-color", "--width", "18", "-o", "auto"})
		assert.Contains(t, autoFallbackOut, "#######--- 70%")
		assert.Contains(t, autoFallbackOut, "1m 30s")
		assert.NotContains(t, autoFallbackOut, "secret-value")
	})

	t.Run("all-hidden empty card does not fall back to table exposing hidden fields", func(t *testing.T) {
		emptySchemaPath := filepath.Join(dir, "empty_card_schema.json")
		emptyDataPath := filepath.Join(dir, "empty_card_data.json")
		emptySchema := `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "x-kvx-detail": {
    "hiddenFields": ["secret"]
  }
}`
		requireNoErr := os.WriteFile(emptySchemaPath, []byte(emptySchema), 0o600)
		assert.NoError(t, requireNoErr)
		assert.NoError(t, os.WriteFile(emptyDataPath, []byte(`{"secret":"classified-token"}`), 0o600))

		emptyCardOut := runCLI(t, []string{"kvx", emptyDataPath, "--schema", emptySchemaPath, "--no-color", "-o", "card"})
		assert.Equal(t, "", emptyCardOut)
		emptyAutoOut := runCLI(t, []string{"kvx", emptyDataPath, "--schema", emptySchemaPath, "--no-color", "-o", "auto"})
		assert.Equal(t, "", emptyAutoOut)
	})
}

func TestCLI_GroupedTableListCardAutoAndStructuredIsolation(t *testing.T) {
	dir := t.TempDir()
	schemaPath := filepath.Join(dir, "checks_schema.json")
	dataPath := filepath.Join(dir, "checks.json")

	schemaDoc := `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "array",
  "x-kvx-collectionTitle": "Doctor Checks",
  "x-kvx-groupBy": "category",
  "x-kvx-summaryFooter": "2 passed, 1 warning, 0 failed (31ms)",
  "x-kvx-list": {
    "titleField": "check",
    "subtitleField": "message",
    "badgeFields": ["status"]
  },
  "x-kvx-detail": {
    "titleField": "check",
    "sections": [
      {"fields": ["category", "status"], "layout": "inline"},
      {"title": "Details", "fields": ["message"], "layout": "paragraph"}
    ]
  },
  "items": {
    "type": "object",
    "required": ["check", "status"],
    "properties": {
      "category": {"type": "string"},
      "check": {"type": "string", "maxLength": 12},
      "status": {"type": "string", "x-kvx-format": "status"},
      "message": {"type": "string"}
    }
  }
}`
	dataDoc := `[
  {"category": "CLI", "check": "binary-on-path", "status": "pass", "message": "installed"},
  {"category": "Auth", "check": "session-token", "status": "warning", "message": "expires soon"},
  {"category": "CLI", "check": "version-check", "status": "pass", "message": "up to date"}
]`
	require.NoError(t, os.WriteFile(schemaPath, []byte(schemaDoc), 0o600))
	require.NoError(t, os.WriteFile(dataPath, []byte(dataDoc), 0o600))

	for _, mode := range []string{"table", "auto", "list", "card"} {
		out := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "--width", "96", "-o", mode})
		assert.Contains(t, out, "2 passed, 1 warning, 0 failed (31ms)", "mode=%s should render SummaryFooter", mode)
		if mode != "card" {
			assert.Contains(t, out, "── CLI ", "mode=%s should render CLI group header", mode)
			assert.Contains(t, out, "── Auth ", "mode=%s should render Auth group header", mode)
		}
	}

	// Explicit --column-order including category preserves the category column in grouped tables,
	// whereas default -o list hides category even if referenced in schema list fields.
	defaultListOut := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "--width", "96", "-o", "list"})
	assert.NotContains(t, defaultListOut, "category: ")
	keptOut := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "--width", "96", "-o", "table", "--column-order", "category,check,status"})
	assert.Contains(t, keptOut, "category")
	assert.Contains(t, keptOut, "── CLI ")

	// Structured serialization formats must never be polluted by SummaryFooter or group headers.
	jsonOut := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "-o", "json"})
	var parsedJSON []map[string]any
	require.NoError(t, json.Unmarshal([]byte(jsonOut), &parsedJSON))
	assert.Len(t, parsedJSON, 3)
	assert.NotContains(t, jsonOut, "2 passed, 1 warning")

	yamlOut := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "-o", "yaml"})
	var parsedYAML []map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(yamlOut), &parsedYAML))
	assert.Len(t, parsedYAML, 3)
	assert.NotContains(t, yamlOut, "2 passed, 1 warning")

	for _, fmtName := range []string{"csv", "toml"} {
		rawOut := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "-o", fmtName})
		assert.NotContains(t, rawOut, "2 passed, 1 warning", "format %s must not contain SummaryFooter", fmtName)
		assert.NotContains(t, rawOut, "── CLI", "format %s must not contain group headers", fmtName)
	}

	// Scalar plain-text extraction via -e must never append SummaryFooter (including -o graph fallback).
	scalarOut := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "-e", "_[0].check"})
	assert.Equal(t, "binary-on-path\n", scalarOut)
	scalarGraphOut := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "-e", "_[0].check", "-o", "graph"})
	assert.Equal(t, "binary-on-path\n", scalarGraphOut)
	scalarArrGraphOut := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "-e", "_.map(x, x.check)", "-o", "graph"})
	assert.NotContains(t, scalarArrGraphOut, "2 passed, 1 warning")

	// Schemas with x-kvx-status or x-kvx-form retain SummaryFooter in non-interactive auto and table modes.
	statusSchemaPath := filepath.Join(dir, "status-schema.json")
	statusDataPath := filepath.Join(dir, "status-data.json")
	require.NoError(t, os.WriteFile(statusSchemaPath, []byte(`{
		"type": "object",
		"x-kvx-summaryFooter": "Session verified across all regions",
		"x-kvx-status": {
			"titleField": "title",
			"messageField": "msg"
		}
	}`), 0o600))
	require.NoError(t, os.WriteFile(statusDataPath, []byte(`{"title": "Authenticated", "msg": "Ready"}`), 0o600))
	for _, mode := range []string{"auto", "table"} {
		stOut := runCLI(t, []string{"kvx", statusDataPath, "--schema", statusSchemaPath, "--no-color", "--width", "24", "-o", mode})
		assert.Contains(t, stOut, "Authenticated")
		assert.Contains(t, stOut, "Session verified across\nall regions")
	}

	formSchemaPath := filepath.Join(dir, "form-schema.json")
	formDataPath := filepath.Join(dir, "form-data.json")
	require.NoError(t, os.WriteFile(formSchemaPath, []byte(`{
		"type": "object",
		"x-kvx-summaryFooter": "Defaults preloaded from profile",
		"x-kvx-form": {
			"title": "Deploy",
			"target": "app deploy"
		},
		"properties": {
			"env": {"type": "string", "title": "Environment"}
		}
	}`), 0o600))
	require.NoError(t, os.WriteFile(formDataPath, []byte(`{"env": "prod"}`), 0o600))
	for _, mode := range []string{"auto", "table"} {
		fmOut := runCLI(t, []string{"kvx", formDataPath, "--schema", formSchemaPath, "--no-color", "--width", "24", "-o", mode})
		assert.Contains(t, fmOut, "Deploy")
		assert.Contains(t, fmOut, "Defaults preloaded from\nprofile")
	}

	// Interactive snapshot with -w CEL filter and key simulation preserves grouped list dividers and SummaryFooter.
	snapOut := runCLI(t, []string{
		"kvx", dataPath,
		"--schema", schemaPath,
		"--no-color", "--width", "90", "--height", "22",
		"-w", `_.status == "pass"`,
		"--snapshot", "--press", "<Down>",
	})
	assert.Contains(t, snapOut, "── CLI (2)")
	assert.NotContains(t, snapOut, "── Auth")
	assert.Contains(t, snapOut, "list: 2/2")
	assert.Contains(t, snapOut, "2 passed, 1 warning, 0 failed (31ms)")
}

func TestRenderColumnarBorderedTable_PhantomFlexAndDivider(t *testing.T) {
	t.Run("absent flex column shrinks bordered table to natural width", func(t *testing.T) {
		data := []any{
			map[string]any{"name": "alpha", "status": "ok"},
			map[string]any{"name": "beta", "status": "warn"},
		}
		out := renderColumnarBorderedTable(data, true, 140, "kvx", "_", formatter.TableFormatOptions{
			ArrayStyle:   "none",
			ColumnarMode: "auto",
			ColumnHints: map[string]formatter.ColumnHint{
				"name":        {Priority: 10},
				"status":      {Priority: 5},
				"description": {Flex: true, Priority: 1},
			},
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 5)
		boxW := runewidth.StringWidth(lines[0])
		assert.Less(t, boxW, 60, "absent flex column must shrink CLI bordered table, got width %d:\n%s", boxW, out)
		for _, ln := range lines {
			assert.Equal(t, boxW, runewidth.StringWidth(ln))
		}
	})

	t.Run("header divider fills inner width when AppName and Path widen box", func(t *testing.T) {
		data := []any{
			map[string]any{"id": 1, "ok": true},
			map[string]any{"id": 2, "ok": false},
		}
		out := renderColumnarBorderedTable(data, true, 120, "very-long-cli-banner-title", "_.services.health", formatter.TableFormatOptions{
			ArrayStyle:   "none",
			ColumnarMode: "auto",
		})
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 5)
		boxW := runewidth.StringWidth(lines[0])
		innerW := boxW - 2
		assert.Equal(t, "│"+strings.Repeat("─", innerW)+"│", lines[2],
			"CLI bordered columnar header divider must fill inner width:\n%s", out)
	})
}

func TestRenderBorderedTable_MapHeaderDividerFillsInnerWidth(t *testing.T) {
	narrowMap := map[string]any{
		"a": 1,
		"b": 2,
		"c": 3,
	}

	t.Run("narrow map widened by AppName fills divider in NoColor and Color", func(t *testing.T) {
		for _, noColor := range []bool{true, false} {
			out := renderBorderedTableWithOptions(narrowMap, noColor, 0, 0, 80, "scafctl eval cel", "_", formatter.DefaultTableFormatOptions())
			lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
			require.GreaterOrEqual(t, len(lines), 6)
			boxW := runewidth.StringWidth(ansi.Strip(lines[0]))
			innerW := boxW - 2
			assert.LessOrEqual(t, boxW, 80)
			assert.Equal(t, "│"+strings.Repeat("─", innerW)+"│", ansi.Strip(lines[2]),
				"CLI bordered map header divider must fill inner width (noColor=%v):\n%s", noColor, ansi.Strip(out))
		}
	})

	t.Run("narrow map widened by footer Path fills divider in NoColor and Color", func(t *testing.T) {
		for _, noColor := range []bool{true, false} {
			out := renderBorderedTableWithOptions(narrowMap, noColor, 0, 0, 80, "kvx", "_.services.gateway.endpoints", formatter.DefaultTableFormatOptions())
			lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
			require.GreaterOrEqual(t, len(lines), 6)
			boxW := runewidth.StringWidth(ansi.Strip(lines[0]))
			innerW := boxW - 2
			assert.LessOrEqual(t, boxW, 80)
			assert.Equal(t, "│"+strings.Repeat("─", innerW)+"│", ansi.Strip(lines[2]),
				"footer-widened CLI bordered map divider must fill inner width (noColor=%v):\n%s", noColor, ansi.Strip(out))
			for _, ln := range lines {
				assert.Equal(t, boxW, runewidth.StringWidth(ansi.Strip(ln)))
			}
		}
	})

	t.Run("wide map non-fitContent path fills divider without trailing space", func(t *testing.T) {
		wideMap := map[string]any{
			"name":        "service-alpha",
			"description": strings.Repeat("x", 100),
		}
		for _, noColor := range []bool{true, false} {
			for _, valW := range []int{0, 20} {
				out := renderBorderedTableWithOptions(wideMap, noColor, 0, valW, 80, "kvx", "_", formatter.DefaultTableFormatOptions())
				lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
				require.GreaterOrEqual(t, len(lines), 5)
				boxW := runewidth.StringWidth(ansi.Strip(lines[0]))
				assert.Equal(t, 80, boxW)
				innerW := boxW - 2
				assert.Equal(t, "│"+strings.Repeat("─", innerW)+"│", ansi.Strip(lines[2]),
					"wide CLI bordered map header divider must fill inner width (noColor=%v, valW=%d):\n%s", noColor, valW, ansi.Strip(out))
			}
		}
	})

	t.Run("renderBorderedTableRows fills divider when widened by AppName or footer Path", func(t *testing.T) {
		rows := [][]string{
			{"a", "1"},
			{"b", "2"},
		}
		cases := []struct {
			name    string
			appName string
			path    string
		}{
			{name: "wide AppName", appName: "very-long-application-banner-title-for-rows", path: "_.rows"},
			{name: "wide footer Path", appName: "kvx", path: "_.services.gateway.health.endpoints.status"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				out := renderBorderedTableRows(rows, true, 10, 20, 80, tc.appName, tc.path, nil)
				lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
				require.GreaterOrEqual(t, len(lines), 5)
				boxW := runewidth.StringWidth(lines[0])
				innerW := boxW - 2
				assert.Equal(t, "│"+strings.Repeat("─", innerW)+"│", lines[2],
					"bordered rows table divider must fill inner width:\n%s", out)
				for _, ln := range lines {
					assert.Equal(t, boxW, runewidth.StringWidth(ln))
				}
			})
		}
	})

	t.Run("card fallback on wide object array preserves schema hidden-field filtering", func(t *testing.T) {
		dir := t.TempDir()
		dataPath := filepath.Join(dir, "items.json")
		schemaPath := filepath.Join(dir, "schema.json")
		dataJSON := `[
  {"name": "service-alpha", "status": "ok", "summary": "` + strings.Repeat("x", 90) + `", "secret": "top-secret-token-1"},
  {"name": "service-beta", "status": "warn", "summary": "` + strings.Repeat("y", 90) + `", "secret": "top-secret-token-2"}
]`
		schemaJSON := `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "array",
  "items": {
    "type": "object",
    "properties": {
      "name": {"type": "string"},
      "status": {"type": "string"},
      "summary": {"type": "string"},
      "secret": {"type": "string", "deprecated": true}
    }
  }
}`
		require.NoError(t, os.WriteFile(dataPath, []byte(dataJSON), 0o600))
		require.NoError(t, os.WriteFile(schemaPath, []byte(schemaJSON), 0o600))

		out := runCLI(t, []string{"kvx", dataPath, "--schema", schemaPath, "--no-color", "--width", "80", "-o", "card"})
		assert.Contains(t, out, "service-alpha")
		assert.Contains(t, out, "service-beta")
		assert.NotContains(t, out, "top-secret-token-1")
		assert.NotContains(t, out, "top-secret-token-2")
		assert.NotContains(t, out, "SECRET")
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		require.GreaterOrEqual(t, len(lines), 5)
		boxW := runewidth.StringWidth(lines[0])
		assert.Equal(t, "│"+strings.Repeat("─", boxW-2)+"│", lines[2],
			"card fallback columnar table divider must fill full inner width:\n%s", out)
	})
}
