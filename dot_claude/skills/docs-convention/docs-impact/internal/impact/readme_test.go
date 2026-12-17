package impact

import (
	"slices"
	"testing"
)

// readmeRepo holds a README in every place the rules treat differently.
var readmeRepo = map[string]string{
	"docs/index.md":                       "",
	"README.md":                           "root",
	"internal/README.md":                  "internal",
	"internal/config/README.md":           "config",
	"internal/config/load.go":             "",
	"internal/legacy/README.md":           "# Legacy\n\n  " + IgnoreMarker + "  \n",
	"internal/legacy/a.go":                "",
	"internal/config/testdata/README.md":  "testdata",
	"vendor/lib/README.md":                "vendor",
	".github/README.md":                   "hidden",
	"docs/specs/README.md":                "docs",
	"web/node_modules/pkg/README.md":      "node_modules",
	"cmd/[odd]/README.md":                 "glob characters in the folder name",
	"internal/config/README.md.orig/x.go": "",
}

func TestReadmeDocs(t *testing.T) {
	root := writeRepo(t, readmeRepo)

	tests := []struct {
		name  string
		files []string
		want  []Doc
	}{
		{
			name:  "README in the file's folder and every folder above it",
			files: []string{"internal/config/load.go"},
			want: []Doc{
				{Path: "internal/README.md", Covers: []string{"internal/**"}, Readme: true},
				{Path: "internal/config/README.md", Covers: []string{"internal/config/**"}, Readme: true},
			},
		},
		{
			name:  "a deleted file still counts; each README once",
			files: []string{"internal/config/gone.go", "internal/config/load.go"},
			want: []Doc{
				{Path: "internal/README.md", Covers: []string{"internal/**"}, Readme: true},
				{Path: "internal/config/README.md", Covers: []string{"internal/config/**"}, Readme: true},
			},
		},
		{
			name:  "README with the ignore marker is left out",
			files: []string{"internal/legacy/a.go"},
			want:  []Doc{{Path: "internal/README.md", Covers: []string{"internal/**"}, Readme: true}},
		},
		{name: "root README is never a doc", files: []string{"main.go"}},
		{name: "test files are ignored", files: []string{"internal/config/load_test.go", "internal/config/testdata/in.yaml"}},
		{name: "vendor, hidden, node_modules and docs folders are skipped", files: []string{"vendor/lib/a.go", ".github/ci.yml", "web/node_modules/pkg/i.js", "docs/specs/x.md"}},
		{
			name:  "glob characters in a folder name are escaped",
			files: []string{"cmd/[odd]/main.go"},
			want:  []Doc{{Path: "cmd/[odd]/README.md", Covers: []string{`cmd/\[odd]/**`}, Readme: true}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ReadmeDocs(root, tt.files)
			if err != nil {
				t.Fatalf("ReadmeDocs() error = %v", err)
			}
			if !slices.EqualFunc(got, tt.want, equalDoc) {
				t.Errorf("ReadmeDocs() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestAllReadmeDocs(t *testing.T) {
	root := writeRepo(t, readmeRepo)

	docs, ignored, err := AllReadmeDocs(root)
	if err != nil {
		t.Fatalf("AllReadmeDocs() error = %v", err)
	}
	want := []Doc{
		{Path: "cmd/[odd]/README.md", Covers: []string{`cmd/\[odd]/**`}, Readme: true},
		{Path: "internal/README.md", Covers: []string{"internal/**"}, Readme: true},
		{Path: "internal/config/README.md", Covers: []string{"internal/config/**"}, Readme: true},
	}
	if !slices.EqualFunc(docs, want, equalDoc) {
		t.Errorf("docs = %+v, want %+v", docs, want)
	}
	if wantIgnored := []string{"internal/legacy/README.md"}; !slices.Equal(ignored, wantIgnored) {
		t.Errorf("ignored = %q, want %q", ignored, wantIgnored)
	}
}

func TestMatchReadme(t *testing.T) {
	docs := []Doc{
		{Path: "docs/specs/readme-spec.md", Covers: []string{"internal/config/README.md"}},
		{Path: "internal/README.md", Covers: []string{"internal/**"}, Readme: true},
		{Path: "internal/config/README.md", Covers: []string{"internal/config/**"}, Readme: true},
		{Path: "cmd/[odd]/README.md", Covers: []string{`cmd/\[odd]/**`}, Readme: true},
	}

	tests := []struct {
		name          string
		files         []string
		wantHits      []Hit
		wantUncovered []string
	}{
		{
			name:  "code change points to every README above it",
			files: []string{"internal/config/load.go"},
			wantHits: []Hit{
				{File: "internal/config/load.go", Doc: "internal/README.md", Pattern: "internal/**"},
				{File: "internal/config/load.go", Doc: "internal/config/README.md", Pattern: "internal/config/**"},
			},
		},
		{
			name:  "README change never points to a README doc, but a spec may cover it",
			files: []string{"internal/config/README.md"},
			wantHits: []Hit{
				{File: "internal/config/README.md", Doc: "docs/specs/readme-spec.md", Pattern: "internal/config/README.md"},
			},
		},
		{name: "README change with no spec is uncovered", files: []string{"internal/README.md"}, wantUncovered: []string{"internal/README.md"}},
		{
			name:          "escaped folder name matches literally",
			files:         []string{"cmd/[odd]/main.go", "cmd/o/main.go"},
			wantHits:      []Hit{{File: "cmd/[odd]/main.go", Doc: "cmd/[odd]/README.md", Pattern: `cmd/\[odd]/**`}},
			wantUncovered: []string{"cmd/o/main.go"},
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

func equalDoc(a, b Doc) bool {
	return a.Path == b.Path && a.Readme == b.Readme && slices.Equal(a.Covers, b.Covers)
}
