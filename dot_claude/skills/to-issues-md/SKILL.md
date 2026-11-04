---
name: to-issues-md
description: Turn a review, audit, plan, spec, PRD or feature request into a markdown file of tracer-bullet issues, each pinned to file:line at a commit, in the repo's docs tree instead of an issue tracker. Use when the user wants findings, a plan or a new feature broken into issues "as a file", "in markdown", or "under docs/plans", or wants a local issue breakdown to hand to agents. For publishing issues to GitHub/GitLab, use to-issues instead.
argument-hint: "path to the source doc (review/audit/plan/spec/PRD), or blank to use the conversation"
---

# To Issues (Markdown)

Break a source into independently grabbable **tracer-bullet** issues and write
them to one markdown file. Each issue names the code it touches at a pinned
commit, so an agent can pick one up without first rediscovering the code.

The slicing is the same as `to-issues`. The output here is a local file, and
every issue carries **Affected code**.

## Steps

### 1. Inventory the source

The source is the path in the arguments. If there is none, use the conversation.
Read it in full. List every item with an ID. Use the source's own IDs (H1, M3,
US-2, …) when it has them, and assign IDs when it doesn't (F1, F2, …). Give each
item a kind:

- **Finding:** something wrong with code that exists (a bug, gap or risk). Tag
  it **verified** (reproduced, measured or tested) or **unverified** (found by
  reading). A review that says it was static reading makes every finding
  unverified.
- **Requirement:** behaviour that doesn't exist yet (a feature, a user story, a
  plan step). The verified/unverified tag doesn't apply to requirements.

*Done when* every item in the source is on the list, with an ID and a kind, and
every finding has a verified/unverified tag.

### 2. Pin the code

Run `git rev-parse --short HEAD` and record the SHA. For each item, open the
code it concerns at HEAD and write down `path:line` or `path:start-end`, plus a
few words on what sits there. Line numbers copied from the source doc are only
leads: they drift as fixes land. Only locations you have read at HEAD go into
the file. A doc, ADR or config file counts as affected code too, when that file
is what has to change.

A requirement usually adds code that doesn't exist yet. Pin its **integration
points** (the existing structs, wiring, config and tests it plugs into) with
line numbers as above. List files it will create as `path/to/new_file.go`
(new), with no line number, and follow the repo's package layout. Never give a
line number for code that doesn't exist.

Pinning checks the source against the code as it is now, and two things can
turn up:

- **Landed:** the code at HEAD already does what the item asks for. Find the
  commit (`git log -S`, or `git log -- <path>`) and re-tag the item **landed**.
  Plans often lag behind the code, so check before you slice.
- **Correction:** the source is wrong about something, such as a stale path, a
  line in the wrong place, or a claim the code contradicts. Record it for the
  file's *Corrections to the source* section, and slice from what the code
  actually shows.

*Done when* every item has at least one location that you read at HEAD (for a
requirement, an integration point) and is tagged open or landed, and every
mismatch with the source is recorded as a correction.

### 3. Draft the slices

Each issue is a **tracer bullet**: a thin, end-to-end slice that can be verified
on its own. It is never one layer of a larger change. For a feature, the first
slice is the thinnest path that runs end to end, such as one metric exposed
through the real endpoint with its config switch. Later slices widen it.

- Tag each slice **AFK** (an agent can implement and merge it alone) or **HITL** (a human must decide, review, or run it on hardware or an OS that the agent can't reach). Prefer AFK.
- Split an open design question out as its own HITL decision issue, and make the implementation slice blocked by it.
- Prefer many thin slices. Group two items only when a single change fixes both.
- Record which slices must land first (**Blocked by**).

*Done when* a coverage map exists in which every open item ID has at least one
slice, and every landed item appears as a row of the *Already landed* table
instead.

### 4. Quiz the user

Show the breakdown as a table: `# | Title | Type | Blocked by | Covers`. Below
it, give the proposed output path (step 5). Then ask, with AskUserQuestion:

- Is the granularity right? Should any slices be merged or split?
- Are the dependencies and the AFK/HITL tags correct?
- Should the file be added to `docs/index.md`? Ask this every time. Some users
  keep issue breakdowns out of the index, and that overrides a global
  "always index" rule for this file.

Revise and ask again until the user approves.

*Done when* the user has approved the breakdown and answered the index
question.

### 5. Write the file

**Path:**
- If `docs/index.md` exists and `docs/plans/` follows the dated convention, write to `docs/plans/YYYYMMDD_<slug>.md`. Use today's date. The slug says what the file breaks down (e.g. `review-issues`).
- Otherwise, use the path the user approved in step 4.
- If a file already exists at that path, choose a more specific slug (e.g. `project-review-issues`) and tell the user in the report. The existing file may be someone's work, so leave it unread and unchanged.

**Order and numbering:** put blockers first. Number the issues `1..N`, local
to the file, and write dependencies as `#N`.

Use this template:

````markdown
# <Source title> — Issue Breakdown
status: draft
date: YYYY-MM-DD

Source: `<source path or "conversation">`. Code locations pinned at `<sha>`.
<Only if a finding is unverified:> The findings come from reading the code and
have not been reproduced yet. Every AFK issue for a finding must start with a
test that fails before the fix. If the test does not fail, record that the
finding is not confirmed, then close the issue.
<Only if there are requirements:> Requirement issues are built test-first: the
first test fails because the behaviour doesn't exist yet, and passes once the
slice is done.

The issues are vertical slices. **AFK** means an agent can implement and merge
it alone. **HITL** means a human must decide or verify it. Issue numbers are
local to this file.

<Only when step 2 recorded corrections:>
## Corrections to the source

- <What the source says> → <what the code at `<sha>` shows> (`path:line`)

<Only when step 2 found landed items:>
## Already landed

| Item | Commit | Where at HEAD |
|---|---|---|
| <ID: short name> | `<sha>` | `path:line` |

---

## N. <Outcome-phrased title>

**Type:** AFK | HITL · **Covers:** <item IDs>

### Affected code

- `path/to/file.go:120-134` — what is there and why it matters
- `path/to/new_file.go` (new) — what it will hold

### What to build

The end-to-end behaviour once the slice is done, in a few sentences. Write
about behaviour, not layers or diffs. Code locations go in the section above.

### Acceptance criteria

- [ ] <First, for an unverified finding:> Test fails first: <concrete scenario → expected result>.
- [ ] <First, for a requirement:> Test first: <concrete scenario → expected result>, failing before the slice and passing after.
- [ ] <Observable, checkable outcome>
- [ ] <Performance budget or regression guard, if the area has one>

### Blocked by

- #M
<or:> None - can start immediately.

---
````

**Criteria rules:**
- Write every criterion so that someone else can check it.
- HITL criteria name the artifact that proves the work is done, such as a
  recorded ADR, captured tool output, or an updated spec section.
- A title states the outcome ("Queue keeps unacked batch across restart"), not
  the task ("Fix queue").

*Done when* the file exists, has one section per approved slice, each section
has non-empty **Affected code**, and every `#N` reference points to an issue in
the file.

### 6. Index and report

Add a row to `docs/index.md` only if the user said yes in step 4, following the
repo's index format. Then give the user:
- the path,
- the counts (total, AFK, HITL, plus landed items and corrections),
- the new slug, if an existing file forced a change,
- the dependency chains,
- the pinned SHA,
- whether the file was indexed.

Leave the git state as it is. Commit only if the user asks.

*Done when* the report has been given and the index matches the user's answer.
