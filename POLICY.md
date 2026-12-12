# Policy

## Adding a new entry

- The CI checks must pass.
- A plugin needs a public repo.
- Anything illegal or malicious is refused.

## Editing an entry

- A site profile has no owner. Anyone may propose a change to it.
- A rule set, a theme, a plugin or an app belongs to the author (the `by` name in the manifest). They have 14 days to answer a pull request that changes it; past that, the maintainer decides without them.
- Only the maintainer changes what is outside the entry folders: `registry.json`, `examples/`, `.github/`, and the other files at the root.
- A pull request whose author has not answered for 30 days is closed.

## How an entry is removed

- A takedown request goes in an issue titled `takedown: <path>`.
- In an emergency the maintainer deletes the entry on GitHub and adds it to `withdrawn` in `registry.json`. The apps stop offering it.
