package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/term"
)

const cutUsage = `klip cut video.mov --from 1:12 --to 1:24 [-o highlight.mp4]

Use seconds, M:SS or H:MM:SS, optionally with fractional seconds.
The first frame is included and the end is excluded.
Omit -o to loop and adjust the selection in the editor.`

var timestamp = regexp.MustCompile(`^[0-9]+(:[0-5][0-9]){0,2}(\.[0-9]+)?$`)

func parseTime(s string) (float64, error) {
	if !timestamp.MatchString(s) {
		return 0, fmt.Errorf("invalid time %q: use seconds, M:SS or H:MM:SS", s)
	}
	var seconds float64
	for part := range strings.SplitSeq(s, ":") {
		v, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return 0, err
		}
		seconds = seconds*60 + v
	}
	return seconds, nil
}

func runCut(args []string) error {
	if len(args) == 0 {
		return errors.New(cutUsage)
	}
	flags := flag.NewFlagSet("cut", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	from := flags.String("from", "", "start time")
	to := flags.String("to", "", "end time")
	out := flags.String("o", "", "output file")
	if err := flags.Parse(args[1:]); err != nil {
		return fmt.Errorf("%w\n%s", err, cutUsage)
	}
	if flags.NArg() != 0 || *from == "" || *to == "" {
		return errors.New(cutUsage)
	}
	start, err := parseTime(*from)
	if err != nil {
		return err
	}
	end, err := parseTime(*to)
	if err != nil {
		return err
	}
	if start >= end {
		return errors.New("--to must be later than --from")
	}
	path, err := filepath.Abs(args[0])
	if err != nil {
		return err
	}
	m, err := probe(path)
	if err != nil {
		return err
	}
	if m.Kind != "video" {
		return errors.New("cut needs a video file")
	}
	if end > m.Dur {
		return fmt.Errorf("--to is past the end of %s (%s)", m.Name, clockFine(m.Dur))
	}
	p := newProject()
	p.adopt(&m)
	m.ID = p.id()
	p.Media = []Media{m}
	p.Video = []Clip{p.newClip(&m)}
	p.Selection = FrameRange{p.frames(start), p.frames(end)}
	if !p.Selection.valid(p.total()) {
		return errors.New("select at least one frame")
	}
	if *out != "" {
		return exportFile(p, p.Selection, *out)
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("use -o to save the cut, or run in a terminal to adjust it")
	}
	return edit(nil, p, false)
}

func checkOutput(path string) error {
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (a *App) markRange(key string) {
	r := a.p.selection()
	switch key {
	case "I":
		r.From = a.head
		if r.From >= r.To {
			r.To = a.p.total()
		}
	case "O":
		r.To = a.head
		if r.To <= r.From {
			r.From = 0
		}
	case "1":
		r.From--
	case "2":
		r.From++
	case "3":
		r.To--
	case "4":
		r.To++
	}
	if !r.valid(a.p.total()) {
		a.bad("Select at least one frame inside the film")
		return
	}
	a.halt()
	a.edit("range-"+key, func() { a.p.Selection = r })
	if key == "1" || key == "2" {
		a.seek(r.From)
	} else if key == "3" || key == "4" {
		a.seek(r.To - 1)
	}
}
