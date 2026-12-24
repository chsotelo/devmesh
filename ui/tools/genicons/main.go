// genicons draws the panel's PNG icons (the same mesh mark as web/static/icons/icon.svg) for
// platforms that do not take SVG. Run from ui/: go run ./tools/genicons
package main

import (
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
)

var (
	background = color.NRGBA{0x0b, 0x0d, 0x12, 0xff}
	ink        = color.NRGBA{0x80, 0x98, 0xff, 0xff}
)

type point struct{ x, y float64 }

// The mark on a 512 grid: three outer nodes, one inner, and the lines between them.
var (
	top, left, right, centre = point{256, 120}, point{112, 376}, point{400, 376}, point{256, 276}
	faint                    = [][2]point{{top, left}, {top, right}, {left, right}}
	strong                   = [][2]point{{top, point{256, 376}}, {left, centre}, {centre, right}}
)

func distToSegment(p, a, b point) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	t := ((p.x-a.x)*dx + (p.y-a.y)*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(p.x-(a.x+t*dx), p.y-(a.y+t*dy))
}

// coverage is how much of the mark covers p (0..1), with a soft one-unit edge.
func coverage(p point) float64 {
	edge := func(d, r float64) float64 { return math.Max(0, math.Min(1, r-d+0.5)) }
	c := 0.0
	for _, s := range faint {
		c = math.Max(c, 0.35*edge(distToSegment(p, s[0], s[1]), 11))
	}
	for _, s := range strong {
		c = math.Max(c, edge(distToSegment(p, s[0], s[1]), 11))
	}
	for _, n := range []point{top, left, right} {
		c = math.Max(c, edge(math.Hypot(p.x-n.x, p.y-n.y), 38))
	}
	return math.Max(c, edge(math.Hypot(p.x-centre.x, p.y-centre.y), 30))
}

// inRoundedSquare reports whether p is inside the 512 square with corner radius r.
func inRoundedSquare(p point, r float64) bool {
	cx := math.Max(r, math.Min(512-r, p.x))
	cy := math.Max(r, math.Min(512-r, p.y))
	return math.Hypot(p.x-cx, p.y-cy) <= r
}

func draw(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const samples = 3
	scale := 512 / float64(size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a float64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					p := point{(float64(x) + (float64(sx)+0.5)/samples) * scale, (float64(y) + (float64(sy)+0.5)/samples) * scale}
					if !inRoundedSquare(p, 112) {
						continue
					}
					c := coverage(p)
					r += float64(background.R)*(1-c) + float64(ink.R)*c
					g += float64(background.G)*(1-c) + float64(ink.G)*c
					b += float64(background.B)*(1-c) + float64(ink.B)*c
					a++
				}
			}
			if a == 0 {
				continue
			}
			img.SetNRGBA(x, y, color.NRGBA{uint8(r / a), uint8(g / a), uint8(b / a), uint8(255 * a / (samples * samples))})
		}
	}
	return img
}

func main() {
	for _, size := range []int{192, 512} {
		name := filepath.Join("web", "static", "icons", "icon-"+map[int]string{192: "192", 512: "512"}[size]+".png")
		f, err := os.Create(name)
		if err != nil {
			log.Fatal(err)
		}
		if err := png.Encode(f, draw(size)); err != nil {
			log.Fatal(err)
		}
		if err := f.Close(); err != nil {
			log.Fatal(err)
		}
		log.Printf("wrote %s", name)
	}
}
