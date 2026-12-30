# LINE CLI with album reading

Builds of [LINE CLI](https://github.com/kongesque/line-cli) v0.9.1 (MIT, © its authors) with one read-only command added for Person Pro: `line album`, which lists the albums the account can see, lists the photos of one, and saves them. Nothing else is changed.

This is not an official LINE product, and it is not published by the LINE CLI project. Using it may be against LINE's terms of use.

- `prepare.sh` fetches the upstream source at a pinned commit and adds the files in `add/`.
- `.github/workflows/line-cli.yml` builds it for Windows, macOS, and Linux when a `line-cli-v*` tag is pushed.
