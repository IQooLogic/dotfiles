# to-issues-md

Turn a review, audit, plan, spec, PRD or feature request into **one markdown file
of tracer-bullet issues**, each pinned to `file:line` at a commit, saved in the
repo's docs tree instead of an issue tracker.

> **Human-facing doc.** The agent never loads this file. It reads `SKILL.md`.

## Contents

- [When to use it](#when-to-use-it)
- [Invoking it](#invoking-it)
- [What it does](#what-it-does)
- [What you get](#what-you-get)
- [Findings and requirements](#findings-and-requirements)
- [Pinning rules](#pinning-rules)
- [What it asks you](#what-it-asks-you)
- [Files](#files)
- [Verified behaviour](#verified-behaviour)
- [Limits](#limits)
- [Changing the skill](#changing-the-skill)

## When to use it

| You want… | Use |
|---|---|
| Issues in a local markdown file (`docs/plans/…`) to hand to agents or review in a PR | **to-issues-md** |
| Issues published to GitHub/GitLab | `to-issues` |
| A review or audit of the code itself | a review first, then this skill on its output |

It uses the same slicing approach as `to-issues`: thin vertical slices, AFK or
HITL, and explicit dependencies. It differs in where the output goes, and in
that every issue says exactly which code it touches.

## Invoking it

The agent picks it up from phrasing like "break this into issues as a markdown
file", "write these up as local issues", or "issues under docs/plans". You can
also call it by name:

```
/to-issues-md docs/audit/20260923_project-review.md
/to-issues-md docs/plans/20260819_queue-correctness-fixes.md
/to-issues-md                     # uses the conversation as the source
```

The argument is the path to the source doc. With no argument, the source is
whatever the conversation contains, such as bugs you just described or a
feature you want.

## What it does

```mermaid
flowchart LR
    A["1. Inventory<br/>every item gets an ID<br/>and a kind"] --> B["2. Pin the code<br/>read each location<br/>at HEAD"]
    B --> C["3. Draft slices<br/>tracer bullets,<br/>AFK / HITL, deps"]
    C --> D["4. Ask you<br/>breakdown, deps,<br/>index?"]
    D -->|revise| C
    D -->|approved| E["5. Write file<br/>docs/plans/<br/>YYYYMMDD_slug.md"]
    E --> F["6. Report<br/>path, counts,<br/>SHA, indexed?"]
```

Each step has an explicit completion check, so the agent can't move on early.
For example, step 2 isn't done until every item has a location it has actually
read at HEAD.

## What you get

One file with:

- **Header:** source, the pinned commit SHA, and the test rule that applies (see below).
- **Corrections to the source** *(if any)*: places where the source is wrong
  about the code, such as a stale path, a moved line, or a claim the code
  contradicts.
- **Already landed** *(if any)*: items the code already does, with the commit
  that did it. These don't become issues.
- **One section per issue:**
  - **Type:** AFK (an agent can do it alone) or HITL (a human must decide, or verify on hardware or an OS the agent can't reach). **Covers:** the source item IDs.
  - **Affected code:** `path:line-range` — what is there and why it matters. New files are listed as `path` (new), with no line number.
  - **What to build:** the end-to-end behaviour, not layers or diffs.
  - **Acceptance criteria:** checkable, and test-first.
  - **Blocked by:** `#N` references, or "None - can start immediately".

Blockers come first, and issue numbers are local to the file. The example this
skill was modelled on is `logdrop/docs/plans/20260923_review-issues.md`.

## Findings and requirements

Step 1 sorts every source item into one of two kinds, and the test rule differs:

| Kind | Example | First acceptance criterion | Header rule |
|---|---|---|---|
| **Finding**, unverified | a bug found by reading | *Test fails first* — proves the bug is real | If the test doesn't fail, record the finding as not confirmed and close the issue |
| **Finding**, verified | a bug already reproduced | the reproduction, as a regression test | — |
| **Requirement** | a feature, a user story, a plan step | *Test first* — fails because the behaviour doesn't exist yet, passes after | Built test-first |

One source can hold both kinds. A feature breakdown that uncovers an existing
bug along the way is an example.

## Pinning rules

- **Read at HEAD, never copied.** Line numbers in the source doc are only
  leads, because they drift as fixes land. Only locations the agent has opened
  at the pinned SHA go into the file.
- **Integration points for new code.** A feature pins the existing structs,
  wiring, config and tests it plugs into. Files it will create get `(new)` and
  no line number.
- **Docs count.** When an ADR, spec or config file is what has to change, it
  is listed as affected code.
- **The SHA is in the header,** so a reader can tell how stale the line
  numbers are.

## What it asks you

Before it writes anything, it shows a table (`# | Title | Type | Blocked by |
Covers`) and the proposed path, then asks:

1. Is the granularity right? Should anything be merged or split?
2. Are the dependencies and the AFK/HITL tags right?
3. Should the file be added to `docs/index.md`?

It asks question 3 every time on purpose. Issue breakdowns are often kept out of
the index, and your answer overrides a global "always index" rule for that one
file.

If the target file already exists, it picks a more specific slug (for example
`project-review-issues`) and tells you. It never reads or overwrites the
existing file. It never commits.

## Files

```
to-issues-md/
├── SKILL.md          # what the agent reads: 6 steps + the output template
├── README.md         # this file
└── evals/
    └── evals.json    # test prompts used to check the skill (see below)
```

## Verified behaviour

The skill was tested on 2026-09-23 against the logdrop repo at `5ccca70`. Each
prompt was run once with the skill and once without it, and graded with scripted
checks: file produced, SHA pinned, every issue tagged, dependencies resolve,
cited `file:line` exists at HEAD, plus checks specific to each prompt.

| Source | With skill | Without skill |
|---|---|---|
| Review doc → issues | 12/13 | 12/13 |
| Plan doc → issues (plan already landed) | 11/11 | 9/11 |
| Bugs from the conversation → issues | 12/12 | 10/12 |
| Feature request → issues | 13/13 | 9/13 |

**What the skill adds:** consistent structure. Every issue has an AFK/HITL tag,
a dependency section and test-first criteria. New files are marked `(new)`, and
the index question gets asked. Without the skill, the model often leaves one or
more of these out.

**What the model already does well without it:** reading the code, catching
real defects along the way, and not overwriting existing files.

**Cost:** about 15–20k more tokens per run, and a similar or slightly longer
run time.

The first round of tests led to three fixes, all now in `SKILL.md`:
- the *Already landed* table (the plan test's source had already shipped),
- the rule for choosing a new slug when the target file exists,
- the *Corrections to the source* section.

The feature test led to the finding/requirement split.

## Limits

- **Line numbers go stale.** The pinned SHA tells you by how much. Re-run the
  skill, or re-check the references, once several issues have landed.
- **It doesn't reproduce findings.** It records whether each one was
  reproduced, and makes the first test prove it. If you want findings
  confirmed before the breakdown, reproduce them first.
- **`docs/plans/` path.** The dated `docs/plans/YYYYMMDD_<slug>.md` path is
  used only in repos where `docs/index.md` and the dated convention already
  exist. Anywhere else, you choose the path in step 4.
- **Granularity drifts finer on big sources.** A 22-finding review gave 24 to
  27 issues across runs. Step 4 is where to merge them.

## Changing the skill

- Keep every meaning in one place. The template and the rules live in
  `SKILL.md` only; this README describes them, it doesn't redefine them.
- To re-test after a change, run the prompts in `evals/evals.json` with and
  without the skill, following the `skill-creator` workflow. The feature-request
  prompt is included.
- The guidance in your `writing-great-skills` skill applies: steps end on a
  checkable *Done when*, and prompts state the positive target behaviour rather
  than a prohibition.
