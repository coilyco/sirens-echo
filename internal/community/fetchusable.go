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

// statusErrorResult turns an HTTP error status into an error result that says what the
// status means: a 403 called "no page" drew a host-allowlist excuse (COI-6286).
func statusErrorResult(result ToolResult) ToolResult {
	head, _, _ := strings.Cut(result.Text, "\n")
	status, err := strconv.Atoi(strings.TrimSpace(head))
	if result.IsError || err != nil || status < http.StatusBadRequest {
		return result
	}
	code := strconv.Itoa(status)
	result.IsError = true
	switch {
	case status == http.StatusNotFound || status == http.StatusGone:
		result.Text = code + "\nThe server answered " + code + ": there is no page at that address. " +
			"A missing page is not an empty page, so say it could not be read. Asking for the " +
			"same address again returns the same answer."
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		result.Text = code + "\nThe server answered " + code + ": it refused the request for that address. " +
			"The host is reachable and a page may exist there, so say it could not be read " +
			"and do not say the host is unavailable or not allowed. Asking for the same address " +
			"again returns the same answer."
	case status == http.StatusTooManyRequests || status >= http.StatusInternalServerError:
		result.Text = code + "\nThe server answered " + code + " and could not serve that address now. " +
			"Say it could not be read this time. Asking again this turn will not change it."
	default:
		result.Text = code + "\nThe server answered " + code + " for that address, so nothing could " +
			"be read from it. Say it could not be read. Asking again returns the same answer."
	}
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
