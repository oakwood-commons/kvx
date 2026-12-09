package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oakwood-commons/kvx/pkg/core"
	"github.com/oakwood-commons/kvx/pkg/tui"
)

func TestStreamRollout_PublishesLatestAndDropsStaleSeq(t *testing.T) {
	t.Parallel()

	pub := tui.NewLivePublisher()
	defer pub.Close()

	stages := rolloutStages()
	err := streamRollout(context.Background(), pub, stages, time.Millisecond)
	require.NoError(t, err)

	select {
	case got := <-pub.Channel():
		m, ok := got.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "complete", m["phase"])
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for latest rollout snapshot")
	}
}

func TestRunLiveRollout_PreCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var stdout, stderr bytes.Buffer
	err := runLiveRollout(ctx, rolloutStages(), time.Millisecond, "midnight", true, &stdout, &stderr)
	require.ErrorIs(t, err, tui.ErrCancelled)
	assert.Contains(t, stderr.String(), "[warn] Live rollout cancelled")
}

func TestRunLiveRollout_EarlyExitReturnsErrCancelled(t *testing.T) {
	var stdout, stderr, tuiOut bytes.Buffer
	err := runLiveRollout(
		context.Background(),
		rolloutStages(),
		10*time.Second,
		"midnight",
		true,
		&stdout,
		&stderr,
		tea.WithoutRenderer(),
		tea.WithInput(strings.NewReader("q")),
		tea.WithOutput(&tuiOut),
	)
	require.ErrorIs(t, err, tui.ErrCancelled)
	assert.Contains(t, stderr.String(), "[warn] Live rollout cancelled")
}

func TestRolloutSnapshot_RendersDeterministically(t *testing.T) {
	stages := rolloutStages()
	root, err := core.LoadObject(stages[len(stages)-1])
	require.NoError(t, err)

	cfg := rolloutTUIConfig("midnight", true, rolloutDisplaySchema())
	cfg.Width = 104
	cfg.Height = 24

	frame := tui.RenderSnapshot(root, cfg)
	assert.Contains(t, frame, "Preflight Checks")
	assert.Contains(t, frame, "Promote 100%")
}

func TestRunLiveRollout_NonInteractiveFallback(t *testing.T) {
	r, w, err := os.Pipe()
	require.NoError(t, err)
	defer func() {
		_ = r.Close()
		_ = w.Close()
	}()

	origStdout := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = origStdout }()

	var stdout, stderr bytes.Buffer
	err = runLiveRollout(context.Background(), rolloutStages(), time.Millisecond, "midnight", true, &stdout, &stderr)
	require.NoError(t, err)
	assert.Contains(t, stderr.String(), "[info] Non-interactive terminal detected")
	assert.Contains(t, stdout.String(), "Preflight Checks")
	assert.Contains(t, stdout.String(), "Promote 100%")
}
