package browser

import (
	"errors"
	"net/url"
	"os/exec"
	"runtime"

	"tubbyfish.com/link/internal/proc"
)

func Open(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("refusing to open non-http URL")
	}
	s := u.String()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		return openWindows(s)
	case "darwin":
		cmd = exec.Command("/usr/bin/open", s)
	default:
		cmd = exec.Command("xdg-open", s)
	}
	proc.ConfigureHelper(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
