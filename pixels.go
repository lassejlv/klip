package main

import (
	"fmt"
	"image"
	"math"
)

// Canvas is what the interface draws its pixels on before they are sent to
// the terminal.
type Canvas struct {
	w, h int
	pix  []byte // RGBA
}

func newCanvas(w, h int) *Canvas {
	w, h = max(w, 1), max(h, 1)
	return &Canvas{w, h, make([]byte, w*h*4)}
}

func (c *Canvas) img() Img { return Img{c.w, c.h, true, c.pix} }

// dot blends one pixel over what is there. cover is 0..1.
func (c *Canvas) dot(x, y int, col RGB, cover float64) {
	if x < 0 || y < 0 || x >= c.w || y >= c.h || cover <= 0 {
		return
	}
	r, g, b := col.parts()
	p := c.pix[(y*c.w+x)*4:]
	if cover >= 1 || p[3] == 0 {
		p[0], p[1], p[2], p[3] = uint8(r), uint8(g), uint8(b), uint8(math.Min(cover, 1)*255)
		return
	}
	mix := func(a uint8, b int) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*cover) }
	p[0], p[1], p[2] = mix(p[0], r), mix(p[1], g), mix(p[2], b)
	p[3] = uint8(float64(p[3]) + (255-float64(p[3]))*cover)
}

func (c *Canvas) rect(x, y, w, h int, col RGB) {
	for j := max(y, 0); j < min(y+h, c.h); j++ {
		for i := max(x, 0); i < min(x+w, c.w); i++ {
			c.dot(i, j, col, 1)
		}
	}
}

// inside is how much of a pixel lies in a rounded box, with smooth corners.
func inside(x, y int, bx, by, w, h, r float64) float64 {
	fx, fy := float64(x)+0.5-bx-w/2, float64(y)+0.5-by-h/2
	qx, qy := math.Abs(fx)-w/2+r, math.Abs(fy)-h/2+r
	d := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
	return math.Max(0, math.Min(1, 0.5-d))
}

func (c *Canvas) round(x, y, w, h, r float64, col RGB) {
	for j := max(int(y), 0); j < min(int(math.Ceil(y+h)), c.h); j++ {
		for i := max(int(x), 0); i < min(int(math.Ceil(x+w)), c.w); i++ {
			c.dot(i, j, col, inside(i, j, x, y, w, h, r))
		}
	}
}

// frame draws a rounded outline, t pixels thick, inside the canvas.
func (c *Canvas) frame(r, t float64, col RGB) {
	w, h := float64(c.w), float64(c.h)
	for y := range c.h {
		for x := range c.w {
			if x > int(r+t) && x < c.w-int(r+t)-1 && y > int(t)+1 && y < c.h-int(t)-2 {
				x = c.w - int(r+t) - 1
				continue
			}
			c.dot(x, y, col, inside(x, y, 0, 0, w, h, r)-inside(x, y, t, t, w-2*t, h-2*t, math.Max(r-t, 0)))
		}
	}
}

// clip rounds the corners of everything drawn so far.
func (c *Canvas) clip(r float64, left, right bool) {
	n := int(math.Ceil(r))
	for y := range c.h {
		if y > n && y < c.h-n-1 {
			continue
		}
		for x := range c.w {
			if x > n && x < c.w-n-1 {
				x = c.w - n - 1
				if x >= c.w {
					break
				}
			}
			if x <= n && !left || x >= c.w-n-1 && !right {
				continue
			}
			p := &c.pix[(y*c.w+x)*4+3]
			*p = uint8(float64(*p) * inside(x, y, 0, 0, float64(c.w), float64(c.h), r))
		}
	}
}

// film draws part of a thumbnail: sx..sx+sw by sy..sy+sh of it fills the box.
func (c *Canvas) film(b []byte, bw, bh, x, y, w, h int, sx, sy, sw, sh float64) {
	type step struct{ a, b, f int }
	xs := make([]step, w)
	for i := range xs {
		v := math.Max(0, math.Min(sx+(float64(i)+0.5)*sw/float64(w)-0.5, float64(bw-1)))
		xs[i] = step{int(v) * 3, min(int(v)+1, bw-1) * 3, int((v - math.Floor(v)) * 256)}
	}
	for j := range h {
		if y+j < 0 || y+j >= c.h {
			continue
		}
		v := math.Max(0, math.Min(sy+(float64(j)+0.5)*sh/float64(h)-0.5, float64(bh-1)))
		r0, r1, fy := int(v)*bw*3, min(int(v)+1, bh-1)*bw*3, int((v-math.Floor(v))*256)
		for i, s := range xs {
			if x+i < 0 || x+i >= c.w {
				continue
			}
			p := c.pix[((y+j)*c.w+x+i)*4:]
			for k := range 3 {
				top := int(b[r0+s.a+k])*(256-s.f) + int(b[r0+s.b+k])*s.f
				low := int(b[r1+s.a+k])*(256-s.f) + int(b[r1+s.b+k])*s.f
				p[k] = uint8((top*(256-fy) + low*fy) >> 16)
			}
			p[3] = 255
		}
	}
}

// wave draws sound as fine dithered dots rising from the bottom. level gives
// the loudest dB above -48 between two pixels.
func (c *Canvas) wave(x, y, w, h, d int, phase int, quiet bool, level func(from, to int) int) {
	for n := 0; n*d < w; n++ {
		db := level(n*d, n*d+d)
		tall := int(math.Pow(float64(db)/48, 1.7) * float64(h)) // quiet parts stay low, so speech has a shape
		for m := 0; (m+1)*d <= h; m++ {
			up := m * d
			on := m == 0 && (n+phase)%2 == 0
			if !on && (up >= tall || 270-190*up/max(tall, 1) <= bayer[m&7][(n+phase)&7]) {
				continue
			}
			col := cTeal
			switch v := min(int(math.Pow(float64(up+d)/float64(h), 1/1.7)*48), db); {
			case quiet:
				col = RGB(0x555555)
			case v >= 46:
				col = cRed
			case v >= 42:
				col = cAmber
			case v > 32:
				col = cLeaf
			case v > 20:
				col = cGreen
			}
			s := d
			if d > 2 {
				s--
			}
			c.rect(x+n*d, y+h-up-d, s, s, col)
		}
	}
}

// ditherImg redraws a picture with square dots, in color or in one ink.
func ditherImg(pix []byte, n, w, h, d int, mode string) {
	for y := 0; y < h; y += d {
		for x := 0; x < w; x += d {
			i := (min(y+d/2, h-1)*w + min(x+d/2, w-1)) * n
			r, g, b := int(pix[i]), int(pix[i+1]), int(pix[i+2])
			l := lum(r, g, b)
			on := l > bayer[(y/d)&7][(x/d)&7]
			switch {
			case mode == "mono" && on:
				r, g, b = cStone.parts()
			case mode == "mono":
				r, g, b = 10, 10, 10
			case on:
				lift := min(255*256/max(r, g, b, 1), 420)
				r, g, b = min(255, ((r*7+l)/8*lift)>>8), min(255, ((g*7+l)/8*lift)>>8), min(255, ((b*7+l)/8*lift)>>8)
			default:
				r, g, b = r*3/8, g*3/8, b*3/8
			}
			for q := y; q < min(y+d, h); q++ {
				for p := x; p < min(x+d, w); p++ {
					o := (q*w + p) * n
					pix[o], pix[o+1], pix[o+2] = uint8(r), uint8(g), uint8(b)
				}
			}
		}
	}
}

// resample scales an RGB picture smoothly.
func resample(b []byte, bw, bh, w, h int) []byte {
	c := newCanvas(w, h)
	c.film(b, bw, bh, 0, 0, w, h, 0, 0, float64(bw), float64(bh))
	out := make([]byte, w*h*3)
	for i := range w * h {
		copy(out[i*3:i*3+3], c.pix[i*4:i*4+3])
	}
	return out
}

// ---------------------------------------------------------------- app parts

func (a *App) px() bool { return a.scr.pixels && a.scr.cw > 0 && a.scr.ch > 0 }

func (a *App) corner() float64 { return math.Max(3, float64(a.scr.ch)*0.22) }

// part is the layer for things that sit on a panel, or on a dialog.
func (a *App) part() int {
	if a.modal != nil && a.inModal {
		return layerSheetPart
	}
	return layerPart
}

// panel is a surface: a flat box of cells, or a rounded one in pixels.
func (a *App) panel(x, y, w, h int, bg RGB, layer int) {
	if w < 1 || h < 1 {
		return
	}
	if !a.px() {
		a.scr.fill(x, y, w, h, bg)
		return
	}
	a.scr.fill(x, y, w, h, cClear)
	s, r := a.scr, a.corner()
	if h == 1 {
		r = float64(s.ch) * 0.28
	}
	a.scr.paint(fmt.Sprintf("box %d %d %d %d %d", x, y, w, h, layer), fmt.Sprint(bg, s.cw, s.ch), x, y, w, h, layer, func() Img {
		c := newCanvas(w*s.cw, h*s.ch)
		c.round(0, 0, float64(c.w), float64(c.h), r, bg)
		return c.img()
	})
}

// chip marks something that is hovered, chosen or focused.
func (a *App) chip(x, y, w, h int, bg RGB) { a.panel(x, y, w, h, bg, a.part()-5) }

func (a *App) slideBar(x, y, w int, frac float64, on bool) {
	s := a.scr
	n := int(math.Round(frac * float64(w*s.cw)))
	s.paint(fmt.Sprintf("slide %d %d", x, y), fmt.Sprint(n, w, on, s.cw, s.ch), x, y, w, 1, a.part(), func() Img {
		c := newCanvas(w*s.cw, s.ch)
		W, H := float64(c.w), float64(c.h)
		bar, knob := math.Max(2, math.Round(H*0.12)), H*0.2
		at := knob + frac*(W-2*knob)
		fg := cMuted
		if on {
			fg = cText
		}
		c.round(0, (H-bar)/2, W, bar, bar/2, RGB(0x454545))
		c.round(0, (H-bar)/2, at, bar, bar/2, fg)
		c.round(at-knob, H/2-knob, knob*2, knob*2, knob, fg)
		return c.img()
	})
}

// paintThumb is a library picture with rounded corners, cropped to its box.
func (a *App) paintThumb(m *Media, as *Assets, x, y, w, h int) {
	s := a.scr
	b := as.thumb(m.Dur * 0.2)
	key := fmt.Sprint(m.ID, a.view, b != nil, as.version(), s.cw, s.ch)
	if m.Kind != "audio" && b != nil {
		key = fmt.Sprint(m.ID, a.view, m.Path, len(as.thumbs) > int(m.Dur*0.2/math.Max(as.every, 0.01)), s.cw, s.ch)
	}
	s.paint(fmt.Sprintf("media %d", m.ID), key, x, y, w, h, layerPart, func() Img {
		c := newCanvas(w*s.cw, h*s.ch)
		c.rect(0, 0, c.w, c.h, cLine)
		switch {
		case m.Kind == "audio":
			c.rect(0, 0, c.w, c.h, cCard)
			k := m.Dur / float64(c.w)
			c.wave(0, 0, c.w, c.h-s.ch/6, a.grain(), 0, false, func(p, q int) int { return as.peak(float64(p)*k, float64(q)*k) })
		case b != nil:
			sx, sy, sw, sh := cover(c.w, c.h)
			c.film(b, thumbW, thumbH, 0, 0, c.w, c.h, sx, sy, sw, sh)
			if a.view != "picture" {
				ditherImg(c.pix, 4, c.w, c.h, a.grain(), a.view)
			}
		}
		c.clip(a.corner(), true, true)
		return c.img()
	})
}

// cover is the part of a thumbnail that fills a box of this shape.
func cover(w, h int) (x, y, sw, sh float64) {
	sw, sh = thumbW, thumbH
	if r := float64(w) / float64(h); r > sw/sh {
		sh = sw / r
	} else {
		sw = sh * r
	}
	return (thumbW - sw) / 2, (thumbH - sh) / 2, sw, sh
}

// grain is the size of a dithered dot in the interface.
func (a *App) grain() int { return max(2, a.scr.ch/12) }

// paintClip draws a whole clip on the timeline as one picture: its name bar,
// its film and its sound. The name itself is text on top.
func (a *App) paintClip(c *Clip, kind string, x0, x1, vx0, vx1, y, rows int, on, over, lost bool) {
	s, l := a.scr, a.lay
	m := a.p.media(c.Media)
	as := a.asset(m)
	start := a.scroll - float64(c.Start) + float64(vx0-l.tx)*a.zoom // frames into the clip at the left edge
	past := -1                                                      // pixels: sound after the end of the film is not heard
	if end := a.p.total(); kind == "audio" && len(a.p.Video) > 0 && c.Start+c.Len > end {
		past = max(0, int((float64(end-c.Start)-start)/a.zoom*float64(s.cw)))
	}
	key := fmt.Sprintf("%v %v %v %v %v %v|%.3f %.3f|%d %d %d %d|%v %v %v %s %d|%d %d %d", c.Media, c.In, c.Len, c.Speed, c.Volume, c.Look,
		start, a.zoom, x0-vx0, x1-vx0, vx1-vx0, rows, on, over, lost, a.view, past, as.version(), s.cw, s.ch) + fmt.Sprint(c.FadeIn, " ", c.FadeOut)
	s.paint(fmt.Sprintf("clip %d", c.ID), key, vx0, y, vx1-vx0, rows, layerPart, func() Img {
		k := newCanvas((vx1-vx0)*s.cw, rows*s.ch)
		fps := a.p.fps()
		frame := func(px int) float64 { return start + float64(px)/float64(s.cw)*a.zoom }
		src := func(px int) float64 { return c.In + frame(px)/fps*c.Speed }
		bg, head := cCard, cPop
		if over {
			head = RGB(0x343434)
		}
		if on {
			head = cStone
		}
		k.rect(0, 0, k.w, k.h, bg)
		if rows > 1 || kind == "title" {
			k.rect(0, 0, k.w, s.ch, head)
		}
		gain := int(math.Round(20 * math.Log10(math.Max(float64(c.Volume), 1)/100)))
		wave := func(top, tall int) {
			d := a.grain()
			k.wave(0, top, k.w, tall, d, 0, c.Volume == 0, func(p, q int) int {
				if v := as.peak(src(p), src(q)); v > 0 {
					return clamp(v+gain, 0, 48)
				}
				return 0
			})
		}
		switch {
		case kind == "video" && !lost:
			film := rows - 1
			if m != nil && m.HasAudio {
				film = l.thumbs
				wave((1+film)*s.ch+s.ch/8, (rows-1-film)*s.ch-s.ch/4)
			}
			tall := film * s.ch
			tile := max(8, tall*thumbW/thumbH)
			edge := (x0 - vx0) * s.cw // where the clip begins, left of the view
			for n := max(0, -edge/tile); edge+n*tile < k.w; n++ {
				at := edge + n*tile
				if b := as.thumb(src(at + tile/2)); b != nil {
					k.film(b, thumbW, thumbH, at, s.ch, tile, tall, 0, 0, thumbW, thumbH)
				}
			}
			if c.Look == "Mono" || c.Look == "Dither" {
				for i := s.ch * k.w * 4; i < (s.ch+tall)*k.w*4; i += 4 {
					v := uint8(lum(int(k.pix[i]), int(k.pix[i+1]), int(k.pix[i+2])))
					k.pix[i], k.pix[i+1], k.pix[i+2] = v, v, v
				}
			}
			mode := a.view
			if mode == "picture" && c.Look == "Dither" {
				mode = "mono"
			}
			if mode != "picture" {
				ditherImg(k.pix[s.ch*k.w*4:(s.ch+tall)*k.w*4], 4, k.w, tall, a.grain(), mode)
			}
		case kind == "audio" && rows > 1:
			wave(s.ch+s.ch/8, (rows-1)*s.ch-s.ch/4)
		case kind == "audio":
			wave(s.ch/6, s.ch*2/3)
		}
		if kind != "title" && (c.FadeIn > 0 || c.FadeOut > 0) { // fades show as a ramp into dark
			top := s.ch
			if rows == 1 {
				top = 0
			}
			for px := range k.w {
				f, at := 1.0, frame(px)
				if c.FadeIn > 0 {
					f = math.Min(f, at/float64(c.FadeIn))
				}
				if c.FadeOut > 0 {
					f = math.Min(f, (float64(c.Len)-at)/float64(c.FadeOut))
				}
				f = math.Max(f, 0)
				if f >= 1 {
					continue
				}
				dark := int(float64(k.h-top) * (1 - f))
				for y := top; y < top+dark; y++ {
					k.dot(px, y, cPanel, 0.72)
				}
			}
		}
		if past >= 0 {
			for y := range k.h {
				for x := past; x < k.w; x++ {
					k.dot(x, y, cPanel, 0.7)
				}
			}
		}
		left, right := x0 == vx0, x1 == vx1
		k.clip(a.corner(), left, right)
		if on || over {
			col, t := RGB(0x8a8a8a), math.Max(2, float64(s.ch)*0.06)
			if on {
				col = cStone
				k.frame(a.corner(), t, col)
			}
			if x1-x0 >= 4 { // the ends you can pull
				w, r := float64(s.cw)*0.5, a.corner()
				grip := func(x float64) {
					k.round(x, 0, w, float64(k.h), math.Min(r, w/2), col)
					n := math.Max(2, float64(s.cw)*0.1)
					k.round(x+(w-n)/2, float64(k.h)*0.4, n, float64(k.h)*0.2, n/2, cInk)
				}
				if rows > 1 {
					if left {
						grip(0)
					}
					if right {
						grip(float64(k.w) - w)
					}
				}
			}
		}
		return k.img()
	})
}

// paintHead is the playhead: a thin line that moves by pixels, not by cells.
func (a *App) paintHead(top, bottom int) {
	s, l := a.scr, a.lay
	at := (float64(a.head) - a.scroll) / a.zoom
	if at < 0 || at > float64(l.tw) {
		return
	}
	t := max(2, s.ch/16)
	wide := s.cw | 1
	left := l.tx*s.cw + int(math.Round(at*float64(s.cw))) - wide/2
	s.paintAt("head", fmt.Sprint(top, bottom, s.cw, s.ch), left/s.cw, top, 0, bottom-top, left%s.cw, layerLine, func() Img {
		c := newCanvas(wide, (bottom-top)*s.ch)
		mid, r := float64(wide)/2, float64(wide)/2
		c.round(0, float64(s.ch)*0.3, float64(wide), float64(s.ch)*0.5, r*0.6, cStone)
		c.rect(int(mid-float64(t)/2), s.ch*6/10, t, c.h, cStone)
		return c.img()
	})
}

// paintFilm is the preview: the picture itself, with fades and titles.
func (a *App) paintFilm(pix []byte, w, h int, key string) {
	s, r := a.scr, a.lay.canvas
	mode := a.view
	if a.printPreview() {
		mode = "picture"
	}
	fade := 1.0
	var titles []*Clip
	if a.peek == nil {
		if i := a.p.videoAt(a.head); i >= 0 {
			fade = fadeAt(&a.p.Video[i], a.head)
		}
		for i := range a.p.Titles {
			if t := &a.p.Titles[i]; a.head >= t.Start && a.head < t.Start+t.Len {
				titles = append(titles, t)
				key += fmt.Sprintf("|%q %d %s %s %v %.2f", t.Text, t.Size, t.Pos, t.Ink, t.Backed, fadeAt(t, a.head))
			}
		}
	}
	s.fill(r.x, r.y, r.w, r.h, cClear)
	s.paint("film", fmt.Sprintf("%s %s %.3f %d %d", key, mode, fade, w, h), r.x, r.y, r.w, r.h, layerPart, func() Img {
		if fade >= 1 && len(titles) == 0 && mode == "picture" {
			return Img{w, h, false, pix}
		}
		out := make([]byte, len(pix))
		k := int(fade * 256)
		for i, v := range pix {
			out[i] = uint8(int(v) * k >> 8)
		}
		if mode != "picture" {
			ditherImg(out, 3, w, h, max(2, min(w, h)/250), mode)
		}
		for _, t := range titles {
			over(out, w, a.titleLayer(t, w, h), fadeAt(t, a.head))
		}
		return Img{w, h, false, out}
	})
}

func (a *App) titleLayer(t *Clip, w, h int) *image.NRGBA {
	key := fmt.Sprint(t.Text, t.Size, t.Pos, t.Ink, t.Backed, w, h)
	if img := a.layers[key]; img != nil {
		return img
	}
	if len(a.layers) > 12 {
		a.layers = map[string]*image.NRGBA{}
	}
	img := titlePicture(t, w, h)
	a.layers[key] = img
	return img
}

// over blends a title onto an RGB picture.
func over(pix []byte, w int, t *image.NRGBA, f float64) {
	k := int(f * 256)
	for i := 0; i < len(t.Pix); i += 4 {
		v := int(t.Pix[i+3]) * k >> 8
		if v == 0 {
			continue
		}
		o := i / 4 * 3
		for c := range 3 {
			pix[o+c] = uint8((int(pix[o+c])*(255-v) + int(t.Pix[i+c])*v) / 255)
		}
	}
}

// paintWelcome is the sunset of the empty screen, in fine dots.
func (a *App) paintWelcome(x, y, w, h int) {
	s := a.scr
	s.fill(x, y, w, h, cClear)
	s.paint("welcome", fmt.Sprint(w, h, s.cw, s.ch), x, y, w, h, layerPart, func() Img {
		c := newCanvas(w*s.cw, h*s.ch)
		d := max(2, s.ch/10)
		nx, ny := c.w/d, c.h/d
		for j := range ny {
			for i := range nx {
				if sunset(float64(i)/float64(nx), float64(j)/float64(ny), float64(nx)/float64(ny), j) > float64(bayer[j&7][i&7]) {
					n := d
					if d > 2 {
						n--
					}
					c.rect(i*d, j*d, n, n, cStone)
				}
			}
		}
		return c.img()
	})
}

// paintProgress is the export bar, dissolving at its front.
func (a *App) paintProgress(x, y, w, h int, frac float64) {
	s := a.scr
	s.fill(x, y, w, h, cClear)
	n := int(frac * float64(w*s.cw))
	s.paint("progress", fmt.Sprint(n, w, s.cw, s.ch), x, y, w, h, layerSheetPart, func() Img {
		c := newCanvas(w*s.cw, h*s.ch)
		c.rect(0, 0, c.w, c.h, cPanel)
		d := a.grain()
		reach := 12 * s.cw
		for j := 0; j*d < c.h; j++ {
			for i := 0; i*d < c.w; i++ {
				if (n-i*d)*256/reach+n*64/c.w > bayer[j&7][i&7] {
					c.rect(i*d, j*d, d, d, cStone)
				}
			}
		}
		c.clip(a.corner(), true, true)
		return c.img()
	})
}
