package cli

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/alnah/skixx/internal/browser"
)

// browserSpecData holds the catalog fields that vary between browser commands.
// Path is derived from the command ID, output kind is JSON, and exit codes are
// the standard set. Behavior fields mirror CommandSpec and reach the catalog unchanged.
type browserSpecData struct {
	Summary          string
	Description      string
	Usage            string
	Examples         []string
	Effects          []Effect
	Idempotent       bool
	SupportsDryRun   bool
	ApprovalRequired bool
	Artifacts        []ArtifactKind
	OutputSchema     string
	InputSchema      json.RawMessage
	Flags            []FlagSpec
}

var (
	browserScopeFlag = FlagSpec{
		Name:        "scope",
		Type:        "string",
		Description: "state scope: auto, local, global",
	}
	// browserRejectedScopeFlag publishes --scope on commands that refuse it, so
	// help and schema never promise a state scope the command cannot honor.
	browserRejectedScopeFlag = FlagSpec{
		Name:        "scope",
		Type:        "string",
		Description: "not accepted: " + browserScopeRefusal,
	}
	browserProfileFlag = FlagSpec{
		Name:        browserProfileFlagName,
		Type:        "string",
		Description: browserProfileFlagUsage,
	}
	browserEngineFlag = FlagSpec{
		Name:        browserEngineFlagName,
		Type:        "string",
		Description: browserEngineFlagUsage,
	}
	browserSessionFlag = FlagSpec{Name: "session", Type: "string", Description: "browser session"}
	browserPageFlag    = FlagSpec{Name: "page", Type: "string", Description: "browser page ID"}
	browserHostFlag    = FlagSpec{Name: "host", Type: "string", Description: "browser host:port"}
	browserStrictFlag  = FlagSpec{
		Name:        "strict",
		Type:        "bool",
		Description: "fail when a resource cannot be maintained",
	}
)

// browserPageSessionFlags lists the flags shared by page commands, including
// the refused --scope flag.
var browserPageSessionFlags = []FlagSpec{
	browserRejectedScopeFlag,
	browserProfileFlag,
	browserSessionFlag,
}

// browserPageSelectionFlags lists the flags shared by commands on a selected page.
var browserPageSelectionFlags = []FlagSpec{
	browserProfileFlag,
	browserSessionFlag,
	browserPageFlag,
}

// browserWaitStates lists the accepted wait states in display order.
var browserWaitStates = []string{string(browser.WaitAttached), string(browser.WaitVisible)}

// browserWaitStateUsage documents the accepted wait states for help and schema.
func browserWaitStateUsage() string {
	return "wait state: " + strings.Join(browserWaitStates, ", ")
}

// browserModes lists the browser.mode policy values every browser command
// honors, in display order. Help and schema document them next to the global
// approval flags.
var browserModes = []string{
	string(browser.ModeReadOnly),
	string(browser.ModeInteractive),
	string(browser.ModeApproval),
}

// browserA11yIDFlag targets one accessibility node instead of a selector.
var browserA11yIDFlag = FlagSpec{
	Name:        browserA11yIDFlagName,
	Type:        "string",
	Description: browserA11yIDFlagUsage,
}

// browserPageElementFlags lists the flags shared by commands targeting one page
// element or one accessibility node.
var browserPageElementFlags = []FlagSpec{browserPageFlag, browserHostFlag, browserA11yIDFlag}

var browserSpecsByID = map[CommandID]browserSpecData{
	"browser.engines": {
		Summary:     "List supported browser engines",
		Description: "Report supported engines, the default engine, capabilities, limitations, and resolved host binaries.",
		Usage:       "skixx browser engines",
		Examples: []string{
			"skixx browser engines",
			"skixx browser engines --pretty",
		},
		Effects:      []Effect{EffectReadOnly},
		Idempotent:   true,
		OutputSchema: "browser_engines",
		InputSchema:  browserInputSchema(),
	},
	"browser.session.start": {
		Summary:     "Start a persistent browser",
		Description: "Launch or reuse the persistent browser for one profile and state scope.",
		Usage:       "skixx browser session start [flags]",
		Examples: []string{
			"skixx browser session start --scope local --profile research",
			"skixx browser session start --show",
		},
		Effects:      []Effect{EffectLocalState, EffectLocalWrite},
		OutputSchema: "browser_status",
		InputSchema:  browserInputSchema(),
		Flags: []FlagSpec{
			browserScopeFlag,
			browserProfileFlag,
			{Name: "show", Type: "bool", Description: "show browser window"},
		},
	},
	"browser.session.stop": {
		Summary:     "Stop a persistent browser",
		Description: "Stop the persistent browser and release its owned process.",
		Usage:       "skixx browser session stop [flags]",
		Examples: []string{
			"skixx browser session stop --scope local --profile research --yes",
			"skixx browser session stop --dry-run",
		},
		Effects:          []Effect{EffectLocalState, EffectDestructive},
		Idempotent:       true,
		SupportsDryRun:   true,
		ApprovalRequired: true,
		OutputSchema:     "browser_status",
		InputSchema:      browserInputSchema(),
		Flags:            []FlagSpec{browserScopeFlag, browserProfileFlag, dryRunFlagSpec},
	},
	"browser.session.status": {
		Summary:     "Show persistent browser status",
		Description: "Report the persistent browser state for one profile and scope.",
		Usage:       "skixx browser session status [flags]",
		Examples: []string{
			"skixx browser session status --scope local --pretty",
			"skixx browser session status --scope global",
		},
		Effects:      []Effect{EffectReadOnly, EffectLocalState},
		Idempotent:   true,
		OutputSchema: "browser_status",
		InputSchema:  browserInputSchema(),
		Flags:        []FlagSpec{browserScopeFlag, browserProfileFlag},
	},
	"browser.session.connect": {
		Summary:      "Connect to an external browser",
		Description:  "Connect Skixx to an external browser debugger endpoint.",
		Usage:        "skixx browser session connect <host:port> [flags]",
		Examples:     []string{"skixx browser session connect 127.0.0.1:9222 --scope local"},
		Effects:      []Effect{EffectLocalState, EffectRemoteRead},
		OutputSchema: "browser_status",
		InputSchema:  browserInputSchema("host_port"),
		Flags:        []FlagSpec{browserScopeFlag},
	},
	"browser.page.open": {
		Summary: "Open a persistent browser page",
		Description: fmt.Sprintf(
			"Open one URL in the persistent browser session. A session holds at most "+
				"%d navigable pages; opening one more fails with page_limit_reached "+
				"without closing an existing page, while reusing an equivalent page stays allowed.",
			browser.DefaultMaxPages,
		),
		Usage: "skixx browser page open <url> [flags]",
		Examples: []string{
			"skixx browser page open https://example.com --profile research",
			"skixx browser page open https://example.com --profile research --yes",
		},
		Effects:      []Effect{EffectLocalState, EffectRemoteRead},
		OutputSchema: "browser_page",
		InputSchema:  browserInputSchema("url"),
		Flags:        browserPageSessionFlags,
	},
	"browser.page.list": {
		Summary:      "List browser pages",
		Description:  "List the navigable pages tracked by the current browser session.",
		Usage:        "skixx browser page list [flags]",
		Examples:     []string{"skixx browser page list --profile research --pretty"},
		Effects:      []Effect{EffectReadOnly, EffectLocalState},
		Idempotent:   true,
		OutputSchema: "browser_pages",
		InputSchema:  browserInputSchema(),
		Flags:        browserPageSessionFlags,
	},
	"browser.page.select": {
		Summary: "Select the active browser page",
		Description: "Choose the page targeted by later browser commands. " +
			"A Chromium internal page fails with page_not_found.",
		Usage:        "skixx browser page select <page-id> [flags]",
		Examples:     []string{"skixx browser page select 02FA"},
		Effects:      []Effect{EffectLocalState},
		Idempotent:   true,
		OutputSchema: "browser_page",
		InputSchema:  browserInputSchema("page_id"),
		Flags:        browserPageSessionFlags,
	},
	"browser.page.close": {
		Summary: "Close a browser page",
		Description: "Close one page tracked by the current browser session. " +
			"A Chromium internal page fails with page_not_found.",
		Usage: "skixx browser page close <page-id> [flags]",
		Examples: []string{
			"skixx browser page close 02FA --yes",
			"skixx browser page close 02FA --dry-run",
		},
		Effects:          []Effect{EffectLocalState, EffectDestructive},
		Idempotent:       true,
		SupportsDryRun:   true,
		ApprovalRequired: true,
		OutputSchema:     "browser_operation",
		InputSchema:      browserInputSchema("page_id"),
		Flags: []FlagSpec{
			browserRejectedScopeFlag,
			browserProfileFlag,
			browserSessionFlag,
			dryRunFlagSpec,
		},
	},
	"browser.interact.click": {
		Summary:     "Click a browser element",
		Description: "Click one selector or one accessibility node in the selected browser page.",
		Usage:       "skixx browser interact click <selector> | --a11y-id <id> [flags]",
		Examples: []string{
			"skixx browser interact click '#accept' --page 02FA",
			"skixx browser interact click --a11y-id 27 --page 02FA",
		},
		Effects:      []Effect{EffectLocalState, EffectRemoteWrite},
		OutputSchema: "browser_operation",
		InputSchema:  browserTargetInputSchema(),
		Flags:        browserPageElementFlags,
	},
	"browser.interact.type": {
		Summary:     "Type text into a browser element",
		Description: "Type text into one selector or one accessibility node in the selected browser page.",
		Usage:       "skixx browser interact type <selector> <text> | --a11y-id <id> <text> [flags]",
		Examples: []string{
			"skixx browser interact type textarea 'hello world' --page 02FA",
			"skixx browser interact type --a11y-id 28 'hello world' --page 02FA",
		},
		Effects:      []Effect{EffectLocalState, EffectRemoteWrite},
		OutputSchema: "browser_operation",
		InputSchema:  browserTargetInputSchema("text"),
		Flags:        browserPageElementFlags,
	},
	"browser.interact.wait": {
		Summary:      "Wait for a browser selector",
		Description:  "Wait until one selector is attached or visible in the selected page.",
		Usage:        "skixx browser interact wait <selector> [flags]",
		Examples:     []string{"skixx browser interact wait '.ready' --state visible --page 02FA"},
		Effects:      []Effect{EffectLocalState, EffectRemoteRead},
		Idempotent:   true,
		OutputSchema: "browser_operation",
		InputSchema:  browserInputSchema("selector"),
		Flags: []FlagSpec{
			browserPageFlag,
			{Name: "state", Type: "string", Description: browserWaitStateUsage()},
		},
	},
	"browser.capture.screenshot": {
		Summary:     "Capture a page screenshot",
		Description: "Render one URL or capture the selected persistent page, and write a PNG screenshot artifact.",
		Usage:       "skixx browser capture screenshot [url] --output-file <path> [flags]",
		Examples: []string{
			"skixx browser capture screenshot https://example.com --output-file shot.png",
			"skixx browser capture screenshot --output-file active.png --page 02FA",
			"skixx browser capture screenshot https://example.com --output-file half.png --scale 0.5 --yes",
			"skixx browser capture screenshot https://example.com --output-file full.png --full-page --yes",
		},
		Effects:      []Effect{EffectLocalState, EffectLocalWrite},
		Artifacts:    []ArtifactKind{ArtifactFile},
		OutputSchema: "content_pack",
		InputSchema:  browserInputSchema(),
		Flags: []FlagSpec{
			browserProfileFlag,
			browserSessionFlag,
			browserPageFlag,
			{Name: "full-page", Type: "bool", Description: "capture full page"},
			{
				Name:        "scale",
				Type:        "float",
				Description: screenshotScaleFlagDescription,
			},
			artifactFlagSpec(ArtifactFile, true),
		},
	},
	"browser.capture.pdf": {
		Summary:     "Capture a page PDF",
		Description: "Render one URL or capture the selected persistent page, and write a PDF artifact.",
		Usage:       "skixx browser capture pdf [url] --output-file <path> [flags]",
		Examples: []string{
			"skixx browser capture pdf https://example.com --output-file page.pdf",
			"skixx browser capture pdf --output-file active.pdf --page 02FA",
			"skixx browser capture pdf https://example.com --output-file page.pdf --yes",
		},
		Effects:      []Effect{EffectLocalState, EffectLocalWrite},
		Artifacts:    []ArtifactKind{ArtifactFile},
		OutputSchema: "content_pack",
		InputSchema:  browserInputSchema(),
		Flags: []FlagSpec{
			browserProfileFlag,
			browserSessionFlag,
			browserPageFlag,
			artifactFlagSpec(ArtifactFile, true),
		},
	},
	"browser.capture.download": {
		Summary:     "Capture a browser download",
		Description: "Click one selector and write the downloaded artifact.",
		Usage:       "skixx browser capture download <selector> --output-file <path> [flags]",
		Examples: []string{
			"skixx browser capture download 'a.save' --output-file file.bin --page 02FA",
			"skixx browser capture download 'a.save' --output-file file.bin --page 02FA --yes",
		},
		Effects:      []Effect{EffectLocalState, EffectLocalWrite},
		Artifacts:    []ArtifactKind{ArtifactFile},
		OutputSchema: "content_pack",
		InputSchema:  browserInputSchema("selector"),
		Flags: []FlagSpec{
			browserPageFlag,
			browserHostFlag,
			artifactFlagSpec(ArtifactFile, true),
		},
	},
	"browser.inspect.accessibility": {
		Summary: "Extract the accessibility tree",
		Description: "Extract a bounded accessibility tree with role, name, value, state, and bounds " +
			"from the selected page.",
		Usage:        "skixx browser inspect accessibility [flags]",
		Examples:     []string{"skixx browser inspect accessibility --page 02FA --max-depth 3"},
		Effects:      []Effect{EffectReadOnly, EffectLocalState, EffectRemoteRead},
		Idempotent:   true,
		OutputSchema: "browser_accessibility_tree",
		InputSchema:  browserInputSchema(),
		Flags: []FlagSpec{
			browserProfileFlag,
			browserSessionFlag,
			browserPageFlag,
			{Name: maxDepthFlagName, Type: "int", Description: accessibilityMaxDepthUsage()},
		},
	},
	"browser.inspect.challenge": {
		Summary:      "Detect manual challenge state",
		Description:  "Report whether the selected page requires manual challenge solving.",
		Usage:        "skixx browser inspect challenge [flags]",
		Examples:     []string{"skixx browser inspect challenge --page 02FA"},
		Effects:      []Effect{EffectReadOnly, EffectLocalState, EffectRemoteRead},
		Idempotent:   true,
		OutputSchema: "browser_challenge",
		InputSchema:  browserInputSchema(),
		Flags:        browserPageSelectionFlags,
	},
	"browser.inspect.metadata": {
		Summary: "Capture response metadata",
		Description: "Capture bounded network response metadata for one URL, " +
			"or the selected persistent page URL when omitted.",
		Usage: "skixx browser inspect metadata [url] [flags]",
		Examples: []string{
			"skixx browser inspect metadata https://example.com --max-header-bytes 2048",
			"skixx browser inspect metadata --page 02FA",
		},
		Effects:      []Effect{EffectReadOnly, EffectLocalState, EffectRemoteRead},
		Idempotent:   true,
		OutputSchema: "browser_response_metadata",
		InputSchema:  browserInputSchema(),
		Flags: []FlagSpec{
			browserProfileFlag,
			browserSessionFlag,
			browserPageFlag,
			{Name: "max-header-bytes", Type: "int", Description: "maximum header bytes"},
		},
	},
	"browser.maintenance.prune": {
		Summary: "Remove dead browser state and expired pages",
		Description: "Remove orphan state, lifecycle files, proxies, networks, and expired pages " +
			"without killing browser processes.",
		Usage: "skixx browser maintenance prune [flags]",
		Examples: []string{
			"skixx browser maintenance prune --dry-run",
			"skixx browser maintenance prune --profile research --yes --strict",
		},
		Effects:          []Effect{EffectLocalState, EffectDestructive},
		Idempotent:       true,
		SupportsDryRun:   true,
		ApprovalRequired: true,
		OutputSchema:     "browser_prune",
		InputSchema:      browserInputSchema(),
		Flags: []FlagSpec{
			browserRejectedScopeFlag,
			browserProfileFlag,
			dryRunFlagSpec,
			browserStrictFlag,
		},
	},
	"browser.maintenance.reap": {
		Summary: "Close expired resources and kill verified stale browsers",
		Description: "Requires --all. Run the prune work and also kill verified stale owned browser " +
			"processes; without --all the command is rejected, so use browser maintenance prune " +
			"for non-killing maintenance.",
		Usage: "skixx browser maintenance reap --all [flags]",
		Examples: []string{
			"skixx browser maintenance reap --all --dry-run",
			"skixx browser maintenance reap --all --yes --strict",
		},
		Effects:          []Effect{EffectLocalState, EffectDestructive},
		Idempotent:       true,
		SupportsDryRun:   true,
		ApprovalRequired: true,
		OutputSchema:     "browser_reap",
		InputSchema:      browserInputSchema(),
		Flags: []FlagSpec{
			browserRejectedScopeFlag,
			browserProfileFlag,
			{Name: "all", Type: "bool", Description: "reap all scopes and kill verified stale owned browsers"},
			dryRunFlagSpec,
			browserStrictFlag,
		},
	},
}

// browserInputSchema builds a browser input schema requiring the given string fields.
func browserInputSchema(fields ...string) json.RawMessage {
	properties := make(map[string]browserInputProperty, len(fields))
	required := make([]string, 0, len(fields))
	for _, field := range fields {
		properties[field] = browserInputProperty{Type: "string"}
		required = append(required, field)
	}

	data, err := json.Marshal(browserInputSchemaDocument{
		Type:       "object",
		Properties: properties,
		Required:   required,
	})
	if err != nil {
		panic(fmt.Sprintf("marshal browser input schema: %v", err))
	}
	return data
}

// browserInputSchemaDocument is the JSON shape of a browser input schema.
type browserInputSchemaDocument struct {
	Type       string                          `json:"type"`
	Properties map[string]browserInputProperty `json:"properties,omitempty"`
	Required   []string                        `json:"required,omitempty"`
	AnyOf      []browserInputRequirement       `json:"anyOf,omitempty"`
}

// browserInputRequirement is one anyOf branch of a browser input schema.
type browserInputRequirement struct {
	Required []string `json:"required"`
}

// browserTargetInputSchema builds the input schema of a command whose target is
// a selector or an accessibility node id. fields stay required next to the
// target, such as the typed text. The schema names the target a11y_id like the
// supervisor wire, not the --a11y-id flag.
func browserTargetInputSchema(fields ...string) json.RawMessage {
	properties := map[string]browserInputProperty{
		"selector":             {Type: "string"},
		browserA11yIDFieldName: {Type: "string"},
	}
	for _, field := range fields {
		properties[field] = browserInputProperty{Type: "string"}
	}
	data, err := json.Marshal(browserInputSchemaDocument{
		Type:       "object",
		Properties: properties,
		Required:   slices.Clone(fields),
		AnyOf: []browserInputRequirement{
			{Required: []string{"selector"}},
			{Required: []string{browserA11yIDFieldName}},
		},
	})
	if err != nil {
		panic(fmt.Sprintf("marshal browser target input schema: %v", err))
	}
	return data
}

// browserInputProperty describes one required string input field.
type browserInputProperty struct {
	Type string `json:"type"`
}

// newBrowserCommandSpec builds the catalog spec for one browser command ID.
// It panics on an unknown ID because every spec is static command wiring.
func newBrowserCommandSpec(id CommandID) CommandSpec {
	data, found := browserSpecsByID[id]
	if !found {
		panic(fmt.Sprintf("missing browser command spec %q", id))
	}
	return CommandSpec{
		ID:               id,
		Path:             strings.Split(string(id), "."),
		Summary:          data.Summary,
		Description:      data.Description,
		Modes:            slices.Clone(browserModes),
		Usage:            data.Usage,
		Examples:         data.Examples,
		Effects:          data.Effects,
		Idempotent:       data.Idempotent,
		SupportsDryRun:   data.SupportsDryRun,
		ApprovalRequired: data.ApprovalRequired,
		Artifacts:        data.Artifacts,
		OutputKind:       OutputJSON,
		OutputSchema:     data.OutputSchema,
		InputSchema:      data.InputSchema,
		Flags:            append(slices.Clone(data.Flags), browserEngineFlag),
		ExitCodes:        standardExitCodes(),
	}
}
