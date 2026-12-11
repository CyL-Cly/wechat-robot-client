package service

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCodexChatRecordPrompt(t *testing.T) {
	raw := `<msg><appmsg><type>19</type><recorditem><![CDATA[<recordinfo><datalist>
<dataitem datatype="1"><sourcename>Alice</sourcename><datadesc>Ship WX-482 on Friday.</datadesc></dataitem>
<dataitem datatype="2"><datadesc>image-metadata-not-in-prompt</datadesc></dataitem>
<dataitem datatype="17"><recordxml><recordinfo><datalist>
<dataitem datatype="1"><sourcename>Bob</sourcename><datadesc>Update the checklist.</datadesc></dataitem>
</datalist></recordinfo></recordxml></dataitem>
</datalist></recordinfo>]]></recorditem></appmsg></msg>`
	prompt, err := codexChatRecordPrompt("What are the tasks?", raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"What are the tasks?", "Alice", "WX-482", "Bob", "Update the checklist."} {
		if !strings.Contains(prompt, want) {
			t.Errorf("missing %q in prompt", want)
		}
	}
	if strings.Contains(prompt, "image-metadata-not-in-prompt") {
		t.Fatal("embedded media metadata entered the prompt")
	}
}

func TestCodexChatRecordBoundsAndInvalidInput(t *testing.T) {
	long := `<msg><appmsg><recorditem><![CDATA[<recordinfo><datalist><dataitem datatype="1"><datadesc>` +
		strings.Repeat("测", 8000) + `</datadesc></dataitem></datalist></recordinfo>]]></recorditem></appmsg></msg>`
	prompt, err := codexChatRecordPrompt("", long)
	if err != nil || len(prompt) > 5000 || !utf8.ValidString(prompt) || !strings.Contains(prompt, "截取") {
		t.Fatalf("expected bounded UTF-8 input with truncation notice; got %d bytes and %v", len(prompt), err)
	}
	for _, raw := range []string{"<broken", `<msg><appmsg><recorditem>(null)</recorditem></appmsg></msg>`, strings.Repeat("a", 1<<20+1)} {
		if _, err := codexChatRecordPrompt("", raw); err == nil {
			t.Fatal("invalid or over-limit record did not produce a user-facing error")
		}
	}
}
