package model

import (
	"errors"
	"math"
	"net/url"
	"strings"
	"unicode/utf8"
)

// GroupNoticeOptions extends the notice fields shared by global and per-group
// settings. Pointers distinguish omitted fields from explicitly cleared values.
type GroupNoticeOptions struct {
	WelcomeCardTitle     *string      `gorm:"type:varchar(255)" json:"welcome_card_title"`
	WelcomeCardThumbURL  *string      `gorm:"column:welcome_card_thumb_url;type:varchar(255)" json:"welcome_card_thumb_url"`
	LeaveNoticeType      *WelcomeType `gorm:"column:leave_chat_room_alert_type;type:varchar(8)" json:"leave_chat_room_alert_type"`
	LeaveEmojiMD5        *string      `gorm:"column:leave_chat_room_alert_emoji_md5;type:varchar(64)" json:"leave_chat_room_alert_emoji_md5"`
	LeaveEmojiLen        *int64       `gorm:"column:leave_chat_room_alert_emoji_len" json:"leave_chat_room_alert_emoji_len"`
	LeaveImageURL        *string      `gorm:"column:leave_chat_room_alert_image_url;type:varchar(255)" json:"leave_chat_room_alert_image_url"`
	LeaveURL             *string      `gorm:"column:leave_chat_room_alert_url;type:varchar(255)" json:"leave_chat_room_alert_url"`
	LeaveCardDescription *string      `gorm:"column:leave_chat_room_alert_card_description;type:varchar(255)" json:"leave_chat_room_alert_card_description"`
	LeaveCardTitle       *string      `gorm:"column:leave_chat_room_alert_card_title;type:varchar(255)" json:"leave_chat_room_alert_card_title"`
	LeaveCardThumbURL    *string      `gorm:"column:leave_chat_room_alert_card_thumb_url;type:varchar(255)" json:"leave_chat_room_alert_card_thumb_url"`
}

func (o GroupNoticeOptions) Validate(leaveEnabled *bool, leaveText string) error {
	for _, content := range []*string{o.WelcomeCardTitle, o.LeaveCardTitle, o.LeaveCardDescription} {
		if content != nil && utf8.RuneCountInString(*content) > 255 {
			return errors.New("卡片标题和说明最多 255 个字符")
		}
	}
	for _, address := range []*string{o.WelcomeCardThumbURL, o.LeaveCardThumbURL, o.LeaveImageURL, o.LeaveURL} {
		if address == nil || *address == "" {
			continue
		}
		u, err := url.Parse(*address)
		if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || utf8.RuneCountInString(*address) > 255 {
			return errors.New("请填写 255 个字符以内的 HTTP 或 HTTPS 地址")
		}
	}
	if o.LeaveNoticeType == nil {
		return nil
	}
	if utf8.RuneCountInString(leaveText) > 255 {
		return errors.New("退群提醒文本最多 255 个字符")
	}
	requiresContent := leaveEnabled != nil && *leaveEnabled
	switch *o.LeaveNoticeType {
	case WelcomeTypeText:
		if requiresContent && strings.TrimSpace(leaveText) == "" {
			return errors.New("请填写退群提醒文本")
		}
	case WelcomeTypeEmoji:
		if requiresContent && (o.LeaveEmojiMD5 == nil || strings.TrimSpace(*o.LeaveEmojiMD5) == "" ||
			o.LeaveEmojiLen == nil || *o.LeaveEmojiLen < 1 || *o.LeaveEmojiLen > math.MaxInt32) {
			return errors.New("请填写有效的退群表情包 MD5 和长度")
		}
	case WelcomeTypeImage:
		if requiresContent && (o.LeaveImageURL == nil || *o.LeaveImageURL == "") {
			return errors.New("请填写退群图片地址")
		}
	case WelcomeTypeURL:
		if requiresContent && (o.LeaveURL == nil || *o.LeaveURL == "") {
			return errors.New("请填写退群卡片链接")
		}
	default:
		return errors.New("退群提醒格式无效")
	}
	if o.LeaveEmojiMD5 != nil && utf8.RuneCountInString(*o.LeaveEmojiMD5) > 64 {
		return errors.New("表情包 MD5 最多 64 个字符")
	}
	return nil
}
