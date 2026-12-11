package codexrm

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTurnFailurePublicReply(t *testing.T) {
	fixture := `{"id":"t1","status":"failed","error":{"message":"unexpected status 404 Not Found: Model \"grok-latest\" is not supported by any configured account in this group, url: https://internal.test/v1/responses?api_key=should-hide request id: private-id","additionalDetails":"never forward this"}}`
	var parts []string
	_, done, err := turnNote([]byte(`{"method":"turn/completed","params":{"threadId":"mine","turn":`+fixture+`}}`), "mine", "t1", &parts)
	want := `Codex 任务执行失败：unexpected status 404 Not Found: Model "grok-latest" is not supported by any configured account in this group`
	if !done || err == nil || err.Error() != want {
		t.Fatalf("done=%v err=%v", done, err)
	}
	snapshot := []byte(`{"thread":{"turns":[` + fixture + `,{"id":"t2","status":"completed"}]}}`)
	var failed *TurnFailedError
	if err := SnapshotTurnFailure(snapshot, "t1"); !errors.As(err, &failed) || err.Error() != want {
		t.Fatalf("recovered err=%v", err)
	}
	for _, id := range []string{"", "t2", "missing"} {
		if err := SnapshotTurnFailure(snapshot, id); err != nil {
			t.Fatalf("unexpected failure for %q: %v", id, err)
		}
	}
	_, done, err = turnNote([]byte(`{"method":"turn/completed","params":{"threadId":"mine","turn":{"id":"t1","status":"failed","error":null}}}`), "mine", "t1", &parts)
	if !done || err == nil || err.Error() != "Codex 任务执行失败" {
		t.Fatalf("missing error fallback done=%v err=%v", done, err)
	}
}

func TestPublicCodexErrorRedactsAndBoundsMessage(t *testing.T) {
	raw := "Unauthorized\n\u202e Authorization: Bearer test-hidden\n" +
		`{"api_key":"another-hidden value"} ws://internal.test/path sk-test-hidden` + strings.Repeat("错", 500)
	got := publicCodexError(raw)
	for _, secret := range []string{"test-hidden", "another-hidden", "internal.test", "\n", "\u202e"} {
		if strings.Contains(got, secret) {
			t.Fatalf("forwarded %q in %q", secret, got)
		}
	}
	if !utf8.ValidString(got) || utf8.RuneCountInString(got) != 361 || !strings.HasPrefix(got, "Unauthorized") || !strings.HasSuffix(got, "…") {
		t.Fatalf("unexpected sanitized message %q", got)
	}
}
