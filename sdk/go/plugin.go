// Package monplug does what every plugin of monbooru needs: the hello, the
// settings, the events and the API calls, with the standard library only.
//
//	func main() {
//		p := monplug.New()
//		p.Panel("/panel/{gallery}/{image_id}", func(r *http.Request) (*monplug.Panel, error) {
//			return monplug.Blocks(monplug.Text("Hello, image " + r.PathValue("image_id"))), nil
//		})
//		log.Fatal(p.Run())
//	}
//
// The paths are the same as in plugin.toml. /api/v1/docs on your monbooru has the API and
// the calls it makes to a plugin, and the rest is at
// https://monbooru.github.io/mondocs/advanced/writing-plugins.html
package monplug

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type Plugin struct {
	// Name is the name of the folder, or MONBOORU_PLUGIN when the plugin runs on its own.
	Name string
	// URL is the address of monbooru.
	URL string
	// DataDir is where the plugin can keep files.
	DataDir string
	// OnSettings is called before the work starts, then each time the settings change.
	OnSettings func(Settings)

	managed  bool
	stdin    io.Reader
	mux      *http.ServeMux
	ready    chan struct{}
	keys     atomic.Pointer[keys]
	refused  chan struct{}
	mu       sync.Mutex
	settings Settings
	ctx      context.Context
	stop     context.CancelFunc
	work     sync.WaitGroup
}

// Token is for our calls to monbooru, Peer for its calls to us.
type keys struct {
	Token string `json:"token"`
	Peer  string `json:"peer"`
}

func New() *Plugin {
	p := &Plugin{
		Name:    os.Getenv("MONBOORU_PLUGIN"),
		URL:     strings.TrimRight(cmp.Or(os.Getenv("MONBOORU_URL"), "http://127.0.0.1:8455"), "/"),
		DataDir: cmp.Or(os.Getenv("MONBOORU_PLUGIN_DATA"), "."),
		stdin:   os.Stdin,
		mux:     http.NewServeMux(),
		ready:   make(chan struct{}),
		refused: make(chan struct{}, 1),
	}
	token := os.Getenv("MONBOORU_TOKEN")
	p.managed = token != ""
	p.keys.Store(&keys{Token: token, Peer: rand.Text()})
	p.ctx, p.stop = signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	p.mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	p.handle("POST /settings", p.takeSettings)
	return p
}

// Run starts each work in the background and returns once monbooru stops the plugin. On its own,
// a plugin first asks to be approved. It listens on MONPLUG_ADDR, and monbooru calls it at
// MONPLUG_URL if that is another address.
func (p *Plugin) Run(work ...func(context.Context)) error {
	defer p.stop()
	ln, err := net.Listen("tcp", cmp.Or(os.Getenv("MONPLUG_ADDR"), "127.0.0.1:0"))
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: p.mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer p.close(srv)

	base := "http://" + ln.Addr().String()
	if p.managed {
		// monbooru closes stdin to stop a plugin, and kills it 5 s later.
		go func() {
			_, _ = io.Copy(io.Discard, p.stdin)
			p.stop()
		}()
		err = p.hello(base)
	} else {
		err = p.pair(cmp.Or(os.Getenv("MONPLUG_URL"), base))
	}
	if p.ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return err
	}
	for _, fn := range work {
		p.Go(fn)
	}
	<-p.ctx.Done()
	return nil
}

// Go runs fn in the background. Its ctx ends when the plugin stops, and Run waits for it.
func (p *Plugin) Go(fn func(context.Context)) {
	p.work.Go(func() { fn(p.ctx) })
}

func (p *Plugin) close(srv *http.Server) {
	p.stop()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		_ = srv.Shutdown(ctx)
		p.work.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (p *Plugin) hello(base string) error {
	in := map[string]string{"base": base, "peer_token": p.keys.Load().Peer}
	var out struct {
		Settings Settings `json:"settings"`
	}
	if err := p.reach(func() error { return p.Call(p.ctx, "POST", "/plugin/hello", in, &out) }); err != nil {
		return fmt.Errorf("hello: %w", err)
	}
	p.newSettings(out.Settings)
	return nil
}

func (p *Plugin) reach(call func() error) error {
	for {
		err := call()
		if status := StatusOf(err); err == nil || status != 0 && status < 500 || p.ctx.Err() != nil {
			return err
		}
		log.Printf("monbooru does not answer, trying again: %v", err)
		pause(p.ctx, 2*time.Second)
	}
}

// Handle only lets monbooru in, for its own calls and for the pages it shows. The first calls
// wait for the settings.
func (p *Plugin) Handle(pattern string, h http.HandlerFunc) {
	p.handle(pattern, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-p.ready:
			h(w, r)
		case <-r.Context().Done():
		}
	})
}

func (p *Plugin) handle(pattern string, h http.HandlerFunc) {
	p.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		want := "Bearer " + p.keys.Load().Peer
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte(want)) != 1 {
			http.Error(w, "only monbooru may call this", http.StatusUnauthorized)
			return
		}
		h(w, r)
	})
}

func (p *Plugin) takeSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Values Settings `json:"values"`
	}
	if !read(w, r, &in) {
		return
	}
	p.newSettings(in.Values)
	w.WriteHeader(http.StatusNoContent)
}

// monbooru sends the settings again after each hello, even when nothing changed.
func (p *Plugin) newSettings(s Settings) {
	if s == nil {
		s = Settings{}
	}
	p.mu.Lock()
	first, same := p.settings == nil, reflect.DeepEqual(p.settings, s)
	p.settings = s
	p.mu.Unlock()
	if !same && p.OnSettings != nil {
		p.OnSettings(s)
	}
	if first {
		close(p.ready)
	}
}

func (p *Plugin) Settings() Settings {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.settings
}

type Settings map[string]any

// Text is for all the types except int, bool and tags. A secret is also a text.
func (s Settings) Text(key string) string { v, _ := s[key].(string); return v }

// Int is 0 when the setting is empty.
func (s Settings) Int(key string) int { v, _ := s[key].(float64); return int(v) }

func (s Settings) Bool(key string) bool { v, _ := s[key].(bool); return v }

func (s Settings) Tags(key string) []string {
	list, _ := s[key].([]any)
	tags := make([]string, 0, len(list))
	for _, v := range list {
		if tag, ok := v.(string); ok {
			tags = append(tags, tag)
		}
	}
	return tags
}

func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func read(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		http.Error(w, "not the JSON this expects: "+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
