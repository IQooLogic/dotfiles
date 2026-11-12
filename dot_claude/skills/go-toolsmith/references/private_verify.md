# go-toolsmith: Verification Pipeline

Ordered, gated sequence. **Report only** — VERIFY never modifies the working tree.
Fixes happen back in IMPLEMENTATION, then VERIFY re-runs.
Scope: all packages touched in the current task (`./...` unless narrower).

**Table of Contents**

- [Run](#run)
- [Scope — --changed](#scope)
- [Step 0 — Pre-flight](#step-0)
- [Step 1 — Build](#step-1)
- [Step 1b — go:generate freshness](#step-1b)
- [Step 2 — go vet](#step-2)
- [Step 3 — go fix](#step-3)
- [Step 4 — Static Analysis](#step-4)
- [Step 4d — govulncheck](#step-4d)
- [Step 5 — Tests](#step-5)
- [Step 6 — Fuzz (opt-in)](#step-6)
- [Gate Summary](#gate-summary)
- [Output Format](#output-format)

---

## Run {#run}

```bash
bash ~/.claude/skills/go-toolsmith/scripts/verify.sh            # from inside the module
bash ~/.claude/skills/go-toolsmith/scripts/verify.sh --pkgs "./internal/... ./cmd/foo"
bash ~/.claude/skills/go-toolsmith/scripts/verify.sh --changed          # inner loop: touched packages only
bash ~/.claude/skills/go-toolsmith/scripts/verify.sh --fuzz 10s         # opt-in fuzzing
```

Use `--changed` for fast iteration inside IMPLEMENTATION; the REFACTOR/PR gate needs a
full run (no `--changed`).

| Flag | Effect |
|------|--------|
| `--pkgs PATTERN` | Space-separated package patterns (default `./...`) |
| `--log-dir DIR` | Full per-step logs (default: new temp dir — pass the scratchpad) |
| `--vettool PATH` | Project analyzer for Step 4c |
| `--no-generate` | Skip Step 1b |
| `--timeout DUR` | `go test -timeout` per test binary (default `120s`, `0` disables) |
| `--changed [REF]` | Only packages changed vs `REF` (default `HEAD`) plus their importers — see [Scope](#scope). Exclusive with `--pkgs` |
| `--shuffle VAL` | Test order: `on` (default), `off`, or a seed to reproduce a failure |
| `--fuzz DUR` | Opt-in Step 6: fuzz each `Fuzz*` target for `DUR` (`10s`, `1m`, or `500x`) |

**Missing tools are never silent** — each is reported with its install command:

| Tool | Needed for | When missing | Install |
|------|-----------|--------------|---------|
| golangci-lint | Step 4a | falls back to staticcheck | `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest` (or `pacman -S golangci-lint`) |
| staticcheck | Step 4b fallback | both missing → `LINT_MISSING` (WARN) | `go install honnef.co/go/tools/cmd/staticcheck@latest` |
| govulncheck | Step 4d | INFO, step skipped | `go install golang.org/x/vuln/cmd/govulncheck@latest` |
| C compiler | `-race` in Step 5 | `RACE_UNAVAILABLE` (BLOCK) | `pacman -S gcc` / `apt install build-essential` / `dnf install gcc` |
| python3 | exact lint + vuln classification | text-parsed fallback, labelled | `pacman -S python` / `apt install python3` |
| git | `--changed`, Step 1b subset pass | full scope / full copy, labelled | `pacman -S git` / `apt install git` |

| Exit | Status | Next |
|------|--------|------|
| 0 | `VERIFY:PASS` | Hand off to REFACTOR/PR |
| 1 | `VERIFY:WARN` | Proceed; record findings for the PR description |
| 2 | `VERIFY:ACTION` | Return to IMPLEMENTATION, apply the named fix, re-run |
| 3 | `VERIFY:*_FAIL` | Blocking — return to IMPLEMENTATION, fix, re-run |

Relay the script's report verbatim. Use the sections below to interpret findings and
choose the fix. Run steps by hand only if the script cannot run — same order, same gates,
still report only.

---

## Scope — `--changed` {#scope}

Selects packages instead of `./...`:

1. Files changed vs `REF` — `git diff REF` (staged + unstaged) plus untracked, not ignored.
2. Each changed file maps to its nearest enclosing package directory, so `testdata/` and
   embedded-asset changes count for their package.
3. Plus every package that imports a changed one (deps and direct test imports), and any
   package whose dependencies no longer resolve (a changed package was deleted).

Without step 3, changing a signature in package A would pass while its caller B no longer
builds. The report shows `N changed + M dependent package(s)`; the list is in
`0-scope-packages.txt`.

| Situation | Scope |
|-----------|-------|
| `go.mod` / `go.sum` / `go.work` changed | Whole module — a dependency bump can affect anything |
| No package affected (docs-only change) | `./...`, noted as INFO |
| Not a git repo / git missing | `./...`, noted as INFO |
| Unknown `REF` | Usage error, exit 64 |

`go mod tidy` and Step 1b (generate) stay module-wide regardless: generated code in an
unchanged package (e.g. mocks) can depend on a changed one.

---

## Step 0 — Pre-flight {#step-0}

```bash
go env GOMOD                     # empty or /dev/null → NOT IN A MODULE — stop
go list -m -f '{{.GoVersion}}'   # go directive — gates vet stdversion and go fix modernizers
go mod tidy -diff
```

**Gate:** `GOMOD` points at a `go.mod` and `go mod tidy -diff` exits 0 (no diff).
**On drift:** `[VERIFY:MOD_DRIFT]` (ACTION) — continue. IMPLEMENTATION runs `go mod tidy`.
Never chain `-diff || tidy` — that hides the drift.
**Other tidy failure:** `[VERIFY:TIDY_ERROR]` (WARN).
**Workspaces (`go.work`):** `go mod tidy` ignores `go.work` by design and fails trying to
download unpublished sibling modules. If the failure names a workspace module, the step is
INFO ("skipped"), not WARN. Other tidy failures inside a workspace still WARN.

---

## Step 1 — Build {#step-1}

```bash
go build ./...
```

**Gate:** exit 0 → PASS.
**On failure:** `[VERIFY:BUILD_FAIL]` — stop. Fix ALL errors before anything else.
Vet and lint output is meaningless against a broken build.

Common causes in generated code:

- Wrong receiver type (pointer vs value)
- Missing interface method
- Import cycle introduced by new package
- Unresolved type after refactor

---

## Step 1b — go:generate freshness {#step-1b}

Runs only when some `.go` file has a `//go:generate` directive. The script copies the
module to a temp dir, runs `go generate` there, and compares every file in the copy against
the working tree — the real tree is never touched, and uncommitted work causes no false hits.

Two passes, so gitignored generator inputs work without copying ignored bulk every time:

| Pass | Copies | Runs when |
|------|--------|-----------|
| subset | Only files git sees (`git ls-files -co --exclude-standard`) — skips `node_modules/`, build output | Git repos, always first |
| full | Everything except `.git`, via `cp -a --reflink=auto` | Subset result is not PASS, or not a git repo |

Only the deciding pass is reported; the detail says when the full copy changed the outcome:
`(full copy: generator needed ignored files)`, `(full copy: subset diff came from missing
ignored inputs)`, or `(confirmed with full copy)`.

Copies live under `${XDG_CACHE_HOME:-~/.cache}/go-toolsmith/` (falls back to `/tmp`) and
are deleted on exit. On btrfs/XFS the full pass is a copy-on-write clone — near-instant,
no extra disk, and writes in the clone never reach the real tree. Elsewhere it is a normal
copy: correct, but slow for repos with large ignored directories. `/tmp` is avoided because
it is often tmpfs (RAM) on a different filesystem, which rules out clones.

Logs: `1b-generate-subset.{log,diff}` and `1b-generate-full.{log,diff}`.

**Gate:** no differing files → PASS.
**On diff:** `[VERIFY:GEN_STALE]` (ACTION) — lists `stale:` (content differs) and `new:`
(generator produced a file missing from the tree) entries. IMPLEMENTATION runs
`go generate ./...`. Typical cause: an `iota` enum or interface edited without
regenerating `stringer` output or mocks.
**Generator error:** `[VERIFY:GEN_FAIL]` (WARN) — failed in both passes, freshness unknown; usually a generator
tool not installed. Prefer `go get -tool` so `go:generate go tool <name>` always resolves.

---

## Step 2 — go vet {#step-2}

```bash
go vet ./...
```

`go vet -shadow` no longer exists. For shadow checks, enable `shadow` under golangci-lint
`govet` (Step 4a), or run it as a vet tool:

```bash
go install golang.org/x/tools/go/analysis/passes/shadow/cmd/shadow@latest
go vet -vettool=$(which shadow) ./...
```

**Gate:** exit 0 → PASS.
**On failure:** `[VERIFY:VET_FAIL]` — stop. Every finding is a real bug — do not defer.

| Finding | What it means |
|---------|--------------|
| `printf` verb mismatch | Wrong format verb — data corruption |
| `copylocks` | Mutex copied by value — race condition |
| `lostcancel` | `WithCancel`/`WithTimeout` cancel never called — goroutine leak |
| `unreachable` | Dead code after return/panic — logic error |
| `structtag` | Malformed struct tag — silent encoding failure |
| `waitgroup` | `wg.Add` called inside the goroutine — races with `wg.Wait` |
| `hostport` | `fmt.Sprintf("%s:%d")` passed to `net.Dial` — breaks on IPv6, use `net.JoinHostPort` |
| `stdversion` | Stdlib symbol newer than the `go` directive in `go.mod` |
| `slog` | Mismatched key/value pairs in `log/slog` calls |
| `loopclosure` | Legacy — only fires in modules with `go` < 1.22 (per-iteration loop vars since) |

Full list: `go tool vet help`.

---

## Step 3 — go fix {#step-3}

```bash
go fix -diff ./...
```

**Gate:** exit 0 → PASS. Gate on the exit code, not on visible diff output.
**On non-zero:** `[VERIFY:FIX_REQUIRED]` (ACTION) — continue. IMPLEMENTATION then runs:

```bash
go fix ./...
go fix -diff ./...    # re-check — overlapping fixes are applied one per run
```

Overlapping fixes on one expression (e.g. two nested `//go:fix inline` calls) are
partly skipped: stderr shows `fix: N of M fixes skipped (e.g. due to conflicts)` and
exit is non-zero even with no diff printed. Re-run apply at most twice; if the same
skip message persists, report the file and stop — do not loop.

Since Go 1.26, `go fix` runs the modernize analyzers (`any`, `rangeint`, `minmax`,
`mapsloop`, `slicescontains`, `stringscut`, `stringsseq`, `waitgroupgo`, `newexpr`,
`errorsastype`, `testingcontext`, `forvar`, `plusbuild`, `inline`, …). Generated code
often uses older idioms and will trip these. Fixes only apply where the `go` directive in
`go.mod` allows the newer feature.

Full fixer list: `go tool fix help`. One fixer only: `go fix -rangeint ./...`.

---

## Step 4 — Static Analysis {#step-4}

Run in order. Stop at first BLOCK-level finding.

### 4a — golangci-lint v2 (if available)

```bash
golangci-lint run ./...
golangci-lint fmt --diff ./...    # formatters (gofumpt, gci, goimports) — v2 split these out
```

| Finding category | Action |
|-----------------|--------|
| `errcheck`, `govet`, `staticcheck` (SA) | **BLOCK** — `[VERIFY:STATIC_FAIL]` |
| everything else (`unused`, `revive`, `godot`, staticcheck ST/S/QF …) | **WARN** — `[VERIFY:LINT_WARN]` |
| `fmt --diff` output | **INFO** — batch-fix at REFACTOR |
| linter crashed / bad config (exit ≥ 2) | **BLOCK** — `[VERIFY:LINT_ERROR]`, fix config |

**Config selection** — via `golangci-lint config path` (searches cwd → parents → `$HOME`):

| `config path` result | Script does |
|----------------------|-------------|
| exit 0 — project config found | Uses it; label shows `[config: <path>]` |
| exit 6 — no config anywhere | Uses `scripts/golangci.default.yml`; label shows `[config: skill default]` |
| exit 3 + `unsupported version` — v1 config | `[VERIFY:LINT_CONFIG_V1]` (ACTION) — IMPLEMENTATION runs `golangci-lint migrate`; staticcheck (4b) still runs |
| anything else — broken config | `[VERIFY:LINT_ERROR]` (BLOCK) |

The skill baseline maps `code_style.md` onto linters: `forbidigo` (no `fmt.Println` /
`log.Printf`), `wrapcheck` + `errorlint` (wrap errors, `errors.Is/As`), `sloglint`
(kebab-case keys), `depguard` (no testify / mock generators / third-party loggers),
`containedctx`, `gochecknoinits`, `gochecknoglobals`, `ireturn`, `thelper`, `gosec`,
`revive` `deep-exit`, `nolintlint`, plus `gofumpt` + `goimports` formatters.
All of these are WARN — only errcheck / govet / SA block. `gochecknoglobals` exempts
`analysis.Analyzer` vars (required by `go/analysis`).

The script always runs with `--uniq-by-line=false --max-issues-per-linter=0
--max-same-issues=0` (any config): by default golangci-lint shows one finding per line, so
a style finding could hide a blocking errcheck/govet/SA finding on the same line, and the
caps make counts wrong. VERIFY may therefore list more findings than the repo's CI output —
same linters and rules, just not de-duplicated or capped. Because the baseline is stricter
than golangci-lint defaults, VERIFY may flag things the repo's CI does not; the label makes
the source clear. A project config — even a minimal one — replaces it entirely (no merge).

**Module plugins:** if the module root has `.custom-gcl.yml`, the script runs the binary
built by `golangci-lint custom` (its `name`/`destination`, default `./custom-gcl`)
instead of `golangci-lint` — plain `golangci-lint` fails there with `plugin not found`.

| State | Result |
|-------|--------|
| Binary present | Used for `run` and `fmt`; label shows its name |
| `.custom-gcl.yml`, or any `.go` / `go.mod` / `go.sum` under a local `path:` plugin, newer than binary | `[VERIFY:LINT_PLUGIN_STALE]` (WARN) — rebuild; detail names the changed file |
| Binary missing | `[VERIFY:LINT_PLUGIN_MISSING]` (ACTION) — IMPLEMENTATION runs `golangci-lint custom`; staticcheck (4b) still runs if installed |

Plugins pinned by `version:` (no `path:`) are only checked against the config file.

**Classification:** the script writes golangci-lint JSON (`4a-lint.json`) and splits
issues by the `FromLinter` field — `errcheck`, `govet`, and `staticcheck` issues whose text
starts with `SA<n>:` block; everything else warns. Needs `python3` (run with `-I`). If it is
missing or the JSON is unreadable, the script falls back to matching `(linter)` suffixes in
the text output and says so in the label: `(text-parsed: <reason>)`.

Enable shadow via config (v2 layout):

```yaml
version: "2"
linters:
  settings:
    govet:
      enable: [shadow]
```

### 4b — staticcheck (fallback)

```bash
staticcheck ./...
```

`SA` category → `[VERIFY:STATIC_FAIL]` (BLOCK). `S`, `ST`, `QF` → WARN.
Neither tool installed → `[VERIFY:LINT_MISSING]` (WARN) — never reported as PASS.

### 4c — Custom analyzer (if project defines one)

```bash
go vet -vettool=$(which <project-analyzer>) ./...    # script: --vettool PATH
```

Any finding → `[VERIFY:CUSTOM_FAIL]` (BLOCK) — the project defined it to enforce a rule.
Check `./bin/`, `./.tools/`, `$(go env GOPATH)/bin/`, and `tool` lines in `go.mod`
(`go tool <name>`) before assuming absent.

### 4d — govulncheck {#step-4d}

```bash
govulncheck -format json ./...
```

Reports only vulnerabilities whose vulnerable **function is actually called** from the
checked packages (symbol-level reachability). Imported-but-not-called and required-only
findings stay in `4d-vuln.json` and are not reported.

| Finding | Level | Fix |
|---------|-------|-----|
| Called, in a dependency | **ACTION** `VULN_DEP` | IMPLEMENTATION upgrades the module to the fixed version shown |
| Called, in the standard library | **WARN** `VULN_STDLIB` | Upgrade the Go toolchain — outside the task, but record it in the PR |
| govulncheck failed (offline, DB unreachable) | **WARN** `VULN_ERROR` | Needs network access to `vuln.go.dev` |
| Not installed | INFO | `go install golang.org/x/vuln/cmd/govulncheck@latest` |

Each finding shows the ID, module@version, fixed version, summary, and one call path
from your code to the vulnerable function. Without python3 the script falls back to text
mode (exit 3 = called vulnerabilities) and reports them all as `VULN_DEP`, labelled
`text-parsed`.

---

## Step 5 — Tests {#step-5}

```bash
CGO_ENABLED=1 go test -race -count=1 -timeout=120s ./...    # script: --timeout DUR
```

`-race` requires `CGO_ENABLED=1` and a C toolchain. No C compiler →
`[VERIFY:RACE_UNAVAILABLE]` (BLOCK). Never silently drop `-race`.

**Shuffle:** tests run with `-shuffle=on` (random order) to expose tests that depend on
run order. On failure the findings start with a reproduce line per failing package:
`go test -race -count=1 -shuffle=<seed> <pkg>` (or `verify.sh --shuffle <seed>`). A test
that fails only for some seeds shares state with another test — fix the shared state.

**Gate:** exit 0 → PASS.
**On failure:** `[VERIFY:TEST_FAIL]` (BLOCK). Diagnose before fixing.
**On timeout:** `[VERIFY:TEST_TIMEOUT]` (BLOCK) — a test binary exceeded `--timeout`
(default 120s). Findings show the tests still running. Raise `--timeout` only for genuinely
slow suites; otherwise find the hang — never "fix" it with sleeps or retries.

**Diagnosis protocol:**

1. Failure in a test Claude wrote → verify test logic first, not just implementation.
   Do not weaken assertions to make a test pass.
2. Failure in a pre-existing test → treat as regression. Understand the contract the
   test encodes before touching either the test or the implementation.
3. `-race` reports a data race → `[VERIFY:RACE_FAIL]` (BLOCK). The findings show the
   two conflicting accesses and where each goroutine started. Fix synchronization —
   never add sleeps or retries.

For `go/analysis` analyzer tests:

```bash
go test ./... -run TestAnalyzer -v
```

---

## Step 6 — Fuzz (opt-in) {#step-6}

```bash
verify.sh --fuzz 10s       # each Fuzz* target, 10s each; also accepts 500x (iterations)
```

Runs only with `--fuzz`, and only when nothing earlier blocked. Every `Fuzz*` target in
scope gets its own `go test -run='^$' -fuzz='^Target$' -fuzztime=DUR` (Go fuzzes one
target per run), so cost is roughly DUR × targets.

Fuzzing writes failing inputs into `testdata/fuzz/` — so it runs in a temp copy-on-write
clone (same mechanism as Step 1b) and the real tree stays untouched. Failing inputs are
copied to `<log-dir>/fuzz-inputs/`.

**Gate:** all targets pass → PASS.
**On failure:** `[VERIFY:FUZZ_FAIL]` (BLOCK). Findings show the panic/failure, the saved
input, and where to copy it (`<pkg>/testdata/fuzz/<Target>/<id>`) so it becomes a permanent
regression case that plain `go test` replays.
**Cannot list or copy:** `[VERIFY:FUZZ_ERROR]` (WARN).

---

## Gate Summary {#gate-summary}

```
[Step 0]  go mod tidy -diff    → MOD_DRIFT        ACTION  continue
                               → TIDY_ERROR       WARN    continue (INFO for go.work siblings)
[Step 1]  go build             → BUILD_FAIL       FAIL    stop
[Step 1b] go generate (copy)   → GEN_STALE        ACTION  continue
                               → GEN_FAIL         WARN    continue
[Step 2]  go vet               → VET_FAIL         FAIL    stop
[Step 3]  go fix -diff         → FIX_REQUIRED     ACTION  continue
[Step 4]  errcheck/govet/SA    → STATIC_FAIL      FAIL    stop
          other lint           → LINT_WARN        WARN    continue
          no linter            → LINT_MISSING     WARN    continue
          v1 golangci config   → LINT_CONFIG_V1   ACTION  continue (4b runs)
          broken config        → LINT_ERROR       FAIL    stop
          plugin binary stale  → LINT_PLUGIN_STALE   WARN    continue
          plugin binary absent → LINT_PLUGIN_MISSING ACTION  continue (4b runs)
          custom analyzer      → CUSTOM_FAIL      FAIL    stop
[Step 4d] called vuln, dep     → VULN_DEP         ACTION  continue
          called vuln, stdlib  → VULN_STDLIB      WARN    continue
          govulncheck failed   → VULN_ERROR       WARN    continue
[Step 5]  go test -race        → TEST_FAIL        FAIL
          timeout exceeded     → TEST_TIMEOUT     FAIL
          data race            → RACE_FAIL        FAIL
          no C compiler        → RACE_UNAVAILABLE FAIL
[Step 6]  fuzz (opt-in)        → FUZZ_FAIL        FAIL
          cannot list/copy     → FUZZ_ERROR       WARN
```

Overall status = worst level: PASS < WARN < ACTION < FAIL.
`VERIFY:PASS` or `VERIFY:WARN` is the handoff token to REFACTOR/PR.
`ACTION` and `FAIL` both block commits until IMPLEMENTATION fixes and VERIFY re-runs.

---

## Output Format {#output-format}

```
[VERIFY] go-toolsmith pipeline (go1.27.3, go directive 1.27)
  [PASS] Step 0: mod tidy
  [PASS] Step 1: build
  [ACTION] Step 1b: generate — 1 generated file(s) stale — run go generate
  [PASS] Step 2: vet
  [ACTION] Step 3: fix — modernizations pending — run go fix
  [PASS] Step 4a: golangci-lint
  [INFO] Step 4a: fmt — formatting drift — batch at REFACTOR
  [PASS] Step 5: tests — 47 passed, 0 failed, race: clean
  [STATUS] VERIFY:ACTION — return to IMPLEMENTATION: VERIFY:GEN_STALE VERIFY:FIX_REQUIRED

Findings (first 20 lines each):
-- Step 1b: generate (<log-dir>/1b-generate-subset.diff)
  Files ./state_string.go and <generated>/state_string.go differ
-- Step 3: fix (<log-dir>/3-fix.log)
  ...unified diff...

Logs: <log-dir>
```
