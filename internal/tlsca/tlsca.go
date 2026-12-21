// Package tlsca maintains the per-router self-signed CA and the admin leaf
// certificate (CN "bago router CA", ECDSA P-256).
package tlsca

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

// CA is the generated certificate authority.
type CA struct {
	CertPEM []byte
	KeyPEM  []byte
}

// Ensure loads or creates the CA + admin leaf certificate in dir.
// It returns the leaf cert path, key path and the CA SHA-256 fingerprint.
func Ensure(dir string) (certPath, keyPath, fingerprint string, err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", "", err
	}
	caCertPath := filepath.Join(dir, "ca.crt")
	caKeyPath := filepath.Join(dir, "ca.key")
	certPath = filepath.Join(dir, "admin-tls.crt")
	keyPath = filepath.Join(dir, "admin-tls.key")

	_, certErr := os.Stat(certPath)
	_, keyErr := os.Stat(keyPath)
	_, caCertErr := os.Stat(caCertPath)
	_, caKeyErr := os.Stat(caKeyPath)
	if certErr == nil && keyErr == nil && caCertErr == nil && caKeyErr == nil {
		raw, _ := os.ReadFile(caCertPath)
		fingerprint = fmt.Sprintf("%x", sha256raw(raw))
		return certPath, keyPath, fingerprint, nil
	}

	// CA
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", "", err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	caTemplate := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "bago router CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(20, 0, 0),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		return "", "", "", err
	}
	// leaf
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", "", err
	}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "bago router"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(20, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"admin.superwifi.lan"},
	}
	caCert, _ := x509.ParseCertificate(caDER)
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		return "", "", "", err
	}

	caKeyDER, _ := x509.MarshalECPrivateKey(caKey)
	leafKeyDER, _ := x509.MarshalECPrivateKey(leafKey)
	write := func(path string, blockType string, der []byte) error {
		return os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der}), 0o600)
	}
	if err := write(caCertPath, "CERTIFICATE", caDER); err != nil {
		return "", "", "", err
	}
	if err := write(caKeyPath, "EC PRIVATE KEY", caKeyDER); err != nil {
		return "", "", "", err
	}
	if err := write(certPath, "CERTIFICATE", leafDER); err != nil {
		return "", "", "", err
	}
	if err := write(keyPath, "EC PRIVATE KEY", leafKeyDER); err != nil {
		return "", "", "", err
	}
	return certPath, keyPath, fmt.Sprintf("%x", sha256raw(caDER)), nil
}
