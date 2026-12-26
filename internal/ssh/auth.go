package ssh

import (
	"net"
	"os"
	"path/filepath"

	gossh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// authMethods returns the methods to try, in order. Agent signers talk to the
// agent while authenticating, so release must only be called afterwards.
func authMethods(password string) (methods []gossh.AuthMethod, release func()) {
	signers, release := loadAgentSigners()
	signers = append(signers, loadDefaultKeySigners()...)
	if len(signers) > 0 {
		methods = append(methods, gossh.PublicKeys(signers...))
	}

	methods = append(methods,
		gossh.RetryableAuthMethod(gossh.KeyboardInteractive(func(user, instruction string, questions []string, echos []bool) ([]string, error) {
			answers := make([]string, len(questions))
			for i := range questions {
				answers[i] = password
			}
			return answers, nil
		}), 3),
		gossh.RetryableAuthMethod(gossh.PasswordCallback(func() (string, error) {
			return password, nil
		}), 3),
	)

	return methods, release
}

// loadAgentSigners returns the ssh-agent's keys. They sign over the agent
// connection, which stays open until release is called.
func loadAgentSigners() (signers []gossh.Signer, release func()) {
	release = func() {}
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		return nil, release
	}

	conn, err := net.Dial("unix", sock)
	if err != nil {
		return nil, release
	}

	signers, err = agent.NewClient(conn).Signers()
	if err != nil {
		conn.Close()
		return nil, release
	}
	return signers, func() { conn.Close() }
}

func loadDefaultKeySigners() []gossh.Signer {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}

	paths := []string{
		filepath.Join(home, ".ssh", "id_ed25519"),
		filepath.Join(home, ".ssh", "id_ecdsa"),
		filepath.Join(home, ".ssh", "id_rsa"),
	}

	signers := make([]gossh.Signer, 0, len(paths))
	for _, path := range paths {
		key, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		signer, err := gossh.ParsePrivateKey(key)
		if err != nil {
			continue
		}
		signers = append(signers, signer)
	}
	return signers
}
