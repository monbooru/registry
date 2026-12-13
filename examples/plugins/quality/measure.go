package main

import (
	"image"
	"image/color"
	"math"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // monbooru converts AVIF and JPEG XL to WebP
)

func gray(img image.Image) *image.Gray {
	b := img.Bounds()
	g := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	if y, ok := img.(*image.YCbCr); ok {
		for row := range b.Dy() {
			copy(g.Pix[row*g.Stride:], y.Y[row*y.YStride:][:b.Dx()])
		}
		return g
	}
	draw.Draw(g, g.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(g, g.Bounds(), img, b.Min, draw.Over)
	return g
}

func lines(g *image.Gray, fn func(line []float64)) {
	w, h := g.Rect.Dx(), g.Rect.Dy()
	row, column := make([]float64, w), make([]float64, h)
	for y := range h {
		for x := range w {
			row[x] = float64(g.Pix[y*g.Stride+x])
		}
		fn(row)
	}
	for x := range w {
		for y := range h {
			column[y] = float64(g.Pix[y*g.Stride+x])
		}
		fn(column)
	}
}

// Compares the steps over one pixel with the steps over three. On a clean edge the
// ratio is 1/3, on a slope it is 1/9: enlarging or blurring turns edges into slopes.
func sharpness(g *image.Gray) float64 {
	var one, three float64
	lines(g, func(p []float64) {
		for i := 2; i < len(p)-1; i++ {
			a, b := p[i]-p[i-1], p[i+1]-p[i-2]
			one, three = one+a*a, three+b*b
		}
	})
	if three == 0 {
		return 0
	}
	return clamp((one/three - 1.0/9) / (1.0/3 - 1.0/9))
}

// JPEG compresses squares of 8 pixels, so its blocks show as a jump every 8 pixels.
// A jump over 8 is a line of the drawing, so it isn't counted for more.
func blocks(g *image.Gray) float64 {
	var border, middle float64
	lines(g, func(p []float64) {
		for i := 4; i < len(p)-1; i += 4 {
			jump := (p[i] - p[i-1]) - (p[i-1]-p[i-2]+p[i+1]-p[i])/2
			if i%8 == 0 {
				border += min(math.Abs(jump), 8)
			} else {
				middle += min(math.Abs(jump), 8)
			}
		}
	})
	if middle == 0 {
		return 0
	}
	return clamp(border/middle - 1)
}

// 1 - SSIM, at the size of the smaller picture.
func difference(a, b *image.Gray) float64 {
	size := a.Rect
	if b.Rect.Dx() < size.Dx() {
		size = b.Rect
	}
	if long := max(size.Dx(), size.Dy()); long > 1024 {
		size.Max = size.Max.Mul(1024).Div(long)
	}
	a, b = resize(a, size), resize(b, size)
	var sum, n float64
	for y := 0; y+8 <= size.Dy(); y += 8 {
		for x := 0; x+8 <= size.Dx(); x += 8 {
			sum, n = sum+ssim(a, b, x, y), n+1
		}
	}
	if n == 0 {
		return 0
	}
	return clamp(1 - sum/n)
}

func resize(g *image.Gray, size image.Rectangle) *image.Gray {
	if g.Rect == size {
		return g
	}
	out := image.NewGray(size)
	draw.CatmullRom.Scale(out, size, g, g.Rect, draw.Src, nil)
	return out
}

func ssim(a, b *image.Gray, x, y int) float64 {
	var sa, sb, saa, sbb, sab float64
	for dy := range 8 {
		for dx := range 8 {
			p := float64(a.Pix[(y+dy)*a.Stride+x+dx])
			q := float64(b.Pix[(y+dy)*b.Stride+x+dx])
			sa, sb, saa, sbb, sab = sa+p, sb+q, saa+p*p, sbb+q*q, sab+p*q
		}
	}
	const n, c1, c2 = 64, 6.5, 58.5
	ma, mb := sa/n, sb/n
	va, vb, cov := saa/n-ma*ma, sbb/n-mb*mb, sab/n-ma*mb
	return (2*ma*mb + c1) * (2*cov + c2) / ((ma*ma + mb*mb + c1) * (va + vb + c2))
}

func clamp(v float64) float64 { return min(max(v, 0), 1) }
