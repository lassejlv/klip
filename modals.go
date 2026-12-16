package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// sheet draws an empty dialog in the middle and returns its box.
func (a *App) sheet(w, h int, title string) rect {
	s := a.scr
	w, h = min(w, s.W-4), min(h, s.H-2)
	r := rect{(s.W - w) / 2, (s.H - h) / 2, w, h}
	a.region(0, 0, s.W, s.H, func(Event) { a.modal = nil })
	a.region(r.x, r.y, r.w, r.h, func(Event) {})
	a.panel(r.x, r.y, r.w, r.h, cCard, layerSheet)
	s.text(r.x+3, r.y+1, title, cText)
	return r
}

// ---------------------------------------------------------------- text

type TextModal struct {
	title, hint string
	val         []rune
	at          int
	done        func(string)
}

func newTextModal(title, val, hint string, done func(string)) *TextModal {
	return &TextModal{title, hint, []rune(val), len([]rune(val)), done}
}

func (m *TextModal) insert(t string) {
	r := []rune(t)
	m.val = append(m.val[:m.at:m.at], append(r, m.val[m.at:]...)...)
	m.at += len(r)
}

func (m *TextModal) key(a *App, k string) {
	switch k {
	case "enter":
		a.modal = nil
		m.done(string(m.val))
	case "alt+enter", "ctrl+j":
		m.insert("\n")
	case "esc":
		a.modal = nil
	case "left":
		m.at = max(0, m.at-1)
	case "right":
		m.at = min(len(m.val), m.at+1)
	case "home", "ctrl+a":
		m.at = 0
	case "end", "ctrl+e":
		m.at = len(m.val)
	case "backspace":
		if m.at > 0 {
			m.val = append(m.val[:m.at-1], m.val[m.at:]...)
			m.at--
		}
	case "delete":
		if m.at < len(m.val) {
			m.val = append(m.val[:m.at], m.val[m.at+1:]...)
		}
	case "ctrl+u":
		m.val, m.at = m.val[m.at:], 0
	case "space":
		m.insert(" ")
	default:
		if len([]rune(k)) == 1 {
			m.insert(k)
		}
	}
}

func (m *TextModal) paste(a *App, t string) {
	m.insert(strings.TrimSpace(strings.ReplaceAll(t, "\r", "\n")))
}

func (m *TextModal) draw(a *App) {
	lines := strings.Split(string(m.val), "\n")
	r := a.sheet(60, 8+len(lines), m.title)
	s := a.scr
	w := r.w - 6
	a.chip(r.x+3, r.y+3, w, len(lines), cPanel)
	left := m.at
	for i, l := range lines {
		t := []rune(l)
		from := 0
		if left >= 0 && left <= len(t) {
			from = max(0, left-w+3)
		}
		s.text(r.x+4, r.y+3+i, cut(string(t[min(from, len(t)):]), w-2), cText)
		if left >= 0 && left <= len(t) {
			c := s.at(r.x+4+textWidth(string(t[from:left])), r.y+3+i)
			c.Fg, c.Bg = cInk, cStone
		}
		left -= len(t) + 1
	}
	s.text(r.x+3, r.y+4+len(lines), cut(m.hint, w), cDim)
	y := r.y + r.h - 2
	x := a.primary(r.x+3, y, "Done", func() { m.key(a, "enter") })
	a.button(x+1, y, "esc", "Cancel", func() { a.modal = nil })
}

// ---------------------------------------------------------------- confirm

type ConfirmModal struct {
	title, yes string
	do         func()
}

func (m *ConfirmModal) key(a *App, k string) {
	if k == "enter" || k == "y" {
		a.modal = nil
		m.do()
	} else if k == "esc" || k == "n" {
		a.modal = nil
	}
}
func (m *ConfirmModal) paste(*App, string) {}
func (m *ConfirmModal) draw(a *App) {
	r := a.sheet(52, 6, m.title)
	x := a.primary(r.x+3, r.y+4, m.yes, func() { m.key(a, "enter") })
	a.button(x+1, r.y+4, "esc", "Keep going", func() { a.modal = nil })
}

// ---------------------------------------------------------------- files

type entry struct {
	name string
	dir  bool
}

type Browser struct {
	dir    string
	list   []entry
	filter string
	at     int
	top    int
	marked map[string]bool
}

var lastDir string

func newBrowser(dir string) *Browser {
	if lastDir != "" {
		dir = lastDir
	}
	b := &Browser{marked: map[string]bool{}}
	b.enter(dir)
	return b
}

func (b *Browser) enter(dir string) {
	b.dir, b.filter, b.at, b.top = dir, "", 0, 0
	lastDir = dir
	b.list = []entry{{"..", true}}
	all, _ := os.ReadDir(dir)
	var dirs, files []entry
	for _, e := range all {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		st, err := os.Stat(filepath.Join(dir, e.Name())) // follows links
		if err != nil {
			continue
		}
		if st.IsDir() {
			dirs = append(dirs, entry{e.Name(), true})
		} else if mediaExt[strings.ToLower(filepath.Ext(e.Name()))] {
			files = append(files, entry{e.Name(), false})
		}
	}
	for _, l := range [][]entry{dirs, files} {
		sort.Slice(l, func(i, j int) bool { return strings.ToLower(l[i].name) < strings.ToLower(l[j].name) })
		b.list = append(b.list, l...)
	}
	if len(b.list) > 1 {
		b.at = 1
	}
}

func (b *Browser) visible() []entry {
	if b.filter == "" {
		return b.list
	}
	var out []entry
	for _, e := range b.list {
		if strings.Contains(strings.ToLower(e.name), strings.ToLower(b.filter)) {
			out = append(out, e)
		}
	}
	return out
}

func (b *Browser) pick(a *App) {
	if len(b.marked) > 0 {
		var ps []string
		for p := range b.marked {
			ps = append(ps, p)
		}
		sort.Strings(ps)
		a.modal = nil
		a.addFiles(ps)
		return
	}
	v := b.visible()
	if b.at >= len(v) {
		return
	}
	p := filepath.Join(b.dir, v[b.at].name)
	if v[b.at].dir {
		b.enter(p)
		return
	}
	a.modal = nil
	a.addFiles([]string{p})
}

func (b *Browser) mark() {
	v := b.visible()
	if b.at >= len(v) || v[b.at].dir {
		return
	}
	p := filepath.Join(b.dir, v[b.at].name)
	if b.marked[p] {
		delete(b.marked, p)
	} else {
		b.marked[p] = true
	}
}

func (b *Browser) key(a *App, k string) {
	n := len(b.visible())
	switch k {
	case "up":
		b.at = max(0, b.at-1)
	case "down":
		b.at = min(n-1, b.at+1)
	case "pageup":
		b.at = max(0, b.at-10)
	case "pagedown":
		b.at = min(n-1, b.at+10)
	case "left":
		b.enter(filepath.Dir(b.dir))
	case "right", "enter":
		if k == "right" && b.at < n && !b.visible()[b.at].dir {
			return
		}
		b.pick(a)
	case "space":
		b.mark()
		b.at = min(n-1, b.at+1)
	case "esc":
		if b.filter != "" {
			b.filter, b.at = "", 0
			return
		}
		a.modal = nil
		a.wantDither = false
	case "backspace":
		if b.filter == "" {
			b.enter(filepath.Dir(b.dir))
			return
		}
		r := []rune(b.filter)
		b.filter, b.at = string(r[:len(r)-1]), 0
	default:
		if len([]rune(k)) == 1 {
			b.filter, b.at = b.filter+k, 0
		}
	}
}

func (b *Browser) paste(a *App, t string) { b.filter, b.at = strings.TrimSpace(t), 0 }

func (b *Browser) draw(a *App) {
	s := a.scr
	r := a.sheet(72, min(26, s.H-4), "Add files")
	if b.filter != "" {
		s.textRight(r.x+r.w-3, r.y+1, b.filter+"▏", cText)
	} else {
		s.textRight(r.x+r.w-3, r.y+1, "type to search", cDim)
	}
	s.text(r.x+3, r.y+2, cut(short(b.dir), r.w-6), cDim)
	rows := r.h - 7
	v := b.visible()
	b.at = clamp(b.at, 0, max(0, len(v)-1))
	b.top = clamp(b.top, b.at-rows+1, b.at)
	b.top = clamp(b.top, 0, max(0, len(v)-rows))
	if len(v) == 0 {
		s.text(r.x+3, r.y+4, "Nothing by that name here", cMuted)
	}
	for i := 0; i < rows && b.top+i < len(v); i++ {
		e, n, y := v[b.top+i], b.top+i, r.y+4+i
		if n == b.at {
			a.chip(r.x+1, y, r.w-2, 1, cPop)
		}
		fg, name := cText, e.name
		if e.dir {
			fg, name = cMuted, name+"/"
		}
		if b.marked[filepath.Join(b.dir, e.name)] {
			s.text(r.x+1, y, "●", cStone)
		}
		s.text(r.x+3, y, cut(name, r.w-6), fg)
		a.region(r.x+1, y, r.w-2, 1, func(ev Event) {
			again := b.at == n && a.double(ev)
			b.at = n
			if e.dir || again {
				b.pick(a)
			} else {
				b.mark()
			}
		})
	}
	a.regions = append(a.regions, Region{r.x, r.y, r.w, r.h, nil, func(e Event) {
		if e.Act == "wheelup" {
			b.at = max(0, b.at-2)
		} else {
			b.at = min(len(v)-1, b.at+2)
		}
	}})
	label := "Add"
	if n := len(b.marked); n > 0 {
		label = "Add " + plural(n, "file")
	}
	x := a.primary(r.x+3, r.y+r.h-2, label, func() { b.pick(a) })
	x = a.button(x+1, r.y+r.h-2, "space", "Choose several", func() { b.key(a, "space") })
	a.button(x, r.y+r.h-2, "esc", "Cancel", func() { a.modal = nil })
}

// ---------------------------------------------------------------- export

type ExportModal struct {
	row     int
	name    []rune
	format  int
	size    int
	quality int
	done    string
	err     string
}

var lastExport ExportModal

func (a *App) openExport() {
	if a.job == nil && a.p.total() == 0 {
		a.say("There is nothing to export yet")
		return
	}
	if m, ok := a.modal.(*ExportModal); ok && m != nil {
		return
	}
	a.halt()
	m := &ExportModal{format: lastExport.format, size: lastExport.size, quality: lastExport.quality}
	name := a.name()
	if a.path == "" {
		name = "film"
	}
	if a.p.Selection.To > 0 {
		name = "highlight"
		for _, h := range a.p.Highlights {
			if h.FrameRange == a.p.Selection {
				name = h.Name
				break
			}
		}
	}
	m.name = []rune(name)
	a.modal = m
}

func (m *ExportModal) change(d int) {
	turn := func(v *int, n int) { *v = (*v + d + n) % n }
	switch m.row {
	case 1:
		turn(&m.format, len(formats))
		if formats[m.format].Ext == "gif" && m.size < 4 && m.size != 0 {
			m.size = 4
		}
	case 2:
		turn(&m.size, len(sizes))
	case 3:
		turn(&m.quality, len(qualities))
	}
}

func (m *ExportModal) key(a *App, k string) {
	if a.job != nil {
		switch k {
		case "esc":
			a.modal = nil
		case "x":
			a.job.cancel()
		}
		return
	}
	if m.done != "" {
		switch k {
		case "enter", "o":
			exec.Command("open", m.done).Start()
		case "r":
			exec.Command("open", "-R", m.done).Start()
		case "esc", "q", "space":
			a.modal = nil
		}
		return
	}
	switch k {
	case "esc":
		a.modal = nil
	case "enter":
		m.start(a)
	case "up", "shift+tab":
		m.row = (m.row + 3) % 4
	case "down", "tab":
		m.row = (m.row + 1) % 4
	case "left":
		m.change(-1)
	case "right":
		m.change(1)
	case "backspace":
		if m.row == 0 && len(m.name) > 0 {
			m.name = m.name[:len(m.name)-1]
		}
	case "ctrl+u":
		m.name = nil
	case "space":
		if m.row == 0 {
			m.name = append(m.name, ' ')
		} else {
			m.change(1)
		}
	default:
		if len([]rune(k)) == 1 {
			m.row = 0
			m.name = append(m.name, []rune(k)...)
		}
	}
}

func (m *ExportModal) paste(a *App, t string) {
	m.name = append(m.name, []rune(strings.Join(strings.Fields(t), " "))...)
}

func (m *ExportModal) start(a *App) {
	name := strings.TrimSpace(strings.ReplaceAll(string(m.name), "/", "-"))
	f := formats[m.format]
	name = strings.TrimSuffix(name, "."+f.Ext)
	if name == "" {
		name = "film"
	}
	lastExport = *m
	m.err = ""
	ctx, cancel := context.WithCancel(context.Background())
	j := &ExportJob{p: a.p.clone(), span: a.p.Selection, format: f, short: sizes[m.size].Short, quality: m.quality, path: freeName(a.dir, name, f.Ext)}
	run := &running{path: j.path, cancel: cancel, began: time.Now()}
	a.job = run
	go func() {
		err := j.run(ctx, func(v float64) {
			select {
			case a.post <- func() { run.at, a.redraw = v, true }:
			default:
			}
		})
		a.post <- func() {
			a.job, a.redraw = nil, true
			open, _ := a.modal.(*ExportModal)
			switch {
			case ctx.Err() != nil:
				a.say("Export stopped")
			case err != nil:
				a.bad("Export failed: %v", err)
				if open != nil {
					open.err = err.Error()
				}
			default:
				a.say("Saved %s", short(j.path))
				if open != nil {
					open.done = j.path
				}
			}
			cancel()
		}
	}()
}

func (m *ExportModal) draw(a *App) {
	s := a.scr
	if a.job != nil {
		r := a.sheet(60, 10, "Exporting "+cut(filepath.Base(a.job.path), 40))
		w := r.w - 6
		n := int(a.job.at * float64(w*2))
		if a.px() {
			a.paintProgress(r.x+3, r.y+3, w, 2, a.job.at)
		} else {
			drawProgress(s, r.x+3, r.y+3, w, n)
		}
		left := ""
		if a.job.at > 0.03 {
			t := time.Since(a.job.began).Seconds()
			left = "about " + clock(t/a.job.at-t+0.5) + " left"
		}
		s.text(r.x+3, r.y+6, fmt.Sprintf("%d%%", int(a.job.at*100)), cText)
		s.textRight(r.x+r.w-3, r.y+6, left, cDim)
		x := a.button(r.x+2, r.y+8, "esc", "Keep editing meanwhile", func() { a.modal = nil })
		a.button(x, r.y+8, "x", "Stop", func() { a.job.cancel() })
		return
	}
	if m.done != "" {
		r := a.sheet(60, 7, "Saved "+cut(filepath.Base(m.done), 44))
		info := ""
		if st, err := os.Stat(m.done); err == nil {
			info = sizeName(st.Size()) + ", "
		}
		s.text(r.x+3, r.y+2, cut(info+"in "+short(filepath.Dir(m.done)), r.w-6), cDim)
		x := a.primary(r.x+3, r.y+5, "Play it", func() { m.key(a, "enter") })
		x = a.button(x+1, r.y+5, "r", "Show in Finder", func() { m.key(a, "r") })
		a.button(x, r.y+5, "esc", "Close", func() { a.modal = nil })
		return
	}
	h := 14
	if m.err != "" {
		h += 2
	}
	title := "Export"
	if a.p.Selection.To > 0 {
		title = "Export selection"
	}
	r := a.sheet(60, h, title)
	f := formats[m.format]
	w, hh := a.p.size(sizes[m.size].Short)
	size := fmt.Sprintf("%s, %d × %d", sizes[m.size].Name, w, hh)
	if f.Sound {
		size = "No picture"
	}
	q := qualities[m.quality]
	if f.Ext == "gif" || f.Ext == "wav" {
		q = "Fixed"
	}
	rows := [][2]string{{"Name", string(m.name) + "." + f.Ext}, {"Format", f.Name}, {"Size", size}, {"Quality", q}}
	for i, v := range rows {
		y := r.y + 3 + i
		if i == m.row || a.hover(r.x, y, r.w, 1) {
			a.chip(r.x+1, y, r.w-2, 1, cPop)
		}
		s.text(r.x+3, y, v[0], cMuted)
		t := cut(v[1], r.w-20)
		x := s.text(r.x+16, y, t, cText)
		if i == 0 {
			if m.row == 0 {
				c := s.at(x-len(f.Ext)-1, y)
				c.Fg, c.Bg = cInk, cStone
			}
		} else if i == m.row {
			s.text(r.x+r.w-6, y, "‹ ›", cDim)
		}
		a.region(r.x, y, r.w, 1, func(e Event) {
			m.row = i
			d := 1
			if e.X == r.x+r.w-6 {
				d = -1
			}
			m.change(d)
		})
	}
	s.text(r.x+3, r.y+8, cut("Saved in "+short(a.dir), r.w-6), cDim)
	span := a.p.selection()
	s.text(r.x+3, r.y+9, fmt.Sprintf("%s long, %s fps", clockFine(a.p.secs(span.To-span.From)), rateName(a.p)), cDim)
	if m.err != "" {
		s.text(r.x+3, r.y+11, cut(m.err, r.w-6), cRed)
	}
	x := a.primary(r.x+3, r.y+r.h-2, "Export", func() { m.start(a) })
	x = a.button(x+1, r.y+r.h-2, "↑↓←→", "Choose", func() {})
	a.button(x, r.y+r.h-2, "esc", "Cancel", func() { a.modal = nil })
}

func sizeName(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	}
	return fmt.Sprintf("%d KB", max(1, n/1000))
}

// drawProgress is a bar with a dithered front.
func drawProgress(s *Screen, x, y, w, n int) {
	for row := range 2 {
		for i := range w {
			bits := rune(0x2800)
			for dy := range 4 {
				for dx := range 2 {
					if (n-(i*2+dx))*16 > bayer[(row*4+dy)&7][(i*2+dx)&7] {
						bits |= dotBit[dy][dx]
					}
				}
			}
			s.set(x+i, y+row, bits, cStone, cPanel)
		}
	}
}

// ---------------------------------------------------------------- help

type HelpModal struct{}

func (m *HelpModal) key(a *App, k string) { a.modal = nil }
func (m *HelpModal) paste(*App, string)   {}

var help = [][][2]string{{
	{"", "Play"},
	{"space", "play or pause"}, {"← →", "one frame"}, {"shift ← →", "one second"}, {"↑ ↓", "previous or next cut"},
	{"home end", "start or end"}, {"p", "preview style"}, {"", ""},
	{"", "See more"},
	{"+ −", "zoom the timeline"}, {"f", "fit the whole film"}, {"tab", "next clip"}, {"i", "clip settings"},
	{"", ""}, {"", "Selection"},
	{"I O", "set start / end at playhead"}, {"1 2 / 3 4", "nudge start / end one frame"},
	{"space", "loop selection"}, {"esc", "clear selection"},
	{"b B", "name / browse highlights"},
}, {
	{"", "Edit"},
	{"s", "split at the playhead"}, {"[ ]", "trim start or end to here"}, {"x", "delete"}, {"d", "duplicate"},
	{"c v", "copy, paste"}, {"< >", "move the clip"}, {"m", "mute"}, {"t", "add a title"}, {"D", "Dither Studio"}, {"z Z", "undo, redo"}, {"", ""},
	{"", "Files"},
	{"o", "add files, or drop them here"}, {"ctrl+s", "name the project"}, {"n", "new project"}, {"e", "export"},
}}

func (m *HelpModal) draw(a *App) {
	rows := max(len(help[0]), len(help[1]))
	r := a.sheet(84, rows+4, "")
	for c, col := range help {
		x := r.x + 3 + c*40
		for i, l := range col {
			if l[0] == "" {
				a.scr.text(x, r.y+1+i, l[1], cText)
				continue
			}
			a.scr.text(x, r.y+1+i, l[0], cText)
			a.scr.text(x+11, r.y+1+i, l[1], cMuted)
		}
	}
	a.button(r.x+2, r.y+r.h-2, "esc", "Close", func() { a.modal = nil })
}
