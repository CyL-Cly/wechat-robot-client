package robot

import (
	"errors"
	"strings"
	"testing"
)

func TestClientResponseCheckError(t *testing.T) {
	transportErr := errors.New("transport failed")
	tests := []struct {
		name       string
		response   ClientResponse[struct{}]
		err        error
		wantNil    bool
		wantInText []string
	}{
		{name: "success", response: ClientResponse[struct{}]{Success: true, Code: 200}, wantNil: true},
		{name: "compatible code zero", response: ClientResponse[struct{}]{Success: false, Code: 0}, wantNil: true},
		{name: "logged out", response: ClientResponse[struct{}]{Code: -7}, wantInText: []string{"已退出登录"}},
		{name: "known error", response: ClientResponse[struct{}]{Code: -1, Message: "bad request"}, wantInText: []string{"-1", "bad request"}},
		{name: "unknown positive error", response: ClientResponse[struct{}]{Code: 42, Message: "new failure"}, wantInText: []string{"42", "new failure"}},
		{name: "unknown negative error without message", response: ClientResponse[struct{}]{Code: -99}, wantInText: []string{"-99", "协议请求失败"}},
		{name: "transport error", response: ClientResponse[struct{}]{Success: true}, err: transportErr, wantInText: []string{"transport failed"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.response.CheckError(tt.err)
			if tt.wantNil {
				if err != nil {
					t.Fatalf("CheckError() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatal("CheckError() = nil, want error")
			}
			for _, text := range tt.wantInText {
				if !strings.Contains(err.Error(), text) {
					t.Fatalf("error %q does not contain %q", err, text)
				}
			}
		})
	}
}

func TestDetectImageTypeTruncatedRIFF(t *testing.T) {
	r := &Robot{}
	for length := 0; length <= 11; length++ {
		data := make([]byte, length)
		copy(data, []byte("RIFF"))
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Fatalf("length %d panicked: %v", length, recovered)
				}
			}()
			contentType, extension := r.DetectImageType(data)
			if contentType != "application/octet-stream" || extension != "" {
				t.Fatalf("length %d = %q, %q", length, contentType, extension)
			}
		}()
	}
	webp := []byte("RIFF\x04\x00\x00\x00WEBP")
	contentType, extension := r.DetectImageType(webp)
	if contentType != "image/webp" || extension != ".webp" {
		t.Fatalf("valid WebP = %q, %q", contentType, extension)
	}
}

func TestVoiceConversionSampleRate(t *testing.T) {
	r := &Robot{}
	tests := []struct {
		name       string
		ext        string
		duration   float64
		sampleRate int
		converts   bool
		wantRate   int
	}{
		{name: "short AMR NB", ext: ".amr", duration: 30, sampleRate: 8000, converts: false},
		{name: "long AMR NB", ext: ".amr", duration: 60, sampleRate: 8000, converts: true, wantRate: 8000},
		{name: "long AMR WB", ext: ".amr", duration: 61, sampleRate: 16000, converts: true, wantRate: 16000},
		{name: "short MP3", ext: ".mp3", duration: 10, sampleRate: 44100, converts: true, wantRate: 24000},
		{name: "long WAV", ext: ".wav", duration: 60, sampleRate: 48000, converts: true, wantRate: 24000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := voiceConversionRequired(tt.ext, tt.duration); got != tt.converts {
				t.Fatalf("voiceConversionRequired() = %v, want %v", got, tt.converts)
			}
			if !tt.converts {
				return
			}
			rate, err := r.voiceTargetSampleRate(tt.sampleRate)
			if err != nil || rate != tt.wantRate || rate == 0 {
				t.Fatalf("voiceTargetSampleRate() = %d, %v; want %d", rate, err, tt.wantRate)
			}
		})
	}
	if _, err := r.voiceTargetSampleRate(0); err == nil {
		t.Fatal("zero source sample rate was accepted")
	}
}
