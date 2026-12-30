package formatter

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	defaultGraphWidth    = 80
	minGraphCardWidth    = 18
	maxGraphCardWidth    = 38
	lrStageConnector     = " ──▶ "
	lrStageConnectorCols = 5
	cycleStageLabel      = "[cycle]"
	depChipPrefix        = "dependsOn: "
)

var autoWrapperKeys = []string{"nodes", "actions", "actionPlan"}

// GraphDisplayConfig configures phased DAG extraction and rendering (x-kvx-graph).
type GraphDisplayConfig struct {
	// Title is an optional heading shown in the top panel border in interactive mode.
	Title string `json:"title,omitempty" yaml:"title,omitempty"`

	// NodesField names an optional root wrapper property holding the node collection
	// (for example, "actionPlan" or "nodes").
	NodesField string `json:"nodesField,omitempty" yaml:"nodesField,omitempty"`

	// IDField names the node identifier property (defaults to "id" then "name" for
	// arrays, or "id" then the map key for map-keyed collections).
	IDField string `json:"idField,omitempty" yaml:"idField,omitempty"`

	// LabelField names an optional display title property; falls back to the node ID.
	LabelField string `json:"labelField,omitempty" yaml:"labelField,omitempty"`

	// DependsOnField names the dependency edge property (default: "dependsOn").
	DependsOnField string `json:"dependsOnField,omitempty" yaml:"dependsOnField,omitempty"`

	// PhaseField names an optional explicit phase/stage property. When omitted,
	// topological phases are computed from DependsOnField via Kahn's algorithm.
	PhaseField string `json:"phaseField,omitempty" yaml:"phaseField,omitempty"`

	// StageLabelField names an optional property supplying custom stage header text
	// (for example, "Resolvers", "Action Phase 1", "Finally") while keeping stage
	// grouping and ordering driven by PhaseField or DependsOnField.
	StageLabelField string `json:"stageLabelField,omitempty" yaml:"stageLabelField,omitempty"`

	// StatusField names an optional execution status property styled with semantic theme tokens.
	StatusField string `json:"statusField,omitempty" yaml:"statusField,omitempty"`

	// SubtitleField names an optional secondary metadata property (such as duration or provider).
	SubtitleField string `json:"subtitleField,omitempty" yaml:"subtitleField,omitempty"`

	// SplitPreview controls master-detail split-pane activation in interactive graph mode
	// ("auto", "always", or "off").
	SplitPreview string `json:"splitPreview,omitempty" yaml:"splitPreview,omitempty"`

	// SplitRatio sets the fraction of width allocated to the left graph pane (0.2..0.8).
	SplitRatio float64 `json:"splitRatio,omitempty" yaml:"splitRatio,omitempty"`
}

// GraphOptions configures phased DAG rendering.
type GraphOptions struct {
	// Width is the available terminal width in columns (defaults to 80 when <= 0).
	Width int

	// NoColor disables ANSI color sequences while preserving box-drawing borders.
	NoColor bool

	// Direction overrides layout orientation: "auto" (default: LR when stages fit
	// Width, TD otherwise), "LR", or "TD".
	Direction string

	// Config provides optional x-kvx-graph field mappings. When nil, common
	// dependsOn arrays/maps and wrapper keys (nodes, actions, actionPlan) are
	// detected automatically.
	Config *GraphDisplayConfig

	// ColumnHints provides optional per-property semantic formatting hints.
	ColumnHints map[string]ColumnHint

	// SelectedID highlights the matching node card for interactive navigation.
	SelectedID string
}

// GraphNode represents a single normalized node in a phased DAG plan.
type GraphNode struct {
	ID         string
	Label      string
	DependsOn  []string
	Status     string
	Subtitle   string
	PhaseRaw   string
	HasPhase   bool
	StageLabel string
	IsCycle    bool
	RawObject  map[string]any
	SourceKey  string
	FlatIndex  int
	SearchText string
}

// GraphStage represents one execution phase (or trailing cycle stage) in a DAG plan.
type GraphStage struct {
	Name    string
	IsCycle bool
	Nodes   []GraphNode
}

// GraphPlan holds the extracted, topologically phased DAG structure.
type GraphPlan struct {
	Stages          []GraphStage
	WrapperPath     string
	WrapperKeys     []string
	IsMapCollection bool
	TotalNodes      int
}

// IsGraphCollection reports whether node can be rendered as a phased DAG under cfg.
func IsGraphCollection(node any, cfg *GraphDisplayConfig, explicitSchema bool) bool {
	if node == nil {
		return false
	}
	_, ok := resolveGraphCollection(node, cfg, explicitSchema)
	return ok
}

// FormatAsGraph renders data as a phased terminal DAG using current default render styles.
func FormatAsGraph(node any, opts GraphOptions) string {
	return FormatAsGraphWith(node, opts, CurrentRenderStyles())
}

// FormatAsGraphWith renders data as a phased terminal DAG using an explicit RenderStyles snapshot.
func FormatAsGraphWith(node any, opts GraphOptions, styles RenderStyles) string {
	if node == nil {
		return ""
	}
	plan, ok := BuildGraphPlan(node, opts.Config, opts.ColumnHints, opts.Config != nil)
	if !ok {
		// Graceful fallback for non-collection scalar or flat map inputs when invoked via -o graph.
		if m, isMap := coerceStringMap(node); isMap && len(m) > 0 {
			fallback := singleObjectGraphPlan(m, opts.Config, opts.ColumnHints)
			rendered, _, _ := RenderGraphPlanWith(fallback, opts, styles)
			return rendered
		}
		s := strings.TrimSpace(EscapeControlChars(Stringify(node)))
		if s == "" {
			return ""
		}
		return s + "\n"
	}
	rendered, _, _ := RenderGraphPlanWith(plan, opts, styles)
	return rendered
}

func singleObjectGraphPlan(m map[string]any, cfg *GraphDisplayConfig, hints map[string]ColumnHint) GraphPlan {
	n := extractSingleGraphNode(m, "", 0, false, cfg, hints)
	stageNodes := []GraphNode{n}
	return GraphPlan{
		Stages: []GraphStage{
			{
				Name:  resolveStageName(stageNodes, "Phase 1"),
				Nodes: stageNodes,
			},
		},
		TotalNodes: 1,
	}
}

type resolvedGraphCollection struct {
	items       []map[string]any
	mapKeys     []string
	wrapperPath string
	wrapperKeys []string
}

// BuildGraphPlan extracts nodes from an array-of-objects, map-keyed-by-ID, or
// wrapper object and groups them into deterministic phases.
func BuildGraphPlan(node any, cfg *GraphDisplayConfig, hints map[string]ColumnHint, explicitSchema bool) (GraphPlan, bool) {
	resolved, ok := resolveGraphCollection(node, cfg, explicitSchema)
	if !ok {
		return GraphPlan{}, false
	}
	rawItems := resolved.items
	mapKeys := resolved.mapKeys
	wrapperPath := resolved.wrapperPath
	wrapperKeys := resolved.wrapperKeys
	isMap := mapKeys != nil
	if len(rawItems) == 0 {
		return GraphPlan{
			WrapperPath:     wrapperPath,
			WrapperKeys:     wrapperKeys,
			IsMapCollection: isMap,
			TotalNodes:      0,
		}, true
	}

	nodes := make([]GraphNode, 0, len(rawItems))
	seenIDs := make(map[string]int, len(rawItems))
	for i, obj := range rawItems {
		mapKey := ""
		if isMap && i < len(mapKeys) {
			mapKey = mapKeys[i]
		}
		hadExplicitLabel := cfg != nil && strings.TrimSpace(cfg.LabelField) != "" && cleanScalarString(obj[strings.TrimSpace(cfg.LabelField)]) != ""
		gn := extractSingleGraphNode(obj, mapKey, i, isMap, cfg, hints)
		if seenIDs[gn.ID] > 0 {
			baseID := gn.ID
			n := seenIDs[baseID] + 1
			for {
				cand := fmt.Sprintf("%s#%d", baseID, n)
				if seenIDs[cand] == 0 {
					seenIDs[baseID] = n
					seenIDs[cand] = 1
					gn.ID = cand
					if !hadExplicitLabel {
						gn.Label = cand
					}
					break
				}
				n++
			}
		} else {
			seenIDs[gn.ID] = 1
		}
		nodes = append(nodes, gn)
	}

	stages := computeGraphStages(nodes, cfg)
	flatIdx := 0
	for si := range stages {
		for ni := range stages[si].Nodes {
			stages[si].Nodes[ni].FlatIndex = flatIdx
			flatIdx++
		}
	}

	return GraphPlan{
		Stages:          stages,
		WrapperPath:     wrapperPath,
		WrapperKeys:     wrapperKeys,
		IsMapCollection: isMap,
		TotalNodes:      len(nodes),
	}, true
}

func resolveGraphCollection(node any, cfg *GraphDisplayConfig, explicitSchema bool) (resolvedGraphCollection, bool) {
	if node == nil {
		return resolvedGraphCollection{}, false
	}

	// 1. Check explicit configured nodesField wrapper on map roots.
	if cfg != nil && strings.TrimSpace(cfg.NodesField) != "" {
		fieldPath := strings.TrimSpace(cfg.NodesField)
		if rootMap, isMap := coerceStringMap(node); isMap {
			if target, segs, exists := lookupNestedField(rootMap, fieldPath); exists {
				if arr, isSlice := coerceObjectSlice(target); isSlice {
					return resolvedGraphCollection{items: arr, wrapperPath: fieldPath, wrapperKeys: segs}, true
				}
				if objs, keys, isObjMap := coerceObjectMap(target); isObjMap {
					return resolvedGraphCollection{items: objs, mapKeys: keys, wrapperPath: fieldPath, wrapperKeys: segs}, true
				}
			}
		}
	}

	// 2. Direct array of objects.
	if arr, isSlice := coerceObjectSlice(node); isSlice {
		if len(arr) == 0 {
			return resolvedGraphCollection{items: arr}, explicitSchema
		}
		if explicitSchema || sliceLooksLikeGraph(arr, cfg) {
			return resolvedGraphCollection{items: arr}, true
		}
		return resolvedGraphCollection{}, false
	}

	// 3. Root map: either auto-detected wrapper (nodes/actions/actionPlan) or map keyed by node ID.
	rootMap, isMap := coerceStringMap(node)
	if !isMap {
		return resolvedGraphCollection{}, false
	}
	if len(rootMap) == 0 {
		return resolvedGraphCollection{}, false
	}

	// Check auto-detected wrapper keys when nodesField is not explicitly set.
	if cfg == nil || strings.TrimSpace(cfg.NodesField) == "" {
		for _, wk := range autoWrapperKeys {
			cand, exists := rootMap[wk]
			if !exists || cand == nil {
				continue
			}
			if arr, isSlice := coerceObjectSlice(cand); isSlice {
				if len(arr) > 0 || explicitSchema {
					return resolvedGraphCollection{items: arr, wrapperPath: wk, wrapperKeys: []string{wk}}, true
				}
			}
			if objs, keys, isObjMap := coerceObjectMap(cand); isObjMap && len(objs) > 0 {
				// Treat wk as a wrapper unless rootMap itself is a multi-node map where sibling keys also look like DAG nodes.
				if !siblingKeysLookLikeGraphNodes(rootMap, wk, cfg) {
					return resolvedGraphCollection{items: objs, mapKeys: keys, wrapperPath: wk, wrapperKeys: []string{wk}}, true
				}
			}
		}
	}

	// Check map keyed by node ID (every entry value is an object map).
	if objs, keys, isObjMap := coerceObjectMap(rootMap); isObjMap && len(objs) > 0 {
		hasExplicitWrapper := cfg != nil && strings.TrimSpace(cfg.NodesField) != ""
		if (!hasExplicitWrapper && explicitSchema) || sliceLooksLikeGraph(objs, cfg) {
			return resolvedGraphCollection{items: objs, mapKeys: keys}, true
		}
	}

	return resolvedGraphCollection{}, false
}

func siblingKeysLookLikeGraphNodes(rootMap map[string]any, wrapperKey string, cfg *GraphDisplayConfig) bool {
	if len(rootMap) <= 1 {
		return false
	}
	depField := effectiveDepField(cfg)
	siblingMaps := 0
	siblingWithDeps := 0
	for k, v := range rootMap {
		if k == wrapperKey {
			continue
		}
		sub, ok := coerceStringMap(v)
		if !ok {
			return false
		}
		siblingMaps++
		if _, hasDep := sub[depField]; hasDep {
			siblingWithDeps++
		}
	}
	return siblingMaps > 0 && siblingWithDeps > 0
}

func sliceLooksLikeGraph(objs []map[string]any, cfg *GraphDisplayConfig) bool {
	depField := effectiveDepField(cfg)
	for _, obj := range objs {
		if _, ok := obj[depField]; ok {
			return true
		}
		if cfg != nil {
			if pf := strings.TrimSpace(cfg.PhaseField); pf != "" {
				if _, ok := obj[pf]; ok {
					return true
				}
			}
			if slf := strings.TrimSpace(cfg.StageLabelField); slf != "" {
				if _, ok := obj[slf]; ok {
					return true
				}
			}
		}
	}
	return false
}

func lookupNestedField(m map[string]any, fieldPath string) (any, []string, bool) {
	if v, ok := m[fieldPath]; ok {
		return v, []string{fieldPath}, true
	}
	if !strings.Contains(fieldPath, ".") {
		return nil, nil, false
	}
	parts := strings.Split(fieldPath, ".")
	cur := any(m)
	segs := make([]string, 0, len(parts))
	for idx := 0; idx < len(parts); idx++ {
		part := parts[idx]
		if part == "" {
			continue
		}
		cm, ok := coerceStringMap(cur)
		if !ok {
			return nil, nil, false
		}
		rem := strings.Join(parts[idx:], ".")
		if exact, exists := cm[rem]; exists {
			segs = append(segs, rem)
			return exact, segs, true
		}
		next, exists := cm[part]
		if !exists {
			return nil, nil, false
		}
		segs = append(segs, part)
		cur = next
	}
	return cur, segs, len(segs) > 0
}

func coerceStringMap(v any) (map[string]any, bool) {
	if v == nil {
		return nil, false
	}
	if m, ok := v.(map[string]any); ok {
		return m, true
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Map || rv.Type().Key().Kind() != reflect.String {
		return nil, false
	}
	out := make(map[string]any, rv.Len())
	iter := rv.MapRange()
	for iter.Next() {
		out[iter.Key().String()] = iter.Value().Interface()
	}
	return out, true
}

func coerceObjectSlice(v any) ([]map[string]any, bool) {
	if v == nil {
		return nil, false
	}
	if arr, ok := v.([]any); ok {
		out := make([]map[string]any, 0, len(arr))
		for _, elem := range arr {
			m, isMap := coerceStringMap(elem)
			if !isMap {
				return nil, false
			}
			out = append(out, m)
		}
		return out, true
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
	out := make([]map[string]any, 0, rv.Len())
	for i := range rv.Len() {
		m, isMap := coerceStringMap(rv.Index(i).Interface())
		if !isMap {
			return nil, false
		}
		out = append(out, m)
	}
	return out, true
}

func coerceObjectMap(v any) (objs []map[string]any, keys []string, ok bool) {
	m, isMap := coerceStringMap(v)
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
		sub, subOK := coerceStringMap(m[k])
		if !subOK {
			return nil, nil, false
		}
		objs = append(objs, sub)
	}
	return objs, keys, true
}

func effectiveDepField(cfg *GraphDisplayConfig) string {
	if cfg != nil && strings.TrimSpace(cfg.DependsOnField) != "" {
		return strings.TrimSpace(cfg.DependsOnField)
	}
	return "dependsOn"
}

func extractSingleGraphNode(obj map[string]any, mapKey string, index int, isMap bool, cfg *GraphDisplayConfig, hints map[string]ColumnHint) GraphNode {
	var id string
	if cfg != nil && strings.TrimSpace(cfg.IDField) != "" {
		id = cleanScalarString(obj[strings.TrimSpace(cfg.IDField)])
	}
	if id == "" {
		if isMap {
			// For map-keyed collections, check "id" on the value first when idField is omitted,
			// otherwise use the map key directly so sibling dependsOn references to map keys resolve.
			if cfg == nil || strings.TrimSpace(cfg.IDField) == "" {
				if v := cleanScalarString(obj["id"]); v != "" {
					id = v
				}
			}
			if id == "" {
				id = strings.TrimSpace(EscapeControlChars(mapKey))
			}
		} else {
			if v := cleanScalarString(obj["id"]); v != "" {
				id = v
			} else if v := cleanScalarString(obj["name"]); v != "" {
				id = v
			}
		}
	}
	if id == "" {
		id = fmt.Sprintf("node-%d", index+1)
	}

	label := ""
	if cfg != nil && strings.TrimSpace(cfg.LabelField) != "" {
		label = cleanScalarString(obj[strings.TrimSpace(cfg.LabelField)])
	}
	if label == "" {
		label = id
	}

	depField := effectiveDepField(cfg)
	deps := extractDepList(obj[depField])

	status := ""
	statusField := ""
	if cfg != nil && strings.TrimSpace(cfg.StatusField) != "" {
		statusField = strings.TrimSpace(cfg.StatusField)
		status = cleanScalarString(obj[statusField])
	} else if cfg == nil {
		if s := cleanScalarString(obj["status"]); s != "" {
			statusField = "status"
			status = s
		}
	}
	if status != "" && statusField != "" && len(hints) > 0 {
		if h, exists := hints[statusField]; exists && h.Format != "" {
			status = EscapeControlChars(FormatSemanticValue(status, h, true))
		}
	}

	subtitle := ""
	subtitleField := ""
	if cfg != nil && strings.TrimSpace(cfg.SubtitleField) != "" {
		subtitleField = strings.TrimSpace(cfg.SubtitleField)
		subtitle = cleanScalarString(obj[subtitleField])
	} else if cfg == nil {
		if d := cleanScalarString(obj["duration"]); d != "" {
			subtitleField = "duration"
			subtitle = d
		}
	}
	if subtitle != "" && subtitleField != "" && len(hints) > 0 {
		if h, exists := hints[subtitleField]; exists && h.Format != "" {
			subtitle = EscapeControlChars(FormatSemanticValue(subtitle, h, true))
		}
	}

	phaseRaw := ""
	hasPhase := false
	if cfg != nil && strings.TrimSpace(cfg.PhaseField) != "" {
		pf := strings.TrimSpace(cfg.PhaseField)
		if rawVal, exists := obj[pf]; exists && rawVal != nil {
			ps := cleanScalarString(rawVal)
			if ps != "" {
				phaseRaw = ps
				hasPhase = true
			}
		}
	}

	stageLabel := ""
	if cfg != nil {
		if slf := strings.TrimSpace(cfg.StageLabelField); slf != "" {
			stageLabel = cleanScalarString(obj[slf])
		}
	}

	sourceKey := fmt.Sprintf("[%d]", index)
	if isMap {
		sourceKey = mapKey
	}

	// Build deterministic search text across all object fields.
	objKeys := make([]string, 0, len(obj))
	for k := range obj {
		objKeys = append(objKeys, k)
	}
	sort.Strings(objKeys)
	var searchBuf strings.Builder
	searchBuf.WriteString(id)
	searchBuf.WriteByte(' ')
	searchBuf.WriteString(label)
	for _, k := range objKeys {
		searchBuf.WriteByte(' ')
		searchBuf.WriteString(Stringify(obj[k]))
	}

	return GraphNode{
		ID:         id,
		Label:      label,
		DependsOn:  deps,
		Status:     status,
		Subtitle:   subtitle,
		PhaseRaw:   phaseRaw,
		HasPhase:   hasPhase,
		StageLabel: stageLabel,
		RawObject:  obj,
		SourceKey:  sourceKey,
		SearchText: searchBuf.String(),
	}
}

func cleanScalarString(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case map[string]any, []any:
		return ""
	case string:
		return strings.TrimSpace(EscapeControlChars(val))
	default:
		rv := reflect.ValueOf(v)
		if rv.IsValid() && (rv.Kind() == reflect.Map || rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array) {
			return ""
		}
		return strings.TrimSpace(EscapeControlChars(Stringify(v)))
	}
}

func extractDepList(raw any) []string {
	if raw == nil {
		return nil
	}
	var candidates []string
	switch v := raw.(type) {
	case string:
		if s := strings.TrimSpace(EscapeControlChars(v)); s != "" {
			candidates = append(candidates, s)
		}
	case []string:
		for _, elem := range v {
			if s := strings.TrimSpace(EscapeControlChars(elem)); s != "" {
				candidates = append(candidates, s)
			}
		}
	case []any:
		for _, elem := range v {
			if m, isMap := coerceStringMap(elem); isMap {
				if id := cleanScalarString(m["id"]); id != "" {
					candidates = append(candidates, id)
					continue
				}
				if name := cleanScalarString(m["name"]); name != "" {
					candidates = append(candidates, name)
				}
				continue
			}
			if s := cleanScalarString(elem); s != "" {
				candidates = append(candidates, s)
			}
		}
	default:
		if m, isMap := coerceStringMap(raw); isMap {
			keys := make([]string, 0, len(m))
			for k := range m {
				if s := strings.TrimSpace(EscapeControlChars(k)); s != "" {
					keys = append(keys, s)
				}
			}
			sort.Strings(keys)
			candidates = append(candidates, keys...)
		} else {
			rv := reflect.ValueOf(raw)
			if rv.IsValid() && (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array) {
				for i := range rv.Len() {
					if s := cleanScalarString(rv.Index(i).Interface()); s != "" {
						candidates = append(candidates, s)
					}
				}
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// computeGraphStages assigns nodes to ordered stages using Kahn's algorithm
// (or explicit PhaseField values when configured), placing any cyclic/unschedulable
// nodes into a trailing [cycle] stage sorted by ID.
func computeGraphStages(nodes []GraphNode, cfg *GraphDisplayConfig) []GraphStage {
	if len(nodes) == 0 {
		return nil
	}

	byID := make(map[string]GraphNode, len(nodes))
	allIDs := make([]string, 0, len(nodes))
	for _, n := range nodes {
		byID[n.ID] = n
		allIDs = append(allIDs, n.ID)
	}
	sort.Strings(allIDs)

	inDegree := make(map[string]int, len(nodes))
	dependents := make(map[string][]string, len(nodes))
	for _, id := range allIDs {
		inDegree[id] = 0
	}
	for _, id := range allIDs {
		n := byID[id]
		for _, dep := range n.DependsOn {
			if _, exists := byID[dep]; !exists {
				// Dangling external dependency (e.g. filtered out by --where): keep chip, do not block scheduling.
				continue
			}
			inDegree[id]++
			if dep != id {
				dependents[dep] = append(dependents[dep], id)
			}
		}
	}

	var kahnWaves [][]string
	scheduled := make(map[string]bool, len(nodes))
	topoLevel := make(map[string]int, len(nodes))

	var currentWave []string
	for _, id := range allIDs {
		if inDegree[id] == 0 {
			currentWave = append(currentWave, id)
		}
	}
	sort.Strings(currentWave)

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
		sort.Strings(nextWave)
		currentWave = nextWave
		level++
	}

	var cycleNodes []GraphNode
	for _, id := range allIDs {
		if !scheduled[id] {
			cn := byID[id]
			cn.IsCycle = true
			cycleNodes = append(cycleNodes, cn)
		}
	}

	useExplicitPhase := false
	if cfg != nil && strings.TrimSpace(cfg.PhaseField) != "" {
		for _, id := range allIDs {
			if scheduled[id] && byID[id].HasPhase {
				useExplicitPhase = true
				break
			}
		}
	}

	var stages []GraphStage
	if useExplicitPhase {
		stages = buildExplicitPhaseStages(allIDs, scheduled, byID, topoLevel)
	} else {
		stages = make([]GraphStage, 0, len(kahnWaves))
		for i, wave := range kahnWaves {
			stageNodes := make([]GraphNode, 0, len(wave))
			for _, id := range wave {
				stageNodes = append(stageNodes, byID[id])
			}
			stages = append(stages, GraphStage{
				Name:  resolveStageName(stageNodes, fmt.Sprintf("Phase %d", i+1)),
				Nodes: stageNodes,
			})
		}
	}

	if len(cycleNodes) > 0 {
		stages = append(stages, GraphStage{
			Name:    cycleStageLabel,
			IsCycle: true,
			Nodes:   cycleNodes,
		})
	}

	return stages
}

type explicitPhaseBucket struct {
	key      string
	label    string
	hasNum   bool
	numVal   int
	minTopo  int
	nodeList []GraphNode
}

func buildExplicitPhaseStages(allIDs []string, scheduled map[string]bool, byID map[string]GraphNode, topoLevel map[string]int) []GraphStage {
	buckets := make(map[string]*explicitPhaseBucket)
	for _, id := range allIDs {
		if !scheduled[id] {
			continue
		}
		n := byID[id]
		raw := n.PhaseRaw
		if !n.HasPhase || raw == "" {
			raw = strconv.Itoa(topoLevel[id] + 1)
		}
		key, label, num, hasNum := normalizeExplicitPhaseLabel(raw)
		b, exists := buckets[key]
		if !exists {
			b = &explicitPhaseBucket{
				key:     key,
				label:   label,
				hasNum:  hasNum,
				numVal:  num,
				minTopo: topoLevel[id],
			}
			buckets[key] = b
		} else if topoLevel[id] < b.minTopo {
			b.minTopo = topoLevel[id]
		}
		b.nodeList = append(b.nodeList, n)
	}

	ordered := make([]*explicitPhaseBucket, 0, len(buckets))
	for _, b := range buckets {
		sort.Slice(b.nodeList, func(i, j int) bool {
			return b.nodeList[i].ID < b.nodeList[j].ID
		})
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
		if a.minTopo != b.minTopo {
			return a.minTopo < b.minTopo
		}
		if a.label != b.label {
			return a.label < b.label
		}
		return a.key < b.key
	})

	stages := make([]GraphStage, 0, len(ordered))
	for _, b := range ordered {
		stages = append(stages, GraphStage{
			Name:  resolveStageName(b.nodeList, b.label),
			Nodes: b.nodeList,
		})
	}
	return stages
}

func resolveStageName(nodes []GraphNode, fallback string) string {
	for _, n := range nodes {
		if n.StageLabel != "" {
			return n.StageLabel
		}
	}
	return fallback
}

func normalizeExplicitPhaseLabel(raw string) (key, label string, num int, hasNum bool) {
	trimmed := strings.TrimSpace(raw)
	if n, err := strconv.Atoi(trimmed); err == nil {
		lbl := fmt.Sprintf("Phase %d", n)
		return fmt.Sprintf("num:%d", n), lbl, n, true
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "phase ") {
		rest := strings.TrimSpace(trimmed[6:])
		if n, err := strconv.Atoi(rest); err == nil {
			lbl := fmt.Sprintf("Phase %d", n)
			return fmt.Sprintf("num:%d", n), lbl, n, true
		}
	}
	return "str:" + trimmed, trimmed, 0, false
}

// RenderGraphPlanWith renders an extracted GraphPlan in LR or TD orientation,
// returning the rendered text, a map of node ID -> [startLine, endLine] (inclusive, 0-based)
// for viewport scrolling, and the chosen layout direction ("LR" or "TD").
func RenderGraphPlanWith(plan GraphPlan, opts GraphOptions, styles RenderStyles) (rendered string, lineRanges map[string][2]int, direction string) {
	lineRanges = make(map[string][2]int, plan.TotalNodes)
	availWidth := opts.Width
	if availWidth <= 0 {
		availWidth = defaultGraphWidth
	}
	if len(plan.Stages) == 0 {
		return truncateGraphText("  (empty)", availWidth) + "\n", lineRanges, "TD"
	}

	colWidths, fitsLR := computeLRStageWidths(plan.Stages, availWidth, opts.SelectedID != "")
	dir := strings.ToUpper(strings.TrimSpace(opts.Direction))
	switch dir {
	case "LR":
		direction = "LR"
		if !fitsLR {
			colWidths = forceShrinkLRStageWidths(colWidths, availWidth)
		}
	case "TD":
		direction = "TD"
	default:
		if fitsLR {
			direction = "LR"
		} else {
			direction = "TD"
		}
	}

	if direction == "LR" {
		rendered = renderGraphLR(plan.Stages, colWidths, availWidth, opts, styles, lineRanges)
	} else {
		rendered = renderGraphTD(plan.Stages, availWidth, opts, styles, lineRanges)
	}
	return rendered, lineRanges, direction
}

func forceShrinkLRStageWidths(natural []int, availWidth int) []int {
	n := len(natural)
	if n == 0 {
		return nil
	}
	widths := make([]int, n)
	copy(widths, natural)
	budgetForCols := availWidth - (n-1)*lrStageConnectorCols
	if budgetForCols <= n {
		for i := range widths {
			widths[i] = 1
		}
		return widths
	}
	total := 0
	for _, w := range widths {
		total += w
	}
	for total > budgetForCols {
		maxIdx := -1
		maxVal := 1
		for i, w := range widths {
			if w > maxVal {
				maxVal = w
				maxIdx = i
			}
		}
		if maxIdx == -1 {
			break
		}
		widths[maxIdx]--
		total--
	}
	return widths
}

func truncateGraphText(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxW {
		return s
	}
	if maxW <= 3 {
		return ansi.Truncate(s, maxW, "")
	}
	return ansi.Truncate(s, maxW, "...")
}

func computeLRStageWidths(stages []GraphStage, availWidth int, interactive bool) ([]int, bool) {
	n := len(stages)
	if n == 0 {
		return nil, false
	}

	natural := make([]int, n)
	totalNatural := (n - 1) * lrStageConnectorCols
	for i, st := range stages {
		w := naturalStageWidth(st, interactive)
		if w < minGraphCardWidth {
			w = minGraphCardWidth
		}
		if w > maxGraphCardWidth {
			w = maxGraphCardWidth
		}
		natural[i] = w
		totalNatural += w
	}

	if totalNatural <= availWidth {
		return natural, true
	}

	// Check if shrinking wider columns down toward minGraphCardWidth fits availWidth.
	minTotal := n*minGraphCardWidth + (n-1)*lrStageConnectorCols
	if minTotal > availWidth {
		return natural, false
	}

	widths := make([]int, n)
	copy(widths, natural)
	excess := totalNatural - availWidth
	for excess > 0 {
		maxIdx := -1
		maxVal := minGraphCardWidth
		for i, w := range widths {
			if w > maxVal {
				maxVal = w
				maxIdx = i
			}
		}
		if maxIdx == -1 {
			break
		}
		widths[maxIdx]--
		excess--
	}
	return widths, true
}

func naturalStageWidth(st GraphStage, interactive bool) int {
	headerText := stageHeaderText(st)
	maxInner := lipgloss.Width(headerText)
	for _, node := range st.Nodes {
		titlePrefix := statusIconPlain(node)
		if interactive {
			titlePrefix = "▸ " + titlePrefix
		}
		titleW := lipgloss.Width(titlePrefix + node.Label)
		if titleW > maxInner {
			maxInner = titleW
		}
		if meta := nodeMetaPlain(node); meta != "" {
			if mw := lipgloss.Width(meta); mw > maxInner {
				maxInner = mw
			}
		}
		if chip := formatDepChip(node.DependsOn, maxGraphCardWidth-4); chip != "" {
			if cw := lipgloss.Width(chip); cw > maxInner {
				maxInner = cw
			}
		}
	}
	return maxInner + 4 // +2 borders, +2 inner padding spaces
}

func stageHeaderText(st GraphStage) string {
	if st.IsCycle {
		return "⚠ " + st.Name
	}
	return st.Name
}

func statusIconPlain(n GraphNode) string {
	if n.IsCycle {
		return "⚠ "
	}
	s := strings.ToLower(strings.TrimSpace(n.Status))
	if s == "" {
		return ""
	}
	switch s {
	case "succeeded", "authenticated", "clean", "healthy", "pass", "passed",
		"ready", "ok", "active", "complete", "completed", "online", "up", "valid", "enabled":
		return "✓ "
	case "running", "in_progress", "in-progress", "starting", "updating", "syncing":
		return "● "
	case "pending", "queued", "waiting":
		return "○ "
	case "warning", "warn", "degraded":
		return "⚠ "
	case "failed", "fail", "error", "err", "unhealthy", "expired", "critical",
		"offline", "down", "invalid", "rejected", "stopped", "terminated", "crashloopbackoff":
		return "✗ "
	case "skipped", "unknown", "not authenticated", "not_authenticated",
		"unauthenticated", "none", "disabled", "inactive", "n/a", "cancelled", "canceled", "draft":
		return "◌ "
	default:
		return "• "
	}
}

func nodeBorderAndIconStyle(n GraphNode, selected, noColor bool, styles RenderStyles) (borderStyle, iconStyle lipgloss.Style) {
	if noColor {
		return lipgloss.NewStyle(), lipgloss.NewStyle()
	}
	if n.IsCycle {
		st := styles.StatusError
		if selected {
			return st.Bold(true), st.Bold(true)
		}
		return st, st
	}
	s := strings.TrimSpace(n.Status)
	if s != "" {
		sem := StatusStyleForValue(s, styles)
		if selected {
			return styles.Key.Bold(true), sem.Bold(true)
		}
		return sem, sem
	}
	if selected {
		return styles.Key.Bold(true), styles.Key.Bold(true)
	}
	return styles.Separator, styles.Value
}

func nodeMetaPlain(n GraphNode) string {
	switch {
	case n.Status != "" && n.Subtitle != "":
		return n.Status + " · " + n.Subtitle
	case n.Status != "":
		return n.Status
	case n.Subtitle != "":
		return n.Subtitle
	default:
		return ""
	}
}

func formatDepChip(deps []string, maxWidth int) string {
	if len(deps) == 0 || maxWidth < 4 {
		return ""
	}
	full := depChipPrefix + strings.Join(deps, ", ")
	if lipgloss.Width(full) <= maxWidth {
		return full
	}
	innerBudget := maxWidth - len(depChipPrefix)
	if innerBudget <= 0 {
		return truncateGraphText(full, maxWidth)
	}
	joined := strings.Join(deps, ", ")
	if innerBudget <= 3 {
		return depChipPrefix + ansi.Truncate(joined, innerBudget, "")
	}
	return depChipPrefix + ansi.Truncate(joined, innerBudget, "...")
}

func renderNodeCardLines(n GraphNode, cardWidth int, selected, interactive, noColor bool, styles RenderStyles) []string {
	if cardWidth < 8 {
		if cardWidth <= 0 {
			return []string{""}
		}
		prefix := ""
		if interactive && selected && cardWidth >= 3 {
			prefix = "▸ "
		}
		budget := cardWidth - lipgloss.Width(prefix)
		lbl := truncateGraphText(n.Label, budget)
		plain := prefix + lbl
		pad := cardWidth - lipgloss.Width(plain)
		if pad < 0 {
			pad = 0
		}
		if noColor {
			return []string{plain + strings.Repeat(" ", pad)}
		}
		return []string{styles.Key.Bold(selected).Render(plain) + strings.Repeat(" ", pad)}
	}
	innerWidth := cardWidth - 4 // "│ " + content + " │"

	borderStyle, iconStyle := nodeBorderAndIconStyle(n, selected, noColor, styles)
	topBorder := "╭" + strings.Repeat("─", cardWidth-2) + "╮"
	botBorder := "╰" + strings.Repeat("─", cardWidth-2) + "╯"
	leftBar := "│"
	rightBar := "│"
	if !noColor {
		topBorder = borderStyle.Render(topBorder)
		botBorder = borderStyle.Render(botBorder)
		leftBar = borderStyle.Render("│")
		rightBar = borderStyle.Render("│")
	}

	var rows []string
	rows = append(rows, topBorder)

	// Line 1: selection marker + status icon + label
	selPrefix := ""
	if interactive {
		if selected {
			selPrefix = "▸ "
		} else {
			selPrefix = "  "
		}
	}
	icon := statusIconPlain(n)
	if lipgloss.Width(selPrefix)+lipgloss.Width(icon) >= innerWidth {
		icon = ""
	}
	if lipgloss.Width(selPrefix) >= innerWidth {
		selPrefix = ""
	}
	labelBudget := innerWidth - (lipgloss.Width(selPrefix) + lipgloss.Width(icon))
	truncLabel := truncateGraphText(n.Label, labelBudget)
	plainLine1 := selPrefix + icon + truncLabel
	pad1 := innerWidth - lipgloss.Width(plainLine1)
	if pad1 < 0 {
		pad1 = 0
	}

	var styledLine1 string
	if noColor {
		styledLine1 = plainLine1 + strings.Repeat(" ", pad1)
	} else {
		titleStyle := styles.Key.Bold(selected)
		selStyled := selPrefix
		if selected && selPrefix != "" {
			selStyled = styles.Key.Bold(true).Render(selPrefix)
		}
		iconStyled := ""
		if icon != "" {
			iconStyled = iconStyle.Render(icon)
		}
		styledLine1 = selStyled + iconStyled + titleStyle.Render(truncLabel) + strings.Repeat(" ", pad1)
	}
	rows = append(rows, leftBar+" "+styledLine1+" "+rightBar)

	// Optional Line 2: status · subtitle
	if meta := nodeMetaPlain(n); meta != "" {
		styledMeta := renderNodeMetaLine(n, innerWidth, noColor, styles)
		rows = append(rows, leftBar+" "+styledMeta+" "+rightBar)
	}

	// Optional Line 3: dependsOn: dep1, dep2 chip
	if chip := formatDepChip(n.DependsOn, innerWidth); chip != "" {
		padChip := innerWidth - lipgloss.Width(chip)
		if padChip < 0 {
			padChip = 0
		}
		chipText := chip
		if !noColor {
			chipText = styles.DebugColor.Render(chip)
		}
		rows = append(rows, leftBar+" "+chipText+strings.Repeat(" ", padChip)+" "+rightBar)
	}

	rows = append(rows, botBorder)
	return rows
}

func renderNodeMetaLine(n GraphNode, innerWidth int, noColor bool, styles RenderStyles) string {
	plain := nodeMetaPlain(n)
	if lipgloss.Width(plain) > innerWidth {
		trunc := truncateGraphText(plain, innerWidth)
		pad := innerWidth - lipgloss.Width(trunc)
		if pad < 0 {
			pad = 0
		}
		if noColor {
			return trunc + strings.Repeat(" ", pad)
		}
		if n.Status != "" && n.Subtitle == "" {
			return StatusStyleForValue(n.Status, styles).Render(trunc) + strings.Repeat(" ", pad)
		}
		return styles.Value.Render(trunc) + strings.Repeat(" ", pad)
	}

	pad := innerWidth - lipgloss.Width(plain)
	if pad < 0 {
		pad = 0
	}
	if noColor {
		return plain + strings.Repeat(" ", pad)
	}
	switch {
	case n.Status != "" && n.Subtitle != "":
		stPart := StatusStyleForValue(n.Status, styles).Render(n.Status)
		sepPart := styles.DebugColor.Render(" · ")
		subPart := styles.Value.Render(n.Subtitle)
		return stPart + sepPart + subPart + strings.Repeat(" ", pad)
	case n.Status != "":
		return StatusStyleForValue(n.Status, styles).Render(n.Status) + strings.Repeat(" ", pad)
	default:
		return styles.Value.Render(n.Subtitle) + strings.Repeat(" ", pad)
	}
}

func renderStageHeader(st GraphStage, colWidth int, noColor bool, styles RenderStyles) string {
	hdr := truncateGraphText(stageHeaderText(st), colWidth)
	pad := colWidth - lipgloss.Width(hdr)
	if pad < 0 {
		pad = 0
	}
	leftPad := pad / 2
	rightPad := pad - leftPad
	styled := hdr
	if !noColor {
		if st.IsCycle {
			styled = styles.StatusError.Bold(true).Render(hdr)
		} else {
			styled = styles.Key.Bold(true).Render(hdr)
		}
	}
	return strings.Repeat(" ", leftPad) + styled + strings.Repeat(" ", rightPad)
}

func renderGraphLR(stages []GraphStage, colWidths []int, availWidth int, opts GraphOptions, styles RenderStyles, lineRanges map[string][2]int) string {
	numStages := len(stages)
	colLines := make([][]string, numStages)
	maxHeight := 0
	interactive := opts.SelectedID != ""

	for si, st := range stages {
		cw := colWidths[si]
		lines := []string{renderStageHeader(st, cw, opts.NoColor, styles)}
		for _, node := range st.Nodes {
			startLine := len(lines)
			selected := opts.SelectedID != "" && node.ID == opts.SelectedID
			card := renderNodeCardLines(node, cw, selected, interactive, opts.NoColor, styles)
			lines = append(lines, card...)
			endLine := len(lines) - 1
			lineRanges[node.ID] = [2]int{startLine, endLine}
		}
		colLines[si] = lines
		if len(lines) > maxHeight {
			maxHeight = len(lines)
		}
	}

	connStyled := lrStageConnector
	if !opts.NoColor {
		connStyled = styles.Separator.Render(lrStageConnector)
	}
	connBlank := strings.Repeat(" ", lrStageConnectorCols)

	outLines := make([]string, 0, maxHeight)
	for row := range maxHeight {
		var b strings.Builder
		for si := range numStages {
			if si > 0 {
				// Show stage connector on the header row (if Cycle is not isolated) and first card title row.
				switch {
				case row == 2 && !stages[si].IsCycle:
					b.WriteString(connStyled)
				case row == 0 && !stages[si].IsCycle:
					if opts.NoColor {
						b.WriteString(" ->  ")
					} else {
						b.WriteString(styles.Separator.Render(" ──▶ "))
					}
				default:
					b.WriteString(connBlank)
				}
			}
			if row < len(colLines[si]) {
				b.WriteString(colLines[si][row])
			} else {
				b.WriteString(strings.Repeat(" ", colWidths[si]))
			}
		}
		line := strings.TrimRight(b.String(), " ")
		if availWidth > 0 && lipgloss.Width(line) > availWidth {
			line = ansi.Truncate(line, availWidth, "")
		}
		outLines = append(outLines, line)
	}

	return strings.Join(outLines, "\n") + "\n"
}

func renderGraphTD(stages []GraphStage, availWidth int, opts GraphOptions, styles RenderStyles, lineRanges map[string][2]int) string {
	cardWidth := availWidth
	if cardWidth > maxGraphCardWidth+8 {
		cardWidth = maxGraphCardWidth + 8
	}
	if cardWidth < 1 {
		cardWidth = 1
	}

	interactive := opts.SelectedID != ""
	var lines []string

	for si, st := range stages {
		if si > 0 {
			if st.IsCycle {
				lines = append(lines, "")
			} else {
				mid := (cardWidth - 1) / 2
				if mid < 0 {
					mid = 0
				}
				pad := strings.Repeat(" ", mid)
				pipe := "│"
				arrow := "▼"
				if !opts.NoColor {
					pipe = styles.Separator.Render("│")
					arrow = styles.Separator.Render("▼")
				}
				lines = append(lines, pad+pipe, pad+arrow)
			}
		}

		hdr := truncateGraphText(stageHeaderText(st), cardWidth)
		if !opts.NoColor {
			if st.IsCycle {
				hdr = styles.StatusError.Bold(true).Render(hdr)
			} else {
				hdr = styles.Key.Bold(true).Render(hdr)
			}
		}
		lines = append(lines, hdr)

		for _, node := range st.Nodes {
			startLine := len(lines)
			selected := opts.SelectedID != "" && node.ID == opts.SelectedID
			card := renderNodeCardLines(node, cardWidth, selected, interactive, opts.NoColor, styles)
			lines = append(lines, card...)
			endLine := len(lines) - 1
			lineRanges[node.ID] = [2]int{startLine, endLine}
		}
	}

	return strings.Join(lines, "\n") + "\n"
}
