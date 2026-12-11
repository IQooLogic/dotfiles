BINARY := docs-impact

# Policy, not a preference: a makefile assignment beats the environment, so a
# stray CGO_ENABLED in the shell cannot quietly change how this project builds.
# Override deliberately with `make CGO_ENABLED=1 build`.
CGO_ENABLED := 0
export CGO_ENABLED

# The GOOS/GOARCH pairs this project promises to work on. `crosscheck` compiles every one of
# them inside the gate, so a change that breaks a platform fails before it lands.
PLATFORMS := linux/amd64 linux/arm64 darwin/arm64

DEADCODE ?= deadcode
GOLANGCI ?= golangci-lint

# Every tool the gate needs beyond the Go toolchain itself; `make tools` installs them.
# @latest by choice: the gate tracks current tool behaviour, so re-running this can surface
# new findings on code that has not changed.
TOOLS := \
	golang.org/x/tools/cmd/deadcode@latest \
	github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest

# The gate is an ordered sequence, not a set: a failure must stop the steps behind it.
# Parallel make — via -j or a `make -j24` shell alias — would run past the failure, so this
# makefile stays serial whatever the caller asks for.
.NOTPARALLEL:

.PHONY: check tools fixcheck fix lint deadcode build crosscheck test tidy

# check is the phase gate. Green here is what lets a phase close.
# It reads the source and never rewrites it, so a green gate leaves the tree exactly as it
# found it.
# Source-level analysis first so the cheap checks fail before the slow ones run.
# There is no separate `go vet` step: govet is in golangci-lint's default linter set, so
# `lint` already runs it.
check: fixcheck lint deadcode build crosscheck test

# Installs into $(go env GOPATH)/bin. Run it when the gate reports a missing tool.
tools:
	@for t in $(TOOLS); do \
		echo "go install $$t"; \
		go install "$$t" || exit 1; \
	done

# The gate asserts the modernisations are already applied and prints the patch when they
# are not; `make fix` is the one place that rewrites source, run deliberately.
fixcheck:
	go fix -diff ./...

fix:
	go fix ./...

lint:
	@command -v $(GOLANGCI) >/dev/null || { \
		echo "golangci-lint is not installed — run 'make tools'"; \
		exit 1; \
	}
	$(GOLANGCI) run

# -test adds test functions as entry points. A library has no main to start from, and where
# a main does exist the results are the same, so the flag is unconditional.
deadcode:
	@command -v $(DEADCODE) >/dev/null || { \
		echo "deadcode is not installed — run 'make tools'"; \
		exit 1; \
	}
	@found=$$($(DEADCODE) -test ./...); \
	if [ -n "$$found" ]; then \
		printf '%s\n' "$$found"; \
		echo "deadcode: the functions above are unreachable"; \
		exit 1; \
	fi

# Compile-only. -o /dev/null keeps the tree clean whatever the package count: `go build ./...`
# alone discards output for several packages but writes a binary into the repo root for one.
build:
	go build -o /dev/null ./...

# Same compile check, once per promised platform. With CGO_ENABLED=1 each target also needs a
# matching C cross-toolchain, and go reports the missing one rather than skipping it.
crosscheck:
	@for p in $(PLATFORMS); do \
		echo "GOOS=$${p%/*} GOARCH=$${p#*/} go build ./..."; \
		GOOS=$${p%/*} GOARCH=$${p#*/} go build -o /dev/null ./... || exit 1; \
	done

# The race detector needs cgo to build, whatever this project's own cgo policy is.
test:
	CGO_ENABLED=1 go test -race ./...

tidy:
	go mod tidy

.PHONY: install-hook

# Same as running ./install-hook.sh: adds the Claude Code hook to ~/.claude/settings.json.
install-hook:
	./install-hook.sh
