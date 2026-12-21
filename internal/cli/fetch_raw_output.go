package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/webfetch"
)

// runRawFetch writes the exact HTTP response body of one URL to standard output,
// to --output-file, or to a generated file below --output-dir, and prints the
// artifact manifest only when the body lands on disk. Callers validate arguments
// and flag combinations before any network call.
func runRawFetch(
	cmd *cobra.Command,
	url string,
	rootOptions *rootFlags,
	deps *Dependencies,
) error {
	rawFetcher, ok := deps.WebFetch.(rawFetchService)
	if !ok {
		return errors.New("web fetch: raw fetching is unavailable")
	}

	path := ""
	toStdout := rawOutputToStdout(rootOptions.Output)
	if !toStdout {
		var err error
		path, err = prepareRawArtifactDestination(
			url,
			rootOptions.Output.OutputFile,
			rootOptions.Output.OutputDir,
		)
		if err != nil {
			return fetchError(url, err)
		}
	}

	ctx, cancel := commandContext(cmd, rootOptions)
	defer cancel()

	body, contentType, err := rawFetcher.FetchRaw(ctx, webfetch.Request{
		URL:      url,
		MaxBytes: rootOptions.Runtime.Limits.MaxBytes,
		Timeout:  requestTimeout(cmd, rootOptions),
	})
	if err != nil {
		return fetchError(url, err)
	}

	if toStdout {
		return writeRawFetchStdout(cmd, url, body)
	}
	if err := writeRawFetchBody(path, body); err != nil {
		return fetchError(url, err)
	}
	return renderResult(cmd, rootOptions.Output, rawFetchPack(url, path, contentType, int64(len(body))))
}

// writeRawFetchStdout writes the exact raw body to the command standard output
// and reports a write failure as a fetch error. Raw stdout publishes no
// manifest: the body is the whole output.
func writeRawFetchStdout(cmd *cobra.Command, url string, body []byte) error {
	if _, err := cmd.OutOrStdout().Write(body); err != nil {
		return fetchError(url, fmt.Errorf("write raw fetch body to stdout: %w", err))
	}

	return nil
}

// writeRawFetchBody writes the raw response body to path with owner-only permissions.
// A failed write removes path so no partial artifact survives, and reports any
// cleanup failure alongside the write failure. Parents are prepared by the caller
// before the network call, so an unusable destination fails early.
func writeRawFetchBody(path string, body []byte) error {
	err := writeOwnerOnlyFile(path, body)
	if err == nil {
		return nil
	}
	if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
		return errors.Join(err, fmt.Errorf("remove raw fetch artifact %q: %w", path, removeErr))
	}
	return err
}

// writeOwnerOnlyFile writes body to path with the artifact file mode and forces that
// mode again after the write: truncating an existing file keeps its earlier permissions,
// which would otherwise leak a looser mode than the artifact contract allows.
func writeOwnerOnlyFile(path string, body []byte) error {
	if err := os.WriteFile(path, body, artifactFileMode); err != nil {
		return fmt.Errorf("write raw fetch artifact %q: %w", path, err)
	}
	if err := os.Chmod(path, artifactFileMode); err != nil {
		return fmt.Errorf("secure raw fetch artifact %q: %w", path, err)
	}
	return nil
}

// rawFetchPack wraps one raw artifact and its server content type in a content pack.
// A missing server content type falls back to application/octet-stream.
func rawFetchPack(url string, path string, contentType string, size int64) content.Pack {
	if contentType == "" {
		contentType = defaultArtifactContentType
	}
	artifact := artifactFile{Path: path, Bytes: size, ContentType: contentType}
	item := content.Item{Kind: content.KindFile, URL: url}
	return withArtifacts(contentPack(item), []artifactFile{artifact})
}
