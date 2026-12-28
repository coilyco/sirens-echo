package community

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/coilyco/sirens-echo/internal/community/systemone"
)

func TestLoadConfigNamesTheLaneToTheBackend(t *testing.T) {
	path := filepath.Join("..", "..", "agents", "echo", "definition.yaml")
	t.Setenv("SIRENS_ECHO_DEFINITION", path)
	useFixtureBundles(t, "ops")
	t.Setenv("DISCORD_TOKEN", "discord-token")
	t.Setenv("DISCORD_CHANNEL_ID", "1024000000000000001")
	t.Setenv("CHAT_MODEL", "sirens-echo/default")
	t.Setenv("CHAT_URL", "http://model-backend:8080")

	for configured, want := range map[string]string{
		"":                 "sirens-echo/community",
		"sirens-echo/echo": "sirens-echo/echo",
	} {
		t.Setenv("AGENT_ORIGIN", configured)
		cfg, err := LoadConfig()
		if err != nil {
			t.Fatalf("LoadConfig(%q): %v", configured, err)
		}
		if cfg.AgentOrigin != want {
			t.Fatalf("AGENT_ORIGIN=%q gave %q, want %q", configured, cfg.AgentOrigin, want)
		}
	}

	t.Setenv("AGENT_ORIGIN", "has a space")
	if _, err := LoadConfig(); err == nil {
		t.Fatal("LoadConfig accepted an origin model backend would record as invalid")
	}
}

func TestProxyClientSendsAgentOrigin(t *testing.T) {
	t.Parallel()
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		got = request.Header.Get(systemone.OriginHeader)
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	client := ProxyClient{BaseURL: server.URL, Model: "m", Origin: "sirens-echo/community", HTTPClient: server.Client()}
	if _, err := client.Complete(context.Background(), TurnPrompt{System: "system", Message: "user"}, "request"); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got != "sirens-echo/community" {
		t.Fatalf("x-agent-origin = %q", got)
	}
}
