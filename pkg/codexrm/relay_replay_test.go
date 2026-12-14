package codexrm

import "testing"

func TestTurnNoteReplayFiltersPreviousTurn(t *testing.T) {
	var parts []string
	notes := [][]byte{
		[]byte(`{"method":"item/agentMessage/completed","params":{"threadId":"thread","turnId":"old-turn","item":{"type":"agentMessage","text":"old text"}}}`),
		[]byte(`{"method":"item/agentMessage/completed","params":{"threadId":"thread","turnId":"new-turn","item":{"type":"agentMessage","text":"new text"}}}`),
	}
	for _, note := range notes {
		if _, done, err := turnNote(note, "thread", "new-turn", &parts); done || err != nil {
			t.Fatalf("progress note finished turn: done=%v err=%v", done, err)
		}
	}
	completed := []byte(`{"method":"turn/completed","params":{"threadId":"thread","turn":{"id":"new-turn","status":"completed","items":[]}}}`)
	text, done, err := turnNote(completed, "thread", "new-turn", &parts)
	if !done || err != nil || text != "new text" {
		t.Fatalf("text=%q done=%v err=%v", text, done, err)
	}
}
