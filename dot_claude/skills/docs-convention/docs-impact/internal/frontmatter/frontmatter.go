// Package frontmatter reads the `status` and `covers` fields of a docs-convention doc.
//
// Two header shapes are accepted:
//
//	# Title                 ---
//	                        status: active
//	status: active          covers:
//	covers:                   - internal/config/**
//	  - internal/config/**  ---
//
// The left one is what docs-convention repos use today: key lines right after the
// `# Title` line, ending at the first line that is not blank, a `key: value` line or a
// `- item` line (normally the first `##` heading). The right one is a YAML block.
// Only the subset of YAML those docs use is understood: scalars, block lists and
// inline `[a, b]` lists. Other keys are read past and ignored.
package frontmatter

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// ErrMalformed is returned when the `covers` field cannot be read as a list of strings.
var ErrMalformed = errors.New("malformed front matter")

// Header holds the fields docs-impact needs. Empty values mean the field is absent.
type Header struct {
	Status string
	Covers []string
}

var (
	keyLine  = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*):\s*(.*)$`)
	listItem = regexp.MustCompile(`^\s*-\s+(.*)$`)
)

// Parse reads the header of one doc. A doc without a header returns an empty Header.
func Parse(r io.Reader) (Header, error) {
	lines, err := headerLines(r)
	if err != nil {
		return Header{}, err
	}
	return parseFields(lines)
}

// headerLines returns the raw lines of the header block, without its delimiters.
func headerLines(r io.Reader) ([]string, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var (
		header  []string
		started bool
		yaml    bool
	)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), " \t\r")
		trimmed := strings.TrimSpace(line)

		if !started {
			switch {
			case trimmed == "":
				continue
			case trimmed == "---":
				started, yaml = true, true
				continue
			case strings.HasPrefix(trimmed, "# "):
				started = true
				continue
			default:
				return nil, nil // no title and no YAML block: no header
			}
		}

		if yaml {
			if trimmed == "---" {
				return header, nil
			}
			header = append(header, line)
			continue
		}

		isHeaderLine := trimmed == "" || keyLine.MatchString(line) || listItem.MatchString(line)
		if !isHeaderLine {
			return header, nil
		}
		header = append(header, line)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("frontmatter: read: %w", err)
	}
	if yaml {
		return nil, fmt.Errorf("frontmatter: %w: YAML block opened with --- is never closed", ErrMalformed)
	}
	return header, nil
}

func parseFields(lines []string) (Header, error) {
	var (
		h          Header
		currentKey string
		seen       = map[string]bool{}
	)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if m := keyLine.FindStringSubmatch(line); m != nil {
			key, value := m[1], cleanValue(m[2])
			currentKey = key
			if seen[key] {
				continue // the first occurrence wins
			}
			seen[key] = true
			switch key {
			case "status":
				h.Status = value
			case "covers":
				covers, err := inlineList(value)
				if err != nil {
					return Header{}, err
				}
				h.Covers = covers
			}
			continue
		}

		if m := listItem.FindStringSubmatch(line); m != nil {
			if currentKey == "" {
				return Header{}, fmt.Errorf("frontmatter: %w: list item %q has no key above it", ErrMalformed, trimmed)
			}
			if currentKey == "covers" {
				if item := cleanValue(m[1]); item != "" {
					h.Covers = append(h.Covers, item)
				}
			}
		}
	}
	return h, nil
}

// inlineList reads the value written on the `covers:` line itself: nothing (a block list
// follows), `[a, b]`, or one bare glob.
func inlineList(value string) ([]string, error) {
	if value == "" {
		return nil, nil
	}
	if !strings.HasPrefix(value, "[") {
		return []string{value}, nil
	}
	if !strings.HasSuffix(value, "]") {
		return nil, fmt.Errorf("frontmatter: %w: covers list %q is not closed with ]", ErrMalformed, value)
	}
	var items []string
	for part := range strings.SplitSeq(strings.TrimSuffix(strings.TrimPrefix(value, "["), "]"), ",") {
		if item := unquote(strings.TrimSpace(part)); item != "" {
			items = append(items, item)
		}
	}
	return items, nil
}

// cleanValue drops a trailing ` # comment` and surrounding quotes.
func cleanValue(value string) string {
	if i := strings.Index(value, " #"); i >= 0 {
		value = value[:i]
	}
	return unquote(strings.TrimSpace(value))
}

func unquote(value string) string {
	if len(value) >= 2 {
		first, last := value[0], value[len(value)-1]
		if (first == '"' || first == '\'') && first == last {
			return value[1 : len(value)-1]
		}
	}
	return value
}
