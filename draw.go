package main

import (
	"fmt"
	"math"
	"strings"
)

type rect struct{ x, y, w, h int }

type layout struct {
	media, preview, inspect rect
	canvas                  rect // cells
	pw, ph                  int  // canvas in dots
	bottom                  rect
	tx, tw                  int // timeline columns
	ruler, titles           int // rows
	video, thumbs, wave     int
	audio, laneH, lanes     int
}

func (a *App) arrange() {
	W, H := a.scr.W, a.scr.H
	l := layout{thumbs: 3, wave: 2, laneH: 2, lanes: 1}
	for _, c := range a.p.Audio {
		l.lanes = max(l.lanes, c.Lane+1)
	}
	if H >= 40 { // room for music and a voice at once
		l.lanes = lanes
	}
	if H < 36 {
		l.thumbs, l.wave, l.laneH = 2, 1, 1
	}
	if H > 54 {
		l.thumbs, l.wave, l.laneH = 4, 3, 3
	}
	th := 2 + 1 + 1 + 1 + l.thumbs + l.wave + 1 + l.lanes*l.laneH + 1
	if H < 36 {
		th--
	}
	l.bottom = rect{0, H - 1 - th, W, th}
	top, body := 2, H-1-th-1-2
	mw, iw := 0, 0
	if W >= 112 {
		iw = 32
	}
	if W >= 84 {
		mw = 30
	}
	if W < 112 && a.sel != 0 && W >= 84 { // narrow: the inspector takes the library's place
		mw, iw = 0, 32
	}
	if a.studio != nil {
		mw, iw = 0, clamp(W/4, 32, 40)
		th = clamp(H/5, 5, 10)
		l.bottom = rect{0, H - 2 - th, W, th}
		body = l.bottom.y - top - 1
	}
	l.media = rect{0, top, mw, body}
	x := mw
	if mw > 0 {
		x++
	}
	pw := W - x - iw
	if iw > 0 {
		pw--
	}
	l.preview = rect{x, top, pw, body}
	l.inspect = rect{W - iw, top, iw, body}

	fw, fh := a.p.size(0)
	cw, ch := max(2, pw-2), max(1, body-2)
	dw := cw * 2
	dh := dw * fh / fw
	if dh > ch*4 {
		dh = ch * 4
		dw = dh * fw / fh
	}
	l.pw, l.ph = max(2, dw/2*2), max(4, (dh+2)/4*4)
	l.canvas = rect{x + (pw-l.pw/2)/2, top + (body-l.ph/4)/2, l.pw / 2, l.ph / 4}
	if a.px() { // the box in cells that is closest to the film's shape
		kx, ky := float64(a.scr.cw)*float64(fh), float64(a.scr.ch)*float64(fw)
		cols, rows := cw, int(math.Round(float64(cw)*kx/ky))
		if rows > ch {
			cols, rows = int(math.Round(float64(ch)*ky/kx)), ch
		}
		cols, rows = max(cols, 1), max(rows, 1)
		l.canvas = rect{x + (pw-cols)/2, top + (body-rows)/2, cols, rows}
		w := float64(cols * a.scr.cw)
		h := w * float64(fh) / float64(fw)
		k := math.Min(1, math.Sqrt(1.3e6/(w*h))) // enough to look sharp, small enough to play smoothly
		l.pw, l.ph = max(2, int(w*k/2)*2), max(2, int(h*k/2)*2)
	}

	l.tx, l.tw = 2, W-4
	y := l.bottom.y + 1
	l.ruler = y
	l.titles = y + 1
	l.video = y + 2
	l.audio = l.video + 1 + l.thumbs + l.wave
	if H >= 36 {
		l.titles, l.video, l.audio = y+1, y+3, y+3+1+l.thumbs+l.wave+1
	}
	if l.pw != a.lay.pw || l.ph != a.lay.ph {
		a.shown, a.live = nil, nil
		a.masks = map[string]*Mask{}
	}
	resized := a.lay.tw != l.tw
	a.lay = l
	if resized && a.fitted {
		a.fit()
	}
}

func (a *App) draw() {
	s := a.scr
	a.regions = a.regions[:0]
	if a.px() {
		s.clear(cClear)
	} else {
		s.clear(cFrame)
	}
	if s.W < 60 || s.H < 24 {
		t := "Make the window larger"
		s.text((s.W-len(t))/2, s.H/2, t, cMuted)
		s.flush()
		return
	}
	a.arrange()
	if a.studio != nil {
		a.studio.draw(a)
	} else {
		a.drawTop()
		a.drawMedia()
		a.drawPreview()
		a.drawInspector()
		a.drawTimeline()
		a.drawFooter()
	}
	if a.ghost != "" && a.drag != nil && a.ghost != "audio" && a.ghost != "video" {
		t := " " + cut(a.ghost, 28) + " "
		s.fill(a.mx+1, a.my, textWidth(t), 1, cStone)
		s.text(a.mx+1, a.my, t, cInk)
	}
	if a.modal != nil {
		for i := range s.cells { // the app steps back behind a dialog
			s.cells[i].Fg = mix(s.cells[i].Fg, 0, 0.6)
			if s.cells[i].Bg != cClear {
				s.cells[i].Bg = mix(s.cells[i].Bg, 0, 0.45)
			}
		}
		if a.px() {
			s.paint("dim", "dim", 0, 0, s.W, s.H, layerDim, func() Img { return Img{1, 1, true, []byte{0, 0, 0, 140}} })
		}
		a.regions = a.regions[:0]
		a.inModal = true
		a.modal.draw(a)
		a.inModal = false
	}
	s.flush()
}

// ---------------------------------------------------------------- pieces

// button is a key and a label, and can be clicked.
func (a *App) button(x, y int, key, label string, fn func()) int {
	w := textWidth(key) + textWidth(label) + 3
	if key == "" {
		w = textWidth(label) + 2
	}
	s := a.scr
	if a.hover(x, y, w, 1) {
		a.chip(x, y, w, 1, cPop)
	}
	nx := s.text(x+1, y, key, cText)
	if key != "" {
		nx++
	}
	s.text(nx, y, label, cMuted)
	a.region(x, y, w, 1, func(Event) { fn() })
	return x + w
}

// primary is the one main action: solid stone.
func (a *App) primary(x, y int, label string, fn func()) int {
	w := textWidth(label) + 4
	bg := cStone
	if a.hover(x, y, w, 1) {
		bg = RGB(0xdedcd6)
	}
	a.panel(x, y, w, 1, bg, a.part())
	a.scr.text(x+2, y, label, cInk)
	a.region(x, y, w, 1, func(Event) { fn() })
	return x + w
}

func (a *App) slider(x, y, w int, frac float64, on bool) {
	if a.px() {
		a.slideBar(x, y, w, frac, on)
		return
	}
	s := a.scr
	n := int(math.Round(frac * float64(w*2)))
	fg := cMuted
	if on {
		fg = cText
	}
	for i := range w {
		switch {
		case n >= i*2+2:
			s.set(x+i, y, '⣿', fg, s.at(x+i, y).Bg)
		case n == i*2+1:
			s.set(x+i, y, '⡇', fg, s.at(x+i, y).Bg)
		default:
			s.set(x+i, y, '⠒', RGB(0x505050), s.at(x+i, y).Bg)
		}
	}
}

func (a *App) drawTop() {
	s := a.scr
	x := s.text(2, 0, "klip", cText)
	name := a.name()
	x += 3
	w := textWidth(cut(name, 30))
	if a.hover(x-1, 0, w+2, 1) {
		a.chip(x-1, 0, w+2, 1, cPop)
	}
	s.text(x, 0, cut(name, 30), cMuted)
	a.region(x-1, 0, w+2, 1, func(Event) { a.saveAs() })
	label := "Export"
	if a.job != nil {
		label = fmt.Sprintf("Exporting %d%%", int(a.job.at*100))
	}
	bw := textWidth(label) + 4
	a.primary(s.W-1-bw, 0, label, a.openExport)
	fw, fh := a.p.size(0)
	if a.p.total() > 0 {
		s.textRight(s.W-3-bw, 0, fmt.Sprintf("%d × %d   %s fps", fw, fh, rateName(a.p)), cDim)
	}
}

func rateName(p *Project) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", p.fps()), "0"), ".")
}

func (a *App) drawMedia() {
	r := a.lay.media
	if r.w == 0 {
		return
	}
	s := a.scr
	a.panel(r.x, r.y, r.w, r.h, cPanel, layerPanel)
	a.regions = append(a.regions, Region{r.x, r.y, r.w, r.h, func(Event) { a.selMedia = 0 }, func(e Event) {
		a.mediaTop += map[string]int{"wheelup": -1, "wheeldown": 1}[e.Act]
	}})
	per := 4
	room := max(1, (r.h-2)/per)
	a.mediaTop = clamp(a.mediaTop, 0, max(0, len(a.p.Media)-room))
	if len(a.p.Media) == 0 {
		s.text(r.x+2, r.y+1, "Your files end up here", cDim)
	}
	for i := a.mediaTop; i < len(a.p.Media); i++ {
		m := &a.p.Media[i]
		y := r.y + 1 + (i-a.mediaTop)*per
		if y+3 > r.y+r.h-2 {
			break
		}
		bg := cPanel
		if m.ID == a.selMedia {
			bg = cPop
		} else if a.hover(r.x, y, r.w, 3) {
			bg = cCard
		}
		if bg != cPanel {
			a.chip(r.x+1, y, r.w-2, 3, bg)
		}
		as := a.asset(m)
		if a.px() {
			a.paintThumb(m, as, r.x+2, y, 10, 3)
		} else if m.Kind == "audio" {
			for c := range 10 {
				t := m.Dur / 20
				l, r2 := as.peak(float64(c*2)*t, float64(c*2+1)*t), as.peak(float64(c*2+1)*t, float64(c*2+2)*t)
				s.drawWave(r.x+2+c, y, 3, c, l*12/48, r2*12/48, max(l, r2), false, bg)
			}
		} else if b := as.thumb(m.Dur * 0.2); b != nil {
			s.drawPicture(r.x+2, y, 20, 12, scaleThumb(b, 20, 12), a.view, nil)
		} else {
			s.fill(r.x+2, y, 10, 3, cLine)
		}
		s.text(r.x+13, y, cut(m.Name, r.w-15), cText)
		info := clock(m.Dur)
		if m.Kind == "image" {
			info = "Picture"
		}
		fg := cDim
		if a.lost[m.Path] {
			info, fg = "File is missing", cRed
		}
		s.text(r.x+13, y+1, info, fg)
		if m.W > 0 && !a.lost[m.Path] {
			s.text(r.x+13, y+2, fmt.Sprintf("%d × %d", m.W, m.H), cDim)
		}
		id, kind, name := m.ID, m.Kind, m.Name
		a.region(r.x+1, y, r.w-2, 3, func(e Event) {
			if a.selMedia == id && a.double(e) {
				a.edit("", func() { a.place(a.p.media(id), -1, a.head, 0) })
				a.say("Added %s", name)
				return
			}
			a.selMedia, a.sel = id, 0
			a.drag = &Drag{
				move: func(e Event) {
					a.ghost = name
					a.insertAt = -1
					if e.Y >= a.lay.bottom.y && kind != "audio" {
						a.insertAt = a.dropIndex(a.frameAt(e.X), 0)
					}
				},
				end: func(e Event) {
					if a.ghost == "" || e.Y < a.lay.bottom.y && !(Region{a.lay.preview.x, a.lay.preview.y, a.lay.preview.w, a.lay.preview.h, nil, nil}.has(e.X, e.Y)) {
						return
					}
					at, lane := a.insertAt, 0
					if e.Y >= a.lay.audio+a.lay.laneH {
						lane = 1
					}
					f := a.snap(a.frameAt(e.X), 0)
					if e.Y < a.lay.bottom.y {
						f = a.head
					}
					a.edit("", func() { a.place(a.p.media(id), at, max(f, 0), lane) })
				},
			}
		})
	}
	a.button(r.x+1, r.y+r.h-1, "o", "Add files", func() { a.modal = newBrowser(a.dir) })
}

func scaleThumb(b []byte, w, h int) []byte {
	out := make([]byte, w*h*3)
	for y := range h {
		for x := range w {
			i, o := (y*thumbH/h*thumbW+x*thumbW/w)*3, (y*w+x)*3
			out[o], out[o+1], out[o+2] = b[i], b[i+1], b[i+2]
		}
	}
	return out
}

// ---------------------------------------------------------------- preview

func (a *App) drawPreview() {
	r, c, s := a.lay.preview, a.lay.canvas, a.scr
	a.panel(r.x, r.y, r.w, r.h, cPanel, layerPanel)
	if a.p.total() == 0 {
		a.drawWelcome()
		return
	}
	a.region(c.x, c.y, c.w, c.h, func(Event) { a.toggle() })
	pix, pw, ph, key := a.live, a.lay.pw, a.lay.ph, a.liveKey
	size := pw * ph * 3
	if a.player == nil || len(pix) != size { // also right after the window changed size
		pix, pw, ph, key = a.still()
	}
	if len(pix) != pw*ph*3 || pw == 0 {
		pix, pw, ph, key = make([]byte, size), a.lay.pw, a.lay.ph, "black"
	}
	if a.px() {
		a.paintFilm(pix, pw, ph, key)
	} else {
		a.drawFilm(pix)
	}

	// Transport: time, play, length.
	y := r.y + r.h - 1
	if a.studio != nil {
		a.studio.transport(a, r, y)
		return
	}
	s.text(r.x+2, y, clockFine(a.p.secs(a.head)), cText)
	s.textRight(r.x+r.w-2, y, clockFine(a.p.secs(a.p.total())), cDim)
	mid := r.x + r.w/2
	icon := "▶"
	if a.player != nil {
		icon = "❚❚"
	}
	a.transport(mid-9, y, "│◀", func() { a.seek(a.cutNear(-1)) })
	a.transport(mid-2, y, icon, a.toggle)
	a.transport(mid+5, y, "▶│", func() { a.seek(a.cutNear(1)) })
}

// drawFilm is the preview in characters.
func (a *App) drawFilm(pix []byte) {
	s, c := a.scr, a.lay.canvas
	var masks []*Mask
	if a.peek == nil {
		pix = a.faded(pix)
		for i := range a.p.Titles {
			t := &a.p.Titles[i]
			if a.head < t.Start || a.head >= t.Start+t.Len {
				continue
			}
			key := fmt.Sprint(t.Text, t.Size, t.Pos, t.Ink, t.Backed)
			m := a.masks[key]
			if m == nil {
				if len(a.masks) > 60 {
					a.masks = map[string]*Mask{}
				}
				m = titleMask(t, a.lay.pw, a.lay.ph)
				a.masks[key] = m
			}
			if f := fadeAt(t, a.head); f < 1 {
				m = &Mask{m.dots, mix(0x0a0a0a, m.ink, f)}
			}
			masks = append(masks, m)
		}
	}
	mode := a.view
	if a.printPreview() {
		mode = "sharp"
	} else if i := a.p.videoAt(min(a.head, a.p.total()-1)); i >= 0 && a.p.Video[i].Look == "Dither" && mode == "dither" {
		mode = "mono"
	}
	s.drawPicture(c.x, c.y, a.lay.pw, a.lay.ph, pix, mode, masks)
}

func (a *App) transport(x, y int, icon string, fn func()) {
	w := textWidth(icon) + 2
	if a.hover(x, y, w, 1) {
		a.chip(x, y, w, 1, cPop)
	}
	a.scr.text(x+1, y, icon, cText)
	a.region(x, y, w, 1, func(Event) { fn() })
}

func fadeAt(c *Clip, head int) float64 {
	f, in, out := 1.0, head-c.Start, c.Start+c.Len-1-head
	if in < c.FadeIn {
		f = float64(in) / float64(c.FadeIn)
	}
	if out < c.FadeOut {
		f = math.Min(f, float64(out)/float64(c.FadeOut))
	}
	return math.Max(f, 0)
}

func (a *App) faded(pix []byte) []byte {
	i := a.p.videoAt(a.head)
	if i < 0 || pix == nil {
		return pix
	}
	f := fadeAt(&a.p.Video[i], a.head)
	if f >= 1 {
		return pix
	}
	out := make([]byte, len(pix))
	k := int(f * 256)
	for i, v := range pix {
		out[i] = uint8(int(v) * k >> 8)
	}
	return out
}

// still is the picture at the playhead, or at the edge being trimmed. While
// the exact frame loads it shows the nearest thing it has.
func (a *App) still() (pix []byte, w, h int, key string) {
	c, t := a.peek, a.peekAt
	w, h = a.lay.pw, a.lay.ph
	if c == nil {
		i := a.p.videoAt(min(a.head, a.p.total()-1))
		if i < 0 {
			return nil, w, h, ""
		}
		c = &a.p.Video[i]
		if a.studio != nil {
			preview := a.studio.preview()
			c = &preview
		}
		t = c.In + a.p.secs(min(a.head, a.p.total()-1)-c.Start)*c.Speed
	}
	m := a.p.media(c.Media)
	b, key := a.grab.get(a.p, c, t, w, h, a.px())
	if b != nil {
		a.shown, a.shownAt, a.shownKey, a.shownID = b, t, fmt.Sprint(c.Media), key
		return b, w, h, key
	}
	had := len(a.shown) == w*h*3
	if had && a.shownKey == fmt.Sprint(c.Media) && math.Abs(t-a.shownAt) < 0.4 {
		return a.shown, w, h, a.shownID
	}
	wide := func(w, h int) bool { r := float64(w) / float64(max(h, 1)); return r > 1.6 && r < 1.95 }
	if m != nil && wide(w, h) && wide(m.W, m.H) && c.Rotate == 0 && c.Look == "None" {
		as := a.asset(m)
		if b := as.thumb(t); b != nil && a.px() {
			return resample(b, thumbW, thumbH, w/2, h/2), w / 2, h / 2, fmt.Sprintf("thumb %s %d", m.Path, int(t/math.Max(as.every, 0.01)))
		} else if b != nil {
			return scaleThumb(b, w, h), w, h, ""
		}
	}
	if had {
		return a.shown, w, h, a.shownID
	}
	return nil, w, h, ""
}

// drawWelcome is the empty state: a small drawing and what to do.
func (a *App) drawWelcome() {
	r, s := a.lay.preview, a.scr
	w, h := min(44, r.w-8), min(12, r.h-8)
	y := r.y + (r.h-h-4)/2
	x := r.x + (r.w-w)/2
	if h >= 5 && a.px() {
		a.paintWelcome(x, y, w, h)
		y += h + 1
	} else if h >= 5 {
		pw, ph := w*2, h*4
		for cy := range h {
			for cx := range w {
				bits := rune(0x2800)
				for dy := range 4 {
					for dx := range 2 {
						px, py := cx*2+dx, cy*4+dy
						if sunset(float64(px)/float64(pw), float64(py)/float64(ph), float64(pw)/float64(ph), py) > float64(bayer[py&7][px&7]) {
							bits |= dotBit[dy][dx]
						}
					}
				}
				s.set(x+cx, y+cy, bits, cStone, cPanel)
			}
		}
		y += h + 1
	}
	line := func(t string, fg RGB) {
		s.text(r.x+(r.w-textWidth(t))/2, y, t, fg)
		y++
	}
	line("Drop videos, pictures or music here", cText)
	line("or press o to find them", cDim)
	a.region(r.x, r.y, r.w, r.h, func(Event) { a.modal = newBrowser(a.dir) })
}

func (a *App) drawFooter() {
	s := a.scr
	y := s.H - 1
	x := s.W - 1
	for _, b := range [][2]string{{"q", "quit"}, {"?", "all keys"}} {
		x -= textWidth(b[0]) + textWidth(b[1]) + 3
		k := b[0]
		a.button(x, y, b[0], b[1], func() { a.key(k) })
	}
	if a.toast != "" {
		fg := cMuted
		if a.toastBad {
			fg = cRed
		}
		s.text(2, y, cut(a.toast, x-4), fg)
		return
	}
	tip := "space plays, s splits at the playhead, drag a clip's ends to trim it"
	switch c, t := a.selected(); {
	case a.p.total() == 0:
		tip = ""
	case a.inspect:
		tip = "↑↓ choose, ←→ change, esc done"
	case a.p.Selection.To > 0:
		tip = "space loops, 1/2 nudge start, 3/4 nudge end, e exports, esc clears"
	case t == "title":
		tip = "enter edits the text, drag to move it, drag the ends to change how long it stays"
	case t == "audio":
		tip = "drag to move it, drag the ends to trim, m mutes"
	case c != nil:
		tip = "D opens Dither Studio, i opens settings, drag the ends to trim"
	}
	s.text(2, y, cut(tip, x-4), cDim)
}

// sunset is how bright the drawing of the empty screen is, 0..255, at a point
// from 0 to 1. It fades out towards its edges.
func sunset(u, v, ratio float64, row int) float64 {
	x, y := (u-0.5)*ratio, v
	const horizon, sun = 0.64, 0.27
	b := 30 + 70*y/horizon // sky, lighter near the sea
	if math.Hypot(x, y-horizon+sun*0.5) < sun && y < horizon {
		b = 250
	}
	if y >= horizon { // the sun's path on the water
		deep := (y - horizon) / (1 - horizon)
		b = 46 * (1 - deep)
		if math.Abs(x+0.06*math.Sin(y*90)) < sun*(0.9-0.45*deep) && row%3 != 0 {
			b = 215 - 90*deep
		}
	}
	ex, ey := (u-0.5)*2, (v-0.5)*2
	return b * math.Min(1, math.Max(0, 1.75*(1-math.Pow(ex*ex*0.95+ey*ey*0.8, 1.1))))
}
