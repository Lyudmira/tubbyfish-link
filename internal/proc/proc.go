package proc

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

func ReadPidFile(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return 0
	}
	return pid
}

func SamePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func KillStale(pidFile, exe string) bool {
	pid := ReadPidFile(pidFile)
	if pid == 0 || pid == os.Getpid() {
		return false
	}
	path, err := ExePath(pid)
	if err != nil || !SamePath(path, exe) {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Kill() == nil
}
