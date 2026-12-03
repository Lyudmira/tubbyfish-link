package tools

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

type Tools struct {
	Rospo string

	Shell string

	RospoShell string

	Rg string

	GitRoot string

	GitBundled bool

	PathPrepend []string

	Env map[string]string
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func Resolve(installDir string) (*Tools, error) {
	t := &Tools{}
	t.Rospo = firstFile(os.Getenv("TUBBYFISH_LINK_ROSPO"), filepath.Join(installDir, "bin", exeName("rospo")))
	if t.Rospo == "" {
		return nil, errors.New("rospo not found next to tubbyfish-link (expected bin/" + exeName("rospo") + ")")
	}
	t.Rg = firstFile(os.Getenv("TUBBYFISH_LINK_RG"), filepath.Join(installDir, "bin", exeName("rg")))
	if t.Rg == "" {
		if p, err := lookPath("rg"); err == nil {
			t.Rg = p
		}
	}
	if err := resolveShell(t, installDir); err != nil {
		return nil, err
	}

	prepend := []string{installDir, filepath.Join(installDir, "bin")}
	if t.Rg != "" {
		prepend = append(prepend, filepath.Dir(t.Rg))
	}
	prepend = append(prepend, t.PathPrepend...)
	t.PathPrepend = dedup(prepend)
	return t, nil
}

func firstFile(cands ...string) string {
	for _, c := range cands {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && st.Mode().IsRegular() {
			if abs, err := filepath.Abs(c); err == nil {
				return abs
			}
			return c
		}
	}
	return ""
}

func dedup(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range in {
		key := filepath.Clean(p)
		if runtime.GOOS == "windows" {
			key = lower(key)
		}
		if p == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, filepath.Clean(p))
	}
	return out
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func PathWithPrepend(prepend []string, userPath string) string {
	sep := string(os.PathListSeparator)
	out := ""
	for _, p := range prepend {
		out += p + sep
	}
	return out + userPath
}
