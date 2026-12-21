// Package vcode implements voucher-code cryptography: normalization,
// HMAC-SHA256 lookup digests and AES-256-GCM recovery ciphers.
package vcode

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

// Arabic-Indic and Extended Arabic-Indic digit ranges plus bidi controls.
func isArabicDigit(r rune) bool {
	return (r >= 0x0660 && r <= 0x0669) || (r >= 0x06F0 && r <= 0x06F9)
}

func isBidiControl(r rune) bool {
	switch {
	case r == 0x200E || r == 0x200F: // LRM, RLM
		return true
	case r >= 0x202A && r <= 0x202E: // embedding overrides
		return true
	case r >= 0x2066 && r <= 0x2069: // isolates
		return true
	}
	return false
}

// Normalize converts Arabic digit forms to ASCII and strips bidi controls.
// The server applies the same normalization the portal does before hashing.
func Normalize(code string) string {
	var b strings.Builder
	for _, r := range code {
		if isBidiControl(r) {
			continue
		}
		switch {
		case r >= 0x0660 && r <= 0x0669:
			r = rune('0' + (r - 0x0660))
		case r >= 0x06F0 && r <= 0x06F9:
			r = rune('0' + (r - 0x06F0))
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// Digest is the HMAC-SHA256 lookup digest for a normalized code.
func Digest(key []byte, normalized string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(normalized))
	return m.Sum(nil)
}

// Seal encrypts the code with AES-256-GCM (nonce || ciphertext).
func Seal(key, code []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, code, nil), nil
}

// Open decrypts a Seal-ed code.
func Open(key, sealed []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(sealed) < gcm.NonceSize() {
		return "", errors.New("bad cipher")
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], nil)
	if err != nil {
		return "", fmt.Errorf("bad cipher: %w", err)
	}
	return string(plain), nil
}

// RandomDigits generates a cryptographically random numeric code.
func RandomDigits(n int) (string, error) {
	if n <= 0 {
		return "", errors.New("code length must be positive")
	}
	var b strings.Builder
	max := big.NewInt(10)
	for i := 0; i < n; i++ {
		d, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(byte('0' + d.Int64()))
	}
	return b.String(), nil
}
