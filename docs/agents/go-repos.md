# Reference repositories

Clone-first reading map for Go, external tools, and browser engines. Keep reference repositories outside the Skixx checkout.

## Clone protocol

Use a temporary directory owned by the contributor:

```sh
repo_root="${TMPDIR:-/tmp}/skixx-agent-repos"
mkdir -p "$repo_root"
git clone https://github.com/golang/go.git "$repo_root/golang.go"
git clone https://github.com/golang/go.wiki.git "$repo_root/golang.go.wiki"
git clone https://github.com/golang/website.git "$repo_root/golang.website"
git clone https://github.com/golang/tour.git "$repo_root/golang.tour"
git clone https://github.com/golang/pkgsite.git "$repo_root/golang.pkgsite"

# External tools used by Skixx.
git clone https://github.com/adbar/trafilatura.git "$repo_root/adbar.trafilatura"
git clone https://github.com/FFmpeg/FFmpeg.git "$repo_root/FFmpeg.FFmpeg"
git clone https://github.com/yt-dlp/yt-dlp.git "$repo_root/yt-dlp.yt-dlp"
git clone https://github.com/ocrmypdf/OCRmyPDF.git "$repo_root/ocrmypdf.OCRmyPDF"
git clone https://github.com/tesseract-ocr/tesseract.git "$repo_root/tesseract-ocr.tesseract"
git clone https://github.com/containers/podman.git "$repo_root/containers.podman"
git clone https://github.com/docker/cli.git "$repo_root/docker.cli"
git clone https://github.com/moby/moby.git "$repo_root/moby.moby"
git clone https://github.com/go-rod/rod.git "$repo_root/go-rod.rod"

# Browser engine candidates and protocol references.
git clone https://github.com/lightpanda-io/browser.git "$repo_root/lightpanda-io.browser"
git clone https://github.com/h4ckf0r0day/obscura.git "$repo_root/h4ckf0r0day.obscura"
git clone https://github.com/lexmount/moli.git "$repo_root/lexmount.moli"
git clone https://github.com/ChromeDevTools/devtools-frontend.git "$repo_root/ChromeDevTools.devtools-frontend"
```

Reuse the temp clones when they exist. Remove them when the task ends. Clone a third-party dependency into the same temp root at the exact version used by `go.mod` when its behavior matters.

## Go roles

| Directory | Remote | Primary use |
| --- | --- | --- |
| `golang.go` | `https://github.com/golang/go` | spec, memory model, stdlib, toolchain, API diffs |
| `golang.website` | `https://github.com/golang/website` | go.dev docs, blog, tutorials, release notes |
| `golang.go.wiki` | `https://github.com/golang/go.wiki` | wiki history and redirects |
| `golang.tour` | `https://github.com/golang/tour` | Tour only |
| `golang.pkgsite` | `https://github.com/golang/pkgsite` | pkg.go.dev implementation only |

## Tool and browser roles

| Directory | Remote | Primary use |
| --- | --- | --- |
| `adbar.trafilatura` | `https://github.com/adbar/trafilatura` | text extraction behavior and tests |
| `FFmpeg.FFmpeg` | `https://github.com/FFmpeg/FFmpeg` | `ffmpeg` and `ffprobe` behavior |
| `yt-dlp.yt-dlp` | `https://github.com/yt-dlp/yt-dlp` | YouTube metadata, subtitles, and media acquisition |
| `ocrmypdf.OCRmyPDF` | `https://github.com/ocrmypdf/OCRmyPDF` | PDF OCR behavior |
| `tesseract-ocr.tesseract` | `https://github.com/tesseract-ocr/tesseract` | OCR engine and language packs |
| `containers.podman` | `https://github.com/containers/podman` | rootless Podman behavior and flags |
| `docker.cli` | `https://github.com/docker/cli` | Docker client commands and flags |
| `moby.moby` | `https://github.com/moby/moby` | Docker Engine behavior |
| `go-rod.rod` | `https://github.com/go-rod/rod` | current CDP client and launcher behavior |
| `ChromeDevTools.devtools-frontend` | `https://github.com/ChromeDevTools/devtools-frontend` | CDP protocol definitions and DevTools behavior |
| `lightpanda-io.browser` | `https://github.com/lightpanda-io/browser` | Lightpanda engine behavior, CLI, and CDP support |
| `h4ckf0r0day.obscura` | `https://github.com/h4ckf0r0day/obscura` | Obscura engine behavior, CLI, and CDP support |
| `lexmount.moli` | `https://github.com/lexmount/moli` | Moli engine behavior, CLI, and CDP support |

Browser candidates are reference sources, not product choices. Verify their
behavior against the pinned release and the current Skixx capability contract
before relying on a feature.

## Truth order

1. Exact project version and dependencies in `go.mod`, `go.sum`, the pinned
   tool release, and the current checkout.
2. Source, tests, examples, release notes, and API diffs in the matching repository.
3. Official prose in `golang.website/_content` or the tool repository documentation.
4. Wiki review, test, and concurrency comments from pinned history.
5. Web search last.

## Reading rules

- Language or stdlib behavior: `golang.go`.
- Official prose, blog, tutorials, and release pages: `golang.website/_content`.
- Review, test, and concurrency guidance: `golang.go.wiki` history.
- Tour content: `golang.tour`.
- `pkg.go.dev` behavior: `golang.pkgsite`.
- Package API: `go doc -all <pkg>` first, then `golang.go/src/<pkg>`.
- Tool behavior: `go doc cmd/<tool>` first, then `golang.go/src/cmd/<tool>`.
- Read only task-relevant sources. Read the spec for language questions, the memory model for concurrency, release and API diffs for version behavior, and stdlib docs, source, and tests for touched packages.
- Do not treat `Effective Go` as sufficient or current on its own.
- External tool or browser behavior: read the matching repository source, tests, and documentation; confirm the installed or pinned binary version with the tool or project itself.
- Browser protocol behavior: check the matching engine source and `ChromeDevTools.devtools-frontend` before assuming Chrome semantics.

## Useful commands

```sh
root="${TMPDIR:-/tmp}/skixx-agent-repos"

# Spec and memory model.
less "$root/golang.go/doc/go_spec.html"
less "$root/golang.go/doc/go_mem.html"

# Package and tool docs.
cd "$root/golang.go"
go doc -all context
go doc -all net/http
go doc -all errors
go doc cmd/go

# Official prose.
less "$root/golang.website/_content/ref/mod.md"
less "$root/golang.website/_content/doc/modules/layout.md"
less "$root/golang.website/_content/blog/slog.md"

# Wiki checklist content from pinned history.
git -C "$root/golang.go.wiki" show b4da8c4e:CodeReviewComments.md
git -C "$root/golang.go.wiki" show 129ec592:TestComments.md
git -C "$root/golang.go.wiki" show bfcf272f:CodeReviewConcurrency.md

# Latest local API diff and release page.
ls "$root/golang.go/api/go1."*.txt | sort -V | tail -n 1
ls "$root/golang.website/_content/doc/go1."*.md | sort -V | tail -n 1
```

## Topic map

| Topic | Start | Verify |
| --- | --- | --- |
| Language and stdlib | `golang.go` | spec, memory model, source, tests |
| Tutorials and guides | `golang.website/_content` | source and `go doc` |
| Style and review | `golang.go.wiki` history | stdlib source and tests |
| Tests and fuzzing | `golang.go/src/testing` and wiki history | `go doc -all testing`, fuzz guide |
| Errors and context | `go doc -all errors`, `go doc -all context` | blog posts and stdlib source |
| Concurrency | `golang.go/doc/go_mem.html` | `sync` docs, race detector, wiki history |
| Modules and tooling | `golang.website/_content/ref/mod.md` | `go doc cmd/go` |
| Recent changes | latest `golang.website/_content/doc/go1.*.md` | latest `golang.go/api/go1.*.txt` |
| pkg.go.dev behavior | `golang.pkgsite` | source and tests |

## URL map

| Page | Local source |
| --- | --- |
| `go.dev/ref/spec` | `golang.go/doc/go_spec.html` |
| `go.dev/ref/mem` | `golang.go/doc/go_mem.html` |
| `pkg.go.dev/<pkg>` | `go doc -all <pkg>` then `golang.go/src/<pkg>` |
| `go.dev/ref/mod` | `golang.website/_content/ref/mod.md` |
| `go.dev/doc/...` | `golang.website/_content/doc/...` |
| `go.dev/blog/...` | `golang.website/_content/blog/...` |
| `go.dev/doc/go1.xx` | `golang.website/_content/doc/go1.xx.md` |
| `go.dev/wiki/CodeReviewComments` | pinned `git show` in `golang.go.wiki` |
| `go.dev/tour/...` | `golang.tour/` |
