// Klip is a video editor in the terminal.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
)

const usage = `Klip, a video editor in the terminal

  klip                          continue where you left off
  klip beach.mov song.mp3 ...   start a new film with these files
  klip holiday.klip             open a project
  klip export in.klip out.mp4   export without opening the editor
  klip export in.klip --highlights clips/   save each named range as an MP4
  klip cut demo.mov --from 1:12 --to 1:24 [-o highlight.mp4]
  klip dither [file]            open Dither Studio in the terminal editor
  klip dither --web [file]      open the browser still-image studio

Drop files on the window to add them. Press ? inside for all keys.
Exports and projects are saved in the folder you start it from.
`

func main() {
	args := os.Args[1:]
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		fmt.Print(usage)
		return
	}
	if len(args) >= 2 && args[0] == "cut" && (args[1] == "-h" || args[1] == "--help") {
		fmt.Println(cutUsage)
		return
	}
	if len(args) > 0 && args[0] == "dither" {
		if err := runStudio(args[1:]); err != nil {
			fail(err.Error())
		}
		return
	}
	if err := requireFFmpeg(); err != nil {
		fail(err.Error())
	}
	if len(args) > 0 && args[0] == "cut" {
		if err := runCut(args[1:]); err != nil {
			fail(err.Error())
		}
		return
	}
	if len(args) > 0 && args[0] == "export" {
		if len(args) == 4 && args[2] == "--highlights" {
			if err := exportHighlights(args[1], args[3]); err != nil {
				fail("Export failed: " + err.Error())
			}
			return
		}
		if len(args) != 3 || args[2] == "--highlights" {
			fail("Use: klip export in.klip out.mp4 or klip export in.klip --highlights clips/")
		}
		if err := exportOnly(args[1], args[2]); err != nil {
			fail("Export failed: " + err.Error())
		}
		return
	}
	if err := openEditor(args, false); err != nil {
		fail(err.Error())
	}
}

func requireFFmpeg() error {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			return errors.New("klip needs ffmpeg. Install it with: brew install ffmpeg")
		}
	}
	return nil
}

func openEditor(args []string, dither bool) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("Run klip in a terminal")
	}
	var files []string
	for _, f := range args {
		if _, err := os.Stat(f); err != nil {
			return errors.New("No such file: " + f)
		}
		files = append(files, expand(f)...)
	}
	return edit(files, nil, dither)
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}

func exportOnly(in, out string) error {
	p, err := loadProject(in)
	if err != nil {
		return err
	}
	return exportFile(p, FrameRange{}, out)
}

func exportFile(p *Project, span FrameRange, out string) error {
	if err := checkOutput(out); err != nil {
		return err
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(out)), ".")
	for _, f := range formats {
		if f.Ext == ext {
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			j := &ExportJob{p: p, span: span, format: f, path: out}
			err := j.run(ctx, func(v float64) { fmt.Printf("\rExporting %d%%", int(v*100)) })
			fmt.Print("\r\x1b[K")
			if err == nil {
				fmt.Println("Saved " + out)
			}
			return err
		}
	}
	return errors.New("the file must end in .mp4, .mov, .webm, .gif, .mp3 or .wav")
}

func edit(files []string, initial *Project, dither bool) (err error) {
	t, err := openTerminal()
	if err != nil {
		return err
	}
	defer func() {
		r := recover()
		t.close()
		if r != nil {
			fmt.Fprintf(os.Stderr, "klip crashed: %v\n%s\nYour film is safe in %s\n", r, debug.Stack(), short(autosavePath()))
			os.Exit(2)
		}
	}()

	a := newApp(termSize())
	a.wantDither = dither
	a.arrange()
	left := false // there is an unfinished film from last time
	if p, err := loadProject(autosavePath()); err == nil && len(p.Media) > 0 {
		left = true
		if len(files) == 0 && initial == nil {
			a.open(autosavePath())
			a.say("Picked up where you left off, n starts a new film")
		}
	}
	if left && (initial != nil || len(files) > 0 && !strings.EqualFold(filepath.Ext(files[0]), ".klip")) {
		backup := freeName(filepath.Dir(autosavePath()), time.Now().Format("2006-01-02 150405"), "klip")
		if err := os.Rename(autosavePath(), backup); err != nil {
			return err
		}
	}
	if initial != nil {
		a.p, a.head, a.sel = initial, initial.Selection.From, initial.Video[0].ID
		a.changed()
	} else if len(files) > 0 {
		a.addFiles(files)
	} else if a.wantDither {
		a.modal = newBrowser(a.dir)
	}

	a.asking = time.Now()
	askGraphics()
	events := make(chan Event, 256)
	go readInput(events)
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, syscall.SIGWINCH, syscall.SIGTERM, syscall.SIGHUP, os.Interrupt)
	tick := time.NewTicker(time.Second / 60)
	defer tick.Stop()

	for !a.quit {
		if a.redraw && (a.asking.IsZero() || time.Since(a.asking) > 300*time.Millisecond) {
			a.redraw = false
			a.draw()
		}
		select {
		case e := <-events:
			a.handle(e)
			for more := true; more && !a.quit; { // take everything that is waiting, then draw once
				select {
				case e := <-events:
					a.handle(e)
				default:
					more = false
				}
			}
		case f := <-a.post:
			f()
		case s := <-sig:
			if s == syscall.SIGWINCH {
				a.handle(Event{Kind: "resize"})
			} else {
				a.quit = true
			}
		case <-tick.C:
			a.tick()
		}
	}
	a.halt()
	if a.studio != nil {
		a.studio.cancel()
	}
	if a.job != nil {
		a.job.cancel()
		time.Sleep(100 * time.Millisecond)
	}
	if a.unsaved {
		a.store()
	}
	for _, as := range a.assets {
		if as.cancel != nil {
			as.cancel()
		}
	}
	return nil
}
