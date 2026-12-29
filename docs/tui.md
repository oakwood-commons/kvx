---
title: "TUI Quick Guide"
weight: 10
---

# TUI Quick Guide

Fast lookup reference for `kvx` interactive panels, keymaps, CLI flags, scripted snapshots, and schema-driven display controls.

## Launch & Sizing

- **Interactive TUI**: `kvx <file> -i` (or pipe `stdin`: `cat data.json | kvx -i`). Add `--watch <duration>` (minimum `50ms`, e.g. `kvx state.json -i --watch 2s`) to poll a regular file and stream live updates into the running TUI.
- **One-shot TUI frame**: `kvx <file> --snapshot` renders the exact TUI layout once and exits. Combine with `--press "<keys>"` for deterministic UI automation.
- **Dimensions**: `--width N` and `--height N` override auto-detected terminal dimensions across TUI, `--snapshot`, and bordered CLI tables.
- **Schema views**: `--schema <file.json>` enables standard JSON Schema column hints plus `x-kvx-list`, `x-kvx-detail` (including `layout: "schema"` property trees), `x-kvx-graph`, `x-kvx-plan`, `x-kvx-status`, and `x-kvx-form` views (standalone forms run directly via `kvx --schema <form.json> -i` without an input file).

## Panels

- **Data panel**: Displays the current table, Card-List (`x-kvx-list`), Sectioned Detail (`x-kvx-detail`), Phased DAG (`x-kvx-graph`), Phased Execution Plan (`x-kvx-plan`), Status screen (`x-kvx-status`), Form (`x-kvx-form`), or decoded scalar tree. Bottom border shows the `_`-rooted CEL path on the left and `type: selection/total` on the right.
- **Function Palette (`Ctrl+Space`)**: Categorized overlay inside Expression mode showing signatures, descriptions, type-to-filter search, and live CEL examples.
- **Input panel**: Single-line bordered input (`Expression` or `Search`), shown only while active.
- **Info / Status row**: Displays copy confirmations, `decoded` badges, CEL completion hints, and evaluation errors.
- **Footer**: Context-aware shortcut bar at the bottom of the screen.
- **Help modal**: Toggled open and closed via `?` or `F1` (Vim) or `F1` (Emacs/Function); `Esc` (and `Ctrl+G` in Emacs) also closes it.

## Keybinding Reference (`vim`, `emacs`, `function`)

Select a mode via `--keymap vim|emacs|function` or `KVX_KEY_MODE` (defaults to `vim`):

| Action | Vim (`default`) | Emacs | Function |
|--------|-----------------|-------|----------|
| Move down / up | `j` / `k`, `Down` / `Up` | `Ctrl+N` / `Ctrl+P`, `Down` / `Up` | `Down` / `Up` |
| Drill into child / open or decode scalar | `l`, `Enter`, `Right` | `Ctrl+F`, `Enter`, `Right` | `Enter`, `Right` |
| Ascend to parent | `h`, `Left` | `Ctrl+B`, `Left` | `Left` |
| Top / bottom row | `gg` / `G`, `Home` / `End` | `Alt+<` / `Alt+>`, `Home` / `End` | `Home` / `End` |
| Scroll scalar / focused split pane | `j` / `k`, `PgUp` / `PgDn`, `Ctrl+d` / `Ctrl+u`, `g` / `G` | `Ctrl+N` / `Ctrl+P`, `PgUp` / `PgDn`, `Alt+<` / `Alt+>` | `Up` / `Down`, `PgUp` / `PgDn`, `Home` / `End` |
| Toggle help modal (open/close) | `?`, `F1` | `F1` | `F1` |
| Toggle schema view vs raw table | `v` | `Alt+v` | `F2` |
| Toggle master-detail split preview | `s` | `Alt+s` | `F7` |
| Switch left/right split pane focus | `Tab` / `Shift+Tab` | `Tab` / `Shift+Tab` | `Tab` / `Shift+Tab` |
| Deep search (`keys` + `values`) | `/` (`n` / `N` next/prev) | `Ctrl+S` (`Ctrl+R` prev) | `F3` |
| Substring filter (map, array, schema) | `f` | `Ctrl+L` | `F4` |
| Fold / expand schema subtrees | `Space` *(in schema detail)* | `Space` *(in schema detail)* | `Space` *(in schema detail)* |
| Copy current path or expression | `y` | `Alt+w` | `F5` |
| Copy current value (raw or JSON) | `Y` | `Alt+W` | *(unbound; set via `ui.menu.copy_value`)* |
| Toggle CEL Expression mode | `:` | `Alt+x` | `F6` |
| Toggle CEL Function Palette | `Ctrl+Space` *(in expr mode)* | `Ctrl+Space` *(in expr mode)* | `Ctrl+Space` *(in expr mode)* |
| Close input / popup / search | `Esc` | `Esc`, `Ctrl+G` | `Esc` |
| Output current view to stdout & exit | `p` | `Alt+p` | `F11` |
| Quit silently (no stdout dump) | `q`, `Ctrl+C` | `Ctrl+Q`, `Ctrl+C` | `F10`, `Ctrl+C` |

## Modes & Workflows

### Substring Filter (`f`) & Type-Ahead Filtering
- Press `f` (`Ctrl+L` in Emacs, `F4` in Function) to filter the current map (by key), array (by display key or value while preserving original indices), or schema view in real time using case-insensitive **substring** matching; `Backspace` edits, `Esc` (`Ctrl+G` in Emacs) clears, and drilling or ascending resets the filter automatically.
- When the input bar is hidden in table view, typing printable characters filters rows directly by key prefix (case-insensitive) without entering `f` mode.

### Deep Search (`/`)
- Keeps the current table visible while you type, then searches nested keys and values recursively from the current node when you press `Enter`.
- Results display each match's key/relative path in `KEY`. Use `Up` / `Down` or `n` / `N` (`Ctrl+R` in Emacs) to move through matches; `Right` drills into a result while preserving search context so `n` / `N` jump directly between matches; `Enter` jumps into the matched node and closes search; `Left` backs up to the search results; `Esc` (`Ctrl+G` in Emacs) restores the prior node.

### Quit (`q`) vs Output-and-Exit (`p`)
- `q` (`Ctrl+Q` in Emacs, `F10` in Function, or `Ctrl+C`) exits silently with zero stdout output.
- `p` (`Alt+p` in Emacs, `F11` in Function) writes the current view (including an unclipped `x-kvx-detail` card when viewing a schema detail card or focused detail split pane, or the actively filtered map or array collection when a filter is active outside search/expression mode) to stdout and exits cleanly.

### CEL Expression Mode (`:`) & Function Palette (`Ctrl+Space`)
- Prefills the current `_`-rooted path (`dotted.path` shorthand also works interactively).
- `Tab` / `Shift+Tab` cycle keys and array indices; `Up` / `Down` cycle type-compatible CEL functions; `Right` accepts dimmed ghost completion.
- `Ctrl+Space` opens the categorized Function Palette (`Tab` switches categories, typing filters across all categories, `Enter` inserts the selected function or method).
- `Enter` evaluates live in the Data panel; `F5` copies the expression string while focused; `Esc` closes the input bar so `y` / `Y` act on the resulting table (falling back to the prior path if the result is non-navigable).

### Scalar Inspection & Serialized Decoding (`Enter` and `--auto-decode`)
- Pressing `Enter` or `l` on any string row opens a full-screen, line-wrapped scalar viewer with vertical scrolling (`j` / `k`, `Up` / `Down`, `PgUp` / `PgDn`, `Ctrl+d` / `Ctrl+u`, `g` / `G`, `Home` / `End`).
- Pressing `Enter` or `l` on a string leaf containing JSON, YAML, TOML, NDJSON, or a `Bearer` JWT decodes it in place (`decoded` status badge) so you can navigate its inner structure.
- On the CLI or at startup, `--auto-decode lazy` decodes target scalar results on navigation, and `--auto-decode eager` recursively decodes all string leaves (up to depth 20) before `--where` and `--expression` run.

### Master-Detail Split Preview (`s` and `Tab`)
- On wide terminals (`>= 110` columns), `x-kvx-list`, `x-kvx-graph`, `x-kvx-plan`, and object-array table nodes automatically split the data panel into a navigable left pane (`~40%`) and a live right detail/preview pane (`~60%`), collapsing back to single-pane below `90` columns. In `x-kvx-plan` mode, the right pane previews full materialized action inputs for the selected stage/action.
- Press `s` (`Alt+s` in Emacs, `F7` in Function mode) on any array, graph, plan, or map node (`>= 90` columns) to toggle the live right-hand preview manually, or configure `ui.split_preview` (`auto` | `always` | `off`), `x-kvx-list.splitPreview`, `x-kvx-graph.splitPreview`, and `x-kvx-plan.splitPreview`.
- Press `Tab` / `Shift+Tab` (when the input bar is closed) to focus the right preview pane and scroll vertically with `j` / `k` / `PgUp` / `PgDn` / `g` / `G`; press `Esc`, `h`, or `Tab` to return focus to the left list.

## CLI Flag Summary

| Flag | Description |
|------|-------------|
| `-i, --interactive` | Launch the interactive TUI |
| `--watch <duration>` | Poll the input file at this interval and stream live updates into the interactive TUI (requires `-i` and a file argument; minimum `50ms`, e.g. `2s`) |
| `-o, --output <fmt>` | Output mode: `auto` (default), `table`, `card`, `list`, `tree`, `mermaid`, `graph`, `plan`, `yaml`, `json`, `toml`, `csv`, `raw` |
| `-w, --where <cel>` | Per-item boolean CEL filter for list data and wrapped `x-kvx-plan` actions (`_` = current item) |
| `-e, --expression <cel>` | Evaluate CEL expression against root `_` |
| `--auto-decode <mode>` | Decode serialized string leaves: `lazy`, `eager`, or `disabled` (default manual via `Enter`) |
| `--schema <path>` | JSON Schema file for column hints and `x-kvx-*` TUI views (`x-kvx-list`, `x-kvx-detail`, `x-kvx-graph`, `x-kvx-plan`, `x-kvx-status`, `x-kvx-form`) |
| `--config-file <path>` | Load configuration from a custom YAML file instead of `~/.config/kvx/config.yaml` |
| `--column-order <keys>` | Comma-separated preferred key/column order |
| `--array-style <style>` | Array index format: `none` (default), `index`, `numbered`, `bullet` |
| `--search <query>` | Case-insensitive deep search across keys and values |
| `--sort <order>` | Map key order: `ascending`, `descending`, `none` |
| `--limit N`, `--offset N`, `--tail N` | Slice records after `--where` and `--expression` (`--tail` is mutually exclusive with `--limit`) |
| `--theme <name>` | Theme preset (`midnight`, `dark`, `warm`, `cool`, or custom config theme); `--no-color` disables ANSI color codes while preserving borders and layout |
| `--keymap <mode>` | Keybinding preset: `vim` (default), `emacs`, `function` (also configurable via `KVX_KEY_MODE`) |
| `--snapshot` | Render one TUI frame and exit; pair with `--press "<keys>"`, `--width`, and `--height` |
| `--tree-depth N`, `--tree-no-values`, `--tree-expand-arrays`, `--tree-max-string N` | Customize `-o tree` output |
| `--mermaid-direction <dir>` | Set `-o mermaid` flow direction: `TD` (default), `LR`, `BT`, `RL` |
| `--debug`, `--debug-max-events N` | Buffer and emit structured debug events on exit |

### `kvx diff <left> <right>` Flags

| Flag | Description |
|------|-------------|
| `--array-key <field>` | Match array-of-object elements by scalar field identity (e.g. `name` -> `items[name=auth].timeout`) |
| `--path-array-key <path=field>` | Override the identity field for a specific path or glob (repeatable) |
| `--auto-decode <mode>` | Decode nested JSON, YAML, TOML, NDJSON, and `Bearer` JWT strings before diffing (`eager`, `lazy`, `disabled`) |
| `--ignore-path <glob>` | Skip paths matching glob patterns (`*`, `**`, `?`, `[*]`; repeatable) |
| `--include-unchanged` | Include unchanged leaves (`ChangeUnchanged`) in the diff report |
| `--exit-code` | Exit `1` when changes exist (`Added + Modified + Removed > 0`), `0` when identical, `2` on error |
| `-i` / `--snapshot` / `--press` | Launch or snapshot the side-by-side `Before \| After` diff TUI (`c` / `Alt+c` / `F8` cycles change kinds) |

## Smart Auto Output (`tui.FormatAuto` & `tui.RenderTable`)

When embedding `tui.Render(node, tui.FormatAuto, opts)` or `tui.RenderTable(node, opts)` in Go host CLIs (and in `kvx diff` expression output), `kvx` adapts static output to the data shape, optional schema, and terminal width:

- **Scalars & scalar slices**: Strings, numbers, booleans, `nil`, `fmt.Stringer` values, and slices/arrays of scalars emit bare plain text in `FormatAuto` (one line per value; empty string for empty slices) with no borders or `(value)` headers. Explicit `tui.FormatTable` retains `RenderTable` framing.
- **Schema views**: Collections matching `x-kvx-plan` render as phased execution plans (`FormatPlan`), collections matching `x-kvx-graph` render as phased DAGs (`FormatGraph`), and single objects with `x-kvx-detail` render as unclipped cards (`FormatCard`).
- **Nested maps -> tree**: String-keyed maps (without `x-kvx-detail`, `x-kvx-graph`, or `x-kvx-plan`) whose non-hidden values include child string-keyed maps or non-empty slices of maps automatically render via `FormatTree`. Setting `OmitEmpty: true` on `TableOptions`, `TreeOptions`, or `ListOptions` suppresses empty (`""`, `nil`, `[]`, `{}`) entries while preserving `false` and `0`. Flat scalar maps remain compact 2-column `KEY | VALUE` tables.
- **Header normalization & priority column elision**: Columnar tables in `FormatAuto` humanize unhinted property headers to Title Case (`HeaderCaseTitle`; configurable on `TableOptions.HeaderCase` as `raw`, `title`, `upper`, or `lower`, with `RenderTable` defaulting to `raw`). In `ColumnarModeAuto` when priority hints are present and a table exceeds terminal width, `RenderTable` progressively drops the lowest-`Priority` optional columns (keeping at least 2 visible columns and never dropping `SelectColumns`, `RequiredColumns`, or schema-required fields) before falling back.
- **Narrow-terminal fallback**: When fewer than 2 columns fit readably, `RenderTable` renders compact `x-kvx-list` items (`titleField`, `badgeFields`, `subtitleField`, `secondaryFields`) if `Schema.List` is configured; otherwise it falls back to `RenderList` preserving `ColumnOrder` and `RequiredColumns` while omitting empty (`""`, `nil`, `[]`, `{}`) optional fields.

## Schema-Driven Column Hints & Extensions

`--schema` derives table `ColumnHint` settings from standard JSON Schema keywords (`title`, `maxLength`, `enum`, `format`, `type`, `deprecated`, `required`, plus automatic `Flex` sizing for unconstrained columns) and activates rich TUI views when `x-kvx-*` vendor extensions are present:

```json
{
  "type": "array",
  "x-kvx-collectionTitle": "Providers",
  "x-kvx-list": {
    "titleField": "name",
    "subtitleField": "description",
    "badgeFields": ["category", "version"]
  },
  "items": {
    "type": "object",
    "required": ["name", "version"],
    "properties": {
      "name": { "title": "Name", "type": "string", "maxLength": 20 },
      "version": { "title": "Version", "type": "string", "maxLength": 12 },
      "description": { "title": "Description", "type": "string" },
      "legacy_field": { "deprecated": true }
    }
  }
}
```

See the [Schema-Driven Views tutorial](/docs/tutorials/schema-views/) and [Library Usage](/docs/library-usage/#column-display-hints--json-schema-parseschemawithdisplay) for full examples covering `x-kvx-list`, `x-kvx-detail`, `x-kvx-graph`, `x-kvx-plan`, `x-kvx-status`, and `x-kvx-form`.

### Schema Property-Tree Layout (`layout: "schema"` & `tui.RenderSchemaDoc`)

Use `layout: "schema"` inside an `x-kvx-detail` section (or call `tui.RenderSchemaDoc(schemaOrFields, tui.SchemaDocOptions{Width: 80})` directly) to render width-wrapped, `NoColor`-safe recursive type documentation without custom ANSI formatting:

- **Accepted inputs**: Standard JSON Schema objects (`properties`, `required`, `items`, `additionalProperties`, `allOf`/`anyOf`/`oneOf`, and `$defs`/`definitions` with cyclic `$ref` and max-depth guards) or pre-normalized field slices/maps (`name`, `type`, `required`, `description`, `default`, `enum`, `validation`, `example`, `fields`/`children`).
- **Rendered structure**: Each property renders a `name <type> *` header (`*` when required), wrapped description (supporting inline code spans), dim `Default:`, `Enum:`, `Validation:`, and `Example:` metadata lines, and indented nested object/array children. Order top-level properties explicitly via `section.columnOrder` or `SchemaDocOptions.FieldOrder`.
- **Programmatic options (`tui.SchemaDocOptions`)**: Configure `Width`, `NoColor`, `Title`, `MaxDepth` (default `12`), `FieldOrder`, `Theme`, `Filter`, and `Collapsed`.
- **Interactive mode (`-i`)**: Supports `j`/`k` (`Up`/`Down`) target stepping with `Enter`/`l`/`Right` drill-in (and `Esc`/`h`/`Left`/`Backspace` back-navigation with breadcrumbs in the panel border), `y`/`Y` (`Alt+w`/`Alt+W`) path and value copy, `/` deep search, `f` real-time property filtering (intersected with `/` when both are active), `v` raw-table toggle, and `Space` to collapse or expand nested object/array subtrees.

```json
{
  "type": "object",
  "x-kvx-detail": {
    "titleField": "name",
    "sections": [
      { "fields": ["version", "category"], "layout": "inline" },
      { "title": "Input Schema", "fields": ["inputSchema"], "layout": "schema" }
    ]
  }
}
```

### Phased Execution Plan View (`x-kvx-plan` & `tui.RenderPlan`)

Use `x-kvx-plan` (`PlanDisplayConfig`) with `-o plan`, `-o auto`, `tui.FormatPlan`, or `tui.RenderPlan(node, tui.PlanOptions{Width: 100})` to render dry-run / `WhatIf` execution plans:

- **Rendered structure**: Groups actions into phases (`Phase 1`, `Phase 2`, ... from explicit `phases`/`phasesField`, per-action `phaseField`, or topological `dependsOn` waves), displaying semantic badges (`[run]`, `[skip]`, `[create]`, `[update]`, `[delete]`, `[noop]`), wrapped `whatIf`/summary descriptions, dim metadata (`when`, `dependsOn`, `deferred`, `fingerprint`), optional materialized `inputs` subtrees (`showInputs`, `maxInputLines`), recursive child actions, and a styled trailing `Warnings` section.
- **Upstream secret sanitization**: Like `x-kvx-graph`, plan views render the document as supplied; callers should sanitize sensitive input values upstream before passing data to `kvx` (for example via `tui.RedactFormSecrets`).
- **Interactive mode (`-i`)**: Navigate actions and stages (`j`/`k` or `Up`/`Down` across actions, `h`/`l` or `Left`/`Right` across phases, `Enter` to drill into an action), search with `/`, filter interactively with `f` (or type-ahead) and on the CLI with `-w <cel>` (works on both action arrays and wrapped plan objects), toggle raw view with `v`, and inspect full materialized action inputs in the right split-preview pane (`Tab` to focus and scroll).

```json
{
  "type": "object",
  "x-kvx-collectionTitle": "Deployment Dry-Run Plan",
  "x-kvx-plan": {
    "actionsField": "actions",
    "statusField": "status",
    "summaryField": "whatIf",
    "warningsField": "warnings",
    "splitPreview": "auto",
    "splitRatio": 0.45
  }
}
```

