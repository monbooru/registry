# simple-edit

Rotate and crop images inside monbooru. It is the example plugin: copy this folder to start your own.

- **rotate 90**: a relay button on the image page and the gallery's batch bar. monbooru sends it the images, it turns each one and writes it back.
- **crop**: an open-mode button, a page this plugin serves over monbooru. Saving replaces the image, or adds the crop as a newer version of it.

Both show on still images only. Every change goes through monbooru's REST API, never the database or the files.

## Installing

- From monloader's **Registry** tab, Plugins, into the monbooru it is paired with.
- Or build it (`go build -o simple-edit .`), or unpack its release, and put the folder in `<configdir>/plugins/`, next to `monbooru.toml`.

Then press **Enable** on its row in Settings -> Plugins and approve its pairing request.

To run it yourself instead: `./simple-edit -monbooru http://127.0.0.1:8455 -addr 127.0.0.1:7301`, then approve the request.

## The files

| file | what is in it |
| --- | --- |
| `plugin.go` | what any plugin needs: pairing, its credentials, calling the API, checking a request comes from monbooru. Copy it as it is. |
| `main.go` | this plugin: its buttons, the rotate, the crop |
| `crop.html` | the crop page, built in |

It needs only Go's standard library and `golang.org/x/image/webp`: monbooru hands AVIF and JPEG XL over as WebP, which Go can't read alone.

Changing the buttons means pairing again, since they are what you approved: rebuild, remove the pairing in Settings -> Plugins, then Enable and approve again.

The contract is plain HTTP and JSON, so any language works. Licensed under the [AGPL-3.0](LICENSE).
