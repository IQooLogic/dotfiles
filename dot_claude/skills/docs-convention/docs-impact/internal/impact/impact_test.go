package impact

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"docs-impact/internal/glob"
)

// writeRepo creates files under a temp dir; keys are slash paths.
func writeRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", name, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return root
}

const configSpec = `# Config

status: active
date: 2026-10-20
covers:
  - internal/config/**
  - cmd/server/flags.go

## Purpose
`

func TestLoadLivingDocs(t *testing.T) {
	tests := []struct {
		name      string
		files     map[string]string
		wantPaths []string
		wantErr   error
	}{
		{
			name: "only active specs and plans are living",
			files: map[string]string{
				"docs/index.md":                     "",
				"docs/specs/20261020_config.md":     configSpec,
				"docs/specs/20261021_draft.md":      "# D\nstatus: draft\ncovers: [a/**]\n",
				"docs/plans/20261105_alerting.md":   "# P\nstatus: active\ncovers: [internal/alert/**]\n",
				"docs/plans/20260101_finished.md":   "# P\nstatus: done\ncovers: [internal/old/**]\n",
				"docs/adrs/20260101_choose-pg.md":   "# A\nstatus: active\ncovers: [internal/db/**]\n",
				"docs/archive/20250101_old-spec.md": "# O\nstatus: active\ncovers: [x/**]\n",
				"docs/specs/notes.txt":              "status: active\n",
			},
			wantPaths: []string{"docs/specs/20261020_config.md", "docs/plans/20261105_alerting.md"},
		},
		{
			name: "invalid glob is an error",
			files: map[string]string{
				"docs/index.md":            "",
				"docs/specs/20261020_x.md": "# X\nstatus: active\ncovers: [/abs/**]\n",
			},
			wantErr: glob.ErrInvalidPattern,
		},
		{
			name:  "no living dirs",
			files: map[string]string{"docs/index.md": ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := writeRepo(t, tt.files)
			docs, err := LoadLivingDocs(root)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("LoadLivingDocs() error = %v, want %v", err, tt.wantErr)
			}
			var got []string
			for _, d := range docs {
				got = append(got, d.Path)
			}
			slices.Sort(got)
			want := slices.Clone(tt.wantPaths)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("docs = %q, want %q", got, want)
			}
		})
	}
}

func TestFindRoot(t *testing.T) {
	root := writeRepo(t, map[string]string{"docs/index.md": "", "internal/config/load.go": ""})

	tests := []struct {
		name    string
		dir     string
		want    string
		wantErr error
	}{
		{name: "from the root", dir: root, want: root},
		{name: "from a nested dir", dir: filepath.Join(root, "internal", "config"), want: root},
		{name: "outside any docs repo", dir: t.TempDir(), wantErr: ErrNoDocsRoot},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FindRoot(tt.dir)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("FindRoot() error = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("FindRoot() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMatch(t *testing.T) {
	docs := []Doc{
		{Path: "docs/specs/config.md", Covers: []string{"internal/config/**", "cmd/server/flags.go"}},
		{Path: "docs/plans/alerting.md", Covers: []string{"internal/alert/**", "internal/config/alerts.go"}},
		{Path: "docs/specs/empty.md"},
	}

	tests := []struct {
		name          string
		files         []string
		wantHits      []Hit
		wantUncovered []string
	}{
		{
			name:  "file covered by one doc",
			files: []string{"cmd/server/flags.go"},
			wantHits: []Hit{
				{File: "cmd/server/flags.go", Doc: "docs/specs/config.md", Pattern: "cmd/server/flags.go"},
			},
		},
		{
			name:  "file covered by two docs",
			files: []string{"internal/config/alerts.go"},
			wantHits: []Hit{
				{File: "internal/config/alerts.go", Doc: "docs/plans/alerting.md", Pattern: "internal/config/alerts.go"},
				{File: "internal/config/alerts.go", Doc: "docs/specs/config.md", Pattern: "internal/config/**"},
			},
		},
		{
			name:          "tests, testdata and docs are ignored; duplicates collapse",
			files:         []string{"internal/config/load_test.go", "internal/config/testdata/a.yaml", "docs/specs/config.md", "internal/db/pg.go", "internal/db/pg.go"},
			wantUncovered: []string{"internal/db/pg.go"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Match(docs, tt.files)
			if !slices.Equal(got.Hits, tt.wantHits) {
				t.Errorf("Hits = %+v, want %+v", got.Hits, tt.wantHits)
			}
			if !slices.Equal(got.Uncovered, tt.wantUncovered) {
				t.Errorf("Uncovered = %q, want %q", got.Uncovered, tt.wantUncovered)
			}
		})
	}
}

func TestDocsNotChanged(t *testing.T) {
	report := Report{Hits: []Hit{
		{File: "a.go", Doc: "docs/specs/b.md"},
		{File: "a.go", Doc: "docs/specs/a.md"},
		{File: "c.go", Doc: "docs/specs/a.md"},
	}}

	tests := []struct {
		name    string
		changed []string
		want    []string
	}{
		{name: "no doc changed", changed: []string{"a.go", "c.go"}, want: []string{"docs/specs/a.md", "docs/specs/b.md"}},
		{name: "one doc changed", changed: []string{"a.go", "docs/specs/a.md"}, want: []string{"docs/specs/b.md"}},
		{name: "all docs changed", changed: []string{"docs/specs/a.md", "docs/specs/b.md"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := report.DocsNotChanged(tt.changed); !slices.Equal(got, tt.want) {
				t.Errorf("DocsNotChanged() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWriteReport(t *testing.T) {
	report := Report{
		Hits:      []Hit{{File: "internal/config/load.go", Doc: "docs/specs/config.md", Pattern: "internal/config/**"}},
		Uncovered: []string{"internal/db/pg.go"},
	}
	var b strings.Builder
	if err := WriteReport(&b, report); err != nil {
		t.Fatalf("WriteReport() error = %v", err)
	}
	want := "internal/config/load.go\n  -> docs/specs/config.md  (internal/config/**)\ninternal/db/pg.go\n  (no living doc)\n"
	if b.String() != want {
		t.Errorf("WriteReport() =\n%s\nwant\n%s", b.String(), want)
	}
}

func TestWriteDocs(t *testing.T) {
	docs := []Doc{
		{Path: "docs/specs/config.md", Covers: []string{"internal/config/**"}},
		{Path: "docs/plans/todo.md"},
		{Path: "internal/README.md", Covers: []string{"internal/**"}, Readme: true},
	}
	var b strings.Builder
	if err := WriteDocs(&b, docs, []string{"internal/legacy/README.md"}); err != nil {
		t.Fatalf("WriteDocs() error = %v", err)
	}
	want := "docs/specs/config.md\n  covers internal/config/**\n" +
		"docs/plans/todo.md\n  (no covers: changes never point to this doc)\n" +
		"internal/README.md\n  covers internal/**\n" +
		"internal/legacy/README.md\n  (ignored: has <!-- docs-impact: ignore -->)\n"
	if b.String() != want {
		t.Errorf("WriteDocs() =\n%s\nwant\n%s", b.String(), want)
	}
}
