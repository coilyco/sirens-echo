package community

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const challengeBody = "403\n<html><title>Just a moment...</title><body>Enable JavaScript and cookies to continue</body></html>"

// 763ff30b on ff71ba2: a wiki 404 echoing "Wages" backed "Eco has a wage system".
const wikiMissBody = "404\nThere is currently no text in this page. You can search for this page title " +
	"in other pages. # Wages From Eco - English Wiki. Retrieved from the wiki."

func fetchCall(result string) ExecutedTool {
	return ExecutedTool{
		Name: "fetch__fetch_url", Original: fetchToolName, Server: fetchToolServer,
		Arguments: `{"url":"https://wiki.play.eco/en/Wages"}`, Result: result, Outcome: ToolOutcomeOK,
	}
}

func TestAnErrorOrChallengePageIsNotAUsablePage(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"challenge": challengeBody, "wiki miss": wikiMissBody, "empty": "200\n", "no status": "that host did not answer",
	} {
		if fetchPageUsable(text) {
			t.Errorf("%s counted as a usable page", name)
		}
	}
	page := "200\n" + strings.Repeat("Wages are paid by a business to its employees in the currency. ", 3)
	if !fetchPageUsable(page) {
		t.Error("a real page was not usable")
	}
}

func TestAnUnusableFetchBacksNoMechanicClaim(t *testing.T) {
	t.Parallel()
	for _, result := range []string{challengeBody, wikiMissBody} {
		err := presentMechanicRefusal("Eco has a wage system.", []ExecutedTool{fetchCall(result)})
		if err == nil {
			t.Errorf("a claim passed on %q", result[:12])
		}
	}
	page := "200\n" + strings.Repeat("Wages are paid by a business to its employees in the currency. ", 3)
	if err := presentMechanicRefusal("Eco has a wage system.", []ExecutedTool{fetchCall(page)}); err != nil {
		t.Errorf("a claim a real page names was refused: %v", err)
	}
}

func TestAReplyAdmittingGeneralKnowledgeIsCheckedAsIfNoToolRan(t *testing.T) {
	t.Parallel()
	page := "200\n" + strings.Repeat("Wages are paid by a business to its employees in the currency. ", 3)
	reply := "Eco has a wage system. The site was unreachable, so this is based on general knowledge."
	if err := ValidateGrounding(reply, "", fetchCall(page)); err == nil {
		t.Error("an admitted general-knowledge claim passed behind a tool result")
	}
	if err := ValidateGrounding("Eco has a wage system.", "", fetchCall(page)); err != nil {
		t.Errorf("a backed claim was refused: %v", err)
	}
}

func TestAURLThatAnsweredUnusablyTwiceIsWithdrawn(t *testing.T) {
	t.Parallel()
	session := &fetchSession{}
	const target = "https://wiki.play.eco/en/Wages"
	for range unusableFetchRepeats {
		if session.unusableAsked(target) {
			t.Fatal("withdrawn before it answered unusably enough")
		}
		session.recordUnusable(target, challengeBody)
	}
	if !session.unusableAsked(target) {
		t.Error("a third ask was not withdrawn")
	}
	if session.unusableAsked("https://wiki.play.eco/en/Jobs") {
		t.Error("another URL was withdrawn with it")
	}
	if result := unusableAgainResult(); !result.Withdraw || !result.IsError {
		t.Errorf("result = %+v, want a withdrawing error", result)
	}
}

// Traces 5517fe68 and 067a83dd on f192f94d: two real pages, then 45-byte answers.
func TestATinyAnswerOnTheThirdFetchEndsFetchingForTheTurn(t *testing.T) {
	t.Parallel()
	page := "200\n" + strings.Repeat("Wages are paid by a business to its employees in the currency. ", 3)
	const tiny = "404\nNot found"
	session := &fetchSession{}
	for _, text := range []string{page, page} {
		session.countCall()
		session.recordUnusable("https://wiki.play.eco/en/Wages", text)
		if session.stopAfter(text) {
			t.Fatal("a usable page ended fetching")
		}
	}
	session.countCall()
	session.recordUnusable("https://wiki.play.eco/en/Jobs", tiny)
	if !session.stopAfter(tiny) {
		t.Error("the third fetch answering tiny did not end fetching")
	}
}

func TestTwoTinyAnswersFromDifferentURLsEndFetching(t *testing.T) {
	t.Parallel()
	const tiny = "404\nNot found"
	session := &fetchSession{}
	for i, target := range []string{"https://wiki.play.eco/en/A", "https://wiki.play.eco/en/B"} {
		session.countCall()
		session.recordUnusable(target, tiny)
		if got, want := session.stopAfter(tiny), i == 1; got != want {
			t.Errorf("after tiny answer %d stop = %v, want %v", i+1, got, want)
		}
	}
}

// COI-6260, trace 8098939a: a wiki 404 read as "a Wages page that is empty".
func TestAMissingPageIsAnErrorResultNotAnEmptyPage(t *testing.T) {
	t.Parallel()
	body := strings.TrimPrefix(wikiMissBody, "404\n")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	host, _, _ := strings.Cut(strings.TrimPrefix(server.URL, "https://"), ":")
	session, err := (&FetchProvider{Hosts: []string{host}, Client: server.Client()}).Open(context.Background())
	if err != nil {
		t.Fatalf("open fetch: %v", err)
	}
	result, err := session.Call(context.Background(), fetchToolName, map[string]any{"url": server.URL + "/Wages"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !result.IsError || !strings.HasPrefix(result.Text, "404\n") || strings.Contains(result.Text, "no text in this page") {
		t.Errorf("a 404 reached the model as content: %+v", result)
	}
	if fetchPageUsable(result.Text) {
		t.Error("the error result counts as a usable page")
	}
	if page := statusErrorResult(ToolResult{Text: "200\n" + body}); page.IsError {
		t.Error("a 200 page was turned into an error")
	}
}
