# kvx - AI Agent Instructions

<!-- copilot-review:start -->
For pull request code review, follow the review contract in [`REVIEW.md`](../REVIEW.md) at the repo root. It is the single source of truth; do not duplicate it here.
<!-- copilot-review:end -->

## Overview

`kvx` is an interactive terminal UI, schema-driven explorer, structural diff tool, and CEL query engine CLI and embeddable Go library (`pkg/core`, `pkg/tui`, `pkg/diff`, `pkg/loader`). See [`AGENTS.md`](../AGENTS.md) for package layout and invariants.

## Architecture & Key Components

- **CLI & Terminal Libraries**: `cobra` (`cmd/`), `lipgloss/v2` + `bubbletea/v2` + `bubbles/v2` (`pkg/tui/`, `internal/ui/`), and `cel.dev/cel-go` (`pkg/core/`, `internal/cel/`).
- **Logging Pattern**: Uses `logr` with `zapr` (`pkg/logger`). `logger.Get(verbosity)` creates loggers (negative numbers such as `-1` enable debug output), propagated via `logger.WithLogger(ctx, lgr)` and `logger.FromContext(ctx)`.

## Build & Test Commands

Repository tasks are defined in root [`actions.yaml`](../actions.yaml) and executed via `scafctl run action <name>`:

~~~bash
scafctl run action build           # Compile all packages and build dist/kvx(.exe)
scafctl run action build-examples  # Compile runnable Go examples (./examples/...)
scafctl run action test            # Run unit tests with -race and -shuffle=on
scafctl run action test-cover      # Run tests with atomic coverage into cover/cover.out
scafctl run action format-check    # Verify gofmt -s formatting
scafctl run action lint            # Run golangci-lint run ./...
scafctl run action lint-fix        # Run golangci-lint run --fix ./...
scafctl run action bench           # Run Go benchmarks
scafctl run action clean           # Remove dist/, cover/, coverage.out
scafctl run action ci              # Full local CI pipeline
~~~

Validate `actions.yaml` after editing:

~~~bash
scafctl validate -f actions.yaml
~~~

Pull requests run `oakwood-commons/.github/.github/workflows/go-ci.yml@v1` (`CI / DCO`, `CI / Lint`, `CI / Test`), `Test (Windows)`, `Restricted Terms Check`, and `Benchmark Comparison` (when Go files change).

## Coding Conventions

- **Commits**: Use [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/). All commits must be signed (`-S`) and include DCO sign-off (`-s`).
- **Error Handling**: Return errors rather than panicking outside CLI startup; wrap with `fmt.Errorf("context: %w", err)`.
- **Go Style**: Use `any` instead of `interface{}`, standard library helpers (`maps`, `slices`), `gofmt -s`, and `goimports`.
- **Linting**: `.golangci.yaml` configures strict `golangci-lint` v2 checks (`revive`, `staticcheck`, `gocritic`, `gosec`, `errorlint`, `exhaustive`, etc.).
- **Testing**: Colocate `*_test.go` files with implementation, write table-driven tests with `testify/assert` and `testify/require`, and target 70%+ patch coverage without modifying tests solely to weaken assertions.
- **Git Safety**: Never run `git commit` or `git push` unless explicitly asked.

## KVX Run Modes & Commands

### Interactive vs Snapshot

- Avoid `-i` in CI or automated tests: interactive mode waits on TTY input and will hang.
- Use `--snapshot` (and `--press "..."` for key simulation) to render the exact TUI frame deterministically and exit:

~~~bash
# Snapshot from source (same as -i, then exit)
go run . tests/sample.yaml --snapshot --press "<Right><Right>"

# Non-interactive table from expression (source)
go run . tests/sample.yaml -o table -e "_.items[0]"

# Snapshot with search then navigate (source)
go run . tests/sample.yaml --snapshot --press "/name<Enter><Right>"
~~~
