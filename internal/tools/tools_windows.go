//go:build windows

package tools

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func lookPath(name string) (string, error) { return exec.LookPath(name) }

func resolveShell(t *Tools, installDir string) error {
	if s := os.Getenv("TUBBYFISH_LINK_SHELL"); s != "" {
		if !fileExists(s) {
			return errors.New("TUBBYFISH_LINK_SHELL does not exist: " + s)
		}
		t.Shell = s
		t.GitRoot = gitRootFromBash(s)
	} else {
		bundled := filepath.Join(installDir, "git")
		for _, root := range gitRootCandidates(bundled) {
			if validGitRoot(root) {
				t.GitRoot = root
				t.GitBundled = strings.EqualFold(filepath.Clean(root), filepath.Clean(bundled))
				break
			}
		}
		if t.GitRoot == "" {
			return errors.New("Git Bash not found (no Git for Windows and no bundled PortableGit)")
		}

		t.Shell = filepath.Join(t.GitRoot, "usr", "bin", "bash.exe")
		t.Env = map[string]string{"MSYSTEM": msystem(t.GitRoot)}
	}
	t.RospoShell = t.Shell
	if strings.Contains(t.Shell, " ") {
		if short, err := shortPath(t.Shell); err == nil && !strings.Contains(short, " ") {
			t.RospoShell = short
		}
	}
	if t.GitRoot != "" {
		t.PathPrepend = append(t.PathPrepend,
			filepath.Join(t.GitRoot, strings.ToLower(msystem(t.GitRoot)), "bin"),
			filepath.Join(t.GitRoot, "usr", "bin"))
	}
	return nil
}

func msystem(root string) string {
	for _, m := range []string{"UCRT64", "MINGW64", "CLANGARM64"} {
		if fileExists(filepath.Join(root, strings.ToLower(m), "bin", "git.exe")) {
			return m
		}
	}
	return "MINGW64"
}

func gitRootCandidates(bundled string) []string {
	var c []string
	if v := os.Getenv("TUBBYFISH_LINK_GIT_ROOT"); v != "" {
		c = append(c, v)
	}
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		if k, err := registry.OpenKey(root, `SOFTWARE\GitForWindows`, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
			if v, _, err := k.GetStringValue("InstallPath"); err == nil && v != "" {
				c = append(c, v)
			}
			k.Close()
		}
	}
	if git, err := exec.LookPath("git"); err == nil {
		if r := gitRootFromGitExe(git); r != "" {
			c = append(c, r)
		}
	}
	home, _ := os.UserHomeDir()
	if scoop := os.Getenv("SCOOP"); scoop != "" {
		c = append(c, filepath.Join(scoop, "apps", "git", "current"))
	}
	if home != "" {
		c = append(c, filepath.Join(home, "scoop", "apps", "git", "current"))
	}
	for _, env := range []string{"ProgramFiles", "ProgramW6432", "LOCALAPPDATA"} {
		if base := os.Getenv(env); base != "" {
			if env == "LOCALAPPDATA" {
				c = append(c, filepath.Join(base, "Programs", "Git"))
			} else {
				c = append(c, filepath.Join(base, "Git"))
			}
		}
	}
	return append(c, bundled)
}

func gitRootFromGitExe(git string) string {
	dir := filepath.Dir(git)
	base := strings.ToLower(filepath.Base(dir))
	parent := filepath.Dir(dir)
	switch base {
	case "cmd":
		return parent
	case "bin":
		if strings.EqualFold(filepath.Base(parent), "mingw64") || strings.EqualFold(filepath.Base(parent), "usr") {
			return filepath.Dir(parent)
		}
		return parent
	}
	return ""
}

func gitRootFromBash(bash string) string {
	dir := filepath.Dir(bash)
	if strings.EqualFold(filepath.Base(dir), "bin") {
		root := filepath.Dir(dir)
		if strings.EqualFold(filepath.Base(root), "usr") {
			root = filepath.Dir(root)
		}
		if validGitRoot(root) {
			return root
		}
	}
	return ""
}

func validGitRoot(root string) bool {
	if root == "" {
		return false
	}
	sys := strings.ToLower(os.Getenv("SystemRoot"))
	if sys != "" && strings.HasPrefix(strings.ToLower(filepath.Clean(root)), sys) {
		return false
	}
	return fileExists(filepath.Join(root, "bin", "bash.exe")) && fileExists(filepath.Join(root, "usr", "bin", "bash.exe"))
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func shortPath(long string) (string, error) {
	p, err := windows.UTF16PtrFromString(long)
	if err != nil {
		return "", err
	}
	buf := make([]uint16, 1024)
	n, err := windows.GetShortPathName(p, &buf[0], uint32(len(buf)))
	if err != nil {
		return "", err
	}
	if n == 0 || int(n) > len(buf) {
		return "", errors.New("GetShortPathName failed")
	}
	return windows.UTF16ToString(buf[:n]), nil
}
