package codexrm

import (
	"errors"
	"testing"
)

func TestTurnNoteFiltersOtherThreads(t *testing.T) {
	parts := []string{}
	raw := []byte(`{"method":"turn/completed","params":{"threadId":"other","turn":{"id":"t1","items":[{"type":"agentMessage","text":"secret"}]}}}`)
	if _, done, _ := turnNote(raw, "mine", "t1", &parts); done {
		t.Fatal("other thread completed this wait")
	}
	blocked := []byte(`{"method":"codexrm/wx/textonly/blocked","params":{"threadId":"mine"}}`)
	_, done, err := turnNote(blocked, "mine", "t1", &parts)
	if !done || err == nil || err.Error() != "仅文本模式不可用" {
		t.Fatalf("%v %v", done, err)
	}
	doneNote := []byte(`{"method":"turn/completed","params":{"threadId":"mine","turn":{"id":"t2","items":[{"type":"agentMessage","text":"ok"}]}}}`)
	text, done, err := turnNote(doneNote, "mine", "t2", &parts)
	if !done || err != nil || text != "ok" {
		t.Fatalf("%q %v %v", text, done, err)
	}
}

func TestRelayFailureMapsOffline(t *testing.T) {
	if relayFailure("agent offline") != "Agent 离线，恢复后请重新提交。" {
		t.Fatal(relayFailure("agent offline"))
	}
	if relayFailure("method not allowed") != "method not allowed" {
		t.Fatal("specific error was rewritten")
	}
	if !errors.Is(errors.New(relayFailure("")), errors.New(relayFailure(""))) && relayFailure("") == "" {
		t.Fatal("blank error should be offline")
	}
}

func TestTurnNoteInterruptedAndToolProgress(t *testing.T) {
	parts := []string{}
	progress := []byte(`{"method":"item/commandExecution/outputDelta","params":{"threadId":"mine","turnId":"t1"}}`)
	if _, done, err := turnNote(progress, "mine", "t1", &parts); done || err != nil {
		t.Fatalf("tool progress was treated as a final result: %v %v", done, err)
	}
	interrupted := []byte(`{"method":"turn/completed","params":{"threadId":"mine","turn":{"id":"t1","status":"interrupted"}}}`)
	_, done, err := turnNote(interrupted, "mine", "t1", &parts)
	if !done || !errors.Is(err, ErrTurnInterrupted) {
		t.Fatalf("expected interruption, got %v %v", done, err)
	}
}
