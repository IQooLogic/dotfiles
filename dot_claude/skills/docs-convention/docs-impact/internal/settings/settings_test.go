package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const command = "/usr/bin/go -C /home/u/.claude/skills/docs-convention/docs-impact run ./cmd/docs-impact hook"

const existing = `{
  "model": "opus",
  "hooks": {
    "PreToolUse": [
      {"matcher": "Edit", "hooks": [{"type": "command", "command": "~/.claude/hooks/gate.py"}]}
    ],
    "PostToolUse": [
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "echo <done> & ok"}]}
    ]
  },
  "attribution": {"commit": ""}
}
`

// keyOrder returns the top-level keys of a JSON object in file order.
func keyOrder(t *testing.T, data []byte) []string {
	t.Helper()
	obj, err := decodeObject(data)
	if err != nil {
		t.Fatalf("decodeObject: %v", err)
	}
	var keys []string
	for _, f := range obj {
		keys = append(keys, f.key)
	}
	return keys
}

func TestAddHook(t *testing.T) {
	tests := []struct {
		name         string
		data         string
		wantChanged  bool
		wantKeys     []string
		wantGroups   int
		wantContains []string
		wantErr      error
	}{
		{
			name:        "empty file",
			data:        "",
			wantChanged: true,
			wantKeys:    []string{"hooks"},
			wantGroups:  1,
		},
		{
			name:         "keeps other keys, their order and other hooks",
			data:         existing,
			wantChanged:  true,
			wantKeys:     []string{"model", "hooks", "attribution"},
			wantGroups:   2,
			wantContains: []string{"~/.claude/hooks/gate.py", `"echo <done> & ok"`, `"PreToolUse"`},
		},
		{
			name:        "already installed with another path",
			data:        `{"hooks":{"PostToolUse":[{"matcher":"Edit","hooks":[{"type":"command","command":"'/opt/my tools/docs-impact' hook"}]}]}}`,
			wantChanged: false,
			wantKeys:    []string{"hooks"},
			wantGroups:  1,
		},
		{name: "top level is an array", data: `[]`, wantErr: ErrNotObject},
		{name: "hooks is not an object", data: `{"hooks": []}`, wantErr: ErrNotObject},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, changed, err := AddHook([]byte(tt.data), command)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("AddHook() error = %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if changed != tt.wantChanged {
				t.Errorf("changed = %v, want %v", changed, tt.wantChanged)
			}
			if keys := keyOrder(t, got); strings.Join(keys, ",") != strings.Join(tt.wantKeys, ",") {
				t.Errorf("keys = %v, want %v", keys, tt.wantKeys)
			}

			var parsed struct {
				Hooks struct {
					PostToolUse []hookGroup `json:"PostToolUse"`
				} `json:"hooks"`
			}
			if err := json.Unmarshal(got, &parsed); err != nil {
				t.Fatalf("result is not valid JSON: %v\n%s", err, got)
			}
			groups := parsed.Hooks.PostToolUse
			if len(groups) != tt.wantGroups {
				t.Fatalf("PostToolUse groups = %d, want %d", len(groups), tt.wantGroups)
			}
			if tt.wantChanged {
				last := groups[len(groups)-1]
				if last.Matcher != Matcher || last.Hooks[0].Command != command || last.Hooks[0].Timeout != hookTimeoutSeconds {
					t.Errorf("added group = %+v", last)
				}
			}
			for _, want := range tt.wantContains {
				if !strings.Contains(string(got), want) {
					t.Errorf("result lost %q:\n%s", want, got)
				}
			}

			again, changedAgain, err := AddHook(got, command)
			if err != nil || changedAgain || string(again) != string(got) {
				t.Errorf("second AddHook() changed = %v, err = %v; want no change", changedAgain, err)
			}
		})
	}
}

func TestCommand(t *testing.T) {
	tests := []struct {
		name      string
		goBinary  string
		moduleDir string
		want      string
	}{
		{
			name:      "plain paths",
			goBinary:  "/usr/bin/go",
			moduleDir: "/home/u/.claude/skills/docs-convention/docs-impact",
			want:      "/usr/bin/go -C /home/u/.claude/skills/docs-convention/docs-impact run ./cmd/docs-impact hook",
		},
		{
			name:      "module dir with space",
			goBinary:  "/usr/bin/go",
			moduleDir: "/home/u/my skills/docs-impact",
			want:      "/usr/bin/go -C '/home/u/my skills/docs-impact' run ./cmd/docs-impact hook",
		},
		{
			name:      "go path with quote",
			goBinary:  "/opt/it's/go",
			moduleDir: "/m",
			want:      `'/opt/it'\''s/go' -C /m run ./cmd/docs-impact hook`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Command(tt.goBinary, tt.moduleDir); got != tt.want {
				t.Errorf("Command(%q, %q) = %q, want %q", tt.goBinary, tt.moduleDir, got, tt.want)
			}
		})
	}
}

func TestInstallFile(t *testing.T) {
	tests := []struct {
		name        string
		initial     *string
		wantChanged bool
		wantBackup  bool
	}{
		{name: "creates a missing file and its directory", wantChanged: true},
		{name: "backs up an existing file", initial: new(existing), wantChanged: true, wantBackup: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".claude", "settings.json")
			if tt.initial != nil {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
				if err := os.WriteFile(path, []byte(*tt.initial), 0o600); err != nil {
					t.Fatalf("write: %v", err)
				}
			}

			changed, backup, err := InstallFile(path, command)
			if err != nil {
				t.Fatalf("InstallFile() error = %v", err)
			}
			if changed != tt.wantChanged {
				t.Errorf("changed = %v, want %v", changed, tt.wantChanged)
			}
			if (backup != "") != tt.wantBackup {
				t.Fatalf("backup = %q, wantBackup %v", backup, tt.wantBackup)
			}
			if tt.wantBackup {
				saved, err := os.ReadFile(backup)
				if err != nil || string(saved) != *tt.initial {
					t.Errorf("backup content = %q, err %v; want the original file", saved, err)
				}
				info, err := os.Stat(path)
				if err != nil || info.Mode().Perm() != 0o600 {
					t.Errorf("mode = %v, err %v; want 0600 kept", info.Mode().Perm(), err)
				}
			}

			changedAgain, backupAgain, err := InstallFile(path, command)
			if err != nil || changedAgain || backupAgain != "" {
				t.Errorf("second InstallFile() = %v, %q, %v; want no change", changedAgain, backupAgain, err)
			}
		})
	}
}
