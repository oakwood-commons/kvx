package ui

import (
	"strings"

	"github.com/oakwood-commons/kvx/internal/formatter"
)

// DisplaySchema controls how the interactive TUI renders arrays of objects.
// When present, arrays matching the schema render as a scrollable card list
// (title + subtitle + badges) instead of the default KEY/VALUE table, and
// drilling into an item shows a sectioned detail view.
type DisplaySchema struct {
	// Version identifies the schema format. Use "v1".
	Version string `json:"displaySchema,omitempty"`

	// Icon is an optional emoji/symbol shown before the collection title.
	Icon string `json:"icon,omitempty"`

	// CollectionTitle is an optional heading shown above the list view
	// (e.g., "Providers", "Services").
	CollectionTitle string `json:"collectionTitle,omitempty"`

	// GroupBy names the item property used to partition rows into labeled sections
	// in table, list, auto, and interactive card-list views.
	GroupBy string `json:"groupBy,omitempty" yaml:"groupBy,omitempty"`

	// SummaryFooter is an optional one-line summary rendered below human output
	// formats (auto, table, list, card) and in the TUI status/footer area.
	SummaryFooter string `json:"summaryFooter,omitempty" yaml:"summaryFooter,omitempty"`

	// List configures how an array of objects is rendered as a card list.
	// When nil, the default KEY/VALUE table is used.
	List *ListDisplayConfig `json:"list,omitempty"`

	// Detail configures how a single object is rendered when drilling in
	// from the list view. When nil, the default KEY/VALUE table is used.
	Detail *DetailDisplayConfig `json:"detail,omitempty"`

	// Status configures a waiting/status screen view for async workflows
	// (e.g., device-code authentication, deployment progress). When set,
	// the data is rendered as a styled status panel with configurable
	// actions, an optional spinner, and timeout-based auto-close.
	Status *StatusDisplayConfig `json:"status,omitempty"`

	// Diff configures an interactive side-by-side Before | After comparison
	// view for normalized diff reports or arrays of diff entries.
	Diff *DiffDisplayConfig `json:"diff,omitempty"`

	// Graph configures a phased terminal DAG view for workflow action plans
	// or dependency graphs (x-kvx-graph).
	Graph *GraphDisplayConfig `json:"graph,omitempty"`

	// Plan configures a phased dry-run / WhatIf execution plan view (x-kvx-plan).
	Plan *PlanDisplayConfig `json:"plan,omitempty"`

	// Form configures a schema-driven interactive form and CLI command builder.
	Form *FormDisplayConfig `json:"form,omitempty"`

	// ColumnHints carries optional per-property display and semantic format
	// hints extracted from the accompanying JSON Schema properties.
	ColumnHints map[string]formatter.ColumnHint `json:"-"`
}

// ListDisplayConfig controls the card-list rendering for arrays of objects.
type ListDisplayConfig struct {
	// TitleField is the object key whose value is shown as the card title (bold).
	// Required for list view activation.
	TitleField string `json:"titleField"`

	// SubtitleField is the object key whose value is shown below the title (dimmed, truncated).
	SubtitleField string `json:"subtitleField,omitempty"`

	// SubtitleMaxLines limits how many lines the subtitle occupies (default: 1).
	SubtitleMaxLines int `json:"subtitleMaxLines,omitempty"`

	// BadgeFields lists object keys whose values are rendered as inline pills/tags
	// next to or below the title. Array values are expanded into individual badges.
	BadgeFields []string `json:"badgeFields,omitempty"`

	// SecondaryFields lists object keys shown as small metadata below the subtitle.
	SecondaryFields []string `json:"secondaryFields,omitempty"`

	// GroupBy names the item property used to group cards or rows under section headers.
	GroupBy string `json:"groupBy,omitempty" yaml:"groupBy,omitempty"`

	// ArrayStyle overrides the global --array-style for this list.
	// Valid values: "index", "numbered", "bullet", "none".
	ArrayStyle string `json:"arrayStyle,omitempty"`

	// SplitPreview controls responsive master-detail split-pane activation for this list.
	// Valid values: "auto" (activate at >= 110 cols, default), "always" (activate at >= 90 cols), "off".
	SplitPreview string `json:"splitPreview,omitempty"`

	// SplitRatio sets the fraction of width allocated to the left list pane (0.2..0.8, default: 0.4).
	SplitRatio float64 `json:"splitRatio,omitempty"`

	// Form configures an optional per-item schema-driven form action in list view.
	Form *FormDisplayConfig `json:"form,omitempty"`
}

// SplitPreview mode constants for ListDisplayConfig, GraphDisplayConfig, PlanDisplayConfig, and UI configuration.
const (
	SplitPreviewAuto   = "auto"
	SplitPreviewAlways = "always"
	SplitPreviewOff    = "off"
)

// DetailDisplayConfig controls how a single object is rendered in detail view.
type DetailDisplayConfig struct {
	// TitleField is the object key whose value is shown as the detail header.
	TitleField string `json:"titleField"`

	// Sections defines ordered groups of fields with specific layouts.
	// Fields not mentioned in any section are collected into a trailing
	// "Other" section using the default table layout.
	Sections []DetailSection `json:"sections,omitempty"`

	// HiddenFields lists object keys that are excluded from the detail view entirely.
	HiddenFields []string `json:"hiddenFields,omitempty"`

	// Form configures an optional schema-driven form action in detail view.
	Form *FormDisplayConfig `json:"form,omitempty"`
}

// DetailSection defines a group of fields rendered together with a specific layout.
type DetailSection struct {
	// Title is an optional heading shown above this section.
	Title string `json:"title,omitempty"`

	// Fields lists the object keys included in this section.
	Fields []string `json:"fields"`

	// Layout controls how the fields are rendered:
	//   - "inline"    — key: value pairs on a single line (e.g., "v1.0.0 · data")
	//   - "paragraph" — full-width wrapped text block (with styled `inline_code`)
	//   - "tags"      — colored pill badges (for arrays of strings)
	//   - "code"      — wrapped code/command block (with styled # comments and $ commands)
	//   - "schema"    — recursive property-tree reference (JSON Schema or normalized field descriptors)
	//   - "table"     — standard KEY/VALUE table rows (default)
	Layout string `json:"layout,omitempty"`

	// ColumnOrder specifies the preferred column order when a field contains
	// []map[string]any data rendered as an inline table. Fields not listed
	// are appended in alphabetical order after the specified ones.
	ColumnOrder []string `json:"columnOrder,omitempty"`
}

// Layout constants for DetailSection.
const (
	DisplayLayoutInline    = "inline"
	DisplayLayoutParagraph = "paragraph"
	DisplayLayoutTags      = "tags"
	DisplayLayoutTable     = "table"
	DisplayLayoutCode      = "code"
	DisplayLayoutSchema    = "schema"
)

// ListPanelMode constants control the behaviour of the search panel in list view.
const (
	ListPanelModeSearch = "search" // Deep search across all fields, committed on Enter
	ListPanelModeFilter = "filter" // Real-time title+subtitle filter
)

// StatusDisplayConfig controls how data is rendered as an interactive status/waiting screen.
type StatusDisplayConfig struct {
	// TitleField is the data field whose value is displayed as the heading.
	TitleField string `json:"titleField"`

	// MessageField is the data field containing informational messages.
	// The value can be a single string or an array of strings.
	MessageField string `json:"messageField,omitempty"`

	// WaitMessage is the text shown next to the spinner while waiting
	// (e.g., "Waiting for authentication...").
	WaitMessage string `json:"waitMessage,omitempty"`

	// SuccessMessage is shown when the operation completes successfully.
	SuccessMessage string `json:"successMessage,omitempty"`

	// Timeout is a duration string (e.g., "30s", "2m") after which the
	// screen transitions to success and auto-exits. Ignored when a
	// programmatic Done channel is provided via Config.Done.
	Timeout string `json:"timeout,omitempty"`

	// DisplayFields lists data fields to show as labeled values on the status screen
	// (e.g., a device code or URL the user needs to copy/visit).
	DisplayFields []StatusFieldDisplay `json:"displayFields,omitempty"`

	// Actions defines interactive hotkey actions available on the status screen.
	Actions []StatusActionConfig `json:"actions,omitempty"`

	// Input configures an optional auto-focused inline text input shown while waiting.
	Input *StatusInputConfig `json:"input,omitempty"`

	// DoneBehavior controls what happens after the operation completes.
	// Valid values: "exit-after-delay" (default), "wait-for-key".
	DoneBehavior string `json:"doneBehavior,omitempty"`

	// DoneDelay is the delay before auto-exit after completion (default: "2s").
	// Only used when DoneBehavior is "exit-after-delay" or empty.
	DoneDelay string `json:"doneDelay,omitempty"`
}

// StatusInputConfig configures an auto-focused inline text input rendered on
// the status screen while waiting for async completion.
type StatusInputConfig struct {
	// Label is optional helper text rendered directly above the input prompt.
	Label string `json:"label,omitempty"`

	// Placeholder is shown inside the input when empty.
	Placeholder string `json:"placeholder,omitempty"`

	// Prompt is the prefix shown before the text input (default: "❯ ").
	Prompt string `json:"prompt,omitempty"`

	// Masked echoes bullet characters, displays a "(N chars)" counter when
	// non-empty, and suppresses keystroke debug logging while active.
	Masked bool `json:"masked,omitempty"`

	// MaxLength bounds accepted input length in runes (default: 8192 when 0).
	MaxLength int `json:"maxLength,omitempty"`
}

// StatusInputSubmitFunc validates and processes text submitted from
// StatusDisplayConfig.Input. Returning a non-nil error clears the input buffer,
// keeps focus, and displays the error as a warning flash for inline retry.
// Returning nil marks the input submitted while awaiting completion.
type StatusInputSubmitFunc func(value string) error

// StatusFieldDisplay defines a data field to display as a labeled value on the status screen.
type StatusFieldDisplay struct {
	// Label is the display label (e.g., "URL", "Code").
	Label string `json:"label"`

	// Field is the data field name whose value is shown.
	Field string `json:"field"`
}

// StatusActionConfig defines an interactive action on the status screen.
type StatusActionConfig struct {
	// Label is the display text shown in the action bar (e.g., "Copy code").
	Label string `json:"label"`

	// Type is the built-in action handler. Supported types:
	//   - "copy-value" — copies the value of Field to the system clipboard
	//   - "open-url"   — opens the value of Field in the default browser
	Type string `json:"type"`

	// Field is the data field whose value is acted upon.
	Field string `json:"field"`

	// Keys defines the hotkey per keybinding mode (vim, emacs, function).
	Keys StatusKeyBindings `json:"keys"`
}

// StatusKeyBindings defines per-mode key bindings for a status action.
type StatusKeyBindings struct {
	Vim      string `json:"vim,omitempty"`
	Emacs    string `json:"emacs,omitempty"`
	Function string `json:"function,omitempty"`
}

// StatusResult carries the outcome of an async operation for the status screen.
// Library consumers send this on the Config.Done channel when the operation finishes.
type StatusResult struct {
	// Err is non-nil if the operation failed.
	Err error
	// Message is an optional human-readable result message.
	Message string
}

// DoneBehavior constants for StatusDisplayConfig.
const (
	DoneBehaviorExitAfterDelay = "exit-after-delay"
	DoneBehaviorWaitForKey     = "wait-for-key"
)

// DiffDisplayConfig controls how a diff report or array of diff entries is
// rendered as an interactive side-by-side comparison screen.
type DiffDisplayConfig struct {
	// Title is an optional heading shown in the top panel border.
	Title string `json:"title,omitempty"`

	// EntriesField is the object key containing the diff entries array when the
	// root node is a report map (default: "entries").
	EntriesField string `json:"entriesField,omitempty"`

	// PathField is the entry key holding the changed path (default: "path").
	PathField string `json:"pathField,omitempty"`

	// KindField is the entry key holding the change kind (default: "kind").
	KindField string `json:"kindField,omitempty"`

	// BeforeField is the entry key holding the previous value (default: "before").
	BeforeField string `json:"beforeField,omitempty"`

	// AfterField is the entry key holding the updated value (default: "after").
	AfterField string `json:"afterField,omitempty"`

	// GroupField is the entry key holding the optional group name (default: "group").
	GroupField string `json:"groupField,omitempty"`

	// DetailField is the entry key holding optional detail text (default: "detail").
	DetailField string `json:"detailField,omitempty"`

	// SplitWidthThreshold sets the minimum terminal width for side-by-side
	// Before | After panes; narrower widths stack Before above After (default: 90).
	SplitWidthThreshold int `json:"splitWidthThreshold,omitempty"`
}

// GraphDisplayConfig controls phased terminal DAG extraction and rendering (x-kvx-graph).
type GraphDisplayConfig = formatter.GraphDisplayConfig

// PlanDisplayConfig controls phased execution plan extraction and rendering (x-kvx-plan).
type PlanDisplayConfig = formatter.PlanDisplayConfig

// ShellDialect selects the target shell syntax used to quote CLI command previews
// and returned FormResult.Command strings.
type ShellDialect string

// Shell quoting dialect constants for FormDisplayConfig, Config, DetectShellDialect, and ShellQuote.
const (
	ShellDialectAuto       ShellDialect = "auto"
	ShellDialectPOSIX      ShellDialect = "posix"
	ShellDialectPowerShell ShellDialect = "powershell"
)

// Argument style constants for FormDisplayConfig.
const (
	FormArgStylePositionalKV = "positional-kv"
	FormArgStyleFlags        = "flags"
	FormArgStyleJSON         = "json"
)

// FormDisplayConfig controls how JSON Schema properties are rendered as an
// interactive form and live CLI command builder (x-kvx-form).
type FormDisplayConfig struct {
	// Title is an optional heading shown in the top panel border.
	Title string `json:"title,omitempty" yaml:"title,omitempty"`

	// Description is optional introductory text shown above the form fields.
	Description string `json:"description,omitempty" yaml:"description,omitempty"`

	// Target identifies the command, solution, or operation being configured.
	Target string `json:"target,omitempty" yaml:"target,omitempty"`

	// CommandPrefix is prepended to assembled arguments in the live command preview
	// and returned FormResult.Command (for example, "my-cli deploy app").
	CommandPrefix string `json:"commandPrefix,omitempty" yaml:"commandPrefix,omitempty"`

	// ArgStyle selects how form values are formatted into CLI arguments:
	// "positional-kv" (key=value), "flags" (--key value / --bool-flag, default), or "json".
	ArgStyle string `json:"argStyle,omitempty" yaml:"argStyle,omitempty"`

	// ShellDialect selects the shell quoting dialect for assembled CLI commands:
	// "auto" (detect from environment/OS, default), "posix" (Bash/Zsh/sh), or
	// "powershell" (PowerShell 7.3+ with Standard $PSNativeCommandArgumentPassing;
	// Windows PowerShell 5.1 and Legacy native-argument mode strip embedded double
	// quotes on native executables).
	ShellDialect ShellDialect `json:"shellDialect,omitempty" yaml:"shellDialect,omitempty"`

	// FieldOrder specifies explicit field ordering; remaining fields fall back to
	// required fields first, then alphabetical order.
	FieldOrder []string `json:"fieldOrder,omitempty" yaml:"fieldOrder,omitempty"`

	// OmitDefaults controls whether values matching schema defaults (or empty unset
	// optional fields) are omitted from the assembled command. Defaults to true when nil.
	OmitDefaults *bool `json:"omitDefaults,omitempty" yaml:"omitDefaults,omitempty"`

	// SchemaField names an item property holding a nested JSON Schema object or JSON
	// string when x-kvx-form is attached to x-kvx-list or x-kvx-detail items.
	SchemaField string `json:"schemaField,omitempty" yaml:"schemaField,omitempty"`

	// ValuesField names an item property holding initial map[string]any values when
	// opening an item form from x-kvx-list or x-kvx-detail.
	ValuesField string `json:"valuesField,omitempty" yaml:"valuesField,omitempty"`

	// ActionLabel customizes the footer hint label when attached to list/detail views.
	ActionLabel string `json:"actionLabel,omitempty" yaml:"actionLabel,omitempty"`

	// Keys defines optional per-mode hotkeys to open the form from list/detail views.
	Keys StatusKeyBindings `json:"keys,omitempty" yaml:"keys,omitempty"`

	// Fields holds the ordered typed field definitions extracted from JSON Schema
	// properties and required arrays (or supplied programmatically in Go).
	Fields []FormFieldSchema `json:"fields,omitempty" yaml:"fields,omitempty"`

	commandPrefixTemplate string `json:"-" yaml:"-"`
}

// EffectiveOmitDefaults reports whether default values should be omitted from
// the assembled command string (defaults to true when OmitDefaults is nil).
func (fc *FormDisplayConfig) EffectiveOmitDefaults() bool {
	if fc == nil || fc.OmitDefaults == nil {
		return true
	}
	return *fc.OmitDefaults
}

// EffectiveArgStyle returns the normalized argument formatting style, defaulting
// to FormArgStyleFlags when ArgStyle is empty.
func (fc *FormDisplayConfig) EffectiveArgStyle() string {
	if fc == nil || fc.ArgStyle == "" {
		return FormArgStyleFlags
	}
	return fc.ArgStyle
}

// EffectiveShellDialect returns the configured ShellDialect, defaulting to
// ShellDialectAuto when fc is nil or ShellDialect is empty.
func (fc *FormDisplayConfig) EffectiveShellDialect() ShellDialect {
	if fc == nil || fc.ShellDialect == "" {
		return ShellDialectAuto
	}
	return fc.ShellDialect
}

// FormFieldSchema describes a single input field extracted from JSON Schema
// properties and required constraints.
type FormFieldSchema struct {
	Name        string   `json:"name" yaml:"name"`
	Type        string   `json:"type,omitempty" yaml:"type,omitempty"`
	Title       string   `json:"title,omitempty" yaml:"title,omitempty"`
	Description string   `json:"description,omitempty" yaml:"description,omitempty"`
	Default     any      `json:"default,omitempty" yaml:"default,omitempty"`
	Required    bool     `json:"required,omitempty" yaml:"required,omitempty"`
	Enum        []string `json:"enum,omitempty" yaml:"enum,omitempty"`
	Format      string   `json:"format,omitempty" yaml:"format,omitempty"`
	WriteOnly   bool     `json:"writeOnly,omitempty" yaml:"writeOnly,omitempty"`
	Minimum     *float64 `json:"minimum,omitempty" yaml:"minimum,omitempty"`
	Maximum     *float64 `json:"maximum,omitempty" yaml:"maximum,omitempty"`
	MinLength   *int     `json:"minLength,omitempty" yaml:"minLength,omitempty"`
	MaxLength   *int     `json:"maxLength,omitempty" yaml:"maxLength,omitempty"`
	Pattern     string   `json:"pattern,omitempty" yaml:"pattern,omitempty"`
	MinItems    *int     `json:"minItems,omitempty" yaml:"minItems,omitempty"`
	MaxItems    *int     `json:"maxItems,omitempty" yaml:"maxItems,omitempty"`
	UniqueItems bool     `json:"uniqueItems,omitempty" yaml:"uniqueItems,omitempty"`
	ItemsType   string   `json:"itemsType,omitempty" yaml:"itemsType,omitempty"`
	ItemsEnum   []string `json:"itemsEnum,omitempty" yaml:"itemsEnum,omitempty"`

	minRaw       string `json:"-" yaml:"-"`
	maxRaw       string `json:"-" yaml:"-"`
	itemsEnumRaw []any  `json:"-" yaml:"-"`
}

// IsSecret reports whether the field represents sensitive input whose value must
// be masked on screen, in snapshots, in debug logs, and in preview commands.
func (f FormFieldSchema) IsSecret() bool {
	return f.WriteOnly || f.Format == "password"
}

// FormResult carries the outcome of an interactive form session.
type FormResult struct {
	Submitted bool           `json:"submitted" yaml:"submitted"`
	Target    string         `json:"target,omitempty" yaml:"target,omitempty"`
	Values    map[string]any `json:"values,omitempty" yaml:"values,omitempty"`
	Command   string         `json:"command,omitempty" yaml:"command,omitempty"`
}

// FormSubmitFunc validates and processes a submitted FormResult.
// Returning a non-nil error keeps the form open and displays the error as a warning flash.
type FormSubmitFunc func(result FormResult) error

// FormPreviewFunc generates structured preview or dry-run data from current form
// values. Note that values contains raw unmasked inputs (including writeOnly and
// password fields) for dry-run evaluation; redact secrets via RedactFormSecrets
// before returning maps intended for screen display.
type FormPreviewFunc func(values map[string]any) (any, error)

// IsStandaloneFormSchema reports whether ds activates a top-level root form view
// rather than a list, graph, or status screen.
func IsStandaloneFormSchema(ds *DisplaySchema) bool {
	if ds == nil || ds.Form == nil || ds.List != nil || ds.Graph != nil || ds.Plan != nil {
		return false
	}
	if ds.Status != nil && ds.Status.TitleField != "" {
		return false
	}
	return true
}

// RedactFormSecrets returns a shallow copy of values with any secret fields in fc
// replaced by MaskedSecretPlaceholder so preview payloads never expose secrets.
func RedactFormSecrets(fc *FormDisplayConfig, values map[string]any) map[string]any {
	if values == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(values))
	for k, v := range values {
		out[k] = v
	}
	if fc == nil {
		return out
	}
	for _, f := range fc.Fields {
		if f.IsSecret() {
			if _, exists := out[f.Name]; exists {
				out[f.Name] = MaskedSecretPlaceholder
			}
		}
	}
	return out
}

// EffectiveGroupBy returns the trimmed group-by field name configured on ds
// (preferring top-level GroupBy, falling back to List.GroupBy).
func (ds *DisplaySchema) EffectiveGroupBy() string {
	if ds == nil {
		return ""
	}
	if g := strings.TrimSpace(ds.GroupBy); g != "" {
		return g
	}
	if ds.List != nil {
		return strings.TrimSpace(ds.List.GroupBy)
	}
	return ""
}

// HasCustomView reports whether ds defines an interactive schema view (list,
// detail, status, diff, graph, plan, or form) rather than only non-view metadata
// such as GroupBy or SummaryFooter.
func (ds *DisplaySchema) HasCustomView() bool {
	if ds == nil {
		return false
	}
	return ds.List != nil || ds.Detail != nil || ds.Status != nil || ds.Diff != nil || ds.Graph != nil || ds.Plan != nil || ds.Form != nil
}

// MergeDisplaySchemaColumnHints returns a shallow copy of ds with explicit
// column hints merged over ds.ColumnHints. Returns nil when ds is nil.
func MergeDisplaySchemaColumnHints(ds *DisplaySchema, explicit map[string]formatter.ColumnHint) *DisplaySchema {
	if ds == nil {
		return nil
	}
	dsCopy := *ds
	dsCopy.ColumnHints = formatter.MergeColumnHints(ds.ColumnHints, explicit)
	return &dsCopy
}
