package tui

import (
	"image/color"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/oakwood-commons/kvx/internal/ui"
)

// StatusKind identifies a semantic status state for single-cell glyph rendering.
type StatusKind string

const (
	// StatusOK indicates a successful, healthy, or passed state.
	StatusOK StatusKind = "ok"
	// StatusFail indicates a failed or error state.
	StatusFail StatusKind = "fail"
	// StatusWarn indicates a warning or degraded state.
	StatusWarn StatusKind = "warn"
	// StatusSkip indicates a skipped, neutral, or pending state.
	StatusSkip StatusKind = "skip"
	// StatusInfo indicates an informational state.
	StatusInfo StatusKind = "info"
)

// StatusGlyph returns a standardized status glyph for kind.
// When noColor is false, it returns a single-cell-width Unicode glyph
// (lipgloss.Width == 1) avoiding ambiguous-width emoji.
// When noColor is true, it returns a pure-ASCII bracketed label such as "[ok]".
func StatusGlyph(kind StatusKind, noColor bool) string {
	if noColor {
		switch kind {
		case StatusOK:
			return "[ok]"
		case StatusFail:
			return "[fail]"
		case StatusWarn:
			return "[warn]"
		case StatusSkip:
			return "[skip]"
		case StatusInfo:
			return "[info]"
		default:
			return "[?]"
		}
	}
	switch kind {
	case StatusOK:
		return "✓"
	case StatusFail:
		return "✗"
	case StatusWarn:
		return "!"
	case StatusSkip:
		return "○"
	case StatusInfo:
		return "i"
	default:
		return "?"
	}
}

type emptyStateConfig struct {
	noColor   bool
	hasTheme  bool
	theme     Theme
	themeName string
	width     int
	hasStatus bool
	status    StatusKind
}

// EmptyStateOption configures RenderEmptyState rendering.
type EmptyStateOption func(*emptyStateConfig)

// WithEmptyStateNoColor disables ANSI color/style formatting when noColor is true
// and selects pure-ASCII glyph fallbacks when a status glyph is enabled.
func WithEmptyStateNoColor(noColor bool) EmptyStateOption {
	return func(cfg *emptyStateConfig) {
		cfg.noColor = noColor
	}
}

// WithEmptyStateTheme overrides the theme for a single RenderEmptyState call
// without mutating global theme state.
func WithEmptyStateTheme(theme Theme) EmptyStateOption {
	return func(cfg *emptyStateConfig) {
		cfg.hasTheme = true
		cfg.theme = theme
	}
}

// WithEmptyStateThemeName selects a named theme preset (for example, "dark",
// "warm", "cool") for a single RenderEmptyState call without mutating global
// theme state.
func WithEmptyStateThemeName(name string) EmptyStateOption {
	return func(cfg *emptyStateConfig) {
		cfg.themeName = name
	}
}

// WithEmptyStateWidth sets an optional maximum line width in terminal columns.
// When width > 0, title and hint lines wrap cleanly to fit within width.
func WithEmptyStateWidth(width int) EmptyStateOption {
	return func(cfg *emptyStateConfig) {
		cfg.width = width
	}
}

// WithEmptyStateStatus prepends a semantic StatusGlyph to the empty-state title.
func WithEmptyStateStatus(kind StatusKind) EmptyStateOption {
	return func(cfg *emptyStateConfig) {
		cfg.hasStatus = true
		cfg.status = kind
	}
}

func resolveEmptyStateTheme(cfg emptyStateConfig) Theme {
	if cfg.hasTheme {
		return cfg.theme
	}
	if name := strings.TrimSpace(cfg.themeName); name != "" {
		// Ensure embedded presets are populated on cold start before looking up by name.
		_ = ui.DefaultTheme()
		if named, ok := ui.GetTheme(name); ok {
			return named
		}
	}
	return ui.CurrentTheme()
}

func statusColorForKind(kind StatusKind, th Theme) color.Color {
	switch kind {
	case StatusOK:
		return th.StatusSuccess
	case StatusFail:
		return th.StatusError
	case StatusWarn:
		return th.StatusColor
	case StatusSkip:
		if th.HelpValue != nil {
			return th.HelpValue
		}
		return th.FooterFG
	case StatusInfo:
		return th.StatusColor
	default:
		return th.StatusColor
	}
}

func sanitizeEmptyStateText(s string) string {
	if s == "" {
		return ""
	}
	stripped := ansi.Strip(s)
	var b strings.Builder
	b.Grow(len(stripped))
	runes := []rune(stripped)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\r':
			if i+1 < len(runes) && runes[i+1] == '\n' {
				i++
			}
			b.WriteByte('\n')
		case r == '\n':
			b.WriteByte('\n')
		case r == '\t':
			b.WriteByte(' ')
		case unicode.IsControl(r):
			// Drop non-printable control characters.
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func wrapEmptyStateParagraphs(text string, maxWidth int) []string {
	paragraphs := strings.Split(text, "\n")
	lines := make([]string, 0, len(paragraphs))
	for _, p := range paragraphs {
		if maxWidth > 0 && p != "" {
			wrapped := ansi.Wrap(p, maxWidth, "")
			for _, line := range strings.Split(wrapped, "\n") {
				if lipgloss.Width(line) > maxWidth {
					line = ansi.Truncate(line, maxWidth, "")
				}
				lines = append(lines, line)
			}
		} else {
			lines = append(lines, p)
		}
	}
	return lines
}

// RenderEmptyState formats a theme-aware, NoColor-safe empty-state message with
// an optional next-step hint for human-readable CLI output.
// If title is empty or whitespace-only, it defaults to "No items".
// The returned string always ends with a trailing newline.
func RenderEmptyState(title, hint string, opts ...EmptyStateOption) string {
	var cfg emptyStateConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	title = strings.TrimSpace(sanitizeEmptyStateText(title))
	if title == "" {
		title = "No items"
	}
	hint = strings.TrimSpace(sanitizeEmptyStateText(hint))

	var titleStyle, hintStyle, glyphStyle lipgloss.Style
	if !cfg.noColor {
		th := resolveEmptyStateTheme(cfg)
		titleStyle = lipgloss.NewStyle().Bold(true)
		if th.KeyColor != nil {
			titleStyle = titleStyle.Foreground(th.KeyColor)
		} else if th.HeaderFG != nil {
			titleStyle = titleStyle.Foreground(th.HeaderFG)
		}

		hintStyle = lipgloss.NewStyle()
		if th.HelpValue != nil {
			hintStyle = hintStyle.Foreground(th.HelpValue)
		} else if th.FooterFG != nil {
			hintStyle = hintStyle.Foreground(th.FooterFG)
		}

		if cfg.hasStatus {
			glyphStyle = lipgloss.NewStyle().Bold(true)
			if c := statusColorForKind(cfg.status, th); c != nil {
				glyphStyle = glyphStyle.Foreground(c)
			}
		}
	}

	var outLines []string
	if cfg.hasStatus {
		glyph := StatusGlyph(cfg.status, cfg.noColor)
		prefixPlain := glyph + " "
		prefixW := lipgloss.Width(prefixPlain)
		if cfg.width > 0 && cfg.width <= prefixW {
			for _, line := range wrapEmptyStateParagraphs(prefixPlain+title, cfg.width) {
				if line == "" {
					outLines = append(outLines, "")
					continue
				}
				if !cfg.noColor {
					line = titleStyle.Render(line)
				}
				outLines = append(outLines, line)
			}
		} else {
			avail := 0
			if cfg.width > 0 {
				avail = cfg.width - prefixW
			}
			wrappedTitle := wrapEmptyStateParagraphs(title, avail)
			styledGlyph := glyph
			if !cfg.noColor {
				styledGlyph = glyphStyle.Render(glyph)
			}
			contIndent := strings.Repeat(" ", prefixW)
			for i, line := range wrappedTitle {
				if i > 0 && line == "" {
					outLines = append(outLines, "")
					continue
				}
				rendered := line
				if !cfg.noColor && line != "" {
					rendered = titleStyle.Render(line)
				}
				if i == 0 {
					if rendered == "" {
						outLines = append(outLines, styledGlyph)
					} else {
						outLines = append(outLines, styledGlyph+" "+rendered)
					}
				} else {
					outLines = append(outLines, contIndent+rendered)
				}
			}
		}
	} else {
		for _, line := range wrapEmptyStateParagraphs(title, cfg.width) {
			if line == "" {
				outLines = append(outLines, "")
				continue
			}
			if !cfg.noColor {
				line = titleStyle.Render(line)
			}
			outLines = append(outLines, line)
		}
	}

	if hint != "" {
		indent := "  "
		avail := 0
		if cfg.width > 0 {
			if cfg.width > len(indent) {
				avail = cfg.width - len(indent)
			} else {
				indent = ""
				avail = cfg.width
			}
		}
		for _, line := range wrapEmptyStateParagraphs(hint, avail) {
			if !cfg.noColor && line != "" {
				line = hintStyle.Render(line)
			}
			if line == "" {
				outLines = append(outLines, "")
			} else {
				outLines = append(outLines, indent+line)
			}
		}
	}

	return strings.Join(outLines, "\n") + "\n"
}
