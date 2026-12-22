# Go repositories

Clone-first reading map for Go work. Keep reference repositories outside the Skixx checkout.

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
```

Reuse the temp clones when they exist. Remove them when the task ends. Clone a third-party dependency into the same temp root at the exact version used by `go.mod` when its behavior matters.

## Roles

| Directory | Remote | Primary use |
| --- | --- | --- |
| `golang.go` | `https://github.com/golang/go` | spec, memory model, stdlib, toolchain, API diffs |
| `golang.website` | `https://github.com/golang/website` | go.dev docs, blog, tutorials, release notes |
| `golang.go.wiki` | `https://github.com/golang/go.wiki` | wiki history and redirects |
| `golang.tour` | `https://github.com/golang/tour` | Tour only |
| `golang.pkgsite` | `https://github.com/golang/pkgsite` | pkg.go.dev implementation only |

## Truth order

1. Exact project version and dependencies in `go.mod`, `go.sum`, and the current checkout.
2. Source, tests, examples, release notes, and API diffs in the matching repository.
3. Official prose in `golang.website/_content`.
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
