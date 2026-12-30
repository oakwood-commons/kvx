package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLI_GraphOutputAndSnapshotNavigation(t *testing.T) {
	dir := t.TempDir()

	workflowPath := filepath.Join(dir, "workflow.json")
	workflowJSON := `{
  "actionPlan": [
    {"id": "lint", "label": "Lint Sources", "status": "succeeded", "duration": "350ms"},
    {"id": "test", "label": "Unit Tests", "status": "running", "duration": "1.2s", "dependsOn": ["lint"]},
    {"id": "build", "label": "Build Binary", "status": "pending", "dependsOn": ["lint"]},
    {"id": "release", "label": "Publish Release", "status": "pending", "dependsOn": ["test", "build"]}
  ]
}`
	require.NoError(t, os.WriteFile(workflowPath, []byte(workflowJSON), 0o600))

	schemaPath := filepath.Join(dir, "graph_schema.json")
	schemaJSON := `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "x-kvx-collectionTitle": "CI Action Plan",
  "x-kvx-graph": {
    "nodesField": "actionPlan",
    "idField": "id",
    "labelField": "label",
    "dependsOnField": "dependsOn",
    "statusField": "status",
    "subtitleField": "duration"
  },
  "x-kvx-detail": {
    "titleField": "label",
    "sections": [
      {"fields": ["id", "status", "duration"], "layout": "inline"}
    ]
  }
}`
	require.NoError(t, os.WriteFile(schemaPath, []byte(schemaJSON), 0o600))

	mapWorkflowPath := filepath.Join(dir, "map_workflow.json")
	mapWorkflowJSON := `{
  "deploy": {"dependsOn": ["verify"]},
  "verify": {"dependsOn": ["compile"]},
  "compile": {}
}`
	require.NoError(t, os.WriteFile(mapWorkflowPath, []byte(mapWorkflowJSON), 0o600))

	cyclePath := filepath.Join(dir, "cycle_workflow.json")
	cycleJSON := `[
  {"id": "init", "status": "succeeded"},
  {"id": "step-a", "dependsOn": ["init", "step-b"]},
  {"id": "step-b", "dependsOn": ["step-a"]}
]`
	require.NoError(t, os.WriteFile(cyclePath, []byte(cycleJSON), 0o600))

	t.Run("renders LR phased DAG with schema and falls back to TD on narrow width", func(t *testing.T) {
		lrOut := runCLI(t, []string{"kvx", workflowPath, "--schema", schemaPath, "--no-color", "--width", "110", "-o", "graph"})
		assert.NotContains(t, lrOut, "\x1b")
		assert.Contains(t, lrOut, "Phase 1")
		assert.Contains(t, lrOut, "Phase 2")
		assert.Contains(t, lrOut, "Phase 3")
		assert.Contains(t, lrOut, "──▶")
		assert.Contains(t, lrOut, "✓ Lint Sources")
		assert.Contains(t, lrOut, "dependsOn: test, build")

		tdOut := runCLI(t, []string{"kvx", workflowPath, "--schema", schemaPath, "--no-color", "--width", "44", "-o", "graph"})
		assert.Contains(t, tdOut, "▼")
		assert.NotContains(t, tdOut, "──▶")

		autoOut := runCLI(t, []string{"kvx", workflowPath, "--schema", schemaPath, "--no-color", "--width", "110", "-o", "auto"})
		assert.Equal(t, lrOut, autoOut)
	})

	t.Run("renders zero-schema map-keyed DAG and handles cycles safely", func(t *testing.T) {
		mapOut := runCLI(t, []string{"kvx", mapWorkflowPath, "--no-color", "--width", "100", "-o", "graph"})
		assert.Contains(t, mapOut, "compile")
		assert.Contains(t, mapOut, "dependsOn: compile")
		assert.Contains(t, mapOut, "dependsOn: verify")

		cycleOut := runCLI(t, []string{"kvx", cyclePath, "--no-color", "--width", "100", "-o", "graph"})
		assert.Contains(t, cycleOut, "⚠ [cycle]")
		assert.Contains(t, cycleOut, "⚠ step-a")
		assert.Contains(t, cycleOut, "⚠ step-b")
	})

	t.Run("snapshot --press navigates DAG and drills into detail across vim emacs and function modes", func(t *testing.T) {
		vimDetail := runCLI(t, []string{
			"kvx", workflowPath, "--schema", schemaPath,
			"--snapshot", "--no-color", "--width", "96", "--height", "26",
			"--keymap", "vim", "--press", "lj<Enter>",
		})
		assert.Contains(t, vimDetail, "Unit Tests")
		assert.Contains(t, vimDetail, "1.2s")

		vimBack := runCLI(t, []string{
			"kvx", workflowPath, "--schema", schemaPath,
			"--snapshot", "--no-color", "--width", "96", "--height", "26",
			"--keymap", "vim", "--press", "lj<Enter><Esc>",
		})
		assert.Contains(t, vimBack, "▸ ● Unit Tests")

		emacsBack := runCLI(t, []string{
			"kvx", workflowPath, "--schema", schemaPath,
			"--snapshot", "--no-color", "--width", "96", "--height", "26",
			"--keymap", "emacs", "--press", "<ctrl+f><ctrl+n><Enter><BS>",
		})
		assert.Contains(t, emacsBack, "▸ ● Unit Tests")

		funcBack := runCLI(t, []string{
			"kvx", workflowPath, "--schema", schemaPath,
			"--snapshot", "--no-color", "--width", "96", "--height", "26",
			"--keymap", "function", "--press", "<Right><Down><Enter><Left>",
		})
		assert.Contains(t, funcBack, "▸ ● Unit Tests")
	})
}
