package service

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"wechat-robot-client/model"
	"wechat-robot-client/pkg/robot"
	"wechat-robot-client/vars"
)

func TestGroupWelcomeCardUsesJoiningMemberAvatarByDefault(t *testing.T) {
	config := &model.ChatRoomSettings{
		WelcomeText: "欢迎说明",
		WelcomeURL:  "https://example.com/welcome",
	}
	members := []*model.ChatRoomMember{{
		Nickname: "小王",
		Avatar:   "https://wx.qlogo.cn/mmhead/new-member/0",
	}}

	card := groupWelcomeCard(config, members)
	if card.Title != "欢迎小王加入群聊" || card.Des != config.WelcomeText || card.Url != config.WelcomeURL {
		t.Fatalf("unexpected welcome card: %+v", card)
	}
	if string(card.ThumbUrl) != members[0].Avatar {
		t.Fatalf("welcome card cover = %q, want joining member avatar %q", card.ThumbUrl, members[0].Avatar)
	}

	emptyCover := ""
	config.WelcomeCardThumbURL = &emptyCover
	card = groupWelcomeCard(config, members)
	if string(card.ThumbUrl) != members[0].Avatar {
		t.Fatalf("empty custom cover should use joining member avatar, got %q", card.ThumbUrl)
	}
}

func TestGroupWelcomeCardPreservesExplicitTitleAndCover(t *testing.T) {
	customTitle := "新成员欢迎卡片"
	customCover := "https://example.com/custom-cover.png"
	config := &model.ChatRoomSettings{GroupNoticeOptions: model.GroupNoticeOptions{
		WelcomeCardTitle:    &customTitle,
		WelcomeCardThumbURL: &customCover,
	}}
	members := []*model.ChatRoomMember{
		{Nickname: "小王", Avatar: "https://wx.qlogo.cn/mmhead/first-member/0"},
		{Nickname: "小周", Avatar: "https://wx.qlogo.cn/mmhead/second-member/0"},
	}

	card := groupWelcomeCard(config, members)
	if card.Title != customTitle || string(card.ThumbUrl) != customCover {
		t.Fatalf("explicit welcome card settings were not preserved: %+v", card)
	}

	config.WelcomeCardTitle = nil
	config.WelcomeCardThumbURL = nil
	card = groupWelcomeCard(config, members)
	if card.Title != "欢迎2位家人加入群聊" || string(card.ThumbUrl) != members[0].Avatar {
		t.Fatalf("unexpected default multi-member card: %+v", card)
	}
}

func TestGroupDepartureCardUsesMemberNamesAndPreservesTextTemplate(t *testing.T) {
	title, desc := "群成员变动", "{placeholder}已退出"
	link, thumb := "https://example.com/leave", "https://example.com/thumb"
	config := &model.ChatRoomSettings{
		LeaveChatRoomAlertText: "文字提醒",
		GroupNoticeOptions: model.GroupNoticeOptions{
			LeaveCardTitle: &title, LeaveCardDescription: &desc, LeaveURL: &link, LeaveCardThumbURL: &thumb,
		},
	}
	card := groupDepartureCard(config, []string{"小王", "小周"})
	if card.Title != title || card.Des != "小王、小周已退出" || card.Url != link || string(card.ThumbUrl) != thumb {
		t.Fatalf("unexpected card: %+v", card)
	}

	config.LeaveCardTitle, config.LeaveCardDescription = nil, nil
	card = groupDepartureCard(config, strings.Split("甲乙丙丁戊己庚辛壬癸子", ""))
	if card.Title != "甲等11位退出了群聊" || card.Des != "" {
		t.Fatalf("unexpected default card: %+v", card)
	}
	if config.LeaveChatRoomAlertText != "文字提醒" {
		t.Fatal("card settings should not replace the text notice")
	}
}

func TestGroupDepartureSendsLinkCardToTheGroup(t *testing.T) {
	var request robot.ShareLinkRequest
	received := make(chan robot.ShareLinkRequest, 1)
	protocol := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api"+robot.MsgShareLink {
			t.Errorf("unexpected protocol call: %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		received <- request
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"Success":false,"Code":-1,"Message":"fixture acknowledgement"}`)
	}))
	defer protocol.Close()

	oldRobot := vars.RobotRuntime
	t.Cleanup(func() { vars.RobotRuntime = oldRobot })
	vars.RobotRuntime = &robot.Robot{
		WxID:   "wxid_bot",
		Client: robot.NewClient(robot.WechatDomain(strings.TrimPrefix(protocol.URL, "http://")), robot.ProxyInfo{}),
	}
	format := model.WelcomeTypeURL
	link, desc := "https://example.com/leave?a=1&b=2", "{placeholder}退出"
	config := &model.ChatRoomSettings{GroupNoticeOptions: model.GroupNoticeOptions{
		LeaveNoticeType: &format, LeaveURL: &link, LeaveCardDescription: &desc,
	}}
	err := (&MessageService{}).sendGroupDeparture("123@chatroom", config, []string{"小王 & 小周"})
	if err == nil || err.Error() != "fixture acknowledgement" {
		t.Fatalf("unexpected protocol response: %v", err)
	}
	sent := <-received
	var card robot.ShareLinkMessage
	if err := xml.Unmarshal([]byte(sent.Xml), &card); err != nil {
		t.Fatal(err)
	}
	if sent.ToWxid != "123@chatroom" || sent.Wxid != "wxid_bot" || sent.Type != 5 ||
		card.Type != 5 || card.Title != "小王 & 小周退出了群聊" || card.Des != "小王 & 小周退出" || card.Url != link {
		t.Fatalf("unexpected card request: %+v, %+v", sent, card)
	}
}
