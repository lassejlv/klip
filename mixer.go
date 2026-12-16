package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"math"
	"os/exec"
	"sync"
	"sync/atomic"
)

const rate = 48000

// Mixer plays every sound on the timeline at once as 32-bit stereo. Playback
// and export both read from it.
type Mixer struct {
	mu     sync.Mutex
	ctx    context.Context
	srcs   []*voice
	pos    int64 // samples since the start of the film
	end    int64
	taken  atomic.Int64 // bytes handed out, for the playback clock
	sum    []float32
	loaded []byte
}

type voice struct {
	path       string
	in, speed  float64
	start, end int64
	fin, fout  int64
	gain       float32
	r          *bufio.Reader
	open, done bool
	stop       func()
}

func newMixer(ctx context.Context, p *Project, span FrameRange) *Mixer {
	at := func(f int) int64 { return int64(math.Round(p.secs(f) * rate)) }
	m := &Mixer{ctx: ctx, pos: at(span.From), end: at(span.To)}
	filmEnd := at(p.total())
	for _, t := range [][]Clip{p.Video, p.Audio} {
		for i := range t {
			c := &t[i]
			src := p.media(c.Media)
			if src == nil || !src.HasAudio || c.Volume == 0 || c.Start+c.Len <= span.From || c.Start >= span.To {
				continue
			}
			m.srcs = append(m.srcs, &voice{
				path: src.Path, in: c.In, speed: c.Speed,
				start: at(c.Start), end: min(at(c.Start+c.Len), filmEnd),
				fin: at(c.FadeIn), fout: at(c.FadeOut), gain: float32(c.Volume) / 100,
			})
		}
	}
	m.openSoon()
	return m
}

// openSoon starts decoders a second before they are needed.
func (m *Mixer) openSoon() {
	for _, v := range m.srcs {
		if v.open || v.start > m.pos+rate || v.end <= m.pos {
			continue
		}
		v.open = true
		skip := float64(max(0, m.pos-v.start)) / rate
		left := float64(v.end-max(m.pos, v.start)) / rate
		ctx, cancel := context.WithCancel(m.ctx)
		cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin",
			"-ss", sec(v.in+skip*v.speed), "-t", sec(left*v.speed+0.1), "-i", v.path,
			"-vn", "-sn", "-af", tempo(v.speed), "-ac", "2", "-ar", "48000", "-f", "f32le", "-")
		out, err := cmd.StdoutPipe()
		if err != nil || cmd.Start() != nil {
			cancel()
			v.done = true
			continue
		}
		v.r = bufio.NewReaderSize(out, 256<<10)
		v.stop = func() { cancel(); cmd.Wait() }
	}
}

func (m *Mixer) Read(b []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pos >= m.end || m.ctx.Err() != nil {
		return 0, io.EOF
	}
	n := int(min(int64(len(b)/8), m.end-m.pos, 4096))
	if n == 0 {
		return 0, nil
	}
	m.openSoon()
	if len(m.sum) < n*2 {
		m.sum, m.loaded = make([]float32, n*2), make([]byte, n*8)
	}
	sum := m.sum[:n*2]
	clear(sum)
	for _, v := range m.srcs {
		lo, hi := max(m.pos, v.start), min(m.pos+int64(n), v.end)
		if lo >= hi || v.done || v.r == nil {
			if v.end <= m.pos && v.stop != nil {
				v.stop()
				v.stop, v.done = nil, true
			}
			continue
		}
		raw := m.loaded[:(hi-lo)*8]
		got, err := io.ReadFull(v.r, raw)
		clear(raw[got:])
		if err != nil {
			v.done = true
		}
		for i := range int(hi - lo) {
			t := lo + int64(i)
			g := v.gain
			if d := t - v.start; d < v.fin {
				g *= float32(d) / float32(v.fin)
			}
			if d := v.end - t; d < v.fout {
				g *= float32(d) / float32(v.fout)
			}
			o := int(lo-m.pos) + i
			sum[o*2] += g * math.Float32frombits(binary.LittleEndian.Uint32(raw[i*8:]))
			sum[o*2+1] += g * math.Float32frombits(binary.LittleEndian.Uint32(raw[i*8+4:]))
		}
	}
	for i, v := range sum {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(soften(v)))
	}
	m.pos += int64(n)
	m.taken.Add(int64(n) * 8)
	return n * 8, nil
}

func (m *Mixer) close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.srcs {
		if v.stop != nil {
			v.stop()
			v.stop = nil
		}
	}
}

// soften bends peaks above 0.9 instead of cutting them off.
func soften(v float32) float32 {
	a := float64(v)
	if s := math.Abs(a); s > 0.9 {
		return float32(math.Copysign(0.9+0.1*math.Tanh((s-0.9)*10/3), a))
	}
	return v
}
