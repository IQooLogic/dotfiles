# Reports

The two HTML pages the loop produces: a **slice plan** before any file is touched, and a
**slice report** once every slice is reviewed. Disclosed reference for [`slice`](SKILL.md).

Both are rendered from the ledger. **No fact lives only in the HTML** — every number on
either page comes from `.claude/slices.json`, so a page lost to a stray `rm` is regenerated
rather than reconstructed, and a page that disagrees with the ledger is a rendering bug
rather than a second opinion.

| | Slice plan | Slice report |
| --- | --- | --- |
| Written at | step 1, before the branch is cut; re-written once on approval | step 7, before the ledger is archived |
| Template | `assets/plan-report.html` | `assets/close-report.html` |
| Answers | what will change, where, how much | what changed, and where the plan was wrong |
| Gates anything | yes — edits are blocked until it is acknowledged | no |

Every `{{PLACEHOLDER}}` in either template is defined in [the placeholder table](#every-placeholder-and-where-it-comes-from) below, with the ledger field or git command it comes from. A placeholder with no source there is a bug in this document, not a licence to invent the value.

## Where they go

With a `docs/` tree following the convention in `~/.claude/skills/docs-convention/SKILL.md`:

```
docs/plans/YYYYMMDD_<slug>-slice-plan.html      the plan
docs/notes/YYYYMMDD_<slug>-slice-report.html    the outcome
```

`<slug>` is the ledger's branch slug without the `slice/` prefix; the date is the day the
report is written, never changed afterwards. The plan is a plan and the report is a record
of what happened, which is why they land in different directories.

**Without that tree, both go to `<repo root>/.claude/slice-reports/`**, same filenames. Do
not create a `docs/` structure to hold a report — `docs-convention` applies only where it
already exists, and a skill that invents one is worse than a skill that writes beside the
ledger.

Record the path in the ledger **relative to the repo root**, so a committed ledger stays
valid on someone else's clone.

Add a row to `docs/index.md` for each report where that file exists — the plan's row when
the plan is acknowledged, the report's row at step 7:

```
| 2026-07-31 | plans/20260731_hash-refresh-tokens-slice-plan.html  | Slice plan: 7 slices, ~310 est. lines across 6 files |
| 2026-08-02 | notes/20260731_hash-refresh-tokens-slice-report.html | Slice report: 7 reviewed, 1 rejection, +289 −74     |
```

HTML carries no YAML front matter, so the convention's `status` / `date` fields live in the
page's meta strip instead. That is the same accommodation `weekly-changelog` makes.

## Opening it

Attempt the platform's opener, backgrounded so nothing blocks on a browser, and **print the
`file://` URL either way**:

```bash
p="$(git rev-parse --show-toplevel)/docs/plans/20260731_hash-refresh-tokens-slice-plan.html"
(xdg-open "$p" || open "$p" || wslview "$p") >/dev/null 2>&1 &
echo "file://$p"
```

A headless shell, an SSH session and a container all have no browser, and that is not a
failure worth stopping for — but say it plainly when the opener exits non-zero rather than
implying a window appeared. The URL is what the user actually needs; the auto-open is a
convenience on top of it.

## The plan, and the block

The plan is what makes step 1's approval mean something, so it is armed the same way the
gate is: `plan_report.acknowledged` is `false` until the user approves the list, and while
it is `false` the `PreToolUse` hook denies **every** edit in the repo.

That puts one hard ordering requirement on step 1, because the hook exempts only the paths
the ledger already names:

1. Write the ledger, with `plan_report.path` set and `acknowledged: false`.
2. Write the HTML to that path. (Exempt, because step 1 recorded it.)
3. Open it, and print the `file://` URL.
4. Ask for approval — the same one call that presents the slice table.
5. On approval, set `acknowledged: true`.
6. **Then** add the `docs/index.md` row. Before step 5 that write is denied, and being
   denied by your own gate reads like a bug.

The exemption is bounded as well as ordered: the recorded path has to end in `.html` and
resolve under `docs/` or `.claude/slice-reports/`, which is where both reports go anyway.
Recording anything else does not make it writable — the hook declines to treat it as a
report, says so on stderr, and denies the write like any other edit.

A re-cut overwrites the same path and re-opens it. Acknowledgement stays `false` throughout,
so a user who rejects the list three times is never quietly unblocked.

**The plan is a snapshot, not a dashboard.** It is not regenerated as slices settle, and the
slice table does not gain a status column. Its value at step 7 is being exactly what was
approved — refreshing it mid-run would erase the only record of what the plan failed to see,
which is the most useful thing the closing report has to say.

There is exactly one exception, and it is about the document rather than the work: the meta
strip's `{{PLAN_STATUS}}` reads `plan_report.acknowledged`, so at first write it says
`awaiting approval` and it would say that forever on a page nobody re-renders. Step 1
therefore writes the page a second time the moment approval lands, before the branch is cut.
Nothing else on the page can have changed between those two writes — the slice list being
rendered is the list just approved — so no record is lost, and the alternative is a page
that claims to be awaiting an approval it already got. After that second write the plan is
never touched again.

## Why the plan does not name the branch

The plan's meta strip names `{{BASE_BRANCH}}` and no other branch, which looks like an
omission and is not.

The branch a task commits onto is cut at the **end** of step 1, after approval, because
cutting one for a plan the user then rejects leaves a litter branch behind for nothing. So
at the moment the plan is written — and at the moment it is re-written on approval, which
still precedes the cut — the ledger's `branch` is `null` and there is no branch to name.
Step 0 also depends on that `null`: it reads a null `branch` as "this task never got past
step 1", so filling the field in early to make the page look complete would break the
resume path.

Three ways out were available. Cutting the branch before the plan renders would make
`{{BRANCH}}` true at the cost of littering a branch per rejected plan. Rendering it as
`not yet cut` would put a string on a page that is never regenerated, so it would read
`not yet cut` long after the branch existed — the same defect as a frozen `awaiting
approval`. Dropping it is what this skill does, because the plan has a truthful branch fact
available and it is the more useful one: `base_branch`, recorded from `git rev-parse
--abbrev-ref HEAD` before the plan is written, is what the whole task hangs off, what
`git merge-base` needs at step 7, and what a reader asking "where did this come from" is
actually asking. The closing report names the task's branch, because by then there is one.

## Estimating lines honestly

Every line count in the plan is a guess made before the code exists. It is worth making
because size is what tells a reviewer whether a cut is sane — and worthless if it is
fabricated, so each slice carries the **evidence** it was derived from, in the ledger's
`basis` field, rendered under the intent.

Derive, do not guess:

| Slice shape | Where the number comes from |
| --- | --- |
| Rename or sweep | `rg -c <symbol>` per file. Sites ≈ changed lines, plus import churn |
| Move or extract | the length of what moves, counted, then doubled — it is removed and added |
| New behavior in an existing file | a comparable function already in that file, measured |
| A new file | its shape: a type plus *n* methods, at the size that file's neighbours run to |
| A test slice | existing cases in the same test file, times the number of new cases |
| Docs | the sections being written, at the length of the ones around them |

**Ranges, not points.** A countable change gets a tight one — `40-50` for a sweep whose
sites you counted. A behavior slice gets a wide one — `30-70` — because the number is
inferred, and a range that admits it is more informative than a false-precise `48`.

**`unknown` is a legitimate estimate.** A slice whose size genuinely cannot be derived
until an earlier slice lands says `unknown` with the reason as its basis. An honest gap
costs the reviewer nothing; an invented number costs them their calibration.

Estimates are per file, in the ledger's `files` entries, and the slice total is their sum.
The plan renders the sum; the ledger does not store it.

### Adding up estimates

An `est` is one of three things: `"48"`, `"40-50"`, or `"unknown"`. One rule adds them,
everywhere a total appears — a slice's `{{SLICE_EST}}`, a file's `{{BR_EST}}` across slices,
and the page's `{{EST_LINES_TOTAL}}`:

- Sum the low bounds, and sum the high bounds, over every `est` in the set that is **not**
  `unknown`. Render `low–high`, or the bare number where they are equal. A point estimate
  contributes its number as both bounds.
- **`unknown` is never counted as zero.** Excluding it and saying so is honest; treating it
  as nothing understates the task in the one place a reviewer is calibrating on. Count the
  `unknown` entries and carry the count beside the range: ` + 1 unknown` appended to
  `{{SLICE_EST}}`, and ` · 2 unknown` in the est-lines tile's label via
  `{{EST_UNKNOWN_NOTE}}`, which is empty when there are none.
- Where **every** `est` in the set is `unknown`, the total is the bare word `unknown` — no
  range is invented, and the count is not appended to it, since `unknown + 1 unknown` says
  the same thing twice.

A line count means added plus removed, on both sides of the comparison. That is what the
derivation table above already assumes — a move is "the length of what moves, doubled,
because it is removed and added" — and it is what makes the closing report's `Est.` and
`Actual` columns the same quantity.

## Blast radius has two halves

The files that change are the smaller half, and the one a diff would have shown anyway.

**Changed** — every file across every slice, one row each, with its summed estimate, the
slice **ids** touching it, and one clause on what happens to it. The ids, not their count:
`3, 5, 7` tells the reviewer where to look and `3` does not, and the count is still visible
in the list. A file appearing in three or more slices goes in the summary: it is either the
seam the work runs along or evidence the cut is wrong, and the reviewer decides which.

The clause comes from the ledger's `files[].note`, written at step 1. It is the same clause
the slice card's `Files` line carries (GATE.md) — "hash on write, hash on lookup", "covers
both paths" — so it is derived once during reconnaissance rather than re-invented at each
presentation. Where a file appears in several slices, the row joins their notes.

**Affected but not changed** — what the task reaches without editing. This is the half worth
the page, because it is what surprises people after a merge. Derive it per slice:

- callers of anything whose shape changes, found outside the slice's own files, that no
  slice's `files` list covers
- exported surface — public functions, types, routes, schemas, CLI flags — whose contract
  moves under a consumer that is not in the plan
- tests exercising the changed behavior that the plan does not update
- generated or vendored output that will drift out of date

Each row says how the task reaches it and which slice handles it — three columns, so the
ledger holds three fields. An `untouched` entry is
`{"path", "reason", "handled_by"}`: the file or exported surface, how the task reaches it
without editing it, and the id of the slice that deals with it. `handled_by` is `null` when
nothing does, and **`null` renders as `not planned`** — a legitimate answer and the most
important row on the page, because it is the seam between "the branch works" and "the branch
is finished", and the reviewer is the one who gets to decide whether that is acceptable.
A row whose `handled_by` names a slice id that is not in the list is a rendering bug.

Flat prose would not do here: the plan needs to sort and count these rows, the gate's
blast-radius question needs the reason without the slice id welded to it, and step 7 needs
to know which of them a slice actually covered. These rows are the same set the gate's
blast-radius question will name slice by slice; stating them up front is what stops the
third slice's answer from being a surprise.

## What the closing report needs

Five things the ledger holds only because the report needs them, and one it does not:

- **`trail`** — one entry per time a slice reached the gate, appended at step 6 and never
  read until step 7. The gate trail is the only part of the loop `git log` cannot
  reconstruct: commits record what was approved, not what was sent back. `note` carries one
  clause on a `rejected` or `directed` entry and is absent on an `approved` one, where there
  was nothing to say.
- **estimates** — kept on every slice for the whole task, since a comparison needs both
  sides. This is why `files` entries are not cleared the way `card` and `gate` are.
- **`lessons`**, each with a `fate` field written at step 7: `promoted` to `CLAUDE.md`, or
  `dropped`. The page states which way every lesson went, so the fate has to be somewhere
  the page can be regenerated from. It is `null` until step 7 settles it, and step 3 reads
  only `lesson`, so it costs nothing on any slice's read of the ledger.
- **`drift`** — one entry per thing the approved plan did not see, `{"kind", "text", "src"}`,
  appended when it happens and read only at step 7. `kind` is `added` (a slice created after
  the plan was approved), `parked` (work lifted out of an over-budget diff) or `dropped` (a
  slice in the plan that never got built — which on a normal close is none of them, and on
  the abandon path is every unbuilt slice). Without it a slice added at step 6 is
  indistinguishable from one the plan always had, and the scope-drift section is the report's
  answer to "what did the plan miss".
- **`task_status`** — `complete` or `abandoned` by the time the report renders. It shares no
  value with a slice's `status`, deliberately: the four slice statuses are validated by the
  `PreToolUse` hook and an overlap would make one field's vocabulary depend on the other's.
- **actual line counts** come from git, not the ledger. `git diff --numstat <first
  base_ref>..HEAD` gives the per-file totals for the whole branch, and `git show --stat
  <sha>` gives one slice's — so nothing per-file needs persisting to render either table.

Per-slice actuals for the accuracy table come from each commit: `git show --numstat <sha>`.
The trail's `actual` field records the slice total at settle time so the table renders
without walking every commit, but git remains the authority where they disagree.

### Estimate against actual, precisely

The accuracy table puts three numbers side by side, and they only mean anything if they are
the same quantity:

- **`{{SLICE_EST}}`** — the slice's summed estimate, by the rule above. `—` for a slice added
  after the plan was approved, which had no estimate to be wrong about.
- **`{{SLICE_ACTUAL}}`** — added **plus** removed for that slice's commit, one number, from
  `git show --numstat <sha>`. Not the `+/−` pair: the pair is in the trail and in the files
  table, and this column exists to be compared against a range. `+62 −16` renders here as
  `78`.
- **`{{SLICE_DELTA}}`** — signed distance from the **nearest edge** of the estimate range,
  and `±0` when the actual landed inside it. Estimate `40-50` against 78 is `+28`; against
  30 it is `−10`; against 44 it is `±0`. `{{DELTA_CLASS}}` is `over`, `under` or `close` to
  match, and `over` is the only one the stylesheet colours, because the plan under-calling
  the work is the failure worth seeing.
- Where the estimate is `—` or `unknown`, both the delta and its class render empty. An
  invented delta against an absent estimate is the one number on the page that could not be
  wrong, which is exactly why it must not be there.

## Both summaries

Each page opens with the summary, because it is the only part guaranteed to be read.

Above it, `{{SUBTITLE}}` is one sentence — the page's answer to "what am I looking at",
read before anything else and often instead of everything else. Plain text, no markup, ~140
characters. On the plan it says what the task is and the shape of the cut: *"Seven slices,
mechanical first, hashing the token store and then migrating the rows already in it."* On
the report it says what shipped and the one deviation worth knowing: *"All seven reviewed,
one rejection on slice 3, and the plan under-called the migration by 90 lines."* It carries
no number that is not also in a tile or a table below it.

**The two summaries and the subtitle are the only prose on either page not stored in the
ledger**, and that is a deliberate exception rather than an oversight in "no fact lives only
in the HTML". They state no fact of their own: every number in them appears in a tile or a
table on the same page, so a regenerated page reproduces every *fact* and rewrites only the
sentence that framed it. Anything a regeneration could not recover — a lesson's fate, which
slice handles an untouched file, what the plan never saw — is a ledger field for exactly
that reason.

The plan's summary says what the task is, how it was cut and why in that order, where the
risk sits, and what is deliberately out of scope. Name the riskiest slice and the largest
one by id.

The report's summary says what shipped, where the plan was wrong and by how much, which
slices came back and why, and what was parked and never built. **Lead with the awkward
number.** A plan that under-called the work by double is the most useful sentence on the
page, and burying it in a table is how a report becomes decoration.

Neither summary introduces a number that is not also in a table below it.

## Every placeholder, and where it comes from

Both templates are filled from the ledger plus git and nothing else. Every `{{PLACEHOLDER}}`
in either file appears below with its source; a value with no source here is not a value to
guess at. `<ledger>` means `.claude/slices.json`, and `<slices>` its `slices` array.

### Shared by both pages

| Placeholder | Source |
| --- | --- |
| `{{PROJECT_NAME}}` | basename of `git rev-parse --show-toplevel` |
| `{{TASK}}` | `<ledger>.task` |
| `{{DATE_ISO}}` | the day the page is written, `YYYY-MM-DD`, never changed afterwards |
| `{{SUBTITLE}}` | one sentence, written not stored — see [Both summaries](#both-summaries) |
| `{{SUMMARY_PARAGRAPHS}}` | 2–4 `<p>` elements, written not stored — same section |
| `{{FILE_COUNT}}` | plan: distinct `<slices>[].files[].path`. Report: distinct paths in the branch numstat |
| `{{SLICE_ID}}` `{{SLICE_TIER}}` `{{SLICE_INTENT}}` | the slice's `id`, `tier`, `intent`. `tier` doubles as the tag's css class; both values exist as classes |
| `{{SLICE_EST}}` | that slice's summed `files[].est` — see [Adding up estimates](#adding-up-estimates) |

### Slice plan only

| Placeholder | Source |
| --- | --- |
| `{{SLICE_COUNT}}` | `len(<slices>)`, as a bare number for the stat tile |
| `{{SLICE_COUNT_PHRASE}}` | the same count with its noun agreeing: `1 slice`, `7 slices` |
| `{{BASE_BRANCH}}` | `<ledger>.base_branch`. The plan names no other branch — see [Why the plan does not name the branch](#why-the-plan-does-not-name-the-branch) |
| `{{PLAN_STATUS}}` | `awaiting approval` while `plan_report.acknowledged` is `false`, `approved` once it is `true` |
| `{{BEHAVIOR_COUNT}}` `{{MECHANICAL_COUNT}}` | slices counted by `tier` |
| `{{EST_LINES_TOTAL}}` | every slice's every `files[].est`, summed by the range rule |
| `{{EST_UNKNOWN_NOTE}}` | ` · <n> unknown` where any `est` is `unknown`, otherwise **empty** |
| `{{UNTOUCHED_COUNT}}` | distinct `<slices>[].untouched[].path` across the task |
| `{{SLICE_BASIS}}` | the slice's `basis` |
| `{{SLICE_DEPENDS}}` | the slice's `depends_on` as comma-separated ids ascending, or `none` when the list is empty — never blank, because a blank cell reads as an omission |
| `{{FILE_PATH}}` `{{FILE_EST}}` | one `files` entry's `path` and `est` |
| `{{BR_PATH}}` | a distinct path across every slice, largest summed estimate first |
| `{{BR_EST}}` | that path's `est` summed across the slices touching it |
| `{{BR_SLICES}}` | the **ids** of those slices, comma-separated ascending — not their count |
| `{{BR_NOTE}}` | that path's `files[].note`; the notes joined where several slices touch it |
| `{{UT_PATH}}` `{{UT_REASON}}` | an `untouched` entry's `path` and `reason` |
| `{{UT_HANDLED_BY}}` | that entry's `handled_by` as `slice <id>`, or `not planned` where it is `null` |
| `{{LEDGER_PATH}}` | `.claude/slices.json`, repo-relative |

### Slice report only

| Placeholder | Source |
| --- | --- |
| `{{REVIEWED_COUNT}}` | slices whose `status` is `reviewed`, as a bare number |
| `{{REVIEWED_PHRASE}}` | the same count with its noun agreeing: `1 slice reviewed`, `7 slices reviewed` |
| `{{BRANCH}}` | `<ledger>.branch`, which by step 7 is cut and non-null |
| `{{FIRST_SHA}}` `{{LAST_SHA}}` | first and last `commit` in slice-id order, short shas |
| `{{STATUS}}` | `<ledger>.task_status` verbatim: `complete` on a normal close, `abandoned` on the abandon path. Those are the only two values the report is ever written under |
| `{{PLAN_REPORT_PATH}}` | `<ledger>.plan_report.path` |
| `{{ARCHIVE_PATH}}` | `.claude/slices-archive/YYYYMMDD_<slug>.json` — the path step 7 is about to archive to |
| `{{ACTUAL_LINES_TOTAL}}` | added plus removed for the whole branch, `git diff --numstat <first slice's base_ref>..HEAD` |
| `{{REJECTED_COUNT}}` `{{DIRECTED_COUNT}}` | `trail` entries counted by `verdict` — occurrences, not distinct slices |
| `{{LESSON_COUNT}}` | `len(<ledger>.lessons)` |
| `{{SLICE_ACTUAL}}` `{{SLICE_DELTA}}` `{{DELTA_CLASS}}` | see [Estimate against actual, precisely](#estimate-against-actual-precisely) |
| `{{SLICE_SHA}}` | the slice's `commit`, short |
| `{{TRAIL_SLICE}}` `{{TRAIL_VERDICT}}` | a `trail` entry's `slice` and `verdict`, in ledger order. `verdict` doubles as the tag's css class; `approved`, `directed` and `rejected` all exist as classes |
| `{{TRAIL_NOTE}}` | that entry's `note`, or `—` on an `approved` entry, which carries none |
| `{{TRAIL_SHA}}` | that entry's `commit`, or empty on a non-approval |
| `{{LESSON_TEXT}}` `{{LESSON_FROM}}` | a `lessons` entry's `lesson` and `from_slice` |
| `{{LESSON_FATE}}` | that entry's `fate` — `promoted` or `dropped`, both of which exist as tag classes. A lesson still `null` at render time means step 7 skipped it; settle it rather than rendering it |
| `{{DRIFT_KIND}}` | a `drift` entry's `kind` — `added`, `parked` or `dropped`, all three of which exist as tag classes, so the label and the class are the same string |
| `{{DRIFT_TEXT}}` `{{DRIFT_SRC}}` | that entry's `text` and `src` |
| `{{FILE_PATH}}` `{{FILE_ADDED}}` `{{FILE_REMOVED}}` | one row of `git diff --numstat <first base_ref>..HEAD`, most changed first |
| `{{FILE_SLICES}}` | the **ids** of the slices listing that path, comma-separated ascending — not their count, and `—` for a file no slice planned |
| `{{FILE_PLANNED}}` | `yes` where the path appears in any slice's `files`, otherwise `unplanned — <why it turned out to be needed>` |

Three placeholders are deliberately allowed to render empty: `{{EST_UNKNOWN_NOTE}}` and
`{{DELTA_CLASS}}`, neither of which is a visible cell on its own, and `{{TRAIL_SHA}}`, where
there is no commit because the slice was sent back. Everything else has a value for every
case, including a stated one for "nothing here": `none`, `not planned`, `—`, `unplanned`. A
blank cell in a rendered report is a rendering bug, because a reader cannot tell it from a
fact nobody bothered to fill in.
