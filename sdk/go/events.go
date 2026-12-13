package monplug

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Event struct {
	Seq     int64     `json:"seq"`
	At      time.Time `json:"at"`
	Type    string    `json:"type"`
	ImageID int64     `json:"image_id"`
	// Source is empty for the user.
	Source string `json:"source"`
	// Data depends on the type, see /api/v1/docs.
	Data json.RawMessage `json:"data"`
}

type cursor struct {
	LogID string `json:"log_id"`
	Next  int64  `json:"next"`
}

// ErrAgain, returned by Handle, gives the same event again after 10 s.
var ErrAgain = errors.New("again")

type Follower struct {
	// Types have to be in the events of plugin.toml.
	Types []string
	// Self also gives the changes made by the plugin itself.
	Self bool
	// Rescan goes through the whole gallery, the first time and when events were missed: they are
	// only kept for 7 days, and while the plugin is enabled. After an error it runs again.
	Rescan func(context.Context) error
	// An error of Handle is logged and the next event comes, except for ErrAgain.
	Handle func(context.Context, Event) error
}

// Follow reads the events of a gallery until ctx ends, and continues where it stopped the next
// time. After a stop, some events can come twice.
func (p *Plugin) Follow(ctx context.Context, gallery string, f Follower) {
	file := filepath.Join(p.DataDir, "events-"+url.PathEscape(gallery)+".json")
	var at cursor
	raw, err := os.ReadFile(file)
	known := err == nil && json.Unmarshal(raw, &at) == nil
	route := "/events" + In(gallery) + "&types=" + strings.Join(f.Types, ",")
	if f.Self {
		route += "&self=1"
	}
	for ctx.Err() == nil {
		if !known {
			// Before the rescan, to not miss what changes during it.
			next, err := p.newest(ctx, route)
			if err == nil && f.Rescan != nil {
				err = f.Rescan(ctx)
			}
			if err != nil {
				p.retry(ctx, "rescan of "+gallery, err)
				continue
			}
			at, known = next, true
			at.keep(file)
		}
		var page struct {
			cursor
			Events []Event `json:"events"`
		}
		err := p.Call(ctx, "GET", fmt.Sprintf("%s&after=%d&log_id=%s&wait=30", route, at.Next, at.LogID), nil, &page)
		if StatusOf(err) == http.StatusGone {
			known = false
			continue
		}
		if err != nil {
			p.retry(ctx, "events of "+gallery, err)
			continue
		}
		for _, e := range page.Events {
			f.hear(ctx, gallery, e)
			if ctx.Err() != nil {
				return
			}
		}
		if page.cursor != at {
			at = page.cursor
			at.keep(file)
		}
	}
}

func (f Follower) hear(ctx context.Context, gallery string, e Event) {
	for ctx.Err() == nil {
		err := f.Handle(ctx, e)
		if err == nil {
			return
		}
		what := e.Type
		if e.ImageID != 0 {
			what += fmt.Sprintf(" of #%d", e.ImageID)
		}
		log.Printf("%s, %s: %v", gallery, what, err)
		if !errors.Is(err, ErrAgain) {
			return
		}
		pause(ctx, 10*time.Second)
	}
}

func (p *Plugin) newest(ctx context.Context, route string) (at cursor, err error) {
	var page struct {
		LogID  string `json:"log_id"`
		Newest int64  `json:"newest"`
	}
	err = p.Call(ctx, "GET", route+"&limit=1", nil, &page)
	return cursor{page.LogID, page.Newest}, err
}

func (c cursor) keep(file string) {
	raw, _ := json.Marshal(c)
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		log.Printf("keep the event cursor: %v", err)
	}
}

func (p *Plugin) retry(ctx context.Context, what string, err error) {
	if ctx.Err() == nil {
		log.Printf("%s: %v", what, err)
		pause(ctx, 10*time.Second)
	}
}
