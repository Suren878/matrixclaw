package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Suren878/matrixclaw/internal/glob"
	"mvdan.cc/sh/v3/syntax"
)

// ChecksFile is where a project declares the commands that verify a change,
// relative to the project's directory.
const ChecksFile = ".matrixclaw/checks.json"

const (
	maxChecks       = 20
	maxCheckTimeout = 3600
	maxChecksBytes  = 64 << 10
)

var checkName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,39}$`)

// Check is one declared command. Dir is where it runs: relative to the project
// in the file, absolute once read. Timeout is in seconds (0: bash's default).
// Paths are the files it covers; none means every file but docs.
type Check struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Dir     string   `json:"dir,omitempty"`
	Timeout int      `json:"timeout,omitempty"`
	Paths   []string `json:"paths,omitempty"`
}

// Checks is a project's checks file as a run reads it: Dir is the project
// directory holding it (symlinks resolved). Err says why an invalid file
// declares nothing.
type Checks struct {
	Path   string
	Dir    string
	Checks []Check
	Err    string
}

// ReadChecks reads the nearest ChecksFile from workingDir up to its git root;
// the zero Checks when there is none.
func ReadChecks(workingDir string) Checks {
	path := ProjectPath(workingDir, ChecksFile, false)
	if path == "" {
		return Checks{}
	}
	dir := filepath.Dir(filepath.Dir(path))
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	profile := Checks{Path: path, Dir: dir}
	checks, err := readChecksFile(path, dir)
	if err != nil {
		profile.Err = err.Error()
		return profile
	}
	profile.Checks = checks
	return profile
}

func readChecksFile(path, dir string) ([]Check, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxChecksBytes {
		return nil, fmt.Errorf("larger than %d KiB", maxChecksBytes>>10)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var file struct {
		Checks []Check `json:"checks"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&file); err != nil {
		return nil, err
	}
	if decoder.More() {
		return nil, errors.New("text after the JSON object")
	}
	if len(file.Checks) == 0 {
		return nil, errors.New("checks: declares no check")
	}
	if len(file.Checks) > maxChecks {
		return nil, fmt.Errorf("checks: more than %d", maxChecks)
	}
	seen := map[string]bool{}
	var problems []error
	for i := range file.Checks {
		check := &file.Checks[i]
		if err := check.resolve(dir); err != nil {
			problems = append(problems, fmt.Errorf("checks[%d]: %w", i, err))
		} else if seen[check.Name] {
			problems = append(problems, fmt.Errorf("checks[%d]: name %q is used twice", i, check.Name))
		}
		seen[check.Name] = true
	}
	return file.Checks, errors.Join(problems...)
}

// resolve validates a check as written and makes its Dir absolute under dir.
func (c *Check) resolve(dir string) error {
	switch {
	case !checkName.MatchString(c.Name):
		return fmt.Errorf("name %q: letters, digits, '.', '_' and '-', at most 40", c.Name)
	case strings.TrimSpace(c.Command) == "":
		return errors.New("command is empty")
	case !parses(c.Command):
		return fmt.Errorf("command %q is not a bash command line", c.Command)
	case c.Timeout < 0 || c.Timeout > maxCheckTimeout:
		return fmt.Errorf("timeout: seconds from 0 to %d", maxCheckTimeout)
	}
	rel := filepath.Clean(filepath.FromSlash(c.Dir))
	if filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("dir %q: a directory inside the project", c.Dir)
	}
	for _, pattern := range c.Paths {
		if strings.TrimSpace(pattern) == "" {
			return errors.New("paths: an empty pattern")
		}
	}
	c.Command = strings.TrimSpace(c.Command)
	c.Dir = filepath.Join(dir, rel)
	return nil
}

// Names lists the declared checks by name.
func (c Checks) Names() []string {
	names := make([]string, 0, len(c.Checks))
	for _, check := range c.Checks {
		names = append(names, check.Name)
	}
	return names
}

func parses(command string) bool {
	_, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	return err == nil
}

// Covering names the checks that cover the file at path (absolute, symlinks
// resolved); a file outside the project is covered by none.
func (c Checks) Covering(path string) []string {
	rel, err := filepath.Rel(c.Dir, filepath.Clean(path))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil
	}
	rel = filepath.ToSlash(rel)
	var names []string
	for _, check := range c.Checks {
		if check.covers(rel) {
			names = append(names, check.Name)
		}
	}
	return names
}

func (c Check) covers(rel string) bool {
	if len(c.Paths) == 0 {
		return !IsDoc(rel)
	}
	for _, pattern := range c.Paths {
		if glob.CompileFilter(pattern).Match(rel) {
			return true
		}
	}
	return false
}

// docExtensions name files whose changes need no build or test run.
var docExtensions = map[string]bool{".md": true, ".markdown": true, ".mdx": true, ".txt": true, ".rst": true, ".adoc": true}

// IsDoc reports whether path names a documentation file by its extension.
func IsDoc(path string) bool {
	return docExtensions[strings.ToLower(filepath.Ext(path))]
}
