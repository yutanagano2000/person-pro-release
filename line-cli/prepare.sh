#!/bin/sh
# Fetch upstream LINE CLI at a pinned commit and add the read-only album and note commands.
# usage: prepare.sh DEST
set -eu
here=$(cd "$(dirname "$0")" && pwd)
dest=$1
commit=30f3b04e0b874e9ed23633f01cb675c29e2a98b5 # v0.9.1
git init -q "$dest"
cd "$dest"
git fetch -q --depth 1 https://github.com/kongesque/line-cli "$commit"
git -c advice.detachedHead=false checkout -q FETCH_HEAD
[ "$(git rev-parse HEAD)" = "$commit" ]
cp "$here/add/pkg/line/album_pp.go" pkg/line/
cp "$here/add/internal/cli/album_pp.go" internal/cli/
cp "$here/add/pkg/line/note_pp.go" pkg/line/
cp "$here/add/internal/cli/note_pp.go" internal/cli/
# Each edit must match exactly once; a changed upstream stops the build.
insert() { # file, exact line, text to put after it
  [ "$(grep -cxF -- "$2" "$1")" = 1 ] || { echo "prepare: $1 changed upstream" >&2; exit 1; }
  L=$2 T=$3 awk '{ print } $0 == ENVIRON["L"] { print ENVIRON["T"] }' "$1" > "$1.new"
  mv "$1.new" "$1"
}
tab=$(printf '\t')
insert internal/session/manager.go "${tab}DownloadAlbumPreview(context.Context, string, string, string) ([]byte, error)" \
"${tab}Albums(ctx context.Context, mid, cursor string) ([]line.Album, string, error)
${tab}AlbumPhotos(ctx context.Context, mid, chatID, albumID, cursor string) ([]line.AlbumPhoto, string, error)
${tab}DownloadAlbumPhotoTo(ctx context.Context, w io.Writer, chatID, albumID, oid, sid string, thumb bool, limit int64) error
${tab}Notes(ctx context.Context, mid, chatID, cursor string) ([]line.Note, string, error)"
insert internal/cli/cli.go "${tab}${tab}return a.downloadCommand(args[1:])" \
"${tab}case \"album\":
${tab}${tab}return a.albumCommand(args[1:])
${tab}case \"note\":
${tab}${tab}return a.noteCommand(args[1:])"
[ "$(grep -c '"messages", "send", "download", "read", "react", "unsend", "auth":' internal/cli/errors.go)" = 1 ]
sed 's/"messages", "send", "download", "read", "react", "unsend", "auth":/"messages", "send", "download", "album", "note", "read", "react", "unsend", "auth":/' internal/cli/errors.go > errors.new
mv errors.new internal/cli/errors.go
# chats --details also says whether the account turned a chat's notifications off.
insert pkg/line/legy_schema.thrift "    37: string picturePath;" "    36: i64 settings;"
insert pkg/line/structs.go "${tab}PicturePath           string \`json:\"picturePath\"\`" \
"${tab}Settings              contactSettings \`json:\"settings,omitzero\"\`"
insert internal/cli/cli.go "${tab}UnreadKnown bool        \`json:\"-\"\`" "${tab}Muted       bool        \`json:\"-\"\`"
insert internal/cli/chats.go "${tab}var direct, groups, rooms []string" "${tab}muted := make(map[string]bool)"
insert internal/cli/chats.go "${tab}${tab}${tab}names[id] = wrapper.Contact.EffectiveDisplayName()" \
"${tab}${tab}${tab}muted[id] = wrapper.Contact.Settings.Muted()"
insert internal/cli/chats.go "${tab}${tab}${tab}names[chat.ChatMid] = chat.ChatName" "${tab}${tab}${tab}muted[chat.ChatMid] = chat.NotificationDisabled"
insert internal/cli/chats.go "${tab}${tab}chats[i].Name = names[chats[i].ID]" "${tab}${tab}chats[i].Muted = muted[chats[i].ID]"
insert internal/cli/details.go "${tab}UpdatedAt   *int64       \`json:\"updated_at\"\`" "${tab}Muted       bool         \`json:\"muted\"\`"
insert internal/cli/details.go "${tab}${tab}row := detailedChat{namedIdentity: identity(c.ID, c.Name, \"unavailable\"), Type: c.Type}" "${tab}${tab}row.Muted = c.Muted"
gofmt -w pkg/line/structs.go
