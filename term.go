package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/term"
)

type Event struct {
	Kind string // key, mouse, paste, resize, gone, or an answer: graphics, cell, answered
	Key  string // "a", "shift+left", "ctrl+s", "enter" ...
	Text string // pasted text
	Act  string // press, release, drag, move, wheelup, wheeldown, wheelleft, wheelright
	X, Y int
	Ctrl bool
}

type Terminal struct {
	old *term.State
}

func openTerminal() (*Terminal, error) {
	old, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return nil, err
	}
	// Alternate screen, no cursor, mouse with motion, bracketed paste (this is
	// how dropped files arrive), and a background that matches the app.
	fmt.Print("\x1b[?1049h\x1b[?25l\x1b[?1003h\x1b[?1006h\x1b[?2004h\x1b]11;#0c0c0c\x1b\\\x1b[2J")
	return &Terminal{old}, nil
}

func (t *Terminal) close() {
	fmt.Print("\x1b_Ga=d,d=A,q=2\x1b\\\x1b]111\x1b\\\x1b[?2004l\x1b[?1006l\x1b[?1003l\x1b[0m\x1b[?25h\x1b[?1049l")
	term.Restore(int(os.Stdin.Fd()), t.old)
	dropShared()
}

func termSize() (int, int) {
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w < 1 || h < 1 {
		return 80, 24
	}
	return w, h
}

func readInput(out chan<- Event) {
	chunks := make(chan []byte, 16)
	go func() {
		defer close(chunks)
		for {
			b := make([]byte, 64<<10)
			n, err := os.Stdin.Read(b)
			if n > 0 {
				chunks <- b[:n]
			}
			if err != nil {
				return
			}
		}
	}()
	var buf []byte
	for {
		var timeout <-chan time.Time
		if len(buf) > 0 { // an escape that may still be completed
			timeout = time.After(40 * time.Millisecond)
		}
		select {
		case b, ok := <-chunks:
			if !ok {
				out <- Event{Kind: "gone"}
				return
			}
			if len(buf) == 0 && looksLikePath(string(b)) {
				out <- Event{Kind: "paste", Text: string(b)} // dropped, without bracketed paste
				continue
			}
			buf = append(buf, b...)
			var evs []Event
			evs, buf = parseInput(buf, false)
			for _, e := range evs {
				out <- e
			}
		case <-timeout:
			if strings.HasPrefix(string(buf), "\x1b[200~") {
				continue // a long paste is still arriving
			}
			var evs []Event
			evs, buf = parseInput(buf, true)
			for _, e := range evs {
				out <- e
			}
		}
	}
}

func looksLikePath(s string) bool {
	if len(s) < 4 || strings.ContainsRune(s, 0x1b) {
		return false
	}
	for _, p := range []string{"/", "~/", "'/", "\"/", "file://"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// parseInput turns terminal bytes into events. Bytes that may be the start of
// a longer sequence are returned, unless final is set.
func parseInput(b []byte, final bool) ([]Event, []byte) {
	var evs []Event
	key := func(k string) { evs = append(evs, Event{Kind: "key", Key: k}) }
	for len(b) > 0 {
		c := b[0]
		if c != 0x1b {
			switch {
			case c == '\r':
				key("enter")
			case c == '\n':
				key("ctrl+j")
			case c == '\t':
				key("tab")
			case c == 0x7f || c == 8:
				key("backspace")
			case c == ' ':
				key("space")
			case c == 0:
			case c < 0x20:
				key("ctrl+" + string(rune('a'+c-1)))
			default:
				if !utf8.FullRune(b) && !final {
					return evs, b
				}
				r, n := utf8.DecodeRune(b)
				key(string(r))
				b = b[n:]
				continue
			}
			b = b[1:]
			continue
		}
		s := string(b)
		if s == "\x1b" || s == "\x1b[" || s == "\x1bO" {
			if !final {
				return evs, b
			}
			key("esc")
			return evs, nil
		}
		if rest, ok := strings.CutPrefix(s, "\x1b[200~"); ok {
			text, _, done := strings.Cut(rest, "\x1b[201~")
			if !done && !final {
				return evs, b
			}
			evs = append(evs, Event{Kind: "paste", Text: text})
			b = b[min(len(b), len("\x1b[200~")+len(text)+len("\x1b[201~")):]
			continue
		}
		if b[1] == '_' { // an answer about graphics
			text, _, done := strings.Cut(s[2:], "\x1b\\")
			if !done && !final {
				return evs, b
			}
			if ids, status, ok := strings.Cut(text, ";"); ok && strings.HasPrefix(ids, "Gi=") {
				evs = append(evs, Event{Kind: "graphics", Key: ids[3:], Text: status})
			}
			b = b[min(len(b), len(text)+4):]
			continue
		}
		if b[1] == 'O' {
			key(arrow(b[2], ""))
			b = b[3:]
			continue
		}
		if b[1] != '[' { // alt + key
			switch b[1] {
			case 'b':
				key("alt+left")
			case 'f':
				key("alt+right")
			case '\r':
				key("alt+enter")
			case 0x1b:
				key("esc")
				b = b[1:]
				continue
			}
			b = b[2:]
			continue
		}
		end := 2
		for end < len(b) && (b[end] < 0x40 || b[end] > 0x7e) {
			end++
		}
		if end == len(b) {
			if !final {
				return evs, b
			}
			return evs, nil
		}
		args, last := string(b[2:end]), b[end]
		b = b[end+1:]
		if strings.HasPrefix(args, "<") {
			if e, ok := parseMouse(args[1:], last); ok {
				evs = append(evs, e)
			}
			continue
		}
		if last == 'c' && strings.HasPrefix(args, "?") {
			evs = append(evs, Event{Kind: "answered"})
			continue
		}
		if last == 't' {
			e := Event{Kind: "cell"}
			if n, _ := fmt.Sscanf(args, "6;%d;%d", &e.Y, &e.X); n == 2 {
				evs = append(evs, e)
			}
			continue
		}
		num, mod, _ := strings.Cut(args, ";")
		pre := map[string]string{"2": "shift+", "3": "alt+", "4": "alt+shift+", "5": "ctrl+", "6": "ctrl+shift+"}[mod]
		if last == '~' {
			switch num {
			case "1", "7":
				key(pre + "home")
			case "3":
				key(pre + "delete")
			case "4", "8":
				key(pre + "end")
			case "5":
				key(pre + "pageup")
			case "6":
				key(pre + "pagedown")
			}
			continue
		}
		if last == 'Z' {
			key("shift+tab")
		} else if k := arrow(last, pre); k != "" {
			key(k)
		}
	}
	return evs, nil
}

func arrow(c byte, pre string) string {
	switch c {
	case 'A':
		return pre + "up"
	case 'B':
		return pre + "down"
	case 'C':
		return pre + "right"
	case 'D':
		return pre + "left"
	case 'H':
		return pre + "home"
	case 'F':
		return pre + "end"
	}
	return ""
}

func parseMouse(args string, last byte) (Event, bool) {
	p := strings.Split(args, ";")
	if len(p) != 3 {
		return Event{}, false
	}
	btn, e1 := strconv.Atoi(p[0])
	x, e2 := strconv.Atoi(p[1])
	y, e3 := strconv.Atoi(p[2])
	if e1 != nil || e2 != nil || e3 != nil {
		return Event{}, false
	}
	e := Event{Kind: "mouse", X: x - 1, Y: y - 1, Ctrl: btn&(16|8) != 0}
	switch b := btn &^ (4 | 8 | 16); {
	case b >= 64 && b <= 67:
		e.Act = [...]string{"wheelup", "wheeldown", "wheelleft", "wheelright"}[b-64]
	case b&32 != 0 && b&3 == 3:
		e.Act = "move"
	case b&32 != 0:
		e.Act = "drag"
	case b == 0 && last == 'M':
		e.Act = "press"
	case last == 'm':
		e.Act = "release"
	default:
		return e, false
	}
	return e, true
}
