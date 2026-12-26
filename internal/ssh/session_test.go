package ssh

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// within fails the test if f does not return promptly.
func within(t *testing.T, f func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f() }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("hung")
		return nil
	}
}

func TestDialTimesOutOnSilentServer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("SSH_AUTH_SOCK", "")
	for _, host := range []string{"127.0.0.1", "[::1]"} {
		l, err := net.Listen("tcp", host+":0")
		if err != nil {
			t.Logf("skipping %s: %v", host, err)
			continue
		}
		defer l.Close() // accepts at the TCP level, never speaks SSH

		err = within(t, func() error {
			_, err := dial(host, l.Addr().(*net.TCPAddr).Port, "u", "p", 100*time.Millisecond)
			return err
		})
		var netErr net.Error
		if !errors.As(err, &netErr) || !netErr.Timeout() || !strings.Contains(err.Error(), "handshake") {
			t.Errorf("%s: got %v, want a handshake timeout", host, err)
		}
	}
}

func TestCtrlCBetweenSessions(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	waits := map[string]func(*stdinBroker) error{
		"waitForLine":  (*stdinBroker).waitForLine,
		"sleepOrEnter": func(b *stdinBroker) error { return b.sleepOrEnter(time.Minute) },
		"whileDialing": func(b *stdinBroker) error {
			_, err := b.whileDialing(func() (*ssh.Client, error) { <-block; return nil, nil })
			return err
		},
	}
	for name, wait := range waits {
		t.Run(name, func(t *testing.T) {
			b := &stdinBroker{ch: make(chan []byte, 2)}
			b.ch <- []byte("x") // ignored
			b.ch <- []byte{3}
			if err := within(t, func() error { return wait(b) }); !errors.Is(err, errInterrupted) {
				t.Fatalf("got %v, want errInterrupted", err)
			}
		})
	}
}

func TestKeepAliveRetriesImmediately(t *testing.T) {
	const interval = 300 * time.Millisecond
	dead := make(chan struct{})
	done := make(chan struct{})
	defer close(done)
	start := time.Now()
	go keepAliveLoop(done, interval, func() error { return errors.New("lost") }, func() { close(dead) })
	select {
	case <-dead:
	case <-time.After(5 * time.Second):
		t.Fatal("dead link never reported")
	}
	if d := time.Since(start); d >= 2*interval {
		t.Fatalf("took %v; retries waited a full interval", d)
	}
}
