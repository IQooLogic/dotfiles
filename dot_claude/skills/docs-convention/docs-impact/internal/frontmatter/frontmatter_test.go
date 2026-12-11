package frontmatter

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name       string
		doc        string
		wantStatus string
		wantCovers []string
		wantErr    error
	}{
		{
			name: "title header as used in docs-convention repos",
			doc: `# Config Loading

status: active
date: 2026-10-20
covers:
  - internal/config/**        # whole package
  - cmd/server/flags.go
  - "deploy/.env.example"

## Purpose

status: superseded
- not/a/cover
`,
			wantStatus: "active",
			wantCovers: []string{"internal/config/**", "cmd/server/flags.go", "deploy/.env.example"},
		},
		{
			name:       "title header without blank line",
			doc:        "# Title\nstatus: draft\ndate: 2026-04-03\n\n## Purpose\n",
			wantStatus: "draft",
		},
		{
			name:       "covers after a blank line in the header",
			doc:        "# T\n\nstatus: active\ndate: 2026-01-01\n\ncovers: [internal/a/**, 'cmd/b.go']\n\nBody text here.\n",
			wantStatus: "active",
			wantCovers: []string{"internal/a/**", "cmd/b.go"},
		},
		{
			name: "yaml block",
			doc: `---
status: active
covers:
  - internal/alert/**
---
# Alerting
`,
			wantStatus: "active",
			wantCovers: []string{"internal/alert/**"},
		},
		{
			name:       "single bare glob",
			doc:        "# T\nstatus: active\ncovers: internal/x/**\n",
			wantStatus: "active",
			wantCovers: []string{"internal/x/**"},
		},
		{
			name:       "list under another key is ignored",
			doc:        "# T\nstatus: active\nrelated_specs:\n  - docs/specs/a.md\ncovers:\n  - internal/a/**\n",
			wantStatus: "active",
			wantCovers: []string{"internal/a/**"},
		},
		{
			name: "no header",
			doc:  "Just text.\nstatus: active\n",
		},
		{
			name:    "unclosed yaml block",
			doc:     "---\nstatus: active\n",
			wantErr: ErrMalformed,
		},
		{
			name:    "unclosed inline list",
			doc:     "# T\ncovers: [a/**, b\n",
			wantErr: ErrMalformed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(strings.NewReader(tt.doc))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Parse() error = %v, want %v", err, tt.wantErr)
			}
			if got.Status != tt.wantStatus {
				t.Errorf("Status = %q, want %q", got.Status, tt.wantStatus)
			}
			if !slices.Equal(got.Covers, tt.wantCovers) {
				t.Errorf("Covers = %q, want %q", got.Covers, tt.wantCovers)
			}
		})
	}
}
