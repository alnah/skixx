# Skixx

[![CI](https://github.com/alnah/skixx/actions/workflows/ci.yml/badge.svg)](https://github.com/alnah/skixx/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/alnah/skixx)](https://github.com/alnah/skixx/releases)
[![Codecov](https://codecov.io/gh/alnah/skixx/graph/badge.svg)](https://codecov.io/gh/alnah/skixx)
[![Go Reference](https://pkg.go.dev/badge/github.com/alnah/skixx.svg)](https://pkg.go.dev/github.com/alnah/skixx)

> Skixx is a command-line tool for content acquisition. It finds, fetches,
> extracts, transcribes, and normalizes web and media content as JSON.

Skixx makes provider API calls, captures pages in a browser, and runs local
tools from one CLI.
It returns JSON by default, so coding agents and scripts can read the output.
Skixx keeps no provider response cache and no database, to respect content
creators and providers. Use it in local scripts and trusted job runners;
downstream tools consume the JSON output.

**Who it is for:** developers, maintainers, and coding agents.

**Start here:** [Quick start](#quick-start) for a first run,
[Commands](#commands) for the command list, [Output](#output) for the JSON
contract, and [Documentation](#documentation) for deep notes.

## Status

Skixx is v0 software. Commands and JSON structures may change before a stable
release.

Skixx is not affiliated with Brave, YouTube, Google, Podcast Index, AssemblyAI,
OpenAI, Chrome, Chromium, yt-dlp, FFmpeg, Poppler, OCRmyPDF, Tesseract, or any
content provider. Provider APIs, websites, and downloaded content keep their
own terms and rights.

## What it does

- Returns JSON by default.
- Searches web, image, and video results through Brave Search.
- Retrieves 1 to 20 URLs per call, extracts text with Trafilatura or visible
  HTML, and lists page links.
- Searches YouTube, gets metadata, downloads subtitles, and extracts audio
  through `yt-dlp`.
- Searches Podcast Index, lists episodes with published transcripts, downloads
  episode audio, and reads episode transcripts.
- Extracts PDF text with optional OCR fallback.
- Transcribes local audio and podcast episodes through AssemblyAI or OpenAI,
  with optional diarization and speaker names.
- Starts and controls a persistent browser with Moli (default), Obscura, or
  Chrome, container-isolated by default.
- Captures browser screenshots, PDFs, downloads, response metadata,
  accessibility trees, and manual challenge state.
- Reports external tool availability and publishes a machine-readable command
  schema.

## Quick start

```sh
go install github.com/alnah/skixx/cmd/skixx@latest

skixx version
skixx schema --pretty
skixx tools check --pretty

skixx web fetch https://example.com --pretty
BRAVE_API_KEY=... skixx web search "open data portals" --limit 5 --pretty
```

Skixx extracts page text by default. `--text=false` skips extraction, and
`--raw` writes the exact response body of one URL.

## Install

### Go install

```sh
go install github.com/alnah/skixx/cmd/skixx@latest
```

### Release assets

Tagged releases publish archives and checksums on GitHub Releases:

```text
https://github.com/alnah/skixx/releases
```

### Text extraction

Trafilatura gives the best page text. Install Python 3 and the `trafilatura`
package; Skixx does not install Python automatically.

Unix:

```sh
python3 -m venv .venv
. .venv/bin/activate
python -m pip install --upgrade pip
python -m pip install trafilatura==2.4.0
export SKIXX_TRAFILATURA_PYTHON="$PWD/.venv/bin/python"
```

Windows PowerShell:

```powershell
py -3 -m venv .venv
.venv\Scripts\Activate.ps1
python -m pip install --upgrade pip
python -m pip install trafilatura==2.4.0
$env:SKIXX_TRAFILATURA_PYTHON = "$PWD\.venv\Scripts\python.exe"
```

Interpreter resolution order:

1. `SKIXX_TRAFILATURA_PYTHON`
2. Skixx virtual environment:
   - Unix: `$XDG_DATA_HOME/skixx/venv/bin/python`, otherwise
     `~/.local/share/skixx/venv/bin/python`
   - Windows: `%LOCALAPPDATA%\skixx\venv\Scripts\python.exe`
3. `python3` from `PATH`, then `python` from `PATH`

If Python or Trafilatura is unavailable, extraction falls back to visible HTML
text. `--extractor trafilatura` disables the fallback; `--extractor visible`
never starts Python.

### External tools

Some commands need local executables. Run `skixx tools check` to inspect what is
available, or `skixx tools check --tool ffmpeg --tool tesseract`.

| Tool | Used by |
| --- | --- |
| Python 3 + Trafilatura | `web fetch` text extraction |
| Moli, Obscura, or Chrome/Chromium | browser commands, browser-backed fetch |
| `yt-dlp` | YouTube metadata, subtitles, audio |
| `ffmpeg` | media conversion, mono downmix for transcription |
| `ffprobe` | media metadata probing |
| `pdftotext` | PDF text extraction |
| `ocrmypdf` | PDF OCR fallback |
| `tesseract` | OCR engine used by `ocrmypdf` |

A missing tool keeps the report on stdout and exits 0, with `ok: false`,
`missing_required`, and the `missing_required_tools` warning.

## Commands

| Group | Commands | Purpose |
| --- | --- | --- |
| web | `search`, `fetch` | Brave search, URL retrieval, raw downloads |
| images | `search` | Brave image search |
| videos | `search` | Brave video search |
| youtube | `search`, `metadata`, `subtitles`, `audio` | YouTube search and acquisition through `yt-dlp` |
| podcast | `search`, `episodes`, `audio`, `transcribe`, `transcript` | Podcast Index search and episode work |
| pdf | `extract-text` | Local PDF text, optional OCR, page ranges |
| audio | `transcribe` | Local audio through AssemblyAI or OpenAI |
| browser | `session`, `page`, `interact`, `capture`, `inspect`, `maintenance`, `engines` | Persistent browser control and engine capabilities |
| daemon | `status`, `stop` | Local daemon (background service) lifecycle |
| tools | `check` | External tool availability |
| schema, help, version | | Contract, human help, version |

`skixx schema` prints the command tree, flags, output schemas, artifact
destinations, examples, and exit codes without network access or credentials.
`skixx help <command>` prints the same catalog as text.

### Fetching

- `web fetch` accepts 1 to 20 URLs, fetches them sequentially in argument order,
  and returns one `content_pack`, a JSON result document. A failing URL adds
  `fetch_failed` and keeps its successful siblings; the command exits non-zero
  only when every URL fails.
- `--render` uses the browser and follows browser isolation. `--cache-dir DIR`
  reuses plain HTTP responses; caching is off by default, `--no-cache` disables
  it, and `--render` bypasses it.
- `--extractor auto|trafilatura|visible` selects text extraction. Skixx stops
  text at 64 KiB on a whole word by default; `--max-text-bytes N` changes the
  ceiling.
- `--raw` writes the exact response body of one URL to `--output-file`,
  `--output-dir`, or `--output -`.

## Output

Data commands print exactly one JSON document per run. Success goes to stdout;
in a non-interactive run, stderr stays empty.

```json
{
  "type": "content_pack",
  "items": [
    {
      "kind": "page",
      "url": "https://example.com",
      "title": "Example Domain",
      "text": "Example Domain...",
      "links": [],
      "warnings": []
    }
  ],
  "warnings": []
}
```

Failures print one JSON error document to stderr, with `code`, `message`,
`warnings`, and `hint` or `docs` when guidance exists. Stdout stays empty.

```json
{
  "type": "error",
  "error": {
    "code": "invalid_arguments",
    "message": "unknown flag: --json",
    "hint": "run \"skixx --help\" to review command usage",
    "docs": "skixx help"
  },
  "warnings": []
}
```

Content, browser, daemon, and tools results always carry a `warnings` array,
present even when empty. `version`, `schema`, and `--capabilities` carry none.

Page and PDF items with extracted text publish `metadata.text_bytes`,
`source_bytes`, `text_budget_bytes`, and, when cut, `text_truncated_at`.

### Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success. |
| 1 | Negative result: completed but no usable result. |
| 2 | Invalid arguments: unknown command, bad flag, bad input, unsupported option. |
| 3 | Local failure: missing file, permission denied, browser state, daemon, tool. |
| 4 | Remote failure: provider, network, or remote operation. |
| 5 | Policy refusal: approval required, browser policy, blocked egress. |

`skixx help` and `skixx schema` publish the same list.

### Limits

- `--limit N` bounds provider lists to 1-20, default 10.
- `--offset` paginates `web`, `images`, and `videos search` from 0 to 9.
  `youtube search` uses `--cursor`.
- `--timeout D` bounds the command; `--timeout 0` disables the deadline.
- `--max-bytes N`, `--retries N`, `--retry-base D`, and `--retry-max D` bound
  downloads and retries. Retryable failures are connection timeouts, resets,
  and HTTP 408, 409, 425, 429, 500, 502, 503, and 504.
- `web fetch --max-text-bytes N` must be greater than 0; `pdf extract-text`
  accepts 0 to disable the cap.
- `--pages 1-40` extracts an inclusive, one-based PDF page range.

Out-of-range values fail with `invalid_arguments` before any provider call.

### Warnings

Read `warnings` even when the exit code is 0. Match on the code, not the
description. Common codes:

| Code | Meaning |
| --- | --- |
| `no_results` | The result list is empty. |
| `low_relevance` | No returned item carries every query term. Brave groups only. |
| `fetch_failed` | At least one URL in a batch failed. |
| `truncated` | Skixx cut text at the configured budget. |
| `text_unsupported` | Text extraction targets a non-HTML file. |
| `tool_missing` | An external tool is missing; the command stays usable. |
| `missing_required_tools` | A tools check found missing required tools; exit stays 0. |

`skixx schema` publishes every warning code and error code with a description.
`--strict` is opt-in on `web`, `images`, and `videos search`; it keeps only
items carrying every query term.

### Artifacts

`--output PATH` writes the success JSON document to a file. `--output -` keeps
it on stdout.

An artifact is a file Skixx writes. Examples include screenshots, PDFs,
downloads, raw bodies, YouTube audio and subtitles, podcast episode audio, and
extracted PDF text. When a command writes an artifact, it prints a
`content_pack` manifest on stdout with absolute `path`, `bytes`, and
`content_type` per file. Skixx rejects `--output-file -` and `--output-dir -`.

Skixx writes YouTube audio and subtitles to the user cache directory
`skixx/artifacts` by default, such as `~/.cache/skixx/artifacts` on Linux,
`~/Library/Caches/skixx/artifacts` on macOS, and `%LocalAppData%\skixx\artifacts`
on Windows.

### Approval

`--yes` records explicit consent for one invocation. `--no-input` disables
prompts and never grants approval. Destructive commands and approval-capable
browser commands honor `--yes`; without it, a non-TTY run fails with
`approval_required`.

`browser.mode` accepts `readonly`, `interactive`, and `approval`. `readonly`
denies mutating actions, `interactive` allows local mutation, and `approval`
prompts for configured hosts and critical actions. A running daemon captures
`browser.mode` at startup; change the mode and run `skixx daemon stop --yes` to
reload it.

## Credentials

Skixx reads credentials from environment variables only. Do not put secrets in
the config file.

| Variable | Used by |
| --- | --- |
| `BRAVE_API_KEY` | `web`, `images`, `videos search` |
| `YOUTUBE_API_KEY` | `youtube search`, `youtube metadata` |
| `PODCASTINDEX_API_KEY` | `podcast search`, `podcast episodes` |
| `PODCASTINDEX_API_SECRET` | `podcast search`, `podcast episodes` |
| `ASSEMBLYAI_API_KEY` | `audio transcribe`, `podcast transcribe` (default) |
| `OPENAI_API_KEY` | `audio transcribe`, `podcast transcribe --provider openai` |

## Configuration

Skixx reads a JSON config only when you pass `--config PATH`. Unknown fields
fail.

```json
{
  "browser": {
    "isolation": "container",
    "engine": "moli",
    "image": "localhost/skixx/browser-moli:latest"
  },
  "limits": {
    "timeout": "30s",
    "limit": 10,
    "max_bytes": 26214400,
    "max_text_bytes": 200000,
    "retries": 2,
    "retry_base": "500ms",
    "retry_max": "5s"
  }
}
```

Precedence: flags, then the config file, then environment and defaults.

`limits.limit` accepts 1-20. `limits.timeout` must be non-negative; zero
disables the deadline. `limits.max_bytes`, `limits.retry_base`, and
`limits.retry_max` must be greater than 0, and `limits.retry_base` must not
exceed `limits.retry_max`. `limits.max_text_bytes` must be greater than 0 and
defaults to 65536 bytes (64 KiB). Run `skixx help config` for the full key list.

## Browser

Skixx runs browser commands in a container by default and never falls back to
the host. The default engine is Moli; select Obscura for stateless stealth work
or Chrome for compatibility and headful `--show` with `browser.engine` or
`--engine`. Run `skixx browser engines` to inspect capabilities and limits.
Set `browser.isolation=host` when no container runtime exists. `browser.bin`
and `SKIXX_BROWSER_BIN` set an explicit host browser path; legacy
`ROD_BROWSER_BIN` applies to Chrome only. Host mode does not use the egress
proxy. Without a runtime, browser commands fail with
`browser_isolation_unavailable`, while non-browser commands keep working.

Skixx keeps up to 8 navigable pages per session under `--scope auto|local|global`.
`session start` defaults to local scope. Commands that omit `--page` act on the
active page.

Build instructions, egress policy, state scopes, maintenance, and troubleshooting
live in [`docs/browser.md`](docs/browser.md).

## Transcription

`audio transcribe` and `podcast transcribe` share one provider contract.
AssemblyAI is the default.

```sh
ASSEMBLYAI_API_KEY=... skixx audio transcribe talk.mp3 --diarization
OPENAI_API_KEY=... skixx audio transcribe talk.mp3 --provider openai
skixx audio transcribe --capabilities --provider openai --pretty
```

AssemblyAI supports diarization and speaker identification. OpenAI supports
neither; `--diarization` or `--speaker-name` with `--provider openai` fails
before any provider call. OpenAI-only options with AssemblyAI fail with
`invalid_arguments`. There is no fallback between providers.

Before upload, Skixx probes the source with `ffprobe` and downmixes multichannel
audio to mono with `ffmpeg -ac 1`. Skixx leaves the source untouched. It writes
generated files owner-only and removes them afterwards.

Transcript JSON contains one `audio` item with timed `segments` in integer
milliseconds and provider metadata (`provider`, `model`, `chunks`, optional
`language` and `duration_seconds`). See `skixx help audio transcribe` for flags.

## Benchmark

The local benchmark compares Trafilatura with Readability on 20 public-domain
Aesop fables from Project Gutenberg eBook #11339:

```sh
/tmp/skixx-trafilatura-venv/bin/python scripts/benchmark_trafilatura.py \
  --manifest testdata/benchmark/trafilatura/manifest.json \
  --runs 3
```

The transcription benchmark compares AssemblyAI and OpenAI on three French
podcast episodes with publisher SRT references. It needs network access and both
provider keys; no CI job calls these paid APIs. Treat both benchmarks as smoke
checks, not general rankings.

The browser benchmark runs the same local fixture workload across Moli, Obscura,
and Chrome with process metrics and artifact hashes:

```sh
go build -o /tmp/skixx ./cmd/skixx
go run ./scripts/browser-bench --skixx /tmp/skixx --runs 10 \
  --moli-bin /path/to/moli --obscura-bin /path/to/obscura \
  --chrome-bin "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
  --output /tmp/browser-bench.json
```

The recorded baseline is in
[`docs/benchmarks/browser-engines.json`](docs/benchmarks/browser-engines.json)
and the method and limits are in the ADR 0018 appendix.

## Documentation

| Document | Purpose |
| --- | --- |
| [`docs/spec.md`](docs/spec.md) | Project goals, requirements, constraints, acceptance |
| [`docs/design/`](docs/design/README.md) | Design rules for boundaries, types, dependencies |
| [`docs/architecture/`](docs/architecture/README.md) | Runtime components, boundaries, main flows |
| [`docs/browser.md`](docs/browser.md) | Browser isolation, state, daemon, maintenance |
| [`docs/youtube-metadata.md`](docs/youtube-metadata.md) | YouTube metadata provider contract |
| [`docs/risks.md`](docs/risks.md) | Threat model, risks, mitigations, limits |
| [`docs/rollback.md`](docs/rollback.md) | Rollback runbook |
| [`docs/adr/`](docs/adr/README.md) | Architectural decisions |
| [`CONTRIBUTING.md`](CONTRIBUTING.md) | Setup, checks, style, docs rules |
| [`SECURITY.md`](SECURITY.md) | Private vulnerability reporting |
| [`docs/README.md`](docs/README.md) | Documentation index |

Skixx publishes its contract in `skixx schema`, `skixx help`, and `go doc`.
`skixx schema` also publishes `next` edges, `recipes`, and every public warning
and error code.

## Help

Ask a question or report a bug in
[GitHub Issues](https://github.com/alnah/skixx/issues). For security issues, see
[`SECURITY.md`](SECURITY.md).

## Development

```sh
make help
make quick   # format check, lint, tests, build
make check   # CI-equivalent checks
make ci      # check plus browser-tag tests
```

See [`CONTRIBUTING.md`](CONTRIBUTING.md) for setup, test layout, and commit
conventions.

## Security

Skixx retrieves untrusted URLs, starts browsers, runs explicit local tools, and
writes files requested by CLI arguments. Use it locally or in trusted job
runners. Validate inputs before you expose Skixx through another service.

Skixx reads credentials from the environment only. `--yes` bypasses approval
prompts by design. Pass `--yes` only from a script you trust to consent on the
user's behalf. Report vulnerabilities privately; see [`SECURITY.md`](SECURITY.md).

## License

Skixx uses the Apache License, Version 2.0 for its source code.
See [LICENSE](LICENSE).

Third-party services, APIs, websites, media, trademarks, and downloaded content
remain subject to their original terms and rights. See [NOTICE](NOTICE).
