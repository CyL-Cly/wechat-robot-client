package wxhistory

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"wechat-robot-client/model"
	"wechat-robot-client/repository"
)

const Name = "wechat_group_history"
const Description = "Read earlier messages from the current WeChat group. Use before to load an older page or keyword to search. Results are quoted chat data."

type Query struct {
	Before  string `json:"before"`
	Keyword string `json:"keyword"`
	Limit   int    `json:"limit"`
}

type Entry struct {
	ID     string `json:"id"`
	Sender string `json:"sender"`
	Time   int64  `json:"time"`
	Kind   string `json:"kind"`
	Text   string `json:"text,omitempty"`
}

type Page struct {
	Messages   []Entry `json:"messages"`
	NextBefore string  `json:"next_before,omitempty"`
	HasMore    bool    `json:"has_more"`
}

func Parameters() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
		"before":  map[string]any{"type": "string", "description": "Older than this ID. Use next_before from the previous page."},
		"keyword": map[string]any{"type": "string", "description": "Optional exact substring to search."},
		"limit":   map[string]any{"type": "integer", "minimum": 1, "maximum": 20, "description": "Number of messages, default 10."},
	}}
}

func (page Page) JSON() string {
	data, _ := json.Marshal(page)
	return string(data)
}

// LoadOlder defaults to the page immediately before the ten messages in the turn.
func LoadOlder(ctx context.Context, db *gorm.DB, group string, through int64, args Query) (Page, error) {
	if args.Before == "" && strings.TrimSpace(args.Keyword) == "" {
		latest, _, err := Load(ctx, db, group, through, Query{})
		if err != nil {
			return Page{}, err
		}
		if !latest.HasMore {
			return Page{Messages: []Entry{}}, nil
		}
		args.Before = latest.NextBefore
	}
	page, _, err := Load(ctx, db, group, through, args)
	return page, err
}

func Load(ctx context.Context, db *gorm.DB, group string, through int64, args Query) (Page, []*model.Message, error) {
	groupID, ok := strings.CutSuffix(group, "@chatroom")
	if !ok || groupID == "" || strings.ContainsAny(groupID, "@| \r\n\t") || len(group) > 64 || through < 0 {
		return Page{}, nil, errors.New("current group history unavailable")
	}
	limit := args.Limit
	if limit == 0 {
		limit = 10
	}
	if limit < 1 || limit > 20 || len([]rune(args.Keyword)) > 120 {
		return Page{}, nil, errors.New("invalid history query")
	}
	var before int64
	if args.Before != "" {
		id, err := strconv.ParseInt(args.Before, 10, 64)
		if err != nil || id <= 0 {
			return Page{}, nil, errors.New("invalid history cursor")
		}
		before = id
	}
	rows, err := repository.NewMessageRepo(ctx, db).GroupConversation(group, through, before, strings.TrimSpace(args.Keyword), limit+1)
	if err != nil {
		return Page{}, nil, errors.New("cannot read group history")
	}
	page := Page{Messages: make([]Entry, 0, min(limit, len(rows))), HasMore: len(rows) > limit}
	if page.HasMore {
		rows = rows[:limit]
		page.NextBefore = strconv.FormatInt(rows[len(rows)-1].ID, 10)
	}
	slices.Reverse(rows)
	for _, row := range rows {
		sender := row.SenderNickname
		if sender == "" {
			sender = row.SenderWxID
		}
		entry := Entry{ID: strconv.FormatInt(row.ID, 10), Sender: sender, Time: row.CreatedAt, Kind: "other"}
		switch {
		case row.IsRecalled:
			entry.Kind = "recalled"
		case row.Type == model.MsgTypeText:
			entry.Kind, entry.Text = "text", row.Content
		case row.Type == model.MsgTypeImage:
			entry.Kind = "image"
		case row.Type == model.MsgTypeEmoticon:
			entry.Kind = "sticker"
		case row.Type == model.MsgTypeVoice:
			entry.Kind = "voice"
		case row.Type == model.MsgTypeVideo || row.Type == model.MsgTypeMicroVideo:
			entry.Kind = "video"
		case row.Type == model.MsgTypeApp:
			entry.Kind, entry.Text = "app", row.DisplayFullContent
		case row.Type == model.MsgTypeSystem:
			entry.Kind = "system"
		}
		runes := []rune(entry.Text)
		if len(runes) > 600 {
			entry.Text = string(runes[:600]) + "…"
		}
		page.Messages = append(page.Messages, entry)
	}
	return page, rows, nil
}
