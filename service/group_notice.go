package service

import (
	"fmt"
	"strings"

	"wechat-robot-client/model"
	"wechat-robot-client/pkg/robot"
)

func noticeValue[T ~string | int64](value *T) T {
	if value != nil {
		return *value
	}
	var zero T
	return zero
}

func groupDepartureMessage(members []string, template string) string {
	name := strings.Join(members, "、")
	if len(members) > 10 {
		name = fmt.Sprintf("%s等%d位", members[0], len(members))
	}
	return strings.Replace(template, "{placeholder}", name, 1)
}

func groupWelcomeCard(config *model.ChatRoomSettings, members []*model.ChatRoomMember) robot.ShareLinkMessage {
	title := "欢迎新成员加入群聊"
	if len(members) > 1 {
		title = fmt.Sprintf("欢迎%d位家人加入群聊", len(members))
	} else if members[0].Nickname != "" {
		title = fmt.Sprintf("欢迎%s加入群聊", members[0].Nickname)
	}
	if customTitle := noticeValue(config.WelcomeCardTitle); customTitle != "" {
		title = customTitle
	}
	thumbURL := noticeValue(config.WelcomeCardThumbURL)
	if thumbURL == "" {
		thumbURL = members[0].Avatar
	}
	return robot.ShareLinkMessage{
		Title:    title,
		Des:      config.WelcomeText,
		Url:      config.WelcomeURL,
		ThumbUrl: robot.CDATAString(thumbURL),
	}
}

func groupDepartureCard(config *model.ChatRoomSettings, members []string) robot.ShareLinkMessage {
	title := noticeValue(config.LeaveCardTitle)
	if title == "" {
		title = "{placeholder}退出了群聊"
	}
	return robot.ShareLinkMessage{
		Title:    groupDepartureMessage(members, title),
		Des:      groupDepartureMessage(members, noticeValue(config.LeaveCardDescription)),
		Url:      noticeValue(config.LeaveURL),
		ThumbUrl: robot.CDATAString(noticeValue(config.LeaveCardThumbURL)),
	}
}

func (s *MessageService) sendGroupDeparture(chatRoomID string, config *model.ChatRoomSettings, members []string) error {
	switch noticeValue(config.LeaveNoticeType) {
	case model.WelcomeTypeEmoji:
		return s.SendEmoji(chatRoomID, noticeValue(config.LeaveEmojiMD5), int32(noticeValue(config.LeaveEmojiLen)))
	case model.WelcomeTypeImage:
		return s.SendImageMessageByRemoteURL(chatRoomID, noticeValue(config.LeaveImageURL))
	case model.WelcomeTypeURL:
		return s.ShareLink(chatRoomID, groupDepartureCard(config, members))
	default:
		if strings.TrimSpace(config.LeaveChatRoomAlertText) == "" {
			return nil
		}
		return s.SendTextMessage(chatRoomID, groupDepartureMessage(members, config.LeaveChatRoomAlertText))
	}
}
