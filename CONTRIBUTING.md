# Contributing

The registry lists community content for monbooru, so everyone else can find it and get it from monloader's Registry page. Anyone can ask to add an entry with a pull request.

This file is only about the registry. For a bug, a feature or a change in the apps, see [monbooru's CONTRIBUTING](https://github.com/monbooru/monbooru/blob/main/CONTRIBUTING.md).

## What's in the registry

There are six kinds of entries, one folder each:

| Entry | Folder | What it is |
| --- | --- | --- |
| Site profile | [`sites/`](sites) | How monloader reaches and reads a site, and how its categories and ratings map to monbooru's. |
| Rule set | [`rules/`](rules) | Tag rules made by users: renames, drops and posts to skip, for sites and auto-taggers. |
| Theme | [`themes/`](themes) | Colours, logo, favicon for monbooru and monloader. |
| Tagger | [`taggers/`](taggers) | An auto-tagger model. |
| Plugin | [`plugins/`](plugins) | A program that adds buttons or pages to monbooru. It stays in your own repo: the registry only has a file that describes it. |
| App | [`apps/`](apps) | A third party client or a tool that works with monbooru, monloader or monsender. Only a link here too. |

## Adding an entry

For a site profile or tag rules you don't have to write anything: monloader does it.

```mermaid
---
config:
  layout: dagre
  flowchart:
    wrappingWidth: 220
---
flowchart TD
    have{{"You have..."}}
    have -->|"a site profile or tag rules"| app["`**Share it from monloader**
    a site: the share tab of its dialog, on the Sites page; rules: Share your rules, on the Rules page.`"]
    have -->|"a theme, a tagger, a plugin or an app"| hand["`**Write its file or folder**
    see the list below`"]
    have -->|"a fix to an entry"| fix["`**Change its file**
    a site profile or a tagger has no owner; the author of anything else is asked first`"]
    app & hand & fix --> pr["`**Pull request**
    one entry per pull request`"]
    pr --> review["`**Moderator approves**`"]
    review --> ship(["`**Merged: the Registry page in monloader lists it at the next refresh**`"])

    class ship hub;
    class app,hand,fix,pr,review step;
    class have ask;

    classDef hub  fill:#9d2235,stroke:#ef8f99,stroke-width:3px,color:#ffffff;
    classDef case fill:#3a161c,stroke:#ef8f99,stroke-width:1.5px,color:#ffffff;
    classDef step fill:#1a1818,stroke:#9d2235,stroke-width:1.5px,color:#e8e4e2;
    classDef ask  fill:#1a1818,stroke:#a09898,stroke-width:1px,stroke-dasharray:4 3,color:#e8e4e2;
    classDef repo fill:#1a1818,stroke:#a09898,stroke-width:1px,color:#a09898;
```

What to send:

- **Site profile**: on monloader's Sites page, press Edit on the site and go to its share tab. It checks the file and opens GitHub with it.
- **Rule set**: on monloader's Rules page, use Share your rules. The page it opens also lists the tagger rules you have in monbooru, so they can go in the same set. From monbooru, Share in monloader opens the same page: it is in the share tab of a tagger's dialog.
- **Theme**: a folder with a `theme.css` that only sets variables on `:root`, a `theme.json`, a `LICENSE` and your PNG images. The images are `logo.png`, `favicon.png` and the `mascot-*.png` drawings, named as in the [starter](examples/themes/starter), 128 KiB each at most and 512 KiB for the folder.
- **Tagger**: a folder with a `model.json` giving the address, size and sha256 of each file of the model. The model has to be on Hugging Face, and each address has to name a commit (`/resolve/<commit>/`) so the file can't change. When the model needs them, add its settings as `profile_default.json` and its label rules as `dispatch_default.json`.
- **Plugin**: one JSON file saying what it does, what it asks for, the oldest monbooru it has been tested with and where its source is. See [Listing a plugin](#listing-a-plugin).
- **App**: one JSON file with its title, a description, its author, its platform, what it works with (monbooru, monloader, monsender) and its link.

Please get it working on your own install before sending anything. The entries already in the repo show what one looks like, and [`examples/`](examples) has simple ones to start from.

A tagger whose label file monworker can't read needs code first, so it starts with an issue in [monworker](https://github.com/monbooru/monworker/issues).

When you write a file by hand:

- Copy an entry of the same kind and change its values. The check wants every field, in the same order, with the two-space indent.
- A name is lower case letters, digits, `-`, `_` and `.`, 40 characters at most (32 and no dot for a tagger or a plugin). A description is one line of 120 characters at most.
- One entry per pull request: one file, or the folder of one theme or one tagger.
- You can run the check yourself from a checkout of [monloader](https://github.com/monbooru/monloader): `go run ./cmd/registry-check path/to/registry`. With `-fix` it rewrites your file in the correct form.

## Listing a plugin

Write it in Go if you can: the registry builds it, and people install it from the Registry page in one click. Another language works too, since everything is HTTP and JSON, but the plugin will be listed as a link and will need to be installed by hand.

Start from one of the [examples](examples), and see [Writing a plugin](https://docs.monbooru.com/advanced/writing-plugins.html). Run `monbooru plugin check path/to/your-plugin` before sending it.

For its file, copy [`quality.json`](plugins/quality.json), or [`upscale.json`](plugins/upscale.json) if it runs a model in monworker, and change the values:

- The file's name is the plugin's name, and `command` in `plugin.toml` is `./NAME` (`./NAME.exe` for `command_windows`).
- `asks` and `adds` repeat your `plugin.toml`. The check compares them with `-online`, once your commit is on GitHub, and `-fix` puts `asks` in the right order.
- `commit` is the full hash of the commit to build. It has to be on your repo's default branch. Leave `assets` out, it is added after the build.
- In another language, leave out `repo`, `path` and `commit` too.

A Go plugin is built here, for Linux and Windows:

- `path` is a folder with a `main` package and its own `go.mod`, `.` for the top of the repo. Its Go version can't be newer than [monbooru's](https://github.com/monbooru/monbooru/blob/main/go.mod), and nothing can need a C compiler or load a library from the machine it runs on: the build uses `-tags nodynamic` and refuses a Linux program that is not static.
- The archive only has the program, `plugin.toml`, `README.md` and `LICENSE`: put a page or an image in the program with `go:embed`.

## After the merge

- A site profile reaches everyone's monloader at its next update, or sooner with Sync on the Registry page.
- A rule set or a theme can be added from the Registry page right away, and an app is listed there with its link.
- A tagger can be installed once the registry has signed its files, usually within a day.
- A Go plugin is built here from the commit its file names, and can be installed directly from the page once the build has been added to its manifest and signed. A plugin in another language is listed with a link to its repo.
- Your entry gets its own discussion in the [Registry](https://github.com/monbooru/registry/discussions/categories/registry) category. Anyone can vote on it with a thumbs-up or a thumbs-down, and comments are welcome. The `+N -N` beside your entry on the page links to it. The votes are counted after each merge and every few days.

## Good to know

[POLICY](POLICY.md) says what is accepted, who can change an entry and how one is removed.

An entry names who made it in `by`, and the Registry page shows it. For a rule set that's you, under your GitHub login. For a theme, a tagger, a plugin or an app it's the author, even when someone else sends the pull request. A site profile has none.

A tagger's `by` is the author of the model. Like a site profile, its entry has no owner and anyone can send a change to it.

The files in the registry are public domain (CC0). The exceptions are the themes, and the plugins and the theme under `examples/`: each one carries its own licence file. This is only about the files here: your plugin or your app keeps the licence it has in its own repo.

## Issues

Open an issue here for an entry (a tagger, a rule set, a listing) or for the examples.

For a plugin, a theme or an app that someone else made, use its own tracker: the `source` of its entry. For a site that downloads badly, open the issue in [monloader](https://github.com/monbooru/monloader/issues).

## References

- [Site profiles: the file format](https://docs.monbooru.com/addons/monloader/development.html#site-profiles)
- [Themes: making your own and the variables](https://docs.monbooru.com/advanced/themes.html)
- [Taggers: your own models](https://docs.monbooru.com/advanced/auto-tagger.html#your-own-models)
- [Writing a plugin](https://docs.monbooru.com/advanced/writing-plugins.html)
