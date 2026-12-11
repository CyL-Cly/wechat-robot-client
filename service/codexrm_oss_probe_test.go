package service

import (
	"context"
	"errors"
	"testing"

	"wechat-robot-client/model"
)

func TestCodexOSSProbeRejectsInvalidConfig(t *testing.T) {
	for _, provider := range []model.OSSProvider{"", model.OSSProviderAliyun, model.OSSProviderTencentCloud, model.OSSProviderCloudflare, model.OSSProviderVolcengine} {
		err := probeOSS(context.Background(), &model.OSSSettings{OSSProvider: provider})
		if !errors.Is(err, errIncompleteOSS) {
			t.Errorf("provider %q: %v", provider, err)
		}
	}
	settings := &model.OSSSettings{OSSProvider: model.OSSProviderTencentCloud}
	settings.TencentCloudOSSSettings = []byte(`{"bucket_url":"http://example.invalid", "secret_id":"fixture", "secret_key":"fixture"}`)
	if err := probeOSS(context.Background(), settings); !errors.Is(err, errIncompleteOSS) {
		t.Fatalf("plain HTTP endpoint accepted: %v", err)
	}
}
