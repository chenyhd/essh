package prompt

import (
	"io"
	"strings"
	"testing"
)

func TestRunSelect(t *testing.T) {
	servers := []SelectItem{
		{Label: "prod-web", Search: "root@192.168.1.100:22"},
		{Label: "dev-db", Search: "admin@10.0.0.5:2222"},
		{Label: "qa-Jump", Search: "root@10.0.0.6:22"},
		{Label: "测试机", Search: "root@10.0.0.7:22"},
	}
	sessions := []SelectItem{
		{Label: "main", Desc: "3 windows"},
		{Label: "build", Desc: "1 window"},
		{Label: "+ new session", Pinned: true},
		{Label: "plain shell (no tmux)", Pinned: true},
	}
	const up, down = "\x1b[A", "\x1b[B"

	tests := []struct {
		name  string
		items []SelectItem
		def   int
		keys  string
		want  int // -1: cancelled
	}{
		{"default", servers, 1, "\r", 1},
		{"up wraps to last", servers, 0, up + "\r", 3},
		{"down wraps to first", servers, 3, down + "\r", 0},
		{"application cursor keys", servers, 0, "\x1bOA\r", 3},
		{"filter by name", servers, 0, "db\r", 1},
		{"former j/k/q bindings are text", servers, 0, "qa-j\r", 2},
		{"filter by address", servers, 0, "10.0.0.6\r", 2},
		{"all words must match", servers, 0, "root 10.\r", 2},
		{"unicode", servers, 0, "试\r", 3},
		{"up wraps within matches", servers, 0, "10.0" + up + "\r", 3},
		{"backspace widens", servers, 0, "dbx\x7f\r", 1},
		{"enter ignored without matches", servers, 0, "zzz\r\x15\r", 0},
		{"clearing restores default", servers, 2, "db\x15\r", 2},
		{"delete key does not type", servers, 0, "db\x1b[3~\r", 1},
		{"esc then arrow", servers, 0, "\x1b" + down + "\r", 1},
		{"ctrl+c", servers, 0, "db\x03", -1},
		{"tmux filter", sessions, 0, "bui\r", 1},
		{"tmux filter ignores window count", sessions, 0, "window\r", 2},
		{"tmux pinned entries stay", sessions, 0, "zzz" + down + "\r", 3},
	}
	for _, tt := range tests {
		for _, height := range []int{24, 4, 1} {
			got, err := runSelect(strings.NewReader(tt.keys), io.Discard,
				func() int { return height }, "Pick:", tt.items, tt.def)
			if got != tt.want || (err != nil) != (tt.want == -1) {
				t.Errorf("%s (height %d): got %d, %v; want %d", tt.name, height, got, err, tt.want)
			}
		}
	}
}
