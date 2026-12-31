package cli

// Added by Person Pro (not part of upstream LINE CLI). Read only.
//
//	line note CHAT_ID [--cursor C]   one page of a group's notes, as JSON

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/kongesque/line-cli/internal/fault"
	"github.com/kongesque/line-cli/internal/session"
	"github.com/kongesque/line-cli/pkg/line"
)

type noteLinkJSON struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

type noteJSON struct {
	ID        string        `json:"id"`
	From      string        `json:"from"`
	Name      string        `json:"name"`
	CreatedAt int64         `json:"created_at"`
	Text      string        `json:"text"`
	Likes     int           `json:"likes"`
	Comments  int           `json:"comments"`
	Photos    int           `json:"photos"`
	Link      *noteLinkJSON `json:"link,omitempty"`
}

func (a *App) noteCommand(args []string) error {
	invalid := func(message string) error { return fault.New("invalid_arguments", "validation", message, nil) }
	if len(args) == 0 || (!strings.HasPrefix(args[0], "c") && !strings.HasPrefix(args[0], "r")) {
		return invalid("note needs a full group ID")
	}
	chat := args[0]
	fs := newFlagSet("note")
	cursor := fs.String("cursor", "", "continue a page")
	timeout := fs.Duration("timeout", time.Minute, "time limit for the whole command")
	if err := fs.Parse(args[1:]); err != nil {
		return invalid(err.Error())
	}
	if fs.NArg() != 0 {
		return invalid("unexpected arguments")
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
	return a.notePage(a.loginContext(), chat, *cursor)
}

func (a *App) notePage(ctx context.Context, chat, cursor string) error {
	var notes []line.Note
	var next string
	err := a.Manager.DoContext(ctx, func(api session.API) error {
		me, err := api.GetProfileContext(ctx)
		if err != nil {
			return err
		}
		notes, next, err = api.Notes(ctx, me.Mid, chat, cursor)
		return err
	})
	if errors.Is(err, line.ErrNotesUnavailable) {
		return fault.New("notes_unavailable", "request", "notes are not available in this chat", nil)
	}
	if err != nil {
		return err
	}
	rows := make([]noteJSON, 0, len(notes))
	for _, n := range notes {
		row := noteJSON{ID: n.ID, From: n.From, Name: n.Name, CreatedAt: n.CreateTime, Text: n.Text, Likes: n.Likes, Comments: n.Comments, Photos: n.Photos}
		if n.LinkURL != "" {
			row.Link = &noteLinkJSON{Title: n.LinkTitle, URL: n.LinkURL}
		}
		rows = append(rows, row)
	}
	return a.json(struct {
		Notes      []noteJSON `json:"notes"`
		NextCursor string     `json:"next_cursor,omitempty"`
	}{rows, next})
}
