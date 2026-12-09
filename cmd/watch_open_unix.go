//go:build unix

package cmd

import (
	"fmt"
	"io"
	"os"
	"syscall"
)

// readFileWithStat opens path with O_NONBLOCK so a FIFO/named pipe cannot block
// startup or hang watcher teardown, verifies the opened descriptor refers to a
// regular file, and returns both bytes and FileInfo from the same descriptor.
func readFileWithStat(path string) ([]byte, os.FileInfo, error) {
	// #nosec G304 -- path is an explicit user-supplied CLI file argument
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is not a regular file", path)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, nil, err
	}
	return data, info, nil
}
