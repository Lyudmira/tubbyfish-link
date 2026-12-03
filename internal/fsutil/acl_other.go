//go:build !windows

package fsutil

import "os"

func RestrictToUser(dir string) error { return os.Chmod(dir, 0o700) }
