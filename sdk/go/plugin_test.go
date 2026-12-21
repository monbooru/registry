package monplug

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestManagedLife(t *testing.T) {
	f := newFake(t)
	p := f.managed()
	var changes atomic.Int32
	p.OnSettings = func(Settings) { changes.Add(1) }
	ended := false
	p.run(func(ctx context.Context) { <-ctx.Done(); ended = true })

	hello := f.got("POST", "/plugin/hello")[0]
	if hello.token != "Bearer the-token" || !strings.HasPrefix(hello.body["base"].(string), "http://127.0.0.1:") {
		t.Errorf("hello: %+v", hello)
	}
	s := p.Settings()
	if s.Int("below") != 1600 || s.Text("what") != "fumo" || !s.Bool("on") || !slices.Equal(s.Tags("tags"), []string{"a", "b"}) || s.Int("keep") != 0 || s.Text("none") != "" {
		t.Errorf("settings: %v", s)
	}

	if code, body := p.ask("GET", "/health", nil); code != 200 || body != `{"status":"ok"}` {
		t.Errorf("health: %d %s", code, body)
	}
	base := hello.body["base"].(string)
	for _, secret := range []string{"", "the-token", "guess"} {
		if code, _ := ask(t, base, secret, "POST", "/settings", map[string]any{"values": map[string]any{}}); code != 401 {
			t.Errorf("settings with the secret %q: %d", secret, code)
		}
	}
	// monbooru sends them again after the hello.
	if code, body := p.ask("POST", "/settings", map[string]any{"values": s}); code != 204 || changes.Load() != 1 {
		t.Errorf("the same settings: %d %s, %d changes", code, body, changes.Load())
	}
	if p.ask("POST", "/settings", map[string]any{"values": map[string]any{"below": 10}}); p.Settings().Int("below") != 10 || changes.Load() != 2 {
		t.Errorf("new settings: %v, %d changes", p.Settings(), changes.Load())
	}

	if err := p.stop(); err != nil || !ended {
		t.Errorf("stopped with %v, its work ended: %v", err, ended)
	}
}

func TestHelloWaitsAndGivesUp(t *testing.T) {
	f := newFake(t)
	p := f.managed()
	f.mux = http.NewServeMux()
	f.json("POST /api/v1/plugin/hello", 401, map[string]string{"code": "unauthorized", "error": "missing or invalid bearer token"})
	open, _ := io.Pipe()
	p.Plugin.stdin = open
	var refused *Error
	if err := p.Run(); !errors.As(err, &refused) || refused.Code != "unauthorized" {
		t.Errorf("a token monbooru dropped: %v", err)
	}
}

func TestSurfaces(t *testing.T) {
	f := newFake(t)
	f.json("POST /api/v1/tasks", 201, map[string]int{"id": 1})
	p := f.managed()
	var click Click
	p.Relay("/do/{what}", func(_ context.Context, c Click) (Reply, error) {
		click = c
		switch c.Form.Text("note") {
		case "bad":
			return Reply{}, errors.New("no such note")
		case "later":
			return Reply{Message: "not now", Warn: true}, nil
		}
		return Reply{Message: "done", Refresh: true}, nil
	})
	p.Panel("/box/{gallery}/{tag}", func(r *http.Request) (*Panel, error) {
		switch r.PathValue("tag") {
		case "none":
			return nil, nil
		case "broken":
			return nil, errors.New("broken")
		}
		panel := Blocks(Text(r.PathValue("gallery")+" "+r.PathValue("tag")), Pair("a", "b"), Meter("m", 0), Tags("t", "artist:x"), Link("all", "artist:x"), Images(1, 2),
			Table([]string{"h"}, [][]string{{"c"}}), Notice(Warn, "n"), Button("go", "/do/it", "Sure?"), OpenButton("see", "/see"),
			Form("save", "/do/it", Field{Key: "note", Type: "text", Label: "Note", Value: "x"}))
		panel.Refresh = 2
		return panel, nil
	})
	p.Status("/status", func() (string, string) { return Warn, "3 queued" })
	p.Schedule("/nightly", func(ctx context.Context, gallery string) (*Task, error) {
		switch gallery {
		case "empty":
			return nil, nil
		case "broken":
			return nil, errors.New("no")
		}
		return p.Task(ctx, "work", 3)
	})
	var left atomic.Bool
	p.Variant("/copy/{sha256}", func(r *http.Request) (*Variant, error) {
		switch r.PathValue("sha256") {
		case "ready":
			return &Variant{Picture: io.NopCloser(strings.NewReader("PNG")), ContentType: "image/png"}, nil
		case "working":
			return &Variant{Progress: 0.5}, nil
		}
		return nil, nil
	}, func(*http.Request) { left.Store(true) })
	p.run()

	for _, c := range []struct {
		method, path string
		body         any
		code         int
		want         string
	}{
		{"POST", "/do/it", map[string]any{"gallery": "main", "slot": "relations-panel", "button": "go", "scope": map[string]any{"pair": map[string]int{"a": 1, "b": 2}}}, 200, `{"message":"done","ok":true,"refresh":true}`},
		{"POST", "/do/it", map[string]any{"form": map[string]any{"note": "bad"}}, 200, `{"message":"no such note","ok":false,"refresh":false}`},
		{"POST", "/do/it", map[string]any{"form": map[string]any{"note": "later"}}, 200, `{"level":"warn","message":"not now","ok":false,"refresh":false}`},
		{"GET", "/box/main/artist:a%2Fb", nil, 200, `{"blocks":[{"text":"main artist:a/b"},{"pair":["a","b"]},{"label":"m","meter":0},{"label":"t","tags":["artist:x"]},{"link":"all","search":"artist:x"},{"images":[1,2]},` +
			`{"table":{"head":["h"],"rows":[["c"]]}},{"level":"warn","notice":"n"},{"button":"go","confirm":"Sure?","mode":"relay","path":"/do/it"},{"button":"see","mode":"open","path":"/see"},` +
			`{"form":[{"key":"note","type":"text","label":"Note","value":"x"}],"path":"/do/it","submit":"save"}],"refresh":2}`},
		{"GET", "/box/main/none", nil, 204, ""},
		{"GET", "/box/main/broken", nil, 500, "broken"},
		{"GET", "/status", nil, 200, `{"level":"warn","text":"3 queued"}`},
		{"POST", "/nightly", map[string]any{"gallery": "main", "phase": "nightly"}, 202, `{"task":1}`},
		{"POST", "/nightly", map[string]any{"gallery": "broken"}, 500, "no"},
		{"POST", "/nightly", map[string]any{"gallery": "empty"}, 204, ""},
		{"GET", "/copy/ready", nil, 200, "PNG"},
		{"GET", "/copy/working", nil, 202, `{"progress":0.5}`},
		{"GET", "/copy/none", nil, 204, ""},
		{"DELETE", "/copy/working", nil, 204, ""},
	} {
		if code, body := p.ask(c.method, c.path, c.body); code != c.code || body != c.want {
			t.Errorf("%s %s: %d %s, not %d %s", c.method, c.path, code, body, c.code, c.want)
		}
	}
	p.ask("POST", "/do/a%2Fb", map[string]any{"gallery": "main", "scope": map[string]any{"pair": map[string]int{"a": 1, "b": 2}, "image_ids": []int{4}, "tag": map[string]any{"id": 5, "name": "x", "category": "artist"}, "collection": map[string]any{"id": 6, "name": "c"}}})
	if what := click.Request.PathValue("what"); what != "a/b" {
		t.Errorf("path value %q", what)
	}
	if s := click.Scope; s.Pair.A != 1 || s.Pair.B != 2 || s.ImageIDs[0] != 4 || s.Tag.Category != "artist" || s.Collection.ID != 6 {
		t.Errorf("scope: %+v", s)
	}
	if !left.Load() {
		t.Error("the viewer left and the plugin was not told")
	}
	_ = p.stop()
}

func TestFollow(t *testing.T) {
	f := newFake(t)
	asked := func() (cursors []string) {
		for _, c := range f.got("GET", "/events") {
			q, _ := url.ParseQuery(c.query)
			if q.Get("limit") == "1" {
				cursors = append(cursors, "newest")
				continue
			}
			cursors = append(cursors, q.Get("log_id")+"/"+q.Get("after")+q.Get("self"))
		}
		return cursors
	}
	f.mux.HandleFunc("GET /api/v1/events", func(w http.ResponseWriter, r *http.Request) {
		event := func(seq int) map[string]any {
			return map[string]any{"seq": seq, "at": "2026-12-12T10:00:00Z", "type": "image.added", "image_id": seq * 10, "data": map[string]string{"path": "/a"}}
		}
		switch len(asked()) {
		case 1:
			answer(w, 200, map[string]any{"log_id": "one", "events": []any{event(1)}, "next": 1, "newest": 3})
		case 2:
			answer(w, 200, map[string]any{"log_id": "one", "events": []any{event(4), event(5)}, "next": 5})
		case 3:
			answer(w, 410, map[string]any{"error": "gone", "code": "gone", "log_id": "two", "oldest": 7})
		case 4:
			answer(w, 200, map[string]any{"log_id": "two", "events": []any{event(8)}, "next": 8, "newest": 11})
		case 5:
			answer(w, 200, map[string]any{"log_id": "two", "events": []any{event(12)}, "next": 12})
		default:
			<-r.Context().Done()
		}
	})
	p := f.managed()
	var seen []string
	follow := func(ctx context.Context) {
		p.Follow(ctx, "my gallery", Follower{
			Types:  []string{"image.added"},
			Rescan: func(context.Context) error { seen = append(seen, "rescan"); return nil },
			Handle: func(_ context.Context, e Event) error {
				seen = append(seen, fmt.Sprintf("%d:%s", e.ImageID, e.Data))
				return errors.New("lost, and the next one comes")
			},
		})
	}
	p.run(follow)
	eventually(t, "the second log", func() bool { return len(asked()) == 6 })
	_ = p.stop()
	want := []string{"rescan", `40:{"path":"/a"}`, `50:{"path":"/a"}`, "rescan", `120:{"path":"/a"}`}
	if !slices.Equal(seen, want) || !slices.Equal(asked(), []string{"newest", "one/3", "one/5", "newest", "two/11", "two/12"}) {
		t.Errorf("seen %v, asked %v", seen, asked())
	}

	seen = nil
	again := New()
	again.DataDir = p.DataDir
	p.Plugin = again
	p.run(follow)
	eventually(t, "reading on", func() bool { return len(asked()) == 7 })
	_ = p.stop()
	if asked()[6] != "two/12" || len(seen) != 0 {
		t.Errorf("after a restart: asked %s, seen %v", asked()[6], seen)
	}
}

func TestAnEventAgain(t *testing.T) {
	f := newFake(t)
	f.mux.HandleFunc("GET /api/v1/events", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("self") != "1" {
			t.Errorf("asked %s", r.URL.RawQuery)
		}
		if r.Form.Get("limit") == "1" {
			answer(w, 200, map[string]any{"log_id": "one", "newest": 3})
			return
		}
		answer(w, 200, map[string]any{"log_id": "one", "events": []any{map[string]any{"seq": 4, "type": "tag.deleted"}, map[string]any{"seq": 5, "type": "tag.deleted"}}, "next": 5})
	})
	p := f.managed()
	var seen []int64
	var heard atomic.Bool
	p.run(func(ctx context.Context) {
		p.Follow(ctx, "main", Follower{Types: []string{"tag.deleted"}, Self: true, Handle: func(_ context.Context, e Event) error {
			seen = append(seen, e.Seq)
			heard.Store(true)
			return fmt.Errorf("not now: %w", ErrAgain)
		}})
	})
	eventually(t, "the event", heard.Load)
	_ = p.stop()
	raw, _ := os.ReadFile(filepath.Join(p.DataDir, "events-main.json"))
	if !slices.Equal(seen, []int64{4}) || string(raw) != `{"log_id":"one","next":3}` {
		t.Errorf("heard %v, the cursor is %s: the first event has to come again", seen, raw)
	}
}

func TestEachGallery(t *testing.T) {
	f := newFake(t)
	f.json("GET /api/v1/galleries", 200, []map[string]string{{"name": "a"}, {"name": "b"}})
	p := f.managed()
	var on atomic.Int32
	p.run(func(ctx context.Context) {
		p.EachGallery(ctx, func(ctx context.Context, _ string) { on.Add(1); <-ctx.Done(); on.Add(-1) })
	})
	eventually(t, "both galleries", func() bool { return on.Load() == 2 })
	if err := p.stop(); err != nil || on.Load() != 0 {
		t.Errorf("stopped with %v, %d still on", err, on.Load())
	}
}

func TestTasksAndNotices(t *testing.T) {
	f := newFake(t)
	f.json("POST /api/v1/tasks", 201, map[string]int{"id": 7})
	f.json("PATCH /api/v1/tasks/7", 200, map[string]bool{"cancel": true})
	f.json("DELETE /api/v1/tasks/7", 204, nil)
	f.json("POST /api/v1/notices", 429, map[string]string{"code": "too_many_notices", "error": "five a minute"})
	p := f.managed()
	ctx := context.Background()
	task, err := p.Task(ctx, "scoring", 12)
	if err != nil || f.got("POST", "/tasks")[0].raw != `{"label":"scoring","total":12}` {
		t.Fatalf("task: %v", err)
	}
	if err := task.Progress(ctx, 3, "main"); !errors.Is(err, ErrCancelled) {
		t.Errorf("a cancelled task: %v", err)
	}
	if err := task.Progress(ctx, 4, "main"); err != nil || len(f.got("PATCH", "/tasks/7")) != 1 {
		t.Errorf("twice in a second: %v", err)
	}
	task.End()
	if len(f.got("DELETE", "/tasks/7")) != 1 {
		t.Error("the task was not ended")
	}
	var refused *Error
	err = p.Notice(ctx, Info, "hi")
	if !errors.As(err, &refused) || refused.Status != 429 || refused.Code != "too_many_notices" {
		t.Errorf("a sixth notice: %v", err)
	}
	if strings.Contains(err.Error(), "429") || strings.Contains(err.Error(), "too_many_notices") {
		t.Errorf("the refusal reads %q, not monbooru's sentence", err)
	}
}

func TestImagesWalk(t *testing.T) {
	f := newFake(t)
	f.mux.HandleFunc("GET /api/v1/images/search", func(w http.ResponseWriter, r *http.Request) {
		first, n := 1, 200
		if r.FormValue("after") == "200" {
			first, n = 201, 5
		}
		var out []Image
		for i := range n {
			out = append(out, Image{ID: int64(first + i)})
		}
		answer(w, 200, map[string]any{"total": 205, "results": out})
	})
	f.json("PUT /api/v1/images/data/score", 200, nil)
	p := f.managed()
	n := int64(0)
	for img, err := range p.Images(context.Background(), "main", "a OR b") {
		if n++; err != nil || img.ID != n {
			t.Fatalf("image %d: %d, %v", n, img.ID, err)
		}
	}
	if total, err := p.Count(context.Background(), "main", ""); n != 205 || total != 205 || err != nil {
		t.Errorf("walked %d, counted %d, %v", n, total, err)
	}
	if err := p.SetData(context.Background(), "main", "score", map[int64]any{12: 0.5}); err != nil || f.got("PUT", "/images/data/score")[0].raw != `{"values":{"12":0.5}}` {
		t.Errorf("data: %v", err)
	}
}

func TestImagesWalkPastADeletedImage(t *testing.T) {
	f := newFake(t)
	f.mux.HandleFunc("GET /api/v1/images/search", func(w http.ResponseWriter, r *http.Request) {
		switch r.FormValue("after") {
		case "":
			var out []Image
			for i := range 200 {
				out = append(out, Image{ID: int64(1 + i)})
			}
			answer(w, 200, map[string]any{"results": out})
		case "199", "200":
			answer(w, 400, map[string]string{"code": "bad_cursor", "error": "the image named by after is gone"})
		case "198":
			answer(w, 200, map[string]any{"results": []Image{{ID: 201}, {ID: 202}}})
		}
	})
	p := f.managed()
	last := int64(0)
	for img, err := range p.Images(context.Background(), "main", "") {
		if err != nil || img.ID != last+1 {
			t.Fatalf("after %d: %d, %v", last, img.ID, err)
		}
		last = img.ID
	}
	if last != 202 {
		t.Errorf("stopped at %d", last)
	}
}

func TestVisible(t *testing.T) {
	for level, want := range map[string]string{"": "", "explicit": "", "sensitive": "-rating:questionable -rating:explicit", "none": ""} {
		if got := Visible(&http.Request{Header: http.Header{"X-Monbooru-Ceiling": {level}}}); got != want {
			t.Errorf("under %q: %q, not %q", level, got, want)
		}
	}
}

func TestInfer(t *testing.T) {
	f := newFake(t)
	looks := 0
	f.json("POST /api/v1/infer", 202, map[string]string{"job": "j"})
	f.mux.HandleFunc("GET /api/v1/infer/j", func(w http.ResponseWriter, _ *http.Request) {
		looks++
		answer(w, 200, map[string]int{"done": looks, "total": 2})
	})
	f.mux.HandleFunc("GET /api/v1/infer/j/result", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "PNG") })
	f.json("DELETE /api/v1/infer/j", 204, nil)
	p := f.managed()
	var steps []int
	out, err := p.Infer(context.Background(), "realesrgan-x4", "main", 12, func(done, _ int) { steps = append(steps, done) })
	if err != nil {
		t.Fatal(err)
	}
	png, _ := io.ReadAll(out)
	if len(f.got("DELETE", "/infer/j")) != 0 {
		t.Error("the result was dropped while it is read")
	}
	_ = out.Close()
	if sent := f.got("POST", "/infer")[0]; string(png) != "PNG" || !slices.Equal(steps, []int{1, 2}) || len(f.got("DELETE", "/infer/j")) != 1 ||
		sent.raw != `{"image_id":12,"model":"realesrgan-x4"}` || sent.query != "gallery=main" {
		t.Errorf("got %q, steps %v, sent %+v", png, steps, sent)
	}

	looks = 0
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := p.InferFile(ctx, "realesrgan-x4", strings.NewReader("pixels"), func(int, int) { cancel() }); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	if sent := f.got("POST", "/infer")[1].raw; !strings.Contains(sent, "pixels") || !strings.Contains(sent, "realesrgan-x4") || len(f.got("DELETE", "/infer/j")) != 2 {
		t.Errorf("the job of a cancelled call stays; sent %q", sent)
	}
}

func TestStartInferSaysARefusalBeforeAnyWait(t *testing.T) {
	f := newFake(t)
	f.json("POST /api/v1/infer", 409, map[string]string{"code": "no_model", "error": "no worker holds realesrgan-x4"})
	p := f.managed()
	_, err := p.StartInfer(context.Background(), "realesrgan-x4", "main", 12)
	if StatusOf(err) != 409 || err.Error() != "no worker holds realesrgan-x4" {
		t.Errorf("refused: %v", err)
	}
	if len(f.got("GET", "/infer/")) != 0 {
		t.Error("a refused run was waited on")
	}
}

func TestPairing(t *testing.T) {
	f := newFake(t)
	polls := 0
	f.json("POST /api/v1/pair/request", 200, map[string]string{"request_id": "r1", "status": "pending"})
	f.mux.HandleFunc("GET /api/v1/pair/status", func(w http.ResponseWriter, _ *http.Request) {
		if polls++; polls == 1 {
			answer(w, 200, map[string]string{"status": "pending"})
			return
		}
		answer(w, 200, map[string]string{"status": "approved", "token": "paired-token"})
	})
	checks := 200
	f.mux.HandleFunc("POST /api/v1/pair/check", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, checks, map[string]string{"status": "approved"})
	})
	f.json("GET /api/v1/plugin/settings", 200, map[string]any{"values": map[string]any{"below": 5}})
	t.Setenv("MONBOORU_URL", f.url)
	t.Setenv("MONBOORU_TOKEN", "")
	t.Setenv("MONBOORU_PLUGIN", "alone")
	t.Setenv("MONBOORU_PLUGIN_DATA", t.TempDir())

	t.Chdir(t.TempDir())
	if err := New().Run(); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("without a plugin.toml: %v", err)
	}
	const manifest = "contract = 2\ngrants = [\"read\"]\n"
	if err := os.WriteFile("plugin.toml", []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	start := func() (*Plugin, chan error) {
		p := New()
		done := make(chan error, 1)
		go func() { done <- p.Run() }()
		eventually(t, "the settings", func() bool { return p.Settings() != nil })
		return p, done
	}
	p, done := start()
	offer := f.got("POST", "/pair/request")[0]
	if offer.body["app"] != "alone" || offer.body["contract"] != 2.0 || offer.body["manifest"] != manifest || offer.token != "" {
		t.Errorf("offer: %+v", offer)
	}
	if got := f.got("GET", "/plugin/settings")[0].token; got != "Bearer paired-token" || p.Settings().Int("below") != 5 {
		t.Errorf("settings read with %q: %v", got, p.Settings())
	}
	p.stop()
	if err := <-done; err != nil {
		t.Error(err)
	}

	_, done = start()
	if n := len(f.got("POST", "/pair/request")); n != 1 {
		t.Errorf("%d offers after a restart", n)
	}
	base := f.got("POST", "/pair/check")[0].body["url"].(string)
	if code, _ := ask(t, base, offer.body["peer_token"].(string), "POST", "/api/v1/pair/remove", nil); code != 204 {
		t.Errorf("remove: %d", code)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("MONBOORU_PLUGIN_DATA"), "credentials.json")); !os.IsNotExist(err) {
		t.Errorf("the secrets stay after a removal: %v", err)
	}

	p, done = start()
	p.stop()
	if err := <-done; err != nil {
		t.Error(err)
	}
	checks = 401
	p, done = start()
	if n := len(f.got("POST", "/pair/request")); n != 3 {
		t.Errorf("%d offers once monbooru forgot the pairing", n)
	}
	p.stop()
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestARefusalWithoutASentenceSaysItsStatus(t *testing.T) {
	f := newFake(t)
	f.mux.HandleFunc("GET /api/v1/images/7", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "Bad Gateway", 502) })
	p := f.managed()
	_, err := p.Image(context.Background(), "", 7)
	if StatusOf(err) != 502 || err.Error() != "502 Bad Gateway" {
		t.Errorf("err = %q", err)
	}
}

func TestALostPairingOffersAgain(t *testing.T) {
	f := newFake(t)
	var offers, lost atomic.Int32
	f.mux.HandleFunc("POST /api/v1/pair/request", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, 200, map[string]string{"request_id": fmt.Sprint("r", offers.Add(1)), "status": "pending"})
	})
	f.mux.HandleFunc("GET /api/v1/pair/status", func(w http.ResponseWriter, r *http.Request) {
		answer(w, 200, map[string]string{"status": "approved", "token": "token-" + r.URL.Query().Get("id")})
	})
	paired := func(r *http.Request) bool {
		return r.Header.Get("Authorization") == "Bearer token-r2" || r.Header.Get("Authorization") == "Bearer token-r1" && lost.Load() == 0
	}
	f.mux.HandleFunc("POST /api/v1/pair/check", func(w http.ResponseWriter, r *http.Request) {
		if !paired(r) {
			answer(w, 401, map[string]string{"code": "unauthorized"})
			return
		}
		answer(w, 200, map[string]string{"status": "approved"})
	})
	f.mux.HandleFunc("GET /api/v1/images/7", func(w http.ResponseWriter, r *http.Request) {
		if !paired(r) {
			answer(w, 401, map[string]string{"code": "unauthorized"})
			return
		}
		answer(w, 200, map[string]any{"id": 7})
	})
	f.json("GET /api/v1/plugin/settings", 200, map[string]any{"values": map[string]any{"below": 5}})
	t.Setenv("MONBOORU_URL", f.url)
	t.Setenv("MONBOORU_TOKEN", "")
	t.Setenv("MONBOORU_PLUGIN", "alone")
	t.Setenv("MONBOORU_PLUGIN_DATA", t.TempDir())
	t.Chdir(t.TempDir())
	if err := os.WriteFile("plugin.toml", []byte("contract = 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := New()
	done := make(chan error, 1)
	go func() { done <- p.Run() }()
	eventually(t, "the settings", func() bool { return p.Settings() != nil })

	lost.Store(1)
	if _, err := p.Image(context.Background(), "", 7); StatusOf(err) != 401 {
		t.Fatalf("with the pairing gone: %v", err)
	}
	eventually(t, "the second offer", func() bool { return len(f.got("GET", "/plugin/settings")) == 2 })
	if n := offers.Load(); n != 2 {
		t.Errorf("%d offers", n)
	}
	if img, err := p.Image(context.Background(), "", 7); err != nil || img.ID != 7 {
		t.Errorf("once approved again: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(os.Getenv("MONBOORU_PLUGIN_DATA"), "credentials.json"))
	if !strings.Contains(string(raw), "token-r2") {
		t.Errorf("credentials kept: %s", raw)
	}
	p.stop()
	if err := <-done; err != nil {
		t.Error(err)
	}
}
