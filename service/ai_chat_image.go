package service

import (
	"encoding/base64"
	"errors"
	"net/http"

	"wechat-robot-client/model"
	"wechat-robot-client/vars"
)

// AIChatImageDataURL downloads the image attached to a WeChat message without
// publishing a link or relying on object storage.
func AIChatImageDataURL(message model.Message) (string, error) {
	if vars.RobotRuntime == nil || message.Type != model.MsgTypeImage {
		return "", errors.New("无法读取微信图片")
	}
	image, _, _, err := vars.RobotRuntime.DownloadImage(message)
	if err != nil || len(image) == 0 {
		return "", errors.New("下载微信图片失败，请重新发送")
	}
	if len(image) > 5<<20 {
		return "", errors.New("图片超过 5 MiB，请压缩后重新发送")
	}
	mime := http.DetectContentType(image)
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(image), nil
	default:
		return "", errors.New("不支持此图片格式，请发送 JPEG、PNG、GIF 或 WebP 图片")
	}
}
