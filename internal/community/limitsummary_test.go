package community

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// summaryServer records each request body, so a test can read what the
// summary turn was sent.
type summaryServer struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []chatRequest
}

func newSummaryServer(t *testing.T, second func(http.ResponseWriter, *http.Request, chatRequest)) *summaryServer {
	t.Helper()
	s := &summaryServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		s.mu.Lock()
		s.bodies = append(s.bodies, body)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if len(body.Tools) > 0 && second == nil {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"tool_calls":[{"id":"c1","type":"function",` +
				`"function":{"name":"probe__look","arguments":"{}"}}]}}]}`))
			return
		}
		second(w, r, body)
	}))
	return s
}

func (s *summaryServer) last() chatRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bodies[len(s.bodies)-1]
}

func asksForSummary(body chatRequest) bool {
	notice, _ := body.Messages[len(body.Messages)-1].Content.(string)
	return strings.Contains(notice, "cannot continue")
}

func answer(text string) func(http.ResponseWriter, *http.Request, chatRequest) {
	return func(w http.ResponseWriter, _ *http.Request, _ chatRequest) {
		payload, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
			"message": map[string]any{"content": text},
		}}})
		_, _ = w.Write(payload)
	}
}

// stateFor runs Complete into the given limit and returns the state it holds.
func stateFor(t *testing.T, client ProxyClient, ctx context.Context, want error) *LimitState {
	t.Helper()
	_, err := client.Complete(ctx, TurnPrompt{System: "s", Message: "u"}, "request")
	if !errors.Is(err, want) {
		t.Fatalf("Complete error = %v, want %v", err, want)
	}
	var state *LimitState
	if !errors.As(err, &state) {
		t.Fatalf("a limit error carries no state to summarize: %v", err)
	}
	return state
}

func assertBoundedSummary(t *testing.T, server *summaryServer, state *LimitState, wantLimit string) {
	t.Helper()
	text, err := withdrawnClient(server.URL).SummarizeLimit(context.Background(), state, "request")
	if err != nil {
		t.Fatalf("SummarizeLimit: %v", err)
	}
	if text != "Found two clues, one thread is open." {
		t.Errorf("summary = %q", text)
	}
	sent := server.last()
	if len(sent.Tools) != 0 {
		t.Errorf("the summary turn offered %d tools, want none", len(sent.Tools))
	}
	if sent.MaxTokens != limitSummaryTokens {
		t.Errorf("max_tokens = %d, want the fixed %d", sent.MaxTokens, limitSummaryTokens)
	}
	notice, _ := sent.Messages[len(sent.Messages)-1].Content.(string)
	if !strings.Contains(notice, wantLimit) {
		t.Errorf("last message %q does not name the %s", notice, wantLimit)
	}
	var gathered bool
	for _, message := range sent.Messages {
		if message.Role == "tool" || len(message.ToolCalls) > 0 {
			t.Errorf("the summary turn carries tool-call history: %+v", message)
		}
		if text, _ := message.Content.(string); message.Role == "user" && strings.Contains(text, "a real observation") {
			gathered = true
		}
	}
	if !gathered {
		t.Error("the summary turn was not sent the tool results gathered before the limit")
	}
}

func TestToolLimitEarnsABoundedSummaryOfTheWorkSoFar(t *testing.T) {
	t.Parallel()
	server := newSummaryServer(t, func(w http.ResponseWriter, r *http.Request, body chatRequest) {
		if asksForSummary(body) {
			answer("Found two clues, one thread is open.")(w, r, body)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"tool_calls":[{"id":"c1","type":"function",` +
			`"function":{"name":"probe__look","arguments":"{}"}}]}}]}`))
	})
	defer server.Close()
	// Tools are withdrawn after the allowance and the model keeps asking, so the
	// turn ends in ErrToolRoundsExhausted with the withdrawn asks spent.
	ctx := withTurnBudget(context.Background(), 3)
	state := stateFor(t, withdrawnClient(server.URL), ctx, ErrToolRoundsExhausted)
	assertBoundedSummary(t, server, state, "used up its lookups")
}

func TestTimeoutEarnsABoundedSummaryOfTheWorkSoFar(t *testing.T) {
	t.Parallel()
	var phase sync.Map
	server := newSummaryServer(t, func(w http.ResponseWriter, r *http.Request, body chatRequest) {
		if asksForSummary(body) {
			answer("Found two clues, one thread is open.")(w, r, body)
			return
		}
		if _, hung := phase.LoadOrStore("hung", true); !hung {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"tool_calls":[{"id":"c1","type":"function",` +
				`"function":{"name":"probe__look","arguments":"{}"}}]}}]}`))
			return
		}
		<-r.Context().Done()
	})
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	state := stateFor(t, withdrawnClient(server.URL), ctx, context.DeadlineExceeded)
	assertBoundedSummary(t, server, state, "time limit")
}

func TestASummaryTheResponseCheckRefusesIsNotUsed(t *testing.T) {
	t.Parallel()
	server := newSummaryServer(t, answer("Found two clues, one thread is open."))
	defer server.Close()
	client := withdrawnClient(server.URL)
	client.ValidateReply = func(string, TurnPrompt, []ExecutedTool) error { return errors.New("ungrounded") }
	state := &LimitState{Err: context.DeadlineExceeded}
	if text, err := client.SummarizeLimit(context.Background(), state, "request"); err == nil {
		t.Fatalf("a refused summary was returned: %q", text)
	}
}

func TestAnEmptySummaryIsAFailure(t *testing.T) {
	t.Parallel()
	server := newSummaryServer(t, answer("  "))
	defer server.Close()
	state := &LimitState{Err: context.DeadlineExceeded}
	if _, err := withdrawnClient(server.URL).SummarizeLimit(context.Background(), state, "request"); err == nil {
		t.Fatal("an empty summary counted as one")
	}
}

func TestSettledMessagesDropsAToolCallWhoseResultsNeverArrived(t *testing.T) {
	t.Parallel()
	call := []chatToolCall{{ID: "c1"}}
	done := []chatMessage{
		{Role: "user", Content: "u"},
		{Role: "assistant", ToolCalls: call},
		{Role: "tool", ToolCallID: "c1", Content: "r"},
	}
	if got := settledMessages(done); len(got) != 3 {
		t.Errorf("a answered call was cut: %d messages", len(got))
	}
	hung := append(append([]chatMessage{}, done...), chatMessage{Role: "assistant", ToolCalls: call})
	if got := settledMessages(hung); len(got) != 3 {
		t.Errorf("an unanswered call stayed: %d messages, want 3", len(got))
	}
}

func TestOnlyATimeoutOrToolLimitIsALimitCause(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		cause error
		want  bool
	}{
		"timeout":      {context.DeadlineExceeded, true},
		"tool rounds":  {ErrToolRoundsExhausted, true},
		"room spent":   {ErrBudgetExhausted, true},
		"silent model": {errors.Join(ErrModelSilent, context.DeadlineExceeded), false},
		"restart":      {errors.Join(errShuttingDown, context.DeadlineExceeded), false},
		"tool failure": {ToolFailure{Server: "s", Tool: "t", Err: errors.New("hang")}, false},
		// failureCause reads a deadline before a tool failure, so this is a timeout.
		"tool hit deadline": {ToolFailure{Server: "s", Tool: "t", Err: context.DeadlineExceeded}, true},
		"backend 502":       {errors.New("HTTP 502"), false},
	}
	for name, tc := range cases {
		if got := isLimitCause(tc.cause); got != tc.want {
			t.Errorf("%s: isLimitCause = %v, want %v", name, got, tc.want)
		}
	}
}

type summarizingClient struct {
	failingCompletionClient
	reply    string
	err      error
	deadline time.Time
	canceled bool
}

func (s *summarizingClient) SummarizeLimit(ctx context.Context, _ *LimitState, _ string) (string, error) {
	s.deadline, _ = ctx.Deadline()
	s.canceled = ctx.Err() != nil
	return s.reply, s.err
}

func limitedAgent(client CompletionClient) *Agent {
	agent := failingAgent(nil)
	agent.completions = client
	return agent
}

func TestAFailedTurnSaysTheSummaryInPlaceOfTheFixedNotice(t *testing.T) {
	t.Parallel()
	for name, cause := range map[string]error{
		"timeout": context.DeadlineExceeded,
		"tools":   ErrToolRoundsExhausted,
	} {
		client := &summarizingClient{reply: "Checked two things, one is open."}
		agent := limitedAgent(client)
		// An expired turn has no budget left, and the summary must not inherit that.
		expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		turn := &deadlineAwareTurn{httpTurn: httpTurn{requestID: "limit-turn"}}

		err := agent.failTurn(expired, turn, stageModel, &LimitState{Err: cause})
		cancel()

		if turn.reply != client.reply {
			t.Errorf("%s: reply = %q, want the summary", name, turn.reply)
		}
		if !errors.Is(err, cause) {
			t.Errorf("%s: the cause was lost: %v", name, err)
		}
		if client.canceled || time.Until(client.deadline) > limitSummaryTimeout {
			t.Errorf("%s: the summary turn ran unbounded or already cancelled", name)
		}
	}
}

func TestAFailedSummaryTurnKeepsTheFixedNotice(t *testing.T) {
	t.Parallel()
	client := &summarizingClient{err: errors.New("backend went away")}
	agent := limitedAgent(client)
	turn := &httpTurn{requestID: "limit-turn"}

	_ = agent.failTurn(context.Background(), turn, stageModel, &LimitState{Err: context.DeadlineExceeded})

	if turn.reply != noticeTimedOut {
		t.Errorf("reply = %q, want the fixed notice %q", turn.reply, noticeTimedOut)
	}
}

func TestACauseWithNoHeldStateKeepsTheFixedNotice(t *testing.T) {
	t.Parallel()
	client := &summarizingClient{reply: "should not be used"}
	agent := limitedAgent(client)
	turn := &httpTurn{requestID: "limit-turn"}

	_ = agent.failTurn(context.Background(), turn, stageModel, context.DeadlineExceeded)

	if turn.reply != noticeTimedOut {
		t.Errorf("reply = %q, want the fixed notice", turn.reply)
	}
}

func TestTheRoomSpentSummaryNamesWhatHappened(t *testing.T) {
	t.Parallel()
	if notice := limitSummaryNotice(ErrBudgetExhausted); !strings.Contains(notice, "ran out of room") {
		t.Errorf("notice = %q", notice)
	}
}
