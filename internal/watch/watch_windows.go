//go:build windows

package watch

import (
	"context"
	"errors"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func backend(ctx context.Context, root string, recursive bool, out chan<- raw, ready chan<- error) {
	defer close(out)
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		ready <- err
		return
	}
	h, err := windows.CreateFile(p, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		ready <- err
		return
	}
	defer windows.CloseHandle(h)
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		ready <- err
		return
	}
	defer windows.CloseHandle(ev)
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		ready <- err
		return
	}
	defer windows.CloseHandle(stop)
	go func() {
		<-ctx.Done()
		windows.SetEvent(stop)
	}()

	const mask = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME |
		windows.FILE_NOTIFY_CHANGE_ATTRIBUTES | windows.FILE_NOTIFY_CHANGE_SIZE |
		windows.FILE_NOTIFY_CHANGE_LAST_WRITE | windows.FILE_NOTIFY_CHANGE_CREATION

	buf := make([]uint32, 16*1024)
	bufBytes := (*byte)(unsafe.Pointer(&buf[0]))
	first := true
	for {
		ol := windows.Overlapped{HEvent: ev}
		windows.ResetEvent(ev)
		err := windows.ReadDirectoryChanges(h, bufBytes, uint32(len(buf)*4), recursive, mask, nil, &ol, 0)
		if first {
			first = false
			ready <- err
			if err != nil {
				return
			}
		} else if err != nil {
			out <- raw{err: err}
			return
		}
		which, err := windows.WaitForMultipleObjects([]windows.Handle{ev, stop}, false, windows.INFINITE)
		if err != nil {
			out <- raw{err: err}
			return
		}
		if which == windows.WAIT_OBJECT_0+1 {
			windows.CancelIoEx(h, &ol)
			var n uint32
			windows.GetOverlappedResult(h, &ol, &n, true)
			return
		}
		var n uint32
		if err := windows.GetOverlappedResult(h, &ol, &n, false); err != nil {
			if errors.Is(err, windows.ERROR_NOTIFY_ENUM_DIR) {
				out <- raw{overflow: true, path: root}
				continue
			}
			out <- raw{err: err}
			return
		}
		if n == 0 {

			out <- raw{overflow: true, path: root}
			continue
		}
		data := unsafe.Slice(bufBytes, n)
		off := uint32(0)
		for {
			if off+12 > n {
				break
			}
			fi := (*windows.FileNotifyInformation)(unsafe.Pointer(&data[off]))
			nameLen := fi.FileNameLength / 2
			name := windows.UTF16ToString(unsafe.Slice(&fi.FileName, nameLen))
			full := filepath.Join(root, name)
			out <- raw{path: full, op: actionOp(fi.Action)}
			if fi.NextEntryOffset == 0 {
				break
			}
			off += fi.NextEntryOffset
		}
	}
}

func actionOp(a uint32) string {
	switch a {
	case windows.FILE_ACTION_ADDED:
		return OpCreate
	case windows.FILE_ACTION_REMOVED:
		return OpRemove
	case windows.FILE_ACTION_MODIFIED:
		return OpWrite
	case windows.FILE_ACTION_RENAMED_OLD_NAME, windows.FILE_ACTION_RENAMED_NEW_NAME:
		return OpRename
	}
	return OpWrite
}
