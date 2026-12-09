// Example: Live-updating TUI backed by tui.LivePublisher and tui.RunLive.
//
// Demonstrates streaming non-blocking latest-wins snapshots into an interactive
// kvx view via tui.RunLive, monotonic sequence guarding via NextSeq/PublishSeq,
// clean early-exit cancellation via tui.ErrCancelled, and static fallback on
// tui.ErrNonInteractive.
//
// Run interactively in a terminal:
//
//	go run ./examples/live
//
// Render a deterministic snapshot without a TTY (CI-safe):
//
//	go run ./examples/live -snapshot
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/oakwood-commons/kvx/pkg/core"
	"github.com/oakwood-commons/kvx/pkg/tui"
)

type stepSnapshot struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Status    string   `json:"status"`
	Duration  string   `json:"duration"`
	Detail    string   `json:"detail"`
	DependsOn []string `json:"dependsOn"`
}

type rolloutSnapshot struct {
	Release string         `json:"release"`
	Phase   string         `json:"phase"`
	Steps   []stepSnapshot `json:"steps"`
}

func rolloutDisplaySchema() *tui.DisplaySchema {
	return &tui.DisplaySchema{
		Version:         "v1",
		CollectionTitle: "Live Rollout",
		Graph: &tui.GraphDisplayConfig{
			NodesField:     "steps",
			IDField:        "id",
			LabelField:     "title",
			DependsOnField: "dependsOn",
			StatusField:    "status",
			SubtitleField:  "duration",
			SplitPreview:   tui.SplitPreviewAuto,
		},
		Detail: &tui.DetailDisplayConfig{
			TitleField: "title",
			Sections: []tui.DetailSection{
				{Fields: []string{"id", "status", "duration"}, Layout: "inline"},
				{Title: "Details", Fields: []string{"detail"}, Layout: "paragraph"},
			},
		},
	}
}

func rolloutStages() []rolloutSnapshot {
	return []rolloutSnapshot{
		{
			Release: "v2.4.0",
			Phase:   "starting",
			Steps: []stepSnapshot{
				{ID: "preflight", Title: "Preflight Checks", Status: "running", Duration: "0.1s", Detail: "Validating cluster quotas and manifests.", DependsOn: []string{}},
				{ID: "canary", Title: "Deploy Canary", Status: "pending", Duration: "0s", Detail: "Roll out 10% canary pods in us-east-1.", DependsOn: []string{"preflight"}},
				{ID: "smoke", Title: "Smoke Tests", Status: "pending", Duration: "0s", Detail: "Verify HTTP health and latency SLOs.", DependsOn: []string{"canary"}},
				{ID: "promote", Title: "Promote 100%", Status: "pending", Duration: "0s", Detail: "Shift remaining traffic to v2.4.0.", DependsOn: []string{"smoke"}},
			},
		},
		{
			Release: "v2.4.0",
			Phase:   "canary",
			Steps: []stepSnapshot{
				{ID: "preflight", Title: "Preflight Checks", Status: "succeeded", Duration: "0.4s", Detail: "Cluster quotas and manifests verified.", DependsOn: []string{}},
				{ID: "canary", Title: "Deploy Canary", Status: "running", Duration: "1.1s", Detail: "Rolling out 2/2 canary replicas.", DependsOn: []string{"preflight"}},
				{ID: "smoke", Title: "Smoke Tests", Status: "pending", Duration: "0s", Detail: "Waiting for canary pods to become ready.", DependsOn: []string{"canary"}},
				{ID: "promote", Title: "Promote 100%", Status: "pending", Duration: "0s", Detail: "Shift remaining traffic to v2.4.0.", DependsOn: []string{"smoke"}},
			},
		},
		{
			Release: "v2.4.0",
			Phase:   "verifying",
			Steps: []stepSnapshot{
				{ID: "preflight", Title: "Preflight Checks", Status: "succeeded", Duration: "0.4s", Detail: "Cluster quotas and manifests verified.", DependsOn: []string{}},
				{ID: "canary", Title: "Deploy Canary", Status: "succeeded", Duration: "1.8s", Detail: "Canary replicas healthy.", DependsOn: []string{"preflight"}},
				{ID: "smoke", Title: "Smoke Tests", Status: "running", Duration: "0.7s", Detail: "Executing 14 synthetic endpoint probes.", DependsOn: []string{"canary"}},
				{ID: "promote", Title: "Promote 100%", Status: "pending", Duration: "0s", Detail: "Shift remaining traffic to v2.4.0.", DependsOn: []string{"smoke"}},
			},
		},
		{
			Release: "v2.4.0",
			Phase:   "complete",
			Steps: []stepSnapshot{
				{ID: "preflight", Title: "Preflight Checks", Status: "succeeded", Duration: "0.4s", Detail: "Cluster quotas and manifests verified.", DependsOn: []string{}},
				{ID: "canary", Title: "Deploy Canary", Status: "succeeded", Duration: "1.8s", Detail: "Canary replicas healthy.", DependsOn: []string{"preflight"}},
				{ID: "smoke", Title: "Smoke Tests", Status: "succeeded", Duration: "1.3s", Detail: "All 14 endpoint probes passed.", DependsOn: []string{"canary"}},
				{ID: "promote", Title: "Promote 100%", Status: "succeeded", Duration: "0.9s", Detail: "100% traffic served by v2.4.0.", DependsOn: []string{"smoke"}},
			},
		},
	}
}

func streamRollout(ctx context.Context, pub *tui.LivePublisher, stages []rolloutSnapshot, interval time.Duration) error {
	if len(stages) == 0 {
		return nil
	}
	// Reserve a sequence number ahead of time to illustrate monotonic guarding:
	// if a newer snapshot publishes first, PublishSeq drops the stale snapshot.
	staleSeq := pub.NextSeq()

	for _, snap := range stages[1:] {
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}

		normalized, err := core.LoadObject(snap)
		if err != nil {
			return fmt.Errorf("normalize snapshot: %w", err)
		}
		pub.Publish(normalized)
	}

	// Attempting to publish with an older reserved sequence is safely ignored.
	if staleNorm, err := core.LoadObject(stages[0]); err == nil {
		pub.PublishSeq(staleSeq, staleNorm)
	}
	return nil
}

func rolloutTUIConfig(theme string, noColor bool, schema *tui.DisplaySchema) tui.Config {
	cfg := tui.DefaultConfig()
	cfg.AppName = "live-rollout"
	cfg.ThemeName = theme
	cfg.NoColor = noColor
	cfg.DisplaySchema = schema
	cfg.SummaryFooter = "Press Enter to inspect a step, q to quit silently, or p to print & exit"
	return cfg
}

func runLiveRollout(
	ctx context.Context,
	stages []rolloutSnapshot,
	interval time.Duration,
	theme string,
	noColor bool,
	stdout io.Writer,
	stderr io.Writer,
	teaOpts ...tea.ProgramOption,
) error {
	if len(stages) == 0 {
		return errors.New("at least one rollout stage is required")
	}
	initial, err := core.LoadObject(stages[0])
	if err != nil {
		return fmt.Errorf("normalize initial state: %w", err)
	}
	schema := rolloutDisplaySchema()
	cfg := rolloutTUIConfig(theme, noColor, schema)

	err = tui.RunLive(ctx, initial, cfg, func(workCtx context.Context, pub *tui.LivePublisher) error {
		return streamRollout(workCtx, pub, stages, interval)
	}, teaOpts...)
	if err != nil {
		switch {
		case errors.Is(err, tui.ErrCancelled):
			_, _ = fmt.Fprintf(stderr, "%s Live rollout cancelled before completion.\n", tui.StatusGlyph(tui.StatusWarn, noColor))
			return err
		case errors.Is(err, tui.ErrNonInteractive):
			// Fall back cleanly to static rendering in CI or piped shells.
			finalRoot, normErr := core.LoadObject(stages[len(stages)-1])
			if normErr != nil {
				return fmt.Errorf("normalize fallback state: %w", normErr)
			}
			_, _ = fmt.Fprintf(stderr, "%s Non-interactive terminal detected; rendering static final rollout graph.\n", tui.StatusGlyph(tui.StatusInfo, noColor))
			_, _ = fmt.Fprint(stdout, tui.Render(finalRoot, tui.FormatAuto, tui.TableOptions{
				Width:   100,
				NoColor: noColor,
				Schema:  schema,
			}))
			return nil
		default:
			return err
		}
	}

	// Write status diagnostics to stderr so stdout stays clean on q (silent quit) and p (print & exit).
	_, _ = fmt.Fprintf(stderr, "%s Rollout %s completed.\n", tui.StatusGlyph(tui.StatusOK, noColor), stages[len(stages)-1].Release)
	return nil
}

func main() {
	os.Exit(runMain())
}

func runMain() int {
	snapshot := flag.Bool("snapshot", false, "render a deterministic TUI snapshot and exit")
	interval := flag.Duration("interval", 750*time.Millisecond, "delay between simulated live updates")
	noColor := flag.Bool("no-color", false, "disable ANSI colors")
	theme := flag.String("theme", "midnight", "theme name (midnight, dark, warm, cool)")
	flag.Parse()

	stages := rolloutStages()
	if *snapshot {
		finalRoot, err := core.LoadObject(stages[len(stages)-1])
		if err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "failed to normalize rollout snapshot: %v\n", err)
			return 1
		}
		cfg := rolloutTUIConfig(*theme, true, rolloutDisplaySchema())
		cfg.Width = 104
		cfg.Height = 24
		_, _ = fmt.Fprint(os.Stdout, tui.RenderSnapshot(finalRoot, cfg))
		return 0
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := runLiveRollout(ctx, stages, *interval, *theme, *noColor, os.Stdout, os.Stderr); err != nil {
		if errors.Is(err, tui.ErrCancelled) {
			return 0
		}
		_, _ = fmt.Fprintf(os.Stderr, "%s %v\n", tui.StatusGlyph(tui.StatusFail, *noColor), err)
		return 1
	}
	return 0
}
