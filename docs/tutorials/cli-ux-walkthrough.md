---
title: "Building a Go CLI with kvx"
weight: 8
---

# Building a Go CLI with kvx

This end-to-end walkthrough shows how to embed `kvx` inside a Go CLI so a single data model powers non-interactive formatting, an interactive TUI explorer, schema-driven views with drillable `x-kvx-detail` cards, inline non-alt-screen prompts, live streaming dashboards, and clean non-TTY fallbacks.

Every API snippet below matches `pkg/core` and `pkg/tui` directly. For complete runnable programs, see [`examples/prompts`](../../examples/prompts) and [`examples/live`](../../examples/live).

## Architecture at a Glance

```mermaid
flowchart LR
    Data["Go structs / JSON / YAML"] --> Norm["core.LoadObject / core.LoadFile"]
    Norm --> Static["tui.Render(FormatAuto|table|card|graph|plan|json|yaml)"]
    Norm --> TUI["tui.Run / tui.RunLive (interactive -i)"]
    TUI -->|ErrNonInteractive| Static
    Prompts["tui.SelectOne / PromptText / PromptSecret / Confirm"] --> Work["CLI Command Execution"]
    Work -->|"LivePublisher -> RunLive"| TUI
    Empty["0 items"] --> EmptyUI["tui.RenderEmptyState + tui.StatusGlyph"]
```

## Step 1: Non-Interactive Formatting (`FormatAuto` and Output Flags)

Start with plain Go structs and normalize them once via `core.LoadObject` (which respects `json`/`yaml` struct tags and converts typed slices into `[]any` / `map[string]any` for both static renderers and interactive TUI views).

Expose an `--output` flag that maps straight to `tui.OutputFormat` (`FormatAuto`, `FormatTable`, `FormatCard`, `FormatList`, `FormatTree`, `FormatGraph`, `FormatPlan`, `FormatJSON`, `FormatYAML`, `FormatTOML`, `FormatCSV`):

~~~go
package main

import (
	"fmt"
	"io"

	"github.com/oakwood-commons/kvx/pkg/core"
	"github.com/oakwood-commons/kvx/pkg/tui"
)

type Service struct {
	Name        string            `json:"name"`
	Status      string            `json:"status"`
	Region      string            `json:"region"`
	Replicas    int               `json:"replicas"`
	Description string            `json:"description"`
	Config      map[string]any    `json:"config,omitempty"`
}

func renderOutput(w io.Writer, items []Service, format tui.OutputFormat, noColor bool, ds *tui.DisplaySchema, hints map[string]tui.ColumnHint) error {
	// Keep JSON/YAML/TOML/CSV machine-readable when items is empty ([] in JSON).
	if len(items) == 0 && (format == tui.FormatAuto || format == tui.FormatTable || format == tui.FormatList) {
		width, _ := tui.DetectTerminalSize()
		_, err := fmt.Fprint(w, tui.RenderEmptyState(
			"No services matched",
			"Run 'mycli services deploy' or broaden your --where filter.",
			tui.WithEmptyStateStatus(tui.StatusInfo),
			tui.WithEmptyStateNoColor(noColor),
			tui.WithEmptyStateWidth(width),
		))
		return err
	}

	if items == nil {
		// core.LoadObject rejects typed-nil slices; allocate an empty slice so
		// JSON/YAML/TOML/CSV emit [] instead of failing.
		items = []Service{}
	}

	root, err := core.LoadObject(items)
	if err != nil {
		return fmt.Errorf("normalize services: %w", err)
	}

	width, _ := tui.DetectTerminalSize()
	out := tui.Render(root, format, tui.TableOptions{
		AppName:       "mycli",
		Bordered:      true,
		Width:         width,
		NoColor:       noColor,
		Schema:        ds,
		ColumnHints:   hints,
		SummaryFooter: fmt.Sprintf("%d service(s)", len(items)),
	})
	_, err = fmt.Fprint(w, out)
	return err
}
~~~

What `tui.FormatAuto` handles automatically:

- **Scalars and scalar slices** print as bare plain text (no borders or `(value)` framing).
- **Single objects with `x-kvx-detail`** render as unclipped bordered cards (`tui.FormatCard`; set `Borderless: true` to omit the outer card border).
- **Collections with `x-kvx-plan` or `x-kvx-graph`** render as phased execution plans (`FormatPlan`) or phased DAGs (`FormatGraph`).
- **Nested maps** without a display schema route to `FormatTree` (set `OmitEmpty: true` to suppress empty containers while preserving `false` and `0`).
- **Wide object arrays** render as columnar tables with Title Case headers (`HeaderCaseTitle`), priority column elision on tight terminals, and automatic fallback to `x-kvx-list` or vertical `RenderList` when fewer than 2 columns fit.

## Step 2: Interactive Explorer (`tui.Run`) and Non-TTY Safety

When the user passes `-i`, hand the normalized `root` directly to `tui.Run` (or `tui.RunWithResult` to inspect `PrintedToStdout`). By default `tui.Run`, `tui.RunWithResult`, `tui.RunLive`, `tui.RunLiveWithResult`, and `tui.RunForm` check terminal availability and fail fast with `tui.ErrNonInteractive` instead of hanging or writing raw escape sequences to a pipe:

~~~go
func runExplore(w io.Writer, root any, ds *tui.DisplaySchema, hints map[string]tui.ColumnHint, noColor bool) error {
	cfg := tui.DefaultConfig()
	cfg.AppName = "mycli"
	cfg.NoColor = noColor
	cfg.ColumnHints = hints
	cfg.DisplaySchema = ds
	cfg.SplitPreview = tui.SplitPreviewAuto // auto split at >= 110 cols, collapse < 90 cols

	err := tui.Run(root, cfg)
	if errors.Is(err, tui.ErrNonInteractive) {
		// Fall back cleanly to static output in CI or redirected stdout.
		width, _ := tui.DetectTerminalSize()
		_, writeErr := fmt.Fprint(w, tui.Render(root, tui.FormatAuto, tui.TableOptions{
			AppName:     "mycli",
			Bordered:    true,
			Width:       width,
			NoColor:     noColor,
			Schema:      ds,
			ColumnHints: hints,
		}))
		return writeErr
	}
	return err
}
~~~

Key interactive behaviors users get out of the box (in `vim` default keymap):

- **Silent quit vs output-and-exit**: `q` (`Ctrl+Q` in Emacs, `F10` in Function, or `Ctrl+C`) exits silently with zero stdout dump. `p` (`Alt+p` / `F11`) writes the current view (including an unclipped `x-kvx-detail` card or actively filtered collection) to stdout and exits cleanly; use `tui.RunWithResult` or `tui.RunLiveWithResult` to check `PrintedToStdout`.
- **Real-time substring filter (`f`)**: Filters maps, arrays (preserving original indices), and schema views by case-insensitive substring; `Esc` clears.
- **Deep search (`/`)**: Keeps the current table visible while typing, shows each match's key/relative path in `KEY` after `Enter`, and supports `n`/`N` (Emacs `Ctrl+R`) across matches.
- **Scrollable scalars**: Pressing `Enter` or `l` on any string opens a full-screen wrapped viewer (`j`/`k`, `Up`/`Down`, `PgUp`/`PgDn`, `Ctrl+d`/`Ctrl+u`, `g`/`G`, `Home`/`End`), and pressing `Enter` again decodes embedded JSON, YAML, TOML, NDJSON, or `Bearer` JWT strings in place.
- **Help toggle (`?`)**: Pressing `?` (or `F1`) opens and closes the Help overlay.
- **Deterministic CI testing**: Call `tui.RenderSnapshot(root, cfg)` with explicit `cfg.Width`, `cfg.Height`, `cfg.NoColor = true`, and `cfg.StartKeys` to verify views in `go test` without a PTY.

## Step 3: Schema-Driven Views and Drillable `x-kvx-detail`

Attach a JSON Schema containing `x-kvx-list`, `x-kvx-detail`, and property-level `x-kvx-*` hints via `tui.ParseSchemaWithDisplay` so the same payload renders as a Card-List in interactive mode, a Sectioned Detail card on drill-in, and an unclipped static card under `-o card` / `tui.RenderCard`:

~~~json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "array",
  "x-kvx-collectionTitle": "Services",
  "x-kvx-list": {
    "titleField": "name",
    "subtitleField": "description",
    "badgeFields": ["status", "region"]
  },
  "x-kvx-detail": {
    "titleField": "name",
    "sections": [
      { "fields": ["status", "region", "replicas"], "layout": "inline" },
      { "title": "Overview", "fields": ["description"], "layout": "paragraph" },
      { "title": "Runtime Config", "fields": ["config"], "layout": "table" },
      { "title": "Input Schema", "fields": ["inputSchema"], "layout": "schema" }
    ]
  },
  "items": {
    "type": "object",
    "required": ["name", "status"],
    "properties": {
      "name": { "type": "string", "x-kvx-header": "SERVICE", "x-kvx-maxWidth": 24 },
      "status": { "type": "string", "x-kvx-format": "status" },
      "region": { "type": "string", "maxLength": 14 },
      "replicas": { "type": "integer" }
    }
  }
}
~~~

Inside interactive `x-kvx-detail` views:

- **Drillable targets**: Composite fields in `table` sections, expanded nested-map child rows, object rows inside inline columnar tables, and nested nodes in `layout: "schema"` property trees are selectable with `j`/`k` (`Up`/`Down`).
- **Breadcrumbs and stack navigation**: Press `Enter`, `l`, or `Right` to drill into the highlighted target (re-applying `x-kvx-detail` when the child object matches `TitleField` or `Sections`, or opening the generic explorer table for arbitrary nested maps). Non-root paths remain visible as breadcrumbs in the bottom panel border. Press `Esc`, `h`, `Left`, or `Backspace` to pop back while restoring your prior selection, scroll offset, filter, search, and schema fold state.
- **Direct copy (`y` / `Y`)**: `y` (`Alt+w` / `F5`) copies the selected target's `_`-rooted CEL path and `Y` (`Alt+W`) copies its value (raw scalar or pretty JSON), falling back to the current detail object when a card has no drillable targets.
- **Raw toggle (`v`)**: Press `v` (`Alt+v` / `F2`) at any time to switch between the schema view and the underlying raw `KEY`/`VALUE` table (for example to inspect `hiddenFields`).

## Step 4: Inline Prompts (`SelectOne`, `PromptText`, `PromptSecret`, `Confirm`)

For quick confirmations, picker choices, validated text, or masked secrets that should stay in normal terminal scrollback without entering the alternate screen buffer, use the four inline helpers in `pkg/tui/prompt.go`:

~~~go
env, err := tui.SelectOne(ctx, "Target environment", []tui.SelectOption{
	{Label: "Staging", Value: "staging", Description: "Pre-production cluster"},
	{Label: "Production (US)", Value: "prod-us", Description: "Primary regional cluster"},
}, tui.WithPromptDefault("staging"), tui.WithPromptFilter(true))
if errors.Is(err, tui.ErrCancelled) {
	return nil
}
if err != nil {
	return err
}

ns, err := tui.PromptText(ctx, "Namespace",
	tui.WithPromptDefault("default"),
	tui.WithPromptPlaceholder("e.g. payments"),
	tui.WithPromptValidate(func(v string) error {
		if strings.ContainsAny(v, " \t") {
			return errors.New("namespace cannot contain whitespace")
		}
		return nil
	}),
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

ok, err := tui.Confirm(ctx, fmt.Sprintf("Deploy to %s/%s?", env, ns),
	tui.WithPromptDefaultConfirm(false),
)
if err != nil || !ok {
	return err
}
~~~

Inline prompt contracts to rely on:

- **Fail-fast non-TTY safety**: All four prompts return `tui.ErrNonInteractive` when `stdin` is not a terminal or when neither `stdout` nor `stderr` is a terminal (for example `mycli > out.log 2>&1`), unless custom input is injected via `tui.WithPromptIO`. When `stdin` is a TTY and only `stdout` is piped (such as `val=$(mycli)`), prompts automatically render to `stderr`.
- **Clean cancellation**: `Esc`, `Ctrl+C`, or `ctx` cancellation returns `tui.ErrCancelled` and restores terminal state.
- **Zero-PTY unit testing**: Pass `tui.WithPromptIO(strings.NewReader(...), &buf)` and `tui.WithPromptNoColor(true)` in `go test` to test prompts deterministically with zero ANSI escape sequences.
- **Need multi-field forms or multi-select checkboxes?** Step up to `tui.RunForm` with an `x-kvx-form` JSON Schema (`type: "array"` + `items.enum` automatically renders a filterable `[x]`/`[ ]` multi-select checkbox picker and live POSIX command preview).

Run the complete inline prompt example locally or in CI mode:

~~~bash
# Interactive terminal run
go run ./examples/prompts

# Deterministic non-TTY demo via tui.WithPromptIO
go run ./examples/prompts -demo -no-color
~~~

## Step 5: Live Streaming Views (`LivePublisher` and `RunLive`)

When a command executes multi-step background work (deployments, health checks, workflow DAGs, or polling loops), use `tui.RunLive` with `*tui.LivePublisher` instead of managing Bubble Tea goroutines and channels by hand:

~~~go
cfg := tui.DefaultConfig()
cfg.AppName = "live-rollout"
cfg.DisplaySchema = rolloutDisplaySchema() // e.g. x-kvx-graph + x-kvx-detail

// For side-effecting workflows, check terminal availability before calling
// RunLive so the operation runs exactly once. RunLive starts workFn
// concurrently with its TTY check, so re-running a non-idempotent workflow
// inside an ErrNonInteractive handler could repeat side effects.
if !term.IsTerminal(int(os.Stdout.Fd())) || !term.IsTerminal(int(os.Stdin.Fd())) {
	finalRoot, workErr := runRolloutHeadless(ctx)
	if workErr != nil {
		return workErr
	}
	fmt.Fprint(os.Stdout, tui.Render(finalRoot, tui.FormatAuto, tui.TableOptions{
		Width:   100,
		NoColor: noColor,
		Schema:  cfg.DisplaySchema,
	}))
	return nil
}

latestRoot := initialRoot
err := tui.RunLive(ctx, initialRoot, cfg, func(workCtx context.Context, pub *tui.LivePublisher) error {
	// Optional: reserve a sequence number before async work so stale snapshots
	// never overwrite newer completion state.
	seq := pub.NextSeq()
	for _, snap := range stages[1:] {
		select {
		case <-workCtx.Done():
			return workCtx.Err()
		case <-time.After(750 * time.Millisecond):
		}
		norm, err := core.LoadObject(snap)
		if err != nil {
			return err
		}
		latestRoot = norm
		pub.Publish(norm) // non-blocking capacity-1 latest-wins
	}
	// Stale seq is dropped cleanly because newer snapshots already published.
	pub.PublishSeq(seq, initialRoot)
	return nil
})

switch {
case errors.Is(err, tui.ErrCancelled):
	fmt.Fprintf(os.Stderr, "%s Cancelled before completion.\n", tui.StatusGlyph(tui.StatusWarn, noColor))
case errors.Is(err, tui.ErrNonInteractive):
	// For example when stdin is piped without a controlling TTY: render the
	// latest observed snapshot without re-running side effects (or re-run only
	// when workFn is read-only/idempotent).
	fmt.Fprint(os.Stdout, tui.Render(latestRoot, tui.FormatAuto, tui.TableOptions{
		Width:   100,
		NoColor: noColor,
		Schema:  cfg.DisplaySchema,
	}))
case err != nil:
	return err
}
~~~

`RunLive` lifecycle guarantees:

- **Non-blocking latest-wins updates**: `LivePublisher` wraps a capacity-1 channel that evicts unread older snapshots so slow terminal frames never stall producers.
- **Monotonic sequence guard**: `NextSeq` + `PublishSeq` prevent delayed background ticks from overwriting newer completion snapshots.
- **Automatic teardown on early exit**: If the user quits (`q` / `Ctrl+C`) while `workFn` is still running, `RunLive` cancels `workCtx`, waits for `workFn` to exit, and returns `tui.ErrCancelled`.
- **Interactive after completion**: When `workFn` finishes first, `RunLive` (or `RunLiveWithResult`, which also reports `PrintedToStdout` even on early `p` exit alongside `tui.ErrCancelled`) closes the publisher, drains the final snapshot, and keeps the completed view interactive until the user exits (`q` or `p`).
- **Standalone CLI counterpart**: End users exploring an evolving file on disk can use `kvx state.json -i --watch 2s`, which reuses `tui.RunLive` and `tui.LivePublisher` internally.

Run the live streaming example:

~~~bash
# Interactive streaming DAG rollout
go run ./examples/live

# Deterministic CI-safe snapshot of the final frame
go run ./examples/live -snapshot
~~~

## Step 6: Status Glyphs, Empty States, and Non-TTY Fallbacks

Keep human CLI output consistent across colored terminals, `--no-color`, and CI logs with `tui.StatusGlyph` and `tui.RenderEmptyState`:

| `tui.StatusKind` | Themed Glyph (`noColor: false`) | ASCII Fallback (`noColor: true`) |
|------------------|---------------------------------|----------------------------------|
| `tui.StatusOK` | Single-cell checkmark | `[ok]` |
| `tui.StatusFail` | Single-cell cross | `[fail]` |
| `tui.StatusWarn` | `!` | `[warn]` |
| `tui.StatusSkip` | Single-cell circle | `[skip]` |
| `tui.StatusInfo` | `i` | `[info]` |

Every Unicode glyph returned by `StatusGlyph(kind, false)` has terminal cell width `1` (`lipgloss.Width == 1`), avoiding double-width emoji alignment glitches in tables and lists.

Pair `StatusGlyph` with `RenderEmptyState` whenever a human-readable list or table query returns zero items (while keeping `[]` for `-o json` / `-o yaml`):

~~~go
fmt.Fprint(os.Stdout, tui.RenderEmptyState(
	"No rollouts in progress",
	"Run 'mycli deploy' to start one.",
	tui.WithEmptyStateStatus(tui.StatusSkip),
	tui.WithEmptyStateThemeName("midnight"),
	tui.WithEmptyStateNoColor(noColor),
	tui.WithEmptyStateWidth(76),
))
~~~

## Embedder Checklist

| UX Need | Recommended `kvx` API | Non-TTY / CI Strategy |
|---------|-----------------------|-----------------------|
| Adaptive CLI output | `tui.Render(root, tui.FormatAuto, opts)` | Works natively; respects `NoColor` and `Width` |
| Unclipped detail view | `tui.RenderCard(node, opts)` or `FormatCard` | Works natively with optional `Borderless: true` |
| Interactive explorer | `tui.Run(root, cfg)` | Catch `tui.ErrNonInteractive` -> `tui.Render(..., FormatAuto, ...)` |
| Multi-field interactive form | `tui.RunForm(initial, schemaJSON, cfg)` | Catch `tui.ErrNonInteractive` -> require CLI flags |
| Quick inline prompt | `tui.SelectOne` / `PromptText` / `PromptSecret` / `Confirm` | Catch `tui.ErrNonInteractive`; test with `tui.WithPromptIO` |
| Live background progress view | `tui.RunLive(ctx, root, cfg, workFn)` + `*tui.LivePublisher` | Check TTY before starting side-effecting work (single execution -> static `FormatAuto`), or catch `tui.ErrNonInteractive` for read-only/idempotent streams; handle `tui.ErrCancelled` |
| Empty collection / status line | `tui.RenderEmptyState` + `tui.StatusGlyph` | Pass `noColor` for pure-ASCII `[ok]` / `[warn]` / `[fail]` output |
| TUI regression tests | `tui.RenderSnapshot(root, cfg)` + `cfg.StartKeys` | Pure string output; run serially (no `t.Parallel()`) because `Config.Apply` updates package-level UI theme/menu state |

## Next Steps

- Inspect [`examples/prompts/main.go`](../../examples/prompts/main.go) and [`examples/live/main.go`](../../examples/live/main.go) for copy-pasteable starting points.
- Browse the [Schema-Driven Views](../schema-views/) tutorial for full `x-kvx-list`, `x-kvx-detail`, `x-kvx-graph`, `x-kvx-plan`, `x-kvx-status`, and `x-kvx-form` schemas.
- See [Library Usage](../../library-usage/) and [Embedding the TUI](../../embedding/) for the complete API quick reference.
