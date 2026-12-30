package line

// Added by Person Pro (not part of upstream LINE CLI): read the photos of a
// album, and list the albums. Read only — nothing here creates, changes, or deletes albums.
// The request shape follows LINEJS (MIT), packages/linejs/base/service/moa.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	albumServiceChannelID = "1375220249"
	albumDeletedCode      = 30105
	maxAlbumListBytes     = 8 << 20
)

// ErrAlbumDeleted means somebody deleted the album in LINE.
var ErrAlbumDeleted = errors.New("the album was deleted")

// AlbumPhoto is one photo or video. SID is "a" for a photo and "v" for a video.
type AlbumPhoto struct {
	OID, SID, CreatedBy string
	Width, Height       int
	ShotTime            int64
}

func (c *Client) albumRequest(ctx context.Context, path, accept string) (*http.Request, error) {
	if !c.legy() {
		return nil, errors.New("albums need a LEGY session; run line login")
	}
	token, err := c.AcquireChannelAccessTokenContext(ctx, albumServiceChannelID)
	if err != nil {
		return nil, fmt.Errorf("album channel token: %w", err)
	}
	// LEGY takes a POST and reads the real method from x-lhm.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.legyBaseURL()+path, http.NoBody)
	if err != nil {
		return nil, errors.New("invalid album request")
	}
	c.setClientIdentity(req, "")
	req.Header.Set("Accept", accept)
	req.Header.Set("x-lal", "ja_JP")
	req.Header.Set("x-lpv", "1")
	req.Header.Set("x-lhm", http.MethodGet)
	req.Header.Set("X-Line-ChannelToken", token)
	if c.AccessToken != "" {
		req.Header.Set("x-line-access", c.AccessToken)
	}
	return req, nil
}

// Album is one album the signed-in account can see. ChatID is a group ID, or
// the other person's ID for a one-to-one chat.
type Album struct {
	ID, ChatID, Title string
	Photos            int
	CreateTime        int64
	UpdateTime        int64
}

// Albums returns one page of every album the account can see, newest first,
// and the next cursor (empty on the last page).
func (c *Client) Albums(ctx context.Context, mid, cursor string) ([]Album, string, error) {
	if mid == "" || !isHeaderSafeToken(mid) {
		return nil, "", errors.New("invalid album arguments")
	}
	q := url.Values{"cursor": {cursor}, "orderBy": {"createTimeDesc"}, "include": {""}}
	req, err := c.albumRequest(ctx, "/ext/album/moa/v2/albums?"+q.Encode(), "application/json")
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("X-Line-Mid", mid)
	resp, err := doLINERequest(c.HTTPClient, req)
	if err != nil {
		return nil, "", requestFailure("transport", err)
	}
	body, err := readResponseBody(resp, maxAlbumListBytes)
	if resp.StatusCode != http.StatusOK {
		return nil, "", &ResponseError{Status: resp.StatusCode}
	}
	if err != nil {
		return nil, "", requestFailure("response_read", err)
	}
	var page struct {
		Code   int `json:"code"`
		Result struct {
			Albums []struct {
				ID         json.RawMessage `json:"albumId"`
				ChatID     string          `json:"chatId"`
				Title      string          `json:"title"`
				Photos     int             `json:"photoCount"`
				CreateTime int64           `json:"createTime"`
				UpdateTime int64           `json:"updateTime"`
			} `json:"albums"`
			Cursor     string `json:"cursor"`
			NextCursor string `json:"nextCursor"`
			HasMore    *bool  `json:"hasMore"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, "", requestFailure("response_decode", errors.New("album list is not the expected JSON"))
	}
	if page.Code != 0 {
		return nil, "", fmt.Errorf("album list refused (code %d)", page.Code)
	}
	albums := make([]Album, 0, len(page.Result.Albums))
	for _, a := range page.Result.Albums {
		id := strings.Trim(string(a.ID), `"`) // a number or a string
		if id == "" || validateAlbumPreviewInputs("x", a.ChatID, id) != nil {
			continue
		}
		albums = append(albums, Album{ID: id, ChatID: a.ChatID, Title: a.Title, Photos: a.Photos, CreateTime: a.CreateTime, UpdateTime: a.UpdateTime})
	}
	next := page.Result.NextCursor
	if next == "" && page.Result.Cursor != cursor {
		next = page.Result.Cursor
	}
	if next == cursor || len(page.Result.Albums) == 0 || (page.Result.HasMore != nil && !*page.Result.HasMore) {
		next = ""
	}
	return albums, next, nil
}

// AlbumPhotos returns one page of an album, newest first, and the next cursor
// (empty on the last page). mid is the signed-in account.
func (c *Client) AlbumPhotos(ctx context.Context, mid, chatID, albumID, cursor string) ([]AlbumPhoto, string, error) {
	if albumID == "" || mid == "" || !isHeaderSafeToken(mid) || validateAlbumPreviewInputs("x", chatID, albumID) != nil {
		return nil, "", errors.New("invalid album arguments")
	}
	q := url.Values{"cursor": {cursor}, "pageSize": {"100"}, "orderBy": {"createTimeDesc"}, "include": {"all"}, "filterType": {""}}
	req, err := c.albumRequest(ctx, "/ext/album/api/v6/albums/"+url.PathEscape(albumID)+"/photos?"+q.Encode(), "application/json")
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("X-Line-Mid", mid)
	req.Header.Set("X-Line-Chat-Id", chatID)
	resp, err := doLINERequest(c.HTTPClient, req)
	if err != nil {
		return nil, "", requestFailure("transport", err)
	}
	body, err := readResponseBody(resp, maxAlbumListBytes)
	if resp.StatusCode != http.StatusOK {
		return nil, "", &ResponseError{Status: resp.StatusCode}
	}
	if err != nil {
		return nil, "", requestFailure("response_read", err)
	}
	var page struct {
		Code   int `json:"code"`
		Result struct {
			Photos []struct {
				Resource struct {
					OID string `json:"oid"`
					SID string `json:"sid"`
				} `json:"obsResourceId"`
				CreatedBy string `json:"createUserMid"`
				Width     int    `json:"width"`
				Height    int    `json:"height"`
				ShotTime  int64  `json:"shotTime"`
			} `json:"photos"`
			NextCursor string `json:"nextCursor"`
			HasMore    bool   `json:"hasMore"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, "", requestFailure("response_decode", errors.New("album page is not the expected JSON"))
	}
	if page.Code == albumDeletedCode {
		return nil, "", ErrAlbumDeleted
	}
	if page.Code != 0 {
		return nil, "", fmt.Errorf("album list refused (code %d)", page.Code)
	}
	photos := make([]AlbumPhoto, 0, len(page.Result.Photos))
	for _, p := range page.Result.Photos {
		if p.Resource.SID != "v" {
			p.Resource.SID = "a"
		}
		if validateAlbumPreviewInputs(p.Resource.OID, chatID, albumID) != nil {
			continue
		}
		photos = append(photos, AlbumPhoto{OID: p.Resource.OID, SID: p.Resource.SID, CreatedBy: p.CreatedBy, Width: p.Width, Height: p.Height, ShotTime: p.ShotTime})
	}
	next := page.Result.NextCursor
	if !page.Result.HasMore || next == cursor {
		next = ""
	}
	return photos, next, nil
}

// DownloadAlbumPhotoTo writes a photo or video, or its small still when thumb
// is set.
func (c *Client) DownloadAlbumPhotoTo(ctx context.Context, w io.Writer, chatID, albumID, oid, sid string, thumb bool, limit int64) error {
	if err := validateAlbumPreviewInputs(oid, chatID, albumID); err != nil {
		return err
	}
	if sid != "a" && sid != "v" {
		return errors.New("album resource must be a or v")
	}
	path := "/oa/r/album/" + sid + "/" + url.PathEscape(oid)
	if thumb {
		path += "/" + albumPreviewTID
	}
	req, err := c.albumRequest(ctx, path, "*/*")
	if err != nil {
		return err
	}
	req.Header.Set("X-Line-Mid", chatID)
	req.Header.Set("X-Line-Album", albumID)
	resp, err := doLINERequest(c.obsHTTPClient(), req)
	if err != nil {
		return requestFailure("transport", err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return copyMediaBody(w, resp, limit)
	case http.StatusAccepted:
		_, _ = readResponseBody(resp, maxErrorResponseBytes)
		return ErrOBSEncodingIncomplete
	case http.StatusNotFound:
		_, _ = readResponseBody(resp, maxErrorResponseBytes)
		return ErrOBSObjectNotFound
	default:
		_, _ = readResponseBody(resp, maxErrorResponseBytes)
		return &ResponseError{Status: resp.StatusCode}
	}
}
