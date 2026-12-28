package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chenyhd/essh/internal/storage"
)

func TestConnectionHistory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // Windows
	if err := os.Mkdir(filepath.Join(home, ".essh"), 0700); err != nil {
		t.Fatal(err)
	}

	checkOrder := func(want ...string) {
		t.Helper()
		servers := []storage.Server{{Name: "a"}, {Name: "b"}, {Name: "c"}, {Name: "d"}}
		sortByRecentUse(servers, loadHistory())
		for i, s := range servers {
			if s.Name != want[i] {
				t.Fatalf("position %d: got %q, want %q", i, s.Name, want[i])
			}
		}
	}

	if got := loadLast(); got != "" {
		t.Errorf("no history: last = %q", got)
	}
	checkOrder("a", "b", "c", "d")

	// The file as older versions wrote it: a bare name.
	if err := os.WriteFile(lastPath(), []byte("b"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := loadLast(); got != "b" {
		t.Errorf("old format: last = %q, want b", got)
	}
	checkOrder("a", "b", "c", "d")

	// Connections older than a week do not count, and are dropped on the next one.
	old := time.Now().Add(-historyWindow - time.Hour)
	saveHistory([]connection{{old, "b"}, {old, "b"}, {old, "b"}})
	checkOrder("a", "b", "c", "d")
	for _, name := range []string{"d", "d", "c"} {
		recordConnection(name)
	}
	if n := len(loadHistory()); n != 3 {
		t.Errorf("%d entries kept, want 3", n)
	}
	checkOrder("d", "c", "a", "b")

	renameInHistory("c", "a")
	if got := loadLast(); got != "a" {
		t.Errorf("after rename: last = %q, want a", got)
	}
	checkOrder("d", "a", "b", "c")
}

func TestParseTarget(t *testing.T) {
	tests := []struct {
		in, user, host string
		port           int // 0: invalid
	}{
		{"root@10.0.0.1", "root", "10.0.0.1", 22},
		{"root@host:2222", "root", "host", 2222},
		{"me@corp.com@host", "me@corp.com", "host", 22},
		{"root@::1", "root", "::1", 22},
		{"root@[::1]", "root", "[::1]", 22},
		{"root@[::1]:2222", "root", "[::1]", 2222},
		{in: "host"}, {in: "@host"}, {in: "root@"}, {in: "root@:22"},
		{in: "root@host:0"}, {in: "root@host:65536"}, {in: "root@host:x"},
	}
	for _, tt := range tests {
		user, host, port, err := parseTarget(tt.in)
		if user != tt.user || host != tt.host || port != tt.port || (err != nil) != (tt.port == 0) {
			t.Errorf("%q: got %q %q %d %v", tt.in, user, host, port, err)
		}
	}
}

func TestValidateName(t *testing.T) {
	for _, name := range []string{"prod-web", "测试机", "a.b_c"} {
		if err := validateName(name); err != nil {
			t.Error(err)
		}
	}
	for _, name := range []string{"", "-", "-x", "a b", "a:b", "a/b", "list"} {
		if validateName(name) == nil {
			t.Errorf("%q accepted", name)
		}
	}
}
