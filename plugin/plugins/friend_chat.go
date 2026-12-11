package plugins

import (
	"wechat-robot-client/interface/plugin"
	"wechat-robot-client/service"
)

type FriendAIChatPlugin struct{}

func NewFriendAIChatPlugin() plugin.MessageHandler {
	return &FriendAIChatPlugin{}
}

func (p *FriendAIChatPlugin) GetName() string {
	return "FriendAIChat"
}

func (p *FriendAIChatPlugin) GetLabels() []string {
	return []string{"text", "image", "chat"}
}

func (p *FriendAIChatPlugin) Match(ctx *plugin.MessageContext) bool {
	return !ctx.Message.IsChatRoom
}

func (p *FriendAIChatPlugin) PreAction(ctx *plugin.MessageContext) bool {
	return true
}

func (p *FriendAIChatPlugin) PostAction(ctx *plugin.MessageContext) {

}

func (p *FriendAIChatPlugin) Run(ctx *plugin.MessageContext) {
	service.HandleCodexRM(ctx)
}
