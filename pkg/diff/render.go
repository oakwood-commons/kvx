package diff

import (
	"encoding/json"
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	runewidth "github.com/mattn/go-runewidth"

	"github.com/oakwood-commons/kvx/internal/ui"
)

// RenderOptions configures static terminal rendering of a diff Report.
type RenderOptions struct {
	// NoColor disables ANSI escape styling in rendered output.
	NoColor bool
	// Width optionally caps line width in display columns (0 means unlimited).
	Width int
	// ThemeName selects a named kvx theme without mutating global theme state.
	ThemeName string
	// AddedColor overrides the "+" color (defaults to CurrentTheme().StatusSuccess).
	AddedColor color.Color
	// ModifiedColor overrides the "~" color (defaults to CurrentTheme().StatusColor).
	ModifiedColor color.Color
	// RemovedColor overrides the "-" color (defaults to CurrentTheme().StatusError).
	RemovedColor color.Color
	// UnchangedColor overrides the "=" color (defaults to CurrentTheme().FooterFG).
	UnchangedColor color.Color
	// HeaderColor overrides group/report header color (defaults to CurrentTheme().HeaderFG).
	HeaderColor color.Color
	// KeyColor overrides path color (defaults to CurrentTheme().KeyColor).
	KeyColor color.Color
	// MutedColor overrides separator and detail text color (defaults to CurrentTheme().FooterFG).
	MutedColor color.Color
}

type renderStyles struct {
	noColor   bool
	header    lipgloss.Style
	group     lipgloss.Style
	path      lipgloss.Style
	added     lipgloss.Style
	modified  lipgloss.Style
	removed   lipgloss.Style
	unchanged lipgloss.Style
	muted     lipgloss.Style
}

func buildRenderStyles(opts RenderOptions) renderStyles {
	if opts.NoColor {
		return renderStyles{noColor: true}
	}

	th := ui.CurrentTheme()
	if strings.TrimSpace(opts.ThemeName) != "" {
		if named, ok := ui.GetTheme(strings.TrimSpace(opts.ThemeName)); ok {
			th = named
		}
	}

	pick := func(override, fallback color.Color) color.Color {
		if override != nil {
			return override
		}
		return fallback
	}

	addedC := pick(opts.AddedColor, th.StatusSuccess)
	modifiedC := pick(opts.ModifiedColor, th.StatusColor)
	removedC := pick(opts.RemovedColor, th.StatusError)
	unchangedC := pick(opts.UnchangedColor, th.FooterFG)
	headerC := pick(opts.HeaderColor, th.HeaderFG)
	keyC := pick(opts.KeyColor, th.KeyColor)
	mutedC := pick(opts.MutedColor, th.FooterFG)

	styleWith := func(c color.Color, bold bool) lipgloss.Style {
		s := lipgloss.NewStyle()
		if c != nil {
			s = s.Foreground(c)
		}
		if bold {
			s = s.Bold(true)
		}
		return s
	}

	return renderStyles{
		header:    styleWith(headerC, true),
		group:     styleWith(headerC, true),
		path:      styleWith(keyC, false),
		added:     styleWith(addedC, false),
		modified:  styleWith(modifiedC, false),
		removed:   styleWith(removedC, false),
		unchanged: styleWith(unchangedC, false),
		muted:     styleWith(mutedC, false),
	}
}

func (s renderStyles) apply(st lipgloss.Style, text string) string {
	if s.noColor || text == "" {
		return text
	}
	return st.Render(text)
}

// Render formats a diff Report as grouped, theme-styled text with a summary footer.
func Render(report *Report, opts RenderOptions) string {
	st := buildRenderStyles(opts)
	var lines []string

	if report == nil {
		return st.apply(st.muted, "No differences found.") + "\n"
	}

	if hdr := formatReportHeader(report, st); hdr != "" {
		lines = append(lines, clampLine(hdr, opts.Width, opts.NoColor))
		lines = append(lines, "")
	}

	if len(report.Entries) == 0 {
		lines = append(lines, clampLine(st.apply(st.muted, "No differences found."), opts.Width, opts.NoColor))
		return strings.Join(lines, "\n") + "\n"
	}

	ungrouped, groupOrder, grouped := partitionByGroup(report.Entries)

	if len(ungrouped) > 0 {
		for _, e := range ungrouped {
			lines = append(lines, renderEntryLine(e, "", st, opts.Width, opts.NoColor))
		}
		if len(groupOrder) > 0 {
			lines = append(lines, "")
		}
	}

	for i, grp := range groupOrder {
		lines = append(lines, clampLine(st.apply(st.group, grp), opts.Width, opts.NoColor))
		for _, e := range grouped[grp] {
			lines = append(lines, renderEntryLine(e, "  ", st, opts.Width, opts.NoColor))
		}
		if i < len(groupOrder)-1 {
			lines = append(lines, "")
		}
	}

	lines = append(lines, "")
	lines = append(lines, clampLine(renderSummaryFooter(report.Summary, st), opts.Width, opts.NoColor))

	return strings.Join(lines, "\n") + "\n"
}

func formatReportHeader(report *Report, st renderStyles) string {
	left := escapeControlChars(strings.TrimSpace(report.LeftRef))
	right := escapeControlChars(strings.TrimSpace(report.RightRef))
	if left == "" && right == "" {
		return ""
	}
	if left == "" {
		left = "(left)"
	}
	if right == "" {
		right = "(right)"
	}
	prefix := "Diff"
	if k := escapeControlChars(strings.TrimSpace(report.Kind)); k != "" && k != defaultReportKind {
		prefix = fmt.Sprintf("Diff (%s)", k)
	}
	return st.apply(st.header, prefix+": ") +
		st.apply(st.removed, left) +
		st.apply(st.muted, " -> ") +
		st.apply(st.added, right)
}

func partitionByGroup(entries []Entry) ([]Entry, []string, map[string][]Entry) {
	var ungrouped []Entry
	var groupOrder []string
	grouped := make(map[string][]Entry)

	for _, e := range entries {
		g := escapeControlChars(strings.TrimSpace(e.Group))
		if g == "" {
			ungrouped = append(ungrouped, e)
			continue
		}
		if _, exists := grouped[g]; !exists {
			groupOrder = append(groupOrder, g)
		}
		grouped[g] = append(grouped[g], e)
	}
	return ungrouped, groupOrder, grouped
}

func renderEntryLine(e Entry, indent string, st renderStyles, width int, noColor bool) string {
	sym := "="
	symStyle := st.unchanged
	switch e.Kind {
	case ChangeAdded:
		sym = "+"
		symStyle = st.added
	case ChangeRemoved:
		sym = "-"
		symStyle = st.removed
	case ChangeModified:
		sym = "~"
		symStyle = st.modified
	case ChangeUnchanged:
		sym = "="
		symStyle = st.unchanged
	}

	var valuePart string
	switch e.Kind {
	case ChangeAdded:
		valuePart = st.apply(st.added, FormatInlineValue(e.After))
	case ChangeRemoved:
		valuePart = st.apply(st.removed, FormatInlineValue(e.Before))
	case ChangeModified:
		valuePart = st.apply(st.removed, FormatInlineValue(e.Before)) +
			st.apply(st.muted, " -> ") +
			st.apply(st.added, FormatInlineValue(e.After))
	case ChangeUnchanged:
		val := e.After
		if val == nil && e.Before != nil {
			val = e.Before
		}
		valuePart = st.apply(st.unchanged, FormatInlineValue(val))
	}

	detailPart := ""
	if trimmedDetail := strings.TrimSpace(e.Detail); trimmedDetail != "" {
		detailPart = st.apply(st.muted, " ("+escapeControlChars(trimmedDetail)+")")
	}

	line := indent +
		st.apply(symStyle, sym) + " " +
		st.apply(st.path, escapeControlChars(e.Path)) +
		st.apply(st.muted, ": ") +
		valuePart +
		detailPart

	return clampLine(line, width, noColor)
}

func renderSummaryFooter(sum Summary, st renderStyles) string {
	changes := sum.Added + sum.Modified + sum.Removed
	noun := "changes"
	if changes == 1 {
		noun = "change"
	}

	parts := []string{
		st.apply(st.added, fmt.Sprintf("+%d added", sum.Added)),
		st.apply(st.modified, fmt.Sprintf("~%d modified", sum.Modified)),
		st.apply(st.removed, fmt.Sprintf("-%d removed", sum.Removed)),
	}
	if sum.Unchanged > 0 {
		parts = append(parts, st.apply(st.unchanged, fmt.Sprintf("=%d unchanged", sum.Unchanged)))
	}

	return st.apply(st.header, fmt.Sprintf("Summary: %d %s", changes, noun)) +
		st.apply(st.muted, " (") +
		strings.Join(parts, st.apply(st.muted, ", ")) +
		st.apply(st.muted, ")")
}

// FormatInlineValue formats any normalized diff value on a single line,
// quoting strings so string-vs-number/boolean type differences remain visible.
func FormatInlineValue(v any) string {
	if v == nil {
		return "null"
	}
	switch val := v.(type) {
	case string:
		return strconv.Quote(val)
	case bool:
		return strconv.FormatBool(val)
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(val)
	case float32:
		return strconv.FormatFloat(float64(val), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	default:
		if b, err := json.Marshal(val); err == nil {
			return escapeControlChars(string(b))
		}
		return escapeControlChars(fmt.Sprint(val))
	}
}

// escapeControlChars replaces terminal control runes (C0, DEL, and C1) and
// invalid UTF-8 bytes with visible Go escape sequences so untrusted keys,
// group headings, refs, or details cannot inject ANSI/OSC escape sequences.
func escapeControlChars(s string) string {
	needsEscape := !utf8.ValidString(s)
	if !needsEscape {
		for _, r := range s {
			if unicode.IsControl(r) {
				needsEscape = true
				break
			}
		}
	}
	if !needsEscape {
		return s
	}

	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			fmt.Fprintf(&b, "\\x%02x", s[i])
			i++
			continue
		}
		if unicode.IsControl(r) {
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
			i += size
			continue
		}
		b.WriteRune(r)
		i += size
	}
	return b.String()
}

func clampLine(line string, width int, noColor bool) string {
	if width <= 0 {
		return line
	}
	if noColor {
		if runewidth.StringWidth(line) <= width {
			return line
		}
		if width <= 3 {
			return runewidth.Truncate(line, width, "")
		}
		return runewidth.Truncate(line, width-3, "") + "..."
	}
	if lipgloss.Width(line) <= width {
		return line
	}
	return clampANSIWithEllipsis(line, width)
}

func clampANSIWithEllipsis(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	target := maxWidth - 3
	if target < 0 {
		target = maxWidth
	}

	var out strings.Builder
	vis := 0
	const (
		stNorm = iota
		stEsc
		stCSI
		stOSC
		stOSCEsc
	)
	state := stNorm
	truncated := false
	sawESC := false

	for _, r := range s {
		switch state {
		case stNorm:
			if r == 0x1b {
				sawESC = true
				state = stEsc
				out.WriteRune(r)
				continue
			}
			rw := runewidth.RuneWidth(r)
			if truncated || vis+rw > target {
				truncated = true
				continue
			}
			out.WriteRune(r)
			vis += rw
		case stEsc:
			out.WriteRune(r)
			switch r {
			case '[':
				state = stCSI
			case ']':
				state = stOSC
			default:
				state = stNorm
			}
		case stCSI:
			out.WriteRune(r)
			if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
				state = stNorm
			}
		case stOSC:
			out.WriteRune(r)
			switch r {
			case 0x1b:
				state = stOSCEsc
			case 0x07:
				state = stNorm
			}
		case stOSCEsc:
			out.WriteRune(r)
			if r == '\\' {
				state = stNorm
			} else {
				state = stOSC
			}
		}
	}

	if truncated && maxWidth > 3 {
		if sawESC {
			out.WriteString("\x1b[0m...")
		} else {
			out.WriteString("...")
		}
	}
	return out.String()
}
