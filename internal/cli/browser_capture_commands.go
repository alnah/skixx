package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/content"
)

const (
	browserCaptureScreenshotID CommandID = "browser.capture.screenshot"
	browserCapturePDFID        CommandID = "browser.capture.pdf"
	browserCaptureDownloadID   CommandID = "browser.capture.download"
)

// screenshotScaleFlagDescription documents the accepted capture scale in help
// and schema output. A scale below 1 clips to the page content size, so the
// scaled PNG always covers the whole page.
const screenshotScaleFlagDescription = "capture scale from 0.1 through 1; below 1 captures the full page content"

// newBrowserCaptureGroup builds the browser artifact capture command group.
func newBrowserCaptureGroup(
	rootOptions *rootFlags,
	resolve func() BrowserCaptureService,
	catalog *Catalog,
) *cobra.Command {
	group := newCommandGroup("capture", "Capture browser artifacts")
	group.AddCommand(
		newBrowserCaptureScreenshotCommand(rootOptions, resolve, catalog),
		newBrowserCapturePDFCommand(rootOptions, resolve, catalog),
		newBrowserCaptureDownloadCommand(rootOptions, resolve, catalog),
	)
	return group
}

func newBrowserCaptureScreenshotCommand(
	rootOptions *rootFlags,
	resolve func() BrowserCaptureService,
	catalog *Catalog,
) *cobra.Command {
	var fullPage bool
	var scale float64
	flags := browserSessionFlags{}
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:            browserCaptureScreenshotID,
		use:           "screenshot [url]",
		short:         "Capture a page screenshot",
		argsRule:      func(args []string) error { return optionalBrowserURLRule(browserCaptureScreenshotID, args) },
		navigationURL: true,
		profile:       &flags.Profile,
		approval:      true,
		validate: func(cmd *cobra.Command) error {
			if err := validateCaptureCommand(
				cmd,
				browserCaptureScreenshotID,
				rootOptions.Output.OutputFile,
			); err != nil {
				return err
			}
			return validateScreenshotScale(scale)
		},
		flags: func(cmd *cobra.Command) {
			addBrowserPageFlags(cmd, &flags)
			cmd.Flags().BoolVar(&fullPage, "full-page", false, "capture full page")
			cmd.Flags().Float64Var(
				&scale,
				"scale",
				browser.DefaultScreenshotScale,
				screenshotScaleFlagDescription,
			)
		},
		run: func(ctx context.Context, args []string) (any, error) {
			path, err := prepareArtifactFile(rootOptions.Output.OutputFile)
			if err != nil {
				return nil, err
			}
			request := browser.ScreenshotRequest{
				URL:            firstBrowserURL(args),
				Path:           path,
				FullPage:       fullPage,
				Scale:          scale,
				MaxBytes:       rootOptions.Runtime.Limits.MaxBytes,
				CaptureRequest: captureRequest(flags, selectedRequestEngine(rootOptions)),
			}
			if err := resolve().Screenshot(ctx, request); err != nil {
				return nil, err
			}
			pack := browserArtifactPack(content.KindImage, request.URL, nil)
			return withArtifactPath(pack, request.Path, "image/png"), nil
		},
	})
}

// validateCaptureCommand applies the artifact and page selection contract shared
// by screenshot and pdf: the destination is required, and page selection flags
// are accepted only without a URL.
func validateCaptureCommand(cmd *cobra.Command, id CommandID, outputFile string) error {
	if err := requireBrowserOutputFile(id, outputFile); err != nil {
		return err
	}
	return validateCaptureSelection(cmd, id)
}

// validateScreenshotScale rejects a capture scale outside the documented bounds
// before any browser call, naming the accepted range.
func validateScreenshotScale(scale float64) error {
	if browser.ValidScreenshotScale(scale) {
		return nil
	}
	return newInvalidArgumentsError(fmt.Errorf(
		"browser capture screenshot --scale %v: accepted values are %v through %v",
		scale,
		browser.MinScreenshotScale,
		browser.MaxScreenshotScale,
	))
}

func newBrowserCapturePDFCommand(
	rootOptions *rootFlags,
	resolve func() BrowserCaptureService,
	catalog *Catalog,
) *cobra.Command {
	flags := browserSessionFlags{}
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:            browserCapturePDFID,
		use:           "pdf [url]",
		short:         "Capture a page PDF",
		argsRule:      func(args []string) error { return optionalBrowserURLRule(browserCapturePDFID, args) },
		navigationURL: true,
		profile:       &flags.Profile,
		approval:      true,
		validate: func(cmd *cobra.Command) error {
			return validateCaptureCommand(cmd, browserCapturePDFID, rootOptions.Output.OutputFile)
		},
		flags: func(cmd *cobra.Command) {
			addBrowserPageFlags(cmd, &flags)
		},
		run: func(ctx context.Context, args []string) (any, error) {
			path, err := prepareArtifactFile(rootOptions.Output.OutputFile)
			if err != nil {
				return nil, err
			}
			request := browser.PDFRequest{
				URL:            firstBrowserURL(args),
				Path:           path,
				MaxBytes:       rootOptions.Runtime.Limits.MaxBytes,
				CaptureRequest: captureRequest(flags, selectedRequestEngine(rootOptions)),
			}
			if err := resolve().PDF(ctx, request); err != nil {
				return nil, err
			}
			pack := browserArtifactPack(content.KindPDF, request.URL, nil)
			return withArtifactPath(pack, request.Path, "application/pdf"), nil
		},
	})
}

func newBrowserCaptureDownloadCommand(
	rootOptions *rootFlags,
	resolve func() BrowserCaptureService,
	catalog *Catalog,
) *cobra.Command {
	var pageID string
	var host string
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:          browserCaptureDownloadID,
		use:         "download <selector>",
		short:       "Capture a browser download",
		args:        1,
		expectation: "exactly one selector",
		approval:    true,
		validate: func(*cobra.Command) error {
			return requireBrowserOutputFile(browserCaptureDownloadID, rootOptions.Output.OutputFile)
		},
		flags: func(cmd *cobra.Command) {
			addBrowserPageIDFlag(cmd, &pageID)
			addBrowserHostFlag(cmd, &host)
		},
		run: func(ctx context.Context, args []string) (any, error) {
			path, err := prepareArtifactFile(rootOptions.Output.OutputFile)
			if err != nil {
				return nil, err
			}
			result, err := resolve().Download(ctx, browser.DownloadRequest{
				PageID: pageID, Selector: args[0], Path: path, Host: host,
				Engine: selectedRequestEngine(rootOptions),
			})
			if err != nil {
				return nil, err
			}
			pack := browserArtifactPack(content.KindFile, "", map[string]any{
				"bytes":        result.Bytes,
				"content_type": result.ContentType,
			})
			return withArtifactPath(pack, result.Path, result.ContentType), nil
		},
	})
}
