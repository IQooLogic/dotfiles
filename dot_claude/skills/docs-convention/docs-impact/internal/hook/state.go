package hook

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"docs-impact/internal/impact"
)

// stateMaxAge is how long a session record is kept. Sessions rarely last a week.
const stateMaxAge = 7 * 24 * time.Hour

var unsafeSessionChars = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// sessionState records which docs were already reported in one Claude Code session.
// Each line of the file is "<root>\t<doc>".
type sessionState struct {
	file string // empty: the record is off and every doc counts as unreported
}

func newSessionState(dir, sessionID string) sessionState {
	if dir == "" || sessionID == "" {
		return sessionState{}
	}
	name := unsafeSessionChars.ReplaceAllString(sessionID, "_")
	return sessionState{file: filepath.Join(dir, name)}
}

// unreported returns the hits whose doc was not reported yet, one hit per doc.
func (s sessionState) unreported(root string, hits []impact.Hit) ([]impact.Hit, error) {
	seen, err := s.load()
	if err != nil {
		return nil, err
	}
	var fresh []impact.Hit
	for _, hit := range hits {
		key := root + "\t" + hit.Doc
		if !slices.Contains(seen, key) {
			fresh = append(fresh, hit)
			seen = append(seen, key)
		}
	}
	return fresh, nil
}

func (s sessionState) load() ([]string, error) {
	if s.file == "" {
		return nil, nil
	}
	f, err := os.Open(s.file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("session state: open %s: %w", s.file, err)
	}
	defer f.Close() //nolint:errcheck // read-only file; a close error cannot lose data

	var keys []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		keys = append(keys, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("session state: read %s: %w", s.file, err)
	}
	return keys, nil
}

func (s sessionState) markReported(root string, hits []impact.Hit) error {
	if s.file == "" {
		return nil
	}
	dir := filepath.Dir(s.file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("session state: create %s: %w", dir, err)
	}
	if err := pruneOld(dir, time.Now()); err != nil {
		return err
	}
	f, err := os.OpenFile(s.file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("session state: open %s: %w", s.file, err)
	}
	var lines strings.Builder
	for _, hit := range hits {
		lines.WriteString(root + "\t" + hit.Doc + "\n")
	}
	if _, err := f.WriteString(lines.String()); err != nil {
		closeErr := f.Close()
		return fmt.Errorf("session state: write %s: %w", s.file, errors.Join(err, closeErr))
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("session state: close %s: %w", s.file, err)
	}
	return nil
}

// pruneOld deletes session records older than stateMaxAge.
func pruneOld(dir string, now time.Time) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("session state: read %s: %w", dir, err)
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue // removed by a hook running in parallel
		}
		if err != nil {
			return fmt.Errorf("session state: stat %s: %w", entry.Name(), err)
		}
		if entry.IsDir() || now.Sub(info.ModTime()) < stateMaxAge {
			continue
		}
		err = os.Remove(filepath.Join(dir, entry.Name()))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("session state: remove %s: %w", entry.Name(), err)
		}
	}
	return nil
}
