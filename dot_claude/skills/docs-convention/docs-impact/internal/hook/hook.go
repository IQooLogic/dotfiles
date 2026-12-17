// Package hook implements the Claude Code PostToolUse hook.
//
// After Claude edits or writes a file, the hook tells Claude which living docs cover that
// file (active specs and plans, and the README.md files in the folders above it), through
// `additionalContext`. It only reports: it never edits, never blocks the
// tool, and stays silent outside repos that follow the docs convention. Each doc is
// reported once per session, so repeated edits to one package do not repeat the reminder.
package hook

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"docs-impact/internal/impact"
)

// input is the part of the PostToolUse payload the hook reads.
type input struct {
	SessionID string `json:"session_id"`
	Cwd       string `json:"cwd"`
	ToolInput struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
	} `json:"tool_input"`
}

type output struct {
	HookSpecificOutput specificOutput `json:"hookSpecificOutput"`
}

type specificOutput struct {
	HookEventName     string `json:"hookEventName"`
	AdditionalContext string `json:"additionalContext"`
}

// Run reads one PostToolUse payload from r and, when the edited file is covered by
// living docs not yet reported in this session, writes the hook's JSON output to w.
// It writes nothing when there is nothing to report. stateDir holds the per-session
// record of reported docs; an empty stateDir turns that record off.
func Run(r io.Reader, w io.Writer, stateDir string) error {
	var in input
	if err := json.NewDecoder(r).Decode(&in); err != nil {
		return fmt.Errorf("hook: decode input: %w", err)
	}

	file := in.ToolInput.FilePath
	if file == "" {
		file = in.ToolInput.NotebookPath
	}
	if file == "" {
		return nil // the tool did not touch a file
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(in.Cwd, file)
	}

	root, err := impact.FindRoot(filepath.Dir(file))
	if errors.Is(err, impact.ErrNoDocsRoot) {
		return nil // not a docs-convention repo: nothing to check
	}
	if err != nil {
		return fmt.Errorf("hook: %w", err)
	}
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return fmt.Errorf("hook: path of %s relative to %s: %w", file, root, err)
	}

	changed := []string{filepath.ToSlash(rel)}
	docs, err := impact.LoadLivingDocs(root)
	if err != nil {
		return fmt.Errorf("hook: %w", err)
	}
	readmes, err := impact.ReadmeDocs(root, changed)
	if err != nil {
		return fmt.Errorf("hook: %w", err)
	}
	report := impact.Match(append(docs, readmes...), changed)
	if len(report.Hits) == 0 {
		return nil
	}

	state := newSessionState(stateDir, in.SessionID)
	fresh, err := state.unreported(root, report.Hits)
	if err != nil {
		return fmt.Errorf("hook: %w", err)
	}
	if len(fresh) == 0 {
		return nil
	}

	out := output{HookSpecificOutput: specificOutput{
		HookEventName:     "PostToolUse",
		AdditionalContext: message(root, filepath.ToSlash(rel), fresh),
	}}
	if err := json.NewEncoder(w).Encode(out); err != nil {
		return fmt.Errorf("hook: write output: %w", err)
	}
	if err := state.markReported(root, fresh); err != nil {
		return fmt.Errorf("hook: %w", err)
	}
	return nil
}

func message(root, file string, hits []impact.Hit) string {
	var b strings.Builder
	fmt.Fprintf(&b, "docs-impact: you changed %s. These living docs describe it:\n", file)
	for _, hit := range hits {
		fmt.Fprintf(&b, "- %s (covers %s)\n", filepath.Join(root, filepath.FromSlash(hit.Doc)), hit.Pattern)
	}
	b.WriteString("If this change makes what a doc says wrong, update that doc in the same change. ")
	b.WriteString("This is a report only; each doc is listed once per session.")
	return b.String()
}
