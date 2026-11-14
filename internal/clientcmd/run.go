package clientcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	tuiruntime "github.com/Suren878/matrixclaw/clients/terminal/chat/runtime"
	terminalsetup "github.com/Suren878/matrixclaw/clients/terminal/setup"
	"github.com/Suren878/matrixclaw/clients/terminal/terminalrender"
	"github.com/Suren878/matrixclaw/internal/daemonclient"
	appsetup "github.com/Suren878/matrixclaw/internal/setup"
)

type IO struct {
	Stdout io.Writer
	Stderr io.Writer
}

var (
	newSetupService = appsetup.NewDefaultService
	openSetupUI     = terminalsetup.Run
	openTUI         = tuiruntime.Run
	ensureDaemon    = func(ctx context.Context, service *appsetup.Service) (appsetup.DaemonSummary, error) {
		return service.EnsureDaemonContext(ctx)
	}
	restartService = func(ctx context.Context, service *appsetup.Service) (appsetup.DaemonSummary, error) {
		return service.RestartDaemonContext(ctx)
	}
	stopService = func(ctx context.Context, service *appsetup.Service) (appsetup.DaemonSummary, error) {
		return service.StopDaemonContext(ctx)
	}
	readServiceLogs = defaultReadServiceLogs
	newDaemonClient = func(baseURL string) *daemonclient.Client {
		return daemonclient.New(baseURL, "doctor", "local")
	}
)

func configuredDaemonClient(cfg appsetup.Config) *daemonclient.Client {
	return newDaemonClient(daemonclient.BaseURL(cfg.Daemon.HTTPAddr)).WithAPIToken(cfg.Daemon.APIToken)
}

func Run(io IO, binaryName string, args []string) int {
	terminalrender.Configure()

	stdout := io.Stdout
	stderr := io.Stderr

	service, err := newSetupService()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: setup service: %v\n", binaryName, err)
		return 1
	}

	command := ""
	if len(args) > 0 {
		command = args[0]
	}

	switch command {
	case "":
		return runDefaultCommand(stdout, stderr, binaryName, service)
	case "setup":
		if len(args) > 1 && isHelpArg(args[1]) {
			printSetupUsage(stdout, binaryName)
			return 0
		}
		return runSetupCommand(stdout, stderr, binaryName, service)
	case "status":
		return runStatusCommand(stdout, stderr, binaryName, service)
	case "version":
		return runVersionCommand(stdout, binaryName, service)
	case "update":
		return runUpdateCommand(stdout, stderr, binaryName, args[1:])
	case "doctor":
		return runDoctorCommand(stdout, stderr, binaryName, service)
	case "service":
		return runServiceCommand(stdout, stderr, binaryName, service, args[1:])
	case "providers":
		return runProvidersCommand(stdout, stderr, binaryName, service, args[1:])
	case "agents":
		return runAgentsCommand(stdout, stderr, binaryName, service, args[1:])
	case "mcp":
		return runMCPCommand(stdout, stderr, binaryName, service, args[1:])
	case "skills":
		return runSkillsCommand(stdout, stderr, binaryName, service, args[1:])
	case "eval":
		return runEvalCommand(stdout, stderr, binaryName, service, args[1:])
	case "tui":
		return runTUICommand(stdout, stderr, binaryName, service, args[1:])
	case "help", "-h", "--help":
		printUsage(stdout, binaryName)
		return 0
	default:
		printUsage(stdout, binaryName)
		return 2
	}
}

func printSetupUsage(w io.Writer, binaryName string) {
	_, _ = fmt.Fprintln(w, "Usage:")
	_, _ = fmt.Fprintf(w, "  %s setup  Open the setup UI\n", binaryName)
}

func runDefaultCommand(stdout io.Writer, stderr io.Writer, binaryName string, service *appsetup.Service) int {
	configured, err := service.IsConfigured()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: setup: %v\n", binaryName, err)
		return 1
	}
	if !configured {
		return runSetupCommand(stdout, stderr, binaryName, service)
	}
	return runTUICommand(stdout, stderr, binaryName, service, nil)
}

func runSetupCommand(stdout io.Writer, stderr io.Writer, binaryName string, service *appsetup.Service) int {
	result, err := openSetupUI(context.Background(), service)
	if errors.Is(err, terminalsetup.ErrAborted) {
		return 130
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: setup: %v\n", binaryName, err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "%s: wrote setup to %s\n", binaryName, result.Path)
	return 0
}

func printUsage(w io.Writer, binaryName string) {
	_, _ = fmt.Fprintln(w, "Usage:")
	_, _ = fmt.Fprintf(w, "  %s                  Open TUI when configured, otherwise setup\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s setup            Open the setup UI\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s status           Print setup and matrixclaw service state\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s doctor           Diagnose setup, daemon, and provider registry\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s version          Print client and daemon version\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s update           Check for and install newer releases\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s service status   Print matrixclaw service state\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s service restart  Restart matrixclaw service\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s service stop     Stop matrixclaw service\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s service logs     Print recent matrixclaw service logs\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s providers        List setup provider catalog\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s providers login openai-codex\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s providers verify Verify configured provider model access\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s agents           List external agent runtimes\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s agents start     Create an external agent session\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s mcp serve        Run a stdio MCP server proxying matrixclaw tools\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s skills           Manage Matrixclaw skills\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s eval run SUITE   Measure the agent on a task suite (isolated daemon)\n", binaryName)
	_, _ = fmt.Fprintf(w, "  %s tui [WORKDIR]    Open terminal chat for the current or given directory\n", binaryName)
}

// resolveWorkingDir returns the absolute directory value names, or the
// current directory when value is empty.
func resolveWorkingDir(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return os.Getwd()
	}
	abs, err := filepath.Abs(filepath.Clean(value))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("WORKDIR is not a directory: %s", abs)
	}
	return abs, nil
}
