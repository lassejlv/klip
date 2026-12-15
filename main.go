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

Drop files on the window to add them. Press ? inside for all keys.
Exports and projects are saved in the folder you start it from.
`

func main() {
	args := os.Args[1:]
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		fmt.Print(usage)
		return
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			fail("klip needs ffmpeg. Install it with: brew install ffmpeg")
		}
	}
	if len(args) > 0 && args[0] == "export" {
		if len(args) != 3 {
			fail("Use it like this: klip export in.klip out.mp4")
		}
		if err := exportOnly(args[1], args[2]); err != nil {
			fail("Export failed: " + err.Error())
		}
		return
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		fail("Run klip in a terminal")
	}
	var files []string
	for _, f := range args {
		if _, err := os.Stat(f); err != nil {
			fail("No such file: " + f)
		}
		files = append(files, expand(f)...)
	}
	if err := edit(files); err != nil {
		fail(err.Error())
	}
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
	if _, err := os.Stat(out); err == nil {
		return errors.New(out + " already exists")
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(out)), ".")
	for _, f := range formats {
		if f.Ext == ext {
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			j := &ExportJob{p: p, format: f, path: out}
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

func edit(files []string) (err error) {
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
	a.arrange()
	left := false // there is an unfinished film from last time
	if p, err := loadProject(autosavePath()); err == nil && len(p.Media) > 0 {
		left = true
		if len(files) == 0 {
			a.open(autosavePath())
			a.say("Picked up where you left off, n starts a new film")
		}
	}
	if len(files) > 0 {
		if left && !strings.EqualFold(filepath.Ext(files[0]), ".klip") { // keep the old one, do not write over it
			os.Rename(autosavePath(), filepath.Join(filepath.Dir(autosavePath()), time.Now().Format("2006-01-02 150405")+".klip"))
		}
		a.addFiles(files)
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
