package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oakwood-commons/kvx/pkg/tui"
)

func TestRunPrompts_ScriptedFlow(t *testing.T) {
	t.Parallel()

	var promptOut bytes.Buffer
	ans, err := runPrompts(context.Background(), "midnight", true, &promptIO{
		selectIn:  strings.NewReader("prod-us\r"),
		textIn:    strings.NewReader("checkout\r"),
		secretIn:  strings.NewReader("s3cr3t-token\rs3cr3t-token\r"),
		confirmIn: strings.NewReader("y"),
		out:       &promptOut,
	})
	require.NoError(t, err)
	assert.Equal(t, "prod-us", ans.Environment)
	assert.Equal(t, "checkout", ans.Namespace)
	assert.Equal(t, len("s3cr3t-token"), ans.TokenLen)
	assert.True(t, ans.Confirmed)
	assert.NotContains(t, promptOut.String(), "s3cr3t-token")

	var summary bytes.Buffer
	renderStatusSummary(&summary, ans, "midnight", true)
	assert.Contains(t, summary.String(), "[ok] Target: prod-us/checkout")
	assert.Contains(t, summary.String(), "[info] Credentials verified (12 chars, redacted)")
	assert.Contains(t, summary.String(), "[warn]")
}

func TestRunPrompts_DeclinedRendersEmptyState(t *testing.T) {
	t.Parallel()

	var promptOut bytes.Buffer
	ans, err := runPrompts(context.Background(), "midnight", true, &promptIO{
		selectIn:  strings.NewReader("\r"),
		textIn:    strings.NewReader("\r"),
		secretIn:  strings.NewReader("valid-secret\rvalid-secret\r"),
		confirmIn: strings.NewReader("n"),
		out:       &promptOut,
	})
	require.NoError(t, err)
	assert.Equal(t, "staging", ans.Environment)
	assert.Equal(t, "default", ans.Namespace)
	assert.False(t, ans.Confirmed)

	var summary bytes.Buffer
	renderStatusSummary(&summary, ans, "midnight", true)
	assert.Contains(t, summary.String(), "[skip] No rollout scheduled")
	assert.Contains(t, summary.String(), "Re-run and confirm")
}

func TestRunPrompts_Cancelled(t *testing.T) {
	t.Parallel()

	var promptOut bytes.Buffer
	_, err := runPrompts(context.Background(), "midnight", true, &promptIO{
		selectIn: strings.NewReader("\x1b"),
		out:      &promptOut,
	})
	require.ErrorIs(t, err, tui.ErrCancelled)
}

func TestRunPrompts_NonInteractive(t *testing.T) {
	r, w, err := os.Pipe()
	require.NoError(t, err)
	defer func() {
		_ = r.Close()
		_ = w.Close()
	}()

	origStdin := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = origStdin }()

	_, err = runPrompts(context.Background(), "midnight", true, nil)
	require.ErrorIs(t, err, tui.ErrNonInteractive)
}
