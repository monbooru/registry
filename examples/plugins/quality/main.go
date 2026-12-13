// quality scores images on their sharpness and their JPEG blocks. It is in every
// place a plugin can show, except the viewer.
package main

import (
	"context"
	"log"

	monplug "github.com/monbooru/registry/sdk/go"
)

func main() {
	log.SetFlags(0)
	p := monplug.New()
	q := &quality{Plugin: p, pairs: map[pair]*comparison{}}

	p.Panel("/box/image/{gallery}/{image_id}", q.imageBox)
	p.Panel("/box/tag/{gallery}/{tag}", q.tagBox)
	p.Panel("/box/pair/{gallery}/{a}/{b}", q.pairBox)
	p.Relay("/rescore", q.rescore)
	p.Relay("/keep", q.keep)
	p.Handle("GET /worst/{gallery}", q.worstPage)
	p.Handle("POST /worst/{gallery}", q.scoreRest)
	p.Schedule("/nightly", q.nightly)
	p.Status("/status", q.status)
	p.OnSettings = q.applySettings

	if err := p.Run(q.listen); err != nil {
		log.Fatal(err)
	}
}

// Images that were already there wait for the schedule or the button of the page.
func (q *quality) listen(ctx context.Context) {
	q.EachGallery(ctx, func(ctx context.Context, gallery string) {
		q.Follow(ctx, gallery, monplug.Follower{
			Types:  []string{"image.added", "image.replaced"},
			Rescan: func(ctx context.Context) error { return q.catchUp(ctx, gallery) },
			Handle: func(ctx context.Context, e monplug.Event) error { return q.scoreNew(ctx, gallery, e.ImageID) },
		})
	})
}
