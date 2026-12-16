package main

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCut(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil || testing.Short() {
		t.Skip("needs ffmpeg")
	}
	dir := t.TempDir()
	src, out := filepath.Join(dir, "demo.mov"), filepath.Join(dir, "highlight.mp4")
	ffmpeg := func(args ...string) []byte {
		t.Helper()
		b, err := exec.Command("ffmpeg", append([]string{"-v", "error"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		return b
	}
	ffmpeg("-f", "lavfi", "-i", "color=black:s=96x64:r=30:d=4,drawbox=c=white:t=fill:enable='between(t,2,2.2)'",
		"-f", "lavfi", "-i", "aevalsrc='if(between(t,2,2.2),0.8*sin(2*PI*1000*t),0)':s=48000:d=4",
		"-c:v", "libx264", "-c:a", "pcm_s16le", src)
	args := []string{src, "--from", "0:01.5", "--to", "3", "-o", out}
	if err := runCut(args); err != nil {
		t.Fatal(err)
	}
	frames := ffmpeg("-i", out, "-vf", "scale=1:1", "-pix_fmt", "gray", "-f", "rawvideo", "-")
	flash := -1
	for i, luminance := range frames {
		if luminance > 190 {
			flash = i
			break
		}
	}
	if len(frames) != 45 || flash != 15 {
		t.Fatalf("expected 45 frames with a flash at frame 15, got %v", frames)
	}
	pcm := ffmpeg("-i", out, "-ac", "1", "-ar", "48000", "-f", "s16le", "-")
	beep := -1
	for i := 0; i+1 < len(pcm); i += 2 {
		if int16(binary.LittleEndian.Uint16(pcm[i:])) > 8000 {
			beep = i / 2
			break
		}
	}
	if abs(beep-24000) >= 1600 {
		t.Fatalf("beep at sample %d, expected it within one frame of the flash", beep)
	}
	if err := runCut(args); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected overwrite protection, got %v", err)
	}
	for _, times := range [][2]string{{"2", "1"}, {"1", "1"}, {"1", "1.001"}, {"0", "4.1"}, {"0:60", "2"}, {"NaN", "3"}, {"-1", "3"}} {
		if err := runCut([]string{src, "--from", times[0], "--to", times[1], "-o", filepath.Join(dir, "bad.mp4")}); err == nil {
			t.Errorf("accepted invalid cut %v", times)
		}
	}
}

func TestHighlights(t *testing.T) {
	dir := t.TempDir()
	a := newApp(100, 30)
	a.p = film(120)
	a.path = filepath.Join(dir, "demo.klip")
	keys := func(keys ...string) {
		for _, k := range keys {
			a.handle(Event{Kind: "key", Key: k})
		}
	}
	a.seek(30)
	keys("I")
	a.seek(90)
	keys("O", "b", "a", "enter", "2", "3", "b", "b", "enter", "ctrl+s")
	a.open(a.path)
	if len(a.p.Highlights) != 2 || a.p.Selection != (FrameRange{31, 89}) || a.p.total() != 120 {
		t.Fatalf("unexpected saved ranges: %+v", a.p)
	}
	keys("B", "enter")
	if a.head != 30 || a.p.Selection != (FrameRange{30, 90}) {
		t.Fatal("selecting the first highlight did not restore its range")
	}
	keys("esc", "B", "x", "esc", "z")
	if len(a.p.Highlights) != 2 || a.p.Highlights[0].Name != "a" || a.p.selection() != (FrameRange{0, 120}) {
		t.Fatal("clearing the selection or undoing a deletion changed the saved highlights")
	}
	if err := os.WriteFile(filepath.Join(dir, "b.mp4"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := exportHighlights(a.path, dir); err == nil || !strings.Contains(err.Error(), "b.mp4 already exists") {
		t.Fatalf("expected the second output to fail preflight, got %v", err)
	}
}
