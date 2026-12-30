package ui

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	runewidth "github.com/mattn/go-runewidth"

	"github.com/oakwood-commons/kvx/internal/formatter"
)

type formWidgetKind int

const (
	formWidgetString formWidgetKind = iota
	formWidgetBoolean
	formWidgetInteger
	formWidgetNumber
	formWidgetEnum
	formWidgetArray
	formWidgetMultiEnum
)

type formActionKind int

const (
	formActionSubmit formActionKind = iota
	formActionPreview
	formActionCopyCommand
	formActionToggleShell
)

const (
	defaultFormInputMaxLength = 8192
	enumPopupThreshold        = 5
)

type formFieldState struct {
	Schema           FormFieldSchema
	Kind             formWidgetKind
	Input            textinput.Model
	BoolVal          bool
	EnumIdx          int
	InvalidEnumInit  bool
	InvalidEnumValue string
	MultiSelected    []bool
	MultiOrder       []int
	MultiHasOrder    bool
	MultiRawOverride []any
	StructuredArray  bool
	InitErr          string
	Touched          bool
	InitialSet       bool
	CompiledPattern  *regexp.Regexp
	Err              string
}

// FormViewModel holds state for the interactive schema-driven form and command builder.
type FormViewModel struct {
	Config       *FormDisplayConfig
	Fields       []formFieldState
	KeyMode      KeyMode
	ShellDialect ShellDialect
	NoColor      bool

	FocusIdx      int
	ScrollTop     int
	ShowAllErrors bool

	Submitting          bool
	Previewing          bool
	AsyncReqID          int
	PendingAsyncCmd     tea.Cmd
	PendingSyncAction   string
	PendingSubmitResult FormResult

	OnFormSubmit  FormSubmitFunc
	OnFormPreview FormPreviewFunc

	FlashMsg   string
	FlashError bool
	FlashTimer int

	EnumPopupOpen         bool
	EnumPopupMulti        bool
	EnumPopupFilterActive bool
	EnumPopupNavigated    bool
	EnumPopupMultiChecks  []bool
	EnumPopupMultiCounts  []int
	EnumPopupFieldIdx     int
	EnumFilterInput       textinput.Model
	EnumPopupSelected     int
	EnumPopupScroll       int

	Width  int
	Height int
}

type formFlashClearMsg struct {
	ID int
}

type formSubmitResultMsg struct {
	ReqID  int
	Result FormResult
	Err    error
}

type formPreviewResultMsg struct {
	ReqID int
	Data  any
	Err   error
}

type formCancelMsg struct{}

type formHardQuitMsg struct{}

type formParentReturnState struct {
	ViewMode          string
	Node              any
	ProjectionRoot    any
	ProjectionExpr    string
	Path              string
	PathKeys          []string
	DetailSourcePath  string
	PathInputValue    string
	ExprDisplay       string
	ExprType          string
	AllRows           []table.Row
	AllRowKeys        []string
	TableCursor       int
	DisplaySchema     *DisplaySchema
	ListViewState     *ListViewModel
	ListSelectedID    string
	ListSelectedPath  string
	ListDrillStack    []listDrillFrame
	DetailDrillStack  []detailDrillFrame
	DetailViewState   *DetailViewModel
	GraphViewState    *GraphViewModel
	GraphSelectedID   string
	PlanViewState     *PlanViewModel
	PlanSelectedID    string
	SplitFocusedRight bool
	SplitRightScroll  int
	LiveUpdateSeq     int
}

type formPreviewReturnState struct {
	Root             any
	Node             any
	ProjectionRoot   any
	ProjectionExpr   string
	Path             string
	PathKeys         []string
	DetailSourcePath string
	PathInputValue   string
	ExprDisplay      string
	ExprType         string
	AllRows          []table.Row
	AllRowKeys       []string
	TableCursor      int
	DisplaySchema    *DisplaySchema
	FormViewState    *FormViewModel
	ParentState      *formParentReturnState
	ShowRawView      bool
	PreRawViewMode   string
	DecodedActive    bool
	DecodedPath      string
}

func buildFormViewModel(
	node any,
	schema *DisplaySchema,
	keyMode KeyMode,
	noColor bool,
	onSubmit FormSubmitFunc,
	onPreview FormPreviewFunc,
	width, height int,
) *FormViewModel {
	return buildFormViewModelWithDialect(node, schema, keyMode, noColor, onSubmit, onPreview, width, height, "")
}

func resolveInitialFormShellDialect(override ShellDialect, cfg *FormDisplayConfig) ShellDialect {
	if override != "" {
		return ResolveShellDialect(override)
	}
	return ResolveShellDialect(cfg.EffectiveShellDialect())
}

func buildFormViewModelWithDialect(
	node any,
	schema *DisplaySchema,
	keyMode KeyMode,
	noColor bool,
	onSubmit FormSubmitFunc,
	onPreview FormPreviewFunc,
	width, height int,
	shellDialect ShellDialect,
) *FormViewModel {
	if schema == nil || schema.Form == nil {
		return nil
	}

	cfg := schema.Form
	initMap, _ := coerceDetailMap(node)
	if cfg.ValuesField != "" && initMap != nil {
		if nested, ok := coerceDetailMap(initMap[cfg.ValuesField]); ok {
			initMap = nested
		}
	}

	fieldSchemas := cfg.Fields
	fields := make([]formFieldState, 0, len(fieldSchemas))

	innerW := clampFormInnerWidth(width)
	inputW := fieldInputBodyWidth(innerW, 0)

	for _, fs := range fieldSchemas {
		st := initFormFieldState(fs, initMap, inputW, noColor)
		fields = append(fields, st)
	}

	ef := textinput.New()
	ef.Prompt = "Filter: "
	ef.Placeholder = "Type to filter options..."
	ef.CharLimit = 256
	ef.SetWidth(popupFilterBodyWidth(innerW, ef.Prompt))
	applyStatusInputStyles(&ef, noColor)
	ef.Blur()

	fv := &FormViewModel{
		Config:          cfg,
		Fields:          fields,
		KeyMode:         keyMode,
		ShellDialect:    resolveInitialFormShellDialect(shellDialect, cfg),
		NoColor:         noColor,
		OnFormSubmit:    onSubmit,
		OnFormPreview:   onPreview,
		EnumFilterInput: ef,
		Width:           width,
		Height:          height,
	}
	fv.syncFocus()
	fv.revalidateFields()
	return fv
}

func clampFormInnerWidth(totalWidth int) int {
	if totalWidth <= 0 {
		return 78
	}
	innerW := totalWidth - 2
	if innerW < 1 {
		return 1
	}
	return innerW
}

func fieldInputBodyWidth(innerW, suffixWidth int) int {
	// Account for 4-space widget indent, 2-column prompt, 1-column cursor, and optional inline suffix.
	w := innerW - 7 - suffixWidth
	if w < 1 {
		w = 1
	}
	if w > 96 {
		w = 96
	}
	return w
}

func popupFilterBodyWidth(innerW int, prompt string) int {
	w := innerW - 3 - runewidth.StringWidth(prompt)
	if w < 1 {
		w = 1
	}
	if w > 96 {
		w = 96
	}
	return w
}

func effectiveFormCharLimit(fs FormFieldSchema) int {
	limit := defaultFormInputMaxLength
	if fs.MaxLength != nil && *fs.MaxLength >= limit {
		if *fs.MaxLength <= math.MaxInt-64 {
			limit = *fs.MaxLength + 64
		} else {
			limit = math.MaxInt
		}
	}
	return limit
}

func configureFormTextInputMask(ti *textinput.Model, fs FormFieldSchema) {
	if fs.IsSecret() {
		ti.EchoMode = textinput.EchoPassword
		ti.EchoCharacter = '•'
	}
}

func initFormFieldState(fs FormFieldSchema, initMap map[string]any, inputW int, noColor bool) formFieldState {
	kind := classifyFormWidget(fs)
	st := formFieldState{
		Schema:  fs,
		Kind:    kind,
		EnumIdx: -1,
	}
	if fs.Pattern != "" {
		if re, err := regexp.Compile(fs.Pattern); err == nil {
			st.CompiledPattern = re
		}
	}

	var rawInit any
	hasInit := false
	if initMap != nil {
		if v, exists := initMap[fs.Name]; exists && v != nil {
			rawInit = v
			hasInit = true
		}
	}

	switch kind {
	case formWidgetBoolean:
		if hasInit {
			if b, ok := coerceFormBool(rawInit); ok {
				st.BoolVal = b
				st.InitialSet = true
				defBool, _ := coerceFormBool(fs.Default)
				st.Touched = b != defBool
			}
		} else if b, ok := coerceFormBool(fs.Default); ok {
			st.BoolVal = b
		}

	case formWidgetEnum:
		if hasInit {
			s := formatScalarDefault(rawInit)
			if idx := matchEnumOptionIndex(fs, s); idx >= 0 {
				st.EnumIdx = idx
				st.InitialSet = true
				st.Touched = true
			} else if s != "" || fs.Required {
				st.InvalidEnumInit = true
				st.InvalidEnumValue = s
				st.InitialSet = true
				st.Touched = true
			}
		}
		if !st.InitialSet && st.EnumIdx < 0 && fs.Default != nil {
			s := formatScalarDefault(fs.Default)
			if idx := matchEnumOptionIndex(fs, s); idx >= 0 {
				st.EnumIdx = idx
			}
		}
		if !st.InitialSet && st.EnumIdx < 0 && fs.Required && len(fs.Enum) > 0 && fs.Default == nil {
			st.EnumIdx = 0
		}

	case formWidgetInteger, formWidgetNumber:
		ti := textinput.New()
		ti.Prompt = "> "
		ti.CharLimit = 256
		configureFormTextInputMask(&ti, fs)
		if fs.Default != nil {
			if fs.IsSecret() {
				ti.Placeholder = MaskedSecretPlaceholder
			} else {
				ti.Placeholder = formatter.EscapeControlChars(formatScalarDefault(fs.Default))
			}
		}
		if hasInit {
			s := stripCRLF(formatScalarDefault(rawInit))
			if s != "" {
				ti.SetValue(s)
				ti.SetCursor(len(s))
				st.InitialSet = true
				st.Touched = true
			}
		}
		ti.SetWidth(inputW)
		applyStatusInputStyles(&ti, noColor)
		st.Input = ti

	case formWidgetMultiEnum:
		st.MultiSelected = make([]bool, len(fs.ItemsEnum))
		defSelected, defOrder, defOverride, hasDef := parseMultiEnumInput(fs, fs.Default)
		if hasInit {
			initSelected, initOrder, initOverride, ok := parseMultiEnumInput(fs, rawInit)
			if ok {
				st.MultiSelected = initSelected
				st.MultiOrder = initOrder
				st.MultiHasOrder = len(initOverride) == 0
				st.MultiRawOverride = initOverride
				st.InitialSet = true
				st.Touched = !hasDef || len(initOverride) > 0 || len(defOverride) > 0 || !slices.Equal(initOrder, defOrder)
			}
		} else if hasDef {
			st.MultiSelected = defSelected
			st.MultiOrder = defOrder
			st.MultiHasOrder = len(defOverride) == 0
			st.MultiRawOverride = defOverride
		}

	case formWidgetArray:
		ti := textinput.New()
		ti.Prompt = "> "
		ti.CharLimit = effectiveFormCharLimit(fs)
		configureFormTextInputMask(&ti, fs)
		st.StructuredArray = isStructuredArrayField(fs, rawInit)
		if st.StructuredArray {
			switch {
			case fs.IsSecret() && fs.Default != nil:
				ti.Placeholder = MaskedSecretPlaceholder
			case fs.Default != nil:
				ti.Placeholder = formatter.EscapeControlChars(formatStructuredArrayPlaceholder(fs.Default))
			case fs.ItemsType == "array":
				ti.Placeholder = `[["item1","item2"]]`
			default:
				ti.Placeholder = `[{"key":"value"}]`
			}
			if hasInit {
				var s string
				if rawStr, ok := rawInit.(string); ok {
					s = stripCRLF(rawStr)
				} else if elems, errMsg := normalizeStructuredArrayValueWithErr(rawInit); errMsg != "" {
					st.InitErr = errMsg
					st.Err = errMsg
					st.InitialSet = true
					st.Touched = true
				} else if len(elems) > 0 {
					if encoded, encOK := encodeJSONToken(elems); encOK {
						s = string(encoded)
					} else {
						st.InitErr = "must be a valid JSON array"
						st.Err = st.InitErr
						st.InitialSet = true
						st.Touched = true
					}
				} else {
					s = "[]"
				}
				if s != "" {
					ti.SetValue(s)
					ti.SetCursor(len(s))
					st.InitialSet = true
					st.Touched = true
				}
			}
		} else {
			switch {
			case fs.IsSecret() && fs.Default != nil:
				ti.Placeholder = MaskedSecretPlaceholder
			case fs.Default != nil:
				ti.Placeholder = formatter.EscapeControlChars(formatArrayDefault(fs.Default))
			case len(fs.ItemsEnum) > 0 && !fs.IsSecret():
				ti.Placeholder = formatter.EscapeControlChars(strings.Join(fs.ItemsEnum, ", "))
			default:
				ti.Placeholder = "item1, item2"
			}
			if hasInit {
				s := stripCRLF(formatArrayDefault(rawInit))
				if s != "" {
					ti.SetValue(s)
					ti.SetCursor(len(s))
					st.InitialSet = true
					st.Touched = true
				}
			}
		}
		ti.SetWidth(inputW)
		applyStatusInputStyles(&ti, noColor)
		st.Input = ti

	case formWidgetString:
		ti := textinput.New()
		ti.Prompt = "> "
		ti.CharLimit = effectiveFormCharLimit(fs)
		configureFormTextInputMask(&ti, fs)
		if fs.Default != nil {
			if fs.IsSecret() {
				ti.Placeholder = MaskedSecretPlaceholder
			} else {
				ti.Placeholder = formatter.EscapeControlChars(formatScalarDefault(fs.Default))
			}
		}
		if hasInit {
			s := stripCRLF(formatScalarDefault(rawInit))
			if s != "" {
				ti.SetValue(s)
				ti.SetCursor(len(s))
				st.InitialSet = true
				st.Touched = true
			}
		}
		ti.SetWidth(inputW)
		applyStatusInputStyles(&ti, noColor)
		st.Input = ti
	}

	return st
}

func classifyFormWidget(fs FormFieldSchema) formWidgetKind {
	if fs.Type == "array" {
		if len(fs.ItemsEnum) > 0 {
			return formWidgetMultiEnum
		}
		return formWidgetArray
	}
	if len(fs.Enum) > 0 {
		return formWidgetEnum
	}
	switch fs.Type {
	case "boolean":
		return formWidgetBoolean
	case "integer":
		return formWidgetInteger
	case "number":
		return formWidgetNumber
	default:
		return formWidgetString
	}
}

func isTextWidgetKind(k formWidgetKind) bool {
	switch k {
	case formWidgetString, formWidgetInteger, formWidgetNumber, formWidgetArray:
		return true
	case formWidgetBoolean, formWidgetEnum, formWidgetMultiEnum:
		return false
	default:
		return false
	}
}

// HasFocusedTextInput reports whether an editable text field (or enum filter popup) currently holds focus.
func (fv *FormViewModel) HasFocusedTextInput() bool {
	if fv == nil {
		return false
	}
	if fv.EnumPopupOpen {
		if fv.EnumPopupMulti {
			return fv.EnumPopupFilterActive
		}
		return true
	}
	if fv.FocusIdx >= 0 && fv.FocusIdx < len(fv.Fields) {
		return isTextWidgetKind(fv.Fields[fv.FocusIdx].Kind)
	}
	return false
}

// IsMaskedInput reports whether the currently focused input echoes masked characters,
// allowing keystroke debug logging to suppress secret keystrokes across all widget types.
func (fv *FormViewModel) IsMaskedInput() bool {
	if fv == nil {
		return false
	}
	if fv.EnumPopupOpen {
		return fv.EnumPopupFieldIdx >= 0 && fv.EnumPopupFieldIdx < len(fv.Fields) &&
			fv.Fields[fv.EnumPopupFieldIdx].Schema.IsSecret()
	}
	if fv.FocusIdx >= 0 && fv.FocusIdx < len(fv.Fields) {
		return fv.Fields[fv.FocusIdx].Schema.IsSecret()
	}
	return false
}

func (fv *FormViewModel) availableActions() []formActionKind {
	if fv != nil && fv.OnFormPreview != nil {
		return []formActionKind{formActionSubmit, formActionPreview, formActionCopyCommand, formActionToggleShell}
	}
	return []formActionKind{formActionSubmit, formActionCopyCommand, formActionToggleShell}
}

func (fv *FormViewModel) totalFocusStops() int {
	return len(fv.Fields) + len(fv.availableActions())
}

func (fv *FormViewModel) syncFocus() {
	total := fv.totalFocusStops()
	if total == 0 {
		fv.FocusIdx = 0
		return
	}
	if fv.FocusIdx < 0 {
		fv.FocusIdx = 0
	}
	if fv.FocusIdx >= total {
		fv.FocusIdx = total - 1
	}

	innerW := clampFormInnerWidth(fv.Width)
	resizeTextInput(&fv.EnumFilterInput, popupFilterBodyWidth(innerW, fv.EnumFilterInput.Prompt))
	applyStatusInputStyles(&fv.EnumFilterInput, fv.NoColor)

	baseInputW := fieldInputBodyWidth(innerW, 0)
	for i := range fv.Fields {
		if !isTextWidgetKind(fv.Fields[i].Kind) {
			continue
		}
		resizeTextInput(&fv.Fields[i].Input, baseInputW)
		applyStatusInputStyles(&fv.Fields[i].Input, fv.NoColor)
		if !fv.EnumPopupOpen && i == fv.FocusIdx {
			fv.Fields[i].Input.Prompt = "> "
			_ = fv.Fields[i].Input.Focus()
		} else {
			fv.Fields[i].Input.Prompt = "  "
			fv.Fields[i].Input.Blur()
		}
	}
}

// Title implements CustomView.
func (fv *FormViewModel) Title() string {
	if fv == nil || fv.Config == nil {
		return "Form"
	}
	if strings.TrimSpace(fv.Config.Title) != "" {
		return formatter.EscapeControlChars(strings.TrimSpace(fv.Config.Title))
	}
	if strings.TrimSpace(fv.Config.Target) != "" {
		return formatter.EscapeControlChars(strings.TrimSpace(fv.Config.Target))
	}
	return "Form"
}

// RowCount implements CustomView.
func (fv *FormViewModel) RowCount() (count int, selected int, label string) {
	if fv == nil {
		return 0, 0, "form"
	}
	n := len(fv.Fields)
	if n == 0 {
		return 0, 0, "form"
	}
	if fv.FocusIdx >= n {
		return n, n, fmt.Sprintf("form: %d fields", n)
	}
	return n, fv.FocusIdx + 1, fmt.Sprintf("form: %d/%d", fv.FocusIdx+1, n)
}

// FlashMessage implements CustomView.
func (fv *FormViewModel) FlashMessage() (msg string, isError bool) {
	if fv == nil || fv.FlashMsg == "" {
		return "", false
	}
	return fv.FlashMsg, fv.FlashError
}

// SearchTitle implements CustomView.
func (fv *FormViewModel) SearchTitle() string { return "" }

// HandlesSearch implements CustomView.
func (fv *FormViewModel) HandlesSearch() bool { return false }

// Init implements CustomView.
func (fv *FormViewModel) Init() tea.Cmd {
	if fv != nil && fv.HasFocusedTextInput() {
		return textinput.Blink
	}
	return nil
}

// FooterBar implements CustomView.
func (fv *FormViewModel) FooterBar() string {
	if fv == nil {
		return ""
	}
	fkeyStyle := lipgloss.NewStyle().Bold(true)
	if !fv.NoColor {
		fkeyStyle = fkeyStyle.Foreground(lipgloss.Color("15")).Background(lipgloss.Color("240"))
	} else {
		fkeyStyle = fkeyStyle.Foreground(lipgloss.Color("#000000")).Background(lipgloss.Color("#ffffff"))
	}

	var parts []string
	var shellKey string
	switch fv.KeyMode {
	case KeyModeEmacs:
		parts = append(parts, fkeyStyle.Render("F1"), "help", fkeyStyle.Render("Tab/C-n/p"), "field", fkeyStyle.Render("C-s"), "submit")
		if fv.OnFormPreview != nil {
			parts = append(parts, fkeyStyle.Render("M-d"), "preview")
		}
		parts = append(parts, fkeyStyle.Render("M-w"), "copy cmd")
		shellKey = "M-t"
	case KeyModeFunction:
		parts = append(parts, fkeyStyle.Render("F1"), "help", fkeyStyle.Render("Tab/↑↓"), "field", fkeyStyle.Render("F9"), "submit")
		if fv.OnFormPreview != nil {
			parts = append(parts, fkeyStyle.Render("F8"), "preview")
		}
		parts = append(parts, fkeyStyle.Render("F5"), "copy cmd")
		shellKey = "F6"
	case KeyModeVim:
		fallthrough
	default:
		parts = append(parts, fkeyStyle.Render("F1"), "help", fkeyStyle.Render("Tab/↑↓"), "field", fkeyStyle.Render("Ctrl+s"), "submit")
		if fv.OnFormPreview != nil {
			parts = append(parts, fkeyStyle.Render("Alt+d"), "preview")
		}
		if !fv.EnumPopupOpen && !fv.HasFocusedTextInput() {
			parts = append(parts, fkeyStyle.Render("y"), "copy cmd")
		}
		shellKey = "Alt+t"
	}

	if !fv.EnumPopupOpen && shellKey != "" {
		withShell := make([]string, 0, len(parts)+4)
		withShell = append(withShell, parts...)
		withShell = append(withShell, fkeyStyle.Render(shellKey), "shell", fkeyStyle.Render("Esc"), "cancel")
		withShellStr := strings.Join(withShell, " ")
		if fv.Width <= 0 || ansiVisibleWidth(withShellStr) < fv.Width {
			return withShellStr
		}
	}
	parts = append(parts, fkeyStyle.Render("Esc"), "cancel")
	return strings.Join(parts, " ")
}

// Update implements CustomView.
func (fv *FormViewModel) Update(msg tea.Msg) (CustomView, tea.Cmd) {
	if fv == nil {
		return fv, nil
	}
	switch msg := msg.(type) {
	case formFlashClearMsg:
		if msg.ID == fv.FlashTimer {
			fv.FlashMsg = ""
			fv.FlashError = false
		}
		return fv, nil

	case tea.PasteMsg:
		return fv, fv.applyPaste(msg.Content)

	case tea.KeyPressMsg:
		updated, cmd, _ := fv.handleKeyWithHandled(msg)
		return updated, cmd

	default:
		if fv.HasFocusedTextInput() {
			if pasted, ok := extractTextInputPasteMsg(msg); ok {
				return fv, fv.applyPaste(pasted)
			}
			if (fv.Submitting || fv.Previewing) && !isCursorBlinkMsg(msg) {
				return fv, nil
			}
			if fv.EnumPopupOpen {
				var cmd tea.Cmd
				fv.EnumFilterInput, cmd = fv.EnumFilterInput.Update(msg)
				return fv, cmd
			}
			if fv.FocusIdx >= 0 && fv.FocusIdx < len(fv.Fields) && isTextWidgetKind(fv.Fields[fv.FocusIdx].Kind) {
				var cmd tea.Cmd
				fv.Fields[fv.FocusIdx].Input, cmd = fv.Fields[fv.FocusIdx].Input.Update(msg)
				return fv, cmd
			}
		}
	}
	return fv, nil
}

func (fv *FormViewModel) applyPaste(raw string) tea.Cmd {
	if fv.Submitting || fv.Previewing {
		return nil
	}
	clean := stripCRLF(raw)
	if clean == "" {
		return nil
	}
	if fv.EnumPopupOpen {
		if fv.EnumPopupMulti && !fv.EnumPopupFilterActive {
			return nil
		}
		var cmd tea.Cmd
		fv.EnumFilterInput, cmd = fv.EnumFilterInput.Update(tea.PasteMsg{Content: clean})
		fv.EnumPopupNavigated = false
		fv.EnumPopupSelected = 0
		fv.EnumPopupScroll = 0
		return cmd
	}
	if fv.FocusIdx >= 0 && fv.FocusIdx < len(fv.Fields) && isTextWidgetKind(fv.Fields[fv.FocusIdx].Kind) {
		var cmd tea.Cmd
		fv.Fields[fv.FocusIdx].Input, cmd = fv.Fields[fv.FocusIdx].Input.Update(tea.PasteMsg{Content: clean})
		fv.Fields[fv.FocusIdx].Touched = true
		fv.revalidateFields()
		return cmd
	}
	return nil
}

func normalizeFormKey(msg tea.KeyPressMsg) string {
	switch msg.Code {
	case 0x00:
		return "ctrl+space"
	case 0x03:
		return "ctrl+c"
	case 0x13:
		return "ctrl+s"
	case 0x15:
		return "ctrl+u"
	case 0x07:
		return "ctrl+g"
	case 0x0e:
		return "ctrl+n"
	case 0x10:
		return "ctrl+p"
	case 0x11:
		return "ctrl+q"
	case tea.KeySpace:
		if msg.Mod&tea.ModCtrl != 0 {
			return "ctrl+space"
		}
		if msg.Mod == 0 {
			return "space"
		}
	case tea.KeyEscape:
		if msg.Mod == 0 {
			return "esc"
		}
	case tea.KeyEnter:
		if msg.Mod == 0 {
			return "enter"
		}
	case tea.KeyTab:
		if msg.Mod&tea.ModShift != 0 {
			return "shift+tab"
		}
		if msg.Mod == 0 {
			return "tab"
		}
	case tea.KeyUp:
		if msg.Mod&tea.ModAlt != 0 {
			return "alt+up"
		}
	case tea.KeyDown:
		if msg.Mod&tea.ModAlt != 0 {
			return "alt+down"
		}
	}
	return msg.String()
}

func (fv *FormViewModel) handleKeyWithHandled(msg tea.KeyPressMsg) (*FormViewModel, tea.Cmd, bool) {
	keyStr := normalizeFormKey(msg)
	fv.PendingSyncAction = ""

	if keyStr == "ctrl+c" {
		// Invalidate any in-flight async request and perform an unconditional quit.
		fv.AsyncReqID++
		fv.Submitting = false
		fv.Previewing = false
		fv.PendingAsyncCmd = nil
		fv.PendingSyncAction = "quit"
		return fv, func() tea.Msg { return formHardQuitMsg{} }, true
	}

	if fv.Submitting || fv.Previewing {
		return fv, nil, true
	}

	if fv.EnumPopupOpen {
		if fv.EnumPopupMulti {
			return fv.handleMultiEnumPopupKey(msg, keyStr)
		}
		return fv.handleEnumPopupKey(msg, keyStr)
	}

	// Global mode-safe form shortcuts.
	if fv.isSubmitShortcut(keyStr) {
		return fv, fv.triggerSubmit(), true
	}
	if fv.isPreviewShortcut(keyStr) {
		return fv, fv.triggerPreview(), true
	}
	if fv.isCopyCommandShortcut(keyStr) {
		return fv, fv.copyCommandToClipboard(), true
	}
	if fv.isToggleShellShortcut(keyStr) {
		return fv, fv.toggleShellDialect(), true
	}
	if fv.isCancelShortcut(keyStr) {
		fv.PendingSyncAction = "cancel"
		return fv, func() tea.Msg { return formCancelMsg{} }, true
	}

	// Universal & mode-specific focus movement across fields and bottom action bar.
	switch keyStr {
	case "tab":
		fv.moveFocusDelta(1)
		return fv, nil, true
	case "shift+tab":
		fv.moveFocusDelta(-1)
		return fv, nil, true
	case "up":
		fv.moveFocusVertical(-1)
		return fv, nil, true
	case "down":
		fv.moveFocusVertical(1)
		return fv, nil, true
	}
	if fv.KeyMode == KeyModeEmacs {
		switch keyStr {
		case "ctrl+p":
			fv.moveFocusVertical(-1)
			return fv, nil, true
		case "ctrl+n":
			fv.moveFocusVertical(1)
			return fv, nil, true
		}
	}
	if fv.KeyMode == KeyModeVim && !fv.HasFocusedTextInput() {
		switch keyStr {
		case "k":
			fv.moveFocusVertical(-1)
			return fv, nil, true
		case "j":
			fv.moveFocusVertical(1)
			return fv, nil, true
		}
	}

	// Bottom action bar interaction.
	if fv.FocusIdx >= len(fv.Fields) {
		return fv.handleActionBarKey(keyStr)
	}

	// Field widget interaction.
	if len(fv.Fields) == 0 {
		if isStatusFunctionKey(keyStr) {
			return fv, nil, false
		}
		return fv, nil, true
	}

	return fv.handleFieldKey(fv.FocusIdx, msg, keyStr)
}

func (fv *FormViewModel) isSubmitShortcut(keyStr string) bool {
	switch fv.KeyMode {
	case KeyModeFunction:
		return keyStr == "f9"
	case KeyModeVim, KeyModeEmacs:
		return keyStr == "ctrl+s"
	default:
		return keyStr == "ctrl+s"
	}
}

func (fv *FormViewModel) isPreviewShortcut(keyStr string) bool {
	if fv.OnFormPreview == nil {
		return false
	}
	switch fv.KeyMode {
	case KeyModeFunction:
		return keyStr == "f8"
	case KeyModeVim, KeyModeEmacs:
		return keyStr == "alt+d"
	default:
		return keyStr == "alt+d"
	}
}

func (fv *FormViewModel) isCopyCommandShortcut(keyStr string) bool {
	switch fv.KeyMode {
	case KeyModeFunction:
		return keyStr == "f5"
	case KeyModeEmacs:
		return keyStr == "alt+w"
	case KeyModeVim:
		return keyStr == "y" && !fv.HasFocusedTextInput()
	default:
		return false
	}
}

func (fv *FormViewModel) isToggleShellShortcut(keyStr string) bool {
	switch fv.KeyMode {
	case KeyModeFunction:
		return keyStr == "f6"
	case KeyModeVim, KeyModeEmacs:
		return keyStr == "alt+t"
	default:
		return keyStr == "alt+t"
	}
}

func (fv *FormViewModel) isCancelShortcut(keyStr string) bool {
	if keyStr == "esc" {
		return true
	}
	switch fv.KeyMode {
	case KeyModeFunction:
		return keyStr == "f10"
	case KeyModeEmacs:
		return keyStr == "ctrl+g" || keyStr == "ctrl+q"
	case KeyModeVim:
		return keyStr == "q" && !fv.HasFocusedTextInput()
	default:
		return false
	}
}

func (fv *FormViewModel) moveFocusDelta(delta int) {
	total := fv.totalFocusStops()
	if total <= 0 {
		return
	}
	fv.FocusIdx = (fv.FocusIdx + delta + total) % total
	fv.syncFocus()
}

func (fv *FormViewModel) moveFocusVertical(dir int) {
	n := len(fv.Fields)
	if dir < 0 {
		if fv.FocusIdx >= n {
			if n > 0 {
				fv.FocusIdx = n - 1
			} else {
				fv.FocusIdx = 0
			}
		} else if fv.FocusIdx > 0 {
			fv.FocusIdx--
		}
	} else {
		if fv.FocusIdx < n-1 {
			fv.FocusIdx++
		} else if fv.FocusIdx == n-1 {
			fv.FocusIdx = n
		}
	}
	fv.syncFocus()
}

func (fv *FormViewModel) handleActionBarKey(keyStr string) (*FormViewModel, tea.Cmd, bool) {
	actions := fv.availableActions()
	btnIdx := fv.FocusIdx - len(fv.Fields)
	if btnIdx < 0 || btnIdx >= len(actions) {
		btnIdx = 0
		fv.FocusIdx = len(fv.Fields)
	}

	isLeft := keyStr == "left" || (fv.KeyMode == KeyModeVim && keyStr == "h") || (fv.KeyMode == KeyModeEmacs && keyStr == "ctrl+b")
	isRight := keyStr == "right" || (fv.KeyMode == KeyModeVim && keyStr == "l") || (fv.KeyMode == KeyModeEmacs && keyStr == "ctrl+f")

	if isLeft {
		if btnIdx > 0 {
			fv.FocusIdx--
			fv.syncFocus()
		}
		return fv, nil, true
	}
	if isRight {
		if btnIdx < len(actions)-1 {
			fv.FocusIdx++
			fv.syncFocus()
		}
		return fv, nil, true
	}
	if keyStr == "enter" || keyStr == "space" || keyStr == " " {
		switch actions[btnIdx] {
		case formActionSubmit:
			return fv, fv.triggerSubmit(), true
		case formActionPreview:
			return fv, fv.triggerPreview(), true
		case formActionCopyCommand:
			return fv, fv.copyCommandToClipboard(), true
		case formActionToggleShell:
			return fv, fv.toggleShellDialect(), true
		}
	}
	if isStatusFunctionKey(keyStr) {
		return fv, nil, false
	}
	return fv, nil, true
}

func (fv *FormViewModel) handleFieldKey(idx int, msg tea.KeyPressMsg, keyStr string) (*FormViewModel, tea.Cmd, bool) {
	f := &fv.Fields[idx]

	switch f.Kind {
	case formWidgetBoolean:
		isToggle := keyStr == "space" || keyStr == " " || keyStr == "left" || keyStr == "right" ||
			(fv.KeyMode == KeyModeVim && (keyStr == "h" || keyStr == "l")) ||
			(fv.KeyMode == KeyModeEmacs && (keyStr == "ctrl+b" || keyStr == "ctrl+f"))
		if isToggle {
			f.BoolVal = !f.BoolVal
			f.Touched = true
			fv.revalidateFields()
			return fv, nil, true
		}
		if keyStr == "enter" {
			fv.moveFocusDelta(1)
			return fv, nil, true
		}
		if isStatusFunctionKey(keyStr) {
			return fv, nil, false
		}
		return fv, nil, true

	case formWidgetEnum:
		isLeft := keyStr == "left" || (fv.KeyMode == KeyModeVim && keyStr == "h") || (fv.KeyMode == KeyModeEmacs && keyStr == "ctrl+b")
		isRight := keyStr == "right" || (fv.KeyMode == KeyModeVim && keyStr == "l") || (fv.KeyMode == KeyModeEmacs && keyStr == "ctrl+f")
		if isLeft {
			fv.stepEnum(idx, -1)
			return fv, nil, true
		}
		if isRight {
			fv.stepEnum(idx, 1)
			return fv, nil, true
		}
		if keyStr == "enter" {
			if len(f.Schema.Enum) > enumPopupThreshold {
				fv.openEnumPopup(idx)
				return fv, textinput.Blink, true
			}
			fv.moveFocusDelta(1)
			return fv, nil, true
		}
		if isStatusFunctionKey(keyStr) {
			return fv, nil, false
		}
		return fv, nil, true

	case formWidgetMultiEnum:
		if keyStr == "enter" || keyStr == "space" || keyStr == " " {
			cmd := fv.openMultiEnumPopup(idx)
			return fv, cmd, true
		}
		if keyStr == "ctrl+u" {
			for i := range f.MultiSelected {
				f.MultiSelected[i] = false
			}
			f.MultiOrder = nil
			f.MultiHasOrder = false
			f.MultiRawOverride = nil
			f.Touched = true
			fv.revalidateFields()
			return fv, nil, true
		}
		if isStatusFunctionKey(keyStr) {
			return fv, nil, false
		}
		return fv, nil, true

	case formWidgetInteger, formWidgetNumber:
		if keyStr == "alt+up" {
			fv.stepNumber(idx, 1)
			return fv, nil, true
		}
		if keyStr == "alt+down" {
			fv.stepNumber(idx, -1)
			return fv, nil, true
		}
		if keyStr == "ctrl+u" {
			f.Input.SetValue("")
			f.Input.SetCursor(0)
			f.Touched = true
			fv.revalidateFields()
			return fv, nil, true
		}
		if keyStr == "enter" {
			fv.moveFocusDelta(1)
			return fv, nil, true
		}
		if isStatusFunctionKey(keyStr) {
			return fv, nil, false
		}
		prevVal := f.Input.Value()
		var cmd tea.Cmd
		f.Input, cmd = f.Input.Update(msg)
		if f.Input.Value() != prevVal {
			f.Touched = true
			fv.revalidateFields()
		}
		return fv, cmd, true

	case formWidgetString, formWidgetArray:
		if keyStr == "ctrl+u" {
			f.Input.SetValue("")
			f.Input.SetCursor(0)
			f.InitErr = ""
			f.Touched = true
			fv.revalidateFields()
			return fv, nil, true
		}
		if keyStr == "enter" {
			fv.moveFocusDelta(1)
			return fv, nil, true
		}
		if isStatusFunctionKey(keyStr) {
			return fv, nil, false
		}
		prevVal := f.Input.Value()
		var cmd tea.Cmd
		f.Input, cmd = f.Input.Update(msg)
		if f.Input.Value() != prevVal {
			f.InitErr = ""
			f.Touched = true
			fv.revalidateFields()
		}
		return fv, cmd, true
	}

	return fv, nil, true
}

func (fv *FormViewModel) stepEnum(idx, dir int) {
	f := &fv.Fields[idx]
	n := len(f.Schema.Enum)
	if n == 0 {
		return
	}
	allowUnset := !f.Schema.Required && f.Schema.Default == nil
	switch {
	case allowUnset:
		span := n + 1
		pos := f.EnumIdx + 1
		pos = (pos + dir + span) % span
		f.EnumIdx = pos - 1
	case f.EnumIdx < 0:
		if dir >= 0 {
			f.EnumIdx = 0
		} else {
			f.EnumIdx = n - 1
		}
	default:
		f.EnumIdx = (f.EnumIdx + dir + n) % n
	}
	f.InvalidEnumInit = false
	f.InvalidEnumValue = ""
	f.Touched = true
	fv.revalidateFields()
}

func (fv *FormViewModel) openEnumPopup(idx int) {
	fv.EnumPopupOpen = true
	fv.EnumPopupMulti = false
	fv.EnumPopupFilterActive = true
	fv.EnumPopupNavigated = false
	fv.EnumPopupMultiChecks = nil
	fv.EnumPopupMultiCounts = nil
	fv.EnumPopupMultiCounts = nil
	fv.EnumPopupFieldIdx = idx
	fv.EnumFilterInput.SetValue("")
	fv.EnumFilterInput.SetCursor(0)
	if idx >= 0 && idx < len(fv.Fields) && fv.Fields[idx].Schema.IsSecret() {
		fv.EnumFilterInput.EchoMode = textinput.EchoPassword
		fv.EnumFilterInput.EchoCharacter = '•'
	} else {
		fv.EnumFilterInput.EchoMode = textinput.EchoNormal
		fv.EnumFilterInput.EchoCharacter = 0
	}
	_ = fv.EnumFilterInput.Focus()
	cur := fv.Fields[idx].EnumIdx
	if cur < 0 {
		cur = 0
	}
	fv.EnumPopupSelected = cur
	fv.EnumPopupScroll = 0
	fv.syncFocus()
}

func (fv *FormViewModel) openMultiEnumPopup(idx int) tea.Cmd {
	if idx < 0 || idx >= len(fv.Fields) {
		return nil
	}
	f := &fv.Fields[idx]
	counts := make([]int, len(f.Schema.ItemsEnum))
	for _, selIdx := range fv.multiEnumEffectiveIndices(f) {
		if selIdx >= 0 && selIdx < len(counts) {
			counts[selIdx]++
		}
	}
	checks := make([]bool, len(f.Schema.ItemsEnum))
	for i, c := range counts {
		checks[i] = c > 0
	}

	fv.EnumPopupOpen = true
	fv.EnumPopupMulti = true
	fv.EnumPopupNavigated = false
	fv.EnumPopupFieldIdx = idx
	fv.EnumPopupMultiChecks = checks
	fv.EnumPopupMultiCounts = counts
	fv.EnumFilterInput.SetValue("")
	fv.EnumFilterInput.SetCursor(0)

	fv.EnumPopupFilterActive = len(f.Schema.ItemsEnum) > enumPopupThreshold
	if fv.EnumPopupFilterActive {
		if f.Schema.IsSecret() {
			fv.EnumFilterInput.EchoMode = textinput.EchoPassword
			fv.EnumFilterInput.EchoCharacter = '•'
		} else {
			fv.EnumFilterInput.EchoMode = textinput.EchoNormal
			fv.EnumFilterInput.EchoCharacter = 0
		}
		_ = fv.EnumFilterInput.Focus()
	} else {
		fv.EnumFilterInput.EchoMode = textinput.EchoNormal
		fv.EnumFilterInput.EchoCharacter = 0
		fv.EnumFilterInput.Blur()
	}

	firstSel := 0
	if f.MultiHasOrder && len(f.MultiOrder) > 0 && f.MultiOrder[0] >= 0 && f.MultiOrder[0] < len(checks) {
		firstSel = f.MultiOrder[0]
	} else {
		for i, checked := range checks {
			if checked {
				firstSel = i
				break
			}
		}
	}
	fv.EnumPopupSelected = firstSel
	fv.EnumPopupScroll = 0
	fv.syncFocus()

	if fv.EnumPopupFilterActive {
		return textinput.Blink
	}
	return nil
}

func (fv *FormViewModel) closeEnumPopup() {
	fv.EnumPopupOpen = false
	fv.EnumPopupMulti = false
	fv.EnumPopupFilterActive = false
	fv.EnumPopupNavigated = false
	fv.EnumPopupMultiChecks = nil
	fv.EnumFilterInput.SetValue("")
	fv.EnumFilterInput.SetCursor(0)
	fv.EnumFilterInput.EchoMode = textinput.EchoNormal
	fv.EnumFilterInput.EchoCharacter = 0
	fv.EnumFilterInput.Blur()
	fv.syncFocus()
}

func (fv *FormViewModel) filteredEnumIndices() []int {
	if fv.EnumPopupFieldIdx < 0 || fv.EnumPopupFieldIdx >= len(fv.Fields) {
		return nil
	}
	opts := fv.Fields[fv.EnumPopupFieldIdx].Schema.Enum
	q := strings.ToLower(strings.TrimSpace(fv.EnumFilterInput.Value()))
	indices := make([]int, 0, len(opts))
	for i, opt := range opts {
		if q == "" || strings.Contains(strings.ToLower(opt), q) {
			indices = append(indices, i)
		}
	}
	return indices
}

func (fv *FormViewModel) handleEnumPopupKey(msg tea.KeyPressMsg, keyStr string) (*FormViewModel, tea.Cmd, bool) {
	filtered := fv.filteredEnumIndices()
	switch keyStr {
	case "esc", "ctrl+g":
		fv.closeEnumPopup()
		return fv, nil, true
	case "up", "ctrl+p":
		if fv.EnumPopupSelected > 0 {
			fv.EnumPopupSelected--
			if fv.EnumPopupSelected < fv.EnumPopupScroll {
				fv.EnumPopupScroll = fv.EnumPopupSelected
			}
		}
		return fv, nil, true
	case "down", "ctrl+n":
		if fv.EnumPopupSelected < len(filtered)-1 {
			fv.EnumPopupSelected++
			const popupMaxVisible = 8
			if fv.EnumPopupSelected >= fv.EnumPopupScroll+popupMaxVisible {
				fv.EnumPopupScroll = fv.EnumPopupSelected - popupMaxVisible + 1
			}
		}
		return fv, nil, true
	case "ctrl+u":
		fv.EnumFilterInput.SetValue("")
		fv.EnumFilterInput.SetCursor(0)
		fv.EnumPopupSelected = 0
		fv.EnumPopupScroll = 0
		return fv, nil, true
	case "enter":
		if len(filtered) > 0 {
			if fv.EnumPopupSelected >= len(filtered) {
				fv.EnumPopupSelected = len(filtered) - 1
			}
			chosen := filtered[fv.EnumPopupSelected]
			fv.Fields[fv.EnumPopupFieldIdx].EnumIdx = chosen
			fv.Fields[fv.EnumPopupFieldIdx].InvalidEnumInit = false
			fv.Fields[fv.EnumPopupFieldIdx].InvalidEnumValue = ""
			fv.Fields[fv.EnumPopupFieldIdx].Touched = true
			fv.revalidateFields()
			fv.closeEnumPopup()
		}
		return fv, nil, true
	}

	if isStatusFunctionKey(keyStr) {
		return fv, nil, false
	}

	prev := fv.EnumFilterInput.Value()
	var cmd tea.Cmd
	fv.EnumFilterInput, cmd = fv.EnumFilterInput.Update(msg)
	if fv.EnumFilterInput.Value() != prev {
		fv.EnumPopupNavigated = false
		fv.EnumPopupSelected = 0
		fv.EnumPopupScroll = 0
	}
	return fv, cmd, true
}

func (fv *FormViewModel) filteredMultiEnumIndices() []int {
	if fv.EnumPopupFieldIdx < 0 || fv.EnumPopupFieldIdx >= len(fv.Fields) {
		return nil
	}
	opts := fv.Fields[fv.EnumPopupFieldIdx].Schema.ItemsEnum
	if !fv.EnumPopupFilterActive {
		indices := make([]int, len(opts))
		for i := range opts {
			indices[i] = i
		}
		return indices
	}
	q := strings.ToLower(strings.TrimSpace(fv.EnumFilterInput.Value()))
	indices := make([]int, 0, len(opts))
	for i, opt := range opts {
		if q == "" || strings.Contains(strings.ToLower(opt), q) {
			indices = append(indices, i)
		}
	}
	return indices
}

func (fv *FormViewModel) multiFilterContinuesWithSpace() bool {
	if !fv.EnumPopupFilterActive || fv.EnumPopupNavigated || fv.EnumPopupFieldIdx < 0 || fv.EnumPopupFieldIdx >= len(fv.Fields) {
		return false
	}
	trimmedLeft := strings.TrimLeft(fv.EnumFilterInput.Value(), " \t\r\n")
	if trimmedLeft == "" {
		return false
	}
	needle := strings.ToLower(trimmedLeft) + " "
	for _, opt := range fv.Fields[fv.EnumPopupFieldIdx].Schema.ItemsEnum {
		if strings.Contains(strings.ToLower(opt), needle) {
			return true
		}
	}
	return false
}

func (fv *FormViewModel) multiFilterContinuesWithText(ch string) bool {
	if !fv.EnumPopupFilterActive || fv.EnumPopupFieldIdx < 0 || fv.EnumPopupFieldIdx >= len(fv.Fields) {
		return false
	}
	candidate := strings.ToLower(fv.EnumFilterInput.Value() + ch)
	for _, opt := range fv.Fields[fv.EnumPopupFieldIdx].Schema.ItemsEnum {
		if strings.Contains(strings.ToLower(opt), candidate) {
			return true
		}
	}
	return false
}

func (fv *FormViewModel) togglePopupMultiSelected(filtered []int) {
	if len(filtered) == 0 {
		return
	}
	if fv.EnumPopupSelected < 0 {
		fv.EnumPopupSelected = 0
	}
	if fv.EnumPopupSelected >= len(filtered) {
		fv.EnumPopupSelected = len(filtered) - 1
	}
	optIdx := filtered[fv.EnumPopupSelected]
	if optIdx >= 0 && optIdx < len(fv.EnumPopupMultiChecks) {
		if fv.EnumPopupMultiChecks[optIdx] {
			fv.EnumPopupMultiChecks[optIdx] = false
			if optIdx < len(fv.EnumPopupMultiCounts) {
				fv.EnumPopupMultiCounts[optIdx] = 0
			}
		} else {
			fv.EnumPopupMultiChecks[optIdx] = true
			if optIdx < len(fv.EnumPopupMultiCounts) {
				fv.EnumPopupMultiCounts[optIdx] = 1
			}
		}
	}
}

func (fv *FormViewModel) adjustPopupMultiCount(filtered []int, delta int) {
	if len(filtered) == 0 || fv.EnumPopupFieldIdx < 0 || fv.EnumPopupFieldIdx >= len(fv.Fields) {
		return
	}
	if fv.Fields[fv.EnumPopupFieldIdx].Schema.UniqueItems {
		return
	}
	if fv.EnumPopupSelected < 0 {
		fv.EnumPopupSelected = 0
	}
	if fv.EnumPopupSelected >= len(filtered) {
		fv.EnumPopupSelected = len(filtered) - 1
	}
	optIdx := filtered[fv.EnumPopupSelected]
	if optIdx < 0 || optIdx >= len(fv.EnumPopupMultiCounts) {
		return
	}
	next := fv.EnumPopupMultiCounts[optIdx] + delta
	if next < 0 {
		next = 0
	}
	fv.EnumPopupMultiCounts[optIdx] = next
	if optIdx < len(fv.EnumPopupMultiChecks) {
		fv.EnumPopupMultiChecks[optIdx] = next > 0
	}
}

func (fv *FormViewModel) handleMultiEnumPopupKey(msg tea.KeyPressMsg, keyStr string) (*FormViewModel, tea.Cmd, bool) {
	filtered := fv.filteredMultiEnumIndices()
	const popupMaxVisible = 8

	isUp := keyStr == "up" || keyStr == "ctrl+p" || (!fv.EnumPopupFilterActive && fv.KeyMode == KeyModeVim && keyStr == "k")
	isDown := keyStr == "down" || keyStr == "ctrl+n" || (!fv.EnumPopupFilterActive && fv.KeyMode == KeyModeVim && keyStr == "j")

	switch {
	case keyStr == "esc" || keyStr == "ctrl+g":
		fv.closeEnumPopup()
		return fv, nil, true

	case isUp:
		fv.EnumPopupNavigated = true
		if fv.EnumPopupSelected > 0 {
			fv.EnumPopupSelected--
			if fv.EnumPopupSelected < fv.EnumPopupScroll {
				fv.EnumPopupScroll = fv.EnumPopupSelected
			}
		}
		return fv, nil, true

	case isDown:
		fv.EnumPopupNavigated = true
		if fv.EnumPopupSelected < len(filtered)-1 {
			fv.EnumPopupSelected++
			if fv.EnumPopupSelected >= fv.EnumPopupScroll+popupMaxVisible {
				fv.EnumPopupScroll = fv.EnumPopupSelected - popupMaxVisible + 1
			}
		}
		return fv, nil, true

	case !fv.EnumPopupFilterActive && keyStr == "home":
		fv.EnumPopupNavigated = true
		fv.EnumPopupSelected = 0
		fv.EnumPopupScroll = 0
		return fv, nil, true

	case !fv.EnumPopupFilterActive && keyStr == "end":
		fv.EnumPopupNavigated = true
		if len(filtered) > 0 {
			fv.EnumPopupSelected = len(filtered) - 1
			if fv.EnumPopupSelected >= popupMaxVisible {
				fv.EnumPopupScroll = fv.EnumPopupSelected - popupMaxVisible + 1
			}
		}
		return fv, nil, true

	case keyStr == "tab" || keyStr == "ctrl+space":
		fv.togglePopupMultiSelected(filtered)
		return fv, nil, true

	case (keyStr == "space" || keyStr == " ") && (!fv.EnumPopupFilterActive || !fv.multiFilterContinuesWithSpace()):
		fv.togglePopupMultiSelected(filtered)
		return fv, nil, true

	case (keyStr == "+" || keyStr == "=") && fv.EnumPopupFieldIdx >= 0 && fv.EnumPopupFieldIdx < len(fv.Fields) && !fv.Fields[fv.EnumPopupFieldIdx].Schema.UniqueItems && !fv.multiFilterContinuesWithText(keyStr):
		fv.adjustPopupMultiCount(filtered, 1)
		return fv, nil, true

	case keyStr == "-" && fv.EnumPopupFieldIdx >= 0 && fv.EnumPopupFieldIdx < len(fv.Fields) && !fv.Fields[fv.EnumPopupFieldIdx].Schema.UniqueItems && !fv.multiFilterContinuesWithText(keyStr):
		fv.adjustPopupMultiCount(filtered, -1)
		return fv, nil, true

	case keyStr == "ctrl+u":
		if fv.EnumPopupFilterActive {
			fv.EnumFilterInput.SetValue("")
			fv.EnumFilterInput.SetCursor(0)
			fv.EnumPopupNavigated = false
			fv.EnumPopupSelected = 0
			fv.EnumPopupScroll = 0
		}
		return fv, nil, true

	case keyStr == "enter":
		if fv.EnumPopupFilterActive && strings.TrimSpace(fv.EnumFilterInput.Value()) != "" && len(filtered) == 0 {
			return fv, nil, true
		}
		if fv.EnumPopupFieldIdx >= 0 && fv.EnumPopupFieldIdx < len(fv.Fields) {
			field := &fv.Fields[fv.EnumPopupFieldIdx]
			updated := make([]bool, len(field.Schema.ItemsEnum))
			copy(updated, fv.EnumPopupMultiChecks)
			priorCounts := make([]int, len(field.Schema.ItemsEnum))
			for _, selIdx := range fv.multiEnumEffectiveIndices(field) {
				if selIdx >= 0 && selIdx < len(priorCounts) {
					priorCounts[selIdx]++
				}
			}
			countsChanged := !slices.Equal(fv.EnumPopupMultiCounts, priorCounts)
			hadInvalidOverride := len(field.MultiRawOverride) > 0 && validateMultiEnumRawItems(field.MultiRawOverride, field.Schema) != ""
			if countsChanged || hadInvalidOverride {
				hasMultiplicity := false
				for _, c := range fv.EnumPopupMultiCounts {
					if c > 1 {
						hasMultiplicity = true
						break
					}
				}
				if hasMultiplicity {
					rem := slices.Clone(fv.EnumPopupMultiCounts)
					var nextOrder []int
					if field.MultiHasOrder {
						for _, prevIdx := range field.MultiOrder {
							if prevIdx >= 0 && prevIdx < len(rem) && rem[prevIdx] > 0 {
								nextOrder = append(nextOrder, prevIdx)
								rem[prevIdx]--
							}
						}
					}
					for optIdx, cnt := range rem {
						for range cnt {
							nextOrder = append(nextOrder, optIdx)
						}
					}
					field.MultiOrder = nextOrder
					field.MultiHasOrder = true
				} else {
					field.MultiOrder = nil
					field.MultiHasOrder = false
				}
				field.MultiRawOverride = nil
				field.Touched = true
			}
			field.MultiSelected = updated
			fv.revalidateFields()
		}
		fv.closeEnumPopup()
		return fv, nil, true
	}

	if isStatusFunctionKey(keyStr) {
		return fv, nil, false
	}
	if !fv.EnumPopupFilterActive {
		return fv, nil, true
	}

	prev := fv.EnumFilterInput.Value()
	var cmd tea.Cmd
	fv.EnumFilterInput, cmd = fv.EnumFilterInput.Update(msg)
	if fv.EnumFilterInput.Value() != prev {
		fv.EnumPopupNavigated = false
		fv.EnumPopupSelected = 0
		fv.EnumPopupScroll = 0
	}
	return fv, cmd, true
}

func (fv *FormViewModel) stepNumber(idx int, delta float64) {
	f := &fv.Fields[idx]
	raw := strings.TrimSpace(stripCRLF(f.Input.Value()))

	if f.Kind == formWidgetInteger {
		minBF, _ := formBoundBigFloat(f.Schema.Minimum, f.Schema.minRaw)
		maxBF, _ := formBoundBigFloat(f.Schema.Maximum, f.Schema.maxRaw)
		var curInt int64
		hasInt := false
		if raw != "" {
			if parsed, ok := parseExactInt64String(raw); ok {
				curInt = parsed
				hasInt = true
			}
		}
		if !hasInt {
			if defInt, ok := coerceFormInt64(f.Schema.Default); ok {
				curInt = defInt
				hasInt = true
			}
		}
		var nextInt int64
		switch {
		case hasInt:
			switch {
			case delta > 0 && curInt < math.MaxInt64:
				nextInt = curInt + 1
			case delta < 0 && curInt > math.MinInt64:
				nextInt = curInt - 1
			default:
				nextInt = curInt
			}
		case minBF != nil && new(big.Float).SetPrec(256).SetInt64(0).Cmp(minBF) < 0:
			nextInt = ceilBigFloatToInt64(minBF)
		case maxBF != nil && new(big.Float).SetPrec(256).SetInt64(0).Cmp(maxBF) > 0:
			nextInt = floorBigFloatToInt64(maxBF)
		case delta > 0:
			nextInt = 1
		case delta < 0:
			nextInt = -1
		}
		if minBF != nil && new(big.Float).SetPrec(256).SetInt64(nextInt).Cmp(minBF) < 0 {
			nextInt = ceilBigFloatToInt64(minBF)
		}
		if maxBF != nil && new(big.Float).SetPrec(256).SetInt64(nextInt).Cmp(maxBF) > 0 {
			nextInt = floorBigFloatToInt64(maxBF)
		}
		formatted := strconv.FormatInt(nextInt, 10)
		f.Input.SetValue(formatted)
		f.Input.SetCursor(len(formatted))
		f.Touched = true
		fv.revalidateFields()
		return
	}

	var base float64
	hasBase := false
	if raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			base = v
			hasBase = true
		}
	}
	if !hasBase && f.Schema.Default != nil {
		if v, ok := schemaNumberToFloat64(f.Schema.Default); ok {
			base = v
			hasBase = true
		}
	}
	if !hasBase {
		switch {
		case f.Schema.Minimum != nil && 0 < *f.Schema.Minimum:
			base = *f.Schema.Minimum - delta
		case f.Schema.Maximum != nil && 0 > *f.Schema.Maximum:
			base = *f.Schema.Maximum - delta
		default:
			base = 0
		}
	}

	next := base + delta
	if f.Schema.Minimum != nil && next < *f.Schema.Minimum {
		next = *f.Schema.Minimum
	}
	if f.Schema.Maximum != nil && next > *f.Schema.Maximum {
		next = *f.Schema.Maximum
	}

	formatted := strconv.FormatFloat(next, 'f', -1, 64)
	f.Input.SetValue(formatted)
	f.Input.SetCursor(len(formatted))
	f.Touched = true
	fv.revalidateFields()
}

func (fv *FormViewModel) revalidateFields() {
	for i := range fv.Fields {
		_, _, _, errMsg := fv.resolveField(i)
		f := &fv.Fields[i]
		if fv.ShowAllErrors || f.Touched || (isTextWidgetKind(f.Kind) && strings.TrimSpace(f.Input.Value()) != "") {
			f.Err = errMsg
		} else {
			f.Err = ""
		}
	}
}

func (fv *FormViewModel) validateAllForAction() (bool, tea.Cmd) {
	fv.ShowAllErrors = true
	firstInvalid := -1
	for i := range fv.Fields {
		_, _, _, errMsg := fv.resolveField(i)
		fv.Fields[i].Err = errMsg
		if errMsg != "" && firstInvalid < 0 {
			firstInvalid = i
		}
	}
	if firstInvalid >= 0 {
		fv.FocusIdx = firstInvalid
		fv.syncFocus()
		return false, fv.setFlash("⚠ Fix validation errors before continuing", true)
	}
	return true, nil
}

func (fv *FormViewModel) setFlash(msg string, isErr bool) tea.Cmd {
	fv.FlashMsg = formatter.EscapeControlChars(msg)
	fv.FlashError = isErr
	fv.FlashTimer++
	id := fv.FlashTimer
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg {
		return formFlashClearMsg{ID: id}
	})
}

func (fv *FormViewModel) effectiveShellDialect() ShellDialect {
	if fv != nil && (fv.ShellDialect == ShellDialectPOSIX || fv.ShellDialect == ShellDialectPowerShell) {
		return fv.ShellDialect
	}
	var cfg *FormDisplayConfig
	if fv != nil {
		cfg = fv.Config
	}
	return resolveInitialFormShellDialect("", cfg)
}

func (fv *FormViewModel) toggleShellDialect() tea.Cmd {
	if fv.effectiveShellDialect() == ShellDialectPowerShell {
		fv.ShellDialect = ShellDialectPOSIX
		return fv.setFlash("✓ Command shell: Bash", false)
	}
	fv.ShellDialect = ShellDialectPowerShell
	return fv.setFlash("✓ Command shell: PowerShell", false)
}

func (fv *FormViewModel) copyCommandToClipboard() tea.Cmd {
	cmdStr := fv.CurrentCommand()
	if err := CopyToClipboard(cmdStr); err != nil {
		return fv.setFlash(fmt.Sprintf("⚠ Copy command: %v", err), true)
	}
	return fv.setFlash("✓ Copied command to clipboard", false)
}

func (fv *FormViewModel) triggerSubmit() tea.Cmd {
	if ok, flashCmd := fv.validateAllForAction(); !ok {
		return flashCmd
	}
	res := fv.BuildResult(true)
	if fv.OnFormSubmit == nil {
		fv.AsyncReqID++
		reqID := fv.AsyncReqID
		fv.PendingSyncAction = "submit"
		fv.PendingSubmitResult = res
		return func() tea.Msg {
			return formSubmitResultMsg{ReqID: reqID, Result: res}
		}
	}
	fv.AsyncReqID++
	reqID := fv.AsyncReqID
	fv.Submitting = true
	submitFn := fv.OnFormSubmit
	asyncCmd := func() tea.Msg {
		return formSubmitResultMsg{ReqID: reqID, Result: res, Err: submitFn(res)}
	}
	fv.PendingAsyncCmd = asyncCmd
	return asyncCmd
}

func (fv *FormViewModel) triggerPreview() tea.Cmd {
	if fv.OnFormPreview == nil {
		return nil
	}
	if ok, flashCmd := fv.validateAllForAction(); !ok {
		return flashCmd
	}
	res := fv.BuildResult(false)
	fv.AsyncReqID++
	reqID := fv.AsyncReqID
	fv.Previewing = true
	previewFn := fv.OnFormPreview
	vals := res.Values
	asyncCmd := func() tea.Msg {
		data, err := previewFn(vals)
		return formPreviewResultMsg{ReqID: reqID, Data: data, Err: err}
	}
	fv.PendingAsyncCmd = asyncCmd
	return asyncCmd
}

// CurrentCommand builds the live shell-escaped command string (with masked secrets).
func (fv *FormViewModel) CurrentCommand() string {
	if fv == nil || fv.Config == nil {
		return ""
	}
	omitDefaults := fv.Config.EffectiveOmitDefaults()
	args := make([]FormCommandArg, 0, len(fv.Fields))

	for i := range fv.Fields {
		f := &fv.Fields[i]
		val, hasVal, isDef, _ := fv.resolveField(i)

		// For live feedback while typing, reflect non-empty raw text even before constraints pass.
		if !hasVal && isTextWidgetKind(f.Kind) {
			raw := strings.TrimSpace(stripCRLF(f.Input.Value()))
			if raw != "" {
				val = raw
				hasVal = true
				isDef = false
			}
		}
		if !hasVal {
			continue
		}
		if omitDefaults && isDef {
			continue
		}
		args = append(args, FormCommandArg{
			Name:       f.Schema.Name,
			Type:       f.Schema.Type,
			Value:      val,
			IsSecret:   f.Schema.IsSecret(),
			Structured: f.StructuredArray,
		})
	}

	return BuildFormCommandWithDialect(fv.Config, args, fv.effectiveShellDialect())
}

// BuildResult constructs a FormResult from the current form values and command state.
func (fv *FormViewModel) BuildResult(submitted bool) FormResult {
	if fv == nil {
		return FormResult{Submitted: submitted, Values: map[string]any{}}
	}
	vals := make(map[string]any, len(fv.Fields))
	for i := range fv.Fields {
		val, hasVal, _, errMsg := fv.resolveField(i)
		if errMsg == "" && hasVal {
			vals[fv.Fields[i].Schema.Name] = val
		}
	}
	target := ""
	if fv.Config != nil {
		target = fv.Config.Target
	}
	return FormResult{
		Submitted: submitted,
		Target:    target,
		Values:    vals,
		Command:   fv.CurrentCommand(),
	}
}

func (fv *FormViewModel) resolveField(idx int) (val any, hasValue bool, isDefault bool, errMsg string) {
	f := &fv.Fields[idx]
	switch f.Kind {
	case formWidgetBoolean:
		defBool := false
		if b, ok := coerceFormBool(f.Schema.Default); ok {
			defBool = b
		}
		return f.BoolVal, true, f.BoolVal == defBool, ""

	case formWidgetEnum:
		if f.InvalidEnumInit {
			if f.InvalidEnumValue == "" && f.Schema.Required {
				return nil, false, false, "required"
			}
			if f.Schema.IsSecret() {
				return nil, false, false, "invalid selection"
			}
			return nil, false, false, fmt.Sprintf(
				"must be one of: %s",
				formatter.EscapeControlChars(strings.Join(f.Schema.Enum, ", ")),
			)
		}
		if f.EnumIdx < 0 || f.EnumIdx >= len(f.Schema.Enum) {
			if f.Schema.Default != nil {
				rawDef := formatScalarDefault(f.Schema.Default)
				if rawDef == "" {
					if f.Schema.Required {
						return nil, false, true, "required"
					}
					return nil, false, true, ""
				}
				if matchEnumOptionIndex(f.Schema, rawDef) < 0 {
					if f.Schema.IsSecret() {
						return nil, false, true, "invalid selection"
					}
					return nil, false, true, fmt.Sprintf(
						"must be one of: %s",
						formatter.EscapeControlChars(strings.Join(f.Schema.Enum, ", ")),
					)
				}
				defResolved := coerceEnumTypedValue(rawDef, f.Schema.Type)
				return defResolved, true, true, validateEnumChoiceConstraints(rawDef, f.Schema, f.CompiledPattern)
			}
			if f.Schema.Required {
				return nil, false, true, "required"
			}
			return nil, false, true, ""
		}
		choice := f.Schema.Enum[f.EnumIdx]
		resolved := coerceEnumTypedValue(choice, f.Schema.Type)
		isDef := false
		if f.Schema.Default != nil {
			defFormatted := formatScalarDefault(f.Schema.Default)
			isDef = defFormatted == choice || reflect.DeepEqual(resolved, coerceEnumTypedValue(defFormatted, f.Schema.Type))
		}
		return resolved, true, isDef, validateEnumChoiceConstraints(choice, f.Schema, f.CompiledPattern)

	case formWidgetInteger:
		raw := strings.TrimSpace(stripCRLF(f.Input.Value()))
		if raw == "" {
			if f.Schema.Default != nil {
				if defInt, ok := coerceFormInt64(f.Schema.Default); ok {
					return intOrInt64(defInt), true, true, checkInt64Bounds(defInt, f.Schema)
				}
				return nil, false, true, "must be an integer"
			}
			if f.Schema.Required {
				return nil, false, true, "required"
			}
			return nil, false, true, ""
		}
		parsed, ok := parseExactInt64String(raw)
		if !ok {
			return nil, false, false, "must be an integer"
		}
		if bErr := checkInt64Bounds(parsed, f.Schema); bErr != "" {
			return intOrInt64(parsed), true, false, bErr
		}
		defInt, hasDef := coerceFormInt64(f.Schema.Default)
		return intOrInt64(parsed), true, hasDef && parsed == defInt, ""

	case formWidgetNumber:
		raw := strings.TrimSpace(stripCRLF(f.Input.Value()))
		if raw == "" {
			if f.Schema.Default != nil {
				if defFloat, ok := schemaNumberToFloat64(f.Schema.Default); ok {
					return defFloat, true, true, checkNumericBounds(defFloat, f.Schema.Minimum, f.Schema.Maximum)
				}
				return nil, false, true, "must be a number"
			}
			if f.Schema.Required {
				return nil, false, true, "required"
			}
			return nil, false, true, ""
		}
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return nil, false, false, "must be a number"
		}
		if bErr := checkNumericBounds(parsed, f.Schema.Minimum, f.Schema.Maximum); bErr != "" {
			return parsed, true, false, bErr
		}
		defFloat, hasDef := schemaNumberToFloat64(f.Schema.Default)
		return parsed, true, hasDef && parsed == defFloat, ""

	case formWidgetMultiEnum:
		_, defOrder, defOverride, hasDef := parseMultiEnumInput(f.Schema, f.Schema.Default)

		if len(f.MultiRawOverride) > 0 {
			typedVal := coerceMultiEnumRawOverrideSlice(f.MultiRawOverride, f.Schema)
			aErr := validateMultiEnumRawItems(f.MultiRawOverride, f.Schema)
			isDef := hasDef && len(defOverride) > 0 && rawSlicesEqual(f.MultiRawOverride, defOverride)
			return typedVal, true, isDef, aErr
		}

		indices := fv.multiEnumEffectiveIndices(f)
		if len(indices) == 0 {
			defIsEmpty := hasDef && len(defOverride) == 0 && len(defOrder) == 0
			if f.Schema.Required {
				return nil, false, !hasDef || defIsEmpty, "required"
			}
			if hasDef || f.InitialSet || f.Touched {
				typedEmpty := coerceMultiEnumIndexedSlice(nil, f.Schema)
				return typedEmpty, true, defIsEmpty, validateMultiEnumIndices(nil, f.Schema)
			}
			return nil, false, true, ""
		}

		typedVal := coerceMultiEnumIndexedSlice(indices, f.Schema)
		if aErr := validateMultiEnumIndices(indices, f.Schema); aErr != "" {
			return typedVal, true, false, aErr
		}
		isDef := hasDef && len(defOverride) == 0 && slices.Equal(indices, defOrder)
		return typedVal, true, isDef, ""

	case formWidgetArray:
		if f.StructuredArray {
			return resolveStructuredArrayField(f)
		}
		raw := strings.TrimSpace(stripCRLF(f.Input.Value()))
		if raw == "" {
			if f.Schema.Default != nil {
				defSlice := parseDefaultStringSlice(f.Schema.Default)
				if len(defSlice) == 0 {
					if f.Schema.Required {
						return nil, false, true, "required"
					}
					return nil, false, true, ""
				}
				return defSlice, true, true, validateArrayItems(defSlice, f.Schema)
			}
			if f.Schema.Required {
				return nil, false, true, "required"
			}
			return nil, false, true, ""
		}
		items := splitCommaSeparated(raw)
		if len(items) == 0 {
			if f.Schema.Required {
				return nil, false, false, "required"
			}
			return nil, false, true, ""
		}
		if aErr := validateArrayItems(items, f.Schema); aErr != "" {
			return items, true, false, aErr
		}
		defSlice := parseDefaultStringSlice(f.Schema.Default)
		isDef := f.Schema.Default != nil && stringSlicesEqual(items, defSlice)
		return items, true, isDef, ""

	case formWidgetString:
		raw := stripCRLF(f.Input.Value())
		valStr := raw
		fromDef := false
		if valStr == "" && f.Schema.Default != nil {
			valStr = formatScalarDefault(f.Schema.Default)
			fromDef = true
		}
		if valStr == "" {
			if f.Schema.Required {
				return nil, false, true, "required"
			}
			return nil, false, true, ""
		}
		if sErr := validateStringConstraints(valStr, f.Schema, f.CompiledPattern); sErr != "" {
			return valStr, true, fromDef, sErr
		}
		defStr := formatScalarDefault(f.Schema.Default)
		isDef := fromDef || (f.Schema.Default != nil && valStr == defStr)
		return valStr, true, isDef, ""
	}
	return nil, false, true, ""
}

func validateEnumChoiceConstraints(choice string, fs FormFieldSchema, compiled *regexp.Regexp) string {
	switch fs.Type {
	case "integer":
		parsed, ok := parseExactInt64String(choice)
		if !ok {
			return "must be an integer"
		}
		return checkInt64Bounds(parsed, fs)
	case "number":
		parsed, err := strconv.ParseFloat(choice, 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return "must be a number"
		}
		return checkNumericBounds(parsed, fs.Minimum, fs.Maximum)
	case "string", "":
		return validateStringConstraints(choice, fs, compiled)
	default:
		return ""
	}
}

func validateStringConstraints(val string, fs FormFieldSchema, compiled *regexp.Regexp) string {
	runeLen := utf8.RuneCountInString(val)
	if fs.MinLength != nil && runeLen < *fs.MinLength {
		return fmt.Sprintf("must be at least %d character(s)", *fs.MinLength)
	}
	if fs.MaxLength != nil && runeLen > *fs.MaxLength {
		return fmt.Sprintf("must be at most %d character(s)", *fs.MaxLength)
	}
	if fs.Pattern != "" && compiled != nil && !compiled.MatchString(val) {
		return fmt.Sprintf("must match pattern %s", formatter.EscapeControlChars(fs.Pattern))
	}
	return ""
}

func validateArrayItems(items []string, fs FormFieldSchema) string {
	if fs.MinItems != nil && len(items) < *fs.MinItems {
		return fmt.Sprintf("must have at least %d item(s)", *fs.MinItems)
	}
	if fs.MaxItems != nil && len(items) > *fs.MaxItems {
		return fmt.Sprintf("must have at most %d item(s)", *fs.MaxItems)
	}
	if fs.UniqueItems {
		seen := make(map[string]struct{}, len(items))
		for _, item := range items {
			key := canonicalArrayItemKey(item, fs)
			if _, dup := seen[key]; dup {
				if fs.IsSecret() {
					return "items must be unique"
				}
				return fmt.Sprintf("duplicate item %q (items must be unique)", formatter.EscapeControlChars(item))
			}
			seen[key] = struct{}{}
		}
	}
	if len(fs.ItemsEnum) > 0 {
		for _, item := range items {
			if matchItemsEnumOptionIndex(fs, item) < 0 {
				if fs.IsSecret() {
					return fmt.Sprintf("invalid item %q", MaskedSecretPlaceholder)
				}
				return fmt.Sprintf(
					"invalid item %q (allowed: %s)",
					formatter.EscapeControlChars(item),
					formatter.EscapeControlChars(strings.Join(fs.ItemsEnum, ", ")),
				)
			}
		}
	}
	return ""
}

func ceilBigFloatToInt64(bf *big.Float) int64 {
	maxBF := new(big.Float).SetPrec(256).SetInt64(math.MaxInt64)
	if bf.Cmp(maxBF) >= 0 {
		return math.MaxInt64
	}
	minBF := new(big.Float).SetPrec(256).SetInt64(math.MinInt64)
	if bf.Cmp(minBF) <= 0 {
		return math.MinInt64
	}
	bi, _ := bf.Int(nil)
	if new(big.Float).SetPrec(256).SetInt(bi).Cmp(bf) < 0 {
		bi.Add(bi, big.NewInt(1))
	}
	if !bi.IsInt64() {
		return math.MaxInt64
	}
	return bi.Int64()
}

func floorBigFloatToInt64(bf *big.Float) int64 {
	maxBF := new(big.Float).SetPrec(256).SetInt64(math.MaxInt64)
	if bf.Cmp(maxBF) >= 0 {
		return math.MaxInt64
	}
	minBF := new(big.Float).SetPrec(256).SetInt64(math.MinInt64)
	if bf.Cmp(minBF) <= 0 {
		return math.MinInt64
	}
	bi, _ := bf.Int(nil)
	if new(big.Float).SetPrec(256).SetInt(bi).Cmp(bf) > 0 {
		bi.Sub(bi, big.NewInt(1))
	}
	if !bi.IsInt64() {
		return math.MinInt64
	}
	return bi.Int64()
}

func checkInt64Bounds(v int64, schema FormFieldSchema) string {
	minBF, minLabel := formBoundBigFloat(schema.Minimum, schema.minRaw)
	maxBF, maxLabel := formBoundBigFloat(schema.Maximum, schema.maxRaw)
	if minBF == nil && maxBF == nil {
		return ""
	}
	vBF := new(big.Float).SetPrec(256).SetInt64(v)
	if minBF != nil && vBF.Cmp(minBF) < 0 {
		return fmt.Sprintf("must be >= %s", minLabel)
	}
	if maxBF != nil && vBF.Cmp(maxBF) > 0 {
		return fmt.Sprintf("must be <= %s", maxLabel)
	}
	return ""
}

func checkNumericBounds(v float64, minVal, maxVal *float64) string {
	if minVal != nil && v < *minVal {
		return fmt.Sprintf("must be >= %s", strconv.FormatFloat(*minVal, 'f', -1, 64))
	}
	if maxVal != nil && v > *maxVal {
		return fmt.Sprintf("must be <= %s", strconv.FormatFloat(*maxVal, 'f', -1, 64))
	}
	return ""
}

// SetSize updates the form view dimensions and resizes all text inputs immediately.
func (fv *FormViewModel) SetSize(width, height int) {
	if fv == nil {
		return
	}
	fv.Width = width
	fv.Height = height
	fv.syncFocus()
}

// Render implements CustomView.
func (fv *FormViewModel) Render(width, height int, noColor bool) string {
	if fv == nil {
		return ""
	}
	fv.Width = width
	fv.Height = height
	fv.NoColor = noColor
	fv.syncFocus()

	innerW := clampFormInnerWidth(width)
	if height < 1 {
		height = 1
	}

	th := CurrentTheme()

	if fv.EnumPopupOpen {
		if fv.EnumPopupMulti {
			return fv.renderMultiEnumPopup(innerW, height, th, noColor)
		}
		return fv.renderEnumPopup(innerW, height, th, noColor)
	}

	actionLine := fv.renderActionBarLine(innerW, th, noColor)
	if height == 1 {
		if fv.FocusIdx >= len(fv.Fields) || len(fv.Fields) == 0 {
			return actionLine
		}
		blk := fv.renderFieldBlock(fv.FocusIdx, innerW, th, noColor)
		return blk[len(blk)-1]
	}

	maxPreviewLines := 3
	includeBlankSep := true
	switch {
	case height < 4:
		maxPreviewLines = 0
		includeBlankSep = false
	case height < 11:
		maxPreviewLines = 1
		includeBlankSep = false
	}

	var bottomLines []string
	if includeBlankSep {
		bottomLines = append(bottomLines, "")
	}
	if maxPreviewLines > 0 {
		bottomLines = append(bottomLines, fv.renderCommandPreviewLines(innerW, maxPreviewLines, th, noColor)...)
	}
	bottomLines = append(bottomLines, actionLine)

	bodyBudget := height - len(bottomLines)
	if bodyBudget < 1 {
		bodyBudget = 1
		if len(bottomLines) > height-1 {
			bottomLines = bottomLines[len(bottomLines)-(height-1):]
		}
	}

	var headerLines []string
	if bodyBudget >= 5 && fv.Config != nil && strings.TrimSpace(fv.Config.Description) != "" {
		descSafe := formatter.EscapeControlChars(strings.TrimSpace(fv.Config.Description))
		descWrapW := innerW - 4
		if descWrapW < 1 {
			descWrapW = 1
		}
		wrapped := wrapPlainText(descSafe, descWrapW)
		descStyle := lipgloss.NewStyle()
		if !noColor && th.StatusColor != nil {
			descStyle = descStyle.Foreground(th.StatusColor)
		}
		for _, ln := range strings.Split(wrapped, "\n") {
			headerLines = append(headerLines, clampANSITextWidth("  "+descStyle.Render(ln), innerW))
		}
		headerLines = append(headerLines, "")
	}

	fieldBlocks := make([][]string, len(fv.Fields))
	for i := range fv.Fields {
		fieldBlocks[i] = fv.renderFieldBlock(i, innerW, th, noColor)
	}

	visibleBody := fv.windowFieldBlocks(headerLines, fieldBlocks, bodyBudget, innerW, th, noColor)
	var allLines []string
	allLines = append(allLines, visibleBody...)
	for len(allLines)+len(bottomLines) < height {
		allLines = append(allLines, "")
	}
	allLines = append(allLines, bottomLines...)
	if len(allLines) > height {
		allLines = allLines[:height]
	}
	return strings.Join(allLines, "\n")
}

func (fv *FormViewModel) windowFieldBlocks(
	headerLines []string,
	blocks [][]string,
	budget int,
	innerW int,
	th Theme,
	noColor bool,
) []string {
	if budget < 1 {
		return nil
	}
	if len(blocks) == 0 {
		empty := slices.Concat(headerLines, []string{clampANSITextWidth("  (no fields defined)", innerW)})
		if len(empty) > budget {
			return empty[len(empty)-budget:]
		}
		return empty
	}

	focusedField := fv.FocusIdx
	if focusedField >= len(blocks) {
		focusedField = len(blocks) - 1
	}
	if focusedField < 0 {
		focusedField = 0
	}

	if fv.ScrollTop > focusedField {
		fv.ScrollTop = focusedField
	}
	if fv.ScrollTop < 0 {
		fv.ScrollTop = 0
	}

	focusReserveMore := 0
	if focusedField < len(blocks)-1 {
		focusReserveMore = 1
	}

	// Drop headerLines when budget cannot hold both headerLines and the focused first field.
	effectiveHeaders := headerLines
	if len(effectiveHeaders) > 0 && len(effectiveHeaders)+len(blocks[0])+focusReserveMore > budget {
		effectiveHeaders = nil
	}

	// When viewport height grows, pull ScrollTop back up so earlier fields fill
	// newly available space instead of staying hidden above.
	for fv.ScrollTop > 0 {
		candidate := fv.ScrollTop - 1
		used := 0
		if candidate == 0 {
			used += len(effectiveHeaders)
		} else {
			used++ // top scroll indicator
		}
		for i := candidate; i < len(blocks); i++ {
			used += len(blocks[i])
		}
		if used > budget {
			break
		}
		fv.ScrollTop = candidate
	}

	// Advance ScrollTop until focusedField (including trailing "more" indicator) fits within budget.
	for fv.ScrollTop < focusedField {
		used := 0
		if fv.ScrollTop == 0 {
			used += len(effectiveHeaders)
		} else {
			used++ // top scroll indicator
		}
		for i := fv.ScrollTop; i <= focusedField; i++ {
			used += len(blocks[i])
		}
		used += focusReserveMore
		if used <= budget {
			break
		}
		fv.ScrollTop++
	}

	// When budget is smaller than a single field block plus scroll indicators, prioritize the focused field's tail.
	topIndicatorCost := 0
	if fv.ScrollTop > 0 {
		topIndicatorCost = 1
	} else {
		topIndicatorCost = len(effectiveHeaders)
	}
	if topIndicatorCost+len(blocks[focusedField])+focusReserveMore > budget {
		fb := blocks[focusedField]
		if len(fb) >= budget {
			return fb[len(fb)-budget:]
		}
		return fb
	}

	var out []string
	dimStyle := lipgloss.NewStyle()
	if !noColor && th.GhostFG != nil {
		dimStyle = dimStyle.Foreground(th.GhostFG)
	}

	if fv.ScrollTop == 0 {
		out = append(out, effectiveHeaders...)
	} else {
		out = append(out, clampANSITextWidth("  "+dimStyle.Render(fmt.Sprintf("▲ %d field(s) above", fv.ScrollTop)), innerW))
	}

	renderedThrough := fv.ScrollTop - 1
	for i := fv.ScrollTop; i < len(blocks); i++ {
		remAfter := len(blocks) - 1 - i
		reserveMore := 0
		if remAfter > 0 {
			reserveMore = 1
		}
		if len(out)+len(blocks[i])+reserveMore > budget && i > fv.ScrollTop {
			break
		}
		out = append(out, blocks[i]...)
		renderedThrough = i
	}

	if rem := len(blocks) - 1 - renderedThrough; rem > 0 && len(out) < budget {
		out = append(out, clampANSITextWidth("  "+dimStyle.Render(fmt.Sprintf("▼ %d more field(s)", rem)), innerW))
	}

	if len(out) > budget {
		out = out[:budget]
	}
	return out
}

func (fv *FormViewModel) renderFieldBlock(idx int, innerW int, th Theme, noColor bool) []string {
	f := &fv.Fields[idx]
	focused := !fv.EnumPopupOpen && fv.FocusIdx == idx

	labelText := f.Schema.Title
	if strings.TrimSpace(labelText) == "" {
		labelText = f.Schema.Name
	}
	labelText = formatter.EscapeControlChars(labelText)

	cursor := "  "
	labelStyle := lipgloss.NewStyle().Bold(focused)
	if focused {
		cursor = "▸ "
		if !noColor && th.HeaderFG != nil {
			labelStyle = labelStyle.Foreground(th.HeaderFG)
		}
	} else if !noColor && th.KeyColor != nil {
		labelStyle = labelStyle.Foreground(th.KeyColor)
	}

	reqBadge := ""
	if f.Schema.Required {
		reqStyle := lipgloss.NewStyle().Bold(true)
		if !noColor && th.StatusError != nil {
			reqStyle = reqStyle.Foreground(th.StatusError)
		}
		reqBadge = reqStyle.Render(" *")
	}

	descHint := ""
	if strings.TrimSpace(f.Schema.Description) != "" {
		cleanDesc := formatter.EscapeControlChars(strings.TrimSpace(f.Schema.Description))
		maxDescW := innerW - runewidth.StringWidth(labelText) - 10
		if maxDescW > 12 {
			cleanDesc = truncateDisplayWidth(cleanDesc, maxDescW)
			descStyle := lipgloss.NewStyle()
			if !noColor && th.GhostFG != nil {
				descStyle = descStyle.Foreground(th.GhostFG)
			}
			descHint = "  " + descStyle.Render("— "+cleanDesc)
		}
	}

	headerLine := clampANSITextWidth("  "+cursor+labelStyle.Render(labelText)+reqBadge+descHint, innerW)
	widgetLine := clampANSITextWidth("    "+fv.renderFieldWidget(f, focused, innerW, th, noColor), innerW)

	lines := []string{headerLine, widgetLine}
	if f.Err != "" {
		errStyle := lipgloss.NewStyle().Bold(true)
		if !noColor && th.StatusError != nil {
			errStyle = errStyle.Foreground(th.StatusError)
		}
		errLine := clampANSITextWidth("    "+errStyle.Render("⚠ "+formatter.EscapeControlChars(f.Err)), innerW)
		lines = append(lines, errLine)
	}
	return lines
}

func (fv *FormViewModel) renderFieldWidget(f *formFieldState, focused bool, innerW int, th Theme, noColor bool) string {
	maxW := innerW - 4
	if maxW < 1 {
		maxW = 1
	}

	dimStyle := lipgloss.NewStyle()
	if !noColor && th.GhostFG != nil {
		dimStyle = dimStyle.Foreground(th.GhostFG)
	}
	valStyle := lipgloss.NewStyle()
	if focused {
		valStyle = valStyle.Bold(true)
	}
	if !noColor && th.ValueColor != nil {
		valStyle = valStyle.Foreground(th.ValueColor)
	}

	switch f.Kind {
	case formWidgetBoolean:
		box := "[ ]"
		stateWord := "false"
		if f.BoolVal {
			box = "[x]"
			stateWord = "true"
		}
		rendered := valStyle.Render(box + " " + stateWord)
		if focused && maxW > 36 {
			rendered += "  " + dimStyle.Render("(Space / ← → toggle)")
		}
		return rendered

	case formWidgetEnum:
		curLabel := "(none)"
		switch {
		case f.InvalidEnumInit && f.InvalidEnumValue != "":
			if f.Schema.IsSecret() {
				curLabel = MaskedSecretPlaceholder
			} else {
				curLabel = formatter.EscapeControlChars(f.InvalidEnumValue)
			}
		case f.EnumIdx >= 0 && f.EnumIdx < len(f.Schema.Enum):
			if f.Schema.IsSecret() {
				curLabel = MaskedSecretPlaceholder
			} else {
				curLabel = formatter.EscapeControlChars(f.Schema.Enum[f.EnumIdx])
			}
		case f.Schema.Default != nil:
			if f.Schema.IsSecret() {
				curLabel = MaskedSecretPlaceholder
			} else {
				curLabel = formatter.EscapeControlChars(formatScalarDefault(f.Schema.Default))
			}
		}
		selText := valStyle.Render("◀ " + curLabel + " ▶")
		if len(f.Schema.Enum) > enumPopupThreshold {
			hint := fmt.Sprintf("(Enter: filter %d options, ←/→ cycle)", len(f.Schema.Enum))
			if runewidth.StringWidth(curLabel)+runewidth.StringWidth(hint)+8 <= maxW {
				return selText + "  " + dimStyle.Render(hint)
			}
			return selText
		}
		if f.Schema.IsSecret() {
			return selText
		}
		escapedOpts := make([]string, 0, len(f.Schema.Enum))
		for i, opt := range f.Schema.Enum {
			safeOpt := formatter.EscapeControlChars(opt)
			if i == f.EnumIdx {
				escapedOpts = append(escapedOpts, "["+safeOpt+"]")
			} else {
				escapedOpts = append(escapedOpts, safeOpt)
			}
		}
		joined := strings.Join(escapedOpts, " | ")
		if runewidth.StringWidth(joined)+runewidth.StringWidth(curLabel)+10 <= maxW {
			return selText + "  " + dimStyle.Render(joined)
		}
		return selText

	case formWidgetMultiEnum:
		var items []string
		if len(f.MultiRawOverride) > 0 {
			rawItems := make([]string, len(f.MultiRawOverride))
			for i, elem := range f.MultiRawOverride {
				rawItems[i] = formatScalarDefault(elem)
			}
			items = rawItems
		} else {
			indices := fv.multiEnumEffectiveIndices(f)
			selItems := make([]string, 0, len(indices))
			for _, optIdx := range indices {
				if optIdx >= 0 && optIdx < len(f.Schema.ItemsEnum) {
					selItems = append(selItems, f.Schema.ItemsEnum[optIdx])
				}
			}
			items = selItems
		}
		summaryPlain := "(none)"
		if len(items) > 0 {
			countSuffix := fmt.Sprintf(" (%d selected)", len(items))
			if f.Schema.IsSecret() {
				summaryPlain = "[" + MaskedSecretPlaceholder + "]" + countSuffix
			} else {
				safeItems := make([]string, len(items))
				for i, item := range items {
					safeItems[i] = formatter.EscapeControlChars(item)
				}
				chipBody := "[" + strings.Join(safeItems, ", ") + "]"
				chipMaxW := maxW - runewidth.StringWidth(countSuffix)
				if chipMaxW >= 6 && runewidth.StringWidth(chipBody) > chipMaxW {
					chipBody = "[" + truncateDisplayWidth(strings.Join(safeItems, ", "), chipMaxW-2) + "]"
				}
				summaryPlain = chipBody + countSuffix
			}
		}
		summaryPlain = truncateDisplayWidth(summaryPlain, maxW)
		selText := valStyle.Render(summaryPlain)
		if focused {
			hint := fmt.Sprintf("(Enter/Space: select from %d options)", len(f.Schema.ItemsEnum))
			if runewidth.StringWidth(summaryPlain)+2+runewidth.StringWidth(hint) > maxW {
				hint = "(Enter/Space: select)"
			}
			if runewidth.StringWidth(summaryPlain)+2+runewidth.StringWidth(hint) <= maxW {
				return selText + "  " + dimStyle.Render(hint)
			}
		}
		return selText

	case formWidgetInteger, formWidgetNumber, formWidgetString, formWidgetArray:
		suffixPlain := ""
		suffixStyled := ""
		switch {
		case f.Schema.IsSecret():
			n := utf8.RuneCountInString(f.Input.Value())
			if n > 0 && innerW >= 24 {
				suffixPlain = fmt.Sprintf(" (%d chars)", n)
				suffixStyled = " " + dimStyle.Render(fmt.Sprintf("(%d chars)", n))
			}
		case (f.Kind == formWidgetInteger || f.Kind == formWidgetNumber) && focused && innerW >= 48:
			suffixPlain = "  (Alt+↑/↓ step)"
			suffixStyled = "  " + dimStyle.Render("(Alt+↑/↓ step)")
		case f.Kind == formWidgetArray && f.StructuredArray && focused && innerW >= 56:
			suffixPlain = "  (JSON array)"
			suffixStyled = "  " + dimStyle.Render("(JSON array)")
		}

		suffixW := runewidth.StringWidth(suffixPlain)
		bodyW := fieldInputBodyWidth(innerW, suffixW)
		resizeTextInput(&f.Input, bodyW)
		view := f.Input.View()
		if noColor {
			view = strings.TrimRight(ansiRegexp.ReplaceAllString(view, ""), " ")
		} else {
			view = clampANSITextWidth(view, maxW-suffixW)
		}
		return view + suffixStyled
	}
	return ""
}

func (fv *FormViewModel) renderCommandPreviewLines(innerW, maxPreviewLines int, th Theme, noColor bool) []string {
	cmdText := formatter.EscapeControlChars(fv.CurrentCommand())
	if cmdText == "" {
		cmdText = "(empty)"
	}

	labelStyle := lipgloss.NewStyle().Bold(true)
	if !noColor && th.HeaderFG != nil {
		labelStyle = labelStyle.Foreground(th.HeaderFG)
	}
	cmdStyle := lipgloss.NewStyle()
	if !noColor && th.StatusSuccess != nil {
		cmdStyle = cmdStyle.Foreground(th.StatusSuccess)
	}

	prefix := "  Command: "
	if innerW < 24 {
		prefix = "  Cmd: "
	}
	prefixW := runewidth.StringWidth(prefix)
	indent := strings.Repeat(" ", prefixW)
	availW := innerW - prefixW
	if availW < 4 {
		availW = 4
	}

	wrapped := strings.Split(wrapPlainText(cmdText, availW), "\n")
	if len(wrapped) > maxPreviewLines {
		wrapped = wrapped[:maxPreviewLines]
		wrapped[maxPreviewLines-1] = truncateDisplayWidth(wrapped[maxPreviewLines-1]+" ...", availW)
	} else {
		for i := range wrapped {
			wrapped[i] = truncateDisplayWidth(wrapped[i], availW)
		}
	}

	out := make([]string, 0, len(wrapped))
	for i, ln := range wrapped {
		if i == 0 {
			out = append(out, clampANSITextWidth(labelStyle.Render(prefix)+cmdStyle.Render(ln), innerW))
		} else {
			out = append(out, clampANSITextWidth(indent+cmdStyle.Render(ln), innerW))
		}
	}
	return out
}

func (fv *FormViewModel) renderActionBarLine(innerW int, th Theme, noColor bool) string {
	actions := fv.availableActions()
	activeBtn := -1
	if fv.FocusIdx >= len(fv.Fields) {
		activeBtn = fv.FocusIdx - len(fv.Fields)
	}

	shellLabel := "Bash"
	shellCompact := "Bash"
	if fv.effectiveShellDialect() == ShellDialectPowerShell {
		shellLabel = "PowerShell"
		shellCompact = "PWSH"
	}

	renderBtn := func(idx int, act formActionKind, useCompact bool) string {
		var label string
		switch act {
		case formActionSubmit:
			if useCompact {
				label = "[Submit]"
			} else {
				label = "[ Submit ]"
			}
		case formActionPreview:
			if useCompact {
				label = "[Preview]"
			} else {
				label = "[ Preview ]"
			}
		case formActionCopyCommand:
			if useCompact {
				label = "[Copy]"
			} else {
				label = "[ Copy Command ]"
			}
		case formActionToggleShell:
			if useCompact {
				label = "[" + shellCompact + "]"
			} else {
				label = "[ Shell: " + shellLabel + " ]"
			}
		}
		focused := idx == activeBtn
		btnStyle := lipgloss.NewStyle()
		if focused {
			btnStyle = btnStyle.Bold(true).Reverse(true)
			if !noColor && th.HeaderFG != nil {
				btnStyle = btnStyle.Foreground(th.HeaderFG)
			}
			return "▸ " + btnStyle.Render(label)
		}
		if !noColor && th.KeyColor != nil {
			btnStyle = btnStyle.Foreground(th.KeyColor)
		}
		if useCompact {
			return btnStyle.Render(label)
		}
		return "  " + btnStyle.Render(label)
	}

	renderBar := func(useCompact bool) string {
		parts := make([]string, 0, len(actions))
		for i, act := range actions {
			parts = append(parts, renderBtn(i, act, useCompact))
		}
		sep := "  "
		if useCompact {
			sep = " "
		}
		return "  " + strings.Join(parts, sep)
	}

	compact := innerW < 52
	if compact && innerW < 30 && activeBtn >= 0 && activeBtn < len(actions) {
		return clampANSITextWidth("  "+renderBtn(activeBtn, actions[activeBtn], true), innerW)
	}

	line := renderBar(compact)
	if !compact && ansiVisibleWidth(line) > innerW {
		line = renderBar(true)
	}
	if ansiVisibleWidth(line) > innerW && activeBtn >= 0 && activeBtn < len(actions) {
		return clampANSITextWidth("  "+renderBtn(activeBtn, actions[activeBtn], true), innerW)
	}
	return clampANSITextWidth(line, innerW)
}

func (fv *FormViewModel) renderEnumPopup(innerW, height int, th Theme, noColor bool) string {
	f := fv.Fields[fv.EnumPopupFieldIdx]
	title := f.Schema.Title
	if title == "" {
		title = f.Schema.Name
	}
	title = formatter.EscapeControlChars(title)

	headingStyle := lipgloss.NewStyle().Bold(true)
	if !noColor && th.HeaderFG != nil {
		headingStyle = headingStyle.Foreground(th.HeaderFG)
	}
	dimStyle := lipgloss.NewStyle()
	if !noColor && th.GhostFG != nil {
		dimStyle = dimStyle.Foreground(th.GhostFG)
	}

	resizeTextInput(&fv.EnumFilterInput, popupFilterBodyWidth(innerW, fv.EnumFilterInput.Prompt))
	filterView := fv.EnumFilterInput.View()
	if noColor {
		filterView = strings.TrimRight(ansiRegexp.ReplaceAllString(filterView, ""), " ")
	}

	filtered := fv.filteredEnumIndices()
	var lines []string
	lines = append(lines, clampANSITextWidth("  "+headingStyle.Render(fmt.Sprintf("Select %s (%d/%d)", title, len(filtered), len(f.Schema.Enum))), innerW))
	lines = append(lines, clampANSITextWidth("  "+filterView, innerW))
	if height > 4 {
		lines = append(lines, "")
	}

	listBudget := height - len(lines) - 1
	if listBudget < 1 {
		listBudget = 1
	}

	if len(filtered) == 0 {
		lines = append(lines, clampANSITextWidth("  "+dimStyle.Render("(no matching options)"), innerW))
	} else {
		if fv.EnumPopupSelected >= len(filtered) {
			fv.EnumPopupSelected = len(filtered) - 1
		}
		if fv.EnumPopupSelected < 0 {
			fv.EnumPopupSelected = 0
		}
		if fv.EnumPopupSelected < fv.EnumPopupScroll {
			fv.EnumPopupScroll = fv.EnumPopupSelected
		}
		if fv.EnumPopupSelected >= fv.EnumPopupScroll+listBudget {
			fv.EnumPopupScroll = fv.EnumPopupSelected - listBudget + 1
		}
		end := fv.EnumPopupScroll + listBudget
		if end > len(filtered) {
			end = len(filtered)
		}
		optMaxW := innerW - 6
		if optMaxW < 4 {
			optMaxW = 4
		}
		for pos := fv.EnumPopupScroll; pos < end; pos++ {
			optIdx := filtered[pos]
			rawOpt := f.Schema.Enum[optIdx]
			if f.Schema.IsSecret() {
				rawOpt = MaskedSecretPlaceholder
			} else {
				rawOpt = formatter.EscapeControlChars(rawOpt)
			}
			optLabel := truncateDisplayWidth(rawOpt, optMaxW)
			if pos == fv.EnumPopupSelected {
				selStyle := lipgloss.NewStyle().Bold(true)
				if !noColor && th.HeaderFG != nil {
					selStyle = selStyle.Foreground(th.HeaderFG)
				}
				lines = append(lines, clampANSITextWidth("  ▸ "+selStyle.Render(optLabel), innerW))
			} else {
				lines = append(lines, clampANSITextWidth("    "+optLabel, innerW))
			}
		}
	}

	if len(lines) < height {
		lines = append(lines, clampANSITextWidth("  "+dimStyle.Render("↑/↓ move  Enter select  Esc cancel"), innerW))
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return strings.Join(lines, "\n")
}

func (fv *FormViewModel) renderMultiEnumPopup(innerW, height int, th Theme, noColor bool) string {
	f := fv.Fields[fv.EnumPopupFieldIdx]
	title := f.Schema.Title
	if title == "" {
		title = f.Schema.Name
	}
	title = formatter.EscapeControlChars(title)

	headingStyle := lipgloss.NewStyle().Bold(true)
	if !noColor && th.HeaderFG != nil {
		headingStyle = headingStyle.Foreground(th.HeaderFG)
	}
	dimStyle := lipgloss.NewStyle()
	if !noColor && th.GhostFG != nil {
		dimStyle = dimStyle.Foreground(th.GhostFG)
	}

	checkedCount := 0
	if len(fv.EnumPopupMultiCounts) > 0 {
		for _, c := range fv.EnumPopupMultiCounts {
			checkedCount += c
		}
	} else {
		checkedCount = countTrueBools(fv.EnumPopupMultiChecks)
	}
	filtered := fv.filteredMultiEnumIndices()

	var lines []string
	if fv.EnumPopupFilterActive {
		heading := fmt.Sprintf("Select %s (%d selected, %d/%d)", title, checkedCount, len(filtered), len(f.Schema.ItemsEnum))
		lines = append(lines, clampANSITextWidth("  "+headingStyle.Render(heading), innerW))
		resizeTextInput(&fv.EnumFilterInput, popupFilterBodyWidth(innerW, fv.EnumFilterInput.Prompt))
		filterView := fv.EnumFilterInput.View()
		if noColor {
			filterView = strings.TrimRight(ansiRegexp.ReplaceAllString(filterView, ""), " ")
		}
		lines = append(lines, clampANSITextWidth("  "+filterView, innerW))
	} else {
		heading := fmt.Sprintf("Select %s (%d selected)", title, checkedCount)
		lines = append(lines, clampANSITextWidth("  "+headingStyle.Render(heading), innerW))
	}
	if height > 4 {
		lines = append(lines, "")
	}

	listBudget := height - len(lines) - 1
	if listBudget < 1 {
		listBudget = 1
	}

	if len(filtered) == 0 {
		lines = append(lines, clampANSITextWidth("  "+dimStyle.Render("(no matching options)"), innerW))
	} else {
		if fv.EnumPopupSelected >= len(filtered) {
			fv.EnumPopupSelected = len(filtered) - 1
		}
		if fv.EnumPopupSelected < 0 {
			fv.EnumPopupSelected = 0
		}
		if fv.EnumPopupSelected < fv.EnumPopupScroll {
			fv.EnumPopupScroll = fv.EnumPopupSelected
		}
		if fv.EnumPopupSelected >= fv.EnumPopupScroll+listBudget {
			fv.EnumPopupScroll = fv.EnumPopupSelected - listBudget + 1
		}
		end := fv.EnumPopupScroll + listBudget
		if end > len(filtered) {
			end = len(filtered)
		}
		optMaxW := innerW - 10
		if optMaxW < 4 {
			optMaxW = 4
		}
		for pos := fv.EnumPopupScroll; pos < end; pos++ {
			optIdx := filtered[pos]
			box := "[ ]"
			if optIdx >= 0 && optIdx < len(fv.EnumPopupMultiCounts) && fv.EnumPopupMultiCounts[optIdx] > 1 {
				box = fmt.Sprintf("[x%d]", fv.EnumPopupMultiCounts[optIdx])
			} else if optIdx >= 0 && optIdx < len(fv.EnumPopupMultiChecks) && fv.EnumPopupMultiChecks[optIdx] {
				box = "[x]"
			}
			rawOpt := f.Schema.ItemsEnum[optIdx]
			if f.Schema.IsSecret() {
				rawOpt = MaskedSecretPlaceholder
			} else {
				rawOpt = formatter.EscapeControlChars(rawOpt)
			}
			optLabel := truncateDisplayWidth(rawOpt, optMaxW)
			rowText := box + " " + optLabel
			if pos == fv.EnumPopupSelected {
				selStyle := lipgloss.NewStyle().Bold(true)
				if !noColor && th.HeaderFG != nil {
					selStyle = selStyle.Foreground(th.HeaderFG)
				}
				lines = append(lines, clampANSITextWidth("  ▸ "+selStyle.Render(rowText), innerW))
			} else {
				lines = append(lines, clampANSITextWidth("    "+rowText, innerW))
			}
		}
	}

	if len(lines) < height {
		footerHint := "↑/↓ move  Space toggle  Enter confirm  Esc cancel"
		if fv.EnumPopupFilterActive {
			footerHint = "↑/↓ move  Space/Tab toggle  Enter confirm  Esc cancel"
		}
		lines = append(lines, clampANSITextWidth("  "+dimStyle.Render(footerHint), innerW))
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return strings.Join(lines, "\n")
}

// resolveItemFormSchema resolves an item-scoped DisplaySchema containing FormDisplayConfig
// when an item in x-kvx-list or x-kvx-detail carries a nested schema or form action.
func resolveItemFormSchema(itemNode any, parentSchema *DisplaySchema) (*DisplaySchema, any, bool) {
	obj, ok := coerceDetailMap(itemNode)
	if !ok || obj == nil {
		return nil, nil, false
	}

	baseForm := baseItemFormFromParentSchema(parentSchema)

	var itemFormExt *FormDisplayConfig
	if rawExt, ok := obj["x-kvx-form"].(map[string]any); ok {
		if parsed, err := ParseFormExtension(rawExt); err == nil {
			itemFormExt = parsed
		}
	}

	var nestedSchemaMap map[string]any
	schemaField := ""
	if itemFormExt != nil && itemFormExt.SchemaField != "" {
		schemaField = itemFormExt.SchemaField
	} else if baseForm != nil && baseForm.SchemaField != "" {
		schemaField = baseForm.SchemaField
	}

	switch {
	case schemaField != "":
		nestedSchemaMap = coerceJSONSchemaMap(obj[schemaField])
	case baseForm != nil || itemFormExt != nil:
		for _, candidate := range []string{"schema", "inputSchema", "parameters"} {
			if m := coerceJSONSchemaMap(obj[candidate]); m != nil {
				nestedSchemaMap = m
				break
			}
		}
	default:
		for _, candidate := range []string{"schema", "inputSchema", "parameters"} {
			if m := coerceJSONSchemaMap(obj[candidate]); m != nil {
				if _, hasExt := m["x-kvx-form"]; hasExt {
					nestedSchemaMap = m
					break
				}
			}
		}
	}

	var schemaFormExt *FormDisplayConfig
	if nestedSchemaMap != nil {
		if rawExt, ok := nestedSchemaMap["x-kvx-form"].(map[string]any); ok {
			if parsed, err := ParseFormExtension(rawExt); err == nil {
				schemaFormExt = parsed
			}
		}
	}

	if baseForm == nil && itemFormExt == nil && schemaFormExt == nil {
		return nil, nil, false
	}

	merged := mergeFormConfigs(baseForm, schemaFormExt, itemFormExt)
	if nestedSchemaMap != nil {
		if extracted, err := ExtractFormFieldsFromJSONSchema(nestedSchemaMap, merged.FieldOrder); err == nil && len(extracted) > 0 {
			merged.Fields = extracted
		}
	}

	if merged.Target == "" {
		merged.Target = StripControlRunes(inferItemTarget(obj, parentSchema))
	}
	if merged.Title == "" && merged.Target != "" {
		merged.Title = merged.Target
	}
	if merged.CommandPrefix != "" {
		merged.commandPrefixTemplate = merged.CommandPrefix
	}
	if strings.Contains(merged.CommandPrefix, "{target}") && merged.Target != "" {
		merged.CommandPrefix = strings.ReplaceAll(merged.CommandPrefix, "{target}", ShellQuote(merged.Target, merged.EffectiveShellDialect()))
	}

	var initValues any = map[string]any{}
	if merged.ValuesField != "" {
		if vm, ok := coerceDetailMap(obj[merged.ValuesField]); ok {
			initValues = vm
		}
	} else {
		for _, vk := range []string{"values", "defaults"} {
			if vm, ok := coerceDetailMap(obj[vk]); ok {
				initValues = vm
				break
			}
		}
	}

	outSchema := &DisplaySchema{
		Version: "v1",
		Form:    merged,
	}
	if parentSchema != nil {
		outSchema.ColumnHints = parentSchema.ColumnHints
	}
	return outSchema, initValues, true
}

func baseItemFormFromParentSchema(parentSchema *DisplaySchema) *FormDisplayConfig {
	if parentSchema == nil {
		return nil
	}
	switch {
	case parentSchema.Detail != nil && parentSchema.Detail.Form != nil:
		return parentSchema.Detail.Form
	case parentSchema.List != nil && parentSchema.List.Form != nil:
		return parentSchema.List.Form
	case parentSchema.List != nil && parentSchema.Form != nil:
		return parentSchema.Form
	case parentSchema.Graph != nil && parentSchema.Form != nil:
		return parentSchema.Form
	case parentSchema.Plan != nil && parentSchema.Form != nil:
		return parentSchema.Form
	default:
		return nil
	}
}

// mayMatchItemFormKey performs a cheap key pre-check before unmarshaling or
// compiling item schemas on ordinary navigation or filter keystrokes.
func mayMatchItemFormKey(keyStr string, keyMode KeyMode, parentSchema *DisplaySchema, allowSingleLetter bool) bool {
	if matchesItemFormHotkey(keyStr, keyMode, baseItemFormFromParentSchema(parentSchema), allowSingleLetter) {
		return true
	}
	// Custom per-item form.keys are either modifier combos, F-keys, or (in detail view) a single key.
	if strings.Contains(keyStr, "+") || isStatusFunctionKey(keyStr) {
		return true
	}
	return allowSingleLetter && len(keyStr) == 1 && keyStr != "j" && keyStr != "k" && keyStr != "h" && keyStr != "l" &&
		keyStr != "g" && keyStr != "G" && keyStr != "q" && keyStr != "v" && keyStr != "s" && keyStr != "?" && keyStr != "/"
}

// activeItemFormFooterHint returns a styled key + label hint for the bottom footer
// when the currently focused list or detail item exposes an x-kvx-form action.
func (m *Model) activeItemFormFooterHint() string {
	if m == nil || (m.ViewMode != "list" && m.ViewMode != "detail" && m.ViewMode != "graph" && m.ViewMode != "plan") {
		return ""
	}
	itemObj := m.selectedListOrDetailItemNode()
	if itemObj == nil {
		return ""
	}
	formSchema, _, hasForm := resolveItemFormSchema(itemObj, m.DisplaySchema)
	if !hasForm || formSchema == nil || formSchema.Form == nil {
		return ""
	}
	fc := formSchema.Form
	label := strings.TrimSpace(fc.ActionLabel)
	if label == "" {
		label = "form"
	}
	label = formatter.EscapeControlChars(label)

	allowSingle := m.ViewMode == "detail" || ((m.ViewMode == "list" || m.ViewMode == "graph" || m.ViewMode == "plan") && m.SplitFocusedRight && m.isSplitPreviewActive())
	keyDisplay := itemFormDisplayKey(m.KeyMode, fc, allowSingle)
	if keyDisplay == "" {
		return ""
	}

	fkeyStyle := lipgloss.NewStyle().Bold(true)
	if !m.NoColor {
		fkeyStyle = fkeyStyle.Foreground(lipgloss.Color("15")).Background(lipgloss.Color("240"))
	} else {
		fkeyStyle = fkeyStyle.Foreground(lipgloss.Color("#000000")).Background(lipgloss.Color("#ffffff"))
	}
	return fkeyStyle.Render(keyDisplay) + " " + label
}

func (m *Model) selectedListOrDetailItemNode() any {
	switch m.ViewMode {
	case "detail":
		if m.DetailViewState != nil {
			return m.DetailViewState.Object
		}
	case "list":
		if m.ListViewState != nil {
			items := filterListItems(m.ListViewState)
			if m.ListViewState.Selected >= 0 && m.ListViewState.Selected < len(items) {
				if arr, ok := m.Node.([]any); ok && items[m.ListViewState.Selected].Index < len(arr) {
					return arr[items[m.ListViewState.Selected].Index]
				}
			}
		}
	case "graph":
		if m.GraphViewState != nil {
			if selNode, ok := m.GraphViewState.SelectedNode(); ok {
				return selNode.RawObject
			}
		}
	case "plan":
		if m.PlanViewState != nil {
			if selAction, ok := m.PlanViewState.SelectedAction(); ok {
				return selAction.RawObject
			}
		}
	}
	return nil
}

func itemFormDisplayKey(keyMode KeyMode, fc *FormDisplayConfig, allowSingleLetter bool) string {
	switch keyMode {
	case KeyModeFunction:
		if fc != nil && fc.Keys.Function != "" {
			return strings.ToUpper(formatter.EscapeControlChars(fc.Keys.Function))
		}
		return "F9"
	case KeyModeEmacs:
		if fc != nil && fc.Keys.Emacs != "" {
			return formatEmacsKey(formatter.EscapeControlChars(fc.Keys.Emacs))
		}
		return "M-r"
	case KeyModeVim:
		fallthrough
	default:
		if fc != nil && fc.Keys.Vim != "" && (allowSingleLetter || len(fc.Keys.Vim) > 1) {
			return formatter.EscapeControlChars(fc.Keys.Vim)
		}
		if allowSingleLetter {
			return "r"
		}
		return "Ctrl+s"
	}
}

func coerceJSONSchemaMap(v any) map[string]any {
	switch s := v.(type) {
	case map[string]any:
		return s
	case string:
		trimmed := strings.TrimSpace(s)
		if strings.HasPrefix(trimmed, "{") {
			var parsed map[string]any
			if err := UnmarshalJSONWithNumbers([]byte(trimmed), &parsed); err == nil {
				return parsed
			}
		}
	}
	return nil
}

func mergeFormConfigs(layers ...*FormDisplayConfig) *FormDisplayConfig {
	out := &FormDisplayConfig{}
	for _, src := range layers {
		if src == nil {
			continue
		}
		if src.Title != "" {
			out.Title = src.Title
		}
		if src.Description != "" {
			out.Description = src.Description
		}
		if src.Target != "" {
			out.Target = src.Target
		}
		if src.CommandPrefix != "" {
			out.CommandPrefix = src.CommandPrefix
			out.commandPrefixTemplate = src.commandPrefixTemplate
		}
		if src.ArgStyle != "" {
			out.ArgStyle = src.ArgStyle
		}
		if src.ShellDialect != "" {
			out.ShellDialect = src.ShellDialect
		}
		if len(src.FieldOrder) > 0 {
			cp := make([]string, len(src.FieldOrder))
			copy(cp, src.FieldOrder)
			out.FieldOrder = cp
		}
		if src.OmitDefaults != nil {
			b := *src.OmitDefaults
			out.OmitDefaults = &b
		}
		if src.SchemaField != "" {
			out.SchemaField = src.SchemaField
		}
		if src.ValuesField != "" {
			out.ValuesField = src.ValuesField
		}
		if src.ActionLabel != "" {
			out.ActionLabel = src.ActionLabel
		}
		if src.Keys.Vim != "" {
			out.Keys.Vim = src.Keys.Vim
		}
		if src.Keys.Emacs != "" {
			out.Keys.Emacs = src.Keys.Emacs
		}
		if src.Keys.Function != "" {
			out.Keys.Function = src.Keys.Function
		}
		if len(src.Fields) > 0 {
			cp := make([]FormFieldSchema, len(src.Fields))
			copy(cp, src.Fields)
			out.Fields = cp
		}
	}
	return out
}

func inferItemTarget(obj map[string]any, ds *DisplaySchema) string {
	var candidates []string
	if ds != nil {
		if ds.Detail != nil && ds.Detail.TitleField != "" {
			candidates = append(candidates, ds.Detail.TitleField)
		}
		if ds.List != nil && ds.List.TitleField != "" {
			candidates = append(candidates, ds.List.TitleField)
		}
		if ds.Graph != nil {
			if ds.Graph.LabelField != "" {
				candidates = append(candidates, ds.Graph.LabelField)
			}
			if ds.Graph.IDField != "" {
				candidates = append(candidates, ds.Graph.IDField)
			}
		}
		if ds.Plan != nil {
			if ds.Plan.LabelField != "" {
				candidates = append(candidates, ds.Plan.LabelField)
			}
			if ds.Plan.IDField != "" {
				candidates = append(candidates, ds.Plan.IDField)
			}
		}
	}
	candidates = append(candidates, "name", "id", "title")
	for _, k := range candidates {
		if s, ok := obj[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func matchesItemFormHotkey(keyStr string, keyMode KeyMode, formCfg *FormDisplayConfig, allowSingleLetter bool) bool {
	if formCfg != nil {
		switch keyMode {
		case KeyModeFunction:
			if formCfg.Keys.Function != "" && strings.EqualFold(keyStr, formCfg.Keys.Function) {
				return true
			}
		case KeyModeEmacs:
			if formCfg.Keys.Emacs != "" && keyStr == formCfg.Keys.Emacs {
				return true
			}
		case KeyModeVim:
			if formCfg.Keys.Vim != "" && (allowSingleLetter || len(formCfg.Keys.Vim) > 1) && keyStr == formCfg.Keys.Vim {
				return true
			}
		}
	}
	switch keyMode {
	case KeyModeFunction:
		return keyStr == "f9"
	case KeyModeEmacs:
		return keyStr == "ctrl+s" || keyStr == "alt+r"
	case KeyModeVim:
		if allowSingleLetter && keyStr == "r" {
			return true
		}
		return keyStr == "ctrl+s" || keyStr == "alt+r"
	default:
		return false
	}
}

func truncateDisplayWidth(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= maxW {
		return s
	}
	if maxW <= 3 {
		return runewidth.Truncate(s, maxW, "")
	}
	return runewidth.Truncate(s, maxW, "...")
}

func coerceFormBool(v any) (bool, bool) {
	switch b := v.(type) {
	case bool:
		return b, true
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(b))
		if err == nil {
			return parsed, true
		}
	}
	return false, false
}

func intOrInt64(i int64) any {
	if v, err := strconv.Atoi(strconv.FormatInt(i, 10)); err == nil {
		return v
	}
	return i
}

// NormalizeJSONIntegerString canonicalizes a base-10 JSON number representing an
// exact integer into a signed decimal digit string of at most maxDigits significant
// digits without allocating unbounded big-integer buffers on large exponents.
func NormalizeJSONIntegerString(s string, maxDigits int) (string, bool) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || maxDigits <= 0 {
		return "", false
	}
	neg := false
	switch trimmed[0] {
	case '-':
		neg = true
		trimmed = trimmed[1:]
	case '+':
		trimmed = trimmed[1:]
	}
	if trimmed == "" {
		return "", false
	}

	mantissa := trimmed
	exp := 0
	if eIdx := strings.IndexAny(trimmed, "eE"); eIdx >= 0 {
		mantissa = trimmed[:eIdx]
		expStr := trimmed[eIdx+1:]
		if expStr == "" {
			return "", false
		}
		if expStr[0] == '+' || expStr[0] == '-' {
			if len(expStr) == 1 || !isAllASCIIDigits(expStr[1:]) {
				return "", false
			}
		} else if !isAllASCIIDigits(expStr) {
			return "", false
		}
		if len(expStr) > 9 {
			// Check if mantissa is zero; otherwise exponent exceeds any bounded integer.
			if isZeroDecimalMantissa(mantissa) {
				return "0", true
			}
			return "", false
		}
		parsedExp, err := strconv.Atoi(expStr)
		if err != nil {
			return "", false
		}
		exp = parsedExp
	}

	intPart := mantissa
	fracPart := ""
	if dotIdx := strings.IndexByte(mantissa, '.'); dotIdx >= 0 {
		intPart = mantissa[:dotIdx]
		fracPart = mantissa[dotIdx+1:]
		if intPart == "" || fracPart == "" {
			return "", false
		}
	} else if intPart == "" {
		return "", false
	}
	if !isAllASCIIDigits(intPart) || (fracPart != "" && !isAllASCIIDigits(fracPart)) {
		return "", false
	}

	digits := intPart + fracPart
	shift := exp - len(fracPart)
	if shift < 0 {
		drop := -shift
		if drop >= len(digits) {
			if strings.TrimLeft(digits, "0") == "" {
				return "0", true
			}
			return "", false
		}
		if strings.TrimLeft(digits[len(digits)-drop:], "0") != "" {
			return "", false
		}
		digits = digits[:len(digits)-drop]
		shift = 0
	}

	digits = strings.TrimLeft(digits, "0")
	if digits == "" {
		return "0", true
	}
	if shift > maxDigits || len(digits)+shift > maxDigits {
		return "", false
	}
	canon := digits + strings.Repeat("0", shift)
	if neg {
		return "-" + canon, true
	}
	return canon, true
}

func isAllASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

func isZeroDecimalMantissa(mantissa string) bool {
	intPart, fracPart := mantissa, ""
	if dotIdx := strings.IndexByte(mantissa, '.'); dotIdx >= 0 {
		intPart = mantissa[:dotIdx]
		fracPart = mantissa[dotIdx+1:]
		if intPart == "" || fracPart == "" {
			return false
		}
	} else if intPart == "" {
		return false
	}
	if !isAllASCIIDigits(intPart) || (fracPart != "" && !isAllASCIIDigits(fracPart)) {
		return false
	}
	return strings.TrimLeft(intPart, "0") == "" && strings.TrimLeft(fracPart, "0") == ""
}

func parseExactInt64String(s string) (int64, bool) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return 0, false
	}
	if i, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		return i, true
	}
	if canon, ok := NormalizeJSONIntegerString(trimmed, 20); ok {
		if i, err := strconv.ParseInt(canon, 10, 64); err == nil {
			return i, true
		}
	}
	return 0, false
}

// PreserveExactJSONNumbers converts exact 64-bit integer json.Number values in maps
// and slices into int64 or uint64 before loader normalization so numbers above 2^53
// are not rounded through float64.
func PreserveExactJSONNumbers(v any) any {
	out, _ := preserveExactJSONNumbersDepth(v, 0)
	return out
}

func preserveExactJSONNumbersDepth(v any, depth int) (any, bool) {
	if depth > 64 || v == nil {
		return v, false
	}
	switch val := v.(type) {
	case json.Number:
		if i64, ok := parseExactInt64String(val.String()); ok {
			return i64, true
		}
		if canon, ok := NormalizeJSONIntegerString(val.String(), 20); ok && !strings.HasPrefix(canon, "-") {
			if u64, err := strconv.ParseUint(canon, 10, 64); err == nil {
				return u64, true
			}
		}
		return val, false
	case map[string]any:
		var copied map[string]any
		for k, elem := range val {
			conv, changed := preserveExactJSONNumbersDepth(elem, depth+1)
			if changed {
				if copied == nil {
					copied = make(map[string]any, len(val))
					for pk, pv := range val {
						copied[pk] = pv
					}
				}
				copied[k] = conv
			}
		}
		if copied != nil {
			return copied, true
		}
		return val, false
	case []any:
		var copied []any
		for i, elem := range val {
			conv, changed := preserveExactJSONNumbersDepth(elem, depth+1)
			if changed {
				if copied == nil {
					copied = make([]any, len(val))
					copy(copied, val)
				}
				copied[i] = conv
			}
		}
		if copied != nil {
			return copied, true
		}
		return val, false
	default:
		return val, false
	}
}

func coerceFormInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case int32:
		return int64(n), true
	case uint:
		if uint64(n) <= uint64(math.MaxInt64) {
			return int64(n), true
		}
	case uint64:
		if n <= uint64(math.MaxInt64) {
			return int64(n), true
		}
	case json.Number:
		return parseExactInt64String(n.String())
	case string:
		return parseExactInt64String(n)
	case float64:
		if !math.IsNaN(n) && !math.IsInf(n, 0) && math.Trunc(n) == n && n >= float64(math.MinInt64) && n < float64(math.MaxInt64) {
			return int64(n), true
		}
	}
	return 0, false
}

func coerceEnumTypedValue(s, schemaType string) any {
	switch schemaType {
	case "integer":
		if i64, ok := parseExactInt64String(s); ok {
			return intOrInt64(i64)
		}
		if canon, ok := NormalizeJSONIntegerString(s, 512); ok {
			return json.Number(canon)
		}
	case "number":
		if f, err := strconv.ParseFloat(s, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f
		}
	case "boolean":
		if b, err := strconv.ParseBool(s); err == nil {
			return b
		}
	}
	return s
}

func formatScalarDefault(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return fmt.Sprintf("%v", val)
		}
		return strconv.FormatFloat(val, 'f', -1, 64)
	case float32:
		f := float64(val)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Sprintf("%v", val)
		}
		return strconv.FormatFloat(f, 'f', -1, 64)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case json.Number:
		return val.String()
	case bool:
		return strconv.FormatBool(val)
	default:
		return fmt.Sprintf("%v", val)
	}
}

func formatArrayDefault(v any) string {
	if sliceContainsStructuredElements(v) {
		if elems, ok := normalizeStructuredArrayValue(v); ok {
			if encoded, encOK := marshalCompactJSONValue(elems); encOK {
				return encoded
			}
		}
	}
	items := parseDefaultStringSlice(v)
	return strings.Join(items, ", ")
}

func isStructuredArrayField(fs FormFieldSchema, rawInit any) bool {
	return fs.ItemsType == "object" || fs.ItemsType == "array" ||
		sliceContainsStructuredElements(fs.Default) || sliceContainsStructuredElements(rawInit)
}

func sliceContainsStructuredElements(v any) bool {
	if v == nil {
		return false
	}
	switch arr := v.(type) {
	case []map[string]any:
		return len(arr) > 0
	case []any:
		for _, elem := range arr {
			if isStructuredElement(elem) {
				return true
			}
		}
		return false
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return false
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return false
	}
	if rv.Type().Elem().Kind() == reflect.Uint8 {
		return false
	}
	for i := range rv.Len() {
		if isStructuredElement(rv.Index(i).Interface()) {
			return true
		}
	}
	return false
}

func isStructuredElement(v any) bool {
	if v == nil {
		return false
	}
	switch v.(type) {
	case map[string]any, []any:
		return true
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return false
		}
		rv = rv.Elem()
	}
	return rv.Kind() == reflect.Map || (rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() != reflect.Uint8) || rv.Kind() == reflect.Array
}

func marshalCompactJSONValue(v any) (string, bool) {
	encoded, ok := encodeJSONToken(sanitizeJSONValue(v))
	if !ok {
		return "", false
	}
	return string(encoded), true
}

const maxStructuredJSONDepth = 1024

func normalizeDecodedJSONValue(v any, depth int) (any, bool) {
	if depth > maxStructuredJSONDepth {
		return nil, false
	}
	if v == nil {
		return nil, true
	}
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, elem := range val {
			normElem, ok := normalizeDecodedJSONValue(elem, depth+1)
			if !ok {
				return nil, false
			}
			out[k] = normElem
		}
		return out, true
	case []any:
		out := make([]any, len(val))
		for i, elem := range val {
			normElem, ok := normalizeDecodedJSONValue(elem, depth+1)
			if !ok {
				return nil, false
			}
			out[i] = normElem
		}
		return out, true
	case json.Number:
		return coerceSingleRawValue(val), true
	case string, bool, int, int64, float64:
		return val, true
	case float32:
		return float64(val), true
	default:
		rv := reflect.ValueOf(v)
		for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
			if rv.IsNil() {
				return nil, true
			}
			rv = rv.Elem()
		}
		if num, ok := rv.Interface().(json.Number); ok {
			return coerceSingleRawValue(num), true
		}
		switch rv.Kind() { //nolint:exhaustive // unhandled kinds preserve reflected value as-is
		case reflect.Map:
			if rv.Type().Key().Kind() == reflect.String {
				out := make(map[string]any, rv.Len())
				iter := rv.MapRange()
				for iter.Next() {
					normElem, ok := normalizeDecodedJSONValue(iter.Value().Interface(), depth+1)
					if !ok {
						return nil, false
					}
					out[iter.Key().String()] = normElem
				}
				return out, true
			}
		case reflect.Slice, reflect.Array:
			if rv.Type().Elem().Kind() != reflect.Uint8 {
				out := make([]any, rv.Len())
				for i := range rv.Len() {
					normElem, ok := normalizeDecodedJSONValue(rv.Index(i).Interface(), depth+1)
					if !ok {
						return nil, false
					}
					out[i] = normElem
				}
				return out, true
			}
		case reflect.Bool:
			return rv.Bool(), true
		case reflect.String:
			return rv.String(), true
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			return intOrInt64(rv.Int()), true
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			u := rv.Uint()
			if u <= math.MaxInt64 {
				return intOrInt64(int64(u)), true
			}
			return json.Number(strconv.FormatUint(u, 10)), true
		case reflect.Float32, reflect.Float64:
			return rv.Float(), true
		}
		return rv.Interface(), true
	}
}

func normalizeStructuredArrayValueWithErr(v any) ([]any, string) {
	if v == nil {
		return nil, "must be a valid JSON array"
	}
	if s, ok := v.(string); ok {
		trimmed := strings.TrimSpace(stripCRLF(s))
		if trimmed == "" {
			return nil, "must be a valid JSON array"
		}
		var parsed any
		if err := UnmarshalJSONWithNumbers([]byte(trimmed), &parsed); err != nil {
			return nil, "must be a valid JSON array"
		}
		arr, isArr := parsed.([]any)
		if !isArr {
			return nil, "must be a valid JSON array"
		}
		normVal, ok := normalizeDecodedJSONValue(arr, 0)
		if !ok {
			return nil, "JSON nesting exceeds maximum depth"
		}
		norm, ok := normVal.([]any)
		if !ok {
			return nil, "must be a valid JSON array"
		}
		return norm, ""
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, "must be a valid JSON array"
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, "must be a valid JSON array"
	}
	if rv.Type().Elem().Kind() == reflect.Uint8 {
		return nil, "must be a valid JSON array"
	}
	normVal, ok := normalizeDecodedJSONValue(v, 0)
	if !ok {
		return nil, "JSON nesting exceeds maximum depth"
	}
	norm, ok := normVal.([]any)
	if !ok {
		return nil, "must be a valid JSON array"
	}
	return norm, ""
}

func normalizeStructuredArrayValue(v any) ([]any, bool) {
	elems, errMsg := normalizeStructuredArrayValueWithErr(v)
	return elems, errMsg == ""
}

func formatStructuredArrayPlaceholder(def any) string {
	elems, ok := normalizeStructuredArrayValue(def)
	if !ok {
		return "[] (JSON array)"
	}
	if len(elems) == 0 {
		return "[] (JSON array)"
	}
	if compact, ok := marshalCompactJSONValue(elems); ok && runewidth.StringWidth(compact) <= 60 {
		return compact
	}
	if len(elems) == 1 {
		return "[1 item] (JSON array)"
	}
	return fmt.Sprintf("[%d items] (JSON array)", len(elems))
}

func resolveStructuredArrayField(f *formFieldState) (val any, hasValue bool, isDefault bool, errMsg string) {
	raw := strings.TrimSpace(stripCRLF(f.Input.Value()))
	if raw == "" {
		if f.InitErr != "" {
			return nil, false, false, f.InitErr
		}
		if f.Schema.Default != nil {
			defSlice, errMsg := normalizeStructuredArrayValueWithErr(f.Schema.Default)
			if errMsg != "" {
				return nil, false, true, errMsg
			}
			if len(defSlice) == 0 {
				if f.Schema.Required {
					return nil, false, true, "required"
				}
				return nil, false, true, ""
			}
			return defSlice, true, true, validateStructuredArrayItems(defSlice, f.Schema)
		}
		if f.Schema.Required {
			return nil, false, true, "required"
		}
		return nil, false, true, ""
	}

	var parsed any
	if err := UnmarshalJSONWithNumbers([]byte(raw), &parsed); err != nil {
		return nil, false, false, "must be a valid JSON array"
	}
	rawArr, ok := parsed.([]any)
	if !ok {
		return nil, false, false, "must be a valid JSON array"
	}
	normVal, ok := normalizeDecodedJSONValue(rawArr, 0)
	if !ok {
		return nil, false, false, "JSON nesting exceeds maximum depth"
	}
	items, _ := normVal.([]any)
	if items == nil {
		items = []any{}
	}
	if len(items) == 0 && f.Schema.Required {
		return nil, false, false, "required"
	}
	if errMsg := validateStructuredArrayItems(items, f.Schema); errMsg != "" {
		return items, true, false, errMsg
	}
	defSlice, hasDef := normalizeStructuredArrayValue(f.Schema.Default)
	isDef := hasDef && structuredSlicesEqual(items, defSlice)
	return items, true, isDef, ""
}

func validateStructuredArrayItems(items []any, fs FormFieldSchema) string {
	switch fs.ItemsType {
	case "object":
		for _, elem := range items {
			if _, ok := elem.(map[string]any); !ok {
				return "each item must be a JSON object"
			}
		}
	case "array":
		for _, elem := range items {
			if _, ok := elem.([]any); !ok {
				return "each item must be a JSON array"
			}
		}
	}
	if fs.MinItems != nil && len(items) < *fs.MinItems {
		return fmt.Sprintf("must have at least %d item(s)", *fs.MinItems)
	}
	if fs.MaxItems != nil && len(items) > *fs.MaxItems {
		return fmt.Sprintf("must have at most %d item(s)", *fs.MaxItems)
	}
	if fs.UniqueItems {
		seen := make(map[string]struct{}, len(items))
		for _, elem := range items {
			encoded, ok := encodeJSONToken(elem)
			var key string
			if ok {
				key = string(encoded)
			} else {
				key = fmt.Sprintf("%T:%v", elem, elem)
			}
			if _, dup := seen[key]; dup {
				return "items must be unique"
			}
			seen[key] = struct{}{}
		}
	}
	return ""
}

func structuredSlicesEqual(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !structuredValuesEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func structuredValuesEqual(a, b any) bool {
	if ra, okA := structuredNumericRat(a); okA {
		if rb, okB := structuredNumericRat(b); okB {
			return ra.Cmp(rb) == 0
		}
		return false
	}
	if _, okB := structuredNumericRat(b); okB {
		return false
	}
	switch va := a.(type) {
	case map[string]any:
		vb, ok := b.(map[string]any)
		if !ok || len(va) != len(vb) {
			return false
		}
		for k, elemA := range va {
			elemB, exists := vb[k]
			if !exists || !structuredValuesEqual(elemA, elemB) {
				return false
			}
		}
		return true
	case []any:
		vb, ok := b.([]any)
		if !ok {
			return false
		}
		return structuredSlicesEqual(va, vb)
	default:
		return reflect.DeepEqual(a, b)
	}
}

func structuredNumericRat(v any) (*big.Rat, bool) {
	switch n := v.(type) {
	case int:
		return new(big.Rat).SetInt64(int64(n)), true
	case int64:
		return new(big.Rat).SetInt64(n), true
	case uint64:
		return new(big.Rat).SetInt(new(big.Int).SetUint64(n)), true
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, false
		}
		r := new(big.Rat).SetFloat64(n)
		return r, r != nil
	case json.Number:
		r, ok := new(big.Rat).SetString(n.String())
		return r, ok
	default:
		return nil, false
	}
}

func parseDefaultStringSlice(v any) []string {
	switch arr := v.(type) {
	case []string:
		out := make([]string, 0, len(arr))
		for _, s := range arr {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(arr))
		for _, elem := range arr {
			if elem == nil {
				continue
			}
			if trimmed := strings.TrimSpace(formatScalarDefault(elem)); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	case string:
		return splitCommaSeparated(arr)
	default:
		return nil
	}
}

// FormSummaryField holds one resolved field's display state for non-interactive form summaries.
type FormSummaryField struct {
	Schema     FormFieldSchema
	HasValue   bool
	DisplayVal string
}

// ResolvePlainTextForm resolves field values, default equality, and the shell-escaped
// command preview for non-interactive standalone form output using the same field
// coercion and omitDefaults rules as FormViewModel.
func ResolvePlainTextForm(data any, ds *DisplaySchema) ([]FormSummaryField, string, bool) {
	if !IsStandaloneFormSchema(ds) {
		return nil, "", false
	}
	if _, ok := data.(map[string]any); !ok {
		return nil, "", false
	}
	fv := buildFormViewModel(data, ds, KeyModeVim, true, nil, nil, 80, 24)
	if fv == nil {
		return nil, "", false
	}
	initMap, _ := coerceDetailMap(data)
	if fv.Config.ValuesField != "" && initMap != nil {
		if nested, ok := coerceDetailMap(initMap[fv.Config.ValuesField]); ok {
			initMap = nested
		}
	}
	omitDefaults := fv.Config.EffectiveOmitDefaults()
	args := make([]FormCommandArg, 0, len(fv.Fields))
	fields := make([]FormSummaryField, 0, len(fv.Fields))
	for i := range fv.Fields {
		st := &fv.Fields[i]
		val, hasVal, isDef, _ := fv.resolveField(i)
		rawInput, hasRawInput := initMap[st.Schema.Name]
		if hasRawInput && rawInput != nil && st.Kind == formWidgetEnum && !st.InitialSet {
			val = coerceEnumTypedValue(formatScalarDefault(rawInput), st.Schema.Type)
			hasVal = true
			isDef = false
		} else if !hasVal && isTextWidgetKind(st.Kind) {
			raw := strings.TrimSpace(stripCRLF(st.Input.Value()))
			if raw != "" {
				val = raw
				hasVal = true
				isDef = false
			}
		}
		if hasVal && val != nil && (!omitDefaults || !isDef) {
			args = append(args, FormCommandArg{
				Name:       st.Schema.Name,
				Type:       st.Schema.Type,
				Value:      val,
				IsSecret:   st.Schema.IsSecret(),
				Structured: st.StructuredArray,
			})
		}
		if !hasRawInput && st.Schema.Default == nil && st.Kind == formWidgetBoolean && !st.Schema.Required {
			hasVal = false
		}
		if isEmptyFormSlice(val) {
			hasVal = false
		}
		displayVal := ""
		if hasVal && val != nil {
			if st.Schema.IsSecret() {
				displayVal = MaskedSecretPlaceholder
			} else {
				displayVal = formatter.EscapeControlChars(formatFormSummaryValue(val))
			}
		} else {
			hasVal = false
		}
		fields = append(fields, FormSummaryField{
			Schema:     st.Schema,
			HasValue:   hasVal,
			DisplayVal: displayVal,
		})
	}
	return fields, BuildFormCommandWithDialect(fv.Config, args, fv.effectiveShellDialect()), true
}

func formatFormSummaryValue(v any) string {
	switch arr := v.(type) {
	case []string:
		return strings.Join(arr, ", ")
	case []int:
		parts := make([]string, len(arr))
		for i, elem := range arr {
			parts[i] = strconv.Itoa(elem)
		}
		return strings.Join(parts, ", ")
	case []int64:
		parts := make([]string, len(arr))
		for i, elem := range arr {
			parts[i] = strconv.FormatInt(elem, 10)
		}
		return strings.Join(parts, ", ")
	case []float64:
		parts := make([]string, len(arr))
		for i, elem := range arr {
			parts[i] = strconv.FormatFloat(elem, 'f', -1, 64)
		}
		return strings.Join(parts, ", ")
	case []bool:
		parts := make([]string, len(arr))
		for i, elem := range arr {
			parts[i] = strconv.FormatBool(elem)
		}
		return strings.Join(parts, ", ")
	case []any:
		if sliceContainsStructuredElements(arr) {
			if encoded, ok := marshalCompactJSONValue(arr); ok {
				return encoded
			}
		}
		parts := make([]string, 0, len(arr))
		for _, elem := range arr {
			parts = append(parts, formatScalarDefault(elem))
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		if encoded, ok := marshalCompactJSONValue(arr); ok {
			return encoded
		}
		return formatScalarDefault(v)
	default:
		if sliceContainsStructuredElements(v) {
			if encoded, ok := marshalCompactJSONValue(v); ok {
				return encoded
			}
		}
		return formatScalarDefault(v)
	}
}

func isEmptyFormSlice(v any) bool {
	if v == nil {
		return false
	}
	switch arr := v.(type) {
	case []string:
		return len(arr) == 0
	case []int:
		return len(arr) == 0
	case []int64:
		return len(arr) == 0
	case []float64:
		return len(arr) == 0
	case []bool:
		return len(arr) == 0
	case []any:
		return len(arr) == 0
	default:
		rv := reflect.ValueOf(v)
		if rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() != reflect.Uint8 {
			return rv.Len() == 0
		}
		return false
	}
}

func splitCommaSeparated(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func matchEnumOptionIndex(fs FormFieldSchema, candidate string) int {
	if idx := indexOfString(fs.Enum, candidate); idx >= 0 {
		return idx
	}
	return matchTypedScalarStringSlice(fs.Enum, candidate, fs.Type)
}

func matchItemsEnumOptionIndex(fs FormFieldSchema, candidate string) int {
	if idx := indexOfString(fs.ItemsEnum, candidate); idx >= 0 {
		return idx
	}
	return matchTypedScalarStringSlice(fs.ItemsEnum, candidate, fs.ItemsType)
}

func matchTypedScalarStringSlice(opts []string, candidate, schemaType string) int {
	switch schemaType {
	case "integer":
		canonCand, ok := NormalizeJSONIntegerString(candidate, 512)
		if !ok {
			return -1
		}
		for i, opt := range opts {
			if canonOpt, optOK := NormalizeJSONIntegerString(opt, 512); optOK && canonOpt == canonCand {
				return i
			}
		}
	case "number":
		candBF, _, err := new(big.Float).SetPrec(256).Parse(strings.TrimSpace(candidate), 10)
		if err != nil {
			return -1
		}
		for i, opt := range opts {
			if optBF, _, optErr := new(big.Float).SetPrec(256).Parse(strings.TrimSpace(opt), 10); optErr == nil && candBF.Cmp(optBF) == 0 {
				return i
			}
		}
	case "boolean":
		candBool, err := strconv.ParseBool(strings.TrimSpace(candidate))
		if err != nil {
			return -1
		}
		for i, opt := range opts {
			if optBool, optErr := strconv.ParseBool(strings.TrimSpace(opt)); optErr == nil && optBool == candBool {
				return i
			}
		}
	}
	return -1
}

func canonicalArrayItemKey(item string, fs FormFieldSchema) string {
	if len(fs.ItemsEnum) > 0 {
		if idx := matchItemsEnumOptionIndex(fs, item); idx >= 0 {
			return "enum:" + strconv.Itoa(idx)
		}
	}
	switch fs.ItemsType {
	case "integer":
		if canon, ok := NormalizeJSONIntegerString(item, 512); ok {
			return "int:" + canon
		}
	case "number":
		if bf, _, err := new(big.Float).SetPrec(256).Parse(strings.TrimSpace(item), 10); err == nil {
			return "num:" + bf.Text('g', 80)
		}
	case "boolean":
		if b, err := strconv.ParseBool(item); err == nil {
			return "bool:" + strconv.FormatBool(b)
		}
	}
	return "raw:" + item
}

func (fv *FormViewModel) multiEnumEffectiveIndices(f *formFieldState) []int {
	if f.MultiHasOrder {
		out := make([]int, len(f.MultiOrder))
		copy(out, f.MultiOrder)
		return out
	}
	return selectedOptionIndices(f.Schema, f.MultiSelected)
}

func selectedOptionIndices(fs FormFieldSchema, selected []bool) []int {
	out := make([]int, 0, len(fs.ItemsEnum))
	for i := range fs.ItemsEnum {
		if i < len(selected) && selected[i] {
			out = append(out, i)
		}
	}
	return out
}

func validateMultiEnumIndices(indices []int, fs FormFieldSchema) string {
	if fs.MinItems != nil && len(indices) < *fs.MinItems {
		return fmt.Sprintf("must have at least %d item(s)", *fs.MinItems)
	}
	if fs.MaxItems != nil && len(indices) > *fs.MaxItems {
		return fmt.Sprintf("must have at most %d item(s)", *fs.MaxItems)
	}
	return ""
}

func validateMultiEnumRawItems(elems []any, fs FormFieldSchema) string {
	if fs.MinItems != nil && len(elems) < *fs.MinItems {
		return fmt.Sprintf("must have at least %d item(s)", *fs.MinItems)
	}
	if fs.MaxItems != nil && len(elems) > *fs.MaxItems {
		return fmt.Sprintf("must have at most %d item(s)", *fs.MaxItems)
	}
	if fs.UniqueItems {
		seen := make(map[string]struct{}, len(elems))
		for _, elem := range elems {
			key := canonicalRawMultiEnumKey(elem, fs)
			if _, dup := seen[key]; dup {
				if fs.IsSecret() {
					return "items must be unique"
				}
				return fmt.Sprintf("duplicate item %q (items must be unique)", formatter.EscapeControlChars(formatScalarDefault(elem)))
			}
			seen[key] = struct{}{}
		}
	}
	if len(fs.ItemsEnum) > 0 {
		for _, elem := range elems {
			if matchMultiEnumRawElement(fs, elem) < 0 {
				if fs.IsSecret() {
					return fmt.Sprintf("invalid item %q", MaskedSecretPlaceholder)
				}
				return fmt.Sprintf(
					"invalid item %q (allowed: %s)",
					formatter.EscapeControlChars(formatScalarDefault(elem)),
					formatter.EscapeControlChars(strings.Join(fs.ItemsEnum, ", ")),
				)
			}
		}
	}
	return ""
}

func canonicalRawMultiEnumKey(elem any, fs FormFieldSchema) string {
	if idx := matchMultiEnumRawElement(fs, elem); idx >= 0 {
		return "opt:" + strconv.Itoa(idx)
	}
	switch v := elem.(type) {
	case bool:
		return "bool:" + strconv.FormatBool(v)
	case string:
		return "str:" + v
	default:
		s := formatScalarDefault(elem)
		if canon, ok := NormalizeJSONIntegerString(s, 512); ok {
			return "int:" + canon
		}
		if bf, ok := numericRawBigFloat(elem); ok {
			return "num:" + bf.Text('g', 80)
		}
		return fmt.Sprintf("%T:%s", elem, s)
	}
}

func isNumericRawValue(v any) bool {
	switch v.(type) {
	case int, int64, int32, uint, uint64, float32, float64, json.Number:
		return true
	default:
		return false
	}
}

func numericRawBigFloat(v any) (*big.Float, bool) {
	switch n := v.(type) {
	case int:
		return new(big.Float).SetPrec(256).SetInt64(int64(n)), true
	case int64:
		return new(big.Float).SetPrec(256).SetInt64(n), true
	case int32:
		return new(big.Float).SetPrec(256).SetInt64(int64(n)), true
	case uint:
		return new(big.Float).SetPrec(256).SetUint64(uint64(n)), true
	case uint64:
		return new(big.Float).SetPrec(256).SetUint64(n), true
	case float32:
		f := float64(n)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, false
		}
		if math.Trunc(f) == f {
			return new(big.Float).SetPrec(256).SetFloat64(f), true
		}
		bf, _, err := new(big.Float).SetPrec(256).Parse(strconv.FormatFloat(f, 'g', -1, 32), 10)
		if err != nil {
			return nil, false
		}
		return bf, true
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, false
		}
		if math.Trunc(n) == n {
			return new(big.Float).SetPrec(256).SetFloat64(n), true
		}
		bf, _, err := new(big.Float).SetPrec(256).Parse(strconv.FormatFloat(n, 'g', -1, 64), 10)
		if err != nil {
			return nil, false
		}
		return bf, true
	case json.Number:
		bf, _, err := new(big.Float).SetPrec(256).Parse(strings.TrimSpace(n.String()), 10)
		if err != nil {
			return nil, false
		}
		return bf, true
	default:
		return nil, false
	}
}

func numericValuesEqual(a, b any) bool {
	af, aOK := numericRawBigFloat(a)
	bf, bOK := numericRawBigFloat(b)
	return aOK && bOK && af.Cmp(bf) == 0
}

func matchMultiEnumRawElement(fs FormFieldSchema, elem any) int {
	if len(fs.itemsEnumRaw) == len(fs.ItemsEnum) && len(fs.itemsEnumRaw) > 0 {
		switch v := elem.(type) {
		case bool:
			for i, raw := range fs.itemsEnumRaw {
				if rb, ok := raw.(bool); ok && rb == v {
					return i
				}
			}
			return -1
		case string:
			for i, raw := range fs.itemsEnumRaw {
				if rs, ok := raw.(string); ok && rs == v {
					return i
				}
			}
			if fs.ItemsType == "integer" || fs.ItemsType == "number" || fs.ItemsType == "boolean" {
				if idx := matchItemsEnumOptionIndex(fs, v); idx >= 0 {
					return idx
				}
				if trimmed := strings.TrimSpace(v); trimmed != "" {
					return matchItemsEnumOptionIndex(fs, trimmed)
				}
			}
			return -1
		default:
			if isNumericRawValue(elem) {
				for i, raw := range fs.itemsEnumRaw {
					if isNumericRawValue(raw) && numericValuesEqual(elem, raw) {
						return i
					}
				}
				return -1
			}
		}
	}

	s := formatScalarDefault(elem)
	if idx := matchItemsEnumOptionIndex(fs, s); idx >= 0 {
		return idx
	}
	if trimmed := strings.TrimSpace(s); trimmed != "" && trimmed != s {
		return matchItemsEnumOptionIndex(fs, trimmed)
	}
	return -1
}

func parseMultiEnumInput(fs FormFieldSchema, raw any) (selected []bool, order []int, override []any, ok bool) {
	selected = make([]bool, len(fs.ItemsEnum))
	if raw == nil {
		return selected, nil, nil, false
	}
	elems, validSlice := extractMultiEnumRawElements(raw)
	if !validSlice {
		elems = []any{raw}
	}
	order = make([]int, 0, len(elems))
	hasInvalid := false
	hasDuplicate := false
	for _, elem := range elems {
		idx := matchMultiEnumRawElement(fs, elem)
		if idx < 0 {
			hasInvalid = true
			continue
		}
		if selected[idx] {
			if fs.UniqueItems {
				hasDuplicate = true
				continue
			}
			order = append(order, idx)
			continue
		}
		selected[idx] = true
		order = append(order, idx)
	}
	if hasInvalid || hasDuplicate {
		override = make([]any, len(elems))
		copy(override, elems)
	}
	return selected, order, override, true
}

func extractMultiEnumRawElements(v any) ([]any, bool) {
	switch arr := v.(type) {
	case []string:
		out := make([]any, len(arr))
		for i, s := range arr {
			out[i] = s
		}
		return out, true
	case []int:
		out := make([]any, len(arr))
		for i, n := range arr {
			out[i] = n
		}
		return out, true
	case []int64:
		out := make([]any, len(arr))
		for i, n := range arr {
			out[i] = n
		}
		return out, true
	case []float64:
		out := make([]any, 0, len(arr))
		for _, n := range arr {
			if !math.IsNaN(n) && !math.IsInf(n, 0) {
				out = append(out, n)
			}
		}
		return out, true
	case []bool:
		out := make([]any, len(arr))
		for i, b := range arr {
			out[i] = b
		}
		return out, true
	case []any:
		out := make([]any, 0, len(arr))
		for _, elem := range arr {
			if elem != nil {
				out = append(out, elem)
			}
		}
		return out, true
	case string:
		parts := splitCommaSeparated(arr)
		out := make([]any, len(parts))
		for i, p := range parts {
			out[i] = p
		}
		return out, true
	default:
		return nil, false
	}
}

func rawSlicesEqual(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if isNumericRawValue(a[i]) && isNumericRawValue(b[i]) {
			if !numericValuesEqual(a[i], b[i]) {
				return false
			}
			continue
		}
		if !reflect.DeepEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func countTrueBools(b []bool) int {
	n := 0
	for _, v := range b {
		if v {
			n++
		}
	}
	return n
}

func hasNonStringRawEnum(raw []any) bool {
	for _, elem := range raw {
		if _, ok := elem.(string); !ok {
			return true
		}
	}
	return false
}

func coerceSingleRawValue(raw any) any {
	switch val := raw.(type) {
	case string:
		return val
	case bool:
		return val
	case int:
		return val
	case int64:
		return intOrInt64(val)
	case float64:
		return val
	case float32:
		return float64(val)
	case json.Number:
		rawStr := val.String()
		if !strings.ContainsAny(rawStr, ".eE") {
			if i64, ok := parseExactInt64String(rawStr); ok {
				return intOrInt64(i64)
			}
			if canon, ok := NormalizeJSONIntegerString(rawStr, 512); ok {
				return json.Number(canon)
			}
		}
		if integerLosesFloat64Precision(rawStr) {
			if i64, ok := parseExactInt64String(rawStr); ok {
				return intOrInt64(i64)
			}
			if canon, ok := NormalizeJSONIntegerString(rawStr, 512); ok {
				return json.Number(canon)
			}
		}
		if f, err := val.Float64(); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f
		}
		return val
	default:
		return formatScalarDefault(raw)
	}
}

func integerLosesFloat64Precision(s string) bool {
	canon, ok := NormalizeJSONIntegerString(s, 512)
	if !ok {
		return false
	}
	f, err := strconv.ParseFloat(canon, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return true
	}
	bi, acc := new(big.Float).SetPrec(256).SetFloat64(f).Int(nil)
	if acc != big.Exact {
		return true
	}
	return bi.String() != canon
}

func coerceMultiEnumIndexedSlice(indices []int, fs FormFieldSchema) any {
	items := make([]string, len(indices))
	for i, optIdx := range indices {
		if optIdx >= 0 && optIdx < len(fs.ItemsEnum) {
			items[i] = fs.ItemsEnum[optIdx]
		}
	}

	switch fs.ItemsType {
	case "integer":
		ints := make([]int, 0, len(items))
		int64s := make([]int64, 0, len(items))
		allFitInt := true
		allFitInt64 := true
		for _, s := range items {
			i64, ok := parseExactInt64String(s)
			if !ok {
				allFitInt = false
				allFitInt64 = false
				break
			}
			int64s = append(int64s, i64)
			if v, err := strconv.Atoi(strconv.FormatInt(i64, 10)); err == nil {
				ints = append(ints, v)
			} else {
				allFitInt = false
			}
		}
		if allFitInt {
			return ints
		}
		if allFitInt64 {
			return int64s
		}
		out := make([]any, len(items))
		for i, s := range items {
			out[i] = coerceEnumTypedValue(s, "integer")
		}
		return out

	case "number":
		floats := make([]float64, 0, len(items))
		lossless := true
		for _, s := range items {
			if integerLosesFloat64Precision(s) {
				lossless = false
				break
			}
			f, err := strconv.ParseFloat(s, 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
				lossless = false
				break
			}
			floats = append(floats, f)
		}
		if lossless {
			return floats
		}
		out := make([]any, len(indices))
		for i, optIdx := range indices {
			if optIdx >= 0 && optIdx < len(fs.itemsEnumRaw) {
				out[i] = coerceSingleRawValue(fs.itemsEnumRaw[optIdx])
				continue
			}
			s := items[i]
			if integerLosesFloat64Precision(s) {
				out[i] = coerceEnumTypedValue(s, "integer")
			} else {
				out[i] = coerceEnumTypedValue(s, "number")
			}
		}
		return out

	case "boolean":
		bools := make([]bool, 0, len(items))
		for _, s := range items {
			b, err := strconv.ParseBool(s)
			if err != nil {
				out := make([]any, len(items))
				for j, raw := range items {
					out[j] = coerceEnumTypedValue(raw, "boolean")
				}
				return out
			}
			bools = append(bools, b)
		}
		return bools

	case "string":
		return items

	default:
		if hasNonStringRawEnum(fs.itemsEnumRaw) {
			out := make([]any, len(indices))
			for i, optIdx := range indices {
				if optIdx >= 0 && optIdx < len(fs.itemsEnumRaw) {
					out[i] = coerceSingleRawValue(fs.itemsEnumRaw[optIdx])
				} else {
					out[i] = items[i]
				}
			}
			return out
		}
		return items
	}
}

func coerceMultiEnumRawOverrideSlice(elems []any, fs FormFieldSchema) any {
	indices := make([]int, 0, len(elems))
	allMatched := true
	for _, elem := range elems {
		idx := matchMultiEnumRawElement(fs, elem)
		if idx < 0 {
			allMatched = false
			break
		}
		indices = append(indices, idx)
	}
	if allMatched {
		return coerceMultiEnumIndexedSlice(indices, fs)
	}
	if fs.ItemsType == "string" || (fs.ItemsType == "" && !hasNonStringRawEnum(fs.itemsEnumRaw)) {
		strs := make([]string, len(elems))
		for i, elem := range elems {
			strs[i] = formatScalarDefault(elem)
		}
		return strs
	}
	out := make([]any, len(elems))
	for i, elem := range elems {
		out[i] = coerceSingleRawValue(elem)
	}
	return out
}

func indexOfString(haystack []string, needle string) int {
	for i, s := range haystack {
		if s == needle {
			return i
		}
	}
	return -1
}
