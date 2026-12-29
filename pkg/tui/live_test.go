package tui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLivePublisher_LatestWinsAndCoalescing(t *testing.T) {
	t.Parallel()

	pub := NewLivePublisher()
	defer pub.Close()

	// Publish a burst of 100 updates without any reader; must never block and only latest remains.
	for i := 1; i <= 100; i++ {
		require.True(t, pub.Publish(map[string]any{"step": i}))
	}

	select {
	case got, ok := <-pub.Channel():
		require.True(t, ok)
		assert.Equal(t, map[string]any{"step": 100}, got)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for coalesced snapshot")
	}

	// Channel must now be empty.
	select {
	case extra := <-pub.Channel():
		t.Fatalf("expected empty channel after draining latest snapshot, got %#v", extra)
	default:
	}
}

func TestLivePublisher_MonotonicSequenceGuard(t *testing.T) {
	t.Parallel()

	t.Run("drops equal and older sequence numbers", func(t *testing.T) {
		t.Parallel()

		pub := NewLivePublisher()
		defer pub.Close()

		require.True(t, pub.PublishSeq(0, "initial-zero"))
		assert.False(t, pub.PublishSeq(0, "duplicate-zero"))
		require.True(t, pub.PublishSeq(5, "completed"))
		assert.False(t, pub.PublishSeq(4, "stale-ticker"))
		assert.False(t, pub.PublishSeq(5, "duplicate-five"))

		got := <-pub.Channel()
		assert.Equal(t, "completed", got)
	})

	t.Run("NextSeq coordinates async builders with Publish", func(t *testing.T) {
		t.Parallel()

		pub := NewLivePublisher()
		defer pub.Close()

		staleSeq := pub.NextSeq()
		require.Equal(t, uint64(1), staleSeq)

		// Completion publishes first via Publish (allocates seq 2).
		require.True(t, pub.Publish("final-state"))

		// Delayed ticker finishes building snapshot for seq 1 and tries to publish.
		assert.False(t, pub.PublishSeq(staleSeq, "stale-state"))

		// Subsequent NextSeq advances past highest published sequence.
		nextSeq := pub.NextSeq()
		require.Greater(t, nextSeq, uint64(2))
		require.True(t, pub.PublishSeq(nextSeq, "newer-state"))

		got := <-pub.Channel()
		assert.Equal(t, "newer-state", got)
	})

	t.Run("MaxUint64 sentinel cannot be overwritten by wraparound", func(t *testing.T) {
		t.Parallel()

		pub := NewLivePublisher()
		defer pub.Close()

		require.True(t, pub.PublishSeq(math.MaxUint64, "terminal"))
		assert.False(t, pub.Publish("after-terminal"))
		assert.False(t, pub.PublishSeq(math.MaxUint64, "dup-terminal"))
		assert.False(t, pub.PublishSeq(1, "stale"))
		assert.Equal(t, uint64(math.MaxUint64), pub.NextSeq())

		got := <-pub.Channel()
		assert.Equal(t, "terminal", got)
	})
}

func TestLivePublisher_NilAndZeroValueSafety(t *testing.T) {
	t.Parallel()

	var nilPub *LivePublisher
	assert.Nil(t, nilPub.Channel())
	assert.Equal(t, uint64(0), nilPub.NextSeq())
	assert.False(t, nilPub.Publish("x"))
	assert.False(t, nilPub.PublishSeq(1, "x"))
	assert.NotPanics(t, func() { nilPub.Close() })

	var zeroPub LivePublisher
	assert.Nil(t, zeroPub.Channel())
	assert.Equal(t, uint64(0), zeroPub.NextSeq())
	assert.False(t, zeroPub.Publish("x"))
	assert.False(t, zeroPub.PublishSeq(1, "x"))
	assert.NotPanics(t, func() { zeroPub.Close() })

	pub := NewLivePublisher()
	defer pub.Close()
	require.True(t, pub.Publish("keep-me"))
	// Nil and typed-nil snapshots are ignored and must not evict a buffered snapshot or advance sequence.
	var (
		nilPtr   *struct{ Name string }
		nilMap   map[string]any
		nilSlice []any
		nilFunc  func()
		nilChan  chan int
	)
	for _, bad := range []any{nil, nilPtr, nilMap, nilSlice, nilFunc, nilChan} {
		assert.False(t, pub.Publish(bad))
		assert.False(t, pub.PublishSeq(99, bad))
	}
	// Verify buffered snapshot was preserved and sequence stayed at 1 so seq=2 is accepted.
	assert.Equal(t, "keep-me", <-pub.Channel())
	require.True(t, pub.PublishSeq(2, "valid-after-nil"))
	assert.Equal(t, "valid-after-nil", <-pub.Channel())
}

func TestLivePublisher_ClosePreservesFinalSnapshotAndIsIdempotent(t *testing.T) {
	t.Parallel()

	pub := NewLivePublisher()
	require.True(t, pub.Publish("final"))
	pub.Close()
	pub.Close() // idempotent

	assert.False(t, pub.Publish("after-close"))
	assert.False(t, pub.PublishSeq(100, "after-close"))

	got, ok := <-pub.Channel()
	require.True(t, ok)
	assert.Equal(t, "final", got)

	_, ok = <-pub.Channel()
	assert.False(t, ok, "channel must be closed after draining final snapshot")
}

func TestLivePublisher_ConcurrentPublishAndClose(t *testing.T) {
	t.Parallel()

	for range 20 {
		pub := NewLivePublisher()
		var wg sync.WaitGroup

		// Multiple concurrent writers mixing Publish and NextSeq/PublishSeq.
		for w := range 8 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for i := range 200 {
					if i%2 == 0 {
						pub.Publish(map[string]any{"writer": id, "iter": i})
					} else {
						seq := pub.NextSeq()
						pub.PublishSeq(seq, map[string]any{"writer": id, "iter": i})
					}
				}
			}(w)
		}

		// Concurrent reader draining until close.
		readDone := make(chan struct{})
		go func() {
			defer close(readDone)
			for range pub.Channel() {
			}
		}()

		// Multiple concurrent closers racing against writers and reader.
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				time.Sleep(time.Millisecond)
				pub.Close()
			}()
		}

		wg.Wait()
		pub.Close()

		select {
		case <-readDone:
		case <-time.After(5 * time.Second):
			t.Fatal("reader did not exit after Close")
		}
	}
}

func headlessLiveConfig() Config {
	cfg := DefaultConfig()
	cfg.Width = 80
	cfg.Height = 20
	cfg.NoColor = true
	return cfg
}

func TestRunLive_ValidationAndPreCancelledContext(t *testing.T) {
	t.Run("nil workFn returns error", func(t *testing.T) {
		err := RunLive(context.Background(), map[string]any{}, headlessLiveConfig(), nil, tea.WithoutRenderer())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "workFn is required")
	})

	t.Run("pre-cancelled context fails immediately without running workFn", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		var ran atomic.Bool
		err := RunLive(ctx, map[string]any{}, headlessLiveConfig(), func(_ context.Context, _ *LivePublisher) error {
			ran.Store(true)
			return nil
		}, tea.WithoutRenderer())
		require.ErrorIs(t, err, ErrCancelled)
		require.ErrorIs(t, err, context.Canceled)
		assert.False(t, ran.Load(), "workFn must not execute when ctx is already cancelled")
	})

	t.Run("pre-expired deadline wraps ErrCancelled and DeadlineExceeded", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()

		err := RunLive(ctx, map[string]any{}, headlessLiveConfig(), func(_ context.Context, _ *LivePublisher) error {
			return nil
		}, tea.WithoutRenderer())
		require.ErrorIs(t, err, ErrCancelled)
		require.ErrorIs(t, err, context.DeadlineExceeded)
	})
}

type substringNotifyWriter struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	needle  string
	matched chan struct{}
	once    sync.Once
}

func newSubstringNotifyWriter(needle string) *substringNotifyWriter {
	return &substringNotifyWriter{
		needle:  needle,
		matched: make(chan struct{}),
	}
}

func (w *substringNotifyWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	n, err := w.buf.Write(p)
	found := strings.Contains(w.buf.String(), w.needle)
	w.mu.Unlock()
	if found {
		w.once.Do(func() { close(w.matched) })
	}
	return n, err
}

func (w *substringNotifyWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func TestRunLive_HappyPathStreamsUpdatesAndClosesCleanly(t *testing.T) {
	inR, inW := io.Pipe()
	defer func() { _ = inW.Close() }()
	out := newSubstringNotifyWriter("completed-final")

	initial := map[string]any{"phase": "starting"}

	go func() {
		select {
		case <-out.matched:
		case <-time.After(5 * time.Second):
		}
		_, _ = inW.Write([]byte("q"))
		_ = inW.Close()
	}()

	err := RunLive(
		context.Background(),
		initial,
		headlessLiveConfig(),
		func(_ context.Context, pub *LivePublisher) error {
			if !pub.Publish(map[string]any{"phase": "running", "step": 1}) {
				return errors.New("expected first Publish to succeed")
			}
			if !pub.Publish(map[string]any{"phase": "completed-final", "step": 2}) {
				return errors.New("expected second Publish to succeed")
			}
			return nil
		},
		tea.WithoutSignalHandler(),
		tea.WithInput(inR),
		tea.WithOutput(out),
	)
	require.NoError(t, err)
	assert.Contains(t, out.String(), "completed-final", "TUI must render the streamed final snapshot")
}

func TestRunLive_NilContextUsesBackground(t *testing.T) {
	inR, inW := io.Pipe()
	defer func() { _ = inW.Close() }()
	var outBuf bytes.Buffer

	workFinished := make(chan struct{})
	var sawNonNilCtx atomic.Bool
	go func() {
		<-workFinished
		time.Sleep(20 * time.Millisecond)
		_, _ = inW.Write([]byte("q"))
		_ = inW.Close()
	}()

	//nolint:staticcheck // Intentionally verifying nil context defensive fallback.
	err := RunLive(
		nil,
		map[string]any{"ok": true},
		headlessLiveConfig(),
		func(ctx context.Context, pub *LivePublisher) error {
			defer close(workFinished)
			sawNonNilCtx.Store(ctx != nil)
			pub.Publish(map[string]any{"ok": true, "done": true})
			return nil
		},
		tea.WithoutRenderer(),
		tea.WithoutSignalHandler(),
		tea.WithInput(inR),
		tea.WithOutput(&outBuf),
	)
	require.NoError(t, err)
	assert.True(t, sawNonNilCtx.Load(), "workFn must receive a non-nil context when RunLive ctx is nil")
}

func TestRunLive_WorkErrorReturnedAfterUserExit(t *testing.T) {
	inR, inW := io.Pipe()
	defer func() { _ = inW.Close() }()
	var outBuf bytes.Buffer

	sentinelErr := errors.New("pipeline failed")
	workFinished := make(chan struct{})

	go func() {
		<-workFinished
		time.Sleep(30 * time.Millisecond)
		_, _ = inW.Write([]byte("q"))
		_ = inW.Close()
	}()

	err := RunLive(
		context.Background(),
		map[string]any{"status": "running"},
		headlessLiveConfig(),
		func(_ context.Context, pub *LivePublisher) error {
			defer close(workFinished)
			pub.Publish(map[string]any{"status": "failed"})
			return sentinelErr
		},
		tea.WithoutRenderer(),
		tea.WithoutSignalHandler(),
		tea.WithInput(inR),
		tea.WithOutput(&outBuf),
	)
	require.ErrorIs(t, err, sentinelErr)
	assert.NotErrorIs(t, err, ErrCancelled)
}

func TestRunLive_EarlyUserExitCancelsWorkAndWaitsForTeardown(t *testing.T) {
	keys := []struct {
		name  string
		input []byte
	}{
		{name: "quit with q", input: []byte("q")},
		{name: "quit with ctrl+c", input: []byte{0x03}},
	}

	for _, tc := range keys {
		t.Run(tc.name, func(t *testing.T) {
			inR, inW := io.Pipe()
			defer func() { _ = inW.Close() }()
			var outBuf bytes.Buffer

			workStarted := make(chan struct{})
			var ctxCancelled atomic.Bool
			var teardownCompleted atomic.Bool

			go func() {
				<-workStarted
				time.Sleep(20 * time.Millisecond)
				_, _ = inW.Write(tc.input)
				_ = inW.Close()
			}()

			err := RunLive(
				context.Background(),
				map[string]any{"status": "running"},
				headlessLiveConfig(),
				func(ctx context.Context, pub *LivePublisher) error {
					pub.Publish(map[string]any{"status": "working"})
					close(workStarted)
					<-ctx.Done()
					ctxCancelled.Store(true)
					// Simulate bounded cleanup before returning to verify RunLive waits for teardown.
					time.Sleep(30 * time.Millisecond)
					teardownCompleted.Store(true)
					return ctx.Err()
				},
				tea.WithoutRenderer(),
				tea.WithoutSignalHandler(),
				tea.WithInput(inR),
				tea.WithOutput(&outBuf),
			)

			require.ErrorIs(t, err, ErrCancelled)
			assert.True(t, ctxCancelled.Load(), "workFn context must be cancelled on early TUI exit")
			assert.True(t, teardownCompleted.Load(), "RunLive must wait for workFn goroutine cleanup before returning")
		})
	}
}

func TestRunLive_EarlyUserExitReturnsErrCancelledEvenWhenWorkReturnsNil(t *testing.T) {
	inR, inW := io.Pipe()
	defer func() { _ = inW.Close() }()
	var outBuf bytes.Buffer

	workStarted := make(chan struct{})
	go func() {
		<-workStarted
		time.Sleep(20 * time.Millisecond)
		_, _ = inW.Write([]byte("q"))
		_ = inW.Close()
	}()

	err := RunLive(
		context.Background(),
		map[string]any{"status": "running"},
		headlessLiveConfig(),
		func(ctx context.Context, _ *LivePublisher) error {
			close(workStarted)
			<-ctx.Done()
			return nil
		},
		tea.WithoutRenderer(),
		tea.WithoutSignalHandler(),
		tea.WithInput(inR),
		tea.WithOutput(&outBuf),
	)
	require.ErrorIs(t, err, ErrCancelled)
}

func TestRunLive_ParentContextCancellationStopsTUIAndWork(t *testing.T) {
	t.Run("io.Pipe input cancels cleanly", func(t *testing.T) {
		inR, inW := io.Pipe()
		defer func() { _ = inW.Close() }()
		var outBuf bytes.Buffer

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		workStarted := make(chan struct{})
		var teardownCompleted atomic.Bool

		go func() {
			<-workStarted
			time.Sleep(30 * time.Millisecond)
			cancel()
		}()

		err := RunLive(
			ctx,
			map[string]any{"status": "running"},
			headlessLiveConfig(),
			func(workCtx context.Context, _ *LivePublisher) error {
				close(workStarted)
				<-workCtx.Done()
				time.Sleep(20 * time.Millisecond)
				teardownCompleted.Store(true)
				return workCtx.Err()
			},
			tea.WithoutRenderer(),
			tea.WithoutSignalHandler(),
			tea.WithInput(inR),
			tea.WithOutput(&outBuf),
		)

		require.ErrorIs(t, err, ErrCancelled)
		require.ErrorIs(t, err, context.Canceled)
		assert.True(t, teardownCompleted.Load(), "RunLive must wait for workFn cleanup on parent ctx cancellation")
	})

	t.Run("unclosed os.Pipe drains read loop without racing or stealing subsequent bytes", func(t *testing.T) {
		osR, osW, err := os.Pipe()
		require.NoError(t, err)
		defer func() {
			_ = osR.Close()
			_ = osW.Close()
		}()
		var outBuf bytes.Buffer

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		workStarted := make(chan struct{})
		go func() {
			<-workStarted
			time.Sleep(30 * time.Millisecond)
			cancel()
		}()

		runErr := RunLive(
			ctx,
			map[string]any{"status": "running"},
			headlessLiveConfig(),
			func(workCtx context.Context, _ *LivePublisher) error {
				close(workStarted)
				<-workCtx.Done()
				return workCtx.Err()
			},
			tea.WithoutRenderer(),
			tea.WithoutSignalHandler(),
			tea.WithInput(osR),
			tea.WithOutput(&outBuf),
		)
		require.ErrorIs(t, runErr, ErrCancelled)
		require.ErrorIs(t, runErr, context.Canceled)

		// Verify the Bubble Tea read loop stopped cleanly and does not steal subsequent bytes.
		// On Windows, cancelreader cannot interrupt blocking ReadFile on anonymous os.Pipe handles
		// (only console handles are cancelable), so gate the non-stealing probe to non-Windows.
		if runtime.GOOS != "windows" {
			_, writeErr := osW.Write([]byte("X"))
			require.NoError(t, writeErr)
			buf := make([]byte, 1)
			n, readErr := osR.Read(buf)
			require.NoError(t, readErr)
			assert.Equal(t, 1, n)
			assert.Equal(t, "X", string(buf))
		}
	})

	t.Run("caller tea.WithContext option cannot override RunLive parent ctx cancellation", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			useSame bool
		}{
			{name: "background context override", useSame: false},
			{name: "same parent ctx override", useSame: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				osR, osW, err := os.Pipe()
				require.NoError(t, err)
				defer func() {
					_ = osR.Close()
					_ = osW.Close()
				}()
				var outBuf bytes.Buffer

				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()

				workStarted := make(chan struct{})
				go func() {
					<-workStarted
					time.Sleep(30 * time.Millisecond)
					cancel()
				}()

				optCtx := context.Background()
				if tc.useSame {
					optCtx = ctx
				}

				runErr := RunLive(
					ctx,
					map[string]any{"status": "running"},
					headlessLiveConfig(),
					func(workCtx context.Context, _ *LivePublisher) error {
						close(workStarted)
						<-workCtx.Done()
						return workCtx.Err()
					},
					tea.WithContext(optCtx),
					tea.WithoutRenderer(),
					tea.WithoutSignalHandler(),
					tea.WithInput(osR),
					tea.WithOutput(&outBuf),
				)
				require.ErrorIs(t, runErr, ErrCancelled)
				require.ErrorIs(t, runErr, context.Canceled)
				assert.NotErrorIs(t, runErr, tea.ErrProgramKilled)
			})
		}
	})
}

func TestRunLive_WorkPanicRestoresProgramAndRepanics(t *testing.T) {
	inR, inW := io.Pipe()
	defer func() { _ = inW.Close() }()
	var outBuf bytes.Buffer

	assert.PanicsWithValue(t, "unexpected worker panic", func() {
		_ = RunLive(
			context.Background(),
			map[string]any{"status": "running"},
			headlessLiveConfig(),
			func(_ context.Context, _ *LivePublisher) error {
				time.Sleep(20 * time.Millisecond)
				panic("unexpected worker panic")
			},
			tea.WithContext(context.Background()),
			tea.WithoutRenderer(),
			tea.WithoutSignalHandler(),
			tea.WithInput(inR),
			tea.WithOutput(&outBuf),
		)
	})
}

func BenchmarkLivePublisher_PublishBurst(b *testing.B) {
	pub := NewLivePublisher()
	defer pub.Close()
	snap := map[string]any{"status": "running"}

	b.ResetTimer()
	for range b.N {
		pub.Publish(snap)
	}
}

func BenchmarkLivePublisher_PublishSeqStale(b *testing.B) {
	pub := NewLivePublisher()
	defer pub.Close()
	pub.PublishSeq(100, map[string]any{"status": "done"})
	stale := map[string]any{"status": "running"}

	b.ResetTimer()
	for range b.N {
		pub.PublishSeq(50, stale)
	}
}

func TestRunLiveWithResult_PrintedToStdout(t *testing.T) {
	t.Run("completed stream with p returns PrintedToStdout true and writes output", func(t *testing.T) {
		inR, inW := io.Pipe()
		defer func() { _ = inW.Close() }()
		out := newSubstringNotifyWriter("completed-final")

		go func() {
			select {
			case <-out.matched:
			case <-time.After(5 * time.Second):
			}
			_, _ = inW.Write([]byte("p"))
			_ = inW.Close()
		}()

		var (
			res RunResult
			err error
		)
		stdout := captureTUIStdout(t, func() {
			res, err = RunLiveWithResult(
				context.Background(),
				map[string]any{"phase": "starting"},
				headlessLiveConfig(),
				func(_ context.Context, pub *LivePublisher) error {
					pub.Publish(map[string]any{"phase": "completed-final"})
					return nil
				},
				tea.WithoutSignalHandler(),
				tea.WithInput(inR),
				tea.WithOutput(out),
			)
		})
		require.NoError(t, err)
		assert.True(t, res.PrintedToStdout)
		assert.Contains(t, stdout, "completed-final")
	})

	t.Run("completed stream with q returns PrintedToStdout false and empty stdout", func(t *testing.T) {
		inR, inW := io.Pipe()
		defer func() { _ = inW.Close() }()
		out := newSubstringNotifyWriter("completed-final")

		go func() {
			select {
			case <-out.matched:
			case <-time.After(5 * time.Second):
			}
			_, _ = inW.Write([]byte("q"))
			_ = inW.Close()
		}()

		var (
			res RunResult
			err error
		)
		stdout := captureTUIStdout(t, func() {
			res, err = RunLiveWithResult(
				context.Background(),
				map[string]any{"phase": "starting"},
				headlessLiveConfig(),
				func(_ context.Context, pub *LivePublisher) error {
					pub.Publish(map[string]any{"phase": "completed-final"})
					return nil
				},
				tea.WithoutSignalHandler(),
				tea.WithInput(inR),
				tea.WithOutput(out),
			)
		})
		require.NoError(t, err)
		assert.False(t, res.PrintedToStdout)
		assert.Empty(t, stdout)
	})

	t.Run("early exit with p preserves PrintedToStdout true alongside ErrCancelled", func(t *testing.T) {
		inR, inW := io.Pipe()
		defer func() { _ = inW.Close() }()
		out := newSubstringNotifyWriter("running")
		workStarted := make(chan struct{})

		go func() {
			<-workStarted
			select {
			case <-out.matched:
			case <-time.After(5 * time.Second):
			}
			_, _ = inW.Write([]byte("p"))
			_ = inW.Close()
		}()

		var (
			res RunResult
			err error
		)
		stdout := captureTUIStdout(t, func() {
			res, err = RunLiveWithResult(
				context.Background(),
				map[string]any{"phase": "running"},
				headlessLiveConfig(),
				func(ctx context.Context, _ *LivePublisher) error {
					close(workStarted)
					<-ctx.Done()
					return ctx.Err()
				},
				tea.WithoutSignalHandler(),
				tea.WithInput(inR),
				tea.WithOutput(out),
			)
		})
		require.ErrorIs(t, err, ErrCancelled)
		assert.True(t, res.PrintedToStdout)
		assert.Contains(t, stdout, "running")
	})

	t.Run("early exit with q returns PrintedToStdout false alongside ErrCancelled", func(t *testing.T) {
		inR, inW := io.Pipe()
		defer func() { _ = inW.Close() }()
		out := newSubstringNotifyWriter("running")
		workStarted := make(chan struct{})

		go func() {
			<-workStarted
			select {
			case <-out.matched:
			case <-time.After(5 * time.Second):
			}
			_, _ = inW.Write([]byte("q"))
			_ = inW.Close()
		}()

		var (
			res RunResult
			err error
		)
		stdout := captureTUIStdout(t, func() {
			res, err = RunLiveWithResult(
				context.Background(),
				map[string]any{"phase": "running"},
				headlessLiveConfig(),
				func(ctx context.Context, _ *LivePublisher) error {
					close(workStarted)
					<-ctx.Done()
					return ctx.Err()
				},
				tea.WithoutSignalHandler(),
				tea.WithInput(inR),
				tea.WithOutput(out),
			)
		})
		require.ErrorIs(t, err, ErrCancelled)
		assert.False(t, res.PrintedToStdout)
		assert.Empty(t, stdout)
	})
}
