package line

// Added by Person Pro (not part of upstream LINE CLI).

import (
	"context"
	"encoding/json"
	"errors"
)

// ReadRange says how far each other member has read one chat.
type ReadRange struct {
	ChatID string                      `json:"chatId"`
	Ranges map[string][]ReadRangeEntry `json:"ranges"`
}

type ReadRangeEntry struct {
	StartMessageID json.Number `json:"startMessageId"`
	EndMessageID   json.Number `json:"endMessageId"`
	StartTime      json.Number `json:"startTime"`
	EndTime        json.Number `json:"endTime"`
}

// ReadRanges reads who has read what. It sends no read receipt.
func (c *Client) ReadRanges(ctx context.Context, chats []string) ([]ReadRange, error) {
	resp, err := c.callRPCContext(ctx, "TalkService", "getMessageReadRange", chats, 0)
	if err != nil {
		return nil, err
	}
	var wrapper struct {
		Code *int        `json:"code"`
		Data []ReadRange `json:"data"`
	}
	if err := json.Unmarshal(resp, &wrapper); err != nil || wrapper.Code == nil {
		return nil, errors.New("invalid getMessageReadRange response")
	}
	if *wrapper.Code != 0 {
		return nil, responseError(200, resp)
	}
	return wrapper.Data, nil
}
