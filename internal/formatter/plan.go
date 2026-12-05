package formatter

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	runewidth "github.com/mattn/go-runewidth"
)

const (
	defaultPlanWidth      = 80
	defaultMaxInputLines  = 8
	maxPlanChildDepth     = 8
	maxPlanInputTreeDepth = 6
)

var (
	autoPlanPhaseKeys   = []string{"phases", "stages"}
	autoPlanActionKeys  = []string{"actions", "actionPlan", "steps", "changes", "resources", "items", "nodes"}
	autoPlanChildKeys   = []string{"children", "subActions", "actions", "steps"}
	knownPlanStatusVerb = map[string]bool{
		"run":       true,
		"execute":   true,
		"apply":     true,
		"skip":      true,
		"skipped":   true,
		"create":    true,
		"add":       true,
		"update":    true,
		"modify":    true,
		"change":    true,
		"replace":   true,
		"recreate":  true,
		"delete":    true,
		"destroy":   true,
		"remove":    true,
		"noop":      true,
		"no-op":     true,
		"unchanged": true,
		"pending":   true,
		"planned":   true,
		"defer":     true,
		"deferred":  true,
		"fail":      true,
		"failed":    true,
		"error":     true,
	}
)

// PlanDisplayConfig configures phased execution plan extraction and rendering (x-kvx-plan).
type PlanDisplayConfig struct {
	// Title is an optional heading shown in the interactive top panel border.
	Title string `json:"title,omitempty" yaml:"title,omitempty"`

	// PhasesField names an optional root wrapper property holding pre-grouped phase objects
	// (for example, "phases" or "stages").
	PhasesField string `json:"phasesField,omitempty" yaml:"phasesField,omitempty"`

	// ActionsField names an optional wrapper property holding plan action items on the root
	// object (or inside each phase object when PhasesField is set).
	ActionsField string `json:"actionsField,omitempty" yaml:"actionsField,omitempty"`

	// IDField names the action identifier property (defaults to "id", then "name", then "action",
	// or the map key for map-keyed collections).
	IDField string `json:"idField,omitempty" yaml:"idField,omitempty"`

	// LabelField names an optional display label property; falls back to "name", "title", "label", or ID.
	LabelField string `json:"labelField,omitempty" yaml:"labelField,omitempty"`

	// StatusField names the semantic action/status badge property (for example, "status", "action", "op").
	StatusField string `json:"statusField,omitempty" yaml:"statusField,omitempty"`

	// SummaryField names the human-readable WhatIf / summary description property
	// (defaults to checking "whatIf", "what_if", "summary", "description", "message").
	SummaryField string `json:"summaryField,omitempty" yaml:"summaryField,omitempty"`

	// PhaseField names an optional explicit phase/stage property on each action item.
	// When omitted and PhasesField is unused, topological phases are computed from DependsOnField.
	PhaseField string `json:"phaseField,omitempty" yaml:"phaseField,omitempty"`

	// DependsOnField names the dependency edge property (default: "dependsOn").
	DependsOnField string `json:"dependsOnField,omitempty" yaml:"dependsOnField,omitempty"`

	// WhenField names the condition expression annotation property (default: "when").
	WhenField string `json:"whenField,omitempty" yaml:"whenField,omitempty"`

	// DeferredField names the deferred-evaluation annotation property (default: "deferred").
	DeferredField string `json:"deferredField,omitempty" yaml:"deferredField,omitempty"`

	// FingerprintField names the action digest/fingerprint property (default: "fingerprint").
	FingerprintField string `json:"fingerprintField,omitempty" yaml:"fingerprintField,omitempty"`

	// InputsField names the materialized action inputs property (default: "inputs").
	InputsField string `json:"inputsField,omitempty" yaml:"inputsField,omitempty"`

	// ChildrenField names the recursive child actions property on an action item (default: "children").
	ChildrenField string `json:"childrenField,omitempty" yaml:"childrenField,omitempty"`

	// WarningsField names the warnings slice property on the plan root or action items (default: "warnings").
	WarningsField string `json:"warningsField,omitempty" yaml:"warningsField,omitempty"`

	// ShowInputs controls whether materialized inputs render inline beneath each action
	// (defaults to true when nil).
	ShowInputs *bool `json:"showInputs,omitempty" yaml:"showInputs,omitempty"`

	// MaxInputLines caps inline materialized input lines per action (defaults to 8 when 0; negative = unlimited).
	MaxInputLines int `json:"maxInputLines,omitempty" yaml:"maxInputLines,omitempty"`

	// SplitPreview controls master-detail split-pane activation in interactive plan mode
	// ("auto", "always", or "off").
	SplitPreview string `json:"splitPreview,omitempty" yaml:"splitPreview,omitempty"`

	// SplitRatio sets the fraction of width allocated to the left plan pane (0.2..0.8).
	SplitRatio float64 `json:"splitRatio,omitempty" yaml:"splitRatio,omitempty"`
}

// EffectiveShowInputs reports whether materialized inputs should render inline.
func (pc *PlanDisplayConfig) EffectiveShowInputs() bool {
	if pc == nil || pc.ShowInputs == nil {
		return true
	}
	return *pc.ShowInputs
}

// EffectiveMaxInputLines returns the inline materialized-input line limit (0 -> default 8).
func (pc *PlanDisplayConfig) EffectiveMaxInputLines() int {
	if pc == nil || pc.MaxInputLines == 0 {
		return defaultMaxInputLines
	}
	return pc.MaxInputLines
}

// PlanOptions configures phased execution plan rendering.
type PlanOptions struct {
	// Width is the available terminal width in columns (defaults to 80 when <= 0).
	Width int

	// NoColor disables ANSI color sequences while preserving badges and structure.
	NoColor bool

	// Config provides optional x-kvx-plan field mappings.
	Config *PlanDisplayConfig

	// ColumnHints provides optional per-property semantic formatting hints.
	ColumnHints map[string]ColumnHint

	// SelectedID highlights the matching action entry for interactive navigation.
	SelectedID string
}

// PlanPathSeg records one map-key or array-index navigation step from the plan root.
type PlanPathSeg struct {
	Key     string
	Index   int
	IsIndex bool
}

// PlanAction represents a normalized action item (and optional recursive children)
// inside a phased execution plan.
type PlanAction struct {
	ID              string
	RawID           string
	VisibleID       string
	VisibleRawID    string
	Label           string
	Status          string
	Summary         string
	When            string
	DependsOn       []string
	DependsOnHidden bool
	Deferred        string
	Fingerprint     string
	Inputs          any
	HasInputs       bool
	Children        []PlanAction
	PhaseRaw        string
	HasPhase        bool
	IsCycle         bool
	Depth           int
	FlatIndex       int
	RawObject       map[string]any
	NavSegments     []PlanPathSeg
	SearchText      string
}

// PlanStage represents one execution phase (or trailing [cycle] stage) in an ExecutionPlan.
type PlanStage struct {
	Name    string
	IsCycle bool
	Actions []PlanAction
}

// ExecutionPlan holds extracted phased actions and plan-level warnings.
type ExecutionPlan struct {
	Stages       []PlanStage
	Warnings     []string
	TotalActions int
}

// FlattenStageActions returns stage actions in pre-order (each parent followed by
// its recursive child actions) for flat cursor navigation.
func FlattenStageActions(actions []PlanAction) []PlanAction {
	if len(actions) == 0 {
		return nil
	}
	var out []PlanAction
	var walk func(items []PlanAction)
	walk = func(items []PlanAction) {
		for _, a := range items {
			out = append(out, a)
			if len(a.Children) > 0 {
				walk(a.Children)
			}
		}
	}
	walk(actions)
	return out
}

// IsPlanCollection reports whether node can be rendered as a phased execution plan under cfg.
// Scalars, fmt.Stringer values, and slices of scalars always return false so FormatAuto
// plain-text rules remain intact.
func IsPlanCollection(node any, cfg *PlanDisplayConfig, explicitSchema bool) bool {
	if node == nil || isPlanScalarOrScalarSlice(node) {
		return false
	}
	_, ok := BuildExecutionPlan(node, cfg, nil, explicitSchema)
	return ok
}

func isPlanScalarOrScalarSlice(node any) bool {
	if node == nil {
		return true
	}
	if _, ok := node.(fmt.Stringer); ok {
		return true
	}
	rv := reflect.ValueOf(node)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return true
		}
		if rv.Kind() == reflect.Pointer {
			if _, ok := rv.Interface().(fmt.Stringer); ok {
				return true
			}
		}
		rv = rv.Elem()
	}
	if _, ok := rv.Interface().(fmt.Stringer); ok {
		return true
	}
	switch rv.Kind() { //nolint:exhaustive // non-container kinds are scalars
	case reflect.Map, reflect.Struct:
		return false
	case reflect.Slice, reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return true
		}
		if rv.Len() == 0 {
			return true
		}
		for i := range rv.Len() {
			elem := rv.Index(i).Interface()
			if !isPlanScalarElement(elem) {
				return false
			}
		}
		return true
	default:
		return true
	}
}

func isPlanScalarElement(v any) bool {
	if v == nil {
		return true
	}
	if _, ok := v.(fmt.Stringer); ok {
		return true
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return true
		}
		if rv.Kind() == reflect.Pointer {
			if _, ok := rv.Interface().(fmt.Stringer); ok {
				return true
			}
		}
		rv = rv.Elem()
	}
	if _, ok := rv.Interface().(fmt.Stringer); ok {
		return true
	}
	switch rv.Kind() { //nolint:exhaustive // non-container kinds are scalars
	case reflect.Map, reflect.Slice, reflect.Array, reflect.Struct:
		return false
	default:
		return true
	}
}

// FormatAsPlan renders data as a phased execution plan using current default render styles.
func FormatAsPlan(node any, opts PlanOptions) string {
	return FormatAsPlanWith(node, opts, CurrentRenderStyles())
}

// FormatAsPlanWith renders data as a phased execution plan using an explicit RenderStyles snapshot.
func FormatAsPlanWith(node any, opts PlanOptions, styles RenderStyles) string {
	if node == nil {
		return ""
	}
	plan, ok := BuildExecutionPlan(node, opts.Config, opts.ColumnHints, true)
	if !ok {
		if m, isMap := coercePlanMap(node); isMap && len(m) > 0 {
			act, actionWarns := extractPlanAction(m, "", 0, false, "", "", 0, nil, opts.Config, opts.ColumnHints, make(map[ContainerIdentity]bool))
			act.FlatIndex = 0
			fallback := ExecutionPlan{
				Stages: []PlanStage{
					{Name: "Phase 1", Actions: []PlanAction{act}},
				},
				Warnings:     actionWarns,
				TotalActions: countPlanActions([]PlanAction{act}),
			}
			rendered, _ := RenderExecutionPlanWith(fallback, opts, styles)
			return rendered
		}
		s := strings.TrimSpace(EscapeControlChars(Stringify(node)))
		if s == "" {
			return ""
		}
		return s + "\n"
	}
	rendered, _ := RenderExecutionPlanWith(plan, opts, styles)
	return rendered
}

// BuildExecutionPlan extracts phased actions, recursive child actions, and warnings
// from pre-grouped phases, wrapped action collections, map-keyed actions, or action slices.
func BuildExecutionPlan(node any, cfg *PlanDisplayConfig, hints map[string]ColumnHint, explicitSchema bool) (ExecutionPlan, bool) {
	if node == nil {
		return ExecutionPlan{}, false
	}

	// 1. Root map: check pre-grouped phases, configured actionsField, auto-detected wrappers, or map-keyed actions.
	if rootMap, isMap := coercePlanMap(node); isMap {
		if len(rootMap) == 0 {
			return ExecutionPlan{}, false
		}
		rootWarnings := extractPlanWarnings(lookupPlanWarningValue(rootMap, cfg, hints))

		// 1a. Pre-grouped phases on rootMap (configured phasesField or auto-detected phases/stages).
		if phaseObjs, phaseSegs, foundPhases := resolvePlanPhasesFromMap(rootMap, cfg); foundPhases {
			stages, extraWarns := buildPreGroupedStages(phaseObjs, phaseSegs, cfg, hints)
			warnings := dedupeStrings(append(rootWarnings, extraWarns...))
			plan := finalizeExecutionPlan(stages, warnings)
			return plan, true
		}

		// 1b. Nested "plan" wrapper object (e.g., {"plan": {"phases": [...]}, "warnings": [...]}).
		if cfg == nil || (strings.TrimSpace(cfg.PhasesField) == "" && strings.TrimSpace(cfg.ActionsField) == "") {
			if innerPlan, isInnerMap := coercePlanMap(rootMap["plan"]); isInnerMap && len(innerPlan) > 0 {
				innerSeg := []PlanPathSeg{{Key: "plan"}}
				innerWarnings := extractPlanWarnings(lookupPlanWarningValue(innerPlan, cfg, hints))
				if phaseObjs, phaseSegs, foundPhases := resolvePlanPhasesFromMap(innerPlan, cfg); foundPhases {
					stages, extraWarns := buildPreGroupedStages(phaseObjs, append(innerSeg, phaseSegs...), cfg, hints)
					warnings := dedupeStrings(append(append(rootWarnings, innerWarnings...), extraWarns...))
					return finalizeExecutionPlan(stages, warnings), true
				}
				if col, foundActions := resolvePlanActionCollectionFromMap(innerPlan, cfg, explicitSchema); foundActions {
					col.prefixSegs = append(innerSeg, col.prefixSegs...)
					stages, extraWarns := buildStagesFromCollection(col, cfg, hints)
					warnings := dedupeStrings(append(append(rootWarnings, innerWarnings...), extraWarns...))
					return finalizeExecutionPlan(stages, warnings), true
				}
			}
		}

		// 1c. Action collection wrapper or map-keyed actions on rootMap.
		if col, foundActions := resolvePlanActionCollectionFromMap(rootMap, cfg, explicitSchema); foundActions {
			stages, extraWarns := buildStagesFromCollection(col, cfg, hints)
			warnings := dedupeStrings(append(rootWarnings, extraWarns...))
			return finalizeExecutionPlan(stages, warnings), true
		}

		// Warnings-only plan report when explicitSchema is active.
		if explicitSchema && len(rootWarnings) > 0 {
			return ExecutionPlan{Warnings: rootWarnings}, true
		}

		return ExecutionPlan{}, false
	}

	// 2. Direct slice/array: either slice of phase objects or slice of action objects.
	if arr, isSlice := coercePlanObjectSlice(node); isSlice {
		if len(arr) == 0 {
			return ExecutionPlan{}, explicitSchema
		}
		if sliceLooksLikePhaseList(arr, cfg) {
			stages, extraWarns := buildPreGroupedStages(arr, nil, cfg, hints)
			return finalizeExecutionPlan(stages, dedupeStrings(extraWarns)), true
		}
		if explicitSchema || sliceLooksLikePlanActions(arr, cfg) {
			col := resolvedPlanCollection{items: arr}
			stages, extraWarns := buildStagesFromCollection(col, cfg, hints)
			return finalizeExecutionPlan(stages, dedupeStrings(extraWarns)), true
		}
	}

	return ExecutionPlan{}, false
}

type resolvedPlanCollection struct {
	items      []map[string]any
	mapKeys    []string
	prefixSegs []PlanPathSeg
}

func resolvePlanPhasesFromMap(m map[string]any, cfg *PlanDisplayConfig) ([]map[string]any, []PlanPathSeg, bool) {
	if cfg != nil && strings.TrimSpace(cfg.PhasesField) != "" {
		fp := strings.TrimSpace(cfg.PhasesField)
		if target, segKeys, exists := lookupNestedField(m, fp); exists {
			if arr, ok := coercePlanObjectSlice(target); ok {
				return arr, keysToPathSegs(segKeys), true
			}
		}
		return nil, nil, false
	}
	if cfg != nil && strings.TrimSpace(cfg.ActionsField) != "" {
		return nil, nil, false
	}
	for _, pk := range autoPlanPhaseKeys {
		cand, exists := m[pk]
		if !exists || cand == nil {
			continue
		}
		if arr, ok := coercePlanObjectSlice(cand); ok {
			if len(arr) == 0 || sliceLooksLikePhaseList(arr, cfg) {
				return arr, []PlanPathSeg{{Key: pk}}, true
			}
		}
	}
	return nil, nil, false
}

func resolvePlanActionCollectionFromMap(rootMap map[string]any, cfg *PlanDisplayConfig, explicitSchema bool) (resolvedPlanCollection, bool) {
	if cfg != nil && strings.TrimSpace(cfg.ActionsField) != "" {
		fp := strings.TrimSpace(cfg.ActionsField)
		if target, segKeys, exists := lookupNestedField(rootMap, fp); exists {
			segs := keysToPathSegs(segKeys)
			if arr, isSlice := coercePlanObjectSlice(target); isSlice {
				return resolvedPlanCollection{items: arr, prefixSegs: segs}, true
			}
			if objs, keys, isObjMap := coercePlanObjectMap(target); isObjMap {
				return resolvedPlanCollection{items: objs, mapKeys: keys, prefixSegs: segs}, true
			}
		}
		return resolvedPlanCollection{}, false
	}

	for _, wk := range autoPlanActionKeys {
		cand, exists := rootMap[wk]
		if !exists || cand == nil {
			continue
		}
		if arr, isSlice := coercePlanObjectSlice(cand); isSlice {
			if len(arr) > 0 || explicitSchema {
				return resolvedPlanCollection{items: arr, prefixSegs: []PlanPathSeg{{Key: wk}}}, true
			}
		}
		if objs, keys, isObjMap := coercePlanObjectMap(cand); isObjMap && (len(objs) > 0 || explicitSchema) {
			if !siblingKeysLookLikePlanActions(rootMap, wk, cfg) {
				return resolvedPlanCollection{items: objs, mapKeys: keys, prefixSegs: []PlanPathSeg{{Key: wk}}}, true
			}
		}
	}

	if objs, keys, isObjMap := coercePlanObjectMap(rootMap); isObjMap && len(objs) > 0 {
		hasExplicitWrapper := cfg != nil && (strings.TrimSpace(cfg.ActionsField) != "" || strings.TrimSpace(cfg.PhasesField) != "")
		if (!hasExplicitWrapper && explicitSchema) || sliceLooksLikePlanActions(objs, cfg) {
			return resolvedPlanCollection{items: objs, mapKeys: keys}, true
		}
	}

	return resolvedPlanCollection{}, false
}

func siblingKeysLookLikePlanActions(rootMap map[string]any, wrapperKey string, cfg *PlanDisplayConfig) bool {
	if len(rootMap) <= 1 {
		return false
	}
	siblingMaps := 0
	siblingPlan := 0
	for k, v := range rootMap {
		if k == wrapperKey {
			continue
		}
		sub, ok := coercePlanMap(v)
		if !ok {
			return false
		}
		siblingMaps++
		if objectLooksLikePlanAction(sub, cfg) {
			siblingPlan++
		}
	}
	return siblingMaps > 0 && siblingPlan > 0
}

func sliceLooksLikePhaseList(objs []map[string]any, cfg *PlanDisplayConfig) bool {
	if len(objs) == 0 {
		return false
	}
	actionKey := ""
	if cfg != nil {
		actionKey = strings.TrimSpace(cfg.ActionsField)
	}
	for _, obj := range objs {
		// If an item carries direct WhatIf / status / dependsOn fields without a phase-level actions list,
		// treat the slice as direct actions rather than phase containers.
		hasPhaseActions := false
		if actionKey != "" {
			if _, ok := coercePlanObjectSlice(obj[actionKey]); ok {
				hasPhaseActions = true
			} else if _, _, ok := coercePlanObjectMap(obj[actionKey]); ok {
				hasPhaseActions = true
			}
		} else {
			for _, k := range autoPlanActionKeys {
				if v, exists := obj[k]; exists && v != nil {
					if _, ok := coercePlanObjectSlice(v); ok {
						hasPhaseActions = true
						break
					}
					if _, _, ok := coercePlanObjectMap(v); ok {
						hasPhaseActions = true
						break
					}
				}
			}
		}
		if !hasPhaseActions {
			return false
		}
		// Distinguish a phase wrapper from an action with child actions: phase wrappers have "phase"/"stage"
		// or lack action-specific "whatIf"/"dependsOn"/"when"/"fingerprint" metadata.
		if _, hasWhatIf := obj["whatIf"]; hasWhatIf {
			return false
		}
		if _, hasWhen := obj["when"]; hasWhen {
			return false
		}
		if _, hasDeps := obj["dependsOn"]; hasDeps {
			return false
		}
	}
	return true
}

func sliceLooksLikePlanActions(objs []map[string]any, cfg *PlanDisplayConfig) bool {
	for _, obj := range objs {
		if objectLooksLikePlanAction(obj, cfg) {
			return true
		}
	}
	return false
}

func objectLooksLikePlanAction(obj map[string]any, cfg *PlanDisplayConfig) bool {
	for _, k := range []string{"whatIf", "what_if", "dependsOn", "when", "deferred", "fingerprint", "inputs"} {
		if _, exists := obj[k]; exists {
			return true
		}
	}
	if statusVal, ok := obj["status"].(string); ok && knownPlanStatusVerb[strings.ToLower(strings.TrimSpace(statusVal))] {
		return true
	}
	if opVal, ok := obj["operation"].(string); ok && knownPlanStatusVerb[strings.ToLower(strings.TrimSpace(opVal))] {
		return true
	}
	if actVal, ok := obj["action"].(string); ok && knownPlanStatusVerb[strings.ToLower(strings.TrimSpace(actVal))] {
		return true
	}
	if cfg != nil {
		for _, custom := range []string{cfg.StatusField, cfg.SummaryField, cfg.PhaseField, cfg.DependsOnField, cfg.WhenField, cfg.InputsField} {
			if f := strings.TrimSpace(custom); f != "" {
				if _, exists := obj[f]; exists {
					return true
				}
			}
		}
	}
	return false
}

func buildPreGroupedStages(
	phaseObjs []map[string]any,
	prefixSegs []PlanPathSeg,
	cfg *PlanDisplayConfig,
	hints map[string]ColumnHint,
) ([]PlanStage, []string) {
	if len(phaseObjs) == 0 {
		return nil, nil
	}
	stages := make([]PlanStage, 0, len(phaseObjs))
	seenIDs := make(map[string]int)
	var extraWarnings []string

	for pIdx, pObj := range phaseObjs {
		extraWarnings = append(extraWarnings, extractPlanWarnings(lookupPlanWarningValue(pObj, cfg, hints))...)

		phaseName := resolvePhaseHeaderName(pObj, pIdx)
		phaseSegs := append(clonePathSegs(prefixSegs), PlanPathSeg{Index: pIdx, IsIndex: true})

		col, found := resolvePhaseActions(pObj, phaseSegs, cfg)
		if !found || len(col.items) == 0 {
			continue
		}
		isMap := col.mapKeys != nil
		actions := make([]PlanAction, 0, len(col.items))
		for i, itemObj := range col.items {
			mapKey := ""
			var itemSeg PlanPathSeg
			if isMap && i < len(col.mapKeys) {
				mapKey = col.mapKeys[i]
				itemSeg = PlanPathSeg{Key: mapKey}
			} else {
				itemSeg = PlanPathSeg{Index: i, IsIndex: true}
			}
			segs := append(clonePathSegs(col.prefixSegs), itemSeg)
			act, actWarns := extractPlanAction(itemObj, mapKey, i, isMap, "", "", 0, segs, cfg, hints, make(map[ContainerIdentity]bool))
			extraWarnings = append(extraWarnings, actWarns...)
			disambiguatePlanActionID(&act, seenIDs, cfg, itemObj, hints)
			actions = append(actions, act)
		}
		if len(actions) > 0 {
			stages = append(stages, PlanStage{
				Name:    phaseName,
				Actions: actions,
			})
		}
	}
	return stages, extraWarnings
}

func resolvePhaseHeaderName(pObj map[string]any, pIdx int) string {
	for _, k := range []string{"name", "title", "label", "phase", "stage"} {
		if raw := cleanScalarString(pObj[k]); raw != "" {
			_, lbl, _, _ := normalizeExplicitPhaseLabel(raw)
			if lbl != "" {
				return lbl
			}
		}
	}
	return fmt.Sprintf("Phase %d", pIdx+1)
}

func resolvePhaseActions(pObj map[string]any, phaseSegs []PlanPathSeg, cfg *PlanDisplayConfig) (resolvedPlanCollection, bool) {
	if cfg != nil && strings.TrimSpace(cfg.ActionsField) != "" {
		fp := strings.TrimSpace(cfg.ActionsField)
		if target, segKeys, exists := lookupNestedField(pObj, fp); exists {
			segs := append(clonePathSegs(phaseSegs), keysToPathSegs(segKeys)...)
			if arr, ok := coercePlanObjectSlice(target); ok {
				return resolvedPlanCollection{items: arr, prefixSegs: segs}, true
			}
			if objs, keys, ok := coercePlanObjectMap(target); ok {
				return resolvedPlanCollection{items: objs, mapKeys: keys, prefixSegs: segs}, true
			}
		}
	}
	for _, wk := range autoPlanActionKeys {
		cand, exists := pObj[wk]
		if !exists || cand == nil {
			continue
		}
		segs := append(clonePathSegs(phaseSegs), PlanPathSeg{Key: wk})
		if arr, ok := coercePlanObjectSlice(cand); ok {
			return resolvedPlanCollection{items: arr, prefixSegs: segs}, true
		}
		if objs, keys, ok := coercePlanObjectMap(cand); ok {
			return resolvedPlanCollection{items: objs, mapKeys: keys, prefixSegs: segs}, true
		}
	}
	return resolvedPlanCollection{}, false
}

func buildStagesFromCollection(
	col resolvedPlanCollection,
	cfg *PlanDisplayConfig,
	hints map[string]ColumnHint,
) ([]PlanStage, []string) {
	if len(col.items) == 0 {
		return nil, nil
	}
	isMap := col.mapKeys != nil
	actions := make([]PlanAction, 0, len(col.items))
	seenIDs := make(map[string]int, len(col.items))
	var extraWarnings []string

	for i, obj := range col.items {
		mapKey := ""
		var itemSeg PlanPathSeg
		if isMap && i < len(col.mapKeys) {
			mapKey = col.mapKeys[i]
			itemSeg = PlanPathSeg{Key: mapKey}
		} else {
			itemSeg = PlanPathSeg{Index: i, IsIndex: true}
		}
		segs := append(clonePathSegs(col.prefixSegs), itemSeg)
		act, actWarns := extractPlanAction(obj, mapKey, i, isMap, "", "", 0, segs, cfg, hints, make(map[ContainerIdentity]bool))
		extraWarnings = append(extraWarnings, actWarns...)
		disambiguatePlanActionID(&act, seenIDs, cfg, obj, hints)
		actions = append(actions, act)
	}

	stages := computePlanStages(actions, cfg)
	return stages, extraWarnings
}

func disambiguatePlanActionID(act *PlanAction, seenIDs map[string]int, cfg *PlanDisplayConfig, obj map[string]any, hints map[string]ColumnHint) {
	lf := ""
	if cfg != nil {
		lf = strings.TrimSpace(cfg.LabelField)
	}
	hadExplicitLabel := lf != "" && !isHiddenPlanField(lf, hints) && cleanScalarString(obj[lf]) != ""
	if seenIDs[act.ID] > 0 {
		baseID := act.ID
		n := seenIDs[baseID] + 1
		for {
			cand := fmt.Sprintf("%s#%d", baseID, n)
			if seenIDs[cand] == 0 {
				seenIDs[baseID] = n
				seenIDs[cand] = 1
				act.ID = cand
				if act.VisibleID == baseID {
					act.VisibleID = cand
					act.SearchText += " " + cand
					if !hadExplicitLabel && act.Label == baseID {
						act.Label = cand
					}
				}
				break
			}
			n++
		}
	} else {
		seenIDs[act.ID] = 1
	}
	reassignChildIDPrefixes(act)
}

func reassignChildIDPrefixes(parent *PlanAction) {
	if len(parent.Children) == 0 {
		return
	}
	seenChild := make(map[string]int, len(parent.Children))
	for i := range parent.Children {
		ch := &parent.Children[i]
		cand := parent.ID + "/" + ch.RawID
		visCand := ch.VisibleRawID
		if parent.VisibleID != "" {
			visCand = parent.VisibleID + "/" + ch.VisibleRawID
		}
		if seenChild[cand] > 0 {
			n := seenChild[cand] + 1
			for {
				dis := fmt.Sprintf("%s#%d", cand, n)
				if seenChild[dis] == 0 {
					seenChild[cand] = n
					seenChild[dis] = 1
					cand = dis
					if ch.VisibleRawID == ch.RawID {
						visCand = fmt.Sprintf("%s#%d", visCand, n)
					}
					break
				}
				n++
			}
		} else {
			seenChild[cand] = 1
		}
		ch.ID = cand
		if visCand != ch.VisibleID {
			ch.VisibleID = visCand
			ch.SearchText += " " + visCand
		}
		reassignChildIDPrefixes(ch)
	}
}

func extractPlanAction(
	obj map[string]any,
	mapKey string,
	index int,
	isMap bool,
	parentID string,
	parentVisibleID string,
	depth int,
	navSegs []PlanPathSeg,
	cfg *PlanDisplayConfig,
	hints map[string]ColumnHint,
	visited map[ContainerIdentity]bool,
) (PlanAction, []string) {
	if id, hasID := ActiveContainerIdentity(obj); hasID {
		if visited[id] {
			return PlanAction{}, nil
		}
		visited[id] = true
		defer delete(visited, id)
	}

	rawID := resolvePlanActionID(obj, mapKey, index, isMap, cfg)
	fullID := rawID
	if parentID != "" {
		fullID = parentID + "/" + rawID
	}

	visibleRawID := resolveVisiblePlanActionID(obj, mapKey, index, isMap, cfg, hints)
	visibleFullID := visibleRawID
	if parentVisibleID != "" {
		visibleFullID = parentVisibleID + "/" + visibleRawID
	}

	label := resolvePlanActionLabel(obj, visibleRawID, cfg, hints)
	status, statusField := resolvePlanActionStatus(obj, rawID, cfg, hints)
	if status != "" && statusField != "" && len(hints) > 0 {
		if h, exists := hints[statusField]; exists && h.Format != "" && h.Format != SemanticFormatStatus {
			status = EscapeControlChars(FormatSemanticValue(status, h, true))
		}
	}

	summary := resolvePlanSummary(obj, cfg, hints)
	whenStr := resolvePlanScalarField(obj, cfgFieldOrDefault(cfg, func(c *PlanDisplayConfig) string { return c.WhenField }), hints, "when", "condition")
	depField := "dependsOn"
	if cfg != nil && strings.TrimSpace(cfg.DependsOnField) != "" {
		depField = strings.TrimSpace(cfg.DependsOnField)
	}
	deps := extractDepList(obj[depField])
	depsHidden := isHiddenPlanField(depField, hints)
	var searchDeps []string
	if !depsHidden {
		searchDeps = deps
	}

	deferred := resolvePlanDeferred(obj, cfg, hints)
	fingerprint := resolvePlanScalarField(obj, cfgFieldOrDefault(cfg, func(c *PlanDisplayConfig) string { return c.FingerprintField }), hints, "fingerprint", "digest", "hash")
	inputsVal, hasInputs := resolvePlanInputs(obj, cfg, hints)

	phaseRaw, hasPhase := resolvePlanPhaseField(obj, cfg)
	warnings := extractPlanWarnings(lookupPlanWarningValue(obj, cfg, hints))

	childItems, childKeys, childSegs, childKeyPath, hasChildren := resolvePlanChildActions(obj, navSegs, cfg)
	var children []PlanAction
	if depth < maxPlanChildDepth && hasChildren && len(childItems) > 0 {
		childIsMap := childKeys != nil
		seenChild := make(map[string]int, len(childItems))
		children = make([]PlanAction, 0, len(childItems))
		for ci, cObj := range childItems {
			cMapKey := ""
			var cSeg PlanPathSeg
			if childIsMap && ci < len(childKeys) {
				cMapKey = childKeys[ci]
				cSeg = PlanPathSeg{Key: cMapKey}
			} else {
				cSeg = PlanPathSeg{Index: ci, IsIndex: true}
			}
			cNav := append(clonePathSegs(childSegs), cSeg)
			childAct, childWarns := extractPlanAction(cObj, cMapKey, ci, childIsMap, fullID, visibleFullID, depth+1, cNav, cfg, hints, visited)
			warnings = append(warnings, childWarns...)
			disambiguatePlanActionID(&childAct, seenChild, cfg, cObj, hints)
			children = append(children, childAct)
		}
	}

	searchText := buildPlanActionSearchText(visibleFullID, label, status, summary, whenStr, searchDeps, deferred, fingerprint, inputsVal, obj, childKeyPath, hints)

	return PlanAction{
		ID:              fullID,
		RawID:           rawID,
		VisibleID:       visibleFullID,
		VisibleRawID:    visibleRawID,
		Label:           label,
		Status:          status,
		Summary:         summary,
		When:            whenStr,
		DependsOn:       deps,
		DependsOnHidden: depsHidden,
		Deferred:        deferred,
		Fingerprint:     fingerprint,
		Inputs:          inputsVal,
		HasInputs:       hasInputs,
		Children:        children,
		PhaseRaw:        phaseRaw,
		HasPhase:        hasPhase,
		Depth:           depth,
		RawObject:       obj,
		NavSegments:     navSegs,
		SearchText:      searchText,
	}, warnings
}

func cfgFieldOrDefault(cfg *PlanDisplayConfig, getter func(*PlanDisplayConfig) string) string {
	if cfg == nil {
		return ""
	}
	return strings.TrimSpace(getter(cfg))
}

func resolvePlanActionID(obj map[string]any, mapKey string, index int, isMap bool, cfg *PlanDisplayConfig) string {
	if cfg != nil && strings.TrimSpace(cfg.IDField) != "" {
		if id := cleanScalarString(obj[strings.TrimSpace(cfg.IDField)]); id != "" {
			return id
		}
	}
	if isMap {
		if cfg == nil || strings.TrimSpace(cfg.IDField) == "" {
			if id := cleanScalarString(obj["id"]); id != "" {
				return id
			}
		}
		if k := strings.TrimSpace(EscapeControlChars(mapKey)); k != "" {
			return k
		}
	}
	for _, k := range []string{"id", "name", "target", "resource"} {
		if v := cleanScalarString(obj[k]); v != "" {
			return v
		}
	}
	// Accept "action" as the identifier when it is not a status verb (e.g., {"action": "deploy-db"}).
	if actStr := cleanScalarString(obj["action"]); actStr != "" && !knownPlanStatusVerb[strings.ToLower(actStr)] {
		return actStr
	}
	return fmt.Sprintf("action-%d", index+1)
}

func resolveVisiblePlanActionID(obj map[string]any, mapKey string, index int, isMap bool, cfg *PlanDisplayConfig, hints map[string]ColumnHint) string {
	if cfg != nil && strings.TrimSpace(cfg.IDField) != "" {
		idf := strings.TrimSpace(cfg.IDField)
		if !isHiddenPlanField(idf, hints) {
			if id := cleanScalarString(obj[idf]); id != "" {
				return id
			}
		}
	}
	if isMap {
		if (cfg == nil || strings.TrimSpace(cfg.IDField) == "") && !isHiddenPlanField("id", hints) {
			if id := cleanScalarString(obj["id"]); id != "" {
				return id
			}
		}
		if k := strings.TrimSpace(EscapeControlChars(mapKey)); k != "" {
			return k
		}
	}
	for _, k := range []string{"id", "name", "target", "resource"} {
		if isHiddenPlanField(k, hints) {
			continue
		}
		if v := cleanScalarString(obj[k]); v != "" {
			return v
		}
	}
	if !isHiddenPlanField("action", hints) {
		if actStr := cleanScalarString(obj["action"]); actStr != "" && !knownPlanStatusVerb[strings.ToLower(actStr)] {
			return actStr
		}
	}
	return fmt.Sprintf("action-%d", index+1)
}

func resolvePlanActionLabel(obj map[string]any, fallbackID string, cfg *PlanDisplayConfig, hints map[string]ColumnHint) string {
	if cfg != nil && strings.TrimSpace(cfg.LabelField) != "" {
		lf := strings.TrimSpace(cfg.LabelField)
		if isHiddenPlanField(lf, hints) {
			return fallbackID
		}
		if lbl := cleanScalarString(obj[lf]); lbl != "" {
			return lbl
		}
	}
	for _, k := range []string{"label", "title", "name"} {
		if isHiddenPlanField(k, hints) {
			continue
		}
		if lbl := cleanScalarString(obj[k]); lbl != "" {
			return lbl
		}
	}
	return fallbackID
}

func isHiddenPlanField(key string, hints map[string]ColumnHint) bool {
	if len(hints) == 0 || key == "" {
		return false
	}
	return hints[key].Hidden
}

func resolvePlanActionStatus(obj map[string]any, resolvedID string, cfg *PlanDisplayConfig, hints map[string]ColumnHint) (string, string) {
	if cfg != nil && strings.TrimSpace(cfg.StatusField) != "" {
		sf := strings.TrimSpace(cfg.StatusField)
		if isHiddenPlanField(sf, hints) {
			return "", ""
		}
		if v := cleanScalarString(obj[sf]); v != "" {
			return normalizePlanBadgeToken(v), sf
		}
	}
	sawHiddenStatus := false
	for _, k := range []string{"status", "decision", "operation", "op", "change", "kind"} {
		if isHiddenPlanField(k, hints) {
			if cleanScalarString(obj[k]) != "" {
				sawHiddenStatus = true
			}
			continue
		}
		if v := cleanScalarString(obj[k]); v != "" {
			return normalizePlanBadgeToken(v), k
		}
	}
	if !isHiddenPlanField("action", hints) {
		if actVal := cleanScalarString(obj["action"]); actVal != "" {
			if actVal != resolvedID || knownPlanStatusVerb[strings.ToLower(actVal)] {
				return normalizePlanBadgeToken(actVal), "action"
			}
		}
	} else if cleanScalarString(obj["action"]) != "" {
		sawHiddenStatus = true
	}
	if !isHiddenPlanField("skipped", hints) {
		if skipped, ok := obj["skipped"].(bool); ok && skipped {
			return "skip", "skipped"
		}
	} else if _, ok := obj["skipped"].(bool); ok {
		sawHiddenStatus = true
	}
	if !isHiddenPlanField("wouldRun", hints) {
		if wouldRun, ok := obj["wouldRun"].(bool); ok {
			if wouldRun {
				return "run", "wouldRun"
			}
			return "skip", "wouldRun"
		}
	} else if _, ok := obj["wouldRun"].(bool); ok {
		sawHiddenStatus = true
	}
	if sawHiddenStatus {
		return "", ""
	}
	return "run", ""
}

func normalizePlanBadgeToken(raw string) string {
	trimmed := strings.TrimSpace(raw)
	switch strings.ToLower(trimmed) {
	case "skipped":
		return "skip"
	case "no-op", "unchanged":
		return "noop"
	default:
		return strings.ToLower(trimmed)
	}
}

func resolvePlanSummary(obj map[string]any, cfg *PlanDisplayConfig, hints map[string]ColumnHint) string {
	if cfg != nil && strings.TrimSpace(cfg.SummaryField) != "" {
		sf := strings.TrimSpace(cfg.SummaryField)
		if isHiddenPlanField(sf, hints) {
			return ""
		}
		if s := cleanPlanMultilineText(obj[sf]); s != "" {
			return s
		}
	}
	for _, k := range []string{"whatIf", "what_if", "summary", "description", "message", "reason"} {
		if isHiddenPlanField(k, hints) {
			continue
		}
		if s := cleanPlanMultilineText(obj[k]); s != "" {
			return s
		}
	}
	return ""
}

func cleanPlanMultilineText(v any) string {
	if v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return cleanScalarString(v)
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(s, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, ln := range lines {
		t := strings.TrimSpace(EscapeControlChars(ln))
		if t != "" {
			cleaned = append(cleaned, t)
		}
	}
	return strings.Join(cleaned, " ")
}

func resolvePlanScalarField(obj map[string]any, explicitField string, hints map[string]ColumnHint, fallbacks ...string) string {
	if explicitField != "" {
		if isHiddenPlanField(explicitField, hints) {
			return ""
		}
		return cleanScalarString(obj[explicitField])
	}
	for _, k := range fallbacks {
		if isHiddenPlanField(k, hints) {
			continue
		}
		if s := cleanScalarString(obj[k]); s != "" {
			return s
		}
	}
	return ""
}

func resolvePlanDeferred(obj map[string]any, cfg *PlanDisplayConfig, hints map[string]ColumnHint) string {
	keys := []string{"deferred", "deferredInputs", "deferredReason"}
	if cfg != nil && strings.TrimSpace(cfg.DeferredField) != "" {
		keys = []string{strings.TrimSpace(cfg.DeferredField)}
	}
	for _, k := range keys {
		if isHiddenPlanField(k, hints) {
			continue
		}
		raw, exists := obj[k]
		if !exists || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case bool:
			if v {
				return "true"
			}
		case string:
			if s := strings.TrimSpace(EscapeControlChars(v)); s != "" {
				return s
			}
		default:
			if list := extractDepList(raw); len(list) > 0 {
				return strings.Join(list, ", ")
			}
			if s := cleanScalarString(raw); s != "" {
				return s
			}
		}
	}
	return ""
}

func resolvePlanInputs(obj map[string]any, cfg *PlanDisplayConfig, hints map[string]ColumnHint) (any, bool) {
	keys := []string{"inputs", "materializedInputs", "parameters"}
	if cfg != nil && strings.TrimSpace(cfg.InputsField) != "" {
		keys = []string{strings.TrimSpace(cfg.InputsField)}
	}
	for _, k := range keys {
		if isHiddenPlanField(k, hints) {
			continue
		}
		raw, exists := obj[k]
		if !exists || raw == nil {
			continue
		}
		if m, ok := coercePlanMap(raw); ok {
			if len(m) == 0 {
				continue
			}
			return m, true
		}
		rv := reflect.ValueOf(raw)
		if rv.IsValid() && (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array) {
			if rv.Len() == 0 {
				continue
			}
			return raw, true
		}
		if s, ok := raw.(string); ok && strings.TrimSpace(s) == "" {
			continue
		}
		return raw, true
	}
	return nil, false
}

func resolvePlanPhaseField(obj map[string]any, cfg *PlanDisplayConfig) (string, bool) {
	keys := []string{"phase", "stage"}
	if cfg != nil && strings.TrimSpace(cfg.PhaseField) != "" {
		keys = []string{strings.TrimSpace(cfg.PhaseField)}
	}
	for _, k := range keys {
		if raw, exists := obj[k]; exists && raw != nil {
			if s := cleanScalarString(raw); s != "" {
				return s, true
			}
		}
	}
	return "", false
}

func resolvePlanChildActions(
	obj map[string]any,
	parentSegs []PlanPathSeg,
	cfg *PlanDisplayConfig,
) (items []map[string]any, mapKeys []string, segs []PlanPathSeg, keyPath []string, ok bool) {
	if cfg != nil && strings.TrimSpace(cfg.ChildrenField) != "" {
		fp := strings.TrimSpace(cfg.ChildrenField)
		cand, segKeys, exists := lookupNestedField(obj, fp)
		if !exists || cand == nil {
			return nil, nil, nil, nil, false
		}
		nextSegs := append(clonePathSegs(parentSegs), keysToPathSegs(segKeys)...)
		if arr, isSlice := coercePlanObjectSlice(cand); isSlice && len(arr) > 0 {
			return arr, nil, nextSegs, segKeys, true
		}
		if objs, mKeys, isMap := coercePlanObjectMap(cand); isMap && len(objs) > 0 {
			return objs, mKeys, nextSegs, segKeys, true
		}
		return nil, nil, nil, nil, false
	}
	for _, k := range autoPlanChildKeys {
		cand, exists := obj[k]
		if !exists || cand == nil {
			continue
		}
		nextSegs := append(clonePathSegs(parentSegs), PlanPathSeg{Key: k})
		if arr, isSlice := coercePlanObjectSlice(cand); isSlice && len(arr) > 0 {
			return arr, nil, nextSegs, []string{k}, true
		}
		if objs, mKeys, isMap := coercePlanObjectMap(cand); isMap && len(objs) > 0 {
			// Only treat a child map as child actions if entries look like action objects,
			// avoiding false positives on arbitrary metadata maps.
			if sliceLooksLikePlanActions(objs, cfg) {
				return objs, mKeys, nextSegs, []string{k}, true
			}
		}
	}
	return nil, nil, nil, nil, false
}

func lookupPlanWarningValue(m map[string]any, cfg *PlanDisplayConfig, hints map[string]ColumnHint) any {
	if m == nil {
		return nil
	}
	field := "warnings"
	if cfg != nil && strings.TrimSpace(cfg.WarningsField) != "" {
		field = strings.TrimSpace(cfg.WarningsField)
	}
	if isHiddenPlanField(field, hints) {
		return nil
	}
	if field != "warnings" {
		v, _, _ := lookupNestedField(m, field)
		return v
	}
	return m["warnings"]
}

func extractPlanWarnings(raw any) []string {
	if raw == nil {
		return nil
	}
	var out []string
	switch v := raw.(type) {
	case string:
		if s := cleanPlanMultilineText(v); s != "" {
			out = append(out, s)
		}
	case []string:
		for _, elem := range v {
			if s := cleanPlanMultilineText(elem); s != "" {
				out = append(out, s)
			}
		}
	case []any:
		for _, elem := range v {
			if m, isMap := coercePlanMap(elem); isMap {
				msg := cleanPlanMultilineText(m["message"])
				if msg == "" {
					msg = cleanPlanMultilineText(m["warning"])
				}
				if msg == "" {
					msg = cleanPlanMultilineText(m["detail"])
				}
				target := cleanScalarString(m["action"])
				if target == "" {
					target = cleanScalarString(m["id"])
				}
				if msg != "" {
					if target != "" {
						out = append(out, target+": "+msg)
					} else {
						out = append(out, msg)
					}
				}
				continue
			}
			if s := cleanPlanMultilineText(elem); s != "" {
				out = append(out, s)
			}
		}
	default:
		rv := reflect.ValueOf(raw)
		if rv.IsValid() && (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array) {
			elems := make([]any, rv.Len())
			for i := range rv.Len() {
				elems[i] = rv.Index(i).Interface()
			}
			return extractPlanWarnings(elems)
		}
	}
	return out
}

func dedupeStrings(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, s := range items {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func omitNestedSearchPath(val any, path []string) (any, bool) {
	if len(path) == 0 {
		return nil, false
	}
	m, ok := coercePlanMap(val)
	if !ok {
		return val, true
	}
	cloned := make(map[string]any, len(m))
	for k, v := range m {
		if k == path[0] {
			if len(path) == 1 {
				continue
			}
			if subVal, keep := omitNestedSearchPath(v, path[1:]); keep {
				cloned[k] = subVal
			}
			continue
		}
		cloned[k] = v
	}
	if len(cloned) == 0 {
		return nil, false
	}
	return cloned, true
}

func buildPlanActionSearchText(
	id, label, status, summary, whenStr string,
	deps []string,
	deferred, fingerprint string,
	inputs any,
	rawObj map[string]any,
	childKeyPath []string,
	hints map[string]ColumnHint,
) string {
	var b strings.Builder
	for _, tok := range []string{id, label, status, summary, whenStr, deferred, fingerprint} {
		if tok != "" {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(tok)
		}
	}
	for _, dep := range deps {
		b.WriteByte(' ')
		b.WriteString(dep)
	}
	if inputs != nil {
		b.WriteByte(' ')
		b.WriteString(Stringify(inputs))
	}
	keys := make([]string, 0, len(rawObj))
	for k := range rawObj {
		if isHiddenPlanField(k, hints) {
			continue
		}
		if len(childKeyPath) == 1 && k == childKeyPath[0] {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		val := rawObj[k]
		if len(childKeyPath) > 1 && k == childKeyPath[0] {
			subVal, keep := omitNestedSearchPath(val, childKeyPath[1:])
			if !keep {
				continue
			}
			val = subVal
		}
		b.WriteByte(' ')
		b.WriteString(k)
		b.WriteByte(' ')
		b.WriteString(Stringify(val))
	}
	return b.String()
}

func computePlanStages(actions []PlanAction, cfg *PlanDisplayConfig) []PlanStage {
	if len(actions) == 0 {
		return nil
	}

	// Preserve input declaration order as tiebreaker when no dependencies exist,
	// while using Kahn's algorithm whenever dependsOn edges or explicit phases are present.
	hasAnyDeps := false
	hasAnyExplicitPhase := false
	for _, a := range actions {
		if len(a.DependsOn) > 0 {
			hasAnyDeps = true
		}
		if a.HasPhase {
			hasAnyExplicitPhase = true
		}
	}
	if !hasAnyDeps && !hasAnyExplicitPhase {
		return []PlanStage{
			{
				Name:    "Phase 1",
				Actions: actions,
			},
		}
	}

	byID := make(map[string]PlanAction, len(actions))
	orderIdx := make(map[string]int, len(actions))
	allIDs := make([]string, 0, len(actions))
	// Also map RawID -> canonical ID when unique so dependsOn references match.
	rawToID := make(map[string]string, len(actions))
	for idx, a := range actions {
		byID[a.ID] = a
		orderIdx[a.ID] = idx
		allIDs = append(allIDs, a.ID)
		if _, exists := rawToID[a.RawID]; !exists {
			rawToID[a.RawID] = a.ID
		}
	}

	sortByInputOrder := func(ids []string) {
		sort.Slice(ids, func(i, j int) bool {
			if orderIdx[ids[i]] != orderIdx[ids[j]] {
				return orderIdx[ids[i]] < orderIdx[ids[j]]
			}
			return ids[i] < ids[j]
		})
	}

	inDegree := make(map[string]int, len(actions))
	dependents := make(map[string][]string, len(actions))
	for _, id := range allIDs {
		inDegree[id] = 0
	}
	for _, id := range allIDs {
		a := byID[id]
		for _, dep := range a.DependsOn {
			targetID := dep
			if _, exists := byID[targetID]; !exists {
				if mapped, ok := rawToID[dep]; ok {
					targetID = mapped
				} else {
					continue
				}
			}
			inDegree[id]++
			if targetID != id {
				dependents[targetID] = append(dependents[targetID], id)
			}
		}
	}

	var kahnWaves [][]string
	scheduled := make(map[string]bool, len(actions))
	topoLevel := make(map[string]int, len(actions))

	var currentWave []string
	for _, id := range allIDs {
		if inDegree[id] == 0 {
			currentWave = append(currentWave, id)
		}
	}
	sortByInputOrder(currentWave)

	level := 0
	for len(currentWave) > 0 {
		kahnWaves = append(kahnWaves, currentWave)
		var nextWave []string
		for _, id := range currentWave {
			scheduled[id] = true
			topoLevel[id] = level
			for _, child := range dependents[id] {
				inDegree[child]--
				if inDegree[child] == 0 {
					nextWave = append(nextWave, child)
				}
			}
		}
		sortByInputOrder(nextWave)
		currentWave = nextWave
		level++
	}

	var cycleActions []PlanAction
	for _, id := range allIDs {
		if !scheduled[id] {
			ca := byID[id]
			ca.IsCycle = true
			cycleActions = append(cycleActions, ca)
		}
	}

	useExplicitPhase := false
	for _, id := range allIDs {
		if scheduled[id] && byID[id].HasPhase {
			useExplicitPhase = true
			break
		}
	}
	_ = cfg

	var stages []PlanStage
	if useExplicitPhase {
		stages = buildExplicitPlanStages(allIDs, scheduled, byID, topoLevel, orderIdx)
	} else {
		stages = make([]PlanStage, 0, len(kahnWaves))
		for i, wave := range kahnWaves {
			stageActs := make([]PlanAction, 0, len(wave))
			for _, id := range wave {
				stageActs = append(stageActs, byID[id])
			}
			stages = append(stages, PlanStage{
				Name:    fmt.Sprintf("Phase %d", i+1),
				Actions: stageActs,
			})
		}
	}

	if len(cycleActions) > 0 {
		stages = append(stages, PlanStage{
			Name:    cycleStageLabel,
			IsCycle: true,
			Actions: cycleActions,
		})
	}

	return stages
}

type explicitPlanPhaseBucket struct {
	key      string
	label    string
	hasNum   bool
	numVal   int
	minTopo  int
	minOrder int
	actions  []PlanAction
}

func buildExplicitPlanStages(
	allIDs []string,
	scheduled map[string]bool,
	byID map[string]PlanAction,
	topoLevel map[string]int,
	orderIdx map[string]int,
) []PlanStage {
	buckets := make(map[string]*explicitPlanPhaseBucket)
	for _, id := range allIDs {
		if !scheduled[id] {
			continue
		}
		a := byID[id]
		raw := a.PhaseRaw
		if !a.HasPhase || raw == "" {
			raw = strconv.Itoa(topoLevel[id] + 1)
		}
		key, label, num, hasNum := normalizeExplicitPhaseLabel(raw)
		b, exists := buckets[key]
		if !exists {
			b = &explicitPlanPhaseBucket{
				key:      key,
				label:    label,
				hasNum:   hasNum,
				numVal:   num,
				minTopo:  topoLevel[id],
				minOrder: orderIdx[id],
			}
			buckets[key] = b
		} else {
			if topoLevel[id] < b.minTopo {
				b.minTopo = topoLevel[id]
			}
			if orderIdx[id] < b.minOrder {
				b.minOrder = orderIdx[id]
			}
		}
		b.actions = append(b.actions, a)
	}

	ordered := make([]*explicitPlanPhaseBucket, 0, len(buckets))
	for _, b := range buckets {
		ordered = append(ordered, b)
	}
	sort.Slice(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		aRank := a.minTopo + 1
		if a.hasNum {
			aRank = a.numVal
		}
		bRank := b.minTopo + 1
		if b.hasNum {
			bRank = b.numVal
		}
		if aRank != bRank {
			return aRank < bRank
		}
		if a.hasNum != b.hasNum {
			return a.hasNum
		}
		if a.minOrder != b.minOrder {
			return a.minOrder < b.minOrder
		}
		return a.label < b.label
	})

	stages := make([]PlanStage, 0, len(ordered))
	for _, b := range ordered {
		stages = append(stages, PlanStage{
			Name:    b.label,
			Actions: b.actions,
		})
	}
	return stages
}

func finalizeExecutionPlan(stages []PlanStage, warnings []string) ExecutionPlan {
	flatIdx := 0
	var assignFlat func(items []PlanAction)
	assignFlat = func(items []PlanAction) {
		for i := range items {
			items[i].FlatIndex = flatIdx
			flatIdx++
			if len(items[i].Children) > 0 {
				assignFlat(items[i].Children)
			}
		}
	}
	for si := range stages {
		assignFlat(stages[si].Actions)
	}
	return ExecutionPlan{
		Stages:       stages,
		Warnings:     warnings,
		TotalActions: flatIdx,
	}
}

func countPlanActions(items []PlanAction) int {
	total := 0
	for _, a := range items {
		total++
		total += countPlanActions(a.Children)
	}
	return total
}

// RenderExecutionPlanWith renders an ExecutionPlan with semantic status badges,
// wrapped summaries, dim metadata, optional materialized inputs, recursive child
// actions, and a styled trailing Warnings section. It also returns 0-based inclusive
// [startLine, endLine] ranges per action ID for interactive viewport scrolling.
func RenderExecutionPlanWith(plan ExecutionPlan, opts PlanOptions, styles RenderStyles) (rendered string, lineRanges map[string][2]int) {
	lineRanges = make(map[string][2]int, plan.TotalActions)
	availWidth := opts.Width
	if availWidth <= 0 {
		availWidth = defaultPlanWidth
	}
	if availWidth < 12 {
		availWidth = 12
	}

	if len(plan.Stages) == 0 && len(plan.Warnings) == 0 {
		return truncate(EscapeControlChars("  (empty)"), availWidth) + "\n", lineRanges
	}

	showInputs := opts.Config.EffectiveShowInputs()
	maxInputLines := opts.Config.EffectiveMaxInputLines()

	var lines []string
	maxIndent := max(availWidth/2-4, 0)
	indentCols := func(cols int) string {
		if cols > maxIndent {
			cols = maxIndent
		}
		return strings.Repeat(" ", cols)
	}

	var renderAction func(a PlanAction, baseIndent int)
	renderAction = func(a PlanAction, baseIndent int) {
		startLine := len(lines)
		isSelected := opts.SelectedID != "" && a.ID == opts.SelectedID

		prefixPlain := indentCols(baseIndent)
		if isSelected {
			if len(prefixPlain) >= 2 {
				prefixPlain = prefixPlain[:len(prefixPlain)-2] + "▸ "
			} else {
				prefixPlain = "▸ "
			}
		}
		prefixW := runewidth.StringWidth(prefixPlain)

		badgePlain := ""
		if a.Status != "" {
			badgePlain = "[" + a.Status + "] "
		}
		badgeW := runewidth.StringWidth(badgePlain)

		// Build header + wrapped summary lines.
		firstAvail := max(availWidth-prefixW-badgeW, 6)
		contIndent := indentCols(baseIndent + 2)
		contW := max(availWidth-runewidth.StringWidth(contIndent), 6)

		labelClean := EscapeControlChars(a.Label)
		summaryClean := EscapeControlChars(a.Summary)

		stylePrefix := func() string {
			if opts.NoColor || !isSelected {
				return prefixPlain
			}
			return styles.Key.Bold(true).Render(prefixPlain)
		}
		styleBadge := func() string {
			if badgePlain == "" {
				return ""
			}
			if opts.NoColor {
				return "[" + a.Status + "]" + " "
			}
			return planBadgeStyle(a.Status, a.IsCycle, styles).Render("["+a.Status+"]") + " "
		}
		styleLabel := func(lbl string) string {
			if opts.NoColor {
				return lbl
			}
			st := styles.Key.Bold(true)
			if isSelected {
				st = styles.Header
			} else if isDimPlanStatus(a.Status) {
				st = styles.DebugColor.Bold(true)
			}
			return st.Render(lbl)
		}
		styleSummary := func(txt string) string {
			if opts.NoColor {
				return txt
			}
			if isDimPlanStatus(a.Status) {
				return styles.DebugColor.Render(txt)
			}
			return styles.Value.Render(txt)
		}

		if summaryClean == "" {
			wrappedLbl := wrapPlainPlanText(labelClean, firstAvail, contW)
			for idx, seg := range wrappedLbl {
				if idx == 0 {
					lines = append(lines, clampPlanLineWidth(stylePrefix()+styleBadge()+styleLabel(seg), availWidth, opts.NoColor))
				} else {
					lines = append(lines, clampPlanLineWidth(contIndent+styleLabel(seg), availWidth, opts.NoColor))
				}
			}
		} else {
			lblW := runewidth.StringWidth(labelClean)
			// Place summary inline after "label: " when enough columns remain on line 1;
			// otherwise emit label on line 1 and wrap summary underneath.
			if lblW+2+10 <= firstAvail {
				inlineFirstW := firstAvail - lblW - 2
				sumLines := wrapPlainPlanText(summaryClean, inlineFirstW, contW)
				sep := ": "
				if !opts.NoColor {
					sep = styles.Separator.Render(": ")
				}
				lines = append(lines, clampPlanLineWidth(stylePrefix()+styleBadge()+styleLabel(labelClean)+sep+styleSummary(sumLines[0]), availWidth, opts.NoColor))
				for _, sl := range sumLines[1:] {
					lines = append(lines, clampPlanLineWidth(contIndent+styleSummary(sl), availWidth, opts.NoColor))
				}
			} else {
				for idx, seg := range wrapPlainPlanText(labelClean, firstAvail, contW) {
					if idx == 0 {
						lines = append(lines, clampPlanLineWidth(stylePrefix()+styleBadge()+styleLabel(seg), availWidth, opts.NoColor))
					} else {
						lines = append(lines, clampPlanLineWidth(contIndent+styleLabel(seg), availWidth, opts.NoColor))
					}
				}
				for _, sl := range wrapPlainPlanText(summaryClean, contW, contW) {
					lines = append(lines, clampPlanLineWidth(contIndent+styleSummary(sl), availWidth, opts.NoColor))
				}
			}
		}

		// Dim metadata annotations: when, dependsOn, deferred, fingerprint.
		emitMeta := func(metaKey, metaVal string) {
			if metaVal == "" {
				return
			}
			metaText := metaKey + ": " + EscapeControlChars(metaVal)
			subContW := max(contW-2, 4)
			wrapped := wrapPlainPlanText(metaText, contW, subContW)
			for idx, ml := range wrapped {
				ind := contIndent
				if idx > 0 && contW > 6 {
					ind = contIndent + "  "
				}
				if !opts.NoColor {
					ml = styles.DebugColor.Render(ml)
				}
				lines = append(lines, clampPlanLineWidth(ind+ml, availWidth, opts.NoColor))
			}
		}

		emitMeta("when", a.When)
		if len(a.DependsOn) > 0 && !a.DependsOnHidden {
			emitMeta("dependsOn", strings.Join(a.DependsOn, ", "))
		}
		emitMeta("deferred", a.Deferred)
		emitMeta("fingerprint", a.Fingerprint)

		// Optional materialized inputs subtree.
		if showInputs && a.HasInputs {
			hdr := "inputs:"
			if !opts.NoColor {
				hdr = styles.DebugColor.Render(hdr)
			}
			lines = append(lines, clampPlanLineWidth(contIndent+hdr, availWidth, opts.NoColor))

			inputIndent := indentCols(baseIndent + 4)
			inAvail := max(availWidth-runewidth.StringWidth(inputIndent), 6)
			inLines := RenderPlanInputsLines(a.Inputs, inAvail, maxInputLines, opts.NoColor, styles)
			for _, il := range inLines {
				lines = append(lines, clampPlanLineWidth(inputIndent+il, availWidth, opts.NoColor))
			}
		}

		endLine := max(startLine, len(lines)-1)
		lineRanges[a.ID] = [2]int{startLine, endLine}

		// Recursive child actions.
		for _, child := range a.Children {
			renderAction(child, baseIndent+2)
		}
	}

	for sIdx, stage := range plan.Stages {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		stageTitle := EscapeControlChars(stage.Name)
		if stage.IsCycle {
			stageTitle = "⚠ " + stageTitle
		}
		if runewidth.StringWidth(stageTitle) > availWidth {
			stageTitle = truncatePlainRunes(stageTitle, availWidth)
		}
		ruleLen := min(max(runewidth.StringWidth(stageTitle), 7), availWidth)
		rule := strings.Repeat("─", ruleLen)

		if opts.NoColor {
			lines = append(lines, stageTitle)
			lines = append(lines, rule)
		} else {
			hdrStyle := styles.Header.UnsetBackground()
			if stage.IsCycle {
				hdrStyle = styles.StatusError.Bold(true)
			}
			lines = append(lines, hdrStyle.Render(stageTitle))
			lines = append(lines, styles.Separator.Render(rule))
		}

		for aIdx, act := range stage.Actions {
			if aIdx > 0 && (act.HasInputs && showInputs || len(act.Children) > 0 || (stage.Actions[aIdx-1].HasInputs && showInputs) || len(stage.Actions[aIdx-1].Children) > 0) {
				lines = append(lines, "")
			}
			renderAction(act, 2)
		}
		_ = sIdx
	}

	if len(plan.Warnings) > 0 {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		warnHdr := "Warnings"
		warnRule := strings.Repeat("─", min(8, availWidth))
		if opts.NoColor {
			lines = append(lines, warnHdr)
			lines = append(lines, warnRule)
		} else {
			lines = append(lines, styles.StatusColor.Bold(true).Render(warnHdr))
			lines = append(lines, styles.Separator.Render(warnRule))
		}

		bulletPlain := "  ! "
		contPlain := "    "
		wAvail := max(availWidth-runewidth.StringWidth(bulletPlain), 6)
		for _, w := range plan.Warnings {
			wrapped := wrapPlainPlanText(EscapeControlChars(w), wAvail, wAvail)
			for idx, wl := range wrapped {
				if opts.NoColor {
					if idx == 0 {
						lines = append(lines, clampPlanLineWidth(bulletPlain+wl, availWidth, true))
					} else {
						lines = append(lines, clampPlanLineWidth(contPlain+wl, availWidth, true))
					}
				} else {
					if idx == 0 {
						lines = append(lines, clampPlanLineWidth("  "+styles.StatusColor.Bold(true).Render("! ")+styles.StatusColor.Render(wl), availWidth, false))
					} else {
						lines = append(lines, clampPlanLineWidth(contPlain+styles.StatusColor.Render(wl), availWidth, false))
					}
				}
			}
		}
	}

	return strings.Join(lines, "\n") + "\n", lineRanges
}

// RenderPlanInputsLines formats materialized action inputs as a width-wrapped,
// NoColor-safe recursive key/value tree, capping output at maxLines when maxLines > 0.
func RenderPlanInputsLines(inputs any, width int, maxLines int, noColor bool, styles RenderStyles) []string {
	if inputs == nil {
		return nil
	}
	if width < 6 {
		width = 6
	}
	var all []string
	visited := make(map[ContainerIdentity]bool)
	renderPlanInputValue(&all, inputs, 0, width, noColor, styles, visited)
	for i, line := range all {
		all[i] = clampPlanLineWidth(line, width, noColor)
	}

	if maxLines > 0 && len(all) > maxLines {
		rem := len(all) - maxLines
		trimmed := make([]string, 0, len(all))
		trimmed = append(trimmed, all[:maxLines]...)
		notice := fmt.Sprintf("... (%d more lines)", rem)
		if !noColor {
			notice = styles.DebugColor.Render(notice)
		}
		return append(trimmed, clampPlanLineWidth(notice, width, noColor))
	}
	return all
}

func renderPlanInputValue(
	out *[]string,
	val any,
	depth int,
	width int,
	noColor bool,
	styles RenderStyles,
	visited map[ContainerIdentity]bool,
) {
	if val == nil {
		return
	}
	if depth > maxPlanInputTreeDepth {
		ind := strings.Repeat("  ", min(depth, 4))
		msg := "..."
		if !noColor {
			msg = styles.DebugColor.Render(msg)
		}
		*out = append(*out, ind+msg)
		return
	}

	if id, hasID := ActiveContainerIdentity(val); hasID {
		if visited[id] {
			ind := strings.Repeat("  ", min(depth, 4))
			msg := "(cyclic)"
			if !noColor {
				msg = styles.DebugColor.Render(msg)
			}
			*out = append(*out, ind+msg)
			return
		}
		visited[id] = true
		defer delete(visited, id)
	}

	indCols := min(depth*2, max(width/2-2, 0))
	ind := strings.Repeat(" ", indCols)
	avail := max(width-indCols, 4)

	if m, isMap := coercePlanMap(val); isMap {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := m[k]
			cleanK := EscapeControlChars(k)
			if subMap, ok := coercePlanMap(v); ok && len(subMap) > 0 {
				line := cleanK + ":"
				if !noColor {
					line = styles.Key.Render(cleanK) + styles.Separator.Render(":")
				}
				*out = append(*out, ind+line)
				renderPlanInputValue(out, subMap, depth+1, width, noColor, styles, visited)
				continue
			}
			if subSlice, isSubSlice := coerceAnySlice(v); isSubSlice && len(subSlice) > 0 && sliceHasCompositeElement(subSlice) {
				line := cleanK + ":"
				if !noColor {
					line = styles.Key.Render(cleanK) + styles.Separator.Render(":")
				}
				*out = append(*out, ind+line)
				renderPlanInputValue(out, subSlice, depth+1, width, noColor, styles, visited)
				continue
			}
			valStr := formatPlanInputScalar(v)
			emitPlanKeyValLine(out, ind, avail, cleanK, valStr, noColor, styles)
		}
		return
	}

	if arr, isSlice := coerceAnySlice(val); isSlice {
		for idx, elem := range arr {
			if subMap, ok := coercePlanMap(elem); ok && len(subMap) > 0 {
				hdr := fmt.Sprintf("[%d]:", idx)
				if !noColor {
					hdr = styles.DebugColor.Render(hdr)
				}
				*out = append(*out, ind+hdr)
				renderPlanInputValue(out, subMap, depth+1, width, noColor, styles, visited)
				continue
			}
			bullet := "- "
			bAvail := max(avail-2, 4)
			for wIdx, wl := range wrapPlainPlanText(formatPlanInputScalar(elem), bAvail, bAvail) {
				if noColor {
					if wIdx == 0 {
						*out = append(*out, ind+bullet+wl)
					} else {
						*out = append(*out, ind+"  "+wl)
					}
				} else {
					if wIdx == 0 {
						*out = append(*out, ind+styles.Separator.Render(bullet)+styles.Value.Render(wl))
					} else {
						*out = append(*out, ind+"  "+styles.Value.Render(wl))
					}
				}
			}
		}
		return
	}

	for _, wl := range wrapPlainPlanText(formatPlanInputScalar(val), avail, avail) {
		if !noColor {
			wl = styles.Value.Render(wl)
		}
		*out = append(*out, ind+wl)
	}
}

func emitPlanKeyValLine(
	out *[]string,
	ind string,
	avail int,
	cleanK string,
	valStr string,
	noColor bool,
	styles RenderStyles,
) {
	kw := runewidth.StringWidth(cleanK) + 2
	if kw+4 <= avail {
		vAvail := avail - kw
		contW := max(avail-2, 4)
		wrapped := wrapPlainPlanText(valStr, vAvail, contW)
		for idx, wl := range wrapped {
			if idx == 0 {
				if noColor {
					*out = append(*out, ind+cleanK+": "+wl)
				} else {
					*out = append(*out, ind+styles.Key.Render(cleanK)+styles.Separator.Render(": ")+styles.Value.Render(wl))
				}
			} else {
				if noColor {
					*out = append(*out, ind+"  "+wl)
				} else {
					*out = append(*out, ind+"  "+styles.Value.Render(wl))
				}
			}
		}
		return
	}
	if noColor {
		*out = append(*out, ind+cleanK+":")
	} else {
		*out = append(*out, ind+styles.Key.Render(cleanK)+styles.Separator.Render(":"))
	}
	contW := max(avail-2, 4)
	for _, wl := range wrapPlainPlanText(valStr, contW, contW) {
		if noColor {
			*out = append(*out, ind+"  "+wl)
		} else {
			*out = append(*out, ind+"  "+styles.Value.Render(wl))
		}
	}
}

func formatPlanInputScalar(v any) string {
	if v == nil {
		return "null"
	}
	switch t := v.(type) {
	case string:
		if t == "" {
			return `""`
		}
		return EscapeControlChars(t)
	case json.Number:
		return t.String()
	default:
		return EscapeControlChars(Stringify(v))
	}
}

func coerceAnySlice(v any) ([]any, bool) {
	if v == nil {
		return nil, false
	}
	if arr, ok := v.([]any); ok {
		return arr, true
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, false
	}
	if rv.Type().Elem().Kind() == reflect.Uint8 {
		return nil, false
	}
	out := make([]any, rv.Len())
	for i := range rv.Len() {
		out[i] = rv.Index(i).Interface()
	}
	return out, true
}

func sliceHasCompositeElement(arr []any) bool {
	for _, elem := range arr {
		if _, ok := coercePlanMap(elem); ok {
			return true
		}
		if _, ok := coerceAnySlice(elem); ok {
			return true
		}
	}
	return false
}

func planBadgeStyle(status string, isCycle bool, styles RenderStyles) lipgloss.Style {
	if isCycle {
		return styles.StatusError.Bold(true)
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "run", "execute", "apply", "create", "add":
		return styles.StatusSuccess.Bold(true)
	case "update", "modify", "change", "replace", "recreate", "pending", "planned", "defer", "deferred":
		return styles.StatusColor.Bold(true)
	case "delete", "destroy", "remove", "fail", "failed", "error":
		return styles.StatusError.Bold(true)
	case "skip", "skipped", "noop", "no-op", "unchanged":
		return styles.DebugColor
	default:
		return StatusStyleForValue(status, styles).Bold(true)
	}
}

func isDimPlanStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "skip", "skipped", "noop", "no-op", "unchanged":
		return true
	default:
		return false
	}
}

func wrapPlainPlanText(text string, firstWidth, contWidth int) []string {
	if firstWidth < 1 {
		firstWidth = 1
	}
	if contWidth < 1 {
		contWidth = 1
	}
	if runewidth.StringWidth(text) <= firstWidth {
		return []string{text}
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	cur := ""
	limit := firstWidth
	for _, word := range words {
		if runewidth.StringWidth(word) > limit {
			if cur != "" {
				lines = append(lines, cur)
				cur = ""
				limit = contWidth
			}
			for _, ch := range hardSplitPlanRunes(word, limit) {
				lines = append(lines, ch)
				limit = contWidth
			}
			continue
		}
		if cur == "" {
			cur = word
			continue
		}
		cand := cur + " " + word
		if runewidth.StringWidth(cand) > limit {
			lines = append(lines, cur)
			cur = word
			limit = contWidth
		} else {
			cur = cand
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

func hardSplitPlanRunes(s string, width int) []string {
	if width < 1 {
		return []string{s}
	}
	var out []string
	var b strings.Builder
	curW := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if curW+rw > width && curW > 0 {
			out = append(out, b.String())
			b.Reset()
			curW = 0
		}
		b.WriteRune(r)
		curW += rw
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}

func truncatePlainRunes(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= maxWidth {
		return s
	}
	if maxWidth <= 3 {
		return runewidth.Truncate(s, maxWidth, "")
	}
	return runewidth.Truncate(s, maxWidth, "...")
}

func clampPlanLineWidth(line string, maxWidth int, noColor bool) string {
	if maxWidth <= 0 || lipgloss.Width(line) <= maxWidth {
		return line
	}
	if noColor {
		return truncatePlainRunes(line, maxWidth)
	}
	if maxWidth <= 3 {
		return ansi.Truncate(line, maxWidth, "")
	}
	return ansi.Truncate(line, maxWidth, "...")
}

func keysToPathSegs(keys []string) []PlanPathSeg {
	if len(keys) == 0 {
		return nil
	}
	segs := make([]PlanPathSeg, len(keys))
	for i, k := range keys {
		segs[i] = PlanPathSeg{Key: k}
	}
	return segs
}

func clonePathSegs(segs []PlanPathSeg) []PlanPathSeg {
	if len(segs) == 0 {
		return nil
	}
	out := make([]PlanPathSeg, len(segs))
	copy(out, segs)
	return out
}

func coercePlanMap(v any) (map[string]any, bool) {
	if m, ok := coerceStringMap(v); ok {
		return m, true
	}
	if v == nil {
		return nil, false
	}
	if _, ok := v.(fmt.Stringer); ok {
		return nil, false
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, false
		}
		if rv.Kind() == reflect.Pointer {
			if _, ok := rv.Interface().(fmt.Stringer); ok {
				return nil, false
			}
		}
		rv = rv.Elem()
	}
	if _, ok := rv.Interface().(fmt.Stringer); ok {
		return nil, false
	}
	if rv.Kind() != reflect.Struct {
		return nil, false
	}
	return structToPlanMap(rv, make(map[uintptr]bool)), true
}

func structToPlanMap(rv reflect.Value, visited map[uintptr]bool) map[string]any {
	rt := rv.Type()
	out := make(map[string]any, rt.NumField())
	for i := range rt.NumField() {
		sf := rt.Field(i)
		if !sf.IsExported() {
			continue
		}
		if sf.Anonymous && sf.Type.Kind() == reflect.Struct {
			maps.Copy(out, structToPlanMap(rv.Field(i), visited))
			continue
		}
		name, skip, omitEmpty := planStructFieldMeta(sf)
		if skip || name == "" {
			continue
		}
		fv := rv.Field(i)
		if omitEmpty && fv.IsZero() {
			continue
		}
		out[name] = normalizePlanFieldValue(fv, visited)
	}
	return out
}

func normalizePlanFieldValue(fv reflect.Value, visited map[uintptr]bool) any {
	for fv.Kind() == reflect.Pointer || fv.Kind() == reflect.Interface {
		if fv.IsNil() {
			return nil
		}
		if fv.Kind() == reflect.Pointer {
			if _, ok := fv.Interface().(fmt.Stringer); ok {
				return fv.Interface()
			}
			ptr := fv.Pointer()
			if ptr != 0 {
				if visited[ptr] {
					return nil
				}
				visited[ptr] = true
				defer delete(visited, ptr)
			}
		}
		fv = fv.Elem()
	}
	if _, ok := fv.Interface().(fmt.Stringer); ok {
		return fv.Interface()
	}
	switch fv.Kind() { //nolint:exhaustive // scalars return directly
	case reflect.Struct:
		return structToPlanMap(fv, visited)
	case reflect.Slice, reflect.Array:
		if fv.Type().Elem().Kind() == reflect.Uint8 {
			return fv.Interface()
		}
		out := make([]any, fv.Len())
		for i := range fv.Len() {
			out[i] = normalizePlanFieldValue(fv.Index(i), visited)
		}
		return out
	case reflect.Map:
		if fv.Type().Key().Kind() != reflect.String {
			return fv.Interface()
		}
		out := make(map[string]any, fv.Len())
		iter := fv.MapRange()
		for iter.Next() {
			out[iter.Key().String()] = normalizePlanFieldValue(iter.Value(), visited)
		}
		return out
	default:
		return fv.Interface()
	}
}

func planStructFieldMeta(sf reflect.StructField) (name string, skip bool, omitEmpty bool) {
	for _, tagName := range []string{"json", "yaml"} {
		if tag, ok := sf.Tag.Lookup(tagName); ok {
			parts := strings.Split(tag, ",")
			n := strings.TrimSpace(parts[0])
			if n == "-" {
				return "", true, false
			}
			for _, opt := range parts[1:] {
				if strings.TrimSpace(opt) == "omitempty" {
					omitEmpty = true
				}
			}
			if n != "" {
				return n, false, omitEmpty
			}
		}
	}
	if sf.Name == "" {
		return "", true, false
	}
	runes := []rune(sf.Name)
	runes[0] = unicode.ToLower(runes[0])
	return string(runes), false, omitEmpty
}

func coercePlanObjectSlice(v any) ([]map[string]any, bool) {
	elems, ok := coerceAnySlice(v)
	if !ok {
		return nil, false
	}
	out := make([]map[string]any, 0, len(elems))
	for _, elem := range elems {
		m, isMap := coercePlanMap(elem)
		if !isMap {
			return nil, false
		}
		out = append(out, m)
	}
	return out, true
}

func coercePlanObjectMap(v any) (objs []map[string]any, keys []string, ok bool) {
	m, isMap := coercePlanMap(v)
	if !isMap {
		return nil, nil, false
	}
	if len(m) == 0 {
		return []map[string]any{}, []string{}, true
	}
	keys = make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	objs = make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		sub, subOK := coercePlanMap(m[k])
		if !subOK {
			return nil, nil, false
		}
		objs = append(objs, sub)
	}
	return objs, keys, true
}

// FilterPlanNodeWhere applies a per-action CEL filter callback across a direct
// action slice or wrapped execution plan object (preserving root warnings and
// phase/action wrapper fields, and recursively filtering child actions).
func FilterPlanNodeWhere(
	node any,
	cfg *PlanDisplayConfig,
	explicitSchema bool,
	eval func(items []any) ([]any, error),
) (any, bool, error) {
	if eval == nil {
		return nil, false, nil
	}
	if items, isSlice := coercePlanObjectSlice(node); isSlice {
		if !IsPlanCollection(node, cfg, explicitSchema) {
			return nil, false, nil
		}
		if len(items) == 0 {
			return []any{}, true, nil
		}
		if sliceLooksLikePhaseList(items, cfg) {
			filteredPhases := make([]any, 0, len(items))
			for _, pObj := range items {
				updatedPhase, matchedCount, err := filterSinglePhaseMapWhere(pObj, cfg, eval)
				if err != nil {
					return nil, true, err
				}
				if matchedCount > 0 {
					filteredPhases = append(filteredPhases, updatedPhase)
				}
			}
			return filteredPhases, true, nil
		}
		filteredSlice, err := filterActionSliceWhere(items, cfg, eval)
		if err != nil {
			return nil, true, err
		}
		return filteredSlice, true, nil
	}

	rootMap, isMap := coercePlanMap(node)
	if !isMap || len(rootMap) == 0 {
		return nil, false, nil
	}

	// 1. Pre-grouped phases on rootMap.
	if phaseObjs, phaseSegs, foundPhases := resolvePlanPhasesFromMap(rootMap, cfg); foundPhases && len(phaseSegs) > 0 {
		filteredPhases := make([]any, 0, len(phaseObjs))
		for _, pObj := range phaseObjs {
			updatedPhase, matchedCount, err := filterSinglePhaseMapWhere(pObj, cfg, eval)
			if err != nil {
				return nil, true, err
			}
			if matchedCount > 0 {
				filteredPhases = append(filteredPhases, updatedPhase)
			}
		}
		cloned := setNestedFieldCopy(rootMap, phaseSegs, filteredPhases)
		return cloned, true, nil
	}

	// 2. Nested "plan" wrapper object.
	if cfg == nil || (strings.TrimSpace(cfg.PhasesField) == "" && strings.TrimSpace(cfg.ActionsField) == "") {
		if innerPlan, isInnerMap := coercePlanMap(rootMap["plan"]); isInnerMap && len(innerPlan) > 0 {
			filteredInner, handled, err := FilterPlanNodeWhere(innerPlan, cfg, explicitSchema, eval)
			if err != nil {
				return nil, true, err
			}
			if handled {
				cloned := make(map[string]any, len(rootMap))
				maps.Copy(cloned, rootMap)
				cloned["plan"] = filteredInner
				return cloned, true, nil
			}
		}
	}

	// 3. Action collection wrapper or map-keyed actions on rootMap.
	col, found := resolvePlanActionCollectionFromMap(rootMap, cfg, explicitSchema)
	if !found {
		return nil, false, nil
	}

	if col.mapKeys != nil {
		filteredMap, err := filterObjectMapWhere(col.items, col.mapKeys, cfg, eval)
		if err != nil {
			return nil, true, err
		}
		if len(col.prefixSegs) == 0 {
			return filteredMap, true, nil
		}
		return setNestedFieldCopy(rootMap, col.prefixSegs, filteredMap), true, nil
	}

	filteredSlice, err := filterActionSliceWhere(col.items, cfg, eval)
	if err != nil {
		return nil, true, err
	}
	return setNestedFieldCopy(rootMap, col.prefixSegs, filteredSlice), true, nil
}

func filterSinglePhaseMapWhere(
	pObj map[string]any,
	cfg *PlanDisplayConfig,
	eval func(items []any) ([]any, error),
) (map[string]any, int, error) {
	col, found := resolvePhaseActions(pObj, nil, cfg)
	if !found {
		return pObj, 0, nil
	}
	if col.mapKeys != nil {
		fm, err := filterObjectMapWhere(col.items, col.mapKeys, cfg, eval)
		if err != nil {
			return nil, 0, err
		}
		return setNestedFieldCopy(pObj, col.prefixSegs, fm), len(fm), nil
	}
	fs, err := filterActionSliceWhere(col.items, cfg, eval)
	if err != nil {
		return nil, 0, err
	}
	return setNestedFieldCopy(pObj, col.prefixSegs, fs), len(fs), nil
}

func filterActionSliceWhere(
	items []map[string]any,
	cfg *PlanDisplayConfig,
	eval func(items []any) ([]any, error),
) ([]any, error) {
	hasAnyChildren := false
	for _, it := range items {
		if childItems, _, _, _, ok := resolvePlanChildActions(it, nil, cfg); ok && len(childItems) > 0 {
			hasAnyChildren = true
			break
		}
	}
	if !hasAnyChildren {
		anySlice := make([]any, len(items))
		for i, it := range items {
			anySlice[i] = it
		}
		return eval(anySlice)
	}

	out := make([]any, 0, len(items))
	for _, it := range items {
		matchedSelf, err := eval([]any{it})
		if err != nil {
			return nil, err
		}
		selfOK := len(matchedSelf) > 0
		childItems, childKeys, childSegs, _, hasChildren := resolvePlanChildActions(it, nil, cfg)
		if !hasChildren || len(childItems) == 0 {
			if selfOK {
				out = append(out, it)
			}
			continue
		}
		if childKeys != nil {
			fm, cErr := filterObjectMapWhere(childItems, childKeys, cfg, eval)
			if cErr != nil {
				return nil, cErr
			}
			if selfOK || len(fm) > 0 {
				out = append(out, setNestedFieldCopy(it, childSegs, fm))
			}
		} else {
			fs, cErr := filterActionSliceWhere(childItems, cfg, eval)
			if cErr != nil {
				return nil, cErr
			}
			if selfOK || len(fs) > 0 {
				out = append(out, setNestedFieldCopy(it, childSegs, fs))
			}
		}
	}
	return out, nil
}

func filterObjectMapWhere(
	items []map[string]any,
	keys []string,
	cfg *PlanDisplayConfig,
	eval func(items []any) ([]any, error),
) (map[string]any, error) {
	out := make(map[string]any)
	for i, k := range keys {
		if i >= len(items) {
			break
		}
		cand := items[i]
		if _, hasID := cand["id"]; !hasID {
			cp := make(map[string]any, len(cand))
			maps.Copy(cp, cand)
			cp["id"] = k
			cand = cp
		}
		matched, err := eval([]any{cand})
		if err != nil {
			return nil, err
		}
		selfOK := len(matched) > 0
		childItems, childKeys, childSegs, _, hasChildren := resolvePlanChildActions(items[i], nil, cfg)
		if !hasChildren || len(childItems) == 0 {
			if selfOK {
				out[k] = items[i]
			}
			continue
		}
		if childKeys != nil {
			fm, cErr := filterObjectMapWhere(childItems, childKeys, cfg, eval)
			if cErr != nil {
				return nil, cErr
			}
			if selfOK || len(fm) > 0 {
				out[k] = setNestedFieldCopy(items[i], childSegs, fm)
			}
		} else {
			fs, cErr := filterActionSliceWhere(childItems, cfg, eval)
			if cErr != nil {
				return nil, cErr
			}
			if selfOK || len(fs) > 0 {
				out[k] = setNestedFieldCopy(items[i], childSegs, fs)
			}
		}
	}
	return out, nil
}

func setNestedFieldCopy(root map[string]any, segs []PlanPathSeg, val any) map[string]any {
	cloned := make(map[string]any, len(root))
	maps.Copy(cloned, root)
	if len(segs) == 0 {
		if m, ok := val.(map[string]any); ok {
			return m
		}
		return cloned
	}
	seg := segs[0]
	if len(segs) == 1 {
		cloned[seg.Key] = val
		return cloned
	}
	sub, ok := coercePlanMap(cloned[seg.Key])
	if !ok {
		sub = map[string]any{}
	}
	cloned[seg.Key] = setNestedFieldCopy(sub, segs[1:], val)
	return cloned
}
