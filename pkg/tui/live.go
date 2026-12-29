package tui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sync"

	tea "charm.land/bubbletea/v2"
)

// LivePublisher wraps a capacity-1 latest-wins channel compatible with Config.Updates.
// Slow TUI frames never block producers: publishing a newer snapshot evicts any unread
// older snapshot from the buffer. A monotonic sequence guard prevents delayed or
// out-of-order snapshots from overwriting newer state.
//
// All methods are safe for concurrent use across goroutines, and Close is idempotent.
type LivePublisher struct {
	mu           sync.Mutex
	ch           chan any
	closed       bool
	hasPublished bool
	lastSeq      uint64
	nextSeq      uint64
}

// NewLivePublisher creates a ready-to-use LivePublisher with a capacity-1 updates channel.
func NewLivePublisher() *LivePublisher {
	return &LivePublisher{
		ch: make(chan any, 1),
	}
}

// Channel returns the read-only snapshot stream suitable for Config.Updates.
// Returns nil on a nil or uninitialized publisher.
func (p *LivePublisher) Channel() <-chan any {
	if p == nil {
		return nil
	}
	return p.ch
}

// NextSeq allocates the next monotonically increasing sequence number (>= 1).
// Callers building snapshots asynchronously can reserve a sequence number before
// generating the payload and pass it to PublishSeq so stale snapshots are dropped
// if a newer snapshot publishes first.
func (p *LivePublisher) NextSeq() uint64 {
	if p == nil || p.ch == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.nextSeq < p.lastSeq {
		p.nextSeq = p.lastSeq
	}
	if p.nextSeq == math.MaxUint64 {
		return math.MaxUint64
	}
	p.nextSeq++
	return p.nextSeq
}

// Publish enqueues snapshot with the next monotonic sequence number, evicting any
// unread older snapshot without blocking. Returns true if snapshot was queued, or
// false if the publisher is nil/uninitialized/closed, snapshot is nil or a typed nil,
// or the sequence space has already reached math.MaxUint64.
func (p *LivePublisher) Publish(snapshot any) bool {
	if p == nil || isNilSnapshot(snapshot) {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.ch == nil {
		return false
	}
	if p.hasPublished && p.lastSeq == math.MaxUint64 {
		return false
	}
	if p.nextSeq < p.lastSeq {
		p.nextSeq = p.lastSeq
	}
	if p.nextSeq == math.MaxUint64 {
		return false
	}
	p.nextSeq++
	return p.publishLocked(p.nextSeq, snapshot)
}

// PublishSeq enqueues snapshot using caller-supplied sequence number seq, evicting
// any unread older snapshot without blocking. Returns true if snapshot was queued,
// or false if the publisher is nil/uninitialized/closed, snapshot is nil or a typed nil,
// or an equal or higher sequence number has already been published.
func (p *LivePublisher) PublishSeq(seq uint64, snapshot any) bool {
	if p == nil || isNilSnapshot(snapshot) {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.ch == nil {
		return false
	}
	if p.hasPublished && seq <= p.lastSeq {
		return false
	}
	return p.publishLocked(seq, snapshot)
}

// isNilSnapshot mirrors loader.LoadObject's nil check so typed-nil payloads
// cannot evict queued valid snapshots or advance sequence state.
func isNilSnapshot(snapshot any) bool {
	if snapshot == nil {
		return true
	}
	rv := reflect.ValueOf(snapshot)
	k := rv.Kind()
	return (k == reflect.Pointer || k == reflect.Slice || k == reflect.Map || k == reflect.Interface || k == reflect.Func || k == reflect.Chan) && rv.IsNil()
}

func (p *LivePublisher) publishLocked(seq uint64, snapshot any) bool {
	// Evict any unread older snapshot so capacity-1 delivery stays non-blocking.
	select {
	case <-p.ch:
	default:
	}
	p.ch <- snapshot
	p.hasPublished = true
	p.lastSeq = seq
	if p.nextSeq < seq {
		p.nextSeq = seq
	}
	return true
}

// Close closes the underlying updates channel so the TUI stops listening cleanly
// after draining any already-buffered final snapshot. Close is idempotent and safe
// to call concurrently with Publish and PublishSeq.
func (p *LivePublisher) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.ch == nil {
		return
	}
	p.closed = true
	close(p.ch)
}

// RunLive launches the interactive TUI with root and cfg while running workFn
// concurrently in a managed goroutine wired to cfg.Updates via a LivePublisher.
//
// RunLive manages cfg.Updates internally (overriding any pre-set cfg.Updates) and
// closes the publisher automatically when workFn returns so the TUI drains any final
// snapshot and remains interactive until the user exits.
//
// Lifecycle guarantees:
//   - If ctx is already cancelled, RunLive returns an error wrapping ErrCancelled
//     and ctx.Err() without starting workFn or the TUI.
//   - If ctx is cancelled at any point while RunLive is active (including after
//     workFn finishes while the TUI is still open), both the TUI and workFn are
//     stopped cleanly, RunLive waits for workFn to return, and returns an error
//     wrapping ErrCancelled and ctx.Err().
//   - If the user exits the TUI before workFn returns (while ctx is still active),
//     RunLive cancels workFn's derived context, waits for workFn to return, and
//     returns ErrCancelled (wrapping tea.ErrInterrupted on OS interrupt).
//   - When workFn completes before the user exits and ctx is not cancelled, RunLive
//     returns workFn's error (or nil on success) after the user exits the TUI.
//
// teaOpts are forwarded to Bubble Tea (with context cancellation managed by RunLive).
// Unix TTYs and *os.File pipes drain cleanly on cancellation via Bubble Tea's cancel
// reader; callers supplying non-cancelable readers (such as *io.PipeReader) via
// tea.WithInput remain responsible for closing them on exit.
func RunLive(
	ctx context.Context,
	root any,
	cfg Config,
	workFn func(ctx context.Context, pub *LivePublisher) error,
	teaOpts ...tea.ProgramOption,
) error {
	_, err := RunLiveWithResult(ctx, root, cfg, workFn, teaOpts...)
	return err
}

// RunLiveWithResult launches the interactive TUI with root and cfg while running
// workFn concurrently in a managed goroutine wired to cfg.Updates via a
// LivePublisher, returning RunResult alongside any error to report whether output
// was written to os.Stdout via the output action.
//
// RunLiveWithResult enforces the same lifecycle and cancellation guarantees as
// RunLive, preserving RunResult across early-exit ErrCancelled returns (for
// example PrintedToStdout: true when the user exits via p / Alt+p / F11 while
// workFn is still running).
func RunLiveWithResult(
	ctx context.Context,
	root any,
	cfg Config,
	workFn func(ctx context.Context, pub *LivePublisher) error,
	teaOpts ...tea.ProgramOption,
) (RunResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if workFn == nil {
		return RunResult{}, fmt.Errorf("tui.RunLive: workFn is required")
	}
	if err := ctx.Err(); err != nil {
		return RunResult{}, fmt.Errorf("%w: %w", ErrCancelled, err)
	}

	pub := NewLivePublisher()
	cfg.Updates = pub.Channel()

	workCtx, cancelWork := context.WithCancel(ctx)
	defer cancelWork()

	tuiCtx, cancelTUI := context.WithCancel(ctx)
	defer cancelTUI()

	workDone := make(chan struct{})
	var (
		workErr   error
		workPanic any
	)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				workPanic = r
				cancelTUI()
			}
			pub.Close()
			close(workDone)
		}()
		workErr = workFn(workCtx, pub)
	}()

	res, runErr := RunWithResultContext(tuiCtx, root, cfg, teaOpts...)

	exitedEarly := false
	select {
	case <-workDone:
	default:
		exitedEarly = true
		cancelWork()
		<-workDone
	}

	if workPanic != nil {
		panic(workPanic)
	}

	if runErr != nil {
		if errors.Is(runErr, tea.ErrInterrupted) {
			if ctx.Err() != nil {
				return res, fmt.Errorf("%w: %w", ErrCancelled, ctx.Err())
			}
			if exitedEarly {
				return res, fmt.Errorf("%w: %w", ErrCancelled, runErr)
			}
			return res, workErr
		}
		return res, runErr
	}
	if ctx.Err() != nil {
		return res, fmt.Errorf("%w: %w", ErrCancelled, ctx.Err())
	}
	if exitedEarly {
		return res, ErrCancelled
	}
	return res, workErr
}
