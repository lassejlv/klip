package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type DitherSettings struct {
	Preset, Algorithm, Palette string
	Pixel, Strength            int
	Brightness, Contrast       int
	Invert                     bool
	Custom                     string `json:",omitempty"`
}

var printPresets = []DitherSettings{
	{Preset: "Riso duo", Algorithm: "Floyd–Steinberg", Palette: "Blue & pink", Pixel: 2, Strength: 100},
	{Preset: "Classic", Algorithm: "Atkinson", Palette: "Macintosh", Pixel: 2, Strength: 100, Contrast: 10},
	{Preset: "Blueprint", Algorithm: "Sierra", Palette: "Blueprint", Pixel: 2, Strength: 100},
	{Preset: "Game Boy", Algorithm: "Bayer", Palette: "Game Boy", Pixel: 4, Strength: 100, Contrast: 10},
	{Preset: "Vermilion", Algorithm: "Burkes", Palette: "Red & paper", Pixel: 2, Strength: 100},
	{Preset: "Amber", Algorithm: "Bayer", Palette: "Amber", Pixel: 3, Strength: 100},
}

var inkNames = []string{
	"Blue & pink", "Macintosh", "Blueprint", "Game Boy", "Red & paper", "Amber",
	"Phosphor", "Sepia", "Newsprint", "Forest", "Sunset", "Cobalt", "Mono",
}

var printInks = map[string][]RGB{
	"Blue & pink": {0x1a1b41, 0x2649b2, 0xff4f8b, 0xf7f2e7},
	"Macintosh":   {0x141416, 0xeef0e8},
	"Blueprint":   {0x0b2c5f, 0xf2f7fc},
	"Game Boy":    {0x0f380f, 0x306230, 0x8bac0f, 0x9bbc0f},
	"Red & paper": {0x161618, 0xe03e2d, 0xf4efe6},
	"Amber":       {0x120b03, 0x5c3304, 0xc97a08, 0xffbe3b},
	"Phosphor":    {0x051408, 0x134d21, 0x2fa34b, 0x8bff9c},
	"Sepia":       {0x231710, 0x62432f, 0xad8a68, 0xf4ead8},
	"Newsprint":   {0x1b1917, 0xf3ece0},
	"Forest":      {0x0c221a, 0x245d44, 0x7bc49b, 0xebf7ee},
	"Sunset":      {0x1a102b, 0x5e2450, 0xc94c4c, 0xf29e52, 0xfce5b2},
	"Cobalt":      {0x0f172a, 0x2563eb, 0xf5efe6},
	"Mono":        {0x000000, 0xffffff},
}

var printAlgorithms = []string{"Floyd–Steinberg", "Atkinson", "Bayer", "Sierra", "Sierra lite", "Burkes", "Heckbert", "Nearest"}
var paletteModes = map[string]string{
	"Floyd–Steinberg": "floyd_steinberg", "Atkinson": "atkinson", "Bayer": "bayer:bayer_scale=0",
	"Sierra": "sierra2", "Sierra lite": "sierra2_4a", "Burkes": "burkes", "Heckbert": "heckbert", "Nearest": "0",
}

func parseInks(text string) []RGB {
	parts := strings.Fields(strings.ReplaceAll(text, ",", " "))
	if len(parts) < 2 || len(parts) > 8 {
		return nil
	}
	colors := make([]RGB, len(parts))
	for i, part := range parts {
		hex := strings.TrimPrefix(part, "#")
		v, err := strconv.ParseUint(hex, 16, 24)
		if err != nil || len(hex) != 6 {
			return nil
		}
		colors[i] = RGB(v)
	}
	return colors
}

func (d DitherSettings) colors() []RGB {
	if colors := parseInks(d.Custom); colors != nil {
		return colors
	}
	if colors := printInks[d.Palette]; colors != nil {
		return colors
	}
	return printInks[inkNames[0]]
}

func (d DitherSettings) filters(w, h, id int) string {
	strength := clamp(d.Strength, 0, 100)
	if strength == 0 {
		return "null"
	}
	dot := clamp(d.Pixel, 1, 16)
	var f strings.Builder
	if strength < 100 {
		fmt.Fprintf(&f, "split[base%d][tone%d];[tone%d]", id, id, id)
	}
	if d.Brightness != 0 || d.Contrast != 0 {
		fmt.Fprintf(&f, "eq=brightness=%.3f:contrast=%.3f,", float64(clamp(d.Brightness, -100, 100))/200, 1+float64(clamp(d.Contrast, -100, 100))/100)
	}
	if d.Invert {
		f.WriteString("negate,")
	}
	fmt.Fprintf(&f, "scale=%d:%d:flags=area,format=rgb24[art%d];", max(1, w/dot), max(1, h/dot), id)
	colors := d.colors()
	fmt.Fprintf(&f, "color=c=0x%06x:s=16x16:r=1:d=1,format=rgba", colors[0])
	for i, color := range colors[1:] {
		fmt.Fprintf(&f, ",drawbox=x=%d:y=0:w=1:h=16:c=0x%06x:t=fill", i+1, color)
	}
	mode := paletteModes[d.Algorithm]
	if mode == "" {
		mode = "floyd_steinberg"
	}
	fmt.Fprintf(&f, "[ink%d];[art%d][ink%d]paletteuse=dither=%s,format=rgb24,scale=%d:%d:flags=neighbor,format=rgb24", id, id, id, mode, w, h)
	if strength < 100 {
		fmt.Fprintf(&f, "[print%d];[print%d][base%d]blend=all_opacity=%.2f", id, id, id, float64(strength)/100)
	}
	return f.String()
}

func (d DitherSettings) presetIndex() int {
	return max(0, slices.IndexFunc(printPresets, func(p DitherSettings) bool { return p.Preset == d.Preset }))
}
