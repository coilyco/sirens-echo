package community

import (
	"fmt"
	"regexp"
)

// agentOriginPattern mirrors Agent Proxy's, which records anything else as "invalid".
var agentOriginPattern = regexp.MustCompile(`^[A-Za-z0-9._:/@-]{1,128}$`)

// resolveAgentOrigin names this lane to Agent Proxy: AGENT_ORIGIN, else
// sirens-echo/<audit role>.
func resolveAgentOrigin(configured, auditRole string) (string, error) {
	origin := valueOrDefault(configured, "sirens-echo/"+auditRole)
	if !agentOriginPattern.MatchString(origin) {
		return "", fmt.Errorf("AGENT_ORIGIN must match %s, got %q", agentOriginPattern, origin)
	}
	return origin, nil
}
