# kvx

[![Documentation](https://img.shields.io/badge/docs-kvx.oakwood--commons.org-00e9f2?labelColor=071e3d)](https://kvx.oakwood-commons.org/)
[![Go Reference](https://pkg.go.dev/badge/github.com/oakwood-commons/kvx.svg)](https://pkg.go.dev/github.com/oakwood-commons/kvx)
[![Go Report Card](https://goreportcard.com/badge/github.com/oakwood-commons/kvx)](https://goreportcard.com/report/github.com/oakwood-commons/kvx)
[![CI](https://github.com/oakwood-commons/kvx/actions/workflows/ci.yaml/badge.svg)](https://github.com/oakwood-commons/kvx/actions/workflows/ci.yaml)
[![codecov](https://codecov.io/gh/oakwood-commons/kvx/graph/badge.svg)](https://codecov.io/gh/oakwood-commons/kvx)
[![Release](https://img.shields.io/github/v/release/oakwood-commons/kvx)](https://github.com/oakwood-commons/kvx/releases)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)

Interactive terminal UI, schema-driven explorer, and [CEL](https://cel.dev/) query engine for JSON, YAML, TOML, NDJSON, CSV, and JWT data. Use `kvx` as a standalone CLI or embed `pkg/tui` and `pkg/core` directly in your own Go applications.

<p align="center">
  <img src="static/images/demo.gif" alt="kvx interactive TUI demo" width="820">
</p>

> **Pre-1.0 Notice**: `kvx` is under active development. Minor releases may refine CLI flags or Go library interfaces; breaking changes are called out in [Release Notes](https://github.com/oakwood-commons/kvx/releases). Questions or ideas? Start a [Discussion](https://github.com/oakwood-commons/kvx/discussions).

## Highlights

- **Interactive TUI (`-i` & `--watch`)**: Navigate deeply nested trees (`j`/`k`/`l`/`h`), stream live file updates with `--watch <duration>`, browse side-by-side Master-Detail Split Previews (`s` / `Alt+s` / `F7` + `Tab` pane focus), filter maps/arrays by substring (`f`), run deep recursive searches (`/` with `n`/`N`), scroll full-screen scalars (`Enter`), copy highlighted CEL paths immediately with `y` (`Alt+w` / `F5`) or values with `Y` (`Alt+W`), toggle help (`?`), and choose silent quit (`q`) vs output-current-view-and-exit (`p`).
- **Schema-Driven Views (`--schema`)**: Render arrays and objects as scrollable Card Lists (`x-kvx-list`), drillable Sectioned Detail views (`x-kvx-detail` with breadcrumbs, `y`/`Y` copy, `layout: "schema"` property trees, newline-preserving paragraphs, typed-slice pill badges, and automatic side-by-side split preview on wide `>= 110`-column terminals), Phased DAG Graph views (`x-kvx-graph` with topological Kahn stages, `dependsOn: dep` chips, `Enter` detail drill-in, and live `LivePublisher`/`RunLive` streaming), Phased Execution Plans (`x-kvx-plan`), Async Waiting Screens (`x-kvx-status` with hotkeys and masked inline input), or Interactive Forms & Command Builders (`x-kvx-form` with multi-select checkbox pickers, live POSIX shell-quoted command preview, masked secrets, and `tui.RunForm`), and press `v` (`Alt+v` / `F2`) on schema views to toggle the raw table.
- **JWT & Nested String Decoding**: Auto-detect 6 input formats including `Bearer` JWT tokens, press `Enter` on any serialized JSON/YAML/TOML/NDJSON/JWT string leaf to expand it in place, or pass `--auto-decode lazy|eager` on the CLI.
- **Structural Diff (`kvx diff` & `pkg/diff`)**: Compare across formats (`kvx diff a.yaml b.json`), match object arrays by identity (`--array-key name`), diff inside decoded JWT/JSON leaves (`--auto-decode eager`), gate CI pipelines with `--exit-code`, or explore side-by-side `Before | After` panes interactively (`-i`).
- **CEL Querying & Function Palette**: Filter lists per item with `-w/--where`, transform data with `-e/--expression` or `:` in the TUI, accept inline ghost completions, and browse categorized CEL functions via `Ctrl+Space`.
- **13 Output Modes & Custom Column Order**: `auto` (width-aware table/tree/card/graph/plan routing with automatic list fallback), `table`, `card`, `list`, `tree`, `mermaid`, `graph` (phased terminal DAG), `plan` (phased dry-run execution plan), `yaml`, `json`, `toml` (with automatic `[[items]]` root-slice wrapping), `csv`, and `raw`, plus `--column-order` across maps, columnar tables, and vertical lists.
- **Embeddable Go Packages**: Thread-safe headless querying and rendering (`pkg/core` + `pkg/tui`), inline non-alt-screen prompts (`SelectOne`, `PromptText`, `PromptSecret`, `Confirm`), live streaming (`LivePublisher` / `RunLive`), `StatusGlyph` / `RenderEmptyState`, full Bubble Tea v2 TUI embedding with `ErrNonInteractive` safety, and deterministic `--snapshot` testing.

## Installation

```bash
# macOS / Linux (Homebrew)
brew install oakwood-commons/tap/kvx

# Windows (winget)
winget install OakwoodCommons.kvx

# Go toolchain (Go 1.27+)
go install github.com/oakwood-commons/kvx@latest
```

Prebuilt signed archives for Linux, macOS, and Windows (`x86_64` and `arm64`) are also available on [GitHub Releases](https://github.com/oakwood-commons/kvx/releases/latest).

## Quick CLI Tour

```bash
# Auto-sized table (falls back to vertical list on narrow terminals)
kvx examples/data/demo_services.json

# Interactive TUI with schema-driven Card-List and Detail views
kvx examples/data/demo_services.json --schema examples/data/demo_services_schema.json -i

# Poll a changing file on disk and stream live updates into the interactive TUI
kvx state.json -i --watch 2s

# Filter list items with --where (-w), then project fields with --expression (-e)
kvx examples/data/demo_services.json \
  -w '_.status == "running" && _.replicas >= 3' \
  -e '_.map(s, {"service": s.name, "region": s.region})'

# Recursively decode serialized JSON and Bearer JWT strings before querying
kvx examples/data/demo_services.json \
  --auto-decode eager \
  -e '_[1].authToken.payload' \
  -o yaml

# Render ASCII trees or Mermaid flowcharts
kvx tests/sample.yaml -o tree --tree-depth 3
kvx tests/sample.yaml -o mermaid --mermaid-direction LR

# Deterministic TUI snapshot with scripted startup keys (CI-safe)
kvx examples/data/demo_services.json --snapshot --width 92 --height 22 --press "jl<Enter>"
```

## Visual TUI Walkthrough

### Schema Card-List (`x-kvx-list`) & Sectioned Detail (`x-kvx-detail`)

Attach a JSON Schema with `x-kvx-*` vendor extensions (`--schema`) to turn arrays of objects into badged Card Lists and multi-layout Detail screens (`inline`, `paragraph`, `tags`, and `table` sections). Press `v` (`Alt+v` / `F2`) at any time to switch between the schema view and the raw `KEY`/`VALUE` table.

<table>
  <tr>
    <td width="50%">
      <img src="static/images/tui/schema-card-list.svg" alt="kvx schema Card-List view">
      <p align="center"><sub>Card-List view (<code>x-kvx-list</code>)</sub></p>
    </td>
    <td width="50%">
      <img src="static/images/tui/schema-detail-view.svg" alt="kvx schema Sectioned Detail view">
      <p align="center"><sub>Sectioned Detail view (<code>x-kvx-detail</code>)</sub></p>
    </td>
  </tr>
</table>

### CEL Expression Mode & `Ctrl+Space` Function Palette

Press `:` to evaluate CEL interactively with inline ghost completions (`Right` to accept, `Tab` to cycle keys) and press `Ctrl+Space` to open the categorized Function Palette with type-to-filter search, signatures, and runnable examples:

<p align="center">
  <img src="static/images/tui/cel-function-palette.svg" alt="kvx CEL Expression Mode and Ctrl+Space Function Palette" width="780">
</p>

### JWT & Nested String Decoding + Async Status Screens

Press `Enter` on any string leaf containing serialized JSON, YAML, TOML, NDJSON, or a `Bearer` JWT to inspect its decoded structure in place, or use `x-kvx-status` to drive device-code and callback waiting screens with hotkeys and masked inline input:

<table>
  <tr>
    <td width="50%">
      <img src="static/images/tui/jwt-decoded.svg" alt="kvx decoded Bearer JWT view">
      <p align="center"><sub>Decoded <code>Bearer</code> JWT claims (<code>Enter</code>)</sub></p>
    </td>
    <td width="50%">
      <img src="static/images/tui/status-screen.svg" alt="kvx async status screen with masked input">
      <p align="center"><sub>Async Status Screen (<code>x-kvx-status</code>)</sub></p>
    </td>
  </tr>
</table>

### Built-In Theme Presets

Switch palettes with `--theme <name>` (or customize colors under `ui.themes` in `~/.config/kvx/config.yaml`; list available presets with `kvx config theme`):

<table>
  <tr>
    <td width="50%">
      <img src="static/images/tui/theme-midnight.svg" alt="midnight theme">
      <p align="center"><sub><code>midnight</code> (default)</sub></p>
    </td>
    <td width="50%">
      <img src="static/images/tui/theme-dark.svg" alt="dark theme">
      <p align="center"><sub><code>dark</code></sub></p>
    </td>
  </tr>
  <tr>
    <td width="50%">
      <img src="static/images/tui/theme-warm.svg" alt="warm theme">
      <p align="center"><sub><code>warm</code></sub></p>
    </td>
    <td width="50%">
      <img src="static/images/tui/theme-cool.svg" alt="cool theme">
      <p align="center"><sub><code>cool</code></sub></p>
    </td>
  </tr>
</table>

## Keybindings (`vim`, `emacs`, `function`)

Select your preferred keymap with `--keymap vim|emacs|function` (or `ui.features.key_mode` in `config.yaml`):

| Action | Vim (`default`) | Emacs | Function |
|--------|-----------------|-------|----------|
| Move down / up | `j` / `k` (`Down` / `Up`) | `Ctrl+N` / `Ctrl+P` | `Down` / `Up` |
| Drill in / open or decode scalar | `l`, `Enter` (`Right`) | `Ctrl+F`, `Enter` | `Enter` (`Right`) |
| Ascend to parent | `h` (`Left`) | `Ctrl+B` | `Left` |
| Top / bottom | `gg` / `G` | `Alt+<` / `Alt+>` | `Home` / `End` |
| Toggle schema view vs raw table | `v` | `Alt+v` | `F2` |
| Toggle master-detail split preview | `s` | `Alt+s` | `F7` |
| Switch left / right split pane focus | `Tab` / `Shift+Tab` | `Tab` / `Shift+Tab` | `Tab` / `Shift+Tab` |
| Deep search (`keys` + `values`) | `/` (`n` / `N`) | `Ctrl+S` (`Ctrl+R`) | `F3` |
| Substring filter (map, array, schema) | `f` | `Ctrl+L` | `F4` |
| Copy path / Copy value | `y` / `Y` | `Alt+w` / `Alt+W` | `F5` / *(unbound)* |
| CEL Expression / Function Palette | `:` / `Ctrl+Space` | `Alt+x` / `Ctrl+Space` | `F6` / `Ctrl+Space` |
| Output current view to stdout & exit | `p` | `Alt+p` | `F11` |
| Help / Close context / Silent quit | `?` / `Esc` / `q` | `F1` / `Esc`, `Ctrl+G` / `Ctrl+Q` | `F1` / `Esc` / `F10` |

## Go Library Quickstart (`pkg/core` + `pkg/tui`)

```go
package main

import (
	"log"

	"github.com/oakwood-commons/kvx/pkg/core"
	"github.com/oakwood-commons/kvx/pkg/tui"
)

func main() {
	root, err := core.LoadFile("examples/data/demo_services.json") // or core.LoadObject(myStructs)
	if err != nil {
		log.Fatal(err)
	}
	cfg := tui.DefaultConfig()
	cfg.AppName = "my-cli"
	if err := tui.Run(root, cfg); err != nil { // or tui.RenderTable(root, tui.TableOptions{Bordered: true})
		log.Fatal(err)
	}
}
```

Explore runnable Go examples in [`examples/prompts`](examples/prompts), [`examples/live`](examples/live), [`examples/display_schema`](examples/display_schema), [`examples/dag_graph`](examples/dag_graph), [`examples/schema_hints`](examples/schema_hints), [`examples/status-screen`](examples/status-screen), [`examples/form`](examples/form), [`examples/column_order`](examples/column_order), [`examples/custom_struct`](examples/custom_struct), [`examples/core-cli`](examples/core-cli), and [`examples/diff`](examples/diff).

## Architecture

```mermaid
flowchart LR
    Input["Files, Stdin, Go Structs (JSON, YAML, TOML, NDJSON, CSV, JWT)"] --> Loader["pkg/loader + pkg/core (Normalize & RecursiveDecode)"]
    Loader --> Engine["internal/cel + pkg/core (--where & --expression)"]
    Schema["JSON Schema (ColumnHints + x-kvx-*)"] --> TUI["pkg/tui + internal/ui (Bubble Tea v2 Explorer)"]
    Schema --> Formatter["internal/formatter (Table, Card, Graph, List, Tree, Mermaid, CSV)"]
    Engine --> TUI
    Engine --> Formatter
```

## Documentation

Full guides and API references are published at **[kvx.oakwood-commons.org](https://kvx.oakwood-commons.org/)**:

- [Getting Started](https://kvx.oakwood-commons.org/docs/tutorials/getting-started/)
- [Interactive Mode](https://kvx.oakwood-commons.org/docs/tutorials/interactive-mode/)
- [CEL Expressions & Function Palette](https://kvx.oakwood-commons.org/docs/tutorials/expressions/)
- [Formats, JWTs & Serialized Decoding](https://kvx.oakwood-commons.org/docs/tutorials/formats-and-decoding/)
- [Schema-Driven Views (`x-kvx-list`, `x-kvx-detail`, `x-kvx-graph`, `x-kvx-plan`, `x-kvx-status`, `x-kvx-form`)](https://kvx.oakwood-commons.org/docs/tutorials/schema-views/)
- [Configuration & Theme Gallery](https://kvx.oakwood-commons.org/docs/tutorials/configuration/)
- [Structural Diff (`kvx diff` & `x-kvx-diff`)](https://kvx.oakwood-commons.org/docs/tutorials/diff/)
- [Building a Go CLI with kvx (Embedder Walkthrough)](https://kvx.oakwood-commons.org/docs/tutorials/cli-ux-walkthrough/)
- [Library Usage (`pkg/core` + `pkg/tui`)](https://kvx.oakwood-commons.org/docs/library-usage/) & [Embedding Guide](https://kvx.oakwood-commons.org/docs/embedding/)

## License

Apache License 2.0. See [LICENSE](LICENSE) for details.
