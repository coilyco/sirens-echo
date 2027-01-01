package community

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"github.com/bwmarrin/discordgo"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var trackerRef = regexp.MustCompile(`\b[A-Z][A-Z0-9]{1,6}-\d+\b`)

// linearGateway creates a record through the fleet's Linear gateway, which
// holds the credential. Only CreateIssue is ever called.
type linearGateway struct {
	endpoint, team, label string
	client                *http.Client
}

func (g linearGateway) File(ctx context.Context, title, body string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, filingTimeout)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "sirens-echo", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: g.endpoint, HTTPClient: originClient(g.client), DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		return "", fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = session.Close() }()
	arguments := map[string]any{
		"team": map[string]any{"key": g.team}, "title": title, "description": body,
	}
	if g.label != "" {
		arguments["labels"] = []any{map[string]any{"name": g.label}}
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "CreateIssue", Arguments: arguments})
	if err != nil {
		return "", fmt.Errorf("call: %w", err)
	}
	text, err := toolResultText(result)
	if err != nil || result.IsError {
		return "", errors.New("the gateway refused the record")
	}
	ref := trackerRef.FindString(text)
	if ref == "" {
		return "", errors.New("the gateway answered without a record reference")
	}
	return ref, nil
}

// discordForum opens a post in one forum channel as the bot.
type discordForum struct {
	session *discordgo.Session
	forumID string
	tagID   string
}

func (f discordForum) Post(ctx context.Context, title, body string) (string, error) {
	if f.session == nil {
		return "", errors.New("discord is off")
	}
	start := &discordgo.ThreadStart{Name: title}
	if f.tagID != "" {
		start.AppliedTags = []string{f.tagID}
	}
	thread, err := f.session.ForumThreadStartComplex(f.forumID, start,
		&discordgo.MessageSend{
			Content:         body,
			AllowedMentions: &discordgo.MessageAllowedMentions{},
		},
		discordgo.WithContext(ctx))
	if err != nil {
		return "", err
	}
	return "https://discord.com/channels/" + thread.GuildID + "/" + thread.ID, nil
}

// originClient names this service to the gateway, which stamps it onto the
// record's description because the key behind it shows one actor.
func originClient(base *http.Client) *http.Client {
	inner := http.DefaultTransport
	if base != nil && base.Transport != nil {
		inner = base.Transport
	}
	return &http.Client{Transport: originTransport{inner}}
}

type originTransport struct{ inner http.RoundTripper }

func (t originTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	request = request.Clone(request.Context())
	request.Header.Set("x-agent-origin", "sirens-echo")
	return t.inner.RoundTrip(request)
}
