package cli

// Added by Person Pro (not part of upstream LINE CLI). Read only.
//
//	line batch --chats ID,ID... [--limit N]            newest page of each chat and how far others have read
//	line batch --reads ID,ID...                        only how far others have read
//
// One JSON line per result, so finished results survive a later failure. One
// process does what one process per chat did.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/kongesque/line-cli/internal/fault"
	"github.com/kongesque/line-cli/internal/messaging"
	"github.com/kongesque/line-cli/internal/session"
	"github.com/kongesque/line-cli/pkg/line"
)

const maxBatch = 50

type batchError struct {
	Code string `json:"code"`
}

type batchLine struct {
	ChatID string            `json:"chat_id,omitempty"`
	OK     bool              `json:"ok"`
	Page   *detailedHistory  `json:"page,omitempty"`
	Reads  map[string]string `json:"reads,omitempty"`
	Error  *batchError       `json:"error,omitempty"`
}

func batchFault(err error) *batchError {
	var f *fault.Error
	if errors.As(err, &f) {
		return &batchError{f.Code}
	}
	return &batchError{"remote_failed"}
}

func (a *App) batchCommand(args []string) error {
	invalid := func(message string) error { return fault.New("invalid_arguments", "validation", message, nil) }
	fs := newFlagSet("batch")
	chatList := fs.String("chats", "", "chat IDs, comma separated")
	readList := fs.String("reads", "", "chat IDs, comma separated")
	limit := fs.Int("limit", 50, "messages per chat, 1 to 100")
	timeout := fs.Duration("timeout", 5*time.Minute, "time limit for the whole command")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return invalid("invalid batch arguments")
	}
	split := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(s, ",")
	}
	chats, reads := split(*chatList), split(*readList)
	if (len(chats) == 0) == (len(reads) == 0) || len(chats) > maxBatch || len(reads) > maxBatch || *limit < 1 || *limit > 100 {
		return invalid("batch needs --chats or --reads with at most 50 chats")
	}
	for _, id := range append(append([]string{}, chats...), reads...) {
		if messaging.ValidateChatID(id) != nil {
			return invalid("batch needs full chat IDs")
		}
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
	out := json.NewEncoder(a.Out)
	if len(reads) > 0 {
		ranges, err := a.readRanges(ctx, reads)
		if err != nil {
			return err
		}
		for _, chat := range reads {
			if err := out.Encode(batchLine{ChatID: chat, OK: true, Reads: ranges[chat]}); err != nil {
				return err
			}
		}
		return nil
	}
	client, err := messaging.New(a.Manager)
	if err != nil {
		return err
	}
	pages := make([]*messaging.HistoryPage, len(chats))
	faults := make([]*batchError, len(chats))
	var writers []string
	for i, chat := range chats {
		pages[i], err = client.HistoryPageContext(ctx, chat, *limit, "")
		if err != nil {
			// Local session failures end the batch; a single refused chat does not.
			if ctx.Err() != nil || enrichmentError(err) != nil {
				return err
			}
			pages[i], faults[i] = nil, batchFault(err)
			continue
		}
		for _, m := range pages[i].Messages {
			writers = append(writers, m.From)
		}
	}
	// Names and read positions are fetched once for every chat together.
	names, err := a.profileNames(writers)
	if err != nil {
		return err
	}
	ranges, err := a.readRanges(ctx, chats)
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		ranges = nil // the messages are still worth showing
	}
	for i, chat := range chats {
		row := batchLine{ChatID: chat, OK: pages[i] != nil, Error: faults[i], Reads: ranges[chat]}
		if pages[i] != nil {
			row.Page = a.detailPage(chat, pages[i], names)
		}
		if err := out.Encode(row); err != nil {
			return err
		}
	}
	return nil
}

// readRanges returns chat -> member -> newest message ID that member has read.
func (a *App) readRanges(ctx context.Context, chats []string) (map[string]map[string]string, error) {
	var ranges []line.ReadRange
	if err := a.Manager.DoContext(ctx, func(api session.API) (err error) {
		ranges, err = api.ReadRanges(ctx, chats)
		return
	}); err != nil {
		return nil, err
	}
	result := make(map[string]map[string]string, len(ranges))
	for _, r := range ranges {
		last := make(map[string]string, len(r.Ranges))
		for member, entries := range r.Ranges {
			var newest int64
			for _, e := range entries {
				if n, err := e.EndMessageID.Int64(); err == nil && n > newest {
					newest, last[member] = n, e.EndMessageID.String()
				}
			}
		}
		result[r.ChatID] = last
	}
	return result, nil
}

// detailPage is detailedMessages without its per-chat name lookups.
func (a *App) detailPage(chat string, page *messaging.HistoryPage, names map[string]string) *detailedHistory {
	result := &detailedHistory{SchemaVersion: 1, Chat: identity(chat, "", "not_requested"), Order: page.Order, NextCursor: page.NextCursor, Exhausted: &page.Exhausted, StopReason: page.StopReason, Messages: make([]detailedMessage, 0, len(page.Messages))}
	for _, m := range page.Messages {
		m.Status, m.Error, m.Text, m.FileName = m.Content.Status, "", m.Content.Text, ""
		if m.Content.Attachment != nil && m.Content.Attachment.Name != nil {
			m.FileName = *m.Content.Attachment.Name
		}
		result.Messages = append(result.Messages, detailedMessage{Message: m, ChatID: m.ChatID, Sender: a.pictured(identity(m.From, names[m.From], "unavailable")), Content: m.Content})
	}
	return result
}
