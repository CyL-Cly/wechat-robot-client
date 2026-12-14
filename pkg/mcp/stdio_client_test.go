package mcp

import (
	"runtime"
	"strings"
	"testing"

	"wechat-robot-client/model"
)

func TestBuildStdioEnvironment(t *testing.T) {
	t.Setenv("MCP_TEST_INHERITED", "from-parent")
	t.Setenv("MCP_TEST_OVERRIDE", "from-parent")
	config := &model.MCPServer{}
	if err := config.SetEnv(map[string]string{
		"MCP_TEST_OVERRIDE": "from-custom",
		"MCP_TEST_CUSTOM":   "custom-value",
	}); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if err := config.SetEnv(map[string]string{
			"mcp_test_override": "from-custom",
			"MCP_TEST_CUSTOM":   "custom-value",
		}); err != nil {
			t.Fatal(err)
		}
	}

	env, err := buildStdioEnvironment(config)
	if err != nil {
		t.Fatal(err)
	}
	values := make(map[string]string, len(env))
	counts := make(map[string]int, len(env))
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		canonical := key
		if runtime.GOOS == "windows" {
			canonical = strings.ToUpper(key)
		}
		values[canonical] = value
		counts[canonical]++
	}
	canonical := func(key string) string {
		if runtime.GOOS == "windows" {
			return strings.ToUpper(key)
		}
		return key
	}
	for key, want := range map[string]string{
		"MCP_TEST_INHERITED": "from-parent",
		"MCP_TEST_OVERRIDE":  "from-custom",
		"MCP_TEST_CUSTOM":    "custom-value",
	} {
		canonicalKey := canonical(key)
		if got := values[canonicalKey]; got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
		if counts[canonicalKey] != 1 {
			t.Errorf("%s occurs %d times, want once", key, counts[canonicalKey])
		}
	}
}
