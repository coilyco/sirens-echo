package community

import (
	"os"
	"strings"
)

// ChatEnv reads CHAT_<suffix>, else the pre-LiteLLM AGENT_PROXY_<suffix>
// that stays until deploy switches (COI-5922).
func ChatEnv(suffix string) string {
	if value := strings.TrimSpace(os.Getenv("CHAT_" + suffix)); value != "" {
		return value
	}
	return strings.TrimSpace(os.Getenv("AGENT_PROXY_" + suffix))
}
