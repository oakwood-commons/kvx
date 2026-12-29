---
title: "Library Usage"
weight: 20
---

# Using kvx as a Library

Embed `kvx` in your Go CLI or service using `pkg/core` for headless loading, CEL evaluation, and per-item filtering, `pkg/diff` for structural diffs, and `pkg/tui` for bordered tables, multi-format rendering, schema-driven views, inline prompts, live streaming views, and the interactive Bubble Tea v2 TUI. For an end-to-end embedder guide, see the [Building a Go CLI with kvx](/docs/tutorials/cli-ux-walkthrough/) tutorial.

## Install

```bash
go get github.com/oakwood-commons/kvx@latest
```

Requires Go 1.27 or later.

## Quickstart

| Package | Import | Use When You Want |
|---------|--------|-------------------|
| `pkg/core` | `github.com/oakwood-commons/kvx/pkg/core` | Load structured data, evaluate CEL expressions, filter typed slices (`FilterWhere`), and extract rows with zero terminal UI dependency |
| `pkg/diff` | `github.com/oakwood-commons/kvx/pkg/diff` | Compare structured documents or typed Go structs semantically (`diff.Compare`), construct custom `diff.Report` payloads (`diff.New` + `Report.Add`), and render Lipgloss v2 themed `+`/`~`/`-` summaries (`diff.Render`) |
| `pkg/tui` | `github.com/oakwood-commons/kvx/pkg/tui` | Render bordered tables, cards, phased DAGs, trees, lists, or Mermaid diagrams, run lightweight inline prompts, capture deterministic TUI snapshots, or launch the interactive TUI |

### Render a Bordered Table (Headless)

```go
package main

import (
	"fmt"

	"github.com/oakwood-commons/kvx/pkg/core"
	"github.com/oakwood-commons/kvx/pkg/tui"
)

func main() {
	data := map[string]any{
		"name":    "auth-issuer",
		"version": "2.4.1",
		"healthy": true,
	}

	root, _ := core.LoadObject(data)

	fmt.Print(tui.RenderTable(root, tui.TableOptions{
		AppName:     "my-cli",
		Path:        "_",
		Bordered:    true,
		ColumnOrder: []string{"name", "version", "healthy"},
	}))
}
```

### Launch the Interactive TUI

```go
root, err := core.LoadFile("services.yaml")
if err != nil {
	log.Fatal(err)
}

cfg := tui.DefaultConfig()
cfg.AppName = "my-cli"

// Use RunWithResult (or RunWithResultContext) when the caller prints a post-TUI
// hint or summary and wants to suppress it if the user exited via 'p' / Alt+p / F11.
res, err := tui.RunWithResult(root, cfg)
if err != nil {
	log.Fatal(err)
}
if !res.PrintedToStdout {
	fmt.Fprintln(os.Stderr, "Tip: press p inside the explorer to write the current view to stdout.")
}
```

---

## Loading Data & Serialized Decoding

All `pkg/core` loaders normalize inputs into `map[string]any`, `[]any`, or scalars with automatic format detection (JSON, YAML, NDJSON, TOML, and `Bearer` JWTs):

~~~go
// From disk
root, err := core.LoadFile("config.yaml")

// From a raw string or byte slice (HTTP body, embedded asset, JWT token)
root, err := core.LoadRoot(`{"key": "value"}`)
root, err := core.LoadRootBytes(bodyBytes)

// From any Go value (map, slice, struct, or pointer to struct; honors json/yaml tags)
root, err := core.LoadObject(myStructSlice)
~~~

To recursively expand embedded JSON, YAML, TOML, NDJSON, or JWT strings inside leaf fields before querying, use `pkg/loader`:

```go
import "github.com/oakwood-commons/kvx/pkg/loader"

expanded := loader.RecursiveDecode(root)
```

---

## Evaluating CEL & Filtering Lists (`FilterWhere`)

`core.Engine` provides thread-safe CEL evaluation, path navigation, and per-item list filtering:

~~~go
engine, err := core.New()
if err != nil {
	log.Fatal(err)
}

// Evaluate any CEL expression with '_' bound to root
result, err := engine.Evaluate(`_.items.filter(x, x.active).map(x, x.name)`, root)

// Navigate a dotted/indexed path directly
node, err := engine.NodeAtPath(root, "metadata.labels")

// Convert a node into [][]string KEY/VALUE rows
rows := engine.Rows(root)
~~~

### Per-Item Slice Filtering (`FilterWhere` & `ErrNotList`)

Use `engine.FilterWhere(expr, root)` to evaluate a boolean CEL predicate (`_` bound to each item) across any Go slice or array, including typed struct slices (`[]Summary`, `[]*Summary`), `[]map[string]any`, and `[]any`:

~~~go
type Summary struct {
	Name       string `json:"name" yaml:"name"`
	Deprecated bool   `json:"deprecated" yaml:"deprecated"`
}

providers := []Summary{
	{Name: "http", Deprecated: false},
	{Name: "legacy", Deprecated: true},
}

engine, _ := core.New()

filtered, err := engine.FilterWhere(`_.name == "http" && !_.deprecated`, providers)
if errors.Is(err, core.ErrNotList) {
	// Non-list input (map, struct, scalar, []byte, nil): safe no-op for uniform --where flags
	filtered = providers
	err = nil
}
if err != nil {
	log.Fatal(err)
}
// filtered is a non-nil []any (marshals to "[]" in JSON when 0 items match, never "null")
~~~

---

## Rendering Tables, Trees, Lists, & Diagrams

### Column Ordering, Array Styles, & Vertical Lists

Homogeneous arrays of objects automatically render as multi-column tables, and `ColumnOrder` + `HiddenColumns` work consistently across both `tui.RenderTable` (maps and columnar arrays) and `tui.RenderList` (vertical property stacks):

```go
// Columnar or KEY/VALUE table with custom field ordering
output := tui.RenderTable(root, tui.TableOptions{
	AppName:       "my-cli",
	Path:          "_",
	Bordered:      true,
	ColumnarMode:  tui.ColumnarModeAuto,                 // "auto" (default), "always", or "never"
	ArrayStyle:    tui.ArrayStyleNumbered,               // "numbered", "index", "bullet", or "none"
	ColumnOrder:   []string{"name", "status", "region"}, // unlisted fields follow alphabetically
	HiddenColumns: []string{"authToken"},
})

// Vertical list layout honoring the same ColumnOrder and HiddenColumns
listOut := tui.RenderList(root, tui.ListOptions{
	ColumnOrder:   []string{"name", "status", "region"},
	HiddenColumns: []string{"authToken"},
})
```

### Root-Safe TOML Marshaling (`tui.MarshalTOML`)

Because the TOML specification forbids bare arrays at the document root, `tui.MarshalTOML` unwraps pointers/interfaces and automatically wraps root slices or arrays under `[[items]]` while marshaling maps directly:

```go
tomlText, err := tui.MarshalTOML(filteredItems)
```

### Column Display Hints & JSON Schema (`ParseSchemaWithDisplay`)

Extract both non-interactive `ColumnHint` rules and interactive `DisplaySchema` views (`x-kvx-list`, `x-kvx-detail`, `x-kvx-graph`, `x-kvx-status`, `x-kvx-form`) from a single JSON Schema document:

```go
hints, displaySchema, err := tui.ParseSchemaWithDisplay(schemaBytes)
if err != nil {
	log.Fatal(err)
}

// Non-interactive CLI output with schema column hints and derived column order
fmt.Print(tui.RenderTable(root, tui.TableOptions{
	AppName:     "my-cli",
	Bordered:    true,
	ColumnHints: hints,
	Schema:      displaySchema,
}))

// Or launch the interactive TUI with Card-List and Sectioned Detail views
cfg := tui.DefaultConfig()
cfg.AppName = "my-cli"
cfg.DisplaySchema = displaySchema
_ = tui.Run(root, cfg)
```

Standard JSON Schema keywords mapped by `ParseSchema` / `ParseSchemaWithDisplay`:

| JSON Schema Keyword | `tui.ColumnHint` Effect |
|---------------------|-------------------------|
| `title` | `DisplayName` (column header override) |
| `maxLength`, `enum`, `format` | `MaxWidth` cap (never narrower than header text) |
| `type: "integer"` or `"number"` | `Align: "right"` |
| `deprecated: true` | `Hidden: true` |
| `required` | `Priority` boost (`+10`) |
| Unconstrained visible field | `Flex: true` (absorbs remaining terminal width) |

### Unified Multi-Format Renderer (`tui.Render`)

Let callers select any output format at runtime via `tui.OutputFormat`:

```go
output := tui.Render(root, tui.FormatAuto, tui.TableOptions{
	Bordered:    true,
	ColumnOrder: []string{"name", "version"},
})
```

Supported `OutputFormat` constants:
`tui.FormatAuto` (phased execution plan when `x-kvx-plan` matches; phased DAG when `x-kvx-graph` matches; card for single objects with an `x-kvx-detail` schema; tree for nested maps; bare plain text for scalars and scalar slices; otherwise table when readable, falling back to list), `tui.FormatTable`, `tui.FormatCard` (bordered by default; pass `Borderless: true` on `TableOptions` to omit the outer card border), `tui.FormatGraph` (phased terminal DAG with `LR`/`TD` width adaptation and zero-schema `dependsOn` auto-detection), `tui.FormatPlan` (phased dry-run / `WhatIf` execution plan), `tui.FormatList`, `tui.FormatTree`, `tui.FormatMermaid`, `tui.FormatYAML`, `tui.FormatJSON`, `tui.FormatTOML`, and `tui.FormatCSV`. Dedicated helpers `tui.RenderCard`, `tui.RenderGraph`, `tui.RenderPlan`, `tui.RenderSchemaDoc`, `tui.RenderList`, `tui.RenderTree`, and `tui.RenderMermaid` are also available when passing format-specific options (`GraphOptions`, `PlanOptions`, `SchemaDocOptions`, `ListOptions`, `TreeOptions`, `MermaidOptions`). `TableOptions` also supports `GroupByField`, `SummaryFooter`, `OmitEmpty`, `HeaderCase`, `SelectColumns`, and `RequiredColumns`.

---

## Interactive TUI, Snapshots, & Status Screens

### Snapshot Rendering (`tui.RenderSnapshot`)

Render a deterministic full-screen TUI frame (including scripted startup keys) without entering an interactive loop:

```go
root, _ := core.LoadObject(mySlice) // always normalize typed Go slices via LoadObject first
cfg := tui.DefaultConfig()
cfg.Width = 120
cfg.Height = 24
cfg.ThemeName = "midnight"
cfg.SplitPreview = tui.SplitPreviewAuto // "auto" (default), "always", or "off"; optional cfg.SplitRatio (0.2..0.8)
cfg.DisplaySchema = displaySchema
cfg.StartKeys = []string{"j", "<Tab>", "<PgDn>"}

frame := tui.RenderSnapshot(root, cfg)
fmt.Print(frame)
```

### Status Screens & Masked Inline Input (`x-kvx-status`)

Drive device-code login flows or async background operations with `StatusDisplayConfig`, hotkey actions, and frame-1 focused inline input:

```go
done := make(chan tui.StatusResult, 1)

cfg := tui.DefaultConfig()
cfg.AppName = "my-cli"
cfg.Done = done
cfg.DisplaySchema = &tui.DisplaySchema{
	Version: "v1",
	Status: &tui.StatusDisplayConfig{
		TitleField:  "title",
		WaitMessage: "Waiting for callback...",
		DisplayFields: []tui.StatusFieldDisplay{
			{Label: "Verification URL", Field: "url"},
		},
		Actions: []tui.StatusActionConfig{
			{
				Label: "Copy URL",
				Type:  "copy-value",
				Field: "url",
				Keys:  tui.StatusKeyBindings{Vim: "c", Emacs: "alt+c", Function: "f2"},
			},
			{
				Label: "Open URL",
				Type:  "open-url",
				Field: "url",
				Keys:  tui.StatusKeyBindings{Vim: "o", Emacs: "alt+o", Function: "f3"},
			},
		},
		Input: &tui.StatusInputConfig{
			Label:       "Paste callback token:",
			Placeholder: "http://localhost:8080/callback?token=...",
			Masked:      true,
		},
	},
}
cfg.OnStatusInput = func(value string) error {
	// Return a non-nil error to clear the buffer and display a warning for inline retry.
	// Return nil to mark submitted while continuing to await Done.
	return processCallbackToken(value)
}
cfg.OpenURL = tui.OpenURL
```

### Interactive Forms & Command Builder (`x-kvx-form`)

Collect validated, typed inputs from a JSON Schema and return a `tui.FormResult` after Bubble Tea exits the alt-screen cleanly so your host CLI can execute on normal `stdout` / `stderr`:

```go
cfg := tui.DefaultConfig()
cfg.AppName = "acme-cli"
cfg.OnFormPreview = func(values map[string]any) (any, error) {
	// Optional dry-run preview pushed onto kvx's navigation stack; Esc returns to the form.
	// Use tui.RedactFormSecrets(displaySchema.Form, values) before returning maps containing raw inputs.
	return computeDryRunPlan(tui.RedactFormSecrets(displaySchema.Form, values))
}

result, err := tui.RunForm(initialValues, schemaBytes, cfg)
if err != nil {
	log.Fatal(err)
}
if result.Submitted {
	fmt.Println("Running:", result.Command)
	runDeployment(result.Target, result.Values)
}
```

### Lightweight Inline Prompts (Non-Alt-Screen)

When a full-screen `tui.RunForm` would be overkill, use `tui.Confirm`, `tui.PromptText`, `tui.PromptSecret`, and `tui.SelectOne` to prompt inline without entering the alternate screen buffer or clearing terminal scrollback. All four helpers fail fast with `tui.ErrNonInteractive` when terminal I/O is unavailable (automatically falling back to `stderr` when `stdout` is piped in subshells like `val=$(mycli)`, unless custom I/O is injected via `tui.WithPromptIO`), honor `ctx` cancellation plus `Esc` / `Ctrl+C` (`tui.ErrCancelled`), and disable ANSI color/style SGR formatting when `tui.WithPromptNoColor(true)` is set (emitting zero ANSI escape sequences in model views and non-TTY `WithPromptIO` writers):

```go
env, err := tui.SelectOne(ctx, "Target environment", []tui.SelectOption{
	{Label: "Staging", Value: "staging", Description: "Pre-production cluster"},
	{Label: "Production (US)", Value: "prod-us", Description: "Primary workload"},
	{Label: "Production (EU)", Value: "prod-eu", Description: "Secondary workload"},
}, tui.WithPromptDefault("staging"))
if errors.Is(err, tui.ErrCancelled) {
	return nil
}
if err != nil {
	return err
}

namespace, err := tui.PromptText(ctx, "Namespace",
	tui.WithPromptDefault("default"),
	tui.WithPromptPlaceholder("kubernetes namespace"),
)
if err != nil {
	return err
}

token, err := tui.PromptSecret(ctx, "Registry token",
	tui.WithPromptMask('*'),
	tui.WithPromptRequireConfirm(true),
	tui.WithPromptConfirmLabel("Confirm registry token"),
	tui.WithPromptValidate(func(v string) error {
		if len(v) < 8 {
			return errors.New("token must be at least 8 characters")
		}
		return nil
	}),
)
if err != nil {
	return err
}

ok, err := tui.Confirm(ctx, "Proceed with rollout?", tui.WithPromptDefaultConfirm(false))
if err != nil || !ok {
	return err
}
deploy(env, namespace, token)
```

For deterministic unit tests in CI without allocating an OS PTY, inject scripted input and a capture buffer with `tui.WithPromptIO`:

```go
var out bytes.Buffer
choice, err := tui.SelectOne(
	ctx,
	"Environment",
	options,
	tui.WithPromptFilter(true),
	tui.WithPromptMaxVisible(6),
	tui.WithPromptKeyMode("vim"),
	tui.WithPromptWidth(80),
	tui.WithPromptHeight(24),
	tui.WithPromptNoColor(true),
	tui.WithPromptIO(strings.NewReader("prod-\x1b[B\r"), &out),
)
```

Additional `PromptOption` helpers include `tui.WithPromptTheme(theme)` / `tui.WithPromptThemeName(name)` (per-call `tui.Theme` overrides without mutating global theme state), `tui.WithPromptMaxVisible(n)`, `tui.WithPromptKeyMode(mode)`, `tui.WithPromptWidth(cols)`, `tui.WithPromptHeight(rows)`, `tui.WithPromptMask(rune)`, and `tui.WithPromptConfirmLabel(label)`. On every prompt exit (submission, `Esc`/`Ctrl+C`, or `ctx` cancellation), `tui.WithPromptIO` interrupts and drains active blocking reads before returning -- non-destructively via Unix `epoll`/`kqueue` (`*os.File` pipes/sockets), `Cancel() bool`, or `SetReadDeadline(time.Now())`, and by closing single-prompt `*io.PipeReader` inputs (`Close()` on completion or `CloseWithError(tui.ErrCancelled)` on cancellation). Calling `tui.SelectOne` with zero options returns `tui.ErrEmptyOptions`.

### Status Glyphs, Empty States, and Non-Interactive Guard

Standardize single-cell Unicode status indicators (with pure-ASCII `NoColor` fallbacks) and empty-collection messages across human-readable CLI outputs:

```go
// Single-cell Unicode glyphs (StatusOK/Fail/Warn/Skip/Info) or pure-ASCII NoColor labels ([ok], [fail], [warn], [skip], [info]).
glyph := tui.StatusGlyph(tui.StatusOK, noColor)

// Theme-aware, NoColor-safe empty state for human table/list output (keep [] in JSON/YAML).
fmt.Print(tui.RenderEmptyState(
	"No items found",
	"Run 'mycli add' to create one.",
	tui.WithEmptyStateStatus(tui.StatusInfo),
	tui.WithEmptyStateNoColor(noColor),
	tui.WithEmptyStateWidth(termWidth),
))
```

`tui.Run`, `tui.RunWithResult`, `tui.RunWithResultContext`, `tui.RunLive`, `tui.RunLiveWithResult`, and `tui.RunForm` also enforce a non-interactive terminal guard by default, failing fast with `tui.ErrNonInteractive` when no interactive terminal is available (while still supporting piped `os.Stdin` when `os.Stdout` and a controlling TTY are available). Set `cfg.NoTTYGuard = true` or pass any non-nil `tea.ProgramOption` (including non-I/O options like `tea.WithContext`, since Bubble Tea options are opaque, as well as `tea.WithoutRenderer()` or `tui.WithIO(...)`) to bypass the guard explicitly.

### Live Streaming Snapshots (`LivePublisher`, `RunLive`, `RunLiveWithResult`, `Config.Updates`) & Phased DAGs (`x-kvx-graph`)

Use `tui.RunLive` or `tui.RunLiveWithResult` with `tui.LivePublisher` to stream updated root payloads (maps, slices, or typed Go structs) while keeping background execution tied to the TUI lifecycle. `LivePublisher` wraps a capacity-1 latest-wins channel so slow terminal frames never block producers, enforces monotonic sequence ordering via `NextSeq` / `PublishSeq` so delayed ticker snapshots cannot overwrite newer completion state, and closes idempotently. When the user exits early (`q`, `p`, or `Ctrl+C`), `RunLive` and `RunLiveWithResult` cancel `workFn`'s context, wait for clean goroutine teardown, and return `tui.ErrCancelled`; `RunLiveWithResult` returns `(tui.RunResult, error)` and preserves `RunResult.PrintedToStdout` across `ErrCancelled` early exits when the user exited via `p` / `Alt+p` / `F11`:

```go
cfg := tui.DefaultConfig()
cfg.AppName = "my-cli"
cfg.DisplaySchema = displaySchema // e.g. x-kvx-graph + x-kvx-detail

err := tui.RunLive(ctx, initialPlan, cfg, func(ctx context.Context, pub *tui.LivePublisher) error {
	for snap := range executionStream(ctx) {
		pub.Publish(snap) // non-blocking latest-wins; slow frames drop intermediate updates
	}
	return ctx.Err()
})
if errors.Is(err, tui.ErrCancelled) {
	// User exited the TUI early or ctx was cancelled.
}
```

For manual wiring with `tui.Run`, create a publisher directly (`pub := tui.NewLivePublisher()`) and assign `cfg.Updates = pub.Channel()`. When the publisher closes, `kvx` drains any buffered final snapshot, stops listening cleanly, and leaves the final state interactive on screen.

---

## Custom CEL Functions

Register application-specific CEL functions and autocomplete examples via `tui.NewCELExpressionProvider` (using `cel.dev/cel-go`):

```go
import (
	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"github.com/oakwood-commons/kvx/pkg/tui"
)

env, _ := cel.NewEnv(
	cel.Variable("_", cel.DynType),
	cel.Function("double",
		cel.Overload("double_int",
			[]*cel.Type{cel.IntType}, cel.IntType,
			cel.FunctionBinding(func(args ...ref.Val) ref.Val {
				return args[0].(types.Int) * 2
			}),
		),
	),
)

cfg := tui.DefaultConfig()
cfg.ExpressionProvider = tui.NewCELExpressionProvider(env, map[string]string{
	"double": "double(5) => 10",
})
_ = tui.Run(root, cfg)
```

---

## Concurrency Guarantees

- `tui.RenderTable`, `tui.RenderCard`, `tui.RenderGraph`, `tui.RenderPlan`, `tui.RenderSchemaDoc`, `tui.RenderList`, `tui.RenderTree`, `tui.RenderMermaid`, `tui.RenderEmptyState`, `tui.StatusGlyph`, inline prompts (`tui.Confirm`, `tui.PromptText`, `tui.PromptSecret`, `tui.SelectOne` with per-call `WithPromptTheme` / `WithPromptThemeName` / `WithPromptNoColor`), and `core.Engine` methods (`Evaluate`, `Rows`, `RenderTable`, `FilterWhere`, `EvaluateWhere`) are safe to call concurrently across goroutines with distinct per-call options (`TableOptions.MaxValueLines`, `ColumnHints`, `ColumnOrder`).
- Package-level setters (`tui.SetMaxValueLines`, `navigator.SetSortOrder`, `tui.SetExpressionProvider`) mutate process-wide defaults; prefer per-call `TableOptions` or per-run `tui.Config` fields when rendering concurrently.

## Runnable Examples in This Repository

| Example | Description | Command |
|---------|-------------|---------|
| [`examples/prompts`](../examples/prompts) | Inline non-alt-screen prompts (`SelectOne`, `PromptText`, `PromptSecret`, `Confirm`), `StatusGlyph`, and `RenderEmptyState` | `go run ./examples/prompts -demo -no-color` |
| [`examples/live`](../examples/live) | Live streaming TUI via `LivePublisher` + `RunLive`, early-exit `ErrCancelled`, and `ErrNonInteractive` fallback | `go run ./examples/live -snapshot` |
| [`examples/display_schema`](../examples/display_schema) | JSON Schema `x-kvx-list` Card-List and `x-kvx-detail` Sectioned Detail explorer | `go run ./examples/display_schema` |
| [`examples/dag_graph`](../examples/dag_graph) | Phased DAG graph view (`x-kvx-graph` / `FormatGraph`) and live streaming `Config.Updates` | `go run ./examples/dag_graph -static` |
| [`examples/schema_hints`](../examples/schema_hints) | JSON Schema and programmatic `ColumnHint` table customization | `go run ./examples/schema_hints` |
| [`examples/column_order`](../examples/column_order) | Custom key and column ordering in `RenderTable` and `RenderList` | `go run ./examples/column_order` |
| [`examples/status-screen`](../examples/status-screen) | Async waiting screen with hotkeys and optional masked inline input | `go run ./examples/status-screen -with-input` |
| [`examples/form`](../examples/form) | Schema-driven `x-kvx-form` interactive form, command preview, and `tui.RunForm` | `go run ./examples/form -snapshot` |
| [`examples/custom_struct`](../examples/custom_struct) | Normalizing Go structs and evaluating CEL expressions | `go run ./examples/custom_struct` |
| [`examples/core-cli`](../examples/core-cli) | Minimal headless CLI built on `pkg/core` | `go run ./examples/core-cli tests/sample.yaml "_.items[0]"` |
| [`examples/diff`](../examples/diff) | Structural comparison and themed diff rendering with `pkg/diff` | `go run ./examples/diff` |

---

## API Quick Reference

### `pkg/core`

| Symbol | Description |
|--------|-------------|
| `core.LoadFile(path)` / `LoadRoot(s)` / `LoadRootBytes(b)` | Parse JSON, YAML, NDJSON, TOML, or JWT input |
| `core.LoadObject(v)` | Normalize an in-memory Go struct, slice, or map |
| `core.New(opts...)` | Construct a CEL-backed `Engine` |
| `engine.Evaluate(expr, root)` | Evaluate a CEL expression with `_` bound to `root` |
| `engine.FilterWhere(expr, root)` / `EvaluateWhere(expr, root)` | Filter any slice/array per item via CEL; returns `[]any{}` on zero matches and wraps `core.ErrNotList` on non-lists |
| `engine.NodeAtPath(root, path)` | Resolve a dotted/indexed path |
| `engine.Rows(node)` | Extract `[][]string` key/value rows |

### `pkg/tui`

| Symbol | Description |
|--------|-------------|
| `tui.Run(root, cfg, opts...)` | Launch the interactive Bubble Tea v2 TUI (returns `ErrNonInteractive` without a TTY unless `cfg.NoTTYGuard` or custom `tea.ProgramOption`s are passed; supports live root streaming via `cfg.Updates`) |
| `tui.RunWithResult(root, cfg, opts...)` / `RunWithResultContext(ctx, root, cfg, opts...)` | Launch the interactive TUI and return `RunResult` (`PrintedToStdout bool`) indicating whether output was written to `stdout` via the `p` / `Alt+p` / `F11` output action |
| `tui.RunLive(ctx, root, cfg, workFn, teaOpts...)` / `RunLiveWithResult(ctx, root, cfg, workFn, teaOpts...)` | Launch the interactive TUI alongside managed background work wired via `*LivePublisher`, cancelling `workFn` on early exit (`ErrCancelled`) and waiting for clean goroutine teardown (`RunLiveWithResult` returns `RunResult` with `PrintedToStdout` preserved across `ErrCancelled` early exits; enforces the same TTY guard as `tui.Run`) |
| `tui.NewLivePublisher()` | Thread-safe capacity-1 latest-wins publisher (`Publish`, `NextSeq`, `PublishSeq`, `Channel`, idempotent `Close`) with monotonic sequence guarding for `cfg.Updates` |
| `tui.RunForm(initialValues, schemaJSON, cfg, opts...)` | Launch an interactive `x-kvx-form` and return `*FormResult` (`Submitted`, `Target`, `Values`, `Command`) after alt-screen exit (enforces the same TTY guard as `tui.Run`) |
| `tui.StatusGlyph(kind, noColor)` | Standardized single-cell-width Unicode status glyphs (`StatusOK`, `StatusFail`, `StatusWarn`, `StatusSkip`, `StatusInfo`) with pure-ASCII `NoColor` fallbacks (`[ok]`, `[fail]`, `[warn]`, `[skip]`, `[info]`) |
| `tui.RenderEmptyState(title, hint, opts...)` | Theme-aware, `NoColor`-safe empty-state renderer with optional `WithEmptyStateStatus`, `WithEmptyStateTheme`/`ThemeName`, and `WithEmptyStateWidth` wrapping |
| `tui.Confirm` / `PromptText` / `PromptSecret` / `SelectOne` | Lightweight inline non-alt-screen prompts (`[y/N]`, validated text, masked secret with char counter & confirm pass, bounded single-select picker with optional filter, `WithPromptIO` test support, `ErrCancelled`, `ErrNonInteractive`, `ErrEmptyOptions`) |
| `tui.RenderSnapshot(root, cfg)` | Render a single TUI frame (supports `cfg.StartKeys`, `cfg.DisplaySchema`, `cfg.AutoDecode`; never blocks on `cfg.Updates`) |
| `tui.Render(node, format, opts)` | Render using `FormatAuto`, `FormatTable`, `FormatCard`, `FormatGraph`, `FormatPlan`, `FormatList`, `FormatTree`, `FormatMermaid`, `FormatYAML`, `FormatJSON`, `FormatTOML`, or `FormatCSV` |
| `tui.RenderCard(node, opts)` | Render an unclipped, width-wrapped `x-kvx-detail` card with a rounded border by default (set `opts.Borderless = true` to omit the border; supports `inline`, `paragraph`, `tags`, `code`, `table`, and `schema` sections plus optional `FooterHint`) |
| `tui.RenderTable` / `RenderGraph` / `RenderPlan` / `RenderSchemaDoc` / `RenderList` / `RenderTree` / `RenderMermaid` | Format-specific static renderers (`RenderTable` supports sparse `omitempty` object arrays, `GroupByField`, `SummaryFooter`, and semantic `ColumnHints`; `RenderGraph` renders deterministic `LR`/`TD` DAG phases; `RenderPlan` renders phased dry-run execution plans; `RenderSchemaDoc` renders recursive JSON Schema property trees) |
| `tui.RenderSchemaView` / `RenderCardList` / `RenderDetailView` | Static schema-driven card-list and sectioned detail renderers (`x-kvx-detail` preserves paragraph newlines and expands typed slice tags into badges) |
| `tui.MarshalTOML(node)` | Serialize maps or root slices/arrays to TOML (automatically wraps bare slices under `[[items]]`) |
| `tui.ParseSchema(json)` / `ParseSchemaWithDisplay(json)` | Extract `ColumnHint` map (including `x-kvx-format`, `minimum`, `maximum`) and optional `DisplaySchema` (`x-kvx-*`) from JSON Schema |
| `tui.ParseDisplaySchema(json)` | Parse a standalone `displaySchema: "v1"` document |
| `tui.NewCELExpressionProvider(env, hints)` | Build an `ExpressionProvider` from a custom `*cel.Env` |

### `pkg/diff`

| Symbol | Description |
|--------|-------------|
| `diff.New(kind, leftRef, rightRef)` / `(*Report).Add(entry)` | Construct a normalized `Report` with non-nil `Entries: []Entry{}` and automatic `Summary` counters |
| `diff.Compare(left, right, opts...)` | Structural diff with `WithArrayKey`, `WithPathArrayKeys`, `WithAutoDecode`, `WithIgnorePaths`, `WithIncludeUnchanged`, `WithGroupTopLevel`, `WithKind`, and `WithRefs` |
| `diff.Render(report, opts)` | Theme-aware Lipgloss v2 grouped `+` / `~` / `-` renderer (`NoColor` and concurrent-theme safe) |
