package tui

import (
	"context"
	"io"

	"github.com/oakwood-commons/kvx/internal/ui"
)

var (
	// ErrCancelled is returned when an inline prompt is aborted via Esc, Ctrl+C, or context cancellation,
	// or when RunLive exits early before background work completes or its context is cancelled.
	ErrCancelled = ui.ErrPromptCancelled
	// ErrNonInteractive is returned when interactive terminal I/O is unavailable
	// and no custom I/O or bypass option (WithPromptIO, Config.NoTTYGuard, or custom
	// tea.ProgramOption) was supplied.
	ErrNonInteractive = ui.ErrPromptNonInteractive
	// ErrEmptyOptions is returned when SelectOne is invoked with zero selectable options.
	ErrEmptyOptions = ui.ErrPromptEmptyOptions
)

// Theme defines colors and styles used across kvx views and inline prompts.
type Theme = ui.Theme

// PromptValidateFunc validates user input in PromptText or PromptSecret.
// Returning a non-nil error keeps the prompt active and displays the error inline.
type PromptValidateFunc = ui.PromptValidateFunc

// SelectOption represents a single choice in SelectOne.
type SelectOption struct {
	// Label is the human-readable option text displayed in the picker and final 1-line summary.
	// Falls back to Value when empty.
	Label string
	// Value is the string returned by SelectOne when this option is chosen.
	Value string
	// Description is optional secondary detail rendered alongside Label while picking.
	Description string
}

// PromptOption configures an inline non-alt-screen prompt call.
type PromptOption func(*ui.PromptConfig)

// WithPromptIO injects custom input and/or output streams for an inline prompt.
// Supplying a non-nil in reader bypasses the stdin terminal check so unit tests
// and custom I/O callers run deterministically without allocating an OS PTY.
//
// On every prompt exit (submission, Esc/Ctrl+C, or context cancellation), active
// reads on supported blocking readers are interrupted and drained before returning:
// non-destructively via epoll/kqueue (Unix *os.File pipes/sockets), Cancel() bool,
// or SetReadDeadline(time.Now()), and destructively via single-prompt ownership of
// *io.PipeReader (closed on completion or CloseWithError(ErrCancelled) on cancel).
func WithPromptIO(in io.Reader, out io.Writer) PromptOption {
	return func(cfg *ui.PromptConfig) {
		if in != nil {
			cfg.Input = in
		}
		if out != nil {
			cfg.Output = out
		}
	}
}

// WithPromptNoColor disables ANSI color/style SGR formatting when noColor is true
// (and emits zero ANSI escape sequences in model views and non-TTY WithPromptIO writers).
func WithPromptNoColor(noColor bool) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.NoColor = noColor
	}
}

// WithPromptTheme overrides the theme for a single prompt call without mutating global theme state.
func WithPromptTheme(theme Theme) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.HasTheme = true
		cfg.Theme = theme
	}
}

// WithPromptThemeName selects a named theme (for example, "dark", "midnight", "warm", "cool")
// for a single prompt call without mutating global theme state.
func WithPromptThemeName(name string) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.ThemeName = name
	}
}

// WithPromptKeyMode sets the keybinding mode ("vim", "emacs", or "function").
func WithPromptKeyMode(mode string) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.KeyMode = ui.KeyMode(mode)
	}
}

// WithPromptWidth sets an explicit line width budget in terminal columns.
func WithPromptWidth(width int) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.Width = width
	}
}

// WithPromptHeight sets an explicit terminal height budget in rows (used to bound SelectOne visible options).
func WithPromptHeight(height int) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.Height = height
	}
}

// WithPromptDefaultConfirm sets the default boolean choice for Confirm
// (true renders [Y/n], false renders [y/N]).
func WithPromptDefaultConfirm(defaultYes bool) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.DefaultConfirm = defaultYes
	}
}

// WithPromptDefault sets the default value for PromptText (submitted on empty Enter)
// or the initially highlighted option (matched by Value, then Label) for SelectOne.
func WithPromptDefault(value string) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.DefaultValue = value
	}
}

// WithPromptPlaceholder sets placeholder hint text for PromptText, PromptSecret, or SelectOne filtering.
func WithPromptPlaceholder(placeholder string) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.Placeholder = placeholder
	}
}

// WithPromptValidate attaches a validation callback to PromptText or PromptSecret.
func WithPromptValidate(fn PromptValidateFunc) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.Validate = fn
	}
}

// WithPromptRequireConfirm requires entering the secret twice in PromptSecret to verify equality.
func WithPromptRequireConfirm(require bool) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.RequireConfirm = require
	}
}

// WithPromptConfirmLabel customizes the second-pass label when WithPromptRequireConfirm(true) is enabled.
func WithPromptConfirmLabel(label string) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.ConfirmLabel = label
	}
}

// WithPromptMask sets the masking rune displayed for each character in PromptSecret (default: '•').
func WithPromptMask(mask rune) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.MaskRune = mask
	}
}

// WithPromptFilter controls type-to-filter in SelectOne.
// When enabled is true, filter input starts focused immediately for type-ahead filtering;
// when enabled is false, filter mode (including '/') is disabled.
func WithPromptFilter(enabled bool) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.AllowFilter = enabled
		cfg.FilterActive = enabled
	}
}

// WithPromptMaxVisible sets the maximum number of options visible at once in SelectOne (default: 8).
func WithPromptMaxVisible(n int) PromptOption {
	return func(cfg *ui.PromptConfig) {
		cfg.MaxVisible = n
	}
}

func applyPromptOptions(opts []PromptOption) ui.PromptConfig {
	cfg := ui.DefaultPromptConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

// Confirm renders an inline non-alt-screen [y/N] or [Y/n] confirmation prompt.
// Returns ErrCancelled on Esc, Ctrl+C, or ctx cancellation, and ErrNonInteractive
// when terminal I/O is unavailable unless custom input is injected via WithPromptIO.
func Confirm(ctx context.Context, label string, opts ...PromptOption) (bool, error) {
	return ui.RunConfirmPrompt(ctx, label, applyPromptOptions(opts))
}

// PromptSecret renders an inline non-alt-screen masked secret prompt with a live
// character-count indicator, optional confirmation re-entry, and optional validation.
func PromptSecret(ctx context.Context, label string, opts ...PromptOption) (string, error) {
	return ui.RunSecretPrompt(ctx, label, applyPromptOptions(opts))
}

// PromptText renders an inline non-alt-screen single-line text prompt with optional
// default value, placeholder, and validation callback.
func PromptText(ctx context.Context, label string, opts ...PromptOption) (string, error) {
	return ui.RunTextPrompt(ctx, label, applyPromptOptions(opts))
}

// SelectOne renders a compact inline non-alt-screen single-select list picker
// (up to 8 visible rows by default, with optional type-to-filter) and leaves a
// clean 1-line summary in scrollback upon selection.
func SelectOne(ctx context.Context, label string, options []SelectOption, opts ...PromptOption) (string, error) {
	uiOpts := make([]ui.PromptSelectOption, len(options))
	for i, opt := range options {
		uiOpts[i] = ui.PromptSelectOption{
			Label:       opt.Label,
			Value:       opt.Value,
			Description: opt.Description,
		}
	}
	return ui.RunSelectPrompt(ctx, label, uiOpts, applyPromptOptions(opts))
}
