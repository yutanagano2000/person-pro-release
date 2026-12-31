# LINE CLI with album and note reading

Builds of [LINE CLI](https://github.com/kongesque/line-cli) v0.9.1 (MIT, © its authors) with two read-only commands added for Person Pro: `line album`, which lists the albums the account can see, lists the photos of one, and saves them, and `line note`, which lists the notes of a group (text, writer, link, and counts; not the photos). `line chats --details --json` also reports `muted`. Nothing else is changed.

This is not an official LINE product, and it is not published by the LINE CLI project. Using it may be against LINE's terms of use.

- `prepare.sh` fetches the upstream source at a pinned commit and adds the files in `add/`.
- `.github/workflows/line-cli.yml` builds it for Windows, macOS, and Linux when a `line-cli-v*` tag is pushed.
