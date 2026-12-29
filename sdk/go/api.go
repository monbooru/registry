package monplug

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Error struct {
	Status  int
	Code    string `json:"code"`
	Message string `json:"error"`
}

// Error is monbooru's sentence alone, so a plugin can show it as it is.
func (e *Error) Error() string {
	if e.Message == "" {
		return strconv.Itoa(e.Status) + " " + http.StatusText(e.Status)
	}
	return e.Message
}

// StatusOf gives the HTTP status behind an error, 0 when monbooru didn't answer.
func StatusOf(err error) int {
	var refused *Error
	if errors.As(err, &refused) {
		return refused.Status
	}
	return 0
}

// Call calls monbooru's API: route is what comes after /api/v1, in is sent as JSON and out is
// filled with the answer. Both can be nil.
func (p *Plugin) Call(ctx context.Context, method, route string, in, out any) error {
	var body io.Reader
	kind := ""
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, kind = bytes.NewReader(data), "application/json"
	}
	resp, err := p.Send(ctx, method, route, kind, body)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Send is Call for anything that isn't JSON. Close the body of the answer.
func (p *Plugin) Send(ctx context.Context, method, route, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, p.URL+"/api/v1"+route, body)
	if err != nil {
		return nil, err
	}
	if token := p.keys.Load().Token; token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 300 {
		return resp, nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnauthorized && !p.managed && !strings.HasPrefix(route, "/pair/") {
		select {
		case p.refused <- struct{}{}:
		default:
		}
	}
	refused := &Error{Status: resp.StatusCode}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(refused)
	return nil, refused
}

// In gives the ?gallery= of a route. Without it, monbooru uses the gallery open in its pages.
func In(gallery string) string { return "?gallery=" + url.QueryEscape(gallery) }

// Image only has some of the fields, GET /images/{id} has them all.
type Image struct {
	ID       int64  `json:"id"`
	SHA256   string `json:"sha256"`
	Path     string `json:"canonical_path"`
	FileType string `json:"file_type"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Tags     []Tag  `json:"tags"`
	// Data has the data of every plugin, by PLUGIN.KEY.
	Data map[string]any `json:"data"`
}

type Tag struct {
	Name     string `json:"name"`
	Category string `json:"category"`
}

func (p *Plugin) Image(ctx context.Context, gallery string, id int64) (Image, error) {
	var img Image
	err := p.Call(ctx, "GET", fmt.Sprintf("/images/%d", id)+In(gallery), nil, &img)
	return img, err
}

// Still gives the file of the image, or a WebP for AVIF and JPEG XL.
func (p *Plugin) Still(ctx context.Context, gallery string, id int64) (io.ReadCloser, error) {
	resp, err := p.Send(ctx, "GET", fmt.Sprintf("/images/%d/still", id)+In(gallery), "", nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (p *Plugin) Count(ctx context.Context, gallery, query string) (int, error) {
	var page struct {
		Total int `json:"total"`
	}
	err := p.Call(ctx, "GET", "/images/search"+In(gallery)+"&limit=1&q="+url.QueryEscape(query), nil, &page)
	return page.Total, err
}

const codeBadCursor = "bad_cursor"

// Images goes through a search, newest first. Changes made meanwhile don't make it skip or
// repeat an image.
func (p *Plugin) Images(ctx context.Context, gallery, query string) iter.Seq2[Image, error] {
	const limit = 200
	return func(yield func(Image, error) bool) {
		route := "/images/search" + In(gallery) + fmt.Sprintf("&sort=newest&limit=%d&q=%s", limit, url.QueryEscape(query))
		for seen := []Image{}; ; {
			var page struct {
				Results []Image `json:"results"`
			}
			after := ""
			if len(seen) > 0 {
				after = fmt.Sprintf("&after=%d", seen[len(seen)-1].ID)
			}
			err := p.Call(ctx, "GET", route+after, nil, &page)
			// The last image was deleted meanwhile, so continue from the one before.
			var refused *Error
			if errors.As(err, &refused) && refused.Code == codeBadCursor && len(seen) > 1 {
				seen = seen[:len(seen)-1]
				continue
			}
			if err != nil {
				yield(Image{}, err)
				return
			}
			for _, img := range page.Results {
				if !yield(img, nil) {
					return
				}
			}
			if len(page.Results) < limit {
				return
			}
			seen = page.Results
		}
	}
}

// AddTags takes "category:name" or just the name.
func (p *Plugin) AddTags(ctx context.Context, gallery string, id int64, tags ...string) error {
	return p.Call(ctx, "POST", fmt.Sprintf("/images/%d/tags", id)+In(gallery), map[string]any{"tags": tags}, nil)
}

// RemoveTags only removes what the plugin added. A tag that someone else added too stays.
func (p *Plugin) RemoveTags(ctx context.Context, gallery string, id int64, tags ...string) error {
	return p.Call(ctx, "POST", fmt.Sprintf("/images/%d/tags", id)+In(gallery), map[string]any{"remove": tags}, nil)
}

// Key gives NAME.KEY, as used in Image.Data and in data: searches.
func (p *Plugin) Key(key string) string { return p.Name + "." + key }

// SetData takes numbers or texts of 256 characters, for 1 to 10,000 images. A plugin has 32 keys
// at most in a gallery.
func (p *Plugin) SetData(ctx context.Context, gallery, key string, values map[int64]any) error {
	byID := make(map[string]any, len(values))
	for id, v := range values {
		byID[strconv.FormatInt(id, 10)] = v
	}
	return p.Call(ctx, "PUT", "/images/data/"+key+In(gallery), map[string]any{"values": byID}, nil)
}

// Galleries gives the names of the open galleries. There is no id, and the user can rename one.
func (p *Plugin) Galleries(ctx context.Context) ([]string, error) {
	var list []struct {
		Name string `json:"name"`
	}
	err := p.Call(ctx, "GET", "/galleries", nil, &list)
	names := make([]string, len(list))
	for i, g := range list {
		names[i] = g.Name
	}
	return names, err
}

// EachGallery runs fn for all the galleries at once, and for the ones added later. The ctx of fn
// ends when its gallery is removed.
func (p *Plugin) EachGallery(ctx context.Context, fn func(ctx context.Context, gallery string)) {
	running := map[string]context.CancelFunc{}
	for ctx.Err() == nil {
		names, err := p.Galleries(ctx)
		if err == nil {
			open := map[string]bool{}
			for _, name := range names {
				open[name] = true
				if running[name] == nil {
					own, cancel := context.WithCancel(ctx)
					running[name] = cancel
					p.Go(func(context.Context) { fn(own, name) })
				}
			}
			for name, cancel := range running {
				if !open[name] {
					cancel()
					delete(running, name)
				}
			}
		}
		pause(ctx, time.Minute)
	}
	for _, cancel := range running {
		cancel()
	}
}
