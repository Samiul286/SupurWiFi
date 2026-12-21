//go:build windows

package updater

import "errors"

func freeBytesAt(dir string) (int64, error) {
	return 0, errors.New("free-space statfs not supported on windows")
}
