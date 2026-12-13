package monplug

// Panel is the content of a box, 64 blocks at most.
type Panel struct {
	Blocks []Block `json:"blocks"`
	// Refresh redraws the box every 2 to 60 seconds, for work in progress.
	Refresh int `json:"refresh,omitempty"`
}

type Block map[string]any

func Blocks(b ...Block) *Panel { return &Panel{Blocks: b} }

func Text(text string) Block { return Block{"text": text} }

func Pair(label, value string) Block { return Block{"pair": []string{label, value}} }

// Meter takes a value from 0 to 1.
func Meter(label string, value float64) Block { return Block{"meter": value, "label": label} }

// Tags takes "category:name" or just the name.
func Tags(label string, names ...string) Block { return Block{"tags": names, "label": label} }

// Link opens a search in the gallery. After a Pair, a Meter or Tags it goes on the same line.
func Link(text, search string) Block { return Block{"link": text, "search": search} }

// Images takes 24 images at most.
func Images(ids ...int64) Block { return Block{"images": ids} }

// Table takes 8 columns and 100 rows at most.
func Table(head []string, rows [][]string) Block {
	return Block{"table": map[string]any{"head": head, "rows": rows}}
}

// Notice takes Info or Warn.
func Notice(level, text string) Block { return Block{"notice": text, "level": level} }

// Button calls the Relay of path. For a path like "/add/{tag}", use url.PathEscape on the tag.
// The label has 40 characters at most, and confirm can be empty.
func Button(label, path, confirm string) Block {
	b := Block{"button": label, "mode": "relay", "path": path}
	if confirm != "" {
		b["confirm"] = confirm
	}
	return b
}

// OpenButton opens a page of the plugin over monbooru.
func OpenButton(label, path string) Block {
	return Block{"button": label, "mode": "open", "path": path}
}

// Field has the same types as the settings in plugin.toml.
type Field struct {
	Key  string `json:"key"`
	Type string `json:"type"`
	// Label is required, 40 characters at most.
	Label   string   `json:"label"`
	Hint    string   `json:"hint,omitempty"`
	Value   any      `json:"value,omitempty"`
	Choices []string `json:"choices,omitempty"`
}

// Form calls the Relay of path, with the values in Click.Form.
func Form(submit, path string, fields ...Field) Block {
	return Block{"form": fields, "submit": submit, "path": path}
}
