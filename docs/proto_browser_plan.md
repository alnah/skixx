# Browser engine prototype plan

Working document for branch `feat/browsers`. It is not a public contract. Delete
it before merging to `main`; durable decisions move to ADRs and `docs/browser.md`.

## 1. Locked decisions

| Area | Decision | Reference |
| --- | --- | --- |
| Default engine | Moli. | ADR 0018 to write |
| Supported engines | Moli, Obscura, Chrome. | ADR 0018 to write |
| Excluded engine | Lightpanda. | ADR 0017 |
| Selection | `browser.engine` config plus `--engine` override. No per-engine subcommands. | ADR 0018 to write |
| Fallback | Never fall back to another engine. Fail with a named error. | ADR 0018 to write |
| Capabilities | Declared per engine and checked at the daemon boundary. | ADR 0018 to write |
| Interfaces | Narrow capability interfaces composed into the browser service. | ADR 0018 to write |
| Profiles | Separate profile root per engine. Engine native profile format. JSON control state only. No SQLite in Skixx. | ADR 0018 to write |
| Persistence | Moli and Chrome support persistent sessions. Obscura supports stateless commands only. | ADR 0018 to write |
| Download | Direct URL download uses `web fetch --raw`. Browser download stays optional. | ADR 0018 to write |
| CDP | Shared internal CDP client over `github.com/coder/websocket`. Rod stays for Chrome until migration. | ADR 0018 to write |
| Images | One hardened image per engine. Default image is Moli. | ADR 0018 to write |
| State | JSON files for `state.json` and `lifecycle.json`. No database dependency. | ADR 0006, ADR 0018 |
| Policy | Approval, audit, mode, egress, and page limits stay at the daemon boundary. Engine choice does not bypass them. | ADR 0007, ADR 0013 |
| Headful | `browser session start --show` works with Chrome only. Other engines return a capability error. | ADR 0018 to write |
| Benchmark | Reproducible Skixx benchmark before and after engine work. No vendor benchmark as decision proof. | ADR 0018 to write |
| Compatibility | Emit `browser_pid`; read legacy `chrome_pid`. Prefer `SKIXX_BROWSER_BIN`; keep `ROD_BROWSER_BIN` as Chrome legacy alias. | ADR 0018 to write |

## 2. Scope

In scope:

- Engine enum, descriptors, capability matrix, and registry.
- Config and CLI selection with explicit errors.
- Per-engine profile roots and legacy Chrome migration.
- Shared CDP client with fake server tests.
- Moli host and container adapter.
- Obscura host and container adapter for stateless commands.
- Chrome adapter compatibility until Rod removal.
- Container image split and egress proxy wiring per engine.
- `browser engines`, engine-aware `tools check`, help, schema, docs, tests.
- Benchmark harness and recorded baseline.

Out of scope:

- Lightpanda integration or distribution.
- Per-engine subcommands.
- Automatic fallback between engines.
- SQLite or a database inside Skixx.
- Automatic profile import or cookie sync between engines.
- Headful Obscura or Moli.
- Browser-triggered download on Obscura.
- Pixel parity between Moli, Obscura, and Chrome.
- Moving browser profile internals into Skixx.

## 3. Requirements

### Functional requirements

| ID | Requirement | Acceptance |
| --- | --- | --- |
| R1 | `browser.engine` accepts `moli`, `obscura`, `chrome`. | Config tests, schema, help. |
| R2 | Default engine is `moli`. | Config resolution and CLI tests. |
| R3 | `--engine <name>` overrides config for one command. | CLI and daemon request tests. |
| R4 | Unknown engine fails with `browser_engine_unknown`. | Error tests and exit code 2. |
| R5 | Missing host binary fails with `browser_engine_not_installed`. | Host launcher tests and exit code 3. |
| R6 | Failed engine start fails with `browser_engine_unavailable`. | Launcher and container tests and exit code 3. |
| R7 | Unsupported command on an engine fails with `browser_capability_unsupported`. | Capability tests for every command group. |
| R8 | `browser engines` lists engines, default, capabilities, and limitations. | JSON contract tests and schema. |
| R9 | `tools check` probes the configured engine or a requested engine. | Doctor tests and JSON output tests. |
| R10 | No command falls back to Chrome or another engine. | Negative tests with missing engine. |
| R11 | Profile path is `profiles/<profile-hash>/<engine>/`. | Path tests for every engine. |
| R12 | Profile state contains `engine` and rejects a mismatch. | State load and corrupt-state tests. |
| R13 | Legacy Chrome profile state migrates to the `chrome` namespace without deleting old files. | Migration tests and idempotence test. |
| R14 | State files stay JSON and owner-only. | Mode and atomic-write tests. |
| R15 | `web fetch --raw` remains the direct URL download path. | Existing raw fetch tests remain green. |
| R16 | `browser capture download` works on Moli and Chrome and fails on Obscura with a hint. | Capability and integration tests. |
| R17 | Persistent commands work on Moli and Chrome and fail on Obscura. | Session and page capability tests. |
| R18 | Stateless fetch, screenshot, and PDF work on Obscura. | Adapter contract tests. |
| R19 | Response metadata on Obscura is unsupported until an adapter proves it. | Capability matrix test and error test. |
| R20 | Moli launches with `--lazy`, `--resource`, `--profile-dir`, and `serve`. | Launcher argument tests. |
| R21 | Obscura launches with `--stealth`, render build, `--storage-dir`, and `--ready-file` in host mode. | Launcher argument tests. |
| R22 | Obscura container mode uses a CDP token and does not expose CDP outside the internal network. | Container spec tests and security tests. |
| R23 | Obscura blocks private networks unless an explicit test policy opts in. | Integration and policy tests. |
| R24 | Chrome host and container behavior remains available under `--engine chrome`. | Existing Chrome integration tests moved under engine label. |
| R25 | `--show` succeeds on Chrome and returns `browser_capability_unsupported` on Moli and Obscura. | CLI and daemon tests. |
| R26 | Container images are separate per engine and pinned. | Containerfile and image default tests. |
| R27 | Policy, approval, audit, egress, page limits, and owner-only outputs apply to all engines. | Supervisor and integration tests. |
| R28 | Help, schema, `docs/browser.md`, architecture, and CHANGELOG describe the engine contract. | Docs check and contract tests. |
| R29 | Lightpanda stays absent from code, deps, images, tests, and docs except ADR 0017. | Repository grep test or review check. |
| R30 | Temporary plan file is deleted before merge. | Final roadmap checklist. |
| R31 | Host binary resolution prefers `browser.bin`, then `SKIXX_BROWSER_BIN`, then legacy `ROD_BROWSER_BIN` for Chrome, then engine names and install paths. | Discovery tests for every engine. |
| R32 | Moli and Obscura ignore `ROD_BROWSER_BIN`. | Discovery negative tests. |

### Non-functional requirements

| ID | Requirement |
| --- | --- |
| N1 | Fail before launch when engine or capability is invalid. |
| N2 | Keep container defaults: read-only root, non-root user, cap drop, seccomp, no host network, loopback-only published ports. |
| N3 | Bound CDP messages, bytes, timeouts, context cancellation, and process cleanup. |
| N4 | Keep Skixx light: no SQLite dependency, no extra Go runtime, minimal config surface. |
| N5 | Test engine logic with fakes; gate real engines behind explicit integration env. |
| N6 | Keep Linux, macOS, and Windows build and tests green. |
| N7 | Keep `make quick`, `make check`, `make ci`, `make cover`, and `make docs-check` green. |
| N8 | No GPL or AGPL dependency; keep license-check green. |
| N9 | Do not log CDP tokens, cookies, profile secrets, or page data. |
| N10 | Every slice is atomic and follows the TDD gate. |

## 4. Engine capability matrix

| Capability | Moli | Obscura | Chrome |
| --- | --- | --- | --- |
| Default | yes | no | no |
| Stateless page load | yes | yes | yes |
| Screenshot with URL | yes | yes | yes |
| PDF with URL | yes | yes (raster) | yes |
| Response metadata with URL | yes | no | yes |
| Persistent sessions | yes | no | yes |
| Persistent pages | yes | no | yes |
| Page reconnect and state restore | yes | no | yes |
| Click, input, wait | yes | no | yes |
| Accessibility tree | yes | no | yes |
| Browser download | yes | no | yes |
| Screenshot or PDF of live page | yes | no | yes |
| Manual challenge detection | yes | no | yes |
| Request policy and Fetch interception | yes | page-level only | yes |
| Headful `--show` | no | no | yes |
| Native profile directory | `--profile-dir` | `--storage-dir` | `--user-data-dir` |
| Container image | `localhost/skixx/browser-moli:latest` | `localhost/skixx/browser-obscura:latest` | `localhost/skixx/browser-chrome:latest` |
| Public limitation | No GUI, no pixel parity. | Connection-bound pages, no download, no metadata capability, raster PDF. | Heaviest image. |

Obscura rows marked no return `browser_capability_unsupported` before launch.

## 5. Error model

### Sentinel errors in `internal/browser`

- `ErrEngineUnknown`: value outside the supported engine set.
- `ErrEngineNotInstalled`: host binary or required executable not found.
- `ErrEngineUnavailable`: engine launch or start failed.
- `ErrCapabilityUnsupported`: engine does not support the requested capability.
- `ErrEngineProfileMismatch`: state engine differs from the requested engine.
- Existing sentinels stay: `ErrBrowserMissing`, `ErrContainerLaunch`,
  `ErrBrowserStateUnavailable`, `ErrBrowserStateCorrupt`,
  `ErrBrowserLifecycleCorrupt`, `ErrBrowserLifecycleUnsupported`,
  `ErrBrowserLifecyclePersist`, `ErrPolicyDenied`, `ErrApprovalRequired`,
  `ErrSelectorNotFound`, `ErrElementNotInteractive`, `ErrDownloadTimeout`,
  `ErrPageNotFound`, `ErrPageLimit`.

### Public command errors

| Code | Class | Exit | Trigger | Hint |
| --- | --- | --- | --- | --- |
| `browser_engine_unknown` | invalid arguments | 2 | Unknown config or flag value. | List `moli`, `obscura`, `chrome`. |
| `browser_engine_not_installed` | local failure | 3 | Host binary missing. | Install engine or select another engine. |
| `browser_engine_unavailable` | local failure | 3 | Launch, container image, or startup failure. | Check runtime, image, logs, engine binary. |
| `browser_capability_unsupported` | invalid arguments | 2 | Selected engine lacks required capability. | Run `skixx browser engines`; name compatible engines; suggest `web fetch --raw` for download. |
| `browser_engine_profile_mismatch` | local failure | 3 | State file engine differs from request. | Use the matching engine or a new profile. |
| `browser_isolation_unavailable` | local failure | 3 | Container runtime missing. | Existing hint to set `browser.isolation=host`. |
| `browser_state_unavailable` | local failure | 3 | Missing or unusable persistent state. | Existing hint to start a session. |
| `browser_state_corrupt` | local failure | 3 | Bad JSON or invalid state. | Remove or restore profile state. |
| `browser_lifecycle_corrupt` | local failure | 3 | Bad lifecycle file. | Existing maintenance path. |
| `browser_lifecycle_unsupported` | local failure | 3 | Unknown lifecycle version. | Upgrade or restore backup. |
| `download_timeout` | negative result | 1 | Browser download produced no file. | Existing hint. |
| `navigation_failed` | remote failure | 4 | Browser navigation failure. | Existing hint. |
| `policy_denied` | policy refusal | 5 | Mode denies action. | Existing hint. |
| `approval_required` | policy refusal | 5 | Missing `--yes`. | Existing hint. |

### Error construction rules

- Wrap sentinel with context using `%w`.
- Put engine and capability in `ErrCapabilityUnsupported` fields.
- Put engine in `ErrEngineUnknown` and `ErrEngineProfileMismatch`.
- Daemon `CallError` carries the public code and message. The CLI maps the code
  to a stable hint. Dynamic values go in the message.
- Never leak CDP token, cookie, or profile path secret in errors.
- Capability checks run before state load, launch, or network traffic.
- No generic `command_failed` for engine selection or capability errors.
- Validate config at parse time and validate request overrides at the CLI edge.
- Daemon re-validates to protect direct local calls.

Error example:

```json
{
  "type": "error",
  "error": {
    "code": "browser_capability_unsupported",
    "message": "browser capture download: engine obscura does not support capability download",
    "hint": "use web fetch --raw for a direct URL, or select --engine moli or --engine chrome",
    "docs": "skixx help browser capture download"
  },
  "warnings": []
}
```

## 6. Architecture

### Components

```mermaid
flowchart LR
  accTitle: Browser engine components
  accDescr: CLI, daemon, engine registry, adapters, shared CDP client, launchers, containers, and profiles.

  User[User or agent] --> CLI[skixx CLI]
  CLI --> Config[Config and env]
  CLI --> Daemon[Local daemon]
  CLI --> EngineList[browser engines]
  EngineList --> Registry[Engine registry]

  Daemon --> Server[Supervisor server]
  Server --> Manager[ProfileManager per engine]
  Server --> PoolRegistry[Pool per engine]
  Manager --> Service[PersistentService]
  PoolRegistry --> Pool[Stateless Pool]

  Registry --> Moli[Moli adapter]
  Registry --> Obscura[Obscura adapter]
  Registry --> Chrome[Chrome adapter]

  Service --> Moli
  Service --> Obscura
  Service --> Chrome
  Pool --> Moli
  Pool --> Obscura
  Pool --> Chrome

  Moli --> CDP[Shared CDP client]
  Obscura --> CDP
  Chrome --> CDP
  Chrome -. migration .-> Rod[Rod transport]

  Moli --> MoliBin[moli serve]
  Obscura --> ObscuraBin[obscura serve]
  Chrome --> ChromeBin[chromium]

  MoliBin --> Egress[Egress sidecar]
  ObscuraBin --> Egress
  ChromeBin --> Egress

  Service --> State[JSON state and native profile]
```

### Capability check flow

```mermaid
flowchart TD
  accTitle: Capability check flow
  accDescr: Command validation before daemon call, capability check, engine selection, then execution or error.

  A[CLI parse flags and config] --> B{Engine value valid?}
  B -- no --> E1[browser_engine_unknown]
  B -- yes --> C[Send request with engine]
  C --> D[Daemon resolves default or request engine]
  D --> F{Capability supported?}
  F -- no --> E2[browser_capability_unsupported]
  F -- yes --> G{Isolation ready?}
  G -- no --> E3[browser_isolation_unavailable]
  G -- yes --> H{Engine installed or image ready?}
  H -- no --> E4[browser_engine_not_installed or unavailable]
  H -- yes --> I[Launch or connect and run operation]
```

### Persistent session flow

```mermaid
sequenceDiagram
  accTitle: Moli persistent page flow
  accDescr: CLI requests page open through daemon, persistent service, Moli adapter, and CDP client.

  participant U as User
  participant CLI as skixx CLI
  participant D as Daemon
  participant M as ProfileManager
  participant S as PersistentService
  participant A as Moli adapter
  participant C as CDP client
  participant B as moli serve

  U->>CLI: browser page open URL --engine moli
  CLI->>D: browser.open with engine=moli
  D->>M: service for key scope/profile/moli
  M->>S: Ensure or load state
  S->>A: launch or connect
  A->>B: start moli serve
  A->>C: connect websocket
  C->>B: Target.createTarget / attach
  B-->>C: target id and session
  C->>B: Page.navigate + wait load
  B-->>C: load event and status
  C-->>S: PageInfo
  S->>S: save state.json and lifecycle.json
  S-->>CLI: page JSON
```

### Container isolation flow

```mermaid
flowchart LR
  accTitle: Browser container topology
  accDescr: Daemon launches engine container and egress sidecar on internal network; egress sidecar publishes loopback proxy and CDP relay.

  Daemon[Daemon] -->|launch| Browser[Engine container]
  Daemon -->|launch| Egress[Egress sidecar]
  Browser -->|internal network| Egress
  Egress -->|loopback proxy port| HostProxy[Host loopback 127.0.0.1]
  Egress -->|loopback CDP relay| HostCDP[Host loopback 127.0.0.1]
  HostCDP --> Client[Skixx CDP client]
  Egress -->|external network| Web[Websites and providers]
```

### Profile layout

```mermaid
flowchart TB
  accTitle: Browser profile layout
  accDescr: Profile hash directory contains one isolated subdirectory per engine, each with JSON control files and native engine profile data.

  Base[".skixx/browser or ~/.skixx/browser"] --> Profiles[profiles]
  Profiles --> Hash["<profile-hash>"]
  Hash --> MoliDir[moli]
  Hash --> ObscuraDir[obscura]
  Hash --> ChromeDir[chrome]
  MoliDir --> MoliState["state.json, lifecycle.json"]
  MoliDir --> MoliData["profile/ native Moli data"]
  ObscuraDir --> ObscuraState["state.json"]
  ObscuraDir --> ObscuraData["storage/ cookies.json and localStorage"]
  ChromeDir --> ChromeState["state.json, lifecycle.json"]
  ChromeDir --> ChromeData["chrome-data/ native Chrome data"]
```

### State directories

```text
<scope-root>/profiles/<profile-hash>/
  moli/
    state.json
    lifecycle.json
    profile/
    downloads/
  obscura/
    state.json
    storage/
  chrome/
    state.json
    lifecycle.json
    chrome-data/
    downloads/
```

Legacy path `<scope-root>/profiles/<profile-hash>/state.json` and `chrome-data/`
migrates to `<scope-root>/profiles/<profile-hash>/chrome/`. Old files stay in
place. Migration is idempotent and never copies Chrome data into Moli or
Obscura.

## 7. Interfaces, types, and routines

### Engine model

```go
package browser

type Engine string

const (
    EngineMoli    Engine = "moli"
    EngineObscura Engine = "obscura"
    EngineChrome  Engine = "chrome"
)

const DefaultEngine = EngineMoli

type Capability string

const (
    CapabilityStatelessPage       Capability = "stateless_page"
    CapabilityScreenshot          Capability = "screenshot"
    CapabilityPDF                 Capability = "pdf"
    CapabilityResponseMetadata    Capability = "response_metadata"
    CapabilityPersistentSessions  Capability = "persistent_sessions"
    CapabilityPersistentPages     Capability = "persistent_pages"
    CapabilityInteraction         Capability = "interaction"
    CapabilityAccessibility       Capability = "accessibility"
    CapabilityDownload            Capability = "download"
    CapabilityCurrentCapture      Capability = "current_capture"
    CapabilityManualChallenge     Capability = "manual_challenge"
    CapabilityRequestPolicy       Capability = "request_policy"
    CapabilityHeadful             Capability = "headful"
)

type EngineCapabilities struct {
    StatelessPage      bool `json:"stateless_page"`
    Screenshot         bool `json:"screenshot"`
    PDF                bool `json:"pdf"`
    ResponseMetadata   bool `json:"response_metadata"`
    PersistentSessions bool `json:"persistent_sessions"`
    PersistentPages    bool `json:"persistent_pages"`
    Interaction        bool `json:"interaction"`
    Accessibility      bool `json:"accessibility"`
    Download           bool `json:"download"`
    CurrentCapture     bool `json:"current_capture"`
    ManualChallenge    bool `json:"manual_challenge"`
    RequestPolicy      bool `json:"request_policy"`
    Headful            bool `json:"headful"`
}

type EngineDescriptor struct {
    Engine       Engine             `json:"engine"`
    Default      bool               `json:"default"`
    Capabilities EngineCapabilities `json:"capabilities"`
    Limitations  []string           `json:"limitations,omitempty"`
    Image        string             `json:"image,omitempty"`
}

type EngineRegistry interface {
    Default() Engine
    Descriptor(Engine) (EngineDescriptor, error)
    List() []EngineDescriptor
    Require(Engine, Capability) error
}
```

### Capability error

```go
type CapabilityUnsupportedError struct {
    Engine     Engine
    Capability Capability
}

func (err *CapabilityUnsupportedError) Error() string {
    return "engine " + string(err.Engine) + " does not support capability " + string(err.Capability)
}

func (err *CapabilityUnsupportedError) Unwrap() error {
    return ErrCapabilityUnsupported
}
```

### Engine adapter

The registry stores a factory per engine. Adapters provide only construction and
metadata; command behavior stays in the shared services.

```go
type EngineFactory interface {
    Descriptor() EngineDescriptor
    NewStatelessConnection(context.Context, EngineConnectionOptions) (StatelessConnection, error)
    NewPersistentLauncher(context.Context, EngineLaunchOptions) (PersistentLauncher, error)
    NewPersistentConnector(EngineConnectOptions) (PersistentConnector, error)
}

type EngineConnectionOptions struct {
    Engine       Engine
    Isolation    Isolation
    BrowserBin   string
    NoSandbox    bool
    DataDir      string
    DownloadDir  string
    ProxyURL     string
    Policy       RequestPolicy
    Blocked      ResourceSet
}

type EngineLaunchOptions struct {
    Request     LaunchRequest
    Isolation   Isolation
    Runtime     oci.Runtime
    Image       string
    Seccomp     string
    ProxyName   string
    ProxyPort   int
    DownloadDir string
}
```

### Connection capability interfaces

```go
type BrowserConnection interface {
    Ping(context.Context) error
    Close(context.Context) error
    Disconnect(context.Context) error
}

type statelessConnection interface {
    OpenStatelessPage(context.Context, PageRequest) (LoadedPage, error)
    CaptureScreenshot(context.Context, ScreenshotRequest) ([]byte, error)
    Close(context.Context) error
}

type pageConnection interface {
    OpenPage(context.Context, OpenPageRequest) (PageInfo, error)
    ListPages(context.Context, SessionRequest) ([]PageInfo, error)
    SwitchPage(context.Context, PageSelection) (PageInfo, error)
    ClosePage(context.Context, PageSelection) error
}

type interactionConnection interface {
    Click(context.Context, InteractionRequest) error
    Input(context.Context, InputRequest) error
    Wait(context.Context, WaitRequest) error
}

type accessibilityConnection interface {
    AccessibilityTree(context.Context, AccessibilityRequest) (AccessibilityTree, error)
}

type downloadConnection interface {
    Download(context.Context, DownloadRequest) (CapturedDownload, error)
}

type metadataConnection interface {
    ResponseMetadata(context.Context, ResponseMetadataRequest) (ResponseMetadata, error)
}

type pdfConnection interface {
    CapturePDF(context.Context, PDFRequest) ([]byte, error)
}

type currentCaptureConnection interface {
    CaptureCurrentScreenshot(context.Context, ScreenshotRequest) ([]byte, error)
    CaptureCurrentPDF(context.Context, PDFRequest) ([]byte, error)
    CurrentResponseMetadata(context.Context, ResponseMetadataRequest) (ResponseMetadata, error)
}

type challengeConnection interface {
    DetectManualChallenge(context.Context, ManualChallengeRequest) (ManualChallengeResult, error)
}
```

Helpers `requirePageConnection`, `requireInteractionConnection`,
`requireAccessibilityConnection`, `requireDownloadConnection`,
`requireMetadataConnection`, `requirePDFConnection`, and
`requireCurrentCaptureConnection` return `ErrCapabilityUnsupported` with engine
and capability details. Existing `surface.go` capability helpers for `Worker`
follow the same rule.

### Shared CDP client

Package `internal/browser/cdp` owns transport only. It does not know engines,
profiles, policy, or Skixx commands.

```go
package cdp

type DialOptions struct {
    URL             string
    Header          http.Header
    MaxMessageBytes int64
    CallTimeout     time.Duration
}

type ProtocolError struct {
    Code    int
    Message string
    Data    json.RawMessage
}

type Client struct {
    // fields private
}

func Dial(ctx context.Context, options DialOptions) (*Client, error)
func (client *Client) Call(ctx context.Context, sessionID string, method string, params any, result any) error
func (client *Client) Events() <-chan Event
func (client *Client) Close() error
```

Client rules:

- One writer, one reader, pending map keyed by request id.
- Context cancellation removes pending request and returns wrapped context error.
- Event channel bounded; adapter must drain or lose events with error.
- Close cancels pending calls and joins goroutines.
- Dial sets optional `Authorization` header for Obscura token.
- Message size over bound fails the connection.
- Protocol error keeps code, message, and data.
- No silent reconnect. Engine adapter owns reconnect policy.

### Config and status types

```go
type BrowserConfig struct {
    Bin             string        `json:"bin"`
    Engine          string        `json:"engine,omitempty"`
    Backend         string        `json:"backend,omitempty"`
    Isolation       string        `json:"isolation,omitempty"`
    Mode            string        `json:"mode,omitempty"`
    ApprovalHosts   []string      `json:"approval_hosts,omitempty"`
    CriticalActions []string      `json:"critical_actions,omitempty"`
    Image           string        `json:"image,omitempty"`
    SeccompProfile  string        `json:"seccomp_profile,omitempty"`
    Network         NetworkConfig `json:"network"`
}

type InstanceKey struct {
    Scope   string
    Profile string
    Engine  Engine
}

type persistentBrowserState struct {
    Engine           Engine    `json:"engine"`
    Scope            string    `json:"-"`
    Profile          string    `json:"profile,omitempty"`
    Isolation        Isolation `json:"isolation,omitempty"`
    ContainerID      string    `json:"container_id,omitempty"`
    DebugURL         string    `json:"debug_url"`
    BrowserPID       int       `json:"browser_pid,omitempty"`
    Owned            bool      `json:"owned"`
    DataDir          string    `json:"data_dir,omitempty"`
    ActivePageID     string    `json:"active_page_id,omitempty"`
    InstanceID       string    `json:"instance_id,omitempty"`
    ProcessStartedAt time.Time `json:"process_started_at"`
    Executable       string    `json:"executable,omitempty"`
    UpdatedAt        time.Time `json:"updated_at"`
}

type BrowserStatus struct {
    Status       string    `json:"status"`
    Engine       Engine    `json:"engine"`
    Scope        string    `json:"scope"`
    Profile      string    `json:"profile,omitempty"`
    Isolation    Isolation `json:"isolation,omitempty"`
    ContainerID  string    `json:"container_id,omitempty"`
    DebugURL     string    `json:"debug_url,omitempty"`
    BrowserPID   int       `json:"browser_pid,omitempty"`
    Owned        bool      `json:"owned"`
    DataDir      string    `json:"data_dir,omitempty"`
    ActivePageID string    `json:"active_page_id,omitempty"`
}
```

### Routines

| Routine | Input | Output | Side effects | Main errors |
| --- | --- | --- | --- | --- |
| `NewEngineRegistry()` | none | registry | none | none |
| `Registry.Descriptor(engine)` | engine | descriptor | none | `ErrEngineUnknown` |
| `Registry.Require(engine, capability)` | engine, capability | nil | none | `ErrEngineUnknown`, `ErrCapabilityUnsupported` |
| `ProfileStateDirs(base, profile, engine)` | roots, profile, engine | engine roots | none | `ErrEngineUnknown` |
| `MigrateLegacyProfile(base)` | roots | nil | copies legacy Chrome state | filesystem errors |
| `PersistentService.Start` | start request | status | launch container or process, write state | capability, isolation, not installed, unavailable |
| `PersistentService.Connect` | connect request | status | connect external CDP, write state | capability, unavailable |
| `PersistentService.Download` | download request | captured file | click, wait file, write artifact | capability, policy, timeout |
| `Manager.Ensure` | scope, profile, engine | instance | launch or reuse service | capability, missing engine |
| `PoolRegistry.Pool(engine)` | engine | pool | create or reuse pool | unknown, unavailable |
| `cdp.Dial` | URL, header, bounds | client | websocket handshake | dial, protocol, auth |
| `cdp.Client.Call` | method, params | result | RPC message, wait reply | context, protocol, transport |
| `cdp.Client.Close` | none | nil | close socket, stop goroutines | transport |
| `MoliLauncher.LaunchBrowser` | launch request | debug URL and PID | spawn `moli serve` | missing binary, launch, readiness |
| `ObscuraLauncher.LaunchBrowser` | launch request | debug URL and PID | spawn `obscura serve`, read ready file | missing binary, token, launch |
| `ChromeLauncher.LaunchBrowser` | launch request | debug URL and PID | spawn Chromium through Rod | missing binary, launch |
| `ContainerLauncher.LaunchBrowser` | engine launch plan | container debug URL | create network, sidecar, container | runtime, image, launch, seccomp |

## 8. Planned edit map

### New files

| File | Purpose |
| --- | --- |
| `internal/browser/engine.go` | `Engine`, `Capability`, descriptors, sentinel errors. |
| `internal/browser/engine_registry.go` | default engine, descriptor list, capability checks, registry. |
| `internal/browser/engine_test.go` | model, matrix, error tests. |
| `internal/browser/cdp/client.go` | WebSocket JSON-RPC transport and pending calls. |
| `internal/browser/cdp/client_test.go` | fake server, cancellation, limits, auth header, close. |
| `internal/browser/moli_launcher.go` | Moli host launch and readiness. |
| `internal/browser/moli_connection.go` | Moli CDP page, policy, capture, profile operations. |
| `internal/browser/moli_worker.go` | Moli stateless worker and adapter factory. |
| `internal/browser/moli_launcher_test.go` | args, missing binary, PID, stale state. |
| `internal/browser/moli_connection_test.go` | contract tests with fake CDP server. |
| `internal/browser/obscura_launcher.go` | Obscura host launch, token, ready file. |
| `internal/browser/obscura_connection.go` | Obscura stateless connection and capture. |
| `internal/browser/obscura_worker.go` | Obscura stateless worker and adapter factory. |
| `internal/browser/obscura_launcher_test.go` | args, ready file, token, missing binary. |
| `internal/browser/obscura_connection_test.go` | stateless contract and unsupported capability tests. |
| `internal/browser/chrome_engine.go` | Chrome descriptor wrapping existing Rod code. |
| `scripts/browser-bench/main.go` | repeatable benchmark driver and report. |
| `docker/moli.Containerfile` | Moli engine image. |
| `docker/obscura.Containerfile` | Obscura render and stealth image. |
| `docker/moli-entrypoint.sh` | Moli container entrypoint. |
| `docker/obscura-entrypoint.sh` | Obscura container entrypoint and CDP exposure. |
| `docs/adr/0018-multi-engine-browser.md` | durable engine, profile, error, and image decisions. |

### Modified files

| File | Change |
| --- | --- |
| `internal/browser/types.go` | Add `Engine` to keys, status, requests; add `BrowserPID`. |
| `internal/browser/profile_paths.go` | Engine dimension, legacy Chrome migration. |
| `internal/browser/persistent_service.go` | Engine in state, capability checks, adapter selection. |
| `internal/browser/persistent_operations.go` | Engine-aware start, stop, status, connect, pages. |
| `internal/browser/persistent_pages.go` | Capability check for download and page operations. |
| `internal/browser/persistent_current_capture.go` | Current page capture capability checks. |
| `internal/browser/persistent_lifecycle_store.go` | Engine validation and JSON version handling. |
| `internal/browser/surface.go` | Capability helper errors with engine details. |
| `internal/browser/manager.go` | Services keyed by scope, profile, engine. |
| `internal/browser/manager_reaper.go` | Engine label and state discovery. |
| `internal/browser/pool.go` | Pool registry by engine and stateless capability check. |
| `internal/browser/container_pool.go` | Narrow stateless connection and engine plan. |
| `internal/browser/container_launcher.go` | Engine-aware container specs, labels, commands. |
| `internal/browser/container_egress.go` | Proxy target and relay unchanged, engine labels. |
| `internal/browser/defaults.go` | Default image per engine. |
| `internal/browser/rod_launcher.go` | Chrome-only naming and compatibility alias. |
| `internal/browser/persistent_rod.go` | Chrome adapter implementation, later migration. |
| `internal/browser/rod_*.go` | Move to Chrome adapter or shared CDP client, then delete Rod files. |
| `internal/config/file.go` | `browser.engine` field and presence. |
| `internal/config/file_parse.go` | Parse and validate engine field. |
| `internal/config/security.go` | Allowed engine set. |
| `internal/config/merge.go` | Engine merge precedence. |
| `internal/config/env.go` | `SKIXX_BROWSER_BIN` and legacy `ROD_BROWSER_BIN` alias. |
| `internal/supervisor/protocol.go` | Engine fields in spec, client, run options. |
| `internal/supervisor/browser_protocol.go` | Engine fields in browser params and error codes. |
| `internal/supervisor/browser_request.go` | Engine resolution, pools, manager options. |
| `internal/supervisor/browser_persistent_handlers.go` | Pass engine through requests. |
| `internal/supervisor/browser_pool_handlers.go` | Select stateless pool by engine. |
| `internal/supervisor/browser_client.go` | Pass engine on browser calls. |
| `internal/supervisor/daemon.go` | Engine options and per-engine pools. |
| `internal/supervisor/server.go` | Engine default, registry, pool map. |
| `internal/supervisor/client.go` | Propagate engine config and overrides. |
| `internal/cli/root.go` | Runtime engine default and config application. |
| `internal/cli/dependencies.go` | Engine-aware browser dependencies. |
| `internal/cli/browser_commands.go` | Add `--engine` flag and engine command group. |
| `internal/cli/browser_flags.go` | Engine flag validation and schema name. |
| `internal/cli/browser_session_commands.go` | Engine on start, stop, status, connect. |
| `internal/cli/browser_page_commands.go` | Engine on page commands. |
| `internal/cli/browser_capture_commands.go` | Engine on capture commands, download hint. |
| `internal/cli/browser_inspect_commands.go` | Engine on inspect commands. |
| `internal/cli/browser_interact_commands.go` | Engine on interact commands. |
| `internal/cli/browser_maintenance_commands.go` | Engine filter and report labels. |
| `internal/cli/daemon.go` | Daemon config engine field. |
| `internal/cli/daemon_process.go` | Spawn spec engine field. |
| `internal/cli/config_help.go` | Display engine config key. |
| `internal/cli/error_catalog.go` | New public error codes. |
| `internal/cli/exit.go` | Error classification for new codes. |
| `internal/cli/command_errors.go` | Hints for engine errors. |
| `internal/cli/schema_guidance_*.go` | Engine guidance and limitations. |
| `internal/cli/catalog.go` | Schema for `browser engines`, `--engine`, engine fields. |
| `internal/tools/types.go` | Browser tool name and engine input. |
| `internal/tools/browser.go` | Engine-aware binary resolution. |
| `internal/tools/doctor.go` | Engine probe option. |
| `internal/tools/install_hints.go` | Per-engine install hints. |
| `docker/browser.Containerfile` | Chrome image compatibility name. |
| `docker/browser-entrypoint.sh` | Chrome entrypoint compatibility. |
| `docker/THIRD_PARTY_NOTICES.md` | Engine notices and licenses. |
| `NOTICE` | Add engine attribution when release includes engines. |
| `docs/browser.md` | Engine selection, capabilities, profiles, errors, images. |
| `docs/architecture/README.md` | Engine registry and adapter boundary. |
| `docs/spec.md` | Browser engine requirements and constraints. |
| `docs/risks.md` | Engine-specific risks and limitations. |
| `docs/rollback.md` | Profile layout and state rollback notes. |
| `README.md` | Browser requirements and engine default. |
| `CHANGELOG.md` | User-visible engine selection change. |
| `go.mod` and `go.sum` | Add `coder/websocket`; later remove Rod, gson, leakless. |

### Deleted files after Chrome migration

- `internal/browser/blocked_destination.go` if replaced by shared CDP helper.
- `internal/browser/rod_accessibility.go`
- `internal/browser/rod_current_capture.go`
- `internal/browser/rod_download.go`
- `internal/browser/rod_interaction.go`
- `internal/browser/rod_launcher.go`
- `internal/browser/rod_node.go`
- `internal/browser/rod_pdf.go`
- `internal/browser/rod_page_lifecycle.go`
- `internal/browser/rod_request_policy.go`
- `internal/browser/rod_response_metadata.go`
- `internal/browser/rod_surface.go`
- `internal/browser/rod_worker.go`
- `internal/browser/persistent_rod.go`
- `docs/proto_browser_plan.md` at merge.

## 9. Planned call stacks

### `skixx browser engines`

```text
main
  cli.NewRootCommand
    addBrowserCommand
      newBrowserEnginesCommand
        browser.Dependencies.EngineCatalog
          browser.NewEngineRegistry
            Registry.List
              descriptors for moli, obscura, chrome
                capabilities, limitations, default
              tools.ResolveBrowser(engine)
                host binary path and version
        renderResult
```

### `skixx browser capture screenshot URL --engine moli`

```text
main
  cli.NewRootCommand
    addFetch... / addBrowserCommand
      runBrowserCommand
        validateBrowserEngine
        loadConfigBeforeExecution
          config.LoadFile
            browser.engine
          merge flags over config
        resolveBrowserCapture
          supervisor.Client.Screenshot(engine=moli)
            daemon call browser.screenshot
              Server.dispatch
                handleBrowserScreenshot
                  requireCapability(CapabilityScreenshot)
                  poolFor(EngineMoli)
                    MoliFactory.NewStatelessConnection
                      ContainerLauncher or MoliLauncher
                        MoliConnection.OpenStatelessPage / CaptureScreenshot
                          cdp.Client.Call
                  rejectOversizedCapture
                  writeBrowserCaptureFile
        renderResult
```

### `skixx web fetch URL --render --engine moli`

```text
main
  cli.NewRootCommand
    addFetchCommand
      runFetch
        loadConfigBeforeExecution
        raw flag false, render true
        supervisor.Client.FetchRenderedPage(engine=moli)
          daemon call browser.fetch-rendered
            Server.dispatch
              handleFetchRendered
                poolFor(EngineMoli)
                  Pool.FetchRenderedPage
                    Worker.OpenPage
                      MoliWorker.OpenPage
                        MoliConnection.OpenStatelessPage
                          cdp.Client.Call Page.navigate
                  rejectOversizedCapture
        renderResult
```

### `skixx browser session start --engine moli`

```text
main
  cli.NewRootCommand
    browser session start
      runBrowserCommand
        parse engine, profile, scope, show
        supervisor.Client.Start(engine=moli)
          daemon call browser.start
            handleBrowserStart
              requireCapability(CapabilityPersistentSessions)
              requireCapability(CapabilityPersistentPages)
              useBrowserProfile
                ProfileManager.ServiceForProfile(scope, profile, engine=moli)
                  NewPersistentService
                    MoliFactory.NewPersistentLauncher
                    MoliFactory.NewPersistentConnector
                PersistentService.Start
                  loadState(engine=moli)
                  MigrateLegacyProfile
                  launch or reuse
                  saveState(engine=moli)
```

### `skixx browser capture download selector --engine obscura`

```text
main
  cli.NewRootCommand
    browser capture download
      runBrowserCommand
        validateBrowserEngine
        resolveBrowserCapture
          supervisor.Client.Download(engine=obscura)
            daemon call browser.download
              handleBrowserDownload
                Registry.Require(EngineObscura, CapabilityDownload)
                  ErrCapabilityUnsupported
                CallError code=browser_capability_unsupported
          cli.commandErrorWithHint
        renderResult error
```

### `skixx browser session connect host:port --engine obscura`

```text
main
  cli.NewRootCommand
    browser session connect
      runBrowserCommand
        supervisor.Client.Connect(engine=obscura)
          daemon call browser.connect
            handleBrowserConnect
              Registry.Require(EngineObscura, CapabilityPersistentSessions)
                ErrCapabilityUnsupported
              CallError code=browser_capability_unsupported
```

### Daemon startup and engine propagation

```text
cli.NewRootCommand
  loadConfigBeforeExecution
    config.LoadFile + CLI flags
      RuntimeConfig.BrowserEngine
        supervisor.DaemonSpec.BrowserEngine
          daemon process process args / env spec
            supervisor.Run
              startDaemon
                browser.NewEngineRegistry
                ServerOptions.BrowserEngine
                ServerOptions.Pools
                ServerOptions.Managers
```

## 10. Design diff preview

Diff intent for config and status fields:

```diff
 type BrowserConfig struct {
     Bin             string        `json:"bin"`
+    Engine          string        `json:"engine,omitempty"`
     Backend         string        `json:"backend,omitempty"`
     Isolation       string        `json:"isolation,omitempty"`
     Mode            string        `json:"mode,omitempty"`
     Image           string        `json:"image,omitempty"`
     SeccompProfile  string        `json:"seccomp_profile,omitempty"`
     Network         NetworkConfig `json:"network"`
 }
```

```diff
 type BrowserStatus struct {
     Status       string    `json:"status"`
+    Engine       Engine    `json:"engine"`
     Scope        string    `json:"scope"`
     Profile      string    `json:"profile,omitempty"`
     Isolation    Isolation `json:"isolation,omitempty"`
     ContainerID  string    `json:"container_id,omitempty"`
     DebugURL     string    `json:"debug_url,omitempty"`
-    ChromePID    int       `json:"chrome_pid,omitempty"`
+    BrowserPID   int       `json:"browser_pid,omitempty"`
     Owned        bool      `json:"owned"`
     DataDir      string    `json:"data_dir,omitempty"`
     ActivePageID string    `json:"active_page_id,omitempty"`
 }
```

Diff intent for profile paths:

```diff
 type InstanceKey struct {
     Scope   string
     Profile string
+    Engine  Engine
 }

-func ProfileStateDirs(base StateDirs, profile string) StateDirs {
+func ProfileStateDirs(base StateDirs, profile string, engine Engine) (StateDirs, error) {
     hash := ProfileHash(profile)
     return StateDirs{
-        Local:  filepath.Join(base.Local, profileRootName, hash),
-        Global: filepath.Join(base.Global, profileRootName, hash),
-    }
+        Local:  filepath.Join(base.Local, profileRootName, hash, string(engine)),
+        Global: filepath.Join(base.Global, profileRootName, hash, string(engine)),
+    }, nil
 }
```

Diff intent for registry checks:

```diff
 type PersistentServiceOptions struct {
+    Engine  Engine
     StateDirs StateDirs
     Launcher PersistentLauncher
     Connector PersistentConnector
     Stateless StatelessBrowserService
 }
```

```diff
 func (service *PersistentService) Download(ctx context.Context, request DownloadRequest) (CapturedDownload, error) {
+    if err := service.registry.Require(service.engine, CapabilityDownload); err != nil {
+        return CapturedDownload{}, err
+    }
     if err := service.allow(ctx, ActionDownload, request.Host); err != nil {
         return CapturedDownload{}, err
     }
```

Diff intent for supervisor requests:

```diff
 type BrowserScreenshotParams struct {
     URL         string            `json:"url,omitempty"`
+    Engine      string            `json:"engine,omitempty"`
     Path        string            `json:"path"`
     FullPage    bool              `json:"full_page,omitempty"`
     Scale       float64           `json:"scale,omitempty"`
 }
```

Diff intent for CLI errors:

```diff
     CodeBrowserIsolationUnavailable = "browser_isolation_unavailable"
+    CodeBrowserEngineUnknown         = "browser_engine_unknown"
+    CodeBrowserEngineNotInstalled    = "browser_engine_not_installed"
+    CodeBrowserEngineUnavailable     = "browser_engine_unavailable"
+    CodeBrowserCapabilityUnsupported = "browser_capability_unsupported"
+    CodeBrowserEngineProfileMismatch = "browser_engine_profile_mismatch"
```

## 11. Roadmap

Slice protocol for every implementation phase:

- Start from a clean tree.
- Start the TDD gate before editing tests.
- Red: edit only test files. Prove the focused failure.
- Green: edit only production files. Run the focused command and `make quick`.
- Refactor: production files only. Keep behavior.
- Review: run the review gate and hand the diff to a fresh review session.
- Commit one atomic commit.
- Run `make check` and `make docs-check` at the end of the phase.
- Run `make ci` when browser paths or images change.
- Never weaken a check, test, or policy to pass.

### Phase 0: baseline and decision record

Baseline on `feat/browsers` at `1b2139f`, 2026-12-24:

| Command | Exit | Result |
| --- | --- | --- |
| `make quick` | 0 | Format, lint, test, build passed; 2.24s. |
| `make check` | 0 | Full checks passed; coverage 90.32 percent; `No vulnerabilities found.` |
| `make ci` | 2 | `check` passed; `test-browser` failed in sandbox because six process-table tests cannot exec `/bin/ps`: `fork/exec /bin/ps: operation not permitted`. Retest outside sandbox before merge. |

- [x] Confirm branch `feat/browsers` and clean tree.
- [x] Run `make quick` and record output.
- [x] Run `make check` and record output.
- [x] Run `make ci` and record output.
- [x] Write `docs/adr/0018-multi-engine-browser.md` with engine set, default Moli, selection, capability matrix, profiles, download split, CDP client, images, error codes, and compatibility names (`browser_pid`, `SKIXX_BROWSER_BIN`, legacy `ROD_BROWSER_BIN`).
- [x] Update `docs/adr/README.md` index with ADR 0018.
- [x] Confirm no new public code or docs mention Lightpanda outside ADR 0017 and its index row; working plan is temporary.
- [x] Run `make docs-check`.
- [x] Commit ADR and baseline note as `docs: record browser engine plan`.
- [x] Do not change runtime behavior in this phase.

### Phase 1: engine model, registry, and errors

- [x] Start gate with `go test ./internal/browser ./internal/cli`.
- [x] Red test: `Engine` values and `DefaultEngine` equal `moli`.
- [x] Red test: unknown engine returns `ErrEngineUnknown`.
- [x] Red test: capability matrix matches section 4.
- [x] Red test: `Require` returns `ErrCapabilityUnsupported` with engine and capability.
- [x] Red test: error catalog exposes new codes and exit mapping.
- [x] Add `internal/browser/engine.go` with engine values, capability constants, descriptor, and sentinel errors.
- [x] Add `internal/browser/engine_registry.go` with `NewEngineRegistry`, `Default`, `Descriptor`, `List`, `Require`.
- [x] Add `CapabilityUnsupportedError` with `Engine` and `Capability` fields.
- [x] Add `browser_engine_unknown`, `browser_engine_not_installed`, `browser_engine_unavailable`, `browser_capability_unsupported`, `browser_engine_profile_mismatch` to `internal/cli/error_catalog.go`.
- [x] Add exit mapping in `internal/cli/exit.go`.
- [x] Add hints in `internal/cli/command_errors.go`.
- [x] Add schema guidance entries for engine errors.
- [x] Add tests for error catalog and schema golden output.
- [x] Run `go test ./internal/browser ./internal/cli`.
- [x] Run `make quick`.
- [ ] Commit as `feat: add browser engine capability model`.

### Phase 2: config and daemon engine plumbing

- [x] Red test: `config.LoadFile` accepts `browser.engine` and rejects unknown values.
- [x] Red test: config presence records `BrowserEngine`.
- [x] Red test: config merge keeps CLI override over file value.
- [x] Red test: daemon spec, client options, run options, server options carry engine.
- [x] Red test: host binary resolution prefers `browser.bin`, `SKIXX_BROWSER_BIN`, then legacy `ROD_BROWSER_BIN` for Chrome.
- [x] Red test: Moli and Obscura ignore `ROD_BROWSER_BIN`.
- [x] Red test: daemon spawn carries engine through `SKIXX_DAEMON_SPEC`.
- [x] Add `Engine` to `config.BrowserConfig`, `FileConfigPresence`, `merge`, `RuntimeConfig`.
- [x] Add `browser.engine` parsing and allowed set in `internal/config`.
- [x] Add `BrowserEngine` to `supervisor.DaemonSpec`, `ClientOptions`, `RunOptions`, `ServerOptions`.
- [x] Add `--engine` parsing validation at CLI boundary.
- [x] Add `browser.engine` to `config_help.go`.
- [x] Update config characterization and daemon config tests.
- [x] Run `go test ./internal/config ./internal/supervisor ./internal/cli`.
- [x] Run `make quick`.
- [ ] Commit as `feat: add browser engine configuration`.

### Phase 3: profile namespace and state migration

- [x] Red test: `ProfileStateDirs` returns `profiles/<hash>/<engine>`.
- [x] Red test: unknown engine in profile path returns `ErrEngineUnknown`.
- [x] Red test: legacy `profiles/<hash>/state.json` and `chrome-data` migrate to `chrome/`.
- [x] Red test: migration is idempotent and keeps legacy files.
- [x] Red test: Moli and Obscura never receive Chrome profile files.
- [x] Red test: `state.json` writes `engine` and `browser_pid`.
- [x] Red test: legacy `chrome_pid` state reads as `browser_pid`.
- [x] Red test: state engine mismatch returns `browser_engine_profile_mismatch`.
- [x] Add `Engine` to `InstanceKey`, `ProfileStateDirs`, `persistentBrowserState`, `BrowserStatus`.
- [x] Rename `ChromePID` JSON to `browser_pid`; keep legacy state reader for `chrome_pid`.
- [x] Add engine segment to state dirs and profile data paths.
- [x] Extend `MigrateLegacyProfile` for Chrome namespace only.
- [x] Update `Manager` service key, `ServiceForProfile`, and `ActiveBrowsers`.
- [x] Update reaper labels and state discovery with engine.
- [x] Update maintenance report reasons and tests.
- [x] Update all path assertions in browser tests.
- [x] Run `go test ./internal/browser ./internal/supervisor`.
- [x] Run `make quick`.
- [ ] Commit as `feat: namespace browser profiles by engine`.

### Phase 4: narrow interfaces and Chrome adapter

- [x] Red test: connection capability helpers return engine-aware errors.
- [x] Red test: stateless pool accepts only stateless connection capabilities.
- [x] Red test: persistent service rejects missing connection capability.
- [x] Red test: `Chrome` descriptor reports current capabilities and headful.
- [x] Split `BrowserConnection` into lifecycle and optional capability interfaces.
- [x] Update `surface.go` helpers for Worker and Connection.
- [x] Add `EngineFactory` registry wiring and `Chrome` adapter factory.
- [x] Wrap existing Rod launcher, connector, worker, and connection behind `Chrome` engine.
- [x] Update `Pool` and `ContainerPool` to use narrow stateless connection.
- [x] Keep default engine on Chrome until Moli slice 5.7 flips it.
- [x] Update fake connections in tests to implement only needed capabilities.
- [x] Run `go test ./internal/browser`.
- [x] Run `make quick`.
- [ ] Commit as `refactor: compose browser capabilities by engine`.

### Phase 5: shared CDP client

- [x] Promote `github.com/coder/websocket` to a direct module dependency.
- [x] Red test: fake CDP server answers request by id and session id.
- [x] Red test: concurrent calls do not share pending ids.
- [x] Red test: context cancellation removes pending call and returns error.
- [x] Red test: protocol error preserves code and message.
- [x] Red test: oversized message closes connection.
- [x] Red test: custom header sends Obscura bearer token.
- [x] Red test: `Close` cancels pending calls and joins goroutines.
- [x] Red test: event channel delivers bounded events in order.
- [x] Add `internal/browser/cdp` package with `Dial`, `Call`, `Events`, `Close`.
- [x] Add JSON-RPC error type and message bounds.
- [x] Add fake CDP server test helper.
- [x] Run `go test ./internal/browser/cdp`.
- [x] Run `go test -race ./internal/browser/cdp`.
- [x] Run `make quick`.
- [ ] Commit as `feat: add shared CDP client`.

### Phase 6: Moli adapter and default flip

- [x] Red test: Moli descriptor capabilities and limitations match matrix.
- [x] Red test: host launcher uses `serve`, `--host 127.0.0.1`, `--port`, `--lazy`, `--resource`, `--profile-dir`.
- [x] Red test: missing `moli` binary returns `browser_engine_not_installed`.
- [x] Red test: failed Moli startup returns `browser_engine_unavailable`.
- [x] Red test: Moli connection maps CDP target and session to page operations.
- [x] Red test: Moli stateless load returns URL, HTML, status, timings.
- [x] Red test: Moli screenshot, PDF, metadata, download, and current capture work.
- [x] Red test: Moli interaction, wait, accessibility, and challenge detection work.
- [x] Red test: Moli request policy blocks readonly methods and WebSocket.
- [x] Red test: Moli reconnect restores page context and lifecycle state.
- [x] Red test: container launcher passes proxy flags and mounts profile and downloads.
- [x] Add `internal/browser/moli_launcher.go`.
- [x] Add `internal/browser/moli_connection.go` using shared CDP client.
- [x] Add `internal/browser/moli_worker.go` and adapter factory.
- [x] Add Moli-specific request policy configuration and error mapping.
- [x] Add Moli container spec and `docker/moli.Containerfile`.
- [x] Add `docker/moli-entrypoint.sh`.
- [x] Add Moli container integration test with fake runtime and optional real Moli.
- [x] Flip `DefaultEngine` and default runtime engine to Moli.
- [x] Update config tests, CLI schema, help, and JSON goldens for default Moli.
- [x] Verify `--engine chrome` still passes existing Chrome paths.
- [x] Run `go test ./internal/browser ./internal/supervisor ./internal/cli`.
- [x] Run `make quick`.
- [ ] Run `make ci`.
- [ ] Commit as `feat: add Moli browser engine`.

### Phase 7: Obscura adapter and capability limits

- [x] Red test: Obscura descriptor reports stateless capabilities and no persistent or download.
- [x] Red test: host launcher uses `serve --stealth`, `--storage-dir`, `--ready-file`, loopback host.
- [x] Red test: launcher waits for ready file and verifies PID.
- [x] Red test: container launcher uses token, internal bind, proxy, storage mount, and no host exposure.
- [x] Red test: stateless page load, screenshot, and PDF work through fake CDP.
- [x] Red test: response metadata returns capability error.
- [x] Red test: persistent session, page, interaction, accessibility, download, current capture, and `--show` return capability errors.
- [x] Red test: private network policy rejects loopback unless explicit test policy.
- [x] Red test: Obscura output does not expose CDP token in status or errors.
- [x] Add `internal/browser/obscura_launcher.go`.
- [x] Add `internal/browser/obscura_connection.go`.
- [x] Add `internal/browser/obscura_worker.go` and adapter factory.
- [x] Add Obscura stateless policy adapter.
- [x] Add Obscura container spec and `docker/obscura.Containerfile`.
- [x] Add `docker/obscura-entrypoint.sh`.
- [x] Add container integration test with fake runtime and optional real Obscura.
- [x] Update `browser.md` with Obscura limits and `web fetch --raw` hint.
- [x] Run `go test ./internal/browser ./internal/supervisor ./internal/cli`.
- [x] Run `make quick`.
- [x] Run `make ci`.
- [ ] Commit as `feat: add Obscura browser engine`.


### Phase 8: `browser engines`, tools check, and CLI surfaces

- [x] Red test: `browser engines` returns Moli, Obscura, Chrome, default Moli, capabilities, limitations.
- [x] Red test: `browser engines` output has no secrets and no host paths beyond resolved binary.
- [x] Red test: `--engine` works on every browser command and `web fetch --render`.
- [x] Red test: invalid `--engine` returns `browser_engine_unknown` before daemon call.
- [x] Red test: `--engine` overrides config for one invocation only.
- [x] Red test: `tools check` probes configured engine binary and reports engine-specific install hints.
- [x] Red test: `web fetch --raw` continues to download direct URLs without browser engine.
- [x] Red test: `browser capture download` Obscura error includes hint to `web fetch --raw`.
- [x] Add `BrowserEngineService` to `internal/cli/dependencies.go`.
- [x] Add `internal/cli/browser_engines_commands.go`.
- [x] Add `--engine` persistent flag on browser group and `web fetch --render`.
- [x] Add engine fields to daemon request params and client calls.
- [x] Add `Engine` support to doctor options and `ToolBrowser` with legacy input alias.
- [x] Update catalog, help, schema, and goldens for all new flags and commands.
- [x] Update `internal/cli/schema_guidance_browser_*.go`.
- [x] Update `internal/cli/catalog.go` and contract tests.
- [x] Run `go test ./internal/cli ./internal/tools ./internal/supervisor`.
- [x] Run `make quick`.
- [x] Run `make docs-check`.
- [ ] Commit as `feat: expose browser engine selection`.

### Phase 9: container images, security, and defaults

- [x] Add `docker/moli.Containerfile` pinned to a Moli release with checksum.
- [x] Add `docker/obscura.Containerfile` with render and stealth features pinned to a release with checksum.
- [x] Keep `docker/browser.Containerfile` as Chrome compatibility image.
- [x] Add engine labels to container specs and reaper tests.
- [x] Verify common container invariants for each engine: read-only root, user 1000, cap drop, seccomp, pids, tmpfs, internal network, loopback publish.
- [x] Verify egress proxy flags per engine: Chrome, Moli, Obscura.
- [x] Verify seccomp profile allows each engine process and V8 threads on Linux.
- [x] Verify Moli fonts and profile lock inside read-only root with tmpfs and bind mount.
- [x] Verify Obscura storage permissions and token handling inside container.
- [x] Update image defaults and tests for `browser-moli`, `browser-obscura`, `browser-chrome`.
- [x] Update `docker/THIRD_PARTY_NOTICES.md` and `NOTICE`.
- [x] Run `make ci`.
- [ ] Run container integration tests for Linux.
- [ ] Commit as `build: add browser engine images`.

### Phase 10: remove Rod and finish docs

- [x] Red test: Chrome adapter uses shared CDP client without Rod imports.
- [x] Red test: all engine operations pass contract tests through shared client.
- [x] Migrate Chrome launcher, worker, connection, policy, download, accessibility, metadata, PDF, screenshot, and interaction to shared CDP client.
- [x] Replace Rod-specific tests with shared CDP fake and engine integration tests.
- [x] Remove Rod, gson, and leakless from `go.mod` and `go.sum`.
- [x] Delete Rod-only production files and obsolete test helpers.
- [x] Update `internal/cli/browser_integration_env_test.go` and process tests for shared client.
- [x] Update `docs/browser.md` for engine default, profiles, download split, errors, and limitations.
- [x] Update `docs/architecture/README.md` diagram and runtime boundaries.
- [x] Update `docs/spec.md`, `docs/risks.md`, `docs/rollback.md`, `README.md`, `CHANGELOG.md`.
- [x] Run `make docs-check`.
- [x] Run `make check`.
- [x] Run `make ci`.
- [ ] Commit as `refactor: remove Rod browser transport`.
### Phase 10 follow-up: daemon orphan guard

- [x] Red test: daemon hard kill kills persistent host browser process group.
- [x] Red test: daemon hard kill kills stateless pool host browser process group.
- [x] Red test: process guard tracks and untracks process groups and containers.
- [x] Add `internal/processguard` client, guard loop, OS-specific process termination, and container stop/remove cleanup.
- [x] Wire guard through daemon, pools, persistent services, managers, and container launchers.
- [x] Add hidden `daemon guard` CLI invocation bypassing Cobra configuration.
- [x] Update browser, risks, architecture, ADR 0018, and changelog docs.
- [x] Run `make check`.
- [x] Run `make ci`.
- [ ] Commit as `feat: add daemon browser process guard`.

### Phase 11: benchmark and verification

- [x] Write `scripts/browser-bench/main.go` with deterministic local fixture server.
- [x] Add fixture pages: static HTML, JS SPA, CSS layout, form, iframe, slow response, 404, redirect, cookie page, accessibility page, screenshot page, PDF page.
- [x] Benchmark commands: `web fetch`, `web fetch --render`, `browser page open`, screenshot, PDF, metadata, accessibility, interaction, download where supported.
- [x] Record cold start, warm start, p50, p95, peak RSS/PSS, CPU, image size, binary size, profile size, success rate, error code, and artifact hash.
- [x] Run each engine with pinned versions, same machine, host isolation, at least ten repetitions. Pinned binaries: Moli 1.1.35, Obscura 0.2.9, Chrome 159.0.8154.113. Image sizes recorded as null because no compatible amd64 container runtime was available in the sandbox; see ADR 0018 appendix.
- [x] Record baseline and after numbers in plan or ADR appendix (`docs/adr/0018-multi-engine-browser.md`, raw report `docs/benchmarks/browser-engines.json`).
- [x] Check result: no critical capability failure, no regression in policy tests, no memory leak over repeated page opens. Direct HTTP `web fetch` and metadata record the expected `egress_blocked` policy result on the loopback fixture; Moli page-open RSS delta 2.8 MiB, Chrome summed RSS fluctuates with renderer lifecycle.
- [x] Check result: Moli startup and memory below Chrome baseline (cold 165.1 ms vs 416.9 ms; peak RSS 124-174 MiB vs 2,045-2,492 MiB).
- [x] Check result: Obscura only serves supported stateless operations and returns capability errors elsewhere.
- [x] Update ADR 0018 with measured results and notes.
- [x] Run `make check`.
- [x] Run `make ci`.
- [x] Run `make cover` and confirm changed packages above 90 percent or waiver rationale.
- [x] Run `go test -race ./...`.
- [ ] Commit benchmark harness and report as `test: add browser engine benchmark`.

### Phase 12: automated browser engine release watch

- [ ] Red test: release watch resolves the latest stable Moli and Obscura releases from the GitHub API.
- [ ] Red test: checksum computation downloads the pinned x86_64 Linux archive and matches the SHA-256 of its bytes.
- [ ] Red test: Obscura checksum cross-checks the published `SHA256SUMS` entry and rejects a mismatch.
- [ ] Red test: Moli checksum works without an upstream checksum file and rejects empty or malformed downloads.
- [ ] Red test: update rewrites only `ARG MOLI_VERSION`, `ARG MOLI_SHA256`, `ARG OBSCURA_VERSION`, and `ARG OBSCURA_SHA256` defaults, plus version and checksum references in `docker/THIRD_PARTY_NOTICES.md`.
- [ ] Red test: no-op run leaves Containerfiles and notices unchanged when versions and checksums already match.
- [ ] Red test: dry-run prints the planned version and checksum changes without writing files.
- [ ] Red test: invalid release tags, unsupported assets, oversized downloads, and checksum mismatches fail without partial writes.
- [ ] Add `scripts/refresh-browser-images/main.go` with fixed GitHub release endpoints, bounded downloads, tag validation, checksum calculation, and atomic file updates.
- [ ] Make `internal/browser/container_images_contract_test.go` validate pinned version and checksum consistency from Containerfiles and notices instead of hardcoded release literals.
- [ ] Add `.github/workflows/browser-engine-releases.yml` with weekly schedule and `workflow_dispatch`, job-level `contents: write` and `pull-requests: write`, and no persisted checkout credentials.
- [ ] Trigger the workflow on a PR branch only when Containerfile defaults change; use branch `chore/browser-engine-images` and commit message `build: bump browser engine images`.
- [ ] Open or update one pull request per bump with computed version, checksum, and release notes link; do not expose tokens in logs, labels, branch names, or commit messages.
- [ ] Run `make docs-check` in the watch job after updates and record the limitation that PRs opened with `GITHUB_TOKEN` need maintainer CI re-run or a GitHub App token.
- [ ] Update `docs/browser.md` with the update cadence, manual command, and dry-run usage.
- [ ] Update `CHANGELOG.md` with the automated engine image update workflow.
- [ ] Run `go test ./scripts/refresh-browser-images ./internal/browser`.
- [ ] Run `make quick`.
- [ ] Run `make check`.
- [ ] Run `make ci`.
- [ ] Commit as `ci: add browser engine release watch`.

### Phase 13: merge gate checklist

- [ ] `git status` shows only intended files.
- [ ] No Lightpanda reference outside ADR 0017.
- [ ] No SQLite dependency in `go.mod` or `go.sum`.
- [ ] No Rod, gson, or leakless dependency.
- [ ] No `chrome_pid` in new JSON output; legacy read path covered.
- [ ] No `chrome-data` path outside migration and Chrome engine tests.
- [ ] `browser engines` shows Moli default, Obscura stateless limits, Chrome compatibility.
- [ ] `browser.engine` defaults to `moli`.
- [ ] `--engine` overrides config on every browser command.
- [ ] `browser capture download` returns capability error on Obscura with hint.
- [ ] `web fetch --raw` downloads direct URLs without browser engine.
- [ ] Profiles for Moli, Obscura, and Chrome are isolated.
- [ ] Legacy Chrome profile migration is idempotent.
- [ ] Evidence for `make quick`, `make check`, `make ci`, `make docs-check`, `make cover`, and benchmark recorded.
- [ ] Fresh review session accepts diff, contract, and security.
- [ ] Delete `docs/proto_browser_plan.md` before merge.
- [ ] Commit deletion as `docs: remove browser prototype plan`.
