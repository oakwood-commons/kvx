//go:build unix

package cmd

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oakwood-commons/kvx/pkg/tui"
)

func TestWatch_FIFODoesNotBlockStartupOrReload(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe.json")
	require.NoError(t, syscall.Mkfifo(fifo, 0o600))

	// Startup read on a FIFO with no writer must fail immediately instead of blocking.
	done := make(chan error, 1)
	go func() {
		_, _, err := readFileWithStat(fifo)
		done <- err
	}()
	select {
	case err := <-done:
		require.Error(t, err)
		assert.Contains(t, err.Error(), "not a regular file")
	case <-time.After(2 * time.Second):
		t.Fatal("readFileWithStat blocked on FIFO with no writer")
	}

	// Replacing an actively watched regular file with a FIFO must not hang poll().
	target := filepath.Join(dir, "state.json")
	require.NoError(t, os.WriteFile(target, []byte(`{"ok":true}`), 0o600))
	pub := tui.NewLivePublisher()
	defer pub.Close()

	w := newFileWatcher(target, makeInitialWatchState(t, target), nil, "", false, nil, false, nil)
	require.NoError(t, os.Remove(target))
	require.NoError(t, syscall.Mkfifo(target, 0o600))

	pollDone := make(chan bool, 1)
	go func() {
		pollDone <- w.poll(pub)
	}()
	select {
	case published := <-pollDone:
		assert.False(t, published, "FIFO replacement must be ignored without blocking")
	case <-time.After(2 * time.Second):
		t.Fatal("fileWatcher.poll blocked after watched file was replaced with a FIFO")
	}
}
