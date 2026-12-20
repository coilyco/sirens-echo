package community

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// Caller-visible guarantees of the forward surface. See docs/sirens-echo-message-post.md.

const (
	testForwardSourceID = "223456789012345678"
	testForwardForumID  = "323456789012345678"
	testForwardThreadID = "423456789012345678"
	testForwardMessage  = "523456789012345678"
)

type forwardDiscord struct {
	mutex  sync.Mutex
	posts  []string
	body   []byte
	parent string
}

func (f *forwardDiscord) postCount() int {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return len(f.posts)
}

// forwardAgent fakes Discord: a GET on a channel returns a thread under parent,
// and a POST records the forward.
func forwardAgent(t *testing.T, parent string, postStatus int) (*Agent, *forwardDiscord) {
	t.Helper()
	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New: %v", err)
	}
	session.StateEnabled = false
	seen := &forwardDiscord{parent: parent}
	session.Client = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		reply, status := `{"id":"900000000000000002"}`, postStatus
		if request.Method == http.MethodGet {
			channel, _ := json.Marshal(map[string]any{"id": testForwardThreadID, "type": 11, "parent_id": parent})
			reply, status = string(channel), http.StatusOK
		} else {
			body, _ := io.ReadAll(request.Body)
			seen.mutex.Lock()
			seen.posts = append(seen.posts, request.URL.Path)
			seen.body = body
			seen.mutex.Unlock()
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(reply)),
			Header: http.Header{"Content-Type": {"application/json"}}, Request: request}, nil
	})}
	agent := turnAgent(Config{
		RateLimit: defaultRateLimitPolicy,
		MessageChannels: map[string]string{
			"GAMING_SEED":     testForwardSourceID,
			"SEED_BUSINESSES": testForwardForumID,
		},
	})
	agent.session = session
	return agent, seen
}

func postForward(agent *Agent, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, httpForwardPath, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	agent.HTTPHandler().ServeHTTP(recorder, request)
	return recorder
}

func forwardBody(fields map[string]string) string {
	encoded, _ := json.Marshal(fields)
	return string(encoded)
}

func TestForwardPostsAForwardReferenceIntoTheThread(t *testing.T) {
	t.Parallel()
	agent, seen := forwardAgent(t, testForwardForumID, http.StatusOK)
	recorder := postForward(agent, forwardBody(map[string]string{
		"from": "#gaming-seed", "message_id": testForwardMessage,
		"to": "seed-businesses", "thread_id": testForwardThreadID,
	}))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body %q", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), `"message_id":"900000000000000002"`) {
		t.Errorf("response omits the message id: %q", recorder.Body.String())
	}
	if len(seen.posts) != 1 || !strings.HasSuffix(seen.posts[0], "/channels/"+testForwardThreadID+"/messages") {
		t.Fatalf("Discord saw %v, want one post into the thread", seen.posts)
	}
	var sent struct {
		Content   string `json:"content"`
		Reference struct {
			Type      int    `json:"type"`
			MessageID string `json:"message_id"`
			ChannelID string `json:"channel_id"`
		} `json:"message_reference"`
		AllowedMentions struct {
			Parse []string `json:"parse"`
		} `json:"allowed_mentions"`
	}
	if err := json.Unmarshal(seen.body, &sent); err != nil {
		t.Fatalf("decode sent body: %v", err)
	}
	if sent.Reference.Type != 1 || sent.Reference.MessageID != testForwardMessage ||
		sent.Reference.ChannelID != testForwardSourceID {
		t.Errorf("reference = %+v, want a forward of the message from the allowlisted source", sent.Reference)
	}
	if sent.Content != "" || sent.AllowedMentions.Parse == nil || len(sent.AllowedMentions.Parse) != 0 {
		t.Errorf("forward carried content %q or parsed mentions %v", sent.Content, sent.AllowedMentions.Parse)
	}
}

func TestForwardWithoutAThreadPostsToTheChannel(t *testing.T) {
	t.Parallel()
	agent, seen := forwardAgent(t, testForwardForumID, http.StatusOK)
	recorder := postForward(agent, forwardBody(map[string]string{
		"from": "gaming-seed", "message_id": testForwardMessage, "to": "seed-businesses",
	}))
	if recorder.Code != http.StatusOK || len(seen.posts) != 1 ||
		!strings.HasSuffix(seen.posts[0], "/channels/"+testForwardForumID+"/messages") {
		t.Fatalf("status %d, Discord saw %v", recorder.Code, seen.posts)
	}
}

func TestForwardRefusesAThreadUnderAnotherChannel(t *testing.T) {
	t.Parallel()
	agent, seen := forwardAgent(t, "999999999999999999", http.StatusOK)
	recorder := postForward(agent, forwardBody(map[string]string{
		"from": "gaming-seed", "message_id": testForwardMessage,
		"to": "seed-businesses", "thread_id": testForwardThreadID,
	}))
	if recorder.Code != http.StatusForbidden || seen.postCount() != 0 {
		t.Fatalf("status %d with %d posts, want 403 and nothing sent", recorder.Code, seen.postCount())
	}
	if !strings.Contains(recorder.Body.String(), `seed-businesses`) {
		t.Errorf("refusal does not name the channel: %q", recorder.Body.String())
	}
}

func TestForwardRefusesEndsOutsideTheAllowlist(t *testing.T) {
	t.Parallel()
	for _, fields := range []map[string]string{
		{"from": "general", "message_id": testForwardMessage, "to": "seed-businesses"},
		{"from": "gaming-seed", "message_id": testForwardMessage, "to": "general"},
	} {
		agent, seen := forwardAgent(t, testForwardForumID, http.StatusOK)
		recorder := postForward(agent, forwardBody(fields))
		if recorder.Code != http.StatusForbidden || seen.postCount() != 0 {
			t.Errorf("%v: status %d with %d posts, want 403 and nothing sent", fields, recorder.Code, seen.postCount())
		}
	}
}

func TestForwardRejectsEveryCallerError(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"missing message":   forwardBody(map[string]string{"from": "gaming-seed", "to": "seed-businesses"}),
		"missing from":      forwardBody(map[string]string{"message_id": testForwardMessage, "to": "seed-businesses"}),
		"non-id message":    forwardBody(map[string]string{"from": "gaming-seed", "message_id": "abc", "to": "seed-businesses"}),
		"non-id thread":     forwardBody(map[string]string{"from": "gaming-seed", "message_id": testForwardMessage, "to": "seed-businesses", "thread_id": "x"}),
		"unknown field":     `{"from":"gaming-seed","message_id":"` + testForwardMessage + `","to":"seed-businesses","content":"hi"}`,
		"not a JSON object": `[]`,
	} {
		agent, seen := forwardAgent(t, testForwardForumID, http.StatusOK)
		recorder := postForward(agent, body)
		if recorder.Code != http.StatusBadRequest || seen.postCount() != 0 {
			t.Errorf("%s: status %d with %d posts, want 400 and nothing sent", name, recorder.Code, seen.postCount())
		}
	}
}

func TestForwardReportsADiscordFailureAsBadGateway(t *testing.T) {
	t.Parallel()
	agent, _ := forwardAgent(t, testForwardForumID, http.StatusForbidden)
	recorder := postForward(agent, forwardBody(map[string]string{
		"from": "gaming-seed", "message_id": testForwardMessage, "to": "seed-businesses",
	}))
	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", recorder.Code)
	}
}

func TestForwardWithDiscordDisabledIsUnavailable(t *testing.T) {
	t.Parallel()
	agent, _ := forwardAgent(t, testForwardForumID, http.StatusOK)
	agent.session = nil
	recorder := postForward(agent, forwardBody(map[string]string{
		"from": "gaming-seed", "message_id": testForwardMessage, "to": "seed-businesses",
	}))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", recorder.Code)
	}
}

func TestForwardRejectsEveryMethodButPOST(t *testing.T) {
	t.Parallel()
	agent, _ := forwardAgent(t, testForwardForumID, http.StatusOK)
	request := httptest.NewRequest(http.MethodGet, httpForwardPath, nil)
	recorder := httptest.NewRecorder()
	agent.HTTPHandler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusMethodNotAllowed || recorder.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("status %d Allow %q", recorder.Code, recorder.Header().Get("Allow"))
	}
}
