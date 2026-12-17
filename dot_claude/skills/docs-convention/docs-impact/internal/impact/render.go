package impact

import (
	"fmt"
	"io"
	"strings"
)

// WriteReport prints the report grouped by changed file:
//
//	internal/config/load.go
//	  -> docs/specs/20261020_config-loading.md   (internal/config/**)
//	internal/storage/pg.go
//	  (no living doc)
func WriteReport(w io.Writer, report Report) error {
	var b strings.Builder
	files := map[string][]Hit{}
	var order []string
	for _, hit := range report.Hits {
		if _, seen := files[hit.File]; !seen {
			order = append(order, hit.File)
		}
		files[hit.File] = append(files[hit.File], hit)
	}
	for _, file := range order {
		fmt.Fprintln(&b, file)
		for _, hit := range files[file] {
			fmt.Fprintf(&b, "  -> %s  (%s)\n", hit.Doc, hit.Pattern)
		}
	}
	for _, file := range report.Uncovered {
		fmt.Fprintf(&b, "%s\n  (no living doc)\n", file)
	}
	if b.Len() == 0 {
		b.WriteString("no changed files outside docs/ and tests\n")
	}
	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("impact: write report: %w", err)
	}
	return nil
}

// WriteDocs prints every living doc with its covers, flags docs without any, and lists
// the README.md files that IgnoreMarker keeps out of reports.
func WriteDocs(w io.Writer, docs []Doc, ignoredReadmes []string) error {
	var b strings.Builder
	for _, doc := range docs {
		fmt.Fprintln(&b, doc.Path)
		if len(doc.Covers) == 0 {
			b.WriteString("  (no covers: changes never point to this doc)\n")
		}
		for _, pattern := range doc.Covers {
			fmt.Fprintf(&b, "  covers %s\n", pattern)
		}
	}
	for _, readme := range ignoredReadmes {
		fmt.Fprintf(&b, "%s\n  (ignored: has %s)\n", readme, IgnoreMarker)
	}
	if len(docs) == 0 && len(ignoredReadmes) == 0 {
		b.WriteString("no living docs (active docs in docs/specs or docs/plans, README.md below the root)\n")
	}
	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("impact: write docs: %w", err)
	}
	return nil
}
