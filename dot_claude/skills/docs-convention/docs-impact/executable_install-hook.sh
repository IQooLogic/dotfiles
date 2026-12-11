#!/bin/sh
# Adds the docs-impact PostToolUse hook to Claude Code settings.
#
#   ~/.claude/skills/docs-convention/docs-impact/install-hook.sh            # ~/.claude/settings.json
#   ~/.claude/skills/docs-convention/docs-impact/install-hook.sh -print     # show the JSON only
#   ~/.claude/skills/docs-convention/docs-impact/install-hook.sh -settings /repo/.claude/settings.local.json
#
# Safe to run again: a second run changes nothing. The old settings file is saved as
# <file>.docs-impact.bak. Restart Claude Code (or open /hooks) to load the hook.
set -eu

# The script's own dir, found with shell built-ins only.
case "$0" in
*/*) script_dir=${0%/*} ;;
*) script_dir=. ;;
esac
dir=$(CDPATH='' cd -- "$script_dir" && pwd)

if ! command -v go >/dev/null 2>&1; then
	echo "install-hook.sh: the go command is not on PATH; the hook runs docs-impact with go run" >&2
	exit 1
fi

exec go -C "$dir" run ./cmd/docs-impact install-hook -module "$dir" "$@"
