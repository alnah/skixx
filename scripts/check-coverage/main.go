// Command check-coverage enforces the project's strict coverage threshold
// against a Go profile. It counts statements instead of trusting the rounded
// summary so local and CI gates fail on the same exact boundary.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	profile := "coverage.out"
	minimum := "90"
	if len(args) > 0 {
		profile = args[0]
	}
	if len(args) > 1 {
		minimum = args[1]
	}
	return checkProfile(profile, minimum, stdout)
}

// checkProfile compares covered statements against minimum and rejects
// malformed or empty profiles early so a broken generation step cannot pass.
func checkProfile(path, minimum string, stdout io.Writer) error {
	min, err := strconv.ParseFloat(minimum, 64)
	if err != nil {
		return fmt.Errorf("coverage: invalid minimum %s", minimum)
	}
	file, err := os.Open(path) //nolint:gosec // Profile path is an explicit CLI input.
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("coverage: missing profile %s", path)
		}
		return fmt.Errorf("coverage: read profile %s: %w", path, err)
	}
	defer func() { _ = file.Close() }()

	total, covered := 0, 0
	malformed := false
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			malformed = true
			continue
		}
		statements, statementsErr := strconv.Atoi(fields[1])
		count, countErr := strconv.Atoi(fields[2])
		if statementsErr != nil || countErr != nil {
			malformed = true
			continue
		}
		total += statements
		if count > 0 {
			covered += statements
		}
	}
	if scanErr := scanner.Err(); scanErr != nil {
		return fmt.Errorf("coverage: read profile %s: %w", path, scanErr)
	}
	if malformed {
		return errors.New("coverage: malformed profile")
	}
	if total <= 0 {
		return errors.New("coverage: no statements")
	}
	percentage := float64(covered) * 100 / float64(total)
	if float64(covered)*100 <= float64(total)*min {
		return fmt.Errorf("coverage: %.2f%% (%d/%d) <= %s%%", percentage, covered, total, minimum)
	}
	_, err = fmt.Fprintf(stdout, "coverage: %.2f%% (%d/%d) > %s%%\n", percentage, covered, total, minimum)
	return err
}
