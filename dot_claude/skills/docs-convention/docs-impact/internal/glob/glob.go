// Package glob matches slash-separated repo paths against patterns that support `**`.
//
// The stdlib path.Match has no `**`, so this package splits both sides on "/" and adds
// one rule on top of it: a segment that is exactly `**` matches zero or more segments.
// Every other segment is matched by path.Match, so `*`, `?` and `[...]` behave as there.
package glob

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

// ErrInvalidPattern is returned for patterns that can never match a repo-relative path.
var ErrInvalidPattern = errors.New("invalid pattern")

// Validate reports whether pattern is a usable repo-relative glob.
func Validate(pattern string) error {
	if pattern == "" {
		return fmt.Errorf("glob: %w: empty", ErrInvalidPattern)
	}
	if strings.HasPrefix(pattern, "/") {
		return fmt.Errorf("glob: %w: %q is absolute, use a repo-relative path", ErrInvalidPattern, pattern)
	}
	for segment := range strings.SplitSeq(pattern, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("glob: %w: %q has an empty, '.' or '..' segment", ErrInvalidPattern, pattern)
		}
		if segment == "**" {
			continue
		}
		if _, err := path.Match(segment, ""); err != nil {
			return fmt.Errorf("glob: %w: %q: %w", ErrInvalidPattern, pattern, err)
		}
	}
	return nil
}

// Match reports whether the slash-separated, repo-relative name matches pattern.
func Match(pattern, name string) (bool, error) {
	if err := Validate(pattern); err != nil {
		return false, err
	}
	return matchSegments(strings.Split(pattern, "/"), strings.Split(name, "/")), nil
}

// matchSegments assumes every pattern segment is valid; Validate guarantees that.
func matchSegments(pattern, name []string) bool {
	if len(pattern) == 0 {
		return len(name) == 0
	}
	if pattern[0] == "**" {
		for skip := 0; skip <= len(name); skip++ {
			if matchSegments(pattern[1:], name[skip:]) {
				return true
			}
		}
		return false
	}
	if len(name) == 0 {
		return false
	}
	matched, err := path.Match(pattern[0], name[0])
	if err != nil || !matched {
		// err is impossible here: Validate already ran path.Match on this segment.
		return false
	}
	return matchSegments(pattern[1:], name[1:])
}

// Escape returns a pattern that matches name literally: it puts a backslash before each
// `*`, `?`, `[` and `\`, the characters path.Match treats as special.
func Escape(name string) string {
	var b strings.Builder
	for _, r := range name {
		if strings.ContainsRune(`*?[\`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}
