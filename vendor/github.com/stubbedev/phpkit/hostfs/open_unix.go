//go:build unix && !linux

package hostfs

import "syscall"

func openPath(abs string, flags int) (int, error) {
	return retry(func() (int, error) { return syscall.Open(abs, flags, 0) })
}
