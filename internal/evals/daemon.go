package evals

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Suren878/matrixclaw/internal/daemonclient"
	"github.com/Suren878/matrixclaw/internal/procsup"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/setup"
	"github.com/Suren878/matrixclaw/internal/version"
)

const (
	daemonStartTimeout = 30 * time.Second
	daemonStopTimeout  = time.Minute
)

// DaemonConfig is an isolated daemon: Binary runs with a setup.json, database
// and log of its own in Dir, knowing Provider only.
type DaemonConfig struct {
	Binary   string
	Dir      string
	Provider setup.ProviderConfig
	Timezone string
}

// Daemon is a running isolated daemon.
type Daemon struct {
	Client  *daemonclient.Client
	Version version.Info
	cmd     *exec.Cmd
	exited  chan error
}

// StartDaemon writes the scratch setup (free loopback port, Telegram and
// skills off) and starts the daemon on it, returning once it answers.
func StartDaemon(ctx context.Context, cfg DaemonConfig) (*Daemon, error) {
	if cfg.Provider.Effective().Type == providers.TypeOpenAICodex {
		return nil, errors.New("openai-codex keeps its sign-in in the live install's state, which an eval daemon must not use; pick a provider with an API key")
	}
	addr, err := freeLoopbackAddr()
	if err != nil {
		return nil, err
	}
	token := make([]byte, 24)
	if _, err := rand.Read(token); err != nil {
		return nil, err
	}
	skillsOff := false
	scratch := setup.Config{
		Version:          setup.CurrentVersion,
		ActiveProviderID: cfg.Provider.ID,
		Providers:        []setup.ProviderConfig{cfg.Provider},
		Daemon: setup.DaemonConfig{
			HTTPAddr: addr,
			DBPath:   filepath.Join(cfg.Dir, "data", "matrixclaw.db"),
			Timezone: cfg.Timezone,
			APIToken: hex.EncodeToString(token),
		},
		Modules: setup.ModulesConfig{Skills: setup.SkillsConfig{Enabled: &skillsOff}},
	}
	if err := scratch.Validate(); err != nil {
		return nil, fmt.Errorf("scratch setup: %w", err)
	}
	setupPath := filepath.Join(cfg.Dir, "setup.json")
	if err := setup.NewFileStore(setupPath).Save(scratch); err != nil {
		return nil, err
	}
	logPath := filepath.Join(cfg.Dir, "matrixclawd.log")
	logFile, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	defer func() { _ = logFile.Close() }()

	cmd := exec.Command(cfg.Binary)
	cmd.Env = append(isolatedEnv(os.Environ()), "MATRIXCLAW_SETUP_PATH="+setupPath)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	procsup.Prepare(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", cfg.Binary, err)
	}
	daemon := &Daemon{
		Client: daemonclient.New(daemonclient.BaseURL(addr), "eval", "eval").WithAPIToken(scratch.Daemon.APIToken),
		cmd:    cmd,
		exited: make(chan error, 1),
	}
	go func() { daemon.exited <- cmd.Wait() }()
	if err := daemon.waitHealthy(ctx); err != nil {
		_ = daemon.Stop()
		return nil, fmt.Errorf("%w (log: %s)", err, logPath)
	}
	return daemon, nil
}

func (d *Daemon) waitHealthy(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, daemonStartTimeout)
	defer cancel()
	for {
		health, err := d.Client.Health(ctx)
		if err == nil && health.OK {
			d.Version = health.Version
			return nil
		}
		select {
		case err := <-d.exited:
			d.exited <- err
			return fmt.Errorf("matrixclawd exited at start: %w", err)
		case <-ctx.Done():
			return fmt.Errorf("matrixclawd did not answer within %s", daemonStartTimeout)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// Stop ends the daemon with SIGTERM, killing it when it does not exit in time.
func (d *Daemon) Stop() error {
	_ = d.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-d.exited:
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return fmt.Errorf("matrixclawd: %w", err)
		}
		return nil
	case <-time.After(daemonStopTimeout):
		_ = d.cmd.Process.Kill()
		return fmt.Errorf("matrixclawd did not stop within %s and was killed", daemonStopTimeout)
	}
}

func freeLoopbackAddr() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().String(), nil
}

// isolatedEnv drops the MATRIXCLAW_ variables, which would point a daemon or
// check at the live install.
func isolatedEnv(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, entry := range environ {
		if !strings.HasPrefix(entry, "MATRIXCLAW_") {
			out = append(out, entry)
		}
	}
	return out
}
