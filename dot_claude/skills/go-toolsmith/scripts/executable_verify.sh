#!/usr/bin/env bash
# go-toolsmith VERIFY pipeline. Report only: never modifies the working tree.
#
# Exit codes:
#   0  PASS    all steps clear
#   1  WARN    proceed, record findings
#   2  ACTION  fix needed: return to IMPLEMENTATION, apply, re-run
#   3  FAIL    blocking finding: return to IMPLEMENTATION
#  64  usage error
set -uo pipefail

usage() {
	cat <<'EOF'
usage: verify.sh [--pkgs PATTERN | --changed [REF]] [--log-dir DIR] [--vettool PATH]
                 [--no-generate] [--timeout DUR] [--shuffle on|off|SEED] [--fuzz DUR]

  --pkgs PATTERN   package patterns, space-separated (default: ./...)
  --log-dir DIR    where full step logs go (default: new temp dir)
  --vettool PATH   project analyzer, run as go vet -vettool (Step 4c)
  --no-generate    skip the go:generate freshness check (Step 1b)
  --timeout DUR    go test -timeout per test binary (default: 120s; 0 disables)
  --changed [REF]  only packages with changes vs REF (default HEAD), plus packages that
                   import them; tidy and generate stay module-wide
  --shuffle VAL    test order: on (default), off, or a seed to reproduce a failure
  --fuzz DUR       opt-in: fuzz every Fuzz* target for DUR each (e.g. 10s, 500x),
                   in a temp copy so failing inputs never land in the tree
EOF
}

pkgs="./..."
log_dir=""
vettool=""
run_generate=1
test_timeout="120s"
pkgs_given=0
changed_mode=0
changed_ref="HEAD"
shuffle="on"
fuzz_time=""

while [[ $# -gt 0 ]]; do
	case "$1" in
	--pkgs) pkgs="${2:?--pkgs needs a value}"; pkgs_given=1; shift 2 ;;
	--changed)
		changed_mode=1
		if [[ $# -gt 1 && "$2" != --* ]]; then changed_ref=$2; shift 2; else shift; fi
		;;
	--shuffle) shuffle="${2:?--shuffle needs a value}"; shift 2 ;;
	--fuzz) fuzz_time="${2:?--fuzz needs a value}"; shift 2 ;;
	--log-dir) log_dir="${2:?--log-dir needs a value}"; shift 2 ;;
	--vettool) vettool="${2:?--vettool needs a value}"; shift 2 ;;
	--no-generate) run_generate=0; shift ;;
	--timeout) test_timeout="${2:?--timeout needs a value}"; shift 2 ;;
	-h | --help) usage; exit 0 ;;
	*) echo "verify.sh: unknown argument: $1" >&2; usage >&2; exit 64 ;;
	esac
done

read -ra pkg_args <<<"$pkgs"

duration_re='^(0|([0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h))+)$'
if [[ ! "$test_timeout" =~ $duration_re ]]; then
	echo "verify.sh: --timeout: not a Go duration: $test_timeout (e.g. 90s, 10m, 1h30m, 0)" >&2
	exit 64
fi
if ((pkgs_given && changed_mode)); then
	echo "verify.sh: --pkgs and --changed are mutually exclusive" >&2
	exit 64
fi
if [[ ! "$shuffle" =~ ^(on|off|[0-9]+)$ ]]; then
	echo "verify.sh: --shuffle: want on, off, or a numeric seed: $shuffle" >&2
	exit 64
fi
if [[ -n "$fuzz_time" && ( "$fuzz_time" == 0 || ! "$fuzz_time" =~ ^(([0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h))+|[0-9]+x)$ ) ]]; then
	echo "verify.sh: --fuzz: want a non-zero duration (10s, 1m) or iteration count (500x): $fuzz_time" >&2
	exit 64
fi

# Install hints — every missing tool is reported with how to get it.
HINT_GOLANGCI="go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest (or: pacman -S golangci-lint)"
HINT_STATICCHECK="go install honnef.co/go/tools/cmd/staticcheck@latest"
HINT_GOVULN="go install golang.org/x/vuln/cmd/govulncheck@latest"
HINT_CC="pacman -S gcc | apt install build-essential | dnf install gcc"
HINT_PY="pacman -S python | apt install python3 | dnf install python3"
HINT_GIT="pacman -S git | apt install git | dnf install git"

if [[ -z "$log_dir" ]]; then
	log_dir=$(mktemp -d -t go-verify.XXXXXX) || { echo "verify.sh: cannot create log dir" >&2; exit 3; }
fi
mkdir -p "$log_dir" || { echo "verify.sh: cannot create $log_dir" >&2; exit 3; }

tmp_dirs=()
cleanup() {
	local d
	for d in "${tmp_dirs[@]}"; do rm -rf "$d"; done
}
trap cleanup EXIT

# make_work_dir NAME — sets work_dir to a new temp dir that is removed on exit.
# Under ~/.cache, not /tmp: /tmp is often tmpfs (RAM) on a different filesystem,
# which rules out copy-on-write clones of the repo.
make_work_dir() {
	local root="${XDG_CACHE_HOME:-$HOME/.cache}/go-toolsmith"
	work_dir=""
	if ! { mkdir -p "$root" 2>/dev/null && work_dir=$(mktemp -d -p "$root" "$1.XXXXXX" 2>/dev/null); }; then
		work_dir=$(mktemp -d -t "go-verify-$1.XXXXXX") || work_dir=""
	fi
	[[ -n "$work_dir" ]] || return 1
	tmp_dirs+=("$work_dir")
}

# clone_module DEST LOG — copy everything in the module except .git into DEST, as a
# copy-on-write clone where the filesystem supports it (btrfs, xfs). Writes in the
# clone never reach the real tree.
clone_module() {
	find "$mod_root" -mindepth 1 -maxdepth 1 ! -name .git \
		-exec cp -a --reflink=auto -t "$1" {} + 2>>"$2"
}

# to_pattern DIR — DIR as a package pattern relative to the current directory.
to_pattern() {
	local r
	r=$(realpath --relative-to="$PWD" "$1")
	case "$r" in
	. | ..*) echo "$r" ;;
	*) echo "./$r" ;;
	esac
}

# --- reporting ---------------------------------------------------------------

report=()   # "[LEVEL] Step N: label — detail"
findings=() # "label|file" — excerpt sources for non-PASS steps
tokens=()   # VERIFY:* tokens in emission order
worst=0     # 0 PASS, 1 WARN, 2 ACTION, 3 FAIL
first_fail=""

# record LEVEL LABEL DETAIL [TOKEN] [FINDINGS_FILE]
record() {
	local level=$1 label=$2 detail=$3 token=${4:-} file=${5:-} rank=0
	case "$level" in
	PASS | INFO) rank=0 ;;
	WARN | SKIP) rank=1 ;;
	ACTION) rank=2 ;;
	FAIL) rank=3 ;;
	esac
	((rank > worst)) && worst=$rank
	if [[ -n "$token" ]]; then
		tokens+=("VERIFY:$token")
		[[ "$level" == FAIL && -z "$first_fail" ]] && first_fail="VERIFY:$token"
	fi
	report+=("[$level] $label${detail:+ — $detail}")
	[[ -n "$file" && -s "$file" ]] && findings+=("$label|$file")
	return 0
}

finish() {
	local goversion
	goversion=$(go env GOVERSION 2>/dev/null)
	echo "[VERIFY] go-toolsmith pipeline (${goversion:-go?}, go directive ${godirective:-none})"
	local line
	for line in "${report[@]}"; do echo "  $line"; done
	case $worst in
	0) echo "  [STATUS] VERIFY:PASS" ;;
	1) echo "  [STATUS] VERIFY:WARN — proceed with noted findings" ;;
	2) echo "  [STATUS] VERIFY:ACTION — return to IMPLEMENTATION: ${tokens[*]}" ;;
	3) echo "  [STATUS] ${first_fail:-VERIFY:FAIL} — blocked: ${tokens[*]}" ;;
	esac
	if ((${#findings[@]} > 0)); then
		echo
		echo "Findings (first 20 lines each):"
		local entry
		for entry in "${findings[@]}"; do
			echo "-- ${entry%%|*} (${entry#*|})"
			head -n 20 "${entry#*|}" | sed 's/^/  /'
		done
	fi
	echo
	echo "Logs: $log_dir"
	exit "$worst"
}

# classify_lint_json JSON BLOCK_OUT WARN_OUT
# Splits golangci-lint JSON issues by linter: errcheck, govet and staticcheck SA* block;
# everything else warns. Returns non-zero (reason on stderr) if it cannot parse.
classify_lint_json() {
	if ! command -v python3 >/dev/null 2>&1; then
		echo "python3 not found — install: $HINT_PY" >&2
		return 1
	fi
	python3 -I - "$1" "$2" "$3" <<'PY'
import json, re, sys

src, block_out, warn_out = sys.argv[1:4]
try:
    with open(src) as fh:
        issues = json.load(fh).get("Issues") or []
except (OSError, ValueError) as err:
    print(f"lint JSON unreadable: {err}", file=sys.stderr)
    sys.exit(1)

block, warn = [], []
for issue in issues:
    linter = issue.get("FromLinter", "")
    text = issue.get("Text", "").strip()
    pos = issue.get("Pos", {})
    line = f'{pos.get("Filename", "?")}:{pos.get("Line", 0)}:{pos.get("Column", 0)}: {text} ({linter})'
    blocking = linter in ("errcheck", "govet") or (
        linter == "staticcheck" and re.match(r"SA\d+:", text) is not None
    )
    (block if blocking else warn).append(line)

for path, lines in ((block_out, block), (warn_out, warn)):
    with open(path, "w") as fh:
        fh.write("".join(l + "\n" for l in lines))
PY
}

# classify_vuln_json JSON DEP_OUT STDLIB_OUT
# Keeps only vulnerabilities whose vulnerable function is actually called, split into
# third-party modules and the Go standard library. Non-zero (reason on stderr) on failure.
classify_vuln_json() {
	if ! command -v python3 >/dev/null 2>&1; then
		echo "python3 not found — install: $HINT_PY" >&2
		return 1
	fi
	python3 -I - "$1" "$2" "$3" <<'PY'
import json, sys

src, dep_out, std_out = sys.argv[1:4]
try:
    with open(src) as fh:
        text = fh.read()
    decoder, pos, objs = json.JSONDecoder(), 0, []
    while pos < len(text):
        while pos < len(text) and text[pos].isspace():
            pos += 1
        if pos >= len(text):
            break
        obj, pos = decoder.raw_decode(text, pos)
        objs.append(obj)
except (OSError, ValueError) as err:
    print(f"govulncheck JSON unreadable: {err}", file=sys.stderr)
    sys.exit(1)

summaries = {o["osv"]["id"]: o["osv"].get("summary", "") for o in objs if "osv" in o}

def frame(f):
    pkg = f.get("package", "").rsplit("/", 1)[-1]
    recv = f.get("receiver", "")
    name = f"{pkg}.{recv + '.' if recv else ''}{f.get('function', '')}"
    p = f.get("position") or {}
    return f'{p.get("filename", "?")}:{p.get("line", 0)} {name}' if p else name

seen, dep, std = set(), [], []
for o in objs:
    fnd = o.get("finding")
    if not fnd or not fnd.get("trace") or not fnd["trace"][0].get("function"):
        continue  # imported or required only — not called
    vid = fnd["osv"]
    if vid in seen:
        continue
    seen.add(vid)
    vuln = fnd["trace"][0]
    mod, ver = vuln.get("module", "?"), vuln.get("version", "?")
    fixed = fnd.get("fixed_version") or "no fix released"
    path = " → ".join(frame(f) for f in reversed(fnd["trace"]))
    entry = f"{vid} {mod}@{ver} → fixed in {fixed} — {summaries.get(vid, '')}\n    {path}"
    (std if mod == "stdlib" else dep).append(entry)

for out, entries in ((dep_out, dep), (std_out, std)):
    with open(out, "w") as fh:
        fh.write("".join(e + "\n" for e in entries))
PY
}

# --- Step 0: pre-flight --------------------------------------------------------

godirective=""
gomod=$(go env GOMOD 2>"$log_dir/0-gomod.log")
if [[ -z "$gomod" || "$gomod" == /dev/null ]]; then
	echo "go env GOMOD: '${gomod}' — run from inside a module" >>"$log_dir/0-gomod.log"
	record FAIL "Step 0: module" "not inside a Go module" NO_MODULE "$log_dir/0-gomod.log"
	finish
fi
mod_root=$(dirname "$gomod")
godirective=$(go list -m -f '{{.GoVersion}}' 2>/dev/null | head -1)

go mod tidy -diff >"$log_dir/0-tidy.log" 2>&1
rc=$?
if ((rc == 0)); then
	record PASS "Step 0: mod tidy" ""
elif grep -qE '^(diff |--- )' "$log_dir/0-tidy.log"; then
	record ACTION "Step 0: mod tidy" "go.mod/go.sum drift — run go mod tidy" MOD_DRIFT "$log_dir/0-tidy.log"
else
	# go mod tidy ignores go.work by design: it tries to download sibling workspace
	# modules and fails when they are unpublished. That is not a defect of this module.
	gowork=$(go env GOWORK 2>/dev/null)
	ws_hit=""
	if [[ -n "$gowork" && "$gowork" != off ]]; then
		while IFS= read -r ws_mod; do
			[[ -n "$ws_mod" ]] && grep -qF "$ws_mod" "$log_dir/0-tidy.log" && { ws_hit=$ws_mod; break; }
		done < <(go list -m -f '{{.Path}}' 2>/dev/null)
	fi
	if [[ -n "$ws_hit" ]]; then
		record INFO "Step 0: mod tidy" "skipped — tidy ignores go.work and cannot resolve workspace module $ws_hit" "" "$log_dir/0-tidy.log"
	else
		record WARN "Step 0: mod tidy" "tidy check failed to run (exit $rc)" TIDY_ERROR "$log_dir/0-tidy.log"
	fi
fi

# --- Scope: --changed ---------------------------------------------------------------

if ((changed_mode)); then
	scope_files="$log_dir/0-scope-files.txt"
	scope_pkgs="$log_dir/0-scope-packages.txt"
	if ! command -v git >/dev/null 2>&1; then
		record INFO "Scope" "--changed needs git — install: $HINT_GIT; verifying ./..."
	elif ! git -C "$mod_root" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
		record INFO "Scope" "--changed needs a git repo — verifying ./..."
	elif ! git -C "$mod_root" rev-parse --verify --quiet "$changed_ref^{commit}" >/dev/null; then
		echo "verify.sh: --changed: unknown git ref: $changed_ref" >&2
		exit 64
	else
		{
			git -C "$mod_root" diff --name-only --relative "$changed_ref" --
			git -C "$mod_root" ls-files -o --exclude-standard
		} | sort -u >"$scope_files"
		if grep -qxE 'go\.(mod|sum|work|work\.sum)' "$scope_files"; then
			pkg_args=("$(to_pattern "$mod_root")/...")
			record INFO "Scope" "go.mod/go.sum changed vs $changed_ref — verifying the whole module" "" "$scope_files"
		else
			# Every package: dir, import path, ok|broken, deps + direct test imports.
			# No empty fields: read with IFS=tab merges consecutive tabs.
			(cd "$mod_root" && go list -e -f \
				'{{.Dir}}{{"\t"}}{{.ImportPath}}{{"\t"}}{{if .DepsErrors}}broken{{else}}ok{{end}}{{"\t"}}{{join .Deps " "}} {{join .TestImports " "}} {{join .XTestImports " "}}' \
				./...) >"$log_dir/0-scope-list.txt" 2>>"$log_dir/0-scope-list.err"
			declare -A pkg_of_dir=() changed_ip=() selected=()
			while IFS=$'\t' read -r dir ip _ _; do pkg_of_dir["$dir"]=$ip; done <"$log_dir/0-scope-list.txt"
			# Each changed file (incl. testdata, embedded assets) belongs to the nearest
			# enclosing package directory.
			while IFS= read -r f; do
				d=$(dirname "$mod_root/$f")
				while [[ "$d" == "$mod_root"* ]]; do
					if [[ -n "${pkg_of_dir[$d]:-}" ]]; then
						changed_ip["${pkg_of_dir[$d]}"]=1
						selected["$d"]=changed
						break
					fi
					d=$(dirname "$d")
				done
			done <"$scope_files"
			# Dependents: anything importing a changed package, or with broken deps
			# (e.g. a changed package was deleted).
			while IFS=$'\t' read -r dir ip broken deps; do
				[[ -n "${selected[$dir]:-}" ]] && continue
				if [[ "$broken" == broken ]]; then selected["$dir"]=dependent; continue; fi
				for dep in $deps; do
					if [[ -n "${changed_ip[$dep]:-}" ]]; then selected["$dir"]=dependent; break; fi
				done
			done <"$log_dir/0-scope-list.txt"
			if ((${#selected[@]} == 0)); then
				record INFO "Scope" "no package affected by changes vs $changed_ref — verifying ./..." "" "$scope_files"
			else
				pkg_args=()
				n_changed=0
				n_dep=0
				: >"$scope_pkgs"
				while IFS= read -r d; do
					pkg_args+=("$(to_pattern "$d")")
					echo "${selected[$d]}: ${pkg_of_dir[$d]}" >>"$scope_pkgs"
					if [[ "${selected[$d]}" == changed ]]; then ((n_changed++)); else ((n_dep++)); fi
				done < <(printf '%s\n' "${!selected[@]}" | sort)
				record INFO "Scope" "$n_changed changed + $n_dep dependent package(s) vs $changed_ref" "" "$scope_pkgs"
			fi
		fi
	fi
fi

# --- Step 1: build ---------------------------------------------------------------

if go build "${pkg_args[@]}" >"$log_dir/1-build.log" 2>&1; then
	record PASS "Step 1: build" ""
else
	record FAIL "Step 1: build" "fix all errors before anything else" BUILD_FAIL "$log_dir/1-build.log"
	finish
fi

# --- Step 1b: go:generate freshness (runs in a temp copy) -----------------------

# gen_run MODE DIR — copy the module into DIR, run go generate there, compare every file
# in the copy against the working tree. MODE "subset": only files git sees (fast, skips
# ignored bulk). MODE "full": everything except .git, as a copy-on-write clone where the
# filesystem supports it (btrfs, xfs) — writes in the clone never reach the real tree.
# Sets gen_status: ok | stale | fail | copyfail. Output: $log_dir/1b-generate-MODE.{log,diff}
gen_run() {
	local mode=$1 dir=$2
	local log="$log_dir/1b-generate-$mode.log" out="$log_dir/1b-generate-$mode.diff"
	mkdir -p "$dir"
	: >"$log"
	local copy_ok=0
	if [[ "$mode" == subset ]]; then
		git -C "$mod_root" ls-files -co --exclude-standard -z |
			tar -C "$mod_root" --null -T - --ignore-failed-read -cf - 2>>"$log" |
			tar -C "$dir" -xf - 2>>"$log" && copy_ok=1
	else
		clone_module "$dir" "$log" && copy_ok=1
	fi
	if ((copy_ok == 0)); then
		gen_status=copyfail
		return
	fi
	if ! (cd "$dir/$gen_rel" && go generate "${gen_args[@]}") >>"$log" 2>&1; then
		gen_status=fail
		return
	fi
	(cd "$dir" && find . -type f -print0) |
		while IFS= read -r -d '' f; do
			if [[ ! -e "$mod_root/$f" ]]; then
				echo "new:   ${f#./}"
			elif ! cmp -s "$dir/$f" "$mod_root/$f"; then
				echo "stale: ${f#./}"
			fi
		done | sort >"$out"
	if [[ -s "$out" ]]; then gen_status=stale; else gen_status=ok; fi
}

if ((run_generate == 0)); then
	record SKIP "Step 1b: generate" "disabled by --no-generate"
elif ! grep -rlq --include='*.go' --exclude-dir=.git --exclude-dir=vendor '^//go:generate' "$mod_root"; then
	record PASS "Step 1b: generate" "no go:generate directives"
else
	make_work_dir gen
	gen_tmp=$work_dir
	# --changed narrows packages, but generated code in an unchanged package can depend
	# on a changed one (mocks of an edited interface) — generate stays module-wide.
	if ((changed_mode)); then
		gen_rel="."
		gen_args=(./...)
	else
		gen_rel=$(realpath --relative-to="$mod_root" "$PWD")
		gen_args=("${pkg_args[@]}")
	fi

	# Git repos: fast subset pass first; any non-ok result is re-checked with a full copy,
	# because the generator may need (or optionally read) gitignored inputs.
	gen_note=""
	if git -C "$mod_root" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
		gen_run subset "$gen_tmp/subset"
		gen_mode=subset
		if [[ "$gen_status" != ok ]]; then
			subset_status=$gen_status
			gen_run full "$gen_tmp/full"
			gen_mode=full
			case "$subset_status:$gen_status" in
			fail:ok | copyfail:ok) gen_note=" (full copy: generator needed ignored files)" ;;
			stale:ok) gen_note=" (full copy: subset diff came from missing ignored inputs)" ;;
			*:stale) gen_note=" (confirmed with full copy)" ;;
			esac
		fi
	else
		gen_run full "$gen_tmp/full"
		gen_mode=full
	fi

	gen_log="$log_dir/1b-generate-$gen_mode.log"
	gen_diff="$log_dir/1b-generate-$gen_mode.diff"
	case "$gen_status" in
	ok)
		record PASS "Step 1b: generate" "generated files up to date$gen_note"
		;;
	stale)
		n=$(wc -l <"$gen_diff")
		record ACTION "Step 1b: generate" "$n generated file(s) stale — run go generate$gen_note" GEN_STALE "$gen_diff"
		;;
	fail)
		record WARN "Step 1b: generate" "go generate failed — freshness unknown" GEN_FAIL "$gen_log"
		;;
	copyfail)
		record WARN "Step 1b: generate" "could not copy module to temp dir" GEN_FAIL "$gen_log"
		;;
	esac
fi

# --- Step 2: go vet ----------------------------------------------------------------

if go vet "${pkg_args[@]}" >"$log_dir/2-vet.log" 2>&1; then
	record PASS "Step 2: vet" ""
else
	n=$(grep -cE '\.go:[0-9]+' "$log_dir/2-vet.log")
	record FAIL "Step 2: vet" "$n finding(s) — every one is a real bug" VET_FAIL "$log_dir/2-vet.log"
	finish
fi

# --- Step 3: go fix (modernizers) -----------------------------------------------

if go fix -diff "${pkg_args[@]}" >"$log_dir/3-fix.log" 2>&1; then
	record PASS "Step 3: fix" ""
else
	detail="modernizations pending — run go fix"
	grep -q 'fixes skipped' "$log_dir/3-fix.log" && detail="$detail (overlapping fixes: re-run until clean)"
	record ACTION "Step 3: fix" "$detail" FIX_REQUIRED "$log_dir/3-fix.log"
fi

# --- Step 4: static analysis ----------------------------------------------------------

# Repos with module plugins (.custom-gcl.yml) need the custom binary built by
# `golangci-lint custom`; plain golangci-lint fails with "plugin not found".
lint_bin=""
lint_label="Step 4a: golangci-lint"
lint_recorded=0
gcl_cfg=""
for c in .custom-gcl.yml .custom-gcl.yaml; do
	[[ -f "$mod_root/$c" ]] && { gcl_cfg="$mod_root/$c"; break; }
done
if [[ -n "$gcl_cfg" ]]; then
	gcl_name=$(sed -n "s/^name:[[:space:]]*[\"']\{0,1\}\([^\"' #]*\).*/\1/p" "$gcl_cfg" | head -1)
	gcl_dest=$(sed -n "s/^destination:[[:space:]]*[\"']\{0,1\}\([^\"' #]*\).*/\1/p" "$gcl_cfg" | head -1)
	gcl_dest=${gcl_dest:-.}
	gcl_dest=${gcl_dest%/}
	[[ "$gcl_dest" == "." ]] && gcl_dest="$mod_root"
	[[ "$gcl_dest" == /* ]] || gcl_dest="$mod_root/${gcl_dest#./}"
	gcl_bin="$gcl_dest/${gcl_name:-custom-gcl}"
	if [[ -x "$gcl_bin" ]]; then
		lint_bin="$gcl_bin"
		lint_label="Step 4a: golangci-lint ($(basename "$gcl_bin"))"
		stale_why=""
		[[ "$gcl_cfg" -nt "$gcl_bin" ]] && stale_why="$(basename "$gcl_cfg") changed"
		# Local plugins (path: entries) — any .go/go.mod/go.sum newer than the binary.
		while IFS= read -r plug_path; do
			[[ -z "$plug_path" ]] && continue
			[[ "$plug_path" == /* ]] || plug_path="$(dirname "$gcl_cfg")/$plug_path"
			if [[ ! -d "$plug_path" ]]; then
				stale_why="${stale_why:+$stale_why; }plugin path $plug_path not found"
				continue
			fi
			newer=$(find "$plug_path" -name .git -prune -o \( -name '*.go' -o -name go.mod -o -name go.sum \) \
				-newer "$gcl_bin" -print -quit 2>/dev/null)
			[[ -n "$newer" ]] && stale_why="${stale_why:+$stale_why; }plugin source changed: ${newer#"$plug_path"/}"
		done < <(sed -n "s/^[[:space:]-]*path:[[:space:]]*[\"']\{0,1\}\([^\"' #]*\).*/\1/p" "$gcl_cfg")
		if [[ -n "$stale_why" ]]; then
			record WARN "$lint_label" "binary stale ($stale_why) — rebuild with golangci-lint custom" LINT_PLUGIN_STALE
		fi
	else
		gcl_hint="run golangci-lint custom"
		command -v golangci-lint >/dev/null 2>&1 || gcl_hint="install golangci-lint ($HINT_GOLANGCI), then run golangci-lint custom"
		record ACTION "Step 4a: golangci-lint" "plugin binary $gcl_bin missing — $gcl_hint" LINT_PLUGIN_MISSING
		lint_recorded=1
	fi
elif command -v golangci-lint >/dev/null 2>&1; then
	lint_bin=golangci-lint
fi

# Config: the project's own (found by golangci-lint's upward search) always wins.
# None found → skill baseline. v1 config → golangci-lint v2 refuses to run it.
lint_cfg_args=()
if [[ -n "$lint_bin" ]]; then
	"$lint_bin" config path >"$log_dir/4a-config.log" 2>&1 # prints the path on stderr
	rc=$?
	if ((rc == 0)); then
		cfg_path=$(grep -v '^level=' "$log_dir/4a-config.log" | grep -v '^$' | tail -n 1)
		lint_label="$lint_label [config: $(realpath --relative-to="$mod_root" "$cfg_path")]"
	elif ((rc == 6)); then
		default_cfg="$(dirname "$(realpath "$0")")/golangci.default.yml"
		if [[ ! -f "$default_cfg" ]]; then
			echo "skill baseline config not found: $default_cfg" >>"$log_dir/4a-config.log"
			record FAIL "$lint_label" "no project config and skill baseline missing" LINT_ERROR "$log_dir/4a-config.log"
			finish
		fi
		lint_cfg_args=(--config "$default_cfg")
		lint_label="$lint_label [config: skill default]"
	elif grep -q 'unsupported version of the configuration' "$log_dir/4a-config.log"; then
		record ACTION "$lint_label" "v1 config — run golangci-lint migrate" LINT_CONFIG_V1 "$log_dir/4a-config.log"
		lint_bin=""
		lint_recorded=1
	else
		record FAIL "$lint_label" "config failed to load (exit $rc)" LINT_ERROR "$log_dir/4a-config.log"
		finish
	fi
fi

if [[ -n "$lint_bin" ]]; then
	# Uncapped, not de-duplicated: with uniq-by-line a style finding can hide a blocking
	# errcheck/govet/SA finding on the same line, and the caps make counts wrong.
	rm -f "$log_dir/4a-lint.json"
	"$lint_bin" run "${lint_cfg_args[@]}" --show-stats=false \
		--output.text.path=stdout --output.text.print-issued-lines=false \
		--output.json.path="$log_dir/4a-lint.json" \
		--uniq-by-line=false --max-issues-per-linter=0 --max-same-issues=0 \
		"${pkg_args[@]}" >"$log_dir/4a-lint.log" 2>&1
	rc=$?
	if ((rc == 0)); then
		record PASS "$lint_label" ""
	elif ((rc == 1)); then
		if ! classify_lint_json "$log_dir/4a-lint.json" "$log_dir/4a-lint.block" "$log_dir/4a-lint.warn" \
			2>"$log_dir/4a-lint.classify.log"; then
			# Fallback: match linter names in the text output. Fragile across versions.
			lint_label="$lint_label (text-parsed: $(head -n 1 "$log_dir/4a-lint.classify.log"))"
			grep -E '\((errcheck|govet)\)$|SA[0-9]+:.*\(staticcheck\)$' "$log_dir/4a-lint.log" >"$log_dir/4a-lint.block"
			grep -E '\.go:[0-9]+' "$log_dir/4a-lint.log" | grep -vxFf "$log_dir/4a-lint.block" >"$log_dir/4a-lint.warn"
		fi
		nb=$(wc -l <"$log_dir/4a-lint.block")
		nw=$(wc -l <"$log_dir/4a-lint.warn")
		if ((nb > 0)); then
			record FAIL "$lint_label" "$nb blocking, $nw style" STATIC_FAIL "$log_dir/4a-lint.block"
			finish
		fi
		record WARN "$lint_label" "$nw style finding(s)" LINT_WARN "$log_dir/4a-lint.warn"
	else
		record FAIL "$lint_label" "linter failed to run (exit $rc)" LINT_ERROR "$log_dir/4a-lint.log"
		finish
	fi
	if ! "$lint_bin" fmt "${lint_cfg_args[@]}" --diff "${pkg_args[@]}" >"$log_dir/4a-fmt.log" 2>&1; then
		record INFO "Step 4a: fmt" "formatting drift — batch at REFACTOR" "" "$log_dir/4a-fmt.log"
	fi
elif command -v staticcheck >/dev/null 2>&1; then
	staticcheck "${pkg_args[@]}" >"$log_dir/4b-staticcheck.log" 2>&1
	rc=$?
	if ((rc == 0)); then
		record PASS "Step 4b: staticcheck" ""
	else
		grep -E '\(SA[0-9]+\)$' "$log_dir/4b-staticcheck.log" >"$log_dir/4b-staticcheck.block"
		nb=$(wc -l <"$log_dir/4b-staticcheck.block")
		if ((nb > 0)); then
			record FAIL "Step 4b: staticcheck" "$nb SA finding(s)" STATIC_FAIL "$log_dir/4b-staticcheck.block"
			finish
		fi
		record WARN "Step 4b: staticcheck" "S/ST/QF findings" LINT_WARN "$log_dir/4b-staticcheck.log"
	fi
elif ((lint_recorded == 0)); then # missing plugin / v1 config already recorded ACTION
	record SKIP "Step 4: static analysis" "neither golangci-lint nor staticcheck installed — install: $HINT_GOLANGCI" LINT_MISSING
fi

if [[ -n "$vettool" ]]; then
	if go vet -vettool="$vettool" "${pkg_args[@]}" >"$log_dir/4c-custom.log" 2>&1; then
		record PASS "Step 4c: custom analyzer" "$(basename "$vettool")"
	else
		record FAIL "Step 4c: custom analyzer" "$(basename "$vettool") reported findings" CUSTOM_FAIL "$log_dir/4c-custom.log"
		finish
	fi
fi

# --- Step 4d: govulncheck -----------------------------------------------------------

if ! command -v govulncheck >/dev/null 2>&1; then
	record INFO "Step 4d: govulncheck" "not installed — install: $HINT_GOVULN"
else
	govulncheck -format json "${pkg_args[@]}" >"$log_dir/4d-vuln.json" 2>"$log_dir/4d-vuln.log"
	rc=$?
	if ((rc != 0)); then
		record WARN "Step 4d: govulncheck" "failed (exit $rc) — needs network access to vuln.go.dev" VULN_ERROR "$log_dir/4d-vuln.log"
	elif classify_vuln_json "$log_dir/4d-vuln.json" "$log_dir/4d-vuln.dep" "$log_dir/4d-vuln.stdlib" \
		2>"$log_dir/4d-vuln.classify.log"; then
		nd=$(grep -c '^GO-' "$log_dir/4d-vuln.dep")
		ns=$(grep -c '^GO-' "$log_dir/4d-vuln.stdlib")
		if ((nd > 0)); then
			record ACTION "Step 4d: govulncheck" "$nd called vulnerabilit$( ((nd == 1)) && echo y || echo ies) in dependencies — upgrade to the fixed versions" VULN_DEP "$log_dir/4d-vuln.dep"
		fi
		if ((ns > 0)); then
			record WARN "Step 4d: govulncheck" "$ns called vulnerabilit$( ((ns == 1)) && echo y || echo ies) in the Go standard library — upgrade the Go toolchain" VULN_STDLIB "$log_dir/4d-vuln.stdlib"
		fi
		((nd == 0 && ns == 0)) && record PASS "Step 4d: govulncheck" "no called vulnerabilities"
	else
		# Fallback without python3: text mode exits 3 when called vulnerabilities exist.
		why=$(head -n 1 "$log_dir/4d-vuln.classify.log")
		govulncheck "${pkg_args[@]}" >"$log_dir/4d-vuln.txt" 2>&1
		rc=$?
		if ((rc == 0)); then
			record PASS "Step 4d: govulncheck (text-parsed: $why)" "no called vulnerabilities"
		elif ((rc == 3)); then
			record ACTION "Step 4d: govulncheck (text-parsed: $why)" "called vulnerabilities — stdlib/dependency split unavailable" VULN_DEP "$log_dir/4d-vuln.txt"
		else
			record WARN "Step 4d: govulncheck (text-parsed: $why)" "failed (exit $rc)" VULN_ERROR "$log_dir/4d-vuln.txt"
		fi
	fi
fi

# --- Step 5: tests ------------------------------------------------------------------

cc=$(CGO_ENABLED=1 go env CC 2>/dev/null)
if ! command -v "${cc%% *}" >/dev/null 2>&1; then
	echo "C compiler '${cc}' not found; go test -race needs CGO_ENABLED=1 and a C toolchain" >"$log_dir/5-test.log"
	record FAIL "Step 5: tests" "-race unavailable: no C compiler — install: $HINT_CC" RACE_UNAVAILABLE "$log_dir/5-test.log"
	finish
fi

shuffle_args=()
[[ "$shuffle" != off ]] && shuffle_args=(-shuffle="$shuffle")
CGO_ENABLED=1 go test -race -count=1 -timeout="$test_timeout" "${shuffle_args[@]}" -v \
	"${pkg_args[@]}" >"$log_dir/5-test.log" 2>&1
rc=$?
shuffle_note=""
[[ "$shuffle" != off ]] && shuffle_note=", shuffle: $shuffle"
passed=$(grep -cE '^\s*--- PASS' "$log_dir/5-test.log")
failed=$(grep -cE '^\s*--- FAIL' "$log_dir/5-test.log")
if grep -q 'WARNING: DATA RACE' "$log_dir/5-test.log"; then
	# first race report in full: the two conflicting accesses and goroutine origins
	sed -n '/WARNING: DATA RACE/,/^==================/p' "$log_dir/5-test.log" |
		grep -v '^==================' >"$log_dir/5-test.findings"
else
	grep -E -- '--- FAIL|^FAIL|panic:|_test\.go:[0-9]+:' "$log_dir/5-test.log" >"$log_dir/5-test.findings"
fi
if grep -q 'WARNING: DATA RACE' "$log_dir/5-test.log"; then
	record FAIL "Step 5: tests" "$passed passed, $failed failed, race: DETECTED" RACE_FAIL "$log_dir/5-test.findings"
elif grep -q 'panic: test timed out after' "$log_dir/5-test.log"; then
	grep -A 6 'panic: test timed out after' "$log_dir/5-test.log" >"$log_dir/5-test.findings"
	record FAIL "Step 5: tests" "test binary exceeded --timeout $test_timeout — raise it or find the hang" TEST_TIMEOUT "$log_dir/5-test.findings"
elif ((rc != 0)); then
	[[ -s "$log_dir/5-test.findings" ]] || tail -n 20 "$log_dir/5-test.log" >"$log_dir/5-test.findings"
	if [[ "$shuffle" != off ]]; then
		# go test prints "-test.shuffle SEED" at the start of each package's output.
		awk '/^-test\.shuffle [0-9]+/ { seed = $2 }
			$1 == "FAIL" && NF >= 2 && seed != "" {
				printf "reproduce: go test -race -count=1 -shuffle=%s %s   (or: verify.sh --shuffle %s)\n", seed, $2, seed
			}' "$log_dir/5-test.log" >"$log_dir/5-test.repro"
		if [[ -s "$log_dir/5-test.repro" ]]; then
			cat "$log_dir/5-test.repro" "$log_dir/5-test.findings" >"$log_dir/5-test.findings.tmp" &&
				mv "$log_dir/5-test.findings.tmp" "$log_dir/5-test.findings"
		fi
	fi
	record FAIL "Step 5: tests" "$passed passed, $failed failed$shuffle_note" TEST_FAIL "$log_dir/5-test.findings"
else
	record PASS "Step 5: tests" "$passed passed, 0 failed, race: clean$shuffle_note"
fi

# --- Step 6: fuzz (opt-in) -------------------------------------------------------------

if [[ -n "$fuzz_time" ]]; then
	if ((worst >= 3)); then
		record INFO "Step 6: fuzz" "skipped — earlier blocking failure"
	else
		go test -list '^Fuzz' "${pkg_args[@]}" >"$log_dir/6-fuzz-list.log" 2>&1
		rc=$?
		# Output: target names, then "ok  <pkg> ..." closing each package.
		awk '/^Fuzz[A-Za-z0-9_]*$/ { t[n++] = $1 }
			$1 == "ok" { for (i = 0; i < n; i++) print $2, t[i]; n = 0 }' \
			"$log_dir/6-fuzz-list.log" >"$log_dir/6-fuzz-targets.txt"
		n_targets=$(wc -l <"$log_dir/6-fuzz-targets.txt")
		if ((rc != 0)); then
			record WARN "Step 6: fuzz" "could not list Fuzz targets (exit $rc)" FUZZ_ERROR "$log_dir/6-fuzz-list.log"
		elif ((n_targets == 0)); then
			record PASS "Step 6: fuzz" "no Fuzz targets"
		elif ! make_work_dir fuzz || ! clone_module "$work_dir" "$log_dir/6-fuzz.log"; then
			record WARN "Step 6: fuzz" "could not copy module to temp dir" FUZZ_ERROR "$log_dir/6-fuzz.log"
		else
			fuzz_dir=$work_dir
			fuzz_failed=()
			while read -r fpkg ftarget; do
				echo "=== $fpkg $ftarget" >>"$log_dir/6-fuzz.log"
				if ! (cd "$fuzz_dir" && go test -run='^$' -fuzz="^${ftarget}\$" -fuzztime="$fuzz_time" "$fpkg") \
					>>"$log_dir/6-fuzz.log" 2>&1; then
					fuzz_failed+=("$fpkg $ftarget")
				fi
			done <"$log_dir/6-fuzz-targets.txt"
			if ((${#fuzz_failed[@]} == 0)); then
				record PASS "Step 6: fuzz" "$n_targets target(s), $fuzz_time each"
			else
				# Failing inputs were written into the copy's testdata/fuzz — save them.
				mkdir -p "$log_dir/fuzz-inputs"
				: >"$log_dir/6-fuzz.findings"
				while IFS= read -r -d '' f; do
					relf=${f#"$fuzz_dir"/}
					[[ -e "$mod_root/$relf" ]] && continue
					mkdir -p "$log_dir/fuzz-inputs/$(dirname "$relf")"
					cp "$f" "$log_dir/fuzz-inputs/$relf"
					echo "new failing input: $log_dir/fuzz-inputs/$relf" >>"$log_dir/6-fuzz.findings"
					echo "  keep as regression case: copy to $mod_root/$relf" >>"$log_dir/6-fuzz.findings"
				done < <(find "$fuzz_dir" -path '*/testdata/fuzz/*' -type f -print0)
				# Stack traces point into the temp clone — map them back to the real tree.
				grep -E -- '--- FAIL|Failing input written|To re-run|panic:|_test\.go:[0-9]+' \
					"$log_dir/6-fuzz.log" | sed "s#$fuzz_dir#$mod_root#g" >>"$log_dir/6-fuzz.findings"
				record FAIL "Step 6: fuzz" "${#fuzz_failed[@]} of $n_targets target(s) failed: ${fuzz_failed[*]}" FUZZ_FAIL "$log_dir/6-fuzz.findings"
			fi
		fi
	fi
fi

finish
