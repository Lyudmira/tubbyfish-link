package rospo

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"

	"gopkg.in/yaml.v3"

	"tubbyfish.com/link/internal/buildinfo"
	"tubbyfish.com/link/internal/fsutil"
	"tubbyfish.com/link/internal/paths"
)

type fileConf struct {
	SSHClient sshClientConf `yaml:"sshclient"`
	SSHD      sshdConf      `yaml:"sshd"`
	Tunnel    []tunnelConf  `yaml:"tunnel"`
}

type sshClientConf struct {
	Identity   string `yaml:"identity"`
	KnownHosts string `yaml:"known_hosts"`
	Server     string `yaml:"server"`
	Insecure   bool   `yaml:"insecure"`
}

type sshdConf struct {
	ServerKey         string   `yaml:"server_key"`
	AuthorizedKeys    []string `yaml:"authorized_keys"`
	ListenAddress     string   `yaml:"listen_address"`
	DisableShell      bool     `yaml:"disable_shell"`
	DisableBanner     bool     `yaml:"disable_banner"`
	DisableAuth       bool     `yaml:"disable_auth"`
	DisableSftp       bool     `yaml:"disable_sftp_subsystem"`
	DisableTunnelling bool     `yaml:"disable_tunnelling"`
	ShellExecutable   string   `yaml:"shell_executable,omitempty"`
}

type tunnelConf struct {
	Remote  string `yaml:"remote"`
	Local   string `yaml:"local"`
	Forward bool   `yaml:"forward"`
}

type Params struct {
	ForwardPort        int
	SSHDPort           int
	Shell              string
	InstancePubKey     string
	InstanceHostPubKey string
}

func Render(p Params) ([]byte, error) {
	c := fileConf{
		SSHClient: sshClientConf{
			Identity:   paths.RelClientKey,
			KnownHosts: paths.RelKnownHosts,
			Server:     buildinfo.SSHUser + "@127.0.0.1:" + strconv.Itoa(p.ForwardPort),
			Insecure:   false,
		},
		SSHD: sshdConf{
			ServerKey:       paths.RelHostKey,
			AuthorizedKeys:  []string{paths.RelAuthorizedKeys},
			ListenAddress:   "127.0.0.1:" + strconv.Itoa(p.SSHDPort),
			DisableBanner:   true,
			ShellExecutable: paths.ForwardSlashes(p.Shell),
		},
		Tunnel: []tunnelConf{{
			Remote:  buildinfo.RemoteTunnel,
			Local:   "127.0.0.1:" + strconv.Itoa(p.SSHDPort),
			Forward: false,
		}},
	}
	b, err := yaml.Marshal(&c)
	if err != nil {
		return nil, err
	}
	header := "# Written by tubbyfish-link before every rospo start. Do not edit.\n"
	return append([]byte(header), b...), nil
}

func KnownHostsLine(forwardPort int, hostPub string) string {
	return fmt.Sprintf("[127.0.0.1]:%d %s\n", forwardPort, hostPub)
}

func WriteFiles(l *paths.Layout, p Params) error {
	conf, err := Render(p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(l.RospoDir(), 0o700); err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(l.Abs(paths.RelAuthorizedKeys), []byte(p.InstancePubKey+"\n"), 0o600); err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(l.Abs(paths.RelKnownHosts), []byte(KnownHostsLine(p.ForwardPort, p.InstanceHostPubKey)), 0o600); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(filepath.Join(l.DataDir, filepath.FromSlash(paths.RelRospoConfig)), conf, 0o600)
}

func FreePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}
