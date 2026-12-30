package cli

// Added by Person Pro (not part of upstream LINE CLI). Read only.
//
//	line album --list [--cursor C]                                  one page of every album this account can see
//	line album CHAT_ID --album ID [--cursor C]                      one page of photos, as JSON
//	line album CHAT_ID --album ID --item OID[:v]... --output-dir D  save them as D/OID, one JSON line per item
//	                                                 [--thumb]      small stills instead of the originals

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kongesque/line-cli/internal/fault"
	"github.com/kongesque/line-cli/internal/session"
	"github.com/kongesque/line-cli/pkg/line"
)

const (
	maxAlbumItems     = 50
	maxAlbumFileBytes = 1 << 30
)

type albumItems []string

func (v *albumItems) String() string     { return strings.Join(*v, ",") }
func (v *albumItems) Set(s string) error { *v = append(*v, s); return nil }

type albumPhotoJSON struct {
	OID       string `json:"oid"`
	Kind      string `json:"kind"`
	CreatedBy string `json:"created_by"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	ShotTime  int64  `json:"shot_time"`
}

func (a *App) albumCommand(args []string) error {
	invalid := func(message string) error { return fault.New("invalid_arguments", "validation", message, nil) }
	list := len(args) > 0 && args[0] == "--list"
	if len(args) == 0 || (!list && !strings.HasPrefix(args[0], "c") && !strings.HasPrefix(args[0], "u") && !strings.HasPrefix(args[0], "r")) {
		return invalid("album needs a full chat ID, or --list")
	}
	chat := args[0]
	fs := newFlagSet("album")
	album := fs.String("album", "", "album ID")
	cursor := fs.String("cursor", "", "continue a page")
	dir := fs.String("output-dir", "", "existing folder for --item")
	thumb := fs.Bool("thumb", false, "save small stills")
	timeout := fs.Duration("timeout", 10*time.Minute, "time limit for the whole command")
	var items albumItems
	fs.Var(&items, "item", "photo OID, or OID:v for a video (repeatable)")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 {
		return invalid("invalid album arguments")
	}
	if list && (*album != "" || *dir != "" || len(items) != 0) {
		return invalid("album --list takes only --cursor")
	}
	if !list && *album == "" || (len(items) == 0) != (*dir == "") || len(items) > maxAlbumItems {
		return invalid("album needs --album, and --item together with --output-dir")
	}
	restore, err := a.commandDeadline(*timeout)
	if err != nil {
		return err
	}
	defer restore()
	unlock, err := a.lock()
	if err != nil {
		return err
	}
	defer unlock()
	ctx := a.loginContext()
	if list {
		return a.albumList(ctx, *cursor)
	}
	if len(items) == 0 {
		return a.albumPage(ctx, chat, *album, *cursor)
	}
	out := json.NewEncoder(a.Out)
	for _, item := range items {
		oid, sid := item, "a"
		if s, ok := strings.CutSuffix(item, ":v"); ok {
			oid, sid = s, "v"
		}
		size, err := a.albumFile(ctx, *dir, chat, *album, oid, sid, *thumb)
		if err != nil {
			// A missing or refused photo does not stop the others; losing the
			// session, the deadline, or the disk does.
			var response *line.ResponseError
			gone := errors.Is(err, line.ErrOBSObjectNotFound) || errors.Is(err, line.ErrOBSEncodingIncomplete) || errors.Is(err, line.ErrOBSSizeLimit)
			if ctx.Err() != nil || (!gone && (!errors.As(err, &response) || line.IsAuthError(err))) {
				return err
			}
			if err := out.Encode(map[string]any{"oid": oid, "ok": false}); err != nil {
				return err
			}
			continue
		}
		if err := out.Encode(map[string]any{"oid": oid, "ok": true, "bytes": size}); err != nil {
			return err
		}
	}
	return nil
}

type albumJSON struct {
	ID        string `json:"id"`
	Chat      string `json:"chat"`
	Title     string `json:"title"`
	Photos    int    `json:"photos"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

func (a *App) albumList(ctx context.Context, cursor string) error {
	var albums []line.Album
	var next string
	err := a.Manager.DoContext(ctx, func(api session.API) error {
		me, err := api.GetProfileContext(ctx)
		if err != nil {
			return err
		}
		albums, next, err = api.Albums(ctx, me.Mid, cursor)
		return err
	})
	if err != nil {
		return err
	}
	rows := make([]albumJSON, 0, len(albums))
	for _, x := range albums {
		rows = append(rows, albumJSON{x.ID, x.ChatID, x.Title, x.Photos, x.CreateTime, x.UpdateTime})
	}
	return a.json(struct {
		SchemaVersion int         `json:"schema_version"`
		Albums        []albumJSON `json:"albums"`
		NextCursor    string      `json:"next_cursor"`
	}{1, rows, next})
}

func (a *App) albumPage(ctx context.Context, chat, album, cursor string) error {
	var photos []line.AlbumPhoto
	var next string
	err := a.Manager.DoContext(ctx, func(api session.API) error {
		me, err := api.GetProfileContext(ctx)
		if err != nil {
			return err
		}
		photos, next, err = api.AlbumPhotos(ctx, me.Mid, chat, album, cursor)
		return err
	})
	if errors.Is(err, line.ErrAlbumDeleted) {
		return fault.New("album_deleted", "lookup", "This album was deleted in LINE.", err)
	}
	if err != nil {
		return err
	}
	rows := make([]albumPhotoJSON, 0, len(photos))
	for _, p := range photos {
		kind := "image"
		if p.SID == "v" {
			kind = "video"
		}
		rows = append(rows, albumPhotoJSON{p.OID, kind, p.CreatedBy, p.Width, p.Height, p.ShotTime})
	}
	return a.json(struct {
		SchemaVersion int              `json:"schema_version"`
		Photos        []albumPhotoJSON `json:"photos"`
		NextCursor    string           `json:"next_cursor"`
	}{1, rows, next})
}

// albumFile publishes a complete file only, and never replaces one.
func (a *App) albumFile(ctx context.Context, dir, chat, album, oid, sid string, thumb bool) (int64, error) {
	f, err := os.CreateTemp(dir, ".line-album-*")
	if err != nil {
		return 0, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	err = a.Manager.DoContext(ctx, func(api session.API) error {
		// DoContext may run this again after renewing the session.
		if err := f.Truncate(0); err != nil {
			return err
		}
		if _, err := f.Seek(0, 0); err != nil {
			return err
		}
		return api.DownloadAlbumPhotoTo(ctx, f, chat, album, oid, sid, thumb, maxAlbumFileBytes)
	})
	if err != nil {
		return 0, err
	}
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if info.Size() == 0 { // LINE answers 200 with no body for a photo that is gone
		return 0, line.ErrOBSObjectNotFound
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	// oid was checked to be a single path segment before the download started.
	return info.Size(), os.Rename(f.Name(), filepath.Join(dir, oid))
}
