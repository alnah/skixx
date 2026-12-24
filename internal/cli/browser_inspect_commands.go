package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/browser"
)

const (
	browserInspectAccessibilityID CommandID = "browser.inspect.accessibility"
	browserInspectChallengeID     CommandID = "browser.inspect.challenge"
	browserInspectMetadataID      CommandID = "browser.inspect.metadata"
)

// Accessibility --max-depth flag name and inclusive bounds.
const (
	maxDepthFlagName         = "max-depth"
	minAccessibilityMaxDepth = 1
	maxAccessibilityMaxDepth = 100
)

// newBrowserInspectGroup builds the browser inspection command group.
func newBrowserInspectGroup(
	rootOptions *rootFlags,
	resolve func() BrowserInspectionService,
	catalog *Catalog,
) *cobra.Command {
	group := newCommandGroup("inspect", "Inspect browser state")
	group.AddCommand(
		newBrowserInspectAccessibilityCommand(rootOptions, resolve, catalog),
		newBrowserInspectChallengeCommand(rootOptions, resolve, catalog),
		newBrowserInspectMetadataCommand(rootOptions, resolve, catalog),
	)
	return group
}

func newBrowserInspectAccessibilityCommand(
	rootOptions *rootFlags,
	resolve func() BrowserInspectionService,
	catalog *Catalog,
) *cobra.Command {
	flags := browserSessionFlags{}
	var maxDepth int
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:      browserInspectAccessibilityID,
		use:     "accessibility",
		short:   "Extract the accessibility tree",
		profile: &flags.Profile,
		flags: func(cmd *cobra.Command) {
			addBrowserPageFlags(cmd, &flags)
			cmd.Flags().IntVar(&maxDepth, maxDepthFlagName, 0, accessibilityMaxDepthUsage())
		},
		validate: func(cmd *cobra.Command) error {
			return validateAccessibilityMaxDepth(cmd, maxDepth)
		},
		run: func(ctx context.Context, _ []string) (any, error) {
			tree, err := resolve().AccessibilityTree(ctx, browser.AccessibilityRequest{
				ProfileName: flags.Profile,
				SessionName: flags.Session,
				PageID:      flags.PageID,
				MaxDepth:    maxDepth,
				Engine:      selectedRequestEngine(rootOptions),
			})
			if err != nil {
				return nil, err
			}
			return browserAccessibilityResult(tree), nil
		},
	})
}

// accessibilityMaxDepthUsage returns the --max-depth help text with the
// inclusive bounds. Cobra appends the default value.
func accessibilityMaxDepthUsage() string {
	return fmt.Sprintf(
		"maximum tree depth (%d-%d inclusive)",
		minAccessibilityMaxDepth,
		maxAccessibilityMaxDepth,
	)
}

// validateAccessibilityMaxDepth rejects an explicit --max-depth outside the
// inclusive bounds before any browser call. An absent flag keeps the full tree.
func validateAccessibilityMaxDepth(cmd *cobra.Command, maxDepth int) error {
	if !cmd.Flags().Changed(maxDepthFlagName) {
		return nil
	}
	if maxDepth >= minAccessibilityMaxDepth && maxDepth <= maxAccessibilityMaxDepth {
		return nil
	}
	return newInvalidArgumentsError(fmt.Errorf(
		"--%s must be between %d and %d inclusive, got %d",
		maxDepthFlagName,
		minAccessibilityMaxDepth,
		maxAccessibilityMaxDepth,
		maxDepth,
	))
}

func newBrowserInspectChallengeCommand(
	rootOptions *rootFlags,
	resolve func() BrowserInspectionService,
	catalog *Catalog,
) *cobra.Command {
	flags := browserSessionFlags{}
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:      browserInspectChallengeID,
		use:     "challenge",
		short:   "Detect manual challenge state",
		profile: &flags.Profile,
		flags: func(cmd *cobra.Command) {
			addBrowserPageFlags(cmd, &flags)
		},
		run: func(ctx context.Context, _ []string) (any, error) {
			challenge, err := resolve().DetectManualChallenge(ctx, browser.ManualChallengeRequest{
				ProfileName: flags.Profile,
				SessionName: flags.Session,
				PageID:      flags.PageID,
				Engine:      selectedRequestEngine(rootOptions),
			})
			if err != nil {
				return nil, err
			}
			return browserChallengeResult(challenge), nil
		},
	})
}

func newBrowserInspectMetadataCommand(
	rootOptions *rootFlags,
	resolve func() BrowserInspectionService,
	catalog *Catalog,
) *cobra.Command {
	var maxHeaderBytes int
	flags := browserSessionFlags{}
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:            browserInspectMetadataID,
		use:           "metadata [url]",
		short:         "Capture response metadata",
		argsRule:      func(args []string) error { return optionalBrowserURLRule(browserInspectMetadataID, args) },
		navigationURL: true,
		profile:       &flags.Profile,
		flags: func(cmd *cobra.Command) {
			addBrowserPageFlags(cmd, &flags)
			cmd.Flags().IntVar(&maxHeaderBytes, "max-header-bytes", 0, "maximum header bytes")
		},
		validate: func(cmd *cobra.Command) error {
			return validateCaptureSelection(cmd, browserInspectMetadataID)
		},
		run: func(ctx context.Context, args []string) (any, error) {
			metadata, err := resolve().ResponseMetadata(ctx, browser.ResponseMetadataRequest{
				URL:            firstBrowserURL(args),
				MaxHeaderBytes: maxHeaderBytes,
				CaptureRequest: captureRequest(flags, selectedRequestEngine(rootOptions)),
			})
			if err != nil {
				return nil, err
			}
			return browserMetadataResult(metadata), nil
		},
	})
}
