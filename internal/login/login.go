package login

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"tubbyfish.com/link/internal/buildinfo"
	"tubbyfish.com/link/internal/keys"
	"tubbyfish.com/link/internal/settings"
)

type StartRequest struct {
	Name                string `json:"name"`
	Platform            string `json:"platform"`
	ClientID            string `json:"clientId"`
	CodeChallenge       string `json:"codeChallenge"`
	CodeChallengeMethod string `json:"codeChallengeMethod"`
	ClientPubKey        string `json:"clientPubKey"`
	HostPubKey          string `json:"hostPubKey"`

	CallbackPort int `json:"callbackPort,omitempty"`
}

type grantRequest struct {
	Code         string `json:"code"`
	Secret       string `json:"secret"`
	CodeVerifier string `json:"codeVerifier"`
	Grant        string `json:"grant"`
}

var grantRE = regexp.MustCompile(`^[A-Za-z0-9_-]{20,128}$`)

type StartResponse struct {
	Code      string `json:"code"`
	Secret    string `json:"secret"`
	VerifyURL string `json:"verifyUrl"`
	Interval  int    `json:"interval"`
	ExpiresIn int    `json:"expiresIn"`
	ExpiresAt string `json:"expiresAt"`
}

type pollRequest struct {
	Code         string `json:"code"`
	Secret       string `json:"secret"`
	CodeVerifier string `json:"codeVerifier"`
}

type Approved struct {
	Status             string `json:"status"`
	Token              string `json:"token"`
	DeviceID           string `json:"deviceId"`
	AccountID          string `json:"accountId"`
	Email              string `json:"email,omitempty"`
	URL                string `json:"url"`
	LinkURL            string `json:"linkUrl"`
	InstancePubKey     string `json:"instancePubKey"`
	InstanceHostPubKey string `json:"instanceHostPubKey"`

	Interval int `json:"interval,omitempty"`
}

var (
	ErrExpired = errors.New("the sign-in code expired")
	ErrDenied  = errors.New("the server refused the sign-in request")
)

type Client struct {
	BaseURL string
	HTTP    *http.Client

	Sleep func(ctx context.Context, d time.Duration) error
	Now   func() time.Time
}

func NewClient(base string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(base, "/"),
		HTTP:    &http.Client{Timeout: 20 * time.Second},
		Sleep:   sleepCtx,
		Now:     time.Now,
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func NewPKCE() (verifier, challenge string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(buf)
	return verifier, Challenge(verifier), nil
}

func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type Params struct {
	Name         string
	Platform     string
	ClientPubKey string
	HostPubKey   string

	OnCode func(code, verifyURL string)

	AppURL string
}

type callback struct {
	c      *Client
	start  *StartResponse
	verify string
	appURL string
	mu     sync.Mutex
	done   bool
}

func (cb *callback) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/callback" || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	grant := r.URL.Query().Get("grant")
	if !grantRE.MatchString(grant) {
		failPage(w, http.StatusBadRequest)
		return
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()
	if !cb.done {
		var out struct {
			OK bool `json:"ok"`
		}
		_, err := cb.c.post(r.Context(), "/account-api/device/grant",
			grantRequest{Code: cb.start.Code, Secret: cb.start.Secret, CodeVerifier: cb.verify, Grant: grant}, &out)
		if err != nil || !out.OK {
			failPage(w, http.StatusBadGateway)
			return
		}
		cb.done = true
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, cb.appURL, http.StatusFound)
}

func failPage(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	msg := "登录没有完成。请点电脑托盘（菜单栏）里的 TubbyFish Link 图标，选「重新登录」。<br>" +
		"Sign-in didn't finish. Click the TubbyFish Link icon in the system tray (menu bar) and choose Sign in again."
	fmt.Fprintf(w, "<!doctype html><meta charset=utf-8><title>TubbyFish Link</title>"+
		"<body style=\"font:16px system-ui;max-width:32rem;margin:4rem auto;padding:0 1rem\"><p>%s</p>", msg)
}

func listenLoopback() (net.Listener, int) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, 0
	}
	return ln, ln.Addr().(*net.TCPAddr).Port
}

func (c *Client) Run(ctx context.Context, p Params) (*Approved, error) {
	verifier, challenge, err := NewPKCE()
	if err != nil {
		return nil, err
	}
	ln, port := listenLoopback()
	if ln != nil {
		defer ln.Close()
	}
	req := StartRequest{
		CallbackPort:        port,
		Name:                p.Name,
		Platform:            p.Platform,
		ClientID:            buildinfo.ClientID,
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
		ClientPubKey:        p.ClientPubKey,
		HostPubKey:          p.HostPubKey,
	}
	var start StartResponse
	if _, err := c.post(ctx, "/account-api/device/start", req, &start); err != nil {
		return nil, fmt.Errorf("start sign-in: %w", err)
	}
	if start.Code == "" || start.Secret == "" || start.VerifyURL == "" {
		return nil, errors.New("start sign-in: incomplete reply from server")
	}
	if err := settings.CheckHTTPURL(start.VerifyURL); err != nil {
		return nil, fmt.Errorf("start sign-in: bad verifyUrl: %w", err)
	}

	interval := time.Duration(start.Interval) * time.Second
	if interval < time.Second {
		interval = 5 * time.Second
	}
	if interval > time.Minute {
		interval = time.Minute
	}
	now := c.Now()
	deadline := now.Add(10 * time.Minute)
	if start.ExpiresIn > 0 {
		deadline = now.Add(time.Duration(start.ExpiresIn) * time.Second)
	} else if start.ExpiresAt != "" {
		if t, err := time.Parse(time.RFC3339, start.ExpiresAt); err == nil {
			deadline = t
		}
	}
	if max := now.Add(30 * time.Minute); deadline.After(max) {
		deadline = max
	}

	if ln != nil {
		appURL := p.AppURL
		if settings.CheckHTTPURL(appURL) != nil {
			appURL = buildinfo.DefaultAppURL
		}
		srv := &http.Server{
			Handler:           &callback{c: c, start: &start, verify: verifier, appURL: appURL},
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() { _ = srv.Serve(ln) }()
		defer srv.Close()
	}

	if p.OnCode != nil {
		p.OnCode(start.Code, start.VerifyURL)
	}

	extra := time.Duration(0)
	for {
		if err := c.Sleep(ctx, interval+extra); err != nil {
			return nil, err
		}
		if c.Now().After(deadline) {
			return nil, ErrExpired
		}
		var res Approved
		status, err := c.post(ctx, "/account-api/device/poll", pollRequest{Code: start.Code, Secret: start.Secret, CodeVerifier: verifier}, &res)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if status >= 400 && status < 500 && status != http.StatusTooManyRequests && status != http.StatusRequestTimeout {
				return nil, fmt.Errorf("%w (HTTP %d)", ErrDenied, status)
			}

			if extra == 0 {
				extra = 2 * time.Second
			} else if extra < 30*time.Second {
				extra *= 2
			}
			continue
		}
		extra = 0
		switch res.Status {
		case "pending":
		case "slow_down":

			if next := time.Duration(res.Interval) * time.Second; next > interval {
				interval = next
			} else {
				interval += 5 * time.Second
			}
			if interval > time.Minute {
				interval = time.Minute
			}
		case "expired":
			return nil, ErrExpired
		case "approved":
			if err := validate(&res); err != nil {
				return nil, fmt.Errorf("approved reply rejected: %w", err)
			}
			return &res, nil
		default:
			return nil, fmt.Errorf("unexpected sign-in status %q", res.Status)
		}
	}
}

func validate(a *Approved) error {
	if a.Token == "" || a.DeviceID == "" || a.AccountID == "" {
		return errors.New("missing token, deviceId or accountId")
	}
	if strings.ContainsAny(a.Token, " \r\n\t") {
		return errors.New("token contains whitespace")
	}
	if a.LinkURL == "" {
		return errors.New("missing linkUrl")
	}
	if err := settings.CheckLinkURL(a.LinkURL); err != nil {
		return fmt.Errorf("linkUrl: %w", err)
	}

	a.Email = strings.TrimSpace(a.Email)
	if len(a.Email) > 254 || strings.ContainsFunc(a.Email, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		a.Email = ""
	}
	if a.URL != "" {
		if err := settings.CheckHTTPURL(a.URL); err != nil {
			a.URL = ""
		}
	}

	return NormalizeInstanceKeys(&a.InstancePubKey, &a.InstanceHostPubKey)
}

func NormalizeInstanceKeys(pub, hostPub *string) error {
	var err error
	if *pub != "" {
		if *pub, err = keys.Normalize(*pub); err != nil {
			return fmt.Errorf("instancePubKey: %w", err)
		}
	}
	if *hostPub != "" {
		if *hostPub, err = keys.Normalize(*hostPub); err != nil {
			return fmt.Errorf("instanceHostPubKey: %w", err)
		}
	}
	return nil
}

func (c *Client) post(ctx context.Context, path string, body, out any) (int, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "tubbyfish-link/"+buildinfo.Version)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return resp.StatusCode, fmt.Errorf("bad JSON from server: %w", err)
	}
	return resp.StatusCode, nil
}
