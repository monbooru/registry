package monplug

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// monbooru starts this test binary as the plugin.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "plugin" {
		probe()
		return
	}
	os.Exit(m.Run())
}

const probeManifest = `contract = 2
command = %q
args = ["plugin"]
grants = ["read", "write"]
events = ["image.added"]
[settings.word]
type = "text"
label = "Word"
default = "seen"
`

func probe() {
	p := New()
	p.Handle("POST /crash", func(http.ResponseWriter, *http.Request) { os.Exit(3) })
	err := p.Run(func(ctx context.Context) {
		p.Follow(ctx, "main", Follower{Types: []string{"image.added"}, Handle: func(ctx context.Context, e Event) error {
			img, err := p.Image(ctx, "main", e.ImageID)
			if err == nil {
				err = p.AddTags(ctx, "main", e.ImageID, "artist:"+p.Settings().Text("word"))
			}
			if err == nil {
				err = p.SetData(ctx, "main", "width", map[int64]any{e.ImageID: img.Width})
			}
			return err
		}})
	})
	if err != nil {
		log.Fatal(err)
	}
}

type library struct {
	t         *testing.T
	base, dir string
}

const testToken = "a-token-for-the-test"

func newLibrary(t *testing.T) *library {
	bin := os.Getenv("MONBOORU_BIN")
	if bin == "" {
		t.Skip("MONBOORU_BIN is not set")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	l := &library{t: t, base: "http://" + addr, dir: t.TempDir()}
	for _, d := range []string{"gallery", "data", "plugins"} {
		if err := os.Mkdir(filepath.Join(l.dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	hash := sha256.Sum256([]byte(testToken))
	l.write("monbooru.toml", fmt.Sprintf(`setup_done = true
default_gallery = "main"
[[galleries]]
name = "main"
gallery_path = %q
[server]
bind_address = %q
[paths]
data_path = %q
[auth]
enable_password = false
[[auth.tokens]]
id = "test"
name = "test"
token_hash = %q
scopes = ["read", "write", "delete"]
created_at = "2026-01-01T00:00:00Z"
[log]
level = "info"
`, filepath.Join(l.dir, "gallery"), addr, filepath.Join(l.dir, "data"), hex.EncodeToString(hash[:])))
	cmd := exec.Command(bin, "-desktop=false", "-config", filepath.Join(l.dir, "monbooru.toml"))
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		_ = cmd.Wait()
		if t.Failed() {
			t.Log(out.String())
		}
	})
	eventually(t, "monbooru", func() bool {
		resp, err := http.Get(l.base + "/health")
		if err == nil {
			_ = resp.Body.Close()
		}
		return err == nil
	})
	return l
}

func (l *library) write(name, text string) {
	l.t.Helper()
	if err := os.WriteFile(filepath.Join(l.dir, name), []byte(text), 0o600); err != nil {
		l.t.Fatal(err)
	}
}

func (l *library) web(method, path string, form url.Values) string {
	l.t.Helper()
	req, err := http.NewRequest(method, l.base+path, strings.NewReader(form.Encode()))
	if err != nil {
		l.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("HX-Request", "true")
	return l.send(req)
}

func (l *library) send(req *http.Request) string {
	l.t.Helper()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		l.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return string(body)
}

// Use another width each time, or monbooru takes it for a duplicate.
func (l *library) add(width int) (id int64) {
	l.t.Helper()
	img := image.NewGray(image.Rect(0, 0, width, 20))
	img.Set(3, 3, color.White)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile("file", fmt.Sprintf("%d.png", width))
	_ = png.Encode(part, img)
	_ = form.Close()
	req, _ := http.NewRequest("POST", l.base+"/api/v1/images", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+testToken)
	var out Image
	if answer := l.send(req); json.Unmarshal([]byte(answer), &out) != nil || out.ID == 0 {
		l.t.Fatalf("upload: %s", answer)
	}
	return out.ID
}

func (l *library) image(id int64) string {
	req, _ := http.NewRequest("GET", fmt.Sprintf("%s/api/v1/images/%d", l.base, id), nil)
	req.Header.Set("Authorization", "Bearer "+testToken)
	return l.send(req)
}

func (l *library) handled(id int64, name, word string, width int) {
	l.t.Helper()
	eventually(l.t, fmt.Sprintf("the tag and the data of image %d", id), func() bool {
		img := l.image(id)
		return strings.Contains(img, `"name":"`+word+`","category":"artist"`) && strings.Contains(img, `"plugin:`+name+`"`) &&
			strings.Contains(img, fmt.Sprintf(`"%s.width":%d`, name, width))
	})
}

func TestARealMonbooruRunsIt(t *testing.T) {
	l := newLibrary(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(l.dir, "plugins", "probe"), 0o755); err != nil {
		t.Fatal(err)
	}
	l.write("plugins/probe/plugin.toml", fmt.Sprintf(probeManifest, self))
	row := func() string { return l.web("GET", "/settings", nil) }
	dialog := l.web("GET", "/settings/plugins/probe/enable", nil)
	seen := regexp.MustCompile(`name="seen" value="([^"]+)"`).FindStringSubmatch(dialog)
	if seen == nil {
		t.Fatalf("no dialog: %s", dialog)
	}
	l.web("POST", "/settings/plugins/probe/start", url.Values{"seen": {seen[1]}})
	eventually(t, "the hello", func() bool { return strings.Contains(row(), "managed - running") })
	l.handled(l.add(101), "probe", "seen", 101)

	l.web("POST", "/plugins/probe/crash", nil)
	id := l.add(102)
	l.handled(id, "probe", "seen", 102)

	l.web("POST", "/settings/plugins/probe/settings", url.Values{"set_word": {"other"}})
	time.Sleep(200 * time.Millisecond)
	l.handled(l.add(103), "probe", "other", 103)

	started := time.Now()
	l.web("POST", "/settings/plugins/probe/stop", nil)
	if took := time.Since(started); took > 3*time.Second {
		t.Errorf("it took %s to stop: monbooru had to kill it", took)
	}
}

func TestItPairsWithARealMonbooru(t *testing.T) {
	l := newLibrary(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	l.write("plugin.toml", fmt.Sprintf(probeManifest, self))
	cmd := exec.Command(self, "plugin")
	cmd.Dir = l.dir
	cmd.Env = append(os.Environ(), "MONBOORU_URL="+l.base, "MONBOORU_PLUGIN=alone", "MONBOORU_PLUGIN_DATA="+t.TempDir())
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Signal(os.Interrupt)
		if err := cmd.Wait(); err != nil {
			t.Errorf("interrupted: %v\n%s", err, out.String())
		}
	}()
	var approve []string
	eventually(t, "the card", func() bool {
		approve = regexp.MustCompile(`/settings/plugins/pair/[^"/]+/approve`).FindStringSubmatch(l.web("GET", "/internal/plugins/pairing?paired=0&pair=", nil))
		return approve != nil
	})
	l.web("POST", approve[0], nil)
	eventually(t, "the pairing", func() bool { return strings.Contains(l.web("GET", "/settings", nil), "alone (paired)") })
	l.handled(l.add(104), "alone", "seen", 104)
}
