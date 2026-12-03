package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"tubbyfish.com/link/internal/buildinfo"
)

type Settings struct {
	AccountAPI string `json:"accountApi,omitempty"`
	AppURL     string `json:"appUrl,omitempty"`
	NoBrowser  bool   `json:"noBrowser,omitempty"`
	LinkURL    string `json:"linkUrl,omitempty"`
}

func (s *Settings) Link(fromServer string) string {
	if s != nil && s.LinkURL != "" {
		return s.LinkURL
	}
	return fromServer
}

func Load(configPath string) (*Settings, error) {
	s := &Settings{}
	if b, err := os.ReadFile(configPath); err == nil {
		if err := json.Unmarshal(b, s); err != nil {
			return nil, fmt.Errorf("config.json: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if v := strings.TrimSpace(os.Getenv("TUBBYFISH_LINK_ACCOUNT_API")); v != "" {
		s.AccountAPI = v
	}
	if v := strings.TrimSpace(os.Getenv("TUBBYFISH_LINK_APP_URL")); v != "" {
		s.AppURL = v
	}
	if os.Getenv("TUBBYFISH_LINK_NO_BROWSER") == "1" {
		s.NoBrowser = true
	}
	if v := strings.TrimSpace(os.Getenv("TUBBYFISH_LINK_LINK_URL")); v != "" {
		s.LinkURL = v
	}
	if s.LinkURL != "" {
		s.LinkURL = strings.TrimRight(s.LinkURL, "/")
		if err := CheckLinkURL(s.LinkURL); err != nil {
			return nil, fmt.Errorf("linkUrl: %w", err)
		}
	}
	if s.AccountAPI == "" {
		s.AccountAPI = buildinfo.DefaultAccountAPI
	}
	if s.AppURL == "" {
		s.AppURL = buildinfo.DefaultAppURL
	}
	s.AccountAPI = strings.TrimRight(s.AccountAPI, "/")
	if err := CheckHTTPURL(s.AccountAPI); err != nil {
		return nil, fmt.Errorf("accountApi: %w", err)
	}
	if err := CheckHTTPURL(s.AppURL); err != nil {
		return nil, fmt.Errorf("appUrl: %w", err)
	}
	return s, nil
}

func IsLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func CheckHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !IsLoopbackHost(u.Hostname()) {
			return errors.New("plain http is only allowed for localhost")
		}
	default:
		return fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return errors.New("missing host")
	}
	return nil
}

func CheckLinkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	switch u.Scheme {
	case "wss":
	case "ws":
		if !IsLoopbackHost(u.Hostname()) {
			return errors.New("plain ws is only allowed for localhost")
		}
	default:
		return fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return errors.New("missing host")
	}
	return nil
}

func LinkWSURL(linkURL, suffix string) (string, error) {
	u, err := url.Parse(linkURL)
	if err != nil {
		return "", err
	}
	if u.Scheme != "wss" && u.Scheme != "ws" {
		return "", fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/") + suffix
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

func LinkHTTPURL(linkURL, suffix string) (string, error) {
	u, err := url.Parse(linkURL)
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "wss":
		u.Scheme = "https"
	case "ws":
		u.Scheme = "http"
	default:
		return "", fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/") + suffix
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}
