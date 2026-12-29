package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oakwood-commons/kvx/internal/ui"
)

func TestCLI_FormStandaloneSnapshotInteractiveAndNonInteractive(t *testing.T) {
	schemaPath := filepath.Join("..", "examples", "data", "deploy_form_schema.json")

	t.Run("standalone snapshot without input file renders form and masks secrets", func(t *testing.T) {
		out := runCLI(t, []string{
			"kvx",
			"--schema", schemaPath,
			"--snapshot",
			"--no-color",
			"--width", "100",
			"--height", "28",
			"--press", "checkout-api<Tab><Right><Tab>5<Tab><Space><Tab><Enter><Space><Down><Space><Enter><Tab>my-secret-key",
		})
		assert.Contains(t, out, "Deploy Workload")
		assert.Contains(t, out, "[web, api] (2 selected)")
		assert.Contains(t, out, "acme-cli deploy --service checkout-api")
		assert.Contains(t, out, "--environment staging")
		assert.Contains(t, out, "--replicas 5")
		assert.Contains(t, out, "--dryRun")
		if ui.DetectShellDialect() == ui.ShellDialectPowerShell {
			assert.Contains(t, out, `--tags "web,api"`)
		} else {
			assert.Contains(t, out, "--tags web,api")
		}
		assert.Contains(t, out, "--apiToken '********'")
		assert.NotContains(t, out, "my-secret-key")
		assert.NotContains(t, out, "Usage:")
	})

	t.Run("standalone non-interactive without input file prints form summary instead of help", func(t *testing.T) {
		out := runCLI(t, []string{"kvx", "--schema", schemaPath, "--no-color"})
		assert.Contains(t, out, "Deploy Workload")
		assert.Contains(t, out, "Service Name * (string)")
		assert.Contains(t, out, "Command: acme-cli deploy")
		assert.NotContains(t, out, "Usage:")
	})

	t.Run("interactive submit prints assembled command to stdout after exit", func(t *testing.T) {
		prevFn := getProgramOptionsFn
		getProgramOptionsFn = func() ([]tea.ProgramOption, func()) {
			return []tea.ProgramOption{tea.WithoutRenderer(), tea.WithInput(bytes.NewReader(nil))}, func() {}
		}
		defer func() { getProgramOptionsFn = prevFn }()

		out := runCLI(t, []string{
			"kvx",
			"--schema", schemaPath,
			"-i",
			"--no-color",
			"--width", "100",
			"--height", "28",
			"--press", "payments-api<Tab><Right><Ctrl+s>",
		})
		assert.Equal(t, "acme-cli deploy --service payments-api --environment staging", strings.TrimSpace(out))
	})

	t.Run("interactive submit with empty commandPrefix and json argStyle prints JSON to stdout", func(t *testing.T) {
		prevFn := getProgramOptionsFn
		getProgramOptionsFn = func() ([]tea.ProgramOption, func()) {
			return []tea.ProgramOption{tea.WithoutRenderer(), tea.WithInput(bytes.NewReader(nil))}, func() {}
		}
		defer func() { getProgramOptionsFn = prevFn }()

		tmpDir := t.TempDir()
		jsonSchemaFile := filepath.Join(tmpDir, "json_form.json")
		raw := `{
		  "type": "object",
		  "required": ["app"],
		  "x-kvx-form": {
		    "title": "JSON Builder",
		    "argStyle": "json"
		  },
		  "properties": {
		    "app": { "type": "string" },
		    "port": { "type": "integer", "default": 8080 }
		  }
		}`
		require.NoError(t, os.WriteFile(jsonSchemaFile, []byte(raw), 0o600))

		out := runCLI(t, []string{
			"kvx",
			"--schema", jsonSchemaFile,
			"-i",
			"--no-color",
			"--width", "90",
			"--height", "22",
			"--press", "gateway<Tab>9090<Ctrl+s>",
		})
		assert.Equal(t, `{"app":"gateway","port":9090}`, strings.TrimSpace(out))
	})

	t.Run("non-interactive form with populated input masks secret values and command", func(t *testing.T) {
		tmpDir := t.TempDir()
		valuesFile := filepath.Join(tmpDir, "values.json")
		require.NoError(t, os.WriteFile(valuesFile, []byte(`{"service":"billing","environment":"dev","replicas":2,"dryRun":false,"apiToken":"raw-secret-123"}`), 0o600))

		out := runCLI(t, []string{"kvx", valuesFile, "--schema", schemaPath, "--no-color"})
		assert.Contains(t, out, "Deploy Workload")
		assert.Contains(t, out, "Service Name * (string): billing")
		assert.Contains(t, out, "Environment * (string): dev")
		assert.Contains(t, out, "Replicas (integer): 2")
		assert.Contains(t, out, "API Token (string): ********")
		assert.Contains(t, out, "Command: acme-cli deploy --service billing --apiToken '********'")
		assert.NotContains(t, out, "--environment")
		assert.NotContains(t, out, "--replicas")
		assert.NotContains(t, out, "--dryRun")
		assert.NotContains(t, out, "raw-secret-123")
	})

	t.Run("interactive F10 cancel on standalone form prints nothing to stdout", func(t *testing.T) {
		prevFn := getProgramOptionsFn
		getProgramOptionsFn = func() ([]tea.ProgramOption, func()) {
			return []tea.ProgramOption{tea.WithoutRenderer(), tea.WithInput(bytes.NewReader(nil))}, func() {}
		}
		defer func() { getProgramOptionsFn = prevFn }()

		out := runCLI(t, []string{
			"kvx",
			"--schema", schemaPath,
			"-i",
			"--no-color",
			"--width", "90",
			"--height", "24",
			"--press", "<F10>",
		})
		assert.Empty(t, strings.TrimSpace(out))
	})

	t.Run("trailing F10 token in multi-step list item form sequence does not preempt startup keys", func(t *testing.T) {
		prevFn := getProgramOptionsFn
		getProgramOptionsFn = func() ([]tea.ProgramOption, func()) {
			return []tea.ProgramOption{tea.WithoutRenderer(), tea.WithInput(bytes.NewReader(nil))}, func() {}
		}
		defer func() { getProgramOptionsFn = prevFn }()

		assert.True(t, isLoneF10StartupKey([]string{"<F10>"}))
		assert.True(t, isLoneF10StartupKey([]string{"", " f10 "}))
		assert.False(t, isLoneF10StartupKey([]string{"<Enter>r", "<F10>"}))
		assert.False(t, isLoneF10StartupKey([]string{"j<F10>"}))

		tmpDir := t.TempDir()
		itemsFile := filepath.Join(tmpDir, "items.json")
		itemSchemaFile := filepath.Join(tmpDir, "items_schema.json")
		require.NoError(t, os.WriteFile(itemsFile, []byte(`[{"name":"edge-api","env":"dev"}]`), 0o600))
		require.NoError(t, os.WriteFile(itemSchemaFile, []byte(`{
		  "type": "array",
		  "x-kvx-list": {
		    "titleField": "name",
		    "splitPreview": "off",
		    "x-kvx-form": {
		      "commandPrefix": "acme-cli run {target}",
		      "argStyle": "positional-kv"
		    }
		  },
		  "items": {
		    "type": "object",
		    "required": ["env"],
		    "properties": {
		      "env": { "type": "string", "enum": ["dev", "prod"] }
		    }
		  }
		}`), 0o600))

		out := runCLI(t, []string{
			"kvx",
			itemsFile,
			"--schema", itemSchemaFile,
			"-i",
			"--no-color",
			"--width", "90",
			"--height", "24",
			"--press", "<Enter><Right><Ctrl+s>",
			"--press", "<F10>",
		})
		assert.Equal(t, "acme-cli run edge-api env=prod", strings.TrimSpace(out))
	})

	t.Run("shellDialect schema and interactive Alt+t toggle emit PowerShell quoting", func(t *testing.T) {
		prevFn := getProgramOptionsFn
		getProgramOptionsFn = func() ([]tea.ProgramOption, func()) {
			return []tea.ProgramOption{tea.WithoutRenderer(), tea.WithInput(bytes.NewReader(nil))}, func() {}
		}
		defer func() { getProgramOptionsFn = prevFn }()

		tmpDir := t.TempDir()
		posixSchemaFile := filepath.Join(tmpDir, "posix_form.json")
		require.NoError(t, os.WriteFile(posixSchemaFile, []byte(`{
		  "type": "object",
		  "x-kvx-form": {
		    "title": "Shell Dialect Form",
		    "commandPrefix": "acme-cli say",
		    "shellDialect": "posix"
		  },
		  "properties": {
		    "msg": { "type": "string" }
		  }
		}`), 0o600))

		// Toggle from posix -> powershell with Alt+t before Ctrl+s submit.
		out := runCLI(t, []string{
			"kvx",
			"--schema", posixSchemaFile,
			"-i",
			"--no-color",
			"--width", "96",
			"--height", "22",
			"--press", "it's $HOME<Alt+t><Ctrl+s>",
		})
		assert.Equal(t, `acme-cli say --msg 'it''s $HOME'`, strings.TrimSpace(out))

		pwshSchemaFile := filepath.Join(tmpDir, "pwsh_form.json")
		require.NoError(t, os.WriteFile(pwshSchemaFile, []byte(`{
		  "type": "object",
		  "x-kvx-form": {
		    "title": "PowerShell Form",
		    "commandPrefix": "acme-cli say",
		    "shellDialect": "powershell"
		  },
		  "properties": {
		    "msg": { "type": "string" },
		    "tags": { "type": "array" }
		  }
		}`), 0o600))
		valuesFile := filepath.Join(tmpDir, "pwsh_values.json")
		require.NoError(t, os.WriteFile(valuesFile, []byte(`{"msg":"it's $HOME","tags":["web","api"]}`), 0o600))

		plainOut := runCLI(t, []string{"kvx", valuesFile, "--schema", pwshSchemaFile, "--no-color"})
		assert.Contains(t, plainOut, `Command: acme-cli say --msg 'it''s $HOME' --tags "web,api"`)
	})
}
