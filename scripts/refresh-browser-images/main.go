// Command refresh-browser-images checks the latest stable Moli and Obscura
// releases and updates the pinned engine versions and archive checksums in the
// Containerfiles and third-party notices.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const usageText = `usage: refresh-browser-images [--dry-run] [--root DIR]

Checks the latest stable Moli and Obscura releases from fixed GitHub endpoints,
downloads the x86_64 Linux archives, verifies their checksums, and updates:
  docker/moli.Containerfile
  docker/obscura.Containerfile
  docker/THIRD_PARTY_NOTICES.md

Options:
  --dry-run   print planned version and checksum changes without writing files
  --root DIR  repository root to update (default: current directory)
  -h, --help  show this message
`

const (
	requestTimeout = 2 * time.Minute
)

type httpDoer interface {
	Do(request *http.Request) (*http.Response, error)
}

type options struct {
	dryRun bool
	root   string
}

func main() {
	client := &http.Client{Timeout: requestTimeout}
	exitCode := run(
		context.Background(),
		os.Args[1:],
		client,
		defaultDownloadLimits(),
		os.Stdout,
		os.Stderr,
	)
	os.Exit(exitCode)
}

func run(
	ctx context.Context,
	args []string,
	client httpDoer,
	limits downloadLimits,
	stdout, stderr io.Writer,
) int {
	opts, help, err := parseOptions(args)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if help {
		_, _ = fmt.Fprint(stderr, usageText)
		return 0
	}
	if err := refresh(ctx, opts, client, limits, stdout); err != nil {
		_, _ = fmt.Fprintf(stderr, "refresh browser images: %v\n", err)
		return 1
	}
	return 0
}

func parseOptions(args []string) (options, bool, error) {
	opts := options{root: "."}
	for len(args) > 0 {
		switch args[0] {
		case "-h", "--help":
			return opts, true, nil
		case "--dry-run":
			opts.dryRun = true
			args = args[1:]
		case "--root":
			if len(args) < 2 || args[1] == "" {
				return opts, false, errors.New("--root requires a value")
			}
			opts.root = args[1]
			args = args[2:]
		default:
			if strings.HasPrefix(args[0], "-") {
				return opts, false, fmt.Errorf("unknown option: %s", args[0])
			}
			return opts, false, fmt.Errorf("unexpected argument: %s", args[0])
		}
	}
	return opts, false, nil
}

type engineChange struct {
	spec       engineSpec
	oldVersion string
	oldSHA256  string
	newVersion string
	newSHA256  string
	releaseURL string
}

func refresh(
	ctx context.Context,
	opts options,
	client httpDoer,
	limits downloadLimits,
	stdout io.Writer,
) error {
	files, err := readRepoFiles(opts.root)
	if err != nil {
		return err
	}
	oldPins, err := readCurrentPins(files.moli, files.obscura)
	if err != nil {
		return err
	}
	moliRelease, err := fetchLatestRelease(ctx, client, moliSpec, limits)
	if err != nil {
		return err
	}
	obscuraRelease, err := fetchLatestRelease(ctx, client, obscuraSpec, limits)
	if err != nil {
		return err
	}
	moliSHA256, err := resolveChecksum(ctx, client, moliSpec, moliRelease, limits)
	if err != nil {
		return err
	}
	obscuraSHA256, err := resolveChecksum(ctx, client, obscuraSpec, obscuraRelease, limits)
	if err != nil {
		return err
	}
	updates, changes, err := planFileUpdates(
		files,
		oldPins,
		enginePins{
			moliVersion:    moliRelease.Version,
			moliSHA256:     moliSHA256,
			obscuraVersion: obscuraRelease.Version,
			obscuraSHA256:  obscuraSHA256,
		},
		moliRelease.ReleaseURL,
		obscuraRelease.ReleaseURL,
	)
	if err != nil {
		return err
	}
	if len(updates) == 0 {
		_, err = fmt.Fprintln(stdout, "browser engine images are up to date")
		return err
	}
	if err := writeChanges(stdout, changes, opts.dryRun, len(updates)); err != nil {
		return err
	}
	if opts.dryRun {
		return nil
	}
	return applyUpdates(updates)
}

func writeChanges(
	stdout io.Writer,
	changes []engineChange,
	dryRun bool,
	updateCount int,
) error {
	for _, change := range changes {
		if change.oldVersion == change.newVersion &&
			strings.EqualFold(change.oldSHA256, change.newSHA256) {
			if _, err := fmt.Fprintf(
				stdout,
				"%s: unchanged (%s)\n",
				change.spec.name,
				change.newVersion,
			); err != nil {
				return err
			}
			continue
		}
		if _, err := fmt.Fprintf(
			stdout,
			"%s: %s -> %s\n  archive SHA-256: %s -> %s\n  release notes: %s\n",
			change.spec.name,
			change.oldVersion,
			change.newVersion,
			change.oldSHA256,
			change.newSHA256,
			change.releaseURL,
		); err != nil {
			return err
		}
	}
	suffix := ""
	if dryRun {
		suffix = " (dry-run, no files written)"
	}
	_, err := fmt.Fprintf(stdout, "updated %d files%s\n", updateCount, suffix)
	return err
}
