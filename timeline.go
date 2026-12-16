package main

import (
	"fmt"
	"math"
	"time"
)

func (a *App) colOf(f int) int {
	return a.lay.tx + int(math.Floor((float64(f)-a.scroll)/a.zoom+1e-6))
}

func (a *App) frameAt(x int) int {
	return int(math.Round(a.scroll + float64(x-a.lay.tx)*a.zoom))
}

func (a *App) fit() {
	end := max(a.p.total(), trackEnd(a.p.Audio), trackEnd(a.p.Titles), 1)
	if a.lay.tw > 0 {
		a.zoom = math.Max(0.2, float64(end)/float64(a.lay.tw)*1.04)
	}
	a.scroll = 0
	a.redraw = true
}

func (a *App) zoomBy(k float64, around int) {
	a.fitted = false
	end := float64(max(a.p.total(), 30))
	z := math.Min(math.Max(a.zoom*k, 0.2), math.Max(end/float64(max(a.lay.tw, 1))*2, 1))
	col := (float64(around) - a.scroll) / a.zoom
	a.zoom = z
	a.scrollTo(float64(around) - col*z)
}

func (a *App) scrollTo(f float64) {
	end := float64(max(a.p.total(), trackEnd(a.p.Audio), trackEnd(a.p.Titles)))
	a.scroll = math.Max(0, math.Min(f, end-float64(a.lay.tw)*a.zoom*0.6))
	a.redraw = true
}

// reveal scrolls so the playhead stays in view.
func (a *App) reveal() {
	if a.lay.tw == 0 {
		return
	}
	switch x := a.colOf(a.head); {
	case x < a.lay.tx:
		a.scrollTo(float64(a.head) - float64(a.lay.tw)*a.zoom*0.1)
	case x >= a.lay.tx+a.lay.tw:
		a.scrollTo(float64(a.head) - float64(a.lay.tw)*a.zoom*0.1)
	}
}

// snap pulls a frame to the playhead or the nearest edge of another clip.
func (a *App) snap(f, skip int) int {
	best, reach := f, max(1, int(math.Ceil(a.zoom*1.2)))
	try := func(at int) {
		if d := abs(at - f); d <= reach && (best == f || d < abs(best-f)) {
			best = at
		}
	}
	try(0)
	try(a.head)
	for _, t := range [][]Clip{a.p.Video, a.p.Audio, a.p.Titles} {
		for _, c := range t {
			if c.ID != skip {
				try(c.Start)
				try(c.Start + c.Len)
			}
		}
	}
	return best
}

// dropIndex is the place in the film a clip lands when dropped at this frame.
func (a *App) dropIndex(f, skip int) int {
	for i, c := range a.p.Video {
		if c.ID != skip && f < c.Start+c.Len/2 {
			return i
		}
	}
	return len(a.p.Video)
}

func (a *App) drawTimeline() {
	l, s := a.lay, a.scr
	b := l.bottom
	a.panel(b.x, b.y, b.w, b.h, cPanel, layerPanel)
	a.regions = append(a.regions, Region{b.x, b.y, b.w, b.h, func(e Event) {
		if e.Y >= l.ruler {
			a.sel = 0
			a.scrub(e)
		}
	}, func(e Event) {
		switch {
		case e.Ctrl && e.Act == "wheelup":
			a.zoomBy(1/1.25, a.frameAt(e.X))
		case e.Ctrl && e.Act == "wheeldown":
			a.zoomBy(1.25, a.frameAt(e.X))
		case e.Act == "wheelup", e.Act == "wheelleft":
			a.scrollTo(a.scroll - a.zoom*4)
		default:
			a.scrollTo(a.scroll + a.zoom*4)
		}
	}})

	// Tools on the left, zoom on the right.
	x := 1
	tools := [][2]string{{"s", "Split"}, {"x", "Delete"}, {"D", "Dither"}, {"d", "Duplicate"}, {"t", "Title"}, {"z", "Undo"}, {"Z", "Redo"}}
	if r := a.p.Selection; r.To > 0 {
		x = s.text(2, b.y, cut("In "+clockFine(a.p.secs(r.From))+"   Out "+clockFine(a.p.secs(r.To)), s.W-28), cStone) + 1
		tools = [][2]string{{"e", "Export selection"}, {"b", "Name"}, {"esc", "Clear"}}
	}
	if len(a.p.Highlights) > 0 {
		tools = append([][2]string{{"B", fmt.Sprintf("Highlights (%d)", len(a.p.Highlights))}}, tools...)
	}
	for _, t := range tools {
		if x+textWidth(t[0])+textWidth(t[1])+3 > s.W-24 {
			break
		}
		k := t[0]
		x = a.button(x, b.y, t[0], t[1], func() { a.key(k) })
	}
	x = s.W - 24
	a.button(x, b.y, "", "−", func() { a.key("-") })
	a.button(x+14, b.y, "", "+", func() { a.key("+") })
	a.button(x+17, b.y, "f", "Fit", func() { a.key("f") })
	lo, hi := math.Log(0.2), math.Log(math.Max(float64(max(a.p.total(), 30))/float64(max(l.tw, 1))*2, 1))
	a.slider(x+4, b.y, 9, 1-(math.Log(a.zoom)-lo)/(hi-lo), false)
	zoomTo := func(e Event) {
		f := math.Min(1, math.Max(0, float64(e.X-x-4)/8))
		a.zoomBy(math.Exp(hi-(hi-lo)*f)/a.zoom, a.head)
	}
	a.region(x+4, b.y, 9, 1, func(e Event) { zoomTo(e); a.drag = &Drag{move: zoomTo} })

	if a.p.total() > 0 {
		a.drawRuler()
	}
	if len(a.p.Titles) == 0 && a.p.total() > 0 {
		s.text(l.tx+1, l.titles, "t adds a title", RGB(0x555555))
	}
	for i := range a.p.Titles {
		a.drawClip(&a.p.Titles[i], "title", l.titles, 1)
	}
	for i := range a.p.Video {
		a.drawClip(&a.p.Video[i], "video", l.video, 1+l.thumbs+l.wave)
	}
	if len(a.p.Audio) == 0 && a.p.total() > 0 && a.ghost == "" {
		s.text(l.tx+1, l.audio, "drop music or a voice recording to add sound", RGB(0x555555))
	}
	for i := range a.p.Audio {
		c := &a.p.Audio[i]
		a.drawClip(c, "audio", l.audio+c.Lane*l.laneH, l.laneH)
	}

	end := b.y + b.h - 1
	if a.insertAt >= 0 { // where the dragged clip will land
		at := 0
		if a.insertAt < len(a.p.Video) {
			at = a.p.Video[a.insertAt].Start
		} else {
			at = trackEnd(a.p.Video)
		}
		x := clamp(a.colOf(at), l.tx, l.tx+l.tw-1)
		if tall := 1 + l.thumbs + l.wave; a.px() {
			s.paint("insert", fmt.Sprint(s.cw, s.ch, tall), x, l.video, 1, tall, layerLine, func() Img {
				k := newCanvas(s.cw, tall*s.ch)
				w := math.Max(4, float64(s.cw)/3)
				k.round(0, 0, w, float64(k.h), w/2, cStone)
				return k.img()
			})
		} else {
			for y := l.video; y < l.video+tall; y++ {
				s.set(x, y, '┃', cStone, cPanel)
			}
		}
	}
	if a.px() {
		if a.p.total() > 0 {
			a.paintHead(l.ruler, end)
		}
		return
	}
	if x := a.colOf(a.head); x >= l.tx && x <= l.tx+l.tw && a.p.total() > 0 {
		s.set(x, l.ruler, '▼', cStone, cPanel)
		for y := l.ruler + 1; y < end; y++ {
			c := s.at(x, y)
			if c.Bg == cStone {
				c.R, c.Fg = '│', cInk
			} else {
				c.R, c.Fg = '│', cStone
			}
		}
	}
}

func (a *App) drawRuler() {
	l, s := a.lay, a.scr
	if r := a.p.Selection; r.To > 0 {
		left := max(l.tx, a.colOf(r.From))
		right := min(l.tx+l.tw, a.colOf(r.To-1)+1)
		if right > left {
			a.chip(left, l.ruler, right-left, 1, cPop)
			for x := left; x < right; x++ {
				s.text(x, l.ruler, "━", cMuted)
			}
		}
	}
	every := 1.0
	for _, every = range []float64{0.5, 1, 2, 5, 10, 15, 30, 60, 120, 300, 600, 1800} {
		if every*a.p.fps()/a.zoom >= 12 {
			break
		}
	}
	for n := int(a.p.secs(int(a.scroll)) / every); ; n++ {
		x := a.colOf(a.p.frames(float64(n) * every))
		if x >= l.tx+l.tw-4 {
			break
		}
		if x < l.tx {
			continue
		}
		t := clock(float64(n) * every)
		if every < 1 && n%2 == 1 {
			t = "·"
		}
		if h := a.colOf(a.head); h >= x-1 && h <= x+len(t) {
			continue // the playhead is here
		}
		s.text(x, l.ruler, t, cDim)
	}
}

// scrub moves the playhead with the mouse until it is released.
func (a *App) scrub(e Event) {
	to := func(e Event) {
		if a.p.total() == 0 {
			return
		}
		x := e.X
		if x <= a.lay.tx-1 { // past the edge: the timeline follows
			a.scrollTo(a.scroll - a.zoom*3)
		} else if x >= a.lay.tx+a.lay.tw {
			a.scrollTo(a.scroll + a.zoom*3)
		}
		a.seek(a.frameAt(clamp(x, a.lay.tx, a.lay.tx+a.lay.tw-1)))
	}
	to(e)
	a.drag = &Drag{move: to}
}

func (a *App) drawClip(c *Clip, kind string, y, h int) {
	l, s := a.lay, a.scr
	x0, x1 := a.colOf(c.Start), a.colOf(c.Start+c.Len)
	if x1 <= x0 {
		x1 = x0 + 1
	}
	if x1-x0 >= 3 {
		x1-- // a sliver of air between clips
	}
	vx0, vx1 := max(x0, l.tx), min(x1, l.tx+l.tw)
	if vx0 >= vx1 {
		return
	}
	on := c.ID == a.sel
	over := a.hover(vx0, y, vx1-vx0, h)
	bg, head, ink := cCard, cPop, cMuted
	if over {
		head = RGB(0x343434)
	}
	if on {
		head, ink = cStone, cInk
	}
	if a.px() {
		s.fill(vx0, y, vx1-vx0, h, cClear)
	} else {
		s.fill(vx0, y, vx1-vx0, h, bg)
		s.fill(vx0, y, vx1-vx0, 1, head)
	}
	m := a.p.media(c.Media)
	label := c.Text
	if m != nil {
		label = m.Name
		if c.Dither.Preset != "" {
			label = c.Dither.Preset + "  " + label
		}
		if c.Speed != 1 {
			label = speedName(c.Speed) + "  " + label
		}
		if m.HasAudio && c.Volume == 0 {
			label = "muted  " + label
		}
	}
	lost := m != nil && a.lost[m.Path]
	if lost {
		label = "missing: " + label
		if !on {
			ink = cRed
		}
	}
	id := c.ID
	a.region(vx0, y, vx1-vx0, h, func(e Event) { a.grabClip(id, kind, x0, x1, e) })
	if a.px() {
		a.paintClip(c, kind, x0, x1, vx0, vx1, y, h, on, over, lost)
		if vx1-vx0 >= 5 && (kind != "audio" || h > 1) {
			s.text(vx0+1, y, cut(label, vx1-vx0-2), ink)
		}
		return
	}
	as := a.asset(m)
	src := func(col, half int) float64 { // seconds into the source at this dot
		return c.In + (a.scroll+(float64(col-l.tx)+float64(half)/2)*a.zoom-float64(c.Start))/a.p.fps()*c.Speed
	}
	wave := func(top, rows int, bg RGB) {
		dots := rows * 4
		gain := int(math.Round(20 * math.Log10(math.Max(float64(c.Volume), 1)/100)))
		db := func(t0, t1 float64) int {
			p := as.peak(t0, t1)
			if p == 0 {
				return 0
			}
			return clamp(p+gain, 0, 48)
		}
		for x := vx0; x < vx1; x++ {
			p, q := db(src(x, 0), src(x, 1)), db(src(x, 1), src(x, 2))
			s.drawWave(x, top, rows, x-x0, (p*dots+24)/48, (q*dots+24)/48, max(p, q), c.Volume == 0, bg)
		}
	}
	switch kind {
	case "video":
		if !lost {
			if m != nil && m.HasAudio {
				a.drawStrip(c, as, x0, vx0, vx1, y+1, l.thumbs, src)
				wave(y+1+l.thumbs, l.wave, bg)
			} else {
				a.drawStrip(c, as, x0, vx0, vx1, y+1, l.thumbs+l.wave, src)
			}
		}
	case "audio":
		if h == 1 {
			wave(y, 1, head)
			label = ""
		} else {
			wave(y+1, h-1, bg)
		}
		if end := a.p.total(); c.Start+c.Len > end && len(a.p.Video) > 0 { // past the film: not heard
			for x := max(vx0, a.colOf(end)); x < vx1; x++ {
				for r := range h {
					q := s.at(x, y+r)
					q.Fg, q.Bg = mix(q.Fg, cPanel, 0.75), mix(q.Bg, cPanel, 0.6)
				}
			}
		}
	}
	if vx1-vx0 >= 5 {
		s.text(vx0+1, y, cut(label, vx1-vx0-2), ink)
	}
	if on || over {
		grip := cMuted
		if on {
			grip = cStone
		}
		for r := range h {
			if r == 0 && h > 1 {
				continue
			}
			if x0 == vx0 && x1-x0 >= 4 {
				q := s.at(x0, y+r)
				q.R, q.Fg = '▌', grip
				if h == 1 {
					q.R, q.Fg = '▏', ink
				}
			}
			if x1 == vx1 && x1-x0 >= 4 {
				q := s.at(x1-1, y+r)
				q.R, q.Fg = '▐', grip
				if h == 1 {
					q.R, q.Fg = '▕', ink
				}
			}
		}
	}
}

// drawStrip lays the clip's frames side by side, like film.
func (a *App) drawStrip(c *Clip, as *Assets, x0, vx0, vx1, y, rows int, src func(int, int) float64) {
	s := a.scr
	tile := rows * 4 * 16 / 9 / 2 // columns per picture
	w, h := (vx1-vx0)*2, rows*4
	pix := make([]byte, w*h*3)
	var cur []byte
	last := -1
	for px := range w {
		col := vx0 + px/2
		n := (col - x0) / tile
		if n != last {
			last = n
			cur = as.thumb(src(x0+n*tile+tile/2, 0))
		}
		if cur == nil {
			continue
		}
		tx := (((col-x0)%tile)*2 + px%2) * thumbW / (tile * 2)
		for py := range h {
			i, o := (py*thumbH/h*thumbW+tx)*3, (py*w+px)*3
			pix[o], pix[o+1], pix[o+2] = cur[i], cur[i+1], cur[i+2]
		}
	}
	s.drawPicture(vx0, y, w, h, pix, a.view, nil)
}

// grabClip starts whatever a press on a clip leads to: a click, a trim or a
// move.
func (a *App) grabClip(id int, kind string, x0, x1 int, e Event) {
	c, _, _ := a.p.find(id)
	if c == nil {
		return
	}
	if kind == "title" && a.sel == id && a.double(e) {
		a.editText(c)
		return
	}
	a.sel, a.selMedia = id, 0
	wide := x1-x0 >= 4
	press := a.frameAt(e.X)
	pressY, began := e.Y, time.Now()
	moved := false
	before := *c
	switch {
	case wide && e.X <= x0:
		a.drag = &Drag{move: func(e Event) {
			a.edit("trim", func() {
				c, _, _ := a.p.find(id)
				if kind == "video" { // the start stays put and the film closes up
					want := before.Len - (a.frameAt(e.X) - press)
					a.p.trimStart(id, c.Len-want)
				} else {
					a.p.trimStart(id, a.snap(a.frameAt(e.X), id)-c.Start)
				}
				a.look(id, true)
			})
		}}
	case wide && e.X >= x1-1:
		a.drag = &Drag{move: func(e Event) {
			a.edit("trim", func() {
				c, _, _ := a.p.find(id)
				a.p.trimEnd(id, a.snap(a.frameAt(e.X+1), id)-c.Start-c.Len)
				a.look(id, false)
			})
		}}
	default:
		a.drag = &Drag{
			move: func(e Event) {
				if !moved && abs(a.frameAt(e.X)-press) < int(math.Ceil(a.zoom)) && kind != "audio" {
					return
				}
				moved = true
				a.ghost = kind
				if kind == "video" {
					_, _, i := a.p.find(id)
					at := a.dropIndex(a.frameAt(e.X), id)
					a.insertAt = at
					if at == i || at == i+1 {
						a.insertAt = -1
					}
					return
				}
				a.edit("move", func() {
					c, _, _ := a.p.find(id)
					want := max(0, before.Start+a.frameAt(e.X)-press)
					if s := a.snap(want, id); s != want {
						want = s
					} else if s := a.snap(want+c.Len, id); s != want+c.Len {
						want = s - c.Len
					}
					lane := c.Lane
					if kind == "audio" {
						lane = clamp(before.Lane+int(math.Round(float64(e.Y-pressY)/float64(a.lay.laneH))), 0, lanes-1)
					}
					tr := *a.p.track(kind)
					at := freeSpot(tr, id, lane, want, c.Len)
					c.Start, c.Lane = at, lane
				})
			},
			end: func(e Event) {
				if !moved {
					if time.Since(began) < 600*time.Millisecond {
						a.seek(clamp(press, before.Start, before.Start+before.Len-1))
					}
					return
				}
				if kind == "video" && a.insertAt >= 0 {
					to := a.insertAt
					a.edit("", func() {
						_, _, i := a.p.find(id)
						a.p.moveVideo(i, to)
					})
				}
			},
		}
	}
}

// look shows the first or last frame of a clip while it is being trimmed.
func (a *App) look(id int, start bool) {
	c, t, _ := a.p.find(id)
	if t != "video" {
		return
	}
	d := *c
	a.peek, a.peekAt = &d, c.In
	if !start {
		a.peekAt = c.In + a.p.secs(c.Len-1)*c.Speed
	}
}
