//go:build !windows && !linux

package proc

import (
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func ConfigureChild(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func ExePath(pid int) (string, error) {
	out, err := exec.Command("/bin/ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output()
	if err != nil {
		return "", err
	}
	p := strings.TrimSpace(string(out))
	if p == "" {
		return "", errors.New("no such process")
	}
	return p, nil
}
