package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/go-logr/logr"
	"github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"

	"github.com/oakwood-commons/kvx/internal/formatter"
	"github.com/oakwood-commons/kvx/internal/ui"
	"github.com/oakwood-commons/kvx/pkg/core"
	"github.com/oakwood-commons/kvx/pkg/loader"
	"github.com/oakwood-commons/kvx/pkg/tui"
)

const (
	// minWatchInterval bounds --watch polling so tight loops cannot peg the CPU.
	minWatchInterval = 50 * time.Millisecond

	// watchRacyStatWindow avoids skipping a read when two writes happen within
	// coarse filesystem mtime granularity at identical byte sizes.
	watchRacyStatWindow = 2 * time.Second
)

var (
	errEmptyWatchFile = errors.New("empty watch file")

	newWatchTicker = func(d time.Duration) watchTicker {
		return realWatchTicker{Ticker: time.NewTicker(d)}
	}
)

type watchTicker interface {
	C() <-chan time.Time
	Stop()
}

type realWatchTicker struct {
	*time.Ticker
}

func (t realWatchTicker) C() <-chan time.Time { return t.Ticker.C }

// validateWatchFlags validates --watch usage against mode and positional arguments.
func validateWatchFlags(
	watchChanged bool,
	interval time.Duration,
	isInteractive bool,
	isSnapshot bool,
	isConfigMode bool,
	args []string,
) error {
	if !watchChanged && interval == 0 {
		return nil
	}
	if interval <= 0 {
		return fmt.Errorf("--watch duration must be positive (e.g. 500ms, 2s)")
	}
	if interval < minWatchInterval {
		return fmt.Errorf("--watch duration must be at least %s (got %s)", minWatchInterval, interval)
	}
	if isSnapshot {
		return fmt.Errorf("--watch cannot be used with --snapshot")
	}
	if isConfigMode {
		return fmt.Errorf("--watch cannot be used with --config")
	}
	if !isInteractive {
		return fmt.Errorf("--watch requires interactive mode (-i)")
	}
	if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
		return fmt.Errorf("--watch requires a file argument (stdin is not supported)")
	}
	if strings.TrimSpace(args[0]) == "-" {
		return fmt.Errorf("--watch requires a file argument (stdin '-' is not supported)")
	}
	return nil
}

type fileWatchState struct {
	info    os.FileInfo
	hash    [sha256.Size]byte
	readAt  time.Time
	hasHash bool
}

// parseStrictNDJSON parses newline-delimited JSON without falling back to plain
// string elements when a line is truncated mid-write.
func parseStrictNDJSON(data []byte) (any, error) {
	input := strings.ReplaceAll(string(data), "\r\n", "\n")
	input = strings.ReplaceAll(input, "\r", "\n")
	lines := strings.Split(input, "\n")
	results := make([]any, 0, len(lines))
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		var obj any
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			return nil, fmt.Errorf("invalid NDJSON on line %d: %w", i+1, err)
		}
		results = append(results, obj)
	}
	if len(results) == 0 {
		return nil, errEmptyWatchFile
	}
	if len(results) == 1 {
		return results[0], nil
	}
	return results, nil
}

// parseStrictYAML parses single- or multi-document YAML without falling back
// to other formats when a document is truncated or malformed mid-write.
func parseStrictYAML(data []byte) (any, error) {
	input := strings.ReplaceAll(string(data), "\r\n", "\n")
	input = strings.ReplaceAll(input, "\r", "\n")
	dec := yaml.NewDecoder(strings.NewReader(input))
	var docs []any
	for {
		var doc any
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid YAML: %w", err)
		}
		if doc != nil {
			docs = append(docs, doc)
		}
	}
	if len(docs) == 0 {
		return nil, nil
	}
	if len(docs) == 1 {
		return docs[0], nil
	}
	return docs, nil
}

// parseWatchedFileBytes parses raw file bytes honoring the path's extension.
// Empty or whitespace-only content is rejected so transient truncation windows
// never overwrite the last good snapshot. Recognized structured extensions
// (.json, .yaml, .yml, .toml, .ndjson, .jsonl) parse strictly without cross-format
// fallbacks so partial writes cannot transiently corrupt the live view.
func parseWatchedFileBytes(filePath string, data []byte, lgr logr.Logger) (any, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errEmptyWatchFile
	}
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".csv":
		return parseCSV(data)
	case ".json":
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
		return v, nil
	case ".yaml", ".yml":
		return parseStrictYAML(data)
	case ".toml":
		var v any
		if err := toml.Unmarshal(data, &v); err != nil {
			return nil, fmt.Errorf("invalid TOML: %w", err)
		}
		return v, nil
	case ".ndjson", ".jsonl":
		return parseStrictNDJSON(data)
	default:
		return loader.LoadFileBytesWithLogger(filePath, data, lgr)
	}
}

// encodeWatchSnapshot prepares a parsed root for LivePublisher.Publish.
// Live updates pass through loader.LoadObject, which re-parses raw string values
// (and rejects ""). JSON-encoding string roots into []byte preserves the exact
// string value and type across loader.LoadObject.
func encodeWatchSnapshot(parsed any) any {
	s, ok := parsed.(string)
	if !ok {
		return parsed
	}
	encoded, err := json.Marshal(s)
	if err != nil {
		return parsed
	}
	return encoded
}

// canSkipWatchStat returns true only when prev's cached content was read after
// cur.ModTime() had aged past watchRacyStatWindow with matching inode, size, and
// mtime, ensuring same-size edits within coarse mtime granularity cannot be
// skipped indefinitely.
func canSkipWatchStat(prev fileWatchState, cur os.FileInfo) bool {
	if !prev.hasHash || prev.info == nil || cur == nil || prev.readAt.IsZero() {
		return false
	}
	if !os.SameFile(prev.info, cur) {
		return false
	}
	if cur.Size() != prev.info.Size() || !cur.ModTime().Equal(prev.info.ModTime()) {
		return false
	}
	return prev.readAt.Sub(cur.ModTime()) >= watchRacyStatWindow
}

type fileWatcher struct {
	filePath     string
	state        fileWatchState
	debugSink    func(string)
	where        string
	eagerDecode  bool
	planCfg      *tui.PlanDisplayConfig
	explicitPlan bool
	engine       *core.Engine
	nowFn        func() time.Time
}

func newFileWatcher(
	filePath string,
	initial fileWatchState,
	debugSink func(string),
	where string,
	eagerDecode bool,
	planCfg *tui.PlanDisplayConfig,
	explicitPlan bool,
	engine *core.Engine,
) *fileWatcher {
	return &fileWatcher{
		filePath:     filePath,
		state:        initial,
		debugSink:    debugSink,
		where:        where,
		eagerDecode:  eagerDecode,
		planCfg:      planCfg,
		explicitPlan: explicitPlan,
		engine:       engine,
		nowFn:        time.Now,
	}
}

func (w *fileWatcher) debugf(format string, args ...any) {
	if w.debugSink == nil {
		return
	}
	w.debugSink(fmt.Sprintf(format, args...))
}

// poll checks the watched file once and publishes a refreshed root snapshot if
// the content changed and parsed cleanly. Transient I/O, ENOENT, non-regular
// file replacements, truncation, parse, or filter errors are ignored so the
// last good snapshot stays visible.
func (w *fileWatcher) poll(pub *tui.LivePublisher) bool {
	curInfo, err := os.Stat(w.filePath)
	if err != nil {
		w.debugf("DBG: watch stat failed (%s): %v", w.filePath, err)
		return false
	}
	if !curInfo.Mode().IsRegular() {
		w.debugf("DBG: watch target is not a regular file (%s)", w.filePath)
		return false
	}
	if canSkipWatchStat(w.state, curInfo) {
		return false
	}

	// Capture read timestamp before opening so a concurrent write cannot
	// prematurely satisfy the racy-stat window check on the next tick.
	readAt := w.nowFn()
	data, openedInfo, err := readFileWithStat(w.filePath)
	if err != nil {
		w.debugf("DBG: watch read failed (%s): %v", w.filePath, err)
		return false
	}

	hash := sha256.Sum256(data)
	if w.state.hasHash && hash == w.state.hash {
		// Content is unchanged (e.g. mtime-only touch or confirming read outside
		// the racy stat window); refresh cached stat metadata and read timestamp.
		w.state.info = openedInfo
		w.state.readAt = readAt
		return false
	}

	// Discard direct logger output while Bubble Tea owns the TTY; route diagnostics
	// through debugSink so debug events flush cleanly after TUI exit.
	parsed, err := parseWatchedFileBytes(w.filePath, data, logr.Discard())
	if err != nil {
		w.debugf("DBG: watch parse failed (%s): %v", w.filePath, err)
		return false
	}
	if parsed == nil {
		// LivePublisher and applyLiveRootUpdate treat nil snapshots as no-ops by
		// contract; keep the last non-nil snapshot on nil/comment-only roots.
		w.debugf("DBG: watch reload produced nil root (%s)", w.filePath)
		return false
	}

	if w.eagerDecode && w.where != "" {
		parsed = loader.RecursiveDecode(parsed)
	}
	if w.where != "" && w.engine != nil {
		filtered, whereErr := applyWhereFilterErr(w.engine, parsed, w.where, w.planCfg, w.explicitPlan)
		if whereErr != nil {
			w.debugf("DBG: watch --where filter failed (%s): %v", w.filePath, whereErr)
			return false
		}
		parsed = filtered
	}

	if !pub.Publish(encodeWatchSnapshot(parsed)) {
		return false
	}
	w.state = fileWatchState{
		info:    openedInfo,
		hash:    hash,
		readAt:  readAt,
		hasHash: true,
	}
	w.debugf("DBG: watch published refreshed snapshot (%s, %d bytes)", w.filePath, len(data))
	return true
}

func watchFileLoop(ctx context.Context, pub *tui.LivePublisher, w *fileWatcher, interval time.Duration) error {
	ticker := newWatchTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C():
			w.poll(pub)
		}
	}
}

func toTUIColumnHints(hints map[string]formatter.ColumnHint) map[string]tui.ColumnHint {
	if len(hints) == 0 {
		return nil
	}
	out := make(map[string]tui.ColumnHint, len(hints))
	for k, h := range hints {
		out[k] = tui.ColumnHint{
			MaxWidth:     h.MaxWidth,
			HardMaxWidth: h.HardMaxWidth,
			Priority:     h.Priority,
			Align:        h.Align,
			DisplayName:  h.DisplayName,
			Hidden:       h.Hidden,
			Flex:         h.Flex,
			Format:       h.Format,
			Min:          h.Min,
			Max:          h.Max,
		}
	}
	return out
}

func buildWatchTUIConfig(
	appName string,
	cfg ui.ThemeConfigFile,
	debugLog bool,
	sink func(string),
	initialExpr string,
	runW, runH int,
	keys []string,
	noColorFlag bool,
	autoDecodeMode string,
	columnHints map[string]formatter.ColumnHint,
	displaySchema *tui.DisplaySchema,
) tui.Config {
	liveCfg := tui.Config{
		AppName:               appName,
		Width:                 runW,
		Height:                runH,
		NoColor:               noColorFlag,
		DebugEnabled:          debugLog,
		DebugSink:             sink,
		InitialExpr:           initialExpr,
		StartKeys:             keys,
		AllowEditInput:        cfg.Features.AllowEditInput,
		AllowFilter:           cfg.Features.AllowFilter,
		AllowSuggestions:      cfg.Features.AllowSuggestions,
		AllowIntellisense:     cfg.Features.AllowIntellisense,
		KeyMode:               string(effectiveKeyMode(cfg)),
		AutoDecode:            autoDecodeMode,
		FunctionHelpOverrides: cfg.Help.FunctionHelp,
		ColumnHints:           toTUIColumnHints(columnHints),
		DisplaySchema:         displaySchema,
	}
	if cfg.Display.KeyColWidth != nil && *cfg.Display.KeyColWidth > 0 {
		liveCfg.KeyColWidth = *cfg.Display.KeyColWidth
	}
	if len(cfg.Help.CEL.FunctionExamples) > 0 {
		liveCfg.FunctionExamples = cfg.Help.CEL.FunctionExamples
	} else if len(cfg.Help.FunctionExamples) > 0 {
		liveCfg.FunctionExamples = cfg.Help.FunctionExamples
	}
	if cfg.Performance.FilterDebounceMs != nil ||
		cfg.Performance.SearchResultLimit != nil ||
		cfg.Performance.ScrollBufferRows != nil ||
		cfg.Performance.VirtualScrolling != nil {
		perf := cfg.Performance
		liveCfg.Performance = &perf
	}
	if popup := cfg.Menu.F1.Popup; popup.Enabled == nil || *popup.Enabled {
		if title := strings.TrimSpace(popup.Title); title != "" {
			liveCfg.HelpAboutTitle = title
		}
	}
	if menuHasData(cfg.Menu) {
		menuCfg := ui.MenuFromConfig(cfg.Menu, cfg.Features.AllowEditInput)
		liveCfg.Menu = &menuCfg
	}
	if cfg.SplitPreview != nil && strings.TrimSpace(*cfg.SplitPreview) != "" {
		liveCfg.SplitPreview = strings.TrimSpace(*cfg.SplitPreview)
	} else if cfg.Display.SplitPreview != nil && strings.TrimSpace(*cfg.Display.SplitPreview) != "" {
		liveCfg.SplitPreview = strings.TrimSpace(*cfg.Display.SplitPreview)
	}
	if cfg.SplitRatio != nil && *cfg.SplitRatio > 0 {
		liveCfg.SplitRatio = *cfg.SplitRatio
	} else if cfg.Display.SplitRatio != nil && *cfg.Display.SplitRatio > 0 {
		liveCfg.SplitRatio = *cfg.Display.SplitRatio
	}
	return liveCfg
}

type watchRunOptions struct {
	FilePath      string
	Interval      time.Duration
	InitialState  fileWatchState
	RootData      any
	AppName       string
	ThemeCfg      ui.ThemeConfigFile
	Where         string
	OutputFormat  string
	AutoDecode    string
	DebugLog      bool
	DebugSink     func(string)
	InitialExpr   string
	Width         int
	Height        int
	StartKeys     []string
	NoColor       bool
	ColumnHints   map[string]formatter.ColumnHint
	DisplaySchema *tui.DisplaySchema
}

// runInteractiveWatch runs the interactive TUI via tui.RunLive while polling
// opts.FilePath on opts.Interval and streaming refreshed root snapshots through
// a LivePublisher.
func runInteractiveWatch(ctx context.Context, opts watchRunOptions, teaOpts ...tea.ProgramOption) error {
	var watchEngine *core.Engine
	if opts.Where != "" {
		var err error
		watchEngine, err = core.New()
		if err != nil {
			return fmt.Errorf("failed to init watch evaluator: %w", err)
		}
	}
	planCfg, hasPlanSchema := peekPlanConfigForWhere(opts.ThemeCfg)
	explicitPlan := hasPlanSchema || opts.OutputFormat == "plan"

	var watchDebugSink func(string)
	if opts.DebugLog {
		watchDebugSink = opts.DebugSink
	}

	watcher := newFileWatcher(
		opts.FilePath,
		opts.InitialState,
		watchDebugSink,
		opts.Where,
		opts.AutoDecode == "eager",
		planCfg,
		explicitPlan,
		watchEngine,
	)

	liveCfg := buildWatchTUIConfig(
		opts.AppName,
		opts.ThemeCfg,
		opts.DebugLog,
		opts.DebugSink,
		opts.InitialExpr,
		opts.Width,
		opts.Height,
		opts.StartKeys,
		opts.NoColor,
		opts.AutoDecode,
		opts.ColumnHints,
		opts.DisplaySchema,
	)

	return tui.RunLive(ctx, opts.RootData, liveCfg, func(workCtx context.Context, pub *tui.LivePublisher) error {
		return watchFileLoop(workCtx, pub, watcher, opts.Interval)
	}, teaOpts...)
}
