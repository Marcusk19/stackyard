// Package compose talks to container engines through their command-line tools.
// It is the only package that knows engines differ.
package compose

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Engine is one installed way to run compose stacks.
type Engine struct {
	ID    string `json:"id"`
	Label string `json:"label"`

	cli     string   // manages containers and images: docker, podman, nerdctl
	compose []string // runs stacks

	// v2 marks the official Compose v2 tool, whichever CLI launched it. Other
	// tools only get flags that every implementation shares.
	v2 bool

	json bool // knows "--progress json"
}

var candidates = []Engine{
	{ID: "docker", Label: "Docker", cli: "docker", compose: []string{"docker", "compose"}},
	{ID: "docker-compose", Label: "docker-compose", cli: "docker", compose: []string{"docker-compose"}},
	{ID: "podman", Label: "Podman", cli: "podman", compose: []string{"podman", "compose"}},
	{ID: "nerdctl", Label: "nerdctl", cli: "nerdctl", compose: []string{"nerdctl", "compose"}},
}

// Detect returns the engines installed on this machine, in order of preference.
func Detect(ctx context.Context) []Engine {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	found := make([]*Engine, len(candidates))
	var wg sync.WaitGroup
	for i, e := range candidates {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := exec.LookPath(e.cli); err != nil {
				return
			}
			out, err := output(ctx, "", nil, append(e.compose, "version")...)
			if err != nil {
				return
			}
			e.v2 = strings.Contains(string(out), "Docker Compose version")
			e.json = e.v2 && reportsJSON(string(out))
			if e.ID == "podman" && !e.v2 {
				log.Print("Podman is not offered: \"podman compose\" runs podman-compose here, which Stackyard does not support. Install docker-compose and restart.")
				return
			}
			found[i] = &e
		}()
	}
	wg.Wait()

	var engines []Engine
	for _, e := range found {
		// Standalone docker-compose only matters without the docker plugin.
		if e == nil || (e.ID == "docker-compose" && found[0] != nil) {
			continue
		}
		engines = append(engines, *e)
	}
	return engines
}

// command builds a process with a clean compose environment. Variables that
// would silently point every stack at one project are dropped.
func command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	podman := strings.HasPrefix(args[0], "podman")
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		// podman compose would follow these to Docker, while podman does not.
		if podman && (k == "DOCKER_HOST" || k == "DOCKER_CONTEXT") {
			continue
		}
		switch k {
		case "COMPOSE_PROJECT_NAME", "COMPOSE_FILE", "COMPOSE_PROFILES", "COMPOSE_ENV_FILES", "STACKYARD_PASSWORD", "PWD":
		default:
			cmd.Env = append(cmd.Env, kv)
		}
	}
	if dir != "" {
		cmd.Env = append(cmd.Env, "PWD="+dir)
	}
	cmd.Env = append(cmd.Env, "PODMAN_COMPOSE_WARNING_LOGS=false", "NO_COLOR=1")
	// Own process group: Ctrl-C on the server must not kill a deploy halfway,
	// and stopping a job has to reach the plugin processes underneath.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
	cmd.WaitDelay = 10 * time.Second
	return cmd
}

// output runs a read-only command and turns stderr into the error message.
func output(ctx context.Context, dir string, stdin []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return outputUntilDone(ctx, dir, stdin, args...)
}

// outputUntilDone is output for slow commands: only ctx limits how long it takes.
func outputUntilDone(ctx context.Context, dir string, stdin []byte, args ...string) ([]byte, error) {
	cmd := command(ctx, dir, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	err := cmd.Run()
	if err == nil {
		return stdout.Bytes(), nil
	}
	if ctx.Err() != nil {
		return stdout.Bytes(), fmt.Errorf("%s: %w", args[0], ctx.Err())
	}
	if msg := strings.TrimSpace(stderr.String()); msg != "" {
		return stdout.Bytes(), cliError{msg, err}
	}
	return stdout.Bytes(), fmt.Errorf("%s: %w", strings.Join(args[:min(2, len(args))], " "), err)
}

// cliError reads as what the tool said, and still unwraps to its exit code.
type cliError struct {
	msg string
	err error
}

func (e cliError) Error() string { return e.msg }
func (e cliError) Unwrap() error { return e.err }
