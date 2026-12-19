package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	monplug "github.com/monbooru/registry/sdk/go"
)

func (q *quality) imageBox(r *http.Request) (*monplug.Panel, error) {
	id, _ := strconv.ParseInt(r.PathValue("image_id"), 10, 64)
	img, err := q.Image(r.Context(), r.PathValue("gallery"), id)
	if err != nil {
		return nil, err
	}
	score, scored := img.Data[q.Key(keyScore)]
	if !scored {
		return monplug.Blocks(monplug.Text("Not scored yet.")), nil
	}
	m, ok := q.measureOf(img)
	if !ok {
		return monplug.Blocks(monplug.Text("This file cannot be read.")), nil
	}
	value, _ := score.(float64)
	return monplug.Blocks(
		monplug.Meter("Score", value),
		monplug.Pair("Sharpness", word(m.Sharpness, "low", "fair", "high")),
		monplug.Pair("JPEG blocks", word(m.Blocks, "none found", "some", "strong")),
	), nil
}

func word(v float64, low, middle, high string) string {
	switch {
	case v < 0.2:
		return low
	case v < 0.6:
		return middle
	}
	return high
}

type page struct {
	Total   int             `json:"total"`
	Results []monplug.Image `json:"results"`
}

func (q *quality) worst(ctx context.Context, gallery, query string, number, limit int) (page, error) {
	return q.byScore(ctx, gallery, query, "asc", number, limit)
}

func (q *quality) byScore(ctx context.Context, gallery, query, order string, number, limit int) (page, error) {
	var found page
	err := q.Call(ctx, "GET", fmt.Sprintf("/images/search%s&sort=data:%s&order=%s&page=%d&limit=%d&q=%s",
		monplug.In(gallery), q.Key(keyScore), order, number, limit, url.QueryEscape(query)), nil, &found)
	return found, err
}

func (q *quality) under() string {
	return fmt.Sprintf("data:%s:<%.2f", q.Key(keyScore), q.set.Load().low)
}

func (q *quality) scored() string { return "data:" + q.Key(keyScore) + ":>=0" }

// monbooru only waits 2 s for a box, so this asks for the median and not for
// every image.
func (q *quality) tagBox(r *http.Request) (*monplug.Panel, error) {
	ctx, gallery := r.Context(), r.PathValue("gallery")
	tag := quoted(r.PathValue("tag"))
	tagged := tag + " " + monplug.Visible(r)
	scored := tagged + " " + q.scored()
	first, err := q.worst(ctx, gallery, scored, 1, 5)
	if err != nil || first.Total == 0 {
		return nil, err
	}
	middle, err := q.worst(ctx, gallery, scored, (first.Total+1)/2, 1)
	if err != nil {
		return nil, err
	}
	low, err := q.Count(ctx, gallery, tagged+" "+q.under())
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, img := range first.Results {
		ids = append(ids, img.ID)
	}
	var median float64
	if len(middle.Results) > 0 {
		median = q.scoreOf(middle.Results[0])
	}
	panel := monplug.Blocks(
		monplug.Meter("Median", median),
		monplug.Pair("Low", fmt.Sprintf("%d of %d scored", low, first.Total)))
	if low > 0 {
		panel.Blocks = append(panel.Blocks, monplug.Link("show them", tag+" "+q.under()))
	}
	panel.Blocks = append(panel.Blocks, monplug.Text("The lowest:"), monplug.Images(ids...))
	return panel, nil
}

// A tag like "or" means something else in a search without quotes.
func quoted(tag string) string {
	if category, name, ok := strings.Cut(tag, ":"); ok {
		return category + `:"` + name + `"`
	}
	return `"` + tag + `"`
}

// Sorted, so swapping the sides doesn't compare again.
type pair struct{ low, high string }

type comparison struct {
	done       bool
	difference float64
	err        error
}

func (q *quality) pairBox(r *http.Request) (*monplug.Panel, error) {
	ctx, gallery := r.Context(), r.PathValue("gallery")
	a, _ := strconv.ParseInt(r.PathValue("a"), 10, 64)
	b, _ := strconv.ParseInt(r.PathValue("b"), 10, 64)
	left, right, err := q.both(ctx, gallery, a, b)
	if err != nil {
		return nil, err
	}
	c := q.compare(gallery, left, right)
	switch {
	case c.err != nil:
		return monplug.Blocks(monplug.Text("Cannot compare them: " + c.err.Error())), nil
	case !c.done:
		panel := monplug.Blocks(monplug.Text("Comparing..."))
		panel.Refresh = 2
		return panel, nil
	}
	better, why := q.better(left, right)
	says := "too close to tell"
	switch better {
	case left.ID:
		says = "left: " + why
	case right.ID:
		says = "right: " + why
	}
	return monplug.Blocks(
		monplug.Meter("Left", q.scoreOf(left)),
		monplug.Meter("Right", q.scoreOf(right)),
		monplug.Pair("Difference", fmt.Sprintf("%.0f%%", c.difference*100)),
		monplug.Pair("Better", says),
	), nil
}

func (q *quality) scoreOf(img monplug.Image) float64 {
	score, _ := img.Data[q.Key(keyScore)].(float64)
	return score
}

func (q *quality) both(ctx context.Context, gallery string, a, b int64) (left, right monplug.Image, err error) {
	left, err = q.Image(ctx, gallery, a)
	if err == nil {
		right, err = q.Image(ctx, gallery, b)
	}
	return left, right, err
}

// Two large files take longer than the 2 s monbooru waits for a box, so they are
// compared in the background.
func (q *quality) compare(gallery string, left, right monplug.Image) comparison {
	q.mu.Lock()
	defer q.mu.Unlock()
	files := pair{min(left.SHA256, right.SHA256), max(left.SHA256, right.SHA256)}
	if c := q.pairs[files]; c != nil {
		if c.err != nil {
			delete(q.pairs, files) // tried again next time
		}
		return *c
	}
	c := &comparison{}
	q.pairs[files] = c
	q.Go(func(ctx context.Context) {
		a, ma, err1 := q.look(ctx, gallery, left.ID)
		b, mb, err2 := q.look(ctx, gallery, right.ID)
		err := errors.Join(err1, err2)
		var differ float64
		if err == nil {
			differ = difference(a, b)
			err = q.save(ctx, gallery, measured{left, ma}, measured{right, mb})
		}
		q.mu.Lock()
		defer q.mu.Unlock()
		c.done, c.difference, c.err = true, differ, err
	})
	return *c
}

// 0 when they are within 5%, which is too close to say.
func (q *quality) better(a, b monplug.Image) (id int64, why string) {
	da, db := detail(q.scoreOf(a), a.Width, a.Height), detail(q.scoreOf(b), b.Width, b.Height)
	if da < db {
		a, b, da, db = b, a, db, da
	}
	if db >= da*0.95 {
		return 0, ""
	}
	ma, _ := q.measureOf(a)
	mb, _ := q.measureOf(b)
	var reasons []string
	if a.Width*a.Height > b.Width*b.Height {
		reasons = append(reasons, "larger")
	}
	if ma.Sharpness > mb.Sharpness+0.05 {
		reasons = append(reasons, "sharper")
	}
	if ma.Blocks < mb.Blocks-0.05 {
		reasons = append(reasons, "fewer JPEG blocks")
	}
	return a.ID, strings.Join(reasons, ", ")
}
