package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/unicode/norm"
)

var titleFont = sync.OnceValue(func() *opentype.Font {
	if b, err := os.ReadFile("/System/Library/Fonts/HelveticaNeue.ttc"); err == nil {
		if c, err := opentype.ParseCollection(b); err == nil {
			for i := range c.NumFonts() {
				f, err := c.Font(i)
				if err != nil {
					continue
				}
				if n, _ := f.Name(nil, sfnt.NameIDFull); n == "Helvetica Neue Medium" {
					return f
				}
			}
		}
	}
	f, _ := opentype.Parse(gomedium.TTF)
	return f
})

var inks = []string{"White", "Black", "Yellow", "Red", "Teal"}

var inkColor = map[string]RGB{"White": 0xffffff, "Black": 0x101010, "Yellow": 0xffd84d, "Red": 0xf0524a, "Teal": 0x6cc7c7}

var places = []string{"Top", "Middle", "Bottom"}

// letters draws the text of a title on an empty w*h canvas, and returns the
// box around it.
func letters(c *Clip, w, h int) (*image.Alpha, image.Rectangle) {
	img := image.NewAlpha(image.Rect(0, 0, w, h))
	size := float64(min(w, h)) * float64(c.Size) / 100
	face, err := opentype.NewFace(titleFont(), &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return img, image.Rectangle{}
	}
	defer face.Close()
	var lines []string
	for _, par := range strings.Split(norm.NFC.String(c.Text), "\n") {
		line := ""
		for _, word := range strings.Fields(par) {
			next := strings.TrimSpace(line + " " + word)
			if line != "" && font.MeasureString(face, next).Ceil() > w*86/100 {
				lines = append(lines, line)
				next = word
			}
			line = next
		}
		lines = append(lines, line)
	}
	step := size * 1.16
	block := step * float64(len(lines))
	edge := float64(h) * 0.07
	top := (float64(h) - block) / 2
	switch c.Pos {
	case "Top":
		top = edge
	case "Bottom":
		top = float64(h) - edge - block
	}
	box := image.Rectangle{}
	for i, l := range lines {
		adv := font.MeasureString(face, l).Ceil()
		x, base := (w-adv)/2, int(math.Round(top+step*float64(i)+size*0.9))
		d := font.Drawer{Dst: img, Src: image.Opaque, Face: face, Dot: fixed.P(x, base)}
		d.DrawString(l)
		box = box.Union(image.Rect(x, base-int(size*0.9), x+adv, base+int(size*0.26)))
	}
	return img, box
}

// titleMask is the title for the dithered preview: exact dots, no grey.
func titleMask(c *Clip, w, h int) *Mask {
	a, box := letters(c, w, h)
	m := &Mask{dots: make([]uint8, w*h), ink: inkColor[c.Ink]}
	on := func(x, y int) bool { return x >= 0 && y >= 0 && x < w && y < h && a.Pix[y*a.Stride+x] > 100 }
	if c.Backed {
		box = box.Inset(-max(1, min(w, h)/40))
	}
	for y := range h {
		for x := range w {
			switch {
			case on(x, y):
				m.dots[y*w+x] = 1
			case on(x-1, y), on(x+1, y), on(x, y-1), on(x, y+1), on(x-1, y-1), on(x+1, y+1), on(x+1, y-1), on(x-1, y+1):
				m.dots[y*w+x] = 2
			case c.Backed && image.Pt(x, y).In(box):
				m.dots[y*w+x] = 2
			}
		}
	}
	return m
}

// titlePicture is the title as a transparent picture.
func titlePicture(c *Clip, w, h int) *image.NRGBA {
	a, box := letters(c, w, h)
	out := image.NewNRGBA(a.Bounds())
	short := min(w, h)
	if c.Backed {
		draw.Draw(out, box.Inset(-short/40), image.NewUniform(color.NRGBA{12, 12, 12, 200}), image.Point{}, draw.Src)
	} else if c.Ink != "Black" {
		sh := blur(a, max(1, short/140))
		for i, v := range sh.Pix { // soft shadow, so light text reads on light pictures
			out.Pix[i*4+3] = uint8(int(v) * 150 / 255)
		}
	}
	r, g, b := inkColor[c.Ink].parts()
	draw.DrawMask(out, out.Bounds(), image.NewUniform(color.NRGBA{uint8(r), uint8(g), uint8(b), 255}), image.Point{},
		a, image.Point{}, draw.Over)
	return out
}

// writeTitle saves the title for the export.
func writeTitle(c *Clip, w, h int, path string) error {
	out := titlePicture(c, w, h)
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, out); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// blur is two passes of a box blur in each direction.
func blur(a *image.Alpha, r int) *image.Alpha {
	w, h := a.Rect.Dx(), a.Rect.Dy()
	src, dst := append([]uint8(nil), a.Pix...), make([]uint8, len(a.Pix))
	pass := func(n, m, step, line int) {
		for j := range m {
			sum := 0
			at := func(i int) int { return int(src[j*line+clamp(i, 0, n-1)*step]) }
			for i := -r; i <= r; i++ {
				sum += at(i)
			}
			for i := range n {
				dst[j*line+i*step] = uint8(sum / (2*r + 1))
				sum += at(i+r+1) - at(i-r)
			}
		}
		src, dst = dst, src
	}
	for range 2 {
		pass(w, h, 1, w)
		pass(h, w, w, 1)
	}
	return &image.Alpha{Pix: src, Stride: w, Rect: a.Rect}
}
