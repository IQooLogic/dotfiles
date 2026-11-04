# Slicing

How to cut work into slices. Disclosed reference for [`slice`](SKILL.md).

## The budget

A change fits in two minutes of human review when:

- **≤ ~80 changed lines**, ignoring lockfiles, generated code, golden files, and vendored trees
- **≤ 3 files** touched
- **one conceptual change** — the intent is one sentence with no "and"
- **one package, by default, on a behavior slice** — the files share one package, so the reviewer loads one set of invariants instead of holding two and the interface between them. A behavior slice that spans packages is usually the owning change welded to its consumers, and cuts into two slices along that seam. Where it genuinely does not, the card names the packages and why (GATE.md) — a default departed from openly, not a wall. Mechanical slices are unbounded here: a rename or a sweep spans whatever it spans, held by the line and file caps instead.
- **syntactically valid** — every touched file parses. This is the floor, and no intent is exempt from it: an unparseable file cannot be read as a change.
- **green where the slice can be** — it builds and its tests pass. Exactly two intents are exempt. A slice whose intent *is* a failing test is **red** on purpose: it must fail on exactly the assertion the intent names, with everything else passing — read the failure to confirm that, since a red slice failing for a second reason is not the slice it claims to be. A slice whose intent is types, signatures and stubs may leave the tree non-compiling, because what it calls for arrives in a later slice. Any other slice that will not build is over budget or badly cut, not exempt.
- **honest about how far it got** — the card's `Verified` line names what was run and what was not, so "does not build yet" is something the reviewer is told rather than something they discover
- **independently revertible** — reverting it puts the tree back in the state the slice found it, rather than into a new broken one

Measure before presenting, never after.

The estimate step 1 wrote into the ledger is not this measurement and does not stand in for it. It was a guess made before the code existed, and a slice is over budget on what `git --no-pager diff --stat` says now — a diff that blew through its own estimate is a fact for the closing report, never a reason to widen the budget.

## What counts as one package

The smallest unit the language enforces visibility across. Where a language enforces none, the directory that mirrors the import path.

Two things hold across all of them. A package's tests count as part of it wherever the build system keeps them — a mirrored `test/` tree is not a second package, or no slice could carry a test without spending its budget on the boundary. And a re-export surface — `__init__.py`, `mod.rs`, a context facade — belongs to the wiring slice that consumes the change, never to the slice that owns it.

**Go** — the directory, enforced. `foo` and `foo_test` in the same directory are one package for this purpose.

**Odin** — the directory, enforced, and Go's rule transfers whole: every file in a directory declares the same package, subdirectories are separate packages, and `@(private)` is package-scoped. `@(private="file")` narrows a symbol to its file without creating a smaller package below the directory.

**Java and Kotlin** — two boundaries of different strength. The build module (Gradle or Maven subproject) is hard: a behavior slice crossing one is re-cut rather than justified, and Kotlin's `internal` is module-scoped, so the module is where encapsulation actually lives. The directory-package is the default, and a softer one than Go's — Java packages are finer-grained, so `service` plus `dto` is often genuinely one change. Cross a package and say why; cross a module and re-cut.

**Python** — nothing is enforced, so both boundaries are conventional. The importable package is the default and the distribution — a subproject with its own `pyproject.toml` — is the hard one. `_`-prefixed names are advisory and do not carve out a smaller unit.

**Elixir** — the OTP application is hard: in an umbrella, `apps/foo` and `apps/bar` are never one slice. Inside an app the unit is the context rather than the bare directory — `lib/my_app/accounts.ex` together with everything under `lib/my_app/accounts/` is one, because a context is already built to be an encapsulation boundary and `defp` is the only visibility Elixir enforces. In a Phoenix app the step from `lib/my_app/` to `lib/my_app_web/` is the provider-to-consumer seam this default exists to cut on.

**Rust** — the crate is the visibility root but usually too coarse to constrain anything, since one crate is often the whole project. The unit that bites is the top-level module under `src/`: `src/auth/**` is one.

**Zig** — there is no intra-project package system to constrain on. A file is a struct and imports are by path, so the unit degenerates to the directory and the file cap does the work. Do not manufacture a boundary here.

## The primary cut: mechanical vs behavior

Mixing mechanical and semantic change in one slice is what makes agentic diffs unreviewable. A 200-line diff that is 190 lines of rename plus 10 lines of new logic costs ten minutes to locate the 10 lines.

**mechanical** — the same program, differently arranged. Renames, moves, extractions, signature threading, import churn, formatting, generated-file refresh, test-only additions, docs. Reviewed by confirming it is mechanical.

**behavior** — the program now does something new or different. Reviewed line by line.

Every slice is one or the other. When a change needs both, the mechanical part goes first, in its own slice.

## Always behavior tier

Gate these fully however small the diff:

error handling and its absence · auth and authz · data migrations and schema change · concurrency and locking · money and time arithmetic · external API contracts and their serialisation · retries and timeouts · deletion of code or data · anything a recorded lesson already named.

## Cutting recipes

**Feature** — 1) types and signatures with stubs plus a failing test — the one slice that may legitimately not compile; 2) core logic to green; 3) wiring and call sites; 4) error paths and edge cases; 5) docs.

**Bugfix** — 1) a failing test that reproduces it; 2) the fix; 3) the adjacent cases the same bug implies.

**Refactor** — one transformation per slice, every one mechanical. Rename, then move, then extract — never all three at once.

**Sweep or migration** — one slice per batch of sites, mechanical, batched so each stays under budget. Each intent states how many sites remain.

**Phase from a plan** — a phase is rarely a slice. Cut each phase into slices and keep the phase name in the intent.

## Ordering

A slice depends only on slices already `reviewed`. Where two slices are independent, put the riskier one first — the user's attention is freshest there.
