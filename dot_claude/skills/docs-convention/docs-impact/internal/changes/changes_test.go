package changes

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// runGit runs git in dir with a fixed identity so commits work on any machine.
func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.invalid",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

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

func TestFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	runGit(t, repo, "init", "-q", "-b", "master")
	writeFile(t, repo, "svc/internal/a.go", "package a\n")
	writeFile(t, repo, "svc/internal/old.go", "package a\n")
	writeFile(t, repo, "svc/internal/gone.go", "package a\n")
	writeFile(t, repo, "other/x.go", "package x\n")
	writeFile(t, repo, ".gitignore", "*.log\n")
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-q", "-m", "init")

	writeFile(t, repo, "svc/internal/a.go", "package a // changed\n")
	runGit(t, repo, "mv", "svc/internal/old.go", "svc/internal/new.go")
	runGit(t, repo, "rm", "-q", "svc/internal/gone.go")
	writeFile(t, repo, "svc/internal/untracked.go", "package a\n")
	writeFile(t, repo, "svc/debug.log", "ignored\n")
	writeFile(t, repo, "other/x.go", "package x // changed outside svc\n")

	tests := []struct {
		name       string
		dir        string
		base       string
		want       []string
		wantErr    bool
		wantNotGit bool
	}{
		{
			name: "subdirectory sees only its own files",
			dir:  filepath.Join(repo, "svc"),
			want: []string{"internal/a.go", "internal/gone.go", "internal/new.go", "internal/old.go", "internal/untracked.go"},
		},
		{
			name: "repo root sees everything",
			dir:  repo,
			want: []string{"other/x.go", "svc/internal/a.go", "svc/internal/gone.go", "svc/internal/new.go", "svc/internal/old.go", "svc/internal/untracked.go"},
		},
		{name: "unknown base is an error", dir: repo, base: "no-such-ref", wantErr: true},
		{name: "not a git repo", dir: t.TempDir(), wantErr: true, wantNotGit: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Files(context.Background(), tt.dir, tt.base)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Files() error = %v, wantErr %v", err, tt.wantErr)
			}
			if errors.Is(err, ErrNotGitRepo) != tt.wantNotGit {
				t.Errorf("Files() error = %v, want ErrNotGitRepo: %v", err, tt.wantNotGit)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Files() = %q, want %q", got, tt.want)
			}
		})
	}
}
