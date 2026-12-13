// Generates BAsana's placeholder app icons with the standard library only.
// Usage (from the basana folder): go run ./tools/genicons web/img
// Edit the colours or the tick below, or replace the PNGs in web/img with your own at the same sizes.
package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

var (
	green = color.NRGBA{0x4f, 0xa8, 0x5a, 0xff} // close to the app's --green, a little darker for contrast
	white = color.NRGBA{0xff, 0xff, 0xff, 0xff}
)

// The tick, in units of the icon's size (0..1), drawn as two thick rounded segments.
var tick = [][2]float64{{0.30, 0.52}, {0.44, 0.66}, {0.71, 0.37}}

const tickWidth = 0.085

func distSeg(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	t := ((px-ax)*dx + (py-ay)*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
}

// inRoundedSquare: inside a square inset by `inset` with corner radius r (all in 0..1 units).
func inRoundedSquare(x, y, inset, r float64) bool {
	lo, hi := inset, 1-inset
	if x < lo || x > hi || y < lo || y > hi {
		return false
	}
	cx := math.Max(lo+r, math.Min(hi-r, x))
	cy := math.Max(lo+r, math.Min(hi-r, y))
	return math.Hypot(x-cx, y-cy) <= r
}

// draw renders one icon. maskable: full-bleed background, tick shrunk into the central safe zone (80%).
func draw(size int, maskable bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 4 // 4x4 supersampling for smooth edges
	scale := 1.0
	if maskable {
		scale = 0.8
	}
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var bg, fg int
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/ss) / float64(size)
					y := (float64(py) + (float64(sy)+0.5)/ss) / float64(size)
					if maskable || inRoundedSquare(x, y, 0.04, 0.22) {
						bg++
					}
					// tick coordinates, scaled about the centre for the maskable version
					tx, ty := 0.5+(x-0.5)/scale, 0.5+(y-0.5)/scale
					if distSeg(tx, ty, tick[0][0], tick[0][1], tick[1][0], tick[1][1]) <= tickWidth/2 ||
						distSeg(tx, ty, tick[1][0], tick[1][1], tick[2][0], tick[2][1]) <= tickWidth/2 {
						fg++
					}
				}
			}
			n := ss * ss
			a := float64(bg) / float64(n)
			f := math.Min(float64(fg)/float64(n), a)
			mix := func(b, w uint8) uint8 {
				if a == 0 {
					return 0
				}
				return uint8((float64(b)*(a-f) + float64(w)*f) / a)
			}
			img.SetNRGBA(px, py, color.NRGBA{mix(green.R, white.R), mix(green.G, white.G), mix(green.B, white.B), uint8(a * 255)})
		}
	}
	return img
}

func save(dir, name string, img image.Image) {
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(f, img); err != nil {
		panic(err)
	}
}

func main() {
	dir := os.Args[1]
	for _, s := range []int{64, 180, 192, 512} {
		save(dir, "icon-"+itoa(s)+".png", draw(s, false))
	}
	save(dir, "icon-maskable-512.png", draw(512, true))
}

func itoa(n int) string {
	b := []byte{}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
