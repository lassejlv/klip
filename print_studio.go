package main

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"strings"
	"time"
)

type printStudio struct {
	clip    Clip
	draft   DitherSettings
	before  bool
	row     int
	samples [][]byte
	cancel  context.CancelFunc
}

func (a *App) openDither() {
	a.wantDither = false
	c, track, _ := a.p.find(a.target())
	if c == nil || track != "video" {
		a.bad("Select a video or image clip to open Dither Studio")
		return
	}
	m := a.p.media(c.Media)
	if m == nil {
		a.bad("The clip has lost its source file")
		return
	}
	a.halt()
	a.sel, a.inspect, a.toast = c.ID, false, ""
	if a.head < c.Start || a.head >= c.Start+c.Len {
		a.seek(c.Start)
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &printStudio{clip: *c, draft: c.Dither, cancel: cancel}
	if d.draft.Preset == "" {
		d.draft = printPresets[0]
		if c.Look == "Dither" {
			d.draft = printPresets[1]
		}
	}
	a.studio, a.redraw = d, true
	a.arrange()
	t := c.In + a.p.secs(a.head-c.Start)*c.Speed
	go d.loadSamples(ctx, a, *m, t)
}

func (d *printStudio) span() FrameRange {
	return FrameRange{d.clip.Start, d.clip.Start + d.clip.Len}
}

func (d *printStudio) preview() Clip {
	c := d.clip
	if c.Look == "Dither" {
		c.Look = "None"
	}
	c.Dither = d.draft
	if d.before {
		c.Dither = DitherSettings{}
	}
	return c
}

func (a *App) printPreview() bool {
	if a.studio != nil {
		return true
	}
	if a.peek != nil {
		return a.peek.Dither.Preset != ""
	}
	i := a.p.videoAt(min(a.head, a.p.total()-1))
	return i >= 0 && a.p.Video[i].Dither.Preset != ""
}

func (d *printStudio) finish(a *App, apply bool) {
	a.halt()
	d.cancel()
	a.studio = nil
	a.arrange()
	if !apply {
		return
	}
	c, _, _ := a.p.find(d.clip.ID)
	if c == nil {
		return
	}
	d.before = false
	out := d.preview()
	if c.Dither != out.Dither || c.Look != out.Look {
		a.edit("", func() { c.Dither, c.Look = out.Dither, out.Look })
	}
	if c.Dither.Preset == "" {
		a.say("Dither removed")
	} else {
		a.say("%s applied, D to adjust, z to undo", c.Dither.Preset)
	}
}

func (d *printStudio) update(a *App) {
	d.before = false
	a.redraw = true
	if a.player != nil {
		a.restartAt = time.Now().Add(100 * time.Millisecond)
	}
}

func (d *printStudio) pick(a *App, index int) {
	d.draft = printPresets[(index+len(printPresets))%len(printPresets)]
	d.update(a)
}

func (d *printStudio) custom(a *App) {
	a.halt()
	var colors []string
	for _, col := range d.draft.colors() {
		colors = append(colors, fmt.Sprintf("#%06x", col))
	}
	a.modal = newTextModal("Custom inks", strings.Join(colors, " "), "2–8 hex colors, e.g. #101010 #ff7040 #fff5dc", func(text string) {
		if parseInks(text) == nil {
			a.bad("Use 2–8 six-digit hex colors")
			return
		}
		d.draft.Custom = strings.Join(strings.Fields(text), " ")
		d.update(a)
	})
}

func (d *printStudio) props(a *App) []Prop {
	v := &d.draft
	number := func(name string, value *int, lo, hi, by int, suffix string) Prop {
		set := func(n int) {
			*value = clamp(n, lo, hi)
			d.update(a)
		}
		return Prop{name: name, value: fmt.Sprint(*value) + suffix, frac: float64(*value-lo) / float64(hi-lo),
			step: func(delta int) { set(*value + by*delta) },
			to:   func(f float64) { set(lo + int(math.Round(f*float64(hi-lo)/float64(by)))*by) }}
	}
	palette := v.Palette
	if v.Custom != "" {
		palette = "Custom"
	}
	invert := "Off"
	if v.Invert {
		invert = "On"
	}
	return []Prop{
		{name: "Preset", value: v.Preset, frac: -1, step: func(n int) { d.pick(a, v.presetIndex()+n) }},
		{name: "Algorithm", value: v.Algorithm, frac: -1, step: func(n int) {
			v.Algorithm = next(printAlgorithms, v.Algorithm, n)
			d.update(a)
		}},
		{name: "Palette", value: palette, frac: -1, step: func(n int) {
			v.Palette, v.Custom = next(inkNames, v.Palette, n), ""
			d.update(a)
		}},
		number("Pixel size", &v.Pixel, 1, 16, 1, " px"),
		number("Strength", &v.Strength, 0, 100, 5, "%"),
		number("Brightness", &v.Brightness, -100, 100, 5, ""),
		number("Contrast", &v.Contrast, -100, 100, 5, ""),
		{name: "Invert", value: invert, frac: -1, step: func(int) {
			v.Invert = !v.Invert
			d.update(a)
		}},
	}
}

func (d *printStudio) key(a *App, k string) {
	ps := d.props(a)
	switch k {
	case "esc", "q":
		d.finish(a, false)
	case "enter":
		d.finish(a, true)
	case "x":
		d.draft = DitherSettings{}
		d.finish(a, true)
	case "up", "down":
		delta := 1
		if k == "up" {
			delta = -1
		}
		d.row = (d.row + len(ps) + delta) % len(ps)
	case "left":
		ps[d.row].step(-1)
	case "right":
		ps[d.row].step(1)
	case "1", "2", "3", "4", "5", "6":
		d.pick(a, int(k[0]-'1'))
	case "r":
		d.pick(a, d.draft.presetIndex())
	case "c":
		d.custom(a)
	case "tab":
		before := !d.before
		d.update(a)
		d.before = before
	case "space":
		a.toggle()
	case ",", ".", "shift+left", "shift+right", "home", "end":
		a.key(k)
	}
}

func (d *printStudio) draw(a *App) {
	s := a.scr
	s.text(2, 0, "Dither Studio", cText)
	if m := a.p.media(d.clip.Media); m != nil {
		s.text(18, 0, cut(m.Name, s.W-63), cMuted)
	}
	label := "Original"
	if d.before {
		label = "Dithered"
	}
	a.button(s.W-42, 0, "tab", label, func() { d.key(a, "tab") })
	a.button(s.W-27, 0, "esc", "Cancel", func() { d.finish(a, false) })
	a.primary(s.W-14, 0, "Apply  ↵", func() { d.finish(a, true) })
	a.drawPreview()
	d.inspector(a)
	d.strip(a)
	tip := "↑↓ choose   ←→ adjust   1–6 preset   space play   , . step   c custom inks   r reset   x remove"
	if s.W < 76 {
		tip = "↑↓ choose  ←→ adjust  space play  c inks  r reset  x off"
	} else if s.W < 100 {
		tip = "↑↓ choose  ←→ adjust  1–6 preset  space play  c inks  r reset  x remove"
	}
	if a.toast != "" {
		tip = a.toast
	}
	s.text(2, s.H-1, cut(tip, s.W-4), cMuted)
}

func (d *printStudio) transport(a *App, r rect, y int) {
	icon := "▶"
	if a.player != nil {
		icon = "❚❚"
	}
	a.transport(1, y, icon, a.toggle)
	frame := a.head - d.clip.Start
	x := a.scr.text(6, y, clockFine(a.p.secs(frame)), cText) + 2
	total := clockFine(a.p.secs(d.clip.Len))
	a.scr.textRight(r.w-2, y, total, cMuted)
	w := r.w - x - len(total) - 4
	if w < 2 {
		return
	}
	a.slider(x, y, w, float64(frame)/float64(max(1, d.clip.Len-1)), true)
	a.region(x, y, w, 1, func(e Event) {
		a.halt()
		move := func(e Event) { a.seek(d.clip.Start + (e.X-x)*(d.clip.Len-1)/(w-1)) }
		move(e)
		a.drag = &Drag{move: move}
	})
}

func (d *printStudio) inspector(a *App) {
	s, r := a.scr, a.lay.inspect
	a.panel(r.x, r.y, r.w, r.h, cPanel, layerPanel)
	gap := clamp((r.h-5)/8, 1, 3)
	y := r.y + 1
	for i, p := range d.props(a) {
		row := y
		focus := i == d.row
		if focus || a.hover(r.x, y, r.w, 1) {
			a.chip(r.x+1, y, r.w-2, 1, cPop)
		}
		s.text(r.x+2, y, p.name, cMuted)
		s.textRight(r.x+r.w-3, y, p.value, cText)
		if p.frac < 0 {
			x := r.x + r.w - 5 - textWidth(p.value)
			s.text(x, y, "‹", cMuted)
			s.text(r.x+r.w-2, y, "›", cMuted)
			a.region(r.x, y, r.w, 1, func(e Event) {
				d.row = i
				if e.X <= x {
					p.step(-1)
				} else {
					p.step(1)
				}
			})
		} else {
			x, w := r.x+13, r.w-22
			a.slider(x, y, w, p.frac, focus)
			a.region(r.x, row, r.w, 1, func(e Event) {
				d.row = i
				if e.X >= x && e.X < x+w {
					move := func(e Event) { p.to(float64(e.X-x) / float64(w-1)) }
					move(e)
					a.drag = &Drag{move: move}
				}
			})
		}
		y += gap
		if i == 2 {
			colors := d.draft.colors()
			for j, color := range colors {
				x := r.x + 2 + j*(r.w-3)/len(colors)
				end := r.x + 2 + (j+1)*(r.w-3)/len(colors)
				a.chip(x, y, end-x-1, 1, color)
			}
			a.region(r.x+2, y, r.w-4, 1, func(Event) { d.custom(a) })
			y += gap + 1
		}
	}
	if y < r.y+r.h-1 {
		x := a.button(r.x+1, r.y+r.h-2, "c", "Edit inks", func() { d.custom(a) })
		a.button(x, r.y+r.h-2, "r", "Reset", func() { d.key(a, "r") })
	}
}

func (d *printStudio) loadSamples(ctx context.Context, a *App, m Media, t float64) {
	args := []string{"-v", "error", "-nostdin"}
	if m.Kind != "image" {
		args = append(args, "-ss", sec(t))
	}
	var graph strings.Builder
	fmt.Fprintf(&graph, "scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,split=%d", thumbW, thumbH, thumbW, thumbH, len(printPresets))
	for i := range printPresets {
		fmt.Fprintf(&graph, "[src%d]", i)
	}
	for i, p := range printPresets {
		p.Pixel = max(1, p.Pixel/2)
		fmt.Fprintf(&graph, ";[src%d]%s[sample%d]", i, p.filters(thumbW, thumbH, i), i)
	}
	graph.WriteString(";")
	for i := range printPresets {
		fmt.Fprintf(&graph, "[sample%d]", i)
	}
	fmt.Fprintf(&graph, "vstack=inputs=%d", len(printPresets))
	args = append(args, "-i", m.file(), "-vf", graph.String(), "-frames:v", "1", "-an", "-pix_fmt", "rgb24", "-f", "rawvideo", "-")
	pix, err := exec.CommandContext(ctx, "ffmpeg", args...).Output()
	const size = thumbW * thumbH * 3
	if err != nil || len(pix) != len(printPresets)*size {
		return
	}
	select {
	case a.post <- func() {
		for i := range printPresets {
			d.samples = append(d.samples, pix[i*size:(i+1)*size])
		}
		a.redraw = true
	}:
	case <-ctx.Done():
	}
}

func (d *printStudio) strip(a *App) {
	s, r := a.scr, a.lay.bottom
	for i, preset := range printPresets {
		x := 1 + i*(r.w-1)/len(printPresets)
		w := 1 + (i+1)*(r.w-1)/len(printPresets) - x - 1
		h := r.h - 2
		bg, fg := cPanel, cMuted
		if i == d.draft.presetIndex() {
			bg, fg = cStone, cInk
		} else if a.hover(x, r.y, w, r.h) {
			bg, fg = cPop, cText
		}
		a.panel(x, r.y, w, r.h, bg, layerPanel)
		a.region(x, r.y, w, r.h, func(Event) { d.pick(a, i) })
		if i < len(d.samples) {
			pix := d.samples[i]
			if a.px() {
				s.fill(x, r.y, w, h, cClear)
				s.paint(fmt.Sprintf("preset%d", i), fmt.Sprintf("%p-%d-%d", d, w, h), x, r.y, w, h, layerPart, func() Img {
					c := newCanvas(w*s.cw, h*s.ch)
					sx, sy, sw, sh := cover(c.w, c.h)
					c.film(pix, thumbW, thumbH, 0, 0, c.w, c.h, sx, sy, sw, sh)
					c.clip(a.corner(), true, true)
					return c.img()
				})
			} else {
				pixels := resample(pix, thumbW, thumbH, w*2, h*4)
				s.drawPicture(x, r.y, w*2, h*4, pixels, "sharp", nil)
			}
		}
		label := cut(fmt.Sprintf("%d  %s", i+1, preset.Preset), w)
		s.text(x+(w-textWidth(label))/2, r.y+h, label, fg)
	}
}
