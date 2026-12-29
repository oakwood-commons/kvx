package tui

import (
	"strings"

	"github.com/oakwood-commons/kvx/internal/ui"
)

// StatusInputSubmitFunc validates and processes text submitted from StatusDisplayConfig.Input.
// Returning a non-nil error clears the input buffer, keeps focus, and displays the error
// as a warning flash for inline retry. Returning nil marks the input submitted while
// awaiting completion.
type StatusInputSubmitFunc = ui.StatusInputSubmitFunc

// FormSubmitFunc handles validated submission of an interactive x-kvx-form.
// Returning a non-nil error keeps the form open and displays the error as a warning flash.
type FormSubmitFunc = ui.FormSubmitFunc

// FormPreviewFunc generates structured dry-run or preview data from current x-kvx-form values.
type FormPreviewFunc = ui.FormPreviewFunc

// PerformanceConfig configures interactive TUI filtering, search, and scrolling limits.
type PerformanceConfig = ui.PerformanceConfig

// FunctionExampleValue describes a CEL function and usage examples for help and palette views.
type FunctionExampleValue = ui.FunctionExampleValue

// Config holds host-provided settings for running the TUI.
type Config struct {
	AppName            string
	Width              int
	Height             int
	NoColor            bool
	NoTTYGuard         bool // Bypass the non-interactive terminal guard in Run and RunForm
	HideFooter         bool // Hide the footer bar (for non-interactive display)
	DebugEnabled       bool
	DebugSink          func(string)
	Theme              ui.Theme
	ThemeName          string // Alternative to Theme: set a built-in theme by name (dark, warm, cool)
	ExpressionProvider ExpressionProvider
	Menu               *ui.MenuConfig
	InfoPopup          *ui.InfoPopupConfig
	AllowEditInput     *bool
	AllowFilter        *bool
	AllowSuggestions   *bool
	AllowIntellisense  *bool
	InitialExpr        string
	StartKeys          []string
	HelpAboutTitle     string
	HelpAboutLines     []string
	// UI text customization
	KeyHeader                  string                          // Table header for key column (default: "KEY")
	ValueHeader                string                          // Table header for value column (default: "VALUE")
	InputPromptUnfocused       string                          // Input prompt when unfocused (default: "$ ")
	InputPromptFocused         string                          // Input prompt when focused (default: "❯ ")
	InputPlaceholder           string                          // Input placeholder text
	ExprModeEntryHelp          string                          // Help text shown when entering expression mode (default: "Tab: complete | Type: show help | Enter: evaluate")
	FunctionHelpOverrides      map[string]string               // Custom help text for specific functions (e.g., {"filter": "Custom help for filter"})
	FunctionExamples           map[string]FunctionExampleValue // Optional CEL function examples shown in help and palette
	HelpNavigationDescriptions map[string]string               // Custom help navigation descriptions (keys: "navigate_up_down", "navigate_back_forward", "go_to_key", "cycle_suggestions", "keys_cel_functions", "array_indices", "quit")
	AllowDecode                *bool                           // Whether Enter/Right can decode serialized scalars (default: true)
	AutoDecode                 string                          // Auto-decode mode: "" (manual only), "lazy" (on navigate), "eager" (at load)
	KeyColWidth                int                             // Optional configured/capped KEY column width (<=0 uses default)
	Performance                *PerformanceConfig              // Optional performance tuning (debounce, search result limit, virtual scrolling)
	DisplaySchema              *DisplaySchema                  // Optional display schema for rich TUI rendering (list/detail/status/diff/graph/form views)
	SummaryFooter              string                          // Optional summary line shown in the TUI status/footer area (overrides DisplaySchema.SummaryFooter)
	ColumnHints                map[string]ColumnHint           // Optional per-property display and semantic format hints
	KeyMode                    string                          // Keybinding mode: "vim" (default), "emacs", or "function"
	SplitPreview               string                          // Master-detail split preview mode: "auto" (default), "always", or "off"
	SplitRatio                 float64                         // Left pane width fraction for split preview (0.2..0.8, default: 0.4)
	Done                       <-chan StatusResult             // Optional channel for async completion in status view mode
	Updates                    <-chan any                      // Optional channel for streaming live root data snapshots
	OnStatusInput              StatusInputSubmitFunc           // Optional callback invoked when text is submitted from StatusDisplayConfig.Input
	OnFormSubmit               FormSubmitFunc                  // Optional callback invoked when an x-kvx-form is submitted
	OnFormPreview              FormPreviewFunc                 // Optional callback invoked to preview/dry-run current x-kvx-form values
	ShellDialect               ShellDialect                    // Optional shell quoting dialect for x-kvx-form commands ("auto", "posix", "powershell")
	OpenURL                    func(url string) error          // Optional custom URL opener for status "open-url" actions (falls back to ui.OpenURL when nil)
}

// DefaultConfig returns a baseline TUI config with the same defaults as the CLI.
func DefaultConfig() Config {
	embedded, err := ui.EmbeddedDefaultConfig()
	menu := ui.DefaultMenuConfig()
	allowEdit := true
	allowFilter := true
	allowSuggestions := true
	allowIntel := true
	allowDecode := true
	splitPreview := SplitPreviewAuto
	if err == nil {
		if embedded.Features.AllowEditInput != nil {
			allowEdit = *embedded.Features.AllowEditInput
		}
		if embedded.Features.AllowFilter != nil {
			allowFilter = *embedded.Features.AllowFilter
		}
		if embedded.Features.AllowSuggestions != nil {
			allowSuggestions = *embedded.Features.AllowSuggestions
		}
		if embedded.Features.AllowIntellisense != nil {
			allowIntel = *embedded.Features.AllowIntellisense
		}
		if embedded.SplitPreview != nil && strings.TrimSpace(*embedded.SplitPreview) != "" {
			splitPreview = strings.TrimSpace(*embedded.SplitPreview)
		}
	}

	appName := "kvx"
	if err == nil {
		if name := strings.TrimSpace(embedded.About.Name); name != "" {
			appName = name
		}
	}

	exprHelp := "Tab: complete | Type: show help | Enter: evaluate"
	if err == nil && strings.TrimSpace(embedded.Help.ExprModeEntry) != "" {
		exprHelp = strings.TrimSpace(embedded.Help.ExprModeEntry)
	}

	return Config{
		AppName:              appName,
		Theme:                ui.DefaultTheme(),
		Menu:                 &menu,
		AllowEditInput:       &allowEdit,
		AllowFilter:          &allowFilter,
		AllowDecode:          &allowDecode,
		AllowSuggestions:     &allowSuggestions,
		AllowIntellisense:    &allowIntel,
		SplitPreview:         splitPreview,
		KeyHeader:            "KEY",
		ValueHeader:          "VALUE",
		InputPromptUnfocused: "$ ",
		InputPromptFocused:   "❯ ",
		InputPlaceholder:     "Enter path (e.g. items[0] or items.filter(x, x.available))",
		ExprModeEntryHelp:    exprHelp,
	}
}

// Apply applies the config to the UI globals.
// (Model-scoped fields like AllowEditInput are applied in Run.)
func (c Config) Apply() {
	// ThemeName takes precedence over Theme if both are set
	if c.ThemeName != "" {
		if err := ui.SetThemeByName(c.ThemeName); err != nil {
			// If theme name is invalid, fall back to default theme
			// This allows the TUI to start even with an invalid theme name
			darkTheme, _ := ui.GetTheme("dark")
			ui.SetTheme(darkTheme)
		}
	} else if c.Theme != (ui.Theme{}) {
		ui.SetTheme(c.Theme)
	}
	if c.ExpressionProvider != nil {
		ui.SetExpressionProvider(c.ExpressionProvider)
	}
	if c.Menu != nil {
		ui.SetMenuConfig(*c.Menu)
	}
}
