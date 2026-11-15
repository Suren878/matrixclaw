package agent

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Suren878/matrixclaw/internal/tools"
	"github.com/Suren878/matrixclaw/internal/workspace"
	"mvdan.cc/sh/v3/syntax"
)

// The built-in tools the verification check watches: bash runs checks, and the
// edit tools change files.
const bashTool = "bash"

var editTools = map[string]bool{"write": true, "edit": true, "multiedit": true, "apply_patch": true}

// observe records a finished call for the loop guard and the verification check.
func (r *run) observe(req callRequest, result tools.Result) {
	r.state.observeCall(req.name, req.args, result)
	if len(r.task.Checks.Checks) > 0 {
		r.state.observeDeclared(r.task.Checks, req, result)
	} else {
		r.state.observeChange(req.name, req.args, result)
	}
}

// observeDeclared tracks the project's declared checks: a successful change
// makes the checks covering its files pending (a bash command that may write
// files, every check), and a successful foreground bash command that ran a
// declared command clears that check.
func (s *RunState) observeDeclared(profile workspace.Checks, req callRequest, result tools.Result) {
	succeeded := ToolResultStatus(result) == tools.ResultStatusSuccess
	if editTools[req.name] {
		if !succeeded {
			return
		}
		paths := changedFiles(req, result)
		if len(paths) == 0 {
			s.pend(profile.Names()...)
		}
		for _, path := range paths {
			s.pend(profile.Covering(path)...)
		}
		return
	}
	var params tools.BashParams
	if req.name != bashTool || json.Unmarshal(req.args, &params) != nil {
		return
	}
	meta, _ := result.Metadata.(tools.BashResponseMetadata)
	if succeeded && !params.RunInBackground && !meta.Background {
		if ran := ranChecks(profile.Checks, params.Command, cmp.Or(meta.WorkingDirectory, req.workingDir)); len(ran) > 0 {
			s.Pending = slices.DeleteFunc(s.Pending, func(name string) bool { return slices.Contains(ran, name) })
			return
		}
	}
	if _, writes := shellEffect(params.Command); writes {
		s.pend(profile.Names()...)
	}
}

// pend adds checks to the pending ones, each once.
func (s *RunState) pend(names ...string) {
	for _, name := range names {
		if !slices.Contains(s.Pending, name) {
			s.Pending = append(s.Pending, name)
		}
	}
}

// changedFiles are the files a successful edit call changed, symlinks
// resolved, from its result or else its file_path; none when unknown.
func changedFiles(req callRequest, result tools.Result) []string {
	switch change := result.Metadata.(type) {
	case tools.FileChange:
		return []string{change.Path}
	case tools.PatchChange:
		var paths []string
		for _, file := range change.Files {
			paths = append(paths, file.Path)
			if file.MovedFrom != "" {
				paths = append(paths, file.MovedFrom)
			}
		}
		return paths
	}
	var params struct {
		FilePath string `json:"file_path"`
	}
	if json.Unmarshal(req.args, &params) != nil || params.FilePath == "" {
		return nil
	}
	path := params.FilePath
	if !filepath.IsAbs(path) {
		path = filepath.Join(req.workingDir, path)
	}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		path = filepath.Join(dir, filepath.Base(path))
	}
	return []string{path}
}

// ranChecks names the declared checks a command line ran: a check's command,
// as written and from its directory, among the && chain whose success the
// line's exit status shows.
func ranChecks(checks []workspace.Check, line, dir string) []string {
	steps := chainSteps(line, dir)
	var ran []string
	for _, check := range checks {
		want := chainSteps(check.Command, check.Dir)
		for i := 0; len(want) > 0 && i+len(want) <= len(steps); i++ {
			if slices.EqualFunc(steps[i:i+len(want)], want, sameStep) {
				ran = append(ran, check.Name)
				break
			}
		}
	}
	return ran
}

// step is one command of a line and the directory it runs in ("" unknown).
type step struct{ dir, text string }

func sameStep(a, b step) bool {
	return a.text == b.text && a.dir != "" && (a.dir == b.dir || realPath(a.dir) == realPath(b.dir))
}

func realPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// chainSteps lists the commands whose success a line's exit status 0 shows:
// the && chain of its last statement, each with the directory the cd commands
// before it moved to from dir. Output redirections are left out of the text.
func chainSteps(line, dir string) []step {
	file, err := syntax.NewParser().Parse(strings.NewReader(line), "")
	if err != nil || len(file.Stmts) == 0 {
		return nil
	}
	var steps []step
	for i, stmt := range file.Stmts {
		if stmt.Background || stmt.Coprocess {
			if i == len(file.Stmts)-1 {
				return nil
			}
			continue
		}
		for _, leaf := range andChain(stmt) {
			if target, ok := cdTarget(leaf); ok {
				dir = changeDir(dir, target)
			} else if i == len(file.Stmts)-1 {
				steps = append(steps, step{dir: dir, text: stmtText(leaf)})
			}
		}
	}
	return steps
}

// andChain splits a statement into the commands of its && chain.
func andChain(stmt *syntax.Stmt) []*syntax.Stmt {
	binary, ok := stmt.Cmd.(*syntax.BinaryCmd)
	if !ok || binary.Op != syntax.AndStmt || stmt.Negated || len(stmt.Redirs) > 0 {
		return []*syntax.Stmt{stmt}
	}
	return append(andChain(binary.X), andChain(binary.Y)...)
}

// cdTarget is the directory a cd command moves to; "" when it cannot be read.
func cdTarget(stmt *syntax.Stmt) (string, bool) {
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Assigns) > 0 || len(call.Args) == 0 || call.Args[0].Lit() != "cd" {
		return "", false
	}
	if len(call.Args) != 2 || !plainWord(call.Args[1]) {
		return "", true
	}
	return wordText(call.Args[1]), true
}

// plainWord reports whether a word is literal text, quoted or not.
func plainWord(word *syntax.Word) bool {
	for _, part := range word.Parts {
		switch part := part.(type) {
		case *syntax.Lit, *syntax.SglQuoted:
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				if _, ok := inner.(*syntax.Lit); !ok {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

// changeDir is where cd target moves from dir; "" when unknown.
func changeDir(dir, target string) string {
	switch {
	case dir == "" || target == "" || strings.HasPrefix(target, "-") || strings.HasPrefix(target, "~"):
		return ""
	case filepath.IsAbs(target):
		return filepath.Clean(target)
	}
	return filepath.Join(dir, target)
}

// stmtText prints a command the same way however it was spaced or commented,
// without its output redirections.
func stmtText(stmt *syntax.Stmt) string {
	bare := *stmt
	bare.Redirs = slices.DeleteFunc(slices.Clone(stmt.Redirs), func(redirect *syntax.Redirect) bool {
		switch redirect.Op {
		case syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.RdrAll, syntax.AppAll, syntax.DplOut:
			return true
		}
		return false
	})
	var text strings.Builder
	if syntax.NewPrinter().Print(&text, &bare) != nil {
		return ""
	}
	return strings.TrimSpace(text.String())
}

// observeChange is the check without a project profile: it marks the run
// unverified when a call changed files other than docs (a successful edit, or
// a bash command that may write files), and verified when a successful
// foreground bash command ran a build, test, lint or type check.
func (s *RunState) observeChange(name string, args []byte, result tools.Result) {
	succeeded := ToolResultStatus(result) == tools.ResultStatusSuccess
	if editTools[name] {
		var params struct {
			FilePath string `json:"file_path"`
		}
		if succeeded && (json.Unmarshal(args, &params) != nil || !workspace.IsDoc(params.FilePath)) {
			s.Unverified = true
		}
		return
	}
	var params tools.BashParams
	if name != bashTool || json.Unmarshal(args, &params) != nil {
		return
	}
	checks, writes := shellEffect(params.Command)
	meta, _ := result.Metadata.(tools.BashResponseMetadata)
	switch {
	case succeeded && checks && !params.RunInBackground && !meta.Background:
		s.Unverified = false
	case writes:
		s.Unverified = true
	}
}

// shellEffect reads a bash command line: whether one of its commands is a build,
// test, lint or type check, and whether one may write files.
func shellEffect(command string) (checks, writes bool) {
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		words := strings.Fields(command)
		return checkCommand(words), writeCommand(words)
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		switch node := node.(type) {
		case *syntax.CallExpr:
			words := make([]string, 0, len(node.Args))
			for _, arg := range node.Args {
				words = append(words, wordText(arg))
			}
			checks = checks || checkCommand(words)
			writes = writes || writeCommand(words)
		case *syntax.Redirect:
			writes = writes || redirectWrites(node)
		}
		return true
	})
	return checks, writes
}

// wordText is a word's plain and quoted text; expansions read as nothing.
func wordText(word *syntax.Word) string {
	var text strings.Builder
	for _, part := range word.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			text.WriteString(part.Value)
		case *syntax.SglQuoted:
			text.WriteString(part.Value)
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				if lit, ok := inner.(*syntax.Lit); ok {
					text.WriteString(lit.Value)
				}
			}
		}
	}
	return text.String()
}

// redirectWrites reports whether a redirection writes a file other than a
// device, a temporary file or a doc.
func redirectWrites(redirect *syntax.Redirect) bool {
	switch redirect.Op {
	case syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.RdrAll, syntax.AppAll:
	default:
		return false
	}
	target := wordText(redirect.Word)
	return !strings.HasPrefix(target, "/dev/") && !strings.HasPrefix(target, "/tmp/") && !workspace.IsDoc(target)
}

// commandWords drops what runs a command without being it: wrappers such as
// time or timeout and their options, env assignments and runners such as npx.
func commandWords(words []string) []string {
	for len(words) > 0 {
		switch filepath.Base(words[0]) {
		case "time", "nice", "nohup", "sudo", "command", "exec", "xvfb-run", "npx", "pnpx", "bunx":
			words = skipFlags(words[1:])
		case "timeout":
			words = skipFlags(words[1:])
			if len(words) > 0 {
				words = words[1:]
			}
		case "env":
			words = skipFlags(words[1:])
			for len(words) > 0 && strings.Contains(words[0], "=") {
				words = words[1:]
			}
		case "uv", "poetry", "pipenv", "pdm", "hatch", "bundle", "pnpm", "npm", "yarn", "bun":
			if len(words) > 1 && (words[1] == "run" && !isPackageManager(words[0]) || words[1] == "exec" || words[1] == "dlx") {
				words = skipFlags(words[2:])
				continue
			}
			return words
		default:
			return words
		}
	}
	return words
}

func isPackageManager(word string) bool {
	switch filepath.Base(word) {
	case "npm", "pnpm", "yarn", "bun":
		return true
	}
	return false
}

func skipFlags(words []string) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], "-") {
		words = words[1:]
	}
	return words
}

// subcommand is the first argument that is not a flag.
func subcommand(args []string) string {
	if args = skipFlags(args); len(args) > 0 {
		return args[0]
	}
	return ""
}

var checkTools = map[string]bool{
	"tsc": true, "vue-tsc": true, "vitest": true, "jest": true, "mocha": true, "eslint": true, "biome": true,
	"pytest": true, "py.test": true, "mypy": true, "pyright": true, "flake8": true, "pylint": true, "tox": true, "nox": true,
	"golangci-lint": true, "staticcheck": true, "rspec": true, "phpunit": true, "ctest": true, "ninja": true,
	"xcodebuild": true, "shellcheck": true,
}

// checkCommand reports whether a simple command is a build, test, lint or type check.
func checkCommand(words []string) bool {
	words = commandWords(words)
	if len(words) == 0 {
		return false
	}
	name, args := filepath.Base(words[0]), words[1:]
	sub := subcommand(args)
	switch name {
	case "go":
		return sub == "test" || sub == "build" || sub == "vet"
	case "cargo":
		return sub == "test" || sub == "build" || sub == "check" || sub == "clippy" || sub == "nextest"
	case "npm", "pnpm", "yarn", "bun":
		if sub == "run" || sub == "run-script" {
			sub = subcommand(args[slices.Index(args, sub)+1:])
		}
		return checkScript(sub)
	case "ruff":
		return sub == "check"
	case "python", "python3":
		module := ""
		if i := slices.Index(args, "-m"); i >= 0 && i+1 < len(args) {
			module = args[i+1]
		}
		return module == "pytest" || module == "unittest" || module == "mypy" || module == "compileall"
	case "make", "gmake", "just", "task":
		return sub == "" || checkScript(sub) || sub == "all" || sub == "ci" || sub == "verify"
	case "mvn", "mvnw":
		return slices.ContainsFunc(args, func(arg string) bool { return arg == "test" || arg == "verify" || arg == "package" || arg == "compile" })
	case "gradle", "gradlew":
		return slices.ContainsFunc(args, func(arg string) bool { return arg == "test" || arg == "build" || arg == "check" })
	case "dotnet", "swift", "bazel", "bazelisk", "zig":
		return sub == "test" || sub == "build"
	case "deno":
		return sub == "test" || sub == "check" || sub == "lint"
	case "mix":
		return sub == "test" || sub == "compile"
	case "cmake":
		return slices.Contains(args, "--build")
	}
	return checkTools[name] || strings.Contains(words[0], "/") && strings.Contains(name, "test")
}

// checkScript reports whether a package script or make target name is a check.
func checkScript(name string) bool {
	for _, word := range []string{"test", "build", "lint", "check", "typecheck", "tsc", "vet"} {
		if strings.Contains(name, word) {
			return true
		}
	}
	return name == "t"
}

// writeCommand reports whether a simple command may change files in place.
func writeCommand(words []string) bool {
	words = commandWords(words)
	if len(words) == 0 {
		return false
	}
	name, args := filepath.Base(words[0]), words[1:]
	switch name {
	case "sed", "perl":
		return slices.ContainsFunc(args, func(arg string) bool {
			return strings.HasPrefix(arg, "--in-place") || strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.Contains(arg, "i")
		})
	case "tee":
		return slices.ContainsFunc(args, func(arg string) bool { return !strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "/dev/") })
	case "patch", "mv", "cp", "rm", "ln", "touch", "truncate":
		return true
	case "git":
		switch subcommand(args) {
		case "apply", "am", "checkout", "switch", "restore", "merge", "rebase", "cherry-pick", "revert", "pull", "reset", "stash", "mv", "rm":
			return true
		}
	}
	return false
}
