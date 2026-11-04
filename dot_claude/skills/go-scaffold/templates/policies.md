# Policy blocks

Pick one block per placeholder and paste it into its target verbatim. Everything under a
heading is destination content: no instructions to the agent live inside a block.

## `{{DEPENDENCY_POLICY}}` — stdlib-only

Standard library only. `go.mod` carries no `require` block; keep it that way.

## `{{DEPENDENCY_POLICY}}` — dependencies allowed

Prefer the standard library. Reach for a dependency only when the stdlib alternative is
genuinely insufficient.

## `{{PREFERRED_PICKS}}` — starting table

These concerns are already settled. Reach for the middle column and skip the bake-off below;
the right column records the default it supersedes, so a stray reflex for the popular choice
does not quietly win.

| Concern | Use | Supersedes |
|---|---|---|
| CLI framework | `github.com/urfave/cli/v3` | `github.com/spf13/cobra` |

## `{{PREFERRED_PICKS}}` — none named

Nothing settled yet, so every dependency goes through the bake-off below. Add a row here the
first time a bake-off settles a whole concern, recording both the pick and the popular
default it supersedes.

## `{{CGO_POLICY}}` — forbidden

`CGO_ENABLED=0`. The binary links statically and cross-compiles cleanly: no `import "C"`,
and no packages that need it. `make test` sets `CGO_ENABLED=1` regardless, because the race
detector needs cgo to build — that is a test-toolchain requirement, not licence for C in
the source.

## `{{CGO_POLICY}}` — allowed

`CGO_ENABLED=1`. C dependencies are allowed; record each one and the system packages it
needs in `docs/notes/`.

Cross-compiling with cgo needs a C toolchain per target, so `make crosscheck` fails for any
promised platform whose toolchain is absent. Set `CC` per target or narrow `PLATFORMS` to
what this machine can actually build.

## `{{BUILD_POLICY}}` — ships a binary

`make bin` and `make dist` produce artifacts, so they are the only targets that stamp a
version and strip the result. The gate's `build` and `crosscheck` compile plainly: their job
is to prove the code compiles, not to ship it.

`VERSION` comes from `git describe --tags --always --dirty`, so an untagged tree reports its
commit and a dirty tree admits it. `make VERSION=v1.2.3 dist` overrides it for a release. The
linker writes it into `main.version`; when nobody stamps it — a plain `go build`, or
`go install {{MODULE}}/cmd/{{NAME}}@v1.2.3` — the binary falls back to the module version the
go command records in it, so `{{NAME}} -version` answers honestly either way.

`-s -w` drop the symbol table and DWARF, which is about a third off the binary. Panics still
print function names and line numbers, since Go reads those from the pclntab rather than
DWARF; what the stripping costs is `delve` and `gdb`, so build without `BUILDFLAGS` when you
need a debugger attached. `-trimpath` is not a size flag — it keeps local filesystem paths out
of the binary, so the same commit builds identically from any checkout.

Stripping also drops the `-ldflags` record from the build info, so `go version -m` cannot say
what a shipped binary was stamped with. `{{NAME}} -version` is the only thing that can, which
is why it exists.

## `{{BUILD_POLICY}}` — library only

This module ships no binary, so nothing is stamped at link time and the size flags have
nothing to apply to.

`Version` in `{{NAME}}.go` is maintained by hand: bump it in the same commit that tags the
release.

## `{{LAYOUT_TABLE}}` — binary

| Path | Holds |
|---|---|
| `cmd/{{NAME}}/` | `main()` only — logging, signals, exit codes |
| `internal/` | everything the binary actually does; not importable outside this module |
| `docs/` | design docs, indexed in `docs/index.md` |

`main()` wires the process; `run(ctx, args, out) error` is the testable seam. New behaviour
goes behind `run`, never inside `main`.

## `{{LAYOUT_TABLE}}` — library

| Path | Holds |
|---|---|
| `{{NAME}}.go` | the public API — this is what consumers import |
| `internal/` | private helpers, deliberately unreachable from outside the module |
| `docs/` | design docs, indexed in `docs/index.md` |

Every exported identifier is a promise to consumers. Anything that does not need to be
exported belongs in `internal/` or stays unexported.

## `{{LAYOUT_TABLE}}` — library and cli

| Path | Holds |
|---|---|
| `{{NAME}}.go` | the public API — this is what consumers import |
| `cmd/{{NAME}}/` | example binary exercising the library; `main()` only |
| `internal/` | private helpers, deliberately unreachable from outside the module |
| `docs/` | design docs, indexed in `docs/index.md` |

Every exported identifier is a promise to consumers. In the binary, `main()` wires the
process and `run(ctx, args, out) error` is the testable seam — the binary is a consumer of
the library like any other, so behaviour belongs in the package, not in `cmd/`.

## `{{BINARY_TARGETS}}` — ships a binary

.PHONY: bin run dist

# The gate only proves everything compiles; `bin` is what produces an artifact, so this is
# where the version gets stamped and the binary gets stripped.
bin:
	go build $(BUILDFLAGS) -o bin/$(BINARY) ./cmd/$(BINARY)

run: bin
	./bin/$(BINARY)

# One shippable binary per promised platform, named so the target is visible in the filename.
dist:
	@for p in $(PLATFORMS); do \
		goos=$${p%/*}; goarch=$${p#*/}; ext=; \
		if [ "$$goos" = windows ]; then ext=.exe; fi; \
		out=bin/$(BINARY)_$${goos}_$${goarch}$$ext; \
		echo "$$out"; \
		GOOS=$$goos GOARCH=$$goarch go build $(BUILDFLAGS) -o $$out ./cmd/$(BINARY) || exit 1; \
	done

## `{{BINARY_TARGETS}}` — library only

# This module ships no binary, so it has no `bin`, `run`, or `dist` target.

## `{{INSTALL_USAGE}}` — binary

## Install

```sh
go install {{MODULE}}/cmd/{{NAME}}@latest
```

## Usage

```sh
{{NAME}} [target]
{{NAME}} -version
```

## `{{INSTALL_USAGE}}` — library

## Install

```sh
go get {{MODULE}}
```

## Usage

```go
import "{{MODULE}}"
```

## `{{INSTALL_USAGE}}` — library and cli

## Install

```sh
# the library
go get {{MODULE}}

# the example binary
go install {{MODULE}}/cmd/{{NAME}}@latest
```

## Usage

```go
import "{{MODULE}}"
```

The example binary reports the version it was built as, and the library version it was built
against:

```sh
{{NAME}}
{{NAME}} -version
```
