package logx

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Daily struct {
	Dir    string
	Prefix string
	Keep   int
	Now    func() time.Time

	mu  sync.Mutex
	day string
	f   *os.File
}

func NewDaily(dir, prefix string) *Daily {
	return &Daily{Dir: dir, Prefix: prefix, Keep: 14, Now: time.Now}
}

func (d *Daily) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	day := d.Now().Format("2006-01-02")
	if d.f == nil || day != d.day {
		if d.f != nil {
			d.f.Close()
			d.f = nil
		}
		if err := os.MkdirAll(d.Dir, 0o700); err != nil {
			return 0, err
		}
		f, err := os.OpenFile(filepath.Join(d.Dir, fmt.Sprintf("%s-%s.log", d.Prefix, day)), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return 0, err
		}
		d.f, d.day = f, day
		d.prune()
	}
	return d.f.Write(p)
}

func (d *Daily) prune() {
	matches, _ := filepath.Glob(filepath.Join(d.Dir, d.Prefix+"-????-??-??.log"))
	if len(matches) <= d.Keep {
		return
	}
	sort.Strings(matches)
	for _, m := range matches[:len(matches)-d.Keep] {
		_ = os.Remove(m)
	}
}

func (d *Daily) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.f != nil {
		err := d.f.Close()
		d.f = nil
		return err
	}
	return nil
}

func StripANSI(s string) string {
	if !strings.ContainsRune(s, 0x1b) && !strings.ContainsRune(s, '\r') {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && !(s[j] >= 0x40 && s[j] <= 0x7e) {
				j++
			}
			i = j
			continue
		}
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == ']' {
			j := i + 2
			for j < len(s) && s[j] != 0x07 && !(s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\') {
				j++
			}
			if j < len(s) && s[j] == 0x1b {
				j++
			}
			i = j
			continue
		}
		if s[i] == 0x1b || s[i] == '\r' {
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func IsRospoRecord(line string) bool {
	if !strings.HasPrefix(line, "[") {
		return false
	}
	end := strings.IndexByte(line, ']')
	return end > 1 && end <= 10
}

func RedactRospoLine(line string) string {
	if i := strings.Index(line, "setenv: "); i >= 0 {
		rest := line[i+len("setenv: "):]
		if eq := strings.IndexByte(rest, '='); eq >= 0 {
			return line[:i] + "setenv: " + rest[:eq] + "=<redacted>"
		}
	}
	return line
}
