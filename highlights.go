package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

func (h Highlight) validate(total int) error {
	if strings.TrimSpace(h.Name) == "" || strings.ContainsAny(h.Name, `/\`) || strings.IndexFunc(h.Name, unicode.IsControl) >= 0 {
		return errors.New("use a highlight name without slashes or control characters")
	}
	if !h.valid(total) {
		return fmt.Errorf("%q is outside the timeline", h.Name)
	}
	return nil
}

func highlightKey(name string) string {
	return strings.ToLower(norm.NFC.String(name))
}

func exportHighlights(path, dir string) error {
	p, err := loadProject(path)
	if err != nil {
		return err
	}
	if len(p.Highlights) == 0 {
		return errors.New("no highlights saved; press b in the editor to name a selection")
	}
	names := make(map[string]bool)
	total := p.total()
	for _, h := range p.Highlights {
		if err := h.validate(total); err != nil {
			return err
		}
		key := highlightKey(h.Name)
		if names[key] {
			return fmt.Errorf("duplicate highlight name %q", h.Name)
		}
		names[key] = true
		if err := checkOutput(filepath.Join(dir, h.Name+".mp4")); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, h := range p.Highlights {
		if err := exportFile(p, h.FrameRange, filepath.Join(dir, h.Name+".mp4")); err != nil {
			return fmt.Errorf("%s: %w", h.Name, err)
		}
	}
	return nil
}

func (a *App) bookmark() {
	if a.p.Selection.To == 0 {
		a.say("Set the start and end with I and O first")
		return
	}
	a.halt()
	a.modal = newTextModal("Name this highlight", "", "Saved with the project. Press B to see all highlights.", func(name string) {
		h := Highlight{strings.TrimSpace(name), a.p.Selection}
		if err := h.validate(a.p.total()); err != nil {
			a.bad("%v", err)
			return
		}
		for _, saved := range a.p.Highlights {
			if highlightKey(saved.Name) == highlightKey(h.Name) {
				a.bad("A highlight named %s already exists", saved.Name)
				return
			}
		}
		a.edit("", func() { a.p.Highlights = append(a.p.Highlights, h) })
		a.say("Saved %s, B shows all highlights", h.Name)
	})
}

type HighlightsModal struct{ at int }

func (m *HighlightsModal) paste(*App, string) {}

func (m *HighlightsModal) key(a *App, k string) {
	list := a.p.Highlights
	if len(list) == 0 || k == "esc" {
		a.modal = nil
		return
	}
	m.at = min(m.at, len(list)-1)
	switch k {
	case "up":
		m.at = max(0, m.at-1)
	case "down":
		m.at = min(len(list)-1, m.at+1)
	case "enter":
		h := list[m.at]
		a.modal = nil
		if err := h.validate(a.p.total()); err != nil {
			a.bad("%v", err)
			return
		}
		a.edit("", func() { a.p.Selection = h.FrameRange })
		a.seek(h.From)
		a.say("Selected %s", h.Name)
	case "x", "delete":
		a.edit("", func() { a.p.Highlights = slices.Delete(list, m.at, m.at+1) })
		if len(a.p.Highlights) == 0 {
			a.modal = nil
		}
		m.at = max(0, min(m.at, len(a.p.Highlights)-1))
	}
}

func (m *HighlightsModal) draw(a *App) {
	list := a.p.Highlights
	r := a.sheet(64, len(list)+6, "Highlights")
	rows := max(1, r.h-6)
	first := max(0, m.at-rows+1)
	for i := first; i < min(len(list), first+rows); i++ {
		h := list[i]
		y := r.y + 3 + i - first
		if i == m.at || a.hover(r.x+1, y, r.w-2, 1) {
			a.chip(r.x+1, y, r.w-2, 1, cPop)
		}
		times := clockFine(a.p.secs(h.From)) + " – " + clockFine(a.p.secs(h.To))
		if !h.valid(a.p.total()) {
			times = "Outside timeline"
		}
		a.scr.text(r.x+3, y, cut(h.Name, r.w-8-textWidth(times)), cText)
		a.scr.textRight(r.x+r.w-3, y, times, cMuted)
		a.region(r.x+1, y, r.w-2, 1, func(Event) {
			m.at = i
			m.key(a, "enter")
		})
	}
	x := a.button(r.x+2, r.y+r.h-2, "enter", "Select", func() { m.key(a, "enter") })
	x = a.button(x, r.y+r.h-2, "x", "Delete", func() { m.key(a, "x") })
	a.button(x, r.y+r.h-2, "esc", "Close", func() { a.modal = nil })
}
