package line

// Added by Person Pro (not part of upstream LINE CLI): read the notes of a
// group. Read only — nothing here writes, likes, or comments. LINE does not let
// this session download the photos of a note, so only their number is reported.
// The request shape follows LINEJS (MIT), packages/linejs/base/timeline.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const (
	noteServiceChannelID = "1341209850"
	noteForbiddenCode    = 403
	maxNoteListBytes     = 8 << 20
)

// ErrNotesUnavailable means LINE has no notes the account can read in the chat.
var ErrNotesUnavailable = errors.New("notes are not available in this chat")

var noteCursor = regexp.MustCompile(`^([0-9A-Za-z_-]{1,64}):([0-9]{1,20})$`)

// Note is one post. Photos counts its photos and videos.
type Note struct {
	ID, From, Name, Text string
	CreateTime           int64
	Likes, Comments      int
	Photos               int
	LinkTitle, LinkURL   string
}

// Notes returns one page of a group's notes, newest first, and the next cursor
// (empty on the last page). mid is the signed-in account.
func (c *Client) Notes(ctx context.Context, mid, chatID, cursor string) ([]Note, string, error) {
	if !c.legy() {
		return nil, "", errors.New("notes need a LEGY session; run line login")
	}
	if mid == "" || !isHeaderSafeToken(mid) || chatID == "" || !isHeaderSafeToken(chatID) {
		return nil, "", errors.New("invalid note arguments")
	}
	q := url.Values{"homeId": {chatID}, "sourceType": {"TALKROOM"}, "likeLimit": {"0"}, "commentLimit": {"0"}}
	if cursor != "" {
		m := noteCursor.FindStringSubmatch(cursor)
		if m == nil {
			return nil, "", errors.New("invalid note arguments")
		}
		q.Set("postId", m[1])
		q.Set("updatedTime", m[2])
	}
	token, err := c.AcquireChannelAccessTokenContext(ctx, noteServiceChannelID)
	if err != nil {
		return nil, "", fmt.Errorf("note channel token: %w", err)
	}
	// LEGY takes a POST and reads the real method from x-lhm.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.legyBaseURL()+"/ext/note/nt/api/v57/post/list.json?"+q.Encode(), http.NoBody)
	if err != nil {
		return nil, "", errors.New("invalid note request")
	}
	c.setClientIdentity(req, "")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("x-lal", "ja_JP")
	req.Header.Set("x-lpv", "1")
	req.Header.Set("x-lsr", "JP")
	req.Header.Set("x-lhm", http.MethodGet)
	req.Header.Set("x-line-bdbtemplateversion", "v1")
	req.Header.Set("X-Line-Mid", mid)
	req.Header.Set("X-Line-ChannelToken", token)
	if c.AccessToken != "" {
		req.Header.Set("x-line-access", c.AccessToken)
	}
	resp, err := doLINERequest(c.HTTPClient, req)
	if err != nil {
		return nil, "", requestFailure("transport", err)
	}
	body, err := readResponseBody(resp, maxNoteListBytes)
	if resp.StatusCode != http.StatusOK {
		return nil, "", &ResponseError{Status: resp.StatusCode}
	}
	if err != nil {
		return nil, "", requestFailure("response_read", err)
	}
	return decodeNotes(body, cursor)
}

func decodeNotes(body []byte, cursor string) ([]Note, string, error) {
	var page struct {
		Code   *int `json:"code"`
		Result struct {
			Feeds []struct {
				Post struct {
					Info struct {
						ID         string `json:"postId"`
						CreateTime int64  `json:"createdTime"`
						Likes      int    `json:"likeCount"`
						Comments   int    `json:"commentCount"`
						Status     string `json:"status"`
					} `json:"postInfo"`
					User struct {
						Mid  string `json:"writerMid"`
						Name string `json:"nickname"`
					} `json:"userInfo"`
					Contents struct {
						Text  string            `json:"text"`
						Media []json.RawMessage `json:"media"`
					} `json:"contents"`
					Additional struct {
						Title string `json:"title"`
						URL   struct {
							Target string `json:"targetUrl"`
						} `json:"url"`
					} `json:"additionalContents"`
				} `json:"post"`
			} `json:"feeds"`
			Scroll struct {
				PostID      string `json:"postId"`
				UpdatedTime int64  `json:"updatedTime"`
			} `json:"scrollInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &page); err != nil || page.Code == nil {
		return nil, "", requestFailure("response_decode", errors.New("note list is not the expected JSON"))
	}
	if *page.Code == noteForbiddenCode {
		return nil, "", ErrNotesUnavailable
	}
	if *page.Code != 0 {
		return nil, "", fmt.Errorf("note list refused (code %d)", *page.Code)
	}
	notes := make([]Note, 0, len(page.Result.Feeds))
	for _, f := range page.Result.Feeds {
		p := f.Post
		if p.Info.ID == "" || p.Info.CreateTime <= 0 {
			continue
		}
		n := Note{ID: p.Info.ID, From: p.User.Mid, Name: p.User.Name, Text: p.Contents.Text, CreateTime: p.Info.CreateTime, Likes: p.Info.Likes, Comments: p.Info.Comments, Photos: len(p.Contents.Media)}
		if u, err := url.Parse(p.Additional.URL.Target); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
			n.LinkTitle, n.LinkURL = strings.TrimSpace(p.Additional.Title), u.String()
		}
		notes = append(notes, n)
	}
	next := ""
	if s := page.Result.Scroll; s.PostID != "" && s.UpdatedTime > 0 && len(page.Result.Feeds) > 0 {
		next = fmt.Sprintf("%s:%d", s.PostID, s.UpdatedTime)
	}
	if next == cursor || !noteCursor.MatchString(next) {
		next = ""
	}
	return notes, next, nil
}

// contactSettings holds a contact's setting bits. It is read from LINE but
// never written out, so the JSON of line contacts keeps its shape.
type contactSettings int64

func (s *contactSettings) UnmarshalJSON(data []byte) error {
	n, err := strconv.ParseInt(strings.Trim(string(data), `"`), 10, 64)
	if err != nil {
		n = 0
	}
	*s = contactSettings(n)
	return nil
}

// IsZero keeps the field out of JSON output (omitzero).
func (contactSettings) IsZero() bool { return true }

// Muted reports whether the account turned the contact's notifications off.
func (s contactSettings) Muted() bool { return s&1 != 0 }
