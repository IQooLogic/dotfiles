# docs-impact

Tells you which living docs describe the code you changed, so they get updated in the same
change. It reads the `covers` field of docs that follow the `docs-convention` skill, and it
lives inside that skill.

Living docs are the files directly in `docs/specs/` and `docs/plans/` with `status: active`,
and the `README.md` files below the root (see [README files](#readme-files)). All other docs
are frozen and never reported. Changes to `*_test.go`, `testdata/` and
`docs/` itself are ignored.

```
# Config Loading

status: active
date: 2026-10-20
covers:
  - internal/config/**        # whole package, any depth
  - cmd/server/flags.go       # single file
```

The docs root is the nearest directory at or above `-dir` that holds `docs/index.md`.
`covers` globs are relative to that root. The root can be a subdirectory of a larger git
repo: then only changes inside it count.

### README files

Each `README.md` below the docs root is also a living doc. It needs no front matter: it
covers its own folder, at any depth. A change to `internal/config/load.go` points to
`internal/config/README.md` and to `internal/README.md`, if they exist.

- The root `README.md` is never reported. It would cover every change.
- A `README.md` in `docs/`, in a hidden folder, or in `node_modules`, `vendor` or
  `testdata` is never reported.
- A change to a `README.md` never points to a README doc: not to itself and not to the
  READMEs above it. A spec can still list a README in its `covers`.
- Only the exact name `README.md` counts.
- To keep one README out of every report, put this line in it:

  ```
  <!-- docs-impact: ignore -->
  ```

The tool finds README docs from the folders of the changed files, so it does not scan the
whole tree. Only `list` scans the tree.

## Running it

There is no binary to install. Run it with `go run`; `-C` makes it work from any directory
and `-dir` names the repo to check:

```sh
DI=~/.claude/skills/docs-convention/docs-impact

go -C $DI run ./cmd/docs-impact -dir "$PWD"                      # changes since HEAD + untracked
go -C $DI run ./cmd/docs-impact -dir "$PWD" -base origin/master  # everything on this branch
go -C $DI run ./cmd/docs-impact -dir "$PWD" internal/x/a.go      # these files only (relative to -dir)
go -C $DI run ./cmd/docs-impact -dir "$PWD" -check               # exit 1 if a covering doc was not changed
go -C $DI run ./cmd/docs-impact list -dir "$PWD"                 # living docs and their covers
go -C $DI run ./cmd/docs-impact -version                         # build version; "(devel)" under go run
```

The report groups the changed files and shows the first `covers` pattern that matched:

```
internal/config/load.go
  -> docs/specs/20261020_config-loading.md  (internal/config/**)
  -> internal/config/README.md  (internal/config/**)
internal/storage/pg.go
  (no living doc)
```

`(no living doc)` is information, not an error. With `-check`, the same report prints and
the command then exits 1 and names each covering doc, README included, that is not among
the changed files.

`list` shows README docs with their covers. It also flags a living doc that has no
`covers` (changes never point to it) and a README with the ignore marker.

```
docs/specs/20261021_retry-policy.md
  (no covers: changes never point to this doc)
internal/config/README.md
  covers internal/config/**
internal/legacy/README.md
  (ignored: has <!-- docs-impact: ignore -->)
```

The go build cache keeps the compiled program, so only the first run after a source change
compiles. The module needs the Go version in `go.mod` (1.27.5) or later.

## Claude Code hook

```sh
~/.claude/skills/docs-convention/docs-impact/install-hook.sh
```

Run it from any directory. It needs only `go` on `PATH`. It adds a PostToolUse hook to
`~/.claude/settings.json` that runs `<go> -C <this dir> run ./cmd/docs-impact hook` on the
`Edit|Write|MultiEdit|NotebookEdit` tools, with a 30 second timeout. `<go>` is the absolute
path of the `go` command at install time. The script keeps every other key and their order.
Before it changes an existing file, it saves a copy as `<file>.docs-impact.bak`. A second run
changes nothing. Restart Claude Code (or open `/hooks`) to load the hook.

The hook is safe to install globally: outside a repo with `docs/index.md` it does nothing.

```sh
install-hook.sh -print                                          # show the JSON only
install-hook.sh -settings /repo/.claude/settings.local.json     # one project only
```

A second run finds any existing `docs-impact ... hook` command and does not change its
paths. If you move this directory or the `go` command, delete the old block first, then run
the script again. To remove the hook, delete its block under `hooks.PostToolUse` in the
settings file.

### What the hook does

After Claude edits or writes a file covered by a living doc, the hook adds this to
Claude's context:

```
docs-impact: you changed internal/config/load.go. These living docs describe it:
- /repo/docs/specs/20261020_config-loading.md (covers internal/config/**)
- /repo/internal/config/README.md (covers internal/config/**)
If this change makes what a doc says wrong, update that doc in the same change. This is a report only; each doc is listed once per session.
```

It only reports. It never edits a file and never blocks a tool. Each doc is reported once
per session. The record is in `docs-impact/sessions/` in the user cache dir (`~/.cache` on
Linux, `~/Library/Caches` on macOS). Records older than 7 days are deleted. A broken
`covers` glob is an error that Claude Code shows, not a silent skip.

## Development

```sh
make check          # the gate: fixcheck, lint, deadcode, build, crosscheck, test -race
make tools          # install golangci-lint and deadcode
make fix            # apply the go fix changes that fixcheck reports
make tidy           # go mod tidy
make install-hook   # same as ./install-hook.sh
```

The gate never changes the source. `fixcheck` runs `go fix -diff` and fails with the
patch; `make fix` applies it. `lint` includes `go vet`. `crosscheck` compiles for
linux/amd64, linux/arm64 and darwin/arm64.

Stdlib only. Front matter is read by a small parser instead of a YAML dependency. It
accepts two header forms: key lines right after the `# Title` line, or a block between `---`
lines. It understands the subset the docs use: scalars, block lists, `[a, b]` lists, and a
single bare glob on the `covers:` line. It ignores other keys.
