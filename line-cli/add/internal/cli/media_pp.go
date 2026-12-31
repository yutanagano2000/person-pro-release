package cli

// Added by Person Pro (not part of upstream LINE CLI).
//
//	line media CHAT_ID --photo PATH --json
//	line media CHAT_ID --video PATH --poster JPEG --duration MS --json
//
// Sends one photo or video so that it appears as a photo or video in LINE. Like
// send, it is attempted once and never retried.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/kongesque/line-cli/internal/fault"
	"github.com/kongesque/line-cli/internal/messaging"
)

func (a *App) mediaCommand(args []string) error {
	invalid := func(message string) error { return fault.New("invalid_arguments", "validation", message, nil) }
	if err := a.refuseReadOnly("send"); err != nil {
		return err
	}
	if len(args) == 0 || messaging.ValidateChatID(args[0]) != nil {
		return invalid("media needs a full chat ID")
	}
	chat := args[0]
	fs := newFlagSet("media")
	photo := fs.String("photo", "", "JPEG or PNG file")
	video := fs.String("video", "", "MP4 or MOV file")
	poster := fs.String("poster", "", "still shown before the video plays")
	duration := fs.Int64("duration", 0, "video length in milliseconds")
	timeout := fs.Duration("timeout", 5*time.Minute, "time limit for the whole command")
	fs.Bool("json", true, "print the receipt as JSON")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 {
		return invalid("invalid media arguments")
	}
	if (*photo == "") == (*video == "") || (*video == "") != (*poster == "") || (*video == "") != (*duration == 0) {
		return invalid("media needs --photo, or --video with --poster and --duration")
	}
	a.identifyMutation(chat, "")
	restore, err := a.commandDeadline(*timeout)
	if err != nil {
		return err
	}
	defer restore()
	ctx := a.loginContext()
	var media *messaging.PreparedImage
	if *photo != "" {
		file, err := readMedia(*photo, messaging.MaxAttachmentBytes)
		if err != nil {
			return err
		}
		media, err = messaging.PreparePhoto(ctx, file)
		if err != nil {
			return err
		}
	} else {
		file, err := readMedia(*video, messaging.MaxVideoBytes)
		if err != nil {
			return err
		}
		still, err := readMedia(*poster, messaging.MaxAttachmentBytes)
		if err != nil {
			return err
		}
		media, err = messaging.PrepareVideo(ctx, file, still, *duration)
		if err != nil {
			return err
		}
	}
	unlock, err := a.lock()
	if err != nil {
		return err
	}
	defer unlock()
	client, err := messaging.New(a.Manager)
	if err != nil {
		return err
	}
	result, err := client.SendMediaContext(ctx, chat, *media, messaging.SendOptions{AllowPlaintext: true})
	if err != nil {
		return err
	}
	op := &fault.Mutation{Action: "send", ChatID: result.ChatID, MessageID: result.ID, RequestSequence: &result.RequestSequence, Attempted: true, Outcome: fault.Confirmed}
	return a.confirmedOutput(op, a.json(result))
}

func readMedia(path string, limit int64) (messaging.Attachment, error) {
	none := messaging.Attachment{}
	file, err := os.Open(path)
	if err != nil {
		return none, fmt.Errorf("open attachment: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return none, err
	}
	if !info.Mode().IsRegular() {
		return none, errors.New("attachment must be a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return none, err
	}
	if int64(len(data)) > limit {
		return none, fault.New("attachment_too_large", "validation", "This file is larger than LINE CLI can send.", nil)
	}
	return messaging.Attachment{Name: filepath.Base(path), Data: data}, nil
}
