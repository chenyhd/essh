package ssh

import (
	"testing"
)

func TestParseCDLine(t *testing.T) {
	mode, size, name, err := parseCDLine("C4755 12 my file.txt")
	if err != nil || mode != 0o755 || size != 12 || name != "my file.txt" {
		t.Errorf("got %o %d %q %v", mode, size, name, err)
	}
	for _, line := range []string{
		"C", "C0644 1", "C0644 -1 a", "Cxyz 1 a",
		"C0644 1 ", "C0644 1 ..", "C0644 1 ../evil", "C0644 1 /etc/passwd", "D0755 0 a/b",
	} {
		if _, _, name, err := parseCDLine(line); err == nil {
			t.Errorf("%q accepted as %q", line, name)
		}
	}
}

func TestRemoteArg(t *testing.T) {
	for in, want := range map[string]string{
		"":              ".",
		"/var/log/*.gz": "/var/log/*.gz",
		"~/a b":         "~/a' 'b",
		"/x;rm $(y)":    "/x';'rm' ''$''('y')'",
		"it's":          `it\'s`,
		"/日志/~":         "/日志/'~'",
	} {
		if got := remoteArg(in); got != want {
			t.Errorf("%q: got %s, want %s", in, got, want)
		}
	}
}
