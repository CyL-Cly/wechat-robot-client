package service

import (
	"context"
	"testing"

	"wechat-robot-client/pkg/robot"
)

func TestCodexRecordFilesPreservesNestedOrderAndPartialMedia(t *testing.T) {
	const payload = `<msg><appmsg><recorditem><![CDATA[<recordinfo><datalist count="3"><dataitem datatype="1"><sourcename>甲</sourcename><sourcetime>20:00</sourcetime><datadesc>先做甲</datadesc></dataitem><dataitem datatype="17"><recordxml><recordinfo><datalist count="2"><dataitem datatype="2"><datatitle>原始图片</datatitle><cdndataurl>opaque</cdndataurl></dataitem><dataitem datatype="3"><datatitle>过期语音</datatitle></dataitem></datalist></recordinfo></recordxml></dataitem><dataitem datatype="1"><sourcename>乙</sourcename><datadesc>然后做乙</datadesc></dataitem></datalist></recordinfo>]]></recorditem></appmsg></msg>`
	row, err := buildCodexRecord(context.Background(), payload, "test@chatroom", func(_ context.Context, item robot.DataItem, target string, budget int) ([]byte, string) {
		if target != "test@chatroom" || budget <= 0 {
			t.Fatal("wrong download scope")
		}
		if item.DataType == 2 {
			return []byte("original"), "saved"
		}
		return nil, "unavailable"
	})
	if err != nil || len(row.Entries) != 5 {
		t.Fatalf("%+v %v", row, err)
	}
	if row.Entries[0].Nickname != "甲" || row.Entries[0].Time != "20:00" || row.Entries[2].Index != "2.1" || string(row.Entries[2].Media) != "original" || row.Entries[3].Status != "unavailable" || row.Entries[4].Text != "然后做乙" {
		t.Fatalf("unexpected transcript: %+v", row.Entries)
	}
	if _, err := buildCodexRecord(context.Background(), `<msg><appmsg><recorditem>(null)</recorditem></appmsg></msg>`, "", nil); err == nil {
		t.Fatal("invalid record accepted")
	}
}

func TestCodexGroupSessionScope(t *testing.T) {
	shared := wxSessionKey("123@chatroom|alice|a|shared")
	if shared != wxSessionKey("123@chatroom|bob|a|shared") || shared == wxSessionKey("456@chatroom|alice|a|shared") || shared == wxSessionKey("123@chatroom|alice|b|shared") {
		t.Fatal("group scope ignores room or policy revision")
	}
	if wxSessionKey("123@chatroom|alice|a|member") == wxSessionKey("123@chatroom|bob|a|member") {
		t.Fatal("per-member scope is shared")
	}
}
