//go:build windows

package device

import (
	"os"

	"golang.org/x/sys/windows"
)

func userEnv() map[string]string { return envFromList(os.Environ()) }

func drives() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return []string{"c"}
	}
	var out []string
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		letter := string(rune('a' + i))
		root, _ := windows.UTF16PtrFromString(string(rune('A'+i)) + `:\`)
		switch windows.GetDriveType(root) {
		case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE:
			out = append(out, letter)
		}
	}
	if len(out) == 0 {
		out = []string{"c"}
	}
	return out
}
