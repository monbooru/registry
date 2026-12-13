package monplug

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type call struct {
	method, path, query, token string
	body                       map[string]any
	raw                        string
}

type fake struct {
	t      *testing.T
	url    string
	mux    *http.ServeMux
	mu     sync.Mutex
	calls  []call
	hellos []map[string]any
}

func newFake(t *testing.T) *fake {
	f := &fake{t: t, mux: http.NewServeMux()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		c := call{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, token: r.Header.Get("Authorization"), raw: string(raw)}
		_ = json.Unmarshal(raw, &c.body)
		f.mu.Lock()
		f.calls = append(f.calls, c)
		f.mu.Unlock()
		r.Body = io.NopCloser(bytes.NewReader(raw))
		f.mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	f.url = srv.URL
	f.mux.HandleFunc("POST /api/v1/plugin/hello", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		f.hellos = append(f.hellos, in)
		f.mu.Unlock()
		answer(w, 200, map[string]any{"contract": 2, "settings": map[string]any{"below": 1600, "what": "fumo", "tags": []string{"a", "b"}, "on": true, "keep": nil}})
	})
	return f
}

func (f *fake) json(route string, status int, v any) {
	f.mux.HandleFunc(route, func(w http.ResponseWriter, _ *http.Request) { answer(w, status, v) })
}

func (f *fake) got(method, path string) []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []call
	for _, c := range f.calls {
		if c.method == method && c.path == "/api/v1"+path {
			out = append(out, c)
		}
	}
	return out
}

type running struct {
	*Plugin
	f       *fake
	stdin   io.Closer
	stopped chan error
}

func (f *fake) managed() *running {
	f.t.Setenv("MONBOORU_URL", f.url)
	f.t.Setenv("MONBOORU_TOKEN", "the-token")
	f.t.Setenv("MONBOORU_PLUGIN", "quality")
	f.t.Setenv("MONBOORU_PLUGIN_DATA", f.t.TempDir())
	return &running{Plugin: New(), f: f, stopped: make(chan error, 1)}
}

func (r *running) run(work ...func(context.Context)) {
	r.f.t.Helper()
	r.Plugin.stdin, r.stdin = io.Pipe()
	r.f.t.Cleanup(func() { _ = r.stdin.Close() })
	go func() { r.stopped <- r.Run(work...) }()
	eventually(r.f.t, "hello", func() bool { return len(r.f.got("POST", "/plugin/hello")) > 0 && r.Settings() != nil })
}

func (r *running) stop() error {
	_ = r.stdin.Close()
	select {
	case err := <-r.stopped:
		return err
	case <-time.After(5 * time.Second):
		r.f.t.Fatal("it did not stop when stdin closed")
		return nil
	}
}

func (r *running) ask(method, path string, body any) (int, string) {
	r.f.t.Helper()
	r.f.mu.Lock()
	hello := r.f.hellos[len(r.f.hellos)-1]
	r.f.mu.Unlock()
	return ask(r.f.t, hello["base"].(string), hello["peer_token"].(string), method, path, body)
}

func ask(t *testing.T, base, secret, method, path string, body any) (int, string) {
	t.Helper()
	data, _ := json.Marshal(body)
	req, err := http.NewRequest(method, base+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(bytes.TrimSpace(raw))
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s: not in time", what)
		}
	}
}
