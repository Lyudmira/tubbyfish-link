package relay

import (
	"context"
	"errors"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"tubbyfish.com/link/internal/buildinfo"
)

type Status struct {
	Active        int       `json:"active"`
	Failures      int       `json:"failures"`
	LastError     string    `json:"lastError,omitempty"`
	LastConnected time.Time `json:"lastConnected,omitempty"`
	Unauthorized  bool      `json:"unauthorized"`
	NextDial      time.Time `json:"nextDial,omitempty"`
}

type Relay struct {
	Log *log.Logger

	Target func() (url, token string, ok bool)

	OnChange func()

	OnInstanceDown func()

	MinBackoff, MaxBackoff time.Duration
	DialTimeout            time.Duration
	PingInterval           time.Duration
	PingTimeout            time.Duration

	StableAfter time.Duration

	ln net.Listener

	mu       sync.Mutex
	st       Status
	sessions map[*session]struct{}
}

type session struct {
	tcp       net.Conn
	ws        *websocket.Conn
	closeCode int
}

const (
	CloseInstanceNotRunning = 4010
	CloseTokenInvalid       = 4003
)

func New(logger *log.Logger, target func() (string, string, bool)) (*Relay, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	return &Relay{
		Log:          logger,
		Target:       target,
		MinBackoff:   time.Second,
		MaxBackoff:   60 * time.Second,
		DialTimeout:  30 * time.Second,
		PingInterval: 15 * time.Second,
		PingTimeout:  10 * time.Second,
		StableAfter:  10 * time.Second,
		ln:           ln,
		sessions:     map[*session]struct{}{},
	}, nil
}

func (r *Relay) Port() int { return r.ln.Addr().(*net.TCPAddr).Port }

func (r *Relay) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.st
}

func (r *Relay) Serve(ctx context.Context) error {
	go func() {
		<-ctx.Done()
		r.ln.Close()
	}()
	for {
		c, err := r.ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				r.CloseAll()
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			r.Log.Printf("relay: accept: %v", err)
			time.Sleep(200 * time.Millisecond)
			continue
		}
		go r.handle(ctx, c)
	}
}

func (r *Relay) CloseAll() {
	r.mu.Lock()
	list := make([]*session, 0, len(r.sessions))
	for s := range r.sessions {
		list = append(list, s)
	}
	r.mu.Unlock()
	for _, s := range list {
		s.tcp.Close()
		s.ws.Close(websocket.StatusGoingAway, "closing")
	}
}

func (r *Relay) ResetBackoff() {
	r.mu.Lock()
	r.st.Failures = 0
	r.st.NextDial = time.Time{}
	r.st.Unauthorized = false
	r.st.LastError = ""
	r.mu.Unlock()
	r.changed()
}

func (r *Relay) changed() {
	if r.OnChange != nil {
		r.OnChange()
	}
}

func (r *Relay) backoff(failures int) time.Duration {
	d := r.MinBackoff
	for i := 1; i < failures && d < r.MaxBackoff; i++ {
		d *= 2
	}
	if d > r.MaxBackoff {
		d = r.MaxBackoff
	}

	j := time.Duration(float64(d) * (0.8 + 0.4*rand.Float64()))
	if j > r.MaxBackoff {
		j = r.MaxBackoff
	}
	return j
}

func (r *Relay) fail(msg string, unauthorized bool) {
	r.mu.Lock()
	r.st.Failures++
	r.st.LastError = msg
	if unauthorized {
		r.st.Unauthorized = true
		r.st.NextDial = time.Now().Add(r.MaxBackoff)
	} else {
		r.st.NextDial = time.Now().Add(r.backoff(r.st.Failures))
	}
	r.mu.Unlock()
	r.changed()
}

func (r *Relay) handle(ctx context.Context, tcp net.Conn) {
	defer tcp.Close()
	if tc, ok := tcp.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
	}
	r.mu.Lock()
	wait := time.Until(r.st.NextDial)
	r.mu.Unlock()
	if wait > 0 {
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
	url, token, ok := r.Target()
	if !ok {
		return
	}
	dctx, cancel := context.WithTimeout(ctx, r.DialTimeout)
	ws, resp, err := websocket.Dial(dctx, url, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + token},
			"User-Agent":    []string{"tubbyfish-link/" + buildinfo.Version},
		},
		CompressionMode: websocket.CompressionDisabled,
	})
	cancel()
	if err != nil {
		unauthorized := resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden)
		msg := err.Error()
		if resp != nil {
			msg = "gateway answered HTTP " + resp.Status
		}
		r.Log.Printf("relay: connect failed: %s", msg)
		r.fail(msg, unauthorized)
		return
	}
	s := &session{tcp: tcp, ws: ws}
	started := time.Now()
	r.mu.Lock()
	r.sessions[s] = struct{}{}
	r.st.Active = len(r.sessions)
	r.st.LastConnected = started
	r.st.Unauthorized = false
	r.st.LastError = ""
	r.mu.Unlock()
	r.changed()
	r.Log.Printf("relay: connected to gateway")

	reason := r.pipe(ctx, s)

	r.mu.Lock()
	delete(r.sessions, s)
	r.st.Active = len(r.sessions)
	r.mu.Unlock()
	lived := time.Since(started)
	r.mu.Lock()
	code := s.closeCode
	r.mu.Unlock()
	r.Log.Printf("relay: session ended after %s (%s)", lived.Round(time.Second), reason)
	switch code {
	case CloseInstanceNotRunning:
		r.Log.Printf("relay: gateway says the instance is not running (4010)")
		if r.OnInstanceDown != nil {
			r.OnInstanceDown()
		}
		return
	case CloseTokenInvalid:
		r.fail("token rejected (close 4003)", true)
		return
	}
	if lived < r.StableAfter {
		r.fail("session ended early: "+reason, false)
	} else {
		r.mu.Lock()
		r.st.Failures = 0
		r.st.NextDial = time.Time{}
		r.mu.Unlock()
		r.changed()
	}
}

func (r *Relay) pipe(ctx context.Context, s *session) string {
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	nc := websocket.NetConn(sctx, s.ws, websocket.MessageBinary)
	defer nc.Close()

	done := make(chan string, 3)
	go func() {
		_, err := io.Copy(nc, s.tcp)
		done <- "local side closed" + errSuffix(err)
	}()
	go func() {
		_, err := io.Copy(s.tcp, nc)
		if code := websocket.CloseStatus(err); code != -1 {
			r.mu.Lock()
			s.closeCode = int(code)
			r.mu.Unlock()
		}
		done <- "gateway closed" + errSuffix(err)
	}()
	go func() {
		t := time.NewTicker(r.PingInterval)
		defer t.Stop()
		for {
			select {
			case <-sctx.Done():
				return
			case <-t.C:
				pctx, pcancel := context.WithTimeout(sctx, r.PingTimeout)
				err := s.ws.Ping(pctx)
				pcancel()
				if err != nil && sctx.Err() == nil {
					done <- "ping failed: " + err.Error()
					return
				}
			}
		}
	}()
	reason := <-done
	s.tcp.Close()
	s.ws.Close(websocket.StatusNormalClosure, "")
	return reason
}

func errSuffix(err error) string {
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		return ""
	}
	return ": " + err.Error()
}
