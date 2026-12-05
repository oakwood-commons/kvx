package ui

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
)

const (
	defaultPromptWidth      = 80
	defaultPromptHeight     = 24
	defaultSelectMaxVisible = 8
	maxSelectVisibleCap     = 256
	defaultSecretMaskRune   = '•'
	summaryMaskedRuneCount  = 8
	promptEOFFallbackDelay  = 50 * time.Millisecond
	promptReadShutdownWait  = 250 * time.Millisecond
)

var (
	// ErrPromptCancelled indicates that an inline prompt was cancelled via Esc, Ctrl+C, or context cancellation.
	ErrPromptCancelled = errors.New("prompt cancelled")
	// ErrPromptNonInteractive indicates that terminal I/O is unavailable and no custom streams were injected.
	ErrPromptNonInteractive = errors.New("interactive prompt requires a terminal (or custom input via WithPromptIO)")
	// ErrPromptEmptyOptions indicates that SelectOne was called with zero options.
	ErrPromptEmptyOptions = errors.New("select prompt requires at least one option")
)

// PromptValidateFunc validates user input submitted to PromptText or PromptSecret.
// Returning a non-nil error keeps the prompt active for inline retry.
type PromptValidateFunc func(value string) error

// PromptSelectOption represents a single selectable item in SelectOne.
type PromptSelectOption struct {
	Label       string
	Value       string
	Description string
}

// DisplayLabel returns the human-readable text to render for this option.
func (o PromptSelectOption) DisplayLabel() string {
	if o.Label != "" {
		return sanitizePromptDisplay(o.Label)
	}
	return sanitizePromptDisplay(o.Value)
}

// PromptConfig holds configuration shared across inline prompt runners and models.
type PromptConfig struct {
	Input          io.Reader
	Output         io.Writer
	NoColor        bool
	HasTheme       bool
	Theme          Theme
	ThemeName      string
	KeyMode        KeyMode
	Width          int
	Height         int
	DefaultConfirm bool
	DefaultValue   string
	Placeholder    string
	Validate       PromptValidateFunc
	RequireConfirm bool
	ConfirmLabel   string
	MaskRune       rune
	AllowFilter    bool
	FilterActive   bool
	MaxVisible     int
}

// DefaultPromptConfig returns baseline defaults for inline prompts.
func DefaultPromptConfig() PromptConfig {
	return PromptConfig{
		KeyMode:     DefaultKeyMode,
		MaskRune:    defaultSecretMaskRune,
		AllowFilter: true,
		MaxVisible:  defaultSelectMaxVisible,
	}
}

type promptInputEOFMsg struct{}

type promptStyles struct {
	noColor  bool
	prefix   lipgloss.Style
	label    lipgloss.Style
	hint     lipgloss.Style
	value    lipgloss.Style
	selected lipgloss.Style
	success  lipgloss.Style
	errText  lipgloss.Style
}

func buildPromptStyles(cfg PromptConfig) (promptStyles, Theme) {
	if cfg.NoColor {
		return promptStyles{noColor: true}, Theme{}
	}
	th := resolvePromptTheme(cfg)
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
	return promptStyles{
		prefix:   styleWith(th.HeaderFG, true),
		label:    styleWith(th.KeyColor, true),
		hint:     styleWith(th.HelpValue, false),
		value:    styleWith(th.ValueColor, false),
		selected: styleWith(th.StatusColor, true),
		success:  styleWith(th.StatusSuccess, true),
		errText:  styleWith(th.StatusError, false),
	}, th
}

func resolvePromptTheme(cfg PromptConfig) Theme {
	if cfg.HasTheme {
		return cfg.Theme
	}
	if name := strings.TrimSpace(cfg.ThemeName); name != "" {
		// Ensure embedded presets are populated on cold start before looking up by name.
		_ = DefaultTheme()
		if named, ok := GetTheme(name); ok {
			return named
		}
	}
	return CurrentTheme()
}

func sanitizePromptDisplay(s string) string {
	if s == "" {
		return ""
	}
	stripped := ansi.Strip(s)
	var b strings.Builder
	b.Grow(len(stripped))
	for _, r := range stripped {
		switch {
		case r == '\r' || r == '\n' || r == '\t':
			b.WriteByte(' ')
		case unicode.IsControl(r):
			// Drop non-printable control characters.
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func normalizePromptLabel(label, fallback string) string {
	clean := strings.TrimSpace(sanitizePromptDisplay(label))
	if clean == "" {
		return fallback
	}
	return clean
}

func truncatePromptLine(line string, width int, noColor bool) string {
	if noColor {
		line = ansi.Strip(line)
	}
	if width > 0 && ansi.StringWidth(line) > width {
		line = ansi.Truncate(line, width, "…")
	}
	return line
}

func renderPromptSummary(st promptStyles, label, value string, width int) string {
	cleanVal := sanitizePromptDisplay(value)
	check := st.success.Render("✓")
	lbl := st.label.Render(label)
	val := st.value.Render(cleanVal)
	return truncatePromptLine(fmt.Sprintf("%s %s: %s", check, lbl, val), width, st.noColor)
}

func renderPromptErrorLine(st promptStyles, msg string, width int) string {
	clean := sanitizePromptDisplay(msg)
	return truncatePromptLine("  "+st.errText.Render("! "+clean), width, st.noColor)
}

func newPromptTextInput(placeholder string, masked bool, maskRune rune, noColor bool, th Theme) textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = sanitizePromptDisplay(placeholder)
	ti.CharLimit = defaultStatusInputMaxLength
	if masked {
		maskRune = normalizeSecretMaskRune(maskRune)
		ti.EchoMode = textinput.EchoPassword
		ti.EchoCharacter = maskRune
	}
	if noColor {
		ti.SetVirtualCursor(false)
		ti.SetStyles(textinput.Styles{})
	} else {
		styles := textinput.DefaultDarkStyles()
		if th.InputFG != nil {
			styles.Focused.Text = lipgloss.NewStyle().Foreground(th.InputFG)
			styles.Blurred.Text = lipgloss.NewStyle().Foreground(th.InputFG)
		}
		if th.GhostFG != nil {
			styles.Focused.Placeholder = lipgloss.NewStyle().Foreground(th.GhostFG)
			styles.Blurred.Placeholder = lipgloss.NewStyle().Foreground(th.GhostFG)
		}
		ti.SetStyles(styles)
	}
	_ = ti.Focus()
	return ti
}

type graphemeCluster struct {
	text      string
	startRune int
	endRune   int
}

func normalizeSecretMaskRune(r rune) rune {
	if r == 0 || unicode.IsControl(r) || ansi.StringWidth(string(r)) <= 0 {
		return defaultSecretMaskRune
	}
	return r
}

func splitGraphemeClusters(s string) []graphemeCluster {
	if s == "" {
		return nil
	}
	var clusters []graphemeCluster
	runeIdx := 0
	for len(s) > 0 {
		cl, _ := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		if cl == "" {
			_, sz := utf8.DecodeRuneInString(s)
			cl = s[:sz]
		}
		runeLen := utf8.RuneCountInString(cl)
		clusters = append(clusters, graphemeCluster{
			text:      cl,
			startRune: runeIdx,
			endRune:   runeIdx + runeLen,
		})
		runeIdx += runeLen
		s = s[len(cl):]
	}
	return clusters
}

func stringEchoWidth(s string, masked bool, maskRune rune) int {
	if s == "" {
		return 0
	}
	if masked {
		mr := normalizeSecretMaskRune(maskRune)
		return ansi.StringWidth(s) * ansi.StringWidth(string(mr))
	}
	return ansi.StringWidth(s)
}

func echoPromptSlice(s string, masked bool, maskRune rune) string {
	if s == "" || !masked {
		return s
	}
	mr := normalizeSecretMaskRune(maskRune)
	return strings.Repeat(string(mr), ansi.StringWidth(s))
}

func renderColoredPlaceholderWithCursor(ti textinput.Model, ph string) string {
	const cursorSentinel = "\ufffc"
	clusters := splitGraphemeClusters(ph)
	if len(clusters) == 0 {
		return ""
	}
	first := clusters[0].text
	tiPh := ti
	tiPh.Prompt = ""
	tiPh.Placeholder = cursorSentinel
	tiPh.SetWidth(0)
	head := strings.Replace(tiPh.View(), cursorSentinel, first, 1)
	if len(first) >= len(ph) {
		return head
	}
	phStyle := ti.Styles().Blurred.Placeholder
	if ti.Focused() {
		phStyle = ti.Styles().Focused.Placeholder
	}
	return head + phStyle.Render(ph[len(first):])
}

func inputDisplayWidth(ti textinput.Model) int {
	val := ti.Value()
	if val == "" {
		return ansi.StringWidth(ti.Placeholder)
	}
	return stringEchoWidth(val, ti.EchoMode == textinput.EchoPassword, ti.EchoCharacter)
}

// renderBoundedPromptInput renders ti within bodyW columns and computes the
// matching hardware cursor (when noColor disables virtualCursor) from the exact
// same horizontal viewport slice so cursor coordinates never drift from visible text.
func renderBoundedPromptInput(
	ti textinput.Model,
	bodyW, prefixW, rowY, maxTotalW int,
	noColor bool,
) (string, *tea.Cursor) {
	val := ti.Value()
	if val == "" {
		var cur *tea.Cursor
		if noColor && ti.Focused() {
			x := prefixW
			if maxTotalW > 0 && x >= maxTotalW {
				x = max(0, maxTotalW-1)
			}
			cur = tea.NewCursor(x, rowY)
		}
		ph := ti.Placeholder
		if ph == "" {
			if noColor {
				return "", cur
			}
			tiEmpty := ti
			tiEmpty.SetWidth(0)
			return tiEmpty.View(), nil
		}
		if bodyW > 0 && ansi.StringWidth(ph) > bodyW {
			ph = ansi.Truncate(ph, bodyW, "…")
		}
		if noColor {
			return ph, cur
		}
		return renderColoredPlaceholderWithCursor(ti, ph), nil
	}

	if noColor {
		masked := ti.EchoMode == textinput.EchoPassword
		maskRune := normalizeSecretMaskRune(ti.EchoCharacter)
		runes := []rune(val)
		pos := min(max(0, ti.Position()), len(runes))
		clusters := splitGraphemeClusters(val)

		clusterSliceText := func(cStart, cEnd int) string {
			if cStart >= cEnd || cStart >= len(clusters) {
				return ""
			}
			rStart := clusters[cStart].startRune
			rEnd := clusters[min(cEnd, len(clusters))-1].endRune
			return echoPromptSlice(string(runes[rStart:rEnd]), masked, maskRune)
		}
		clusterSliceWidth := func(cStart, cEnd int) int {
			return ansi.StringWidth(clusterSliceText(cStart, cEnd))
		}

		cStart := 0
		cEnd := len(clusters)
		totalW := clusterSliceWidth(0, len(clusters))
		if bodyW > 0 && totalW > bodyW && len(clusters) > 0 {
			// Anchor on the grapheme cluster containing runes[pos] (or end of input)
			// and expand strictly along whole-grapheme boundaries so combining marks
			// and ZWJ emoji are never split across viewport edges.
			anchorEnd := len(clusters)
			if pos < len(runes) {
				for idx, cl := range clusters {
					if pos < cl.endRune {
						anchorEnd = idx + 1
						break
					}
				}
			}
			cStart = anchorEnd
			for cStart > 0 && clusterSliceWidth(cStart-1, anchorEnd) <= bodyW {
				cStart--
			}
			cEnd = anchorEnd
			for cEnd < len(clusters) && clusterSliceWidth(cStart, cEnd+1) <= bodyW {
				cEnd++
			}
		}

		rendered := clusterSliceText(cStart, cEnd)
		var relX int
		if cStart < cEnd && cStart < len(clusters) {
			vpRuneStart := clusters[cStart].startRune
			vpRuneEnd := clusters[min(cEnd, len(clusters))-1].endRune
			clampedPos := min(max(vpRuneStart, pos), vpRuneEnd)
			relX = ansi.StringWidth(echoPromptSlice(string(runes[vpRuneStart:clampedPos]), masked, maskRune))
		}

		var cur *tea.Cursor
		if ti.Focused() {
			x := prefixW + relX
			if maxTotalW > 0 && x >= maxTotalW {
				x = max(0, maxTotalW-1)
			}
			cur = tea.NewCursor(x, rowY)
		}
		return rendered, cur
	}

	tiCopy := ti
	pos := tiCopy.Position()
	dispW := inputDisplayWidth(tiCopy)
	if bodyW > 0 && dispW > bodyW {
		tiCopy.Reset()
		tiCopy.SetWidth(bodyW)
		tiCopy.SetValue(val)
		tiCopy.SetCursor(pos)
	} else {
		tiCopy.SetWidth(0)
	}
	return tiCopy.View(), nil
}

func promptInputBodyWidth(totalWidth, prefixWidth, suffixWidth int) int {
	if totalWidth <= 0 {
		return 0
	}
	// Reserve 1 column for textinput's cursor cell at the end of the buffer.
	avail := totalWidth - prefixWidth - suffixWidth - 1
	if avail < 1 {
		return 1
	}
	return avail
}

func isPromptEnterKey(msg tea.KeyPressMsg) bool {
	k := msg.Key()
	if k.Code == tea.KeyEnter || k.Code == '\r' || k.Code == '\n' {
		return true
	}
	switch msg.String() {
	case "enter", "ctrl+j":
		return true
	default:
		return false
	}
}

func isPromptCancelKey(msg tea.KeyPressMsg, keyMode KeyMode) bool {
	if msg.Key().Code == 0x03 || msg.Key().Code == tea.KeyEscape {
		return true
	}
	switch msg.String() {
	case "ctrl+c", "esc", "alt+esc":
		return true
	case "ctrl+g":
		return keyMode == KeyModeEmacs
	default:
		return false
	}
}

func effectivePromptKeyMode(mode KeyMode) KeyMode {
	if IsValidKeyMode(string(mode)) {
		return mode
	}
	return DefaultKeyMode
}

type inlinePromptModel interface {
	tea.Model
	IsDone() bool
	IsCancelled() bool
	HasUnexpectedEOF() bool
	LastError() string
	ErrorHistory() []string
	FinalSummary() string
	RenderActive() string
}

// ConfirmPromptModel implements an inline non-alt-screen boolean confirmation prompt.
type ConfirmPromptModel struct {
	label         string
	value         bool
	defaultYes    bool
	keyMode       KeyMode
	width         int
	fixedWidth    bool
	styles        promptStyles
	done          bool
	cancelled     bool
	unexpectedEOF bool
}

// NewConfirmPromptModel constructs an inline confirmation model.
func NewConfirmPromptModel(label string, cfg PromptConfig) *ConfirmPromptModel {
	styles, _ := buildPromptStyles(cfg)
	w := cfg.Width
	fixed := w > 0
	if w <= 0 {
		w = defaultPromptWidth
	}
	return &ConfirmPromptModel{
		label:      normalizePromptLabel(label, "Confirm?"),
		value:      cfg.DefaultConfirm,
		defaultYes: cfg.DefaultConfirm,
		keyMode:    effectivePromptKeyMode(cfg.KeyMode),
		width:      w,
		fixedWidth: fixed,
		styles:     styles,
	}
}

// Init implements tea.Model.
func (m *ConfirmPromptModel) Init() tea.Cmd { return nil }

// Update implements tea.Model.
func (m *ConfirmPromptModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.done || m.cancelled || m.unexpectedEOF {
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if !m.fixedWidth && msg.Width > 0 {
			m.width = msg.Width
		}
		return m, nil
	case tea.KeyReleaseMsg:
		return m, nil
	case promptInputEOFMsg:
		m.unexpectedEOF = true
		return m, tea.Quit
	case promptCtxCancelledMsg:
		m.cancelled = true
		return m, tea.Quit
	case tea.KeyPressMsg:
		if isPromptCancelKey(msg, m.keyMode) {
			m.cancelled = true
			return m, tea.Quit
		}
		if isPromptEnterKey(msg) {
			m.done = true
			return m, tea.Quit
		}
		keyStr := msg.String()
		switch keyStr {
		case "y", "Y":
			m.value = true
			m.done = true
			return m, tea.Quit
		case "n", "N":
			m.value = false
			m.done = true
			return m, tea.Quit
		case "left", "right", "tab", "shift+tab", "space", " ":
			m.value = !m.value
			return m, nil
		case "h", "l":
			if m.keyMode == KeyModeVim {
				m.value = !m.value
			}
			return m, nil
		case "ctrl+b", "ctrl+f":
			if m.keyMode == KeyModeEmacs {
				m.value = !m.value
			}
			return m, nil
		}
	}
	return m, nil
}

// View implements tea.Model without enabling AltScreen.
func (m *ConfirmPromptModel) View() tea.View {
	if m.cancelled {
		return tea.NewView("")
	}
	if m.done {
		return tea.NewView(m.FinalSummary() + "\n")
	}
	return tea.NewView(m.RenderActive())
}

// RenderActive renders the active single-line confirmation prompt.
func (m *ConfirmPromptModel) RenderActive() string {
	hintText := "[y/N]"
	if m.defaultYes {
		hintText = "[Y/n]"
	}
	choice := "No"
	choiceStyle := m.styles.value
	if m.value {
		choice = "Yes"
		choiceStyle = m.styles.selected
	}
	line := fmt.Sprintf(
		"%s %s %s %s",
		m.styles.prefix.Render("?"),
		m.styles.label.Render(m.label),
		m.styles.hint.Render(hintText),
		choiceStyle.Render(choice),
	)
	return truncatePromptLine(line, m.width, m.styles.noColor)
}

// FinalSummary renders the single-line summary left in scrollback upon confirmation.
func (m *ConfirmPromptModel) FinalSummary() string {
	ans := "No"
	if m.value {
		ans = "Yes"
	}
	return renderPromptSummary(m.styles, m.label, ans, m.width)
}

// Value returns the current boolean choice.
func (m *ConfirmPromptModel) Value() bool { return m.value }

// IsDone reports whether the user completed the prompt.
func (m *ConfirmPromptModel) IsDone() bool { return m.done }

// IsCancelled reports whether the prompt was cancelled.
func (m *ConfirmPromptModel) IsCancelled() bool { return m.cancelled }

// HasUnexpectedEOF reports whether input closed before completion.
func (m *ConfirmPromptModel) HasUnexpectedEOF() bool { return m.unexpectedEOF }

// LastError returns the latest validation error message, if any.
func (m *ConfirmPromptModel) LastError() string { return "" }

// ErrorHistory returns all rendered validation error lines recorded during retries.
func (m *ConfirmPromptModel) ErrorHistory() []string { return nil }

// TextPromptModel implements an inline non-alt-screen single-line text prompt.
type TextPromptModel struct {
	label          string
	defaultValue   string
	clearedDefault bool
	validate       PromptValidateFunc
	input          textinput.Model
	keyMode        KeyMode
	width          int
	fixedWidth     bool
	styles         promptStyles
	errMsg         string
	errHistory     []string
	result         string
	done           bool
	cancelled      bool
	unexpectedEOF  bool
}

// NewTextPromptModel constructs an inline single-line text prompt model.
func NewTextPromptModel(label string, cfg PromptConfig) *TextPromptModel {
	styles, th := buildPromptStyles(cfg)
	w := cfg.Width
	fixed := w > 0
	if w <= 0 {
		w = defaultPromptWidth
	}
	return &TextPromptModel{
		label:        normalizePromptLabel(label, "Input"),
		defaultValue: cfg.DefaultValue,
		validate:     cfg.Validate,
		input:        newPromptTextInput(cfg.Placeholder, false, 0, cfg.NoColor, th),
		keyMode:      effectivePromptKeyMode(cfg.KeyMode),
		width:        w,
		fixedWidth:   fixed,
		styles:       styles,
	}
}

// Init implements tea.Model.
func (m *TextPromptModel) Init() tea.Cmd {
	if m.styles.noColor {
		return nil
	}
	return textinput.Blink
}

// Update implements tea.Model.
func (m *TextPromptModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.done || m.cancelled || m.unexpectedEOF {
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if !m.fixedWidth && msg.Width > 0 {
			m.width = msg.Width
		}
		return m, nil
	case tea.KeyReleaseMsg:
		return m, nil
	case promptInputEOFMsg:
		m.unexpectedEOF = true
		return m, tea.Quit
	case promptCtxCancelledMsg:
		m.input.Reset()
		m.cancelled = true
		return m, tea.Quit
	case tea.PasteMsg:
		clean := stripCRLF(msg.Content)
		if clean == "" {
			return m, nil
		}
		m.errMsg = ""
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(tea.PasteMsg{Content: clean})
		return m, cmd
	case tea.KeyPressMsg:
		if isPromptCancelKey(msg, m.keyMode) {
			m.input.Reset()
			m.cancelled = true
			return m, tea.Quit
		}
		if isPromptEnterKey(msg) {
			val := m.input.Value()
			if val == "" && !m.clearedDefault && m.defaultValue != "" {
				val = m.defaultValue
			}
			if m.validate != nil {
				if err := m.validate(val); err != nil {
					m.recordError(err.Error())
					m.input.Reset()
					m.clearedDefault = false
					return m, nil
				}
			}
			m.result = val
			m.errMsg = ""
			m.done = true
			return m, tea.Quit
		}
		if msg.String() == "tab" && m.input.Value() == "" && m.defaultValue != "" && !m.clearedDefault {
			m.errMsg = ""
			m.input.SetValue(m.defaultValue)
			m.input.CursorEnd()
			return m, nil
		}
		prevNonEmpty := m.input.Value() != ""
		m.errMsg = ""
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		if prevNonEmpty && m.input.Value() == "" {
			m.clearedDefault = true
		}
		return m, cmd
	default:
		if pasted, ok := extractTextInputPasteMsg(msg); ok {
			clean := stripCRLF(pasted)
			if clean == "" {
				return m, nil
			}
			m.errMsg = ""
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(tea.PasteMsg{Content: clean})
			return m, cmd
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
}

func (m *TextPromptModel) recordError(msg string) {
	clean := sanitizePromptDisplay(msg)
	m.errMsg = clean
	m.errHistory = append(m.errHistory, renderPromptErrorLine(m.styles, clean, m.width))
}

// View implements tea.Model without enabling AltScreen.
func (m *TextPromptModel) View() tea.View {
	if m.cancelled {
		return tea.NewView("")
	}
	if m.done {
		return tea.NewView(m.FinalSummary() + "\n")
	}
	content, cur := m.renderActiveWithCursor()
	v := tea.NewView(content)
	v.Cursor = cur
	return v
}

// RenderActive renders the active text input prompt and any validation error line.
func (m *TextPromptModel) RenderActive() string {
	content, _ := m.renderActiveWithCursor()
	return content
}

func (m *TextPromptModel) renderActiveWithCursor() (string, *tea.Cursor) {
	defHint := ""
	if m.defaultValue != "" && !m.clearedDefault && m.input.Value() == "" {
		defHint = " " + m.styles.hint.Render("("+sanitizePromptDisplay(m.defaultValue)+")")
	}
	prefix := fmt.Sprintf("%s %s%s: ", m.styles.prefix.Render("?"), m.styles.label.Render(m.label), defHint)
	prefixW := ansi.StringWidth(prefix)
	if m.width > 0 && prefixW+4 > m.width {
		if m.width > 8 {
			prefix = ansi.Truncate(prefix, m.width-5, "…") + " "
		} else {
			prefix = m.styles.prefix.Render("?") + " "
		}
		prefixW = ansi.StringWidth(prefix)
	}
	bodyW := promptInputBodyWidth(m.width, prefixW, 0)
	renderedInput, cur := renderBoundedPromptInput(m.input, bodyW, prefixW, 0, m.width, m.styles.noColor)
	line := prefix + renderedInput
	out := truncatePromptLine(line, m.width, m.styles.noColor)
	if m.errMsg != "" {
		out += "\n" + renderPromptErrorLine(m.styles, m.errMsg, m.width)
	}
	return out, cur
}

// FinalSummary renders the single-line summary left in scrollback upon submission.
func (m *TextPromptModel) FinalSummary() string {
	return renderPromptSummary(m.styles, m.label, m.result, m.width)
}

// Value returns the submitted text value.
func (m *TextPromptModel) Value() string { return m.result }

// IsDone reports whether the user completed the prompt.
func (m *TextPromptModel) IsDone() bool { return m.done }

// IsCancelled reports whether the prompt was cancelled.
func (m *TextPromptModel) IsCancelled() bool { return m.cancelled }

// HasUnexpectedEOF reports whether input closed before completion.
func (m *TextPromptModel) HasUnexpectedEOF() bool { return m.unexpectedEOF }

// LastError returns the latest validation error message, if any.
func (m *TextPromptModel) LastError() string { return m.errMsg }

// ErrorHistory returns all rendered validation error lines recorded during retries.
func (m *TextPromptModel) ErrorHistory() []string { return m.errHistory }

// SecretPromptModel implements an inline non-alt-screen masked secret prompt
// with live character count, optional confirmation re-entry, and validation.
type SecretPromptModel struct {
	label          string
	confirmLabel   string
	requireConfirm bool
	maskRune       rune
	validate       PromptValidateFunc
	input          textinput.Model
	keyMode        KeyMode
	width          int
	fixedWidth     bool
	styles         promptStyles
	confirming     bool
	firstValue     string
	errMsg         string
	errHistory     []string
	result         string
	done           bool
	cancelled      bool
	unexpectedEOF  bool
}

// NewSecretPromptModel constructs an inline masked secret prompt model.
func NewSecretPromptModel(label string, cfg PromptConfig) *SecretPromptModel {
	styles, th := buildPromptStyles(cfg)
	w := cfg.Width
	fixed := w > 0
	if w <= 0 {
		w = defaultPromptWidth
	}
	maskRune := normalizeSecretMaskRune(cfg.MaskRune)
	normLabel := normalizePromptLabel(label, "Secret")
	confirmLbl := strings.TrimSpace(sanitizePromptDisplay(cfg.ConfirmLabel))
	if confirmLbl == "" {
		confirmLbl = "Confirm " + normLabel
	}
	return &SecretPromptModel{
		label:          normLabel,
		confirmLabel:   confirmLbl,
		requireConfirm: cfg.RequireConfirm,
		maskRune:       maskRune,
		validate:       cfg.Validate,
		input:          newPromptTextInput(cfg.Placeholder, true, maskRune, cfg.NoColor, th),
		keyMode:        effectivePromptKeyMode(cfg.KeyMode),
		width:          w,
		fixedWidth:     fixed,
		styles:         styles,
	}
}

// Init implements tea.Model.
func (m *SecretPromptModel) Init() tea.Cmd {
	if m.styles.noColor {
		return nil
	}
	return textinput.Blink
}

// Update implements tea.Model.
func (m *SecretPromptModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.done || m.cancelled || m.unexpectedEOF {
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if !m.fixedWidth && msg.Width > 0 {
			m.width = msg.Width
		}
		return m, nil
	case tea.KeyReleaseMsg:
		return m, nil
	case promptInputEOFMsg:
		m.firstValue = ""
		m.input.Reset()
		m.unexpectedEOF = true
		return m, tea.Quit
	case promptCtxCancelledMsg:
		m.firstValue = ""
		m.input.Reset()
		m.cancelled = true
		return m, tea.Quit
	case tea.PasteMsg:
		clean := stripCRLF(msg.Content)
		if clean == "" {
			return m, nil
		}
		m.errMsg = ""
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(tea.PasteMsg{Content: clean})
		return m, cmd
	case tea.KeyPressMsg:
		if isPromptCancelKey(msg, m.keyMode) {
			m.firstValue = ""
			m.input.Reset()
			m.cancelled = true
			return m, tea.Quit
		}
		if isPromptEnterKey(msg) {
			return m.handleSubmit()
		}
		m.errMsg = ""
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	default:
		if pasted, ok := extractTextInputPasteMsg(msg); ok {
			clean := stripCRLF(pasted)
			if clean == "" {
				return m, nil
			}
			m.errMsg = ""
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(tea.PasteMsg{Content: clean})
			return m, cmd
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
}

func (m *SecretPromptModel) handleSubmit() (tea.Model, tea.Cmd) {
	val := m.input.Value()
	if !m.confirming {
		if m.validate != nil {
			if err := m.validate(val); err != nil {
				m.recordError(err.Error())
				m.input.Reset()
				return m, nil
			}
		}
		if m.requireConfirm {
			m.firstValue = val
			m.confirming = true
			m.errMsg = ""
			m.input.Reset()
			return m, nil
		}
		m.result = val
		m.errMsg = ""
		m.input.Reset()
		m.done = true
		return m, tea.Quit
	}

	if val != m.firstValue {
		m.firstValue = ""
		m.confirming = false
		m.recordError("values do not match; please try again")
		m.input.Reset()
		return m, nil
	}

	m.result = m.firstValue
	m.firstValue = ""
	m.errMsg = ""
	m.input.Reset()
	m.done = true
	return m, tea.Quit
}

func (m *SecretPromptModel) recordError(msg string) {
	clean := sanitizePromptDisplay(msg)
	m.errMsg = clean
	m.errHistory = append(m.errHistory, renderPromptErrorLine(m.styles, clean, m.width))
}

// View implements tea.Model without enabling AltScreen.
func (m *SecretPromptModel) View() tea.View {
	if m.cancelled {
		return tea.NewView("")
	}
	if m.done {
		return tea.NewView(m.FinalSummary() + "\n")
	}
	content, cur := m.renderActiveWithCursor()
	v := tea.NewView(content)
	v.Cursor = cur
	return v
}

// RenderActive renders the masked secret input with live character counter and any error line.
func (m *SecretPromptModel) RenderActive() string {
	content, _ := m.renderActiveWithCursor()
	return content
}

func (m *SecretPromptModel) renderActiveWithCursor() (string, *tea.Cursor) {
	activeLabel := m.label
	if m.confirming {
		activeLabel = m.confirmLabel
	}
	runeCount := len([]rune(m.input.Value()))
	counter := ""
	counterW := 0
	if runeCount > 0 {
		rawCounter := fmt.Sprintf(" (%d chars)", runeCount)
		counterW = len(rawCounter)
		counter = m.styles.hint.Render(rawCounter)
	}

	var prefix string
	if m.width > 0 {
		if m.width < counterW+4 {
			counter = ""
			counterW = 0
		}
		maxLabelW := m.width - counterW - 6
		switch {
		case maxLabelW < 2:
			prefix = m.styles.prefix.Render("?") + " "
		case ansi.StringWidth(activeLabel) > maxLabelW:
			truncated := ansi.Truncate(activeLabel, maxLabelW, "…")
			prefix = fmt.Sprintf("%s %s: ", m.styles.prefix.Render("?"), m.styles.label.Render(truncated))
		default:
			prefix = fmt.Sprintf("%s %s: ", m.styles.prefix.Render("?"), m.styles.label.Render(activeLabel))
		}
	} else {
		prefix = fmt.Sprintf("%s %s: ", m.styles.prefix.Render("?"), m.styles.label.Render(activeLabel))
	}

	prefixW := ansi.StringWidth(prefix)
	bodyW := promptInputBodyWidth(m.width, prefixW, counterW)

	renderedInput, cur := renderBoundedPromptInput(m.input, bodyW, prefixW, 0, m.width, m.styles.noColor)
	line := prefix + renderedInput + counter
	out := truncatePromptLine(line, m.width, m.styles.noColor)
	if m.errMsg != "" {
		out += "\n" + renderPromptErrorLine(m.styles, m.errMsg, m.width)
	}
	return out, cur
}

// FinalSummary renders the redacted single-line summary left in scrollback upon submission.
func (m *SecretPromptModel) FinalSummary() string {
	maskedSummary := "(empty)"
	if m.result != "" {
		maskedSummary = strings.Repeat(string(m.maskRune), summaryMaskedRuneCount)
	}
	return renderPromptSummary(m.styles, m.label, maskedSummary, m.width)
}

// Value returns the submitted secret value.
func (m *SecretPromptModel) Value() string { return m.result }

// IsConfirming reports whether the model is currently awaiting confirmation re-entry.
func (m *SecretPromptModel) IsConfirming() bool { return m.confirming }

// IsDone reports whether the user completed the prompt.
func (m *SecretPromptModel) IsDone() bool { return m.done }

// IsCancelled reports whether the prompt was cancelled.
func (m *SecretPromptModel) IsCancelled() bool { return m.cancelled }

// HasUnexpectedEOF reports whether input closed before completion.
func (m *SecretPromptModel) HasUnexpectedEOF() bool { return m.unexpectedEOF }

// LastError returns the latest validation or mismatch error message, if any.
func (m *SecretPromptModel) LastError() string { return m.errMsg }

// ErrorHistory returns all rendered validation/mismatch error lines recorded during retries.
func (m *SecretPromptModel) ErrorHistory() []string { return m.errHistory }

// SelectPromptModel implements an inline non-alt-screen single-select list picker
// with bounded visible rows, optional type-to-filter, and 1-line summary collapse.
type SelectPromptModel struct {
	label         string
	options       []PromptSelectOption
	filtered      []int
	cursor        int
	scrollOffset  int
	maxVisible    int
	allowFilter   bool
	alwaysFilter  bool
	filtering     bool
	filterInput   textinput.Model
	keyMode       KeyMode
	width         int
	height        int
	fixedWidth    bool
	fixedHeight   bool
	styles        promptStyles
	selectedIdx   int
	done          bool
	cancelled     bool
	unexpectedEOF bool
}

// NewSelectPromptModel constructs an inline single-select list picker model.
func NewSelectPromptModel(label string, options []PromptSelectOption, cfg PromptConfig) *SelectPromptModel {
	styles, th := buildPromptStyles(cfg)
	w := cfg.Width
	fixedW := w > 0
	if w <= 0 {
		w = defaultPromptWidth
	}
	h := cfg.Height
	fixedH := h > 0
	if h <= 0 {
		h = defaultPromptHeight
	}
	maxVis := cfg.MaxVisible
	if maxVis <= 0 {
		maxVis = defaultSelectMaxVisible
	} else if maxVis > maxSelectVisibleCap {
		maxVis = maxSelectVisibleCap
	}
	placeholder := cfg.Placeholder
	if placeholder == "" {
		placeholder = "Type to filter..."
	}
	alwaysFilter := cfg.AllowFilter && cfg.FilterActive
	fi := newPromptTextInput(placeholder, false, 0, cfg.NoColor, th)
	if !alwaysFilter {
		fi.Blur()
	}

	optsCopy := make([]PromptSelectOption, len(options))
	copy(optsCopy, options)

	filtered := make([]int, len(optsCopy))
	for i := range optsCopy {
		filtered[i] = i
	}

	initialCursor := 0
	if cfg.DefaultValue != "" {
		matchedValue := -1
		matchedLabel := -1
		for i, opt := range optsCopy {
			if opt.Value == cfg.DefaultValue {
				matchedValue = i
				break
			}
			if matchedLabel == -1 && opt.Label == cfg.DefaultValue {
				matchedLabel = i
			}
		}
		switch {
		case matchedValue >= 0:
			initialCursor = matchedValue
		case matchedLabel >= 0:
			initialCursor = matchedLabel
		}
	}

	m := &SelectPromptModel{
		label:        normalizePromptLabel(label, "Select option"),
		options:      optsCopy,
		filtered:     filtered,
		maxVisible:   maxVis,
		allowFilter:  cfg.AllowFilter,
		alwaysFilter: alwaysFilter,
		filtering:    alwaysFilter,
		filterInput:  fi,
		keyMode:      effectivePromptKeyMode(cfg.KeyMode),
		width:        w,
		height:       h,
		fixedWidth:   fixedW,
		fixedHeight:  fixedH,
		styles:       styles,
		selectedIdx:  -1,
	}
	m.setCursor(initialCursor)
	return m
}

// Init implements tea.Model.
func (m *SelectPromptModel) Init() tea.Cmd {
	if !m.filtering || m.styles.noColor {
		return nil
	}
	return textinput.Blink
}

// Update implements tea.Model.
func (m *SelectPromptModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.done || m.cancelled || m.unexpectedEOF {
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if !m.fixedWidth && msg.Width > 0 {
			m.width = msg.Width
		}
		if !m.fixedHeight && msg.Height > 0 {
			m.height = msg.Height
		}
		m.setCursor(m.cursor)
		return m, nil
	case tea.KeyReleaseMsg:
		return m, nil
	case promptInputEOFMsg:
		m.filtering = false
		m.unexpectedEOF = true
		return m, tea.Quit
	case promptCtxCancelledMsg:
		m.filtering = false
		m.cancelled = true
		return m, tea.Quit
	case tea.PasteMsg:
		if !m.filtering {
			return m, nil
		}
		clean := stripCRLF(msg.Content)
		if clean == "" {
			return m, nil
		}
		var cmd tea.Cmd
		m.filterInput, cmd = m.filterInput.Update(tea.PasteMsg{Content: clean})
		m.recomputeFilter()
		return m, cmd
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	default:
		if m.filtering {
			if pasted, ok := extractTextInputPasteMsg(msg); ok {
				clean := stripCRLF(pasted)
				if clean == "" {
					return m, nil
				}
				var cmd tea.Cmd
				m.filterInput, cmd = m.filterInput.Update(tea.PasteMsg{Content: clean})
				m.recomputeFilter()
				return m, cmd
			}
			var cmd tea.Cmd
			m.filterInput, cmd = m.filterInput.Update(msg)
			return m, cmd
		}
		return m, nil
	}
}

func (m *SelectPromptModel) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	keyStr := msg.String()
	if msg.Key().Code == 0x03 || keyStr == "ctrl+c" {
		m.filtering = false
		m.cancelled = true
		return m, tea.Quit
	}
	if msg.Key().Code == tea.KeyEscape || keyStr == "esc" || keyStr == "alt+esc" || (m.keyMode == KeyModeEmacs && keyStr == "ctrl+g") {
		// Rapid double-tap Esc ("\x1b\x1b") arrives inside EscTimeout as Alt+Esc and cancels immediately.
		isDoubleEsc := msg.Key().Code == tea.KeyEscape && msg.Key().Mod == tea.ModAlt
		if !isDoubleEsc {
			if m.filtering && !m.alwaysFilter {
				m.filtering = false
				m.filterInput.Reset()
				m.filterInput.Blur()
				m.recomputeFilter()
				return m, nil
			}
			if m.filtering && m.alwaysFilter && m.filterInput.Value() != "" {
				m.filterInput.Reset()
				m.recomputeFilter()
				return m, nil
			}
		}
		m.filtering = false
		m.cancelled = true
		return m, tea.Quit
	}

	if isPromptEnterKey(msg) {
		if len(m.filtered) == 0 {
			return m, nil
		}
		if m.cursor >= len(m.filtered) {
			m.cursor = len(m.filtered) - 1
		}
		m.selectedIdx = m.filtered[m.cursor]
		m.done = true
		return m, tea.Quit
	}

	pageStep := m.effectiveMaxVisible()
	switch keyStr {
	case "up", "ctrl+p":
		m.moveCursor(-1)
		return m, nil
	case "down", "ctrl+n":
		m.moveCursor(1)
		return m, nil
	case "pgup":
		m.moveCursor(-pageStep)
		return m, nil
	case "pgdown":
		m.moveCursor(pageStep)
		return m, nil
	}

	if m.filtering {
		if keyStr == "ctrl+u" {
			m.filterInput.Reset()
			m.recomputeFilter()
			return m, nil
		}
		var cmd tea.Cmd
		m.filterInput, cmd = m.filterInput.Update(msg)
		m.recomputeFilter()
		return m, cmd
	}

	switch keyStr {
	case "home":
		m.setCursor(0)
		return m, nil
	case "end":
		m.setCursor(len(m.filtered) - 1)
		return m, nil
	case "/":
		if m.allowFilter {
			m.filtering = true
			cmd := m.filterInput.Focus()
			m.setCursor(m.cursor)
			if !m.styles.noColor {
				return m, cmd
			}
		}
		return m, nil
	}

	switch m.keyMode {
	case KeyModeVim:
		switch keyStr {
		case "j":
			m.moveCursor(1)
		case "k":
			m.moveCursor(-1)
		case "g":
			m.setCursor(0)
		case "G":
			m.setCursor(len(m.filtered) - 1)
		case "q":
			m.cancelled = true
			return m, tea.Quit
		}
	case KeyModeEmacs:
		switch keyStr {
		case "ctrl+s":
			if m.allowFilter {
				m.filtering = true
				cmd := m.filterInput.Focus()
				m.setCursor(m.cursor)
				if !m.styles.noColor {
					return m, cmd
				}
			}
		case "alt+<":
			m.setCursor(0)
		case "alt+>":
			m.setCursor(len(m.filtered) - 1)
		case "ctrl+q":
			m.cancelled = true
			return m, tea.Quit
		}
	case KeyModeFunction:
		// Function mode disables single-letter vim/emacs navigation shortcuts.
	}
	return m, nil
}

type selectPromptLayout struct {
	visOptions    int
	showHeader    bool
	showFilter    bool
	showIndicator bool
}

// effectiveLayout computes which rows fit within m.height so Bubble Tea's
// inline renderer never clips top rows on short terminals.
func (m *SelectPromptModel) effectiveLayout() selectPromptLayout {
	visOptions := m.maxVisible
	if m.height <= 0 {
		return selectPromptLayout{
			visOptions:    visOptions,
			showHeader:    true,
			showFilter:    m.filtering,
			showIndicator: len(m.filtered) > visOptions,
		}
	}

	if m.height == 1 {
		if m.filtering {
			return selectPromptLayout{showFilter: true}
		}
		return selectPromptLayout{visOptions: 1}
	}

	if m.height == 2 && m.filtering {
		return selectPromptLayout{visOptions: 1, showFilter: true}
	}

	showHeader := true
	showFilter := m.filtering
	used := 1
	if showFilter {
		used++
	}
	avail := max(1, m.height-used)
	showIndicator := false
	if len(m.filtered) > min(visOptions, avail) && avail >= 2 {
		showIndicator = true
		avail--
	}
	visOptions = min(visOptions, max(1, avail))
	if !showIndicator && len(m.filtered) > visOptions && used+visOptions < m.height {
		showIndicator = true
	}
	return selectPromptLayout{
		visOptions:    visOptions,
		showHeader:    showHeader,
		showFilter:    showFilter,
		showIndicator: showIndicator,
	}
}

func (m *SelectPromptModel) effectiveMaxVisible() int {
	return max(1, m.effectiveLayout().visOptions)
}

func (m *SelectPromptModel) moveCursor(delta int) {
	if len(m.filtered) == 0 {
		m.cursor = 0
		m.scrollOffset = 0
		return
	}
	m.setCursor(m.cursor + delta)
}

func (m *SelectPromptModel) setCursor(pos int) {
	if len(m.filtered) == 0 {
		m.cursor = 0
		m.scrollOffset = 0
		return
	}
	if pos < 0 {
		pos = 0
	}
	if pos >= len(m.filtered) {
		pos = len(m.filtered) - 1
	}
	m.cursor = pos
	vis := m.effectiveMaxVisible()
	if m.cursor < m.scrollOffset {
		m.scrollOffset = m.cursor
	}
	if m.cursor >= m.scrollOffset+vis {
		m.scrollOffset = m.cursor - vis + 1
	}
	maxOffset := max(0, len(m.filtered)-vis)
	if m.scrollOffset > maxOffset {
		m.scrollOffset = maxOffset
	}
}

func (m *SelectPromptModel) recomputeFilter() {
	prevOptIdx := -1
	if m.cursor >= 0 && m.cursor < len(m.filtered) {
		prevOptIdx = m.filtered[m.cursor]
	}

	query := strings.ToLower(strings.TrimSpace(m.filterInput.Value()))
	next := make([]int, 0, len(m.options))
	newCursor := 0
	for i, opt := range m.options {
		if query == "" || matchesSelectOption(opt, query) {
			if i == prevOptIdx {
				newCursor = len(next)
			}
			next = append(next, i)
		}
	}
	m.filtered = next
	m.setCursor(newCursor)
}

func matchesSelectOption(opt PromptSelectOption, lowerQuery string) bool {
	return strings.Contains(strings.ToLower(opt.Label), lowerQuery) ||
		strings.Contains(strings.ToLower(opt.Value), lowerQuery) ||
		strings.Contains(strings.ToLower(opt.Description), lowerQuery)
}

// View implements tea.Model without enabling AltScreen.
func (m *SelectPromptModel) View() tea.View {
	if m.cancelled {
		return tea.NewView("")
	}
	if m.done {
		return tea.NewView(m.FinalSummary() + "\n")
	}
	content, cur := m.renderActiveWithCursor()
	v := tea.NewView(content)
	v.Cursor = cur
	return v
}

// RenderActive renders the bounded inline option list and optional filter bar.
func (m *SelectPromptModel) RenderActive() string {
	content, _ := m.renderActiveWithCursor()
	return content
}

func (m *SelectPromptModel) renderActiveWithCursor() (string, *tea.Cursor) {
	layout := m.effectiveLayout()
	visOptions := layout.visOptions
	showHeader := layout.showHeader
	showFilter := layout.showFilter
	showIndicator := layout.showIndicator

	hintText := "(↑/↓ navigate, enter select)"
	switch {
	case m.allowFilter && !m.filtering:
		hintText = "(↑/↓ navigate, / filter, enter select)"
	case m.filtering && !m.alwaysFilter:
		hintText = "(↑/↓ navigate, enter select, esc clear)"
	case m.filtering && m.alwaysFilter && m.filterInput.Value() != "":
		hintText = "(↑/↓ navigate, enter select, esc clear)"
	}

	var lines []string
	if showHeader {
		header := fmt.Sprintf(
			"%s %s %s",
			m.styles.prefix.Render("?"),
			m.styles.label.Render(m.label),
			m.styles.hint.Render(hintText),
		)
		lines = append(lines, truncatePromptLine(header, m.width, m.styles.noColor))
	}

	var cur *tea.Cursor
	if showFilter {
		filterRowY := len(lines)
		filterPrefix := fmt.Sprintf("  %s ", m.styles.hint.Render("Filter:"))
		filterPrefixW := ansi.StringWidth(filterPrefix)
		filterBodyW := promptInputBodyWidth(m.width, filterPrefixW, 0)
		renderedFilter, filterCur := renderBoundedPromptInput(m.filterInput, filterBodyW, filterPrefixW, filterRowY, m.width, m.styles.noColor)
		filterLine := filterPrefix + renderedFilter
		lines = append(lines, truncatePromptLine(filterLine, m.width, m.styles.noColor))
		cur = filterCur
	}

	if visOptions <= 0 {
		return strings.Join(lines, "\n"), cur
	}

	if len(m.filtered) == 0 {
		emptyLine := "    " + m.styles.hint.Render("(no matching options)")
		lines = append(lines, truncatePromptLine(emptyLine, m.width, m.styles.noColor))
		return strings.Join(lines, "\n"), cur
	}

	end := min(len(m.filtered), m.scrollOffset+visOptions)
	for visIdx := m.scrollOffset; visIdx < end; visIdx++ {
		opt := m.options[m.filtered[visIdx]]
		disp := opt.DisplayLabel()
		desc := strings.TrimSpace(sanitizePromptDisplay(opt.Description))
		isSelected := visIdx == m.cursor

		var row string
		if isSelected {
			row = "  " + m.styles.selected.Render("❯ "+disp)
		} else {
			row = "    " + m.styles.value.Render(disp)
		}
		if desc != "" {
			row += " " + m.styles.hint.Render("— "+desc)
		}
		lines = append(lines, truncatePromptLine(row, m.width, m.styles.noColor))
	}

	if showIndicator && len(m.filtered) > visOptions {
		indicator := fmt.Sprintf("    (%d-%d of %d)", m.scrollOffset+1, end, len(m.filtered))
		lines = append(lines, truncatePromptLine(m.styles.hint.Render(indicator), m.width, m.styles.noColor))
	}

	return strings.Join(lines, "\n"), cur
}

// FinalSummary renders the single-line summary left in scrollback upon selection.
func (m *SelectPromptModel) FinalSummary() string {
	chosen := ""
	if m.selectedIdx >= 0 && m.selectedIdx < len(m.options) {
		chosen = m.options[m.selectedIdx].DisplayLabel()
	}
	return renderPromptSummary(m.styles, m.label, chosen, m.width)
}

// Value returns the selected option's Value.
func (m *SelectPromptModel) Value() string {
	if m.selectedIdx >= 0 && m.selectedIdx < len(m.options) {
		return m.options[m.selectedIdx].Value
	}
	return ""
}

// IsFiltering reports whether type-to-filter mode is currently active.
func (m *SelectPromptModel) IsFiltering() bool { return m.filtering }

// IsDone reports whether an option was selected.
func (m *SelectPromptModel) IsDone() bool { return m.done }

// IsCancelled reports whether the prompt was cancelled.
func (m *SelectPromptModel) IsCancelled() bool { return m.cancelled }

// HasUnexpectedEOF reports whether input closed before completion.
func (m *SelectPromptModel) HasUnexpectedEOF() bool { return m.unexpectedEOF }

// LastError returns any error message (always empty for SelectPromptModel).
func (m *SelectPromptModel) LastError() string { return "" }

// ErrorHistory returns any recorded error lines (always nil for SelectPromptModel).
func (m *SelectPromptModel) ErrorHistory() []string { return nil }

// RunConfirmPrompt executes an inline boolean confirmation prompt.
func RunConfirmPrompt(ctx context.Context, label string, cfg PromptConfig) (bool, error) {
	m := NewConfirmPromptModel(label, cfg)
	if err := runInlinePrompt(ctx, m, cfg); err != nil {
		return false, err
	}
	return m.Value(), nil
}

// RunTextPrompt executes an inline single-line text prompt.
func RunTextPrompt(ctx context.Context, label string, cfg PromptConfig) (string, error) {
	m := NewTextPromptModel(label, cfg)
	if err := runInlinePrompt(ctx, m, cfg); err != nil {
		return "", err
	}
	return m.Value(), nil
}

// RunSecretPrompt executes an inline masked secret prompt.
func RunSecretPrompt(ctx context.Context, label string, cfg PromptConfig) (string, error) {
	m := NewSecretPromptModel(label, cfg)
	if err := runInlinePrompt(ctx, m, cfg); err != nil {
		return "", err
	}
	return m.Value(), nil
}

// RunSelectPrompt executes an inline single-select list picker prompt.
func RunSelectPrompt(ctx context.Context, label string, options []PromptSelectOption, cfg PromptConfig) (string, error) {
	if len(options) == 0 {
		return "", ErrPromptEmptyOptions
	}
	m := NewSelectPromptModel(label, options, cfg)
	if err := runInlinePrompt(ctx, m, cfg); err != nil {
		return "", err
	}
	return m.Value(), nil
}

// resolvePromptStreams resolves input and output streams for an inline prompt.
// When custom output is omitted and stdout is piped/redirected (e.g. val=$(mycli)),
// output falls back to stderr if stderr is a terminal so stdout stays uncorrupted;
// if neither stdout nor stderr is a terminal and no custom input was injected,
// ErrPromptNonInteractive is returned immediately.
func resolvePromptStreams(
	cfgIn io.Reader,
	cfgOut io.Writer,
	stdin, stdout, stderr *os.File,
	isTTY func(*os.File) bool,
) (io.Reader, io.Writer, error) {
	in := cfgIn
	if in == nil {
		if !isTTY(stdin) {
			return nil, nil, ErrPromptNonInteractive
		}
		in = stdin
	}

	out := cfgOut
	if out == nil {
		switch {
		case isTTY(stdout):
			out = stdout
		case isTTY(stderr):
			out = stderr
		case cfgIn == nil:
			return nil, nil, ErrPromptNonInteractive
		default:
			out = stdout
		}
	}
	return in, out, nil
}

func withNoColorEnv(base []string) []string {
	filtered := make([]string, 0, len(base)+2)
	for _, entry := range base {
		if strings.HasPrefix(entry, "NO_COLOR=") ||
			strings.HasPrefix(entry, "TERM=") ||
			strings.HasPrefix(entry, "CLICOLOR_FORCE=") {
			continue
		}
		filtered = append(filtered, entry)
	}
	return append(filtered, "NO_COLOR=1", "TERM=dumb")
}

func runInlinePrompt(ctx context.Context, m inlinePromptModel, cfg PromptConfig) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %w", ErrPromptCancelled, err)
	}

	in, out, err := resolvePromptStreams(cfg.Input, cfg.Output, os.Stdin, os.Stdout, os.Stderr, isTerminalFile)
	if err != nil {
		return err
	}

	width, height := detectPromptDimensions(cfg.Width, cfg.Height, out)
	inFile, inIsTTY := asTerminalFileReader(in)
	outIsTTY := isTerminalFileWriter(out)

	var eofReader *promptEOFReader
	programInput := in
	if !inIsTTY {
		eofReader, programInput = wrapPromptNonTTYInput(in)
	}

	// Drive context cancellation through context.AfterFunc -> promptCtxCancelledMsg -> tea.Quit
	// rather than tea.WithContext(ctx): Bubble Tea v2's shutdown(true) path skips waitForReadLoop()
	// before closing cancelReader, racing kqueueCancelReader.Close() against active kqueue waits
	// and skipping the final empty render that clears the active prompt line on TTYs.
	opts := []tea.ProgramOption{
		tea.WithInput(programInput),
		tea.WithOutput(out),
		tea.WithWindowSize(width, height),
	}
	if cfg.NoColor {
		opts = append(opts, tea.WithEnvironment(withNoColorEnv(os.Environ())))
	}
	if eofReader != nil {
		opts = append(opts, tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
			switch msg.(type) {
			case promptInputEOFMsg, promptCtxCancelledMsg:
			default:
				eofReader.TouchActivity()
			}
			return msg
		}))
	}

	if !outIsTTY {
		opts = append(opts, tea.WithoutRenderer())
		if !inIsTTY {
			opts = append(opts, tea.WithoutSignalHandler())
		} else {
			oldState, err := term.MakeRaw(int(inFile.Fd()))
			if err != nil {
				return fmt.Errorf("entering raw terminal mode: %w", err)
			}
			defer func() {
				_ = term.Restore(int(inFile.Fd()), oldState)
			}()
		}
	}

	prog := tea.NewProgram(m, opts...)
	if eofReader != nil {
		eofReader.BindProgram(prog)
	}
	stopInterruptOnCancel := context.AfterFunc(ctx, func() {
		if eofReader != nil {
			eofReader.Interrupt(ErrPromptCancelled)
		}
		go prog.Send(promptCtxCancelledMsg{})
	})
	defer stopInterruptOnCancel()

	finalModel, runErr := prog.Run()
	stopInterruptOnCancel()

	fm := m
	if typed, ok := finalModel.(inlinePromptModel); ok && typed != nil {
		fm = typed
	}

	if eofReader != nil {
		var closeErr error
		if ctx.Err() != nil || fm.IsCancelled() || errors.Is(runErr, tea.ErrInterrupted) {
			closeErr = ErrPromptCancelled
		}
		eofReader.Stop(closeErr)
	}

	if !outIsTTY {
		for _, errLine := range fm.ErrorHistory() {
			_, _ = fmt.Fprintln(out, errLine)
		}
		if fm.IsDone() {
			_, _ = fmt.Fprintln(out, fm.FinalSummary())
		}
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %w", ErrPromptCancelled, err)
	}
	if fm.IsCancelled() || errors.Is(runErr, tea.ErrInterrupted) {
		return ErrPromptCancelled
	}
	if fm.HasUnexpectedEOF() {
		if lastErr := fm.LastError(); lastErr != "" {
			return fmt.Errorf("prompt validation failed before EOF (%s): %w", lastErr, io.ErrUnexpectedEOF)
		}
		return fmt.Errorf("prompt input closed before completion: %w", io.ErrUnexpectedEOF)
	}
	if runErr != nil {
		return fmt.Errorf("prompt failed: %w", runErr)
	}
	if !fm.IsDone() {
		return ErrPromptCancelled
	}
	return nil
}

func detectPromptDimensions(explicitWidth, explicitHeight int, out io.Writer) (int, int) {
	width := explicitWidth
	height := explicitHeight
	if f, ok := out.(*os.File); ok {
		if w, h, err := term.GetSize(int(f.Fd())); err == nil {
			if width <= 0 && w > 0 {
				width = w
			}
			if height <= 0 && h > 0 {
				height = h
			}
		}
	}
	if width <= 0 || height <= 0 {
		for _, fd := range []uintptr{os.Stdout.Fd(), os.Stderr.Fd()} {
			if w, h, err := term.GetSize(int(fd)); err == nil && (w > 0 || h > 0) {
				if width <= 0 && w > 0 {
					width = w
				}
				if height <= 0 && h > 0 {
					height = h
				}
				break
			}
		}
	}
	if width <= 0 {
		width = defaultPromptWidth
	}
	if height <= 0 {
		height = defaultPromptHeight
	}
	return width, height
}

func isTerminalFile(f *os.File) bool {
	return f != nil && term.IsTerminal(int(f.Fd()))
}

func asTerminalFileReader(r io.Reader) (*os.File, bool) {
	f, ok := r.(*os.File)
	if !ok || f == nil {
		return nil, false
	}
	return f, term.IsTerminal(int(f.Fd()))
}

func isTerminalFileWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

type cancelableInputReader interface {
	Cancel() bool
}

type promptCtxCancelledMsg struct{}

type deadlineInputReader interface {
	SetReadDeadline(t time.Time) error
}

// promptEOFReader normalizes (n > 0, io.EOF) reads and CRLF line endings so
// ultraviolet's sendBytes never discards final bytes or double-submits CRLF,
// fires promptInputEOFMsg only after both EOF and event-loop quiescence, and
// interrupts supported blocking readers cleanly on prompt exit or context cancellation.
type promptEOFReader struct {
	r                  io.Reader
	pollableFile       bool
	mu                 sync.Mutex
	interruptOnce      sync.Once
	eofPending         bool
	prevCR             bool
	notified           bool
	stopped            bool
	interrupted        bool
	drainableInterrupt bool
	deadlineApplied    bool
	activeReads        int
	idleCond           *sync.Cond
	lastActivity       time.Time
	prog               *tea.Program
	timer              *time.Timer
}

// promptEOFFileReader preserves cancelreader.File descriptor methods on Unix
// pollable *os.File pipes and sockets so muesli/cancelreader can interrupt
// blocking reads via epoll/kqueue/select without exposing regular disk files
// (which Linux epoll_ctl rejects with EPERM) or closing caller-owned fds.
type promptEOFFileReader struct {
	*promptEOFReader
	file *os.File
}

func (f *promptEOFFileReader) Fd() uintptr { return f.file.Fd() }

func (f *promptEOFFileReader) Name() string { return f.file.Name() }

func (f *promptEOFFileReader) Write(p []byte) (int, error) { return f.file.Write(p) }

func (f *promptEOFFileReader) Close() error { return nil }

func isPollableUnixStream(f *os.File) bool {
	if runtime.GOOS == "windows" || f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	mode := fi.Mode()
	return mode&os.ModeNamedPipe != 0 || mode&os.ModeSocket != 0
}

func wrapPromptNonTTYInput(r io.Reader) (*promptEOFReader, io.Reader) {
	er := &promptEOFReader{
		r:            r,
		lastActivity: time.Now(),
	}
	er.idleCond = sync.NewCond(&er.mu)
	if f, ok := r.(*os.File); ok && isPollableUnixStream(f) {
		er.pollableFile = true
		return er, &promptEOFFileReader{promptEOFReader: er, file: f}
	}
	return er, er
}

func (er *promptEOFReader) BindProgram(p *tea.Program) {
	er.mu.Lock()
	defer er.mu.Unlock()
	er.prog = p
	if er.notified && !er.stopped && er.timer == nil {
		er.startTimerLocked(promptEOFFallbackDelay)
	}
}

func (er *promptEOFReader) TouchActivity() {
	er.mu.Lock()
	defer er.mu.Unlock()
	er.lastActivity = time.Now()
	if er.notified && !er.stopped && er.timer != nil {
		er.timer.Reset(promptEOFFallbackDelay)
	}
}

// Interrupt unblocks an in-flight Read on supported blocking readers when the
// prompt exits or its context cancels so background reader goroutines exit promptly.
// Concurrent callers (such as Stop racing an in-flight context.AfterFunc callback)
// synchronize via interruptOnce so draining and deadline reset never run early.
func (er *promptEOFReader) Interrupt(pipeErr error) {
	er.interruptOnce.Do(func() {
		er.mu.Lock()
		er.interrupted = true
		pollableFile := er.pollableFile
		r := er.r
		er.mu.Unlock()

		if pollableFile {
			// Pollable Unix *os.File streams are woken directly by cancelreader's epoll/kqueue.
			return
		}

		var drainable, deadlineSet bool
		switch typed := r.(type) {
		case cancelableInputReader:
			drainable = typed.Cancel()
		case deadlineInputReader:
			if typed.SetReadDeadline(time.Now()) == nil {
				drainable = true
				deadlineSet = true
			}
		case *io.PipeReader:
			if pipeErr != nil {
				_ = typed.CloseWithError(pipeErr)
			} else {
				_ = typed.Close()
			}
			drainable = true
		}

		if drainable || deadlineSet {
			er.mu.Lock()
			er.drainableInterrupt = drainable
			er.deadlineApplied = deadlineSet
			er.mu.Unlock()
		}
	})
}

func (er *promptEOFReader) Stop(pipeErr error) {
	er.Interrupt(pipeErr)

	er.mu.Lock()
	er.stopped = true
	if er.timer != nil {
		er.timer.Stop()
		er.timer = nil
	}

	if (er.pollableFile || er.drainableInterrupt) && er.activeReads > 0 {
		deadline := time.AfterFunc(promptReadShutdownWait, func() {
			er.mu.Lock()
			er.idleCond.Broadcast()
			er.mu.Unlock()
		})
		start := time.Now()
		for er.activeReads > 0 && time.Since(start) < promptReadShutdownWait {
			er.idleCond.Wait()
		}
		deadline.Stop()
	}

	resetDeadline := er.deadlineApplied && er.activeReads == 0
	r := er.r
	er.mu.Unlock()

	if resetDeadline {
		if dr, ok := r.(deadlineInputReader); ok {
			_ = dr.SetReadDeadline(time.Time{})
		}
	}
}

func (er *promptEOFReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	er.mu.Lock()
	if er.interrupted || er.stopped {
		er.mu.Unlock()
		return 0, io.EOF
	}
	if er.eofPending {
		er.eofPending = false
		er.scheduleEOFSignalLocked()
		er.mu.Unlock()
		return 0, io.EOF
	}
	er.activeReads++
	er.mu.Unlock()

	defer func() {
		er.mu.Lock()
		er.activeReads--
		if er.activeReads == 0 {
			er.idleCond.Broadcast()
		}
		er.mu.Unlock()
	}()

	n, err := er.r.Read(p)
	er.mu.Lock()
	interrupted := er.interrupted
	if n > 0 && !interrupted {
		er.lastActivity = time.Now()
		n = er.collapseCRLFLocked(p[:n])
	}
	if interrupted {
		er.mu.Unlock()
		return 0, io.EOF
	}
	if errors.Is(err, io.EOF) {
		if n > 0 {
			er.eofPending = true
			er.mu.Unlock()
			return n, nil
		}
		er.scheduleEOFSignalLocked()
		er.mu.Unlock()
		return 0, io.EOF
	}
	er.mu.Unlock()
	return n, err
}

func (er *promptEOFReader) collapseCRLFLocked(buf []byte) int {
	w := 0
	for _, b := range buf {
		if er.prevCR && b == '\n' {
			er.prevCR = false
			continue
		}
		er.prevCR = b == '\r'
		buf[w] = b
		w++
	}
	return w
}

func (er *promptEOFReader) scheduleEOFSignalLocked() {
	er.notified = true
	er.lastActivity = time.Now()
	if !er.stopped && er.prog != nil && er.timer == nil {
		er.startTimerLocked(promptEOFFallbackDelay)
	}
}

func (er *promptEOFReader) startTimerLocked(delay time.Duration) {
	er.timer = time.AfterFunc(delay, er.onTimerFired)
}

func (er *promptEOFReader) onTimerFired() {
	er.mu.Lock()
	if er.stopped || er.prog == nil {
		er.mu.Unlock()
		return
	}
	elapsed := time.Since(er.lastActivity)
	if elapsed < promptEOFFallbackDelay {
		er.timer = time.AfterFunc(promptEOFFallbackDelay-elapsed, er.onTimerFired)
		er.mu.Unlock()
		return
	}
	prog := er.prog
	er.mu.Unlock()
	prog.Send(promptInputEOFMsg{})
}
