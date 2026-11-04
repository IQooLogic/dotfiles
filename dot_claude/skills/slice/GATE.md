# The gate

The card and the questions that stand between one slice and the next. Disclosed reference for [`slice`](SKILL.md).

## The slice card

Fixed format, presented with the diff before any question:

```
Slice 3/7 · behavior · store refresh tokens hashed
Files      internal/auth/token.go       +48 −14   hash on write, hash on lookup
           internal/auth/token_test.go  +14 −0    covers both paths
Verified   go build ./... · go vet · go test -race ./internal/auth (12 pass)
Guessed    used SHA-256 over bcrypt — these are high-entropy random tokens,
           so I read the cost of bcrypt as unjustified
Not done   existing plaintext rows are untouched; slice 5 migrates them
Risk       token.go:47 — the lookup now hashes before comparing, so any caller
           still passing a pre-hashed value silently misses
```

The card is what makes two minutes enough. `Guessed` and `Risk` carry the load: a behavior card that leaves either empty is not finished.

`Files` gets one line per file: the path, that file's own `+/−`, and the reason it is in the slice. A shared total says how big the diff is; the per-file reason says what to expect inside each one before reading it — and a file whose reason will not fit in a clause is usually a file that belongs to a different slice.

A behavior slice whose files span more than one package (SLICING.md) adds one line naming them and why they would not cut apart:

```
Packages   internal/auth + internal/session — the token's lifetime is written
           in one and read in the other; splitting leaves neither side green
```

Without that line the reviewer reads a multi-package behavior diff as an oversight rather than a decision, and has to work out for themselves whether the second package is part of the change or a mistake — the same thing a vague `Verified` does to a non-compiling slice. A mechanical slice needs no such line; package count is not what makes a sweep expensive to read.

On a **red** slice, `Verified` names the assertion that fails and confirms nothing else does.

On a slice that does not compile, `Verified` says so, names what is missing, and names the slice that supplies it:

```
Verified   parses (gofmt -e) · does not build yet — tokenStore has no
           implementation until slice 2; no tests run
```

A vague `Verified` is the one thing that makes a non-compiling slice unreviewable, because the reviewer cannot tell an intended gap from a mistake.

## behavior tier — three questions

Each answer changes what happens next, and each changes something different. Name the edit every answer would produce before asking: two questions whose answers produce the same edit are one question wearing two hats, and the second becomes a verifiable instead. Ask all three in one AskUserQuestion call.

Every question opens with the file it is about, and the symbol where that narrows it. The reviewer should never have to search the diff to work out what is being asked.

1. **Decision** — a choice made without knowing the user's preference, stated with its alternative and your reason. _"`store.go` — I used a mutex over a channel in `Set` because writes are rare. Keep it?"_ Options: keep, or switch to the alternative.

2. **Blast radius** — what else this change touches, and what you did about it. _"`parse.go` — `Parse` changed shape; three callers in `cmd/` still use the old signature behind an adapter. Update them now, or next slice?"_

   Where the slice was kept to one package and its consumers left for a later one, this is where they get named, and the card's `Not done` carries the same names. A reviewer approving a contract whose call sites are not in the diff is imagining them unless told — which is how splitting on the package seam turns into more work rather than less.

   The slice's `untouched` list in the ledger is where step 1 already recorded these, so start from it rather than re-deriving the set — and where the build found one the plan missed, say that it is new. A consequence the plan named and a consequence it did not are different news.

   Each entry is `{"path", "reason", "handled_by"}`, and `handled_by` is already the answer to "now, or next slice?": a slice id means the plan says something later covers it, and `null` means nothing does. Ask about the ones the plan left unhandled and the ones the build just found; the rest are settled unless this slice changed what they rest on. Where the user's answer moves one, update its `handled_by` — the plan report keeps its snapshot, but the ledger is what step 7 reads.

3. **Verifiable** — one fact visible only in the diff, where the obvious guess is wrong. Anchor it to the file and the symbol the fact lives in: _"`token.go` — `Lookup` on empty input returns —?"_ Options: the truth, plus two plausible alternatives drawn from what the code could have done.

An unanchored verifiable is a memory test rather than a review question. The reviewer cannot tell whether they are being asked about the diff in front of them or about the codebase at large, so a wrong answer no longer means the code and their model of it diverged — it may only mean they looked in the wrong file. That reading is the whole point of the question, and it is lost.

Build #3 from the code and hold its answer until the user picks — no hints beforehand, and no softening of the comparison afterwards. Then check the pick against the diff exactly.

A mismatch says the code and the user's model of it have diverged. It does not say which one is wrong, and both happen. State what the code actually does, then ask which case this is:

- **the code is wrong** → rejection. Record the lesson and go to step 6.
- **the code is right, the expectation was stale** → approval. Record the divergence in the slice's `notes` and commit it. Nothing was rejected; the gate did its job by surfacing the gap before three more slices were built on it.
- **the code is right, and the user wants the behaviour they expected instead** → rejection, with the wanted behaviour as the lesson.

Only the first and third produce a lesson, because only they name something to do differently.

Questions #1 and #2 have no answer to get wrong — they ask for a preference and a decision. Disagreeing with what the slice did is a rejection, not an error.

Write all three questions and #3's answer into the slice's `gate` field before asking, so a session that ends mid-gate does not take the questions with it. On resume, ask what is written there — a re-derived question grades against a re-derived answer, and the pair can drift together into agreeing about the wrong code.

Where a slice offers no genuine decision, make #1 a second verifiable question rather than inventing a choice.

## mechanical tier — one question

```
Slice 4/7 · mechanical · rename Handler → RequestHandler across pkg/api
Files      pkg/api/*.go   6 files  +41 −41   call sites of the rename
Verified   go build ./... · go test ./... (all pass) · no logic touched
```

A mechanical slice touching more files than fit gets one line per group, named by what the group is, rather than one line per file.

One question: is this mechanical as described? Options: yes, or no — something changed. "No" moves the slice to behavior tier and asks the full three.

## Rejection

Record what the user said in the ledger's top-level `lessons` as `{"from_slice": <id>, "lesson": "..."}`, concrete enough to act on, then ask fix-in-place or revert. That is their call.

Lessons bind every later slice. A lesson naming a class of mistake also moves that class onto the always-behavior list for the rest of the task.

Merge rather than append when a new lesson names a mistake already listed — one sharp entry outranks three overlapping ones, and the list is re-read on every remaining slice.

Rejection carries no score and no tally. The record that survives is about the code, not about the reviewer.

## Re-gating

A slice comes back to the gate after a fix or a directed addition, and it comes back to a narrower gate than it left. Re-asking a settled question spends the two minutes on ground already covered, and teaches the reviewer that answers do not stick.

Present the card again with the diff of what moved since the last presentation, and ask only about that — usually one question. A settled question returns only when the new work touched what it was about, which makes it genuinely unsettled again.

Keep the answers that still hold in the `gate` field's `settled` list, so a session ending mid-re-gate knows what not to ask twice.

A slice rejected twice is usually a slicing failure rather than a coding one — it is carrying more than one decision, so each fix disturbs the other. Stop re-gating it: say so, and offer to cut it into smaller slices.
