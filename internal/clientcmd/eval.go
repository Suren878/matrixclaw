package clientcmd

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Suren878/matrixclaw/internal/evals"
	appsetup "github.com/Suren878/matrixclaw/internal/setup"
)

func runEvalCommand(stdout io.Writer, stderr io.Writer, binaryName string, service *appsetup.Service, args []string) int {
	subcommand := ""
	if len(args) > 0 {
		subcommand = strings.TrimSpace(args[0])
	}
	switch subcommand {
	case "run":
		return runEvalRunCommand(stdout, stderr, binaryName, service, args[1:])
	case "report":
		return runEvalReportCommand(stdout, stderr, binaryName, args[1:])
	case "help", "-h", "--help":
		printEvalUsage(stdout, binaryName)
		return 0
	default:
		printEvalUsage(stderr, binaryName)
		return 2
	}
}

func runEvalRunCommand(stdout io.Writer, stderr io.Writer, binaryName string, service *appsetup.Service, args []string) int {
	flags := flag.NewFlagSet("eval run", flag.ContinueOnError)
	flags.SetOutput(stderr)
	providerID := flags.String("provider", "", "provider ID (default: the active provider)")
	modelID := flags.String("model", "", "model ID (default: the provider's model)")
	label := flags.String("label", "", "name of this run in reports (default: provider/model)")
	out := flags.String("out", "", "result file (default: eval-<time>.json)")
	timeout := flags.Duration("timeout", 15*time.Minute, "time limit of one task's run")
	jobs := flags.Int("jobs", 1, "tasks run at once")
	daemonBin := flags.String("daemon", "", "matrixclawd to evaluate (default: the one next to this binary)")
	keep := flags.Bool("keep", false, "keep the scratch directory with workspaces, database and log")
	flags.Usage = func() {
		printEvalUsage(stderr, binaryName)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() < 1 {
		flags.Usage()
		return 2
	}
	tasks, err := evals.LoadSuite(flags.Arg(0), flags.Args()[1:])
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: eval: %v\n", binaryName, err)
		return 1
	}
	cfg, err := service.Load()
	if err != nil {
		return handleSetupReadError(stderr, binaryName, service, "eval", err)
	}
	provider, ok := cfg.Provider(cmp.Or(*providerID, cfg.ActiveProviderID))
	if !ok {
		_, _ = fmt.Fprintf(stderr, "%s: eval: provider %q is not configured in %s\n", binaryName, cmp.Or(*providerID, cfg.ActiveProviderID), service.Path())
		return 1
	}
	model := cmp.Or(*modelID, provider.Effective().Model)
	if model == "" {
		_, _ = fmt.Fprintf(stderr, "%s: eval: provider %s has no model; pass --model\n", binaryName, provider.ID)
		return 1
	}
	binary, err := evalDaemonBinary(*daemonBin)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: eval: %v\n", binaryName, err)
		return 1
	}
	// The provider's key may live in daemon.env; the eval daemon inherits it.
	if err := appsetup.ImportDaemonEnvironmentFile(service.Path(), appsetup.Config{Providers: []appsetup.ProviderConfig{provider}}); err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: eval: %v\n", binaryName, err)
		return 1
	}
	dir, err := os.MkdirTemp("", "matrixclaw-eval-")
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: eval: %v\n", binaryName, err)
		return 1
	}
	if *keep {
		_, _ = fmt.Fprintf(stdout, "scratch directory: %s\n", dir)
	} else {
		defer func() { _ = os.RemoveAll(dir) }()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	_, _ = fmt.Fprintf(stdout, "%d tasks, %s/%s, daemon %s\n", len(tasks), provider.ID, model, binary)
	result, err := evals.Run(ctx, evals.Options{
		Suite:    flags.Arg(0),
		Tasks:    tasks,
		Daemon:   evals.DaemonConfig{Binary: binary, Dir: dir, Provider: provider, Timezone: cfg.Daemon.Timezone},
		Model:    model,
		Label:    *label,
		Timeout:  *timeout,
		Jobs:     *jobs,
		Progress: stdout,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: eval: %v\n", binaryName, err)
		return 1
	}
	path := cmp.Or(*out, "eval-"+result.StartedAt.Format("20060102-150405")+".json")
	if err := evals.WriteResult(path, result); err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: eval: %v\n", binaryName, err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout)
	evals.WriteTasks(stdout, result)
	_, _ = fmt.Fprintln(stdout)
	evals.WriteSummary(stdout, []evals.Result{result})
	_, _ = fmt.Fprintf(stdout, "\nresult: %s\n", path)
	return 0
}

func runEvalReportCommand(stdout io.Writer, stderr io.Writer, binaryName string, args []string) int {
	if len(args) == 0 {
		printEvalUsage(stderr, binaryName)
		return 2
	}
	results := make([]evals.Result, 0, len(args))
	for _, path := range args {
		result, err := evals.ReadResult(path)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: eval report: %v\n", binaryName, err)
			return 1
		}
		results = append(results, result)
	}
	evals.WriteSummary(stdout, results)
	_, _ = fmt.Fprintln(stdout)
	evals.WriteComparison(stdout, results)
	return 0
}

// evalDaemonBinary is the --daemon value, else the matrixclawd next to this
// binary; never one from PATH, which may be another build than the one meant.
func evalDaemonBinary(value string) (string, error) {
	if value != "" {
		return filepath.Abs(value)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	sibling := filepath.Join(filepath.Dir(exe), "matrixclawd")
	if _, err := os.Stat(sibling); err != nil {
		return "", fmt.Errorf("no matrixclawd next to %s: build both binaries into one directory or pass --daemon", exe)
	}
	return sibling, nil
}

func printEvalUsage(w io.Writer, binaryName string) {
	_, _ = fmt.Fprintln(w, "Usage:")
	_, _ = fmt.Fprintf(w, "  %s eval run [flags] SUITE [TASK...]  Run a suite's tasks on an isolated daemon\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s eval report RESULT.json...       Compare result files per run\n", binaryName)
}
