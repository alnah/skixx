//go:build browser

package cli

import (
	"context"
	"os"
	"strings"
)

var browserIntegrationCommands = map[string]struct{}{
	"browser": {},
	"web":     {},
	"daemon":  {},
	"version": {},
}

func init() {
	runIntegrationSubprocess = func(args []string) bool {
		if !browserIntegrationCommand(args) {
			return false
		}
		code := 0
		if err := Execute(context.Background(), args, os.Stdout, os.Stderr); err != nil {
			code = 1
		}
		os.Exit(code)
		return true
	}
}

func browserIntegrationCommand(args []string) bool {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return false
	}
	_, ok := browserIntegrationCommands[args[0]]
	return ok
}
