package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func film(lens ...int) *Project {
	p := newProject()
	p.Media = []Media{{ID: p.id(), Path: "a.mov", Kind: "video", Dur: 100, W: 1920, H: 1080, HasAudio: true}}
	for _, n := range lens {
		p.Video = append(p.Video, Clip{ID: p.id(), Media: 1, In: 10, Len: n, Speed: 1, Volume: 100})
	}
	p.tidy()
	return p
}

func TestSplitKeepsEveryFrame(t *testing.T) {
	p := film(300, 90)
	p.setSpeed(p.Video[0].ID, 2)
	if p.Video[0].Len != 150 {
		t.Fatalf("double speed: %d frames", p.Video[0].Len)
	}
	id := p.split(p.Video[0].ID, 60)
	r, _, i := p.find(id)
	if i != 1 || r.Len != 90 || p.Video[0].Len != 60 || math.Abs(r.In-14) > 1e-9 || p.total() != 240 {
		t.Fatalf("split: %+v of %d", r, p.total())
	}
	if p.split(id, 60) != 0 || p.split(id, 1000) != 0 {
		t.Fatal("split outside the clip")
	}
}

func TestTrimStaysInsideSource(t *testing.T) {
	p := film(300)
	id := p.Video[0].ID
	if d := p.trimStart(id, -1000); d != -300 || p.Video[0].In != 0 || p.Video[0].Len != 600 {
		t.Fatalf("start: %d %+v", d, p.Video[0])
	}
	p.trimEnd(id, 100000)
	if p.Video[0].Len != 3000 {
		t.Fatalf("end: %d", p.Video[0].Len)
	}
	p.trimEnd(id, -100000)
	if p.Video[0].Len != minLen {
		t.Fatalf("shortest: %d", p.Video[0].Len)
	}
}

func TestMoveVideo(t *testing.T) {
	for _, c := range []struct{ from, to, want0, want2 int }{{0, 3, 20, 10}, {2, 0, 30, 20}, {0, 1, 10, 30}} {
		p := film(10, 20, 30)
		p.moveVideo(c.from, c.to)
		if p.Video[0].Len != c.want0 || p.Video[2].Len != c.want2 || p.total() != 60 {
			t.Fatalf("%+v: %v", c, p.Video)
		}
	}
}

func TestSoundsNeverOverlapOnOneLane(t *testing.T) {
	p := film(1000)
	for _, at := range []int{0, 50, 70, 20} {
		p.addAudio(Clip{ID: p.id(), Media: 1, Len: 100, Speed: 1, Volume: 100}, at)
	}
	for i, a := range p.Audio {
		for _, b := range p.Audio[i+1:] {
			if a.Lane == b.Lane && a.Start < b.Start+b.Len && b.Start < a.Start+a.Len {
				t.Fatalf("overlap: %+v %+v", a, b)
			}
		}
	}
	a := p.Audio[0]
	p.trimEnd(a.ID, 5000)
	for _, b := range p.Audio[1:] {
		c, _, _ := p.find(a.ID)
		if b.Lane == c.Lane && c.Start+c.Len > b.Start && c.ID != b.ID && b.Start >= c.Start {
			t.Fatal("trimmed over its neighbour")
		}
	}
}

func TestShapes(t *testing.T) {
	p := film(10)
	for shape, want := range map[string][2]int{"Auto": {1920, 1080}, "9:16": {1080, 1920}, "1:1": {1080, 1080}} {
		p.Shape = shape
		if w, h := p.size(0); w != want[0] || h != want[1] {
			t.Errorf("%s: %dx%d", shape, w, h)
		}
	}
}

func TestInput(t *testing.T) {
	evs, rest := parseInput([]byte("a\x1b[1;2C\x1b[<0;5;6Mæ\x1b[200~/x y\x1b[201~\x1b[<32;7"), false)
	var got []string
	for _, e := range evs {
		got = append(got, e.Kind+":"+e.Key+e.Text+e.Act)
	}
	want := []string{"key:a", "key:shift+right", "mouse:press", "key:æ", "paste:/x y"}
	if !reflect.DeepEqual(got, want) || string(rest) != "\x1b[<32;7" {
		t.Fatalf("%q, rest %q", got, rest)
	}
	if evs[2].X != 4 || evs[2].Y != 5 {
		t.Fatal("mouse position")
	}
	for i := range "\x1b[<0;5;6M" { // any cut between two reads gives the same event
		whole := "\x1b[<0;5;6M"
		_, rest := parseInput([]byte(whole[:i]), false)
		evs, _ := parseInput(append(rest, whole[i:]...), false)
		if len(evs) != 1 || evs[0].Act != "press" {
			t.Fatalf("cut at %d: %v", i, evs)
		}
	}
}

func TestDroppedPaths(t *testing.T) {
	dir := t.TempDir()
	var want []string
	for _, n := range []string{"a b.mov", "it's (1).mp4", "sø.mp3"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, nil, 0o644)
		want = append(want, p)
	}
	esc := strings.NewReplacer(" ", `\ `, "'", `\'`, "(", `\(`, ")", `\)`)
	for name, text := range map[string]string{
		"escaped": esc.Replace(want[0]) + " " + esc.Replace(want[1]) + " " + esc.Replace(want[2]) + " ",
		"lines":   strings.Join(want, "\n"),
		"quoted":  "'" + want[0] + "' \"" + want[1] + "\" " + want[2],
		"address": "file://" + strings.ReplaceAll(want[0], " ", "%20") + "\nfile://" + strings.ReplaceAll(want[1], " ", "%20") + "\n" + want[2],
		"folder":  dir,
	} {
		if got := droppedPaths(text); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// TestExport renders a real film with everything in it and measures it.
func TestExport(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil || testing.Short() {
		t.Skip("needs ffmpeg")
	}
	dir := t.TempDir()
	mk := func(name string, args ...string) Media {
		p := filepath.Join(dir, name)
		if out, err := exec.Command("ffmpeg", append(append([]string{"-v", "error", "-y"}, args...), p)...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %s", name, out)
		}
		m, err := probe(p)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	// The first clip flashes white and beeps together, 2 s in.
	a := mk("a.mp4", "-f", "lavfi", "-i", "color=black:s=640x360:r=30:d=4,drawbox=c=white:t=fill:enable='between(t,2,2.2)'",
		"-f", "lavfi", "-i", "aevalsrc='if(between(t,2,2.2),0.8*sin(2*PI*1000*t),0)':s=44100:d=4", "-pix_fmt", "yuv420p", "-c:a", "aac")
	b := mk("b.mp4", "-f", "lavfi", "-i", "testsrc2=s=360x640:r=24:d=3", "-pix_fmt", "yuv420p")
	pic := mk("c.png", "-f", "lavfi", "-i", "testsrc=s=500x500", "-frames:v", "1")
	song := mk("d.mp3", "-f", "lavfi", "-i", "sine=f=200:d=6")
	if a.Kind != "video" || !a.HasAudio || b.HasAudio || pic.Kind != "image" || pic.W != 500 || song.Kind != "audio" {
		t.Fatalf("probe: %+v %+v %+v %+v", a, b, pic, song)
	}
	p := newProject()
	for _, m := range []Media{a, b, pic, song} {
		m.ID = p.id()
		p.Media = append(p.Media, m)
	}
	add := func(i int, f func(*Clip)) {
		c := p.newClip(&p.Media[i])
		f(&c)
		p.insertVideo(c, len(p.Video))
	}
	add(0, func(c *Clip) { c.In, c.Len = 1, 90 }) // flash 1 s into the film
	add(1, func(c *Clip) { c.Len = 30; c.Speed = 2; c.Look = "Dither"; c.FadeIn = 5; c.FadeOut = 5 })
	add(2, func(c *Clip) { c.Len = 45; c.Fill = true; c.Rotate = 90; c.Bright = 10; c.Look = "Warm" })
	add(0, func(c *Clip) { c.In = 1; c.Len = 45; c.Speed = 2; c.Look = "Faded"; c.Flip = true }) // flash again, 0.5 s in
	p.Titles = []Clip{{ID: p.id(), Start: 10, Len: 40, Speed: 1, Text: "Blå æøå\nto linjer", Size: 12, Pos: "Bottom", Ink: "White", FadeIn: 5, FadeOut: 5}}
	p.tidy()
	total := p.total()
	if total != 210 {
		t.Fatal(total)
	}
	for _, f := range formats {
		out := filepath.Join(dir, "out."+f.Ext)
		last := 0.0
		j := &ExportJob{p: p.clone(), format: f, quality: 1, path: out}
		if err := j.run(context.Background(), func(v float64) { last = v }); err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		raw, _ := exec.Command("ffprobe", "-v", "error", "-count_frames", "-show_entries",
			"stream=codec_type,nb_read_frames,width,height,duration:format=duration", "-of", "json", out).Output()
		var info struct {
			Streams []struct {
				Type   string `json:"codec_type"`
				Frames string `json:"nb_read_frames"`
				W, H   int
			}
			Format struct{ Duration string }
		}
		json.Unmarshal(raw, &info)
		var dur float64
		fmt.Sscan(info.Format.Duration, &dur)
		if math.Abs(dur-7) > 0.1 {
			t.Errorf("%s lasts %.3f s, not 7", f.Name, dur)
		}
		if !f.Sound && f.Ext != "gif" && (len(info.Streams) != 2 || info.Streams[0].Frames != "210") {
			t.Errorf("%s: %s", f.Name, raw)
		}
		if last < 0.5 {
			t.Errorf("%s: progress stopped at %.2f", f.Name, last)
		}
	}
	// Picture and sound: the flash and the beep start in the same frame.
	frames, _ := exec.Command("ffmpeg", "-v", "error", "-i", filepath.Join(dir, "out.mp4"), "-vf", "scale=1:1", "-pix_fmt", "gray", "-f", "rawvideo", "-").Output()
	pcm, _ := exec.Command("ffmpeg", "-v", "error", "-i", filepath.Join(dir, "out.mp4"), "-ac", "1", "-ar", "48000", "-f", "s16le", "-").Output()
	for _, from := range []float64{0, 5.5} {
		see, hear := -1.0, -1.0
		for i := int(from * 30); i < len(frames); i++ {
			if frames[i] > 190 {
				see = float64(i) / 30
				break
			}
		}
		for i := int(from * 48000); i*2+1 < len(pcm); i++ {
			if v := int16(uint16(pcm[i*2]) | uint16(pcm[i*2+1])<<8); v > 8000 {
				hear = float64(i) / 48000
				break
			}
		}
		t.Logf("flash at %.3f s, beep at %.3f s", see, hear)
		if see < 0 || hear < 0 || math.Abs(see-hear) > 0.045 {
			t.Errorf("out of step: flash %.3f, beep %.3f", see, hear)
		}
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".*"))
	if len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// TestMonkey throws random keys and mouse events at the whole app. Whatever
// happens, it must not crash and the timeline must stay sound.
func TestMonkey(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("KLIP_SILENT", "1")
	null, _ := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	old := os.Stdout
	os.Stdout = null
	defer func() { os.Stdout = old }()
	src := filepath.Join(dir, "a.mp4")
	if err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=30:d=5",
		"-f", "lavfi", "-i", "sine=d=5", "-pix_fmt", "yuv420p", src).Run(); err != nil {
		t.Skip("needs ffmpeg")
	}
	real, err := probe(src)
	if err != nil {
		t.Fatal(err)
	}
	keys := strings.Fields("space left right shift+left shift+right up down home end s s x d c v [ ] < > t z Z tab esc i enter m + - f p o e n ctrl+s ? a æ backspace delete ctrl+j")
	for seed := range 12 {
		rnd := rand.New(rand.NewPCG(uint64(seed), 7))
		a := newApp(60+rnd.IntN(160), 24+rnd.IntN(45))
		a.dir, lastDir = dir, dir
		if seed%2 == 0 { // half the runs with real pixels
			a.scr.pixels, a.scr.cw, a.scr.ch, a.view = true, 9, 18, "picture"
		}
		a.added([]Media{real, {Path: "/gone/song.mp3", Name: "song.mp3", Kind: "audio", Dur: 12, HasAudio: true},
			{Path: "/gone/pic.png", Name: "pic.png", Kind: "image", W: 300, H: 900}}, nil)
		for i := range 1500 {
			e := Event{Kind: "key", Key: keys[rnd.IntN(len(keys))]}
			if rnd.IntN(2) == 0 {
				e = Event{Kind: "mouse", Act: strings.Fields("press press drag drag drag release move wheelup wheeldown")[rnd.IntN(9)],
					X: rnd.IntN(a.scr.W+4) - 2, Y: rnd.IntN(a.scr.H), Ctrl: rnd.IntN(5) == 0}
			}
			if m, ok := a.modal.(*ExportModal); ok && (e.Kind == "mouse" || e.Key == "enter" || m.done != "") {
				a.modal = nil
			}
			if i%400 == 399 {
				a.scr.resize(60+rnd.IntN(160), 24+rnd.IntN(45))
			}
			a.handle(e)
			a.tick()
			for more := true; more; {
				select {
				case f := <-a.post:
					f()
				default:
					more = false
				}
			}
			a.draw()
			at := 0
			for _, c := range a.p.Video {
				if c.Start != at || c.Len < minLen || c.In < 0 {
					t.Fatalf("seed %d step %d %v: broken film %+v", seed, i, e, c)
				}
				at += c.Len
			}
			for j, c := range a.p.Audio {
				for _, d := range a.p.Audio[j+1:] {
					if c.Lane == d.Lane && c.Start < d.Start+d.Len && d.Start < c.Start+c.Len {
						t.Fatalf("seed %d step %d %v: sounds overlap", seed, i, e)
					}
				}
			}
		}
		a.halt()
	}
}
