# Policy

## Adding a new entry

- The CI checks must pass.
- A plugin or an app needs a public repo.
- Anything illegal or malicious is refused.

## Editing an entry

- A site profile or a tagger has no owner. Anyone may propose a change to it.
- A rule set, a theme, a plugin or an app belongs to the author (the `by` name in the manifest). They have 14 days to answer a pull request that changes it; past that, the maintainer decides without them.
- Only the maintainer changes what is outside the entry folders: `registry.json`, `examples/`, `sdk/`, `.github/`, and the other files at the root.
- A pull request whose author has not answered for 30 days is closed.

## Removing an entry

- A takedown request goes in an issue titled `takedown: <path>`.
- A plugin or an app whose repo disappears is removed.
- The name of a removed entry is never given to another one.
- In an emergency the maintainer deletes the entry on GitHub and adds it to `withdrawn` in `registry.json`. monbooru and monloader stop offering it, and monbooru turns it off once the monloader it is paired with passes it the new list.
