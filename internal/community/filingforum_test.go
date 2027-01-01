package community

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

type forumRecorder struct{ body string }

func (r *forumRecorder) RoundTrip(request *http.Request) (*http.Response, error) {
	raw, _ := io.ReadAll(request.Body)
	r.body = string(raw)
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(`{"id":"3","guild_id":"2"}`)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Request:    request,
	}, nil
}

// A forum that requires a tag refuses a post without one, so the tag goes out
// with the post and a forum with no tag configured sends none.
func TestForumPostCarriesItsTagAndReturnsALink(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ tag, want string }{
		{"1465582483340001432", `"applied_tags":["1465582483340001432"]`},
		{"", ""},
	} {
		recorder := &forumRecorder{}
		session, err := discordgo.New("Bot test")
		if err != nil {
			t.Fatalf("session: %v", err)
		}
		session.Client = &http.Client{Transport: recorder}
		link, err := discordForum{session: session, forumID: "1", tagID: tc.tag}.
			Post(context.Background(), "More ferns", "Please.")
		if err != nil || link != "https://discord.com/channels/2/3" {
			t.Fatalf("link %q err %v", link, err)
		}
		if tc.want != "" && !strings.Contains(recorder.body, tc.want) {
			t.Errorf("the post should carry its tag, body %s", recorder.body)
		}
		if tc.want == "" && strings.Contains(recorder.body, "applied_tags\":[\"") {
			t.Errorf("no tag configured, none should be sent: %s", recorder.body)
		}
	}
}
