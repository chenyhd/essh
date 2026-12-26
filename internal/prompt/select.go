package prompt

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/term"
)

// SelectItem represents a selectable item.
type SelectItem struct {
	Label  string
	Desc   string
	Search string // extra text matched by the filter, besides Label
	Pinned bool   // stays listed whatever the filter is
}

// Select displays an interactive list and returns the selected index.
// Typing filters the list; Up/Down (or Ctrl+P/Ctrl+N) move and wrap around,
// Backspace and Ctrl+U edit the filter, Enter selects, Ctrl+C cancels.
func Select(label string, items []SelectItem, defaultIdx int) (int, error) {
	if len(items) == 0 {
		return -1, fmt.Errorf("no items to select")
	}

	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return -1, fmt.Errorf("not a terminal")
	}

	oldState, err := term.MakeRaw(fd)
	if err != nil {
		return -1, fmt.Errorf("setting raw mode: %w", err)
	}
	defer term.Restore(fd, oldState)

	height := func() int {
		_, h, err := term.GetSize(int(os.Stdout.Fd()))
		if err != nil || h <= 0 {
			return 24
		}
		return h
	}
	return runSelect(os.Stdin, os.Stdout, height, label, items, defaultIdx)
}

// filterItems returns the indexes of the items matching query, in order. Every
// space-separated word must appear (case-insensitively) in Label or Search.
func filterItems(items []SelectItem, query string) []int {
	words := strings.Fields(strings.ToLower(query))
	matches := make([]int, 0, len(items))
next:
	for i, item := range items {
		if !item.Pinned {
			text := strings.ToLower(item.Label + "\n" + item.Search)
			for _, w := range words {
				if !strings.Contains(text, w) {
					continue next
				}
			}
		}
		matches = append(matches, i)
	}
	return matches
}

// runSelect is the key/render loop behind Select. The terminal is already raw.
// Between renders the cursor rests on the label line, right after the filter.
func runSelect(in io.Reader, out io.Writer, height func() int, label string, items []SelectItem, defaultIdx int) (int, error) {
	if defaultIdx < 0 || defaultIdx >= len(items) {
		defaultIdx = 0
	}

	labelW := 0
	for _, item := range items {
		if w := utf8.RuneCountInString(item.Label); w > labelW {
			labelW = w
		}
	}

	var query []rune
	matches := filterItems(items, "")
	pos := defaultIdx // position within matches
	top := 0          // first visible position
	lines := 0        // lines drawn below the label

	render := func() {
		// Keep the whole frame on screen: relative cursor movement cannot
		// reach lines that have scrolled off the top.
		visible := height() - 2
		if visible < 1 {
			visible = 1
		}
		windowed := len(matches) > visible
		if windowed && visible > 1 {
			visible-- // room for the position line
		}
		if pos < top {
			top = pos
		}
		if pos >= top+visible {
			top = pos - visible + 1
		}
		if top > len(matches)-visible {
			top = len(matches) - visible
		}
		if top < 0 {
			top = 0
		}
		end := top + visible
		if end > len(matches) {
			end = len(matches)
		}

		var rows []string
		for p := top; p < end; p++ {
			prefix := "  "
			if p == pos {
				prefix = "> "
			}
			item := items[matches[p]]
			rows = append(rows, fmt.Sprintf("%s%-*s  %s", prefix, labelW, item.Label, item.Desc))
		}
		if len(matches) == 0 {
			rows = append(rows, "  (no matches)")
		}
		if windowed {
			rows = append(rows, fmt.Sprintf("  (%d/%d)", pos+1, len(matches)))
		}
		lines = len(rows)

		head := "\r" + label + " " + string(query)
		// Autowrap is off while drawing so one row is always one screen line.
		fmt.Fprintf(out, "\x1b[?7l\r\x1b[J%s\r\n%s\x1b[%dA%s\x1b[?7h",
			head, strings.Join(rows, "\r\n"), lines, head)
	}
	defer func() {
		// Leave the list on screen and continue below it.
		fmt.Fprintf(out, "\x1b[%dB\r\n", lines)
	}()

	move := func(delta int) {
		if n := len(matches); n > 0 {
			pos = (pos + delta + n) % n
		}
	}
	setQuery := func(q []rune) {
		query = q
		matches = filterItems(items, string(q))
		pos, top = 0, 0
		if len(q) == 0 {
			pos = defaultIdx
		}
	}

	// Read byte by byte so input typed ahead is left for the next prompt.
	readByte := func() (byte, error) {
		var b [1]byte
		_, err := io.ReadFull(in, b[:])
		return b[0], err
	}

	render()
	for {
		b, err := readByte()
		if err != nil {
			return -1, err
		}

		// Escape sequence. A lone Esc can't be told apart from the start of a
		// sequence without a timeout, so it has no action of its own.
		for b == 0x1b {
			if b, err = readByte(); err != nil {
				return -1, err
			}
			// Arrow keys arrive as ESC [ A/B (normal cursor keys) or ESC O A/B
			// (application cursor keys, DECCKM). A full-screen program killed by an
			// abrupt disconnect can leave the terminal in application mode, so accept
			// both introducers rather than silently dropping the arrow keys.
			if b != '[' && b != 'O' {
				continue // an ordinary key after Esc, or another Esc
			}
			// Skip parameters up to the final byte, so keys such as Delete
			// (ESC [ 3 ~) don't leak characters into the filter.
			for {
				if b, err = readByte(); err != nil {
					return -1, err
				}
				if b < 0x20 || b > 0x3f {
					break
				}
			}
			switch b {
			case 'A':
				b = 16 // Ctrl+P
			case 'B':
				b = 14 // Ctrl+N
			case 0x1b, 3:
				// Truncated sequence: handle the key itself.
			default:
				b = 0
			}
		}

		switch {
		case b == '\r' || b == '\n':
			if len(matches) == 0 {
				continue
			}
			return matches[pos], nil
		case b == 3: // Ctrl+C
			return -1, fmt.Errorf("cancelled")
		case b == 16: // Ctrl+P
			move(-1)
		case b == 14: // Ctrl+N
			move(1)
		case b == 127 || b == 8: // Backspace
			if len(query) == 0 {
				continue
			}
			setQuery(query[:len(query)-1])
		case b == 21: // Ctrl+U
			setQuery(nil)
		case b >= 0x20:
			buf := []byte{b}
			for b >= utf8.RuneSelf && !utf8.FullRune(buf) {
				c, err := readByte()
				if err != nil {
					return -1, err
				}
				buf = append(buf, c)
			}
			r, _ := utf8.DecodeRune(buf)
			if r == utf8.RuneError || !unicode.IsPrint(r) {
				continue
			}
			setQuery(append(query, r))
		default:
			continue
		}

		render()
	}
}
