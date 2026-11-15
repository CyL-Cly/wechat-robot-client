package codexbridge

import "testing"

func TestIsCodexProvider(t *testing.T) {
	if IsCodexProvider("", "gpt-4o-mini", "https://api.openai.com/v1") {
		t.Fatal("default must stay openai compatible")
	}
	if !IsCodexProvider("codex_cli", "gpt-4o-mini", "") {
		t.Fatal("explicit provider")
	}
	if IsCodexProvider("openai_compatible", "codex", "") {
		t.Fatal("explicit openai wins")
	}
	if !IsCodexProvider("", "codex", "") {
		t.Fatal("legacy model sentinel")
	}
	if IsCodexProvider("", "", "") {
		t.Fatal("empty stays openai")
	}
}

func TestSessionKey(t *testing.T) {
	if SessionKey(27, "wxid_a", "wxid_a", false) != "codex:27:friend:wxid_a" {
		t.Fatal(SessionKey(27, "wxid_a", "wxid_a", false))
	}
	if SessionKey(27, "123@chatroom", "wxid_b", true) != "codex:27:room:123@chatroom:sender:wxid_b" {
		t.Fatal(SessionKey(27, "123@chatroom", "wxid_b", true))
	}
}
