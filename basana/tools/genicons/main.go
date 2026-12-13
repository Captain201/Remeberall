// genicons makes BAsana's images from your artwork, with the standard library only.
//
//	go run ./tools/genicons icons SQUARE.png web/img        icon-64/180/192/512.png and icon-maskable-512.png
//	go run ./tools/genicons logo  WIDE.png   web/img/logo-dark.png
//
// icons: SQUARE.png should be at least 512x512 with an opaque background. The maskable icon shrinks the artwork
// to 88% on the colour of its top-left pixel, so Android's circular crop keeps it whole.
// logo: the colour of WIDE.png's top-left pixel is made transparent (soft edges and shading kept), and the empty
// margin is trimmed, so the logo sits on BAsana's dark backgrounds without a box around it.
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
)

func load(p string) image.Image {
	f, err := os.Open(p)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		panic(err)
	}
	return img
}

// resize scales with an area average (box filter): every source pixel contributes to the output pixels it
// overlaps, in premultiplied colour, which is accurate for downscaling.
func resize(src image.Image, w, h int) *image.NRGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	fx, fy := float64(sw)/float64(w), float64(sh)/float64(h)
	for y := 0; y < h; y++ {
		y0, y1 := float64(y)*fy, float64(y+1)*fy
		for x := 0; x < w; x++ {
			x0, x1 := float64(x)*fx, float64(x+1)*fx
			var r, g, bl, a, wt float64
			for sy := int(y0); float64(sy) < y1 && sy < sh; sy++ {
				cy := min(y1, float64(sy+1)) - max(y0, float64(sy))
				for sx := int(x0); float64(sx) < x1 && sx < sw; sx++ {
					cx := min(x1, float64(sx+1)) - max(x0, float64(sx))
					c := color.RGBAModel.Convert(src.At(b.Min.X+sx, b.Min.Y+sy)).(color.RGBA) // premultiplied
					k := cx * cy
					r += float64(c.R) * k
					g += float64(c.G) * k
					bl += float64(c.B) * k
					a += float64(c.A) * k
					wt += k
				}
			}
			r, g, bl, a = r/wt, g/wt, bl/wt, a/wt
			if a > 0 {
				out.SetNRGBA(x, y, color.NRGBA{uint8(r*255/a + 0.5), uint8(g*255/a + 0.5), uint8(bl*255/a + 0.5), uint8(a + 0.5)})
			}
		}
	}
	return out
}

// colorToAlpha removes a solid background colour the way GIMP's "Color to Alpha" does: each pixel becomes the
// most transparent colour that, laid over the background, gives the original pixel back. Soft edges and
// translucent shading keep their look on any similar dark background.
func colorToAlpha(src image.Image, bg color.NRGBA) *image.NRGBA {
	b := src.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	bgc := [3]float64{float64(bg.R), float64(bg.G), float64(bg.B)}
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			c := color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			p := [3]float64{float64(c.R), float64(c.G), float64(c.B)}
			a := 0.0
			for i := 0; i < 3; i++ {
				var ai float64
				if p[i] > bgc[i] {
					ai = (p[i] - bgc[i]) / (255 - bgc[i])
				} else if p[i] < bgc[i] {
					ai = (bgc[i] - p[i]) / bgc[i]
				}
				a = max(a, ai)
			}
			if a <= 0 {
				continue
			}
			var o [3]uint8
			for i := 0; i < 3; i++ {
				v := (p[i]-bgc[i])/a + bgc[i]
				o[i] = uint8(min(255, max(0, v+0.5)))
			}
			out.SetNRGBA(x, y, color.NRGBA{o[0], o[1], o[2], uint8(a*float64(c.A) + 0.5)})
		}
	}
	return out
}

// trim cuts fully transparent margins down to pad pixels.
func trim(img *image.NRGBA, pad int) *image.NRGBA {
	b := img.Bounds()
	x0, y0, x1, y1 := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.NRGBAAt(x, y).A > 3 {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x+1), max(y1, y+1)
			}
		}
	}
	r := image.Rect(max(b.Min.X, x0-pad), max(b.Min.Y, y0-pad), min(b.Max.X, x1+pad), min(b.Max.Y, y1+pad))
	out := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), img, r.Min, draw.Src)
	return out
}

func save(p string, img image.Image) {
	f, err := os.Create(p)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(f, img); err != nil {
		panic(err)
	}
}

func corner(img image.Image) color.NRGBA {
	return color.NRGBAModel.Convert(img.At(img.Bounds().Min.X+2, img.Bounds().Min.Y+2)).(color.NRGBA)
}

func main() {
	if len(os.Args) != 4 || (os.Args[1] != "icons" && os.Args[1] != "logo") {
		fmt.Fprintln(os.Stderr, "usage: genicons icons SQUARE.png OUTDIR | genicons logo WIDE.png OUT.png")
		os.Exit(2)
	}
	src := load(os.Args[2])
	if os.Args[1] == "logo" {
		save(os.Args[3], trim(colorToAlpha(src, corner(src)), 8))
		return
	}
	dir := os.Args[3]
	for _, s := range []int{64, 180, 192, 512} {
		save(filepath.Join(dir, fmt.Sprintf("icon-%d.png", s)), resize(src, s, s))
	}
	m := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	draw.Draw(m, m.Bounds(), &image.Uniform{corner(src)}, image.Point{}, draw.Src)
	inner := 450 // 88% of 512
	off := (512 - inner) / 2
	draw.Draw(m, image.Rect(off, off, off+inner, off+inner), resize(src, inner, inner), image.Point{}, draw.Over)
	save(filepath.Join(dir, "icon-maskable-512.png"), m)
}
