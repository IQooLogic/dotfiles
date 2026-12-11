// Package changes lists the files changed in a git work tree.
package changes

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// ErrNotGitRepo is returned when the directory is not inside a git work tree.
var ErrNotGitRepo = errors.New("not inside a git work tree; pass the changed files as arguments")

// Files returns the files that differ from base, relative to dir and with forward slashes:
// committed and uncommitted changes since base, deletions, both sides of a rename, and
// untracked files that are not ignored. Files outside dir are left out, so dir can be a
// docs root inside a larger repo. An empty base means HEAD.
func Files(ctx context.Context, dir, base string) ([]string, error) {
	if base == "" {
		base = "HEAD"
	}
	if _, err := git(ctx, dir, "rev-parse", "--is-inside-work-tree"); err != nil {
		return nil, fmt.Errorf("changes: %s: %w", dir, ErrNotGitRepo)
	}
	if _, err := git(ctx, dir, "rev-parse", "--verify", "--quiet", base+"^{commit}"); err != nil {
		return nil, fmt.Errorf("changes: %q is not a commit (a repo without commits has no HEAD; pass the changed files as arguments): %w", base, err)
	}
	diffed, err := git(ctx, dir, "diff", "--name-only", "--relative", "--no-renames", "-z", base, "--")
	if err != nil {
		return nil, fmt.Errorf("changes: diff against %s: %w", base, err)
	}
	untracked, err := git(ctx, dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, fmt.Errorf("changes: list untracked files: %w", err)
	}
	files := append(diffed, untracked...)
	slices.Sort(files)
	return slices.Compact(files), nil
}

// git runs one git command in dir and splits its NUL-separated output.
func git(ctx context.Context, dir string, args ...string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, firstLine(stderr.String()))
	}
	var files []string
	for name := range strings.SplitSeq(stdout.String(), "\x00") {
		if name != "" {
			files = append(files, name)
		}
	}
	return files, nil
}

// firstLine keeps git's error short: some failures print a whole usage page.
func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return line
}
