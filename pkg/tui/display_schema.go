package tui

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"

	"github.com/oakwood-commons/kvx/internal/ui"
)

// DisplaySchema controls how the interactive TUI renders arrays of objects.
// When present, arrays matching the schema render as a scrollable card list
// (title + subtitle + badges) instead of the default KEY/VALUE table, and
// drilling into an item shows a sectioned detail view.
//
// A DisplaySchema can be:
//   - constructed programmatically in Go code
//   - parsed from a standalone JSON document via [ParseDisplaySchema]
//   - extracted from JSON Schema vendor extensions (x-kvx-*) via [ParseSchemaWithDisplay]
type DisplaySchema = ui.DisplaySchema

// ListDisplayConfig controls the card-list rendering for arrays of objects.
type ListDisplayConfig = ui.ListDisplayConfig

// DetailDisplayConfig controls how a single object is rendered in detail view.
type DetailDisplayConfig = ui.DetailDisplayConfig

// DetailSection defines a group of fields rendered together with a specific layout.
type DetailSection = ui.DetailSection

// StatusDisplayConfig controls how data is rendered as an interactive status/waiting screen.
type StatusDisplayConfig = ui.StatusDisplayConfig

// StatusFieldDisplay defines a data field to display as a labeled value on the status screen.
type StatusFieldDisplay = ui.StatusFieldDisplay

// StatusActionConfig defines an interactive action on the status screen.
type StatusActionConfig = ui.StatusActionConfig

// StatusKeyBindings defines per-mode key bindings for a status action.
type StatusKeyBindings = ui.StatusKeyBindings

// StatusInputConfig configures an auto-focused inline text input on the status screen.
type StatusInputConfig = ui.StatusInputConfig

// StatusResult carries the outcome of an async operation for the status screen.
type StatusResult = ui.StatusResult

// DiffDisplayConfig controls how a diff report or entry array is rendered as an interactive diff screen.
type DiffDisplayConfig = ui.DiffDisplayConfig

// GraphDisplayConfig controls how a workflow DAG is rendered in phased stages (x-kvx-graph).
type GraphDisplayConfig = ui.GraphDisplayConfig

// PlanDisplayConfig controls how a dry-run / WhatIf execution plan is rendered in phased stages (x-kvx-plan).
type PlanDisplayConfig = ui.PlanDisplayConfig

// FormDisplayConfig controls how JSON Schema properties are rendered as an interactive form and command builder.
type FormDisplayConfig = ui.FormDisplayConfig

// FormFieldSchema describes a single typed field in an interactive form.
type FormFieldSchema = ui.FormFieldSchema

// FormResult carries the outcome of an interactive form session.
type FormResult = ui.FormResult

// ShellDialect selects the target shell syntax used to quote CLI command previews
// and returned FormResult.Command strings ("auto", "posix", or "powershell").
// PowerShell quoting targets PowerShell 7.3+ with Standard
// $PSNativeCommandArgumentPassing; Windows PowerShell 5.1 and Legacy
// native-argument mode strip embedded double quotes on native executables.
type ShellDialect = ui.ShellDialect

// Argument style constants for FormDisplayConfig.
const (
	FormArgStylePositionalKV = ui.FormArgStylePositionalKV
	FormArgStyleFlags        = ui.FormArgStyleFlags
	FormArgStyleJSON         = ui.FormArgStyleJSON

	// Shell dialect constants for FormDisplayConfig, Config, DetectShellDialect, and ShellQuote.
	ShellDialectAuto       = ui.ShellDialectAuto
	ShellDialectPOSIX      = ui.ShellDialectPOSIX
	ShellDialectPowerShell = ui.ShellDialectPowerShell

	// MaskedSecretPlaceholder is substituted for writeOnly and password values in
	// displayed or copied commands and redacted preview maps.
	MaskedSecretPlaceholder = ui.MaskedSecretPlaceholder
)

// DetectShellDialect inspects the current OS and shell environment variables to
// infer whether generated commands should target POSIX shells or PowerShell.
func DetectShellDialect() ShellDialect {
	return ui.DetectShellDialect()
}

// ShellQuote quotes s for safe literal interpolation in the specified shell dialect.
func ShellQuote(s string, dialect ShellDialect) string {
	return ui.ShellQuote(s, dialect)
}

// RedactFormSecrets returns a shallow copy of values with any secret fields in fc
// replaced by [MaskedSecretPlaceholder] so preview payloads do not expose raw secrets.
func RedactFormSecrets(fc *FormDisplayConfig, values map[string]any) map[string]any {
	return ui.RedactFormSecrets(fc, values)
}

// DoneBehavior constants for StatusDisplayConfig.
const (
	DoneBehaviorExitAfterDelay = ui.DoneBehaviorExitAfterDelay
	DoneBehaviorWaitForKey     = ui.DoneBehaviorWaitForKey
)

// SplitPreview mode constants for ListDisplayConfig, GraphDisplayConfig, PlanDisplayConfig, and Config.
const (
	SplitPreviewAuto   = ui.SplitPreviewAuto
	SplitPreviewAlways = ui.SplitPreviewAlways
	SplitPreviewOff    = ui.SplitPreviewOff
)

// Layout constants for DetailSection.
const (
	DisplaySchemaLayoutInline    = ui.DisplayLayoutInline
	DisplaySchemaLayoutParagraph = ui.DisplayLayoutParagraph
	DisplaySchemaLayoutTags      = ui.DisplayLayoutTags
	DisplaySchemaLayoutTable     = ui.DisplayLayoutTable
	DisplaySchemaLayoutCode      = ui.DisplayLayoutCode
	DisplaySchemaLayoutSchema    = ui.DisplayLayoutSchema

	DisplayLayoutInline    = ui.DisplayLayoutInline
	DisplayLayoutParagraph = ui.DisplayLayoutParagraph
	DisplayLayoutTags      = ui.DisplayLayoutTags
	DisplayLayoutTable     = ui.DisplayLayoutTable
	DisplayLayoutCode      = ui.DisplayLayoutCode
	DisplayLayoutSchema    = ui.DisplayLayoutSchema
)

// ParseDisplaySchema parses a standalone display schema JSON document.
// The document is identified by the presence of a "displaySchema" key.
//
// Example:
//
//	{
//	  "displaySchema": "v1",
//	  "icon": "📦",
//	  "collectionTitle": "Providers",
//	  "list": {
//	    "titleField": "name",
//	    "subtitleField": "description"
//	  }
//	}
func ParseDisplaySchema(data []byte) (*DisplaySchema, error) {
	// Quick check: is this a display schema doc?
	var probe map[string]any
	if err := ui.UnmarshalJSONWithNumbers(data, &probe); err != nil {
		return nil, fmt.Errorf("invalid display schema JSON: %w", err)
	}
	if _, ok := probe["displaySchema"]; !ok {
		return nil, fmt.Errorf("missing \"displaySchema\" key: not a display schema document")
	}

	var ds DisplaySchema
	if err := ui.UnmarshalJSONWithNumbers(data, &ds); err != nil {
		return nil, fmt.Errorf("invalid display schema: %w", err)
	}

	if v, exists := probe["x-kvx-groupBy"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("display schema: x-kvx-groupBy must be a string, got %T", v)
		}
		ds.GroupBy = s
	}
	if v, exists := probe["x-kvx-summaryFooter"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("display schema: x-kvx-summaryFooter must be a string, got %T", v)
		}
		ds.SummaryFooter = s
	}

	if listRaw, ok := probe["list"].(map[string]any); ok {
		if v, exists := listRaw["x-kvx-groupBy"]; exists && v != nil {
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("display schema: list.x-kvx-groupBy must be a string, got %T", v)
			}
			if ds.List != nil && ds.List.GroupBy == "" {
				ds.List.GroupBy = s
			}
		}
		if v, exists := listRaw["splitRatio"]; exists && v != nil {
			f, ok := toFloat64(v)
			if !ok {
				return nil, fmt.Errorf("display schema: list.splitRatio must be a finite number, got %T", v)
			}
			if f < 0.2 || f > 0.8 {
				return nil, fmt.Errorf("display schema: list.splitRatio must be between 0.2 and 0.8 (got %v)", f)
			}
		}
		if formVal, exists := firstPresentKey(listRaw, "x-kvx-form", "form"); exists && formVal != nil {
			formMap, ok := formVal.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("display schema: list.form must be an object")
			}
			fc, err := ui.ParseFormExtension(formMap)
			if err != nil {
				return nil, err
			}
			if ds.List != nil {
				ds.List.Form = fc
			}
		}
	}
	if detailRaw, ok := probe["detail"].(map[string]any); ok {
		if formVal, exists := firstPresentKey(detailRaw, "x-kvx-form", "form"); exists && formVal != nil {
			formMap, ok := formVal.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("display schema: detail.form must be an object")
			}
			fc, err := ui.ParseFormExtension(formMap)
			if err != nil {
				return nil, err
			}
			if ds.Detail != nil {
				ds.Detail.Form = fc
			}
		}
	}

	// Parse x-kvx-status from the raw map (not in the base struct JSON tags)
	if statusRaw, ok := probe["x-kvx-status"]; ok {
		statusMap, ok := statusRaw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("display schema: x-kvx-status must be an object")
		}
		sc, err := parseStatusExtension(statusMap)
		if err != nil {
			return nil, err
		}
		ds.Status = sc
	}

	// Parse x-kvx-diff from the raw map when specified via vendor extension key
	if diffRaw, ok := probe["x-kvx-diff"]; ok && diffRaw != nil {
		diffMap, ok := diffRaw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("display schema: x-kvx-diff must be an object")
		}
		dc, err := parseDiffExtension(diffMap)
		if err != nil {
			return nil, err
		}
		ds.Diff = dc
	}

	if graphRaw, ok := probe["graph"].(map[string]any); ok {
		if v, exists := graphRaw["splitRatio"]; exists && v != nil {
			f, ok := toFloat64(v)
			if !ok {
				return nil, fmt.Errorf("display schema: graph.splitRatio must be a finite number, got %T", v)
			}
			if f < 0.2 || f > 0.8 {
				return nil, fmt.Errorf("display schema: graph.splitRatio must be between 0.2 and 0.8 (got %v)", f)
			}
		}
	}
	if graphRaw, ok := probe["x-kvx-graph"]; ok && graphRaw != nil {
		graphMap, ok := graphRaw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("display schema: x-kvx-graph must be an object")
		}
		gc, err := parseGraphExtension(graphMap)
		if err != nil {
			return nil, err
		}
		ds.Graph = gc
	}

	if planRaw, ok := probe["plan"].(map[string]any); ok {
		if v, exists := planRaw["splitRatio"]; exists && v != nil {
			f, ok := toFloat64(v)
			if !ok {
				return nil, fmt.Errorf("display schema: plan.splitRatio must be a finite number, got %T", v)
			}
			if f < 0.2 || f > 0.8 {
				return nil, fmt.Errorf("display schema: plan.splitRatio must be between 0.2 and 0.8 (got %v)", f)
			}
		}
		if v, exists := planRaw["maxInputLines"]; exists && v != nil {
			n, ok := toInt(v)
			if !ok {
				return nil, fmt.Errorf("display schema: plan.maxInputLines must be an integer, got %T", v)
			}
			ds.Plan.MaxInputLines = n
		}
	}
	if planRaw, ok := probe["x-kvx-plan"]; ok && planRaw != nil {
		planMap, ok := planRaw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("display schema: x-kvx-plan must be an object")
		}
		pc, err := parsePlanExtension(planMap)
		if err != nil {
			return nil, err
		}
		ds.Plan = pc
	}

	// Parse form / x-kvx-form strictly and extract properties if present.
	if formVal, ok := probe["form"]; ok && formVal != nil {
		formMap, ok := formVal.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("display schema: form must be an object")
		}
		fc, err := ui.ParseFormExtension(formMap)
		if err != nil {
			return nil, err
		}
		ds.Form = fc
	}
	if formVal, ok := probe["x-kvx-form"]; ok && formVal != nil {
		formMap, ok := formVal.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("display schema: x-kvx-form must be an object")
		}
		fc, err := ui.ParseFormExtension(formMap)
		if err != nil {
			return nil, err
		}
		ds.Form = fc
	}
	var graphNodeSub map[string]any
	if ds.Plan != nil {
		graphNodeSub = findPlanActionSubschema(probe, ds.Plan)
	}
	if graphNodeSub == nil && ds.Graph != nil {
		graphNodeSub = findGraphNodeSubschema(probe, ds.Graph)
	}
	if ds.Form == nil {
		itemContainer := graphNodeSub
		if itemContainer == nil {
			itemContainer, _ = probe["items"].(map[string]any)
		}
		if itemContainer != nil {
			if itemFormVal, exists := firstPresentKey(itemContainer, "x-kvx-form", "form"); exists && itemFormVal != nil {
				formRaw, ok := itemFormVal.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("display schema: items.form must be an object")
				}
				fc, err := ui.ParseFormExtension(formRaw)
				if err != nil {
					return nil, err
				}
				if len(fc.Fields) == 0 && fc.SchemaField == "" {
					fields, err := ui.ExtractFormFieldsFromJSONSchema(itemContainer, fc.FieldOrder)
					if err != nil {
						return nil, err
					}
					fc.Fields = fields
				}
				if ds.List != nil && ds.List.Form == nil {
					ds.List.Form = fc
				}
				if ds.Detail != nil && ds.Detail.Form == nil {
					ds.Detail.Form = fc
				}
				if ds.List == nil && ds.Detail == nil {
					ds.Form = fc
				}
			}
		}
	}
	if ds.Form != nil && len(ds.Form.Fields) == 0 && ds.Form.SchemaField == "" {
		fields, err := extractImplicitFormFields(probe, graphNodeSub, ds.Form.FieldOrder)
		if err != nil {
			return nil, err
		}
		ds.Form.Fields = fields
	}
	if ds.List != nil && ds.List.Form != nil && len(ds.List.Form.Fields) == 0 && ds.List.Form.SchemaField == "" {
		if itemsMap, ok := probe["items"].(map[string]any); ok {
			fields, err := ui.ExtractFormFieldsFromJSONSchema(itemsMap, ds.List.Form.FieldOrder)
			if err != nil {
				return nil, err
			}
			ds.List.Form.Fields = fields
		}
		if len(ds.List.Form.Fields) == 0 {
			fields, err := ui.ExtractFormFieldsFromJSONSchema(probe, ds.List.Form.FieldOrder)
			if err != nil {
				return nil, err
			}
			ds.List.Form.Fields = fields
		}
	}
	if ds.Detail != nil && ds.Detail.Form != nil && len(ds.Detail.Form.Fields) == 0 && ds.Detail.Form.SchemaField == "" {
		fields, err := extractImplicitFormFields(probe, graphNodeSub, ds.Detail.Form.FieldOrder)
		if err != nil {
			return nil, err
		}
		ds.Detail.Form.Fields = fields
	}

	if ds.List != nil && ds.List.GroupBy == "" && ds.GroupBy != "" {
		ds.List.GroupBy = ds.GroupBy
	}

	if err := validateDisplaySchema(&ds); err != nil {
		return nil, err
	}
	return &ds, nil
}

// extractDisplaySchemaFromJSONSchema extracts x-kvx-* vendor extensions from
// an already-unmarshalled JSON Schema map. Returns (nil, nil) when no extensions are present.
func extractDisplaySchemaFromJSONSchema(raw map[string]any) (*DisplaySchema, error) {
	// Find the right level: for type=array, look at the top level for x-kvx-* keys
	target := raw
	if typ, _ := raw["type"].(string); typ == "array" {
		// x-kvx-* keys live on the array schema itself
		target = raw
	}

	// Check for any x-kvx-* key on target (or x-kvx-form on array items)
	hasExtension := false
	for k := range target {
		if len(k) > 5 && k[:5] == "x-kvx" {
			hasExtension = true
			break
		}
	}
	if !hasExtension {
		if itemsMap, ok := raw["items"].(map[string]any); ok {
			if _, ok := itemsMap["x-kvx-form"]; ok {
				hasExtension = true
			} else if _, ok := itemsMap["x-kvx-groupBy"]; ok {
				hasExtension = true
			}
		}
	}
	if !hasExtension {
		return nil, nil
	}

	ds := &DisplaySchema{Version: "v1"}

	if icon, ok := target["x-kvx-icon"].(string); ok {
		ds.Icon = icon
	}
	if title, ok := target["x-kvx-collectionTitle"].(string); ok {
		ds.CollectionTitle = title
	}
	if v, exists := target["x-kvx-groupBy"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("display schema: x-kvx-groupBy must be a string, got %T", v)
		}
		ds.GroupBy = s
	} else if itemsMap, ok := raw["items"].(map[string]any); ok {
		if v, exists := itemsMap["x-kvx-groupBy"]; exists && v != nil {
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("display schema: items.x-kvx-groupBy must be a string, got %T", v)
			}
			ds.GroupBy = s
		}
	}
	if v, exists := target["x-kvx-summaryFooter"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("display schema: x-kvx-summaryFooter must be a string, got %T", v)
		}
		ds.SummaryFooter = s
	}

	// x-kvx-list
	if listRaw, ok := target["x-kvx-list"].(map[string]any); ok {
		list := &ListDisplayConfig{}
		if v, ok := listRaw["titleField"].(string); ok {
			list.TitleField = v
		}
		if v, ok := listRaw["subtitleField"].(string); ok {
			list.SubtitleField = v
		}
		if v, ok := listRaw["subtitleMaxLines"]; ok {
			if n, ok := toInt(v); ok {
				list.SubtitleMaxLines = n
			}
		}
		if v, ok := listRaw["badgeFields"]; ok {
			list.BadgeFields = extractStringArray(v)
		}
		if v, ok := listRaw["secondaryFields"]; ok {
			list.SecondaryFields = extractStringArray(v)
		}
		if v, exists := firstPresentKey(listRaw, "groupBy", "x-kvx-groupBy"); exists && v != nil {
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("display schema: list.groupBy must be a string, got %T", v)
			}
			list.GroupBy = s
		}
		if list.GroupBy == "" && ds.GroupBy != "" {
			list.GroupBy = ds.GroupBy
		}
		if v, ok := listRaw["arrayStyle"].(string); ok {
			list.ArrayStyle = v
		}
		if v, exists := listRaw["splitPreview"]; exists && v != nil {
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("display schema: list.splitPreview must be a string, got %T", v)
			}
			list.SplitPreview = s
		}
		if v, exists := listRaw["splitRatio"]; exists && v != nil {
			f, ok := toFloat64(v)
			if !ok {
				return nil, fmt.Errorf("display schema: list.splitRatio must be a finite number, got %T", v)
			}
			if f < 0.2 || f > 0.8 {
				return nil, fmt.Errorf("display schema: list.splitRatio must be between 0.2 and 0.8 (got %v)", f)
			}
			list.SplitRatio = f
		}
		if formVal, exists := firstPresentKey(listRaw, "x-kvx-form", "form"); exists && formVal != nil {
			formMap, ok := formVal.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("display schema: list.form must be an object")
			}
			fc, err := ui.ParseFormExtension(formMap)
			if err != nil {
				return nil, err
			}
			list.Form = fc
		}
		ds.List = list
	}

	// x-kvx-status
	if statusVal, exists := target["x-kvx-status"]; exists && statusVal != nil {
		statusRaw, ok := statusVal.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("display schema: x-kvx-status must be an object")
		}
		sc, err := parseStatusExtension(statusRaw)
		if err != nil {
			return nil, err
		}
		ds.Status = sc
	}

	// x-kvx-detail
	if detailRaw, ok := target["x-kvx-detail"].(map[string]any); ok {
		detail := &DetailDisplayConfig{}
		if v, ok := detailRaw["titleField"].(string); ok {
			detail.TitleField = v
		}
		if v, ok := detailRaw["hiddenFields"]; ok {
			detail.HiddenFields = extractStringArray(v)
		}
		if sectionsRaw, ok := detailRaw["sections"].([]any); ok {
			for _, sRaw := range sectionsRaw {
				sMap, ok := sRaw.(map[string]any)
				if !ok {
					continue
				}
				section := DetailSection{}
				if v, ok := sMap["title"].(string); ok {
					section.Title = v
				}
				if v, ok := sMap["fields"]; ok {
					section.Fields = extractStringArray(v)
				}
				if v, ok := sMap["layout"].(string); ok {
					section.Layout = v
				}
				if v, ok := sMap["columnOrder"]; ok {
					section.ColumnOrder = extractStringArray(v)
				}
				detail.Sections = append(detail.Sections, section)
			}
		}
		if formVal, exists := firstPresentKey(detailRaw, "x-kvx-form", "form"); exists && formVal != nil {
			formMap, ok := formVal.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("display schema: detail.form must be an object")
			}
			fc, err := ui.ParseFormExtension(formMap)
			if err != nil {
				return nil, err
			}
			detail.Form = fc
		}
		ds.Detail = detail
	}

	// x-kvx-diff
	if diffVal, exists := target["x-kvx-diff"]; exists && diffVal != nil {
		diffRaw, ok := diffVal.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("display schema: x-kvx-diff must be an object")
		}
		dc, err := parseDiffExtension(diffRaw)
		if err != nil {
			return nil, err
		}
		ds.Diff = dc
	}

	// x-kvx-graph
	if graphVal, exists := target["x-kvx-graph"]; exists && graphVal != nil {
		graphRaw, ok := graphVal.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("display schema: x-kvx-graph must be an object")
		}
		gc, err := parseGraphExtension(graphRaw)
		if err != nil {
			return nil, err
		}
		ds.Graph = gc
	}

	// x-kvx-plan
	if planVal, exists := target["x-kvx-plan"]; exists && planVal != nil {
		planRaw, ok := planVal.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("display schema: x-kvx-plan must be an object")
		}
		pc, err := parsePlanExtension(planRaw)
		if err != nil {
			return nil, err
		}
		ds.Plan = pc
	}

	var graphNodeSub map[string]any
	if ds.Plan != nil {
		graphNodeSub = findPlanActionSubschema(raw, ds.Plan)
	}
	if graphNodeSub == nil && ds.Graph != nil {
		graphNodeSub = findGraphNodeSubschema(raw, ds.Graph)
	}

	// x-kvx-form on root schema (or item/entry subschema for array and wrapped graph schemas)
	if formVal, exists := target["x-kvx-form"]; exists && formVal != nil {
		formRaw, ok := formVal.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("display schema: x-kvx-form must be an object")
		}
		fc, err := ui.ParseFormExtension(formRaw)
		if err != nil {
			return nil, err
		}
		if len(fc.Fields) == 0 && fc.SchemaField == "" {
			fields, err := extractImplicitFormFields(raw, graphNodeSub, fc.FieldOrder)
			if err != nil {
				return nil, err
			}
			fc.Fields = fields
		}
		ds.Form = fc
	} else {
		itemContainer := graphNodeSub
		if itemContainer == nil {
			itemContainer, _ = raw["items"].(map[string]any)
		}
		if itemContainer != nil {
			if itemFormVal, exists := itemContainer["x-kvx-form"]; exists && itemFormVal != nil {
				formRaw, ok := itemFormVal.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("display schema: items.x-kvx-form must be an object")
				}
				fc, err := ui.ParseFormExtension(formRaw)
				if err != nil {
					return nil, err
				}
				if len(fc.Fields) == 0 && fc.SchemaField == "" {
					fields, err := ui.ExtractFormFieldsFromJSONSchema(itemContainer, fc.FieldOrder)
					if err != nil {
						return nil, err
					}
					fc.Fields = fields
				}
				if ds.List != nil && ds.List.Form == nil {
					ds.List.Form = fc
				}
				if ds.Detail != nil && ds.Detail.Form == nil {
					ds.Detail.Form = fc
				}
				if ds.List == nil && ds.Detail == nil {
					ds.Form = fc
				}
			}
		}
	}

	if ds.List != nil && ds.List.Form != nil && len(ds.List.Form.Fields) == 0 && ds.List.Form.SchemaField == "" {
		if itemsMap, ok := raw["items"].(map[string]any); ok {
			fields, err := ui.ExtractFormFieldsFromJSONSchema(itemsMap, ds.List.Form.FieldOrder)
			if err != nil {
				return nil, err
			}
			ds.List.Form.Fields = fields
		}
	}
	if ds.Detail != nil && ds.Detail.Form != nil && len(ds.Detail.Form.Fields) == 0 && ds.Detail.Form.SchemaField == "" {
		fields, err := extractImplicitFormFields(raw, graphNodeSub, ds.Detail.Form.FieldOrder)
		if err != nil {
			return nil, err
		}
		ds.Detail.Form.Fields = fields
	}

	return ds, nil
}

func extractImplicitFormFields(root, nodeSub map[string]any, fieldOrder []string) ([]FormFieldSchema, error) {
	if nodeSub != nil {
		fields, err := ui.ExtractFormFieldsFromJSONSchema(nodeSub, fieldOrder)
		if err != nil {
			return nil, err
		}
		if len(fields) > 0 {
			return fields, nil
		}
	}
	fields, err := ui.ExtractFormFieldsFromJSONSchema(root, fieldOrder)
	if err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		if itemsMap, ok := root["items"].(map[string]any); ok {
			fields, err = ui.ExtractFormFieldsFromJSONSchema(itemsMap, fieldOrder)
			if err != nil {
				return nil, err
			}
		}
	}
	return fields, nil
}

func firstPresentKey(m map[string]any, keys ...string) (any, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			return v, true
		}
	}
	return nil, false
}

// parseDiffExtension parses a raw x-kvx-diff map into a DiffDisplayConfig.
func parseDiffExtension(raw map[string]any) (*DiffDisplayConfig, error) {
	dc := &DiffDisplayConfig{}
	if v, ok := raw["title"].(string); ok {
		dc.Title = v
	}
	if v, ok := raw["entriesField"].(string); ok {
		dc.EntriesField = v
	}
	if v, ok := raw["pathField"].(string); ok {
		dc.PathField = v
	}
	if v, ok := raw["kindField"].(string); ok {
		dc.KindField = v
	}
	if v, ok := raw["beforeField"].(string); ok {
		dc.BeforeField = v
	}
	if v, ok := raw["afterField"].(string); ok {
		dc.AfterField = v
	}
	if v, ok := raw["groupField"].(string); ok {
		dc.GroupField = v
	}
	if v, ok := raw["detailField"].(string); ok {
		dc.DetailField = v
	}
	if v, exists := raw["splitWidthThreshold"]; exists && v != nil {
		n, err := parseNonNegativeSchemaInt("diff.splitWidthThreshold", v)
		if err != nil {
			return nil, err
		}
		dc.SplitWidthThreshold = n
	}
	return dc, nil
}

// parseGraphExtension parses a raw x-kvx-graph map into a GraphDisplayConfig.
func parseGraphExtension(raw map[string]any) (*GraphDisplayConfig, error) {
	gc := &GraphDisplayConfig{}
	if v, ok := raw["title"].(string); ok {
		gc.Title = v
	}
	if v, ok := raw["nodesField"].(string); ok {
		gc.NodesField = v
	}
	if v, ok := raw["idField"].(string); ok {
		gc.IDField = v
	}
	if v, ok := raw["labelField"].(string); ok {
		gc.LabelField = v
	}
	if v, ok := raw["dependsOnField"].(string); ok {
		gc.DependsOnField = v
	}
	if v, ok := raw["phaseField"].(string); ok {
		gc.PhaseField = v
	}
	if v, ok := raw["stageLabelField"].(string); ok {
		gc.StageLabelField = v
	}
	if v, ok := raw["statusField"].(string); ok {
		gc.StatusField = v
	}
	if v, ok := raw["subtitleField"].(string); ok {
		gc.SubtitleField = v
	}
	if v, exists := raw["splitPreview"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("display schema: graph.splitPreview must be a string, got %T", v)
		}
		gc.SplitPreview = s
	}
	if v, exists := raw["splitRatio"]; exists && v != nil {
		f, ok := toFloat64(v)
		if !ok {
			return nil, fmt.Errorf("display schema: graph.splitRatio must be a finite number, got %T", v)
		}
		if f < 0.2 || f > 0.8 {
			return nil, fmt.Errorf("display schema: graph.splitRatio must be between 0.2 and 0.8 (got %v)", f)
		}
		gc.SplitRatio = f
	}
	return gc, nil
}

// parsePlanExtension parses a raw x-kvx-plan map into a PlanDisplayConfig.
func parsePlanExtension(raw map[string]any) (*PlanDisplayConfig, error) {
	pc := &PlanDisplayConfig{}
	if v, ok := raw["title"].(string); ok {
		pc.Title = v
	}
	if v, ok := raw["phasesField"].(string); ok {
		pc.PhasesField = v
	}
	if v, ok := raw["actionsField"].(string); ok {
		pc.ActionsField = v
	}
	if v, ok := raw["idField"].(string); ok {
		pc.IDField = v
	}
	if v, ok := raw["labelField"].(string); ok {
		pc.LabelField = v
	}
	if v, ok := raw["statusField"].(string); ok {
		pc.StatusField = v
	}
	if v, ok := raw["summaryField"].(string); ok {
		pc.SummaryField = v
	}
	if v, ok := raw["phaseField"].(string); ok {
		pc.PhaseField = v
	}
	if v, ok := raw["dependsOnField"].(string); ok {
		pc.DependsOnField = v
	}
	if v, ok := raw["whenField"].(string); ok {
		pc.WhenField = v
	}
	if v, ok := raw["deferredField"].(string); ok {
		pc.DeferredField = v
	}
	if v, ok := raw["fingerprintField"].(string); ok {
		pc.FingerprintField = v
	}
	if v, ok := raw["inputsField"].(string); ok {
		pc.InputsField = v
	}
	if v, ok := raw["childrenField"].(string); ok {
		pc.ChildrenField = v
	}
	if v, ok := raw["warningsField"].(string); ok {
		pc.WarningsField = v
	}
	if v, exists := raw["showInputs"]; exists && v != nil {
		b, ok := v.(bool)
		if !ok {
			return nil, fmt.Errorf("display schema: plan.showInputs must be a boolean, got %T", v)
		}
		pc.ShowInputs = &b
	}
	if v, exists := raw["maxInputLines"]; exists && v != nil {
		n, ok := toInt(v)
		if !ok {
			return nil, fmt.Errorf("display schema: plan.maxInputLines must be an integer, got %T", v)
		}
		pc.MaxInputLines = n
	}
	if v, exists := raw["splitPreview"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("display schema: plan.splitPreview must be a string, got %T", v)
		}
		pc.SplitPreview = s
	}
	if v, exists := raw["splitRatio"]; exists && v != nil {
		f, ok := toFloat64(v)
		if !ok {
			return nil, fmt.Errorf("display schema: plan.splitRatio must be a finite number, got %T", v)
		}
		if f < 0.2 || f > 0.8 {
			return nil, fmt.Errorf("display schema: plan.splitRatio must be between 0.2 and 0.8 (got %v)", f)
		}
		pc.SplitRatio = f
	}
	return pc, nil
}

// parseStatusExtension parses a raw x-kvx-status map into a StatusDisplayConfig.
func parseStatusExtension(raw map[string]any) (*StatusDisplayConfig, error) {
	sc := &StatusDisplayConfig{}
	if v, ok := raw["titleField"].(string); ok {
		sc.TitleField = v
	}
	if v, ok := raw["messageField"].(string); ok {
		sc.MessageField = v
	}
	if v, ok := raw["waitMessage"].(string); ok {
		sc.WaitMessage = v
	}
	if v, ok := raw["successMessage"].(string); ok {
		sc.SuccessMessage = v
	}
	if v, ok := raw["timeout"].(string); ok {
		sc.Timeout = v
	}
	if v, ok := raw["doneBehavior"].(string); ok {
		sc.DoneBehavior = v
	}
	if v, ok := raw["doneDelay"].(string); ok {
		sc.DoneDelay = v
	}
	if dfRaw, ok := raw["displayFields"].([]any); ok {
		for _, dRaw := range dfRaw {
			dMap, ok := dRaw.(map[string]any)
			if !ok {
				continue
			}
			df := StatusFieldDisplay{}
			if v, ok := dMap["label"].(string); ok {
				df.Label = v
			}
			if v, ok := dMap["field"].(string); ok {
				df.Field = v
			}
			sc.DisplayFields = append(sc.DisplayFields, df)
		}
	}
	if actionsRaw, ok := raw["actions"].([]any); ok {
		for _, aRaw := range actionsRaw {
			aMap, ok := aRaw.(map[string]any)
			if !ok {
				continue
			}
			action := StatusActionConfig{}
			if v, ok := aMap["label"].(string); ok {
				action.Label = v
			}
			if v, ok := aMap["type"].(string); ok {
				action.Type = v
			}
			if v, ok := aMap["field"].(string); ok {
				action.Field = v
			}
			if keysRaw, ok := aMap["keys"].(map[string]any); ok {
				if v, ok := keysRaw["vim"].(string); ok {
					action.Keys.Vim = v
				}
				if v, ok := keysRaw["emacs"].(string); ok {
					action.Keys.Emacs = v
				}
				if v, ok := keysRaw["function"].(string); ok {
					action.Keys.Function = v
				}
			}
			sc.Actions = append(sc.Actions, action)
		}
	}
	if inputVal, exists := raw["input"]; exists && inputVal != nil {
		inputRaw, ok := inputVal.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("display schema: status.input must be an object")
		}
		ic := &StatusInputConfig{}
		if v, exists := inputRaw["label"]; exists && v != nil {
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("display schema: status.input.label must be a string, got %T", v)
			}
			ic.Label = s
		}
		if v, exists := inputRaw["placeholder"]; exists && v != nil {
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("display schema: status.input.placeholder must be a string, got %T", v)
			}
			ic.Placeholder = s
		}
		if v, exists := inputRaw["prompt"]; exists && v != nil {
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("display schema: status.input.prompt must be a string, got %T", v)
			}
			ic.Prompt = s
		}
		if v, exists := inputRaw["masked"]; exists && v != nil {
			b, ok := v.(bool)
			if !ok {
				return nil, fmt.Errorf("display schema: status.input.masked must be a boolean, got %T", v)
			}
			ic.Masked = b
		}
		if v, exists := inputRaw["maxLength"]; exists && v != nil {
			n, err := parseStatusInputMaxLength(v)
			if err != nil {
				return nil, err
			}
			ic.MaxLength = n
		}
		sc.Input = ic
	}
	return sc, nil
}

// parseStatusInputMaxLength validates that v is a non-negative representable integer,
// rejecting negative numbers, fractional floats (e.g. -0.5 or 12.5), NaN/Inf,
// overflow, and non-numeric types.
func parseStatusInputMaxLength(v any) (int, error) {
	return parseNonNegativeSchemaInt("status.input.maxLength", v)
}

func parseNonNegativeSchemaInt(field string, v any) (int, error) {
	switch n := v.(type) {
	case int:
		if n < 0 {
			return 0, fmt.Errorf("display schema: %s must be >= 0 (got %d)", field, n)
		}
		return n, nil
	case int64:
		if n < 0 || n > int64(math.MaxInt) {
			return 0, fmt.Errorf("display schema: %s must be a non-negative representable integer (got %d)", field, n)
		}
		return int(n), nil
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, fmt.Errorf("display schema: %s must be a finite integer", field)
		}
		if n < 0 {
			return 0, fmt.Errorf("display schema: %s must be >= 0 (got %v)", field, n)
		}
		if math.Trunc(n) != n {
			return 0, fmt.Errorf("display schema: %s must be an integer (got %v)", field, n)
		}
		// float64(math.MaxInt) rounds up to 2^63 on 64-bit architectures; >= rejects overflow safely.
		if math.MaxInt == math.MaxInt64 {
			if n >= float64(math.MaxInt64) {
				return 0, fmt.Errorf("display schema: %s exceeds maximum integer", field)
			}
		} else if n > float64(math.MaxInt) {
			return 0, fmt.Errorf("display schema: %s exceeds maximum integer", field)
		}
		return int(n), nil
	case json.Number:
		canon, ok := ui.NormalizeJSONIntegerString(n.String(), 20)
		if !ok {
			return 0, fmt.Errorf("display schema: %s must be an integer (got %q)", field, n.String())
		}
		parsed, err := strconv.Atoi(canon)
		if err != nil {
			return 0, fmt.Errorf("display schema: %s must be an integer (got %q): %w", field, n.String(), err)
		}
		if parsed < 0 {
			return 0, fmt.Errorf("display schema: %s must be >= 0 (got %d)", field, parsed)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("display schema: %s must be a non-negative integer, got %T", field, v)
	}
}

// validateDisplaySchema checks that a display schema has the minimum required fields.
func validateDisplaySchema(ds *DisplaySchema) error {
	if ds.List != nil {
		if ds.List.TitleField == "" {
			return fmt.Errorf("display schema: list.titleField is required")
		}
		switch ds.List.SplitPreview {
		case "", SplitPreviewAuto, SplitPreviewAlways, SplitPreviewOff:
			// valid
		default:
			return fmt.Errorf("display schema: list.splitPreview: unknown mode %q (expected %q, %q, or %q)", ds.List.SplitPreview, SplitPreviewAuto, SplitPreviewAlways, SplitPreviewOff)
		}
		if ds.List.SplitRatio != 0 {
			if math.IsNaN(ds.List.SplitRatio) || math.IsInf(ds.List.SplitRatio, 0) || ds.List.SplitRatio < 0.2 || ds.List.SplitRatio > 0.8 {
				return fmt.Errorf("display schema: list.splitRatio must be between 0.2 and 0.8 (got %v)", ds.List.SplitRatio)
			}
		}
	}
	if ds.Detail != nil {
		for i, s := range ds.Detail.Sections {
			if len(s.Fields) == 0 {
				return fmt.Errorf("display schema: detail.sections[%d].fields is required", i)
			}
			switch s.Layout {
			case "", DisplaySchemaLayoutInline, DisplaySchemaLayoutParagraph,
				DisplaySchemaLayoutTags, DisplaySchemaLayoutTable,
				DisplaySchemaLayoutCode, DisplaySchemaLayoutSchema:
				// valid
			default:
				return fmt.Errorf("display schema: detail.sections[%d].layout: unknown layout %q", i, s.Layout)
			}
		}
	}
	if ds.Status != nil {
		if ds.Status.TitleField == "" {
			return fmt.Errorf("display schema: status.titleField is required")
		}
		for i, a := range ds.Status.Actions {
			if a.Label == "" {
				return fmt.Errorf("display schema: status.actions[%d].label is required", i)
			}
			switch a.Type {
			case "copy-value", "open-url":
				// valid
			default:
				return fmt.Errorf("display schema: status.actions[%d].type: unknown type %q", i, a.Type)
			}
		}
		if ds.Status.Input != nil && ds.Status.Input.MaxLength < 0 {
			return fmt.Errorf("display schema: status.input.maxLength must be >= 0 (got %d)", ds.Status.Input.MaxLength)
		}
	}
	if ds.Diff != nil && ds.Diff.SplitWidthThreshold < 0 {
		return fmt.Errorf("display schema: diff.splitWidthThreshold must be >= 0 (got %d)", ds.Diff.SplitWidthThreshold)
	}
	if ds.Graph != nil {
		switch ds.Graph.SplitPreview {
		case "", SplitPreviewAuto, SplitPreviewAlways, SplitPreviewOff:
			// valid
		default:
			return fmt.Errorf("display schema: graph.splitPreview: unknown mode %q (expected %q, %q, or %q)", ds.Graph.SplitPreview, SplitPreviewAuto, SplitPreviewAlways, SplitPreviewOff)
		}
		if ds.Graph.SplitRatio != 0 {
			if math.IsNaN(ds.Graph.SplitRatio) || math.IsInf(ds.Graph.SplitRatio, 0) || ds.Graph.SplitRatio < 0.2 || ds.Graph.SplitRatio > 0.8 {
				return fmt.Errorf("display schema: graph.splitRatio must be between 0.2 and 0.8 (got %v)", ds.Graph.SplitRatio)
			}
		}
	}
	if ds.Plan != nil {
		switch ds.Plan.SplitPreview {
		case "", SplitPreviewAuto, SplitPreviewAlways, SplitPreviewOff:
			// valid
		default:
			return fmt.Errorf("display schema: plan.splitPreview: unknown mode %q (expected %q, %q, or %q)", ds.Plan.SplitPreview, SplitPreviewAuto, SplitPreviewAlways, SplitPreviewOff)
		}
		if ds.Plan.SplitRatio != 0 {
			if math.IsNaN(ds.Plan.SplitRatio) || math.IsInf(ds.Plan.SplitRatio, 0) || ds.Plan.SplitRatio < 0.2 || ds.Plan.SplitRatio > 0.8 {
				return fmt.Errorf("display schema: plan.splitRatio must be between 0.2 and 0.8 (got %v)", ds.Plan.SplitRatio)
			}
		}
	}
	if err := ui.ValidateFormDisplayConfig(ds.Form); err != nil {
		return err
	}
	if ds.List != nil {
		if err := ui.ValidateFormDisplayConfig(ds.List.Form); err != nil {
			return err
		}
	}
	if ds.Detail != nil {
		if err := ui.ValidateFormDisplayConfig(ds.Detail.Form); err != nil {
			return err
		}
	}
	return nil
}
