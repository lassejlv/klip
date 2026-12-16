package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestStudioEdit(t *testing.T) {
	a := newApp(80, 24)
	a.p = film(30, 45)
	a.p.Selection = FrameRange{5, 15}
	a.sel = a.p.Video[1].ID
	saved := a.p.clone()
	keys := func(keys ...string) {
		for _, key := range keys {
			a.handle(Event{Kind: "key", Key: key})
		}
	}
	keys("D", "4", "down", "right", "end")
	if a.studio == nil || a.head != 74 || !reflect.DeepEqual(saved, a.p) {
		t.Fatal("the draft must preview the selected clip without changing the project")
	}
	keys("tab")
	if a.studio.preview().Dither.Preset != "" {
		t.Fatal("original preview still has the effect")
	}
	keys("esc")
	if a.studio != nil || len(a.undo) != 0 || !reflect.DeepEqual(saved, a.p) {
		t.Fatal("cancel committed the draft")
	}
	keys("D", "4", "down", "right", "c", "ctrl+u")
	a.handle(Event{Kind: "paste", Text: "#101010, #ff0077 #f5f5f5"})
	keys("enter", "enter")
	style := a.p.Video[1].Dither
	if style.Preset != "Game Boy" || style.Algorithm != "Sierra" || !reflect.DeepEqual(style.colors(), []RGB{0x101010, 0xff0077, 0xf5f5f5}) {
		t.Fatalf("lost adjustments: %+v", style)
	}
	if a.p.Video[0].Dither.Preset != "" || a.p.Selection != saved.Selection {
		t.Fatal("another clip or the export selection changed")
	}
	keys("z")
	if !reflect.DeepEqual(saved, a.p) {
		t.Fatal("undo didn't restore the original project")
	}
	keys("Z")
	a.path = filepath.Join(t.TempDir(), "ink.klip")
	keys("ctrl+s")
	a.open(a.path)
	a.sel = a.p.Video[1].ID
	keys("D")
	if a.studio.draft != style {
		t.Fatal("reopening the project lost the clip's settings")
	}
	keys("x")
	if a.p.Video[1].Dither != (DitherSettings{}) {
		t.Fatal("remove didn't clear the effect")
	}
}

func TestStudioVideo(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil || testing.Short() {
		t.Skip("needs ffmpeg")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "moving.mp4")
	if log, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x96:r=30:d=2",
		"-f", "lavfi", "-i", "sine=frequency=660:duration=2", "-pix_fmt", "yuv420p", path).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, log)
	}
	media, err := probe(path)
	if err != nil {
		t.Fatal(err)
	}
	p := newProject()
	media.ID = p.id()
	p.Media = []Media{media}
	for i, preset := range printPresets {
		c := p.newClip(&media)
		c.In, c.Len, c.Dither = p.secs(i*10), 10, preset
		if i == 0 {
			c.Dither.Custom = "#000000 #00ff00"
		}
		if i == 1 {
			c.Dither.Strength = 60
		}
		p.insertVideo(c, i)
	}
	p.tidy()
	frame, err := exec.Command("ffmpeg", "-v", "error", "-i", path, "-vf", pictureFilters(&p.Video[0], &media, 160, 96, true),
		"-frames:v", "1", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
	if err != nil || len(frame) != 160*96*3 {
		t.Fatalf("preview: %v, %d bytes", err, len(frame))
	}
	for i := 0; i < len(frame); i += 3 {
		if frame[i] != 0 || frame[i+2] != 0 || frame[i+1] != 0 && frame[i+1] != 255 {
			t.Fatalf("unexpected ink %v", frame[i:i+3])
		}
	}
	j := ExportJob{p: p, format: formats[0], path: filepath.Join(dir, "prints.mp4")}
	if err := j.run(context.Background(), func(float64) {}); err != nil {
		t.Fatal(err)
	}
	out, err := probe(j.path)
	if err != nil || !out.HasAudio || out.Dur != 2 {
		t.Fatalf("export: %+v, %v", out, err)
	}
	frames, err := exec.Command("ffmpeg", "-v", "error", "-i", j.path, "-vf", "scale=1:1", "-pix_fmt", "rgb24", "-f", "rawvideo", "-").Output()
	if err != nil || len(frames) != 60*3 {
		t.Fatalf("wanted 60 frames, got %d: %v", len(frames)/3, err)
	}
	for i := 0; i < 10*3; i += 3 {
		if frames[i] > 10 || frames[i+2] > 10 || frames[i+1] < 20 {
			t.Fatalf("frame %d did not use green ink: %v", i/3, frames[i:i+3])
		}
	}
	if frames[15*3] < 20 {
		t.Fatal("custom ink leaked into the following clip")
	}
}
