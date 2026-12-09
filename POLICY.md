# Policy

- A site config has no owner. Anyone may propose a change to it.
- A rule set's author has 14 days to answer a pull request that changes it; past that, it is decided without them.
- A pull request whose author has not answered for 30 days is closed.
- Files the checks refuse; plugins with no public source; anything illegal or malicious will be refused.
- A takedown request goes in an issue titled `takedown: <path>`.
- In an emergency the maintainer deletes the file on GitHub and adds it to `withdrawn` in `registry.json` so monloader stops offering it.