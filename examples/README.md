# Examples

Starting points to copy.

- [`plugins/simple-rotate-and-crop`](plugins/simple-rotate-and-crop): two buttons, one that rotates images and one that opens a page to crop them. The smallest one, to copy for your own.
- [`plugins/quality`](plugins/quality): scores how sharp images are. It has a box, a button or a page in almost every place of monbooru, tracks new files, and runs at night.
- [`plugins/upscale`](plugins/upscale): a 4x copy of an image in the viewer. It runs a model on monworker.
- [`rules/starter.json`](rules/starter.json): one rule of each kind.
- [`themes/starter`](themes/starter): the shipped dark theme, every variable commented. Put your own name and description in its `theme.json`.

The three plugins are written on the Go helper, [`sdk/go`](../sdk/go).

## Plugins

Install one from monloader's **Registry** tab, or [download its archive](../README.md#downloading-from-the-registry). Or build it with `CGO_ENABLED=0 go build -o NAME .` (`NAME.exe` on Windows) and put its folder in `plugins/`, next to `monbooru.toml`. Then press **Enable** in monbooru's Settings > Plugins, and **Restart** after a new build.

To make your own:

- Copy a folder and rename it: the folder's name is the plugin's name. `command` and `command_windows` in `plugin.toml` have to match.
- In `go.mod`, change the module's name and remove the `replace` line, then run `go mod tidy`.
- Add a `[[slot]]` in `plugin.toml` for each button, box or page, and answer its path in `main.go`.
- `monbooru plugin check .` tells you if something is wrong. On Windows its answer is written to `plugin-check.txt` in the folder.
