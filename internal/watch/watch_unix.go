//go:build !windows

package watch

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/fsnotify/fsnotify"
)

func backend(ctx context.Context, root string, recursive bool, out chan<- raw, ready chan<- error) {
	defer close(out)
	w, err := fsnotify.NewBufferedWatcher(4096)
	if err != nil {
		ready <- err
		return
	}
	defer w.Close()
	add := func(dir string) {
		if !recursive {
			if err := w.Add(dir); err != nil {
				out <- raw{overflow: true, path: dir}
			}
			return
		}
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if err := w.Add(p); err != nil {
					out <- raw{overflow: true, path: p}
					return filepath.SkipDir
				}
			}
			return nil
		})
	}
	if err := w.Add(root); err != nil {
		ready <- err
		return
	}
	ready <- nil
	if recursive {
		add(root)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-w.Events:
			if !ok {
				return
			}
			op := OpWrite
			switch {
			case e.Has(fsnotify.Create):
				op = OpCreate
				if recursive {
					if st, err := os.Lstat(e.Name); err == nil && st.IsDir() {
						add(e.Name)
					}
				}
			case e.Has(fsnotify.Remove):
				op = OpRemove
			case e.Has(fsnotify.Rename):
				op = OpRename
			case e.Has(fsnotify.Chmod):
				op = OpChmod
			}
			out <- raw{path: e.Name, op: op}
		case err, ok := <-w.Errors:
			if !ok {
				return
			}
			if err == fsnotify.ErrEventOverflow {
				out <- raw{overflow: true, path: root}
				continue
			}
			out <- raw{err: err}
			return
		}
	}
}
