---
name: docs-convention
description: Use whenever creating, naming, moving, or referencing any file under a docs/ directory — plans, specs, ADRs, research, benchmarks, postmortems, notes. Trigger on "write a spec", "create a plan", "document this decision", "write up research on", "record a benchmark", or questions about where to put a doc or how to name it. Also use to check which docs and folder READMEs a code change affects (`docs-impact` tool, `covers` field). Only applies in repos where docs/ already follows the structure below.
---

# Docs Convention

Only applies in repos where `docs/` already exists with this structure. If absent, surface to the user — do not create it.

## Directory structure

```
docs/
  plans/        # phased build plans, roadmaps
  specs/        # functional and technical specifications
  adrs/         # architecture decision records (immutable post-acceptance)
  research/     # technology comparisons, cross-project tradeoff analysis
  benchmarks/   # performance results, profiling data
  postmortems/  # incidents / bad decisions costing >1 day
  notes/        # catch-all: redteam audits, migration notes, advisories
  archive/      # superseded docs — move here, never delete
  index.md      # flat table of all docs sorted by date desc
```

## Naming

`docs/<dir>/YYYYMMDD_<slug>.md` — date is creation date, slug is lowercase-hyphen-separated. Never change dates retroactively.

## Front matter (required on every doc)

```yaml
# Title
status: draft | active | done | superseded
date: YYYY-MM-DD
```

- `draft`: not yet accepted.
- `active`: accepted and in force.
- `done`: the work the doc describes is finished (mainly plans). The doc stays in its directory; it is not archived.
- `superseded`: replaced by another doc; moved to `archive/`.

## Cross-skill front-matter fields (contract — do not rename)

| Field              | Producer skill     | Consumer skill(s)                    | Points to                                  |
|--------------------|--------------------|--------------------------------------|--------------------------------------------|
| `supersedes`       | adr/architect/plan | docs-index, docs-lint                | filename of replaced doc                   |
| `superseded_by`    | adr/architect/plan | docs-index, docs-lint                | filename of replacement (on archived doc)  |
| `related_adrs`     | architect          | docs-lint                            | list of `docs/adrs/*.md`                   |
| `related_research` | architect          | docs-lint                            | list of `docs/research/*.md`               |
| `related_specs`    | plan, migrate      | docs-lint                            | list of `docs/specs/*.md`                  |
| `related_spec`     | migrate            | docs-lint                            | single `docs/specs/*.md`                   |
| `audits`           | redteam            | implementer, telemetry, docs-lint    | the audited `docs/specs/*.md` (REQUIRED)   |
| `commit`           | benchmark          | (provenance)                         | short SHA at run time                      |
| `target`           | benchmark          | (provenance)                         | `<package>:<pattern>`                      |
| `incident_start`   | postmortem         | docs-lint                            | `YYYY-MM-DD HH:MM TZ`                      |
| `incident_end`     | postmortem         | docs-lint                            | `YYYY-MM-DD HH:MM TZ`                      |
| `severity`         | postmortem         | (triage)                             | `SEV-<n>`                                  |
| `target_completion`| plan               | (schedule)                           | date or `open`                             |
| `covers`           | spec, plan         | docs-impact, docs-lint               | list of code path globs the doc describes  |

## `covers` field

Lists the code paths a living doc describes, so a tool can map a changed file to the docs that need review.

```yaml
covers:
  - internal/config/**        # whole package, any depth
  - cmd/server/flags.go       # single file
  - deploy/.env.example       # non-Go files count too: config, SQL, proto, OpenAPI
```

- Paths are relative to the repo root. `**` matches any depth, `*` one path segment.
- Default to a package glob; use a single file when the doc describes only that file.
- No broad globs (`internal/**`, `**/*.go`): they match every change and the list becomes noise.
- Two docs may cover the same path; a change there lists both.
- `*_test.go` and `testdata/` never count — a test change does not make a doc wrong.
- Frozen docs (see Rules) carry no `covers`; if present, it is ignored.

## `docs-impact` tool

Maps changed files to the living docs whose `covers` match them, and to the `README.md` files in the folders above them. It ships with this skill in
`docs-impact/` and runs with `go run` (no install). `-C` runs it from any directory; `-dir`
names the repo to check — always pass it.

```sh
DI=~/.claude/skills/docs-convention/docs-impact
go -C $DI run ./cmd/docs-impact -dir "$PWD"                      # changes since HEAD + untracked
go -C $DI run ./cmd/docs-impact -dir "$PWD" -base origin/master  # whole branch
go -C $DI run ./cmd/docs-impact -dir "$PWD" path/a.go path/b.go  # given files (relative to -dir)
go -C $DI run ./cmd/docs-impact -dir "$PWD" -check               # exit 1 if a covering doc is unchanged
go -C $DI run ./cmd/docs-impact list -dir "$PWD"                 # living docs + covers; flags docs without covers and ignored READMEs
```

- Run it before you finish any task that changed code in a repo with `docs/index.md`. Read every doc it lists; update the ones the change made wrong. It reports only — deciding what to change is your job.
- `(no living doc)` under a file is information, not an error.
- A `README.md` below the repo root is a living doc that covers its own folder (`<dir>/**`); it needs no front matter. The tool never reports the root README, READMEs in `docs/`, hidden folders, `node_modules`, `vendor` or `testdata`, or a README that holds the line `<!-- docs-impact: ignore -->`. A README change never points to a README doc.
- After you add or change a `covers` field, run `list` to check that it parses.
- An error about a `covers` glob means the doc's front matter is broken: fix the glob.
- A PostToolUse hook can run it after every edit. Setup is one command: `$DI/install-hook.sh` adds it to `~/.claude/settings.json` (`-print` shows the JSON only; `-settings PATH` targets another file; a second run changes nothing). Install it only when the user asks. If the hook is active, its reminders arrive as `docs-impact:` system messages; treat them the same way.
- Details: `docs-impact/README.md`.

## Section name contracts (do not rename)

- Redteam audits: `Critical Vulnerabilities` — each entry: `- [ ] CV-<n>: <title>` with `Trigger:`, `Impact:`, `Detection:` sub-bullets. Parsed by `telemetry` and `implementer` Phase 0 gate.
- Specs: `Domain Boundaries`, `State Management`, `Execution Sequence`, `Error Taxonomy` — parsed by `implementer`.

## index.md format

Flat table sorted by date desc:

```
| Date       | File                              | Summary                          |
|------------|-----------------------------------|----------------------------------|
| YYYY-MM-DD | <subdir>/<file>.md                | <one-line summary>               |
```

Archived docs appear in the same table with `archive/` prefix in the File column.

## Rules

- ADRs are project-scoped, point-in-time, immutable post-acceptance. Research docs are reusable cross-project.
- Postmortems cover any wrong decision costing >1 day — not just production incidents.
- Supersession: update old doc's status to `superseded`, move to `archive/`, update `index.md`. Never delete.
- When creating any doc: add a row to `docs/index.md` immediately.
- When looking for docs: read `docs/index.md` first before scanning the tree.
- Living docs: `specs/` and `plans/` with status `active`, and each `README.md` below the repo root (it covers its own folder). When code matched by their `covers` changes, review and update them in the same change. All other docs are frozen (point-in-time): do not edit them after acceptance; supersede them instead. A plan whose work is finished gets status `done` and becomes frozen.
- One fact, one owner doc. Other docs and the README link to the owner doc's section; they do not copy the fact.
