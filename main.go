package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/oakwood-commons/kvx/cmd"
	"github.com/oakwood-commons/kvx/pkg/logger"
)

func main() {
	exitCode := 0
	if err := cmd.Execute(); err != nil {
		var coded cmd.ExitCodeError
		if errors.As(err, &coded) {
			exitCode = coded.Code
			if !coded.Printed && err.Error() != "" {
				fmt.Fprintln(os.Stderr, err)
			}
		} else {
			fmt.Fprintln(os.Stderr, err)
			exitCode = 1
		}
	}

	logger.Sync()
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}
