---
name: go-toolsmith
description: >
  Two-mode skill for Go source-code tooling. VERIFY mode: runs the ordered verification
  pipeline (go mod tidy → go build → go generate → go vet → go fix → golangci-lint →
  govulncheck → go test -race, optional fuzz) against any generated or modified Go
  code, report only — activate automatically after every IMPLEMENTATION phase completes
  and before any REFACTOR/PR gate. BUILD mode: reference for constructing custom
  analyzers (go/analysis), AST rewriters (go/ast), and x/tools-based codegen tools —
  activate manually with "@go-toolsmith" or at the PLANNER gate when the task itself
  involves building Go tooling. Never auto-trigger on tasks that only mention x/tools
  incidentally.
---

# go-toolsmith

| Mode | When | Read |
|------|------|------|
| **VERIFY** | After any IMPLEMENTATION phase — before REFACTOR/PR gate | Run `scripts/verify.sh`; read `references/verify.md` to interpret |
| **BUILD** | Task is to build a linter / analyzer / rewriter / codegen tool | `references/build.md` |

Read only the reference file for the active mode.

Targets Go 1.26+ (verified on 1.27), current `golang.org/x/tools`, and golangci-lint v2.

> **IMPORTANT**: This is a **skill**, not an agent type. Always invoke it with the `Skill` tool.
> Never use `Agent(subagent_type="go-toolsmith")` — that will fail. Run `scripts/verify.sh` directly via `Bash`.

---

## Pipeline Integration

### PLANNER gate (BUILD mode only)
```
[go-toolsmith — PLANNER]
- Layer: AST-only / type-aware / cross-package / SSA       ← Decision Tree in build.md
- Output: analyzer / rewriter / codegen / migration
- Check go fix modernizers and `//go:fix inline` first — if sufficient, skip implementation
- Note required x/tools imports for IMPLEMENTATION context header
```

### IMPLEMENTATION
- Confirm layer from Planner gate before writing code.
- Use skeletons from `build.md` verbatim — do not invent structure.
- Emit at top of primary file:
  ```go
  // [go-toolsmith] layer=<ast|analysis|packages|ssa> mode=<inspect|rewrite|generate|migrate>
  ```
- While iterating: `verify.sh --changed` checks only touched packages and their importers.
- On completion: run VERIFY — `bash ~/.claude/skills/go-toolsmith/scripts/verify.sh` (full run).
- On `VERIFY:ACTION`: apply the named fix (`go mod tidy` / `go generate ./...` / `go fix ./...`),
  then re-run VERIFY. VERIFY itself never modifies files.

### TEST WRITER
- Analyzers (`go/analysis`): MUST use `analysistest`. See `build.md §Analyzer Testing`.
- Refuse hand-rolled AST comparison tests.

### REFACTOR / PR gate
- MUST have `VERIFY:PASS` or `VERIFY:WARN` from the latest **full** run (no `--changed`) in context before emitting a commit.
- If `VERIFY:WARN` present: document findings in PR description.
- If `VERIFY:ACTION` or any `VERIFY:*_FAIL` present: block commit, return to IMPLEMENTATION.
