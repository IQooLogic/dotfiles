#!/usr/bin/env bash
# Verify a `slice` install: files present, hooks registered, gate behaving.
# Touches nothing outside a temporary directory. Run from anywhere.
set -uo pipefail

HOOK="${SLICE_HOOK:-}"
FAIL=0

pass() { printf '  \033[32mok\033[0m   %s\n' "$1"; }
fail() { printf '  \033[31mFAIL\033[0m %s\n' "$1"; FAIL=$((FAIL + 1)); }
note() { printf '  \033[33m--\033[0m   %s\n' "$1"; }

# Every fixture this script writes lives in here and nowhere else. Created before
# the first check, so section 1's early exit still cleans up and section 4 has
# somewhere to put the settings files it scans.
TMP="$(mktemp -d)" || exit 1
trap 'rm -rf "$TMP"' EXIT

echo "1. locating the hook script"
# This script lives at <root>/skills/slice/, so <root>/hooks/ holds the copy it
# belongs to. Check that first, so a repo install is not verified against a
# personal one that happens to also exist.
SELF_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." 2>/dev/null && pwd)"
if [ -z "$HOOK" ]; then
    for candidate in \
        "${SELF_ROOT:-/nonexistent}/hooks/slice-gate.py" \
        "${CLAUDE_PROJECT_DIR:-/nonexistent}/.claude/hooks/slice-gate.py" \
        "$HOME/.claude/hooks/slice-gate.py"; do
        [ -f "$candidate" ] && HOOK="$candidate" && break
    done
fi
if [ -z "$HOOK" ] || [ ! -f "$HOOK" ]; then
    fail "slice-gate.py not found. Set SLICE_HOOK=/path/to/slice-gate.py and rerun."
    exit 1
fi
pass "hook at $HOOK"
[ -x "$HOOK" ] && pass "hook is executable" || fail "hook is not executable: chmod +x $HOOK"

echo "2. checking prerequisites"
command -v python3 >/dev/null && pass "python3 present ($(python3 --version 2>&1))" || fail "python3 not on PATH"
python3 -c "import ast,sys; ast.parse(open(sys.argv[1]).read())" "$HOOK" 2>/dev/null \
    && pass "hook parses as valid python" || fail "hook has a syntax error"

echo "3. checking the skill files"
SKILL_DIR="$(cd "$(dirname "$HOOK")/../skills/slice" 2>/dev/null && pwd)" || SKILL_DIR=""
[ -z "$SKILL_DIR" ] && [ -d "$HOME/.claude/skills/slice" ] && SKILL_DIR="$HOME/.claude/skills/slice"
if [ -n "$SKILL_DIR" ]; then
    pass "skill at $SKILL_DIR"
    for f in SKILL.md SLICING.md GATE.md REPORTS.md \
             assets/plan-report.html assets/close-report.html; do
        [ -f "$SKILL_DIR/$f" ] && pass "$f present" || fail "$f missing"
    done
    grep -q 'disable-model-invocation: true' "$SKILL_DIR/SKILL.md" 2>/dev/null \
        && pass "SKILL.md is user-invoked" || note "SKILL.md lacks disable-model-invocation"
else
    fail "skill directory not found next to the hook or in ~/.claude/skills/slice"
fi

# Reading settings.json needs python, but the FAIL counter lives in the shell, so
# the scan prints one `ok|…` / `fail|…` line per event and exits non-zero when
# anything is missing — install.sh:187 wires its heredoc up the same way. The
# earlier version printed its own colours and called nothing, which is why an
# install with no hooks registered at all still reported "all checks passed": the
# one thing that makes the skill work was the one thing that could not fail.
settings_scan() { # settings path -> verdict lines; non-zero if any event is missing
    python3 - "$1" <<'PY'
import json
import sys

path = sys.argv[1]
problems = []


def verdict(ok, message):
    print(f"{'ok' if ok else 'fail'}|{message}")
    if not ok:
        problems.append(message)


try:
    with open(path, encoding="utf-8") as handle:
        cfg = json.load(handle)
except (OSError, ValueError, UnicodeDecodeError) as err:
    verdict(False, f"{path} is unreadable, so no hook in it is registered: {err}")
    sys.exit(1)

hooks = cfg.get("hooks")
if not isinstance(hooks, dict):
    verdict(False, f'"hooks" in {path} is missing or not an object')
    sys.exit(1)

for event in ("PreToolUse", "SessionStart"):
    entries = hooks.get(event)
    found = False
    # Every element here is whatever the user typed. install.sh:152-155 guards the
    # same shapes before refusing to touch the file; verification has to survive
    # them too, or the one settings.json install.sh will not edit is also the one
    # this script skips without a verdict.
    for entry in entries if isinstance(entries, list) else []:
        if not isinstance(entry, dict):
            continue
        inner = entry.get("hooks")
        for hook in inner if isinstance(inner, list) else []:
            if not isinstance(hook, dict):
                continue
            command = hook.get("command")
            if isinstance(command, str) and "slice-gate" in command:
                found = True
    verdict(found, f"{event} {'registered in' if found else 'NOT registered in'} {path}")

sys.exit(1 if problems else 0)
PY
}

check_settings() { # settings path -> one counted ok/FAIL line per verdict
    while IFS='|' read -r result message; do
        if [ "$result" = "ok" ]; then pass "$message"; else fail "$message"; fi
    done < <(settings_scan "$1")
}

echo "4. checking hook registration"
if ! command -v python3 >/dev/null; then
    fail "python3 not on PATH, so settings.json cannot be read"
else
    SETTINGS_SEEN=0
    for settings in "$HOME/.claude/settings.json" "${CLAUDE_PROJECT_DIR:-.}/.claude/settings.json"; do
        [ -f "$settings" ] || continue
        SETTINGS_SEEN=1
        check_settings "$settings"
    done
    [ "$SETTINGS_SEEN" -eq 1 ] \
        && pass "hook registration read from settings.json" \
        || fail "no settings.json found in ~/.claude or \$CLAUDE_PROJECT_DIR/.claude — the hooks are not registered anywhere"

    # The scan has to be able to fail, so prove it against fixtures. Called
    # directly rather than through check_settings, which would count these
    # deliberate failures against this run's own total.
    printf '{"hooks":{"PreToolUse":[],"SessionStart":[]}}' > "$TMP/settings-unregistered.json"
    SCAN_OUT="$(settings_scan "$TMP/settings-unregistered.json" 2>&1)"
    SCAN_STATUS=$?
    [ "$SCAN_STATUS" -ne 0 ] \
        && pass "an unregistered hook makes the scan exit non-zero" || fail "a settings.json with no slice hook still scanned clean"
    [ "$(printf '%s\n' "$SCAN_OUT" | grep -c '^fail|')" = "2" ] \
        && pass "an unregistered hook yields a counted failure per event" || fail "the scan did not report a failure verdict per missing event"

    printf '{"hooks":{"PreToolUse":["not-a-dict"],"SessionStart":[{"hooks":["not-a-dict"]}]}}' \
        > "$TMP/settings-malformed.json"
    SCAN_OUT="$(settings_scan "$TMP/settings-malformed.json" 2>&1)"
    SCAN_STATUS=$?
    [ "$(printf '%s\n' "$SCAN_OUT" | grep -c '^\(ok\|fail\)|')" = "2" ] && [ "$SCAN_STATUS" -ne 0 ] \
        && pass "a malformed hooks array gets a verdict, not a traceback" || fail "the scan crashed or skipped a malformed hooks array"

    printf '{"hooks":{"PreToolUse":[{"matcher":"Edit|Write","hooks":[{"type":"command","command":"python3 ~/.claude/hooks/slice-gate.py"}]}],"SessionStart":[{"hooks":[{"type":"command","command":"python3 ~/.claude/hooks/slice-gate.py"}]}]}}' \
        > "$TMP/settings-registered.json"
    settings_scan "$TMP/settings-registered.json" >/dev/null 2>&1 \
        && pass "a correctly registered settings.json scans clean" || fail "the scan failed a correctly registered settings.json"
fi

echo "5. exercising the gate in a throwaway repo"
mkdir -p "$TMP/repo/.claude" "$TMP/other" || exit 1
git -C "$TMP/repo" init -q . 2>/dev/null
git -C "$TMP/other" init -q . 2>/dev/null

probe_at() { # cwd, event, extra tool_input json -> DENY / ALLOW / NOTICE / SILENT
    printf '{"cwd":"%s","hook_event_name":"%s","tool_name":"Edit","tool_input":{%s}}' \
        "$1" "$2" "$3" | "$HOOK" 2>/dev/null | python3 -c '
import json, sys
raw = sys.stdin.read().strip()
if not raw:
    print("SILENT"); raise SystemExit
out = json.loads(raw)["hookSpecificOutput"]
print(out.get("permissionDecision", "").upper() or ("NOTICE" if out.get("additionalContext") else "?"))
'
}

probe() { # event, extra tool_input json -> the same, against $TMP/repo
    probe_at "$TMP/repo" "$1" "$2"
}

probe_stderr() { # event, extra tool_input json -> whatever the hook wrote to stderr
    printf '{"cwd":"%s","hook_event_name":"%s","tool_name":"Edit","tool_input":{%s}}' \
        "$TMP/repo" "$1" "$2" | "$HOOK" 2>&1 >/dev/null
}

# An approved plan, which every fixture below the plan-block ones needs: with
# plan_report unacknowledged the gate denies everything, so leaving it out would
# make each of these pass for the wrong reason.
ACK='"plan_report":{"path":"docs/plans/p.html","acknowledged":true},'
UNACK='"plan_report":{"path":"docs/plans/p.html","acknowledged":false},'

printf '{"task":"verify","paused":false,%s"slices":[{"id":1,"intent":"probe","status":"pending"}]}' "$UNACK" \
    > "$TMP/repo/.claude/slices.json"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/a.go\"")" = "DENY" ] \
    && pass "edits blocked while the slice plan is unacknowledged" || fail "gate did not block an unacknowledged plan"
[ "$(probe SessionStart "")" = "NOTICE" ] \
    && pass "SessionStart announces an unacknowledged plan" || fail "SessionStart said nothing about an unacknowledged plan"
# Step 1 renders the plan while its own block is armed, so the recorded path is
# exempt — and only the recorded path, never the directory around it.
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/docs/plans/p.html\"")" = "SILENT" ] \
    && pass "the recorded plan report stays writable" || fail "gate blocked the plan report it asked for"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/docs/plans/other.html\"")" = "DENY" ] \
    && pass "an unrecorded report path is not exempt" || fail "gate exempted a report path the ledger never named"

# A ledger with no plan_report at all counts as unacknowledged: skipping the
# report must not be the cheap way past the block.
printf '{"task":"verify","paused":false,"slices":[{"id":1,"intent":"probe","status":"pending"}]}' \
    > "$TMP/repo/.claude/slices.json"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/a.go\"")" = "DENY" ] \
    && pass "a missing plan_report blocks like an unacknowledged one" || fail "gate allowed edits with no plan_report at all"

printf '{"task":"verify","paused":false,%s"slices":[{"id":1,"intent":"probe","status":"awaiting-review"}]}' "$ACK" \
    > "$TMP/repo/.claude/slices.json"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/a.go\"")" = "DENY" ] \
    && pass "edits blocked while a slice awaits review" || fail "gate did not block an awaiting-review slice"
[ "$(probe SessionStart "")" = "NOTICE" ] \
    && pass "SessionStart announces the active ledger" || fail "SessionStart emitted no resume notice"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/other/a.go\"")" = "SILENT" ] \
    && pass "a gate in one repo leaves other repos alone" || fail "gate leaked across repos"
# Step 6 settles by writing the ledger and step 7 archives it; gating those would
# deadlock the loop.
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/.claude/slices.json\"")" = "SILENT" ] \
    && pass "the ledger stays writable while the gate is armed" || fail "gate blocked its own ledger"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/.claude/slices-archive/20260731_x.json\"")" = "SILENT" ] \
    && pass "the archive stays writable while the gate is armed" || fail "gate blocked its own archive"

# paused: true is the one escape hatch, and it has to clear both blocks — here
# the plan is unacknowledged *and* a slice awaits review.
printf '{"task":"verify","paused":true,%s"slices":[{"id":1,"intent":"probe","status":"awaiting-review"}]}' "$UNACK" \
    > "$TMP/repo/.claude/slices.json"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/a.go\"")" = "SILENT" ] \
    && pass "paused: true disarms both blocks" || fail "paused ledger still blocked edits"

printf '{"task":"verify","paused":false,%s"close_report":{"path":"docs/notes/r.html"},"slices":[{"id":1,"intent":"probe","status":"reviewed"}]}' "$ACK" \
    > "$TMP/repo/.claude/slices.json"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/a.go\"")" = "SILENT" ] \
    && pass "reviewed slices do not block" || fail "a reviewed slice blocked edits"
[ "$(probe SessionStart "")" = "SILENT" ] \
    && pass "a finished ledger announces nothing" || fail "SessionStart announced a finished task"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/docs/notes/r.html\"")" = "SILENT" ] \
    && pass "the recorded closing report stays writable" || fail "gate blocked the closing report"

# The window between step 6 settling a slice and step 2 claiming the next: no
# slice is active, so PreToolUse has nothing to deny and only the announcement
# tells a compacted session the loop is still running.
printf '{"task":"verify","paused":false,%s"slices":[{"id":1,"intent":"probe","status":"reviewed"},{"id":2,"intent":"next","status":"pending"}]}' "$ACK" \
    > "$TMP/repo/.claude/slices.json"
[ "$(probe SessionStart "")" = "NOTICE" ] \
    && pass "SessionStart announces a pending-only ledger" || fail "SessionStart missed a mid-task ledger with no active slice"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/a.go\"")" = "SILENT" ] \
    && pass "pending slices do not block" || fail "a pending slice blocked edits"

rm "$TMP/repo/.claude/slices.json"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/a.go\"")" = "SILENT" ] \
    && pass "inert with no ledger present" || fail "hook blocked with no ledger present"

printf '{ broken' > "$TMP/repo/.claude/slices.json"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/a.go\"")" = "SILENT" ] \
    && pass "a malformed ledger complains but does not block" || fail "malformed ledger blocked edits"

# A status the loop does not define is not the same as malformed JSON: the agent
# wrote this field itself at step 4, so a typo here disarms the supervision it was
# meant to arm. Unlike a broken ledger, it must not read as "nothing to block".
printf '{"task":"verify","paused":false,%s"slices":[{"id":1,"intent":"probe","status":"awaiting_review"}]}' "$ACK" \
    > "$TMP/repo/.claude/slices.json"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/a.go\"")" = "DENY" ] \
    && pass "a typo'd slice status denies instead of disarming the gate" || fail "a typo'd slice status silently disarmed the gate"
[ -n "$(probe_stderr PreToolUse "\"file_path\":\"$TMP/repo/a.go\"")" ] \
    && pass "a typo'd slice status complains on stderr" || fail "a typo'd slice status said nothing on stderr"
# The one write that must survive it, or the typo cannot be corrected.
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/.claude/slices.json\"")" = "SILENT" ] \
    && pass "the ledger stays writable so a bad status can be fixed" || fail "gate blocked the ledger holding the bad status"

printf '{"task":"verify","paused":false,%s"slices":[{"id":1,"intent":"probe"}]}' "$ACK" \
    > "$TMP/repo/.claude/slices.json"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/a.go\"")" = "DENY" ] \
    && pass "a slice with no status at all denies" || fail "a missing slice status silently disarmed the gate"

# Abandoning happens *from* `awaiting-review` — that is the state you abandon out
# of — so the closing report has to be writable with the gate still armed. That is
# what recording `close_report.path` before writing the file buys (REPORTS.md).
printf '{"task":"verify","paused":false,%s"close_report":{"path":"docs/notes/r-slice-report.html"},"slices":[{"id":1,"intent":"probe","status":"awaiting-review"}]}' "$ACK" \
    > "$TMP/repo/.claude/slices.json"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/docs/notes/r-slice-report.html\"")" = "SILENT" ] \
    && pass "the abandon path's recorded report stays writable while armed" || fail "gate blocked the report the abandon path has to write"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/a.go\"")" = "DENY" ] \
    && pass "recording the report does not otherwise disarm the gate" || fail "the abandon fixture disarmed the gate wholesale"
# The report's own directory is not exempt, only the recorded file — which is why
# the abandon path adds the docs/index.md row after archiving the ledger, not
# before. Also the guard that exempting a report never exempts docs/ wholesale.
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/docs/index.md\"")" = "DENY" ] \
    && pass "the index row is still gated while the report is not" || fail "gate exempted docs/index.md alongside the report"

# The exemption is by path, so it has to be bounded: an unrecognised path needs no
# status change to take effect, which leaves the ledger reading as correct while a
# source file has no protection.
printf '{"task":"verify","paused":false,"plan_report":{"path":"internal/auth/token.go","acknowledged":true},"slices":[{"id":1,"intent":"probe","status":"awaiting-review"}]}' \
    > "$TMP/repo/.claude/slices.json"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/internal/auth/token.go\"")" = "DENY" ] \
    && pass "a source file recorded as a report path is not exempt" || fail "gate exempted a .go file the ledger called a report"

printf '{"task":"verify","paused":false,%s"close_report":{"path":"reports/r.html"},"slices":[{"id":1,"intent":"probe","status":"awaiting-review"}]}' "$ACK" \
    > "$TMP/repo/.claude/slices.json"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/reports/r.html\"")" = "DENY" ] \
    && pass "a report recorded outside the sanctioned locations is not exempt" || fail "gate exempted a report path outside docs/ and .claude/slice-reports/"

printf '{"task":"verify","paused":false,%s"close_report":{"path":"docs/../internal/x.html"},"slices":[{"id":1,"intent":"probe","status":"awaiting-review"}]}' "$ACK" \
    > "$TMP/repo/.claude/slices.json"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/internal/x.html\"")" = "DENY" ] \
    && pass "a recorded path that climbs back out of docs/ is not exempt" || fail "gate exempted a report path escaping docs/ via .."

# Repos with no docs/ tree put both reports in .claude/slice-reports/ (REPORTS.md).
printf '{"task":"verify","paused":false,%s"close_report":{"path":".claude/slice-reports/r.html"},"slices":[{"id":1,"intent":"probe","status":"awaiting-review"}]}' "$ACK" \
    > "$TMP/repo/.claude/slices.json"
[ "$(probe PreToolUse "\"file_path\":\"$TMP/repo/.claude/slice-reports/r.html\"")" = "SILENT" ] \
    && pass "the slice-reports fallback location stays writable" || fail "gate blocked a report in .claude/slice-reports/"

echo "6. exercising the gate in a git worktree"
# In a worktree or submodule `.git` is a file, not a directory. A walk that stops
# only on a directory climbs past the project root, so an unrelated ledger in an
# ancestor directory gates a repo that has no ledger of its own.
if command -v git >/dev/null 2>&1; then
    mkdir -p "$TMP/ancestor/.claude" "$TMP/ancestor/main"
    printf '{"task":"someone else","paused":false,%s"slices":[{"id":1,"intent":"unrelated","status":"awaiting-review"}]}' "$ACK" \
        > "$TMP/ancestor/.claude/slices.json"
    git -C "$TMP/ancestor/main" init -q . 2>/dev/null
    git -C "$TMP/ancestor/main" -c user.email=verify@example.invalid -c user.name=verify \
        -c commit.gpgsign=false commit -q --allow-empty -m seed 2>/dev/null
    git -C "$TMP/ancestor/main" worktree add -q "$TMP/ancestor/wt" -b slice-verify-wt 2>/dev/null
    if [ -f "$TMP/ancestor/wt/.git" ]; then
        [ "$(probe_at "$TMP/ancestor/wt" PreToolUse "\"file_path\":\"$TMP/ancestor/wt/a.go\"")" = "SILENT" ] \
            && pass "a worktree is not gated by an unrelated ancestor ledger" || fail "the repo-root walk escaped a worktree, where .git is a file"
        [ "$(probe_at "$TMP/ancestor/main" PreToolUse "\"file_path\":\"$TMP/ancestor/main/a.go\"")" = "SILENT" ] \
            && pass "the ordinary-repo control is silent too" || fail "the repo-root walk escaped an ordinary repo"
    else
        note "git worktree add did not produce a .git file — skipped the worktree checks"
    fi
else
    note "git not on PATH — skipped the worktree checks"
fi

echo
if [ "$FAIL" -eq 0 ]; then
    printf '\033[32mall checks passed.\033[0m Restart Claude Code, then run: /slice <a small task>\n'
else
    printf '\033[31m%d check(s) failed.\033[0m See README.md, section "Setting it up".\n' "$FAIL"
fi
exit "$FAIL"
