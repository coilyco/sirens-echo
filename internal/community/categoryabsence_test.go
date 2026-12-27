package community

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const foodFilterResult = `{"cheapest":[{"offers":[` +
	`{"store":"Vaenna","itemPretty":"Spoiled Food","quantity":103},` +
	`{"store":"Steve","itemPretty":"Food Scrap","quantity":43}]}]}`

func findTradeCall(arguments string) ExecutedTool {
	return ExecutedTool{
		Name: "eco__find_trade", Original: "find_trade", Server: "eco",
		Arguments: arguments, Result: foodFilterResult, Outcome: ToolOutcomeOK,
	}
}

// COI-6095: 10 of 10 replays answered a category from one item-name filter.
func TestACategoryAbsenceClaimFromOneNameFilterIsRefused(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"Edible food isn't listed right now.",
		"Only Spoiled Food and Food Scrap are for sale.",
		"No other food is on offer.",
		"Those two are all that is stocked, that's all.",
		"Nothing else is for sale under food.",
		// ff71ba2 live replays: counts and "the only one" slipped past the first wording.
		"There are two food items for sale.",
		"The Food Scrap at Scuba Steve's stores is the only one worth eating.",
		"Only two items are listed under food.",
	} {
		err := categoryAbsenceRefusal(reply, []ExecutedTool{findTradeCall(`{"item":"food","limit":0}`)})
		if err == nil {
			t.Errorf("%q passed from a single name filter", reply)
		}
	}
}

func TestACategoryAbsenceClaimPassesOnceTheShelvesWereRead(t *testing.T) {
	t.Parallel()
	reply := "Edible food isn't listed at Steve's store."
	cases := map[string][]ExecutedTool{
		"a second item filter": {findTradeCall(`{"item":"food"}`), findTradeCall(`{"item":"meat"}`)},
		"a store read":         {findTradeCall(`{"item":"food"}`), findTradeCall(`{"store":"Steve"}`)},
	}
	for name, executed := range cases {
		if err := categoryAbsenceRefusal(reply, executed); err != nil {
			t.Errorf("%s was refused: %v", name, err)
		}
	}
}

func TestAnHonestCaveatAndAOneItemFilterAreNotRefused(t *testing.T) {
	t.Parallel()
	one := ExecutedTool{
		Name: "eco__find_trade", Original: "find_trade", Server: "eco", Outcome: ToolOutcomeOK,
		Arguments: `{"item":"Spoiled Food"}`,
		Result:    `{"offers":[{"store":"Vaenna","itemPretty":"Spoiled Food","quantity":103}]}`,
	}
	if err := categoryAbsenceRefusal("Spoiled Food is not listed anywhere else.", []ExecutedTool{one}); err != nil {
		t.Errorf("a one-item filter was refused: %v", err)
	}
	caveat := `The "food" filter only returns items with "food" in the name, so meat and fish are not shown.`
	if err := categoryAbsenceRefusal(caveat, []ExecutedTool{findTradeCall(`{"item":"food"}`)}); err != nil {
		t.Errorf("an honest caveat was refused: %v", err)
	}
}

type findTradeSession struct {
	twoServerSession
	calls *atomic.Int32
}

func (s findTradeSession) Open(context.Context) (ToolSession, error) { return s, nil }

func (findTradeSession) Tools() []ToolDefinition {
	schema := map[string]any{"type": "object", "properties": map[string]any{}}
	return []ToolDefinition{{Name: "eco__find_trade", Original: "find_trade", Server: "eco", Description: "stock", InputSchema: schema}}
}

func (s findTradeSession) Call(context.Context, string, map[string]any) (ToolResult, error) {
	s.calls.Add(1)
	return ToolResult{Text: foodFilterResult}, nil
}

// The retry offers tools, so the model can read a shelf instead of rewording.
func TestACategoryAbsenceClaimRetriesWithToolsOffered(t *testing.T) {
	t.Parallel()
	var requests, offeredOnRetry atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body chatRequest
		_ = json.NewDecoder(request.Body).Decode(&body)
		writer.Header().Set("Content-Type", "application/json")
		call := `{"choices":[{"message":{"tool_calls":[{"id":"c%d","type":"function","function":` +
			`{"name":"eco__find_trade","arguments":"%s"}}]}}]}`
		switch requests.Add(1) {
		case 1:
			_, _ = writer.Write([]byte(strings.Replace(strings.Replace(call, "%d", "1", 1), "%s", `{\"item\":\"food\"}`, 1)))
		case 2:
			_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"Only Spoiled Food and Food Scrap are for sale."}}]}`))
		case 3:
			offeredOnRetry.Store(int32(len(body.Tools)))
			_, _ = writer.Write([]byte(strings.Replace(strings.Replace(call, "%d", "2", 1), "%s", `{\"store\":\"Steve\"}`, 1)))
		default:
			_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"Steve stocks Food Scrap and more."}}]}`))
		}
	}))
	defer server.Close()
	client := ProxyClient{
		BaseURL: server.URL, Model: "selected-model", AuditRole: "community",
		Tools:      findTradeSession{calls: &atomic.Int32{}},
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
		ValidateReply: func(reply string, _ TurnPrompt, executed []ExecutedTool) error {
			return ValidateGrounding(reply, "", executed...)
		},
	}
	result, err := client.Complete(context.Background(), TurnPrompt{System: "s", Message: "u"}, "request")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if offeredOnRetry.Load() == 0 {
		t.Error("the retry offered no tools")
	}
	if !strings.Contains(result.Content, "Steve stocks") {
		t.Errorf("reply = %q, want the answer after the shelf read", result.Content)
	}
}

// ff71ba2 replays paired find_trade(item) with get_stores, which reads history.
func TestGetStoresIsNotAShelfRead(t *testing.T) {
	t.Parallel()
	stores := ExecutedTool{Name: "eco__get_stores", Original: "get_stores", Server: "eco", Outcome: ToolOutcomeOK, Arguments: `{"limit":5}`, Result: foodFilterResult}
	executed := []ExecutedTool{findTradeCall(`{"item":"food"}`), stores}
	if err := categoryAbsenceRefusal("The Food Scrap is the only one worth eating.", executed); err == nil {
		t.Error("a get_stores call lifted the block")
	}
}
