package community

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// A turn's rounds after the first read alike on the trace unless each says why
// it ran (COI-1391).

// recordedRounds drives Complete against scripted model replies and returns
// the model.chat kinds and the mcp.tool.call round numbers in the order they ended.
func recordedRounds(t *testing.T, replies []string) (kinds, toolRounds []string) {
	t.Helper()
	var served atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter, _ *http.Request,
	) {
		writer.Header().Set("Content-Type", "application/json")
		index := int(served.Add(1)) - 1
		if index >= len(replies) {
			http.Error(writer, "unexpected model round", http.StatusInternalServerError)
			return
		}
		_, _ = writer.Write([]byte(replies[index]))
	}))
	t.Cleanup(server.Close)

	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	telemetry, err := newTelemetry(
		slog.New(slog.NewJSONHandler(io.Discard, nil)),
		provider,
		metricnoop.NewMeterProvider(),
	)
	if err != nil {
		t.Fatalf("telemetry: %v", err)
	}
	client := ProxyClient{
		BaseURL:    server.URL,
		Model:      "selected-model",
		AuditRole:  "community",
		HTTPClient: &http.Client{Timeout: 2 * time.Second},
		Telemetry:  telemetry,
		Tools: FixtureProvider{Pack: FixturePack{Tools: []FixtureTool{
			{Name: "find_trade", Server: "eco", Result: "913 offers"},
		}}},
	}
	if _, err := client.Complete(
		context.Background(), TurnPrompt{System: "system", Message: "user"}, "request",
	); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	for _, ended := range recorder.Ended() {
		switch ended.Name() {
		case "model.chat":
			kinds = append(kinds, recordedAttribute(ended, "model.round.kind"))
		case "mcp.tool.call":
			toolRounds = append(toolRounds, recordedAttribute(ended, "model.round"))
		}
	}
	return kinds, toolRounds
}

func TestEachRoundSaysWhyItRan(t *testing.T) {
	t.Parallel()
	toolCall := `{"choices":[{"message":{"tool_calls":[{"id":"c1","type":"function",` +
		`"function":{"name":"find_trade","arguments":"{}"}}]}}]}`
	answer := `{"choices":[{"message":{"content":"Answered."}}]}`
	blank := `{"choices":[{"message":{"content":""}}]}`
	for _, testCase := range []struct {
		name      string
		replies   []string
		kinds     []string
		toolRound []string
	}{
		{"an answer", []string{answer}, []string{"initial"}, nil},
		{
			"a tool then an answer",
			[]string{toolCall, answer},
			[]string{"initial", "tool_followup"},
			[]string{"0"},
		},
		{
			"a refused reply then a repair",
			[]string{blank, answer},
			[]string{"initial", "repair"},
			nil,
		},
	} {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			kinds, toolRounds := recordedRounds(t, testCase.replies)
			if !reflect.DeepEqual(kinds, testCase.kinds) {
				t.Errorf("model.round.kind = %v, want %v", kinds, testCase.kinds)
			}
			if !reflect.DeepEqual(toolRounds, testCase.toolRound) {
				t.Errorf("mcp.tool.call model.round = %v, want %v", toolRounds, testCase.toolRound)
			}
		})
	}
}
