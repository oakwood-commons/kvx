package tui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPrompts_FailFastWhenStdinNotTerminal(t *testing.T) {
	// Ensure stdin is a non-TTY pipe even if the test binary is invoked directly from a terminal.
	r, w, err := os.Pipe()
	require.NoError(t, err)
	defer func() {
		_ = r.Close()
		_ = w.Close()
	}()

	origStdin := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = origStdin }()

	ctx := context.Background()

	_, err = Confirm(ctx, "Proceed?")
	require.ErrorIs(t, err, ErrNonInteractive)

	_, err = PromptSecret(ctx, "API Token")
	require.ErrorIs(t, err, ErrNonInteractive)

	_, err = PromptText(ctx, "Username")
	require.ErrorIs(t, err, ErrNonInteractive)

	_, err = SelectOne(ctx, "Profile", []SelectOption{{Label: "default", Value: "default"}})
	require.ErrorIs(t, err, ErrNonInteractive)

	// Passing only custom output (nil input) still requires a terminal stdin.
	var out bytes.Buffer
	_, err = Confirm(ctx, "Proceed?", WithPromptIO(nil, &out))
	require.ErrorIs(t, err, ErrNonInteractive)
}

func TestConfirm_ChoicesDefaultsCancellationAndNoColor(t *testing.T) {
	t.Parallel()

	t.Run("explicit yes and no keys and queued trailing input cannot overwrite accepted answer", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		ok, err := Confirm(
			context.Background(),
			"Apply changes?",
			WithPromptIO(strings.NewReader("yn"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "✓ Apply changes?: Yes\n", out.String())
		assert.NotContains(t, out.String(), "\x1b")

		out.Reset()
		ok, err = Confirm(
			context.Background(),
			"Apply changes?",
			WithPromptDefaultConfirm(true),
			WithPromptIO(strings.NewReader("ny"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.False(t, ok)
		assert.Equal(t, "✓ Apply changes?: No\n", out.String())
	})

	t.Run("enter accepts default confirm boolean", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		ok, err := Confirm(
			context.Background(),
			"Continue?",
			WithPromptDefaultConfirm(true),
			WithPromptIO(strings.NewReader("\r"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.True(t, ok)

		out.Reset()
		ok, err = Confirm(
			context.Background(),
			"Continue?",
			WithPromptDefaultConfirm(false),
			WithPromptIO(strings.NewReader("\n"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("arrow toggle then enter", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		ok, err := Confirm(
			context.Background(),
			"Enable feature?",
			WithPromptIO(strings.NewReader("\x1b[C\r"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "✓ Enable feature?: Yes\n", out.String())
	})

	t.Run("esc and ctrl+c return ErrCancelled", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []string{"\x1b", "\x03"} {
			var out bytes.Buffer
			ok, err := Confirm(
				context.Background(),
				"Abort?",
				WithPromptIO(strings.NewReader(raw), &out),
				WithPromptNoColor(true),
			)
			require.ErrorIs(t, err, ErrCancelled)
			assert.False(t, ok)
			assert.Empty(t, out.String())
		}
	})

	t.Run("themed output via Theme and ThemeName vs NoColor", func(t *testing.T) {
		t.Parallel()
		var customOut bytes.Buffer
		ok, err := Confirm(
			context.Background(),
			"Styled?",
			WithPromptTheme(Theme{
				KeyColor:      lipgloss.Color("81"),
				ValueColor:    lipgloss.Color("246"),
				StatusSuccess: lipgloss.Color("114"),
			}),
			WithPromptIO(strings.NewReader("y"), &customOut),
		)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Contains(t, customOut.String(), "\x1b[")

		var warmOut, coolOut bytes.Buffer
		_, err = Confirm(
			context.Background(),
			"Preset?",
			WithPromptThemeName("warm"),
			WithPromptIO(strings.NewReader("y"), &warmOut),
		)
		require.NoError(t, err)
		_, err = Confirm(
			context.Background(),
			"Preset?",
			WithPromptThemeName("cool"),
			WithPromptIO(strings.NewReader("y"), &coolOut),
		)
		require.NoError(t, err)
		assert.Contains(t, warmOut.String(), "\x1b[")
		assert.Contains(t, coolOut.String(), "\x1b[")
		assert.NotEqual(t, warmOut.String(), coolOut.String())

		var plainOut bytes.Buffer
		ok, err = Confirm(
			context.Background(),
			"Plain?",
			WithPromptNoColor(true),
			WithPromptIO(strings.NewReader("y"), &plainOut),
		)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.NotContains(t, plainOut.String(), "\x1b")
	})
}

func TestPromptSecret_ValidationConfirmAndRedaction(t *testing.T) {
	t.Parallel()

	t.Run("single entry with custom mask validator retry and trailing enter guard", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		secret, err := PromptSecret(
			context.Background(),
			"Registry Password",
			WithPromptMask('*'),
			WithPromptPlaceholder("enter password"),
			WithPromptValidate(func(v string) error {
				if len(v) < 6 {
					return errors.New("password must be at least 6 characters")
				}
				return nil
			}),
			// Trailing extra newline after valid submission must not overwrite accepted secret.
			WithPromptIO(strings.NewReader("short\nsuper-secret-pw\n\n"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.Equal(t, "super-secret-pw", secret)
		assert.Contains(t, out.String(), "! password must be at least 6 characters")
		assert.Contains(t, out.String(), "✓ Registry Password: ********")
		assert.NotContains(t, out.String(), "super-secret-pw")
		assert.NotContains(t, out.String(), "short")
		assert.NotContains(t, out.String(), "\x1b")
	})

	t.Run("require confirm mismatch retry then match", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		input := strings.Join([]string{
			"alpha-token-1",
			"alpha-token-2", // mismatch -> resets back to initial entry
			"final-token-9",
			"final-token-9", // match
			"",
		}, "\n")

		secret, err := PromptSecret(
			context.Background(),
			"Signing Key",
			WithPromptRequireConfirm(true),
			WithPromptConfirmLabel("Re-enter Signing Key"),
			WithPromptIO(strings.NewReader(input), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.Equal(t, "final-token-9", secret)
		assert.Contains(t, out.String(), "values do not match")
		assert.Contains(t, out.String(), "✓ Signing Key: ••••••••")
		assert.NotContains(t, out.String(), "alpha-token")
		assert.NotContains(t, out.String(), "final-token-9")
	})

	t.Run("crlf line endings do not double-submit confirmation step", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		secret, err := PromptSecret(
			context.Background(),
			"Token",
			WithPromptRequireConfirm(true),
			WithPromptIO(strings.NewReader("crlf-secret\r\ncrlf-secret\r\n"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.Equal(t, "crlf-secret", secret)
		assert.NotContains(t, out.String(), "crlf-secret")
	})

	t.Run("esc and ctrl+c cancel without leaking secret", func(t *testing.T) {
		t.Parallel()
		for _, cancelSeq := range []string{"first-secret\n\x03", "partial-secret\x1b"} {
			var out bytes.Buffer
			val, err := PromptSecret(
				context.Background(),
				"Secret",
				WithPromptRequireConfirm(true),
				WithPromptIO(strings.NewReader(cancelSeq), &out),
				WithPromptNoColor(true),
			)
			require.ErrorIs(t, err, ErrCancelled)
			assert.Empty(t, val)
			assert.NotContains(t, out.String(), "secret")
		}
	})
}

func TestPromptText_DefaultPlaceholderValidationRegularFileAndCancel(t *testing.T) {
	t.Parallel()

	t.Run("empty enter returns default and ignores queued trailing line", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		got, err := PromptText(
			context.Background(),
			"Namespace",
			WithPromptDefault("default"),
			WithPromptPlaceholder("k8s namespace"),
			WithPromptIO(strings.NewReader("\nextra\n"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.Equal(t, "default", got)
		assert.Equal(t, "✓ Namespace: default\n", out.String())
	})

	t.Run("regular disk answer file works cleanly across platforms", func(t *testing.T) {
		t.Parallel()
		ansPath := filepath.Join(t.TempDir(), "answer.txt")
		require.NoError(t, os.WriteFile(ansPath, []byte("observability\n"), 0o600))
		f, err := os.Open(ansPath)
		require.NoError(t, err)
		defer func() { _ = f.Close() }()

		var out bytes.Buffer
		got, err := PromptText(
			context.Background(),
			"Namespace",
			WithPromptDefault("default"),
			WithPromptIO(f, &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.Equal(t, "observability", got)
		assert.Equal(t, "✓ Namespace: observability\n", out.String())
	})

	t.Run("validator rejects invalid value then accepts retry", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		got, err := PromptText(
			context.Background(),
			"Environment",
			WithPromptValidate(func(v string) error {
				if v != "dev" && v != "prod" {
					return errors.New("must be dev or prod")
				}
				return nil
			}),
			WithPromptIO(strings.NewReader("qa\nprod\n"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.Equal(t, "prod", got)
		assert.Contains(t, out.String(), "! must be dev or prod")
		assert.Contains(t, out.String(), "✓ Environment: prod\n")
	})

	t.Run("esc and ctrl+c return ErrCancelled", func(t *testing.T) {
		t.Parallel()
		for _, seq := range []string{"draft\x1b", "draft\x03"} {
			var out bytes.Buffer
			got, err := PromptText(
				context.Background(),
				"Namespace",
				WithPromptIO(strings.NewReader(seq), &out),
				WithPromptNoColor(true),
			)
			require.ErrorIs(t, err, ErrCancelled)
			assert.Empty(t, got)
			assert.Empty(t, out.String())
		}
	})
}

func TestSelectOne_ArrowNavigationFilterHeightAndSummary(t *testing.T) {
	t.Parallel()

	options := []SelectOption{
		{Label: "Development", Value: "dev", Description: "Sandbox cluster"},
		{Label: "Staging", Value: "staging", Description: "Pre-production"},
		{Label: "Production (US)", Value: "prod-us", Description: "Primary workload"},
		{Label: "Production (EU)", Value: "prod-eu", Description: "Secondary workload"},
	}

	t.Run("empty options fails fast with ErrEmptyOptions", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		_, err := SelectOne(
			context.Background(),
			"Environment",
			nil,
			WithPromptIO(strings.NewReader("\r"), &out),
		)
		require.ErrorIs(t, err, ErrEmptyOptions)
	})

	t.Run("arrow navigation with height bound leaves a clean 1-line summary and ignores queued keys", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		// Down, Down, Up -> lands on index 1 ("staging"); trailing Down+Enter after first Enter is ignored.
		got, err := SelectOne(
			context.Background(),
			"Environment",
			options,
			WithPromptMaxVisible(8),
			WithPromptHeight(4),
			WithPromptIO(strings.NewReader("\x1b[B\x1b[B\x1b[A\r\x1b[B\r"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.Equal(t, "staging", got)
		assert.Equal(t, "✓ Environment: Staging\n", out.String())
		assert.Equal(t, 1, len(strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")))
		assert.NotContains(t, out.String(), "\x1b")
	})

	t.Run("type-to-filter via WithPromptFilter(true) plus arrow refinement and esc behavior", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		// Filter "prod-" matches prod-us and prod-eu; Down selects prod-eu.
		got, err := SelectOne(
			context.Background(),
			"Cluster",
			options,
			WithPromptFilter(true),
			WithPromptIO(strings.NewReader("prod-\x1b[B\r"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.Equal(t, "prod-eu", got)
		assert.Equal(t, "✓ Cluster: Production (EU)\n", out.String())

		// Rapid double-tap Esc ("\x1b\x1b") cancels immediately.
		out.Reset()
		_, err = SelectOne(
			context.Background(),
			"Cluster",
			options,
			WithPromptFilter(true),
			WithPromptIO(strings.NewReader("prod-\x1b\x1b"), &out),
			WithPromptNoColor(true),
		)
		require.ErrorIs(t, err, ErrCancelled)

		// Empty filter in WithPromptFilter(true): single Esc cancels immediately.
		out.Reset()
		_, err = SelectOne(
			context.Background(),
			"Cluster",
			options,
			WithPromptFilter(true),
			WithPromptIO(strings.NewReader("\x1b"), &out),
			WithPromptNoColor(true),
		)
		require.ErrorIs(t, err, ErrCancelled)
	})

	t.Run("slash filter in default vim mode, double-esc cancel, and default option selection", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		got, err := SelectOne(
			context.Background(),
			"Cluster",
			options,
			WithPromptDefault("prod-us"),
			WithPromptIO(strings.NewReader("\r"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.Equal(t, "prod-us", got)

		out.Reset()
		got, err = SelectOne(
			context.Background(),
			"Cluster",
			options,
			WithPromptIO(strings.NewReader("/secondary\r"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.Equal(t, "prod-eu", got)

		out.Reset()
		_, err = SelectOne(
			context.Background(),
			"Cluster",
			options,
			WithPromptIO(strings.NewReader("/prod\x1b\x1b"), &out),
			WithPromptNoColor(true),
		)
		require.ErrorIs(t, err, ErrCancelled)
	})

	t.Run("empty Value preserves empty string return and empty Label falls back to Value", func(t *testing.T) {
		t.Parallel()
		opts := []SelectOption{
			{Label: "(none)", Value: ""},
			{Value: "admin"},
		}

		var out bytes.Buffer
		got, err := SelectOne(
			context.Background(),
			"Profile",
			opts,
			WithPromptIO(strings.NewReader("\r"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.Equal(t, "", got)
		assert.Equal(t, "✓ Profile: (none)\n", out.String())

		out.Reset()
		got, err = SelectOne(
			context.Background(),
			"Profile",
			opts,
			WithPromptIO(strings.NewReader("\x1b[B\r"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.Equal(t, "admin", got)
		assert.Equal(t, "✓ Profile: admin\n", out.String())
	})

	t.Run("emacs and function key modes", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		// Ctrl+N moves down to staging, Enter selects.
		got, err := SelectOne(
			context.Background(),
			"Environment",
			options,
			WithPromptKeyMode("emacs"),
			WithPromptWidth(80),
			WithPromptFilter(false),
			WithPromptIO(strings.NewReader("\x0e\r"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.Equal(t, "staging", got)

		// Ctrl+G cancels in emacs mode.
		out.Reset()
		_, err = SelectOne(
			context.Background(),
			"Environment",
			options,
			WithPromptKeyMode("emacs"),
			WithPromptIO(strings.NewReader("\x07"), &out),
			WithPromptNoColor(true),
		)
		require.ErrorIs(t, err, ErrCancelled)

		// Function key mode ignores vim 'j' and 'q', still honoring arrow keys.
		out.Reset()
		got, err = SelectOne(
			context.Background(),
			"Environment",
			options,
			WithPromptKeyMode("function"),
			WithPromptFilter(false),
			WithPromptIO(strings.NewReader("qj\x1b[B\r"), &out),
			WithPromptNoColor(true),
		)
		require.NoError(t, err)
		assert.Equal(t, "staging", got)
	})
}

type trackedCancelableBlockingReader struct {
	dataCh       chan byte
	cancelCh     chan struct{}
	activeReads  atomic.Int32
	cancelCalled atomic.Bool
	once         sync.Once
}

func newTrackedCancelableBlockingReader() *trackedCancelableBlockingReader {
	return &trackedCancelableBlockingReader{
		dataCh:   make(chan byte, 16),
		cancelCh: make(chan struct{}),
	}
}

func (r *trackedCancelableBlockingReader) Read(p []byte) (int, error) {
	r.activeReads.Add(1)
	defer r.activeReads.Add(-1)
	select {
	case b := <-r.dataCh:
		p[0] = b
		return 1, nil
	case <-r.cancelCh:
		return 0, io.EOF
	}
}

func (r *trackedCancelableBlockingReader) Cancel() bool {
	r.cancelCalled.Store(true)
	r.once.Do(func() { close(r.cancelCh) })
	return true
}

type slowDeadlineBlockingReader struct {
	mu            sync.Mutex
	dataCh        chan byte
	wakeCh        chan struct{}
	readEntered   chan struct{}
	enteredOnce   sync.Once
	deadline      time.Time
	activeReads   atomic.Int32
	deadlineReset atomic.Bool
}

func newSlowDeadlineBlockingReader() *slowDeadlineBlockingReader {
	return &slowDeadlineBlockingReader{
		dataCh:      make(chan byte, 16),
		wakeCh:      make(chan struct{}),
		readEntered: make(chan struct{}),
	}
}

func (r *slowDeadlineBlockingReader) Read(p []byte) (int, error) {
	r.activeReads.Add(1)
	defer r.activeReads.Add(-1)

	r.mu.Lock()
	dl := r.deadline
	wake := r.wakeCh
	r.mu.Unlock()
	if !dl.IsZero() && !time.Now().Before(dl) {
		return 0, os.ErrDeadlineExceeded
	}
	r.enteredOnce.Do(func() { close(r.readEntered) })

	select {
	case b := <-r.dataCh:
		p[0] = b
		return 1, nil
	case <-wake:
		return 0, os.ErrDeadlineExceeded
	}
}

func (r *slowDeadlineBlockingReader) SetReadDeadline(t time.Time) error {
	if !t.IsZero() {
		// Pause inside non-zero SetReadDeadline so concurrent Stop() races an in-flight context.AfterFunc.
		time.Sleep(25 * time.Millisecond)
		r.mu.Lock()
		r.deadline = t
		select {
		case <-r.wakeCh:
		default:
			close(r.wakeCh)
		}
		r.mu.Unlock()
		return nil
	}
	r.mu.Lock()
	r.deadline = time.Time{}
	r.wakeCh = make(chan struct{})
	r.deadlineReset.Store(true)
	r.mu.Unlock()
	return nil
}

func TestPrompts_ContextCancellationTerminatesReadLoopAndConcurrentSafety(t *testing.T) {
	t.Parallel()

	t.Run("pre-cancelled context fails immediately with ErrCancelled", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		var out bytes.Buffer
		_, err := Confirm(ctx, "Proceed?", WithPromptIO(strings.NewReader("y"), &out))
		require.ErrorIs(t, err, ErrCancelled)
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("in-flight cancellation terminates read loop on io.PipeReader cancelable reader and os.Pipe while writer stays open", func(t *testing.T) {
		t.Parallel()

		// 1. *io.PipeReader with open *io.PipeWriter: CloseWithError(ErrCancelled) unblocks Read
		// immediately so no background goroutine remains waiting on inW.
		inR, inW := io.Pipe()
		defer func() { _ = inW.Close() }()

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
		defer cancel()

		var out bytes.Buffer
		start := time.Now()
		_, err := PromptSecret(ctx, "Token", WithPromptIO(inR, &out), WithPromptNoColor(true))
		assert.Less(t, time.Since(start), 2*time.Second)
		require.ErrorIs(t, err, ErrCancelled)
		require.ErrorIs(t, err, context.DeadlineExceeded)

		// Writing to inW now returns ErrCancelled immediately rather than being consumed by a leaked reader.
		_, writeErr := inW.Write([]byte("y\n"))
		require.ErrorIs(t, writeErr, ErrCancelled)

		// 2. Custom Cancel() bool reader with open writer channel: Read goroutine exits before return.
		cr := newTrackedCancelableBlockingReader()
		ctxCustom, cancelCustom := context.WithTimeout(context.Background(), 60*time.Millisecond)
		defer cancelCustom()

		_, err = Confirm(ctxCustom, "Proceed?", WithPromptIO(cr, &out), WithPromptNoColor(true))
		require.ErrorIs(t, err, ErrCancelled)
		assert.True(t, cr.cancelCalled.Load())
		assert.Equal(t, int32(0), cr.activeReads.Load())

		// 3. Submission and Esc keyboard cancellation with a live context also interrupt and drain
		// blocking readers while the writer side remains open.
		submitReader := newTrackedCancelableBlockingReader()
		submitReader.dataCh <- 'y'
		ok, err := Confirm(context.Background(), "Submit?", WithPromptIO(submitReader, &out), WithPromptNoColor(true))
		require.NoError(t, err)
		assert.True(t, ok)
		assert.True(t, submitReader.cancelCalled.Load())
		assert.Equal(t, int32(0), submitReader.activeReads.Load())

		okPipeR, okPipeW := io.Pipe()
		defer func() { _ = okPipeW.Close() }()
		go func() {
			_, _ = okPipeW.Write([]byte("y"))
		}()
		pipeOK, err := Confirm(context.Background(), "PipeSubmit?", WithPromptIO(okPipeR, &out), WithPromptNoColor(true))
		require.NoError(t, err)
		assert.True(t, pipeOK)
		_, okPipeWriteErr := okPipeW.Write([]byte("n"))
		require.ErrorIs(t, okPipeWriteErr, io.ErrClosedPipe)

		escPipeR, escPipeW := io.Pipe()
		defer func() { _ = escPipeW.Close() }()
		go func() {
			_, _ = escPipeW.Write([]byte("\x1b"))
		}()
		_, err = Confirm(context.Background(), "EscCancel?", WithPromptIO(escPipeR, &out), WithPromptNoColor(true))
		require.ErrorIs(t, err, ErrCancelled)
		_, escWriteErr := escPipeW.Write([]byte("y"))
		require.ErrorIs(t, escWriteErr, ErrCancelled)

		// 4. Unclosed *os.File pipe: on Unix, cancelreader epoll/kqueue wakes Read without closing osR,
		// so bytes written later remain intact for a subsequent prompt. On Windows, anonymous os.Pipe
		// handles are synchronous Win32 pipes without overlapped I/O or console mode, so Confirm still
		// returns ErrCancelled promptly on context timeout while non-destructive reuse is Unix-only.
		osR, osW, pipeErr := os.Pipe()
		require.NoError(t, pipeErr)
		defer func() {
			_ = osR.Close()
			_ = osW.Close()
		}()

		ctxOS, cancelOS := context.WithTimeout(context.Background(), 60*time.Millisecond)
		defer cancelOS()

		_, err = Confirm(ctxOS, "First?", WithPromptIO(osR, &out), WithPromptNoColor(true))
		require.ErrorIs(t, err, ErrCancelled)

		if runtime.GOOS != "windows" {
			// Write "y" to the still-open osW and verify a second prompt receives it without theft.
			_, err = osW.WriteString("y")
			require.NoError(t, err)
			out.Reset()
			ok, err = Confirm(context.Background(), "Second?", WithPromptIO(osR, &out), WithPromptNoColor(true))
			require.NoError(t, err)
			assert.True(t, ok)
		}

		// 5. Slow SetReadDeadline interleaving with context.AfterFunc + Stop(): Stop() waits for
		// Interrupt() to finish, drains activeReads to 0, and clears the read deadline for reuse.
		dr := newSlowDeadlineBlockingReader()
		ctxDL, cancelDL := context.WithCancel(context.Background())
		defer cancelDL()
		go func() {
			<-dr.readEntered
			cancelDL()
		}()

		_, err = Confirm(ctxDL, "DeadlineCancel?", WithPromptIO(dr, &out), WithPromptNoColor(true))
		require.ErrorIs(t, err, ErrCancelled)
		assert.Equal(t, int32(0), dr.activeReads.Load())
		assert.True(t, dr.deadlineReset.Load())

		// Reusing the same deadline reader for a second prompt succeeds because the deadline was reset.
		dr.dataCh <- 'y'
		out.Reset()
		ok, err = Confirm(context.Background(), "ReusedAfterDeadline?", WithPromptIO(dr, &out), WithPromptNoColor(true))
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, int32(0), dr.activeReads.Load())
	})

	t.Run("nil context is tolerated safely", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		var nilCtx context.Context
		ok, err := Confirm(nilCtx, "Safe?", WithPromptIO(strings.NewReader("y"), &out), WithPromptNoColor(true))
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("concurrent prompts with distinct themes do not race", func(t *testing.T) {
		t.Parallel()
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				var out bytes.Buffer
				noColor := idx%2 == 0
				got, err := SelectOne(
					context.Background(),
					"Target",
					[]SelectOption{
						{Label: "One", Value: "1"},
						{Label: "Two", Value: "2"},
					},
					WithPromptThemeName("warm"),
					WithPromptNoColor(noColor),
					WithPromptIO(strings.NewReader("\x1b[B\r"), &out),
				)
				assert.NoError(t, err)
				assert.Equal(t, "2", got)
				if noColor {
					assert.NotContains(t, out.String(), "\x1b")
				}
			}(i)
		}
		wg.Wait()
	})
}
