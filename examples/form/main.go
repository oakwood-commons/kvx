package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/oakwood-commons/kvx/pkg/tui"
)

func main() {
	keyMode := flag.String("key-mode", "vim", "keybinding mode: vim, emacs, or function")
	snapshot := flag.Bool("snapshot", false, "render deterministic snapshot and exit")
	press := flag.String("press", "", "startup key sequence for snapshot mode")
	flag.Parse()

	schemaPath := filepath.Join("examples", "data", "deploy_form_schema.json")
	schemaBytes, err := os.ReadFile(schemaPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to read schema: %v\n", err)
		os.Exit(1)
	}

	hints, ds, err := tui.ParseSchemaWithDisplay(schemaBytes)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to parse schema: %v\n", err)
		os.Exit(1)
	}

	cfg := tui.DefaultConfig()
	cfg.AppName = "acme-cli"
	cfg.KeyMode = *keyMode
	cfg.ColumnHints = hints
	cfg.DisplaySchema = ds
	cfg.OnFormPreview = func(values map[string]any) (any, error) {
		return map[string]any{
			"action": "dry-run",
			"inputs": tui.RedactFormSecrets(ds.Form, values),
		}, nil
	}

	if *snapshot {
		cfg.Width = 100
		cfg.Height = 28
		cfg.NoColor = true
		if *press != "" {
			cfg.StartKeys = []string{*press}
		}
		_, _ = fmt.Fprint(os.Stdout, tui.RenderSnapshot(map[string]any{}, cfg))
		return
	}

	result, err := tui.RunForm(nil, schemaBytes, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "form error: %v\n", err)
		os.Exit(1)
	}
	if !result.Submitted {
		fmt.Fprintln(os.Stderr, "cancelled")
		return
	}
	fmt.Fprintln(os.Stdout, result.Command)
}
