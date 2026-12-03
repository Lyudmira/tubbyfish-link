package rospo

import (
	"bufio"
	"context"
	"io"
	"log"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"tubbyfish.com/link/internal/logx"
	"tubbyfish.com/link/internal/proc"
)

type Health struct {
	Running        bool      `json:"running"`
	Pid            int       `json:"pid,omitempty"`
	Starts         int       `json:"starts"`
	Since          time.Time `json:"since,omitempty"`
	TunnelUp       bool      `json:"tunnelUp"`
	TunnelSince    time.Time `json:"tunnelSince,omitempty"`
	HostKeyProblem bool      `json:"hostKeyProblem,omitempty"`
	LastExit       string    `json:"lastExit,omitempty"`
	LastError      string    `json:"lastError,omitempty"`
}

type Supervisor struct {
	Exe     string
	Dir     string
	Env     []string
	PidFile string
	Job     *proc.Job
	Log     *log.Logger
	Out     io.Writer

	Prepare  func() error
	OnChange func()

	MinBackoff, MaxBackoff time.Duration

	HealthyAfter time.Duration

	mu      sync.Mutex
	h       Health
	proc    *os.Process
	kick    chan struct{}
	stopped bool
}

func (s *Supervisor) Health() Health {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.h
}

func (s *Supervisor) changed() {
	if s.OnChange != nil {
		s.OnChange()
	}
}

func (s *Supervisor) Restart() {
	s.mu.Lock()
	p := s.proc
	kick := s.kick
	s.mu.Unlock()
	if p != nil {
		p.Kill()
	}
	if kick != nil {
		select {
		case kick <- struct{}{}:
		default:
		}
	}
}

func (s *Supervisor) Run(ctx context.Context) {
	if s.MinBackoff == 0 {
		s.MinBackoff = time.Second
	}
	if s.MaxBackoff == 0 {
		s.MaxBackoff = 60 * time.Second
	}
	if s.HealthyAfter == 0 {
		s.HealthyAfter = 60 * time.Second
	}
	s.mu.Lock()
	s.kick = make(chan struct{}, 1)
	s.mu.Unlock()

	if proc.KillStale(s.PidFile, s.Exe) {
		s.Log.Printf("rospo: killed a rospo left over from an earlier run")
	}
	delay := s.MinBackoff
	for ctx.Err() == nil {
		started := time.Now()
		err := s.runOnce(ctx)
		if ctx.Err() != nil {
			break
		}
		ran := time.Since(started)
		if ran >= s.HealthyAfter {
			delay = s.MinBackoff
		}
		wait := jitter(delay)
		s.mu.Lock()
		if err != nil {
			s.h.LastError = err.Error()
		}
		s.mu.Unlock()
		s.changed()
		s.Log.Printf("rospo: restarting in %s", wait.Round(100*time.Millisecond))
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
		case <-t.C:
		case <-s.kick:
			t.Stop()
			delay = s.MinBackoff
			continue
		}
		delay *= 2
		if delay > s.MaxBackoff {
			delay = s.MaxBackoff
		}
	}
	os.Remove(s.PidFile)
}

func jitter(d time.Duration) time.Duration {
	return time.Duration(float64(d) * (0.8 + 0.4*rand.Float64()))
}

func (s *Supervisor) runOnce(ctx context.Context) error {

	select {
	case <-s.kick:
	default:
	}
	if err := s.Prepare(); err != nil {
		s.Log.Printf("rospo: cannot prepare config: %v", err)
		return err
	}
	pr, pw := io.Pipe()

	child, err := proc.StartChild(s.Exe, []string{"run", "rospo/conf.yaml"}, s.Dir, s.Env, pw)
	if err != nil {
		pw.Close()
		s.Log.Printf("rospo: start failed: %v", err)
		return err
	}
	if err := s.Job.Add(child.Process); err != nil {
		s.Log.Printf("rospo: could not attach to job object: %v", err)
	}
	os.WriteFile(s.PidFile, []byte(strconv.Itoa(child.Process.Pid)+"\n"), 0o600)
	s.mu.Lock()
	s.proc = child.Process
	s.h.Running = true
	s.h.Pid = child.Process.Pid
	s.h.Starts++
	s.h.Since = time.Now()
	s.h.TunnelUp = false
	s.h.HostKeyProblem = false
	s.mu.Unlock()
	s.changed()
	s.Log.Printf("rospo: started pid %d", child.Process.Pid)

	scanDone := make(chan struct{})
	go func() {
		s.scan(pr)
		close(scanDone)
	}()

	type result struct {
		exit string
		err  error
	}
	waitDone := make(chan result, 1)
	go func() {
		exit, err := child.Wait()
		waitDone <- result{exit, err}
	}()
	var res result
	select {
	case res = <-waitDone:
	case <-ctx.Done():
		proc.Terminate(child.Process)
		select {
		case res = <-waitDone:
		case <-time.After(3 * time.Second):
			child.Process.Kill()
			res = <-waitDone
		}
	}
	pw.Close()
	<-scanDone

	exit, err := res.exit, res.err
	s.mu.Lock()
	s.proc = nil
	s.h.Running = false
	s.h.Pid = 0
	s.h.TunnelUp = false
	s.h.LastExit = exit
	s.mu.Unlock()
	s.changed()
	s.Log.Printf("rospo: %s", exit)
	return err
}

func (s *Supervisor) scan(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	inSetenv := false
	for sc.Scan() {
		raw := logx.StripANSI(sc.Text())

		if logx.IsRospoRecord(raw) {
			inSetenv = strings.Contains(raw, "setenv: ")
		} else if inSetenv {
			raw = "<redacted continuation>"
		}
		line := logx.RedactRospoLine(raw)
		if s.Out != nil {
			io.WriteString(s.Out, line+"\n")
		}
		s.observe(line)
	}
	io.Copy(io.Discard, r)
}

func (s *Supervisor) observe(line string) {
	changed := false
	s.mu.Lock()
	switch {
	case strings.Contains(line, "reverse connected"):
		s.h.TunnelUp, s.h.TunnelSince, s.h.HostKeyProblem = true, time.Now(), false
		changed = true
	case strings.Contains(line, "is not a key of"), strings.Contains(line, "is not trusted"):
		s.h.TunnelUp, s.h.HostKeyProblem = false, true
		changed = true
	case strings.Contains(line, "error while sending keep alive"),
		strings.Contains(line, "dial INTO remote server error"),
		strings.Contains(line, "error while connecting"),
		strings.Contains(line, "listen open port ON remote server error"):
		if s.h.TunnelUp {
			changed = true
		}
		s.h.TunnelUp = false
	}
	s.mu.Unlock()
	if changed {
		s.changed()
	}
}
