package presence

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"tubbyfish.com/link/internal/buildinfo"
)

const CloseTokenInvalid = 4003

type Status struct {
	Connected    bool      `json:"connected"`
	Since        time.Time `json:"since,omitempty"`
	Failures     int       `json:"failures"`
	LastError    string    `json:"lastError,omitempty"`
	Unauthorized bool      `json:"unauthorized"`
	LastCommand  string    `json:"lastCommand,omitempty"`
}

type Client struct {
	URL   string
	Token string
	Log   *log.Logger

	OnWake, OnSleep func()
	OnChange        func()

	MinBackoff, MaxBackoff, StableAfter, PingInterval, DialTimeout time.Duration

	mu sync.Mutex
	st Status
}

func New(url, token string, logger *log.Logger) *Client {
	return &Client{
		URL: url, Token: token, Log: logger,
		MinBackoff: time.Second, MaxBackoff: 60 * time.Second, StableAfter: 10 * time.Second,
		PingInterval: 30 * time.Second, DialTimeout: 30 * time.Second,
	}
}

func (c *Client) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.st
}

func (c *Client) update(f func(*Status)) {
	c.mu.Lock()
	f(&c.st)
	c.mu.Unlock()
	if c.OnChange != nil {
		c.OnChange()
	}
}

type message struct {
	Type        string `json:"type"`
	LinkVersion string `json:"linkVersion,omitempty"`
}

func (c *Client) Run(ctx context.Context) {
	failures := 0
	for ctx.Err() == nil {
		started := time.Now()
		unauthorized, err := c.once(ctx)
		if ctx.Err() != nil {
			break
		}
		if time.Since(started) >= c.StableAfter && !unauthorized {
			failures = 0
		}
		failures++
		wait := backoff(c.MinBackoff, c.MaxBackoff, failures)
		if unauthorized {
			wait = 5 * time.Minute
		}
		msg := "closed"
		if err != nil {
			msg = err.Error()
		}
		c.update(func(s *Status) {
			s.Connected = false
			s.Failures = failures
			s.LastError = msg
			s.Unauthorized = unauthorized
		})
		c.Log.Printf("presence: %s; reconnecting in %s", msg, wait.Round(100*time.Millisecond))
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
		case <-t.C:
		}
	}
	c.update(func(s *Status) { s.Connected = false })
}

func backoff(min, max time.Duration, failures int) time.Duration {
	d := min
	for i := 1; i < failures && d < max; i++ {
		d *= 2
	}
	if d > max {
		d = max
	}
	j := time.Duration(float64(d) * (0.8 + 0.4*rand.Float64()))
	if j > max {
		j = max
	}
	return j
}

func (c *Client) once(ctx context.Context) (bool, error) {
	dctx, cancel := context.WithTimeout(ctx, c.DialTimeout)
	ws, resp, err := websocket.Dial(dctx, c.URL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + c.Token},
			"User-Agent":    []string{"tubbyfish-link/" + buildinfo.Version},
		},
	})
	cancel()
	if err != nil {
		if resp != nil {
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
				return true, errors.New("token rejected (HTTP " + resp.Status + ")")
			}
			return false, errors.New("gateway answered HTTP " + resp.Status)
		}
		return false, err
	}
	defer ws.CloseNow()
	ws.SetReadLimit(64 << 10)
	cctx, ccancel := context.WithCancel(ctx)
	defer ccancel()

	var writeMu sync.Mutex
	send := func(m message) error {
		b, _ := json.Marshal(m)
		writeMu.Lock()
		defer writeMu.Unlock()
		wctx, wcancel := context.WithTimeout(cctx, 10*time.Second)
		defer wcancel()
		return ws.Write(wctx, websocket.MessageText, b)
	}
	if err := send(message{Type: "hello", LinkVersion: buildinfo.Version}); err != nil {
		return false, err
	}
	c.Log.Printf("presence: connected")
	c.update(func(s *Status) {
		s.Connected, s.Since, s.LastError, s.Unauthorized = true, time.Now(), "", false
	})

	go func() {
		t := time.NewTicker(c.PingInterval)
		defer t.Stop()
		for {
			select {
			case <-cctx.Done():
				return
			case <-t.C:
				pctx, pcancel := context.WithTimeout(cctx, 10*time.Second)
				err := ws.Ping(pctx)
				pcancel()
				if err != nil {
					ws.Close(websocket.StatusGoingAway, "ping timeout")
					return
				}
			}
		}
	}()

	for {
		typ, data, err := ws.Read(cctx)
		if err != nil {
			if websocket.CloseStatus(err) == CloseTokenInvalid {
				return true, errors.New("token rejected (close 4003)")
			}
			return false, err
		}
		if typ != websocket.MessageText {
			continue
		}
		var m message
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch m.Type {
		case "ping":
			if err := send(message{Type: "pong"}); err != nil {
				return false, err
			}
		case "wake":
			c.Log.Printf("presence: wake")
			c.update(func(s *Status) { s.LastCommand = "wake" })
			if c.OnWake != nil {
				c.OnWake()
			}
		case "sleep":
			c.Log.Printf("presence: sleep")
			c.update(func(s *Status) { s.LastCommand = "sleep" })
			if c.OnSleep != nil {
				c.OnSleep()
			}
		}
	}
}
