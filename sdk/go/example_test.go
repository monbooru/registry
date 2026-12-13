package monplug_test

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"

	monplug "github.com/monbooru/registry/sdk/go"
)

// A box with a form and a button per row. The key is a secret setting: it reads like a text, and
// monbooru never shows it again.
func Example_form() {
	p := monplug.New()
	p.Panel("/box/{gallery}/{image_id}", func(r *http.Request) (*monplug.Panel, error) {
		panel := monplug.Blocks()
		for _, host := range []string{"img.example.org", "pics.example.org"} {
			panel.Blocks = append(panel.Blocks, monplug.Button("send to "+host, "/send/"+url.PathEscape(host), ""))
		}
		panel.Blocks = append(panel.Blocks, monplug.Form("send", "/send",
			monplug.Field{Key: "host", Type: "text", Label: "Another host"},
			monplug.Field{Key: "for", Type: "choice", Label: "Keep it", Choices: []string{"a day", "a week"}, Value: "a day"}))
		return panel, nil
	})
	send := func(_ context.Context, host, keep string) (monplug.Reply, error) {
		if p.Settings().Text("key") == "" {
			return monplug.Reply{}, errors.New("set the key in the plugin's settings first")
		}
		return monplug.Reply{Message: "Sent to " + host + " for " + keep + "."}, nil
	}
	p.Relay("/send/{host}", func(ctx context.Context, c monplug.Click) (monplug.Reply, error) {
		return send(ctx, c.Request.PathValue("host"), "a day")
	})
	p.Relay("/send", func(ctx context.Context, c monplug.Click) (monplug.Reply, error) {
		return send(ctx, c.Form.Text("host"), c.Form.Text("for"))
	})
	if err := p.Run(); err != nil {
		log.Fatal(err)
	}
}
