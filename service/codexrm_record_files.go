package service

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"wechat-robot-client/model"
	"wechat-robot-client/pkg/robot"
	"wechat-robot-client/vars"
)

const codexRecordMediaLimit = 4 << 20

type codexRecordFile struct {
	Source    string             `json:"source"`
	Entries   []codexRecordEntry `json:"entries"`
	Truncated bool               `json:"truncated"`
}

type codexRecordEntry struct {
	Index    string `json:"index"`
	Nickname string `json:"nickname"`
	Time     string `json:"time"`
	Text     string `json:"text"`
	Kind     int    `json:"kind"`
	Name     string `json:"name,omitempty"`
	Status   string `json:"status,omitempty"`
	Media    []byte `json:"media,omitempty"`
}

func buildCodexRecord(ctx context.Context, raw, target string, download func(context.Context, robot.DataItem, string, int) ([]byte, string)) (*codexRecordFile, error) {
	if len(raw) > 1<<20 {
		return nil, errors.New("聊天记录太长，请分批转发。")
	}
	raw = strings.TrimSpace(raw)
	var forwarded robot.ChatHistoryMessage
	if xml.Unmarshal([]byte(raw), &forwarded) != nil {
		return nil, errors.New("无法读取这份聊天记录，请重新合并转发。")
	}
	info, err := forwarded.AppMsg.RecordItem.ParseRecordInfo()
	if err != nil || info == nil || len(info.DataList.Items) == 0 {
		return nil, errors.New("这份聊天记录没有可读取的条目。")
	}
	source := sha256.Sum256([]byte(raw))
	result := &codexRecordFile{Source: hex.EncodeToString(source[:])}
	remaining, textBytes, downloads := codexRecordMediaLimit, 0, 0
	var walk func([]robot.DataItem, string, int)
	walk = func(items []robot.DataItem, parent string, depth int) {
		if depth > 8 {
			result.Truncated = true
			return
		}
		for i, item := range items {
			if len(result.Entries) >= 200 || textBytes > 32<<10 {
				result.Truncated = true
				return
			}
			index := fmt.Sprintf("%s%d", parent, i+1)
			entry := codexRecordEntry{Index: index, Nickname: recordPrefix(item.SourceName, 200), Time: recordPrefix(item.SourceTime, 100), Text: recordPrefix(item.DataDesc, 4096), Kind: item.DataType}
			if len(item.DataDesc) > 4096 {
				result.Truncated = true
			}
			if entry.Time == "" && item.SrcMsgCreateTime > 0 {
				entry.Time = fmt.Sprint(item.SrcMsgCreateTime)
			}
			if item.DataType != 1 && item.DataType != 17 {
				entry.Name = recordPrefix(item.DataTitle, 200)
			}
			if item.DataType == 2 || item.DataType == 3 || item.DataType == 4 || item.DataType == 8 || item.DataType == 6 || item.CDNDataURL != "" || item.CDNThumbURL != "" {
				if item.DataType == 3 && !strings.HasSuffix(strings.ToLower(entry.Name), ".silk") {
					entry.Name = strings.TrimSuffix(entry.Name, ".wav")
					if entry.Name == "" {
						entry.Name = "voice"
					}
					entry.Name += ".silk"
				}
				if entry.Name == "" && item.DataFmt != "" {
					entry.Name = "attachment." + recordPrefix(item.DataFmt, 12)
				}
				entry.Status = "unavailable"
				if remaining <= 0 || downloads >= 12 || item.DataSize > remaining {
					entry.Status = "limit"
				} else if ctx.Err() == nil && download != nil {
					downloads++
					entry.Media, entry.Status = download(ctx, item, target, remaining)
					remaining -= len(entry.Media)
				}
			}
			textBytes += len(entry.Text) + len(entry.Name) + len(entry.Nickname) + len(entry.Time)
			result.Entries = append(result.Entries, entry)
			if item.RecordXML != nil {
				walk(item.RecordXML.RecordInfo.DataList.Items, index+".", depth+1)
			}
		}
	}
	walk(info.DataList.Items, "", 0)
	return result, nil
}

func recordPrefix(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return validUTF8Prefix(s, n)
}

func downloadCodexRecordMedia(ctx context.Context, item robot.DataItem, target string, budget int) ([]byte, string) {
	runtime := vars.RobotRuntime
	if runtime == nil || runtime.Client == nil {
		return nil, "unavailable"
	}
	if item.DataType == 2 {
		for _, candidate := range []struct {
			key, ref, status string
			size             int
		}{{item.CDNDataKey, item.CDNDataURL, "saved", item.DataSize}, {item.CDNThumbKey, item.CDNThumbURL, "thumbnail", item.ThumbSize}} {
			if candidate.key == "" || candidate.ref == "" || candidate.size > budget || ctx.Err() != nil {
				continue
			}
			raw, err := runtime.Client.CdnDownloadImg(runtime.WxID, candidate.key, candidate.ref)
			if err != nil || len(raw) > base64.StdEncoding.EncodedLen(budget) {
				continue
			}
			data, err := base64.StdEncoding.DecodeString(raw)
			if err == nil && len(data) <= budget && strings.HasPrefix(http.DetectContentType(data), "image/") {
				expected := item.FullMD5
				if candidate.status == "thumbnail" {
					expected = item.ThumbFullMD5
				}
				if matchesRecordMD5(data, expected) {
					return data, candidate.status
				}
			}
		}
	}
	if item.FromNewMsgID <= 0 || item.DataSize <= 0 || item.DataSize > budget {
		return nil, "unavailable"
	}
	// Origins for legacy voice/video/file downloads must be in the same conversation.
	// A forwarded XML field alone cannot authorize access to another chat's stored message.
	source, err := NewMessageService(ctx).msgRepo.GetByMsgID(item.FromNewMsgID)
	if err != nil || source == nil || (source.FromWxID != target && source.ToWxID != target) {
		return nil, "unavailable"
	}
	var data []byte
	var stream io.ReadCloser
	switch {
	case item.DataType == 3 && source.Type == model.MsgTypeVoice:
		data, err = runtime.DownloadVoiceOriginal(ctx, *source, int64(budget))
	case (item.DataType == 4 || item.DataType == 6) && source.Type == model.MsgTypeVideo:
		stream, _, err = runtime.DownloadVideo(ctx, *source)
	case item.DataType == 8 && source.Type == model.MsgTypeApp && source.AppMsgType == model.AppMsgTypeAttach:
		stream, _, err = runtime.DownloadFile(ctx, *source)
	}
	if err != nil {
		return nil, "download_failed"
	}
	if stream != nil {
		defer stream.Close()
		data, err = io.ReadAll(io.LimitReader(stream, int64(budget)+1))
	}
	if err != nil || len(data) == 0 || len(data) > budget {
		return nil, "download_failed"
	}
	if len(data) != item.DataSize || !matchesRecordMD5(data, item.FullMD5) {
		return nil, "download_failed"
	}
	return data, "saved"
}

func matchesRecordMD5(data []byte, expected string) bool {
	if expected == "" {
		return true
	}
	raw, err := hex.DecodeString(expected)
	digest := md5.Sum(data)
	return err == nil && bytes.Equal(raw, digest[:])
}
