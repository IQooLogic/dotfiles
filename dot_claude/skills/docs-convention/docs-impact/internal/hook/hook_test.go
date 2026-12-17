package hook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, root, name, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", name, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func payload(t *testing.T, sessionID, cwd, filePath string) string {
	t.Helper()
	in := map[string]any{
		"session_id":      sessionID,
		"cwd":             cwd,
		"hook_event_name": "PostToolUse",
		"tool_name":       "Edit",
		"tool_input":      map[string]string{"file_path": filePath},
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	return string(b)
}

// decodeContext returns the additionalContext of the hook output, or "" for no output.
func decodeContext(t *testing.T, out string) string {
	t.Helper()
	if out == "" {
		return ""
	}
	var got output
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("hook output is not JSON: %v\n%s", err, out)
	}
	if got.HookSpecificOutput.HookEventName != "PostToolUse" {
		t.Errorf("hookEventName = %q, want PostToolUse", got.HookSpecificOutput.HookEventName)
	}
	return got.HookSpecificOutput.AdditionalContext
}

func TestRun(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, repo, "docs/index.md", "")
	writeFile(t, repo, "docs/specs/20261020_config.md", "# C\n\nstatus: active\ncovers:\n  - internal/config/**\n")
	writeFile(t, repo, "docs/plans/20260101_done.md", "# P\nstatus: done\ncovers: [internal/config/**]\n")
	writeFile(t, repo, "README.md", "# Root\n")
	writeFile(t, repo, "pkg/README.md", "# Pkg\n")
	elsewhere := t.TempDir()

	tests := []struct {
		name         string
		session      string
		cwd          string
		file         string
		wantContains []string
		wantNone     bool
	}{
		{
			name:         "covered file is reported with the absolute doc path",
			session:      "s1",
			file:         filepath.Join(repo, "internal", "config", "load.go"),
			wantContains: []string{"internal/config/load.go", filepath.Join(repo, "docs", "specs", "20261020_config.md"), "covers internal/config/**"},
		},
		{
			name:     "same doc in the same session is not repeated",
			session:  "s1",
			file:     filepath.Join(repo, "internal", "config", "other.go"),
			wantNone: true,
		},
		{
			name:         "new session reports again; relative path uses cwd",
			session:      "s2",
			cwd:          repo,
			file:         "internal/config/load.go",
			wantContains: []string{"20261020_config.md"},
		},
		{name: "test file is ignored", session: "s3", file: filepath.Join(repo, "internal", "config", "load_test.go"), wantNone: true},
		{name: "uncovered file", session: "s3", file: filepath.Join(repo, "internal", "db", "pg.go"), wantNone: true},
		{name: "doc edit is ignored", session: "s3", file: filepath.Join(repo, "docs", "specs", "20261020_config.md"), wantNone: true},
		{name: "repo without docs convention", session: "s3", file: filepath.Join(elsewhere, "main.go"), wantNone: true},
		{name: "tool without a file path", session: "s3", file: "", wantNone: true},
		{
			name:         "README above the file is reported",
			session:      "s4",
			file:         filepath.Join(repo, "pkg", "store", "pg.go"),
			wantContains: []string{filepath.Join(repo, "pkg", "README.md"), "covers pkg/**"},
		},
		{name: "README edit does not report a README", session: "s5", file: filepath.Join(repo, "pkg", "store", "README.md"), wantNone: true},
		{name: "root README is never reported", session: "s6", file: filepath.Join(repo, "main.go"), wantNone: true},
	}

	stateDir := t.TempDir()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			err := Run(strings.NewReader(payload(t, tt.session, tt.cwd, tt.file)), &out, stateDir)
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			got := decodeContext(t, out.String())
			if tt.wantNone {
				if got != "" {
					t.Errorf("Run() reported %q, want no output", got)
				}
				return
			}
			for _, want := range tt.wantContains {
				if !strings.Contains(got, want) {
					t.Errorf("additionalContext = %q, want it to contain %q", got, want)
				}
			}
			if strings.Contains(got, "20260101_done.md") {
				t.Errorf("additionalContext reports a done (frozen) plan: %q", got)
			}
		})
	}
}

func TestRunErrors(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, repo, "docs/index.md", "")
	writeFile(t, repo, "docs/specs/20261020_bad.md", "# B\nstatus: active\ncovers: [/abs/**]\n")

	tests := []struct {
		name  string
		input string
	}{
		{name: "input is not JSON", input: "not json"},
		{name: "invalid covers glob fails loudly", input: payload(t, "s", "", filepath.Join(repo, "a.go"))},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			if err := Run(strings.NewReader(tt.input), &out, ""); err == nil {
				t.Errorf("Run() error = nil, want an error")
			}
		})
	}
}

func TestPruneOld(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	writeFile(t, dir, "old", "x")
	writeFile(t, dir, "new", "x")
	if err := os.Chtimes(filepath.Join(dir, "old"), now, now.Add(-8*24*time.Hour)); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	if err := pruneOld(dir, now); err != nil {
		t.Fatalf("pruneOld() error = %v", err)
	}

	tests := []struct {
		name       string
		file       string
		wantExists bool
	}{
		{name: "record older than a week is removed", file: "old", wantExists: false},
		{name: "recent record is kept", file: "new", wantExists: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := os.Stat(filepath.Join(dir, tt.file))
			if exists := err == nil; exists != tt.wantExists {
				t.Errorf("%s exists = %v, want %v (stat err %v)", tt.file, exists, tt.wantExists, err)
			}
		})
	}
}
