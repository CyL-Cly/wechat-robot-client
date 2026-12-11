package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"wechat-robot-client/model"
	"wechat-robot-client/pkg/robot"
	"wechat-robot-client/vars"
)

type AIMomentService struct {
	ctx    context.Context
	author string
}

type MomentMood struct {
	Like    string `json:"like"`
	Comment string `json:"comment"`
}

func (s *AIMomentService) run(instructions, content string, images []string) (string, error) {
	if !replyAllowed(s.author) {
		return "", errors.New("此朋友圈发布者未授权 Codex")
	}
	return CodexRM().runTask(s.ctx, map[string]any{"kind": "moments", "wxId": s.author}, instructions, content, images)
}

func (s *AIMomentService) describe(media []robot.Media, video bool) (string, error) {
	if vars.RobotRuntime == nil {
		return "", errors.New("微信尚未登录")
	}
	images := make([]string, 0, 4)
	budget := 3 << 20
	for _, item := range media {
		if len(images) == 4 {
			break
		}
		if item.URL.Value == "" {
			continue
		}
		encoded, err := vars.RobotRuntime.FriendCircleDownFriendCircleMedia(item.URL.Value, "")
		if err != nil {
			continue
		}
		limit := budget
		if video {
			limit = 32 << 20
		}
		if len(encoded) > base64.StdEncoding.EncodedLen(limit) {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			continue
		}
		if video {
			raw, err = momentVideoFrame(s.ctx, raw)
			if err != nil {
				continue
			}
		}
		mime := http.DetectContentType(raw)
		switch mime {
		case "image/jpeg", "image/png", "image/gif", "image/webp":
			if len(raw) <= budget {
				images = append(images, "data:"+mime+";base64,"+base64.StdEncoding.EncodeToString(raw))
				budget -= len(raw)
			}
		}
	}
	if len(images) == 0 {
		return "", errors.New("无法读取朋友圈媒体")
	}
	return s.run("客观描述微信朋友圈图片或视频画面的主要内容。不要推测画面外的信息。", "请输出一段简洁的中文描述。", images)
}

func momentVideoFrame(ctx context.Context, raw []byte) ([]byte, error) {
	file, err := os.CreateTemp("", "wx-moment-*.mp4")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(raw)
	closeErr := file.Close()
	if err := errors.Join(err, closeErr); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-protocol_whitelist", "file,pipe", "-f", "mov", "-i", file.Name(),
		"-an", "-vf", "scale=640:-2", "-frames:v", "1", "-f", "image2pipe", "-c:v", "mjpeg", "pipe:1").Output()
}

func (s *AIMomentService) GetMomentMood(content string) *MomentMood {
	const instructions = "判断朋友圈是否适合点赞和评论。开心的动态可以点赞和评论，悲伤或生病的动态适合评论，丧讯不点赞也不评论。仅返回 JSON 对象，like 和 comment 均为 yes 或 no。"
	text, err := s.run(instructions, content, nil)
	var result MomentMood
	if err != nil || json.Unmarshal([]byte(cleanJSONContent(text)), &result) != nil ||
		(result.Like != "yes" && result.Like != "no") || (result.Comment != "yes" && result.Comment != "no") {
		return nil
	}
	return &result
}

func (s *AIMomentService) Comment(content string, settings model.MomentSettings) (string, error) {
	instructions := strings.TrimSpace(settings.CommentPrompt)
	if instructions == "" {
		instructions = "用中文为这条朋友圈写一句自然且友善的短评论。只输出评论正文。"
	}
	if max := settings.MaxCompletionTokens; max != nil && *max > 0 {
		instructions += fmt.Sprintf("\n评论不能超过 %d 个字。", *max)
	}
	return s.run(instructions, content, nil)
}
