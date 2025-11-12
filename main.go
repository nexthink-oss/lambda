package main

import (
	"os"

	"github.com/nexthink-oss/lambda/cmd"
)

func main() {
	if err := cmd.NewRootCmd().Execute(); err != nil {
		// Error message already printed to stderr by command handlers
		// Just exit with non-zero status
		os.Exit(1)
	}
}
