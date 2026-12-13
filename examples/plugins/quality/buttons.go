package main

import (
	"context"
	"errors"
	"fmt"

	monplug "github.com/monbooru/registry/sdk/go"
)

func (q *quality) rescore(ctx context.Context, c monplug.Click) (monplug.Reply, error) {
	ids := c.Scope.ImageIDs
	var err error
	total := len(ids)
	switch {
	case total == 1:
		if _, err := q.scoreAll(ctx, c.Gallery, q.these(ctx, c.Gallery, ids[0]), nil); err != nil {
			return monplug.Reply{}, err
		}
		return monplug.Reply{Message: fmt.Sprintf("Scored #%d.", ids[0])}, nil
	case total > 1:
		_, err = q.start(ctx, c.Gallery, total, func(ctx context.Context) images { return q.these(ctx, c.Gallery, ids...) })
	case c.Scope.Tag != nil:
		_, total, err = q.startSearch(ctx, c.Gallery, fmt.Sprintf(`type:image %s:"%s"`, c.Scope.Tag.Category, c.Scope.Tag.Name))
	case c.Scope.Collection != nil:
		_, total, err = q.startSearch(ctx, c.Gallery, fmt.Sprintf(`type:image collection:"%s"`, c.Scope.Collection.Name))
	}
	return monplug.Reply{Message: fmt.Sprintf("Scoring %d images.", total)}, err
}

// The other file isn't deleted, only linked as a duplicate.
func (q *quality) keep(ctx context.Context, c monplug.Click) (monplug.Reply, error) {
	if c.Scope.Pair == nil {
		return monplug.Reply{}, errors.New("no pair")
	}
	left, right, err := q.both(ctx, c.Gallery, c.Scope.Pair.A, c.Scope.Pair.B)
	if err != nil {
		return monplug.Reply{}, err
	}
	for _, img := range []monplug.Image{left, right} {
		if _, ok := q.measureOf(img); !ok {
			return monplug.Reply{}, fmt.Errorf("#%d has no score yet", img.ID)
		}
	}
	best, why := q.better(left, right)
	if best == 0 {
		return monplug.Reply{}, errors.New("too close to tell which is sharper")
	}
	other := left.ID + right.ID - best
	err = q.Call(ctx, "POST", "/relations"+monplug.In(c.Gallery), map[string]any{"type": "duplicate", "a": best, "b": other}, nil)
	if err != nil {
		return monplug.Reply{}, err
	}
	return monplug.Reply{Message: fmt.Sprintf("#%d is the original (%s), #%d its duplicate.", best, why, other), Refresh: true}, nil
}
