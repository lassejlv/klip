package main

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// Real pixels, through the Kitty graphics protocol. Everything is drawn below
// the cells' backgrounds: cells without a background of their own let the
// pictures through, and text always stays on top.

const zBelow = -1073742000 // plus a layer, 0..99

const (
	layerPanel = iota * 10
	layerPart
	layerLine
	layerDim
	layerSheet
	layerSheetPart
)

// Img is RGB, or RGBA when alpha is set.
type Img struct {
	w, h  int
	alpha bool
	pix   []byte
}

type picture struct {
	id       int
	key      string
	x, y     int // cell
	w, h     int // cells it fills; without w it keeps its shape
	ox       int // pixels into the first cell
	z        int
	make     func() Img
	produced bool
}

// askGraphics asks what the terminal can do. The last question is one every
// terminal answers, so silence before it means no.
func askGraphics() {
	fmt.Print("\x1b[16t") // the size of a cell in pixels
	fmt.Print("\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\")
	if name, err := shareMemory([]byte{0, 0, 0}); err == nil {
		fmt.Printf("\x1b_Gi=32,s=1,v=1,a=q,t=s,f=24,S=3;%s\x1b\\", base64.StdEncoding.EncodeToString([]byte(name)))
	}
	fmt.Print("\x1b[c")
}

// cellPixels is the size of one character, or 0, 0 when it is unknown.
func cellPixels() (int, int) {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 {
		return 0, 0
	}
	return int(ws.Xpixel) / int(ws.Col), int(ws.Ypixel) / int(ws.Row)
}

// paint puts a picture on the screen for this frame. Give the same key and the
// terminal keeps what it has; make is only called when the key is new.
func (s *Screen) paint(slot, key string, x, y, w, h, layer int, make func() Img) {
	s.paintAt(slot, key, x, y, w, h, 0, layer, make)
}

func (s *Screen) paintAt(slot, key string, x, y, w, h, ox, layer int, make func() Img) {
	if x < 0 || y < 0 || x >= s.W || y >= s.H {
		return
	}
	s.want[slot] = &picture{key: key, x: x, y: y, w: w, h: h, ox: ox, z: zBelow + layer, make: make}
}

// pictures brings the terminal from what it shows to what this frame wants.
func (s *Screen) pictures(o *strings.Builder) {
	place := func(p *picture, how string) {
		fmt.Fprintf(o, "\x1b[%d;%dH\x1b_G%s,i=%d,p=1,q=2,C=1,z=%d", p.y+1, p.x+1, how, p.id, p.z)
		if p.w > 0 {
			fmt.Fprintf(o, ",c=%d", p.w)
		}
		fmt.Fprintf(o, ",r=%d", p.h)
		if p.ox > 0 {
			fmt.Fprintf(o, ",X=%d", p.ox)
		}
	}
	for slot, p := range s.want {
		old := s.placed[slot]
		if old != nil && old.key == p.key {
			p.id = old.id
			if old.x != p.x || old.y != p.y || old.w != p.w || old.h != p.h || old.ox != p.ox || old.z != p.z {
				place(p, "a=p")
				o.WriteString("\x1b\\")
			}
			continue
		}
		img := p.make()
		if img.w < 1 || img.h < 1 {
			delete(s.want, slot)
			continue
		}
		s.lastID++
		p.id = s.lastID
		format := 24
		if img.alpha {
			format = 32
		}
		how := fmt.Sprintf("a=T,f=%d,s=%d,v=%d", format, img.w, img.h)
		if s.shared {
			if name, err := shareMemory(img.pix); err == nil {
				place(p, how+fmt.Sprintf(",t=s,S=%d", len(img.pix)))
				o.WriteByte(';')
				o.WriteString(base64.StdEncoding.EncodeToString([]byte(name)))
				o.WriteString("\x1b\\")
				continue
			}
		}
		var z bytes.Buffer
		zw, _ := zlib.NewWriterLevel(&z, zlib.BestSpeed)
		zw.Write(img.pix)
		zw.Close()
		data := base64.StdEncoding.EncodeToString(z.Bytes())
		for first := true; first || data != ""; first = false {
			n := min(len(data), 4096)
			more := 0
			if n < len(data) {
				more = 1
			}
			if first {
				place(p, how+",o=z")
				fmt.Fprintf(o, ",m=%d;", more)
			} else {
				fmt.Fprintf(o, "\x1b_Gm=%d,q=2;", more)
			}
			o.WriteString(data[:n])
			o.WriteString("\x1b\\")
			data = data[n:]
		}
	}
	for slot, old := range s.placed { // after the new one is up, so nothing blinks
		if p := s.want[slot]; p == nil || p.id != old.id {
			fmt.Fprintf(o, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", old.id)
		}
	}
	s.placed, s.want = s.want, map[string]*picture{}
}

// wipe forgets every picture, here and in the terminal.
func (s *Screen) wipe() {
	if s.pixels {
		fmt.Print("\x1b_Ga=d,d=A,q=2\x1b\\")
	}
	s.placed, s.want = map[string]*picture{}, map[string]*picture{}
}
