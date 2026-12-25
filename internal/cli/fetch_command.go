package cli

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/extract"
	"github.com/alnah/skixx/internal/webfetch"
)

// fetchFlags holds the acquisition options shared by every fetched URL. Raw
// selects one exact-body download and rejects Render and an explicit IncludeText;
// the extractor only applies to normalized fetches. CacheDir enables a response
// cache and NoCache turns caching off explicitly; both are opt-in. MaxTextBytes
// bounds the extracted text of one item and follows the precedence flag, then
// config, then the fetch service default.
type fetchFlags struct {
	Render       bool
	IncludeText  bool
	Extractor    string
	Raw          bool
	CacheDir     string
	NoCache      bool
	MaxTextBytes int
}

// maxFetchURLs bounds one web fetch invocation: a batch stays small enough to
// finish sequentially before the command deadline, and an agent never turns one
// call into an unbounded crawl.
const maxFetchURLs = 20

// newFetchLimitsLines documents the text ceiling the fetch help Limits section
// publishes: the flag, the equivalent config key, and the built-in default in
// bytes and KiB.
func newFetchLimitsLines() []string {
	return []string{
		fmt.Sprintf(
			"--max-text-bytes int: extracted text ceiling per item, %d bytes (%d KiB) by default",
			webfetch.TextBudgetBytes,
			webfetch.TextBudgetBytes/1024,
		),
		"limits.max_text_bytes: the same ceiling from the --config file; " +
			"an explicit --max-text-bytes wins",
	}
}

// addFetchCommand adds web fetch to the web group: one to maxFetchURLs URLs
// fetched sequentially into one content pack.
func addFetchCommand(webCmd *cobra.Command, rootOptions *rootFlags, deps *Dependencies, catalog *Catalog) {
	options := fetchFlags{MaxTextBytes: webfetch.TextBudgetBytes}
	command := &cobra.Command{
		Use:   "fetch <url>...",
		Short: "Fetch one or more URLs",
		RunE: func(cmd *cobra.Command, args []string) error {
			// --limit paginates search results; fetch returns one item per URL, so
			// an explicit flag cannot change anything and is rejected instead of
			// being silently ignored.
			if persistentFlagChanged(cmd.Root(), limitFlagName) {
				return newInvalidArgumentsError(errors.New(
					"web fetch does not accept --limit: fetch returns one item per URL",
				))
			}
			if err := validateFetchRequest(
				args,
				options,
				rootOptions.Output,
				cmd.Flags().Changed("text"),
			); err != nil {
				return err
			}
			if err := configureFetchCache(deps.WebFetch, options); err != nil {
				return err
			}
			textBudget, textBudgetSet := resolveFetchTextBudget(
				options,
				rootOptions.Runtime.Limits.MaxTextBytes,
				cmd.Flags().Changed("max-text-bytes"),
			)
			if err := configureFetchTextBudget(deps.WebFetch, textBudget, textBudgetSet); err != nil {
				return err
			}
			if options.Raw {
				return runRawFetch(cmd, args[0], rootOptions, deps)
			}
			extractorMode, err := parseFetchExtractor(options.Extractor)
			if err != nil {
				return err
			}
			ctx, cancel := commandContext(cmd, rootOptions)
			defer cancel()

			includeText := fetchIncludesText(options, cmd.Flags().Changed("text"))
			requests := make([]webfetch.Request, len(args))
			for index, url := range args {
				requests[index] = webfetch.Request{
					URL:         url,
					UseBrowser:  options.Render,
					IncludeText: includeText,
					Extractor:   extractorMode,
					MaxBytes:    rootOptions.Runtime.Limits.MaxBytes,
					Timeout:     requestTimeout(cmd, rootOptions),
					Engine:      selectedRequestEngine(rootOptions),
				}
			}
			pack, err := fetchPacks(ctx, deps.WebFetch, requests)
			if err != nil {
				return err
			}
			return renderResult(cmd, rootOptions.Output, pack)
		},
	}
	registerFetchFlags(command, &options, rootOptions)
	attachCommandSpec(catalog, command, newFetchCommandSpec())
	webCmd.AddCommand(command)
}

// newFetchCommandSpec describes web fetch in the catalog.
func newFetchCommandSpec() CommandSpec {
	return CommandSpec{
		ID:      "web.fetch",
		Path:    []string{"web", "fetch"},
		Summary: "Fetch one or more URLs",
		Description: "Fetch one to twenty URLs sequentially, optionally rendering them, " +
			"extracting page text by default, or writing the raw body of one URL.",
		Usage: "skixx web fetch <url>... [flags]",
		Examples: []string{
			"skixx web fetch https://example.com",
			"skixx web fetch https://example.com https://example.org --text",
			"skixx web fetch https://example.com --render --extractor trafilatura",
			"skixx web fetch https://example.com --cache-dir .skixx-cache",
			"skixx web fetch https://example.com/data.json --raw --output-file data.json",
		},
		Effects:      []Effect{EffectRemoteRead, EffectLocalWrite},
		Idempotent:   true,
		Limits:       newFetchLimitsLines(),
		OutputKind:   OutputJSON,
		Artifacts:    []ArtifactKind{ArtifactFile, ArtifactDirectory},
		OutputSchema: "content_pack",
		InputSchema: json.RawMessage(
			`{"type":"object","properties":{"urls":` +
				`{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":20}},` +
				`"required":["urls"]}`,
		),
		Flags: []FlagSpec{
			{Name: "render", Type: "bool", Description: fetchRenderFlagDescription},
			{Name: browserEngineFlagName, Type: "string", Description: browserEngineFlagUsage},
			{
				Name:        "text",
				Type:        "bool",
				Description: "include extracted text, on by default; pass --text=false to omit it",
			},
			{
				Name:        "extractor",
				Type:        "string",
				Description: "text extractor: auto, trafilatura, visible",
			},
			{
				Name:        "cache-dir",
				Type:        "string",
				Description: fetchCacheDirFlagDescription,
			},
			{
				Name:        "no-cache",
				Type:        "bool",
				Description: fetchNoCacheFlagDescription,
			},
			{
				Name:        "max-text-bytes",
				Type:        "int",
				Description: fetchMaxTextBytesFlagUsage,
			},
			{
				Name: "raw",
				Type: "bool",
				Description: "write the exact HTTP response body to --output-file, --output-dir, " +
					"or --output -; excludes --render and --text",
			},
			{
				Name: "output-file",
				Type: "string",
				Description: "write the raw response body to a file; use --output-dir for a generated name " +
					"or --output - for standard output",
			},
			artifactFlagSpec(ArtifactDirectory, false),
		},
		ExitCodes: standardExitCodes(),
	}
}

// validateFetchArguments bounds the positional URLs and keeps raw mode
// single-URL before any network call or artifact write. The message names the
// documented limit so an agent can fix the call without reading the help.
func validateFetchArguments(args []string, options fetchFlags) error {
	if len(args) < 1 || len(args) > maxFetchURLs {
		return newInvalidArgumentsError(fmt.Errorf(
			"fetch accepts exactly one URL, or up to %d URLs, got %d",
			maxFetchURLs,
			len(args),
		))
	}
	if options.Raw && len(args) != 1 {
		return newInvalidArgumentsError(fmt.Errorf(
			"web fetch --raw accepts exactly one URL, got %d",
			len(args),
		))
	}
	return nil
}

// validateFetchRequest checks, in order, the positional URLs, the stdin
// placeholder, the flag combinations, and the render targets. The first failure
// wins, so one call names one fix, and every check runs before any network call
// or artifact write. textExplicit reports whether the caller passed --text
// itself, because text extraction is on by default. The function reads no
// command state: the caller passes the already parsed flags.
func validateFetchRequest(
	args []string,
	options fetchFlags,
	output outputFlags,
	textExplicit bool,
) error {
	if err := validateFetchArguments(args, options); err != nil {
		return err
	}
	if err := rejectStdinPlaceholder(args, `web fetch URL "-" is invalid: fetch reads URLs, not stdin`); err != nil {
		return err
	}
	if err := validateFetchFlags(options, output, textExplicit); err != nil {
		return err
	}
	if !options.Render {
		return nil
	}
	return validateRenderURLs(args)
}

// validateRenderURLs checks every URL the browser will navigate to, so one bad
// target fails the batch before the browser starts.
func validateRenderURLs(args []string) error {
	for _, url := range args {
		if err := browser.ValidateNavigationURL(url); err != nil {
			return fetchError(url, err)
		}
	}
	return nil
}

// parseFetchExtractor maps the --extractor value onto an extraction mode and
// reports an unknown value as invalid arguments.
func parseFetchExtractor(raw string) (extract.Mode, error) {
	mode, err := extract.ParseMode(raw)
	if err != nil {
		return "", newInvalidArgumentsError(err)
	}
	return mode, nil
}

// registerFetchFlags binds the fetch acquisition flags to options. --text stays
// off at the flag level because extraction is the default for normalized
// fetches; callers use fetchIncludesText to resolve the effective value.
func registerFetchFlags(cmd *cobra.Command, options *fetchFlags, rootOptions *rootFlags) {
	cmd.Flags().BoolVar(&options.Render, "render", false, fetchRenderFlagDescription)
	cmd.Flags().StringVar(
		&rootOptions.Runtime.BrowserEngine,
		browserEngineFlagName,
		rootOptions.Runtime.BrowserEngine,
		browserEngineFlagUsage,
	)
	cmd.Flags().BoolVar(&options.IncludeText, "text", false, "include extracted text (default true)")
	cmd.Flags().StringVar(
		&options.Extractor,
		"extractor",
		"auto",
		"text extractor: auto, trafilatura, visible",
	)
	cmd.Flags().BoolVar(
		&options.Raw,
		"raw",
		false,
		"write the exact HTTP response body; requires --output-file, --output-dir, "+
			"or --output - and excludes --render and --text",
	)
	cmd.Flags().StringVar(
		&options.CacheDir,
		"cache-dir",
		"",
		fetchCacheDirFlagDescription,
	)
	cmd.Flags().BoolVar(
		&options.NoCache,
		"no-cache",
		false,
		fetchNoCacheFlagDescription,
	)
	cmd.Flags().IntVar(
		&options.MaxTextBytes,
		"max-text-bytes",
		options.MaxTextBytes,
		fetchMaxTextBytesFlagUsage,
	)
}

// fetchIncludesText resolves the effective text extraction flag: an explicit
// --text or --text=false wins, and normalized fetches extract text by default.
func fetchIncludesText(options fetchFlags, textExplicit bool) bool {
	if textExplicit {
		return options.IncludeText
	}
	return true
}

// validateFetchFlags rejects the flag combinations the fetch command cannot
// honor. --max-text-bytes must be positive. Raw mode writes the exact server
// body, so it rejects --render and an explicit --text and requires
// --output-file, --output-dir, or --output -; every other mode writes no
// artifact, so it rejects --output-file and --output-dir rather than silently
// ignoring them. --cache-dir and --no-cache are mutually exclusive. Conflicts
// are reported before the destination requirement, so one call names the flags
// to drop instead of a destination a conflicted call could never use.
func validateFetchFlags(options fetchFlags, output outputFlags, textExplicit bool) error {
	if options.MaxTextBytes <= 0 {
		return newInvalidArgumentsError(fmt.Errorf(
			"web fetch --max-text-bytes must be greater than 0, got %d",
			options.MaxTextBytes,
		))
	}
	if options.CacheDir != "" && options.NoCache {
		return newInvalidArgumentsError(errors.New(
			"web fetch --cache-dir and --no-cache are mutually exclusive: pick one cache mode",
		))
	}
	if !options.Raw {
		if output.OutputFile != "" {
			return newInvalidArgumentsError(errors.New(
				"web fetch --output-file requires --raw: only raw mode writes the response body",
			))
		}
		if output.OutputDir != "" {
			return outputDirRequiresRawError()
		}
		return nil
	}
	switch {
	case options.Render:
		return newInvalidArgumentsError(errors.New(
			"web fetch --raw and --render are mutually exclusive: raw mode never renders",
		))
	case textExplicit && options.IncludeText:
		return newInvalidArgumentsError(errors.New(
			"web fetch --raw and --text are mutually exclusive: raw mode writes the exact response body, not extracted text",
		))
	case output.OutputFile == "" && output.OutputDir == "" && !rawOutputToStdout(output):
		return newInvalidArgumentsError(errors.New(
			"web fetch --raw requires --output-file, --output-dir, or --output -: " +
				"raw mode writes the exact response body to a file, a directory, or standard output",
		))
	}
	return nil
}

// outputDirRequiresRawError refuses --output-dir outside raw mode with a hint
// that names the raw destinations, so an agent fixes the call in one edit
// instead of dropping a destination the command silently ignored.
func outputDirRequiresRawError() error {
	message := "web fetch --output-dir requires --raw: only raw mode writes a response body into a directory"
	return &commandError{
		cause:        errors.New(message),
		code:         codeInvalidArguments,
		message:      message,
		hint:         "add --raw to write the exact response body, or use --output-file with --raw",
		docs:         "skixx help web fetch",
		writeContext: "write command error",
	}
}

// rawOutputToStdout reports whether raw mode writes the exact response body to
// standard output: --output - without an artifact destination. An explicit
// --output-file or --output-dir keeps the body on disk and renders the manifest.
func rawOutputToStdout(output outputFlags) bool {
	return output.OutputFile == "" && output.OutputDir == "" &&
		output.OutputPath == stdoutOutputPath
}
