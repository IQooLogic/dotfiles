# docs-impact

Tells you which living docs describe the code you changed, so they get updated in the same
change. It reads the `covers` field of docs that follow the `docs-convention` skill, and it
lives inside that skill.

Living docs are the files directly in `docs/specs/` and `docs/plans/` with `status: active`.
All other docs are frozen and never reported. Changes to `*_test.go`, `testdata/` and
`docs/` itself are ignored.

```
# Config Loading

status: active
date: 2026-10-20
covers:
  - internal/config/**        # whole package, any depth
  - cmd/server/flags.go       # single file
```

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
```

The go build cache keeps the compiled program, so only the first run after a source change
compiles.

## Claude Code hook

```sh
~/.claude/skills/docs-convention/docs-impact/install-hook.sh
```

Run it from any directory. It needs only `go` on `PATH`. It adds a PostToolUse hook to `~/.claude/settings.json` that runs
`go -C <this dir> run ./cmd/docs-impact hook`. It keeps every other key and their order, and
saves the old file as `settings.json.docs-impact.bak`. A second run changes nothing. Restart
Claude Code (or open `/hooks`) to load the hook.

The hook is safe to install globally: outside a repo with `docs/index.md` it does nothing.

```sh
install-hook.sh -print                                          # show the JSON only
install-hook.sh -settings /repo/.claude/settings.local.json     # one project only
```

To remove the hook, delete its block under `hooks.PostToolUse` in the settings file.

### What the hook does

After Claude edits or writes a file covered by a living doc, the hook adds this to
Claude's context:

```
docs-impact: you changed internal/config/load.go. These living docs describe it:
- /repo/docs/specs/20261020_config-loading.md (covers internal/config/**)
If this change makes what a doc says wrong, update that doc in the same change.
```

It only reports. It never edits a file and never blocks a tool. Each doc is reported once
per session; the record is in `~/.cache/docs-impact/sessions/` and is pruned after 7 days.
A broken `covers` glob is an error that Claude Code shows, not a silent skip.

## Development

```sh
make check   # the gate: fix, lint, deadcode, build, crosscheck, test -race
make tools   # install golangci-lint and deadcode
```

Stdlib only. Front matter is read by a small parser for the subset the docs use (scalars,
block lists, `[a, b]` lists) instead of a YAML dependency.
