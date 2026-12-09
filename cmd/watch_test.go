package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oakwood-commons/kvx/internal/formatter"
	"github.com/oakwood-commons/kvx/internal/ui"
	"github.com/oakwood-commons/kvx/pkg/core"
	"github.com/oakwood-commons/kvx/pkg/loader"
	"github.com/oakwood-commons/kvx/pkg/tui"
)

type fakeWatchTicker struct {
	ch      chan time.Time
	stopped atomic.Bool
}

func (t *fakeWatchTicker) C() <-chan time.Time { return t.ch }
func (t *fakeWatchTicker) Stop()               { t.stopped.Store(true) }

type watchNotifyWriter struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	waiters []watchWaiter
}

type watchWaiter struct {
	needle string
	ch     chan struct{}
	closed bool
}

func newWatchNotifyWriter() *watchNotifyWriter {
	return &watchNotifyWriter{}
}

func (w *watchNotifyWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	n, err := w.buf.Write(p)
	cur := w.buf.String()
	for i := range w.waiters {
		if !w.waiters[i].closed && strings.Contains(cur, w.waiters[i].needle) {
			w.waiters[i].closed = true
			close(w.waiters[i].ch)
		}
	}
	w.mu.Unlock()
	return n, err
}

func (w *watchNotifyWriter) WaitFor(needle string, timeout time.Duration) bool {
	w.mu.Lock()
	if strings.Contains(w.buf.String(), needle) {
		w.mu.Unlock()
		return true
	}
	ch := make(chan struct{})
	w.waiters = append(w.waiters, watchWaiter{needle: needle, ch: ch})
	w.mu.Unlock()

	select {
	case <-ch:
		return true
	case <-time.After(timeout):
		return false
	}
}

func (w *watchNotifyWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func makeInitialWatchState(t *testing.T, path string) fileWatchState {
	t.Helper()
	readAt := time.Now()
	data, info, err := readFileWithStat(path)
	require.NoError(t, err)
	return fileWatchState{
		info:    info,
		hash:    sha256.Sum256(data),
		readAt:  readAt,
		hasHash: true,
	}
}

func TestValidateWatchFlags(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name          string
		watchChanged  bool
		interval      time.Duration
		isInteractive bool
		isSnapshot    bool
		isConfigMode  bool
		args          []string
		wantErr       string
	}{
		{
			name:          "disabled watch passes",
			watchChanged:  false,
			interval:      0,
			isInteractive: false,
			args:          nil,
		},
		{
			name:          "valid interactive file watch",
			watchChanged:  true,
			interval:      2 * time.Second,
			isInteractive: true,
			args:          []string{"data.json"},
		},
		{
			name:          "minimum allowed duration passes",
			watchChanged:  true,
			interval:      minWatchInterval,
			isInteractive: true,
			args:          []string{"data.json"},
		},
		{
			name:          "zero duration rejected when flag explicitly set",
			watchChanged:  true,
			interval:      0,
			isInteractive: true,
			args:          []string{"data.json"},
			wantErr:       "must be positive",
		},
		{
			name:          "negative duration rejected",
			watchChanged:  true,
			interval:      -time.Second,
			isInteractive: true,
			args:          []string{"data.json"},
			wantErr:       "must be positive",
		},
		{
			name:          "sub-minimum duration rejected",
			watchChanged:  true,
			interval:      10 * time.Millisecond,
			isInteractive: true,
			args:          []string{"data.json"},
			wantErr:       "must be at least",
		},
		{
			name:          "requires interactive flag",
			watchChanged:  true,
			interval:      time.Second,
			isInteractive: false,
			args:          []string{"data.json"},
			wantErr:       "requires interactive mode (-i)",
		},
		{
			name:          "rejects snapshot mode",
			watchChanged:  true,
			interval:      time.Second,
			isInteractive: true,
			isSnapshot:    true,
			args:          []string{"data.json"},
			wantErr:       "cannot be used with --snapshot",
		},
		{
			name:          "rejects config mode",
			watchChanged:  true,
			interval:      time.Second,
			isInteractive: true,
			isConfigMode:  true,
			args:          []string{"data.json"},
			wantErr:       "cannot be used with --config",
		},
		{
			name:          "rejects missing file argument",
			watchChanged:  true,
			interval:      time.Second,
			isInteractive: true,
			args:          nil,
			wantErr:       "requires a file argument",
		},
		{
			name:          "rejects stdin dash argument",
			watchChanged:  true,
			interval:      time.Second,
			isInteractive: true,
			args:          []string{"-"},
			wantErr:       "stdin '-' is not supported",
		},
		{
			name:          "rejects whitespace-padded stdin dash argument",
			watchChanged:  true,
			interval:      time.Second,
			isInteractive: true,
			args:          []string{" - "},
			wantErr:       "stdin '-' is not supported",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateWatchFlags(tc.watchChanged, tc.interval, tc.isInteractive, tc.isSnapshot, tc.isConfigMode, tc.args)
			if tc.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
			}
		})
	}
}

func TestFileWatcherPoll_ChangeDetectionAndResilience(t *testing.T) {
	t.Parallel()

	t.Run("detects same-size coarse-mtime edit even after 2s+ poll interval until confirming read", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "state.json")
		baseTime := time.Now().Truncate(time.Second)
		require.NoError(t, os.WriteFile(path, []byte(`{"step":1}`), 0o600))
		require.NoError(t, os.Chtimes(path, baseTime, baseTime))

		initial := makeInitialWatchState(t, path)
		initial.readAt = baseTime

		pub := tui.NewLivePublisher()
		defer pub.Close()

		w := newFileWatcher(path, initial, nil, "", false, nil, false, nil)

		// Same-size overwrite keeping identical coarse mtime; next poll happens 5s later.
		require.NoError(t, os.WriteFile(path, []byte(`{"step":2}`), 0o600))
		require.NoError(t, os.Chtimes(path, baseTime, baseTime))
		w.nowFn = func() time.Time { return baseTime.Add(5 * time.Second) }

		// Must NOT skip because initial readAt was within watchRacyStatWindow of mtime.
		assert.True(t, w.poll(pub), "same-size edit with unchanged coarse mtime must be detected")
		got := <-pub.Channel()
		m, ok := got.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, float64(2), m["step"])

		// Now w.state.readAt == baseTime+5s >= baseTime+2s, so stat-only skip is enabled.
		assert.True(t, canSkipWatchStat(w.state, w.state.info))
		assert.False(t, w.poll(pub), "unchanged file after confirming read must skip publish")

		select {
		case extra := <-pub.Channel():
			t.Fatalf("expected no extra publish, got %#v", extra)
		default:
		}
	})

	t.Run("ignores mtime-only touch and refreshes readAt for subsequent stat skips", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "state.json")
		require.NoError(t, os.WriteFile(path, []byte(`{"step":1}`), 0o600))

		pub := tui.NewLivePublisher()
		defer pub.Close()

		w := newFileWatcher(path, makeInitialWatchState(t, path), nil, "", false, nil, false, nil)

		future := time.Now().Add(5 * time.Second)
		require.NoError(t, os.Chtimes(path, future, future))
		w.nowFn = func() time.Time { return future.Add(watchRacyStatWindow + time.Second) }
		assert.False(t, w.poll(pub), "mtime-only change with identical content must not publish")
		assert.True(t, canSkipWatchStat(w.state, w.state.info))
	})

	t.Run("handles atomic rename replace", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "state.json")
		require.NoError(t, os.WriteFile(path, []byte(`{"phase":"init"}`), 0o600))

		pub := tui.NewLivePublisher()
		defer pub.Close()

		initial := makeInitialWatchState(t, path)
		initial.readAt = initial.info.ModTime().Add(time.Hour)
		w := newFileWatcher(path, initial, nil, "", false, nil, false, nil)

		tmpPath := filepath.Join(dir, "state.json.tmp")
		require.NoError(t, os.WriteFile(tmpPath, []byte(`{"phase":"done"}`), 0o600))
		require.NoError(t, os.Rename(tmpPath, path))

		assert.True(t, w.poll(pub))
		got := <-pub.Channel()
		m, ok := got.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "done", m["phase"])
	})

	t.Run("handles symlink target swap", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		v1 := filepath.Join(dir, "v1.json")
		v2 := filepath.Join(dir, "v2.json")
		link := filepath.Join(dir, "current.json")
		require.NoError(t, os.WriteFile(v1, []byte(`{"rev":1}`), 0o600))
		require.NoError(t, os.WriteFile(v2, []byte(`{"rev":2}`), 0o600))
		if err := os.Symlink(v1, link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}

		pub := tui.NewLivePublisher()
		defer pub.Close()

		initial := makeInitialWatchState(t, link)
		initial.readAt = initial.info.ModTime().Add(time.Hour)
		w := newFileWatcher(link, initial, nil, "", false, nil, false, nil)

		tmpLink := filepath.Join(dir, "current.json.next")
		require.NoError(t, os.Symlink(v2, tmpLink))
		require.NoError(t, os.Rename(tmpLink, link))

		assert.True(t, w.poll(pub))
		got := <-pub.Channel()
		m, ok := got.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, float64(2), m["rev"])
	})

	t.Run("ignores transient truncation, partial JSON, scalar-prefix JSON, and ENOENT then recovers", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "state.json")
		require.NoError(t, os.WriteFile(path, []byte(`{"status":"v1"}`), 0o600))

		pub := tui.NewLivePublisher()
		defer pub.Close()

		w := newFileWatcher(path, makeInitialWatchState(t, path), nil, "", false, nil, false, nil)

		require.NoError(t, os.WriteFile(path, []byte{}, 0o600))
		assert.False(t, w.poll(pub), "empty file must not overwrite last good snapshot")

		require.NoError(t, os.WriteFile(path, []byte(`{"status":"v2"`), 0o600))
		assert.False(t, w.poll(pub), "partial JSON must not overwrite last good snapshot")

		require.NoError(t, os.WriteFile(path, []byte(`tru`), 0o600))
		assert.False(t, w.poll(pub), "partial JSON scalar must not fall back to YAML string")

		require.NoError(t, os.Remove(path))
		assert.False(t, w.poll(pub), "missing file must not crash or publish")

		select {
		case got := <-pub.Channel():
			t.Fatalf("expected no publish during transient errors, got %#v", got)
		default:
		}

		require.NoError(t, os.WriteFile(path, []byte(`{"status":"v2"}`), 0o600))
		assert.True(t, w.poll(pub))
		got := <-pub.Channel()
		m, ok := got.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "v2", m["status"])
	})

	t.Run("rejects malformed YAML without NDJSON fallback and reloads valid single/multi-doc YAML", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "state.yaml")
		require.NoError(t, os.WriteFile(path, []byte("phase: v1\n"), 0o600))

		pub := tui.NewLivePublisher()
		defer pub.Close()

		w := newFileWatcher(path, makeInitialWatchState(t, path), nil, "", false, nil, false, nil)

		// Truncated flow-style array must be rejected without falling back to NDJSON plain strings.
		require.NoError(t, os.WriteFile(path, []byte("[\n{\"id\":1},\n{\"id\":"), 0o600))
		assert.False(t, w.poll(pub), "truncated YAML flow array must not fall back to NDJSON")

		// Multi-document YAML with malformed second doc must be rejected.
		require.NoError(t, os.WriteFile(path, []byte("a: 1\n---\nb: [unclosed\n"), 0o600))
		assert.False(t, w.poll(pub), "malformed multi-doc YAML must not publish")

		// Valid multi-document YAML publishes cleanly.
		require.NoError(t, os.WriteFile(path, []byte("a: 1\n---\nb: 2\n"), 0o600))
		assert.True(t, w.poll(pub))
		got := <-pub.Channel()
		docs, ok := got.([]any)
		require.True(t, ok)
		require.Len(t, docs, 2)
		doc1, ok := docs[1].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, 2, doc1["b"])
	})

	t.Run("rejects partial TOML without falling back to YAML string then recovers", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "config.toml")
		require.NoError(t, os.WriteFile(path, []byte("[server]\nhost = \"v1\"\n"), 0o600))

		pub := tui.NewLivePublisher()
		defer pub.Close()

		w := newFileWatcher(path, makeInitialWatchState(t, path), nil, "", false, nil, false, nil)

		require.NoError(t, os.WriteFile(path, []byte("port ="), 0o600))
		assert.False(t, w.poll(pub), "partial TOML must not fall back to YAML string")

		require.NoError(t, os.WriteFile(path, []byte("host = \"unclosed"), 0o600))
		assert.False(t, w.poll(pub), "unclosed TOML string must not publish")

		require.NoError(t, os.WriteFile(path, []byte("[server]\nhost = \"v2\"\nat = 2026-01-02T03:04:05Z\n"), 0o600))
		assert.True(t, w.poll(pub))
		got := <-pub.Channel()
		// Verify startup NormalizeValue matches live update LoadObject normalization for TOML timestamps.
		initParsed, err := parseWatchedFileBytes(path, []byte("[server]\nhost = \"v2\"\nat = 2026-01-02T03:04:05Z\n"), logr.Discard())
		require.NoError(t, err)
		initNorm, err := loader.NormalizeValue(initParsed)
		require.NoError(t, err)
		liveNorm, err := loader.LoadObject(got)
		require.NoError(t, err)
		assert.Equal(t, initNorm, liveNorm)

		m, ok := liveNorm.(map[string]any)
		require.True(t, ok)
		srv, ok := m["server"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "v2", srv["host"])
		assert.IsType(t, "", srv["at"])
	})

	t.Run("rejects partial NDJSON line without corrupting array then recovers", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "events.ndjson")
		require.NoError(t, os.WriteFile(path, []byte("{\"id\":1}\n"), 0o600))

		pub := tui.NewLivePublisher()
		defer pub.Close()

		w := newFileWatcher(path, makeInitialWatchState(t, path), nil, "", false, nil, false, nil)

		require.NoError(t, os.WriteFile(path, []byte("{\"id\":1}\n{\"id\":"), 0o600))
		assert.False(t, w.poll(pub), "truncated NDJSON line must not publish")

		require.NoError(t, os.WriteFile(path, []byte("{\"id\":1}\n{\"id\":2}\n"), 0o600))
		assert.True(t, w.poll(pub))
		got := <-pub.Channel()
		items, ok := got.([]any)
		require.True(t, ok)
		require.Len(t, items, 2)
		item1, ok := items[1].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, float64(2), item1["id"])
	})

	t.Run("preserves string roots across loader.LoadObject without re-parsing or rejecting empty string", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "scalar.json")
		require.NoError(t, os.WriteFile(path, []byte(`"initial"`), 0o600))

		pub := tui.NewLivePublisher()
		defer pub.Close()

		w := newFileWatcher(path, makeInitialWatchState(t, path), nil, "", false, nil, false, nil)

		for _, tc := range []struct {
			raw  string
			want string
		}{
			{raw: `"{}"`, want: `{}`},
			{raw: `""`, want: ``},
			{raw: `"line1\n---\nline2"`, want: "line1\n---\nline2"},
		} {
			require.NoError(t, os.WriteFile(path, []byte(tc.raw), 0o600))
			require.True(t, w.poll(pub), "raw=%s", tc.raw)
			published := <-pub.Channel()
			normalized, err := loader.LoadObject(published)
			require.NoError(t, err, "raw=%s", tc.raw)
			s, ok := normalized.(string)
			require.True(t, ok, "raw=%s should remain string, got %T (%#v)", tc.raw, normalized, normalized)
			assert.Equal(t, tc.want, s)
		}
	})

	t.Run("reloads CSV files", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "metrics.csv")
		require.NoError(t, os.WriteFile(path, []byte("name,val\na,1\n"), 0o600))

		pub := tui.NewLivePublisher()
		defer pub.Close()

		w := newFileWatcher(path, makeInitialWatchState(t, path), nil, "", false, nil, false, nil)
		require.NoError(t, os.WriteFile(path, []byte("name,val\na,1\nb,2\n"), 0o600))
		assert.True(t, w.poll(pub))

		got := <-pub.Channel()
		rows, ok := got.([]any)
		require.True(t, ok)
		require.Len(t, rows, 2)
		row1, ok := rows[1].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "b", row1["name"])
		assert.Equal(t, "2", row1["val"])
	})

	t.Run("reapplies --where filter and --auto-decode eager on reload", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "items.json")
		require.NoError(t, os.WriteFile(path, []byte(`[{"name":"a","meta":"{\"active\":true}"}]`), 0o600))

		engine, err := core.New()
		require.NoError(t, err)

		pub := tui.NewLivePublisher()
		defer pub.Close()

		w := newFileWatcher(path, makeInitialWatchState(t, path), nil, `_.meta.active == true`, true, nil, false, engine)

		require.NoError(t, os.WriteFile(path, []byte(`{"not":"a-list"}`), 0o600))
		assert.False(t, w.poll(pub))

		require.NoError(t, os.WriteFile(path, []byte(`[
			{"name":"a","meta":"{\"active\":false}"},
			{"name":"b","meta":"{\"active\":true}"}
		]`), 0o600))
		assert.True(t, w.poll(pub))

		got := <-pub.Channel()
		items, ok := got.([]any)
		require.True(t, ok)
		require.Len(t, items, 1)
		item, ok := items[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "b", item["name"])
	})
}

func TestRunInteractiveWatch_StreamsUpdatesAndCleanTeardown(t *testing.T) {
	t.Run("streams live file updates and exits cleanly on q without leaking ticker", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "state.json")
		require.NoError(t, os.WriteFile(path, []byte(`{"phase":"initial-value"}`), 0o600))

		initialState := makeInitialWatchState(t, path)
		initialRoot, err := parseWatchedFileBytes(path, []byte(`{"phase":"initial-value"}`), logr.Discard())
		require.NoError(t, err)

		origTicker := newWatchTicker
		ticker := &fakeWatchTicker{ch: make(chan time.Time, 8)}
		tickerStarted := make(chan struct{})
		newWatchTicker = func(time.Duration) watchTicker {
			close(tickerStarted)
			return ticker
		}
		t.Cleanup(func() { newWatchTicker = origTicker })

		inR, inW := io.Pipe()
		defer func() { _ = inW.Close() }()
		out := newWatchNotifyWriter()

		dc := newDebugCollector(true, 100)

		go func() {
			<-tickerStarted
			out.WaitFor("initial-value", 5*time.Second)

			// Write a transient broken file, tick, then atomically replace with valid v2.
			_ = os.WriteFile(path, []byte(`{"phase":`), 0o600)
			ticker.ch <- time.Now()
			time.Sleep(20 * time.Millisecond)

			tmp := filepath.Join(dir, "state.json.next")
			_ = os.WriteFile(tmp, []byte(`{"phase":"reloaded-v2-value"}`), 0o600)
			_ = os.Rename(tmp, path)
			ticker.ch <- time.Now()

			out.WaitFor("reloaded-v2-value", 5*time.Second)
			_, _ = inW.Write([]byte("q"))
			_ = inW.Close()
		}()

		runErr := runInteractiveWatch(
			context.Background(),
			watchRunOptions{
				FilePath:     path,
				Interval:     minWatchInterval,
				InitialState: initialState,
				RootData:     initialRoot,
				AppName:      "kvx",
				DebugLog:     true,
				DebugSink:    dc.Append,
				Width:        80,
				Height:       20,
				NoColor:      true,
			},
			tea.WithoutSignalHandler(),
			tea.WithInput(inR),
			tea.WithOutput(out),
		)
		require.ErrorIs(t, runErr, tui.ErrCancelled)
		assert.True(t, ticker.stopped.Load(), "watch ticker must be stopped on q exit")
		assert.Contains(t, out.String(), "reloaded-v2-value")
		assert.NotEmpty(t, dc.Events(), "watch debug diagnostics must buffer into debugCollector")
	})

	t.Run("print-and-exit p emits updated watched data to stdout and stops cleanly", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "state.json")
		require.NoError(t, os.WriteFile(path, []byte(`{"phase":"before-update"}`), 0o600))

		initialState := makeInitialWatchState(t, path)
		initialRoot, err := parseWatchedFileBytes(path, []byte(`{"phase":"before-update"}`), logr.Discard())
		require.NoError(t, err)

		origTicker := newWatchTicker
		ticker := &fakeWatchTicker{ch: make(chan time.Time, 8)}
		tickerStarted := make(chan struct{})
		newWatchTicker = func(time.Duration) watchTicker {
			close(tickerStarted)
			return ticker
		}
		t.Cleanup(func() { newWatchTicker = origTicker })

		inR, inW := io.Pipe()
		defer func() { _ = inW.Close() }()
		out := newWatchNotifyWriter()

		go func() {
			<-tickerStarted
			out.WaitFor("before-update", 5*time.Second)

			_ = os.WriteFile(path, []byte(`{"phase":"after-watch-update"}`), 0o600)
			ticker.ch <- time.Now()

			out.WaitFor("after-watch-update", 5*time.Second)
			_, _ = inW.Write([]byte("p"))
			_ = inW.Close()
		}()

		printed := captureOutput(t, func() {
			runErr := runInteractiveWatch(
				context.Background(),
				watchRunOptions{
					FilePath:     path,
					Interval:     minWatchInterval,
					InitialState: initialState,
					RootData:     initialRoot,
					AppName:      "kvx",
					Width:        80,
					Height:       20,
					NoColor:      true,
				},
				tea.WithoutSignalHandler(),
				tea.WithInput(inR),
				tea.WithOutput(out),
			)
			require.ErrorIs(t, runErr, tui.ErrCancelled)
		})
		assert.True(t, ticker.stopped.Load(), "watch ticker must be stopped on p exit")
		assert.Contains(t, printed, "after-watch-update")
	})

	t.Run("ctrl+c exits cleanly and stops watcher goroutine", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "state.json")
		require.NoError(t, os.WriteFile(path, []byte(`{"ok":true}`), 0o600))

		initialState := makeInitialWatchState(t, path)
		initialRoot := map[string]any{"ok": true}

		origTicker := newWatchTicker
		ticker := &fakeWatchTicker{ch: make(chan time.Time, 4)}
		tickerStarted := make(chan struct{})
		newWatchTicker = func(time.Duration) watchTicker {
			close(tickerStarted)
			return ticker
		}
		t.Cleanup(func() { newWatchTicker = origTicker })

		inR, inW := io.Pipe()
		defer func() { _ = inW.Close() }()
		var out bytes.Buffer

		go func() {
			<-tickerStarted
			_, _ = inW.Write([]byte{0x03})
			_ = inW.Close()
		}()

		runErr := runInteractiveWatch(
			context.Background(),
			watchRunOptions{
				FilePath:     path,
				Interval:     minWatchInterval,
				InitialState: initialState,
				RootData:     initialRoot,
				AppName:      "kvx",
				Width:        80,
				Height:       20,
				NoColor:      true,
			},
			tea.WithoutRenderer(),
			tea.WithoutSignalHandler(),
			tea.WithInput(inR),
			tea.WithOutput(&out),
		)
		require.ErrorIs(t, runErr, tui.ErrCancelled)
		assert.True(t, ticker.stopped.Load(), "watch ticker must be stopped on Ctrl+C")
	})

	t.Run("context cancellation tears down TUI and watcher with no goroutine leak", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "state.json")
		require.NoError(t, os.WriteFile(path, []byte(`{"ok":true}`), 0o600))

		initialState := makeInitialWatchState(t, path)
		initialRoot := map[string]any{"ok": true}

		osR, osW, err := os.Pipe()
		require.NoError(t, err)
		defer func() {
			_ = osR.Close()
			_ = osW.Close()
		}()
		var out bytes.Buffer

		origTicker := newWatchTicker
		ticker := &fakeWatchTicker{ch: make(chan time.Time, 4)}
		tickerStarted := make(chan struct{})
		newWatchTicker = func(time.Duration) watchTicker {
			close(tickerStarted)
			return ticker
		}
		t.Cleanup(func() { newWatchTicker = origTicker })

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		baseline := runtime.NumGoroutine()
		go func() {
			<-tickerStarted
			cancel()
		}()

		runErr := runInteractiveWatch(
			ctx,
			watchRunOptions{
				FilePath:     path,
				Interval:     minWatchInterval,
				InitialState: initialState,
				RootData:     initialRoot,
				AppName:      "kvx",
				Width:        80,
				Height:       20,
				NoColor:      true,
			},
			tea.WithoutRenderer(),
			tea.WithoutSignalHandler(),
			tea.WithInput(osR),
			tea.WithOutput(&out),
		)
		require.ErrorIs(t, runErr, tui.ErrCancelled)
		require.ErrorIs(t, runErr, context.Canceled)
		assert.True(t, ticker.stopped.Load(), "watch ticker must be stopped on ctx cancel")

		if runtime.GOOS == "windows" {
			// On Windows, Bubble Tea's cancelreader cannot interrupt a blocking ReadFile
			// on an anonymous os.Pipe handle (only console handles are cancelable). Close
			// the write end to unblock the input reader before checking goroutine teardown;
			// non-Windows keeps testing teardown with the pipe still open.
			require.NoError(t, osW.Close())
		}

		assert.Eventually(t, func() bool {
			return runtime.NumGoroutine() <= baseline+2
		}, 3*time.Second, 10*time.Millisecond, "expected goroutine count to settle near baseline")
	})

	t.Run("fails fast with ErrNonInteractive when no TTY and no custom options", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "state.json")
		require.NoError(t, os.WriteFile(path, []byte(`{"ok":true}`), 0o600))

		err := runInteractiveWatch(
			context.Background(),
			watchRunOptions{
				FilePath:     path,
				Interval:     minWatchInterval,
				InitialState: makeInitialWatchState(t, path),
				RootData:     map[string]any{"ok": true},
				AppName:      "kvx",
				Width:        80,
				Height:       20,
				NoColor:      true,
			},
		)
		require.ErrorIs(t, err, tui.ErrNonInteractive)
	})
}

func TestRootCmdWatch_Integration(t *testing.T) {
	t.Run("executes full rootCmd watch pipeline with --where, --auto-decode eager, and buffered --debug", func(t *testing.T) {
		resetRootCmdState()
		t.Cleanup(resetRootCmdState)

		origXDG := os.Getenv("XDG_CONFIG_HOME")
		require.NoError(t, os.Setenv("XDG_CONFIG_HOME", t.TempDir()))
		t.Cleanup(func() {
			if origXDG == "" {
				_ = os.Unsetenv("XDG_CONFIG_HOME")
			} else {
				_ = os.Setenv("XDG_CONFIG_HOME", origXDG)
			}
		})

		dir := t.TempDir()
		path := filepath.Join(dir, "items.json")
		require.NoError(t, os.WriteFile(path, []byte(`[{"name":"alpha-init","meta":"{\"active\":true}"}]`), 0o600))

		origTicker := newWatchTicker
		ticker := &fakeWatchTicker{ch: make(chan time.Time, 8)}
		tickerStarted := make(chan struct{})
		newWatchTicker = func(time.Duration) watchTicker {
			close(tickerStarted)
			return ticker
		}
		t.Cleanup(func() { newWatchTicker = origTicker })

		inR, inW := io.Pipe()
		defer func() { _ = inW.Close() }()
		out := newWatchNotifyWriter()

		origGetOpts := getProgramOptionsFn
		getProgramOptionsFn = func() ([]tea.ProgramOption, func()) {
			return []tea.ProgramOption{
				tea.WithoutSignalHandler(),
				tea.WithInput(inR),
				tea.WithOutput(out),
			}, func() {}
		}
		t.Cleanup(func() { getProgramOptionsFn = origGetOpts })

		// Capture stderr while rootCmd runs; watcher must not write live logs to stderr
		// before TUI exits (only post-exit printDebugEvents may emit to stderr).
		origStderr := os.Stderr
		errR, errW, pipeErr := os.Pipe()
		require.NoError(t, pipeErr)
		os.Stderr = errW
		t.Cleanup(func() { os.Stderr = origStderr })

		stderrBytesDuringRun := atomic.Int64{}
		var stderrBuf bytes.Buffer
		var stderrMu sync.Mutex
		var tuiExited atomic.Bool
		stderrDone := make(chan struct{})
		go func() {
			defer close(stderrDone)
			buf := make([]byte, 4096)
			for {
				n, rErr := errR.Read(buf)
				if n > 0 {
					stderrMu.Lock()
					stderrBuf.Write(buf[:n])
					stderrMu.Unlock()
					if !tuiExited.Load() {
						stderrBytesDuringRun.Add(int64(n))
					}
				}
				if rErr != nil {
					return
				}
			}
		}()

		go func() {
			// Wait until initial view renders AND watcher goroutine is live before mutating the file.
			<-tickerStarted
			out.WaitFor("alpha-init", 5*time.Second)

			// Trigger a transient parse error under --debug, then atomic valid update.
			_ = os.WriteFile(path, []byte(`[{"name":"broken`), 0o600)
			ticker.ch <- time.Now()
			time.Sleep(20 * time.Millisecond)

			tmp := filepath.Join(dir, "items.json.next")
			_ = os.WriteFile(tmp, []byte(`[
				{"name":"alpha-inactive","meta":"{\"active\":false}"},
				{"name":"beta-reloaded","meta":"{\"active\":true}"}
			]`), 0o600)
			_ = os.Rename(tmp, path)
			ticker.ch <- time.Now()

			out.WaitFor("beta-reloaded", 5*time.Second)
			tuiExited.Store(true)
			_, _ = inW.Write([]byte("q"))
			_ = inW.Close()
		}()

		origArgs := os.Args
		t.Cleanup(func() { os.Args = origArgs })
		os.Args = []string{
			"kvx", path, "-i", "--watch", "50ms",
			"--where", `_.meta.active == true`,
			"--auto-decode", "eager",
			"--width", "90", "--height", "22", "--no-color", "--debug",
		}
		err := Execute()
		_ = errW.Close()
		<-stderrDone
		_ = errR.Close()

		require.NoError(t, err)
		assert.True(t, ticker.stopped.Load())
		assert.Contains(t, out.String(), "beta-reloaded")
		assert.NotContains(t, out.String(), "alpha-inactive")
		assert.Zero(t, stderrBytesDuringRun.Load(), "watcher must not write directly to stderr while TUI is active")
	})

	t.Run("lone F10 startup key does not bypass watch interactive mode", func(t *testing.T) {
		resetRootCmdState()
		t.Cleanup(resetRootCmdState)

		origXDG := os.Getenv("XDG_CONFIG_HOME")
		require.NoError(t, os.Setenv("XDG_CONFIG_HOME", t.TempDir()))
		t.Cleanup(func() {
			if origXDG == "" {
				_ = os.Unsetenv("XDG_CONFIG_HOME")
			} else {
				_ = os.Setenv("XDG_CONFIG_HOME", origXDG)
			}
		})

		dir := t.TempDir()
		path := filepath.Join(dir, "state.json")
		require.NoError(t, os.WriteFile(path, []byte(`{"status":"f10-init"}`), 0o600))

		origTicker := newWatchTicker
		ticker := &fakeWatchTicker{ch: make(chan time.Time, 4)}
		newWatchTicker = func(time.Duration) watchTicker { return ticker }
		t.Cleanup(func() { newWatchTicker = origTicker })

		inR, inW := io.Pipe()
		defer func() { _ = inW.Close() }()
		var out bytes.Buffer

		origGetOpts := getProgramOptionsFn
		getProgramOptionsFn = func() ([]tea.ProgramOption, func()) {
			return []tea.ProgramOption{
				tea.WithoutSignalHandler(),
				tea.WithInput(inR),
				tea.WithOutput(&out),
			}, func() {}
		}
		t.Cleanup(func() { getProgramOptionsFn = origGetOpts })

		origArgs := os.Args
		t.Cleanup(func() { os.Args = origArgs })
		os.Args = []string{"kvx", path, "-i", "--watch", "50ms", "--press", "<F10>", "--width", "80", "--height", "20", "--no-color"}

		// If the lone-F10 CLI bypass ran, static table output would be printed to os.Stdout.
		// With --watch, Bubble Tea runs on the injected TUI output and exits cleanly on F10.
		stdout := captureOutput(t, func() {
			require.NoError(t, Execute())
		})
		assert.Empty(t, stdout, "--watch must not run the non-interactive lone-F10 stdout bypass")
		assert.True(t, ticker.stopped.Load())
		assert.Contains(t, out.String(), "f10-init")
	})
}

func TestWatchCLIHelperProcess(t *testing.T) {
	if os.Getenv("KVX_TEST_WATCH_CLI_HELPER") != "1" {
		return
	}
	resetRootCmdState()
	sepIdx := -1
	for i, arg := range os.Args {
		if arg == "--" {
			sepIdx = i
			break
		}
	}
	if sepIdx < 0 {
		os.Exit(99)
	}
	os.Args = append([]string{"kvx"}, os.Args[sepIdx+1:]...)
	if err := Execute(); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestRootCmdWatch_CLIExitCodes(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "sample.json")
	require.NoError(t, os.WriteFile(sample, []byte(`{"a":1}`), 0o600))

	formSchema := filepath.Join(dir, "form_schema.json")
	require.NoError(t, os.WriteFile(formSchema, []byte(`{
		"type": "object",
		"x-kvx-form": {
			"title": "Deploy",
			"target": "deploy"
		},
		"properties": {
			"env": {"type": "string"}
		}
	}`), 0o600))

	cases := []struct {
		name    string
		args    []string
		wantRC  int
		wantErr string
	}{
		{
			name:    "missing interactive flag exits 2",
			args:    []string{sample, "--watch", "1s"},
			wantRC:  2,
			wantErr: "requires interactive mode (-i)",
		},
		{
			name:    "missing file arg exits 2",
			args:    []string{"-i", "--watch", "1s"},
			wantRC:  2,
			wantErr: "requires a file argument",
		},
		{
			name:    "stdin dash arg exits 2",
			args:    []string{"-", "-i", "--watch", "1s"},
			wantRC:  2,
			wantErr: "stdin '-' is not supported",
		},
		{
			name:    "zero duration exits 2",
			args:    []string{sample, "-i", "--watch", "0s"},
			wantRC:  2,
			wantErr: "must be positive",
		},
		{
			name:    "negative duration exits 2",
			args:    []string{sample, "-i", "--watch", "-1s"},
			wantRC:  2,
			wantErr: "must be positive",
		},
		{
			name:    "sub-minimum duration exits 2",
			args:    []string{sample, "-i", "--watch", "10ms"},
			wantRC:  2,
			wantErr: "must be at least",
		},
		{
			name:    "snapshot conflict exits 2",
			args:    []string{sample, "-i", "--snapshot", "--watch", "1s"},
			wantRC:  2,
			wantErr: "cannot be used with --snapshot",
		},
		{
			name:    "config conflict exits 2",
			args:    []string{"--config", "-i", "--watch", "1s"},
			wantRC:  2,
			wantErr: "cannot be used with --config",
		},
		{
			name:    "non-TTY preflight exits 1 with actionable hint",
			args:    []string{sample, "-i", "--watch", "100ms"},
			wantRC:  1,
			wantErr: "--snapshot",
		},
		{
			name:    "non-TTY preflight still runs with lone F10 when --watch is set",
			args:    []string{sample, "-i", "--watch", "100ms", "--press", "<F10>"},
			wantRC:  1,
			wantErr: "--snapshot",
		},
	}

	exe, err := os.Executable()
	require.NoError(t, err)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmdArgs := append([]string{"-test.run=TestWatchCLIHelperProcess", "--"}, tc.args...)
			cmd := exec.CommandContext(t.Context(), exe, cmdArgs...)
			cmd.Env = append(os.Environ(), "KVX_TEST_WATCH_CLI_HELPER=1", "XDG_CONFIG_HOME="+t.TempDir())
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr

			err := cmd.Run()
			var exitErr *exec.ExitError
			require.ErrorAs(t, err, &exitErr, "expected non-zero exit for %v; stdout=%q stderr=%q", tc.args, stdout.String(), stderr.String())
			assert.Equal(t, tc.wantRC, exitErr.ExitCode(), "stderr=%q", stderr.String())
			assert.Contains(t, stderr.String(), tc.wantErr)
		})
	}

	interactiveCases := []struct {
		name    string
		args    []string
		wantRC  int
		wantErr string
	}{
		{
			name:    "directory target exits 2",
			args:    []string{dir, "-i", "--watch", "100ms"},
			wantRC:  2,
			wantErr: "not a regular file",
		},
		{
			name:    "x-kvx-form schema with --watch exits 2",
			args:    []string{sample, "-i", "--watch", "100ms", "--schema", formSchema},
			wantRC:  2,
			wantErr: "cannot be used with x-kvx-form schemas",
		},
	}
	for _, tc := range interactiveCases {
		t.Run(tc.name, func(t *testing.T) {
			cmdArgs := append([]string{"-test.run=TestWatchInteractiveHelperProcess", "--"}, tc.args...)
			cmd := exec.CommandContext(t.Context(), exe, cmdArgs...)
			cmd.Env = append(os.Environ(), "KVX_TEST_WATCH_INTERACTIVE_HELPER=1", "XDG_CONFIG_HOME="+t.TempDir())
			var stderr bytes.Buffer
			cmd.Stderr = &stderr

			err := cmd.Run()
			var exitErr *exec.ExitError
			require.ErrorAs(t, err, &exitErr, "expected exit %d; stderr=%q", tc.wantRC, stderr.String())
			assert.Equal(t, tc.wantRC, exitErr.ExitCode(), "stderr=%q", stderr.String())
			assert.Contains(t, stderr.String(), tc.wantErr)
		})
	}
}

func TestWatchInteractiveHelperProcess(t *testing.T) {
	if os.Getenv("KVX_TEST_WATCH_INTERACTIVE_HELPER") != "1" {
		return
	}
	resetRootCmdState()
	getProgramOptionsFn = func() ([]tea.ProgramOption, func()) {
		return []tea.ProgramOption{tea.WithoutRenderer()}, func() {}
	}
	sepIdx := -1
	for i, arg := range os.Args {
		if arg == "--" {
			sepIdx = i
			break
		}
	}
	if sepIdx < 0 {
		os.Exit(99)
	}
	os.Args = append([]string{"kvx"}, os.Args[sepIdx+1:]...)
	if err := Execute(); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestBuildWatchTUIConfigAndDebugCollectorConcurrency(t *testing.T) {
	t.Parallel()

	splitMode := "always"
	splitRatio := 0.35
	allowEdit := false
	keyColWidth := 28
	debounceMs := 120
	searchLimit := 250
	scrollBuf := 10
	virtScroll := true
	themeCfg := ui.ThemeConfigFile{
		SplitPreview: &splitMode,
		SplitRatio:   &splitRatio,
		Display: ui.DisplayConfig{
			KeyColWidth: &keyColWidth,
		},
		Performance: tui.PerformanceConfig{
			FilterDebounceMs:  &debounceMs,
			SearchResultLimit: &searchLimit,
			ScrollBufferRows:  &scrollBuf,
			VirtualScrolling:  &virtScroll,
		},
		Features: ui.FeaturesConfig{
			AllowEditInput: &allowEdit,
		},
	}
	themeCfg.Menu.F1.Popup.Title = "Custom Help"
	themeCfg.Help.CEL.FunctionExamples = map[string]tui.FunctionExampleValue{
		"filter": {Description: "Filter list", Examples: []string{"_.items.filter(x, x.ok)"}},
	}
	hints := map[string]formatter.ColumnHint{
		"name": {DisplayName: "Service", MaxWidth: 24, Priority: 1},
	}
	ds := &tui.DisplaySchema{}

	liveCfg := buildWatchTUIConfig(
		"my-app",
		themeCfg,
		true,
		func(string) {},
		"_.items",
		100,
		30,
		[]string{"j"},
		true,
		"eager",
		hints,
		ds,
	)

	assert.Equal(t, "my-app", liveCfg.AppName)
	assert.Equal(t, 100, liveCfg.Width)
	assert.Equal(t, 30, liveCfg.Height)
	assert.True(t, liveCfg.NoColor)
	assert.True(t, liveCfg.DebugEnabled)
	assert.Equal(t, "_.items", liveCfg.InitialExpr)
	assert.Equal(t, []string{"j"}, liveCfg.StartKeys)
	require.NotNil(t, liveCfg.AllowEditInput)
	assert.False(t, *liveCfg.AllowEditInput)
	assert.Equal(t, "always", liveCfg.SplitPreview)
	assert.InDelta(t, 0.35, liveCfg.SplitRatio, 0.001)
	assert.Equal(t, "eager", liveCfg.AutoDecode)
	assert.Equal(t, 28, liveCfg.KeyColWidth)
	assert.Equal(t, "Custom Help", liveCfg.HelpAboutTitle)
	require.NotNil(t, liveCfg.Performance)
	assert.Equal(t, 120, *liveCfg.Performance.FilterDebounceMs)
	assert.Equal(t, 250, *liveCfg.Performance.SearchResultLimit)
	assert.Equal(t, 10, *liveCfg.Performance.ScrollBufferRows)
	assert.True(t, *liveCfg.Performance.VirtualScrolling)
	assert.Contains(t, liveCfg.FunctionExamples, "filter")
	assert.Equal(t, "Service", liveCfg.ColumnHints["name"].DisplayName)
	assert.Same(t, ds, liveCfg.DisplaySchema)

	// Verify debugCollector is safe for concurrent writes and snapshot reads under -race.
	dc := newDebugCollector(true, 50)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 30 {
				dc.Printf("event %d", 1)
				_ = dc.Events()
			}
		}()
	}
	wg.Wait()
	assert.LessOrEqual(t, len(dc.Events()), 50)
}
