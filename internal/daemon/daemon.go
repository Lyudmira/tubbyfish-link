package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"tubbyfish.com/link/internal/browser"
	"tubbyfish.com/link/internal/buildinfo"
	"tubbyfish.com/link/internal/control"
	"tubbyfish.com/link/internal/device"
	"tubbyfish.com/link/internal/keys"
	"tubbyfish.com/link/internal/login"
	"tubbyfish.com/link/internal/paths"
	"tubbyfish.com/link/internal/presence"
	"tubbyfish.com/link/internal/proc"
	"tubbyfish.com/link/internal/relay"
	"tubbyfish.com/link/internal/rospo"
	"tubbyfish.com/link/internal/settings"
	"tubbyfish.com/link/internal/state"
	"tubbyfish.com/link/internal/status"
	"tubbyfish.com/link/internal/tools"
)

type Daemon struct {
	L        *paths.Layout
	S        *settings.Settings
	Log      *log.Logger
	RospoOut io.Writer

	ctx      context.Context
	cancel   context.CancelFunc
	ctl      *control.Server
	relay    *relay.Relay
	job      *proc.Job
	tools    *tools.Tools
	toolsErr error

	mu          sync.Mutex
	st          *state.State
	sup         *rospo.Supervisor
	pres        *presence.Client
	sessCtx     context.Context
	supCancel   context.CancelFunc
	supDone     chan struct{}
	sessCancel  context.CancelFunc
	sessDone    chan struct{}
	keysWaitErr string
	loginCancel context.CancelFunc
	loginCode   string
	loginURL    string
	loginErr    string
	subs        []chan struct{}

	quit     chan struct{}
	quitOnce sync.Once
}

func (d *Daemon) Start(parent context.Context) error {
	d.ctx, d.cancel = context.WithCancel(parent)
	d.quit = make(chan struct{})
	var err error
	if d.job, err = proc.NewJob(); err != nil {
		d.Log.Printf("job object unavailable: %v", err)
	}
	d.tools, d.toolsErr = tools.Resolve(d.L.InstallDir)
	if d.toolsErr != nil {
		d.Log.Printf("tools: %v", d.toolsErr)
	} else {
		d.Log.Printf("tools: rospo=%s shell=%s rg=%s gitBundled=%v", d.tools.Rospo, d.tools.Shell, d.tools.Rg, d.tools.GitBundled)
	}

	d.relay, err = relay.New(d.Log, d.target)
	if err != nil {
		return err
	}
	d.relay.OnChange = d.notify
	d.relay.OnInstanceDown = func() { go d.sleep("gateway closed /link with 4010") }
	go d.relay.Serve(d.ctx)
	d.Log.Printf("relay listening on 127.0.0.1:%d", d.relay.Port())

	if d.ctl, err = control.Start(d.L.ControlFile(), d); err != nil {
		return err
	}

	st, err := state.Load(d.L.StateFile())
	if err != nil {
		d.Log.Printf("state.json unreadable, signing in again: %v", err)
		st = nil
	}
	d.mu.Lock()
	d.st = st
	d.mu.Unlock()
	if st.SignedIn() {
		d.Log.Printf("signed in as account %s, device %s", st.AccountID, st.DeviceID)
		d.startSession()
	} else {
		d.Log.Printf("not signed in; starting device sign-in")
		d.startLogin(true)
	}
	return nil
}

func (d *Daemon) Done() <-chan struct{} { return d.quit }

func (d *Daemon) Shutdown() {
	d.stopLogin()
	d.stopSession()
	if d.ctl != nil {
		d.ctl.Close()
	}
	d.cancel()
	d.Log.Printf("stopped")
}

func (d *Daemon) Subscribe() <-chan struct{} {
	ch := make(chan struct{}, 1)
	d.mu.Lock()
	d.subs = append(d.subs, ch)
	d.mu.Unlock()
	return ch
}

func (d *Daemon) notify() {
	d.mu.Lock()
	subs := append([]chan struct{}(nil), d.subs...)
	d.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (d *Daemon) target() (string, string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.st.SignedIn() || d.sessCancel == nil || d.supCancel == nil {
		return "", "", false
	}
	return d.S.Link(d.st.LinkURL), d.st.Token, true
}

func (d *Daemon) Snapshot() status.Snapshot {
	d.mu.Lock()
	st := d.st
	sup := d.sup
	snap := status.Snapshot{
		Running:   true,
		Version:   buildinfo.Version,
		Pid:       os.Getpid(),
		SignedIn:  st.SignedIn(),
		LoginCode: d.loginCode,
		LoginURL:  d.loginURL,
		AppURL:    d.S.AppURL,
		DataDir:   d.L.DataDir,
	}
	loginPending := d.loginCancel != nil
	loginErr := d.loginErr
	keysWaitErr := d.keysWaitErr
	awake := d.supCancel != nil
	pres := d.pres
	if st != nil {
		snap.AccountID, snap.DeviceID, snap.Email = st.AccountID, st.DeviceID, st.Email
		if st.URL != "" {
			snap.AppURL = st.URL
		}
	}
	d.mu.Unlock()
	snap.Relay = d.relay.Status()
	if sup != nil {
		snap.Rospo = sup.Health()
	}
	if pres != nil {
		snap.Presence = pres.Status()
	}
	snap.Awake = awake
	switch {
	case !snap.SignedIn && loginPending:
		snap.State = status.LoginPending
	case !snap.SignedIn:
		snap.State, snap.Detail = status.SignedOut, loginErr
	case d.toolsErr != nil:
		snap.State, snap.Detail = status.Error, d.toolsErr.Error()
	case !st.HasInstanceKeys():
		snap.State, snap.Detail = status.WaitingKeys, keysWaitErr
	case snap.Presence.Unauthorized:
		snap.State, snap.Detail = status.Unauthorized, snap.Presence.LastError
	case snap.Relay.Unauthorized:
		snap.State, snap.Detail = status.Unauthorized, snap.Relay.LastError
	case awake && snap.Rospo.HostKeyProblem:
		snap.State = status.HostKeyProblem
		snap.Detail = "the instance host key does not match; sign in again"
	case awake && snap.Relay.Active > 0 && snap.Rospo.TunnelUp:
		snap.State = status.Online
	case !awake && snap.Presence.Connected:
		snap.State = status.Standby
	case !awake:
		snap.State, snap.Detail = status.Connecting, snap.Presence.LastError
	default:
		snap.State = status.Connecting
		snap.Detail = snap.Relay.LastError
		if snap.Detail == "" {
			snap.Detail = snap.Rospo.LastError
		}
	}
	if loginPending && snap.SignedIn {
		snap.Detail = "signing in again in the browser"
	}
	return snap
}

func (d *Daemon) StatusJSON() any { return d.Snapshot() }

func (d *Daemon) Restart() {
	d.Log.Printf("restart requested")
	d.mu.Lock()
	sup := d.sup
	awake := d.supCancel != nil
	d.mu.Unlock()
	d.relay.CloseAll()
	d.relay.ResetBackoff()
	if sup != nil && awake {
		sup.Restart()
	}
}

func (d *Daemon) Quit() {
	d.quitOnce.Do(func() {
		d.Log.Printf("quit requested")
		close(d.quit)
	})
}

func (d *Daemon) Login() { d.startLogin(true) }

func (d *Daemon) Open() {
	s := d.Snapshot()
	u := s.AppURL
	if s.State == status.LoginPending && s.LoginURL != "" {
		u = s.LoginURL
	}
	if err := browser.Open(u); err != nil {
		d.Log.Printf("open browser: %v", err)
	}
}

func (d *Daemon) Logout() {
	d.Log.Printf("sign-out requested")
	d.stopLogin()
	d.stopSession()
	d.mu.Lock()
	st := d.st
	d.st = nil
	d.loginErr = ""
	d.mu.Unlock()
	if st.SignedIn() {
		ctx, cancel := context.WithTimeout(d.ctx, 10*time.Second)
		if err := device.NotifyLogout(ctx, d.S.Link(st.LinkURL), st.Token); err != nil {
			d.Log.Printf("could not notify the server about sign-out: %v", err)
		}
		cancel()
	}
	if err := state.Delete(d.L.StateFile()); err != nil {
		d.Log.Printf("delete state: %v", err)
	}
	os.RemoveAll(d.L.KeysDir())
	d.relay.CloseAll()
	d.relay.ResetBackoff()
	d.notify()
}

func (d *Daemon) stopLogin() {
	d.mu.Lock()
	c := d.loginCancel
	d.loginCancel = nil
	d.loginCode, d.loginURL = "", ""
	d.mu.Unlock()
	if c != nil {
		c()
	}
}

func (d *Daemon) ensureKeys() (*keys.Pair, *keys.Pair, error) {
	host := device.Hostname()
	client, err := keys.Ensure(d.L.Abs(paths.RelClientKey), "tubbyfish-link@"+host)
	if err != nil {
		return nil, nil, fmt.Errorf("client key: %w", err)
	}
	hostKey, err := keys.Ensure(d.L.Abs(paths.RelHostKey), "tubbyfish-link-host@"+host)
	if err != nil {
		return nil, nil, fmt.Errorf("host key: %w", err)
	}
	return client, hostKey, nil
}

func (d *Daemon) startLogin(openBrowser bool) {
	d.stopLogin()
	ctx, cancel := context.WithCancel(d.ctx)
	d.mu.Lock()
	d.loginCancel = cancel
	d.loginErr = ""
	d.mu.Unlock()
	d.notify()
	go func() {
		res, err := d.runLogin(ctx, openBrowser)
		superseded := ctx.Err() != nil
		d.mu.Lock()
		if !superseded {
			d.loginCancel = nil
			d.loginCode, d.loginURL = "", ""
			if err != nil {
				d.loginErr = err.Error()
			}
		}
		d.mu.Unlock()
		cancel()
		if superseded {
			return
		}
		if err != nil {
			if ctx.Err() == nil {
				d.Log.Printf("sign-in failed: %v", err)
			}
			d.notify()
			return
		}
		d.applyLogin(res)
	}()
}

func (d *Daemon) runLogin(ctx context.Context, openBrowser bool) (*login.Approved, error) {
	client, hostKey, err := d.ensureKeys()
	if err != nil {
		return nil, err
	}
	c := login.NewClient(d.S.AccountAPI)
	return c.Run(ctx, login.Params{
		Name:         device.Hostname(),
		Platform:     device.Platform(),
		ClientPubKey: client.Public,
		HostPubKey:   hostKey.Public,
		AppURL:       d.S.AppURL,
		OnCode: func(code, verifyURL string) {
			d.mu.Lock()
			d.loginCode, d.loginURL = code, verifyURL
			d.mu.Unlock()
			d.Log.Printf("sign-in started (%s); finishing in the browser at %s", code, verifyURL)
			d.notify()
			if openBrowser && !d.S.NoBrowser {
				if err := browser.Open(verifyURL); err != nil {
					d.Log.Printf("open browser: %v", err)
				}
			}
		},
	})
}

func (d *Daemon) applyLogin(res *login.Approved) {
	st := &state.State{
		Token:              res.Token,
		DeviceID:           res.DeviceID,
		AccountID:          res.AccountID,
		Email:              res.Email,
		URL:                res.URL,
		LinkURL:            res.LinkURL,
		InstancePubKey:     res.InstancePubKey,
		InstanceHostPubKey: res.InstanceHostPubKey,
		AccountAPI:         d.S.AccountAPI,
		SignedInAt:         time.Now().UTC().Format(time.RFC3339),
	}
	if err := state.Save(d.L.StateFile(), st); err != nil {
		d.Log.Printf("cannot save sign-in: %v", err)
		d.mu.Lock()
		d.loginErr = err.Error()
		d.mu.Unlock()
		d.notify()
		return
	}
	d.Log.Printf("signed in as account %s, device %s (instance keys known: %v)", st.AccountID, st.DeviceID, st.HasInstanceKeys())
	d.stopSession()
	d.mu.Lock()
	d.st = st
	d.mu.Unlock()
	d.relay.ResetBackoff()
	d.startSession()
}

func (d *Daemon) startSession() {
	d.mu.Lock()
	if d.sessCancel != nil {
		d.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(d.ctx)
	done := make(chan struct{})
	d.sessCancel, d.sessDone = cancel, done
	d.mu.Unlock()
	go func() {
		defer close(done)
		d.session(ctx)
	}()
	d.notify()
}

func (d *Daemon) stopSession() {
	d.mu.Lock()
	cancel, done := d.sessCancel, d.sessDone
	d.sessCancel, d.sessDone = nil, nil
	d.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	d.relay.CloseAll()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		d.Log.Printf("session did not stop in time")
	}
	d.mu.Lock()
	d.sup = nil
	d.pres = nil
	d.sessCtx = nil
	d.mu.Unlock()
	d.notify()
}

func sleepCtx(ctx context.Context, dur time.Duration) bool {
	t := time.NewTimer(dur)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (d *Daemon) session(ctx context.Context) {
	if d.toolsErr != nil {
		d.notify()
		<-ctx.Done()
		return
	}
	if !d.waitForInstanceKeys(ctx) {
		return
	}
	go d.reportDevice(ctx)

	d.mu.Lock()
	st := d.st
	d.mu.Unlock()
	presURL, err := settings.LinkWSURL(d.S.Link(st.LinkURL), "/presence")
	if err != nil {
		d.Log.Printf("presence URL: %v", err)
		<-ctx.Done()
		return
	}
	sup := &rospo.Supervisor{
		Exe:      d.tools.Rospo,
		Dir:      d.L.DataDir,
		Env:      d.rospoEnv(),
		PidFile:  d.L.RospoPidFile(),
		Job:      d.job,
		Log:      d.Log,
		Out:      d.RospoOut,
		Prepare:  d.prepareRospo,
		OnChange: d.notify,
	}
	pres := presence.New(presURL, st.Token, d.Log)
	pres.OnChange = d.notify
	pres.OnWake = d.wake
	pres.OnSleep = func() { d.sleep("presence: sleep") }
	d.mu.Lock()
	d.sup = sup
	d.pres = pres
	d.sessCtx = ctx
	d.mu.Unlock()

	pres.Run(ctx)
	d.sleep("session ended")
}

func (d *Daemon) wake() {
	d.mu.Lock()
	if d.supCancel != nil || d.sup == nil || d.sessCtx == nil || d.sessCtx.Err() != nil {
		d.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(d.sessCtx)
	done := make(chan struct{})
	d.supCancel, d.supDone = cancel, done
	sup := d.sup
	d.mu.Unlock()
	d.Log.Printf("wake: starting rospo")
	d.relay.ResetBackoff()
	go func() {
		defer close(done)
		sup.Run(ctx)
	}()
	d.notify()
}

func (d *Daemon) sleep(why string) {
	d.mu.Lock()
	cancel, done := d.supCancel, d.supDone
	d.supCancel, d.supDone = nil, nil
	d.mu.Unlock()
	if cancel == nil {
		return
	}
	d.Log.Printf("sleep (%s): stopping rospo", why)
	cancel()
	d.relay.CloseAll()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		d.Log.Printf("rospo did not stop in time")
	}
	d.notify()
}

func (d *Daemon) waitForInstanceKeys(ctx context.Context) bool {
	delay := 5 * time.Second
	for {
		d.mu.Lock()
		st := d.st
		d.mu.Unlock()
		if st.HasInstanceKeys() {
			return true
		}
		k, err := device.FetchKeys(ctx, d.S.Link(st.LinkURL), st.Token)
		if err == nil {
			pub, hostPub := k.InstancePubKey, k.InstanceHostPubKey
			if err = login.NormalizeInstanceKeys(&pub, &hostPub); err == nil {
				next := *st
				next.InstancePubKey, next.InstanceHostPubKey = pub, hostPub
				if err = state.Save(d.L.StateFile(), &next); err == nil {
					d.mu.Lock()
					d.st = &next
					d.keysWaitErr = ""
					d.mu.Unlock()
					d.Log.Printf("instance keys received")
					d.notify()
					return true
				}
			}
		}
		if ctx.Err() != nil {
			return false
		}
		d.mu.Lock()
		d.keysWaitErr = err.Error()
		d.mu.Unlock()
		d.notify()
		d.Log.Printf("instance keys not available (%v); retrying in %s", err, delay)
		if !sleepCtx(ctx, delay) {
			return false
		}
		if delay < 5*time.Minute {
			delay *= 2
		}
	}
}

func (d *Daemon) reportDevice(ctx context.Context) {
	delay := 2 * time.Second
	for {
		d.mu.Lock()
		st := d.st
		d.mu.Unlock()
		info := device.Collect(d.tools, d.L.Exe)
		info.DeviceID = st.DeviceID
		err := device.Post(ctx, d.S.Link(st.LinkURL), st.Token, info)
		if err == nil {
			d.Log.Printf("device.json sent (%d environment variables, drives %v)", len(info.Env), info.Drives)
			return
		}
		if ctx.Err() != nil {
			return
		}
		d.Log.Printf("device.json not sent: %v", err)
		if errors.Is(err, device.ErrUnauthorized) {
			delay = 5 * time.Minute
		}
		if !sleepCtx(ctx, time.Duration(float64(delay)*(0.8+0.4*rand.Float64()))) {
			return
		}
		if delay < 5*time.Minute {
			delay *= 2
		}
	}
}

func (d *Daemon) prepareRospo() error {
	d.mu.Lock()
	st := d.st
	d.mu.Unlock()
	if !st.HasInstanceKeys() {
		return errors.New("instance keys missing")
	}
	if _, _, err := d.ensureKeys(); err != nil {
		return err
	}
	port, err := rospo.FreePort()
	if err != nil {
		return err
	}
	return rospo.WriteFiles(d.L, rospo.Params{
		ForwardPort:        d.relay.Port(),
		SSHDPort:           port,
		Shell:              d.tools.RospoShell,
		InstancePubKey:     st.InstancePubKey,
		InstanceHostPubKey: st.InstanceHostPubKey,
	})
}

func (d *Daemon) rospoEnv() []string {
	var env []string
	userPath := ""
	have := map[string]bool{}
	for _, kv := range os.Environ() {
		i := strings.IndexByte(kv, '=')
		if i <= 0 {
			continue
		}
		k := kv[:i]
		have[strings.ToUpper(k)] = true
		if strings.HasPrefix(strings.ToUpper(k), "TUBBYFISH_LINK_") {
			continue
		}
		if isPathKey(k) {
			userPath = kv[i+1:]
			continue
		}
		env = append(env, kv)
	}
	for k, v := range d.tools.Env {
		if !have[strings.ToUpper(k)] {
			env = append(env, k+"="+v)
		}
	}
	return append(env, "PATH="+tools.PathWithPrepend(d.tools.PathPrepend, userPath))
}

func isPathKey(k string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(k, "PATH")
	}
	return k == "PATH"
}
