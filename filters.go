package main

import (
	"fmt"
	"math"
	"strings"
)

// The preview and the export share these filters, so what you see is what you
// get.

const sdr = "scale=out_primaries=bt709:out_transfer=bt709:out_color_matrix=bt709:intent=perceptual"

var looks = []string{"None", "Mono", "Warm", "Cool", "Faded"}
var quickLooks = append(looks, "Dither")

// pictureFilters is everything that happens to a clip's picture except its
// timing and fades. The frame is w*h afterwards.
func pictureFilters(c *Clip, m *Media, w, h int, export bool) string {
	var f []string
	add := func(format string, a ...any) { f = append(f, fmt.Sprintf(format, a...)) }
	switch c.Rotate {
	case 90:
		add("transpose=1")
	case 180:
		add("hflip,vflip")
	case 270:
		add("transpose=2")
	}
	if c.Flip {
		add("hflip")
	}
	div := ""
	if export {
		div = ":force_divisible_by=2"
	}
	add("setsar=1")
	if c.Fill {
		add("scale=%d:%d:force_original_aspect_ratio=increase%s,crop=%d:%d", w, h, div, w, h)
	} else {
		add("scale=%d:%d:force_original_aspect_ratio=decrease%s,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black", w, h, div, w, h)
	}
	if m.HDR {
		add(sdr)
	}
	if c.Bright != 0 || c.Contrast != 0 || c.Color != 0 {
		add("eq=brightness=%.3f:contrast=%.3f:saturation=%.3f",
			float64(c.Bright)/250, 1+float64(c.Contrast)/125, 1+float64(c.Color)/100)
	}
	switch c.Look {
	case "Mono":
		add("hue=s=0")
	case "Warm":
		add("colorbalance=rs=.06:bs=-.06:rm=.08:bm=-.08:rh=.04:bh=-.05")
	case "Cool":
		add("colorbalance=rs=-.05:bs=.06:rm=-.07:bm=.07:rh=-.03:bh=.04")
	case "Faded":
		add("curves=all='0/0.1 0.5/0.52 1/0.93',eq=saturation=0.72")
	case "Dither":
		if c.Dither.Preset != "" {
			break
		}
		add("hue=s=0,eq=contrast=1.15")
		if export { // big square dots, like the preview
			k := max(2, int(math.Round(float64(min(w, h))/270)))
			add("scale=%d:%d:flags=area,format=gray,format=monob,format=gray,"+
				"scale=%d:%d:flags=neighbor,format=rgb24,"+
				"lutrgb=r='if(gt(val,127),238,12)':g='if(gt(val,127),237,12)':b='if(gt(val,127),233,12)'",
				max(2, w/k), max(2, h/k), w, h)
		}
	}
	if c.Dither.Preset != "" {
		f = append(f, c.Dither.filters(w, h, c.ID))
	}
	return strings.Join(f, ",")
}

// tempo chains atempo, which only takes 0.5 to 2 without artifacts.
func tempo(speed float64) string {
	var f []string
	for speed > 2.001 {
		f = append(f, "atempo=2")
		speed /= 2
	}
	for speed < 0.499 {
		f = append(f, "atempo=0.5")
		speed *= 2
	}
	if math.Abs(speed-1) > 0.001 {
		f = append(f, fmt.Sprintf("atempo=%.4f", speed))
	}
	f = append(f, "aresample=48000")
	return strings.Join(f, ",")
}

func sec(v float64) string { return fmt.Sprintf("%.6f", math.Max(v, 0)) }
