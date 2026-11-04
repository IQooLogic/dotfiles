---
name: go-scaffold
description: Scaffold a new Go project — interview for name, dependency policy, and cgo, then lay the file manifest and take the phase gate green.
disable-model-invocation: true
---

# Go Scaffold

Lay a new Go project the same way every time: interview, write the **manifest**, take the **gate** green.

Every file body lives in `templates/`. Read a template at the moment you write its target; the substitution table is the only part you need up front.

## Substitutions

Apply to every template.

| Placeholder | Value |
|---|---|
| `{{NAME}}` | project name — the binary and the `cmd/` directory |
| `{{TAGLINE}}` | one line on what the project does |
| `{{MODULE}}` | module path |
| `{{CGO}}` | `0` when cgo is forbidden, `1` when allowed |
| `{{PLATFORMS}}` | the selected GOOS/GOARCH pairs, space-separated: `linux/amd64 darwin/arm64` |
| `{{DATE}}` | today, from `date +%F` |
| `{{DEPENDENCY_POLICY}}` | the matching block from `templates/policies.md` |
| `{{PREFERRED_PICKS}}` | the picks table from the interview, seeded from `templates/policies.md` |
| `{{LAYOUT_TABLE}}` | the shape's block from `templates/policies.md` |
| `{{BINARY_TARGETS}}` | the shape's block from `templates/policies.md` |
| `{{INSTALL_USAGE}}` | the shape's block from `templates/policies.md` |
| `{{CGO_POLICY}}` | the matching block from `templates/policies.md` |
| `{{BUILD_POLICY}}` | the shape's block from `templates/policies.md` |

## 1. Interview

Ask the four free-text values in one message:

- **Project name** — lowercase, no spaces; becomes the binary and the `cmd/` directory. On a
  shape with a library root it is also the Go package name, so keep it a valid identifier:
  letters and digits, no hyphens.
- **Tagline** — one line on what it does, for `README.md` and `AGENTS.md`.
- **Module path** — propose `github.com/milos/<name>` as the default.
- **Preferred picks** — the library to reach for on a given concern, and the popular default
  it supersedes. Offer the starting table in `templates/policies.md` and extend it with
  whatever else the user names.

Then ask the four policies as choices:

- **Shape** — binary, library, or library and cli. It decides the manifest below, so ask it
  before writing anything.
- **Platforms** — multi-select the GOOS/GOARCH pairs the project promises to work on. Offer
  `linux/amd64`, `linux/arm64`, `darwin/arm64`, and `windows/amd64` as the common set, and
  accept any other pair from `go tool dist list`. A pure-Go library can promise broadly; a
  cgo project can only promise what it has a C toolchain for.
- **Dependency policy** — stdlib-only, or stdlib-first with dependencies allowed.
- **cgo** — forbidden (`CGO_ENABLED=0`) or allowed (`CGO_ENABLED=1`).

Done when all eight are answers the user gave, not values you inferred.

## 2. Claim an empty directory

Default the target to `./<name>` under the current directory. Confirm it is absent or empty, then create it.

When it already holds files, report what is there and stop. The scaffold writes into empty ground.

## 3. Write the manifest

Every shape writes these:

| Target | Template |
|---|---|
| `README.md` | `README.md.tmpl` |
| `AGENTS.md` | `AGENTS.md.tmpl` |
| `Makefile` | `Makefile.tmpl` |
| `.golangci.yml` | `golangci.yml.tmpl` |
| `.gitignore` | `gitignore.tmpl` |
| `internal/.gitkeep` | empty |
| `docs/index.md` | `docs-index.md.tmpl` |
| `docs/{plans,specs,adrs,research,benchmarks,postmortems,notes,archive}/.gitkeep` | empty |

A shape with a library root adds:

| Target | Template |
|---|---|
| `{{NAME}}.go` | `library.go.tmpl` |
| `{{NAME}}_test.go` | `library_test.go.tmpl` |

A shape with a binary adds, taking the standalone templates for **binary** and the
library-consuming ones for **library and cli**:

| Target | binary | library and cli |
|---|---|---|
| `cmd/{{NAME}}/main.go` | `main.go.tmpl` | `main-lib.go.tmpl` |
| `cmd/{{NAME}}/main_test.go` | `main_test.go.tmpl` | `main-lib_test.go.tmpl` |

The binary templates log through `log/slog`. When the tagline points at a usecase slog fits
badly, name the candidate and the property slog lacks — then scaffold with slog regardless,
and leave the swap to the user.

Done when every row for the chosen shape exists on disk and `grep -rl '{{' .` returns nothing.

## 4. Wire the module

```sh
go mod init {{MODULE}}
go mod tidy
```

## 5. Point CLAUDE.md at AGENTS.md

```sh
ln -s AGENTS.md CLAUDE.md
```

`AGENTS.md` holds the content; both names resolve to it.

## 6. Initialise the repository

```sh
git init
```

Leave the tree uncommitted and hand the user the commit to run themselves:

```sh
git add -A && git commit -m "chore: scaffold {{NAME}}"
```

## 7. Take the gate green

```sh
make check
```

The `check` target defines the gate, and the `Makefile` is its single source of truth — read it there rather than restating the steps.

When the gate stops on a missing tool, offer `make tools` and run it once the user accepts. It installs into `$(go env GOPATH)/bin` — the user's machine, not the project — so it is theirs to approve. Then re-run `make check`.

Done when `check` exits 0. When it fails for any other reason, report the failing command and its output verbatim and stop: a scaffold that does not build is not delivered.
