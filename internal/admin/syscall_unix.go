//go:build !windows

package admin

import "syscall"

// syscallStat mirrors the statfs struct for disk-free reporting.
type syscallStat = syscall.Statfs_t

func statFS(path string) (syscallStat, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return st, err
	}
	return st, nil
}
