package main

import (
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type App struct {
	scr  *Screen
	p    *Project
	path string // the project file, empty until it is named
	dir  string // where exports go

	assets map[string]*Assets
	lost   map[string]bool
	post   chan func() // work handed to the main loop
	redraw bool
	quit   bool

	undo, redo []*Project
	tag        string // consecutive edits with the same tag undo as one
	tagAt      time.Time
	unsaved    bool
	editedAt   time.Time

	head      int
	sel       int // clip
	selMedia  int
	copied    *Clip
	copiedOn  string
	copiedOf  Media   // its file, in case it leaves the library meanwhile
	zoom      float64 // frames per column
	scroll    float64 // frame at the left edge
	fitted    bool    // zoom follows the film until you zoom yourself
	mediaTop  int
	view      string
	inspect   bool // keyboard focus is in the inspector
	inspectAt int

	studio     *printStudio
	wantDither bool

	player    *Player
	live      []byte // newest picture while playing
	restartAt time.Time
	grab      *Grabber
	peek      *Clip // shown instead of the playhead while trimming
	peekAt    float64
	shown     []byte // last still picture, kept while the next one loads
	shownKey  string
	shownID   string
	shownAt   float64
	masks     map[string]*Mask
	layers    map[string]*image.NRGBA // titles in full, for the pixel preview
	liveKey   string
	plays     int
	asking    time.Time // waiting for the terminal to say what it can show
	inModal   bool

	mx, my   int
	regions  []Region
	drag     *Drag
	clickAt  time.Time
	clickX   int
	clickY   int
	insertAt int // where a dragged clip will land, -1 = nowhere
	ghost    string
	modal    Modal

	toast      string
	toastBad   bool
	toastUntil time.Time
	job        *running

	lay layout
}

type Region struct {
	x, y, w, h int
	press      func(Event)
	wheel      func(Event)
}

type Drag struct {
	move func(Event)
	end  func(Event)
}

type Modal interface {
	draw(*App)
	key(*App, string)
	paste(*App, string)
}

type running struct {
	at     float64
	path   string
	cancel func()
	began  time.Time
}

func newApp(w, h int) *App {
	a := &App{
		scr: newScreen(w, h), p: newProject(), assets: map[string]*Assets{}, lost: map[string]bool{},
		post: make(chan func(), 256), zoom: 2, fitted: true, view: "dither", insertAt: -1,
		masks: map[string]*Mask{}, layers: map[string]*image.NRGBA{}, redraw: true, mx: -1, my: -1,
	}
	a.dir, _ = os.Getwd()
	a.grab = newGrabber(func() { a.wake() })
	return a
}

// wake asks for a redraw from another goroutine.
func (a *App) wake() {
	select {
	case a.post <- func() { a.redraw = true }:
	default:
	}
}

func (a *App) say(format string, v ...any) { a.note(false, format, v...) }
func (a *App) bad(format string, v ...any) { a.note(true, format, v...) }

func (a *App) note(bad bool, format string, v ...any) {
	a.toast, a.toastBad, a.redraw = fmt.Sprintf(format, v...), bad, true
	a.toastUntil = time.Now().Add(5 * time.Second)
}

func (a *App) asset(m *Media) *Assets {
	if m == nil {
		return &Assets{}
	}
	if as, ok := a.assets[m.Path]; ok {
		return as
	}
	if _, err := os.Stat(m.Path); err != nil {
		a.lost[m.Path] = true
		a.assets[m.Path] = &Assets{}
		return a.assets[m.Path]
	}
	as := loadAssets(*m, a.wake)
	a.assets[m.Path] = as
	return as
}

// ---------------------------------------------------------------- editing

// edit changes the project as one undo step. Edits with the same tag, close
// together, count as one.
func (a *App) edit(tag string, change func()) {
	if tag == "" || tag != a.tag || time.Since(a.tagAt) > 900*time.Millisecond && a.drag == nil {
		a.undo = append(a.undo, a.p.clone())
		if len(a.undo) > 200 {
			a.undo = a.undo[1:]
		}
		a.redo = nil
	}
	a.tag, a.tagAt = tag, time.Now()
	change()
	a.changed()
}

func (a *App) changed() {
	a.p.tidy()
	a.head = clamp(a.head, 0, a.p.total())
	if c, _, _ := a.p.find(a.sel); c == nil {
		a.sel = 0
	}
	a.unsaved, a.editedAt, a.redraw = true, time.Now(), true
	if a.fitted && a.drag == nil { // never rescale under the mouse
		a.fit()
	}
	if a.player != nil {
		a.restartAt = time.Now().Add(180 * time.Millisecond)
	}
}

func (a *App) step(from, to *[]*Project, word string) {
	if len(*from) == 0 {
		a.say("Nothing to %s", word)
		return
	}
	*to = append(*to, a.p.clone())
	a.p = (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	a.tag = ""
	a.changed()
}

func (a *App) selected() (*Clip, string) {
	c, t, _ := a.p.find(a.sel)
	return c, t
}

// addFiles puts files in the library and on the timeline. Pictures and video
// go at the end of the film, sound at the playhead.
func (a *App) addFiles(paths []string) {
	if len(paths) == 0 {
		return
	}
	a.say("Reading %s", plural(len(paths), "file"))
	go func() {
		var got []Media
		var problem error
		for _, p := range paths {
			if strings.EqualFold(filepath.Ext(p), ".klip") {
				a.post <- func() { a.open(p) }
				return
			}
			m, err := probe(p)
			if err != nil {
				problem = err
				continue
			}
			got = append(got, m)
		}
		a.post <- func() { a.added(got, problem) }
	}()
}

func (a *App) added(got []Media, problem error) {
	if len(got) > 0 {
		a.edit("", func() {
			for _, m := range got {
				m.ID = 0
				for _, o := range a.p.Media {
					if o.Path == m.Path {
						m.ID = o.ID
					}
				}
				if m.ID == 0 {
					m.ID = a.p.id()
					a.p.Media = append(a.p.Media, m)
				}
				a.place(a.p.media(m.ID), -1, a.head, 0)
			}
		})
		if len(got) == 1 {
			a.say("Added %s", got[0].Name)
		} else {
			a.say("Added %s", plural(len(got), "file"))
		}
	}
	if problem != nil {
		a.bad("%s", problem)
	}
	if a.wantDither && len(got) > 0 {
		a.openDither()
	}
}

// place puts a library item on the timeline: video before clip number at
// (-1 = at the end), sound at a frame.
func (a *App) place(m *Media, at, frame, lane int) {
	first := len(a.p.Video) == 0
	a.p.adopt(m)
	c := a.p.newClip(m)
	if m.Kind == "audio" {
		if frame >= a.p.total() {
			frame = 0
		}
		if lane > 0 {
			c.Lane, c.Start = lane, freeSpot(a.p.Audio, 0, lane, frame, c.Len)
			a.p.Audio = append(a.p.Audio, c)
			a.p.tidy()
		} else {
			a.p.addAudio(c, frame)
		}
	} else {
		if at < 0 {
			at = len(a.p.Video)
		}
		a.p.insertVideo(c, at)
		if first {
			a.head = 0
		}
	}
	a.sel = c.ID
}

// target is the clip an action is about: the selected one, or else the video
// under the playhead.
func (a *App) target() int {
	if c, _ := a.selected(); c != nil {
		return c.ID
	}
	if i := a.p.videoAt(min(a.head, a.p.total()-1)); i >= 0 {
		return a.p.Video[i].ID
	}
	return 0
}

func (a *App) split() {
	inside := func(c *Clip) bool { return c != nil && a.head >= c.Start+minLen && a.head <= c.Start+c.Len-minLen }
	c, _ := a.selected()
	if !inside(c) {
		c = nil
		if i := a.p.videoAt(a.head); i >= 0 && inside(&a.p.Video[i]) {
			c = &a.p.Video[i]
		}
	}
	if c == nil {
		a.say("Move the playhead inside a clip to split it")
		return
	}
	id := c.ID
	a.edit("", func() { a.sel = a.p.split(id, a.head) })
	a.say("Split")
}

func (a *App) remove() {
	if c, _ := a.selected(); c == nil {
		if a.selMedia > 0 {
			a.removeMedia()
			return
		}
		a.say("Click a clip first, then delete it")
		return
	}
	_, name, i := a.p.find(a.sel)
	a.edit("", func() {
		a.p.remove(a.sel)
		if name == "video" && len(a.p.Video) > 0 { // keep going with the next clip
			a.sel = a.p.Video[min(i, len(a.p.Video)-1)].ID
		}
	})
	a.say("Deleted, z brings it back")
}

func (a *App) removeMedia() {
	used := 0
	for _, t := range [][]Clip{a.p.Video, a.p.Audio} {
		for _, c := range t {
			if c.Media == a.selMedia {
				used++
			}
		}
	}
	if used > 0 {
		a.say("This file is used in %s, delete those first", plural(used, "clip"))
		return
	}
	a.edit("", func() {
		for i, m := range a.p.Media {
			if m.ID == a.selMedia {
				a.p.Media = append(a.p.Media[:i:i], a.p.Media[i+1:]...)
				break
			}
		}
		a.selMedia = 0
	})
}

func (a *App) paste() {
	if a.copied == nil {
		a.say("Nothing copied yet, c copies a clip")
		return
	}
	a.edit("", func() {
		c := *a.copied
		if m := a.copiedOf; m.ID != 0 { // the library may have changed, or be another project's
			c.Media = 0
			for _, o := range a.p.Media {
				if o.Path == m.Path {
					c.Media = o.ID
				}
			}
			if c.Media == 0 {
				m.ID = a.p.id()
				a.p.Media = append(a.p.Media, m)
				c.Media = m.ID
			}
		}
		c.ID = a.p.id()
		switch a.copiedOn {
		case "video":
			at := len(a.p.Video)
			if i := a.p.videoAt(a.head); i >= 0 {
				at = i + 1
				if a.head == a.p.Video[i].Start {
					at = i
				}
			}
			a.p.insertVideo(c, at)
		case "audio":
			c = a.p.addAudio(c, a.head)
		default:
			c.Start = freeSpot(a.p.Titles, 0, 0, a.head, c.Len)
			a.p.Titles = append(a.p.Titles, c)
		}
		a.sel = c.ID
	})
}

func (a *App) copySel() bool {
	id := a.target()
	c, t, _ := a.p.find(id)
	if c == nil {
		return false
	}
	d := *c
	a.copied, a.copiedOn, a.copiedOf = &d, t, Media{}
	if m := a.p.media(c.Media); m != nil {
		a.copiedOf = *m
	}
	return true
}

func (a *App) duplicate() {
	id := a.target()
	c, t, i := a.p.find(id)
	if c == nil {
		return
	}
	a.edit("", func() {
		d := *c
		d.ID = a.p.id()
		switch t {
		case "video":
			a.p.insertVideo(d, i+1)
		default:
			tr := a.p.track(t)
			d.Start = freeSpot(*tr, 0, d.Lane, d.Start+d.Len, d.Len)
			*tr = append(*tr, d)
		}
		a.sel = d.ID
	})
}

// trimTo cuts away everything before (or after) the playhead in the clip.
func (a *App) trimTo(start bool) {
	c, t, _ := a.p.find(a.target())
	if c == nil || a.head <= c.Start || a.head >= c.Start+c.Len {
		a.say("Move the playhead inside the clip you want to trim")
		return
	}
	id := c.ID
	a.edit("", func() {
		if start {
			d := a.p.trimStart(id, a.head-c.Start)
			if t == "video" {
				a.head -= d
			}
		} else {
			a.p.trimEnd(id, a.head-c.Start-c.Len)
		}
	})
}

func (a *App) addTitle() {
	a.modal = newTextModal("Title text", "", "alt+enter makes a new line", func(s string) {
		if strings.TrimSpace(s) == "" {
			return
		}
		a.edit("", func() {
			n := a.p.frames(3)
			f := a.p.frames(0.3)
			c := Clip{ID: a.p.id(), Len: n, Speed: 1, Text: s, Size: 10, Pos: "Bottom", Ink: "White", FadeIn: f, FadeOut: f}
			at := a.head
			if t := a.p.total(); t > n {
				at = min(at, t-n)
			}
			c.Start = freeSpot(a.p.Titles, 0, 0, at, n)
			a.p.Titles = append(a.p.Titles, c)
			a.sel = c.ID
			if a.head < c.Start || a.head >= c.Start+n {
				a.head = c.Start
			}
			a.head = min(c.Start+n-1, max(a.head, c.Start+f))
		})
	})
}

func (a *App) nudge(d int) {
	c, t, i := a.p.find(a.sel)
	if c == nil {
		return
	}
	a.edit("nudge", func() {
		if t == "video" {
			if to := i + d; to >= 0 && to < len(a.p.Video) {
				if d > 0 {
					to++
				}
				a.p.moveVideo(i, to)
			}
			return
		}
		tr := *a.p.track(t)
		c.Start = freeSpot(tr, c.ID, c.Lane, c.Start+d, c.Len)
	})
}

// ---------------------------------------------------------------- playback

func (a *App) seek(f int) {
	if a.studio != nil {
		r := a.studio.span()
		f = clamp(f, r.From, r.To-1)
	} else if r := a.p.Selection; r.To > 0 && (f < r.From || f >= r.To) {
		a.halt()
	}
	a.head = clamp(f, 0, a.p.total())
	a.redraw = true
	if a.player != nil {
		a.restartAt = time.Now().Add(120 * time.Millisecond)
		a.live = nil
	}
	a.reveal()
}

func (a *App) toggle() {
	if a.player != nil {
		a.halt()
		return
	}
	if a.p.total() == 0 {
		a.say("Drop a video on the window to begin")
		return
	}
	a.start()
}

func (a *App) start() {
	a.restartAt = time.Time{}
	p := a.p.clone()
	if a.studio != nil {
		p.Selection = a.studio.span()
		c, _, _ := p.find(a.studio.clip.ID)
		*c = a.studio.preview()
	}
	r := p.selection()
	if a.head < r.From || a.head >= r.To-1 {
		a.head = r.From
		a.reveal()
	}
	a.player = play(p, a.head, a.lay.pw, a.lay.ph, a.px())
	a.plays++
}

func (a *App) halt() {
	if a.player != nil {
		a.player.stop()
		if i := a.p.videoAt(min(a.head, a.p.total()-1)); i >= 0 && a.live != nil { // keep showing this picture until the exact one is ready
			c := &a.p.Video[i]
			a.shown, a.shownID = a.live, a.liveKey
			a.shownKey, a.shownAt = fmt.Sprint(c.Media), c.In+a.p.secs(a.head-c.Start)*c.Speed
		}
		a.player, a.live, a.redraw = nil, nil, true
	}
}

func (a *App) tick() {
	now := time.Now()
	if a.player != nil {
		if !a.restartAt.IsZero() {
			if now.After(a.restartAt) {
				a.player.stop()
				if a.head >= a.p.total() {
					a.halt()
				} else {
					a.start()
				}
			}
		} else {
			f := a.player.now()
			if r := a.player.p.Selection; r.To > 0 && f >= r.To {
				a.halt()
				a.seek(r.From)
				a.start()
				return
			}
			if pix, at := a.player.frame(f); pix != nil {
				a.live, a.liveKey, a.redraw = pix, fmt.Sprintf("live %d %d", a.plays, at), true
			}
			if f != a.head {
				a.head, a.redraw = f, true
				if f >= a.p.total() {
					a.head = a.p.total()
					a.halt()
				}
				a.reveal()
			}
		}
	}
	if a.toast != "" && now.After(a.toastUntil) {
		a.toast, a.redraw = "", true
	}
	if a.unsaved && now.Sub(a.editedAt) > time.Second {
		a.store()
	}
}

// ---------------------------------------------------------------- files

func autosavePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "klip", "unsaved.klip")
}

// store writes the project. It runs after every change, so there is nothing
// to lose by quitting.
func (a *App) store() {
	a.unsaved = false
	path := a.path
	if path == "" {
		path = autosavePath()
	}
	if err := a.p.save(path); err != nil {
		a.bad("Could not save: %v", err)
	}
}

func (a *App) open(path string) {
	p, err := loadProject(path)
	if err != nil {
		a.bad("Could not open %s: %v", filepath.Base(path), err)
		return
	}
	if a.unsaved {
		a.store()
	}
	a.halt()
	if a.studio != nil {
		a.studio.cancel()
		a.studio = nil
	}
	a.p, a.path = p, path
	if path == autosavePath() {
		a.path = ""
	}
	a.undo, a.redo, a.head, a.sel, a.scroll, a.fitted, a.redraw = nil, nil, p.Selection.From, 0, 0, true, true
	a.fit()
	if a.wantDither {
		a.openDither()
	}
}

func (a *App) name() string {
	if a.path == "" {
		return "Untitled"
	}
	return strings.TrimSuffix(filepath.Base(a.path), ".klip")
}

func (a *App) saveAs() {
	if a.path != "" {
		a.store()
		a.say("Saved %s", short(a.path))
		return
	}
	a.modal = newTextModal("Name this project", "", "saved in "+short(a.dir)+", and kept up to date from then on", func(s string) {
		s = strings.TrimSuffix(strings.ReplaceAll(strings.TrimSpace(s), "/", "-"), ".klip")
		if s == "" {
			return
		}
		a.path = freeName(a.dir, s, "klip")
		a.store()
		os.Remove(autosavePath())
		a.say("Saved %s", short(a.path))
	})
}

func (a *App) fresh() {
	if a.path == "" && len(a.p.Media) > 0 {
		a.undo = append(a.undo, a.p.clone()) // z brings the old one back
	}
	if a.path != "" {
		a.store()
		a.undo = nil
	}
	a.halt()
	a.p, a.path, a.head, a.sel, a.selMedia, a.fitted = newProject(), "", 0, 0, 0, true
	a.redo = nil
	a.unsaved, a.editedAt, a.redraw = true, time.Now(), true
	a.say("New project")
}

func short(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home) {
		return "~" + p[len(home):]
	}
	return p
}

func plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}

func clock(s float64) string {
	n := int(math.Floor(s + 1e-6))
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

func clockFine(s float64) string {
	n := int(math.Floor(s*100 + 1e-6))
	return fmt.Sprintf("%d:%02d.%02d", n/6000, n/100%60, n%100)
}

// ---------------------------------------------------------------- input

func (a *App) handle(e Event) {
	switch e.Kind {
	case "gone":
		a.quit = true
	case "graphics", "cell", "answered":
		a.answer(e)
	case "resize":
		w, h := termSize()
		a.scr.resize(w, h)
		a.redraw = true
		if a.player != nil {
			a.restartAt = time.Now().Add(150 * time.Millisecond)
		}
	case "paste":
		a.redraw = true
		if a.studio != nil && a.modal == nil {
			return
		}
		if paths := droppedPaths(e.Text); len(paths) > 0 {
			if _, ok := a.modal.(*TextModal); !ok {
				a.modal = nil
				a.addFiles(paths)
				return
			}
		}
		if a.modal != nil {
			a.modal.paste(a, e.Text)
		} else if looksLikePath(strings.TrimSpace(e.Text)) {
			a.bad("Could not find that file")
		}
	case "mouse":
		a.mouse(e)
	case "key":
		a.redraw = true
		a.letGo() // a key in the middle of a drag ends the drag
		if e.Key == "ctrl+c" {
			a.leave()
			return
		}
		if a.modal != nil {
			a.modal.key(a, e.Key)
			return
		}
		if a.studio != nil {
			a.studio.key(a, e.Key)
			return
		}
		if a.inspect && a.inspectKey(e.Key) {
			return
		}
		a.key(e.Key)
	}
}

func (a *App) leave() {
	if a.job != nil {
		a.modal = &ConfirmModal{"The export is still running", "Stop it and quit", func() {
			a.job.cancel()
			a.quit = true
		}}
		return
	}
	a.quit = true
}

func (a *App) key(k string) {
	second := a.p.frames(1)
	switch k {
	case "space":
		a.toggle()
	case "left", ",":
		a.halt()
		a.seek(a.head - 1)
	case "right", ".":
		a.halt()
		a.seek(a.head + 1)
	case "shift+left", "alt+left", "H":
		a.seek(a.head - second)
	case "shift+right", "alt+right", "L":
		a.seek(a.head + second)
	case "up":
		a.seek(a.cutNear(-1))
	case "down":
		a.seek(a.cutNear(1))
	case "home":
		a.seek(0)
	case "end":
		a.seek(a.p.total())
	case "s":
		a.split()
	case "x", "backspace", "delete":
		a.remove()
	case "d":
		a.duplicate()
	case "D":
		a.openDither()
	case "c":
		if a.copySel() {
			a.say("Copied, v pastes it at the playhead")
		}
	case "v":
		a.paste()
	case "[":
		a.trimTo(true)
	case "]":
		a.trimTo(false)
	case "<":
		a.nudge(-1)
	case ">":
		a.nudge(1)
	case "t":
		a.addTitle()
	case "z", "ctrl+z":
		a.step(&a.undo, &a.redo, "undo")
	case "Z", "y", "ctrl+y":
		a.step(&a.redo, &a.undo, "redo")
	case "tab":
		a.selectNext(1)
	case "shift+tab":
		a.selectNext(-1)
	case "esc":
		if a.p.Selection.To > 0 {
			a.halt()
			a.edit("", func() { a.p.Selection = FrameRange{} })
			a.say("Selection cleared, export will save the whole film")
			return
		}
		a.sel, a.selMedia, a.inspect = 0, 0, false
	case "I", "O", "1", "2", "3", "4":
		a.markRange(k)
	case "b":
		a.bookmark()
	case "B":
		if len(a.p.Highlights) == 0 {
			a.say("Mark a range with I and O, then press b to name it")
			return
		}
		a.halt()
		a.modal = &HighlightsModal{}
	case "i", "enter":
		if c, t := a.selected(); c != nil && t == "title" && k == "enter" {
			a.editText(c)
			return
		}
		a.inspect, a.inspectAt = true, 0
	case "m":
		if c, _, _ := a.p.find(a.target()); c != nil {
			a.edit("", func() {
				if c.Volume == 0 {
					c.Volume = 100
				} else {
					c.Volume = 0
				}
			})
		}
	case "+", "=":
		a.zoomBy(1/1.5, a.head)
	case "-":
		a.zoomBy(1.5, a.head)
	case "f":
		a.fitted = true
		a.fit()
	case "p":
		a.setView(1)
	case "o":
		a.modal = newBrowser(a.dir)
	case "e":
		a.openExport()
	case "n":
		a.fresh()
	case "ctrl+s":
		a.saveAs()
	case "?", "h":
		a.modal = &HelpModal{}
	case "q":
		a.leave()
	}
}

// views are the ways to show the film. Real pictures need a terminal that
// can draw them; the rest work everywhere.
func (a *App) views() []string {
	if a.px() {
		return []string{"picture", "dither", "mono"}
	}
	return []string{"dither", "mono", "sharp"}
}

func (a *App) setView(d int) { a.view = next(a.views(), a.view, d) }

// answer takes in what the terminal says about itself.
func (a *App) answer(e Event) {
	switch e.Kind {
	case "cell":
		if a.scr.cw == 0 {
			a.scr.cw, a.scr.ch = e.X, e.Y
		}
	case "graphics":
		mode := os.Getenv("KLIP_GRAPHICS") // off or direct, for testing
		if e.Text != "OK" || mode == "off" {
			return
		}
		if e.Key == "32" {
			a.scr.shared = mode != "direct"
		}
		if e.Key == "31" && !a.scr.pixels {
			a.scr.pixels = true
			if a.view == "dither" {
				a.view = "picture"
			}
		}
	case "answered":
		a.asking = time.Time{}
	}
	a.redraw = true
}

func next(list []string, cur string, d int) string {
	for i, v := range list {
		if v == cur {
			return list[(i+d+len(list))%len(list)]
		}
	}
	return list[0]
}

func (a *App) editText(c *Clip) {
	id := c.ID
	a.modal = newTextModal("Title text", c.Text, "alt+enter makes a new line", func(s string) {
		if strings.TrimSpace(s) == "" {
			return
		}
		a.edit("", func() {
			if c, _, _ := a.p.find(id); c != nil {
				c.Text = s
			}
		})
	})
}

func (a *App) cutNear(d int) int {
	best := 0
	if d > 0 {
		best = a.p.total()
	}
	for _, t := range [][]Clip{a.p.Video, a.p.Audio, a.p.Titles} {
		for _, c := range t {
			for _, f := range []int{c.Start, c.Start + c.Len} {
				if d > 0 && f > a.head && f < best || d < 0 && f < a.head && f > best {
					best = f
				}
			}
		}
	}
	return best
}

func (a *App) selectNext(d int) {
	var all []Clip
	for _, t := range [][]Clip{a.p.Video, a.p.Audio, a.p.Titles} {
		all = append(all, t...)
	}
	if len(all) == 0 {
		return
	}
	at := -1
	for i, c := range all {
		if c.ID == a.sel {
			at = i
		}
	}
	if at < 0 && d < 0 {
		at = 0
	}
	c := all[(at+d+len(all))%len(all)]
	a.sel = c.ID
	if a.player == nil {
		a.seek(c.Start)
	}
}

func (a *App) mouse(e Event) {
	moved := e.X != a.mx || e.Y != a.my
	a.mx, a.my = e.X, e.Y
	switch e.Act {
	case "move":
		if moved {
			a.redraw = true
		}
	case "drag":
		if a.drag != nil && a.drag.move != nil && moved {
			a.drag.move(e)
			a.redraw = true
		}
	case "release":
		if d := a.drag; d != nil {
			if d.end != nil {
				d.end(e)
			}
			a.letGo()
			a.redraw = true
		}
	case "press":
		a.redraw = true
		if a.modal == nil {
			a.inspect = false
		}
		for i := len(a.regions) - 1; i >= 0; i-- {
			if r := a.regions[i]; r.press != nil && r.has(e.X, e.Y) {
				r.press(e)
				break
			}
		}
		a.clickAt, a.clickX, a.clickY = time.Now(), e.X, e.Y
	default:
		for i := len(a.regions) - 1; i >= 0; i-- {
			if r := a.regions[i]; r.wheel != nil && r.has(e.X, e.Y) {
				r.wheel(e)
				a.redraw = true
				break
			}
		}
	}
}

func (a *App) letGo() {
	if a.drag != nil {
		a.drag, a.peek, a.ghost, a.insertAt, a.tag = nil, nil, "", -1, ""
		if a.fitted {
			a.fit()
		}
	}
}

func (r Region) has(x, y int) bool { return x >= r.x && y >= r.y && x < r.x+r.w && y < r.y+r.h }

func (a *App) double(e Event) bool {
	return time.Since(a.clickAt) < 380*time.Millisecond && abs(e.X-a.clickX) <= 1 && e.Y == a.clickY
}

func (a *App) region(x, y, w, h int, press func(Event)) {
	a.regions = append(a.regions, Region{x, y, w, h, press, nil})
}

func (a *App) hover(x, y, w, h int) bool {
	return a.drag == nil && Region{x: x, y: y, w: w, h: h}.has(a.mx, a.my)
}
