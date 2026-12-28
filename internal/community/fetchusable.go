package community

import (
	"net/http"
	"strconv"
	"strings"
)

// blockedPageMarkers are the words a bot-challenge page carries instead of content.
var blockedPageMarkers = []string{
	"just a moment", "enable javascript and cookies", "attention required",
	"checking your browser", "cf-chl", "cf_chl", "access denied",
}

// fetchPageUsable reports whether a "<status>\n<body>" fetch result can back a claim.
// An error status, a challenge page or a near-empty body cannot.
func fetchPageUsable(text string) bool {
	head, body, _ := strings.Cut(text, "\n")
	if status, err := strconv.Atoi(strings.TrimSpace(head)); err == nil && status >= http.StatusBadRequest {
		return false
	}
	body = strings.TrimSpace(body)
	if len(body) < minUsableFetchBody {
		return false
	}
	lower := strings.ToLower(body)
	for _, marker := range blockedPageMarkers {
		if strings.Contains(lower, marker) {
			return false
		}
	}
	return true
}

// statusErrorResult turns an HTTP error status into an error result, so a wiki's
// "no text in this page" 404 is not read as a page that exists and is empty.
func statusErrorResult(result ToolResult) ToolResult {
	head, _, _ := strings.Cut(result.Text, "\n")
	status, err := strconv.Atoi(strings.TrimSpace(head))
	if result.IsError || err != nil || status < http.StatusBadRequest {
		return result
	}
	result.IsError = true
	result.Text = strconv.Itoa(status) + "\nThe server answered " + strconv.Itoa(status) +
		" for that address, so there is no page there to read. A missing page is not an " +
		"empty page: say it could not be read."
	return result
}

// unusableAsked reports whether a URL already answered unusably often enough
// that asking again is withdrawn.
func (s *fetchSession) unusableAsked(target string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unusable[target] >= unusableFetchRepeats
}

func (s *fetchSession) recordUnusable(target, text string) {
	if fetchPageUsable(text) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unusable == nil {
		s.unusable = map[string]int{}
	}
	s.unusable[target]++
}

func (s *fetchSession) countCall() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
}

// stopAfter ends fetching for the turn on a second unusable answer anywhere, or one
// on the Nth fetch. COI-5973 re-fetched tiny pages for 7 rounds.
func (s *fetchSession) stopAfter(text string) bool {
	if fetchPageUsable(text) {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	total := 0
	for _, count := range s.unusable {
		total += count
	}
	return total >= unusableFetchRepeats || s.calls >= fetchCallsBeforeStop
}

func unusableAgainResult() ToolResult {
	return ToolResult{
		Text: "That page answered with an error, a challenge or nothing already this turn, and " +
			"stays that way. Answer from what the other tools returned and say what could not be checked.",
		IsError:  true,
		Withdraw: true,
	}
}
