//go:build !windows

package pipeline

import "syscall"

func freeBytes(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, errFree(path, err)
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}
