//go:build !windows

package proc

import (
	"os"
	"os/exec"
	"syscall"
)

func ConfigureHelper(cmd *exec.Cmd) {}

type Job struct{}

func NewJob() (*Job, error)          { return &Job{}, nil }
func (j *Job) Add(*os.Process) error { return nil }

func Alive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}

func Terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
