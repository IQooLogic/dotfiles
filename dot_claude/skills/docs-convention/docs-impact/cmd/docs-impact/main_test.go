package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, root, name, content string, mode os.FileMode) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", name, err)
	}
	if err := os.WriteFile(full, []byte(content), mode); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestRun(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, repo, "docs/index.md", "", 0o644)
	writeFile(t, repo, "docs/specs/20261020_config.md", "# C\n\nstatus: active\ncovers:\n  - internal/config/**\n", 0o644)
	writeFile(t, repo, "docs/plans/20261105_todo.md", "# P\nstatus: active\n", 0o644)
	writeFile(t, repo, "internal/store/README.md", "# Store\n", 0o644)
	writeFile(t, repo, "internal/legacy/README.md", "<!-- docs-impact: ignore -->\n", 0o644)
	module := t.TempDir()
	writeFile(t, module, "go.mod", "module docs-impact\n\ngo 1.27\n", 0o644)
	otherModule := t.TempDir()
	writeFile(t, otherModule, "go.mod", "module example.com/other\n", 0o644)
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	elsewhere := t.TempDir()

	tests := []struct {
		name         string
		dir          string
		args         []string
		wantContains []string
		wantErr      string
	}{
		{
			name:         "report for files given as arguments",
			dir:          repo,
			args:         []string{"internal/config/load.go", "internal/db/pg.go"},
			wantContains: []string{"internal/config/load.go\n  -> docs/specs/20261020_config.md  (internal/config/**)", "internal/db/pg.go\n  (no living doc)"},
		},
		{
			name:         "README in the folder above a changed file is reported",
			dir:          repo,
			args:         []string{"internal/store/pg.go", "internal/legacy/a.go"},
			wantContains: []string{"internal/store/pg.go\n  -> internal/store/README.md  (internal/store/**)", "internal/legacy/a.go\n  (no living doc)"},
		},
		{
			name:    "check fails when a covering README is unchanged",
			dir:     repo,
			args:    []string{"-check", "internal/store/pg.go"},
			wantErr: "internal/store/README.md",
		},
		{
			name: "check passes when the README changed too",
			dir:  repo,
			args: []string{"-check", "internal/store/pg.go", "internal/store/README.md"},
		},
		{
			name:         "list shows README docs and ignored READMEs",
			dir:          repo,
			args:         []string{"list"},
			wantContains: []string{"internal/store/README.md\n  covers internal/store/**", "internal/legacy/README.md\n  (ignored: has <!-- docs-impact: ignore -->)"},
		},
		{
			name:         "paths are taken relative to the working dir",
			dir:          filepath.Join(repo, "internal"),
			args:         []string{"config/load.go"},
			wantContains: []string{"internal/config/load.go\n  -> docs/specs/20261020_config.md"},
		},
		{
			name:    "check fails when a covering doc is unchanged",
			dir:     repo,
			args:    []string{"-check", "internal/config/load.go"},
			wantErr: "docs/specs/20261020_config.md",
		},
		{
			name: "check passes when the doc changed too",
			dir:  repo,
			args: []string{"-check", "internal/config/load.go", "docs/specs/20261020_config.md"},
		},
		{
			name:         "list flags docs without covers",
			dir:          repo,
			args:         []string{"list"},
			wantContains: []string{"docs/plans/20261105_todo.md\n  (no covers", "covers internal/config/**"},
		},
		{
			name:         "-dir points at the repo from another working dir",
			dir:          elsewhere,
			args:         []string{"-dir", repo, "internal/config/load.go"},
			wantContains: []string{"internal/config/load.go\n  -> docs/specs/20261020_config.md"},
		},
		{
			name:         "list -dir",
			dir:          elsewhere,
			args:         []string{"list", "-dir", filepath.Join(repo, "internal")},
			wantContains: []string{"covers internal/config/**"},
		},
		{
			name:    "missing -dir under go -C gives a hint",
			dir:     module,
			args:    []string{"list"},
			wantErr: "pass -dir",
		},
		{
			name:         "install-hook -print runs the module with go run",
			dir:          elsewhere,
			args:         []string{"install-hook", "-print", "-module", module},
			wantContains: []string{`"PostToolUse"`, " -C " + module + " run ./cmd/docs-impact hook", `"timeout": 30`},
		},
		{
			name:         "install-hook defaults -module to the working dir",
			dir:          module,
			args:         []string{"install-hook", "-settings", settingsPath},
			wantContains: []string{"hook added to new file " + settingsPath, "-C " + module + " run"},
		},
		{
			name:         "install-hook twice changes nothing",
			dir:          module,
			args:         []string{"install-hook", "-settings", settingsPath},
			wantContains: []string{"already installed"},
		},
		{
			name:    "install-hook refuses a dir without go.mod",
			dir:     elsewhere,
			args:    []string{"install-hook", "-print"},
			wantErr: "not the docs-impact module",
		},
		{
			name:    "install-hook refuses another module",
			dir:     elsewhere,
			args:    []string{"install-hook", "-print", "-module", otherModule},
			wantErr: `holds module "example.com/other"`,
		},
		{
			name:    "outside a docs repo",
			dir:     t.TempDir(),
			args:    []string{"list"},
			wantErr: "no docs/index.md",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := os.MkdirAll(tt.dir, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			t.Chdir(tt.dir)
			var out strings.Builder
			err := run(context.Background(), tt.args, strings.NewReader(""), &out)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("run() error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("run() error = %v", err)
			}
			for _, want := range tt.wantContains {
				if !strings.Contains(out.String(), want) {
					t.Errorf("output missing %q:\n%s", want, out.String())
				}
			}
		})
	}
}
