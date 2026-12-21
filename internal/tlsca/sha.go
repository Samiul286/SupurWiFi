package tlsca

import (
	"crypto/sha256"
)

func sha256raw(b []byte) []byte {
	sum := sha256.Sum256(b)
	return sum[:]
}
