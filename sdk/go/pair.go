package monplug

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// For a plugin that monbooru doesn't start: the user approves it once in Settings > Plugins.
func (p *Plugin) pair(base string) error {
	kept := filepath.Join(p.DataDir, "credentials.json")
	p.handle("POST /api/v1/pair/remove", func(w http.ResponseWriter, _ *http.Request) {
		_ = os.Remove(kept)
		w.WriteHeader(http.StatusNoContent)
		log.Print("monbooru removed this plugin; start it again to pair again")
		p.stop()
	})
	var k keys
	if raw, err := os.ReadFile(kept); err == nil && json.Unmarshal(raw, &k) == nil && k.Token != "" {
		p.keys.Store(&k)
	}
	if k.Token == "" || !p.stillPaired(base) {
		if err := p.offerAndKeep(base, kept); err != nil {
			return err
		}
	}
	if err := p.readSettings(); err != nil {
		return err
	}
	p.Go(func(ctx context.Context) { p.followPairing(ctx, base, kept) })
	return nil
}

func (p *Plugin) followPairing(ctx context.Context, base, kept string) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.refused:
		}
		if p.stillPaired(base) {
			continue
		}
		log.Print("monbooru ended this plugin's pairing; offering it again")
		err := p.offerAndKeep(base, kept)
		if err == nil {
			err = p.readSettings()
		}
		if err != nil && ctx.Err() == nil {
			log.Printf("pairing again: %v", err)
			p.stop()
			return
		}
	}
}

func (p *Plugin) offerAndKeep(base, kept string) error {
	if err := p.offer(base); err != nil {
		return err
	}
	raw, _ := json.Marshal(p.keys.Load())
	return os.WriteFile(kept, raw, 0o600)
}

func (p *Plugin) readSettings() error {
	var out struct {
		Values Settings `json:"values"`
	}
	if err := p.reach(func() error { return p.Call(p.ctx, "GET", "/plugin/settings", nil, &out) }); err != nil {
		return err
	}
	p.newSettings(out.Values)
	return nil
}

func (p *Plugin) stillPaired(base string) bool {
	err := p.reach(func() error {
		return p.Call(p.ctx, "POST", "/pair/check", map[string]string{"app": p.Name, "url": base}, nil)
	})
	return StatusOf(err) != http.StatusUnauthorized
}

// An offer ends after a few minutes without an answer, so it is sent again.
func (p *Plugin) offer(base string) error {
	if p.Name == "" {
		return errors.New("put this plugin in monbooru's plugins folder, or set MONBOORU_PLUGIN to its name to run it on its own")
	}
	manifest, err := os.ReadFile("plugin.toml")
	if err != nil {
		return err
	}
	peer := rand.Text()
	p.keys.Store(&keys{Peer: peer})
	in := map[string]any{"app": p.Name, "url": base, "peer_token": peer, "contract": 2, "manifest": string(manifest)}
	for p.ctx.Err() == nil {
		var offered struct {
			ID string `json:"request_id"`
		}
		if err := p.reach(func() error { return p.Call(p.ctx, "POST", "/pair/request", in, &offered) }); err != nil {
			return err
		}
		log.Printf("waiting for approval in monbooru, Settings > Plugins")
		var state struct{ Status, Token string }
		for p.ctx.Err() == nil {
			err := p.reach(func() error { return p.Call(p.ctx, "GET", "/pair/status?id="+url.QueryEscape(offered.ID), nil, &state) })
			if err != nil {
				break
			}
			if state.Status == "denied" {
				return errors.New("the pairing was denied")
			}
			if state.Token != "" {
				p.keys.Store(&keys{Token: state.Token, Peer: peer})
				return nil
			}
			pause(p.ctx, 2*time.Second)
		}
	}
	return p.ctx.Err()
}
