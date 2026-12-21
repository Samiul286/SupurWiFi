//go:build windows

package admin

import "errors"

// syscallStat mirrors the statfs fields used for disk-free reporting on Windows.
type syscallStat struct {
	Bavail uint64
	Bsize  int64
}

func statFS(path string) (syscallStat, error) {
	return syscallStat{}, errors.New("statfs not supported on windows")
}
