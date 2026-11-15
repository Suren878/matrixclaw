package workspace

import (
	"os"
	"path/filepath"
	"strings"
)

// ProjectPath is the nearest rel (a directory when dir is set, else a regular
// file) from start up to the root of the git repository start is in; outside
// a repository only start is looked at. "" when there is none.
func ProjectPath(start, rel string, dir bool) string {
	if start = strings.TrimSpace(start); start == "" {
		return ""
	}
	start = filepath.Clean(start)
	top := start
	for d := start; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			top = d
			break
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	for d := start; ; d = filepath.Dir(d) {
		path := filepath.Join(d, rel)
		if info, err := os.Stat(path); err == nil && (dir && info.IsDir() || !dir && info.Mode().IsRegular()) {
			return path
		}
		if d == top || filepath.Dir(d) == d {
			return ""
		}
	}
}
