package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"iter"
	"log"
	"math"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"

	monplug "github.com/monbooru/registry/sdk/go"
)

type quality struct {
	*monplug.Plugin
	set   atomic.Pointer[settings]
	runs  atomic.Int32
	mu    sync.Mutex
	pairs map[pair]*comparison
}

type settings struct {
	what   string
	low    float64
	tag    bool
	blocks int
}

// file is the sha256 that was scored, to know when the image changed. An image that
// can't be read gets "unreadable" as its score, or the schedule tries it every night.
const (
	keyScore     = "score"
	keySharpness = "sharpness"
	keyBlocks    = "blocks"
	keyFile      = "file"
	lowTag       = "meta:low_quality"
)

type measure struct{ Sharpness, Blocks float64 }

// weight is how much the blocks take off at most, in percent.
func (m measure) score(weight int) float64 {
	return m.Sharpness * (1 - m.Blocks*float64(weight)/100)
}

// A smaller copy can be as sharp but has less detail, so the size counts too.
func detail(score float64, width, height int) float64 {
	return score * math.Sqrt(float64(width*height))
}

func (q *quality) measureOf(img monplug.Image) (m measure, ok bool) {
	m.Sharpness, ok = img.Data[q.Key(keySharpness)].(float64)
	m.Blocks, _ = img.Data[q.Key(keyBlocks)].(float64)
	return m, ok
}

func (q *quality) look(ctx context.Context, gallery string, id int64) (*image.Gray, measure, error) {
	pic, err := q.Picture(ctx, gallery, id)
	if err != nil {
		return nil, measure{}, err
	}
	g := gray(pic.Image)
	return g, measure{sharpness(g), blocks(g)}, nil
}

type measured struct {
	monplug.Image
	measure
}

// Save many images at once: monbooru counts its searches again after each call.
func (q *quality) save(ctx context.Context, gallery string, found ...measured) error {
	if len(found) == 0 {
		return nil
	}
	set := q.set.Load()
	scores, sharp, blocky, files := map[int64]any{}, map[int64]any{}, map[int64]any{}, map[int64]any{}
	round := func(v float64) float64 { return math.Round(v*1000) / 1000 }
	for _, m := range found {
		score := round(m.score(set.blocks))
		scores[m.ID], sharp[m.ID], blocky[m.ID], files[m.ID] = score, round(m.Sharpness), round(m.Blocks), m.SHA256
		if err := q.tagLow(ctx, gallery, m.Image, set.tag && score < set.low); err != nil {
			return err
		}
	}
	return errors.Join(
		q.SetData(ctx, gallery, keySharpness, sharp),
		q.SetData(ctx, gallery, keyBlocks, blocky),
		q.SetData(ctx, gallery, keyFile, files),
		q.SetData(ctx, gallery, keyScore, scores))
}

func (q *quality) tagLow(ctx context.Context, gallery string, img monplug.Image, low bool) error {
	has := slices.ContainsFunc(img.Tags, func(t monplug.Tag) bool { return t.Category+":"+t.Name == lowTag })
	switch {
	case low && !has:
		return q.AddTags(ctx, gallery, img.ID, lowTag)
	case !low && has:
		return q.RemoveTags(ctx, gallery, img.ID, lowTag)
	}
	return nil
}

type images iter.Seq2[monplug.Image, error]

func (q *quality) these(ctx context.Context, gallery string, ids ...int64) images {
	return func(yield func(monplug.Image, error) bool) {
		for _, id := range ids {
			img, err := q.Image(ctx, gallery, id)
			if monplug.StatusOf(err) != http.StatusNotFound && !yield(img, err) {
				return
			}
		}
	}
}

// t can be nil.
func (q *quality) scoreAll(ctx context.Context, gallery string, all images, t *monplug.Task) (done int, err error) {
	var found []measured
	for img, err := range all {
		if err == nil && t != nil {
			err = t.Progress(ctx, done, gallery)
		}
		if err != nil {
			return done, errors.Join(err, q.save(ctx, gallery, found...))
		}
		_, m, err := q.look(ctx, gallery, img.ID)
		switch {
		case err == nil:
			found = append(found, measured{img, m})
		case errors.Is(err, monplug.ErrPicture):
			log.Printf("%s #%d: %v", gallery, img.ID, err)
			err = errors.Join(
				q.SetData(ctx, gallery, keyFile, map[int64]any{img.ID: img.SHA256}),
				q.SetData(ctx, gallery, keyScore, map[int64]any{img.ID: "unreadable"}))
		case monplug.StatusOf(err) == http.StatusNotFound:
			err = nil // deleted meanwhile
		}
		if err == nil && len(found) == 50 {
			err = q.save(ctx, gallery, found...)
			found = nil
		}
		if err != nil {
			return done, err
		}
		done++
	}
	return done, q.save(ctx, gallery, found...)
}

// For what happened while the plugin was off. A gallery that was never scored is left
// to the schedule or the button of the page, as it can be large.
func (q *quality) catchUp(ctx context.Context, gallery string) error {
	var missed, unscored []int64
	known := false
	for img, err := range q.Images(ctx, gallery, q.wanted("")) {
		if err != nil {
			return err
		}
		file, scored := img.Data[q.Key(keyFile)]
		switch {
		case scored && file != img.SHA256:
			missed = append(missed, img.ID)
		case !scored && !known:
			unscored = append(unscored, img.ID)
		}
		known = known || scored
	}
	if known {
		missed = append(missed, unscored...)
	}
	if len(missed) == 0 {
		return nil
	}
	log.Printf("%s: %d images changed without an event", gallery, len(missed))
	_, err := q.scoreAll(ctx, gallery, q.these(ctx, gallery, missed...), nil)
	return err
}

func (q *quality) start(ctx context.Context, gallery string, total int, all func(context.Context) images) (*monplug.Task, error) {
	t, err := q.Task(ctx, "scoring", total)
	if err != nil {
		return nil, err
	}
	q.runs.Add(1)
	q.Go(func(ctx context.Context) {
		defer q.runs.Add(-1)
		defer t.End()
		n, err := q.scoreAll(ctx, gallery, all(ctx), t)
		switch {
		case err == nil && n > 0:
			err = q.Notice(ctx, monplug.Info, fmt.Sprintf("scored %d images of %s", n, gallery))
		case err != nil && ctx.Err() == nil && !errors.Is(err, monplug.ErrCancelled):
			_ = q.Notice(ctx, monplug.Warn, fmt.Sprintf("stopped after %d images of %s: %v", n, gallery, err))
		}
		if err != nil {
			log.Printf("scoring %s: %v", gallery, err)
		}
	})
	return t, nil
}

// No task when there is nothing to score.
func (q *quality) startSearch(ctx context.Context, gallery, query string) (*monplug.Task, int, error) {
	total, err := q.Count(ctx, gallery, query)
	if err != nil || total == 0 {
		return nil, 0, err
	}
	t, err := q.start(ctx, gallery, total, func(ctx context.Context) images {
		return images(q.Images(ctx, gallery, query))
	})
	return t, total, err
}

func (q *quality) wanted(more string) string {
	query := "type:image " + more
	if what := q.set.Load().what; what != "" {
		query += " ( " + what + " )"
	}
	return query
}

func (q *quality) noScore() string { return "-data:" + q.Key(keyScore) }

func (q *quality) scoreNew(ctx context.Context, gallery string, id int64) error {
	n, err := q.Count(ctx, gallery, q.wanted(fmt.Sprintf("id:%d", id)))
	if err != nil || n == 0 {
		return err
	}
	_, err = q.scoreAll(ctx, gallery, q.these(ctx, gallery, id), nil)
	return err
}

func (q *quality) nightly(ctx context.Context, gallery string) (*monplug.Task, error) {
	t, _, err := q.startSearch(ctx, gallery, q.wanted(q.noScore()))
	return t, err
}

func (q *quality) applySettings(s monplug.Settings) {
	set := &settings{s.Text("what"), float64(s.Int("low")) / 100, s.Bool("tag"), s.Int("blocks")}
	if old := q.set.Swap(set); old != nil && (old.low != set.low || old.tag != set.tag || old.blocks != set.blocks) {
		q.Go(q.scoreAgain)
	}
}

// The settings only change the score, so the images aren't read again.
func (q *quality) scoreAgain(ctx context.Context) {
	galleries, err := q.Galleries(ctx)
	for _, gallery := range galleries {
		err = errors.Join(err, q.scoreGalleryAgain(ctx, gallery))
	}
	if err != nil {
		log.Printf("apply the settings: %v", err)
	}
}

func (q *quality) scoreGalleryAgain(ctx context.Context, gallery string) error {
	var found []measured
	for img, err := range q.Images(ctx, gallery, "data:"+q.Key(keySharpness)) {
		if err != nil {
			return err
		}
		m, _ := q.measureOf(img)
		found = append(found, measured{img, m})
		if len(found) == 1000 {
			if err := q.save(ctx, gallery, found...); err != nil {
				return err
			}
			found = nil
		}
	}
	return q.save(ctx, gallery, found...)
}
