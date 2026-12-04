# Global Claude Directives

## General

- Never include "Generated with Claude Code" or similar attribution in commit messages, PR descriptions, or any generated content
- Prefer explicit over clever — code should be readable without context
- Fail loudly: never suppress errors silently; log or return them, always
- Do not make autonomous decisions in stop hooks or automated phases — report findings only, never revert, modify, or act unilaterally
- When referencing project docs, read `docs/index.md` first to avoid scanning the full tree
- When a task is ambiguous, ask once with a concrete proposal rather than proceeding on assumption
- Docker containers you start (any project) are shut down before the task ends, also when it fails: `make down` if the Makefile has it, else `docker compose down` with the same `--profile` flags, else `docker rm -f`; then check `docker ps -a` (a plain `down` skips profiled services: `--profile '*'` catches them). Never `down -v` unless asked; ask before stopping a stack that was already running

## Never

- Silent error suppression (`_ = err`, `err != nil { return }` with no log)
- Attribution lines in any generated output
- Autonomous action in hooks or post-phase gates — report only
- Retroactive renaming or re-dating of docs
- Deleting docs — archive them instead
- Generating `docs/index.md` or applying the docs convention in repos that do not already use the `docs-convention` skill's `docs/` structure

## Replies

- Do not refer to a doc item by its ID alone (D12, P1, R13, Q2, §7.3). The reader does not
  know what the ID means. Say what the item is in a short phrase.
  - Bad: "This breaks R2, so it goes in P1."
  - Good: "This breaks the rule that the LLM never writes the world, so it goes in the
    SSH phase."
- Write these phrases in ASD-STE100 style: short sentences, active voice, simple tenses,
  one word for one meaning. You do not have to load the `simple-english` skill for this.
- This rule is for replies only. Docs, ADRs, and commits keep their IDs.

## Knowledge base (`kb` skill, vault `~/Dropbox/Notes/knowledge`)

- After a fix is **confirmed** (verified, not "seems to work"), suggest a KB note in one line — `Worth a KB note: <topic>/<slug>? (y/n)` — when it clears the bar: the root cause was not obvious, OR it took more than a few minutes, OR it is likely to come back. Once per problem; a "no" is final. Typos and simple config changes do not clear the bar
- Write only after a "yes" or an explicit `/kb`; then follow the `kb` skill
- A URL to a topic, tutorial, guide or video given with no other request means "make a KB note from it" — write it right away with the `kb` skill (URL branch)
- A scientific paper given as a PDF path or URL with no other request means the same — `kb` skill, paper branch
- A code repository URL (GitHub, GitLab, any git host) with no other request means the same — `kb` skill, repo branch
- When an error or symptom appears, search the KB (`kb` skill, Search) before investigating; report a hit in one line with version differences, and treat it as a lead to confirm, not a fix to apply
- AST work findings are normal KB material (company confirmed 2026-10-13); secrets and client data never go into notes

## Go

- See `code_style.md` for full conventions — treat it as binding
- `go test -race` requires `CGO_ENABLED=1`
- Use `log/slog` for structured logging — no `fmt.Println` or bare `log.Printf` in production code
- Prefer stdlib; pull in a dependency only when the stdlib alternative is genuinely insufficient
- Table-driven tests with `t.Run`; hand-written mocks, no mock-gen frameworks
- All errors wrapped with context: `fmt.Errorf("component: action: %w", err)`
- `golangci-lint` must pass before any phase gate closes
- Verification order (same as the `go-toolsmith` skill, VERIFY mode): `go mod tidy` → `go build ./...` → `go generate ./...` → `go vet ./...` → `go fix ./...` → `golangci-lint run` → `govulncheck ./...` → `go test -race ./...`
- `govulncheck` missing: install it with `go install golang.org/x/vuln/cmd/govulncheck@latest` (it goes to `$(go env GOPATH)/bin`, which must be on `PATH`)
- Only `govulncheck` failed or was skipped, and all other steps passed: re-run only `govulncheck` with the same package pattern, not the full order. Exit 0 = clean. Exit 3 = vulnerable code is called: report the IDs and fixed versions, do not upgrade without approval. Other exit codes = tool or network error (it needs `vuln.go.dev`): report the error

## Docs Convention

- The `docs-convention` skill holds the full convention: folders, file names, front-matter, `index.md` format, and supersession. Load it for any work under `docs/`
- Apply it automatically when you create a plan, spec, ADR, research doc, benchmark, or postmortem — no confirmation needed
- Apply it only in repos where `docs/` already follows its structure
- Update `docs/index.md` every time a doc is created, renamed, or archived

## Commit Convention

Format: `<type>(<optional scope>): <short summary>`

Types: `feat` `fix` `docs` `refactor` `test` `chore` `ci` `perf` `style` `build`

Scope: short area identifier — `api`, `worker`, `auth`, `pipeline`, `docker`, etc.

Rules: lowercase imperative summary, no period, ≤72 chars total, header only.

Examples:

- `feat(api): add prometheus metrics endpoint`
- `fix(worker): prevent duplicate alert emails during cooldown`
- `refactor(pipeline): extract prefilter into separate package`
