package workspace

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReadChecksFindsTheProfileUpToTheGitRoot(t *testing.T) {
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, ChecksFile), `{"checks": [
		{"name": "test", "command": "go test -tags slow ./...", "timeout": 600, "paths": ["*.go", "go.mod"]},
		{"name": "web", "command": "npm test", "dir": "web", "paths": ["web/**"]},
		{"name": "lint", "command": "make lint"}
	]}`)

	profile := ReadChecks(filepath.Join(repo, "internal", "pkg"))

	if profile.Err != "" || profile.Dir != repo || len(profile.Checks) != 3 {
		t.Fatalf("profile = %+v", profile)
	}
	if web := profile.Checks[1]; web.Dir != filepath.Join(repo, "web") {
		t.Fatalf("web check runs in %q", web.Dir)
	}
	for path, want := range map[string][]string{
		"internal/pkg/a.go": {"test", "lint"},
		"go.mod":            {"test", "lint"},
		"web/src/app.ts":    {"web", "lint"},
		"README.md":         nil,
		"web/README.md":     {"web"},
		"../elsewhere.go":   nil,
	} {
		if got := profile.Covering(filepath.Join(repo, path)); !slices.Equal(got, want) {
			t.Errorf("%s is covered by %v, want %v", path, got, want)
		}
	}
}

func TestReadChecksStopsAtTheGitRoot(t *testing.T) {
	outer := t.TempDir()
	writeFile(t, filepath.Join(outer, ChecksFile), `{"checks": [{"name": "test", "command": "make test"}]}`)
	repo := filepath.Join(outer, "repo")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	if profile := ReadChecks(repo); profile.Path != "" {
		t.Fatalf("profile = %+v, want none above the repository", profile)
	}
}

func TestReadChecksIsStrict(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"unknown key":      {`{"checks": [{"name": "test", "command": "make", "cwd": "x"}]}`, "unknown field"},
		"no checks":        {`{"checks": []}`, "declares no check"},
		"name twice":       {`{"checks": [{"name": "t", "command": "a"}, {"name": "t", "command": "b"}]}`, "used twice"},
		"bad name":         {`{"checks": [{"name": "go test", "command": "go test"}]}`, "name"},
		"empty command":    {`{"checks": [{"name": "t", "command": " "}]}`, "command is empty"},
		"not bash":         {`{"checks": [{"name": "t", "command": "go test )"}]}`, "not a bash command line"},
		"outside":          {`{"checks": [{"name": "t", "command": "make", "dir": "../other"}]}`, "inside the project"},
		"absolute dir":     {`{"checks": [{"name": "t", "command": "make", "dir": "/etc"}]}`, "inside the project"},
		"timeout":          {`{"checks": [{"name": "t", "command": "make", "timeout": 7200}]}`, "timeout"},
		"empty pattern":    {`{"checks": [{"name": "t", "command": "make", "paths": [""]}]}`, "empty pattern"},
		"trailing content": {`{"checks": [{"name": "t", "command": "make"}]} {}`, "after the JSON"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, ChecksFile), tc.body)

			profile := ReadChecks(dir)

			if len(profile.Checks) != 0 || !strings.Contains(profile.Err, tc.want) {
				t.Fatalf("profile = %+v, want an error with %q", profile, tc.want)
			}
		})
	}
}
