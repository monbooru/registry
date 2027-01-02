# registry

<picture>
  <img src=".github/banner-mascot.png" alt="" width="160">
</picture>

Site profiles, rule sets, themes, taggers, plugins and apps for [monbooru](https://github.com/monbooru/monbooru).

## Downloading from the registry

monloader's **Registry** page lists everything here. From it you can:

- add a tag rule set, for downloads and for the taggers;
- take the site profiles that changed;
- install a theme, a tagger or a plugin into the monbooru it is paired with.

The **Registry** page, **Import rules** and the plugins monloader installs need monbooru and monloader v2.0.0 or later.

monloader reads the registry when you open the page or press Refresh.  
Only Go plugins can install directly from monloader; the others link to their source.

You can also download them by hand, without the Registry page:

- **Site**: put its file in a `profiles/` folder next to `monloader.toml` and restart monloader.
- **Rule set**: copy its site rules into your own on monloader's Rules page. For its tagger rules, use **Import rules** in monbooru, in the rules tab of the tagger's **Configure** dialog.
- **Theme**: drop its folder in `<configdir>/themes/` and pick it in Settings > Plugins and themes.
- **Tagger**: copy its folder into the models folder of a monworker and download into it the files its `model.json` lists. It then shows in monbooru's Settings > Models.
- **Plugin**: for a Go one, download the archive for your system from the `assets` links of its file in [`plugins/`](plugins) and unpack it in `<configdir>/plugins/`. For the others, get the folder from their `source` and put it there. Then press **Enable** on its row in Settings > Plugins and themes.

`<configdir>` is the folder that holds `monbooru.toml` (`/config` on Docker).

## What's here

One folder per kind: [`sites/`](sites), [`rules/`](rules), [`themes/`](themes), [`taggers/`](taggers), [`plugins/`](plugins) and [`apps/`](apps). See [CONTRIBUTING](CONTRIBUTING.md#whats-in-the-registry).

## Before you install a plugin or an app

The plugins monloader installs are built by the registry's CI from a specific commit and get a quick review first, but it is still advised to read their source. The others are links to a repository, which can change at any time. Read a plugin's source before you enable it.   
monbooru provides no runtime: a plugin that isn't a self-contained binary must say in its README what it needs.

The apps are unofficial and third-party, and can change at any time. Give each one its own token, so you can revoke it.

## Examples

[`examples/`](examples) holds starting points to copy. [`sdk/go`](sdk/go) is the helper to write a plugin in Go.

## Sharing something, reporting a problem

See [CONTRIBUTING](CONTRIBUTING.md) and [POLICY.md](POLICY.md).

## Licence

The files in `sites/`, `rules/`, `apps/`, `plugins/`, `taggers/`, `sdk/` and `registry.json` are public domain (CC0).   
Each theme carries its own licence file, and so do the plugins and the theme under `examples/`.
