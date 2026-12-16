package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
)

// Time on the timeline is counted in whole project frames. Positions inside a
// source file are seconds, because sources have their own frame rates.

type Media struct {
	ID       int
	Path     string
	Name     string
	Kind     string // video, audio or image
	Dur      float64
	W, H     int
	FPSNum   int
	FPSDen   int
	HasAudio bool
	HDR      bool
}

type Clip struct {
	ID    int
	Media int // 0 for titles
	In    float64
	Start int // computed for the video track
	Len   int
	Lane  int // audio tracks only

	Speed   float64 // 1 = normal
	Volume  int     // percent
	FadeIn  int     // frames
	FadeOut int

	Look     string
	Dither   DitherSettings `json:",omitzero"`
	Bright   int            // -100..100
	Contrast int
	Color    int
	Fill     bool
	Rotate   int // 0, 90, 180, 270
	Flip     bool

	Text   string
	Size   int // percent of the short side
	Pos    string
	Ink    string
	Backed bool
}

type FrameRange struct {
	From, To int
}

type Highlight struct {
	Name string
	FrameRange
}

func (r FrameRange) valid(total int) bool {
	return r.From >= 0 && r.From < r.To && r.To <= total
}

func (p *Project) selection() FrameRange {
	if p.Selection.valid(p.total()) {
		return p.Selection
	}
	return FrameRange{0, p.total()}
}

type Project struct {
	FPSNum, FPSDen int
	Shape          string
	Media          []Media
	Video          []Clip
	Audio          []Clip
	Titles         []Clip
	NextID         int
	Selection      FrameRange  `json:",omitzero"`
	Highlights     []Highlight `json:",omitempty"`
}

const (
	minLen  = 2 // frames
	noLimit = 1 << 30
	lanes   = 2
)

func newProject() *Project {
	return &Project{FPSNum: 30, FPSDen: 1, Shape: "Auto", NextID: 1}
}

func (p *Project) clone() *Project {
	q := *p
	q.Media = append([]Media(nil), p.Media...)
	q.Video = append([]Clip(nil), p.Video...)
	q.Audio = append([]Clip(nil), p.Audio...)
	q.Titles = append([]Clip(nil), p.Titles...)
	q.Highlights = append([]Highlight(nil), p.Highlights...)
	return &q
}

func (p *Project) id() int { p.NextID++; return p.NextID - 1 }

func (p *Project) fps() float64 { return float64(p.FPSNum) / float64(p.FPSDen) }

func (p *Project) secs(frames int) float64 { return float64(frames) / p.fps() }

func (p *Project) frames(secs float64) int { return int(math.Round(secs * p.fps())) }

func (p *Project) media(id int) *Media {
	for i := range p.Media {
		if p.Media[i].ID == id {
			return &p.Media[i]
		}
	}
	return nil
}

// tidy lays the video clips end to end and keeps the free tracks in order.
func (p *Project) tidy() {
	at := 0
	for i := range p.Video {
		p.Video[i].Start = at
		at += p.Video[i].Len
	}
	for _, t := range [][]Clip{p.Audio, p.Titles} {
		sort.SliceStable(t, func(i, j int) bool { return t[i].Start < t[j].Start })
	}
	if p.Selection != (FrameRange{}) {
		p.Selection.To = min(p.Selection.To, p.total())
		if !p.Selection.valid(p.total()) {
			p.Selection = FrameRange{}
		}
	}
}

func trackEnd(t []Clip) int {
	end := 0
	for _, c := range t {
		end = max(end, c.Start+c.Len)
	}
	return end
}

// total is the length of the film: the video decides, and without video the
// longest of the other tracks does.
func (p *Project) total() int {
	if n := trackEnd(p.Video); n > 0 {
		return n
	}
	return max(trackEnd(p.Audio), trackEnd(p.Titles))
}

func (p *Project) track(name string) *[]Clip {
	switch name {
	case "audio":
		return &p.Audio
	case "title":
		return &p.Titles
	}
	return &p.Video
}

// find returns the clip with this id, its track and its index there.
func (p *Project) find(id int) (*Clip, string, int) {
	for _, name := range []string{"video", "audio", "title"} {
		t := *p.track(name)
		for i := range t {
			if t[i].ID == id {
				return &t[i], name, i
			}
		}
	}
	return nil, "", -1
}

func (p *Project) videoAt(frame int) int {
	for i, c := range p.Video {
		if frame >= c.Start && frame < c.Start+c.Len {
			return i
		}
	}
	return -1
}

func (p *Project) newClip(m *Media) Clip {
	n := p.frames(m.Dur)
	if m.Kind == "image" {
		n = p.frames(4)
	}
	return Clip{ID: p.id(), Media: m.ID, Len: max(n, minLen), Speed: 1, Volume: 100, Look: "None"}
}

// adopt takes the frame rate of the first video that is added.
func (p *Project) adopt(m *Media) {
	if len(p.Video)+len(p.Audio)+len(p.Titles) > 0 || m.Kind != "video" || m.FPSNum <= 0 || m.FPSDen <= 0 {
		return
	}
	if f := float64(m.FPSNum) / float64(m.FPSDen); f < 10 || f > 61 {
		return // variable or odd rates: stay at 30
	}
	p.FPSNum, p.FPSDen = m.FPSNum, m.FPSDen
}

func (p *Project) insertVideo(c Clip, at int) {
	at = clamp(at, 0, len(p.Video))
	p.Video = append(p.Video, Clip{})
	copy(p.Video[at+1:], p.Video[at:])
	p.Video[at] = c
	p.tidy()
}

// moveVideo moves clip i so it ends up before the clip that was at index to.
func (p *Project) moveVideo(i, to int) {
	c := p.Video[i]
	p.Video = append(p.Video[:i], p.Video[i+1:]...)
	if to > i {
		to--
	}
	p.insertVideo(c, to)
}

// freeSpot returns the start nearest to want where n frames fit between the
// other clips on the same track and lane.
func freeSpot(t []Clip, skip, lane, want, n int) int {
	want = max(want, 0)
	fits := func(s int) bool {
		if s < 0 {
			return false
		}
		for _, c := range t {
			if c.ID != skip && c.Lane == lane && s < c.Start+c.Len && s+n > c.Start {
				return false
			}
		}
		return true
	}
	if fits(want) {
		return want
	}
	best := -1
	for _, c := range t {
		if c.ID == skip || c.Lane != lane {
			continue
		}
		for _, s := range []int{c.Start + c.Len, c.Start - n} {
			if fits(s) && (best < 0 || abs(s-want) < abs(best-want)) {
				best = s
			}
		}
	}
	return max(best, 0)
}

// addAudio puts a sound at this frame, on the first lane that has room there.
func (p *Project) addAudio(c Clip, at int) Clip {
	for lane := 0; lane < lanes; lane++ {
		if freeSpot(p.Audio, 0, lane, at, c.Len) == at {
			c.Lane, c.Start = lane, at
			p.Audio = append(p.Audio, c)
			p.tidy()
			return c
		}
	}
	c.Lane = 0
	c.Start = freeSpot(p.Audio, 0, 0, at, c.Len)
	p.Audio = append(p.Audio, c)
	p.tidy()
	return c
}

func (p *Project) remove(id int) {
	_, name, i := p.find(id)
	if i < 0 {
		return
	}
	t := p.track(name)
	*t = append((*t)[:i:i], (*t)[i+1:]...)
	p.tidy()
}

// split cuts the clip at an absolute frame and returns the id of the new half.
func (p *Project) split(id, frame int) int {
	c, name, i := p.find(id)
	if c == nil {
		return 0
	}
	off := frame - c.Start
	if off < minLen || off > c.Len-minLen {
		return 0
	}
	right := *c
	right.ID = p.id()
	right.In += p.secs(off) * c.Speed
	right.Start += off
	right.Len -= off
	right.FadeIn = 0
	right.FadeOut = min(right.FadeOut, right.Len)
	c.Len = off
	c.FadeOut = 0
	c.FadeIn = min(c.FadeIn, c.Len)
	t := p.track(name)
	*t = append(*t, Clip{})
	copy((*t)[i+2:], (*t)[i+1:])
	(*t)[i+1] = right
	p.tidy()
	return right.ID
}

// room is how many frames the clip can still grow at its end.
func (p *Project) room(c *Clip) int {
	m := p.media(c.Media)
	if m == nil || m.Kind == "image" {
		return noLimit
	}
	return max(0, int(math.Floor((m.Dur-c.In)/c.Speed*p.fps()+0.5))-c.Len)
}

// trimStart moves the start of the clip by d frames, trimEnd the end. Both
// return how far they really moved.
func (p *Project) trimStart(id, d int) int {
	c, name, _ := p.find(id)
	if c == nil {
		return 0
	}
	d = min(d, c.Len-minLen)
	m := p.media(c.Media)
	if m != nil && m.Kind != "image" {
		d = max(d, -int(math.Floor(c.In/c.Speed*p.fps()+0.001)))
		c.In = math.Max(0, c.In+p.secs(d)*c.Speed)
	}
	if name != "video" {
		d = p.limitStart(c, name, d)
		c.Start += d
	}
	c.Len -= d
	p.tidy()
	return d
}

func (p *Project) limitStart(c *Clip, name string, d int) int {
	lo := 0
	for _, o := range *p.track(name) {
		if o.ID != c.ID && o.Lane == c.Lane && o.Start+o.Len <= c.Start {
			lo = max(lo, o.Start+o.Len)
		}
	}
	if c.Start+d >= lo {
		return d
	}
	fixed := lo - c.Start
	if m := p.media(c.Media); m != nil && m.Kind != "image" {
		c.In += p.secs(fixed-d) * c.Speed
	}
	return fixed
}

func (p *Project) trimEnd(id, d int) int {
	c, name, _ := p.find(id)
	if c == nil {
		return 0
	}
	d = min(max(d, minLen-c.Len), p.room(c))
	if name != "video" {
		for _, o := range *p.track(name) {
			if o.ID != c.ID && o.Lane == c.Lane && o.Start >= c.Start+c.Len {
				d = min(d, o.Start-c.Start-c.Len)
			}
		}
	}
	c.Len += d
	p.tidy()
	return d
}

// setSpeed keeps the same part of the source and changes how long it takes.
func (p *Project) setSpeed(id int, speed float64) {
	c, name, _ := p.find(id)
	if c == nil || speed == c.Speed {
		return
	}
	n := int(math.Round(float64(c.Len) * c.Speed / speed))
	if name != "video" {
		for _, o := range *p.track(name) {
			if o.ID != c.ID && o.Lane == c.Lane && o.Start >= c.Start+c.Len {
				n = min(n, o.Start-c.Start)
			}
		}
	}
	c.Speed, c.Len = speed, max(n, minLen)
	p.tidy()
}

// size of the film in pixels, for a given short side (0 = like the source).
func (p *Project) size(short int) (int, int) {
	w, h := 1920, 1080
	found := false
	for _, kind := range []string{"video", "image"} { // the first file that was added decides
		for i := 0; i < len(p.Media) && !found; i++ {
			m := &p.Media[i]
			if m.Kind != kind || m.W == 0 || m.H == 0 {
				continue
			}
			for _, c := range p.Video {
				if c.Media == m.ID {
					found, w, h = true, m.W, m.H
					if c.Rotate%180 != 0 {
						w, h = h, w
					}
					break
				}
			}
		}
	}
	if short == 0 {
		short = min(w, h)
	}
	rw, rh := w, h
	switch p.Shape {
	case "16:9":
		rw, rh = 16, 9
	case "9:16":
		rw, rh = 9, 16
	case "1:1":
		rw, rh = 1, 1
	case "4:5":
		rw, rh = 4, 5
	}
	even := func(f float64) int { return max(2, int(math.Round(f/2))*2) }
	if rw >= rh {
		return even(float64(short) * float64(rw) / float64(rh)), even(float64(short))
	}
	return even(float64(short)), even(float64(short) * float64(rh) / float64(rw))
}

func (p *Project) save(path string) error {
	b, err := json.MarshalIndent(p, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func loadProject(path string) (*Project, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	p := newProject()
	if err := json.Unmarshal(b, p); err != nil {
		return nil, err
	}
	if p.FPSNum <= 0 || p.FPSDen <= 0 {
		p.FPSNum, p.FPSDen = 30, 1
	}
	for _, t := range [][]Clip{p.Video, p.Audio, p.Titles} {
		for i := range t {
			if t[i].Speed <= 0 {
				t[i].Speed = 1
			}
			t[i].Len = max(t[i].Len, minLen)
			p.NextID = max(p.NextID, t[i].ID+1)
		}
	}
	for _, m := range p.Media {
		p.NextID = max(p.NextID, m.ID+1)
	}
	p.tidy()
	return p, nil
}

func clamp(v, lo, hi int) int { return max(lo, min(v, hi)) }

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
