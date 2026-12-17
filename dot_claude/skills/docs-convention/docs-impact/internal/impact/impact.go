// Package impact maps changed files to the living docs whose `covers` globs match them.
//
// Living docs follow the docs-convention skill: files directly under docs/specs/ and
// docs/plans/ whose status is `active`. Every other doc is frozen and never reported.
// A README.md below the repo root is a living doc too: it covers its own folder (see
// ReadmeDocs).
package impact

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"docs-impact/internal/frontmatter"
	"docs-impact/internal/glob"
)

// IndexFile marks a repo root that follows the docs convention.
const IndexFile = "docs/index.md"

// ErrNoDocsRoot is returned when no ancestor directory holds docs/index.md.
var ErrNoDocsRoot = errors.New("no docs/index.md found in this directory or any parent")

// livingDirs are the only directories whose docs can be living.
var livingDirs = []string{"docs/specs", "docs/plans"}

// Doc is a living doc. Path is repo-relative with forward slashes.
type Doc struct {
	Path   string
	Covers []string
	// Readme is true for a README.md doc. A changed README.md never points to a README
	// doc, so editing one README does not flag itself or the READMEs above it.
	Readme bool
}

// Hit says that File is matched by Pattern in the `covers` of Doc.
type Hit struct {
	File    string
	Doc     string
	Pattern string
}

// Report is the result of matching changed files against living docs.
type Report struct {
	Hits      []Hit    // sorted by file, then doc
	Uncovered []string // changed files no living doc covers
}

// FindRoot walks up from dir to the nearest directory that holds docs/index.md.
func FindRoot(dir string) (string, error) {
	current, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("impact: resolve %s: %w", dir, err)
	}
	for {
		_, err := os.Stat(filepath.Join(current, filepath.FromSlash(IndexFile)))
		if err == nil {
			return current, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("impact: stat %s: %w", IndexFile, err)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", fmt.Errorf("impact: from %s: %w", dir, ErrNoDocsRoot)
		}
		current = parent
	}
}

// LoadLivingDocs reads every active doc in the living directories under root.
// A doc with an invalid `covers` glob is an error: a typo must not hide a doc.
func LoadLivingDocs(root string) ([]Doc, error) {
	var docs []Doc
	for _, dir := range livingDirs {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("impact: read %s: %w", dir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
				continue
			}
			relPath := path.Join(dir, entry.Name())
			doc, living, err := loadDoc(root, relPath)
			if err != nil {
				return nil, err
			}
			if living {
				docs = append(docs, doc)
			}
		}
	}
	return docs, nil
}

func loadDoc(root, relPath string) (Doc, bool, error) {
	file, err := os.Open(filepath.Join(root, filepath.FromSlash(relPath)))
	if err != nil {
		return Doc{}, false, fmt.Errorf("impact: open %s: %w", relPath, err)
	}
	defer file.Close() //nolint:errcheck // read-only file; a close error cannot lose data

	header, err := frontmatter.Parse(file)
	if err != nil {
		return Doc{}, false, fmt.Errorf("impact: parse %s: %w", relPath, err)
	}
	if header.Status != "active" {
		return Doc{}, false, nil
	}
	for _, pattern := range header.Covers {
		if err := glob.Validate(pattern); err != nil {
			return Doc{}, false, fmt.Errorf("impact: %s: covers: %w", relPath, err)
		}
	}
	return Doc{Path: relPath, Covers: header.Covers}, true, nil
}

// Ignored reports whether a changed file can never make a doc wrong: test files,
// test data and the docs themselves.
func Ignored(file string) bool {
	if strings.HasSuffix(file, "_test.go") || strings.HasPrefix(file, "docs/") {
		return true
	}
	return slices.Contains(strings.Split(file, "/"), "testdata")
}

// Match maps each changed file (repo-relative, forward slashes) to the docs that cover it.
// Each doc is listed once per file, with the first of its patterns that matched.
func Match(docs []Doc, files []string) Report {
	sorted := slices.Clone(files)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)

	var report Report
	for _, file := range sorted {
		if Ignored(file) {
			continue
		}
		covered := false
		for _, doc := range docs {
			if doc.Readme && path.Base(file) == ReadmeName {
				continue
			}
			if pattern, ok := firstMatch(doc.Covers, file); ok {
				report.Hits = append(report.Hits, Hit{File: file, Doc: doc.Path, Pattern: pattern})
				covered = true
			}
		}
		if !covered {
			report.Uncovered = append(report.Uncovered, file)
		}
	}
	slices.SortStableFunc(report.Hits, func(a, b Hit) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		return strings.Compare(a.Doc, b.Doc)
	})
	return report
}

// firstMatch assumes the patterns were validated by LoadLivingDocs.
func firstMatch(patterns []string, file string) (string, bool) {
	for _, pattern := range patterns {
		matched, err := glob.Match(pattern, file)
		if err == nil && matched {
			return pattern, true
		}
	}
	return "", false
}

// DocsNotChanged lists the hit docs that are absent from changed, each once, sorted.
// A non-empty result means code changed but the docs that describe it did not.
func (r Report) DocsNotChanged(changed []string) []string {
	var stale []string
	for _, hit := range r.Hits {
		if !slices.Contains(changed, hit.Doc) && !slices.Contains(stale, hit.Doc) {
			stale = append(stale, hit.Doc)
		}
	}
	slices.Sort(stale)
	return stale
}
