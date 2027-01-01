# LINE CLI with album and note reading, and photo and video sending

Builds of [LINE CLI](https://github.com/kongesque/line-cli) v0.9.1 (MIT, © its authors) with two read-only commands added for Person Pro: `line album`, which lists the albums the account can see, lists the photos of one, and saves them, and `line note`, which lists the notes of a group (text, writer, link, and counts; not the photos). `line chats --details --json` also reports `muted`. `chats --details` and `messages --details` also report `picture`, the path of a profile or group picture. It also adds `line media CHAT_ID --photo PATH` and `line media CHAT_ID --video PATH --poster JPEG --duration MS`, which send one photo (up to 20 MiB) or video (up to 100 MiB) as such in Letter Sealing chats. Upstream disables encrypted `send --image` because the image and its preview would share an AES-CTR keystream; `media` uploads a photo's own ciphertext as its preview, so that does not happen. A video's poster frame does share the video's key material, as in the LINE apps. `send` is unchanged. Nothing else is changed.

This is not an official LINE product, and it is not published by the LINE CLI project. Using it may be against LINE's terms of use.

- `prepare.sh` fetches the upstream source at a pinned commit and adds the files in `add/`.
- `.github/workflows/line-cli.yml` builds it for Windows, macOS, and Linux when a `line-cli-v*` tag is pushed.
