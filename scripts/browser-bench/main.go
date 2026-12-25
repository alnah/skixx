// Command browser-bench runs the reproducible Skixx browser engine benchmark.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "browser-bench:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	opts, err := parseOptions(args)
	if err != nil {
		return err
	}
	report, benchErr := executeBenchmark(context.Background(), opts)
	var writeErr error
	if report.Version != 0 {
		writeErr = writeReport(opts.Output, report, stdout)
	}
	return errors.Join(benchErr, writeErr)
}
