package monplug

import (
	"context"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
)

// Visible gives what to add to a search to hide what the user's rating hides. monbooru already
// does it for the Images of a box.
func Visible(r *http.Request) string {
	levels := []string{"general", "sensitive", "questionable", "explicit"}
	i := slices.Index(levels, r.Header.Get("X-Monbooru-Ceiling"))
	if i < 0 {
		return ""
	}
	var out []string
	for _, level := range levels[i+1:] {
		out = append(out, "-rating:"+level)
	}
	return strings.Join(out, " ")
}

type Click struct {
	Gallery string `json:"gallery"`
	Slot    string `json:"slot"`
	// Button is the label of the button.
	Button string `json:"button"`
	Scope  Scope  `json:"scope"`
	// Form has the values when the button is the one of a form.
	Form Settings `json:"form"`
	// Request is for the path: Request.PathValue("tag") for "/add/{tag}".
	Request *http.Request `json:"-"`
}

// Scope only has the field that goes with the slot of the button.
type Scope struct {
	ImageIDs []int64 `json:"image_ids"`
	Tag      *struct {
		ID             int64
		Name, Category string
	} `json:"tag"`
	Collection *struct {
		ID   int64
		Name string
	} `json:"collection"`
	// A is on the left, B on the right.
	Pair *struct{ A, B int64 } `json:"pair"`
}

// Reply shows Message to the user, 200 characters at most. Refresh reloads the page.
type Reply struct {
	Message string
	Refresh bool
	// Warn says the click was turned down, for a reason the person can act on: monbooru shows
	// Message as a warning rather than a failure.
	Warn bool
}

// Relay answers a button. monbooru only waits 10 s, use a Task for longer work.
func (p *Plugin) Relay(path string, fn func(context.Context, Click) (Reply, error)) {
	p.Handle("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var c Click
		if !read(w, r, &c) {
			return
		}
		c.Request = r
		reply, err := fn(r.Context(), c)
		if err != nil {
			log.Printf("%s: %v", path, err)
			reply = Reply{Message: err.Error()}
		}
		out := map[string]any{"ok": err == nil && !reply.Warn, "message": reply.Message, "refresh": reply.Refresh}
		if reply.Warn {
			out["level"] = "warn"
		}
		answer(w, http.StatusOK, out)
	})
}

// Panel answers a box. monbooru only waits 2 s. Return nil to show no box.
func (p *Plugin) Panel(path string, fn func(*http.Request) (*Panel, error)) {
	p.Handle("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		panel, err := fn(r)
		switch {
		case err != nil:
			log.Printf("%s: %v", path, err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
		case panel == nil:
			w.WriteHeader(http.StatusNoContent)
		default:
			answer(w, http.StatusOK, panel)
		}
	})
}

// Status takes OK, Warn or Off. Notice takes Info or Warn.
const (
	OK   = "ok"
	Info = "info"
	Warn = "warn"
	Off  = "off"
)

// Status is asked every 30 s for the footer. text has 40 characters at most.
func (p *Plugin) Status(path string, fn func() (level, text string)) {
	p.Handle("GET "+path, func(w http.ResponseWriter, _ *http.Request) {
		level, text := fn()
		answer(w, http.StatusOK, map[string]string{"level": level, "text": text})
	})
}

// Schedule is called for each gallery when the schedule runs. start has 10 s to return the task
// of its work, or nil when there is nothing to do.
func (p *Plugin) Schedule(path string, start func(ctx context.Context, gallery string) (*Task, error)) {
	p.Handle("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Gallery string `json:"gallery"`
		}
		if !read(w, r, &in) {
			return
		}
		t, err := start(r.Context(), in.Gallery)
		if err != nil {
			log.Printf("%s: %v", path, err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if t == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		answer(w, http.StatusAccepted, map[string]int64{"task": t.ID})
	})
}

// Variant has the Picture, or the Progress while it isn't ready.
type Variant struct {
	Picture     io.ReadCloser
	ContentType string
	// Progress goes from 0 to 1. monbooru asks again after a second.
	Progress float64
}

// Variant gives the viewer another picture for an image. show can return nil for none. leave is
// called when the user stops waiting for it, by a click or by going to another image.
func (p *Plugin) Variant(path string, show func(*http.Request) (*Variant, error), leave func(*http.Request)) {
	p.Handle("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		v, err := show(r)
		switch {
		case err != nil:
			log.Printf("%s: %v", path, err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
		case v == nil:
			w.WriteHeader(http.StatusNoContent)
		case v.Picture == nil:
			answer(w, http.StatusAccepted, map[string]float64{"progress": v.Progress})
		default:
			defer func() { _ = v.Picture.Close() }()
			w.Header().Set("Content-Type", v.ContentType)
			_, _ = io.Copy(w, v.Picture)
		}
	})
	p.Handle("DELETE "+path, func(w http.ResponseWriter, r *http.Request) {
		leave(r)
		w.WriteHeader(http.StatusNoContent)
	})
}
