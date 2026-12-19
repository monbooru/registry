// simple-rotate-and-crop rotates and crops images. It is the smallest example of a
// plugin.
package main

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"log"

	monplug "github.com/monbooru/registry/sdk/go"
)

type plugin struct{ *monplug.Plugin }

func main() {
	log.SetFlags(0)
	p := plugin{monplug.New()}

	// Same paths as in plugin.toml.
	p.Relay("/rotate", p.rotate)
	p.Handle("GET /crop/{gallery}/{image_id}", p.cropPage)
	p.Handle("POST /crop/{gallery}/{image_id}", p.crop)
	p.Handle("GET /crop/{gallery}/{image_id}/picture", p.picture)

	if err := p.Run(); err != nil {
		log.Fatal(err)
	}
}

// monbooru only waits 10 s for a button, so a selection is done in the background.
func (p plugin) rotate(ctx context.Context, click monplug.Click) (monplug.Reply, error) {
	ids := click.Scope.ImageIDs
	if len(ids) == 1 {
		return monplug.Reply{Message: "Rotated.", Refresh: true}, p.rotateOne(ctx, click.Gallery, ids[0])
	}
	task, err := p.Task(ctx, "rotating", len(ids))
	if err != nil {
		return monplug.Reply{}, err
	}
	p.Go(func(ctx context.Context) { p.rotateAll(ctx, task, click.Gallery, ids) })
	return monplug.Reply{Message: fmt.Sprintf("Rotating %d images.", len(ids))}, nil
}

func (p plugin) rotateAll(ctx context.Context, task *monplug.Task, gallery string, ids []int64) {
	defer task.End()
	done := 0
	for i, id := range ids {
		// Cancelled by the user, or monbooru is stopping.
		if err := task.Progress(ctx, i, ""); err != nil {
			break
		}
		if err := p.rotateOne(ctx, gallery, id); err != nil {
			log.Printf("rotate #%d: %v", id, err)
			continue
		}
		done++
	}
	level := monplug.Info
	if done < len(ids) {
		level = monplug.Warn
	}
	_ = p.Notice(ctx, level, fmt.Sprintf("rotated %d of %d", done, len(ids)))
}

func (p plugin) rotateOne(ctx context.Context, gallery string, id int64) error {
	pic, err := p.Picture(ctx, gallery, id)
	if err != nil {
		return err
	}
	return p.replace(ctx, gallery, id, pic, turn(pic))
}

// 90 degrees clockwise.
func turn(src image.Image) image.Image {
	b := src.Bounds()
	out := blank(src, b.Dy(), b.Dx())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			out.Set(b.Max.Y-1-y, x-b.Min.X, src.At(x, y))
		}
	}
	return out
}

// A 16 bit picture stays one.
func blank(like image.Image, width, height int) draw.Image {
	size := image.Rect(0, 0, width, height)
	switch like.ColorModel() {
	case color.NRGBA64Model, color.RGBA64Model, color.Gray16Model:
		return image.NewNRGBA64(size)
	}
	return image.NewNRGBA(size)
}
