package paths

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type Layout struct {
	Exe        string
	InstallDir string
	DataDir    string
}

const EnvDataDir = "TUBBYFISH_LINK_DATA"

func Detect() (*Layout, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	data := os.Getenv(EnvDataDir)
	if data == "" {
		data, err = DefaultDataDir()
		if err != nil {
			return nil, err
		}
	}
	data, err = filepath.Abs(data)
	if err != nil {
		return nil, err
	}
	return &Layout{Exe: exe, InstallDir: filepath.Dir(exe), DataDir: data}, nil
}

func DefaultDataDir() (string, error) {
	switch runtime.GOOS {
	case "windows":
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			base = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(base, "TubbyFish", "LinkData"), nil
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library", "Application Support", "TubbyFish", "Link"), nil
	default:
		base := os.Getenv("XDG_CONFIG_HOME")
		if base == "" || !filepath.IsAbs(base) {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			base = filepath.Join(home, ".config")
		}
		return filepath.Join(base, "tubbyfish-link"), nil
	}
}

func (l *Layout) path(parts ...string) string {
	return filepath.Join(append([]string{l.DataDir}, parts...)...)
}

func (l *Layout) StateFile() string    { return l.path("state.json") }
func (l *Layout) ConfigFile() string   { return l.path("config.json") }
func (l *Layout) KeysDir() string      { return l.path("keys") }
func (l *Layout) LogsDir() string      { return l.path("logs") }
func (l *Layout) RospoDir() string     { return l.path("rospo") }
func (l *Layout) ControlFile() string  { return l.path("control.json") }
func (l *Layout) LockFile() string     { return l.path("link.lock") }
func (l *Layout) RospoPidFile() string { return l.path("rospo.pid") }

const (
	RelClientKey      = "keys/client"
	RelHostKey        = "keys/host"
	RelAuthorizedKeys = "rospo/authorized_keys"
	RelKnownHosts     = "rospo/known_hosts"
	RelRospoConfig    = "rospo/conf.yaml"
)

func (l *Layout) Abs(rel string) string {
	return filepath.Join(l.DataDir, filepath.FromSlash(rel))
}

func WinToPosix(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	if len(p) >= 2 && p[1] == ':' && isLetter(p[0]) {
		rest := p[2:]
		if rest == "" {
			rest = "/"
		}
		if !strings.HasPrefix(rest, "/") {
			rest = "/" + rest
		}
		out := "/" + strings.ToLower(p[:1]) + rest
		if len(out) > 2 && strings.HasSuffix(out, "/") {
			out = strings.TrimRight(out, "/")
		}
		return out
	}
	return p
}

func PosixToWin(p string) (string, error) {
	if len(p) >= 2 && p[1] == ':' && isLetter(p[0]) {
		return strings.ToUpper(p[:1]) + ":" + strings.ReplaceAll(fixRoot(p[2:]), "/", `\`), nil
	}
	if strings.HasPrefix(p, "/") {
		if len(p) >= 2 && isLetter(p[1]) && (len(p) == 2 || p[2] == '/') {
			return strings.ToUpper(p[1:2]) + ":" + strings.ReplaceAll(fixRoot(p[2:]), "/", `\`), nil
		}
		return "", errors.New("not a drive path: " + p)
	}
	return strings.ReplaceAll(p, "/", `\`), nil
}

func fixRoot(rest string) string {
	if rest == "" {
		return "/"
	}
	return rest
}

func isLetter(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

func ForwardSlashes(p string) string {
	if runtime.GOOS == "windows" {
		return strings.ReplaceAll(p, `\`, "/")
	}
	return p
}
