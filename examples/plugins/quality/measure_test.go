package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	monplug "github.com/monbooru/registry/sdk/go"
	"golang.org/x/image/draw"
)

// Set QUALITY_PICTURES to a folder to also run on your own pictures.
func pictures(t *testing.T) map[string]*image.Gray {
	t.Helper()
	files, _ := filepath.Glob("../../themes/starter/mascot-*.png")
	if dir := os.Getenv("QUALITY_PICTURES"); dir != "" {
		more, _ := filepath.Glob(filepath.Join(dir, "*"))
		files = append(files, more...)
	}
	out := map[string]*image.Gray{}
	for _, file := range files {
		f, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		img, _, err := image.Decode(f)
		_ = f.Close()
		if err != nil || strings.Contains(file, "-head") {
			continue
		}
		out[filepath.Base(file)] = gray(img)
	}
	if len(out) == 0 {
		t.Fatal("no pictures")
	}
	return out
}

func recompress(g *image.Gray, quality int) *image.Gray {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, g, &jpeg.Options{Quality: quality})
	img, _ := jpeg.Decode(&b)
	out := image.NewGray(img.Bounds())
	draw.Draw(out, out.Rect, img, image.Point{}, draw.Src)
	return out
}

func half(g *image.Gray) *image.Gray {
	return resize(g, image.Rect(0, 0, g.Rect.Dx()/2, g.Rect.Dy()/2))
}

func TestACopyScoresBelowItsOriginal(t *testing.T) {
	worse := map[string]int{}
	all := pictures(t)
	for name, g := range all {
		original := measure{Sharpness: sharpness(g), Blocks: blocks(g)}
		for copied, c := range map[string]*image.Gray{
			"recompressed at 75": recompress(g, 75), "recompressed at 50": recompress(g, 50),
			"half the size": half(g), "halved, then enlarged": resize(half(g), g.Rect),
		} {
			m := measure{Sharpness: sharpness(c), Blocks: blocks(c)}
			if detail(m.score(50), c.Rect.Dx(), c.Rect.Dy()) < detail(original.score(50), g.Rect.Dx(), g.Rect.Dy()) {
				worse[copied]++
			} else {
				t.Logf("%s, %s: %.2f %+v, original %.2f %+v", name, copied, m.score(50), m, original.score(50), original)
			}
		}
	}
	t.Logf("of %d pictures, the copy has less detail in: %v", len(all), worse)
	if os.Getenv("QUALITY_PICTURES") != "" {
		return
	}
	for _, copied := range []string{"recompressed at 75", "recompressed at 50", "half the size", "halved, then enlarged"} {
		if n := worse[copied]; n < len(all) {
			t.Errorf("%s: below its original for %d of %d pictures", copied, n, len(all))
		}
	}
}

func TestDifference(t *testing.T) {
	for name, g := range pictures(t) {
		same, light, strong, small := difference(g, g), difference(g, recompress(g, 90)), difference(g, recompress(g, 30)), difference(g, half(g))
		flipped := image.NewGray(g.Rect)
		for i, v := range g.Pix {
			flipped.Pix[len(g.Pix)-1-i] = v
		}
		other := difference(g, flipped)
		if same > 0.001 || light >= strong || strong >= other || small > 0.1 {
			t.Errorf("%s: same %.3f, recompressed at 90 %.3f and at 30 %.3f, half the size %.3f, another picture %.3f", name, same, light, strong, small, other)
		}
	}
}

func TestTheBetterOfTwo(t *testing.T) {
	image := func(id int64, size int, sharpness, blocks float64) monplug.Image {
		m := measure{sharpness, blocks}
		return monplug.Image{ID: id, Width: size, Height: size, Data: map[string]any{"quality.score": m.score(50), "quality.sharpness": sharpness, "quality.blocks": blocks}}
	}
	original := image(1, 1000, 0.8, 0)
	q := &quality{Plugin: &monplug.Plugin{Name: "quality"}}
	for _, c := range []struct {
		other monplug.Image
		best  int64
		why   string
	}{
		{image(2, 500, 0.9, 0), 1, "larger"},
		{image(2, 2000, 0.2, 0), 1, "sharper"},
		{image(2, 1000, 0.8, 0.5), 1, "fewer JPEG blocks"},
		{image(2, 1000, 0.79, 0.01), 0, ""},
		{image(2, 1200, 0.9, 0), 2, "larger, sharper"},
	} {
		if best, why := q.better(original, c.other); best != c.best || why != c.why {
			t.Errorf("against %v: %d, %q", c.other, best, why)
		}
		if best, why := q.better(c.other, original); best != c.best || why != c.why {
			t.Errorf("%v on the left: %d, %q", c.other, best, why)
		}
	}
}
