package community

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// bigResultSession is two eco tools and a counter. find_trade returns more than
// the bound, which is the shape of COI-6242's traces.
type bigResultSession struct {
	mu       sync.Mutex
	ran      []string
	readOnly bool
}

func (s *bigResultSession) Open(context.Context) (ToolSession, error) { return s, nil }
func (s *bigResultSession) Grounding() []GroundingDocument            { return nil }
func (s *bigResultSession) Guidance() []ServerGuidance                { return nil }
func (s *bigResultSession) Unavailable() []string                     { return nil }
func (s *bigResultSession) Close() error                              { return nil }

func (s *bigResultSession) Tools() []ToolDefinition {
	schema := map[string]any{"type": "object", "properties": map[string]any{}}
	return []ToolDefinition{
		{Name: "find_trade", Original: "find_trade", Server: "eco", InputSchema: schema, ReadOnly: true},
		{Name: "get_stores", Original: "get_stores", Server: "eco", InputSchema: schema, ReadOnly: s.readOnly},
	}
}

func (s *bigResultSession) Call(_ context.Context, name string, _ map[string]any) (ToolResult, error) {
	s.mu.Lock()
	s.ran = append(s.ran, name)
	s.mu.Unlock()
	if name == "find_trade" {
		return ToolResult{Text: "FIRSTROW " + strings.Repeat("row\n", 28000)}, nil
	}
	return ToolResult{Text: "stores"}, nil
}

func (s *bigResultSession) count(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	total := 0
	for _, ran := range s.ran {
		if ran == name {
			total++
		}
	}
	return total
}

// repeatTurn drives one turn where the model calls the tools in order, then
// answers. It returns the tool messages the model was shown and the scratch root.
func repeatTurn(t *testing.T, session *bigResultSession, order []string) ([]string, string) {
	t.Helper()
	var (
		mu    sync.Mutex
		round int
		shown []string
	)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body chatRequest
		_ = json.NewDecoder(request.Body).Decode(&body)
		writer.Header().Set("Content-Type", "application/json")
		mu.Lock()
		current := round
		round++
		mu.Unlock()
		if current < len(order) {
			_, _ = fmt.Fprintf(writer, `{"choices":[{"message":{"tool_calls":[{"id":"c%d","type":"function",`+
				`"function":{"name":%q,"arguments":"{\"store\":\"Netty\"}"}}]}}]}`, current, order[current])
			return
		}
		mu.Lock()
		for _, message := range body.Messages {
			if message.Role == "tool" {
				text, _ := message.Content.(string)
				shown = append(shown, text)
			}
		}
		mu.Unlock()
		_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"Answered."}}]}`))
	}))
	t.Cleanup(server.Close)

	root := t.TempDir()
	client := ProxyClient{
		BaseURL:    server.URL,
		Model:      "selected-model",
		AuditRole:  "community",
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
		Tools: &CompositeProvider{Providers: []ToolProvider{
			session, &ScratchProvider{Root: root},
		}},
	}
	if _, err := client.Complete(
		scratchContext("member-1"), TurnPrompt{System: "s", Message: "u"}, "request",
	); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	return shown, root
}

func spillFiles(t *testing.T, root string) []string {
	t.Helper()
	var found []string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.Contains(path, "tool-output") {
			found = append(found, path)
		}
		return nil
	})
	return found
}

// COI-6242, a418e305: find_trade, get_stores, find_trade again. The repeat now
// gets the pointer and does not run a second time.
func TestANonAdjacentRepeatOfASpilledCallPointsAtTheSpill(t *testing.T) {
	t.Parallel()
	session := &bigResultSession{readOnly: true}

	shown, root := repeatTurn(t, session, []string{"find_trade", "get_stores", "find_trade"})

	if got := session.count("find_trade"); got != 1 {
		t.Fatalf("find_trade ran %d times, want 1: the repeat must not run", got)
	}
	if got := len(spillFiles(t, root)); got != 1 {
		t.Fatalf("spill files = %d, want the one the first call wrote", got)
	}
	if len(shown) != 3 {
		t.Fatalf("tool messages shown = %d, want 3", len(shown))
	}
	repeat := shown[2]
	if !strings.Contains(repeat, "tool-output/find_trade-1.txt") || !strings.Contains(repeat, "scratch_read") {
		t.Errorf("repeat answer = %q, want the spill path and scratch_read", repeat)
	}
	if strings.Contains(repeat, "FIRSTROW") {
		t.Errorf("repeat answer carries the truncated text again: %q", repeat)
	}
	if !strings.Contains(shown[0], "this result is cut") || !strings.Contains(shown[0], "same cut") {
		t.Errorf("first result lacks the spill notice: %q", shown[0][len(shown[0])-300:])
	}
}

// A call between that may have changed state makes the saved result stale.
func TestACallThatMayHaveChangedStateRunsTheRepeat(t *testing.T) {
	t.Parallel()
	session := &bigResultSession{readOnly: false}

	_, root := repeatTurn(t, session, []string{"find_trade", "get_stores", "find_trade"})

	if got := session.count("find_trade"); got != 2 {
		t.Fatalf("find_trade ran %d times, want 2 after a call that may have acted", got)
	}
	if got := len(spillFiles(t, root)); got != 2 {
		t.Errorf("spill files = %d, want each run saved under its own number", got)
	}
}
