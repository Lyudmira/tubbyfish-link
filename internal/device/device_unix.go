//go:build !windows

package device

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"time"

	"tubbyfish.com/link/internal/proc"
)

func userEnv() map[string]string {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-l", "-c", "env -0")
	cmd.Stdin = nil
	proc.ConfigureHelper(cmd)
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return envFromList(os.Environ())
	}
	var list []string
	for _, kv := range bytes.Split(out, []byte{0}) {
		if len(kv) > 0 {
			list = append(list, string(kv))
		}
	}
	env := envFromList(list)
	if len(env) == 0 {
		return envFromList(os.Environ())
	}
	return env
}

func drives() []string { return []string{} }
