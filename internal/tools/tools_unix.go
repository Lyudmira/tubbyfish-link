//go:build !windows

package tools

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func lookPath(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}

	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"} {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
}

func resolveShell(t *Tools, installDir string) error {
	cands := []string{os.Getenv("TUBBYFISH_LINK_SHELL"), loginShell(), os.Getenv("SHELL"), "/bin/bash", "/bin/zsh", "/bin/sh"}
	for _, c := range cands {
		if c == "" || !filepath.IsAbs(c) {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			t.Shell, t.RospoShell = c, c
			return nil
		}
	}
	return errors.New("no usable shell found")
}

func loginShell() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	if runtime.GOOS == "darwin" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/bin/dscl", ".", "-read", "/Users/"+u.Username, "UserShell").Output()
		if err == nil {

			if f := strings.Fields(string(out)); len(f) == 2 {
				return f[1]
			}
		}
		return ""
	}
	f, err := os.Open("/etc/passwd")
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		parts := strings.Split(sc.Text(), ":")
		if len(parts) == 7 && parts[0] == u.Username {
			return parts[6]
		}
	}
	return ""
}
