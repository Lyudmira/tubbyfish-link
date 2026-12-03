package control

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"tubbyfish.com/link/internal/fsutil"
)

type fileInfo struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
	Pid   int    `json:"pid"`
}

type Handler interface {
	StatusJSON() any
	Restart()
	Quit()
	Logout()
	Login()
	Open()
}

type Server struct {
	file string
	srv  *http.Server
	ln   net.Listener
}

const header = "X-TubbyFish-Link-Control"

func Start(file string, h Handler) (*Server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		ln.Close()
		return nil, err
	}
	token := hex.EncodeToString(buf)
	mux := http.NewServeMux()
	auth := func(f func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get(header)), []byte(token)) != 1 {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			f(w, r)
		}
	}
	post := func(action func()) http.HandlerFunc {
		return auth(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.Error(w, "POST only", http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"ok":true}` + "\n"))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}

			go func() {
				time.Sleep(300 * time.Millisecond)
				action()
			}()
		})
	}
	mux.HandleFunc("/status", auth(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		enc.Encode(h.StatusJSON())
	}))
	mux.HandleFunc("/restart", post(h.Restart))
	mux.HandleFunc("/quit", post(h.Quit))
	mux.HandleFunc("/logout", post(h.Logout))
	mux.HandleFunc("/login", post(h.Login))
	mux.HandleFunc("/open", post(h.Open))
	s := &Server{file: file, ln: ln, srv: &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}}
	info := fileInfo{Port: ln.Addr().(*net.TCPAddr).Port, Token: token, Pid: os.Getpid()}
	b, _ := json.Marshal(info)
	if err := fsutil.WriteFileAtomic(file, b, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	go s.srv.Serve(ln)
	return s, nil
}

func (s *Server) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	s.srv.Shutdown(ctx)
	os.Remove(s.file)
}

var ErrNotRunning = errors.New("tubbyfish-link is not running")

func Call(file, path string) ([]byte, int, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, 0, ErrNotRunning
	}
	var info fileInfo
	if err := json.Unmarshal(b, &info); err != nil || info.Port == 0 {
		return nil, 0, ErrNotRunning
	}
	method := http.MethodPost
	if path == "/status" {
		method = http.MethodGet
	}
	req, _ := http.NewRequest(method, "http://127.0.0.1:"+strconv.Itoa(info.Port)+path, nil)
	req.Header.Set(header, info.Token)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return nil, 0, ErrNotRunning
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return body, info.Pid, fmt.Errorf("control: HTTP %d", resp.StatusCode)
	}
	return body, info.Pid, nil
}
