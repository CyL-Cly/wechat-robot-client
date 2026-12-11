package codexrm

import (
	"slices"
	"strings"
	"testing"
)

func TestCommandDoesNotFallThrough(t *testing.T) {
	in := Input{GlobalEnabled: true, Enrolled: true, Grants: map[string]bool{}, Commands: []Command{{Name: "health", Kind: "web", Enabled: true, MaxArgs: 0}}}
	denied := Decide(Input{GlobalEnabled: true, Enrolled: true, Text: "/health", Commands: in.Commands})
	if !denied.Consume || denied.Op != "reply" || denied.Reply != "无权调用该命令" {
		t.Fatalf("%#v", denied)
	}
	disabled := Decide(Input{GlobalEnabled: true, Enrolled: true, Text: "/health", Grants: map[string]bool{"health": true}, Commands: []Command{{Name: "health", Kind: "web", Enabled: false}}})
	if disabled.Op != "reply" || disabled.Reply != "命令已停用" {
		t.Fatalf("%#v", disabled)
	}
	bad := Decide(Input{GlobalEnabled: true, Enrolled: true, Text: "/health extra", Grants: map[string]bool{"health": true}, Commands: in.Commands})
	if bad.Reply != "参数错误" {
		t.Fatalf("%#v", bad)
	}
	web := Decide(Input{GlobalEnabled: true, Enrolled: true, Text: "/health", Grants: map[string]bool{"health": true}, Commands: in.Commands})
	if web.Op != "web" {
		t.Fatalf("%#v", web)
	}
	local := Decide(Input{GlobalEnabled: true, Enrolled: true, Text: "/codexrm-echo pong", Grants: map[string]bool{"codexrm-echo": true}, Commands: []Command{{Name: "codexrm-echo", Kind: "local", Enabled: true, MaxArgs: 4}}})
	if local.Op != "local" || len(local.Args) != 1 || local.Args[0] != "pong" {
		t.Fatalf("%#v", local)
	}
	plain := Decide(Input{GlobalEnabled: true, Enrolled: true, Text: "hello"})
	if plain.Op != "codex" || plain.Mode != "text" {
		t.Fatalf("%#v", plain)
	}
	if got := Decide(Input{GlobalEnabled: true, Text: "hello"}); got.Consume {
		t.Fatal("unenrolled chat was consumed")
	}
	if got := Decide(Input{GlobalEnabled: true, Enrolled: true, ChatRoom: true, Text: "/health"}); got.Consume {
		t.Fatal("chatroom was consumed")
	}
	unknown := Decide(Input{GlobalEnabled: true, Enrolled: true, Text: "/missing"})
	if unknown.Op != "reply" || unknown.Reply == "" {
		t.Fatalf("%#v", unknown)
	}
	stop := Decide(Input{GlobalEnabled: true, Enrolled: true, Text: "/stop"})
	if stop.Op != "stop" {
		t.Fatal(stop)
	}
}

func TestSegments(t *testing.T) {
	for _, tc := range []struct {
		name  string
		text  string
		limit int
		want  []string
	}{
		{"blank lines", "第一段\n\n第二段\n\n第三段", 1500, []string{"第一段", "第二段", "第三段"}},
		{"single newlines", "标题\n  缩进\n末行", 1500, []string{"标题\n  缩进\n末行"}},
		{"CRLF and whitespace", "\r\n甲\r\n乙\r\n \t\r\n\r\n  丙\r\n ", 1500, []string{"甲\n乙", "  丙"}},
		{"split before limiting", "甲乙\n\n😀丙丁戊己", 2, []string{"甲乙", "😀丙", "丁戊", "己"}},
		{"exact multiples", "abcdef", 2, []string{"ab", "cd", "ef"}},
		{"default limit", strings.Repeat("甲", 1501), 0, []string{strings.Repeat("甲", 1500), "甲"}},
		{"whitespace only", " \r\n\t\n", 1500, []string{"（无文本结果）"}},
		{"empty", "", 1500, []string{"（无文本结果）"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Segments(tc.text, tc.limit); !slices.Equal(got, tc.want) {
				t.Fatalf("Segments() = %q, want %q", got, tc.want)
			}
		})
	}
}
