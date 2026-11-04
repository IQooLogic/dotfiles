# slice

Keep up with code an agent writes, by never letting more than two minutes of review pile up at once.

Agentic coding produces diffs faster than a human reads them. The usual outcome is a 600-line change you approve because reviewing it properly would cost an hour — which means the agent is effectively unsupervised. `slice` inverts that: work is cut into changes small enough to review in **two minutes**, and a hard gate stops the next one from starting until you have reviewed the last.

> **Human-facing doc.** The agent never loads this file. It reads `SKILL.md` and the two references it points at.

## Contents

- [Setting it up](#setting-it-up) · [installing](#installing) · [by hand](#by-hand-if-you-would-rather) · [verifying](#verify-the-install)
- [Parts](#parts)
- [The loop](#the-loop)
- [Slice status](#slice-status)
- [What makes a slice](#what-makes-a-slice) · [one package, by default](#one-package-by-default)
- [The gate](#the-gate) · [getting a question wrong](#getting-a-question-wrong)
- [The reports](#the-reports) · [estimates are guesses](#estimates-are-guesses) · [blast radius](#blast-radius-both-halves) · [where they go](#where-they-go)
- [The ledger](#the-ledger) · [growth and cleanup](#growth-and-cleanup)
- [Enforcement](#enforcement) · [the announcement](#the-announcement)
- [Closing and resuming](#closing-and-resuming) · [compaction](#compaction-is-the-same-event)
- [A worked example](#a-worked-example)
- [Exits](#exits)
- [Limits](#limits)
- [Troubleshooting](#troubleshooting)
- [Verified behavior](#verified-behavior)

## Setting it up

Needs Claude Code and `python3` on `PATH`. Nothing else — no npm, no packages.

One optional companion: if the [`commit`](../commit/SKILL.md) skill is installed, step 6 uses it to write each slice's commit header. Without it the agent falls back to the commit convention in `CLAUDE.md`, and nothing else changes.

Pick an install shape first, because it decides where the files go:

```mermaid
flowchart TD
    Q{"who should the<br/>gate apply to?"}
    Q -- "just me, in every repo I work in" --> A["Personal install<br/><br/>~/.claude/skills/slice/<br/>~/.claude/hooks/slice-gate.py<br/>~/.claude/settings.json"]
    Q -- "everyone who clones this repo" --> B["Repo install<br/><br/>&lt;repo&gt;/.claude/skills/slice/<br/>&lt;repo&gt;/.claude/hooks/slice-gate.py<br/>&lt;repo&gt;/.claude/settings.json"]

    A --> A1["applies everywhere,<br/>invisible to colleagues"]
    B --> B1["committed to git,<br/>arrives with a clone,<br/>reviewed like any other change"]

    style A fill:#1e3a5f,stroke:#3b82f6,color:#fff
    style B fill:#14532d,stroke:#16a34a,color:#fff
```

**For colleagues, use the repo install.** It travels with a `git clone`, so nobody has to follow instructions, and changes to the gate go through code review like anything else.

### Installing

`install.sh` does both shapes. It sits next to this file, in whatever copy of the skill you already have — a colleague's repo, a clone, your own `~/.claude`:

```bash
cd /path/to/the/repo/you/want/gated
/path/to/skills/slice/install.sh --repo         # gate this repo, for everyone who clones it

/path/to/skills/slice/install.sh --personal     # gate every repo you work in, just for you
```

**The shape is a required argument, not a default.** The flowchart above is a real decision and the script will not make it for you.

Pass `-n` first if you want to see the plan before it writes anything:

```bash
./install.sh --repo -n
```

What it does, in the order it reports:

| Step | What happens |
| --- | --- |
| Destination | `--repo` resolves the repo root via `git rev-parse` and **refuses to run from a subdirectory** — a `.claude/` below the root would leave the gate reading a ledger nothing else writes. `--personal` goes to `~/.claude` |
| Skill | Copies `skills/slice/` into place. An upgrade **replaces** the directory rather than merging, so a file dropped from a later version does not linger — and refuses if what is there holds no `SKILL.md`, rather than deleting a directory it cannot identify |
| Hook | Copies `slice-gate.py` and makes it executable |
| Registration | Appends both hook entries to `settings.json`, backing up the previous file to `settings.json.bak-<n>` first. `--repo` registers `$CLAUDE_PROJECT_DIR/.claude/hooks/slice-gate.py`, which resolves on every machine that clones the repo; `--personal` registers the absolute path under your home directory |
| Git, `--repo` only | Appends `.claude/slices.json` to `.gitignore`, and names the archive decision below without making it |

Two properties worth relying on:

**It is idempotent.** Rerunning it is how you upgrade. An already-registered hook is left alone rather than duplicated — matched on the script name, so a personal-shaped entry is still recognised when you later install into a repo.

**It refuses rather than guesses.** A `settings.json` that does not parse, or whose `hooks` is not an object, stops step 4 with a non-zero exit and the file untouched. Merging into a file it cannot read would mean rewriting it from scratch and losing every setting in it. Exit code is the number of failed steps.

For a repo install, commit `.claude/skills/slice/`, `.claude/hooks/slice-gate.py` and `.claude/settings.json`. Colleagues then need only: pull, restart Claude Code, run `/slice`.

`.claude/slices-archive/` is the one decision the script deliberately leaves open — leave it out of `.gitignore` to keep the review trail in shared history, or add it to keep the trail local. Both are reasonable; see [the archive](#the-archive) for the one team consideration worth weighing first.

### By hand, if you would rather

Nothing in the script is magic, and reading what it will do to a shared `settings.json` before running it is fair. The repo install is four commands, from the root of the repo you want gated:

```bash
SRC=~/.claude                      # where you already have it installed
mkdir -p .claude/skills .claude/hooks
cp -r "$SRC/skills/slice" .claude/skills/
cp "$SRC/hooks/slice-gate.py" .claude/hooks/
chmod +x .claude/hooks/slice-gate.py
printf '.claude/slices.json\n' >> .gitignore
```

Then register both hooks in `<repo>/.claude/settings.json`. `$CLAUDE_PROJECT_DIR` expands to the repo root, so the paths work on every machine:

```json
{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Edit|Write|NotebookEdit|MultiEdit",
        "hooks": [
          {
            "type": "command",
            "command": "$CLAUDE_PROJECT_DIR/.claude/hooks/slice-gate.py"
          }
        ]
      }
    ],
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "$CLAUDE_PROJECT_DIR/.claude/hooks/slice-gate.py"
          }
        ]
      }
    ]
  }
}
```

The personal install is the same with `~/.claude/skills/` and `~/.claude/hooks/` as the destinations, and `~/.claude/hooks/slice-gate.py` as the command in `~/.claude/settings.json`. The hook finds `SKILL.md` next to itself or under `~/.claude/skills/slice/`, so either install shape works without editing the script.

**If `settings.json` already has hooks:** `hooks` is an object keyed by event, and each event holds an **array**. Append to the arrays rather than replacing them — dropping an existing entry silently disables someone's hook, which is the mistake `install.sh` exists to make impossible:

```jsonc
{
  "hooks": {
    "PreToolUse": [
      { "matcher": "Bash", "hooks": [ /* their existing hook, untouched */ ] },
      {
        "matcher": "Edit|Write|NotebookEdit|MultiEdit",
        "hooks": [{ "type": "command", "command": "$CLAUDE_PROJECT_DIR/.claude/hooks/slice-gate.py" }]
      }
    ]
  }
}
```

### Verify the install

Hooks load at startup, so **restart Claude Code**. `install.sh` deliberately stops short of verifying its own work for that reason — a verify run before the restart fails confusingly, so it ends by pointing here instead. Then confirm registration with `/hooks`, and check behavior with the bundled script:

```bash
.claude/skills/slice/verify-install.sh        # repo install
~/.claude/skills/slice/verify-install.sh      # personal install
```

It runs 50 checks against a throwaway git repo and a throwaway git worktree in `mktemp -d`, and touches nothing else — the count moves with your install, since two of them are spent per `settings.json` it finds: files present, both hooks registered, then the gate actually blocking an unapproved slice plan and an `awaiting-review` slice, announcing both at `SessionStart`, still announcing a task whose slices are merely `pending`, leaving other repos alone, still allowing writes to the ledger, its archive and the report paths the ledger names — while denying a report path it does not — going quiet on `paused: true`, saying nothing about a finished task, staying inert with no ledger, complaining without blocking on malformed JSON, denying rather than going quiet on a slice status the loop does not define, keeping the abandon path's recorded report writable while the gate is still armed, and — in a real `git worktree`, where `.git` is a file — not being gated by an unrelated ledger in an ancestor directory. Exit code is the number of failures.

Six sections, 50 `ok` lines. Trimmed below to 30 of them: sections 2 and 3 and three runs inside section 5 are elided at the `…` marks. Every line shown is the script's own wording, with `/home/you/` standing in for whatever your paths actually are:

```
1. locating the hook script
  ok   hook at /home/you/.claude/hooks/slice-gate.py
  ok   hook is executable
…
4. checking hook registration
  ok   PreToolUse registered in /home/you/.claude/settings.json
  ok   SessionStart registered in /home/you/.claude/settings.json
  ok   hook registration read from settings.json
  ok   an unregistered hook makes the scan exit non-zero
  ok   an unregistered hook yields a counted failure per event
  ok   a malformed hooks array gets a verdict, not a traceback
  ok   a correctly registered settings.json scans clean
5. exercising the gate in a throwaway repo
  ok   edits blocked while the slice plan is unacknowledged
  ok   SessionStart announces an unacknowledged plan
  ok   the recorded plan report stays writable
  ok   an unrecorded report path is not exempt
  ok   a missing plan_report blocks like an unacknowledged one
  ok   edits blocked while a slice awaits review
  ok   SessionStart announces the active ledger
  ok   a gate in one repo leaves other repos alone
…
  ok   paused: true disarms both blocks
  ok   reviewed slices do not block
  ok   a finished ledger announces nothing
…
  ok   a typo'd slice status denies instead of disarming the gate
  ok   a typo'd slice status complains on stderr
  ok   the ledger stays writable so a bad status can be fixed
  ok   a slice with no status at all denies
  ok   the abandon path's recorded report stays writable while armed
…
  ok   a report recorded outside the sanctioned locations is not exempt
  ok   a recorded path that climbs back out of docs/ is not exempt
  ok   the slice-reports fallback location stays writable
6. exercising the gate in a git worktree
  ok   a worktree is not gated by an unrelated ancestor ledger
  ok   the ordinary-repo control is silent too

all checks passed. Restart Claude Code, then run: /slice <a small task>
```

If the hook lives somewhere unusual, point the script at it: `SLICE_HOOK=/path/to/slice-gate.py ./verify-install.sh`.

### What to tell a colleague

> This repo gates agent edits on review. Run `/slice <task>` instead of asking for the change directly. First you get a plan in your browser — the steps it intends, every file it will touch with an estimated line count, and what it affects without touching; nothing is built until you approve it. Then one small change at a time with a summary card and up to three questions; answer them and the next one starts. It works on a branch of its own and commits each slice separately, so nothing lands on your working branch and `git log` reads back as the review trail. At the end you get a second page: what it estimated against what it actually cost. Nothing else is needed — it's already installed.

Two things worth saying out loud when you introduce it: **you cannot fail it** — the questions are decisions, not a test — and **`"paused": true` in `.claude/slices.json`** is the escape hatch when someone needs to work unsupervised for an hour.

### Uninstall

Remove the two hook entries from `settings.json`, delete `slice-gate.py` and the skill directory. Any leftover `.claude/slices.json` becomes inert the moment the hooks are gone. There is no `install.sh --uninstall`: removing two array entries is not something worth trusting a script to do to a settings file you may have edited since, and `settings.json.bak-1` from the install is still sitting there if you would rather go back to it wholesale.

## Parts

Four pieces: a process, a state file, two hooks, and two reports. The process is prompt text the agent can drift away from; the state file and the hooks are what survive drift, and the reports are what the state file looks like to a human.

```mermaid
flowchart TB
    subgraph process["Process — prompt text"]
        SK["SKILL.md<br/>the 8-step loop"]
        SL["SLICING.md<br/>diff budget, how to cut"]
        GA["GATE.md<br/>card format, questions"]
        RP["REPORTS.md<br/>estimates, blast radius,<br/>where reports go"]
        SK --> SL
        SK --> GA
        SK --> RP
    end

    subgraph state["State — survives restarts"]
        LG[".claude/slices.json<br/>the ledger"]
    end

    subgraph out["Output — for you, in a browser"]
        PL["slice plan<br/>step 1, before any edit"]
        CL["slice report<br/>step 7, after the last review"]
    end

    subgraph enforce["Enforcement — outside the agent"]
        PT["PreToolUse hook<br/>denies edits while gated"]
        SS["SessionStart hook<br/>announces an unfinished task"]
    end

    SK -- "reads and writes" --> LG
    LG -- "rendered as" --> PL
    LG -- "rendered as" --> CL
    LG -- "read by" --> PT
    LG -- "read by" --> SS
    PT -. "blocks Edit / Write" .-> SK
    SS -. "injects resume notice" .-> SK
```

| Path | Role |
| --- | --- |
| `~/.claude/skills/slice/SKILL.md` | The loop. User-invoked, so it costs no context until you type `/slice` |
| `~/.claude/skills/slice/SLICING.md` | The diff budget, the mechanical/behavior cut, what counts as one package per language, cutting recipes |
| `~/.claude/skills/slice/GATE.md` | The slice card, the three questions, the rejection and re-gate paths |
| `~/.claude/skills/slice/REPORTS.md` | The two reports: how line estimates are derived, what a blast radius includes, where the files land |
| `~/.claude/skills/slice/assets/plan-report.html` | Template for the slice plan |
| `~/.claude/skills/slice/assets/close-report.html` | Template for the closing slice report |
| `~/.claude/skills/slice/README.md` | This file. Human-facing; the agent never loads it |
| `~/.claude/skills/slice/install.sh` | Both install shapes: copies the files, merges the two hook entries into `settings.json` without disturbing what is there. Idempotent |
| `~/.claude/skills/slice/verify-install.sh` | 50 checks against a throwaway repo, for confirming an install |
| `~/.claude/hooks/slice-gate.py` | Both hooks — one script, branching on `hook_event_name` |
| `~/.claude/settings.json` | Registers the script on `PreToolUse` and `SessionStart` |
| `<repo>/.claude/slices.json` | The ledger, per repo, created when you start a task |
| `<repo>/.claude/slices-archive/` | Finished ledgers, kept as a review trail |
| `<repo>/docs/plans/*-slice-plan.html` | The plan you approve before anything is built. `.claude/slice-reports/` where the repo has no `docs/` tree |
| `<repo>/docs/notes/*-slice-report.html` | The closing report: estimate against actual, every verdict, every lesson |

Invoke with `/slice <the task, plan, phase, feature, or bug>`.

## The loop

```mermaid
flowchart TD
    START(["/slice &lt;task&gt;"]) --> S0

    S0{{"0 · Resume<br/>ledger already exists?"}}
    S0 -- "no ledger" --> S1
    S0 -- "found one" --> RECON["reconcile against git,<br/>report, route"]

    S1["1 · Cut the slice list<br/>estimate each slice from evidence,<br/>write ledger, all pending"]
    S1 --> PLAN["render the slice plan,<br/>open it in the browser"]
    PLAN --> APPROVE{"user approves<br/>the plan?"}
    APPROVE -- "re-cut" --> S1
    APPROVE -- "yes" --> BRANCH["acknowledged: true — edits unblock.<br/>cut slice/&lt;task&gt;, record it"]
    BRANCH --> S2

    S2["2 · Claim a slice<br/>record base_ref, set in-progress"]
    S2 --> S3["3 · Build it<br/>implement, verify, measure diff"]

    S3 --> BUDGET{"inside the<br/>diff budget?"}
    BUDGET -- "no — park the excess<br/>as new slices" --> S3
    BUDGET -- "yes" --> S4

    S4["4 · Arm the gate<br/>persist card + questions,<br/>set awaiting-review"]
    S4 --> S5["5 · Gate<br/>ask 1 or 3 questions.<br/>Turn ends."]

    S5 --> S6{"6 · Settle"}
    S6 -- "approved" --> COMMIT["commit the slice alone via /commit,<br/>[slice n/m] in the header,<br/>record sha, set reviewed"]
    S6 -- "rejected, or an answer<br/>contradicting the diff" --> LESSON["record lesson,<br/>set in-progress,<br/>fix or revert — user's call"]
    LESSON --> S4

    COMMIT --> TRAIL["append one line to trail"]
    TRAIL --> MORE{"slices left?"}
    MORE -- "yes" --> S2
    MORE -- "no" --> S7["7 · Close<br/>render the slice report,<br/>open it, archive the ledger"]
    S7 --> DONE(["done"])

    RECON --> S2
    RECON --> S3
    RECON --> S5
    RECON --> S7
    RECON --> PLAN

    style S5 fill:#7c2d12,stroke:#ea580c,color:#fff
    style S4 fill:#713f12,stroke:#ca8a04,color:#fff
    style PLAN fill:#713f12,stroke:#ca8a04,color:#fff
    style LESSON fill:#7f1d1d,stroke:#dc2626,color:#fff
```

Every step ends on a stated condition — "done when every touched file is syntactically valid, the slice is as verified as its intent allows, and the diff sits inside the budget" — so the agent can tell finished from nearly-finished. Vague endings are what let an agent declare a step complete because it is bored of it.

## Slice status

One slice at a time holds a live status. The rest wait as `pending`.

```mermaid
stateDiagram-v2
    [*] --> pending: step 1 cuts the list
    pending --> in_progress: step 2 claims it, base_ref recorded
    in_progress --> awaiting_review: step 4 arms the gate, card and questions persisted
    awaiting_review --> reviewed: step 6 approved, committed, sha recorded
    awaiting_review --> in_progress: step 6 rejected, lesson recorded
    awaiting_review --> in_progress: step 6 directed, no lesson
    in_progress --> pending: step 0 found the work gone
    reviewed --> [*]

    note right of awaiting_review
        Edits are DENIED here.
        The only state the
        PreToolUse hook blocks.
    end note
```

Those four are the whole vocabulary, and the `PreToolUse` hook denies every edit on anything else — a typo in that string used to disarm the gate silently, so now it stops the loop instead. The **task** carries a status of its own in `task_status`, sharing none of those four words: `open`, then `complete` or `abandoned`. It exists so the closing report can say which of those two pages it is, and no hook reads it.

Both edges back to `in-progress` are deliberate: they disarm the gate so the agent can do the rework you asked for. The gate stops the agent from *proceeding*, not from *reworking*. A slice that goes back returns to a **narrower** gate — only what moved gets asked about again, so answers you have already given stay given.

## What makes a slice

A change fits two minutes of human review when all of these hold:

| Rule | Threshold |
| --- | --- |
| Changed lines | ~80, ignoring lockfiles, generated code, golden files, vendored trees |
| Files touched | 3 or fewer |
| Conceptual changes | exactly one — the intent is one sentence with no "and" |
| Packages touched | one, by default, on a behavior slice — departures named on the card. Mechanical slices are unbounded here |
| Syntax | every touched file parses — the one rule with no exemptions |
| State | green: it builds, its tests pass. Two exemptions only: **red** on exactly the assertion a test-first slice exists to prove, and a types-signatures-and-stubs slice that cannot compile until a later slice lands |
| Reverting it | puts the tree back as the slice found it |

Measured **before** you are shown anything. A diff over budget is not a slice yet, so the agent parks the excess as new slices rather than apologising for a 400-line diff.

### The cut that matters most

Mixing mechanical rearrangement with semantic change is what makes agentic diffs unreviewable:

```
ONE SLICE, 200 lines                    TWO SLICES
├─ 190 lines renaming Handler           slice 4 · mechanical
│  → RequestHandler across 6 files      └─ 190 lines of rename
└─ 10 lines: new retry on timeout          reviewed in ~15s: "is this mechanical? yes"

You must read all 200 to find the 10.  slice 5 · behavior
~10 minutes.                            └─ 10 lines of retry logic
                                           reviewed properly. ~90s.
```

So every slice is one tier or the other:

- **mechanical** — the same program, differently arranged. Renames, moves, extractions, signature threading, import churn, formatting, generated-file refresh, test-only additions, docs. Reviewed by confirming it *is* mechanical.
- **behavior** — the program now does something new. Reviewed line by line.

When a change needs both, the mechanical part goes first, in its own slice.

Some changes are always behavior tier however small the diff: error handling and its absence, auth and authz, data migrations and schema change, concurrency and locking, money and time arithmetic, external API contracts and their serialisation, retries and timeouts, deletion of code or data, and anything a recorded lesson already named.

### One package, by default

A behavior slice's files should share one package. Not because a package is a convenient size, but because it rules out one specific diff: the owning change welded to its consumers. You change a signature in `internal/parse` and fix six call sites in `cmd/` in the same slice — three files, sixty lines, inside every other threshold on the table — and your two minutes go on the six boring hunks instead of the one that matters.

Reviewing inside one package means loading one set of invariants. Spanning two means holding both *and* the interface between them, which is where the risk actually lives. The other half of the gain is knowing that before you open the diff: today a 70-line behavior slice might be one context or three, and you cannot tell until you are already in it.

It is a default rather than a wall, because the hard version costs more than it saves. A rename spans every consumer by definition; forcing it into one-package steps leaves the tree broken between them for nothing, since a mechanical diff is read by pattern and package count is not what makes it expensive.

- **behavior slice** — one package. Where it genuinely will not cut apart, the card adds a `Packages` line naming them and why.
- **mechanical slice** — unbounded. Held by the line and file caps instead.

The trade to know about: this makes more slices, so more gates. Load per slice falls, number of interruptions rises. It pays for behavior review, which does not amortise across a bigger diff, and would not pay for mechanical review, which does.

What counts as one package, per language:

| Language | The unit | Why, and what to watch |
| --- | --- | --- |
| Go | the directory | enforced. `foo` and `foo_test` in one directory count as one |
| Odin | the directory | enforced — `@(private)` is package-scoped and subdirectories are separate packages, so Go's rule transfers whole |
| Java, Kotlin | the directory-package, softly · the build module, hard | Java packages are finer-grained than Go's, so `service` plus `dto` is often genuinely one change. Crossing a Gradle or Maven module is re-cut rather than justified — Kotlin's `internal` is module-scoped, so that is where encapsulation lives |
| Python | the importable package | nothing is enforced and `_` is advisory. The distribution — a subproject with its own `pyproject.toml` — is the hard boundary |
| Elixir | the context: `lib/app/accounts.ex` plus everything under `lib/app/accounts/` | a context is already built to be an encapsulation boundary, and `defp` is the only visibility Elixir enforces. The OTP app is hard: umbrella `apps/*` are never one slice. `lib/app/` → `lib/app_web/` is the seam this default exists to cut on |
| Rust | the top-level module under `src/` | the crate is the visibility root but usually the whole project, so it constrains nothing |
| Zig | the directory | no intra-project package system to constrain on; the file cap does the work |

For anything not listed: the smallest unit the language enforces visibility across, or the directory mirroring the import path where it enforces none. Two rules hold everywhere — a package's tests belong to it wherever the build system keeps them, so a mirrored `test/` tree is not a second package; and a re-export surface (`__init__.py`, `mod.rs`, a context facade) belongs to the wiring slice rather than the slice that owns the change.

## The gate

### The card

Reading a cold diff takes ten minutes. Reading one that tells you where to look takes ninety seconds. Every gate opens with a card in this shape:

```
Slice 3/7 · behavior · store refresh tokens hashed
Files      internal/auth/token.go, internal/auth/token_test.go (+62 −14)
Verified   go build ./... · go vet · go test -race ./internal/auth (12 pass)
Guessed    used SHA-256 over bcrypt — these are high-entropy random tokens,
           so I read the cost of bcrypt as unjustified
Not done   existing plaintext rows are untouched; slice 5 migrates them
Risk       token.go:47 — the lookup now hashes before comparing, so any caller
           still passing a pre-hashed value silently misses
```

`Guessed` and `Risk` carry the load. A behavior card that leaves either blank is not finished — and it is a signal the slice was cut badly, not that the gate is too weak.

A behavior slice that spans packages adds one more line, so a multi-package diff reaches you as a decision rather than as an oversight you have to rule out yourself:

```
Packages   internal/auth + internal/session — the token's lifetime is written
           in one and read in the other; splitting leaves neither side green
```

`Verified` is what keeps the two state exemptions honest. A slice that does not compile says so on that line, names what is missing, and names the slice that supplies it:

```
Verified   parses (gofmt -e) · does not build yet — tokenStore has no
           implementation until slice 2; no tests run
```

So an intended gap never arrives looking like a mistake you have to go and chase.

### The questions

A quiz the agent writes about its own code and then grades has three failure modes: it tests recall rather than judgment, the agent grades generously, and you learn to rubber-stamp. So the questions are built so that **every answer changes what happens next** — a lazy answer costs you immediately, because wrong code gets built on top of it.

```mermaid
flowchart LR
    T{"slice tier"}

    T -- mechanical --> M["1 question<br/><br/>Is this mechanical<br/>as described?"]
    M -- "yes" --> PASS(["approved"])
    M -- "no, something changed" --> PROMOTE["promote to behavior tier"]
    PROMOTE --> B

    T -- behavior --> B["3 questions,<br/>one AskUserQuestion call"]
    B --> Q1["1 · Decision<br/>a choice made without knowing<br/>your preference, with its<br/>alternative and the reason"]
    B --> Q2["2 · Blast radius<br/>what else this touches,<br/>and what was done about it"]
    B --> Q3["3 · Verifiable<br/>one fact visible only in the diff,<br/>where the obvious guess is wrong"]

    Q1 --> J{"answers"}
    Q2 --> J
    Q3 --> J
    J -- "agree, and #3 matches the diff" --> PASS
    J -- "you disagree with a choice" --> REJ(["rejected → lesson"])
    J -- "keep it, but do more in this slice" --> DIR(["directed → narrow re-gate"])
    J -- "#3 mismatches" --> DIV["divergence:<br/>code and expectation differ"]
    DIV --> WHICH{"which one<br/>is wrong?"}
    WHICH -- "the code" --> REJ
    WHICH -- "the expectation,<br/>code is what you want" --> PASS2(["approved → note"])
    WHICH -- "the expectation, but you<br/>want what you expected" --> REJ

    style REJ fill:#7f1d1d,stroke:#dc2626,color:#fff
    style DIR fill:#1e3a8a,stroke:#3b82f6,color:#fff
    style PASS fill:#14532d,stroke:#16a34a,color:#fff
    style PASS2 fill:#14532d,stroke:#16a34a,color:#fff
    style DIV fill:#713f12,stroke:#ca8a04,color:#fff
```

Worked example of the three:

1. **Decision** — "I used a mutex over a channel here because writes are rare. Keep it?" → keep / switch.
2. **Blast radius** — "`Parse` changed shape; three callers still use the old signature behind an adapter. Update them now, or next slice?" This is also where consumers left out by the one-package default get named — a contract whose call sites are not in the diff is one you would otherwise have to imagine.
3. **Verifiable** — "On empty input this returns —?" → the truth, plus two plausible alternatives drawn from what the code could have done.

Where a slice offers no genuine decision, question 1 becomes a second verifiable question rather than a fabricated choice. The same substitution applies when two of the three would lead to the *same* edit — the agent names the edit each answer produces before asking, and collapses a pair that turns out to be one question wearing two hats.

### Three ways an answer lands

Not every answer is a verdict on the code. There are three outcomes, and the distinction is what gets recorded:

| Your answer | What it is | Recorded as |
| --- | --- | --- |
| Agreement, and #3 matches | **Approved** — committed, next slice starts | the commit sha |
| "Do it the other way instead" | **Rejected** — something to do *differently* | `lessons` |
| "Keep it, and also do X here" | **Directed** — something to do *as well* | nothing |

The middle row and the bottom row both send the slice back to `in-progress`, but only rejection records a lesson: a direction found nothing wrong, so there is nothing for later slices to avoid. Answering "update those callers now" to the blast-radius question is the usual way this happens.

If what you ask for is too big to belong in this slice, it becomes a **new slice** instead, and the agent tells you the list grew and why.

### Getting a question wrong

Only question 3 has an answer to get wrong. Questions 1 and 2 ask for a preference and a decision — disagreeing with what the slice did is a **rejection**, not an error, and it is the gate working exactly as intended.

Question 3 is checked against the diff exactly, so there is nothing mushy for the agent to be generous about. But a mismatch does not establish that the code is broken. It establishes that **the code and your model of it have diverged**, and either one can be the thing that is wrong:

| Which diverged | Outcome | Recorded as |
| --- | --- | --- |
| The code is wrong | Rejected. Fix in place or revert — your call | `lessons` |
| The code is right, your expectation was stale | **Approved** and committed. Nothing was rejected | `notes` |
| The code is right, but you want the behaviour you expected | Rejected, with that behaviour as the instruction | `lessons` |

So the agent states what the code actually does and asks which case it is, rather than assuming you were wrong. The middle row is the common one and it is not a failure — the gate earned its keep by surfacing the gap before slices 4, 5 and 6 were built on a belief that did not hold.

What does **not** happen: no score, no tally, no lockout beyond the gate that was already there, and no record about you. Everything persisted describes the code.

**On re-gating.** A slice that comes back arrives at a narrower gate. The agent shows only what moved since you last saw it and asks only about that — usually one question. Answers that still hold are kept in the ledger, so a restart does not re-ask them; a settled question returns only if the rework touched what it was about.

**On repeated rejection.** A slice rejected twice is usually a slicing failure rather than a coding one — it is carrying more than one decision, so each fix disturbs the other. The agent stops re-gating it at that point and offers to cut it smaller instead of grinding.

### Lessons and notes

A rejection records what you said into the ledger's top-level `lessons`, and lessons bind every later slice. A lesson naming a *class* of mistake also moves that class onto the always-behavior list for the rest of the task — so correcting the agent once tightens the gate around that mistake for the remainder.

`notes` are the quieter counterpart: a divergence that turned out to be yours, recorded because it is worth knowing the code surprised you there, but binding nothing and read by no step.

Neither grows without bound — see [growth and cleanup](#growth-and-cleanup).

## The reports

Two self-contained HTML pages, opened in your browser, rendered from the ledger and nowhere else.

| | Slice plan | Slice report |
| --- | --- | --- |
| When | step 1, before a single file is touched | step 7, after the last slice is reviewed |
| Answers | what will change, where, how much, and what it reaches without changing | what changed, and where the plan was wrong |
| Blocks anything | **yes** — every edit in the repo is denied until you approve it | no |

**The plan is the one thing in the loop you are made to look at.** Everything else is a question you can answer in fifteen seconds; the plan is where a bad cut is cheapest to fix, and where the agent's reading of the blast radius is either right or visibly wrong. So `plan_report.acknowledged` sits in the ledger at `false`, the `PreToolUse` hook denies every edit while it is, and only your approval flips it. Reading cannot be enforced. Editing can be withheld, and that is the strongest honest version of "read this first".

It carries a summary, the slice list in dependency order with a per-file line estimate, and both halves of the blast radius. The closing report then answers the same page: estimate against actual per slice, the whole gate trail, every lesson and where it went, what the plan never saw, and the real `git diff --numstat` for the branch.

**The plan names no branch, and that is on purpose.** The task's branch is cut *after* you approve the plan — cutting one for a plan you then reject would leave a litter branch behind for nothing — so at the moment the page is written there is no branch to name. What it names instead is `Cut off: <base branch>`, which is true when written, still true later, and the thing you actually want to know. The plan is written exactly twice: once for you to approve, and once the moment you approve it, so its status field reads `approved` rather than freezing on `awaiting approval` forever. Nothing else on the page can have changed in between — the list being re-rendered is the list you just approved.

### Estimates are guesses

Every line count in the plan is produced before the code exists, and a fabricated number inside a document about honesty would be the worst thing this skill could ship. Three things keep it straight:

- **Each estimate carries the evidence it came from** — `rg -c` call-site counts, the measured length of what moves, a comparable function in the same file — printed under the intent as `est. from`. An estimate you cannot trace is one you should not trust.
- **Ranges, not points.** Countable work gets a tight range; inferred work gets a wide one. `unknown` is allowed, with its reason, and beats a confident number.
- **The closing report grades them.** Estimate against actual, per slice, with the over-runs coloured. That turns the plan's guesses into a calibration record rather than a claim — and it is why the plan is deliberately **not** refreshed as slices land. A plan edited to match reality can never be wrong, and can never teach you anything either.

The page says as much in a banner at the top, so nobody reads a range as a measurement.

### Blast radius, both halves

The files that change are the smaller half, and the half a diff would have shown you anyway. The plan's second table is the one worth the page: **files this task affects without editing** — callers left on the far side of a package seam, exported surface whose contract moves under a consumer, tests exercising changed behavior that no slice updates, generated output about to drift.

Each row says how the task reaches it and which slice handles it. `not planned` is a legitimate answer and the most important row on the page: it is the seam between "the branch works" and "the branch is finished", and you are the one who decides whether that is acceptable. These are the same consequences the gate's blast-radius question raises slice by slice — putting them up front is what stops the third slice's answer from being a surprise.

### Where they go

In a repo whose `docs/` tree follows [`docs-convention`](../docs-convention/SKILL.md):

```
docs/plans/YYYYMMDD_<slug>-slice-plan.html      the plan
docs/notes/YYYYMMDD_<slug>-slice-report.html    the outcome
```

Each gets a row in `docs/index.md`. A plan is a plan and a report is a record, which is why they land in different directories — and HTML carries no YAML front matter, so the convention's `status` and `date` live in the page's meta strip, the same accommodation `weekly-changelog` makes.

**In a repo with no such tree, both go to `.claude/slice-reports/`.** The convention applies only where it already exists, and a skill that invents a `docs/` structure to hold its own output is worse than one that writes beside the ledger. Nothing else changes.

The agent tries `xdg-open`, then `open`, then `wslview`, backgrounded, and prints the `file://` URL either way — so a headless shell or an SSH session hands you a path rather than pretending a window appeared.

## The ledger

`.claude/slices.json` at the repo root. The single source of truth, and the reason a restart is survivable.

```json
{
  "task": "hash refresh tokens at rest",
  "task_status": "open",
  "base_branch": "main",
  "branch": "slice/hash-refresh-tokens-at-rest",
  "paused": false,
  "plan_report": { "path": "docs/plans/20260731_hash-refresh-tokens-at-rest-slice-plan.html", "acknowledged": true },
  "close_report": null,
  "lessons": [
    { "from_slice": 3, "lesson": "callers treat an empty token as a cache miss, so return a sentinel error rather than an empty string", "fate": null }
  ],
  "trail": [
    { "slice": 1, "verdict": "approved", "actual": "+38 -12", "commit": "4f5e6d7" },
    { "slice": 3, "verdict": "rejected", "note": "returned an empty string where callers need a sentinel" }
  ],
  "drift": [
    { "kind": "parked", "text": "migrate the plaintext rows already in the table", "src": "slice 3's diff came in over budget" }
  ],
  "slices": [
    {
      "id": 3,
      "intent": "store refresh tokens hashed",
      "tier": "behavior",
      "files": [
        { "path": "internal/auth/token.go", "est": "40-50", "note": "hash on write, hash on lookup" },
        { "path": "internal/auth/token_test.go", "est": "10-15", "note": "covers both paths" }
      ],
      "basis": "4 call sites (rg tokenStore); token.go is 180 lines",
      "untouched": [
        { "path": "cmd/serve/main.go", "reason": "constructs the store", "handled_by": 5 }
      ],
      "depends_on": [1, 2],
      "status": "awaiting-review",
      "base_ref": "a1b2c3d",
      "card": "Slice 3/7 · behavior · store refresh tokens hashed\nFiles ...",
      "gate": {
        "questions": ["SHA-256 over bcrypt — keep?", "...", "..."],
        "verifiable_answer": "returns ErrEmptyToken",
        "settled": []
      },
      "commit": null,
      "notes": []
    }
  ]
}
```

Some fields exist purely so a later session can pick up where this one stopped; the rest exist so the two reports have something true to render.

| Field | Why it is persisted rather than merely said |
| --- | --- |
| `task_status` | `open`, then `complete` at step 7 or `abandoned` on the abandon path. It is what the closing report's status reads, and it shares no value with a slice's `status` on purpose — those four are validated by the hook, and an overlapping word would tie one field's vocabulary to the other's |
| `base_branch` | The branch HEAD was on when step 1 started, recorded before the plan is written. The task's own branch is cut *after* you approve the plan, so this is the only branch name that is true at plan time — and it is what `git merge-base` needs at step 7 |
| `branch` | The branch cut at the end of step 1, which every slice commits onto; `null` until then. Step 0 confirms the tree is on it before trusting anything else in the file, since a branch switch between sessions quietly changes what "the diff" refers to — and reads `null` as "this task never got past step 1" |
| `base_ref` | HEAD when the slice was claimed. Without it, "the slice's diff" has no definition after a restart |
| `card` | The rendered card, verbatim, so the next session shows the same one. Cleared once the slice is `reviewed` |
| `gate` | The questions, the expected answer, and the `settled` list, written before asking. A re-derived question graded against a re-derived answer can drift together into agreeing about the wrong code; `settled` is what keeps a restart from re-asking what you already answered. Cleared once the slice is `reviewed` |
| `commit` | Links the review unit to the git unit, so `git show <sha>` re-reviews any slice later |
| `plan_report` | The plan's path, and whether you have approved it. **The `acknowledged` flag is what the plan block reads** — while it is `false`, every edit in the repo is denied |
| `files[].est`, `basis` | The per-file estimate and the evidence behind it. Kept for the whole task, not cleared like `card`, because the closing report needs both sides of the comparison |
| `files[].note` | One clause on what happens to that file — the same clause the slice card's `Files` line shows you. Derived once at step 1 rather than re-invented per presentation, and it is what the plan's "what happens to it" column renders |
| `untouched` | What the slice affects without editing, as `{path, reason, handled_by}`. Feeds the plan's second blast-radius table — one field per column — and the gate's blast-radius question. `handled_by` is a slice id, or `null` for **not planned**, which is the row worth reading |
| `lessons[].fate` | `promoted` or `dropped`, written at step 7. The closing report says which way every lesson went, so the answer has to live somewhere the page can be regenerated from. `null` until step 7, and step 3 never reads it |
| `trail` | One line per time a slice reached the gate. **The only record of which slices came back** — commits say what was approved, never what was sent back |
| `drift` | One line per thing the approved plan did not see: a slice added mid-run, work parked out of an over-budget diff, a planned slice never built. Nothing else distinguishes a slice the plan always had from one added at step 6, and that distinction is the closing report's scope-drift section |

Add it to `.gitignore`, or commit it if you want the review trail in history. Worth deciding before your first real run.

### Growth and cleanup

The ledger is read on every slice, so it has to stay flat as the task grows. **Disk was never the risk** — 50 slices of ledger is about 63 KB. The risk is context: without cleanup the agent re-reads a monotonically growing file once per slice, which is quadratic.

Measured, comparing a ledger that keeps everything against one applying the rules below:

| Task size | Ledger on disk | Cumulative tokens re-read across the task |
| --- | --- | --- |
| 10 slices | 12.6 KB → 4.6 KB | ~14,600 → ~4,100 |
| 20 slices | 25.3 KB → 9.2 KB | ~55,900 → ~15,900 |
| 50 slices | 63.1 KB → 22.8 KB | ~340,100 → ~97,300 |

Four rules produce that:

1. **`card` and `gate` are cleared to `null` when a slice reaches `reviewed`.** They exist to survive a restart mid-gate; once the slice is committed, its diff and message carry the same information. Cards are the bulk of the file, so this alone cuts it by about a third.
2. **`lessons` is one top-level list, not a field per slice.** Step 3 reads that short list instead of scanning every settled slice to gather them. Entries that name the same mistake get merged rather than appended — one sharp entry outranks three overlapping ones, and the list is re-read on every remaining slice.
3. **`notes` are write-only during the task.** No step reads them, so they cannot cost context no matter how many accumulate. They are there for the archive and for you.
4. **Past ten lessons the agent stops and says so.** A task generating that many corrections is either going badly enough to re-plan or is recording lessons too granular to act on — a question worth asking out loud rather than growing the list quietly.

**What the reports cost.** They are not free, and the two tables above predate them. A settled slice grows from about 267 to 467 bytes once it carries a per-file estimate, its basis, and its untouched list — those cannot be cleared on `reviewed`, because the closing report needs both sides of the comparison. Each gate adds a trail entry of 77–101 bytes. Two later fields grow a settled slice again: `files[].note`, one clause per file on what happens to it, and `untouched` becoming `{path, reason, handled_by}` instead of one prose string. Measured on the worked example above, that pair adds **117 bytes per settled slice**.

| Task size | Cleaned ledger | With estimates and trail | Plus per-file notes and structured `untouched` |
| --- | --- | --- | --- |
| 10 slices | 4.6 KB | 7.6 KB | 8.7 KB |
| 20 slices | 9.2 KB | 15.1 KB | 17.4 KB |
| 50 slices | 22.8 KB | 37.6 KB | 43.3 KB |

**Read that last column for what it is.** The first two columns are end-to-end measurements of synthetic ledgers. The third is the second plus a measured per-slice delta — 117 bytes, from serialising this page's own slice 3 in both shapes — scaled by slice count, not an independent end-to-end run. It is arithmetic on a measurement rather than a measurement, and worth re-running properly if the schema moves again.

The other new fields do not scale with the task: `task_status`, `base_branch` and `drift` are top-level and cost about 65 bytes once, and `lessons[].fate` is 22 bytes per lesson, capped at ten. **Nothing added for the reports is read before step 7 except `files[].note` and `untouched`** — and `untouched` was already read per slice, because the gate's blast-radius question asks about it. That is the whole affordability argument: a field only step 7 reads is free on every slice before it.

So the reports and their schema now spend a little over half of what the cleanup rules saved — 4.1 KB against 8.0 at ten slices, 20.5 against 40.3 at fifty — and the ledger still runs about a third smaller than one that simply kept its cards, which is the version that bought nothing for the extra bytes. (An earlier draft of this section said "roughly two-thirds" and "about 40% smaller"; the first did not reconcile with its own table even before these fields, and both are recomputed here.) The discipline that keeps it there is that **a trail entry is one line**: the verdict, the sha, the actual `+/−`, and at most one clause on a rejection or a direction. The lesson itself lives in `lessons` and is never repeated in the trail. Prose in the trail is the one thing that would make it cost as much as the cards it replaced.

### Lessons do not outlive the task

They are archived with the ledger, which is what keeps the ledger task-scoped instead of becoming an ever-growing preferences file that every future task pays to read.

So at step 7 the agent names any lesson that reads as a standing preference rather than a one-off, and offers to promote it to the repo's `CLAUDE.md`. That is where a durable directive belongs, and it is the deliberate escalation path: **the ledger holds what matters for one task, `CLAUDE.md` holds what matters for all of them.**

### The archive

`<repo>/.claude/slices-archive/` gains one file per completed task, beside the ledger it came from. At roughly 5–20 KB each, a hundred tasks is a couple of megabytes, and nothing reads them — they are outside the hooks' lookup path, which only ever checks `.claude/slices.json`.

**Per-repo rather than global, and not by accident.** An archived ledger's `commit` fields are shas, and a sha means nothing outside the repo that holds it. A shared `~/.claude/slices-archive/` would accumulate records whose `git show` targets do not resolve, mixed across projects, detached from the code they describe. The archive lives where its shas do.

It is always the **repo root**, found via `git rev-parse --show-toplevel`, never the session's cwd. Archiving into a subdirectory's `.claude/` would leave the real ledger at the root untouched and the gate armed on a task you finished.

Prune by age if you like, or keep them. They record what was reviewed, under which questions, and what got rejected — worth more than the space. If committed, `git log` on the directory is a review history of the whole project.

**Commit it, or ignore it?** For a solo repo, commit — the trail is the point. For a shared repo, one thing to weigh first: `notes` record where the code surprised a reviewer, so committing the archive puts "expected an empty string, got `ErrEmptyToken`" into shared history under someone's name. That is a record about code, not competence, and most teams will not care — but decide it deliberately rather than discovering it later. If it gives anyone pause, `.gitignore` the archive and keep the trail local; nothing in the loop depends on it being shared.

## Enforcement

The `PreToolUse` hook is what makes the stop hard rather than polite. It is inert in every repo without a ledger, so it costs nothing elsewhere.

```mermaid
flowchart TD
    CALL(["Edit / Write / MultiEdit / NotebookEdit"]) --> FIND

    FIND{"locate the ledger"}
    FIND -- "call names a file →<br/>walk up from that file<br/>to its repo root only" --> GOT
    FIND -- "no file named →<br/>cwd, then CLAUDE_PROJECT_DIR" --> GOT

    GOT{"ledger found?"}
    GOT -- "no" --> ALLOW(["allow — exit 0, silent"])
    GOT -- "yes" --> PARSE{"parses as<br/>an object with<br/>a slices array?"}

    PARSE -- "no" --> LOUD["print the reason to stderr<br/>exit 1"]
    LOUD --> ALLOW2(["allow — a broken hook<br/>must not wedge the repo"])

    PARSE -- "yes" --> PAUSED{"paused: true?"}
    PAUSED -- "yes" --> ALLOW
    PAUSED -- "no" --> OWN{"is the target the gate's<br/>own bookkeeping?<br/>ledger · archive ·<br/>a recorded .html report<br/>under docs/ or .claude/slice-reports/"}
    OWN -- "yes" --> ALLOW
    OWN -- "no" --> KNOWN{"does every slice hold<br/>a status the loop defines?"}
    KNOWN -- "no" --> DENYS(["DENY — plus the bad value on stderr.<br/>A typo must not disarm the gate"])
    KNOWN -- "yes" --> ACK{"plan_report<br/>acknowledged?"}
    ACK -- "no, or absent" --> DENYP(["DENY — the plan is unapproved.<br/>Open it, ask, then flip the flag"])
    ACK -- "yes" --> ANY{"any slice<br/>awaiting-review?"}
    ANY -- "no" --> ALLOW
    ANY -- "yes" --> DENY(["DENY — with the ledger path<br/>and what to do next"])

    style DENY fill:#7f1d1d,stroke:#dc2626,color:#fff
    style DENYP fill:#7f1d1d,stroke:#dc2626,color:#fff
    style DENYS fill:#7f1d1d,stroke:#dc2626,color:#fff
    style ALLOW fill:#14532d,stroke:#16a34a,color:#fff
    style ALLOW2 fill:#14532d,stroke:#16a34a,color:#fff
```

Six details worth knowing:

**A named file is placed by its own repo, never by the session.** If the call names a file, only that file's repo may gate it — so a gate in repo A leaves your edits in repo B alone. The cwd and `CLAUDE_PROJECT_DIR` fallbacks apply only when there is no file to place, which in practice means `SessionStart`.

**A malformed ledger complains and steps aside.** It prints to stderr and exits 1, which surfaces the problem without blocking every edit in the repo. Loud, not obstructive.

**A slice status the loop does not define denies, where a malformed ledger does not.** The asymmetry is the point. A malformed ledger is a broken tool, and a broken tool must not wedge the repo. An unrecognised status is the opposite: the JSON is valid, the schema is intact, and the agent chose the value at step 4 — which is exactly the drift the gate exists to catch. Every block matches `status` as an exact string, so `awaiting_review` or a missing `status` would otherwise disarm the gate as thoroughly as `reviewed` does and say nothing about it. The deny names the bad value and the four real statuses, stderr says the same, and the ledger stays writable, so correcting the string clears the block.

**A missing `plan_report` blocks exactly like an unacknowledged one.** Treating an absent field as approval would make skipping the report the cheapest route past the block, which is precisely the drift the hook exists to catch. If you have a ledger written before reports existed, the deny message says how to clear it — add the field with `"acknowledged": true`, or pause.

**The gate's own bookkeeping is exempt, and only by name.** The ledger, the archive, and the two report paths **the ledger already records** are writable while either block is armed — otherwise step 1 could not render the plan its own block is waiting on, and step 6 could not settle a slice. The exemption is per recorded path, not per directory: another file in `docs/plans/` is denied like anything else.

**A recorded path is only honoured if it could be a report.** It has to end in `.html` and land under `docs/` or `.claude/slice-reports/`, resolved rather than pattern-matched, so `docs/../internal/x.html` does not qualify. Without that bound the exemption is worse than the ledger-rewriting escape the limits below concede: recording `internal/auth/token.go` as `plan_report.path` would leave that one source file unguarded with the ledger still reading as correct and no status changed anywhere. A path outside the bound is dropped with a complaint on stderr, and the write it was pointing at is denied like any other edit.

### The announcement

`PreToolUse` is only half of the enforcement. A hard block is worth little if the agent that hits it has lost the context to answer the question, so `SessionStart` runs the same script and injects what a fresh context needs. It is registered without a matcher, so it fires on every session source — startup, `/resume`, `/clear` and `/compact` alike.

Both handlers read the same ledger and ask different questions of it:

| Ledger state | `PreToolUse` blocks | `SessionStart` announces |
| --- | --- | --- |
| the plan is unacknowledged or absent | yes — everything | yes — naming the plan, plus "step 1 is unfinished" |
| a slice `awaiting-review` | yes | yes — naming it, plus "edits are blocked" |
| a slice `in-progress` | no | yes — naming it |
| only `pending` slices left, nothing in flight | no | yes — as a count |
| every slice `reviewed` | no | no |
| `paused: true` | no | yes — plus "the gate is paused" |
| no ledger | no | no |

**Anything that blocks is also announced.** The first row is the reason the announcement no longer keys off having a slice in flight: an unacknowledged plan denies edits even when nothing is `in-progress`, and a deny a fresh context cannot explain is worse than no deny at all.

**Blocking and announcing otherwise do not share a threshold.** Blocking on a `pending` slice would wedge every repo that has an unfinished task sitting in it; saying nothing about one loses the task. The row that earns its place is the third: between step 6 committing a slice and step 2 claiming the next, nothing is `in-progress` and nothing is `awaiting-review`, so `PreToolUse` has nothing to deny and the announcement is the only thing standing between a compacted session and an edit made outside the loop.

Active slices are named individually; pending ones collapse to a count, so a twelve-slice task does not spend eleven lines of fresh context restating a list the ledger already holds.

```
A `slice` ledger is active at /repo/.claude/slices.json for task: hash refresh tokens.
- 2 slices still pending.
Before editing anything in this repo, read ~/.claude/skills/slice/SKILL.md and run its step 0 (Resume) to reconcile the ledger against git.
```

Both handlers end by pointing back at `SKILL.md` — the deny at steps 5 and 6, the announcement at step 0.

## Closing and resuming

Closing Claude Code mid-task is safe. Two hooks and four persisted fields cover it.

```mermaid
sequenceDiagram
    participant U as You
    participant A as Agent
    participant L as .claude/slices.json
    participant H as hooks

    Note over U,H: session 1
    U->>A: /slice hash refresh tokens
    A->>L: write 7 slices, all pending
    A->>A: git switch -c slice/hash-refresh-tokens
    A->>L: record the branch
    A->>L: slice 3 → in-progress, base_ref recorded
    A->>A: build, verify, measure
    A->>L: persist card + questions, → awaiting-review
    A->>U: card + diff + 3 questions
    Note over U: closes the terminal

    Note over U,H: session 2 — no shared context
    U->>A: reopens Claude Code
    H->>L: SessionStart reads the ledger
    H->>A: "slice 3 is awaiting-review, edits blocked,<br/>questions are persisted, run step 0"
    A->>L: read card + gate + base_ref
    A->>A: reconcile: git log, git diff base_ref
    A->>U: reconciliation, then the SAME 3 questions
    U->>A: answers
    A->>L: → reviewed, sha recorded
    A->>A: continues to slice 4
```

Without this, closing mid-gate produced the worst outcome available: the hook stayed armed and blocked everything, while the fresh agent had lost the card and the questions and would invent plausible-looking substitutes. You would be gated by a question that was not the one the code needed.

**To continue, you type nothing.** The notice routes the agent into step 0, which reconciles the ledger against git and reports before acting:

```mermaid
flowchart TD
    R0(["step 0 · reconcile"]) --> CHK["git rev-parse --abbrev-ref HEAD<br/>git log<br/>git status<br/>git diff base_ref"]

    CHK --> ONBR{"HEAD on the<br/>ledger's branch?"}
    ONBR -- "no" --> WRONG["stop. Name both branches, ask:<br/>switch back, or re-cut the task?"]
    ONBR -- "yes" --> C1{"ledger says?"}

    C1 -- "awaiting-review" --> D1{"git shows?"}
    D1 -- "the diff is there" --> G5["→ step 5<br/>ask the persisted questions"]
    D1 -- "a commit matching the intent" --> ASK["ask whether you reviewed it →<br/>reviewed, or back to step 4"]
    D1 -- "clean tree at base_ref" --> GONE["work is gone.<br/>Report it, slice → pending, step 2"]

    C1 -- "in-progress" --> D2{"git shows?"}
    D2 -- "a partial diff" --> G3["report built vs. intent,<br/>continue step 3"]
    D2 -- "clean tree" --> G2["→ step 2, re-claim"]

    C1 -- "two or more slices active" --> AMB["report it, ask which to keep,<br/>rest → pending"]
    C1 -- "every slice reviewed" --> G7["→ step 7, close"]

    style GONE fill:#7f1d1d,stroke:#dc2626,color:#fff
    style AMB fill:#713f12,stroke:#ca8a04,color:#fff
    style WRONG fill:#7f1d1d,stroke:#dc2626,color:#fff
```

Where git and the ledger disagree, **git is the truth and the ledger gets corrected** — never the reverse.

### Compaction is the same event

`/compact` replaces the context, not the repo. The branch, the working tree and the ledger are all untouched, and `SessionStart` fires with source `compact`, so the post-compaction agent is told the task exists and routed into step 0 exactly as a reopened terminal is. `lessons` survives for the same reason it lives in the ledger rather than in the conversation.

**Mid-gate is the safest moment to compact.** Step 4 persists `card` and `gate` *before* presenting them, so the questions asked afterwards are the ones the code needed, and `awaiting-review` keeps the block armed while the new context catches up. Worst case you are asked the same three questions verbatim.

The one moment that used to be silent — a slice committed, the next not yet claimed — is covered by [the announcement](#the-announcement) rather than by the block, since there is no unreviewed slice to block on there.

## A worked example

```
$ /slice make refresh tokens hashed at rest

  1 · Cut          7 slices proposed, with estimates:
                   1 mechanical  extract tokenStore interface          ~35–45
                   2 mechanical  move token tests into their own file   ~60–70
                   3 behavior    store refresh tokens hashed            ~50–65
                   4 behavior    verify against the hash on lookup      ~30–45
                   5 behavior    migrate existing plaintext rows        unknown
                   6 behavior    reject pre-hashed input at the boundary ~20–30
                   7 mechanical  document the storage format            ~25–35
                   plan → docs/plans/20260731_...-slice-plan.html, opened
                   ~220–290 est. lines · 1 unknown · 6 files changed
                   4 affected but not changed, 1 of them not planned
                   → approve? [yes]                     ← edits blocked until here
                   branch slice/make-refresh-tokens-hashed, cut off main

  2 · Claim        slice 1, base_ref a1b2c3d
  3 · Build        +38 −12, 2 files · build green · tests pass
  4 · Arm          card written, awaiting-review        ← edits now blocked
  5 · Gate         "Is this mechanical as described?"   ← ~15 seconds
  6 · Settle       yes → refactor(auth): extract tokenStore interface
                         [slice 1/7]  →  4f5e6d7, reviewed
                         trail += {slice 1, approved, +38 −12}

  2 · Claim        slice 3, base_ref 4f5e6d7
  3 · Build        +62 −14, 2 files · build green · tests pass
  4 · Arm          card written, awaiting-review
  5 · Gate         1. SHA-256 over bcrypt — keep?       ← ~2 minutes
                   2. 3 callers behind an adapter — now or next slice?
                   3. On empty input this returns —?
  6 · Settle       #3 answered "empty string", diff says ErrEmptyToken.
                   "The lookup returns ErrEmptyToken at token.go:51.
                    Is the code wrong, or was the expectation?"
                   → "the code — callers treat empty as a cache miss"
                   → rejected. Lesson recorded. Fix in place, or revert?
                   → fix in place

  3 · Build        +4 −2 · returns a sentinel error instead
  4 · Arm          card re-written, awaiting-review
  5 · Re-gate      3. On empty input this returns —?     ← ~20 seconds
                   1 and 2 stay settled; nothing moved there
  6 · Settle       correct → feat(auth): store refresh tokens hashed
                             [slice 3/7]  →  8a9b0c1, reviewed
                             trail += {slice 3, rejected}, {slice 3, approved}

       …

  7 · Close        7 reviewed · +289 −74 actual against ~310 estimated
                   slice 5 estimated `unknown`, came to +96 −8
                   1 rejection, 0 directions, 1 lesson → promoted to CLAUDE.md
                   report → docs/notes/20260731_...-slice-report.html, opened
                   branch slice/make-refresh-tokens-hashed is ready. Not merged.
```

The settle step at slice 3 is the whole point of the design. You believed the function returned an empty string; it returns an error. Had you answered that the code was fine and your expectation was stale, the slice would have been **approved** and the divergence filed as a note — the gate would still have done its job. Either way, that belief was about to become the foundation for slices 4, 5 and 6.

## Exits

| Want | Do | Effect |
| --- | --- | --- |
| Do something unrelated in the same repo | set `"paused": true` in the ledger | Both blocks disarm, ledger kept. Set it back to `false` to resume |
| Finish the task | step 7 renders the slice report, then archives to `.claude/slices-archive/YYYYMMDD_<slug>.json` | Hooks go inert — nothing left at `.claude/slices.json` to find |
| Abandon the task | archive it the same way, noting which slices went unreviewed | Same, plus a slice report rendered with `task_status: "abandoned"` and the unbuilt slices under scope drift. Archived rather than deleted, so the trail survives — and since every commit sits on the task's own branch, `git branch -D` throws the run away in one move |
| Skip the plan block on a ledger that predates it | add `"plan_report": {"path": null, "acknowledged": true}` | The plan block clears; the review gate is untouched |
| Loosen the gate generally | shrink the always-behavior list in `SLICING.md` | More slices drop to the one-question mechanical tier |

## Limits

Stated plainly, because a gate you trust more than it deserves is worse than no gate.

- **The gate is a ratchet, not a sandbox.** An agent that rewrites the ledger walks around it. What it actually buys is resistance to *drift* — the slow decay of discipline across long sessions, restarts and compactions, which is where supervision really fails.
- **It only sees `Edit`, `Write`, `MultiEdit` and `NotebookEdit`.** Shell redirection reaches the same files. Matching write-ish Bash commands would be a false-positive minefield, so `SKILL.md` instructs the agent to route edits through the visible tools instead.
- **`git stash` or a branch switch during a gate** makes the slice's work vanish. Step 0 detects both — a clean tree at `base_ref`, or a HEAD that is not the ledger's `branch` — and reports rather than assuming the slice was reviewed. It will not go hunting through your stash list, and it will not switch you back without asking.
- **Two minutes is a budget, not a measurement.** Nothing times you. The budget is enforced on diff size, which is the proxy the agent can actually check.
- **The plan's line counts are estimates, and can be badly wrong.** They are derived from countable evidence where the work is countable and inferred where it is not, and the closing report grades every one of them. Treat the plan as a statement of shape and order — how many slices, in what sequence, touching what — and not as a forecast.
- **The plan block cannot make you read the plan.** It withholds edits until you say you approve, which is the strongest thing a hook can do. Approving without opening the page is available to you at all times, and the loop cannot tell the difference.
- **An all-`reviewed` ledger that never reached step 7 is invisible.** Nothing blocks and nothing is announced, because a finished task should not nag every session. Skipping the archive therefore leaves a stale `.claude/slices.json` that no hook will mention — step 7 deletes it, and that is the intended exit.

## Troubleshooting

**`install.sh` refused to touch my `settings.json`.** It does not parse as JSON, or its `hooks` key is not an object. The script will not rewrite a settings file it cannot read, because doing so means losing every setting in it. Fix the JSON and rerun — the file is left exactly as it was, and the other steps have already completed, so a rerun is cheap.

**`install.sh` refused to run.** Two guards, both deliberate: `--repo` outside a git repo, and `--repo` from a subdirectory of one. The second matters more than it looks — a `.claude/` below the repo root gives you a gate reading a ledger that nothing else writes. `cd` to the root shown in the message.

**I ran `install.sh` twice.** Nothing to undo. Rerunning is the upgrade path: the skill directory is replaced, an already-registered hook is left alone rather than duplicated, and a backup is only written when the file actually changes. If you have accumulated `settings.json.bak-<n>` files from earlier runs, they are yours to delete.

**I ran `/slice` in a directory that is not a git repository.** It stops and offers `git init`. Every slice is defined by a diff, gated against a `base_ref`, committed and reported against a branch, so outside a repo the loop has no definition of a slice at all. Worse, the `PreToolUse` hook walks up looking for `.claude/slices.json` and will happily gate you on some *ancestor* directory's unrelated task — so proceeding gets you edits denied by a job that has nothing to do with where you are. Step 0 makes the same check before reconciling a ledger it finds.

**Edits are blocked and I do not want to review right now.** Set `"paused": true` in `.claude/slices.json`. Set it back to `false` when you return.

**I came back to a paused task and the agent just started building.** It should not. Step 0 has a row for `paused: true`: report the task, say where it stopped, and ask whether to resume before clearing the flag. Setting `paused` back to `false` unasked builds slices nobody is waiting to review, which is the one thing the pause existed to prevent.

**Every edit is denied and no slice is awaiting review.** That is the plan block: `plan_report.acknowledged` is `false`, or the field is missing entirely. Open the plan and approve or re-cut it. On a ledger written before reports existed, add `"plan_report": {"path": null, "acknowledged": true}`.

**The plan report did not open.** Expected on a headless shell, over SSH, or in a container — there is no browser to open it in. The agent prints the `file://` URL either way; that is the thing to use, and an opener that failed should have been said out loud rather than glossed over.

**My repo has no `docs/` tree and I do not want one.** Then you get `.claude/slice-reports/` instead, and nothing else changes. The agent must not create a `docs/` structure to hold a report — if it did, that is a bug against `REPORTS.md`.

**The estimates in the plan were wildly wrong.** Not a bug by itself — that is why the closing report grades them. It *is* a bug if a slice carried a confident number with no `est. from` line underneath it, or if a genuinely unpredictable slice got a number instead of `unknown`.

**The plan report still shows the original slice list halfway through.** Deliberate. It is a snapshot of what you approved, not a dashboard, because a plan quietly edited to match reality can never be shown to have been wrong. Slices added mid-run appear in the closing report's scope-drift section.

**Edits are blocked in a repo I finished with weeks ago.** The ledger was never archived. Move it to `.claude/slices-archive/` and the hooks go quiet.

**I see `slice-gate: ... is unreadable` in stderr.** The ledger is malformed JSON — likely a half-written edit. The hook deliberately allows edits in this state, so fix the file or archive it.

**The agent proposed 3 slices for something that clearly needs 12.** Reject the list at step 1 and say so. Cutting is the step where your input is worth the most; a bad list costs you for the whole task.

**Every slice feels bureaucratic on trivial work.** The lever is the always-behavior list in `SLICING.md`. Shrink it and more slices drop to the single mechanical question.

**A slice does not compile and nobody told me.** The card's `Verified` line is where that belongs, and only two intents may leave the tree non-compiling: a types-signatures-and-stubs slice, and a deliberately red test-first slice. Anything else that will not build is a badly cut slice rather than an exemption — reject it and say so.

**It committed onto the branch I was already on.** Step 1 cuts `slice/<task>` before any slice is claimed, and step 6 treats the commit skill's `committing directly to main` warning as a reason to stop. If commits landed on your working branch, the branch step was skipped: `git log --oneline` shows what to move, and the ledger's `branch` field records what should have happened.

**A slice's diff is bigger than the budget and it still asked me to review.** That is a bug in following step 3, which requires measuring before presenting. Say so — the correct behavior is to park the excess as new slices first.

**I answered question 3 wrong but the code is actually fine.** Say that. The agent should ask which diverged rather than assume you were wrong, and "the code is right, my expectation was stale" is an approval — see [getting a question wrong](#getting-a-question-wrong). If it rejects a correct slice without asking, that is a bug in following `GATE.md`.

**The same slice has been rejected three times.** The agent should have stopped after the second and offered to re-cut it. Ask it to, since a slice that will not settle is usually carrying two decisions at once.

**I ran `/compact` and the agent carried on as though there were no loop.** It should be announced on every compaction. Check that `SessionStart` is registered — `verify-install.sh` reports both hooks — and that the session's cwd is inside the repo holding the ledger, since with no file to place the hook falls back to cwd and then `CLAUDE_PROJECT_DIR`. If the ledger's slices are all `reviewed`, silence is correct and the fix is to run step 7.

**The ledger has grown to hundreds of lines mid-task.** Cards are not being cleared on `reviewed`, which is step 6. Ask for it, or clear them yourself — a committed slice's `card` and `gate` are safe to `null` out, since the diff and commit message carry the same information.

**`lessons` has a dozen near-duplicate entries.** They should have been merged on the way in, and the agent should have stopped at ten to ask. Ask it to consolidate them into distinct rules, then continue.

## Verified behavior

The hook was tested across these cases: no ledger present; a slice `awaiting-review`; a slice `in-progress`; `paused: true` while `awaiting-review`; all slices `reviewed`, confirming both handlers stay quiet on a finished task; a `reviewed` plus `pending` ledger, confirming the announcement fires where the block correctly does not; archived-ledger-only; malformed JSON; a ledger that is not an object; a missing `slices` array; an unknown hook event; relative and absolute file paths; files in nested subdirectories; `notebook_path` from `NotebookEdit`; a file outside any git repo; and two repos each with their own ledger, confirming a gate in one does not block edits in the other.

For the plan block: an unacknowledged `plan_report` denying an ordinary edit and announcing itself on `SessionStart`; a ledger with no `plan_report` at all denying the same way; the recorded plan and report paths staying writable while it is armed, and an unrecorded path in the same directory being denied; and `paused: true` clearing the plan block and the review block together.

For the states that used to slip past it: a slice status the loop does not define (`awaiting_review`, and a slice with no `status` at all) denying rather than going quiet, saying so on stderr, and leaving the ledger writable so the typo can be corrected; a real `git worktree`, where `.git` is a file rather than a directory, not being gated by an unrelated ledger in an ancestor directory, with an ordinary repo as the control; a recorded report path that is a `.go` file, one outside `docs/` and `.claude/slice-reports/`, and one that climbs back out of `docs/` via `..` all being denied, while `.claude/slice-reports/` — the fallback for a repo with no `docs/` tree — stays writable; the closing report recorded while a slice still sits `awaiting-review` staying writable, which is what the abandon path needs, with `docs/index.md` still denied beside it.

The verifier is checked against itself too, since a suite that cannot fail proves nothing: a `settings.json` with no slice hook registered, and one whose hooks array holds something that is not an object, each have to produce a counted failure rather than a note or a traceback. `verify-install.sh` runs all 50 checks against a throwaway repo.
