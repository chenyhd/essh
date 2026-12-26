package crypto

import (
	"crypto/rand"
	"fmt"
	"os"
)

const KeyfileLen = 32

// GenerateKeyfile writes 32 cryptographically random bytes to a new file at the
// given path. It never overwrites one: a lost keyfile cannot be recovered.
func GenerateKeyfile(path string) error {
	data := make([]byte, KeyfileLen)
	if _, err := rand.Read(data); err != nil {
		return fmt.Errorf("generating keyfile: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("creating keyfile: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return fmt.Errorf("writing keyfile: %w", err)
	}
	return f.Close()
}

// LoadKeyfile reads keyfile contents from the given path.
func LoadKeyfile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading keyfile: %w", err)
	}
	return data, nil
}
