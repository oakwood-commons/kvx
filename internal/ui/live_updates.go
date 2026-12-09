package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/oakwood-commons/kvx/internal/formatter"
	"github.com/oakwood-commons/kvx/internal/navigator"
	"github.com/oakwood-commons/kvx/pkg/loader"
)

type liveUpdateMsg struct {
	Root   any
	HasVal bool
	Closed bool
	Err    error
}

type listDrillFrame struct {
	SourcePath string
	SelectedID string
	ItemPath   string
}

const maxCoalescedLiveUpdates = 64

// waitForLiveUpdate blocks on ch (until a payload arrives, ch closes, or stop closes),
// coalesces up to maxCoalescedLiveUpdates queued buffered snapshots non-blockingly,
// normalizes the latest snapshot via loader.LoadObject(PreserveExactJSONNumbers(payload)),
// and emits a single liveUpdateMsg.
func waitForLiveUpdate(ch <-chan any, stop <-chan struct{}) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		var (
			latest any
			ok     bool
		)
		if stop != nil {
			select {
			case <-stop:
				return nil
			case latest, ok = <-ch:
			}
		} else {
			latest, ok = <-ch
		}
		if !ok {
			return liveUpdateMsg{Closed: true}
		}

		closed := false
		for range maxCoalescedLiveUpdates {
			if stop != nil {
				select {
				case <-stop:
					return nil
				case next, nextOK := <-ch:
					if !nextOK {
						closed = true
						goto coalesced
					}
					if next != nil {
						latest = next
					}
				default:
					goto coalesced
				}
			} else {
				select {
				case next, nextOK := <-ch:
					if !nextOK {
						closed = true
						goto coalesced
					}
					if next != nil {
						latest = next
					}
				default:
					goto coalesced
				}
			}
		}

	coalesced:
		if latest == nil {
			return liveUpdateMsg{Closed: closed}
		}
		normalized, err := loader.LoadObject(PreserveExactJSONNumbers(latest))
		if err != nil {
			return liveUpdateMsg{Closed: closed, Err: err}
		}
		return liveUpdateMsg{
			Root:   normalized,
			HasVal: true,
			Closed: closed,
		}
	}
}

func (m *Model) handleLiveUpdateMsg(msg liveUpdateMsg) (tea.Model, tea.Cmd) {
	if msg.Err == nil && msg.HasVal {
		m.applyLiveRootUpdate(msg.Root)
	}
	if msg.Closed {
		m.UpdatesChan = nil
		return m, nil
	}
	if m.UpdatesChan != nil && !m.SnapshotMode {
		return m, waitForLiveUpdate(m.UpdatesChan, m.UpdatesStop)
	}
	return m, nil
}

func resolveLivePath(navRoot any, path string) (any, string) {
	if path == "" {
		return navRoot, ""
	}
	cur := path
	for cur != "" {
		if node, err := navigator.Resolve(navRoot, cur); err == nil {
			return node, cur
		}
		cur = removeLastSegment(cur)
	}
	return navRoot, ""
}

func (m *Model) applyLiveRootUpdate(newRoot any) {
	if m == nil || newRoot == nil {
		return
	}

	m.liveUpdateSeq++
	m.splitPreviewCache = nil

	if m.AllowDecode && m.AutoDecode == "eager" {
		newRoot = loader.RecursiveDecode(newRoot)
	}

	if m.FormPreviewReturnState != nil {
		m.FormPreviewReturnState.Root = newRoot
		if m.FormPreviewReturnState.ProjectionExpr != "" {
			if projected, err := m.evaluateExpression(m.FormPreviewReturnState.ProjectionExpr, newRoot); err == nil {
				m.FormPreviewReturnState.ProjectionRoot = projected
				m.FormPreviewReturnState.Node, _ = resolveLivePath(projected, m.FormPreviewReturnState.Path)
			} else {
				m.FormPreviewReturnState.ProjectionRoot = nil
				m.FormPreviewReturnState.Node, _ = resolveLivePath(newRoot, m.FormPreviewReturnState.Path)
			}
		}
		return
	}

	if m.FormParentState != nil && m.FormParentState.ProjectionExpr != "" {
		if projected, err := m.evaluateExpression(m.FormParentState.ProjectionExpr, newRoot); err == nil {
			m.FormParentState.ProjectionRoot = projected
			m.FormParentState.Node, _ = resolveLivePath(projected, m.FormParentState.Path)
		} else {
			m.FormParentState.ProjectionRoot = nil
			m.FormParentState.Node, _ = resolveLivePath(newRoot, m.FormParentState.Path)
		}
	}

	m.Root = newRoot
	if m.ProjectionExpr != "" {
		if projected, err := m.evaluateExpression(m.ProjectionExpr, m.Root); err == nil {
			m.ProjectionRoot = projected
			if strings.HasPrefix(m.ErrMsg, "projection error: ") {
				m.clearError()
			}
		} else {
			m.ProjectionRoot = nil
			m.ErrMsg = fmt.Sprintf("projection error: %v", err)
			m.StatusType = "error"
		}
	}

	searchCtxRefreshed := false
	defer func() {
		if m.ViewMode == "form" && m.FormViewState != nil {
			return
		}
		if !searchCtxRefreshed {
			m.refreshLiveSearchContext()
		}
		m.updateDecodedState()
	}()

	// 1. Active phased execution plan view: preserve selected action by stable ID + scroll/filter.
	if m.ViewMode == "plan" && m.PlanViewState != nil {
		m.refreshLivePlanViewState()
		return
	}

	// 1b. Drilled into a single action from plan view: locate the action by stable ID in the updated plan.
	if frame, idx, ok := m.activeDrillOrigin("plan"); ok && m.DisplaySchema != nil && m.DisplaySchema.Plan != nil && frame.SelectedID != "" {
		parentNode, parentPath := resolveLivePath(m.navRoot(), frame.ParentPath)
		plan, planOK := formatter.BuildExecutionPlan(parentNode, m.DisplaySchema.Plan, m.mergedColumnHints(nil), true)
		var matched *formatter.PlanAction
		if planOK {
			for si := range plan.Stages {
				flat := formatter.FlattenStageActions(plan.Stages[si].Actions)
				for ai := range flat {
					if flat[ai].ID == frame.SelectedID {
						matched = &flat[ai]
						break
					}
				}
				if matched != nil {
					break
				}
			}
		}
		if matched == nil {
			oldDrillPath := frame.ChildPath
			m.DetailDrillStack = m.DetailDrillStack[:idx]
			m.clearRemovedSubtreeSearchState(oldDrillPath)
			m.Node = parentNode
			m.Path = parentPath
			m.PathKeys = parsePathKeys(parentPath)
			m.updateViewMode(parentNode)
			m.applyLayout(true)
			return
		}
		pvTmp := &PlanViewModel{Plan: plan}
		updatedChildPath := normalizePathForModel(pvTmp.ChildNavPath(parentPath, *matched))
		oldDrillPath := frame.ChildPath
		m.DetailDrillStack[idx].ParentNode = parentNode
		m.DetailDrillStack[idx].ParentPath = parentPath
		m.DetailDrillStack[idx].ChildPath = updatedChildPath
		m.rebaseDetailDrillStackFrom(idx+1, oldDrillPath, updatedChildPath)
		m.rebaseSubtreeStatePaths(oldDrillPath, updatedChildPath)
		normCur := normalizePathForModel(m.Path)
		if m.ViewMode == "detail" && m.DetailViewState != nil && m.DisplaySchema.Detail != nil && normCur == oldDrillPath {
			prevDV := m.DetailViewState
			m.Node = matched.RawObject
			m.Path = updatedChildPath
			m.PathKeys = parsePathKeys(updatedChildPath)
			m.DetailViewState = buildDetailViewModel(matched.RawObject, m.DisplaySchema, m.WinWidth, m.WinHeight)
			restoreDetailViewInteractiveState(m.DetailViewState, prevDV)
			m.applyLayout(true)
			return
		}
		if isWithinGraphDrillSubtree(normCur, oldDrillPath) {
			suffix := normCur[len(oldDrillPath):]
			m.Path = updatedChildPath + suffix
		}
	}

	// 1c. Active phased DAG graph view: preserve selected node by stable ID + scroll/filter.
	if m.ViewMode == "graph" && m.GraphViewState != nil {
		m.refreshLiveGraphViewState()
		return
	}

	// 2. Drilled into a single node from graph view: locate the node by stable ID in the updated graph.
	if frame, idx, ok := m.activeDrillOrigin("graph"); ok && m.DisplaySchema != nil && m.DisplaySchema.Graph != nil && frame.SelectedID != "" {
		parentNode, parentPath := resolveLivePath(m.navRoot(), frame.ParentPath)
		plan, graphOK := formatter.BuildGraphPlan(parentNode, m.DisplaySchema.Graph, m.DisplaySchema.ColumnHints, true)
		var matched *formatter.GraphNode
		if graphOK {
			for si := range plan.Stages {
				for ni := range plan.Stages[si].Nodes {
					if plan.Stages[si].Nodes[ni].ID == frame.SelectedID {
						matched = &plan.Stages[si].Nodes[ni]
						break
					}
				}
				if matched != nil {
					break
				}
			}
		}
		if matched == nil {
			oldDrillPath := frame.ChildPath
			m.DetailDrillStack = m.DetailDrillStack[:idx]
			m.clearRemovedSubtreeSearchState(oldDrillPath)
			m.Node = parentNode
			m.Path = parentPath
			m.PathKeys = parsePathKeys(parentPath)
			m.updateViewMode(parentNode)
			m.applyLayout(true)
			return
		}
		gvTmp := &GraphViewModel{Plan: plan}
		updatedChildPath := normalizePathForModel(gvTmp.ChildNavPath(parentPath, *matched))
		oldDrillPath := frame.ChildPath
		m.DetailDrillStack[idx].ParentNode = parentNode
		m.DetailDrillStack[idx].ParentPath = parentPath
		m.DetailDrillStack[idx].ChildPath = updatedChildPath
		m.rebaseDetailDrillStackFrom(idx+1, oldDrillPath, updatedChildPath)
		m.rebaseSubtreeStatePaths(oldDrillPath, updatedChildPath)
		normCur := normalizePathForModel(m.Path)
		if m.ViewMode == "detail" && m.DetailViewState != nil && m.DisplaySchema.Detail != nil && normCur == oldDrillPath {
			prevDV := m.DetailViewState
			m.Node = matched.RawObject
			m.Path = updatedChildPath
			m.PathKeys = parsePathKeys(updatedChildPath)
			m.DetailViewState = buildDetailViewModel(matched.RawObject, m.DisplaySchema, m.WinWidth, m.WinHeight)
			restoreDetailViewInteractiveState(m.DetailViewState, prevDV)
			m.applyLayout(true)
			return
		}
		if isWithinGraphDrillSubtree(normCur, oldDrillPath) {
			suffix := normCur[len(oldDrillPath):]
			m.Path = updatedChildPath + suffix
		}
	}

	// 3. Relocate any drilled-in list ancestors by stable ID before refreshing active nested list/detail/table views.
	if len(m.ListDrillStack) > 0 && m.DisplaySchema != nil && m.DisplaySchema.List != nil {
		for idx := 0; idx < len(m.ListDrillStack); idx++ {
			frame := m.ListDrillStack[idx]
			parentNode, parentPath := resolveLivePath(m.navRoot(), frame.SourcePath)
			m.ListDrillStack[idx].SourcePath = parentPath
			arr, isArr := parentNode.([]any)
			lv := buildListViewModel(parentNode, m.DisplaySchema, m.WinWidth, m.WinHeight)
			matchedIdx := -1
			if isArr && lv != nil && frame.SelectedID != "" {
				for _, it := range lv.Items {
					if it.ID == frame.SelectedID && it.Index >= 0 && it.Index < len(arr) {
						matchedIdx = it.Index
						break
					}
				}
			} else if isArr && frame.SelectedID == "" {
				if _, err := navigator.Resolve(m.navRoot(), frame.ItemPath); err == nil {
					continue
				}
			}
			if matchedIdx < 0 {
				m.clearRemovedSubtreeSearchState(frame.ItemPath)
				m.ListDrillStack = m.ListDrillStack[:idx]
				restoredFrame := m.pruneDetailDrillStackForLivePath(parentPath)
				m.refreshDetailDrillParentNodes()
				m.Node = parentNode
				m.Path = parentPath
				m.PathKeys = parsePathKeys(parentPath)
				if restoredFrame != nil && !m.ShowRawView && restoredFrame.ParentViewMode == "detail" {
					m.ViewMode = "detail"
				}
				m.updateViewMode(parentNode)
				if restoredFrame != nil && m.ViewMode == "detail" && m.DetailViewState != nil && restoredFrame.ParentViewMode == "detail" {
					m.restoreDetailFrameState(m.DetailViewState, *restoredFrame)
				}
				m.applyLayout(true)
				return
			}
			rawObj := arr[matchedIdx]
			updatedChildPath := normalizePathForModel(buildPathWithKey(parentPath, fmt.Sprintf("[%d]", matchedIdx)))
			oldItemPath := frame.ItemPath
			m.ListDrillStack[idx].ItemPath = updatedChildPath
			m.rebaseDetailDrillStackFrom(0, oldItemPath, updatedChildPath)
			m.rebaseSubtreeStatePaths(oldItemPath, updatedChildPath)

			for deeper := idx + 1; deeper < len(m.ListDrillStack); deeper++ {
				if isWithinGraphDrillSubtree(m.ListDrillStack[deeper].SourcePath, oldItemPath) {
					m.ListDrillStack[deeper].SourcePath = updatedChildPath + m.ListDrillStack[deeper].SourcePath[len(oldItemPath):]
				}
				if isWithinGraphDrillSubtree(m.ListDrillStack[deeper].ItemPath, oldItemPath) {
					m.ListDrillStack[deeper].ItemPath = updatedChildPath + m.ListDrillStack[deeper].ItemPath[len(oldItemPath):]
				}
			}

			normCur := normalizePathForModel(m.Path)
			if idx == len(m.ListDrillStack)-1 && m.ViewMode == "detail" && m.DetailViewState != nil && m.DisplaySchema.Detail != nil && normCur == oldItemPath {
				prevDV := m.DetailViewState
				m.refreshDetailDrillParentNodes()
				m.Node = rawObj
				m.Path = updatedChildPath
				m.PathKeys = parsePathKeys(updatedChildPath)
				m.DetailSourcePath = parentPath
				m.DetailViewState = buildDetailViewModel(rawObj, m.DisplaySchema, m.WinWidth, m.WinHeight)
				restoreDetailViewInteractiveState(m.DetailViewState, prevDV)
				m.applyLayout(true)
				return
			}
			if isWithinGraphDrillSubtree(normCur, oldItemPath) {
				m.Path = updatedChildPath + normCur[len(oldItemPath):]
				if idx == len(m.ListDrillStack)-1 {
					m.DetailSourcePath = parentPath
				}
			}
		}
	}

	// Refresh ParentNode snapshots on active detail drill frames from the updated root.
	m.refreshDetailDrillParentNodes()

	// 4. Active card-list view: preserve selected item by stable ID + scroll/filter.
	if m.ViewMode == "list" && m.ListViewState != nil {
		prevSelected := m.ListViewState.Selected
		prevScroll := m.ListViewState.ScrollTop
		prevFilter := m.ListViewState.Filter
		prevSearch := m.ListViewState.SearchQuery
		selectedID := ""
		if curItems := filterListItems(m.ListViewState); prevSelected >= 0 && prevSelected < len(curItems) {
			selectedID = curItems[prevSelected].ID
		}

		targetNode, resolvedPath := resolveLivePath(m.navRoot(), m.Path)
		restoredFrame := m.pruneDetailDrillStackForLivePath(resolvedPath)
		m.Node = targetNode
		m.Path = resolvedPath
		m.PathKeys = parsePathKeys(resolvedPath)
		if restoredFrame != nil {
			if !m.ShowRawView && restoredFrame.ParentViewMode == "detail" {
				m.ViewMode = "detail"
			}
			m.updateViewMode(targetNode)
			if m.ViewMode == "detail" && m.DetailViewState != nil && restoredFrame.ParentViewMode == "detail" {
				m.restoreDetailFrameState(m.DetailViewState, *restoredFrame)
			}
			m.applyLayout(true)
			return
		}
		if selectedID != "" {
			m.ListSelectedID = selectedID
			m.ListSelectedPath = normalizePathForModel(resolvedPath)
		}

		lv := buildListViewModel(targetNode, m.DisplaySchema, m.WinWidth, m.WinHeight)
		if lv != nil {
			lv.Filter = prevFilter
			lv.SearchQuery = prevSearch
			lv.ScrollTop = prevScroll
			nextItems := filterListItems(lv)
			restored := false
			if selectedID != "" {
				for idx, it := range nextItems {
					if it.ID == selectedID {
						lv.Selected = idx
						restored = true
						break
					}
				}
			}
			if !restored {
				switch {
				case len(nextItems) == 0:
					lv.Selected = 0
				case prevSelected >= len(nextItems):
					lv.Selected = len(nextItems) - 1
				case prevSelected >= 0:
					lv.Selected = prevSelected
				}
			}
			if lv.Selected >= 0 && lv.Selected < len(nextItems) {
				m.ListSelectedID = nextItems[lv.Selected].ID
				m.ListSelectedPath = normalizePathForModel(resolvedPath)
			}
			m.ListViewState = lv
		} else {
			m.updateViewMode(targetNode)
		}
		m.applyLayout(true)
		return
	}

	// 5. Active detail view: refresh sections and preserve ScrollTop/Filter/SearchQuery/folds.
	if m.ViewMode == "detail" && m.DetailViewState != nil {
		prevDV := m.DetailViewState
		prevPath := normalizePathForModel(m.Path)
		targetNode, resolvedPath := resolveLivePath(m.navRoot(), m.Path)
		restoredFrame := m.pruneDetailDrillStackForLivePath(resolvedPath)
		m.Node = targetNode
		m.Path = resolvedPath
		m.PathKeys = parsePathKeys(resolvedPath)
		if restoredFrame != nil {
			if !m.ShowRawView && restoredFrame.ParentViewMode == "detail" {
				m.ViewMode = "detail"
			}
			m.updateViewMode(targetNode)
			if m.ViewMode == "detail" && m.DetailViewState != nil && restoredFrame.ParentViewMode == "detail" {
				m.restoreDetailFrameState(m.DetailViewState, *restoredFrame)
			}
		} else {
			m.updateViewMode(targetNode)
			if m.ViewMode == "detail" && m.DetailViewState != nil && normalizePathForModel(resolvedPath) == prevPath {
				restoreDetailViewInteractiveState(m.DetailViewState, prevDV)
			}
		}
		m.applyLayout(true)
		return
	}

	// 5. Active status view: refresh Data in place without resetting spinner or input buffer.
	if m.ViewMode == "status" && m.StatusViewState != nil {
		targetNode, _ := resolveLivePath(m.navRoot(), m.Path)
		m.Node = targetNode
		m.StatusViewState.Data = targetNode
		return
	}

	// 6. Active diff view: preserve selected entry by Path + scroll/filter.
	if m.ViewMode == "diff" && m.DiffViewState != nil {
		prevSelected := m.DiffViewState.Selected
		prevScroll := m.DiffViewState.ScrollTop
		prevDetailScroll := m.DiffViewState.DetailScroll
		prevKind := m.DiffViewState.KindFilter
		prevFilter := m.DiffViewState.Filter
		prevSearch := m.DiffViewState.SearchQuery
		selectedPath := ""
		if curItems := filterDiffItems(m.DiffViewState); prevSelected >= 0 && prevSelected < len(curItems) {
			selectedPath = curItems[prevSelected].Path
		}

		targetNode, resolvedPath := resolveLivePath(m.navRoot(), m.Path)
		_ = m.pruneDetailDrillStackForLivePath(resolvedPath)
		m.Node = targetNode
		m.Path = resolvedPath
		m.PathKeys = parsePathKeys(resolvedPath)

		dv := buildDiffViewModel(targetNode, m.DisplaySchema, m.KeyMode, m.NoColor, m.WinWidth, m.WinHeight)
		if dv != nil {
			dv.KindFilter = prevKind
			dv.Filter = prevFilter
			dv.SearchQuery = prevSearch
			dv.ScrollTop = prevScroll
			dv.DetailScroll = prevDetailScroll
			nextItems := filterDiffItems(dv)
			restored := false
			if selectedPath != "" {
				for idx, it := range nextItems {
					if it.Path == selectedPath {
						dv.Selected = idx
						restored = true
						break
					}
				}
			}
			if !restored {
				switch {
				case len(nextItems) == 0:
					dv.Selected = 0
				case prevSelected >= len(nextItems):
					dv.Selected = len(nextItems) - 1
				case prevSelected >= 0:
					dv.Selected = prevSelected
				}
			}
			m.DiffViewState = dv
		} else {
			m.updateViewMode(targetNode)
		}
		m.applyLayout(true)
		return
	}

	// 7. Active form view: keep user-edited form inputs intact while updating underlying root.
	if m.ViewMode == "form" && m.FormViewState != nil {
		return
	}

	// 8. Default table view: refresh committed deep search, re-evaluate schema view, or preserve table cursor.
	if m.AdvancedSearchActive && m.AdvancedSearchCommitted && m.AdvancedSearchQuery != "" {
		prevSearchCursor := m.Tbl.Cursor()
		prevResultPath := ""
		if prevSearchCursor >= 0 && prevSearchCursor < len(m.AdvancedSearchResults) {
			prevResultPath = m.AdvancedSearchResults[prevSearchCursor].FullPath
		}

		searchNode := m.navRoot()
		if m.AdvancedSearchBasePath != "" && m.AdvancedSearchBasePath != "_" {
			resolvedSearchNode, resolvedBase := resolveLivePath(m.navRoot(), m.AdvancedSearchBasePath)
			searchNode = resolvedSearchNode
			m.AdvancedSearchBasePath = resolvedBase
		}
		limit := m.SearchResultLimit
		if limit <= 0 {
			limit = 500
		}
		results, limited := performAdvancedSearch(searchNode, m.AdvancedSearchQuery, limit)
		m.SearchResultsLimited = limited
		m.AdvancedSearchResults = results
		if m.SearchContextActive &&
			m.SearchContextQuery == m.AdvancedSearchQuery &&
			normalizePathForModel(m.SearchContextBasePath) == normalizePathForModel(m.AdvancedSearchBasePath) {
			m.SearchContextResults = make([]SearchResult, len(results))
			copy(m.SearchContextResults, results)
			searchCtxRefreshed = true
		}

		targetNode, resolvedPath := resolveLivePath(m.navRoot(), m.Path)
		_ = m.pruneDetailDrillStackForLivePath(resolvedPath)
		m.Node = targetNode
		m.Path = resolvedPath
		m.PathKeys = parsePathKeys(resolvedPath)

		m.applyLayout(true)
		if len(m.AdvancedSearchResults) > 0 {
			nextCursor := prevSearchCursor
			if prevResultPath != "" {
				for idx, res := range m.AdvancedSearchResults {
					if res.FullPath == prevResultPath {
						nextCursor = idx
						break
					}
				}
			}
			if nextCursor < 0 {
				nextCursor = 0
			}
			if nextCursor >= len(m.AdvancedSearchResults) {
				nextCursor = len(m.AdvancedSearchResults) - 1
			}
			m.Tbl.SetCursor(nextCursor)
			if !m.InputFocused {
				m.syncPathInputWithCursor()
			}
		} else {
			m.Tbl.SetCursor(0)
			if !m.InputFocused {
				m.PathInput.SetValue("_")
			}
		}
		return
	}

	prevCursor := m.Tbl.Cursor()
	prevKey, hasKey := m.selectedRowKey()
	prevPath := m.Path

	targetNode, resolvedPath := resolveLivePath(m.navRoot(), m.Path)
	restoredFrame := m.pruneDetailDrillStackForLivePath(resolvedPath)
	pathUnchanged := resolvedPath == prevPath
	m.Node = targetNode
	m.Path = resolvedPath
	m.PathKeys = parsePathKeys(resolvedPath)

	if !m.InputFocused && !m.AdvancedSearchActive {
		if restoredFrame != nil && !m.ShowRawView && restoredFrame.ParentViewMode == "detail" {
			m.ViewMode = "detail"
		}
		m.updateViewMode(targetNode)
		if restoredFrame != nil && m.ViewMode == "detail" && m.DetailViewState != nil && restoredFrame.ParentViewMode == "detail" {
			m.restoreDetailFrameState(m.DetailViewState, *restoredFrame)
		}
		if m.ViewMode != "" {
			m.applyLayout(true)
			return
		}
	}

	m.applyLayout(true)

	rows := m.Tbl.Rows()
	if len(rows) > 0 {
		nextCursor := prevCursor
		if pathUnchanged && hasKey && (!m.FilterActive || m.FilterBuffer == "") && !m.AdvancedSearchActive && !m.MapFilterActive {
			if _, isMap := targetNode.(map[string]any); isMap {
				for idx, rk := range m.AllRowKeys {
					if rk == prevKey && idx < len(rows) {
						nextCursor = idx
						break
					}
				}
			}
		}
		if nextCursor < 0 {
			nextCursor = 0
		}
		if nextCursor >= len(rows) {
			nextCursor = len(rows) - 1
		}
		m.Tbl.SetCursor(nextCursor)
	}
	if !m.InputFocused {
		m.syncPathInputWithCursor()
	}
}

func (m *Model) refreshLiveSearchContext() {
	if m == nil || !m.SearchContextActive || m.SearchContextQuery == "" {
		return
	}
	ctxNode := m.navRoot()
	if m.SearchContextBasePath != "" && m.SearchContextBasePath != "_" {
		resolvedCtxNode, resolvedCtxBase := resolveLivePath(m.navRoot(), m.SearchContextBasePath)
		ctxNode = resolvedCtxNode
		m.SearchContextBasePath = resolvedCtxBase
	}
	limit := m.SearchResultLimit
	if limit <= 0 {
		limit = 500
	}
	ctxResults, _ := performAdvancedSearch(ctxNode, m.SearchContextQuery, limit)
	m.SearchContextResults = ctxResults
}

func rebaseSubtreePath(path, oldPrefix, newPrefix string) string {
	oldNorm := normalizePathForModel(oldPrefix)
	newNorm := normalizePathForModel(newPrefix)
	if oldNorm == "" || newNorm == "" || oldNorm == newNorm {
		return path
	}
	norm := normalizePathForModel(path)
	if norm == "" || !isWithinGraphDrillSubtree(norm, oldNorm) {
		return path
	}
	return newNorm + norm[len(oldNorm):]
}

func (m *Model) rebaseSubtreeStatePaths(oldPrefix, newPrefix string) {
	if m == nil || oldPrefix == "" || newPrefix == "" || oldPrefix == newPrefix {
		return
	}
	m.AdvancedSearchBasePath = rebaseSubtreePath(m.AdvancedSearchBasePath, oldPrefix, newPrefix)
	m.SearchContextBasePath = rebaseSubtreePath(m.SearchContextBasePath, oldPrefix, newPrefix)
	m.PreviousPath = rebaseSubtreePath(m.PreviousPath, oldPrefix, newPrefix)
	m.ListSelectedPath = rebaseSubtreePath(m.ListSelectedPath, oldPrefix, newPrefix)
	if m.DecodedActive && m.DecodedPath != "" {
		m.DecodedPath = rebaseSubtreePath(m.DecodedPath, oldPrefix, newPrefix)
	}
}

func (m *Model) clearRemovedSubtreeSearchState(removedPrefix string) {
	remNorm := normalizePathForModel(removedPrefix)
	if m == nil || remNorm == "" {
		return
	}
	if (m.AdvancedSearchActive && isWithinGraphDrillSubtree(normalizePathForModel(m.AdvancedSearchBasePath), remNorm)) ||
		(m.SearchContextActive && isWithinGraphDrillSubtree(normalizePathForModel(m.SearchContextBasePath), remNorm)) {
		m.clearSearchState()
	}
	if m.PreviousPath != "" && isWithinGraphDrillSubtree(normalizePathForModel(m.PreviousPath), remNorm) {
		m.PreviousPath = ""
		m.PreviousNode = nil
		m.PreviousAllRows = nil
	}
	if m.DecodedActive && isWithinGraphDrillSubtree(normalizePathForModel(m.DecodedPath), remNorm) {
		m.DecodedActive = false
		m.DecodedPath = ""
	}
}
