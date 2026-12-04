package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/oakwood-commons/kvx/pkg/core"
	"github.com/oakwood-commons/kvx/pkg/tui"
)

func main() {
	snapshot := flag.Bool("snapshot", false, "render deterministic snapshot and exit")
	staticGraph := flag.Bool("static", false, "print static -o graph output and exit")
	press := flag.String("press", "", "startup key sequence for snapshot mode")
	flag.Parse()

	dataBytes, err := os.ReadFile(filepath.Join("examples", "data", "workflow_dag.json"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to read workflow data: %v\n", err)
		os.Exit(1)
	}
	schemaBytes, err := os.ReadFile(filepath.Join("examples", "data", "workflow_dag_schema.json"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to read workflow schema: %v\n", err)
		os.Exit(1)
	}

	root, err := core.LoadRootBytes(dataBytes)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to parse workflow data: %v\n", err)
		os.Exit(1)
	}
	hints, ds, err := tui.ParseSchemaWithDisplay(schemaBytes)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to parse workflow schema: %v\n", err)
		os.Exit(1)
	}

	if *staticGraph {
		_, _ = fmt.Fprint(os.Stdout, tui.Render(root, tui.FormatGraph, tui.TableOptions{
			Width:       110,
			NoColor:     true,
			Schema:      ds,
			ColumnHints: hints,
		}))
		return
	}

	updates := make(chan any, 4)
	cfg := tui.DefaultConfig()
	cfg.AppName = "workflow-demo"
	cfg.ColumnHints = hints
	cfg.DisplaySchema = ds
	cfg.Updates = updates

	if *snapshot {
		cfg.Width = 104
		cfg.Height = 26
		cfg.NoColor = true
		if *press != "" {
			cfg.StartKeys = []string{*press}
		}
		_, _ = fmt.Fprint(os.Stdout, tui.RenderSnapshot(root, cfg))
		return
	}

	// Stream simulated execution progress over cfg.Updates, then close cleanly.
	go func() {
		defer close(updates)
		time.Sleep(600 * time.Millisecond)
		updates <- map[string]any{
			"workflow": "release-pipeline",
			"actionPlan": []map[string]any{
				{"id": "validate", "title": "Validate Manifest", "provider": "schema", "status": "succeeded", "duration": "95ms", "wouldDo": "Validate input parameters and workflow schema", "dependsOn": []string{}},
				{"id": "lint", "title": "Run Linter", "provider": "exec", "status": "succeeded", "duration": "620ms", "wouldDo": "Execute static analysis across packages", "dependsOn": []string{"validate"}},
				{"id": "test", "title": "Unit Tests", "provider": "exec", "status": "succeeded", "duration": "2.4s", "wouldDo": "Run unit test suite with race detection", "dependsOn": []string{"validate"}},
				{"id": "package", "title": "Build Archive", "provider": "archive", "status": "running", "duration": "0.8s", "wouldDo": "Bundle release binary and checksums", "dependsOn": []string{"lint", "test"}},
				{"id": "publish", "title": "Publish Release", "provider": "http", "status": "pending", "duration": "0s", "wouldDo": "Upload signed release artifacts", "dependsOn": []string{"package"}},
			},
		}
		time.Sleep(800 * time.Millisecond)
		updates <- map[string]any{
			"workflow": "release-pipeline",
			"actionPlan": []map[string]any{
				{"id": "validate", "title": "Validate Manifest", "provider": "schema", "status": "succeeded", "duration": "95ms", "wouldDo": "Validate input parameters and workflow schema", "dependsOn": []string{}},
				{"id": "lint", "title": "Run Linter", "provider": "exec", "status": "succeeded", "duration": "620ms", "wouldDo": "Execute static analysis across packages", "dependsOn": []string{"validate"}},
				{"id": "test", "title": "Unit Tests", "provider": "exec", "status": "succeeded", "duration": "2.4s", "wouldDo": "Run unit test suite with race detection", "dependsOn": []string{"validate"}},
				{"id": "package", "title": "Build Archive", "provider": "archive", "status": "succeeded", "duration": "1.5s", "wouldDo": "Bundle release binary and checksums", "dependsOn": []string{"lint", "test"}},
				{"id": "publish", "title": "Publish Release", "provider": "http", "status": "succeeded", "duration": "410ms", "wouldDo": "Upload signed release artifacts", "dependsOn": []string{"package"}},
			},
		}
	}()

	if err := tui.Run(root, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "tui error: %v\n", err)
		os.Exit(1)
	}
}
