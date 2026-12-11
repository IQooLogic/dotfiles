// Package settings adds the docs-impact PostToolUse hook to a Claude Code settings file.
//
// The edit keeps everything else in the file: other keys, their order and their values.
// Only the formatting is normalised to two-space indentation. Running it twice is safe:
// a second run finds the hook and changes nothing.
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Matcher selects the tools that change files.
const Matcher = "Edit|Write|MultiEdit|NotebookEdit"

// hookTimeoutSeconds bounds one hook run. A cached `go run` takes well under a second;
// the first run after a source change compiles, which takes a few seconds.
const hookTimeoutSeconds = 30

// ErrNotObject is returned when the settings file, or its "hooks" value, is not a JSON object.
var ErrNotObject = errors.New("not a JSON object")

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9/._+-]+$`)

// Command is the hook command: `go -C <moduleDir> run ./cmd/docs-impact hook`.
// -C makes the module dir the go command's working dir, so the hook works from any
// directory; the hook reads absolute file paths from its payload, not the working dir.
func Command(goBinary, moduleDir string) string {
	return shellQuote(goBinary) + " -C " + shellQuote(moduleDir) + " run ./cmd/docs-impact hook"
}

func shellQuote(word string) string {
	if shellSafe.MatchString(word) {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// AddHook returns data with the hook added, and whether anything changed. Empty data is
// treated as an empty settings file.
func AddHook(data []byte, command string) ([]byte, bool, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("{}")
	}
	top, err := decodeObject(data)
	if err != nil {
		return nil, false, fmt.Errorf("settings: %w", err)
	}

	hooksRaw, ok := top.get("hooks")
	if !ok {
		hooksRaw = json.RawMessage("{}")
	}
	hooks, err := decodeObject(hooksRaw)
	if err != nil {
		return nil, false, fmt.Errorf("settings: hooks: %w", err)
	}

	var groups []json.RawMessage
	if raw, ok := hooks.get("PostToolUse"); ok {
		if err := json.Unmarshal(raw, &groups); err != nil {
			return nil, false, fmt.Errorf("settings: hooks.PostToolUse is not an array: %w", err)
		}
	}
	installed, err := hasDocsImpactHook(groups)
	if err != nil {
		return nil, false, err
	}
	if installed {
		return data, false, nil
	}

	group, err := encodeNoEscape(newGroup(command))
	if err != nil {
		return nil, false, fmt.Errorf("settings: encode hook: %w", err)
	}
	groupsRaw, err := encodeArray(append(groups, group))
	if err != nil {
		return nil, false, fmt.Errorf("settings: encode PostToolUse: %w", err)
	}
	hooks.set("PostToolUse", groupsRaw)

	hooksEncoded, err := hooks.encode()
	if err != nil {
		return nil, false, fmt.Errorf("settings: encode hooks: %w", err)
	}
	top.set("hooks", hooksEncoded)

	compact, err := top.encode()
	if err != nil {
		return nil, false, fmt.Errorf("settings: encode: %w", err)
	}
	var out bytes.Buffer
	if err := json.Indent(&out, compact, "", "  "); err != nil {
		return nil, false, fmt.Errorf("settings: indent: %w", err)
	}
	out.WriteByte('\n')
	return out.Bytes(), true, nil
}

type hookGroup struct {
	Matcher string      `json:"matcher"`
	Hooks   []hookEntry `json:"hooks"`
}

type hookEntry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout,omitempty"`
}

func newGroup(command string) hookGroup {
	return hookGroup{
		Matcher: Matcher,
		Hooks:   []hookEntry{{Type: "command", Command: command, Timeout: hookTimeoutSeconds}},
	}
}

// hasDocsImpactHook finds a command that runs `docs-impact ... hook`, whatever its path.
func hasDocsImpactHook(groups []json.RawMessage) (bool, error) {
	for i, raw := range groups {
		var group hookGroup
		if err := json.Unmarshal(raw, &group); err != nil {
			return false, fmt.Errorf("settings: hooks.PostToolUse[%d]: %w", i, err)
		}
		for _, entry := range group.Hooks {
			command := strings.TrimSpace(entry.Command)
			if strings.Contains(command, "docs-impact") && strings.HasSuffix(command, " hook") {
				return true, nil
			}
		}
	}
	return false, nil
}

// InstallFile adds the hook to the settings file at path, creating the file if needed.
// Before it changes an existing file it copies it to backup; backup is "" when nothing
// was backed up. The new file replaces the old one in a single rename.
func InstallFile(path, command string) (changed bool, backup string, err error) {
	data, err := os.ReadFile(path)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, "", fmt.Errorf("settings: read %s: %w", path, err)
	}

	updated, changed, err := AddHook(data, command)
	if err != nil {
		return false, "", fmt.Errorf("%s: %w", path, err)
	}
	if !changed {
		return false, "", nil
	}

	mode := fs.FileMode(0o644)
	if exists {
		info, err := os.Stat(path)
		if err != nil {
			return false, "", fmt.Errorf("settings: stat %s: %w", path, err)
		}
		mode = info.Mode().Perm()
		backup = path + ".docs-impact.bak"
		if err := os.WriteFile(backup, data, mode); err != nil {
			return false, "", fmt.Errorf("settings: write backup %s: %w", backup, err)
		}
	}
	if err := writeAtomic(path, updated, mode); err != nil {
		return false, backup, err
	}
	return true, backup, nil
}

func writeAtomic(path string, data []byte, mode fs.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("settings: create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".settings-*.json")
	if err != nil {
		return fmt.Errorf("settings: create temp file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		return cleanupTemp(tmp, tmpName, fmt.Errorf("settings: write %s: %w", tmpName, err))
	}
	if err := tmp.Chmod(mode); err != nil {
		return cleanupTemp(tmp, tmpName, fmt.Errorf("settings: chmod %s: %w", tmpName, err))
	}
	if err := tmp.Close(); err != nil {
		return cleanupTemp(nil, tmpName, fmt.Errorf("settings: close %s: %w", tmpName, err))
	}
	if err := os.Rename(tmpName, path); err != nil {
		return cleanupTemp(nil, tmpName, fmt.Errorf("settings: replace %s: %w", path, err))
	}
	return nil
}

// cleanupTemp removes a failed temp file and joins any cleanup error to cause.
func cleanupTemp(f *os.File, name string, cause error) error {
	errs := []error{cause}
	if f != nil {
		if err := f.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close temp: %w", err))
		}
	}
	if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, fmt.Errorf("remove temp: %w", err))
	}
	return errors.Join(errs...)
}

// object is a JSON object that keeps its key order and leaves values as raw bytes.
type object []field

type field struct {
	key   string
	value json.RawMessage
}

func decodeObject(data []byte) (object, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	start, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	if delim, ok := start.(json.Delim); !ok || delim != '{' {
		return nil, ErrNotObject
	}
	var obj object
	for dec.More() {
		keyToken, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("decode key: %w", err)
		}
		key, ok := keyToken.(string)
		if !ok {
			return nil, fmt.Errorf("decode: key %v is not a string", keyToken)
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, fmt.Errorf("decode %q: %w", key, err)
		}
		obj = append(obj, field{key: key, value: value})
	}
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("decode closing brace: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("decode: data after the closing brace")
	}
	return obj, nil
}

func (o object) get(key string) (json.RawMessage, bool) {
	for _, f := range o {
		if f.key == key {
			return f.value, true
		}
	}
	return nil, false
}

func (o *object) set(key string, value json.RawMessage) {
	for i := range *o {
		if (*o)[i].key == key {
			(*o)[i].value = value
			return
		}
	}
	*o = append(*o, field{key: key, value: value})
}

// encode writes the object compactly, keys in their original order. Like every encoder
// in this file it leaves <, > and & as they are: json.Marshal would rewrite them as
// < and so on inside the user's existing hook commands.
func (o object) encode() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, f := range o {
		if i > 0 {
			buf.WriteByte(',')
		}
		key, err := encodeNoEscape(f.key)
		if err != nil {
			return nil, fmt.Errorf("encode key %q: %w", f.key, err)
		}
		buf.Write(key)
		buf.WriteByte(':')
		if err := json.Compact(&buf, f.value); err != nil {
			return nil, fmt.Errorf("compact %q: %w", f.key, err)
		}
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// encodeArray writes raw elements as a compact JSON array, without escaping HTML.
func encodeArray(elements []json.RawMessage) (json.RawMessage, error) {
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, element := range elements {
		if i > 0 {
			buf.WriteByte(',')
		}
		if err := json.Compact(&buf, element); err != nil {
			return nil, fmt.Errorf("compact element %d: %w", i, err)
		}
	}
	buf.WriteByte(']')
	return buf.Bytes(), nil
}

// encodeNoEscape is json.Marshal without HTML escaping.
func encodeNoEscape[T hookGroup | string](value T) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}
	return bytes.TrimSpace(buf.Bytes()), nil
}
