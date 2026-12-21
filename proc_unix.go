//go:build !windows

package main

import (
	"fmt"
	"syscall"
)

func processAlive(pid string) bool {
	var p int
	if _, err := fmt.Sscanf(pid, "%d", &p); err != nil || p <= 0 {
		return false
	}
	return syscall.Kill(p, 0) == nil
}
