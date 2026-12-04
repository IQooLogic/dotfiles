#!/bin/bash
# statusline.sh — runs the compiled Zig statusline binary.
#
# The binary is bin/statusline, next to this script (~/.claude/bin/statusline).
# Source: customizations/statusline-zig in claude-code-staff
# Install or update (from the repo root): ./install.sh --force statusline zig
#
# Arguments (for example --show-path) are passed through to the binary.

_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
_BINARY="$_DIR/bin/statusline"

if [ ! -x "$_BINARY" ]; then
    echo "statusline: binary not found or not executable: $_BINARY" >&2
    exit 1
fi

exec "$_BINARY" "$@"
