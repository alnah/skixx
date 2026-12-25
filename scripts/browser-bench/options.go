package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/alnah/skixx/internal/browser"
)

type options struct {
	Skixx       string
	Engines     []browser.Engine
	Runs        int
	Output      string
	MoliBin     string
	ObscuraBin  string
	ChromeBin   string
	FixtureHost string
	Timeout     time.Duration
}

func parseOptions(args []string) (options, error) {
	var opts options
	engineList := "moli,obscura,chrome"
	flags := flag.NewFlagSet("browser-bench", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&opts.Skixx, "skixx", "skixx", "path to the skixx binary")
	flags.StringVar(&engineList, "engines", engineList, "comma-separated engines: moli,obscura,chrome")
	flags.IntVar(&opts.Runs, "runs", 10, "repetitions per command")
	flags.StringVar(&opts.Output, "output", "", "report JSON path; empty writes stdout")
	flags.StringVar(&opts.MoliBin, "moli-bin", "", "Moli host binary path")
	flags.StringVar(&opts.ObscuraBin, "obscura-bin", "", "Obscura host binary path")
	flags.StringVar(&opts.ChromeBin, "chrome-bin", "", "Chrome or Chromium host binary path")
	flags.StringVar(&opts.FixtureHost, "fixture-host", "127.0.0.1", "host published by the fixture server URL")
	flags.DurationVar(&opts.Timeout, "timeout", 60*time.Second, "per-command timeout")
	if err := flags.Parse(args); err != nil {
		return options{}, fmt.Errorf("parse benchmark flags: %w", err)
	}
	if flags.NArg() != 0 {
		return options{}, fmt.Errorf("benchmark accepts no positional arguments, got %d", flags.NArg())
	}
	if opts.Runs < 1 {
		return options{}, fmt.Errorf("runs must be at least 1, got %d", opts.Runs)
	}
	if opts.Timeout <= 0 {
		return options{}, errors.New("timeout must be positive")
	}
	opts.FixtureHost = normalizeValue(opts.FixtureHost)
	if opts.FixtureHost == "" {
		return options{}, errors.New("fixture host is empty")
	}
	engines, err := parseEngines(engineList)
	if err != nil {
		return options{}, err
	}
	opts.Engines = engines
	opts.Skixx = normalizeValue(opts.Skixx)
	if opts.Skixx == "" {
		return options{}, errors.New("skixx path is empty")
	}
	return opts, nil
}

func parseEngines(raw string) ([]browser.Engine, error) {
	parts := strings.Split(raw, ",")
	result := make([]browser.Engine, 0, len(parts))
	seen := make(map[browser.Engine]struct{}, len(parts))
	for _, part := range parts {
		value := browser.Engine(normalizeValue(part))
		if value == "" {
			return nil, errors.New("engines list contains an empty entry")
		}
		if _, err := browser.NewEngineRegistry().Descriptor(value); err != nil {
			return nil, fmt.Errorf("engine %q: %w", value, err)
		}
		if _, duplicate := seen[value]; duplicate {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	if len(result) == 0 {
		return nil, errors.New("engine list is empty")
	}
	return result, nil
}

func (opts options) binaryFor(engine browser.Engine) string {
	switch engine {
	case browser.EngineMoli:
		return normalizeValue(opts.MoliBin)
	case browser.EngineObscura:
		return normalizeValue(opts.ObscuraBin)
	case browser.EngineChrome:
		return normalizeValue(opts.ChromeBin)
	default:
		return ""
	}
}

func normalizeValue(raw string) string {
	return strings.TrimSpace(raw)
}
