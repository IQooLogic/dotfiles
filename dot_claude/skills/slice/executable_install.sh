#!/usr/bin/env bash
# Install `slice`: copy the skill and hook into place, register both hooks in
# settings.json without disturbing any that are already there.
#
#   ./install.sh --repo        gate this repo, for everyone who clones it
#   ./install.sh --personal    gate every repo you work in, just for you
#   ./install.sh --repo -n     say what it would change, write nothing
#
# Pairs with verify-install.sh, which proves the result. This script does not
# run it: hooks load at startup, so a verify before the restart fails
# confusingly. Exit code is the number of failures.
set -uo pipefail

SHAPE=""
DRY=0
FAIL=0

ok()   { printf '  \033[32mok\033[0m   %s\n' "$1"; }
bad()  { printf '  \033[31mFAIL\033[0m %s\n' "$1"; FAIL=$((FAIL + 1)); }
note() { printf '  \033[33m--\033[0m   %s\n' "$1"; }
die()  { printf '\033[31mslice install: %s\033[0m\n' "$1" >&2; exit 1; }

usage() {
    # The header comment is the help text, so the two cannot drift apart. Stops
    # at the first line that is not a comment rather than at a fixed offset.
    awk 'NR == 1 { next } /^#/ { sub(/^# ?/, ""); print; next } { exit }' "${BASH_SOURCE[0]}"
    exit "${1:-0}"
}

while [ $# -gt 0 ]; do
    case "$1" in
        --repo)         SHAPE="repo" ;;
        --personal)     SHAPE="personal" ;;
        -n|--dry-run)   DRY=1 ;;
        -h|--help)      usage 0 ;;
        *)              printf 'unknown argument: %s\n\n' "$1" >&2; usage 1 ;;
    esac
    shift
done

# The install shape decides where every file lands and what the hook command
# looks like, so it is asked for rather than guessed. README.md, "Setting it
# up", has the flowchart behind the choice.
[ -z "$SHAPE" ] && { printf 'pick an install shape.\n\n' >&2; usage 1; }

command -v python3 >/dev/null || die "python3 is not on PATH. The hook is a python script; nothing works without it."

# This script lives at <root>/skills/slice/, so <root>/hooks/ holds the copy of
# the hook it belongs to — the same resolution verify-install.sh uses.
SRC_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." 2>/dev/null && pwd)" \
    || die "cannot resolve my own location"
SRC_SKILL="$SRC_ROOT/skills/slice"
SRC_HOOK="$SRC_ROOT/hooks/slice-gate.py"
[ -f "$SRC_SKILL/SKILL.md" ] || die "$SRC_SKILL/SKILL.md is missing — this is not a complete copy of the skill"
[ -f "$SRC_HOOK" ] || die "$SRC_HOOK is missing. The hook must sit at <root>/hooks/slice-gate.py beside <root>/skills/slice/"

echo "1. resolving the destination"
if [ "$SHAPE" = "repo" ]; then
    TOP="$(git rev-parse --show-toplevel 2>/dev/null)" \
        || die "not inside a git repository. Run --repo from a repo root, or use --personal."
    [ "$TOP" = "$PWD" ] \
        || die "run this from the repo root ($TOP), not $PWD. A .claude/ in a subdirectory would leave the gate looking at the wrong ledger."
    DEST="$TOP/.claude"
    # $CLAUDE_PROJECT_DIR expands to the repo root on every machine, so the
    # committed settings.json works for whoever clones it.
    HOOK_CMD='$CLAUDE_PROJECT_DIR/.claude/hooks/slice-gate.py'
else
    DEST="$HOME/.claude"
    HOOK_CMD="$HOME/.claude/hooks/slice-gate.py"
fi
ok "$SHAPE install → $DEST"
[ "$DRY" -eq 1 ] && note "dry run: nothing below is written"

echo "2. copying the skill"
DEST_SKILL="$DEST/skills/slice"
if [ "$(cd "$SRC_SKILL" && pwd -P)" = "$(cd "$DEST_SKILL" 2>/dev/null && pwd -P || echo /nonexistent)" ]; then
    note "already in place at $DEST_SKILL — nothing to copy"
elif [ "$DRY" -eq 1 ]; then
    note "would copy $SRC_SKILL → $DEST_SKILL"
else
    # An upgrade replaces the directory rather than merging into it, so a file
    # dropped from a later version does not linger. Only ever a directory that
    # looks like this skill.
    if [ -d "$DEST_SKILL" ]; then
        [ -f "$DEST_SKILL/SKILL.md" ] \
            || die "$DEST_SKILL exists but holds no SKILL.md. Refusing to replace a directory I cannot identify — move it aside and rerun."
        rm -rf "$DEST_SKILL" || die "cannot remove the existing $DEST_SKILL"
        note "replaced the existing install at $DEST_SKILL"
    fi
    mkdir -p "$DEST/skills" || die "cannot create $DEST/skills"
    cp -R "$SRC_SKILL" "$DEST/skills/" || die "copying the skill failed"
    ok "skill at $DEST_SKILL"
fi

echo "3. copying the hook"
DEST_HOOK="$DEST/hooks/slice-gate.py"
if [ "$SRC_HOOK" = "$DEST_HOOK" ]; then
    [ -x "$DEST_HOOK" ] || { [ "$DRY" -eq 1 ] || chmod +x "$DEST_HOOK"; }
    note "already in place at $DEST_HOOK"
elif [ "$DRY" -eq 1 ]; then
    note "would copy $SRC_HOOK → $DEST_HOOK"
else
    mkdir -p "$DEST/hooks" || die "cannot create $DEST/hooks"
    cp "$SRC_HOOK" "$DEST_HOOK" || die "copying the hook failed"
    chmod +x "$DEST_HOOK" || die "cannot make $DEST_HOOK executable"
    ok "hook at $DEST_HOOK, executable"
fi

echo "4. registering the hooks"
# Both events run the same script; it branches on hook_event_name. Appending
# rather than assigning is the whole point of doing this in a script: `hooks` is
# keyed by event and each event holds an array, so replacing one silently
# disables whatever was already registered there.
python3 - "$DEST/settings.json" "$HOOK_CMD" "$DRY" <<'PY'
import json, os, sys

path, command, dry = sys.argv[1], sys.argv[2], sys.argv[3] == "1"
OK   = "  \033[32mok\033[0m   %s"
NOTE = "  \033[33m--\033[0m   %s"
FAIL = "  \033[31mFAIL\033[0m %s"
EVENTS = {"PreToolUse": "Edit|Write|NotebookEdit|MultiEdit", "SessionStart": None}

existed = os.path.exists(path)
if existed:
    try:
        with open(path) as fh:
            cfg = json.load(fh)
    except Exception as err:
        # Merging into a file we cannot parse would mean rewriting it from
        # scratch and losing every setting in it.
        print(FAIL % f"{path} is not valid JSON ({err}). Fix it, then rerun.")
        sys.exit(1)
    if not isinstance(cfg, dict):
        print(FAIL % f"{path} is valid JSON but not an object. Refusing to touch it.")
        sys.exit(1)
else:
    cfg = {}

hooks = cfg.setdefault("hooks", {})
if not isinstance(hooks, dict):
    print(FAIL % f'"hooks" in {path} is not an object. Refusing to touch it.')
    sys.exit(1)

added = []
for event, matcher in EVENTS.items():
    entries = hooks.setdefault(event, [])
    if not isinstance(entries, list):
        print(FAIL % f'"hooks.{event}" in {path} is not an array. Refusing to touch it.')
        sys.exit(1)
    # Idempotency: match on the script name, not the full command, so a
    # personal-path entry is still recognised when reinstalling into a repo.
    registered = any(
        "slice-gate.py" in (h.get("command") or "")
        for entry in entries if isinstance(entry, dict)
        for h in entry.get("hooks", []) if isinstance(h, dict)
    )
    if registered:
        print(NOTE % f"{event} already registered — left alone")
        continue
    entry = {"hooks": [{"type": "command", "command": command}]}
    if matcher:
        entry = {"matcher": matcher, **entry}
    entries.append(entry)
    added.append(event)

if not added:
    sys.exit(0)
if dry:
    print(NOTE % f"would register {' and '.join(added)} in {path}")
    sys.exit(0)

if existed:
    n = 1
    while os.path.exists(f"{path}.bak-{n}"):
        n += 1
    backup = f"{path}.bak-{n}"
    with open(path) as src, open(backup, "w") as dst:
        dst.write(src.read())
    print(NOTE % f"backed up the previous settings to {os.path.basename(backup)}")

os.makedirs(os.path.dirname(path) or ".", exist_ok=True)
with open(path, "w") as fh:
    json.dump(cfg, fh, indent=2)
    fh.write("\n")
print(OK % f"registered {' and '.join(added)} in {path}")
PY
[ $? -eq 0 ] || FAIL=$((FAIL + 1))

if [ "$SHAPE" = "repo" ]; then
    echo "5. the two git decisions"
    # A colleague's in-flight ledger is theirs, not the repo's.
    IGN="$TOP/.gitignore"
    if grep -qxF '.claude/slices.json' "$IGN" 2>/dev/null; then
        note ".claude/slices.json already ignored"
    elif [ "$DRY" -eq 1 ]; then
        note "would append .claude/slices.json to .gitignore"
    else
        printf '.claude/slices.json\n' >> "$IGN" \
            && ok "appended .claude/slices.json to .gitignore" \
            || bad "could not write $IGN"
    fi
    # Left to you on purpose: the archive's `notes` record where the code
    # surprised a reviewer, so committing it puts that in shared history under
    # someone's name. README.md, "The archive", is the one paragraph to read
    # before deciding.
    note ".claude/slices-archive/ is yours to decide — see README.md, \"The archive\""
    note "commit .claude/skills/slice/, .claude/hooks/slice-gate.py and .claude/settings.json"
fi

echo
if [ "$DRY" -eq 1 ]; then
    printf '\033[33mdry run — nothing was written.\033[0m Rerun without -n to install.\n'
    exit "$FAIL"
fi
if [ "$FAIL" -eq 0 ]; then
    printf '\033[32minstalled.\033[0m Hooks load at startup, so:\n'
    printf '  1. restart Claude Code\n'
    printf '  2. %s/skills/slice/verify-install.sh\n' "$DEST"
    printf '  3. /slice <a small task>\n'
else
    printf '\033[31m%d step(s) failed.\033[0m See README.md, section "Setting it up".\n' "$FAIL"
fi
exit "$FAIL"
