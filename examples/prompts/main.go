// Example: Inline non-alt-screen prompts, status glyphs, and empty states.
//
// Demonstrates pkg/tui inline prompt helpers (SelectOne, PromptText,
// PromptSecret, Confirm) alongside StatusGlyph, RenderEmptyState, and clean
// ErrCancelled / ErrNonInteractive handling.
//
// Run interactively in a terminal:
//
//	go run ./examples/prompts
//
// Run a deterministic scripted demo without a TTY (CI-safe):
//
//	go run ./examples/prompts -demo
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/oakwood-commons/kvx/pkg/tui"
)

type rolloutAnswers struct {
	Environment string
	Namespace   string
	TokenLen    int
	Confirmed   bool
}

type promptIO struct {
	selectIn  io.Reader
	textIn    io.Reader
	secretIn  io.Reader
	confirmIn io.Reader
	out       io.Writer
}

func runPrompts(ctx context.Context, theme string, noColor bool, pio *promptIO) (rolloutAnswers, error) {
	baseOpts := []tui.PromptOption{
		tui.WithPromptNoColor(noColor),
		tui.WithPromptWidth(80),
	}
	if theme != "" {
		baseOpts = append(baseOpts, tui.WithPromptThemeName(theme))
	}

	withIO := func(r io.Reader, extra ...tui.PromptOption) []tui.PromptOption {
		opts := make([]tui.PromptOption, 0, len(baseOpts)+len(extra)+1)
		opts = append(opts, baseOpts...)
		if pio != nil {
			opts = append(opts, tui.WithPromptIO(r, pio.out))
		}
		opts = append(opts, extra...)
		return opts
	}

	var selectIn, textIn, secretIn, confirmIn io.Reader
	if pio != nil {
		selectIn = pio.selectIn
		textIn = pio.textIn
		secretIn = pio.secretIn
		confirmIn = pio.confirmIn
	}

	// 1. Single-select picker with optional type-to-filter.
	env, err := tui.SelectOne(
		ctx,
		"Target environment",
		[]tui.SelectOption{
			{Label: "Staging", Value: "staging", Description: "Pre-production cluster"},
			{Label: "Production (US)", Value: "prod-us", Description: "Primary regional cluster"},
			{Label: "Production (EU)", Value: "prod-eu", Description: "Secondary regional cluster"},
		},
		withIO(
			selectIn,
			tui.WithPromptDefault("staging"),
			tui.WithPromptFilter(true),
			tui.WithPromptMaxVisible(6),
			tui.WithPromptPlaceholder("type to filter environments"),
		)...,
	)
	if err != nil {
		return rolloutAnswers{}, err
	}

	// 2. Single-line text prompt with default value and inline validation.
	namespace, err := tui.PromptText(
		ctx,
		"Namespace",
		withIO(
			textIn,
			tui.WithPromptDefault("default"),
			tui.WithPromptPlaceholder("e.g. payments"),
			tui.WithPromptValidate(func(v string) error {
				if strings.ContainsAny(v, " \t") {
					return errors.New("namespace cannot contain whitespace")
				}
				return nil
			}),
		)...,
	)
	if err != nil {
		return rolloutAnswers{}, err
	}

	// 3. Masked secret prompt with confirmation pass and validation.
	token, err := tui.PromptSecret(
		ctx,
		"Registry token",
		withIO(
			secretIn,
			tui.WithPromptMask('*'),
			tui.WithPromptRequireConfirm(true),
			tui.WithPromptConfirmLabel("Confirm registry token"),
			tui.WithPromptValidate(func(v string) error {
				if len(v) < 8 {
					return errors.New("token must be at least 8 characters")
				}
				return nil
			}),
		)...,
	)
	if err != nil {
		return rolloutAnswers{}, err
	}

	// 4. Inline [y/N] confirmation prompt.
	confirmed, err := tui.Confirm(
		ctx,
		fmt.Sprintf("Deploy to %s/%s?", env, namespace),
		withIO(confirmIn, tui.WithPromptDefaultConfirm(false))...,
	)
	if err != nil {
		return rolloutAnswers{}, err
	}

	return rolloutAnswers{
		Environment: env,
		Namespace:   namespace,
		TokenLen:    len(token),
		Confirmed:   confirmed,
	}, nil
}

func renderStatusSummary(w io.Writer, ans rolloutAnswers, theme string, noColor bool) {
	if !ans.Confirmed {
		_, _ = fmt.Fprint(w, tui.RenderEmptyState(
			"No rollout scheduled",
			"Re-run and confirm [y] when ready, or pass -demo for a scripted preview.",
			tui.WithEmptyStateStatus(tui.StatusSkip),
			tui.WithEmptyStateThemeName(theme),
			tui.WithEmptyStateNoColor(noColor),
			tui.WithEmptyStateWidth(76),
		))
		return
	}

	_, _ = fmt.Fprintf(w, "%s Target: %s/%s\n", tui.StatusGlyph(tui.StatusOK, noColor), ans.Environment, ans.Namespace)
	_, _ = fmt.Fprintf(w, "%s Credentials verified (%d chars, redacted)\n", tui.StatusGlyph(tui.StatusInfo, noColor), ans.TokenLen)
	_, _ = fmt.Fprintf(w, "%s Dry-run checks skipped in example\n", tui.StatusGlyph(tui.StatusWarn, noColor))
}

func main() {
	os.Exit(runMain())
}

func runMain() int {
	demo := flag.Bool("demo", false, "run a scripted non-TTY demo via tui.WithPromptIO")
	noColor := flag.Bool("no-color", false, "disable ANSI colors and use ASCII status glyphs")
	theme := flag.String("theme", "midnight", "theme name (midnight, dark, warm, cool)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	var pio *promptIO
	var demoOut bytes.Buffer
	if *demo {
		pio = &promptIO{
			selectIn:  strings.NewReader("prod-us\r"),
			textIn:    strings.NewReader("checkout\r"),
			secretIn:  strings.NewReader("s3cr3t-token\rs3cr3t-token\r"),
			confirmIn: strings.NewReader("y"),
			out:       &demoOut,
		}
	}

	ans, err := runPrompts(ctx, *theme, *noColor, pio)
	if *demo {
		_, _ = fmt.Fprint(os.Stdout, demoOut.String())
	}
	if err != nil {
		switch {
		case errors.Is(err, tui.ErrCancelled):
			_, _ = fmt.Fprintf(os.Stderr, "%s Prompt cancelled.\n", tui.StatusGlyph(tui.StatusWarn, *noColor))
			return 0
		case errors.Is(err, tui.ErrNonInteractive):
			_, _ = fmt.Fprint(os.Stderr, tui.RenderEmptyState(
				"Interactive terminal required",
				"Run in an interactive TTY, or pass -demo for a scripted preview.",
				tui.WithEmptyStateStatus(tui.StatusFail),
				tui.WithEmptyStateThemeName(*theme),
				tui.WithEmptyStateNoColor(*noColor),
				tui.WithEmptyStateWidth(76),
			))
			return 1
		default:
			_, _ = fmt.Fprintf(os.Stderr, "%s %v\n", tui.StatusGlyph(tui.StatusFail, *noColor), err)
			return 1
		}
	}

	renderStatusSummary(os.Stdout, ans, *theme, *noColor)
	return 0
}
