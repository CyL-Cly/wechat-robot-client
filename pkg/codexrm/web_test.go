package codexrm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWebQueryMapsArgsAndRejectsHostChange(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query().Get("q")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"data":{"value":"pong"}}`))
	}))
	defer server.Close()
	text, err := RunWeb(context.Background(), WebQuery{URL: server.URL + "/health", Method: "GET", Params: []WebParam{{Name: "q", In: "query"}}, ResponseField: "data.value"}, []string{"pong"}, server.Client())
	if err != nil || text != "pong" || got != "pong" {
		t.Fatalf("text=%s got=%s err=%v", text, got, err)
	}
	if _, err = RunWeb(context.Background(), WebQuery{URL: "file:///etc/passwd", Method: "GET"}, nil, server.Client()); err == nil {
		t.Fatal("file url accepted")
	}
}
