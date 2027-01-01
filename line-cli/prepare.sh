#!/bin/sh
# Fetch upstream LINE CLI at a pinned commit and add the album, note, and media commands.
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
cp "$here/add/internal/messaging/media_pp.go" internal/messaging/
cp "$here/add/internal/messaging/media_pp_test.go" internal/messaging/
cp "$here/add/internal/cli/media_pp.go" internal/cli/
cp "$here/add/internal/cli/picture_pp.go" internal/cli/
cp "$here/add/internal/cli/batch_pp.go" internal/cli/
cp "$here/add/pkg/line/reads_pp.go" pkg/line/
# Each edit must match exactly once; a changed upstream stops the build.
insert() { # file, exact line, text to put after it
  [ "$(grep -cxF -- "$2" "$1")" = 1 ] || { echo "prepare: $1 changed upstream" >&2; exit 1; }
  L=$2 T=$3 awk '{ print } $0 == ENVIRON["L"] { print ENVIRON["T"] }' "$1" > "$1.new"
  mv "$1.new" "$1"
}
swap() { # file, exact line, text to put in its place
  [ "$(grep -cxF -- "$2" "$1")" = 1 ] || { echo "prepare: $1 changed upstream" >&2; exit 1; }
  L=$2 T=$3 awk '$0 == ENVIRON["L"] { print ENVIRON["T"]; next } { print }' "$1" > "$1.new"
  mv "$1.new" "$1"
}
tab=$(printf '\t')
insert internal/session/manager.go "${tab}DownloadAlbumPreview(context.Context, string, string, string) ([]byte, error)" \
"${tab}Albums(ctx context.Context, mid, cursor string) ([]line.Album, string, error)
${tab}AlbumPhotos(ctx context.Context, mid, chatID, albumID, cursor string) ([]line.AlbumPhoto, string, error)
${tab}DownloadAlbumPhotoTo(ctx context.Context, w io.Writer, chatID, albumID, oid, sid string, thumb bool, limit int64) error
${tab}Notes(ctx context.Context, mid, chatID, cursor string) ([]line.Note, string, error)
${tab}ReadRanges(ctx context.Context, chats []string) ([]line.ReadRange, error)"
insert internal/cli/cli.go "${tab}${tab}return a.downloadCommand(args[1:])" \
"${tab}case \"album\":
${tab}${tab}return a.albumCommand(args[1:])
${tab}case \"batch\":
${tab}${tab}return a.batchCommand(args[1:])
${tab}case \"note\":
${tab}${tab}return a.noteCommand(args[1:])
${tab}case \"media\":
${tab}${tab}return a.mediaCommand(args[1:])"
[ "$(grep -c '"messages", "send", "download", "read", "react", "unsend", "auth":' internal/cli/errors.go)" = 1 ]
sed 's/"messages", "send", "download", "read", "react", "unsend", "auth":/"messages", "send", "download", "album", "batch", "note", "media", "read", "react", "unsend", "auth":/' internal/cli/errors.go > errors.new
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
# media sends photos and videos as such in Letter Sealing chats; send --image keeps refusing them.
swap internal/cli/errors.go "${tab}if command == \"send\" || command == \"read\" || command == \"react\" || command == \"unsend\" {" \
"${tab}if command == \"send\" || command == \"media\" || command == \"read\" || command == \"react\" || command == \"unsend\" {"
insert internal/messaging/images.go "${tab}width, height int" "${tab}native, video bool
${tab}durationMS int64"
swap internal/messaging/images.go "${tab}return nil, encryptedImageUnavailable()" \
"${tab}if img.native {
${tab}${tab}return c.uploadMedia(ctx, img, metadata, op)
${tab}}
${tab}return nil, encryptedImageUnavailable()"
f=internal/messaging/client.go
swap $f "${tab}} else if err := file.Validate(); err != nil {" "${tab}} else if err := validateSend(file, image); err != nil {"
insert $f "${tab}${tab}${tab}flowType, mediaName = \"1\", \"image\"" "${tab}${tab}${tab}if image.video {
${tab}${tab}${tab}${tab}flowType, mediaName = \"2\", \"video\"
${tab}${tab}${tab}}"
swap $f "${tab}if image != nil && !plain {" "${tab}if image != nil && !plain && !image.native {"
insert $f "${tab}${tab}${tab}contentType = 1" "${tab}${tab}${tab}if image.video {
${tab}${tab}${tab}${tab}contentType = 2
${tab}${tab}${tab}}"
swap $f "${tab}stage = \"persist_sequence\"" "${tab}if plain && image != nil && image.video {
${tab}${tab}return nil, plainVideoUnavailable()
${tab}}
${tab}stage = \"persist_sequence\""
gofmt -w internal/messaging/images.go
# chats --details and messages --details also say where each profile picture is.
insert internal/cli/cli.go "type App struct {" "${tab}pictures map[string]string"
insert internal/cli/chats.go "${tab}${tab}${tab}names[id] = wrapper.Contact.EffectiveDisplayName()" \
"${tab}${tab}${tab}a.keepPicture(id, wrapper.Contact.PicturePath)"
insert internal/cli/chats.go "${tab}${tab}${tab}names[id] = contact.EffectiveDisplayName()" "${tab}${tab}${tab}a.keepPicture(id, contact.PicturePath)"
insert internal/cli/chats.go "${tab}${tab}${tab}names[chat.ChatMid] = chat.ChatName" "${tab}${tab}${tab}a.keepPicture(chat.ChatMid, chat.PicturePath)"
insert internal/cli/details.go "${tab}${tab}${tab}${tab}names[id] = wrapper.Contact.EffectiveDisplayName()" \
"${tab}${tab}${tab}${tab}a.keepPicture(id, wrapper.Contact.PicturePath)"
insert internal/cli/details.go "${tab}${tab}${tab}names[id] = contact.EffectiveDisplayName()" "${tab}${tab}${tab}a.keepPicture(id, contact.PicturePath)"
insert internal/cli/details.go "${tab}NameStatus string  \`json:\"name_status\"\`" "${tab}Picture    string  \`json:\"picture,omitempty\"\`"
insert internal/cli/details.go "${tab}${tab}row.Muted = c.Muted" "${tab}${tab}row.namedIdentity = a.pictured(row.namedIdentity)"
swap internal/cli/details.go "${tab}${tab}result.Messages = append(result.Messages, detailedMessage{Message: copy, ChatID: m.ChatID, Sender: identity(m.From, names[m.From], status), Content: m.Content})" \
"${tab}${tab}result.Messages = append(result.Messages, detailedMessage{Message: copy, ChatID: m.ChatID, Sender: a.pictured(identity(m.From, names[m.From], status)), Content: m.Content})"
gofmt -w internal/cli/cli.go internal/cli/details.go
# batch reads several chats, or who has read what, in one process.
insert pkg/line/legy_schema.thrift "service TalkService {" "    list<MessageReadRange> getMessageReadRange(2: list<string> chatIds, 3: i32 syncReason);"
awk '$0 == "service TalkService {" { print "struct MessageReadRangeEntry {\n    1: i64 startMessageId;\n    2: i64 endMessageId;\n    3: i64 startTime;\n    4: i64 endTime;\n}\n\nstruct MessageReadRange {\n    1: string chatId;\n    2: map<string, list<MessageReadRangeEntry>> ranges;\n}\n" } { print }' pkg/line/legy_schema.thrift > schema.new
mv schema.new pkg/line/legy_schema.thrift
# watch says who read up to which message (operation 55), without another request.
insert internal/events/watch.go "${tab}Message  *messaging.Message \`json:\"message,omitempty\"\`" "${tab}Read     *ReadMark          \`json:\"read,omitempty\"\`
${tab}Unsent   *UnsentMark        \`json:\"unsent,omitempty\"\`"
insert internal/events/watch.go "${tab}event := &Event{Event: \"operation\", Revision: strconv.FormatInt(next, 10), Type: op.Type}" \
"${tab}if op.Type == 55 && messaging.ValidateChatID(op.Param1) == nil {
${tab}${tab}event.Read = &ReadMark{ChatID: op.Param1, By: op.Param2, UpTo: op.Param3}
${tab}}
${tab}if (op.Type == 64 || op.Type == 65) && messaging.ValidateChatID(op.Param1) == nil {
${tab}${tab}event.Unsent = &UnsentMark{ChatID: op.Param1, MessageID: op.Param2}
${tab}}"
cat >> internal/events/watch.go <<'GO'

// ReadMark says that a member has read a chat up to a message.
type ReadMark struct {
	ChatID string `json:"chat_id"`
	By     string `json:"by"`
	UpTo   string `json:"up_to"`
}

// UnsentMark says that a message was unsent (operations 64 and 65).
type UnsentMark struct {
	ChatID    string `json:"chat_id"`
	MessageID string `json:"message_id"`
}
GO
gofmt -w internal/events/watch.go
