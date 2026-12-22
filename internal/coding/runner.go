package coding

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"openclose/internal/paths"
	"openclose/internal/procutil"
	"openclose/internal/store"
)

var imageName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._/-]*(:[a-zA-Z0-9._-]+)?$")

func canRun(image string) bool {
	if !imageName.MatchString(image) {
		return false
	}
	_, err := exec.LookPath("docker")
	return err == nil
}

// Pin the local daemon even if Docker is configured to use a remote context.
func docker(ctx context.Context, args ...string) *exec.Cmd {
	host := "unix:///var/run/docker.sock"
	if runtime.GOOS == "windows" {
		host = "npipe:////./pipe/docker_engine"
	}
	cmd := exec.CommandContext(ctx, "docker", append([]string{"--host", host}, args...)...)
	procutil.Prepare(cmd)
	cmd.WaitDelay = time.Second
	return cmd
}

type cappedOutput struct{ strings.Builder }

func (o *cappedOutput) Write(p []byte) (int, error) {
	if room := 12000 - o.Len(); room > 0 {
		_, _ = o.Builder.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// run tests or builds a project in a container. The container gets a fresh
// copy made for this run, never the project folder itself, so nothing it does
// can change the user's files or show it what the AI may not see. name is the
// project's, for the log.
func run(ctx context.Context, log *CommandLog, name, project, image, command string) (string, error) {
	scratch, err := os.MkdirTemp(paths.Sub("files", "runs"), "run-")
	if err != nil {
		return "", errors.New("could not prepare the test run")
	}
	defer os.RemoveAll(scratch)
	dir := filepath.Join(scratch, "project")
	if err := os.Mkdir(dir, 0o700); err != nil || snapshot(project, dir) != nil {
		return "", errors.New("could not copy the project for the test run. It needs to be under 512 MB with fewer than 30,000 entries")
	}
	if strings.ContainsAny(dir, ",\"") {
		return "", errors.New("this project path cannot be mounted")
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	container := "openclose-" + store.NewID()
	// A read-only mount plus disposable scratch space prevents generated links
	// or build scripts from changing anything in the host project.
	cmd := docker(ctx, "run", "--rm", "--name", container, "--pull=never", "--network=none", "--read-only",
		"--cap-drop=ALL", "--security-opt=no-new-privileges", "--pids-limit=128", "--memory=2g", "--cpus=2",
		"--mount", "type=bind,source="+dir+",target=/project,readonly",
		"--tmpfs", "/tmp:rw,exec,nosuid,size=1g", "-e", "HOME=/tmp", "--entrypoint", "/bin/sh", image,
		"-c", `mkdir /tmp/work && cp -R /project/. /tmp/work/ && cd /tmp/work && exec /bin/sh -c "$1"`, "openclose", command)
	var out cappedOutput
	live := &output{}
	cmd.Stdout = io.MultiWriter(&out, live)
	cmd.Stderr = cmd.Stdout
	shown := log.begin(name, command, live)
	err = cmd.Run()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		shown.end("slow", 0)
	case ctx.Err() != nil:
		shown.end("stopped", 0)
	default:
		shown.end("done", cmd.ProcessState.ExitCode())
	}
	if ctx.Err() != nil {
		stop, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		_ = docker(stop, "rm", "-f", container).Run()
		return "", errors.New("command stopped or reached the 90 second limit")
	}
	const gone = "[This ran in a copy of the project that is now deleted: the user's project has nothing it made or changed, and your next command starts without it.]\n"
	if err != nil {
		return "Command failed (" + err.Error() + ")\n" + gone + out.String(), nil
	}
	return "Command passed\n" + gone + out.String(), nil
}
