package codexrm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type WebQuery struct {
	URL           string
	Method        string
	Params        []WebParam
	ResponseField string
	HeaderName    string
	HeaderValue   string
	Timeout       time.Duration
	MaxBytes      int
}

type WebParam struct {
	Name string
	In   string
}

func RunWeb(ctx context.Context, query WebQuery, args []string, client *http.Client) (string, error) {
	if len(args) != len(query.Params) {
		return "", errors.New("参数错误")
	}
	target, err := url.Parse(query.URL)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" || target.User != nil {
		return "", errors.New("命令配置无效")
	}
	method := strings.ToUpper(query.Method)
	if method != http.MethodGet && method != http.MethodPost {
		return "", errors.New("命令配置无效")
	}
	values := url.Values{}
	body := map[string]string{}
	for i, param := range query.Params {
		if param.Name == "" || strings.Contains(param.Name, ".") {
			return "", errors.New("命令配置无效")
		}
		if param.In == "json" {
			body[param.Name] = args[i]
			continue
		}
		if param.In != "query" && param.In != "" {
			return "", errors.New("命令配置无效")
		}
		values.Set(param.Name, args[i])
	}
	if len(values) > 0 {
		target.RawQuery = values.Encode()
	}
	var reader io.Reader
	if method == http.MethodPost {
		raw, err := json.Marshal(body)
		if err != nil {
			return "", err
		}
		reader = strings.NewReader(string(raw))
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	timeout := query.Timeout
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 10 * time.Second
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, method, target.String(), reader)
	if err != nil {
		return "", err
	}
	baseHost := target.Host
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Host != baseHost {
			return errors.New("命令执行失败")
		}
		if len(via) >= 2 {
			return errors.New("命令执行失败")
		}
		return nil
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if query.HeaderName != "" {
		req.Header.Set(query.HeaderName, query.HeaderValue)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New("命令执行失败")
	}
	defer resp.Body.Close()
	limit := query.MaxBytes
	if limit <= 0 || limit > 16000 {
		limit = 4000
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return "", errors.New("命令执行失败")
	}
	if len(raw) > limit {
		return "", errors.New("命令输出超限")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", errors.New("命令执行失败")
	}
	return extractField(raw, query.ResponseField)
}

func extractField(raw []byte, field string) (string, error) {
	text := strings.TrimSpace(string(raw))
	if field == "" {
		return text, nil
	}
	var payload any
	if json.Unmarshal(raw, &payload) != nil {
		return "", errors.New("响应缺少字段")
	}
	current := payload
	for _, part := range strings.Split(field, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return "", errors.New("响应缺少字段")
		}
		current, ok = object[part]
		if !ok {
			return "", errors.New("响应缺少字段")
		}
	}
	switch value := current.(type) {
	case string:
		return value, nil
	case bool:
		if value {
			return "ok", nil
		}
		return "false", nil
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return "", errors.New("命令执行失败")
		}
		return string(encoded), nil
	}
}
