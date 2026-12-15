package main

// Every picture in the app is drawn with braille characters, 2x4 dots each.
// An 8x8 Bayer matrix decides which dots are lit, so still pictures stay still
// and moving ones do not shimmer.

var bayer [8][8]int

func init() {
	for y := range 8 {
		for x := range 8 {
			v := 0
			for b := range 3 {
				xb, yb := x>>b&1, y>>b&1
				v = v<<2 | (xb^yb)<<1 | yb
			}
			bayer[y][x] = v*4 + 2 // 2..254
		}
	}
}

var dotBit = [4][2]rune{{1, 8}, {2, 16}, {4, 32}, {64, 128}}

func lum(r, g, b int) int { return (r*54 + g*183 + b*19) >> 8 }

// Mask marks dots that are drawn exactly, without dithering: 1 is ink, 2 is
// kept dark around it.
type Mask struct {
	dots []uint8
	ink  RGB
}

// drawPicture draws w*h pixels (one per dot) at x, y.
func (s *Screen) drawPicture(x, y, w, h int, pix []byte, mode string, masks []*Mask) {
	for cy := 0; cy*4 < h; cy++ {
		for cx := 0; cx*2 < w; cx++ {
			if mode == "sharp" {
				s.halfBlock(x+cx, y+cy, cx*2, cy*4, w, h, pix, masks)
				continue
			}
			var r, g, b, n, ws int
			bits := rune(0x2800)
			ink, inked := RGB(0), false
			for dy := range 4 {
				for dx := range 2 {
					px, py := cx*2+dx, cy*4+dy
					if px >= w || py >= h {
						continue
					}
					i := (py*w + px) * 3
					pr, pg, pb := int(pix[i]), int(pix[i+1]), int(pix[i+2])
					l := lum(pr, pg, pb)
					n++
					r, g, b, ws = r+pr*(l+8), g+pg*(l+8), b+pb*(l+8), ws+l+8
					on := l > bayer[py&7][px&7]
					for _, m := range masks {
						switch m.dots[py*w+px] {
						case 1:
							on, ink, inked = true, m.ink, true
						case 2:
							on = false
						}
					}
					if on {
						bits |= dotBit[dy][dx]
					}
				}
			}
			if n == 0 {
				continue
			}
			if inked { // a title: only its own dots, in its own color
				bits = 0x2800
				for dy := range 4 {
					for dx := range 2 {
						px, py := cx*2+dx, cy*4+dy
						for _, m := range masks {
							if px < w && py < h && m.dots[py*w+px] == 1 {
								bits |= dotBit[dy][dx]
							}
						}
					}
				}
				s.set(x+cx, y+cy, bits, ink, RGB(0x060606))
				continue
			}
			r, g, b = r/ws, g/ws, b/ws
			if mode == "mono" {
				s.set(x+cx, y+cy, bits, cStone, RGB(0x080808))
				continue
			}
			// The dots carry the brightness, so their color is lifted; a dark
			// tint of the same color behind them holds the shapes together.
			lift := min(255*256/max(r, g, b, 1), 420)
			l := lum(r, g, b) // a little grey keeps strong colors from glowing
			dot := func(v int) uint8 { return uint8(min(255, ((v*7+l)/8*lift)>>8)) }
			s.set(x+cx, y+cy, bits, rgb(dot(r), dot(g), dot(b)), rgb(uint8(r*3/8), uint8(g*3/8), uint8(b*3/8)))
		}
	}
}

func (s *Screen) halfBlock(x, y, px, py, w, h int, pix []byte, masks []*Mask) {
	var c [2]RGB
	for half := range 2 {
		r, g, b, n, ink := 0, 0, 0, 0, 0
		var over RGB
		for dy := range 2 {
			for dx := range 2 {
				qx, qy := px+dx, py+half*2+dy
				if qx >= w || qy >= h {
					continue
				}
				i := (qy*w + qx) * 3
				r, g, b, n = r+int(pix[i]), g+int(pix[i+1]), b+int(pix[i+2]), n+1
				for _, m := range masks {
					if m.dots[qy*w+qx] == 1 {
						ink, over = ink+1, m.ink
					}
				}
			}
		}
		if n == 0 {
			continue
		}
		c[half] = rgb(uint8(r/n), uint8(g/n), uint8(b/n))
		if ink > 0 {
			c[half] = mix(c[half], over, float64(ink)/float64(n))
		}
	}
	s.set(x, y, '▀', c[0], c[1])
}

func mix(a, b RGB, t float64) RGB {
	ar, ag, ab := a.parts()
	br, bg, bb := b.parts()
	f := func(p, q int) uint8 { return uint8(float64(p) + (float64(q)-float64(p))*t) }
	return rgb(f(ar, br), f(ag, bg), f(ab, bb))
}

// drawWave fills rows of one column with a dithered bar. The two levels are
// dots from the bottom, db is the loudest of them above -48; n is the column's place in the clip, so the pattern
// moves along with it.
func (s *Screen) drawWave(x, y, rows, n, left, right, db int, quiet bool, bg RGB) {
	dots := rows * 4
	for r := range rows {
		bits := rune(0x2800)
		for dy := range 4 {
			up := dots - 1 - (r*4 + dy)
			for dx, l := range [2]int{left, right} {
				if up == 0 && (n*2+dx)%2 == 0 {
					bits |= dotBit[dy][dx] // a thin line where it is silent
				}
				if l > 0 && up < l && 270-190*up/l > bayer[(r*4+dy)&7][(n*2+dx)&7] {
					bits |= dotBit[dy][dx]
				}
			}
		}
		c := cTeal
		switch h := min((rows-r)*48/rows, db); { // loud parts reach the warm colors
		case quiet:
			c = RGB(0x555555)
		case h >= 46:
			c = cRed
		case h >= 42:
			c = cAmber
		case h > 32:
			c = cLeaf
		case h > 20:
			c = cGreen
		}
		s.set(x, y+r, bits, c, bg)
	}
}
