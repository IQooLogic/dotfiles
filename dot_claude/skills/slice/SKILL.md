---
name: slice
description: Build in slices small enough to review in two minutes, with a hard review gate between each.
disable-model-invocation: true
argument-hint: "the task, plan, phase, feature, or bug to slice"
---

# Slice

Work arrives as a task, plan, phase, feature, or bugfix. It leaves as an ordered run of **slices** — each one built, verified, and reviewed by the user before the next one starts.

A **slice** is a change small enough to review in two minutes. A **gate** stands between every slice and the next: a `PreToolUse` hook reads the **ledger** and denies edits while a slice sits unreviewed.

How to cut slices and the diff budget: [`SLICING.md`](SLICING.md). The card format and the gate questions: [`GATE.md`](GATE.md). The two HTML reports and how their numbers are derived: [`REPORTS.md`](REPORTS.md).

## The ledger

`.claude/slices.json` at the repo root — the single source of truth for what is sliced, built, and reviewed. It outlives the session, both hooks read it, and both reports render from it.

Shown below as step 1 leaves it — every slice `pending`, no branch cut yet, nothing acknowledged:

```json
{
  "task": "one line naming the whole job",
  "task_status": "open",
  "base_branch": "main",
  "branch": null,
  "paused": false,
  "plan_report": { "path": "docs/plans/YYYYMMDD_<slug>-slice-plan.html", "acknowledged": false },
  "close_report": null,
  "lessons": [],
  "trail": [],
  "drift": [],
  "slices": [
    {
      "id": 1,
      "intent": "one conceptual change, no 'and'",
      "tier": "mechanical",
      "files": [{ "path": "internal/auth/token.go", "est": "40-50", "note": "hash on write, hash on lookup" }],
      "basis": "4 call sites (rg tokenStore); token.go is 180 lines",
      "untouched": [{ "path": "cmd/serve/main.go", "reason": "constructs the store", "handled_by": 5 }],
      "depends_on": [],
      "status": "pending",
      "base_ref": null,
      "card": null,
      "gate": null,
      "commit": null,
      "notes": []
    }
  ]
}
```

A slice's `status` moves `pending` → `in-progress` → `awaiting-review` → `reviewed`. Those four are the whole vocabulary and the `PreToolUse` hook denies every edit on anything else, so do not invent a fifth. One slice holds `in-progress` at a time. `paused: true` disarms the gate for the whole task.

The **task** has a status of its own, `task_status`, deliberately sharing no value with a slice's: `open` from step 1, then `complete` at step 7 or `abandoned` on the abandon path — set immediately before the closing report renders, because that is the field the report's status reads. Nothing else reads it and no hook looks at it.

Anything a later session needs is written here, not merely said:

- `base_branch` — the branch HEAD was on when step 1 started, recorded **before** the plan renders. It is what the task's branch gets cut off, the only branch name that is true at plan time, and what `git merge-base` needs at step 7.
- `branch` — the branch cut for the task at the end of step 1, `null` until then. Every slice commits onto it, and no step trusts the ledger until the tree is actually on it. Step 0 reads `null` here as "the task never got past step 1", so do not fill it in ahead of the cut.
- `base_ref` — HEAD when the slice was claimed. Without it, "the slice's diff" has no definition after a restart.
- `card` — the rendered card, verbatim, for the live slice only.
- `gate` — `{"questions": [...], "verifiable_answer": "...", "settled": [...]}`, written before the questions are asked, so a fresh agent asks the same ones, grades the verifiable correctly, and leaves the `settled` answers alone.
- `plan_report` — the slice plan's repo-relative path, and whether the user has approved it. **While `acknowledged` is `false` the gate denies every edit in the repo**, so the path must be recorded before the file is written (REPORTS.md).
- `files[].est`, `files[].note`, `basis`, `untouched` — the plan's per-file line estimate, one clause on what happens to that file, the evidence the estimate came from, and what the slice affects without editing. Retained for the whole task, since step 7 compares both sides. `files[].note` is the same clause the card's `Files` line carries (GATE.md), written once at step 1 rather than re-invented per presentation.
- `untouched[]` — `{"path", "reason", "handled_by"}`. `reason` is how the task reaches the file without editing it; `handled_by` is the id of the slice that deals with it, or `null` meaning **not planned** — which is a legitimate answer and the row the reviewer most needs to see (REPORTS.md).
- `lessons[].fate` — `promoted` or `dropped`, written at step 7 and `null` before it. Step 3 reads only `lesson`, so this costs nothing on any slice's read.
- `trail` — one entry per time a slice reached the gate, appended at step 6. Write-only until step 7; nothing else reads it.
- `drift` — one entry per thing the approved plan did not see: `{"kind", "text", "src"}`, with `kind` one of `added`, `parked` or `dropped`. Appended when the drift happens, write-only until step 7, and empty on a task whose plan held.

## Keeping the ledger small

The ledger is read on every slice, so it has to stay flat as the task grows rather than accumulating.

**`lessons` is one top-level list, not a field per slice.** Each entry is `{"from_slice": 3, "lesson": "..."}`. Reading one short list binds the next slice; reading the whole ledger to gather scattered lessons pulls in every settled slice with it. Merge an entry into an existing one when they name the same mistake rather than appending a near-duplicate.

**`card` and `gate` are cleared to `null` the moment a slice reaches `reviewed`.** They exist to survive a restart mid-gate; once the slice is committed its diff and message carry the same information, and a settled card is dead weight on every later read. Clearing them keeps the ledger about a third of the size it would otherwise reach.

**`notes` and `trail` are write-only during the task.** A note records a divergence that turned out to be the reviewer's; a trail entry records how one gate settled. Neither binds a later slice and no step reads them before 7, so they are there for the archive, the closing report, and the human.

**A trail entry is one line.** `{"slice": 3, "verdict": "approved", "actual": "+62 -16", "commit": "8a9b0c1"}`, or on a rejection a `note` of one clause naming what sent it back. The lesson itself lives in `lessons` and is not repeated here — the trail says a rejection happened, `lessons` says what it taught. Prose in the trail is the one thing that makes it cost as much as the cards it replaced.

**Only two of the report's fields cost anything per slice.** The ledger is re-read on every slice, so what matters is not how many fields exist but which ones sit inside `slices`. `files[].note` and `untouched`'s three keys do — about 117 bytes per settled slice between them, measured — and they are worth it because step 1 has to derive both anyway to cut honestly, and the gate's blast-radius question reads `untouched` directly. `task_status`, `base_branch` and `drift` are top-level and cost once for the whole task; `lessons[].fate` is written at step 7 and read only there. A field that only step 7 reads is free on every slice before it, which is the whole argument for having it in the ledger rather than in the page.

**Past ten lessons, stop and say so.** A task generating that many corrections is either going badly enough to re-plan or is recording lessons too granular to act on. Report it and ask which, rather than growing the list quietly.

## Steps

### 0. Resume

Run this first whenever `.claude/slices.json` already exists — a restart, a compaction, a session picked up days later.

**Confirm this is a git repository before anything else**: `git rev-parse --show-toplevel`. Every row below compares the ledger against git, so outside a repo none of them can be evaluated and the loop has no definition of a slice's diff. Say so and stop — the ledger found here was written somewhere else, or the session's cwd is not where it thinks it is. Do not reconcile a ledger you cannot check.

Reconcile the ledger against git before trusting it, since a session can end between any two writes:

- `git rev-parse --abbrev-ref HEAD` — is the tree on the ledger's `branch`? Nothing below is trustworthy until it is.
- `git log --oneline` — do the shas recorded for `reviewed` slices exist, and did a claimed slice already get committed?
- `git status --short` and `git --no-pager diff <base_ref>` — what does the claimed slice's work actually look like now?

| Ledger says | Git shows | Do |
| --- | --- | --- |
| `paused` is `true` | — | the user stopped the loop to work unsupervised, and both blocks are disarmed. Say the task is paused, name it and where it stopped, and ask whether to resume it — on a yes, set `paused` back to `false` and take the row that then applies. Do not clear the flag without asking, and do not start building while it is set: an unpaused-by-accident task builds slices nobody is watching for |
| `plan_report.acknowledged` is `false` | — | the task never got past step 1, so `branch` is still `null` and every edit is denied. Re-open the plan report and go to step 1's approval. No row below applies, and nothing here is a reason to set the flag yourself |
| any status | HEAD is not the ledger's `branch` | stop. Name both branches and ask: switch back to it, or has it gone and the task needs re-cutting? No row below applies until the tree is on the recorded branch |
| `awaiting-review` | the diff is there | step 5, asking the slice's persisted `gate` questions |
| `awaiting-review` | a commit matching the intent | ask whether the user reviewed it; their answer sets `reviewed` or sends it to step 4 |
| `awaiting-review` | tree clean at `base_ref` | the work is gone. Report that, set the slice `pending`, step 2 |
| `in-progress` | a partial diff | report what is built against the intent, then continue step 3 |
| `in-progress` | tree clean at `base_ref` | step 2, re-claiming the slice |
| two or more slices active | — | report it and ask which to keep; the rest go back to `pending` |
| every slice `reviewed` | — | step 7 |

Present the reconciliation to the user before acting on it. Where git and the ledger disagree, git is the truth and the ledger gets corrected.

Done when the user has seen the reconciliation and the ledger matches git.

### 1. Cut the slice list

**This loop requires a git repository.** Run `git rev-parse --show-toplevel` first. Every slice is defined by a diff, gated against a `base_ref`, committed, and reported against a branch — outside a repo none of those exist, and the `PreToolUse` hook will still gate on any ledger it finds in an ancestor directory, so proceeding produces edits denied by a task that has nothing to do with this directory. Where there is no repo, say so and offer `git init` as the fix. Do not cut a slice list you cannot commit.

Read the task, plan, or issue. Cut it into slices per SLICING.md.

Then estimate each slice before writing anything: a per-file line range derived from evidence — call sites counted, the length of what moves, a comparable function in the same file — plus the `basis` that evidence came from, plus one clause per file on what happens to it, plus what the slice affects without editing and which slice handles each of those. How to derive each, and why `unknown` beats an invented number: REPORTS.md. This reconnaissance is also what makes the cut better, since a slice whose size cannot be estimated is usually one that has not been understood yet.

Write the ledger with every slice `pending`, `task_status` `open`, `plan_report.path` set, `branch` still `null`, and `base_branch` set to what `git rev-parse --abbrev-ref HEAD` reports now — that is the branch the task will be cut off, and the only branch name that is true before the cut. Then render the slice plan to the recorded path from `assets/plan-report.html` and open it in the browser, printing the `file://` URL either way. The ordering matters and REPORTS.md gives it: the path is recorded before the file is written, and `docs/index.md` is not touched until the plan is acknowledged, because the gate is already armed against every other write.

Present the list as a numbered table — id, intent, tier, files, estimate — say the report is open, and ask the user to approve it or re-cut it. A re-cut overwrites the same path and re-opens it.

Once the list is approved, set `plan_report.acknowledged` to `true` — which is what unblocks editing — re-render the plan to the same path so its meta strip reads `approved` rather than `awaiting approval` (REPORTS.md: that one field, and only that field, is why the plan is ever written twice), add the `docs/index.md` row, and cut the branch the slices will commit onto: `git switch -c slice/<slug of the task>` from the current HEAD, recorded in the ledger's `branch`. Say which branch was made and what it came off — `base_branch` is what it came off, already recorded. Every slice lands there and nowhere else, so a run that gets abandoned is a branch to delete rather than history to unpick.

The branch is cut **after** approval on purpose: cutting one for a plan the user then rejects leaves a litter branch behind for nothing. That ordering is also why the plan report never names the task's branch — at the moment it is written there is no branch to name, so the page names `base_branch` instead and says nothing it cannot get from the ledger.

Where the user is already on a branch made for this task, keep it and record that name instead of cutting a second one. `base_branch` then records that same name, since that is what the slices are being cut off.

Done when the plan report exists, has been opened, and reads `approved`; the user has approved the list; `plan_report.acknowledged` is `true`; the ledger records `base_branch` and the branch the tree is now on; and every slice carries a tier, an intent naming one conceptual change, and an estimate with its basis.

### 2. Claim a slice

Take the lowest-id `pending` slice whose `depends_on` are all `reviewed`. Record `base_ref` as the current HEAD sha and set the slice `in-progress`. State its id and intent to the user before touching a file.

Done when exactly one slice is `in-progress`, its `base_ref` is written, and the user has seen which slice is claimed.

### 3. Build it

Implement that slice and nothing else. Read the ledger's top-level `lessons` and apply them — that list is what binds this slice, so there is no reason to read the settled slices alongside it. Route each edit through Edit/Write so the gate sees it.

Every file the slice touches must parse. Past that floor, verify to the repo's standard — for Go, the verification order in `~/.claude/CLAUDE.md` — as far as the slice's intent allows, and record on the card how far that got (SLICING.md). Then measure with `git --no-pager diff --stat`.

Done when every touched file is syntactically valid, the slice is as verified as its intent allows — green, **red** on exactly the assertion a test-first slice exists to prove, or non-compiling for the reason its intent names — and the diff sits inside the budget. A diff over budget is not a slice yet: park the excess as new `pending` slices with intents, append one `drift` entry of kind `parked` naming what came out of this slice and why, keep only the coherent part that fits, tell the user the list grew and why, then measure again. The `drift` entry is what lets the closing report say the plan under-cut this slice; without it the extra slices look like they were planned all along.

### 4. Arm the gate

Write the slice card and this slice's questions (GATE.md — three for a behavior slice reaching the gate the first time, only what moved on a re-gate) into the ledger's `card` and `gate` fields, then set the slice `awaiting-review` — that arms the gate. Present the card with `git --no-pager diff <base_ref>`.

Persist before presenting. A session that ends here must leave the next one able to ask the same questions.

Done when `card` and `gate` are written, the status is `awaiting-review`, and the card is on screen with the diff.

### 5. Gate

Ask the questions for this slice's tier (GATE.md) in one AskUserQuestion call. Your turn ends here.

Done when the user has answered.

### 6. Settle

Three verdicts. A rejection names something to do **differently**; a direction names something to do **as well**. Only the first produces a lesson.

**Approved** — stage this slice's files and nothing else, then let the `commit` skill write the header from the staged diff; it is the authority on the format, and where it is not installed the commit convention in `~/.claude/CLAUDE.md` says the same thing. Append the slice's position to what it gives you, so `git log` reads back as the review trail:

```
feat(auth): store refresh tokens hashed [slice 3/7]
```

Header only, and still ≤72 characters counting the suffix — shorten the summary, never drop the tag. A `WARN: committing directly to <branch>` from that skill means the tree is off the ledger's `branch`: stop and go to step 0 instead of committing.

Then record the sha, set `reviewed`, clear its `card` and `gate` to `null`, and return to step 2.

**Directed** — the answer keeps what the slice did and asks for more of it: "update those callers now", "isolate that here". Nothing was wrong, so no lesson is recorded. Set the slice back to `in-progress`, make only what was directed, and return to step 4 for a narrow re-gate — the answers that still hold move to `gate`'s `settled` list rather than being asked again.

**Rejected** — add the reason to the ledger's top-level `lessons` as `{"from_slice": <id>, "lesson": "..."}`, merging into an existing entry that names the same mistake. Set the slice back to `in-progress` (which disarms the gate), and ask the user: fix in place, or revert. Do what they choose, then return to step 4, likewise re-gating narrowly.

Whichever verdict it was, append one line to the ledger's `trail` before leaving this step — the slice id, the verdict, and on an approval the sha and the slice's actual `+/−` from `git show --numstat`. On a rejection or a direction, one clause in `note` naming what sent it back or what was asked for; an approval carries no note. That is the closing report's only source for which slices came back and how often, and it is gone the moment the card is cleared.

An answer that contradicts the diff is not yet a rejection. Resolve which diverged — the code or the expectation — per GATE.md, then settle on that basis.

A direction can also name work that belongs to a later slice. Park it as a new `pending` slice with an intent, append one `drift` entry of kind `added` naming it and the slice the direction came from, tell the user the list grew and why, and settle this slice on its own merits.

Done when the slice is `reviewed` with a sha, or back `in-progress` with either a lesson or a directed change to make.

### 7. Close

Once no slice is `pending` or `in-progress`, report the branch, the slices reviewed with their shas, and every lesson collected along the way.

Lessons die with the task unless promoted. Name any that describe a standing preference rather than a one-off, and offer to add them to the repo's `CLAUDE.md` — that is where a durable directive belongs, and it is why the ledger can stay task-scoped. Settle each lesson's fate before rendering and **write it to that lesson's `fate` field** — `promoted` or `dropped` — since the report states which way every one of them went and has nowhere else to read it from. A lesson still holding `null` at render time is one whose fate was never settled, not one to render as dropped.

Set `task_status` to `complete` in the same write. That is what the report's status reads, and it is the only thing distinguishing this page from the one the abandon path produces.

Then record the report's path in `close_report` **before** writing the file, exactly as step 1 does for the plan — the gate exempts only the paths the ledger already names (REPORTS.md), so an unrecorded report is just another edit. With the path recorded, render the slice report to it from `assets/close-report.html` (REPORTS.md), open it, and add its `docs/index.md` row. Reaching step 7 normally leaves nothing armed, so here that ordering is discipline rather than necessity — "Leaving and returning" is where the same sequence decides whether the write lands at all.

The report compares the plan's estimates against what the diffs came to, walks the `trail` verdict by verdict, and names what the plan never saw from the `drift` list. Where the estimates were badly wrong, say so in the summary rather than leaving it to the table — a plan that under-called the work by double is the most useful sentence on the page.

Leave the branch where it is. Merging it, rebasing it, or opening a PR from it is the user's call and sits outside the loop — say it is ready and stop there.

Then archive the ledger to `<repo root>/.claude/slices-archive/YYYYMMDD_<slug>.json` — beside the ledger it came from, at the root `git rev-parse --show-toplevel` reports, whatever the session's cwd happens to be. Archiving to a subdirectory's `.claude/` leaves the real ledger in place and the gate armed on a finished task. Archive last: the report renders from the ledger, and the archived copy is what makes the report reproducible afterwards.

Done when the slice report exists and has been opened, the spoken report is delivered, the branch is named and left alone, durable lessons are either promoted or explicitly dropped, and `.claude/slices.json` no longer exists.

## Leaving and returning

Closing mid-task is safe: the ledger holds the state and the `SessionStart` hook announces it, so the next session lands on step 0 rather than building blind.

Two ways out of the loop, for the user to choose between:

- **Pause** — `"paused": true` disarms the gate while keeping the ledger. Use it to do something unrelated in the same repo, then set it back to `false`.
- **Abandon** — render the slice report as in step 7, with `task_status` set to `abandoned` and the unbuilt slices in its scope-drift section, then archive the ledger. A run worth stopping is a run worth a record of why. The gate goes quiet once the ledger is archived because there is nothing left to find, and the task's commits sit on their own branch, so the user can delete it whole or keep it for later. Say which branch it is; do not delete it.

  Abandoning normally happens **from** `awaiting-review` — that is the state worth abandoning out of — so unlike step 7 the gate is still armed while you write the report, and the order is not optional:

  1. Record `close_report.path` in the ledger, set `task_status` to `abandoned`, settle every lesson's `fate`, and append one `drift` entry of kind `dropped` per slice that never got built. One ledger write, and exempt like every ledger write. The report has no other source for any of it, and once the ledger is archived there is no going back to add it.
  2. Write the report HTML to that path. Exempt, because the line above recorded it.
  3. Open it, and print the `file://` URL.
  4. Archive the ledger to `.claude/slices-archive/` and remove `.claude/slices.json`, as in step 7.
  5. **Then** add the `docs/index.md` row. Before step 4 it is denied — the exemption covers the recorded report, never the directory around it — and being denied by your own gate reads like a bug.

## Honest limit

The gate is a ratchet, not a sandbox. It keeps the agent from drifting past an unreviewed slice across restarts and compactions — where discipline actually decays — and an agent that rewrites the ledger steps around it.

It also only sees Edit and Write. Shell redirection reaches the same files, so route edits through the tools that the gate can see.
