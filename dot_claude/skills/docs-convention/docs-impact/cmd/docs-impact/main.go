// Command docs-impact tells you which living docs describe the code you changed.
//
// It is run with `go run`, not installed:
//
//	go -C ~/.claude/skills/docs-convention/docs-impact run ./cmd/docs-impact -dir "$PWD"
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"

	"docs-impact/internal/changes"
	"docs-impact/internal/hook"
	"docs-impact/internal/impact"
	"docs-impact/internal/settings"
)

// modulePath is the module this command belongs to; install-hook checks for it.
const modulePath = "docs-impact"

const usage = `docs-impact: which living docs describe the code you changed

Run it with go run. -C lets you run it from any directory; -dir names the repo:
  go -C ~/.claude/skills/docs-convention/docs-impact run ./cmd/docs-impact -dir "$PWD" [ARGS]

Usage:
  docs-impact [-dir DIR] [-base REF] [-check] [FILE...]
      Report living docs that cover the changed files. DIR is any directory inside
      the repo (default: the working dir). With no FILE, the changed files come from
      git: changes since REF (default HEAD) plus untracked files. FILE paths are
      relative to DIR. -check exits 1 when a covering doc is not among the changed files.
      Living docs are active docs in docs/specs and docs/plans, and each README.md
      below the repo root, which covers its own folder.
  docs-impact list [-dir DIR]
      List living docs and their covers, and README.md files marked
      <!-- docs-impact: ignore -->.
  docs-impact install-hook [-settings PATH] [-module DIR] [-print]
      Add the Claude Code PostToolUse hook to PATH (default ~/.claude/settings.json).
      The hook runs this module with go run; DIR is the module dir (default: the
      working dir). Safe to run twice. -print shows the JSON instead of writing it.
  docs-impact hook
      The hook itself: reads the Claude Code payload on stdin. Not for direct use.
  docs-impact -version
`

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		if errors.Is(err, context.Canceled) {
			os.Exit(130) // conventional exit code for SIGINT
		}
		slog.Error("docs-impact failed", "err", err)
		os.Exit(1)
	}
}

// run is the testable seam: main wires the process, run does the work and returns an
// error rather than exiting.
func run(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) > 0 {
		switch args[0] {
		case "hook":
			return runHook(in, out)
		case "list":
			return runList(args[1:], out)
		case "install-hook":
			return runInstallHook(args[1:], out)
		}
	}
	return runReport(ctx, args, out)
}

func runReport(ctx context.Context, args []string, out io.Writer) error {
	fs := newFlagSet("docs-impact", out)
	dir := fs.String("dir", "", "directory inside the repo to report on (default: the working dir)")
	base := fs.String("base", "", "git ref to compare against (default HEAD)")
	check := fs.Bool("check", false, "exit 1 when a covering doc is not among the changed files")
	showVersion := fs.Bool("version", false, "print the build version and exit")
	if done, err := parse(fs, args); done || err != nil {
		return err
	}
	if *showVersion {
		if _, err := fmt.Fprintln(out, buildVersion()); err != nil {
			return fmt.Errorf("docs-impact: write version: %w", err)
		}
		return nil
	}

	start, err := startDir(*dir)
	if err != nil {
		return err
	}
	root, docs, err := loadDocs(start)
	if err != nil {
		return err
	}

	var changed []string
	if fs.NArg() > 0 {
		changed, err = relativeToRoot(start, root, fs.Args())
	} else {
		changed, err = changes.Files(ctx, root, *base)
	}
	if err != nil {
		return fmt.Errorf("docs-impact: %w", err)
	}
	readmes, err := impact.ReadmeDocs(root, changed)
	if err != nil {
		return fmt.Errorf("docs-impact: %w", err)
	}

	report := impact.Match(append(docs, readmes...), changed)
	if err := impact.WriteReport(out, report); err != nil {
		return fmt.Errorf("docs-impact: %w", err)
	}

	if *check {
		if stale := report.DocsNotChanged(changed); len(stale) > 0 {
			return fmt.Errorf("docs-impact: covered code changed but these docs did not: %s", strings.Join(stale, ", "))
		}
	}
	return nil
}

func runList(args []string, out io.Writer) error {
	fs := newFlagSet("list", out)
	dir := fs.String("dir", "", "directory inside the repo (default: the working dir)")
	if done, err := parse(fs, args); done || err != nil {
		return err
	}
	start, err := startDir(*dir)
	if err != nil {
		return err
	}
	root, docs, err := loadDocs(start)
	if err != nil {
		return err
	}
	readmes, ignored, err := impact.AllReadmeDocs(root)
	if err != nil {
		return fmt.Errorf("docs-impact: %w", err)
	}
	if err := impact.WriteDocs(out, append(docs, readmes...), ignored); err != nil {
		return fmt.Errorf("docs-impact: %w", err)
	}
	return nil
}

func runHook(in io.Reader, out io.Writer) error {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return fmt.Errorf("docs-impact: find cache dir for session state: %w", err)
	}
	if err := hook.Run(in, out, filepath.Join(cacheDir, "docs-impact", "sessions")); err != nil {
		return fmt.Errorf("docs-impact: %w", err)
	}
	return nil
}

func runInstallHook(args []string, out io.Writer) error {
	fs := newFlagSet("install-hook", out)
	settingsPath := fs.String("settings", "", "settings file to change (default ~/.claude/settings.json)")
	moduleFlag := fs.String("module", "", "docs-impact module dir the hook runs with go run (default: the working dir)")
	printOnly := fs.Bool("print", false, "print the hook JSON instead of writing it")
	if done, err := parse(fs, args); done || err != nil {
		return err
	}

	goBinary, err := exec.LookPath("go")
	if err != nil {
		return fmt.Errorf("docs-impact: install-hook: the go command is not on PATH: %w", err)
	}
	goBinary, err = filepath.Abs(goBinary)
	if err != nil {
		return fmt.Errorf("docs-impact: install-hook: resolve go: %w", err)
	}
	moduleDir, err := resolveModule(*moduleFlag)
	if err != nil {
		return err
	}
	command := settings.Command(goBinary, moduleDir)

	if *printOnly {
		snippet, _, err := settings.AddHook(nil, command)
		if err != nil {
			return fmt.Errorf("docs-impact: install-hook: %w", err)
		}
		if _, err := out.Write(snippet); err != nil {
			return fmt.Errorf("docs-impact: install-hook: write: %w", err)
		}
		return nil
	}

	path := *settingsPath
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("docs-impact: install-hook: find home dir: %w", err)
		}
		path = filepath.Join(home, ".claude", "settings.json")
	}

	changed, backup, err := settings.InstallFile(path, command)
	if err != nil {
		return fmt.Errorf("docs-impact: install-hook: %w", err)
	}
	var msg string
	switch {
	case !changed:
		msg = fmt.Sprintf("hook already installed in %s; nothing changed\n", path)
	case backup != "":
		msg = fmt.Sprintf("hook added to %s\n  runs: %s\n  backup of the old file: %s\n", path, command, backup)
	default:
		msg = fmt.Sprintf("hook added to new file %s\n  runs: %s\n", path, command)
	}
	if _, err := io.WriteString(out, msg); err != nil {
		return fmt.Errorf("docs-impact: install-hook: write: %w", err)
	}
	return nil
}

// resolveModule returns the absolute dir of the docs-impact module. The hook runs in
// Claude Code's shell from any working dir, so it needs an absolute path for go -C.
func resolveModule(flagValue string) (string, error) {
	dir := flagValue
	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("docs-impact: install-hook: working dir: %w", err)
		}
		dir = cwd
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("docs-impact: install-hook: resolve %s: %w", dir, err)
	}
	name, err := moduleName(filepath.Join(abs, "go.mod"))
	if err != nil {
		return "", fmt.Errorf("docs-impact: install-hook: %s is not the docs-impact module; run from its dir or pass -module: %w", abs, err)
	}
	if name != modulePath {
		return "", fmt.Errorf("docs-impact: install-hook: %s holds module %q, not %q; pass -module", abs, name, modulePath)
	}
	return abs, nil
}

// moduleName reads the module path from the `module` line of a go.mod file.
func moduleName(goMod string) (string, error) {
	f, err := os.Open(goMod)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", goMod, err)
	}
	defer f.Close() //nolint:errcheck // read-only file; a close error cannot lose data

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		if name, ok := strings.CutPrefix(strings.TrimSpace(scanner.Text()), "module "); ok {
			return strings.Trim(strings.TrimSpace(name), `"`), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read %s: %w", goMod, err)
	}
	return "", fmt.Errorf("%s has no module line", goMod)
}

// startDir is the -dir value, or the working dir when it is empty.
func startDir(dir string) (string, error) {
	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("docs-impact: working dir: %w", err)
		}
		return cwd, nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("docs-impact: resolve -dir %s: %w", dir, err)
	}
	return abs, nil
}

func loadDocs(start string) (string, []impact.Doc, error) {
	root, err := impact.FindRoot(start)
	if errors.Is(err, impact.ErrNoDocsRoot) {
		return "", nil, fmt.Errorf("docs-impact: %w (with go -C, pass -dir with the repo path)", err)
	}
	if err != nil {
		return "", nil, fmt.Errorf("docs-impact: %w", err)
	}
	docs, err := impact.LoadLivingDocs(root)
	if err != nil {
		return "", nil, fmt.Errorf("docs-impact: %w", err)
	}
	return root, docs, nil
}

// relativeToRoot turns command-line paths (relative to start, or absolute) into
// repo-relative paths with forward slashes.
func relativeToRoot(start, root string, files []string) ([]string, error) {
	rel := make([]string, 0, len(files))
	for _, file := range files {
		abs := file
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(start, file)
		}
		r, err := filepath.Rel(root, abs)
		if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("%s is outside the docs root %s", file, root)
		}
		rel = append(rel, filepath.ToSlash(r))
	}
	return rel, nil
}

func newFlagSet(name string, out io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(out)
	fs.Usage = func() {
		if _, err := io.WriteString(out, usage); err != nil {
			slog.Error("write usage", "err", err)
		}
	}
	return fs
}

// parse parses args; done is true after -h, when the caller should stop without error.
func parse(fs *flag.FlagSet, args []string) (done bool, err error) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return true, nil
		}
		return true, fmt.Errorf("docs-impact: %s: parse arguments: %w", fs.Name(), err)
	}
	return false, nil
}

// buildVersion reports the module version the go command records in the binary;
// under `go run` from a checkout that is "(devel)".
func buildVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "unknown"
}
