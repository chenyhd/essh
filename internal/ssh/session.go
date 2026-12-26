package ssh

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Dial creates an SSH client connection with shared config (timeout, auth, host key).
// The whole attempt is bounded: the TCP connect by dialTimeout and the SSH
// handshake and authentication by handshakeTimeout.
func Dial(host string, port int, user, password string) (*ssh.Client, error) {
	return dial(host, port, user, password, handshakeTimeout)
}

const (
	dialTimeout      = 10 * time.Second
	handshakeTimeout = 30 * time.Second
)

func dial(host string, port int, user, password string, handshake time.Duration) (*ssh.Client, error) {
	checkHostKey, knownHosts, err := hostKeyCallback()
	if err != nil {
		return nil, fmt.Errorf("loading known_hosts: %w", err)
	}

	methods, release := authMethods(password)
	defer release()

	config := &ssh.ClientConfig{
		User:            user,
		Auth:            methods,
		HostKeyCallback: checkHostKey,
	}

	// Saved IPv6 hosts keep the brackets of user@[::1]:22; JoinHostPort adds its own.
	addr := net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", addr, dialTimeout)
	if err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", addr, err)
	}
	// ClientConfig.Timeout only covers the TCP connect. Without a deadline here, a
	// peer that accepts the connection but never answers (half-dead host, VPN or
	// proxy still coming back after a drop) would hang the reconnect forever.
	conn.SetDeadline(time.Now().Add(handshake))
	config.HostKeyAlgorithms = hostKeyAlgorithms(knownHosts, addr, conn.RemoteAddr())
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, config)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("connecting to %s: %w", addr, err)
	}
	conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

const (
	keepAliveInterval = 15 * time.Second
	keepAliveTimeout  = 10 * time.Second
	keepAliveMaxFails = 3
)

// startKeepAlive periodically pings the server so that a silently-dropped link
// (pulled cable, dead WiFi, host crash) is detected without waiting on the OS
// TCP timeout or on a failed user keystroke. After keepAliveMaxFails consecutive
// missed pings it closes the client, which unblocks session.Wait() so the caller
// can run its reconnect logic promptly. The returned stop function must be called
// when the session ends normally to shut the goroutine down.
func startKeepAlive(client *ssh.Client) func() {
	done := make(chan struct{})
	ping := func() error { return keepAlivePing(client, keepAliveTimeout) }
	go keepAliveLoop(done, keepAliveInterval, ping, func() { client.Close() })
	return func() { close(done) }
}

func keepAliveLoop(done <-chan struct{}, interval time.Duration, ping func() error, onDead func()) {
	fails := 0
	wait := interval
	for {
		select {
		case <-done:
			return
		case <-time.After(wait):
		}
		if ping() == nil {
			fails = 0
			wait = interval
			continue
		}
		fails++
		if fails >= keepAliveMaxFails {
			onDead()
			return
		}
		// Link is suspect; retry immediately rather than waiting a full
		// interval so the disconnect surfaces quickly.
		wait = 0
	}
}

// keepAlivePing sends a single keepalive request and returns an error if the
// server does not reply within timeout. The request runs in its own goroutine
// because SendRequest can block indefinitely on a dead connection.
func keepAlivePing(client *ssh.Client, timeout time.Duration) error {
	errCh := make(chan error, 1)
	go func() {
		_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
		errCh <- err
	}()
	select {
	case err := <-errCh:
		return err
	case <-time.After(timeout):
		return errors.New("keepalive timeout")
	}
}

// resetTerminalModes returns the local terminal emulator to a sane state after a
// session ends. When a connection drops abruptly, the remote shell (and whatever
// full-screen program it was running — vim, tmux, htop, less) is killed without
// getting to emit its usual teardown sequences, so the emulator is left with
// mouse tracking, bracketed paste, or the alternate screen still enabled. Those
// are properties of the terminal emulator, not the local tty, so term.Restore
// does not clear them: the next shell prompt then receives mouse motion as
// literal text like "35;79;46M". Emitting the disable sequences ourselves
// restores normal input; they are idempotent, so emitting them after a clean
// exit is harmless.
//
// leaveAltScreen must be set ONLY when the session ended abnormally. On a clean
// exit the remote full-screen program has already emitted its own \x1b[?1049l,
// which switched back to the normal buffer and restored the pre-program cursor
// position. Sending a second \x1b[?1049l would trigger another cursor restore to
// a now-stale saved position — typically the top of the screen — leaving the new
// shell prompt overlapping the leftover output. So this sequence is reserved for
// abrupt drops, where the program never got to leave the alternate screen itself.
func resetTerminalModes(leaveAltScreen bool) {
	const reset = "\x1b[?1000l" + // disable X10/normal mouse tracking
		"\x1b[?1002l" + // disable button-event mouse tracking
		"\x1b[?1003l" + // disable any-event mouse tracking
		"\x1b[?1006l" + // disable SGR mouse encoding
		"\x1b[?1015l" + // disable urxvt mouse encoding
		"\x1b[?2004l" + // disable bracketed paste
		"\x1b[?1l" + // restore normal cursor keys (DECCKM): a killed full-screen
		// program (vim, tmux, less) never emits this, leaving the emulator in
		// application mode where arrow keys send ESC O A/B instead of ESC [ A/B
		"\x1b[?25h" + // show the cursor
		"\x1b[?7h" // re-enable line wrap
	out := reset
	if leaveAltScreen {
		out += "\x1b[?1049l" // leave the alternate screen buffer
	}
	os.Stdout.WriteString(out)
}

// stdinBroker owns os.Stdin for the entire Connect lifetime and hands out the
// bytes it reads over a single channel. This guarantees there is never more
// than one consumer of the keyboard at a time: a per-session forwarder while a
// shell is live, or waitForEnter while reconnect is paused. Reads from os.Stdin
// cannot be cancelled, so the previous design — one io.Copy(os.Stdin) goroutine
// per session — leaked a stale reader on every drop. Those zombies then competed
// with the next session (and with the Enter prompt) for input, silently eating
// the first line typed after a reconnect.
type stdinBroker struct {
	ch chan []byte
}

func newStdinBroker() *stdinBroker {
	b := &stdinBroker{ch: make(chan []byte)}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				b.ch <- chunk
			}
			if err != nil {
				close(b.ch)
				return
			}
		}
	}()
	return b
}

// forward pumps keyboard input into the live session's stdin until the session
// ends (done is closed), the pipe errors, or stdin reaches EOF. When forward
// returns, no goroutine is left holding the keyboard, so the next consumer
// receives all subsequent input.
func (b *stdinBroker) forward(stdin io.WriteCloser, done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case chunk, ok := <-b.ch:
			if !ok {
				stdin.Close()
				return
			}
			if _, err := stdin.Write(chunk); err != nil {
				return
			}
		}
	}
}

// errInterrupted is returned when the user presses Ctrl+C while no session is
// live. On Windows the console stays in raw mode between sessions, so Ctrl+C
// arrives as a plain 0x03 byte instead of a signal and has to be handled here.
var errInterrupted = errors.New("cancelled")

func hasCtrlC(chunk []byte) bool { return bytes.IndexByte(chunk, 3) >= 0 }

// whileDialing runs dial while watching the keyboard, so Ctrl+C can abandon an
// attempt that is stuck. Other input is discarded rather than left to block the
// reader and then be typed into the new session.
func (b *stdinBroker) whileDialing(dial func() (*ssh.Client, error)) (*ssh.Client, error) {
	type result struct {
		client *ssh.Client
		err    error
	}
	done := make(chan result, 1)
	go func() {
		client, err := dial()
		done <- result{client, err}
	}()
	ch := b.ch
	for {
		select {
		case r := <-done:
			return r.client, r.err
		case chunk, ok := <-ch:
			if !ok {
				ch = nil // stdin closed; just wait for the dial
			} else if hasCtrlC(chunk) {
				return nil, errInterrupted
			}
		}
	}
}

// waitForLine blocks until the user presses Enter (a chunk containing CR or LF),
// returning io.EOF if stdin closes first or errInterrupted on Ctrl+C.
func (b *stdinBroker) waitForLine() error {
	for {
		chunk, ok := <-b.ch
		if !ok {
			return io.EOF
		}
		if hasCtrlC(chunk) {
			return errInterrupted
		}
		if bytes.ContainsAny(chunk, "\r\n") {
			return nil
		}
	}
}

// sleepOrEnter waits up to d, returning early if the user presses Enter (a chunk
// containing CR or LF) to skip the remaining wait, or with errInterrupted on
// Ctrl+C. Any other input received during the wait is discarded. Because the broker is the sole reader of
// os.Stdin, this needs no read deadlines and never races a session's input pump.
func (b *stdinBroker) sleepOrEnter(d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			return nil
		case chunk, ok := <-b.ch:
			if !ok {
				<-timer.C
				return nil
			}
			if hasCtrlC(chunk) {
				return errInterrupted
			}
			if bytes.ContainsAny(chunk, "\r\n") {
				return nil
			}
		}
	}
}
