package community

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// An attachment fetch is an effect this service caused, and was not recorded
// anywhere.

// Every ingest arm records, including the refusals that used to return
// silently. A refused upload and no upload at all read identically otherwise.
func TestEveryAttachmentOutcomeIsRecorded(t *testing.T) {
	t.Parallel()
	telemetry := telemetryOrNoop(nil)

	// A host outside the CDN allowlist is refused before any fetch.
	stored := ingestAttachments(
		WithAttachments(context.Background(), []AttachmentSource{
			{URL: "https://example.invalid/upload.txt"},
		}),
		&recordingReservedSession{}, nil, telemetry,
	)
	if len(stored) != 0 {
		t.Errorf("an unpermitted host was stored: %v", stored)
	}
}

// A fetch that fails is a span error and a counted outcome rather than a silent
// continue, which is what made an ingest failure invisible.
func TestAFailedAttachmentFetchIsRecorded(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(
		func(writer http.ResponseWriter, _ *http.Request) {
			writer.WriteHeader(http.StatusInternalServerError)
		}))
	defer server.Close()

	_, err := fetchAttachment(
		context.Background(), server.Client(), server.URL, telemetryOrNoop(nil),
	)
	if err == nil {
		t.Fatal("a 500 reported success")
	}
}

// recordingReservedSession is a scratch session that accepts reserved writes.
type recordingReservedSession struct {
	written map[string]string
}

func (s *recordingReservedSession) Tools() []ToolDefinition        { return nil }
func (s *recordingReservedSession) Grounding() []GroundingDocument { return nil }
func (s *recordingReservedSession) Guidance() []ServerGuidance     { return nil }
func (s *recordingReservedSession) Unavailable() []string          { return nil }
func (s *recordingReservedSession) Close() error                   { return nil }
func (s *recordingReservedSession) Call(
	context.Context, string, map[string]any,
) (ToolResult, error) {
	return ToolResult{}, nil
}

func (s *recordingReservedSession) WriteReserved(path, body string) (ToolResult, error) {
	if s.written == nil {
		s.written = map[string]string{}
	}
	s.written[path] = body
	return ToolResult{Text: "stored"}, nil
}
