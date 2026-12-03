//go:build !windows

package proc

import (
	"io"
	"os"
	"os/exec"
	"time"
)

type Child struct {
	Process *os.Process
	cmd     *exec.Cmd
}

func StartChild(exe string, args []string, dir string, env []string, out io.Writer) (*Child, error) {
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = nil

	cmd.WaitDelay = 5 * time.Second
	ConfigureChild(cmd)
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &Child{Process: cmd.Process, cmd: cmd}, nil
}

func (c *Child) Wait() (string, error) {
	err := c.cmd.Wait()
	exit := "exited"
	if c.cmd.ProcessState != nil {
		exit = c.cmd.ProcessState.String()
	}
	return exit, err
}
