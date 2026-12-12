# Contributing

The registry lists community content for monbooru, so everyone else can find it and get it from monloader's Registry tab. Anyone can ask to add an entry with a pull request.

This file is only about the registry. For a bug, a feature or a change in the apps, see [monbooru's CONTRIBUTING](https://github.com/monbooru/monbooru/blob/main/CONTRIBUTING.md).

## What's in the registry

There are six kinds of entries, one folder each:

| Entry | Folder | What it is |
| --- | --- | --- |
| Site profile | [`sites/`](sites) | How monloader reaches and reads a site, and how its categories and ratings map to monbooru's. |
| Rule set | [`rules/`](rules) | Users tags rules: renames, drops, posts to skip, for sites and autotaggers. |
| Theme | [`themes/`](themes) | Colours, logo, favicon for monbooru and monloader. |
| Tagger | [`taggers/`](taggers) | An auto-tagger model. |
| Plugin | [`plugins/`](plugins) | A program that adds buttons or pages to monbooru. It stays in your own repo: the registry only has a file that describes it. |
| App | [`apps/`](apps) | A third party client or a tool that works with monbooru, monloader or monsender. Only a link here too. |

## Adding an entry

For a site profile or tag rules you don't have to write anything, monloader does it.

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
    review --> ship(["`**Merged: the Registry tab in monloader lists it at the next refresh**`"])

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

- **Site profile**: on monloader's Sites page, open the site and go to its share tab.
- **Rule set**: on monloader's Rules page, use Share your rules. The page also lists the tagger mappings you made in monbooru, so they can go in the same set. From monbooru you can get to that page with Share in monloader, in the share tab of a tagger's dialog.
- **Theme**: a folder with a `theme.css` that sets variables, a `theme.json`, a `LICENSE` and your PNG images.
- **Tagger**: a folder with a `model.json` giving the address, size and sha256 of each file of the model, and the `tagger.json` and `dispatch.json` that worked for you, named `profile_default.json` and `dispatch_default.json`. The model has to be on Hugging Face, and each address has to name a commit so the file can't change.
- **Plugin**: one JSON file saying what it does, what it needs for and where its source is.
- **App**: one JSON file with its title, its platform, what it works with and its link.

Please get it working on your own install before sending anything. You can find existing entries in the repo and [`examples/`](examples) has some simple examples to start from.

A tagger whose label file monworker can't read needs code first, so it starts with an issue in [monworker](https://github.com/monbooru/monworker/issues).

## After the merge

- A site profile, a rule set, a theme or an app can be added from the Registry tab right away.
- A tagger or a plugin can be installed once the registry has signed its files, which takes an hour at most.
- A Go plugin is built here from the commit its file names, and can be installed directly from the tab once the build has been added to its manifest. A plugin in another language is listed with a link to its repo.
- The `+N` beside your entry in the tab is a link to your pull request, where anyone can vote with a thumbs-up. The count is read once a day.

## Good to know

Being listed is not a code review. I check that an entry is what it says, not every line of a plugin or an app.

[POLICY](POLICY.md) says what is accepted, who can change an entry and how one is removed.

An entry names who made it in `by`, and the Registry tab shows it. For a rule set that's you, under your GitHub login. For a theme, a tagger, a plugin or an app it's the author itself, also when someone else sends the pull request. A site profile has none.

A tagger's `by` is the author of the model. Like a site profile, its entry has no owner and anyone can send a change to it.

The files in the registry are public domain (CC0), except the themes, which each carry their own licence file. This is only about the files here: your plugin or your app keeps the licence it has in its own repo.

## Issues

Open an issue here for an entry (a tagger, a rule set, a listing) or for the examples. 
For issues regarding a plugin, a theme or an app made by someone else: use its own tracker, which is the `source` of its entry.

## References

- [Site profiles: the file format](https://monbooru.github.io/mondocs/addons/monloader/development.html#site-profiles)
- [Themes: making your own and the variables](https://monbooru.github.io/mondocs/advanced/themes.html)
- [Taggers: your own models](https://monbooru.github.io/mondocs/advanced/auto-tagger.html#your-own-models)
- [Writing a plugin](https://monbooru.github.io/mondocs/advanced/api.html#writing-a-plugin)
