# registry

<picture>
  <img src=".github/banner-mascot.png" alt="" width="160">
</picture>

Site profiles, rule sets, themes, auto-tagger models, plugins and apps for [monbooru](https://github.com/monbooru/monbooru).

## Downloading from the registry

monloader's **Registry** tab (v1.16.0 and later) lists everything here. From it you can:

- add a tag rule set, for downloads and for the auto-taggers;
- add a site configuration;
- install a theme, a tagger or a plugin into the monbooru it is paired with.

monloader reads the registry when you open the tab or press Refresh.

You can also download them by hand, without the Registry tab:

- **Site**: put its file in a `profiles/` folder next to `monloader.toml`, restart monloader and add the site on its Sites page.
- **Rule set**: copy its rules into your own on monloader's Rules page.
- **Theme**: drop its folder in `<configdir>/themes/` and pick it in Settings -> Plugins.
- **Tagger**: copy its folder into monbooru's models folder, press **Install** on its row in Settings -> Auto-Tagger.
- **Plugin**: build it and drop the folder in `<configdir>/plugins/` and press **Enable** on its row in Settings -> Plugins.

 `<configdir>` being the folder that holds `monbooru.toml` (`/config` on Docker).

## What's here

| folder | one entry | read by |
| --- | --- | --- |
| [`sites/`](sites) | a site profile `NAME.json` | monloader |
| [`rules/`](rules) | a rule set `NAME.json` for sites tags and autotaggers| monloader, monbooru |
| [`themes/`](themes) | a folder: `theme.css`, a licence, optionally a logo/favicon/drawings | monbooru, monloader |
| [`taggers/`](taggers) | a folder: `model.json`, label rules and defaults | monworker |
| [`plugins/`](plugins) | a plugin `NAME.json` | monbooru |
| [`apps/`](apps) | a third-party client `NAME.json` | monloader |

`registry.json` holds the maintainer's picks, the default rule sets and what was withdrawn.  
Only Go plugins can install directly from monloader; the others link to their source.

## Before you install a plugin or a theme

Being listed here is not a code review. Read the source, then build it yourself from the source you read, that's why every entry has to link a public repo.   
monbooru provides no runtime: a plugin that isn't a self-contained binary must say in its README what it needs.

## Examples

[`examples/`](examples) holds starting points to copy.

## Sharing something, reporting a problem

See [CONTRIBUTING](CONTRIBUTING.md) and [POLICY.md](POLICY.md).

## Licence

`sites/`, `rules/`, `apps/`, the files of `plugins/` and `taggers/` and `registry.json` are public domain (CC0).   
Each theme carries its own licence file.
