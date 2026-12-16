package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type Format struct {
	Name, Ext string
	Sound     bool // sound only
}

var formats = []Format{
	{"MP4", "mp4", false}, {"MOV ProRes", "mov", false}, {"WebM", "webm", false}, {"GIF", "gif", false},
	{"MP3, sound only", "mp3", true}, {"WAV, sound only", "wav", true},
}

var sizes = []struct {
	Name  string
	Short int
}{{"Source", 0}, {"4K", 2160}, {"1080p", 1080}, {"720p", 720}, {"480p", 480}, {"360p", 360}}

var qualities = []string{"High", "Medium", "Small file"}

type ExportJob struct {
	p       *Project
	span    FrameRange
	format  Format
	short   int
	quality int
	path    string
}

// run renders the film. progress gets 0..1.
func (j *ExportJob) run(ctx context.Context, progress func(float64)) error {
	p := j.p
	p.tidy()
	span := j.span
	if p.total() == 0 {
		return errors.New("the timeline is empty")
	}
	if span == (FrameRange{}) {
		span.To = p.total()
	}
	if !span.valid(p.total()) {
		return errors.New("selection is outside the timeline")
	}
	total := span.To - span.From
	tmp, err := os.MkdirTemp("", "klip")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	staging, err := os.MkdirTemp(filepath.Dir(j.path), ".klip-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	part := filepath.Join(staging, "film."+j.format.Ext)

	// Sound first: the same mixer as the preview, into one raw file.
	sound := filepath.Join(tmp, "mix.f32")
	if j.format.Ext != "gif" {
		f, err := os.Create(sound)
		if err != nil {
			return err
		}
		m := newMixer(ctx, p, span)
		_, err = io.Copy(f, struct{ io.Reader }{m})
		m.close()
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}

	args := []string{"-y", "-v", "error", "-nostdin", "-progress", "pipe:1"}
	inputs := 0
	input := func(a ...string) int {
		args = append(args, a...)
		inputs++
		return inputs - 1
	}
	dur := sec(p.secs(total))
	if j.format.Sound {
		input("-f", "f32le", "-ar", "48000", "-ac", "2", "-i", sound)
		if j.format.Ext == "mp3" {
			args = append(args, "-c:a", "libmp3lame", "-q:a", []string{"0", "2", "5"}[j.quality])
		} else {
			args = append(args, "-c:a", "pcm_s16le")
		}
		args = append(args, part)
		return j.render(ctx, args, part, p.secs(total), progress)
	}

	w, h := p.size(j.short)
	fps := fmt.Sprintf("%d/%d", p.FPSNum, p.FPSDen)
	var g strings.Builder
	var clips int
	for i := range p.Video {
		c := &p.Video[i]
		first, end := max(0, span.From-c.Start), min(c.Len, span.To-c.Start)
		if first >= end {
			continue
		}
		seek := first
		if first < c.FadeIn {
			seek = 0
		}
		seek = min(seek, max(0, c.Len-c.FadeOut))
		m := p.media(c.Media)
		if m == nil {
			return errors.New("a clip has lost its file")
		}
		if _, err := os.Stat(m.Path); err != nil {
			return fmt.Errorf("%s has been moved or deleted", m.Name)
		}
		if m.Kind == "image" {
			n := input("-loop", "1", "-framerate", fps, "-t", sec(p.secs(end-seek)+0.2), "-i", m.file())
			fmt.Fprintf(&g, "[%d:v]setpts=PTS-STARTPTS,", n)
		} else {
			n := input("-ss", sec(c.In+p.secs(seek)*c.Speed), "-t", sec(p.secs(end-seek)*c.Speed+0.3), "-i", m.Path)
			fmt.Fprintf(&g, "[%d:v]setpts=(PTS-STARTPTS)/%.5f,", n, c.Speed)
		}
		// Every clip is exactly as many frames as on the timeline, so picture
		// and sound cannot drift apart.
		fmt.Fprintf(&g, "fps=%s,%s,tpad=stop=-1:stop_mode=clone,trim=end_frame=%d,setpts=PTS-STARTPTS", fps,
			pictureFilters(c, m, w, h, true), end-seek)
		if c.FadeIn > first {
			fmt.Fprintf(&g, ",fade=in:0:%d", c.FadeIn)
		}
		if c.FadeOut > c.Len-end {
			fmt.Fprintf(&g, ",fade=out:%d:%d", max(0, c.Len-c.FadeOut-seek), c.FadeOut)
		}
		if first > seek {
			fmt.Fprintf(&g, ",trim=start_frame=%d,setpts=PTS-STARTPTS", first-seek)
		}
		fmt.Fprintf(&g, ",format=yuv444p,setsar=1[v%d];\n", clips)
		clips++
	}
	if clips == 0 {
		fmt.Fprintf(&g, "color=black:s=%dx%d:r=%s:d=%s,format=yuv444p[film];\n", w, h, fps, dur)
	} else {
		for i := range clips {
			fmt.Fprintf(&g, "[v%d]", i)
		}
		fmt.Fprintf(&g, "concat=n=%d:v=1:a=0[film];\n", clips)
	}
	last := "film"
	for i := range p.Titles {
		c := &p.Titles[i]
		if c.Start >= span.To || c.Start+c.Len <= span.From || strings.TrimSpace(c.Text) == "" {
			continue
		}
		file := filepath.Join(tmp, fmt.Sprintf("title%d.png", i))
		if err := writeTitle(c, w, h, file); err != nil {
			return err
		}
		n := input("-loop", "1", "-framerate", fps, "-t", sec(p.secs(c.Len)), "-i", file)
		fmt.Fprintf(&g, "[%d:v]format=rgba", n)
		if c.FadeIn > 0 {
			fmt.Fprintf(&g, ",fade=in:0:%d:alpha=1", c.FadeIn)
		}
		if c.FadeOut > 0 {
			fmt.Fprintf(&g, ",fade=out:%d:%d:alpha=1", c.Len-c.FadeOut, c.FadeOut)
		}
		fmt.Fprintf(&g, ",trim=start_frame=%d,setpts=PTS-STARTPTS+%d[t%d];\n[%s][t%d]overlay=eof_action=pass:format=auto[o%d];\n",
			max(0, span.From-c.Start), max(0, c.Start-span.From), i, last, i, i)
		last = fmt.Sprintf("o%d", i)
	}
	switch j.format.Ext {
	case "gif":
		fmt.Fprintf(&g, "[%s]fps=15,split[a][b];[a]palettegen=stats_mode=diff[pal];[b][pal]paletteuse=dither=bayer:bayer_scale=3[out]", last)
	case "mov":
		fmt.Fprintf(&g, "[%s]format=yuv422p10le[out]", last)
	default:
		fmt.Fprintf(&g, "[%s]format=yuv420p[out]", last)
	}
	if j.format.Ext != "gif" {
		input("-f", "f32le", "-ar", "48000", "-ac", "2", "-i", sound)
	}
	args = append(args, "-filter_complex", g.String(), "-map", "[out]")
	if j.format.Ext != "gif" {
		args = append(args, "-map", fmt.Sprintf("%d:a", inputs-1), "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709")
	}
	q := j.quality
	switch j.format.Ext {
	case "mp4":
		args = append(args, "-c:v", "libx264", "-preset", "medium", "-crf", []string{"17", "21", "27"}[q],
			"-c:a", "aac", "-b:a", []string{"256k", "192k", "128k"}[q], "-movflags", "+faststart")
	case "mov":
		args = append(args, "-c:v", "prores_ks", "-profile:v", []string{"3", "2", "1"}[q], "-vendor", "apl0", "-c:a", "pcm_s16le")
	case "webm":
		args = append(args, "-c:v", "libvpx-vp9", "-crf", []string{"24", "31", "38"}[q], "-b:v", "0", "-row-mt", "1",
			"-deadline", "good", "-cpu-used", "4", "-c:a", "libopus", "-b:a", "128k")
	}
	args = append(args, "-t", dur, part)
	return j.render(ctx, args, part, p.secs(total), progress)
}

func (j *ExportJob) render(ctx context.Context, args []string, part string, secs float64, progress func(float64)) error {
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	var errs strings.Builder
	cmd.Stderr = &errs
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "out_time_us="); ok {
			if us, err := strconv.ParseFloat(v, 64); err == nil {
				progress(min(1, us/1e6/secs))
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		lines := strings.Split(strings.TrimSpace(errs.String()), "\n")
		return errors.New(lines[len(lines)-1])
	}
	dest, err := os.OpenFile(j.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if err = dest.Close(); err == nil {
		err = os.Rename(part, j.path)
	}
	if err != nil {
		os.Remove(j.path)
	}
	return err
}

// freeName adds a number rather than replacing a file.
func freeName(dir, name, ext string) string {
	p := filepath.Join(dir, name+"."+ext)
	for i := 2; ; i++ {
		if _, err := os.Stat(p); err != nil {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s-%d.%s", name, i, ext))
	}
}
