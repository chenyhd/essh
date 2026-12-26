package ssh

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"testing"

	gossh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestHostKeyAlgorithmsPreferRecorded(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := gossh.NewPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(path, []byte(knownhosts.Line([]string{"10.0.0.1"}, pub)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	verify, err := knownhosts.New(path)
	if err != nil {
		t.Fatal(err)
	}
	remote := &net.TCPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 22}
	if got := hostKeyAlgorithms(verify, "10.0.0.1:22", remote); len(got) < 2 || got[0] != gossh.KeyAlgoECDSA521 {
		t.Errorf("recorded key type not first: %v", got)
	}
	remote = &net.TCPAddr{IP: net.IPv4(10, 0, 0, 2), Port: 22}
	if got := hostKeyAlgorithms(verify, "10.0.0.2:22", remote); got != nil {
		t.Errorf("unknown host: got %v, want the default", got)
	}
}
