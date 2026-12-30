---
title: "Interactive Mode"
weight: 2
---

# Interactive Mode

The interactive TUI (`-i` / `--interactive`) provides keyboard-driven tree navigation, instant prefix filtering, deep search, live CEL evaluation with a categorized Function Palette, clipboard copy actions, and in-place decoding of serialized strings.

## Launching the TUI

```bash
# Open a file in the interactive TUI
kvx examples/data/demo_services.json -i

# Attach a JSON Schema for Card-List and Detail views
kvx examples/data/demo_services.json --schema examples/data/demo_services_schema.json -i

# Pipe command output into the TUI
kubectl get pods -o json | kvx -i

# Override detected terminal dimensions
kvx examples/data/demo_services.json -i --width 110 --height 32
```

## Panel Layout

The TUI adapts dynamically to terminal resizes without leaving blank rows below the footer:

- **Data panel**: Displays the active `KEY`/`VALUE` table, schema Card-List, Sectioned Detail screen, or decoded scalar view. The bottom border shows the current `_`-rooted CEL path on the left and the node type plus `selection/total` count (such as `map: 1/8` or `list: 2/5`) on the right.
- **Function Palette overlay**: Opens above the data panel when you press `Ctrl+Space` inside Expression mode, grouping all CEL functions and methods by category.
- **Input panel**: Single-line bordered input bar titled `Expression` or `Search`. Hidden until `/` or `:` activates it.
- **Status / Info row**: Single-line feedback row showing copy confirmations, `decoded` indicators, CEL type/function hints, or evaluation errors.
- **Footer**: Persistent bottom shortcut bar listing context-aware keys for your active `--keymap`.
- **Help modal**: Toggled open and closed with `?` or `F1` (Vim) or `F1` (Emacs/Function); `Esc` (`Ctrl+G` in Emacs) also dismisses it.

## Keybindings Across Modes

`kvx` defaults to `vim` keybindings and also supports `emacs` and `function` keymaps via `--keymap vim|emacs|function`, `KVX_KEY_MODE`, or `ui.features.key_mode` in `config.yaml`:

| Action | Vim (`default`) | Emacs (`--keymap emacs`) | Function (`--keymap function`) |
|--------|-----------------|--------------------------|--------------------------------|
| Move down / up | `j` / `k` or `Down` / `Up` | `Ctrl+N` / `Ctrl+P` or `Down` / `Up` | `Down` / `Up` |
| Drill in / open or decode scalar | `l`, `Enter`, or `Right` | `Ctrl+F`, `Enter`, or `Right` | `Enter` or `Right` |
| Ascend to parent | `h` or `Left` | `Ctrl+B` or `Left` | `Left` |
| Jump to top / bottom | `gg` / `G` (`Home` / `End`) | `Alt+<` / `Alt+>` (`Home` / `End`) | `Home` / `End` |
| Scroll scalar / focused split pane | `j` / `k`, `PgUp` / `PgDn`, `Ctrl+d` / `Ctrl+u`, `g` / `G` | `Ctrl+N` / `Ctrl+P`, `PgUp` / `PgDn`, `Alt+<` / `Alt+>` | `Up` / `Down`, `PgUp` / `PgDn`, `Home` / `End` |
| Toggle help overlay (open/close) | `?` or `F1` | `F1` | `F1` |
| Toggle schema view vs raw table | `v` | `Alt+v` | `F2` |
| Toggle master-detail split preview | `s` | `Alt+s` | `F7` |
| Switch left/right split pane focus | `Tab` / `Shift+Tab` | `Tab` / `Shift+Tab` | `Tab` / `Shift+Tab` |
| Deep search (`keys` + `values`) | `/` (`n` / `N` next/prev) | `Ctrl+S` (`Ctrl+R` prev) | `F3` |
| Substring filter (map, array, schema) | `f` | `Ctrl+L` | `F4` |
| Copy current path or expression | `y` | `Alt+w` | `F5` |
| Copy current value (scalar or JSON) | `Y` | `Alt+W` | *(unbound; set via `ui.menu.copy_value`)* |
| Open CEL Expression mode | `:` | `Alt+x` | `F6` |
| Open CEL Function Palette (in expr) | `Ctrl+Space` | `Ctrl+Space` | `Ctrl+Space` |
| Close active input / popup / search | `Esc` | `Esc` or `Ctrl+G` | `Esc` |
| Output current view to stdout & exit | `p` | `Alt+p` | `F11` |
| Quit `kvx` silently | `q` or `Ctrl+C` | `Ctrl+Q` or `Ctrl+C` | `F10` or `Ctrl+C` |

## Copying Paths (`y`) vs Copying Values (`Y`)

`kvx` provides two context-aware clipboard actions:

- **`y` (`Alt+w` / `F5`)**: In table view, always copies the `_`-rooted CEL path of the **currently highlighted row** right from frame 1 without requiring a cursor move first (for example `Copied: _[1].config` or `Copied: _.metadata["bad-key"]`). While `:` Expression input is focused, pressing `F5` copies the typed expression string itself (typing `y` or `Y` inside the focused input inserts literal characters into the expression).
- **`Y` (`Shift+y` / `Alt+W`; unbound by default in `function` mode)**: Copies the **value** at the highlighted cursor position:
  - **Scalars** (`string`, `int`, `float`, `bool`, `nil`) copy as raw unquoted text (`Copied value: auth-issuer`).
  - **Maps and arrays** copy as pretty-printed, 2-space indented JSON (`Copied value (JSON, 148 bytes)`), ready to paste into an editor, fixture, or HTTP request.
  - **Evaluating & copying CEL results**: Press `Enter` inside `:` Expression mode to evaluate a navigable result, press `Esc` to focus the result table, and press `Y` (`Alt+W`) to copy it (or bind `ui.menu.copy_value.keys.function`, such as `f7`, to copy evaluated expression values directly while focused).

## Substring Filtering (`f`) & Type-Ahead Row Filtering

Press `f` (`Ctrl+L` in Emacs, `F4` in Function) to filter the current map (by key), array (by display key or value while preserving original `[i]` indices), or schema view in real time using case-insensitive **substring** matching:

- Press `Backspace` to edit the filter query and `Esc` (`Ctrl+G` in Emacs) to clear it.
- Drilling into a child node or ascending to a parent automatically resets the filter.
- When the input bar is closed in table view, typing printable characters (`a` through `z`, digits, or spaces) directly filters the current node's rows by key prefix (case-insensitive) without entering `f` mode.

## Deep Search (`/`)

Press `/` to search recursively across all nested keys and scalar values from the current node downward:

1. The current table stays visible while you type; press `Enter` to commit the deep search (up to `ui.performance.search_result_limit`, default `500`).
2. Results preserve each match's key/relative path in the `KEY` column. Use `Up` / `Down` or `n` / `N` to move through matching paths.
3. Press `Right` to drill into a match while preserving your search session (then press `n` / `N` to jump to the next/previous match), or press `Enter` to jump into the matched node and close search.
4. Press `Esc` to cancel search and return to your starting node.

## Inspecting Long Scalars & Decoding Serialized Strings (`Enter`)

Press `Enter` (or `l` / `Right`) on any string row to open the full-screen scrollable scalar view (`j` / `k`, `Up` / `Down`, `PgUp` / `PgDn`, `Ctrl+d` / `Ctrl+u`, `g` / `G`, `Home` / `End` to scroll; `h` / `Left` to return).

Many real-world payloads embed JSON, YAML, TOML, NDJSON, or `Bearer` JWT strings inside scalar fields (such as Kubernetes annotations, Terraform state blobs, or audit event payloads). Pressing `Enter` (or `l` / `Right`) inside a scalar view whose content parses into structured data decodes it in place (`decoded` status badge) so you can navigate its inner fields like any other map or list. Press `h` (`Left`) to ascend back to the parent object. See [Formats, JWTs & Decoding](../formats-and-decoding/) for details.

## Toggling Schema Views (`v`)

When launched with `--schema` containing `x-kvx-list` or `x-kvx-detail` extensions, `kvx` renders arrays as rich Card Lists and objects as Sectioned Detail views. Press `v` (`Alt+v` in Emacs, `F2` in Function mode) on either a Card-List or a Detail screen to switch between the schema-driven view and the underlying raw `KEY`/`VALUE` table:

- **Context-aware footer**: The `v view` shortcut only appears when the current node has a matching schema view (list, detail, graph, plan, or diff); drilling into a deeper nested field where no schema view applies hides `v view` automatically.
- **Drillable `x-kvx-detail` cards & copy integration**: Inside a Sectioned Detail view (`x-kvx-detail`), composite fields in `table` sections, expanded nested-map child rows, object rows in inline tables, and nested nodes in `layout: "schema"` property trees can be stepped with `j` / `k` (`Up` / `Down`) and drilled into with `Enter` / `l` / `Right` (keeping breadcrumbs visible in the panel border; `Esc` / `h` / `Left` / `Backspace` pops back). `y` (`Alt+w` / `F5`) and `Y` (`Alt+W`) work directly inside `x-kvx-detail` to copy the selected target's path or value (falling back to the current detail object when no target is selected). On Card-List (`x-kvx-list`) and other non-detail custom schema views, `y` and `Y` copy hints stay hidden until you press `v` to switch into the raw table.

{{< svg-card src="images/tui/schema-card-list.svg" alt="kvx schema card-list view in interactive TUI" >}}Card-List view rendered from `x-kvx-list`; press `Enter` for Detail view or `v` for the raw table.{{< /svg-card >}}

## Master-Detail Split Preview (`s` / `Alt+s` / `F7`)

When browsing lists or tables on wide terminals, the **Master-Detail Split Pane** eliminates single-pane ping-pong by keeping your navigable list on the left (`~40%` width) while updating the highlighted item's `x-kvx-detail` view, columnar sub-table, or decoded scalar preview instantaneously on the right (`~60%` width):

- **Responsive auto-activation**: In `"auto"` mode (default), `x-kvx-list` and object-array table nodes split automatically at `>= 110` columns and collapse cleanly back to single-pane when resized below `90` columns.
- **Manual toggle**: Press `s` in Vim mode (`Alt+s` in Emacs, `F7` in Function mode) on any array or map node (`>= 90` columns) to toggle the split preview pane on or off.
- **Focus & vertical scrolling**: Press `Tab` / `Shift+Tab` (while search and expression inputs are closed) to move focus into the right preview pane, scroll with `j` / `k` / `Up` / `Down` / `PgUp` / `PgDn` / `g` / `G`, and press `Esc`, `h`, or `Tab` to return focus to the left list before popping navigation history.

## Interactive Schema Forms and Multi-Select Pickers

When launched with a JSON Schema or display schema containing `x-kvx-form` (either as a standalone form or attached to `x-kvx-list`, `x-kvx-detail`, or `x-kvx-graph` items via `r` / `Ctrl+s` in Vim, `Alt+r` / `Ctrl+s` in Emacs, or `F9` in Function mode), `kvx` renders an interactive form with live validation and a POSIX shell-safe command preview:

- **Multi-select checkbox picker (`type: "array"` with `items.enum`)**:
  - **Inline summary**: Displays currently selected items and count inline, such as `[parameters, actions] (2 selected)` or `(none)` when empty. Sensitive array fields (`writeOnly: true` or `format: "password"`) mask values on screen as `[********] (2 selected)` and in command previews as `'********'`.
  - **Checkbox popup (`[x]` / `[ ]`)**: Press `Enter` or `Space` on the field to open the multi-select popup. Move through options with `Up` / `Down` or `Ctrl+P` / `Ctrl+N` (plus `k` / `j` in Vim mode when 5 or fewer options are shown), toggle checkboxes with `Space`, `Tab`, or `Ctrl+Space`, press `Enter` to confirm, or press `Esc` (`Ctrl+G` in Emacs) to cancel and restore the pre-popup selection. Pressing `Ctrl+U` on the inline field clears all selected items.
  - **Type-to-filter (`> 5` options)**: When `items.enum` has more than 5 choices, the popup includes an active filter input. Type to narrow options, press `Space` (or `Tab` / `Ctrl+Space` when filtering option labels that contain spaces) to toggle highlighted checkboxes, and press `Ctrl+U` to clear the filter text.
  - **Constraints and typed output**: Pre-selects `default` array items, validates `required`, `minItems`, `maxItems`, and `uniqueItems`, preserves typed slices (`[]string`, `[]int`, `[]float64`, `[]bool`) in `FormResult.Values`, and formats comma-joined flags (`--features parameters,actions`), `key=value` pairs, or JSON arrays in the live command builder.
- **Structured arrays (`type: "array"` with `items.type` `"object"`/`"array"` or structured defaults)**: Accept and validate JSON array input (`(JSON array)` hint), show a concise placeholder summary when defaults are long, and emit compact JSON in CLI command previews.
- **Scalar free-form arrays (`type: "array"` without `items.enum`)**: Retain the single-line comma-separated text input widget (`item1, item2`) with `minItems`, `maxItems`, and `uniqueItems` validation.

## Live File Watching (`--watch`)

Pass `--watch <duration>` alongside `-i` and a file path to poll the file on disk and stream refreshed snapshots into the running TUI without losing your current navigation path, cursor position, or active filter:

```bash
# Reload state.json every 2 seconds while exploring interactively
kvx state.json -i --watch 2s

# Combine with --where or --expression to track filtered views
kvx events.json -i --watch 500ms -w '_.status != "ok"'
```

- Requires `-i` and a regular file argument (stdin, named pipes/FIFOs, `--snapshot`, `--config`, and `x-kvx-form` schemas are rejected). The minimum supported poll interval is `50ms`.
- Unchanged files skip redundant reloads; transient partial writes, truncations, or temporary missing-file windows during atomic replacement keep the last valid snapshot visible until the next valid reload.
- Press `q` (`Ctrl+Q` in Emacs, `F10` in Function, or `Ctrl+C`) to exit silently without dumping stdout, or `p` (`Alt+p` / `F11`) to output the current (refreshed) view to stdout and exit cleanly.

## Scripted Snapshots (`--snapshot` and `--press`)

Combine `--snapshot` with `--press` to drive reproducible multi-step TUI interactions in scripts, tests, and documentation pipelines:

```bash
# Open Expression mode, launch the Ctrl+Space Function Palette, and switch to list functions
kvx examples/data/demo_services.json \
  --snapshot --width 94 --height 26 \
  --press ":<C-u>_<C-Space><Tab><Tab><Down><Down><Down><Down>"

# Drill into item 1 and decode its Bearer JWT field
kvx examples/data/demo_services.json \
  --snapshot --width 92 --height 20 \
  --press "jl<Enter><Enter>j"
```

Supported angle-bracket key tokens in `--press`:
`<Enter>`, `<Esc>`, `<Tab>`, `<S-Tab>`, `<Space>`, `<BS>`, `<Left>`, `<Right>`, `<Up>`, `<Down>`, `<PgUp>`, `<PgDn>`, `<Home>`, `<End>`, `<C-c>`, `<C-d>`, `<C-u>`, `<C-Space>`, and `<F1>` through `<F12>`. Including `<F10>` in `--press` bypasses the interactive event loop and emits non-interactive CLI output directly regardless of `--keymap`.

## Debug Event Capture

Pass `--debug` (and optional `--debug-max-events N`, default `200`) to buffer timestamped UI, key-routing, and navigation events in memory and emit them cleanly via structured logging upon exit:

```bash
kvx examples/data/demo_services.json -i --debug --debug-max-events 500
```
