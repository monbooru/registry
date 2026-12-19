// upscale shows a larger copy of an image in the viewer, made by a model on a worker.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	monplug "github.com/monbooru/registry/sdk/go"
)

func main() {
	log.SetFlags(0)
	u := &upscale{Plugin: monplug.New(), runs: map[string]*run{}}

	u.Variant("/copy/{gallery}/{image_id}/{sha256}", u.show, u.leave)
	u.Relay("/now", u.now)
	u.Panel("/box/{gallery}/{sha256}", u.box)
	u.Relay("/stop/{sha256}", u.stop)
	u.Relay("/drop/{sha256}", u.drop)
	u.Handle("GET /view/{sha256}", u.view)

	if err := u.Run(u.forgetOld, u.forgetDeleted); err != nil {
		log.Fatal(err)
	}
}

// monbooru asks again every second until the copy is ready.
func (u *upscale) show(r *http.Request) (*monplug.Variant, error) {
	sha := r.PathValue("sha256")
	if f := u.open(sha); f != nil {
		return &monplug.Variant{Picture: f, ContentType: "image/png"}, nil
	}
	if progress, running, err := u.progress(sha); running || err != nil {
		return &monplug.Variant{Progress: progress}, err
	}
	id, err := strconv.ParseInt(r.PathValue("image_id"), 10, 64)
	if err != nil {
		return nil, err
	}
	started, err := u.start(r.Context(), r.PathValue("gallery"), id, false)
	if err != nil || !started {
		return nil, err
	}
	return &monplug.Variant{}, nil
}

func (u *upscale) leave(r *http.Request) { u.cancel(r.PathValue("sha256"), false) }

func (u *upscale) now(ctx context.Context, c monplug.Click) (monplug.Reply, error) {
	started, err := u.start(ctx, c.Gallery, c.Scope.ImageIDs[0], true)
	switch {
	case monplug.StatusOf(err) == http.StatusConflict:
		return monplug.Reply{Message: err.Error(), Warn: true}, nil
	case err != nil:
		return monplug.Reply{}, err
	case !started:
		return monplug.Reply{Message: fmt.Sprintf("Not upscaled: already %d px or more.", u.Settings().Int("below"))}, nil
	}
	return monplug.Reply{Message: "Upscaling."}, nil
}

func (u *upscale) box(r *http.Request) (*monplug.Panel, error) {
	sha := r.PathValue("sha256")
	if c, ok := u.copy(sha); ok {
		until := c.seen.AddDate(0, 0, u.Settings().Int("keep"))
		return monplug.Blocks(
			monplug.Pair("Copy", fmt.Sprintf("%d x %d, %.1f MiB", c.width, c.height, float64(c.size)/(1<<20))),
			monplug.Pair("Kept until", until.Format(time.DateOnly)),
			monplug.OpenButton("open", "/view/"+sha),
			monplug.Button("drop", "/drop/"+sha, ""),
		), nil
	}
	progress, running, err := u.progress(sha)
	switch {
	case err != nil:
		return monplug.Blocks(monplug.Notice(monplug.Warn, err.Error())), nil
	case !running:
		return nil, nil
	}
	p := monplug.Blocks(monplug.Meter("Upscaling", progress), monplug.Button("stop", "/stop/"+sha, ""))
	p.Refresh = 2
	return p, nil
}

func (u *upscale) stop(_ context.Context, c monplug.Click) (monplug.Reply, error) {
	u.cancel(c.Request.PathValue("sha256"), true)
	return monplug.Reply{Message: "Stopped."}, nil
}

func (u *upscale) drop(_ context.Context, c monplug.Click) (monplug.Reply, error) {
	return monplug.Reply{Message: "Dropped."}, u.remove(c.Request.PathValue("sha256"))
}

func (u *upscale) view(w http.ResponseWriter, r *http.Request) {
	http.ServeFile(w, r, u.file(r.PathValue("sha256")))
}

func (u *upscale) forgetDeleted(ctx context.Context) {
	u.EachGallery(ctx, func(ctx context.Context, gallery string) {
		u.Follow(ctx, gallery, monplug.Follower{
			Types: []string{"image.deleted"},
			Handle: func(_ context.Context, e monplug.Event) error {
				var image struct {
					SHA256 string `json:"sha256"`
				}
				if err := json.Unmarshal(e.Data, &image); err != nil {
					return err
				}
				return u.remove(image.SHA256)
			},
		})
	})
}
