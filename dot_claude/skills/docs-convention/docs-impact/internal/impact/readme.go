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

	"docs-impact/internal/glob"
)

// ReadmeName is the file name of a README doc. Only this exact name counts.
const ReadmeName = "README.md"

// IgnoreMarker, on a line of its own in a README.md, keeps that README out of every report.
const IgnoreMarker = "<!-- docs-impact: ignore -->"

// ReadmeDocs returns the README docs that cover any of files (repo-relative, forward
// slashes): the README.md in the folder of each file and in every folder above it, up to
// but not including root. One doc per README, sorted by path.
//
// It looks only at the folders of the given files, so it stays fast in a large repo.
// The root README.md is never a doc: it would cover every change. READMEs under docs/, in
// hidden folders, node_modules, vendor and testdata are never docs either, and a README
// with IgnoreMarker is left out.
func ReadmeDocs(root string, files []string) ([]Doc, error) {
	var dirs []string
	for _, file := range files {
		if Ignored(file) {
			continue
		}
		for dir := path.Dir(file); dir != "."; dir = path.Dir(dir) {
			dirs = append(dirs, dir)
		}
	}
	slices.Sort(dirs)
	dirs = slices.Compact(dirs)

	var docs []Doc
	for _, dir := range dirs {
		if !readmeDirAllowed(dir) {
			continue
		}
		doc, found, err := readmeDoc(root, dir)
		if err != nil {
			return nil, err
		}
		if found {
			docs = append(docs, doc)
		}
	}
	return docs, nil
}

// AllReadmeDocs walks the tree under root and returns every README doc, sorted by path,
// and the README.md files left out by IgnoreMarker. The same folders are skipped as in
// ReadmeDocs.
func AllReadmeDocs(root string) (docs []Doc, ignored []string, err error) {
	walkErr := filepath.WalkDir(root, func(full string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("impact: walk %s: %w", full, err)
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return fmt.Errorf("impact: path of %s relative to %s: %w", full, root, err)
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			if rel != "." && !readmeDirAllowed(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		dir := path.Dir(rel)
		if entry.Name() != ReadmeName || dir == "." {
			return nil
		}
		doc, found, err := readmeDoc(root, dir)
		if err != nil {
			return err
		}
		if found {
			docs = append(docs, doc)
		} else {
			ignored = append(ignored, rel)
		}
		return nil
	})
	if walkErr != nil {
		return nil, nil, walkErr
	}
	slices.SortFunc(docs, func(a, b Doc) int { return strings.Compare(a.Path, b.Path) })
	slices.Sort(ignored)
	return docs, ignored, nil
}

// readmeDirAllowed reports whether a README.md in dir (repo-relative, not ".") can be a doc.
func readmeDirAllowed(dir string) bool {
	if dir == "docs" || strings.HasPrefix(dir, "docs/") {
		return false
	}
	for segment := range strings.SplitSeq(dir, "/") {
		if strings.HasPrefix(segment, ".") || segment == "node_modules" || segment == "vendor" || segment == "testdata" {
			return false
		}
	}
	return true
}

// readmeDoc reads dir/README.md. found is false when the file does not exist or has
// IgnoreMarker.
func readmeDoc(root, dir string) (doc Doc, found bool, err error) {
	relPath := path.Join(dir, ReadmeName)
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relPath)))
	if errors.Is(err, fs.ErrNotExist) {
		return Doc{}, false, nil
	}
	if err != nil {
		return Doc{}, false, fmt.Errorf("impact: read %s: %w", relPath, err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.TrimSpace(line) == IgnoreMarker {
			return Doc{}, false, nil
		}
	}
	return Doc{Path: relPath, Covers: []string{glob.Escape(dir) + "/**"}, Readme: true}, true, nil
}
