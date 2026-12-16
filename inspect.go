package main

import (
	"fmt"
	"math"
	"strings"
)

// Prop is one setting in the inspector: a slider when frac is set, otherwise
// a choice.
type Prop struct {
	name  string
	value string
	frac  float64            // 0..1 on the slider, -1 for a choice
	step  func(d int)        // one notch
	to    func(frac float64) // drag on the slider
	open  func()             // a click, instead of stepping
}

var speeds = []float64{0.25, 0.5, 0.75, 1, 1.25, 1.5, 2, 3, 4}

func speedName(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), ".") + "×"
}

func (a *App) number(tag, name, value string, v *int, lo, hi, by int) Prop {
	set := func(n int) { a.edit(tag, func() { *v = clamp(n, lo, hi) }) }
	return Prop{name: name, value: value, frac: float64(*v-lo) / float64(hi-lo),
		step: func(d int) { set((*v/by + d) * by) },
		to:   func(f float64) { set(int(math.Round((float64(lo)+f*float64(hi-lo))/float64(by))) * by) }}
}

func (a *App) choice(name string, list []string, v *string) Prop {
	return Prop{name: name, value: *v, frac: -1, step: func(d int) { a.edit("", func() { *v = next(list, *v, d) }) }}
}

func (a *App) onOff(name string, v *bool, off, on string) Prop {
	val := off
	if *v {
		val = on
	}
	return Prop{name: name, value: val, frac: -1, step: func(int) { a.edit("", func() { *v = !*v }) }}
}

func signed(v int) string {
	if v > 0 {
		return fmt.Sprintf("+%d", v)
	}
	return fmt.Sprint(v)
}

func (a *App) props() (string, string, []Prop) {
	c, kind := a.selected()
	if c == nil {
		shape := a.p.Shape
		if shape == "Auto" {
			fw, fh := a.p.size(0)
			shape = fmt.Sprintf("Source, %s", ratioName(fw, fh))
		}
		rates := []string{"24", "25", "30", "50", "60"}
		return "Film", "", []Prop{
			{name: "Shape", value: shape, frac: -1, step: func(d int) {
				a.edit("", func() { a.p.Shape = next([]string{"Auto", "16:9", "9:16", "1:1", "4:5"}, a.p.Shape, d) })
			}},
			{name: "Frame rate", value: rateName(a.p) + " fps", frac: -1, step: func(d int) {
				a.setRate(next(rates, rateName(a.p), d))
			}},
			{name: "Preview", value: strings.ToUpper(a.view[:1]) + a.view[1:], frac: -1, step: func(d int) {
				a.setView(d)
			}},
		}
	}
	fade := func(name string, v *int) Prop {
		top := min(c.Len, a.p.frames(3))
		tenth := max(1, a.p.frames(0.1))
		p := a.number("fade"+name, name, fmt.Sprintf("%.1f s", a.p.secs(*v)), v, 0, max(top, 1), tenth)
		return p
	}
	volume := a.number("volume", "Volume", fmt.Sprintf("%d%%", c.Volume), &c.Volume, 0, 300, 10)
	at := 0
	for i, v := range speeds {
		if v <= c.Speed+0.001 {
			at = i
		}
	}
	id := c.ID
	setSpeed := func(i int) {
		if v := speeds[clamp(i, 0, len(speeds)-1)]; v != c.Speed {
			a.edit("speed", func() { a.p.setSpeed(id, v) })
		}
	}
	speed := Prop{name: "Speed", value: speedName(c.Speed), frac: float64(at) / float64(len(speeds)-1),
		step: func(d int) { setSpeed(at + d) },
		to:   func(f float64) { setSpeed(int(math.Round(f * float64(len(speeds)-1)))) }}
	length := clockFine(a.p.secs(c.Len))
	if kind == "title" {
		return "Title", length, []Prop{
			{name: "Text", value: strings.ReplaceAll(c.Text, "\n", " "), frac: -1, open: func() { a.editText(c) }},
			a.number("size", "Size", fmt.Sprintf("%d%%", c.Size), &c.Size, 4, 40, 1),
			a.choice("Place", places, &c.Pos),
			a.choice("Color", inks, &c.Ink),
			a.onOff("Backing", &c.Backed, "Off", "Dark"),
			fade("Fade in", &c.FadeIn), fade("Fade out", &c.FadeOut),
		}
	}
	m := a.p.media(c.Media)
	name := "Clip"
	if m != nil {
		name = m.Name
	}
	if kind == "audio" {
		return name, length, []Prop{volume, speed, fade("Fade in", &c.FadeIn), fade("Fade out", &c.FadeOut)}
	}
	var ps []Prop
	if m != nil && m.Kind != "image" {
		ps = append(ps, speed)
	}
	if m != nil && m.HasAudio {
		ps = append(ps, volume)
	}
	printName := c.Dither.Preset
	clipLooks := looks
	if printName == "" {
		printName = "Off"
		clipLooks = quickLooks
		if c.Look == "Dither" {
			printName = "Mono"
		}
	}
	return name, length, append(ps,
		fade("Fade in", &c.FadeIn), fade("Fade out", &c.FadeOut),
		Prop{name: "Dither  D", value: printName, frac: -1, open: a.openDither},
		a.choice("Look", clipLooks, &c.Look),
		a.number("bright", "Brightness", signed(c.Bright), &c.Bright, -100, 100, 5),
		a.number("contrast", "Contrast", signed(c.Contrast), &c.Contrast, -100, 100, 5),
		a.number("color", "Color", signed(c.Color), &c.Color, -100, 100, 5),
		a.onOff("Frame", &c.Fill, "Fit", "Fill"),
		Prop{name: "Rotate", value: fmt.Sprintf("%d°", c.Rotate), frac: -1, step: func(d int) {
			a.edit("", func() { c.Rotate = (c.Rotate + d*90 + 360) % 360 })
		}},
		a.onOff("Mirror", &c.Flip, "Off", "On"),
	)
}

func ratioName(w, h int) string {
	for _, r := range [][2]int{{16, 9}, {9, 16}, {1, 1}, {4, 3}, {3, 4}, {4, 5}, {21, 9}, {3, 2}, {2, 3}} {
		if d := float64(w)/float64(h) - float64(r[0])/float64(r[1]); math.Abs(d) < 0.02 {
			return fmt.Sprintf("%d:%d", r[0], r[1])
		}
	}
	return fmt.Sprintf("%d × %d", w, h)
}

// setRate changes the frame rate and keeps every clip where it is in time.
func (a *App) setRate(name string) {
	var n int
	fmt.Sscan(name, &n)
	a.edit("", func() {
		old := a.p.fps()
		head := a.p.secs(a.head)
		a.p.FPSNum, a.p.FPSDen = n, 1
		k := a.p.fps() / old
		rescale := func(r *FrameRange) {
			r.From = int(math.Round(float64(r.From) * k))
			r.To = int(math.Round(float64(r.To) * k))
		}
		rescale(&a.p.Selection)
		for i := range a.p.Highlights {
			rescale(&a.p.Highlights[i].FrameRange)
		}
		for _, t := range [][]Clip{a.p.Video, a.p.Audio, a.p.Titles} {
			for i := range t {
				end := int(math.Round(float64(t[i].Start+t[i].Len) * k))
				t[i].Start = int(math.Round(float64(t[i].Start) * k))
				t[i].Len = max(minLen, end-t[i].Start)
				t[i].FadeIn = int(math.Round(float64(t[i].FadeIn) * k))
				t[i].FadeOut = int(math.Round(float64(t[i].FadeOut) * k))
			}
		}
		a.head = a.p.frames(head)
	})
}

func (a *App) inspectKey(k string) bool {
	_, _, ps := a.props()
	a.inspectAt = clamp(a.inspectAt, 0, len(ps)-1)
	p := ps[a.inspectAt]
	switch k {
	case "up":
		a.inspectAt = (a.inspectAt + len(ps) - 1) % len(ps)
	case "down":
		a.inspectAt = (a.inspectAt + 1) % len(ps)
	case "left", "right":
		d := 1
		if k == "left" {
			d = -1
		}
		if p.step != nil {
			p.step(d)
		}
	case "enter":
		if p.open != nil {
			p.open()
		} else if p.frac < 0 {
			p.step(1)
		}
	case "esc", "i":
		a.inspect = false
	default:
		return false
	}
	return true
}

func (a *App) drawInspector() {
	r := a.lay.inspect
	if r.w == 0 {
		return
	}
	s := a.scr
	a.panel(r.x, r.y, r.w, r.h, cPanel, layerPanel)
	title, right, ps := a.props()
	s.textRight(r.x+r.w-2, r.y+1, right, cDim)
	s.text(r.x+2, r.y+1, cut(title, r.w-5-textWidth(right)), cText)
	y := r.y + 3
	gap := 1
	if y+len(ps)*2 < r.y+r.h {
		gap = 2
	}
	for i, p := range ps {
		if y >= r.y+r.h {
			break
		}
		focus := a.inspect && a.inspectAt == i
		over := a.hover(r.x, y, r.w, 1)
		if focus || over {
			bg := cCard
			if focus {
				bg = cPop
			}
			a.chip(r.x+1, y, r.w-2, 1, bg)
		}
		s.text(r.x+2, y, p.name, cMuted)
		row := y
		switch {
		case p.open != nil:
			s.textRight(r.x+r.w-2, y, cut(p.value, r.w-15), cText)
			a.region(r.x, y, r.w, 1, func(Event) { p.open() })
		case p.frac < 0:
			v := cut(p.value, r.w-16)
			x := r.x + r.w - 2 - textWidth(v)
			s.text(x, y, v, cText)
			if focus || over {
				s.text(x-1, y, "‹", cDim)
				s.text(r.x+r.w-2, y, "›", cDim)
			}
			a.region(r.x, y, r.w, 1, func(e Event) {
				d := 1
				if e.X >= x-2 && e.X < x {
					d = -1
				}
				p.step(d)
			})
		default:
			const w = 9
			x := r.x + 14
			a.slider(x, y, w, p.frac, focus || over)
			s.textRight(r.x+r.w-2, y, p.value, cText)
			name := p.name
			move := func(e Event) { // look it up again: the setting is redrawn on every change
				_, _, ps := a.props()
				for _, q := range ps {
					if q.name == name && q.to != nil {
						q.to(math.Min(1, math.Max(0, float64(e.X-x)/float64(w-1))))
					}
				}
			}
			a.regions = append(a.regions, Region{r.x, row, r.w, 1, func(e Event) {
				if e.X < x-1 || e.X > x+w {
					return
				}
				a.drag = &Drag{move: move}
				move(e)
			}, func(e Event) {
				switch e.Act {
				case "wheelup":
					p.step(1)
				case "wheeldown":
					p.step(-1)
				}
			}})
		}
		y += gap
	}
}
