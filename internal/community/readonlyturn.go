package community

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// readOnlyToolsKey marks a turn with no Discord message as its source. A probe
// through the MCP or HTTP ingress reached the live server's write tools (COI-5410).
type readOnlyToolsKey struct{}

// probeTransport is the ingress a caller reaches Echo through with no member
// behind it. Slack summons come from members, so they keep every tool.
func probeTransport(transport string) bool {
	return transport == transportHTTP || transport == transportMCP
}

func withReadOnlyTools(ctx context.Context) context.Context {
	return context.WithValue(ctx, readOnlyToolsKey{}, true)
}

func readOnlyToolsOnly(ctx context.Context) bool {
	marked, _ := ctx.Value(readOnlyToolsKey{}).(bool)
	return marked
}

// readOnlyRoster keeps the tools their server annotated readOnlyHint. A tool
// with no annotation is withheld too, since nothing proves it cannot write.
func readOnlyRoster(tools []*mcp.Tool) (kept []*mcp.Tool, withheld int) {
	for _, tool := range tools {
		if tool.Annotations != nil && tool.Annotations.ReadOnlyHint {
			kept = append(kept, tool)
			continue
		}
		withheld++
	}
	return kept, withheld
}
