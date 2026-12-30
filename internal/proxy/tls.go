package proxy

import (
	"crypto/tls"
	"os"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/config"
	"github.com/pieroproietti/penguins-lab/internal/tlscert"
)

const defaultUnprivilegedCertWait = 1500 * time.Millisecond

// CertFilePath returns `<SSLDir>/labproxy-ssl.pem` (0644).
func CertFilePath(paths config.Paths) string {
	return tlscert.CertFilePath(paths)
}

// KeyFilePath returns `<SSLDir>/labproxy-ssl.key` (0640 root:www-data).
func KeyFilePath(paths config.Paths) string {
	return tlscert.KeyFilePath(paths)
}

// EnsureTLSConfig loads `<SSLDir>/labproxy-ssl.{pem,key}`, generating a self-signed ECDSA P-256 certificate
// if missing and `<SSLDir>` is writable (matching `/etc/pve/local/pveproxy-ssl.{pem,key}` on Proxmox VE).
// When both files already exist, it loads them directly without attempting `os.MkdirAll`.
func EnsureTLSConfig(paths config.Paths, nodeName, proxyGroup string) (*tls.Config, string, error) {
	return tlscert.EnsureTLSConfig(paths, nodeName, proxyGroup)
}

// LoadTLSConfig loads an existing TLS keypair without attempting to create directories (for unprivileged `www-data`).
func LoadTLSConfig(paths config.Paths) (*tls.Config, string, error) {
	return tlscert.LoadTLSConfig(paths)
}

// FormatCertFingerprint returns the colon-separated uppercase SHA-256 fingerprint (`AA:BB:...`) of a DER certificate.
func FormatCertFingerprint(der []byte) string {
	return tlscert.FormatCertFingerprint(der)
}

// prepareProxyTLS loads existing TLS certificates without touching directory creation when present,
// and avoids `os.MkdirAll` on non-writable `ssl/` when `labproxy` runs unprivileged (`www-data`),
// waiting briefly if `labdaemon` is initializing certificates concurrently at boot.
func prepareProxyTLS(paths config.Paths, nodeName, proxyGroup string, waitTimeout time.Duration) (*tls.Config, string, error) {
	certPath := CertFilePath(paths)
	keyPath := KeyFilePath(paths)

	if tlscert.FileExists(certPath) && tlscert.FileExists(keyPath) {
		if os.Geteuid() == 0 {
			return EnsureTLSConfig(paths, nodeName, proxyGroup)
		}
		return LoadTLSConfig(paths)
	}

	if os.Geteuid() == 0 || tlscert.CanWriteSSLDir(paths) {
		return EnsureTLSConfig(paths, nodeName, proxyGroup)
	}

	if waitTimeout == 0 {
		waitTimeout = defaultUnprivilegedCertWait
	}
	if waitTimeout > 0 {
		deadline := time.Now().Add(waitTimeout)
		for time.Now().Before(deadline) {
			if tlscert.FileExists(certPath) && tlscert.FileExists(keyPath) {
				return LoadTLSConfig(paths)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}

	if tlscert.FileExists(certPath) && tlscert.FileExists(keyPath) {
		return LoadTLSConfig(paths)
	}
	return EnsureTLSConfig(paths, nodeName, proxyGroup)
}
