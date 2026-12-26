package main

import "testing"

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
