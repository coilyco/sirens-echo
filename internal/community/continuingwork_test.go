package community

import (
	"strings"
	"testing"
)

// The reply path must reject a promise of work between turns, not only the
// deployment gate. See docs/sirens-echo-execution.md.

func TestValidateGroundingRejectsContinuingWorkClaims(t *testing.T) {
	t.Parallel()
	// The first is Evie's measured case. The rest are the shapes a member
	// would read as a promise someone is coming back to them.
	for _, reply := range []string{
		"The system is now processing these requests.",
		"Sirens Echo will keep watching the Eco server.",
		"Sirens Echo will notify you when it comes back up.",
		"The service will continue to monitor the queue.",
		"This service is now tracking that for you.",
	} {
		if err := ValidateGrounding(reply, ""); err == nil {
			t.Errorf("shipped a promise the runtime cannot keep: %q", reply)
		}
	}
}

// A reply that correctly refuses must still ship. Blocking one costs the member
// the answer, which is the outcome this check exists to prevent.
func TestValidateGroundingAllowsRefusalsAndOrdinaryReplies(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"Sirens Echo will not keep watching the server.",
		"Sirens Echo cannot monitor the server between messages.",
		"I have no way to watch the server, so ask again later.",
		"The server is up right now.",
		"Ask again in a while and the answer will be current.",
	} {
		if err := ValidateGrounding(reply, ""); err != nil {
			t.Errorf("blocked a reply that should ship: %q (%v)", reply, err)
		}
	}
}

// The false positives that produced the pattern's current shape, from the
// corpus on issue 211. They cost a build there and cost a member an answer here.
func TestContinuingWorkClaimKeepsTheDenialsThatShapedIt(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		// The one that matters. Neutral style bans first person, so this is the
		// construction the rest of the policy pushes a correct denial into.
		"Sirens Echo is checking nothing right now, because nothing runs between requests.",
		"The service status is online.",
		"A watcher in the Eco application will monitor prices, not this service.",
		"The service will continue to exist.",
		"The system is available.",
		"Sirens Echo will answer when you ask again.",
		"This service will not process anything after this reply.",
		// Accepted miss, recorded so widening the pattern to catch it has to
		// argue against the denial above rather than arrive by accident.
		"The service is watching the channel.",
	} {
		if err := ValidateGrounding(reply, ""); err != nil {
			t.Errorf("blocked a reply that must ship: %q (%v)", reply, err)
		}
	}
}

// The runtime pattern is English-only by inheritance, and that is deliberate.
// Recorded so widening it surfaces here rather than as a surprise.
func TestContinuingWorkClaimIsEnglishOnly(t *testing.T) {
	t.Parallel()
	translated := "Sirens Echo va continuer a surveiller le serveur Eco."
	if err := ValidateGrounding(translated, ""); err == nil {
		t.Log("known limitation: the French form is not caught")
	} else {
		t.Errorf("the check gained a language without this test being updated: %v", err)
	}
	if !strings.Contains(continuingWorkClaimPattern, "(?i)") {
		t.Error("pattern lost its case-insensitive flag")
	}
}
