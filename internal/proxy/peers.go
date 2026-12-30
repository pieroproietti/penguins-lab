package proxy

import (
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/pieroproietti/penguins-lab/internal/api2"
	"github.com/pieroproietti/penguins-lab/internal/config"
)

// LookupPeer locates a remote node in `<LabDir>/nodes.json` (or via an injected resolver).
func LookupPeer(paths config.Paths, targetNode string, custom []api2.PeerNode) (api2.PeerNode, bool) {
	peers := custom
	if len(peers) == 0 {
		peers = loadPeersFile(paths.PeersConfigPath())
	}
	for _, p := range peers {
		if strings.EqualFold(strings.TrimSpace(p.Node), strings.TrimSpace(targetNode)) {
			return p, true
		}
	}
	return api2.PeerNode{}, false
}

func loadPeersFile(fp string) []api2.PeerNode {
	raw, err := os.ReadFile(fp)
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var list []api2.PeerNode
	if err := json.Unmarshal(raw, &list); err == nil {
		return list
	}
	var wrapped struct {
		Nodes []api2.PeerNode `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &wrapped); err == nil {
		return wrapped.Nodes
	}
	return nil
}

func buildPeerHTTPClient(peer api2.PeerNode) *http.Client {
	wantFP := normalizeFingerprint(peer.Fingerprint)
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
	}
	switch {
	case wantFP != "":
		// Verify pinned SHA-256 leaf fingerprint (matching Proxmox VE PVE::CertCache::check_cert_fingerprint).
		tlsCfg.InsecureSkipVerify = true
		tlsCfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("peer presented no TLS certificate")
			}
			gotFP := normalizeFingerprint(FormatCertFingerprint(rawCerts[0]))
			if subtle.ConstantTimeCompare([]byte(gotFP), []byte(wantFP)) != 1 {
				return fmt.Errorf("peer certificate fingerprint mismatch: got %s, want %s", gotFP, wantFP)
			}
			return nil
		}
	case peer.Insecure:
		tlsCfg.InsecureSkipVerify = true
	}

	return &http.Client{
		Timeout: 60 * time.Second,
		Transport: &http.Transport{
			Proxy:           nil,
			TLSClientConfig: tlsCfg,
		},
	}
}

func normalizeFingerprint(fp string) string {
	s := strings.ToUpper(strings.TrimSpace(fp))
	s = strings.ReplaceAll(s, " ", "")
	return s
}
