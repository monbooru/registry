package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	monplug "github.com/monbooru/registry/sdk/go"
)

type monbooru struct {
	mu                sync.Mutex
	base, peer        string
	width, done, runs int
	dropped           int
	failure, refused  string
	// Holds the answer to the run until closed.
	gate chan struct{}
}

func (m *monbooru) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	gate := m.gate
	m.mu.Unlock()
	if gate != nil && r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/infer") {
		<-gate
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	say := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch route := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v1"); route {
	case "POST /plugin/hello":
		var in struct {
			Base string `json:"base"`
			Peer string `json:"peer_token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		m.base, m.peer = in.Base, in.Peer
		say(map[string]any{"settings": map[string]any{"below": 1600, "keep": 30}})
	case "GET /galleries":
		say([]any{})
	case "GET /images/7":
		say(map[string]any{"id": 7, "sha256": "abc", "width": m.width, "height": 50})
	case "POST /infer":
		if m.refused != "" {
			w.WriteHeader(http.StatusConflict)
			say(map[string]any{"code": "no_model", "error": m.refused})
			return
		}
		m.runs++
		m.done = 0
		w.WriteHeader(http.StatusAccepted)
		say(map[string]any{"job": "j"})
	case "GET /infer/j":
		say(map[string]any{"done": m.done, "total": 4, "error": m.failure})
	case "GET /infer/j/result":
		_ = png.Encode(w, image.NewGray(image.Rect(0, 0, 400, 200)))
	case "DELETE /infer/j":
		m.dropped++
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, route, http.StatusNotFound)
	}
}

func (m *monbooru) set(fn func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	fn()
}

func (m *monbooru) started(t *testing.T, n int) {
	t.Helper()
	for range 100 {
		runs := 0
		m.set(func() { runs = m.runs })
		if runs == n {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no run %d", n)
}

func (m *monbooru) call(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, m.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+m.peer)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data)
}

func (m *monbooru) until(t *testing.T, path, want string) {
	t.Helper()
	var status int
	var body string
	for range 100 {
		if status, body = m.call(t, "GET", path, ""); strings.HasPrefix(fmt.Sprint(status, " ", body), want) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s answers %d %.200s, want %s", path, status, body, want)
}

const (
	copyPath = "/copy/main/7/abc"
	boxPath  = "/box/main/abc"
	click    = `{"gallery": "main", "scope": {"image_ids": [7]}}`
)

func start(t *testing.T) (*monbooru, string) {
	t.Helper()
	m := &monbooru{width: 100}
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	stdin, stop, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stdin
	os.Stdin = stdin
	dir := t.TempDir()
	for k, v := range map[string]string{"MONBOORU_URL": srv.URL, "MONBOORU_TOKEN": "t", "MONBOORU_PLUGIN": "upscale", "MONBOORU_PLUGIN_DATA": dir} {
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
			return m, dir
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no hello")
	return nil, ""
}

func TestTheViewerGetsTheCopyOnceItIsMade(t *testing.T) {
	m, dir := start(t)
	if status, _ := m.call(t, "GET", boxPath, ""); status != http.StatusNoContent {
		t.Errorf("a box with nothing to say: %d", status)
	}
	m.until(t, copyPath, `202 {"progress":0}`)
	m.started(t, 1)
	m.set(func() { m.done = 2 })
	m.until(t, copyPath, `202 {"progress":0.5}`)
	m.until(t, boxPath, `200 {"blocks":[{"label":"Upscaling","meter":0.5}`)
	m.set(func() { m.done = 4 })
	m.until(t, copyPath, "200 \x89PNG")
	m.until(t, boxPath, `200 {"blocks":[{"pair":["Copy","400 x 200`)
	m.started(t, 1)
	m.set(func() {
		if m.dropped != 1 {
			t.Errorf("monbooru was told %d times to let go of the result", m.dropped)
		}
	})

	if _, body := m.call(t, "POST", "/drop/abc", click); !strings.Contains(body, `"ok":true`) {
		t.Errorf("drop: %s", body)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Errorf("left after the drop: %v", files)
	}
}

func TestLeavingTheImageEndsItsRunButNotTheButtons(t *testing.T) {
	m, _ := start(t)
	m.until(t, copyPath, `202 `)
	m.call(t, "DELETE", copyPath, "")
	m.until(t, boxPath, "204")

	m.call(t, "POST", "/now", click)
	m.until(t, copyPath, `202 `)
	m.call(t, "DELETE", copyPath, "")
	time.Sleep(200 * time.Millisecond)
	m.until(t, boxPath, "200")
	m.call(t, "POST", "/stop/abc", click)
	m.until(t, boxPath, "204")
}

func TestALargeImageIsShownAsItIs(t *testing.T) {
	m, _ := start(t)
	m.set(func() { m.width = 1600 })
	if status, _ := m.call(t, "GET", copyPath, ""); status != http.StatusNoContent {
		t.Errorf("the viewer gets %d", status)
	}
	if _, body := m.call(t, "POST", "/now", click); !strings.Contains(body, "Not upscaled: already 1600 px or more.") {
		t.Errorf("the button says %s", body)
	}
	m.started(t, 0)
}

func TestAFailureIsToldThenTriedAgain(t *testing.T) {
	m, _ := start(t)
	m.set(func() { m.failure = "the worker is asleep" })
	m.until(t, copyPath, "202")
	m.until(t, boxPath, `200 {"blocks":[{"level":"warn","notice":"the worker is asleep"}`)
	m.set(func() { m.failure = "" })
	m.until(t, copyPath, "202")
	m.started(t, 2)
}

func TestAnOldCopyIsForgottenAndAPathStaysInTheFolder(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MONBOORU_PLUGIN_DATA", dir)
	u := &upscale{Plugin: monplug.New(), runs: map[string]*run{}}
	for _, sha := range []string{"new", "old"} {
		if err := u.keep(sha, io.NopCloser(bytes.NewReader([]byte("x")))); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().AddDate(0, 0, -2)
	if err := os.Chtimes(u.file("old"), past, past); err != nil {
		t.Fatal(err)
	}
	u.dropOlder(time.Now().AddDate(0, 0, -1))
	if files, _ := os.ReadDir(dir); len(files) != 1 || files[0].Name() != "new.png" {
		t.Errorf("left: %v", files)
	}
	for _, sha := range []string{"../../etc/passwd", "..", "/"} {
		if filepath.Dir(u.file(sha)) != dir {
			t.Errorf("%q is %s", sha, u.file(sha))
		}
	}
}

func TestAButtonSaysARefusalAtOnce(t *testing.T) {
	m, _ := start(t)
	m.set(func() { m.refused = "no worker holds realesrgan-x4" })
	_, body := m.call(t, "POST", "/now", click)
	if !strings.Contains(body, `"level":"warn"`) || !strings.Contains(body, `"ok":false`) || !strings.Contains(body, `"message":"no worker holds realesrgan-x4"`) {
		t.Errorf("the button says %s", body)
	}
	if status, _ := m.call(t, "GET", boxPath, ""); status != http.StatusNoContent {
		t.Errorf("a refused run left a box: %d", status)
	}
	m.set(func() { m.refused = "" })
	if _, body := m.call(t, "POST", "/now", click); !strings.Contains(body, `"ok":true`) {
		t.Errorf("once a worker has it: %s", body)
	}
	m.started(t, 1)
}

func TestASecondClickWaitsForTheFirstsAnswer(t *testing.T) {
	m, _ := start(t)
	gate := make(chan struct{})
	m.set(func() { m.refused, m.gate = "no worker holds realesrgan-x4", gate })
	first := make(chan string)
	go func() {
		_, body := m.call(t, "POST", "/now", click)
		first <- body
	}()
	time.Sleep(200 * time.Millisecond)
	second := make(chan string)
	go func() {
		_, body := m.call(t, "POST", "/now", click)
		second <- body
	}()
	time.Sleep(200 * time.Millisecond)
	close(gate)
	for _, body := range []string{<-first, <-second} {
		if !strings.Contains(body, `"message":"no worker holds realesrgan-x4"`) {
			t.Errorf("a click says %s", body)
		}
	}
}
