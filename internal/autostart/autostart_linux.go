//go:build linux

package autostart

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"tubbyfish.com/link/internal/fsutil"
)

func configHome() (string, error) {
	if v := os.Getenv("XDG_CONFIG_HOME"); v != "" && filepath.IsAbs(v) {
		return v, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config"), nil
}

func unitPath() (string, error) {
	c, err := configHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(c, "systemd", "user", Unit), nil
}

func desktopPath() (string, error) {
	c, err := configHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(c, "autostart", "tubbyfish-link.desktop"), nil
}

func quoteExec(exe string) string {

	return `"` + strings.ReplaceAll(strings.ReplaceAll(exe, `\`, `\\`), `"`, `\"`) + `"`
}

func unit(exe string) string {
	return fmt.Sprintf(`[Unit]
Description=TubbyFish Link
After=network-online.target

[Service]
ExecStart=%s run
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`, quoteExec(exe))
}

func hasSystemd() bool {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return false
	}
	return exec.Command("systemctl", "--user", "show-environment").Run() == nil
}

func Enable(exe string) error {
	if !hasSystemd() {
		p, err := desktopPath()
		if err != nil {
			return err
		}
		entry := "[Desktop Entry]\nType=Application\nName=TubbyFish Link\nExec=" + quoteExec(exe) + " run\nX-GNOME-Autostart-enabled=true\nNoDisplay=true\n"
		return fsutil.WriteFileAtomic(p, []byte(entry), 0o644)
	}
	p, err := unitPath()
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(p, []byte(unit(exe)), 0o644); err != nil {
		return err
	}
	if out, err := exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl daemon-reload: %v: %s", err, out)
	}
	if out, err := exec.Command("systemctl", "--user", "enable", Unit).CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl enable: %v: %s", err, out)
	}
	return nil
}

func Disable() error {
	var firstErr error
	if p, err := unitPath(); err == nil {
		if _, err := os.Stat(p); err == nil {
			if hasSystemd() {
				exec.Command("systemctl", "--user", "disable", Unit).Run()
			}
			if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
				firstErr = err
			}
			if hasSystemd() {
				exec.Command("systemctl", "--user", "daemon-reload").Run()
			}
		}
	}
	if p, err := desktopPath(); err == nil {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func Status() (string, error) {
	for _, f := range []func() (string, error){unitPath, desktopPath} {
		if p, err := f(); err == nil {
			if _, err := os.Stat(p); err == nil {
				return p, nil
			}
		}
	}
	return "", nil
}
