# AGENTS.md

Agent guide for `oakwood-commons/kvx`, an interactive terminal UI, schema-driven explorer, structural diff tool, and CEL query engine CLI and embeddable Go library (`pkg/core`, `pkg/tui`, `pkg/diff`, `pkg/loader`).

## Commands

Repository tasks live in root `actions.yaml`. Run them with `scafctl run action <name>`:

~~~bash
scafctl run action build           # Compile all Go packages and build dist/kvx(.exe)
scafctl run action build-cli       # Build dist/kvx(.exe) (CGO_ENABLED=0)
scafctl run action build-examples  # Compile all runnable Go examples (./examples/...)
scafctl run action test            # Run unit tests with -race and -shuffle=on
scafctl run action test-cover      # Run tests with atomic coverage into cover/cover.out
scafctl run action format-check    # Fail if any Go file needs gofmt -s
scafctl run action lint            # Run golangci-lint run ./...
scafctl run action lint-fix        # Run golangci-lint run --fix ./...
scafctl run action mod-check       # Verify go.mod and go.sum are tidy
scafctl run action govulncheck     # Run govulncheck across the module
scafctl run action bench           # Run benchmarks with memory allocation stats
scafctl run action docs-build      # Build Hugo documentation site into public/
scafctl run action docs-serve      # Serve Hugo documentation site locally
scafctl run action docs-media      # Regenerate TUI SVG snapshots, cast, and demo GIF
scafctl run action release-check   # Validate GoReleaser v2 config (.goreleaser.yaml)
scafctl run action release-preview # Validate and build local snapshot release preview
scafctl run action winget-pr       # Open winget PR for the latest stable release tag
scafctl run action clean           # Remove dist/, cover/, coverage.out
scafctl run action ci              # Full local gate: format-check, lint, test, build
~~~

Validate `actions.yaml` after editing:

~~~bash
scafctl validate -f actions.yaml
~~~

## Package Layout

- `main.go`: CLI entrypoint delegating to `cmd.Execute()`.
- `cmd/`: Cobra commands (`root`, `diff`, `config`, `version`), flag wiring, watch mode, and CLI rendering helpers.
- `pkg/core/`: Public headless data loader, CEL evaluation engine, and `FilterWhere` API.
- `pkg/tui/`: Public Bubble Tea v2 interactive runner, headless formatters (`FormatAuto`, `RenderTable`, `RenderCard`, `RenderGraph`, `RenderPlan`, `RenderSnapshot`), inline prompts, forms, and live streaming (`LivePublisher` / `RunLive`).
- `pkg/diff/`: Structural cross-format diff engine with keyed array matching.
- `pkg/loader/`: Format auto-detection (JSON, YAML, TOML, NDJSON, CSV, Bearer JWT) and `RecursiveDecode`.
- `pkg/intellisense/`: Public CEL completion metadata and example helpers.
- `pkg/logger/`: Context-aware `logr` + `zapr` structured logging.
- `pkg/settings/`: CLI run parameters and context helpers.
- `internal/cel/`: CEL environment setup, custom extension functions, and expression evaluation.
- `internal/completion/`: AST-aware CEL completion engine and categorized function registry.
- `internal/config/`: User configuration loading and theme/keymap defaults.
- `internal/formatter/`: Table, card, graph, plan, list, tree, Mermaid, YAML, JSON, TOML, and CSV formatters.
- `internal/limiter/`: `--limit`, `--offset`, and `--tail` record slicing.
- `internal/navigator/`: Path AST, map/slice normalization, and row extraction.
- `internal/ui/`: Bubble Tea v2 TUI models, schema-driven views (`x-kvx-*`), search/filter, and help/palette overlays.
- `examples/`: Runnable Go library examples and sample data/schemas.
- `docs/`, `home/`, `site/`, `assets/`, `layouts/`, `static/`: Hugo documentation site (`site/hugo.yaml`) and TUI media assets.
- `actions.yaml`: Root scafctl Solution defining local and CI tasks.
- `.github/workflows/ci.yaml`: Calls `oakwood-commons/.github/.github/workflows/go-ci.yml@v1` (`CI / DCO`, `CI / Lint`, `CI / Test`), runs `Test (Windows)`, and runs `Restricted Terms Check` on pushes to `main`.
- `.github/workflows/release.yml`: Tagged `v*` GoReleaser v2 workflow with Cosign keyless signing, Syft SBOMs, Homebrew tap, and winget publishing.
- `.github/workflows/benchmark.yml`: Pull-request `Benchmark Comparison` workflow.
- `.github/workflows/pages.yml`: Hugo documentation deployment to GitHub Pages.
- `.github/workflows/restricted-terms-check.yml`, `.github/workflows/restricted-terms-check-pr.yml`: Restricted terms checks for pushes and pull requests.

## Key Invariants

- **Interactive vs. snapshot parity**: Never pass `-i` inside automated tests or CI (interactive mode blocks waiting for TTY input). Verify TUI rendering and key state transitions via `--snapshot` (with `--press`) or `tui.RenderSnapshot`, normalizing typed Go slices through `core.LoadObject`.
- **Responsive width and layout budgets**: Account for borders, padding, status bars, and footers when computing widths and heights (`MaxWidth`, `Flex`, narrow-terminal fallback) so panes never clip or overflow, including zero-width/zero-height resize edge cases.
- **Bubble Tea state transitions and cleanup**: Keep state mutations inside `Update`, restore clean mode state on `<esc>`/cancel, and cancel background contexts/goroutines cleanly on quit.
- **Formatting, lint, and vulnerability hygiene**: Keep all Go code `gofmt -s` and `goimports` clean, pass `golangci-lint` (`.golangci.yaml`), `go mod tidy` with zero diff, and `govulncheck ./...` with zero reachable vulnerabilities.
- **Testing**: Write table-driven tests using `testify`, keep tests `-race`-clean, and maintain 70%+ patch coverage on new or changed code.

## Commits and PRs

- Use [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/).
- Every commit must include both DCO sign-off (`-s`) and a cryptographic signature (`-S`): `git commit -s -S`.
- Keep all code, comments, docs, and examples strictly public open-source content (ASCII-only in markdown per `.github/instructions/markdown.instructions.md`).
- Required pull request checks include `CI / DCO`, `CI / Lint`, `CI / Test`, and `Test (Windows)`.
- Follow `REVIEW.md` for code review criteria.
