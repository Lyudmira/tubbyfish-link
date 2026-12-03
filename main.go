package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"tubbyfish.com/link/internal/autostart"
	"tubbyfish.com/link/internal/browser"
	"tubbyfish.com/link/internal/buildinfo"
	"tubbyfish.com/link/internal/control"
	"tubbyfish.com/link/internal/daemon"
	"tubbyfish.com/link/internal/device"
	"tubbyfish.com/link/internal/fsutil"
	"tubbyfish.com/link/internal/keys"
	"tubbyfish.com/link/internal/lock"
	"tubbyfish.com/link/internal/login"
	"tubbyfish.com/link/internal/logx"
	"tubbyfish.com/link/internal/paths"
	"tubbyfish.com/link/internal/proc"
	"tubbyfish.com/link/internal/settings"
	"tubbyfish.com/link/internal/state"
	"tubbyfish.com/link/internal/tray"
	"tubbyfish.com/link/internal/watch"
	"tubbyfish.com/link/internal/winconsole"
)

const (
	exitOK         = 0
	exitError      = 1
	exitUsage      = 2
	exitNotRunning = 3
)

func main() {
	args := os.Args[1:]
	cmd := "run"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	if cmd != "run" {
		winconsole.Attach()
	}
	var code int
	switch cmd {
	case "run":
		code = cmdRun(args)
	case "status":
		code = cmdStatus()
	case "restart", "quit":
		code = cmdSimple(cmd)
	case "login":
		code = cmdLogin()
	case "logout":
		code = cmdLogout()
	case "watch":
		code = cmdWatch(args)
	case "autostart":
		code = cmdAutostart(args)
	case "uninstall":
		code = cmdUninstall(args)
	case "version", "--version", "-v":
		fmt.Println("tubbyfish-link " + buildinfo.Version)
	case "help", "--help", "-h":
		usage(os.Stdout)
	default:
		usage(os.Stderr)
		code = exitUsage
	}
	os.Exit(code)
}

func usage(w io.Writer) {
	fmt.Fprint(w, `usage: tubbyfish-link [command]
  run [--no-tray]        run the link (default)
  status                 print the running link's status (JSON)
  restart                restart rospo and the connection
  quit                   stop the running link
  login                  sign in again
  logout                 sign out this computer
  watch [--recursive] -- <dir>
                         print file changes as JSON lines until stdin closes
  autostart on|off|status
  uninstall [--purge] [--from-installer]
  version
`)
}

func layout() *paths.Layout {
	l, err := paths.Detect()
	if err != nil {
		fmt.Fprintln(os.Stderr, "tubbyfish-link:", err)
		os.Exit(exitError)
	}
	return l
}

func fail(err error) int {
	fmt.Fprintln(os.Stderr, "tubbyfish-link:", err)
	return exitError
}

func linkFor(l *paths.Layout, fromServer string) string {
	s, err := settings.Load(l.ConfigFile())
	if err != nil {
		return fromServer
	}
	return s.Link(fromServer)
}

func cmdRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	noTray := fs.Bool("no-tray", false, "run without a tray icon")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	l := layout()
	if err := os.MkdirAll(l.DataDir, 0o700); err != nil {
		return fail(err)
	}
	restrictErr := fsutil.RestrictToUser(l.DataDir)
	lk, err := lock.Acquire(l.LockFile())
	if errors.Is(err, lock.ErrHeld) {

		control.Call(l.ControlFile(), "/open")
		return exitOK
	}
	if err != nil {
		return fail(err)
	}
	defer lk.Release()

	linkLog := logx.NewDaily(l.LogsDir(), "link")
	defer linkLog.Close()
	rospoLog := logx.NewDaily(l.LogsDir(), "rospo")
	defer rospoLog.Close()
	logger := log.New(linkLog, "", log.LstdFlags|log.Lmicroseconds)
	if runtime.GOOS != "windows" {
		logger.SetOutput(io.MultiWriter(linkLog, os.Stderr))
	}
	logger.Printf("tubbyfish-link %s starting (pid %d, data %s)", buildinfo.Version, os.Getpid(), l.DataDir)
	if restrictErr != nil {
		logger.Printf("could not restrict access to the data directory: %v", restrictErr)
	}

	s, err := settings.Load(l.ConfigFile())
	if err != nil {
		logger.Printf("settings: %v", err)
		return fail(err)
	}
	d := &daemon.Daemon{L: l, S: s, Log: logger, RospoOut: rospoLog}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := d.Start(ctx); err != nil {
		logger.Printf("start: %v", err)
		return fail(err)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		d.Quit()
	}()

	useTray := !*noTray
	if useTray && runtime.GOOS == "linux" && os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		logger.Printf("no D-Bus session bus: running without a tray icon")
		useTray = false
	}
	if useTray {
		if err := tray.Run(d); err != nil {
			logger.Printf("tray: %v; running without a tray icon", err)
			<-d.Done()
		}
	} else {
		<-d.Done()
	}
	d.Shutdown()
	return exitOK
}

func cmdStatus() int {
	l := layout()
	body, _, err := control.Call(l.ControlFile(), "/status")
	if err != nil {
		st, _ := state.Load(l.StateFile())
		out := map[string]any{"running": false, "version": buildinfo.Version, "signedIn": st.SignedIn(), "dataDir": l.DataDir}
		if st != nil {
			out["accountId"], out["deviceId"] = st.AccountID, st.DeviceID
			if st.Email != "" {
				out["email"] = st.Email
			}
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return exitNotRunning
	}
	os.Stdout.Write(body)
	return exitOK
}

func cmdSimple(cmd string) int {
	l := layout()
	_, _, err := control.Call(l.ControlFile(), "/"+cmd)
	if errors.Is(err, control.ErrNotRunning) {
		if cmd == "quit" {
			return exitOK
		}
		fmt.Fprintln(os.Stderr, "tubbyfish-link is not running")
		return exitNotRunning
	}
	if err != nil {
		return fail(err)
	}
	fmt.Println(`{"ok":true}`)
	return exitOK
}

func cmdLogout() int {
	l := layout()
	if _, _, err := control.Call(l.ControlFile(), "/logout"); err == nil {
		fmt.Println(`{"ok":true}`)
		return exitOK
	}

	st, _ := state.Load(l.StateFile())
	if st.SignedIn() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := device.NotifyLogout(ctx, linkFor(l, st.LinkURL), st.Token); err != nil {
			fmt.Fprintln(os.Stderr, "could not notify the server:", err)
		}
		cancel()
	}
	state.Delete(l.StateFile())
	os.RemoveAll(l.KeysDir())
	fmt.Println(`{"ok":true}`)
	return exitOK
}

func cmdLogin() int {
	l := layout()
	if _, _, err := control.Call(l.ControlFile(), "/login"); err == nil {
		fmt.Println(`{"ok":true,"detail":"the running link opened the sign-in page"}`)
		return exitOK
	}
	if err := os.MkdirAll(l.DataDir, 0o700); err != nil {
		return fail(err)
	}
	fsutil.RestrictToUser(l.DataDir)
	lk, err := lock.Acquire(l.LockFile())
	if err != nil {
		return fail(err)
	}
	defer lk.Release()
	s, err := settings.Load(l.ConfigFile())
	if err != nil {
		return fail(err)
	}
	host := device.Hostname()
	client, err := keys.Ensure(l.Abs(paths.RelClientKey), "tubbyfish-link@"+host)
	if err != nil {
		return fail(err)
	}
	hostKey, err := keys.Ensure(l.Abs(paths.RelHostKey), "tubbyfish-link-host@"+host)
	if err != nil {
		return fail(err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	res, err := login.NewClient(s.AccountAPI).Run(ctx, login.Params{
		Name: host, Platform: device.Platform(), ClientPubKey: client.Public, HostPubKey: hostKey.Public,
		AppURL: s.AppURL,
		OnCode: func(code, u string) {
			fmt.Printf("Finish signing in in your browser: %s\n", u)
			if !s.NoBrowser {
				if err := browser.Open(u); err != nil {
					fmt.Fprintf(os.Stderr, "open browser: %v\n", err)
				}
			}
		},
	})
	if err != nil {
		return fail(err)
	}
	st := &state.State{Token: res.Token, DeviceID: res.DeviceID, AccountID: res.AccountID, Email: res.Email, URL: res.URL,
		LinkURL: res.LinkURL, InstancePubKey: res.InstancePubKey, InstanceHostPubKey: res.InstanceHostPubKey,
		AccountAPI: s.AccountAPI, SignedInAt: time.Now().UTC().Format(time.RFC3339)}
	if err := state.Save(l.StateFile(), st); err != nil {
		return fail(err)
	}
	who := st.Email
	if who == "" {
		who = st.AccountID
	}
	fmt.Printf("Signed in (account %s, device %s).\n", who, st.DeviceID)
	return exitOK
}

func cmdWatch(args []string) int {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	recursive := fs.Bool("recursive", false, "watch the whole tree")
	ignoreStdin := fs.Bool("ignore-stdin", false, "keep running when stdin closes")
	if err := fs.Parse(args); err != nil || fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: tubbyfish-link watch [--recursive] -- <dir>")
		return exitUsage
	}
	watchErr := func(err error) int {
		b, _ := json.Marshal(watch.Event{Type: "error", Message: err.Error()})
		fmt.Println(string(b))
		return exitError
	}
	root := fs.Arg(0)

	if runtime.GOOS == "windows" && strings.HasPrefix(root, "/") {
		w, err := paths.PosixToWin(root)
		if err != nil {
			return watchErr(err)
		}
		root = w
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return watchErr(err)
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return watchErr(fmt.Errorf("not a directory: %s", fs.Arg(0)))
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if !*ignoreStdin {
		go func() {
			io.Copy(io.Discard, os.Stdin)
			cancel()
		}()
	}
	if err := watch.Run(ctx, watch.Options{Root: abs, Recursive: *recursive}, os.Stdout); err != nil {
		return exitError
	}
	return exitOK
}

func cmdAutostart(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: tubbyfish-link autostart on|off|status")
		return exitUsage
	}
	l := layout()
	switch args[0] {
	case "on":
		if err := autostart.Enable(l.Exe); err != nil {
			return fail(err)
		}
	case "off":
		if err := autostart.Disable(); err != nil {
			return fail(err)
		}
	case "status":
	default:
		return exitUsage
	}
	v, err := autostart.Status()
	if err != nil {
		return fail(err)
	}
	b, _ := json.Marshal(map[string]any{"enabled": v != "", "entry": v})
	fmt.Println(string(b))
	return exitOK
}

func cmdUninstall(args []string) int {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	purge := fs.Bool("purge", false, "also delete the data directory")
	fromInstaller := fs.Bool("from-installer", false, "called by the platform uninstaller, which removes the program files")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	l := layout()

	control.Call(l.ControlFile(), "/quit")
	deadline := time.Now().Add(15 * time.Second)
	for fsutil.IsDir(l.DataDir) {
		lk, err := lock.Acquire(l.LockFile())
		if err == nil {
			lk.Release()
			break
		}
		if time.Now().After(deadline) {
			fmt.Fprintln(os.Stderr, "the running link did not stop; continuing")
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	proc.KillStale(l.RospoPidFile(), filepath.Join(l.InstallDir, "bin", exeName("rospo")))

	if st, _ := state.Load(l.StateFile()); st.SignedIn() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := device.NotifyLogout(ctx, linkFor(l, st.LinkURL), st.Token); err != nil {
			fmt.Fprintln(os.Stderr, "could not notify the server:", err)
		}
		cancel()
	}

	if err := autostart.Disable(); err != nil {
		fmt.Fprintln(os.Stderr, "autostart:", err)
	}

	state.Delete(l.StateFile())
	os.RemoveAll(l.KeysDir())
	if *purge {
		if err := os.RemoveAll(l.DataDir); err != nil {
			fmt.Fprintln(os.Stderr, "remove data:", err)
		}

		if home, err := os.UserHomeDir(); err == nil {
			for _, sub := range []string{"link", "tmp"} {
				if err := os.RemoveAll(filepath.Join(home, ".tubbyfish", sub)); err != nil {
					fmt.Fprintln(os.Stderr, "remove data:", err)
				}
			}
		}
	}

	if !*fromInstaller {
		removeProgram(l)
	}
	fmt.Println(`{"ok":true}`)
	return exitOK
}

func exeName(n string) string {
	if runtime.GOOS == "windows" {
		return n + ".exe"
	}
	return n
}

func removeProgram(l *paths.Layout) {
	if _, err := os.Stat(filepath.Join(l.InstallDir, "bin", exeName("rospo"))); err != nil {
		return
	}
	switch runtime.GOOS {
	case "windows":
		unins := filepath.Join(l.InstallDir, "unins000.exe")
		if _, err := os.Stat(unins); err == nil {
			c := exec.Command(unins, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART")
			proc.ConfigureHelper(c)
			c.Start()
			return
		}
		fmt.Fprintln(os.Stderr, "remove "+l.InstallDir+" manually")
	case "darwin":
		if i := strings.Index(l.InstallDir, ".app/Contents/MacOS"); i > 0 {
			os.RemoveAll(l.InstallDir[:i+len(".app")])
		}
	default:
		if filepath.Base(l.InstallDir) == "tubbyfish-link" && strings.HasPrefix(l.InstallDir, homeDir()) {
			link := filepath.Join(homeDir(), ".local", "bin", "tubbyfish-link")
			if target, err := os.Readlink(link); err == nil && strings.HasPrefix(target, l.InstallDir) {
				os.Remove(link)
			}
			os.RemoveAll(l.InstallDir)
		} else {
			fmt.Fprintln(os.Stderr, "installed by the system package manager; remove it with: sudo apt remove tubbyfish-link")
		}
	}
}

func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}
