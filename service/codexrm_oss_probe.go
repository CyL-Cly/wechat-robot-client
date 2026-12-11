package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aliyun/aliyun-oss-go-sdk/oss"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/tencentyun/cos-go-sdk-v5"
	tos "github.com/volcengine/ve-tos-golang-sdk/v2/tos"

	"wechat-robot-client/model"
)

var errIncompleteOSS = errors.New("对象存储配置不完整，请先保存所选服务商的存储桶和凭据")

// ProbeOSS checks access to the selected bucket without creating an object or
// returning the service's raw error, which may include credential metadata.
func (s *OSSSettingService) ProbeOSS() (model.OSSProvider, error) {
	settings, err := s.GetOSSSettingService()
	if err != nil {
		return "", errors.New("无法读取机器人对象存储设置")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 8*time.Second)
	defer cancel()
	err = probeOSS(ctx, settings)
	switch {
	case err == nil:
		return settings.OSSProvider, nil
	case errors.Is(err, errIncompleteOSS):
		return "", errIncompleteOSS
	case ctx.Err() != nil:
		return "", errors.New("对象存储连接超时")
	default:
		return "", errors.New("无法访问对象存储桶，请检查网络、凭据与存储桶读取权限")
	}
}

func probeOSS(ctx context.Context, settings *model.OSSSettings) error {
	switch settings.OSSProvider {
	case model.OSSProviderAliyun:
		var config model.AliyunOSSConfig
		if json.Unmarshal(settings.AliyunOSSSettings, &config) != nil || !ossProbeFields(config.Endpoint, config.AccessKeyID, config.AccessKeySecret, config.BucketName) {
			return errIncompleteOSS
		}
		endpoint, err := ossProbeURL(config.Endpoint)
		if err != nil {
			return err
		}
		client, err := oss.New(endpoint.String(), config.AccessKeyID, config.AccessKeySecret, oss.Timeout(3, 5))
		if err != nil {
			return err
		}
		_, err = client.GetBucketInfo(config.BucketName, oss.WithContext(ctx))
		return err
	case model.OSSProviderTencentCloud:
		var config model.TencentCloudCOSConfig
		if json.Unmarshal(settings.TencentCloudOSSSettings, &config) != nil || !ossProbeFields(config.BucketURL, config.SecretID, config.SecretKey) {
			return errIncompleteOSS
		}
		bucket, err := ossProbeURL(config.BucketURL)
		if err != nil {
			return err
		}
		client := cos.NewClient(&cos.BaseURL{BucketURL: bucket}, &http.Client{
			Timeout:       7 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport:     &cos.AuthorizationTransport{SecretID: config.SecretID, SecretKey: config.SecretKey},
		})
		_, err = client.Bucket.Head(ctx)
		return err
	case model.OSSProviderCloudflare:
		var config model.CloudflareR2Config
		if json.Unmarshal(settings.CloudflareR2Settings, &config) != nil || !ossProbeFields(config.AccountID, config.AccessKeyID, config.SecretAccessKey, config.BucketName) || !validR2Account(config.AccountID) {
			return errIncompleteOSS
		}
		client := s3.New(s3.Options{
			Region: "auto", Credentials: credentials.NewStaticCredentialsProvider(config.AccessKeyID, config.SecretAccessKey, ""),
			BaseEndpoint: aws.String("https://" + config.AccountID + ".r2.cloudflarestorage.com"), UsePathStyle: true, RetryMaxAttempts: 1,
		})
		_, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(config.BucketName)})
		return err
	case model.OSSProviderVolcengine:
		var config model.VolcengineTOSConfig
		if json.Unmarshal(settings.VolcengineTOSSettings, &config) != nil || !ossProbeFields(config.Endpoint, config.Region, config.AccessKey, config.SecretKey, config.BucketName) {
			return errIncompleteOSS
		}
		endpoint, err := ossProbeURL(config.Endpoint)
		if err != nil {
			return err
		}
		client, err := tos.NewClientV2(endpoint.String(), tos.WithRegion(config.Region), tos.WithCredentials(tos.NewStaticCredentials(config.AccessKey, config.SecretKey)), tos.WithConnectionTimeout(3*time.Second), tos.WithRequestTimeout(7*time.Second), tos.WithMaxRetryCount(0))
		if err != nil {
			return err
		}
		_, err = client.HeadBucket(ctx, &tos.HeadBucketInput{Bucket: config.BucketName})
		return err
	default:
		return errIncompleteOSS
	}
}

func ossProbeURL(input string) (*url.URL, error) {
	if !strings.Contains(input, "://") {
		input = "https://" + input
	}
	uri, err := url.Parse(input)
	if err != nil || uri.Scheme != "https" || uri.Hostname() == "" || uri.User != nil || uri.RawQuery != "" || uri.Fragment != "" {
		return nil, errIncompleteOSS
	}
	return uri, nil
}

func ossProbeFields(fields ...string) bool {
	for _, v := range fields {
		if strings.TrimSpace(v) == "" {
			return false
		}
	}
	return true
}

func validR2Account(id string) bool {
	return len(id) == 32 && strings.IndexFunc(strings.ToLower(id), func(r rune) bool { return (r < '0' || r > '9') && (r < 'a' || r > 'f') }) < 0
}
