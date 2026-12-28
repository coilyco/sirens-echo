package community

import (
	"os"
	"strings"
)

// ChatEnv reads CHAT_<suffix>, the chat route's URL, key and model.
func ChatEnv(suffix string) string {
	return strings.TrimSpace(os.Getenv("CHAT_" + suffix))
}
