package tlscert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/config"
)

// CertFilePath returns `<SSLDir>/labproxy-ssl.pem` (0644).
func CertFilePath(paths config.Paths) string {
	return filepath.Join(paths.SSLDirPath(), "labproxy-ssl.pem")
}

// KeyFilePath returns `<SSLDir>/labproxy-ssl.key` (0640 root:www-data).
func KeyFilePath(paths config.Paths) string {
	return filepath.Join(paths.SSLDirPath(), "labproxy-ssl.key")
}

// FileExists reports whether p exists and is a non-directory file.
func FileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// EnsureSSLDir creates `<LabDir>/ssl` with mode 0750 and, when running as root,
// sets ownership to `root:<proxyGroup>` (if `<proxyGroup>` exists, otherwise `root:root`).
func EnsureSSLDir(paths config.Paths, proxyGroup string) error {
	sslDir := paths.SSLDirPath()
	if err := os.MkdirAll(sslDir, 0o750); err != nil {
		return fmt.Errorf("create SSL dir %s: %w", sslDir, err)
	}
	if os.Geteuid() == 0 {
		gid := 0
		if g, ok := lookupGroupGID(proxyGroup); ok {
			gid = g
		}
		_ = os.Chown(sslDir, 0, gid)
	}
	if err := os.Chmod(sslDir, 0o750); err != nil {
		return fmt.Errorf("chmod SSL dir %s: %w", sslDir, err)
	}
	return nil
}

// EnsureTLSConfig loads `<SSLDir>/labproxy-ssl.{pem,key}`, generating a self-signed ECDSA P-256 certificate
// if missing (matching `/etc/pve/local/pveproxy-ssl.{pem,key}` on Proxmox VE).
// If both certificate and key already exist, it loads them directly without attempting `os.MkdirAll`.
func EnsureTLSConfig(paths config.Paths, nodeName, proxyGroup string) (*tls.Config, string, error) {
	certPath := CertFilePath(paths)
	keyPath := KeyFilePath(paths)

	if FileExists(certPath) && FileExists(keyPath) {
		applySSLPermissions(paths.SSLDirPath(), certPath, keyPath, proxyGroup)
		return LoadTLSConfig(paths)
	}

	if os.Geteuid() != 0 && !CanWriteSSLDir(paths) {
		return nil, "", fmt.Errorf("TLS keypair (%s, %s) not found and %s is not writable (start labdaemon as root to initialize certificates)",
			certPath, keyPath, paths.SSLDirPath())
	}

	if err := generateSelfSignedCert(paths, nodeName, proxyGroup); err != nil {
		return nil, "", err
	}
	return LoadTLSConfig(paths)
}

// LoadTLSConfig loads an existing TLS keypair without attempting to create directories or modify permissions
// (for unprivileged `www-data` in `labproxy`).
func LoadTLSConfig(paths config.Paths) (*tls.Config, string, error) {
	certPath := CertFilePath(paths)
	keyPath := KeyFilePath(paths)
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, "", fmt.Errorf("load TLS keypair (%s, %s): %w", certPath, keyPath, err)
	}
	fp := ""
	if len(pair.Certificate) > 0 {
		fp = FormatCertFingerprint(pair.Certificate[0])
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{pair},
	}, fp, nil
}

// FormatCertFingerprint returns the colon-separated uppercase SHA-256 fingerprint (`AA:BB:...`) of a DER certificate.
func FormatCertFingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// CanWriteSSLDir checks whether the current effective user has write+traverse permissions
// on `<LabDir>/ssl` (or its closest existing parent directory) without attempting `os.MkdirAll`.
func CanWriteSSLDir(paths config.Paths) bool {
	if os.Geteuid() == 0 {
		return true
	}
	dir := filepath.Clean(paths.SSLDirPath())
	for {
		st, err := os.Stat(dir)
		if err == nil {
			if !st.IsDir() {
				return false
			}
			return isDirWritableByCurrentUser(st)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

func isDirWritableByCurrentUser(st os.FileInfo) bool {
	perm := st.Mode().Perm()
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || sys == nil {
		return false
	}
	if int(sys.Uid) == os.Geteuid() {
		return perm&0o300 == 0o300
	}
	if matchesCurrentGroups(int(sys.Gid)) {
		return perm&0o030 == 0o030
	}
	return perm&0o003 == 0o003
}

func matchesCurrentGroups(gid int) bool {
	if gid == os.Getegid() {
		return true
	}
	groups, err := os.Getgroups()
	if err != nil {
		return false
	}
	for _, g := range groups {
		if g == gid {
			return true
		}
	}
	return false
}

func generateSelfSignedCert(paths config.Paths, nodeName, proxyGroup string) error {
	if err := EnsureSSLDir(paths, proxyGroup); err != nil {
		return err
	}
	sslDir := paths.SSLDirPath()

	host := strings.TrimSpace(nodeName)
	if host == "" {
		if hn, err := os.Hostname(); err == nil && strings.TrimSpace(hn) != "" {
			host = strings.TrimSpace(hn)
		} else {
			host = "localhost"
		}
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generate ECDSA P-256 TLS key: %w", err)
	}

	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return fmt.Errorf("generate TLS serial: %w", err)
	}

	dnsNames := []string{"localhost"}
	if !strings.EqualFold(host, "localhost") {
		dnsNames = append(dnsNames, host)
		if dot := strings.IndexByte(host, '.'); dot > 0 {
			dnsNames = append(dnsNames, host[:dot])
		}
	}

	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	if ifAddrs, iErr := net.InterfaceAddrs(); iErr == nil {
		for _, a := range ifAddrs {
			if ipNet, ok := a.(*net.IPNet); ok && ipNet.IP != nil && !ipNet.IP.IsLoopback() {
				ips = append(ips, ipNet.IP)
			}
		}
	}

	now := time.Now()
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"Penguins Lab Virtual Environment"},
			CommonName:   host,
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dnsNames,
		IPAddresses:           ips,
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return fmt.Errorf("sign TLS certificate: %w", err)
	}

	keyBytes, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return fmt.Errorf("marshal ECDSA key: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes})

	certPath := CertFilePath(paths)
	keyPath := KeyFilePath(paths)

	keyGID := -1
	if os.Geteuid() == 0 {
		keyGID = 0
		if g, ok := lookupGroupGID(proxyGroup); ok {
			keyGID = g
		}
	}

	// Write key first (with 0640 root:www-data already applied before rename) and cert second (0644),
	// so an unprivileged reader never sees both files present before permissions are finalized.
	if err := writeFileAtomic(sslDir, keyPath, keyPEM, 0o640, keyGID); err != nil {
		return fmt.Errorf("write %s: %w", keyPath, err)
	}
	certGID := -1
	if os.Geteuid() == 0 {
		certGID = 0
	}
	if err := writeFileAtomic(sslDir, certPath, certPEM, 0o644, certGID); err != nil {
		return fmt.Errorf("write %s: %w", certPath, err)
	}

	applySSLPermissions(sslDir, certPath, keyPath, proxyGroup)
	return nil
}

func writeFileAtomic(dir, destPath string, data []byte, mode os.FileMode, gid int) (retErr error) {
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(destPath)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	closed := false
	defer func() {
		if !closed {
			_ = tmp.Close()
		}
		if retErr != nil {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if os.Geteuid() == 0 && gid >= 0 {
		_ = os.Chown(tmpName, 0, gid)
	}
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	closed = true
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, destPath)
}

func applySSLPermissions(sslDir, certPath, keyPath, groupName string) {
	if os.Geteuid() != 0 {
		return
	}
	gid := 0
	if g, ok := lookupGroupGID(groupName); ok {
		gid = g
	}
	_ = os.Chown(sslDir, 0, gid)
	_ = os.Chmod(sslDir, 0o750)
	_ = os.Chown(certPath, 0, 0)
	_ = os.Chmod(certPath, 0o644)
	_ = os.Chown(keyPath, 0, gid)
	_ = os.Chmod(keyPath, 0o640)
}

func lookupGroupGID(groupName string) (int, bool) {
	name := strings.TrimSpace(groupName)
	if name == "" {
		name = "www-data"
	}
	grp, err := user.LookupGroup(name)
	if err != nil || grp == nil {
		// If caller passed a username whose group lookup failed, try resolving user's primary GID.
		if u, uErr := user.Lookup(name); uErr == nil && u != nil {
			if gid, convErr := strconv.Atoi(u.Gid); convErr == nil && gid >= 0 {
				return gid, true
			}
		}
		return 0, false
	}
	gid, err := strconv.Atoi(grp.Gid)
	if err != nil || gid < 0 {
		return 0, false
	}
	return gid, true
}
