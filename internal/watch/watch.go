package watch

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	OpCreate = "create"
	OpWrite  = "write"
	OpRemove = "remove"
	OpRename = "rename"
	OpChmod  = "chmod"
)

type Event struct {
	Type    string  `json:"type"`
	Rel     *string `json:"rel,omitempty"`
	Op      string  `json:"op,omitempty"`
	Message string  `json:"message,omitempty"`
}

type raw struct {
	path     string
	op       string
	overflow bool
	err      error
}

type Options struct {
	Root      string
	Recursive bool

	Coalesce time.Duration
}

func Rel(root, path string) (string, bool) {
	r, err := filepath.Rel(root, path)
	if err != nil {
		return "", false
	}
	r = filepath.ToSlash(r)
	if r == "." {
		return "", true
	}
	if r == ".." || strings.HasPrefix(r, "../") {
		return "", false
	}
	return r, true
}

func Run(ctx context.Context, opt Options, out io.Writer) error {
	if opt.Coalesce == 0 {
		opt.Coalesce = 50 * time.Millisecond
	}
	w := bufio.NewWriter(out)
	enc := json.NewEncoder(w)
	var mu sync.Mutex
	var writeErr error
	emit := func(evs []Event) {
		mu.Lock()
		defer mu.Unlock()
		for i := range evs {
			if err := enc.Encode(&evs[i]); err != nil && writeErr == nil {
				writeErr = err
			}
		}
		if err := w.Flush(); err != nil && writeErr == nil {
			writeErr = err
		}
	}

	events := make(chan raw, 1024)
	bctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ready := make(chan error, 1)
	go backend(bctx, opt.Root, opt.Recursive, events, ready)
	if err := <-ready; err != nil {
		emit([]Event{{Type: "error", Message: err.Error()}})
		return err
	}
	emit([]Event{{Type: "ready"}})

	type key struct{ rel, op string }
	pending := map[key]bool{}
	var order []Event
	var timer <-chan time.Time
	flush := func() {
		if len(order) > 0 {
			emit(order)
		}
		order = nil
		pending = map[key]bool{}
		timer = nil
	}
	for {
		select {
		case <-ctx.Done():
			flush()
			return nil
		case r, ok := <-events:
			if !ok {
				flush()
				return nil
			}
			if r.err != nil {
				flush()
				emit([]Event{{Type: "error", Message: r.err.Error()}})
				return r.err
			}
			var ev Event
			var k key
			if r.overflow {
				ev, k = Event{Type: "overflow"}, key{"\x00overflow", ""}
			} else {
				ev = Event{Type: "change", Op: r.op}
				if rel, ok := Rel(opt.Root, r.path); ok {
					ev.Rel = &rel
					k = key{rel, r.op}
				} else {
					k = key{"\x00unknown", r.op}
				}
			}
			if !pending[k] {
				pending[k] = true
				order = append(order, ev)
			}
			if timer == nil {
				timer = time.After(opt.Coalesce)
			}
		case <-timer:
			flush()
		}
		mu.Lock()
		failed := writeErr
		mu.Unlock()
		if failed != nil {
			return failed
		}
	}
}
