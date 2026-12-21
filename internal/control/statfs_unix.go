//go:build !windows

package control

import "syscall"

func freeMBAt(dir string) int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0
	}
	return int64(st.Bavail) * int64(st.Bsize) / 1024 / 1024
}
