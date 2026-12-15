package main

import (
	"os"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

type RGB uint32

func rgb(r, g, b uint8) RGB { return RGB(r)<<16 | RGB(g)<<8 | RGB(b) }

func (c RGB) parts() (int, int, int) { return int(c >> 16), int(c >> 8 & 255), int(c & 255) }

// Untinted greys, one step lighter for each layer. Color is left to the film.
const (
	cFrame = RGB(0x0c0c0c)
	cPanel = RGB(0x161616)
	cCard  = RGB(0x202020)
	cPop   = RGB(0x2a2a2a)
	cHover = RGB(0x242424)
	cLine  = RGB(0x2e2e2e)
	cText  = RGB(0xededed)
	cMuted = RGB(0xa1a1a1)
	cDim   = RGB(0x7c7c7c)
	cStone = RGB(0xeeede9)
	cInk   = RGB(0x171717)
	cTeal  = RGB(0x5fafaf)
	cGreen = RGB(0x5faf87)
	cLeaf  = RGB(0x87af5f)
	cAmber = RGB(0xd7af5f)
	cRed   = RGB(0xd75f5f)
)

// cClear is no background at all: pictures below shine through.
const cClear = RGB(1 << 30)

type Cell struct {
	R      rune // 0 is the right half of a wide character
	Fg, Bg RGB
}

type Screen struct {
	W, H      int
	cells     []Cell
	shown     []Cell
	truecolor bool
	out       strings.Builder

	pixels bool // the terminal shows real pictures
	shared bool // and reads them from shared memory
	cw, ch int  // pixels in a cell
	placed map[string]*picture
	want   map[string]*picture
	lastID int
}

func newScreen(w, h int) *Screen {
	s := &Screen{truecolor: true, placed: map[string]*picture{}, want: map[string]*picture{}, lastID: 7000}
	if ct := os.Getenv("COLORTERM"); ct != "truecolor" && ct != "24bit" {
		s.truecolor = strings.Contains(os.Getenv("TERM"), "direct") || os.Getenv("TERM_PROGRAM") == "ghostty"
	}
	s.resize(w, h)
	return s
}

func (s *Screen) resize(w, h int) {
	s.wipe()
	if cw, ch := cellPixels(); cw > 0 {
		s.cw, s.ch = cw, ch
	}
	s.W, s.H = w, h
	s.cells = make([]Cell, w*h)
	s.shown = make([]Cell, w*h)
	for i := range s.shown {
		s.shown[i].R = -1
	}
}

func (s *Screen) clear(bg RGB) {
	for i := range s.cells {
		s.cells[i] = Cell{' ', cText, bg}
	}
}

func (s *Screen) at(x, y int) *Cell {
	if x < 0 || y < 0 || x >= s.W || y >= s.H {
		return &Cell{}
	}
	return &s.cells[y*s.W+x]
}

func (s *Screen) set(x, y int, r rune, fg, bg RGB) { *s.at(x, y) = Cell{r, fg, bg} }

func (s *Screen) fill(x, y, w, h int, bg RGB) {
	for j := y; j < y+h; j++ {
		for i := x; i < x+w; i++ {
			*s.at(i, j) = Cell{' ', cText, bg}
		}
	}
}

func runeWidth(r rune) int {
	switch {
	case r < 0x300:
		return 1
	case r <= 0x36f, r == 0x200d, r >= 0xfe00 && r <= 0xfe0f:
		return 0
	case r >= 0x1100 && r <= 0x115f, r >= 0x2e80 && r <= 0xa4cf, r >= 0xac00 && r <= 0xd7a3,
		r >= 0xf900 && r <= 0xfaff, r >= 0xfe30 && r <= 0xfe6f, r >= 0xff00 && r <= 0xff60,
		r >= 0x1f300 && r <= 0x1faff, r >= 0x20000 && r <= 0x3fffd:
		return 2
	}
	return 1
}

func textWidth(t string) int {
	n := 0
	for _, r := range norm.NFC.String(t) {
		n += runeWidth(r)
	}
	return n
}

// cut shortens text to w columns with an ellipsis.
func cut(t string, w int) string {
	t = norm.NFC.String(t)
	if w <= 0 {
		return ""
	}
	if textWidth(t) <= w {
		return t
	}
	n, out := 0, []rune{}
	for _, r := range t {
		if n+runeWidth(r) > w-1 {
			break
		}
		n += runeWidth(r)
		out = append(out, r)
	}
	return string(out) + "…"
}

// text draws on whatever background is already there and returns the next x.
func (s *Screen) text(x, y int, t string, fg RGB) int {
	for _, r := range norm.NFC.String(t) {
		w := runeWidth(r)
		if w == 0 || r < 0x20 {
			continue
		}
		c := s.at(x, y)
		c.R, c.Fg = r, fg
		if w == 2 {
			c = s.at(x+1, y)
			c.R, c.Fg = 0, fg
		}
		x += w
	}
	return x
}

func (s *Screen) textRight(x, y int, t string, fg RGB) { s.text(x-textWidth(t), y, t, fg) }

func (s *Screen) color(kind string, c RGB) {
	if c == cClear {
		s.out.WriteString("49")
		return
	}
	r, g, b := c.parts()
	o := &s.out
	o.WriteString(kind)
	if s.truecolor {
		o.WriteString(";2;")
		o.WriteString(strconv.Itoa(r))
		o.WriteByte(';')
		o.WriteString(strconv.Itoa(g))
		o.WriteByte(';')
		o.WriteString(strconv.Itoa(b))
		return
	}
	o.WriteString(";5;")
	if hi, lo := max(r, g, b), min(r, g, b); hi-lo < 10 && hi > 4 && hi < 246 {
		o.WriteString(strconv.Itoa(232 + clamp((hi-3)/10, 0, 23)))
		return
	}
	q := func(v int) int {
		if v < 48 {
			return 0
		}
		return min(5, (v-35)/40)
	}
	o.WriteString(strconv.Itoa(16 + 36*q(r) + 6*q(g) + q(b)))
}

// flush sends only the cells that changed since last time.
func (s *Screen) flush() {
	o := &s.out
	o.Reset()
	var fg, bg RGB = 1 << 31, 1 << 31
	cx, cy := -1, -1
	if s.pixels {
		s.pictures(o)
		if o.Len() > 0 {
			all := o.String()
			o.Reset()
			o.WriteString("\x1b[?2026h" + all)
		}
	}
	for y := 0; y < s.H; y++ {
		for x := 0; x < s.W; x++ {
			i := y*s.W + x
			c := s.cells[i]
			if c == s.shown[i] {
				continue
			}
			s.shown[i] = c
			if c.R == 0 {
				continue
			}
			if o.Len() == 0 {
				o.WriteString("\x1b[?2026h")
			}
			if cx != x || cy != y {
				o.WriteString("\x1b[")
				o.WriteString(strconv.Itoa(y + 1))
				o.WriteByte(';')
				o.WriteString(strconv.Itoa(x + 1))
				o.WriteByte('H')
			}
			if c.Fg != fg || c.Bg != bg {
				o.WriteString("\x1b[")
				was := fg
				if c.Fg != fg {
					s.color("38", c.Fg)
					fg = c.Fg
				}
				if c.Bg != bg {
					if c.Fg != was {
						o.WriteByte(';')
					}
					s.color("48", c.Bg)
					bg = c.Bg
				}
				o.WriteByte('m')
			}
			o.WriteRune(c.R)
			cx, cy = x+runeWidth(c.R), y
		}
	}
	if o.Len() > 0 {
		o.WriteString("\x1b[?2026l")
		os.Stdout.WriteString(o.String())
	}
}
