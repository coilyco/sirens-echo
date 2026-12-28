package community

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// rawAnswer serves one fixed completion body, so a case can set the finish
// reason and the reasoning the way the traces showed them (COI-6240).
func rawAnswer(body string) func(http.ResponseWriter, *http.Request, chatRequest) {
	return func(w http.ResponseWriter, _ *http.Request, _ chatRequest) {
		_, _ = w.Write([]byte(body))
	}
}

// The 12-28 shapes: reasoning spent the cap (a418e305), a tool call (e307bf97)
// and text the check refused (79573889). Each names its own reason.
func TestEachFailedSummaryNamesItsOwnReason(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		body   string
		refuse bool
		want   error
		label  string
	}{
		"length": {
			body:  `{"choices":[{"finish_reason":"length","message":{"content":"","reasoning_content":"thinking about the stores"}}]}`,
			want:  ErrLimitSummaryLength,
			label: "reason=limit_summary_length",
		},
		"tool calls": {
			body: `{"choices":[{"finish_reason":"tool_calls","message":{"content":"","tool_calls":[{"id":"c1",` +
				`"type":"function","function":{"name":"probe__look","arguments":"{}"}}]}}]}`,
			want:  ErrLimitSummaryToolCalls,
			label: "reason=limit_summary_tool_calls",
		},
		"refused": {
			body:   `{"choices":[{"finish_reason":"stop","message":{"content":"Found two clues."}}]}`,
			refuse: true,
			want:   ErrLimitSummaryRefused,
			label:  "reason=limit_summary_refused",
		},
		"empty": {
			body:  `{"choices":[{"finish_reason":"stop","message":{"content":"  "}}]}`,
			want:  ErrLimitSummaryEmpty,
			label: "reason=limit_summary_empty",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			server := newSummaryServer(t, rawAnswer(tc.body))
			defer server.Close()
			client := withdrawnClient(server.URL)
			if tc.refuse {
				client.ValidateReply = func(string, TurnPrompt, []ExecutedTool) error { return errors.New("ungrounded") }
			}
			_, err := client.SummarizeLimit(
				t.Context(), &LimitState{Err: ErrToolRoundsExhausted}, "request")
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			if summary := errorSummary(err); !strings.Contains(summary, tc.label) {
				t.Errorf("error_summary = %q, want %q and never unlabelled", summary, tc.label)
			}
		})
	}
}

// A failed summary after the turn read something says what ran, in the notice
// shape so it cannot pass for the model's words, rather than the fixed notice.
func TestAFailedSummaryAfterResultsListsWhatWasGathered(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{
		{Name: "eco__get_stores", Server: "eco", Original: "get_stores", Outcome: ToolOutcomeOK},
		{Name: "eco__find_trade", Server: "eco", Original: "find_trade", Outcome: ToolOutcomeEmpty},
		{Name: "eco__get_market", Server: "eco", Original: "get_market", Outcome: ToolOutcomeFailed},
	}
	for name, failure := range map[string]error{
		"length":     ErrLimitSummaryLength,
		"tool calls": ErrLimitSummaryToolCalls,
		"refused":    ErrLimitSummaryRefused,
	} {
		client := &summarizingClient{err: failure}
		turn := &httpTurn{requestID: "limit-turn"}

		_ = limitedAgent(client).failTurn(
			t.Context(), turn, stageModel, &LimitState{Err: ErrToolRoundsExhausted, Executed: executed})

		if turn.reply == noticeRoundsSpent {
			t.Errorf("%s: the fixed notice replaced the gathered results", name)
		}
		for _, label := range []string{"eco.get_stores", "eco.find_trade", "eco.get_market"} {
			if !strings.Contains(turn.reply, label) {
				t.Errorf("%s: reply %q does not list %s", name, turn.reply, label)
			}
		}
		first, _, _ := strings.Cut(turn.reply, "\n")
		if !noticeShape.MatchString(first) || !strings.Contains(first, "ran out of steps") {
			t.Errorf("%s: first line %q is not a harness notice naming the limit", name, first)
		}
	}
}

// With nothing gathered there is nothing to list, so the fixed notice stays.
func TestAFailedSummaryWithNoResultsKeepsTheFixedNotice(t *testing.T) {
	t.Parallel()
	turn := &httpTurn{requestID: "limit-turn"}

	_ = limitedAgent(&summarizingClient{err: ErrLimitSummaryEmpty}).failTurn(
		t.Context(), turn, stageModel, &LimitState{Err: ErrToolRoundsExhausted})

	if turn.reply != noticeRoundsSpent {
		t.Errorf("reply = %q, want the fixed notice", turn.reply)
	}
}

func TestTheFallbackNamesTheLimitThatEndedTheTurn(t *testing.T) {
	t.Parallel()
	executed := []ExecutedTool{{Name: "t", Outcome: ToolOutcomeOK}}
	for cause, want := range map[error]string{
		ErrToolRoundsExhausted:   "ran out of steps",
		ErrBudgetExhausted:       "ran out of room",
		context.DeadlineExceeded: "ran out of time",
	} {
		first, _, _ := strings.Cut(limitFallback(cause, executed), "\n")
		if !strings.Contains(first, want) {
			t.Errorf("cause %v: first line %q lacks %q", cause, first, want)
		}
	}
}

// The refusal names the check, as the label the other refusal events use, so a
// refused summary is attributable (COI-6248).
func TestARefusedSummaryNamesTheCheckThatRefusedIt(t *testing.T) {
	t.Parallel()
	server := newSummaryServer(t, rawAnswer(
		`{"choices":[{"finish_reason":"stop","message":{"content":"Eco has no built-in wage mechanic."}}]}`))
	defer server.Close()
	client := withdrawnClient(server.URL)
	client.ValidateReply = checkingAgent().repairableReplyChecks

	_, err := client.SummarizeLimit(t.Context(), &LimitState{Err: ErrToolRoundsExhausted}, "request")

	var refusal summaryRefusal
	if !errors.As(err, &refusal) {
		t.Fatalf("error = %v, want a summaryRefusal", err)
	}
	if refusal.check != replyCheckAbsentMechanic {
		t.Errorf("check = %q, want %q", refusal.check, replyCheckAbsentMechanic)
	}
	if !errors.Is(err, ErrLimitSummaryRefused) {
		t.Errorf("error %v lost the limit_summary_refused sentinel", err)
	}
	if !strings.Contains(errorSummary(err), "reason=limit_summary_refused") {
		t.Errorf("error_summary = %q, want the refused label kept", errorSummary(err))
	}
}

// The failed event carries the check, the reason and the scrubbed draft, and
// only a refusal carries them.
func TestTheFailedSummaryEventCarriesWhatRefusedIt(t *testing.T) {
	t.Parallel()
	refusal := newSummaryRefusal(
		"Ask <@123456789> about it.",
		refusedReply{check: replyCheckIdentityClaim, err: errors.New("claims to be a person")})
	for name, tc := range map[string]struct {
		err  error
		want []string
		not  string
	}{
		"refused": {
			err: refusal,
			want: []string{
				`"refused_by":"identity_claim"`, `"refused":"claims to be a person"`,
				`"draft":"Ask <@user> about it."`,
			},
		},
		"length": {err: ErrLimitSummaryLength, not: `"refused_by"`},
	} {
		telemetry, _, logs := jobTelemetry(t)
		agent := limitedAgent(&summarizingClient{err: tc.err})
		agent.telemetry = telemetry

		_ = agent.failTurn(t.Context(), &httpTurn{requestID: "limit-turn"}, stageModel,
			&LimitState{Err: ErrToolRoundsExhausted, Executed: []ExecutedTool{{Name: "t", Outcome: ToolOutcomeOK}}})

		for _, want := range tc.want {
			if !strings.Contains(logs.String(), want) {
				t.Errorf("%s: log lacks %s:\n%s", name, want, logs.String())
			}
		}
		if tc.not != "" && strings.Contains(logs.String(), tc.not) {
			t.Errorf("%s: log carries %s on a failure that is not a refusal", name, tc.not)
		}
	}
}

// The 24badb25 shape: an accurate summary in first person. response_style alone
// refused it, and a quality rule annotates rather than gates (COI-6248).
func TestASummaryRefusedOnlyForVoiceShips(t *testing.T) {
	t.Parallel()
	draft := "I've checked 5 of the 20 stores so far. The cheapest in-stock item at each: " +
		"yourock17's Store, Paper at 0.1 Nettyrium. Asking again will pick up from here."
	body := `{"choices":[{"finish_reason":"stop","message":{"content":"` + draft + `"}}]}`
	checks := checkingAgent().repairableReplyChecks
	executed := []ExecutedTool{{Name: "eco__get_stores", Original: "get_stores", ReadOnly: true, Outcome: ToolOutcomeOK}}
	if err := checks(draft, TurnPrompt{}, executed); err == nil {
		t.Fatal("the draft passed the checks, so this test asserts nothing")
	}
	telemetry, _, logs := jobTelemetry(t)
	server := newSummaryServer(t, rawAnswer(body))
	defer server.Close()
	client := withdrawnClient(server.URL)
	client.ValidateReply = checks
	client.Telemetry = telemetry

	got, err := client.SummarizeLimit(t.Context(), &LimitState{Err: ErrBudgetExhausted, Executed: executed}, "request")

	if err != nil || got != draft {
		t.Fatalf("summary = %q, err = %v, want the draft shipped", got, err)
	}
	if !strings.Contains(logs.String(), `"msg":"response.check.shipped"`) ||
		!strings.Contains(logs.String(), `"check":"response_style"`) {
		t.Errorf("the shipped refusal left no response.check.shipped event:\n%s", logs.String())
	}
}

// A gating check still blocks, so the turn falls back to the receipt.
func TestASummaryRefusedByAGroundingCheckStillFallsBack(t *testing.T) {
	t.Parallel()
	server := newSummaryServer(t, rawAnswer(
		`{"choices":[{"finish_reason":"stop","message":{"content":"Eco has no built-in wage mechanic."}}]}`))
	defer server.Close()
	client := withdrawnClient(server.URL)
	client.ValidateReply = checkingAgent().repairableReplyChecks

	_, err := client.SummarizeLimit(t.Context(), &LimitState{Err: ErrBudgetExhausted}, "request")

	if !errors.Is(err, ErrLimitSummaryRefused) {
		t.Fatalf("error = %v, want the summary refused", err)
	}
	executed := []ExecutedTool{{Name: "eco__get_stores", Server: "eco", Original: "get_stores", Outcome: ToolOutcomeOK}}
	turn := &httpTurn{requestID: "limit-turn"}
	_ = limitedAgent(&summarizingClient{err: err}).failTurn(
		t.Context(), turn, stageModel, &LimitState{Err: ErrBudgetExhausted, Executed: executed})
	first, _, _ := strings.Cut(turn.reply, "\n")
	if !noticeShape.MatchString(first) || !strings.Contains(turn.reply, "eco.get_stores") {
		t.Errorf("reply %q is not the receipt fallback", turn.reply)
	}
}

// The instruction asks for a direct two-sentence message, since the failures
// spend the cap in reasoning and not in the written text (COI-6248).
func TestTheSummaryInstructionAsksForNoPlanningAndTwoSentences(t *testing.T) {
	t.Parallel()
	notice := limitSummaryNotice(ErrToolRoundsExhausted)
	for _, want := range []string{"no planning", "Two sentences at most", "your own voice", "invent nothing"} {
		if !strings.Contains(notice, want) {
			t.Errorf("notice %q lacks %q", notice, want)
		}
	}
}

// The measured event is sizes and a finish reason, never reasoning or text.
func TestTheSummaryCallLogsSizesAndNeverTheText(t *testing.T) {
	t.Parallel()
	telemetry, _, logs := jobTelemetry(t)
	server := newSummaryServer(t, rawAnswer(
		`{"choices":[{"finish_reason":"length","message":{"content":"","reasoning_content":"thinking about the stores"}}]}`))
	defer server.Close()
	client := withdrawnClient(server.URL)
	client.Telemetry = telemetry

	_, _ = client.SummarizeLimit(t.Context(), &LimitState{Err: ErrBudgetExhausted}, "request")

	logged := logs.String()
	for _, want := range []string{
		`"msg":"turn.limit.summary.measured"`, `"finish_reason":"length"`,
		`"reasoning_bytes":25`, `"content_bytes":0`, `"max_tokens":500`,
	} {
		if !strings.Contains(logged, want) {
			t.Errorf("log lacks %s:\n%s", want, logged)
		}
	}
	if strings.Contains(logged, "thinking about the stores") {
		t.Error("the reasoning text reached the log")
	}
}

// The cut for the summary transcript is chosen from these sizes (COI-6248).
func TestTheSummaryCallLogsEachResultSizeAndNeverTheResult(t *testing.T) {
	t.Parallel()
	telemetry, _, logs := jobTelemetry(t)
	server := newSummaryServer(t, rawAnswer(
		`{"choices":[{"finish_reason":"length","message":{"content":"","reasoning_content":"x"}}]}`))
	defer server.Close()
	client := withdrawnClient(server.URL)
	client.Telemetry = telemetry
	state := &LimitState{Err: ErrBudgetExhausted, Executed: []ExecutedTool{
		{Name: "eco__get_stores", Server: "eco", Original: "get_stores", Result: strings.Repeat("a", 13000)},
		{Name: "eco__find_trade", Server: "eco", Original: "find_trade", Result: "secret store row"},
	}}

	_, _ = client.SummarizeLimit(t.Context(), state, "request")

	logged := logs.String()
	for _, want := range []string{`"result_count":2`, "eco.get_stores=13000", "eco.find_trade=16"} {
		if !strings.Contains(logged, want) {
			t.Errorf("log lacks %s:\n%s", want, logged)
		}
	}
	if strings.Contains(logged, "secret store row") {
		t.Error("a result text reached the log")
	}
}
