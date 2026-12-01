---
title: "Structural Diff"
weight: 7
---

# Structural Diff (`kvx diff`)

Line-based `diff(1)` struggles when comparing a YAML file against a JSON file, when map keys are reordered, when an element is inserted at the front of an object array, or when claims change inside an embedded `Bearer` JWT string. `kvx diff` normalizes both sides into structured trees and compares them semantically.

## Cross-Format CLI Comparison

Pass any two files (JSON, YAML, TOML, NDJSON, CSV, or `Bearer` JWT) or `-` to read at most one side from `stdin`:

~~~bash
# Compare a YAML manifest against a JSON export (key order does not matter)
kvx diff staging.yaml production.json

# Pipe live API output on stdin and compare against a baseline file
curl -s https://example.invalid/api/config | kvx diff baseline.yaml -

# Exit with status 1 when changes exist, 0 when identical, and 2 on usage/load error
kvx diff baseline.yaml candidate.yaml --exit-code
~~~

## Keyed Array Matching (`--array-key` & `--path-array-key`)

Positional array comparison produces cascading noise when an object is inserted or removed near index `0`. Supply `--array-key` (or `--path-array-key path=field`) to match array-of-object items by scalar identity while automatically falling back to positional indices (`[0]`, `[1]`) on scalar arrays or unkeyed objects:

~~~bash
# Match objects by their "name" field -> items[name=auth].timeout
kvx diff services-v1.yaml services-v2.yaml --array-key name

# Override the identity field for specific array paths
kvx diff left.yaml right.yaml \
  --array-key name \
  --path-array-key 'spec.routes=id'
~~~

## Diffing Inside Serialized JSON, YAML & JWT Strings (`--auto-decode`)

Enable `--auto-decode eager` to recursively expand serialized JSON, YAML, TOML, NDJSON, and `Bearer` JWT string leaves before diffing, and combine with `--ignore-path` globs (`*`, `**`, `?`, `[*]`) to skip volatile timestamps or signatures:

~~~bash
kvx diff token-old.json token-new.json \
  --auto-decode eager \
  --ignore-path '**.updatedAt' \
  --ignore-path 'authToken.signature'
~~~

## Output Formats & CEL Filtering

- `-o auto` / `-o text` (default): Lipgloss v2 themed grouped diff report (`+` added, `~` modified, `-` removed) with summary counts (`--no-color` safe).
- `-o json` / `-o yaml`: Full structured `diff.Report` (`kind`, `leftRef`, `rightRef`, `entries`, `summary`).
- `-o table` / `-o list` / `-o tree` / `-o csv` / `-o toml`: Flattened `Report.Entries` rows ready for `-w` (`--where`) and `-e` (`--expression`) CEL queries.

~~~bash
# Show only modified entries under "spec." as a table
kvx diff old.yaml new.yaml \
  -o table \
  -w '_.kind == "modified" && _.path.startsWith("spec.")'

# Project total modified count as JSON
kvx diff old.yaml new.yaml -e '_.summary.modified' -o json
~~~

## Interactive Side-by-Side Diff View (`-i` / `x-kvx-diff`)

Launch `-i` (or `--snapshot` for CI-safe single-frame rendering) to inspect changes in a split `Before | After` TUI:

~~~bash
# Launch interactive side-by-side diff explorer
kvx diff staging.yaml production.yaml -i

# Deterministic snapshot filtered to modified entries
kvx diff staging.yaml production.yaml --snapshot --width 100 --height 26 --press "c"
~~~

- **Responsive split layout**: Terminals `>= 90` columns wide render `Before` and `After` side by side; narrower terminals (`< 90` columns) automatically stack `Before:` above `After:`.
- **Mode-safe change-kind filter** (`all -> modified -> added -> removed`):
  - `vim` mode (default): `c`
  - `emacs` mode: `Alt+c` (`M-c`)
  - `function` mode: `F8`
- **View toggle & search**: Press `/` (`Ctrl+S` / `F3`) for deep search, `f` (`Ctrl+L` / `F4`) to filter paths, or `v` (`Alt+v` / `F2`) to switch between the side-by-side diff view and the raw `KEY`/`VALUE` table.
