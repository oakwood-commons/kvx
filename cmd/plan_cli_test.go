package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLI_PlanAndSchemaViews(t *testing.T) {
	dir := t.TempDir()

	planPath := filepath.Join(dir, "plan.json")
	planJSON := `{
  "actions": [
    {
      "id": "lint-config",
      "status": "run",
      "whatIf": "Validate service configuration schema",
      "when": "_.validate == true",
      "fingerprint": "sha256:aa11",
      "inputs": {
        "configFile": "service.yaml"
      }
    },
    {
      "id": "deploy-app",
      "status": "create",
      "whatIf": "Deploy application workload",
      "dependsOn": ["lint-config"],
      "deferred": ["endpointUrl"],
      "inputs": {
        "replicas": 2,
        "namespace": "apps"
      }
    },
    {
      "id": "notify",
      "status": "skip",
      "whatIf": "Skip notification step",
      "dependsOn": ["deploy-app"]
    }
  ],
  "warnings": [
    "Output endpointUrl will be resolved during apply"
  ]
}`
	require.NoError(t, os.WriteFile(planPath, []byte(planJSON), 0o600))

	planSchemaPath := filepath.Join(dir, "plan_schema.json")
	planSchemaJSON := `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "x-kvx-collectionTitle": "Service Plan",
  "x-kvx-plan": {
    "actionsField": "actions",
    "statusField": "status",
    "summaryField": "whatIf",
    "warningsField": "warnings"
  }
}`
	require.NoError(t, os.WriteFile(planSchemaPath, []byte(planSchemaJSON), 0o600))

	providerPath := filepath.Join(dir, "provider.json")
	providerJSON := `{
  "name": "http",
  "version": "1.0.0",
  "schema": {
    "type": "object",
    "required": ["url"],
    "properties": {
      "url": {
        "type": "string",
        "format": "uri",
        "description": "Target HTTP endpoint"
      },
      "timeout": {
        "type": "string",
        "default": "30s",
        "description": "Request timeout"
      }
    }
  }
}`
	require.NoError(t, os.WriteFile(providerPath, []byte(providerJSON), 0o600))

	providerSchemaPath := filepath.Join(dir, "provider_schema.json")
	providerSchemaJSON := `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "x-kvx-detail": {
    "titleField": "name",
    "sections": [
      {"fields": ["version"], "layout": "inline"},
      {"title": "Schema Properties", "fields": ["schema"], "layout": "schema"}
    ]
  }
}`
	require.NoError(t, os.WriteFile(providerSchemaPath, []byte(providerSchemaJSON), 0o600))

	t.Run("renders -o plan and -o auto and honors -w CEL filtering on wrapped plan objects", func(t *testing.T) {
		planOut := runCLI(t, []string{"kvx", planPath, "--schema", planSchemaPath, "--no-color", "--width", "90", "-o", "plan"})
		assert.NotContains(t, planOut, "\x1b")
		assert.Contains(t, planOut, "Phase 1")
		assert.Contains(t, planOut, "Phase 2")
		assert.Contains(t, planOut, "Phase 3")
		assert.Contains(t, planOut, "[run] lint-config:")
		assert.Contains(t, planOut, "[create] deploy-app:")
		assert.Contains(t, planOut, "[skip] notify:")
		assert.Contains(t, planOut, "Warnings")

		autoOut := runCLI(t, []string{"kvx", planPath, "--schema", planSchemaPath, "--no-color", "--width", "90", "-o", "auto"})
		assert.Equal(t, planOut, autoOut)

		// Scalar expression under plan schema keeps plain-text auto output intact.
		scalarOut := runCLI(t, []string{"kvx", planPath, "--schema", planSchemaPath, "--no-color", "-e", "_.actions[0].id", "-o", "auto"})
		assert.Equal(t, "lint-config\n", scalarOut)

		// -w CEL filter filters wrapped actions while preserving Warnings in both CLI and --snapshot!
		whereCLI := runCLI(t, []string{"kvx", planPath, "--schema", planSchemaPath, "--no-color", "--width", "90", "-w", `_.status != "skip"`, "-o", "plan"})
		assert.Contains(t, whereCLI, "[run] lint-config:")
		assert.Contains(t, whereCLI, "[create] deploy-app:")
		assert.NotContains(t, whereCLI, "notify")
		assert.Contains(t, whereCLI, "Warnings")

		whereSnap := runCLI(t, []string{
			"kvx", planPath, "--schema", planSchemaPath,
			"--snapshot", "--no-color", "--width", "120", "--height", "24",
			"-w", `_.status == "create"`,
		})
		assert.Contains(t, whereSnap, "deploy-app")
		assert.Contains(t, whereSnap, "Materialized Inputs")
		assert.Contains(t, whereSnap, "replicas: 2")
		assert.NotContains(t, whereSnap, "[run] lint-config")
		assert.Contains(t, whereSnap, "plan: 1/1")
	})

	t.Run("renders layout schema in -o card and interactive --snapshot", func(t *testing.T) {
		cardOut := runCLI(t, []string{"kvx", providerPath, "--schema", providerSchemaPath, "--no-color", "--width", "80", "-o", "card"})
		assert.Contains(t, cardOut, "Schema Properties")
		assert.Contains(t, cardOut, "url <string> *")
		assert.Contains(t, cardOut, "Validation: format: uri")
		assert.Contains(t, cardOut, "timeout <string>")
		assert.Contains(t, cardOut, "Default: 30s")

		snapOut := runCLI(t, []string{
			"kvx", providerPath, "--schema", providerSchemaPath,
			"--snapshot", "--no-color", "--width", "80", "--height", "24",
		})
		assert.Contains(t, snapOut, "url <string> *")
		assert.Contains(t, snapOut, "Default: 30s")

		snap120Search := runCLI(t, []string{
			"kvx", providerPath, "--schema", providerSchemaPath,
			"--snapshot", "--no-color", "--width", "120", "--height", "24",
			"--press", "/timeout<Enter>",
		})
		assert.Contains(t, snap120Search, "timeout <string>")
		assert.NotContains(t, snap120Search, "url <string> *")

		planSnap80 := runCLI(t, []string{
			"kvx", planPath, "--schema", planSchemaPath,
			"--snapshot", "--no-color", "--width", "80", "--height", "24",
			"--press", "l",
		})
		assert.Contains(t, planSnap80, "Service Plan")
		assert.Contains(t, planSnap80, "plan: 2/3")
	})

	t.Run("direct action arrays recursively filter children under -w matching wrapped plans", func(t *testing.T) {
		directArrPath := filepath.Join(dir, "direct_actions.json")
		directArrJSON := `[
  {
    "id": "parent-skip-with-run-child",
    "status": "skip",
    "children": [
      {"id": "child-run", "status": "run"},
      {"id": "child-skip", "status": "skip"}
    ]
  },
  {
    "id": "parent-run-with-skip-child",
    "status": "run",
    "children": [
      {"id": "nested-skip", "status": "skip"}
    ]
  }
]`
		require.NoError(t, os.WriteFile(directArrPath, []byte(directArrJSON), 0o600))

		directSchemaPath := filepath.Join(dir, "direct_plan_schema.json")
		require.NoError(t, os.WriteFile(directSchemaPath, []byte(`{"type":"array","x-kvx-plan":{"statusField":"status"}}`), 0o600))

		out := runCLI(t, []string{
			"kvx", directArrPath, "--schema", directSchemaPath,
			"--no-color", "--width", "80", "-w", `_.status == "run"`, "-o", "plan",
		})
		assert.Contains(t, out, "parent-skip-with-run-child")
		assert.Contains(t, out, "[run] child-run")
		assert.NotContains(t, out, "child-skip")
		assert.Contains(t, out, "[run] parent-run-with-skip-child")
		assert.NotContains(t, out, "nested-skip")

		// Top-level phase slice and schema-free -o plan -w with wouldRun boolean actions.
		phaseSlicePath := filepath.Join(dir, "phase_slice.json")
		require.NoError(t, os.WriteFile(phaseSlicePath, []byte(`[
  {"name": "Phase Alpha", "actions": [{"id": "keep-a", "wouldRun": true, "children": [{"id": "drop-child", "wouldRun": false}]}]},
  {"name": "Phase Beta", "actions": [{"id": "drop-b", "wouldRun": false}]}
]`), 0o600))
		phaseOut := runCLI(t, []string{
			"kvx", phaseSlicePath, "--no-color", "--width", "80", "-w", "_.wouldRun == true", "-o", "plan",
		})
		assert.Contains(t, phaseOut, "Phase Alpha")
		assert.Contains(t, phaseOut, "[run] keep-a")
		assert.NotContains(t, phaseOut, "drop-child")
		assert.NotContains(t, phaseOut, "Phase Beta")
	})

	t.Run("snapshot expression preserves record limiting", func(t *testing.T) {
		itemsPath := filepath.Join(dir, "items_limit.json")
		require.NoError(t, os.WriteFile(itemsPath, []byte(`{"items":[{"name":"first-item"},{"name":"second-item"},{"name":"third-item"}]}`), 0o600))

		limitSnapOut := runCLI(t, []string{
			"kvx", itemsPath,
			"--snapshot", "--no-color", "--width", "80", "--height", "20",
			"-e", "_.items", "--limit", "1",
		})
		assert.Contains(t, limitSnapOut, "first-item")
		assert.NotContains(t, limitSnapOut, "second-item")
		assert.NotContains(t, limitSnapOut, "third-item")

		offsetSnapOut := runCLI(t, []string{
			"kvx", itemsPath,
			"--snapshot", "--no-color", "--width", "80", "--height", "20",
			"-e", "_.items", "--offset", "1", "--limit", "1",
		})
		assert.Contains(t, offsetSnapOut, "second-item")
		assert.NotContains(t, offsetSnapOut, "first-item")
		assert.NotContains(t, offsetSnapOut, "third-item")
	})
}
