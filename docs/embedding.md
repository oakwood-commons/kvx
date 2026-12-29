---
title: "Embedding the TUI"
weight: 30
---

# Embedding kvx in Another Go Application

`kvx` is architected so host CLIs can embed interactive data exploration, schema-driven catalogs, inline prompts, live streaming views, async waiting screens, and deterministic TUI snapshots without shelling out to a separate binary. For a step-by-step end-to-end guide, see the [Building a Go CLI with kvx](../tutorials/cli-ux-walkthrough/) tutorial.

## Choosing Your Integration Seam

| Seam | Entry Point | When to Use |
|------|-------------|-------------|
| **Full Interactive Viewer** | `tui.Run(root, cfg, opts...)` / `tui.RunWithResult` / `tui.RunWithResultContext` | Launch a turnkey interactive explorer for command output, API responses, or provider catalogs (`RunWithResult` and `RunWithResultContext` return `RunResult.PrintedToStdout`; fails fast with `tui.ErrNonInteractive` without a TTY) |
| **Live Streaming Viewer** | `tui.RunLive(ctx, root, cfg, workFn, opts...)` / `tui.RunLiveWithResult` + `tui.NewLivePublisher()` | Stream non-blocking latest-wins snapshots from background work into the TUI with automatic early-exit `tui.ErrCancelled` teardown (`RunLiveWithResult` preserves `RunResult.PrintedToStdout`; `examples/live`) |
| **Inline Prompts (Non-Alt-Screen)** | `tui.SelectOne`, `tui.PromptText`, `tui.PromptSecret`, `tui.Confirm` | Collect single choices, validated text, masked secrets, or `[y/N]` confirmations in normal scrollback (`examples/prompts`) |
| **Interactive Form & Command Builder** | `tui.RunForm(initialValues, schemaJSON, cfg, opts...)` | Collect validated inputs via `x-kvx-form` (including multi-select checkbox pickers), exit alt-screen cleanly, and receive `*tui.FormResult` |
| **Status Glyphs & Empty States** | `tui.StatusGlyph`, `tui.RenderEmptyState` | Emit consistent single-cell Unicode (or pure-ASCII `NoColor`) status icons and empty-collection hints |
| **Deterministic Frame Snapshot** | `tui.RenderSnapshot(root, cfg)` | Test TUI views in `go test` or render non-interactive previews with `cfg.StartKeys` |
| **Static Multi-Format Output** | `tui.Render` / `tui.RenderTable` / `tui.RenderCard` / `tui.RenderGraph` / `tui.RenderPlan` | Emit CLI tables (`FormatAuto`, `FormatTable`), cards (`FormatCard`), phased DAGs (`FormatGraph`), execution plans (`FormatPlan`), lists, trees, or Mermaid diagrams with visual parity |
| **Headless Data & CEL Engine** | `core.New()` / `core.LoadObject` | Evaluate `--expression` and `--where` flags or normalize Go structs with zero Bubble Tea dependency |

## Minimal Interactive Embed

Always normalize typed Go structs and typed slices (`[]MyStruct`, `[]map[string]string`) with `core.LoadObject` before passing them to `tui.Run` or `tui.RenderSnapshot`:

```go
package main

import (
	"log"

	"github.com/oakwood-commons/kvx/pkg/core"
	"github.com/oakwood-commons/kvx/pkg/tui"
)

func main() {
	payload := map[string]any{
		"service":  "catalog-sync",
		"replicas": 2,
		"regions":  []string{"us-east-1", "eu-west-1"},
	}

	root, err := core.LoadObject(payload)
	if err != nil {
		log.Fatalf("load object: %v", err)
	}

	cfg := tui.DefaultConfig()
	cfg.AppName = "my-cli"
	cfg.ThemeName = "midnight"
	cfg.AutoDecode = "lazy" // allow automatic scalar decoding on navigate

	if err := tui.Run(root, cfg); err != nil {
		log.Fatalf("run tui: %v", err)
	}
}
```

Pass custom `io.Reader` / `io.Writer` streams in tests or alternate TTYs via `tui.WithIO(in, out)...` as variadic `tea.ProgramOption` arguments to `tui.Run`.

## Wiring Schema-Driven Catalogs & Status Screens

Attach a `DisplaySchema` parsed from JSON Schema `x-kvx-*` extensions (`tui.ParseSchemaWithDisplay`) or constructed in Go (`tui.DisplaySchema`):

- **`DisplaySchema.List` (`x-kvx-list`)**: Renders root object slices as scrollable cards with badges and subtitles (`examples/display_schema`).
- **`DisplaySchema.Detail` (`x-kvx-detail`)**: Renders drilled-in objects using `inline`, `paragraph`, `tags`, `code`, `table`, and `schema` sections. Composite fields, inline table rows, and schema property nodes are drillable (`Enter`/`l` with breadcrumbs in the panel border and `Esc`/`h`/`Backspace` back-navigation), support `y`/`Y` path and value copy directly, write an unclipped detail card to stdout on `p` (`Alt+p` / `F11`), and toggle to the raw table with `v` (`Alt+v` / `F2`).
- **`DisplaySchema.Graph` (`x-kvx-graph`)**: Renders phased directed acyclic graphs (`dependsOn` arrays or ID-keyed maps) with `h`/`j`/`k`/`l` stage navigation, `Enter` detail drill-in, and live execution updates pushed over `cfg.Updates` or `tui.RunLive` + `tui.LivePublisher` (`examples/dag_graph`, `examples/live`).
- **`DisplaySchema.Plan` (`x-kvx-plan`)**: Renders dry-run / `WhatIf` phased execution plans with semantic status badges, wrapped summaries, and split-pane input previews (`tui.RenderPlan` / `FormatPlan`).
- **`DisplaySchema.Status` (`x-kvx-status`)**: Renders an async waiting screen wired to `cfg.Done` (`<-chan tui.StatusResult`), `cfg.OnStatusInput` (for inline masked or unmasked token submission), and `cfg.OpenURL` (`examples/status-screen`).
- **`DisplaySchema.Form` (`x-kvx-form`)**: Renders a schema-driven interactive form and live POSIX command builder wired to `tui.RunForm`, `cfg.OnFormSubmit`, and `cfg.OnFormPreview` (`examples/form`), or attaches per-item action forms inside `x-kvx-list`, `x-kvx-detail`, and `x-kvx-graph`.

## Customizing CEL Functions & Intellisense

Build a `*cel.Env` (from `cel.dev/cel-go/cel`) containing `_` (`cel.Variable("_", cel.DynType)`) plus your application's custom functions, wrap it with `tui.NewCELExpressionProvider(env, exampleHints)`, and assign `cfg.ExpressionProvider` on `tui.Config` (prefer `cfg.ExpressionProvider` over the process-global `tui.SetExpressionProvider` when multiple commands share a binary). Your custom functions automatically participate in live evaluation, ghost completions, and the `Ctrl+Space` Function Palette.

## Internal `ChildModel` Composition Architecture

Inside `internal/ui`, `kvx` organizes interactive Bubble Tea v2 components around a composable **tree-of-models** pattern (`ChildModel`, `RootModel`, and `Maker`) inspired by modular TUI architectures:

```mermaid
flowchart TD
    Root["RootModel (mode router + WindowSize broadcast)"]
    Maker["Maker / CachedMaker (lazy model creation)"]
    Current["Active ChildModel (Explorer / Help / Prompt)"]
    Help["Help ChildModel (F1 / ? modal)"]
    Prompt["Prompt ChildModel (modal dialog)"]

    Root --> Current
    Root --> Help
    Root --> Prompt
    Root --> Maker
```

- **`ChildModel` (`internal/ui/child_model.go`)**: Minimal lifecycle contract (`Init() tea.Cmd`, `Update(tea.Msg) (ChildModel, tea.Cmd)`, `View() string`) implemented by focused sub-models (`internal/ui/explorer`, `HelpModel`, and `PromptModel`) so each view can be unit-tested in isolation without spinning up a full terminal program.
- **Optional capability interfaces**: Child models opt into richer shell coordination by implementing `ModelWithID`, `ModelWithTitle`, `ModelWithBorder`, `ModelWithSize` (`SetSize(width, height)`), and `ModelWithFocus` (`Focus() tea.Cmd`, `Blur()`, `Focused() bool`).
- **`RootModel` (`internal/ui/root_model.go`)**: Maintains the active UI `Mode` (`NormalMode`, `ExprMode`, `SearchMode`, `HelpMode`, `PromptMode`), swallows `tea.KeyReleaseMsg` events so modifiers never double-fire, broadcasts `tea.WindowSizeMsg` resizes, and manages back-navigation via a `ChildModel` stack (`NavigateTo` / `NavigateBack`).
- **`Maker` & `CachedMaker` (`internal/ui/maker.go`)**: Lazily instantiates child models by route/path ID on demand and optionally caches stateful views across navigation transitions.

## Concurrency Notes for Host Applications

`tui.Run`, `tui.RunWithResult`, `tui.RunWithResultContext`, `tui.RunLive`, `tui.RunLiveWithResult`, and `tui.RunForm` drive a single interactive terminal session and should not be run concurrently in the same terminal. For concurrent background or server-side rendering, `tui.RenderTable`, `tui.RenderCard`, `tui.RenderGraph`, `tui.RenderPlan`, `tui.RenderSchemaDoc`, `tui.RenderList`, `tui.RenderTree`, `tui.RenderMermaid`, `tui.RenderEmptyState`, `tui.StatusGlyph`, inline prompts (`tui.Confirm`, `tui.PromptText`, `tui.PromptSecret`, `tui.SelectOne`), and `core.Engine` (`Evaluate`, `Rows`, `FilterWhere`, `EvaluateWhere`) isolate per-call render state and are verified under `CGO_ENABLED=1 go test -race ./...`.
