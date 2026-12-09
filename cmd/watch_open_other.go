//go:build !unix

package cmd

import (
	"fmt"
	"io"
	"os"
)

// readFileWithStat verifies path refers to a regular file before opening, then
// re-checks the opened descriptor so bytes and FileInfo come from the same file.
func readFileWithStat(path string) ([]byte, os.FileInfo, error) {
	statInfo, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !statInfo.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is not a regular file", path)
	}

	// #nosec G304 -- path is an explicit user-supplied CLI file argument
	f, err := os.Open(path)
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
