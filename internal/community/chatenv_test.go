package community

import (
	"path/filepath"
	"testing"
)

func TestChatEnvPrefersNewNameAndFallsBack(t *testing.T) {
	t.Setenv("CHAT_MODEL", "")
	t.Setenv("AGENT_PROXY_MODEL", " old ")
	if got := ChatEnv("MODEL"); got != "old" {
		t.Fatalf("fallback = %q", got)
	}
	t.Setenv("CHAT_MODEL", " new ")
	if got := ChatEnv("MODEL"); got != "new" {
		t.Fatalf("preferred = %q", got)
	}
	t.Setenv("CHAT_MODEL", "")
	t.Setenv("AGENT_PROXY_MODEL", "")
	if got := ChatEnv("MODEL"); got != "" {
		t.Fatalf("unset = %q", got)
	}
}

func TestLoadConfigReadsChatNames(t *testing.T) {
	t.Setenv("SIRENS_ECHO_DEFINITION", filepath.Join("testdata", "social-profile.definition.yaml"))
	useFixtureBundles(t, "creator")
	t.Setenv("SIRENS_ECHO_INSTANCE", "sirens-deep")
	t.Setenv("DISCORD_TOKEN", "discord-token")
	t.Setenv("DISCORD_CHANNEL_ID", "1024000000000000001")
	t.Setenv("SIRENS_ECHO_FORGEJO_MCP_URL", "http://forgejo-mcp:8080/mcp")
	t.Setenv("AGENT_PROXY_MODEL", "old/route")
	t.Setenv("CHAT_MODEL", "new/route")
	t.Setenv("CHAT_URL", "http://litellm.example:4000")
	t.Setenv("CHAT_API_KEY", "k")
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.ChatModel != "new/route" || cfg.ChatURL != "http://litellm.example:4000" || cfg.ChatAPIKey != "k" {
		t.Fatalf("chat = %q %q %q", cfg.ChatModel, cfg.ChatURL, cfg.ChatAPIKey)
	}
}
