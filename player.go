package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/ebitengine/oto/v3"
)

type Frame struct {
	at  int // timeline frame
	pix []byte
}

// Player decodes the film from one frame onwards and keeps picture and sound
// together. The sound card is the clock.
type Player struct {
	p      *Project
	px     bool // real pixels: looks are drawn as in the export
	from   int
	frames chan Frame
	next   *Frame
	cancel context.CancelFunc
	mixer  *Mixer
	out    *oto.Player
	began  time.Time
	going  bool
	asked  time.Time
}

var soundCard = sync.OnceValue(func() *oto.Context {
	if os.Getenv("KLIP_SILENT") != "" {
		return nil
	}
	c, ready, err := oto.NewContext(&oto.NewContextOptions{
		SampleRate: rate, ChannelCount: 2, Format: oto.FormatFloat32LE, BufferSize: 40 * time.Millisecond})
	if err != nil {
		return nil
	}
	select {
	case <-ready:
		return c
	case <-time.After(3 * time.Second):
		return nil
	}
})

func play(p *Project, from, w, h int, px bool) *Player {
	ctx, cancel := context.WithCancel(context.Background())
	pl := &Player{p: p, px: px, from: from, frames: make(chan Frame, 10), cancel: cancel, asked: time.Now()}
	go pl.decode(ctx, w, h)
	pl.mixer = newMixer(ctx, p, FrameRange{from, p.selection().To})
	if card := soundCard(); card != nil {
		pl.out = card.NewPlayer(pl.mixer)
		pl.out.SetBufferSize(rate * 8 / 5) // 0.2 s
	}
	return pl
}

// previewStep shows every second frame of 50 and 60 fps films.
func previewStep(p *Project) int { return max(1, int(math.Ceil(p.fps()/31))) }

type decoder struct {
	r    *bufio.Reader
	stop func()
}

func openDecoder(ctx context.Context, p *Project, c *Clip, off, w, h int, px bool) *decoder {
	m := p.media(c.Media)
	if m == nil {
		return nil
	}
	args := []string{"-v", "error", "-nostdin"}
	vf := fmt.Sprintf("setpts=(PTS-STARTPTS)/%.5f,fps=%d/%d,", c.Speed, p.FPSNum, p.FPSDen*previewStep(p))
	if m.Kind == "image" {
		args = append(args, "-i", m.file(), "-frames:v", "1")
		vf = ""
	} else {
		args = append(args, "-ss", sec(c.In+p.secs(off)*c.Speed), "-t", sec(p.secs(c.Len-off)*c.Speed+0.3), "-i", m.Path)
	}
	args = append(args, "-an", "-sn", "-vf", vf+pictureFilters(c, m, w, h, px), "-pix_fmt", "rgb24", "-f", "rawvideo", "-")
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		cancel()
		return nil
	}
	return &decoder{bufio.NewReaderSize(out, w*h*3), func() { cancel(); cmd.Wait() }}
}

func (pl *Player) decode(ctx context.Context, w, h int) {
	defer close(pl.frames)
	i := pl.p.videoAt(pl.from)
	if i < 0 {
		return
	}
	step := previewStep(pl.p)
	off := pl.from - pl.p.Video[i].Start
	cur := openDecoder(ctx, pl.p, &pl.p.Video[i], off, w, h, pl.px)
	for ; i < len(pl.p.Video) && ctx.Err() == nil; i++ {
		c := &pl.p.Video[i]
		var next *decoder // already running when this clip ends, so cuts are clean
		if i+1 < len(pl.p.Video) {
			next = openDecoder(ctx, pl.p, &pl.p.Video[i+1], 0, w, h, pl.px)
		}
		for at := c.Start + off; cur != nil && at < c.Start+c.Len; at += step {
			b := make([]byte, w*h*3)
			if _, err := io.ReadFull(cur.r, b); err != nil {
				break
			}
			select {
			case pl.frames <- Frame{at, b}:
			case <-ctx.Done():
			}
			if ctx.Err() != nil {
				break
			}
		}
		if cur != nil {
			cur.stop()
		}
		cur, off = next, 0
	}
	if cur != nil {
		cur.stop()
	}
}

// now is the frame to show. It first starts the clock when a picture is ready.
func (pl *Player) now() int {
	if !pl.going {
		if pl.next == nil {
			select {
			case f, ok := <-pl.frames:
				if ok {
					pl.next = &f
				} else if len(pl.p.Video) > 0 && time.Since(pl.asked) < time.Second {
					return pl.from
				}
			default:
				if len(pl.p.Video) > 0 && time.Since(pl.asked) < 2*time.Second {
					return pl.from
				}
			}
		}
		pl.going = true
		pl.began = time.Now()
		if pl.out != nil {
			pl.out.Play()
		}
	}
	t := time.Since(pl.began).Seconds()
	if pl.out != nil && pl.out.IsPlaying() && t > 0.3 {
		heard := float64(pl.mixer.taken.Load()-int64(pl.out.BufferedSize()))/8/rate - 0.04
		if d := t - heard; math.Abs(d) > 0.5 { // the sound was held up: follow it
			pl.began = pl.began.Add(time.Duration(d * float64(time.Second)))
		} else if math.Abs(d) > 0.03 {
			pl.began = pl.began.Add(time.Duration(d * 0.05 * float64(time.Second)))
		}
		t = time.Since(pl.began).Seconds()
	}
	return pl.from + int(t*pl.p.fps())
}

// frame returns the newest decoded picture that is due, or nil.
func (pl *Player) frame(now int) ([]byte, int) {
	var pix []byte
	at := 0
	for {
		if pl.next == nil {
			select {
			case f, ok := <-pl.frames:
				if !ok {
					return pix, at
				}
				pl.next = &f
			default:
				return pix, at
			}
		}
		if pl.next.at > now {
			return pix, at
		}
		pix, at, pl.next = pl.next.pix, pl.next.at, nil
	}
}

func (pl *Player) stop() {
	pl.cancel()
	if pl.out != nil {
		pl.out.Close()
	}
	go pl.mixer.close()
}

// Grabber fetches single frames while you scrub. Only the newest wish counts.
type Grabber struct {
	mu    sync.Mutex
	want  *grab
	wake  chan struct{}
	cache map[string][]byte
	order []string
	held  int // bytes in the cache
	done  func()
}

type grab struct {
	key  string
	args [][]string // tried in order
	size int
}

func newGrabber(done func()) *Grabber {
	g := &Grabber{wake: make(chan struct{}, 1), cache: map[string][]byte{}, done: done}
	go g.loop()
	return g
}

// get returns the frame at t seconds into the source, or nil while it is
// being fetched.
func (g *Grabber) get(p *Project, c *Clip, t float64, w, h int, px bool) ([]byte, string) {
	m := p.media(c.Media)
	if m == nil || w < 2 || h < 2 {
		return nil, ""
	}
	if m.Kind == "image" {
		t = 0
	}
	vf := pictureFilters(c, m, w, h, px)
	key := fmt.Sprintf("%s|%.3f|%s", m.Path, t, vf)
	g.mu.Lock()
	defer g.mu.Unlock()
	if b, ok := g.cache[key]; ok {
		return b, key
	}
	args := func(t float64) []string {
		a := []string{"-v", "error", "-nostdin"}
		if m.Kind != "image" {
			a = append(a, "-ss", sec(t))
		}
		return append(a, "-i", m.file(), "-frames:v", "1", "-an", "-sn", "-vf", vf, "-pix_fmt", "rgb24", "-f", "rawvideo", "-")
	}
	g.want = &grab{key, [][]string{args(t), args(math.Max(0, t-0.15))}, w * h * 3}
	select {
	case g.wake <- struct{}{}:
	default:
	}
	return nil, key
}

func (g *Grabber) loop() {
	for range g.wake {
		for {
			g.mu.Lock()
			w := g.want
			g.want = nil
			g.mu.Unlock()
			if w == nil {
				break
			}
			for _, a := range w.args {
				b, _ := exec.Command("ffmpeg", a...).Output()
				if len(b) < w.size {
					continue // past the last frame: step back a little
				}
				g.mu.Lock()
				g.cache[w.key] = b[:w.size]
				g.order = append(g.order, w.key)
				g.held += w.size
				for g.held > 200<<20 && len(g.order) > 1 {
					g.held -= len(g.cache[g.order[0]])
					delete(g.cache, g.order[0])
					g.order = g.order[1:]
				}
				g.mu.Unlock()
				break
			}
			g.done()
		}
	}
}
