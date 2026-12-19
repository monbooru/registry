package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	monplug "github.com/monbooru/registry/sdk/go"
)

// It has one image, 4 x 2 with a red pixel at the top left.
type monbooru struct {
	mu         sync.Mutex
	base, peer string
	replaced   image.Image
	added      image.Image
	relation   string
	notice     string
	tasks      int
}

func (m *monbooru) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	say := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	sent := func() image.Image {
		file, _, err := r.FormFile("file")
		if err != nil {
			return nil
		}
		img, _ := png.Decode(file)
		return img
	}
	switch route := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v1"); route {
	case "POST /plugin/hello":
		var in struct {
			Base string `json:"base"`
			Peer string `json:"peer_token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		m.base, m.peer = in.Base, in.Peer
		say(map[string]any{"settings": map[string]any{}})
	case "GET /images/7/still":
		img := image.NewRGBA(image.Rect(0, 0, 4, 2))
		img.Set(0, 0, color.RGBA{R: 255, A: 255})
		_ = png.Encode(w, img)
	case "POST /images/7/file":
		m.replaced = sent()
		say(map[string]any{"id": 7})
	case "POST /images":
		m.added = sent()
		say(map[string]any{"image": map[string]any{"id": 8}, "warnings": []string{"a warning"}})
	case "POST /relations":
		body, _ := io.ReadAll(r.Body)
		m.relation = string(body)
		w.WriteHeader(http.StatusNoContent)
	case "POST /tasks":
		m.tasks++
		say(map[string]any{"id": 1})
	case "PATCH /tasks/1":
		say(map[string]any{"cancel": false})
	case "DELETE /tasks/1":
		m.tasks--
	case "POST /notices":
		body, _ := io.ReadAll(r.Body)
		m.notice = string(body)
	default:
		http.Error(w, route, http.StatusNotFound)
	}
}

func (m *monbooru) call(t *testing.T, method, path, kind, body string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, m.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+m.peer)
	req.Header.Set("Content-Type", kind)
	req.Header.Set("X-Forwarded-Host", "booru.lan:8455")
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	return resp, string(data)
}

func start(t *testing.T) *monbooru {
	t.Helper()
	m := &monbooru{}
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	stdin, stop, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stdin
	os.Stdin = stdin
	for k, v := range map[string]string{"MONBOORU_URL": srv.URL, "MONBOORU_TOKEN": "t", "MONBOORU_PLUGIN": "x", "MONBOORU_PLUGIN_DATA": t.TempDir()} {
		t.Setenv(k, v)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		main()
	}()
	t.Cleanup(func() {
		_ = stop.Close()
		<-ended
		os.Stdin = was
	})
	for range 100 {
		m.mu.Lock()
		up := m.base != ""
		m.mu.Unlock()
		if up {
			return m
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no hello")
	return nil
}

func red(img image.Image, x, y int) bool {
	r, g, _, _ := img.At(x, y).RGBA()
	return r > 0xf000 && g < 0x1000
}

func TestRotateTurnsTheImageClockwise(t *testing.T) {
	m := start(t)
	_, body := m.call(t, "POST", "/rotate", "application/json", `{"gallery": "main", "scope": {"image_ids": [7]}}`)
	if !strings.Contains(body, `"message":"Rotated."`) || !strings.Contains(body, `"refresh":true`) {
		t.Errorf("the button says %s", body)
	}
	if got := m.replaced.Bounds().Size(); got != image.Pt(2, 4) || !red(m.replaced, 1, 0) {
		t.Errorf("written back: %v, the red pixel at its top right is %v", got, red(m.replaced, 1, 0))
	}
}

func TestASelectionRunsAsATaskPastABadImage(t *testing.T) {
	m := start(t)
	_, body := m.call(t, "POST", "/rotate", "application/json", `{"gallery": "main", "scope": {"image_ids": [9, 7]}}`)
	if !strings.Contains(body, "Rotating 2 images.") {
		t.Errorf("the button says %s", body)
	}
	for range 100 {
		m.mu.Lock()
		said, turned, tasks := m.notice, m.replaced != nil, m.tasks
		m.mu.Unlock()
		if said != "" && tasks == 0 {
			if !turned || !strings.Contains(said, "rotated 1 of 2") || !strings.Contains(said, "warn") {
				t.Errorf("the second image turned %v, the notice %s", turned, said)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the task does not end")
}

func TestCropKeepsTheBox(t *testing.T) {
	m := start(t)
	path := "/crop/main/7?back=" + url.QueryEscape("http://booru.lan:8455/images/7?from=search")
	if _, body := m.call(t, "GET", path, "", ""); !strings.Contains(body, `src="7/picture"`) {
		t.Errorf("the page: %.300s", body)
	}
	if _, body := m.call(t, "GET", "/crop/main/7/picture", "", ""); !bytes.HasPrefix([]byte(body), []byte("\x89PNG")) {
		t.Errorf("the picture: %.20q", body)
	}

	const form = "application/x-www-form-urlencoded"
	resp, _ := m.call(t, "POST", path, form, "x=0&y=0&w=3&h=1&mode=replace")
	if to := resp.Header.Get("Location"); resp.StatusCode != http.StatusSeeOther || to != "http://booru.lan:8455/images/7?from=search" {
		t.Errorf("after the save: %d to %s", resp.StatusCode, to)
	}
	if got := m.replaced.Bounds().Size(); got != image.Pt(3, 1) || !red(m.replaced, 0, 0) {
		t.Errorf("replaced by %v", got)
	}

	m.call(t, "POST", path, form, "x=1&y=1&w=99&h=99&mode=version")
	if got := m.added.Bounds().Size(); got != image.Pt(3, 1) {
		t.Errorf("added %v", got)
	}
	if m.relation != `{"a":7,"b":8,"type":"version"}` {
		t.Errorf("relation %s", m.relation)
	}
	if resp, _ := m.call(t, "POST", path, form, "x=9&y=9&w=1&h=1&mode=replace"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a box off the image: %d", resp.StatusCode)
	}
}

func TestThePageGoesBackToMonbooruAlone(t *testing.T) {
	m := start(t)
	resp, _ := m.call(t, "POST", "/crop/main/7?back="+url.QueryEscape("http://elsewhere.example/"), "application/x-www-form-urlencoded", "x=0&y=0&w=1&h=1&mode=replace")
	if to := resp.Header.Get("Location"); to != "http://booru.lan:8455/" {
		t.Errorf("goes to %s", to)
	}
}

func TestA16BitPictureStaysOne(t *testing.T) {
	src := image.NewNRGBA64(image.Rect(0, 0, 4, 2))
	src.Set(0, 0, color.NRGBA64{R: 0x1234, G: 0x5678, B: 0x9abc, A: 0xffff})
	var b bytes.Buffer
	if err := (&monplug.Picture{Image: src, Format: "png"}).Encode(&b, turn(src)); err != nil {
		t.Fatal(err)
	}
	out, err := png.Decode(&b)
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _, _ := out.At(1, 0).RGBA(); r != 0x1234 {
		t.Errorf("%04x", r)
	}
}
