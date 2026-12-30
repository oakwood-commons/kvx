---
title: "Schema-Driven Views"
weight: 5
---

# Schema-Driven Views

With `--schema <path>` on the CLI or `tui.ParseSchemaWithDisplay` in Go, a single JSON Schema document can drive both **non-interactive columnar table layout** and **rich interactive TUI views**: scrollable Card Lists (`x-kvx-list`), drillable Sectioned Detail screens (`x-kvx-detail`), Phased DAG Views (`x-kvx-graph`), Phased Execution Plans (`x-kvx-plan`), Async Status & Waiting screens (`x-kvx-status`), and Interactive Forms & Command Builders (`x-kvx-form`).

## Part 1: Standard JSON Schema Column Hints

Even without view-level extensions, `kvx` reads standard JSON Schema keywords and property-level `x-kvx-*` hints from `properties` (for objects) or `items.properties` (for arrays of objects) to format columnar tables:

| JSON Schema Keyword | `ColumnHint` Effect |
|---------------------|---------------------|
| `title` | Overrides the column header label (`DisplayName`) |
| `maxLength` | Caps column width in characters (`MaxWidth`), never narrower than the header; reclaims unused `Flex` space in descending `Priority` order |
| `enum` | Caps width to the longest enum value; reclaims unused `Flex` space in descending `Priority` order |
| `format` | Applies sensible width caps (`date`: 10, `time`: 15, `ipv4`: 15, `date-time`: 26, `uuid`: 36, `ipv6`: 39, `email`: 40, `uri`/`iri`: 60) |
| `type: "integer"` or `"number"` | Right-aligns numeric values (`Align: "right"`) |
| `deprecated: true` | Hides the column (`Hidden: true`) |
| `required` | Boosts column shrink-resistance priority (`+10`) when terminal space is tight |
| Unconstrained width (`MaxWidth == 0`) | Marks visible unconstrained columns without `x-kvx-format` as `Flex: true` so bordered tables expand to fill available width |
| `x-kvx-header` | Overrides the column header label (`DisplayName`), taking precedence over `title` |
| `x-kvx-maxWidth` | Explicitly hard-caps column width in characters (`MaxWidth`, `HardMaxWidth: true`, floored at the header width) and disables auto-`Flex` |
| `x-kvx-visible` | Explicitly shows (`true`, even when `deprecated: true`) or hides (`false`, setting `Hidden: true` and `Flex: false`) the column |
| `x-kvx-priority` | Explicitly sets column ordering and shrink-resistance priority (`Priority`, integer; negative values shrink first), overriding derived `required` / declaration-order priority |
| `x-kvx-format` | Applies semantic cell formatting: `"status"` (theme status coloring), `"bar"` (bounded meter bar using `minimum` and `maximum`), `"duration"`, `"relative-time"`, or `"bytes"` (SI base-1000 byte sizes, right-aligned by default) |

Sparse object arrays (including `omitempty` fields omitted on individual rows or `{}` at index `0`) automatically compute the deterministic union of keys (`SelectColumns` / `ColumnOrder` first, then schema priority, then alphabetical) and render empty cells for missing optional properties. In schemaless `auto` mode, completely disjoint map bags with zero shared keys still avoid runaway sparse columns.

### Semantic Cell Formatting (`x-kvx-format`)

Annotating a property in `properties` or `items.properties` with `x-kvx-format` formats and styles cells across CLI tables, static cards, and TUI views (degrading to clean plain text with zero ANSI escapes under `--no-color`):

| `x-kvx-format` | Behavior |
|----------------|----------|
| `"status"` | Maps status tokens to theme colors (`StatusSuccess` for `succeeded`/`authenticated`/`clean`/`healthy`/`pass`/`ready`, `StatusColor` for `running`/`in_progress`/`pending`/`warning`, `StatusError` for `failed`/`error`/`unhealthy`/`expired`, `DebugColor` for `skipped`/`unknown`/`not authenticated`) |
| `"bar"` | Renders an inline meter bar clamped to `[minimum, maximum]` (ASCII `#`/`-` percentage bar under `--no-color`; falls back to the plain formatted number when bounds are absent or `maximum <= minimum`) |
| `"duration"` | Formats Go durations (`90s`, `250ms`), ISO-8601 durations (`PT1H30M`), or numeric seconds into compact human-readable durations, passing already-formatted text through unchanged |
| `"relative-time"` | Formats RFC 3339 / ISO timestamps as relative strings (`5m ago`, `2d ago`, `in 10m`), passing unparseable or pre-formatted strings through unchanged |
| `"bytes"` | Formats non-negative numeric byte counts using SI base-1000 units (`0 B`, `932 B`, `1.5 KB`, `2.5 MB`, `1.2 GB`, `1.0 TB`) and right-aligns the column by default while keeping underlying JSON/YAML/CEL values numeric; negative or non-numeric values pass through unchanged |

Example property-level hints on an array schema:

```json
{
  "type": "array",
  "items": {
    "type": "object",
    "properties": {
      "name": { "type": "string", "x-kvx-header": "ARTIFACT", "x-kvx-maxWidth": 28, "x-kvx-priority": 20 },
      "sizeBytes": { "type": "integer", "x-kvx-header": "SIZE", "x-kvx-format": "bytes", "x-kvx-priority": 30 },
      "internalPath": { "type": "string", "x-kvx-visible": false }
    }
  }
}
```

Run with a schema on the CLI:

```bash
kvx examples/data/users.json --schema examples/data/users_schema.json -o table
```

## Part 2: Card-List (`x-kvx-list`) and Sectioned Detail (`x-kvx-detail`)

Adding `x-kvx-*` vendor extension keys to your JSON Schema upgrades `kvx -i` (and `--snapshot`) from a flat `KEY`/`VALUE` grid into a domain-tailored catalog explorer.

### Card-List View (`x-kvx-list`)

When `x-kvx-list` is defined on an array schema, `kvx` renders each object as a compact card showing a bold title, inline pill badges, optional secondary metadata, and a wrapped/truncated subtitle:

{{< svg-card src="images/tui/schema-card-list.svg" alt="kvx Card-List view configured via x-kvx-list" >}}Card-List view for `examples/data/demo_services.json` using `x-kvx-icon`, `x-kvx-collectionTitle`, and `x-kvx-list`.{{< /svg-card >}}

| `x-kvx-list` Field | Type | Description |
|--------------------|------|-------------|
| `titleField` | `string` *(required)* | Object property rendered as the bold card title |
| `subtitleField` | `string` | Object property rendered beneath the title |
| `subtitleMaxLines` | `int` | Maximum subtitle lines per card (default: `1`) |
| `badgeFields` | `[]string` | Properties rendered as inline colored pill badges beside the title (array values expand into multiple badges) |
| `secondaryFields` | `[]string` | Additional metadata keys rendered beneath the subtitle |
| `groupBy` | `string` | Optional item property used to group cards and table/list rows under section dividers |
| `arrayStyle` | `string` | Optional per-list index override (`none`, `index`, `numbered`, `bullet`) |
| `splitPreview` | `string` | Master-detail split preview mode: `"auto"` (`>= 110` cols, default), `"always"` (`>= 90` cols), or `"off"` |
| `splitRatio` | `number` | Fraction of width allocated to the left list pane (`0.2` to `0.8`, default: `0.4`) |

Top-level schema metadata keys:
- `x-kvx-icon`: Optional symbol shown before the collection header.
- `x-kvx-collectionTitle`: Collection heading displayed in the top border (for example `"Services"` or `"Providers"`).
- `x-kvx-groupBy`: Item property used to partition rows into labeled sections across `-o table`, `-o auto`, `-o list`, and `-i` card lists (preserving first-seen group order, sharing column widths across all groups, and hiding the redundant `groupBy` column unless explicitly kept via `SelectColumns` or `--column-order`).
- `x-kvx-summaryFooter`: Optional one-line summary rendered below human output formats (`auto`, `table`, `list`, `card`) and in the TUI status area, while leaving structured serialization (`json`, `yaml`, `csv`, `toml`) and scalar plain-text outputs unchanged.

### Grouped Tables (`x-kvx-groupBy`) and Summary Footers (`x-kvx-summaryFooter`)

Health-check, validation, and test-runner CLIs can group homogeneous object arrays by category or suite and display an aggregate summary line without writing bespoke terminal printers:

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "array",
  "x-kvx-collectionTitle": "Diagnostics",
  "x-kvx-groupBy": "category",
  "x-kvx-summaryFooter": "12 passed, 1 warning, 0 failed (84ms)",
  "x-kvx-list": {
    "titleField": "check",
    "subtitleField": "message",
    "badgeFields": ["status"],
    "groupBy": "category"
  },
  "items": {
    "type": "object",
    "required": ["check", "status"],
    "properties": {
      "category": { "type": "string" },
      "check": { "type": "string", "maxLength": 20 },
      "status": { "type": "string", "x-kvx-format": "status" },
      "message": { "type": "string" }
    }
  }
}
```

Library callers can also configure grouping and summary footers programmatically via `tui.TableOptions{GroupByField: "category", SummaryFooter: "..."}`, `tui.ListOptions{GroupByField: "category", SummaryFooter: "..."}`, and `tui.Config{SummaryFooter: "..."}`.

### Sectioned Detail View (`x-kvx-detail`)

Pressing `Enter` or `l` (`Right`) on a card drills into its **Sectioned Detail** view:

{{< svg-card src="images/tui/schema-detail-view.svg" alt="kvx Sectioned Detail view configured via x-kvx-detail" >}}Sectioned Detail view combining inline metadata, a wrapped Summary paragraph, Capabilities tag pills, and a Runtime table.{{< /svg-card >}}

Each entry in `x-kvx-detail.sections` groups one or more `fields` under an optional `title` using one of six layouts:

| Section `layout` | Rendering Style |
|------------------|-----------------|
| `inline` | Compact single-line header values separated by middle dots (for example `api-gateway / 2.4.1 / us-east-1 / running`) |
| `paragraph` | Full-width word-wrapped prose block that preserves embedded `\n` line and paragraph breaks and styles inline backtick spans |
| `tags` | Individual colored pill badges for string slices (`[]string`, named Go slice types, and `[]any` all render element-by-element rather than as a raw JSON array string) |
| `code` | Width-wrapped shell/YAML command examples with distinct styling for `# comment` and `$ command` lines |
| `table` *(default)* | Two-column `KEY`/`VALUE` rows (columnar sub-tables for arrays of objects and aligned multi-row `KEY`/`VALUE` entries for non-empty maps, both honoring optional `columnOrder`) |
| `schema` | Recursive width-wrapped property-tree documentation (JSON Schema objects or normalized field lists; supports `Space` fold/expand, `f` property filtering, and `Enter` drill-in) |

Any object properties not listed in `sections` (and not excluded via `hiddenFields`) are automatically collected into a trailing `Other` table section so no data is hidden accidentally.

In interactive mode (`-i`), composite fields in `table` sections, expanded nested-map child rows, object rows in inline tables, and nested property nodes in `schema` sections are selectable with `j`/`k` (`Up`/`Down`). Press `Enter`, `l`, or `Right` to drill into a selected child node (re-applying `x-kvx-detail` for matching recursive objects or falling back to the generic explorer view for arbitrary nested maps), and `Esc`, `h`, `Left`, or `Backspace` to return while restoring your selection and scroll position. Non-root paths remain visible as breadcrumbs in the bottom panel border, and `y`/`Y` (`Alt+w`/`Alt+W`) copy the selected target's path or value (falling back to the current detail object when a card has no drillable targets).

### Non-Interactive Static Card Output (`-o card` and `tui.RenderCard`)

For CLI commands and scripts that want to emit a rich, width-wrapped `x-kvx-detail` document directly to terminal scrollback without viewport clipping or interactive footer hotkeys, use `-o card` (or `-o auto` when evaluating a single object with an `x-kvx-detail` schema). Static cards render with a rounded outer card border by default:

~~~bash
# Render a single catalog entry as an unclipped bordered detail card
kvx examples/data/demo_services.json --schema examples/data/demo_services_schema.json -e "_[0]" -o card
~~~

Library callers can invoke `tui.RenderCard(node, tui.TableOptions{Schema: displaySchema, ColumnHints: hints, FooterHint: "..."})` or `tui.Render(node, tui.FormatCard, opts)` directly without touching CLI flags, and can set `Borderless: true` on `tui.TableOptions` to omit the outer card border while keeping `RenderTable` border defaults (`Bordered: false`) unchanged.

### Complete `x-kvx-list` + `x-kvx-detail` Schema Example

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "array",
  "x-kvx-collectionTitle": "Services",
  "x-kvx-list": {
    "titleField": "name",
    "subtitleField": "description",
    "subtitleMaxLines": 1,
    "badgeFields": ["status", "region", "version"]
  },
  "x-kvx-detail": {
    "titleField": "displayName",
    "hiddenFields": ["authToken"],
    "sections": [
      { "fields": ["name", "version", "region", "status"], "layout": "inline" },
      { "title": "Summary", "fields": ["description"], "layout": "paragraph" },
      { "title": "Capabilities", "fields": ["capabilities"], "layout": "tags" },
      { "title": "Runtime", "fields": ["replicas", "config"], "layout": "table" }
    ]
  },
  "items": {
    "type": "object",
    "required": ["name", "status"],
    "properties": {
      "name": { "type": "string", "title": "Service", "maxLength": 18 },
      "status": { "type": "string", "title": "Status" },
      "replicas": { "type": "integer", "title": "Replicas" }
    }
  }
}
```

Try it interactively:

```bash
kvx examples/data/demo_services.json --schema examples/data/demo_services_schema.json -i
```

### Toggling Back to the Raw Table (`v` / `Alt+v` / `F2`)

Need to inspect `hiddenFields` (such as `authToken`) or copy raw fields from a Card-List view? Press **`v`** in Vim mode (**`Alt+v`** in Emacs mode, **`F2`** in Function mode) from **either** the Card-List or the Sectioned Detail view to switch directly into the raw `KEY`/`VALUE` table for that exact node:

{{< svg-card src="images/tui/schema-view-toggle-raw.svg" alt="kvx raw table view after pressing v inside a schema detail screen" >}}Pressing `v` on the Auth Token Issuer detail screen reveals the underlying `KEY`/`VALUE` table, including `hiddenFields` so any hidden property can also be inspected or copied with `y`/`Y`.{{< /svg-card >}}

`kvx` manages footer hints automatically across transitions:
- `v view` appears in the footer **only** on nodes where a schema Card-List, Detail, Graph, Plan, or Diff view applies; if you drill deeper into a child map or array without a schema view, `v view` hides automatically.
- `y copy` and `Y copy value` are available directly inside `x-kvx-detail` views (copying the selected drillable target's path/value or the current detail object). On Card-List (`x-kvx-list`) and other non-detail custom schema views, copy hints stay hidden until you press `v` to enter raw mode.

## Part 3: Async Status & Waiting Screens (`x-kvx-status`)

For device-code OAuth flows, remote callback handshakes, or long-running provisioning steps, `x-kvx-status` renders a dedicated status panel with labeled fields, a live spinner, per-keymap hotkeys (`copy-value` and `open-url`), and an optional **auto-focused inline input** that supports bullet masking:

{{< svg-card src="images/tui/status-screen.svg" alt="kvx async status screen with hotkey actions and masked inline input" >}}`x-kvx-status` screen showing verification fields, `c`/`o` hotkey actions, and a masked inline callback token input with character count.{{< /svg-card >}}

### Declaring `x-kvx-status` in JSON Schema

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "x-kvx-status": {
    "titleField": "title",
    "messageField": "messages",
    "waitMessage": "Waiting for browser verification or callback token...",
    "successMessage": "Session authenticated",
    "timeout": "2m",
    "doneBehavior": "exit-after-delay",
    "doneDelay": "2s",
    "displayFields": [
      { "label": "Verification URL", "field": "url" },
      { "label": "One-Time Code", "field": "code" }
    ],
    "actions": [
      {
        "label": "Copy code",
        "type": "copy-value",
        "field": "code",
        "keys": { "vim": "c", "emacs": "alt+c", "function": "f2" }
      },
      {
        "label": "Open browser",
        "type": "open-url",
        "field": "url",
        "keys": { "vim": "o", "emacs": "alt+o", "function": "f3" }
      }
    ],
    "input": {
      "label": "Paste callback token (masked):",
      "placeholder": "https://localhost:8400/callback?token=...",
      "prompt": "> ",
      "masked": true,
      "maxLength": 4096
    }
  }
}
```

Key behaviors:

- **Inline input focus & action routing**: When `input` is configured, the text prompt is focused on frame 1 so users can paste or type immediately. Single-character action keys (such as `c` or `o`) insert into the text buffer while typing; when `input` is omitted, `c` and `o` trigger their status actions directly (or use function/modifier bindings such as `F2`/`F3` or `Alt+c`/`Alt+o`).
- **Secret masking (`masked: true`)**: Echoes masked bullet characters, displays a live `(N chars)` length indicator when non-empty, and suppresses keystroke debug logging so pasted tokens never leak into `--debug` logs or terminal scrollback.
- **Non-interactive CLI fallback**: Running `kvx status.json --schema status_schema.json` without `-i` renders a clean plain-text summary of the title, messages, and display fields for CI logs, while explicit `-o json` or `-o yaml` flags still emit machine-readable data.

## Part 4: Interactive Forms & Command Builder (`x-kvx-form`)

Attach `x-kvx-form` to an object JSON Schema (or per item inside `x-kvx-list` / `x-kvx-detail`) to render type-aware input widgets derived directly from standard JSON Schema `properties` and `required` keywords, alongside a live shell-escaped command preview and a focusable bottom action bar (`[ Submit ]  [ Preview ]  [ Copy Command ]  [ Shell: Bash ]`). Values containing spaces or single quotes without shell-expansion metacharacters use cross-shell double quotes (for example `"my world is 'cool'"`), while values containing metacharacters (`"`, `$`, `` ` ``, `\`, `!`, `%`) use dialect-specific single-quote escaping (`'\''` in POSIX shells, `''` in PowerShell).

### Declaring `x-kvx-form` in JSON Schema

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "required": ["service", "environment"],
  "x-kvx-form": {
    "title": "Deploy Workload",
    "description": "Configure deployment inputs and preview or copy the CLI command.",
    "target": "deploy-workload",
    "commandPrefix": "acme-cli deploy",
    "argStyle": "flags",
    "fieldOrder": ["service", "environment", "replicas", "dryRun", "tags", "apiToken"],
    "omitDefaults": true
  },
  "properties": {
    "service": {
      "type": "string",
      "title": "Service Name",
      "minLength": 3,
      "maxLength": 32,
      "pattern": "^[a-z][a-z0-9-]*$"
    },
    "environment": {
      "type": "string",
      "title": "Environment",
      "default": "dev",
      "enum": ["dev", "staging", "prod"]
    },
    "replicas": {
      "type": "integer",
      "title": "Replicas",
      "default": 2,
      "minimum": 1,
      "maximum": 20
    },
    "dryRun": {
      "type": "boolean",
      "title": "Dry Run",
      "default": false
    },
    "tags": {
      "type": "array",
      "title": "Tags",
      "items": { "type": "string", "enum": ["web", "api", "worker", "canary"] }
    },
    "apiToken": {
      "type": "string",
      "title": "API Token",
      "format": "password",
      "writeOnly": true
    }
  }
}
```

### `x-kvx-form` Configuration Fields

| `x-kvx-form` Field | Type | Description |
|--------------------|------|-------------|
| `title` | `string` | Heading shown in the top panel border |
| `description` | `string` | Introductory text shown above the form fields |
| `target` | `string` | Target command, solution, or operation identifier returned in `FormResult.Target` |
| `commandPrefix` | `string` | Prefix prepended to assembled arguments (supports `{target}` when attached to list/detail items) |
| `argStyle` | `string` | `"flags"` (`--key value` / `--bool-flag`, default), `"positional-kv"` (`key=value`), or `"json"` |
| `shellDialect` | `string` | Target shell quoting dialect: `"auto"` (detect from `MSYSTEM`, `PSModulePath`, `SHELL`, and OS; default), `"posix"`, or `"powershell"` (PowerShell 7.3+ with Standard `$PSNativeCommandArgumentPassing`; Windows PowerShell 5.1 and Legacy mode strip embedded double quotes on native executables) |
| `fieldOrder` | `[]string` | Explicit field ordering; remaining fields sort required-first, then alphabetical |
| `omitDefaults` | `bool` | Omit untouched default values from the command preview (default: `true`) |
| `schemaField` / `valuesField` | `string` | Optional item keys for nested per-item schema and initial values inside `x-kvx-list`, `x-kvx-detail`, or `x-kvx-graph` |

### Widgets, Validation, & Mode-Safe Shortcuts

- **Widgets & constraints**:
  - `boolean`: toggle (`Space` / `Left` / `Right` flips `[x]` / `[ ]`).
  - `enum`: inline `Left` / `Right` selector; pressing `Enter` when `len(enum) > 5` opens a filterable popup list (`Esc` closes the popup without leaving the form).
  - `integer` / `number`: numeric text input validating syntax plus `minimum` and `maximum` (`-` types literal negative numbers; `Alt+Up` / `Alt+Down` steps values within bounds; `Up` / `Down` and `Tab` / `Shift+Tab` move focus across fields).
  - `array`: when `items.enum` is present, renders an inline summary with a `[x]`/`[ ]` multi-select checkbox popup (`Enter`/`Space` to open, type-to-filter when `len(enum) > 5`, `Ctrl+U` to clear) preserving typed slices (`[]string`, `[]int`, `[]float64`, `[]bool`) and masking sensitive `writeOnly`/`password` arrays; structured arrays (`items.type` `"object"`/`"array"`, `items.properties`, or map/slice defaults) use JSON array input (`(JSON array)` hint) and emit compact JSON in CLI previews and summaries; scalar free-form arrays without `items.enum` use a comma-separated text input validating `minItems`, `maxItems`, and `uniqueItems`.
  - `string`: inline text input using `default` as placeholder, validating `required`, `minLength`, `maxLength`, and `pattern`, and masking `format: "password"` or `writeOnly: true` with bullets while suppressing keystroke debug logging and rendering `'********'` in command previews and `--snapshot`.
- **Shortcuts across keymaps**:
  - **Submit**: `Ctrl+s` (`vim` / `emacs`), `F9` (`function`), or `Enter` on `[ Submit ]`.
  - **Preview / Dry-Run** *(when `Config.OnFormPreview` is set)*: `Alt+d` (`vim` / `emacs`), `F8` (`function`), or `Enter` on `[ Preview ]` (`Esc` returns from the preview screen with all field values preserved).
  - **Copy Command**: `Alt+w` (`emacs`), `F5` (`function`), `y` on a non-text widget or action button (`vim`), or `Enter` on `[ Copy Command ]`.
  - **Toggle Shell**: `Alt+t` (`vim` / `emacs`), `F6` (`function`), or `Enter` / `Space` on `[ Shell: Bash ]` / `[ Shell: PowerShell ]` to switch command preview quoting live (programmatic callers can also set `tui.Config{ShellDialect: ...}`).

Run standalone from the CLI (no input data file required):

```bash
kvx --schema examples/data/deploy_form_schema.json -i
kvx --schema examples/data/deploy_form_schema.json --snapshot --press "orders-api<Tab><Right>"
```

## Part 5: Phased DAG Graph View (`x-kvx-graph` and `-o graph`)

Workflow plans and dependency graphs where steps fan out in parallel phases and converge via `dependsOn` can be rendered directly in the terminal as phased stage columns (`-o graph` for static output, or `-i` with `x-kvx-graph` for interactive DAG exploration).

### Declaring `x-kvx-graph` in JSON Schema

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "x-kvx-collectionTitle": "Release Pipeline",
  "x-kvx-graph": {
    "nodesField": "actionPlan",
    "idField": "id",
    "labelField": "title",
    "dependsOnField": "dependsOn",
    "statusField": "status",
    "subtitleField": "duration"
  },
  "x-kvx-detail": {
    "titleField": "title",
    "sections": [
      { "fields": ["id", "provider", "status", "duration"], "layout": "inline" },
      { "title": "Planned Action", "fields": ["wouldDo"], "layout": "paragraph" }
    ]
  }
}
```

| `x-kvx-graph` Field | Type | Description |
|---------------------|------|-------------|
| `title` | `string` | Optional heading shown in the top panel border in interactive mode (falls back to `x-kvx-collectionTitle`) |
| `nodesField` | `string` | Optional wrapper property holding the node array or ID-keyed map (for example `"actionPlan"` or `"nodes"`) |
| `idField` | `string` | Node identifier property (defaults to `"id"` then `"name"` for arrays, or `"id"` then the map key for ID-keyed maps) |
| `labelField` | `string` | Optional display title property (falls back to node ID) |
| `dependsOnField` | `string` | Dependency edge array/string property (default: `"dependsOn"`) |
| `phaseField` | `string` | Optional explicit phase property; when omitted, topological stages are computed automatically via Kahn's algorithm |
| `stageLabelField` | `string` | Optional stage header label property; overrides `"Phase N"` headings per stage while keeping stage grouping and ordering driven by `phaseField` or `dependsOnField` |
| `statusField` | `string` | Optional status property styled with theme tokens (`StatusSuccess`, `StatusColor`, `StatusError`, `DebugColor`) |
| `subtitleField` | `string` | Optional secondary metadata property (such as duration or provider) |
| `splitPreview` / `splitRatio` | `string` / `number` | Optional master-detail split preview mode (`"auto"`, `"always"`, `"off"`) and left-pane width ratio (`0.2` to `0.8`) |

Key behaviors:
- **Both array and map-keyed DAGs**: Accepts an array of node objects (`[{"id": "build", "dependsOn": ["lint"]}]`) or a map keyed by node ID (`{"build": {"dependsOn": ["lint"]}}`), plus zero-schema `-o graph` auto-detection for `dependsOn` collections and `nodes` / `actions` / `actionPlan` wrappers.
- **Responsive layout & cycle safety**: Renders horizontal `LR` stage columns when total width fits the terminal and automatically stacks into vertical `TD` phase blocks on narrow widths, using compact `dependsOn: dep1, dep2` chips inside target cards and isolating any cyclic nodes in a trailing `[cycle]` warning stage.
- **Interactive navigation**: Jump across phase columns with `h`/`l` (`vim`), `Ctrl+B`/`Ctrl+F` (`emacs`), or `Left`/`Right` (`function`), step sequentially through nodes and wrap across stage boundaries with `j`/`k` (`vim`), `Ctrl+N`/`Ctrl+P` (`emacs`), or `Up`/`Down` (`function`), press `Enter` to inspect a node's `x-kvx-detail` screen (`Esc`, `Left`, or `Backspace` returns to the selected node), and press `v` (`Alt+v` / `F2`) to toggle the raw table.

```bash
kvx examples/data/workflow_dag.json --schema examples/data/workflow_dag_schema.json -o graph
kvx examples/data/workflow_dag.json --schema examples/data/workflow_dag_schema.json -i
```

## Part 6: Phased Execution Plan View (`x-kvx-plan` and `-o plan`)

For dry-run or `WhatIf` execution plans, attach `x-kvx-plan` (`tui.PlanDisplayConfig`) and render with `-o plan` (or `-o auto` / `tui.FormatPlan` / `tui.RenderPlan`):

- Groups actions into ordered phases (`Phase 1`, `Phase 2`, ...) from explicit phase lists, per-action `phaseField`, or topological `dependsOn` waves.
- Displays semantic badges (`[run]`, `[skip]`, `[create]`, `[update]`, `[delete]`, `[noop]`), wrapped `whatIf`/summary text, metadata (`when`, `dependsOn`, `deferred`, `fingerprint`), optional materialized `inputs`, and a trailing `Warnings` section.
- Supports interactive phase/action navigation (`h`/`j`/`k`/`l`), `Enter` drill-in, `/` search, `f` filtering, `-w <cel>` CLI filtering, `v` raw-table toggle, and right-pane split preview of materialized action inputs (`Tab` to focus).

## Standalone Display Schemas (`displaySchema: "v1"`)

If you do not need JSON Schema validation keywords, you can also author a standalone display schema JSON document parsed via `tui.ParseDisplaySchema`:

```json
{
  "displaySchema": "v1",
  "collectionTitle": "Providers",
  "list": {
    "titleField": "name",
    "subtitleField": "description",
    "badgeFields": ["category", "version"]
  }
}
```

See the [Building a Go CLI with kvx](../cli-ux-walkthrough/) walkthrough, [Library Usage](/docs/library-usage/#interactive-forms--command-builder-x-kvx-form), and the runnable [`examples/display_schema`](../../examples/display_schema), [`examples/dag_graph`](../../examples/dag_graph), [`examples/status-screen`](../../examples/status-screen), [`examples/form`](../../examples/form), [`examples/prompts`](../../examples/prompts), and [`examples/live`](../../examples/live) programs for Go integration details.
