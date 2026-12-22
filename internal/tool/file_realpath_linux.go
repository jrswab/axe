//go:build linux

package tool

import (
	"os"
	"path/filepath"
	"strconv"
)

// openedRealPath returns the kernel-resolved real path of the file behind f,
// exposed by Linux as /proc/self/fd/<fd>.
func openedRealPath(f *os.File) (string, bool) {
	real, err := os.Readlink(filepath.Join("/proc/self/fd", strconv.Itoa(int(f.Fd()))))
	if err != nil {
		return "", false
	}
	return real, true
}
