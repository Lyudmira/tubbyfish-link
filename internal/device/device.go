package device

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"tubbyfish.com/link/internal/buildinfo"
	"tubbyfish.com/link/internal/paths"
	"tubbyfish.com/link/internal/settings"
	"tubbyfish.com/link/internal/tools"
)

type Info struct {
	Platform    string            `json:"platform"`
	Hostname    string            `json:"hostname"`
	Home        string            `json:"home"`
	HomeNative  string            `json:"homeNative"`
	Drives      []string          `json:"drives"`
	Shell       string            `json:"shell"`
	Rg          string            `json:"rg"`
	PathPrepend []string          `json:"pathPrepend"`
	Env         map[string]string `json:"env"`
	LinkVersion string            `json:"linkVersion"`

	Link string `json:"link,omitempty"`

	DeviceID string `json:"deviceId,omitempty"`
}

func Platform() string {
	if runtime.GOOS == "windows" {
		return "win32"
	}
	return runtime.GOOS
}

func Hostname() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "computer"
	}
	return h
}

func Collect(t *tools.Tools, exe string) *Info {
	homeNative, _ := os.UserHomeDir()
	info := &Info{
		Platform:    Platform(),
		Hostname:    Hostname(),
		HomeNative:  homeNative,
		Home:        homeNative,
		Drives:      []string{},
		Shell:       paths.ForwardSlashes(t.Shell),
		Rg:          paths.ForwardSlashes(t.Rg),
		PathPrepend: []string{},
		Env:         userEnv(),
		LinkVersion: buildinfo.Version,
		Link:        exe,
	}
	if runtime.GOOS == "windows" {
		info.Home = paths.WinToPosix(homeNative)
		info.Drives = drives()
		info.Link = paths.WinToPosix(exe)
	}
	for k, v := range t.Env {
		if _, ok := lookupFold(info.Env, k); !ok {
			info.Env[k] = v
		}
	}
	for _, p := range t.PathPrepend {
		info.PathPrepend = append(info.PathPrepend, paths.ForwardSlashes(p))
	}
	return info
}

func envFromList(list []string) map[string]string {
	env := map[string]string{}
	for _, kv := range list {
		i := strings.IndexByte(kv, '=')
		if i <= 0 {
			continue
		}
		k := kv[:i]
		if j := strings.LastIndexAny(k, "\r\n"); j >= 0 {

			k = k[j+1:]
		}
		if k == "" || strings.ContainsAny(k, " \t") {
			continue
		}
		if strings.HasPrefix(strings.ToUpper(k), "TUBBYFISH_LINK_") {
			continue
		}
		env[k] = kv[i+1:]
	}
	return env
}

func lookupFold(m map[string]string, key string) (string, bool) {
	if runtime.GOOS != "windows" {
		v, ok := m[key]
		return v, ok
	}
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return "", false
}

func SortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

var ErrUnauthorized = errors.New("device token rejected")

func Post(ctx context.Context, linkURL, token string, info *Info) error {
	u, err := settings.LinkHTTPURL(linkURL, "/device")
	if err != nil {
		return err
	}
	body, err := json.Marshal(info)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "tubbyfish-link/"+buildinfo.Version)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return ErrUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

type Keys struct {
	InstancePubKey     string `json:"instancePubKey"`
	InstanceHostPubKey string `json:"instanceHostPubKey"`
}

var ErrKeysNotReady = errors.New("instance keys not available yet")

func FetchKeys(ctx context.Context, linkURL, token string) (*Keys, error) {
	u, err := settings.LinkHTTPURL(linkURL, "/keys")
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", "tubbyfish-link/"+buildinfo.Version)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, ErrUnauthorized
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusServiceUnavailable:
		return nil, ErrKeysNotReady
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var k Keys
	if err := json.Unmarshal(data, &k); err != nil {
		return nil, fmt.Errorf("bad JSON: %w", err)
	}
	if k.InstancePubKey == "" || k.InstanceHostPubKey == "" {
		return nil, ErrKeysNotReady
	}
	return &k, nil
}

func NotifyLogout(ctx context.Context, linkURL, token string) error {
	u, err := settings.LinkHTTPURL(linkURL, "/logout")
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader("{}"))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "tubbyfish-link/"+buildinfo.Version)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode <= 299 || resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusUnauthorized {
		return nil
	}
	return fmt.Errorf("HTTP %d", resp.StatusCode)
}
