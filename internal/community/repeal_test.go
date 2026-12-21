package community

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// Caller-visible guarantees of the PreventGuard repeal follow-up. See
// docs/sirens-echo-message-post.md#preventguard-repeal-alerts.

const (
	repealLineRuleTwo = "PreventGuard repealed law **Raod Test** in Underground Utopia: " +
		"Prevent without a 'not on own property' condition"
	// The text eco-app returned for the real repealed law on 2026-12-15.
	raodTestText = "Section 1\nOn event Claim Or Unclaim Property if Action Location inside " +
		"UO - Roads or UO - Docks\n then Prevent."
)

func raodTestLaw() *lawTextResponse {
	return &lawTextResponse{MatchCount: 1, Matches: []lawMatch{{
		ID: 1325081, Name: "Raod Test", Creator: "reihtnog", Text: raodTestText,
		Sections: []lawSection{{Title: "Section 1", Text: "On event Claim Or Unclaim Property if " +
			"Action Location inside UO - Roads or UO - Docks\n then Prevent."}},
	}}}
}

func TestParseRepealAlertReadsTheModsExactLine(t *testing.T) {
	t.Parallel()
	got, ok := parseRepealAlert(repealLineRuleTwo)
	if !ok || got.law != "Raod Test" || got.trigger != "" {
		t.Fatalf("rule 2 line parsed as %+v, %v", got, ok)
	}
	got, ok = parseRepealAlert("PreventGuard repealed law **Town: Doors** in the world: Prevent on OpenDoor\n")
	if !ok || got.law != "Town: Doors" || got.trigger != "OpenDoor" {
		t.Fatalf("rule 1 line parsed as %+v, %v", got, ok)
	}
	for _, line := range []string{
		"PreventGuard loaded. Repeals will be posted here.",
		"PreventGuard repealed law **X** in Y: some other reason",
		"hello " + repealLineRuleTwo,
	} {
		if _, ok := parseRepealAlert(line); ok {
			t.Errorf("%q must post as an ordinary message", line)
		}
	}
}

func TestRuleTwoNamesTheSectionAndTheExactConditionToAdd(t *testing.T) {
	t.Parallel()
	alert, _ := parseRepealAlert(repealLineRuleTwo)
	messages := repealDetail(alert, raodTestLaw(), nil, 2000, false)
	joined := strings.Join(messages, "\n")
	for _, want := range []string{
		"**Full text of Raod Test** (law 1325081 by reihtnog)",
		"On event Claim Or Unclaim Property if Action Location inside UO - Roads or UO - Docks",
		`**Rule broken:** "Section 1" has a Prevent with no "not" condition on ownership`,
		"`Not(Is On Owned Deed)`",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("follow-up lacks %q:\n%s", want, joined)
		}
	}
}

func TestRuleTwoSkipsSectionsThatPassAndPollutionOnlySections(t *testing.T) {
	t.Parallel()
	sections := []lawSection{
		{Title: "Smog", Text: "On event Pollute Air\n then Prevent."},
		{Title: "Ok", Text: "On event Claim Or Unclaim Property if not Action Location is on a deed owned by Citizen\n then Prevent."},
		{Title: "Bad", Text: "On event Claim Or Unclaim Property if Claiming Land\n and not Citizen is a leader\n then Prevent (no)"},
	}
	alert, _ := parseRepealAlert(repealLineRuleTwo)
	got := ruleBroken(alert, sections, false)
	if !strings.Contains(got, `"Bad" has a Prevent`) || strings.Contains(got, "Smog") || strings.Contains(got, "Ok") {
		t.Errorf("flagged the wrong sections: %s", got)
	}
}

func TestRuleTwoSaysWhenItCannotPlaceTheSection(t *testing.T) {
	t.Parallel()
	alert, _ := parseRepealAlert(repealLineRuleTwo)
	got := ruleBroken(alert, []lawSection{{Title: "Else", Text: "On event Open Door\n then Prevent."}}, false)
	if got2 := ruleBroken(alert, nil, false); !strings.Contains(got2, "could not place") {
		t.Errorf("no sections: %s", got2)
	}
	if !strings.Contains(got, `"Else" has a Prevent`) {
		t.Errorf("a Prevent with no ownership text is flagged: %s", got)
	}
}

func TestRuleOneNamesTheSectionOnThatTrigger(t *testing.T) {
	t.Parallel()
	alert, _ := parseRepealAlert("PreventGuard repealed law **Doors** in Riverton: Prevent on OpenDoor")
	law := &lawTextResponse{MatchCount: 1, Matches: []lawMatch{{ID: 7, Name: "Doors", Creator: "x", Text: "t",
		Sections: []lawSection{
			{Title: "Roads", Text: "On event Claim Or Unclaim Property\n then Prevent."},
			{Title: "Locks", Text: "On event Open Door if Citizen is a visitor\n then Prevent."},
		}}}}
	joined := strings.Join(repealDetail(alert, law, nil, 2000, false), "\n")
	if !strings.Contains(joined, `"Locks" prevents the OpenDoor action`) || strings.Contains(joined, `"Roads" prevents`) {
		t.Errorf("rule 1 named the wrong section:\n%s", joined)
	}
	if !strings.Contains(joined, "outside Open Action, Open Door, Mount Action") {
		t.Errorf("rule 1 fix is missing:\n%s", joined)
	}
}

func TestFencedChunksStayUnderTheLimitAndLoseNothing(t *testing.T) {
	t.Parallel()
	var lines []string
	for index := 0; index < 120; index++ {
		lines = append(lines, "line é "+strings.Repeat("x", index%40)+" ```")
	}
	lines = append(lines, strings.Repeat("y", 700))
	text := strings.Join(lines, "\n")
	chunks := fencedChunks(text, 300)
	var rebuilt []string
	for _, chunk := range chunks {
		if utf8.RuneCountInString(chunk) > 300 {
			t.Fatalf("chunk of %d runes passes the limit", utf8.RuneCountInString(chunk))
		}
		if !strings.HasPrefix(chunk, "```\n") || !strings.HasSuffix(chunk, "\n```") {
			t.Fatalf("chunk is not fenced: %q", chunk)
		}
		rebuilt = append(rebuilt, strings.TrimSuffix(strings.TrimPrefix(chunk, "```\n"), "\n```"))
	}
	want := strings.ReplaceAll(text, "```", "'''")
	if got := strings.ReplaceAll(strings.Join(rebuilt, "\n"), "\n", ""); got != strings.ReplaceAll(want, "\n", "") {
		t.Errorf("text changed across chunks")
	}
}

func repealedLawServer(t *testing.T, status int, law *lawTextResponse) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/preview/law.json" || request.URL.Query().Get("name") != "Raod Test" ||
			request.URL.Query().Get("state") != "Removed" {
			http.Error(writer, "wrong query "+request.URL.String(), http.StatusBadRequest)
			return
		}
		writer.WriteHeader(status)
		_ = json.NewEncoder(writer).Encode(law)
	}))
	t.Cleanup(server.Close)
	return server
}

func sentContents(t *testing.T, seen *sentToDiscord) []string {
	t.Helper()
	seen.mutex.Lock()
	defer seen.mutex.Unlock()
	var out []string
	for _, body := range seen.bodies {
		var sent struct {
			Content string `json:"content"`
		}
		if err := json.Unmarshal(body, &sent); err != nil {
			t.Fatalf("Discord body: %v", err)
		}
		out = append(out, sent.Content)
	}
	return out
}

func postRepeal(t *testing.T, lawURL string) []string {
	t.Helper()
	agent, seen := messageAgent(t, http.StatusOK, `{"id":"900000000000000001"}`)
	agent.cfg.LawTextURL = lawURL
	body, _ := json.Marshal(map[string]string{"channel": "gaming-arpgs", "content": repealLineRuleTwo})
	if recorder := postMessage(agent, string(body)); recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body %q", recorder.Code, recorder.Body.String())
	}
	done := make(chan struct{})
	go func() { agent.background.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the follow-up never finished")
	}
	return sentContents(t, seen)
}

func TestRepealAlertIsFollowedByLawTextRuleAndFix(t *testing.T) {
	t.Parallel()
	server := repealedLawServer(t, http.StatusOK, raodTestLaw())
	posts := postRepeal(t, server.URL)
	if len(posts) != 5 {
		t.Fatalf("Discord saw %d posts, want alert, header, text, rule, fix: %q", len(posts), posts)
	}
	if posts[0] != repealLineRuleTwo {
		t.Errorf("the original line is not first and verbatim: %q", posts[0])
	}
	if !strings.Contains(posts[2], raodTestText) || !strings.Contains(posts[3], "**Rule broken:**") ||
		!strings.Contains(posts[4], "**How to fix:**") {
		t.Errorf("follow-up out of order or incomplete: %q", posts[1:])
	}
}

func TestRepealAlertStillExplainsTheRuleWhenTheTextCannotBeRead(t *testing.T) {
	t.Parallel()
	server := repealedLawServer(t, http.StatusBadGateway, &lawTextResponse{})
	posts := postRepeal(t, server.URL)
	if len(posts) != 4 || !strings.HasPrefix(posts[1], "**Law text unavailable.**") ||
		!strings.Contains(posts[3], "`Not(Is On Owned Deed)`") {
		t.Fatalf("unreadable law must still carry the fix: %q", posts)
	}
}

func TestRepealAlertWithNoLawTextURLPostsTheAlertAlone(t *testing.T) {
	t.Parallel()
	if posts := postRepeal(t, ""); len(posts) != 1 || posts[0] != repealLineRuleTwo {
		t.Fatalf("posts = %q, want the alert alone", posts)
	}
}

const (
	// The Riverton section from COI-5334, as Eco rendered it on 2026-12-17.
	rivertonSpecies = "On event Harvest Or Hunt if Population of Species is less than or equal to 10\n" +
		" then Prevent (Endangered Species. Let them birds and bees)"
	rivertonRoads = "On event Claim Or Unclaim Property if Claiming Land\n and Action Location inside RT Roads v4\n then Prevent"
)

func TestTheNewExemptionsWaitOnTheFlag(t *testing.T) {
	t.Parallel()
	alert, _ := parseRepealAlert(repealLineRuleTwo)
	sections := []lawSection{
		{Title: "Protected Species", Text: rivertonSpecies},
		{Title: "Public Roads", Text: rivertonRoads},
		{Title: "Bad", Text: "On event Chop Tree\n then Prevent."},
	}
	off := ruleBroken(alert, sections, false)
	for _, want := range []string{"Protected Species", "Public Roads", "Bad"} {
		if !strings.Contains(off, want) {
			t.Errorf("flag off must keep naming %s: %s", want, off)
		}
	}
	on := ruleBroken(alert, sections, true)
	if !strings.Contains(on, `"Bad" has a Prevent`) || strings.Contains(on, "Protected Species") ||
		strings.Contains(on, "Public Roads") {
		t.Errorf("flag on must name only Bad: %s", on)
	}
	if fix := howToFix(alert, false); strings.Contains(fix, "Claim Or Unclaim") || strings.Contains(fix, "Population") {
		t.Errorf("flag off must not mention the new exemptions: %s", fix)
	}
	if fix := howToFix(repealAlert{trigger: "OpenDoor"}, false); !strings.HasSuffix(fix, proposeAgain) {
		t.Errorf("trigger fix must tell the player to rename: %s", fix)
	}
	fix := howToFix(alert, true)
	for _, want := range []string{"Claim Or Unclaim Property needs none when its Prevent also requires Claiming Land or On Unowned Land",
		"Harvest Or Hunt needs none when its Prevent only fires while Population of Species is less than or equal to 50 or fewer",
		"Pollute Air or Produce Garbage needs none", "Then propose the law again under a new name, because a repealed law keeps its old one."} {
		if !strings.Contains(fix, want) {
			t.Errorf("flag on fix lacks %q: %s", want, fix)
		}
	}
	if utf8.RuneCountInString(fix) > 1500 {
		t.Errorf("fix is %d runes, over a message's room", utf8.RuneCountInString(fix))
	}
}

func TestASpeciesCeilingExemptsOnlyUpToTheModsCap(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, text string
		want       bool
	}{
		{"at 10", rivertonSpecies, true},
		{"exactly 50", "On event Harvest Or Hunt if Population of Species is less than 50\n then Prevent", true},
		{"symbol form", "On event Harvest Or Hunt if Population of Agouti Species <= 50\n then Prevent", true},
		{"51", "On event Harvest Or Hunt if Population of Species is less than or equal to 51\n then Prevent", false},
		{"100000", "On event Harvest Or Hunt if Population of Species is less than or equal to 100000\n then Prevent", false},
		{"a floor, not a ceiling", "On event Harvest Or Hunt if Population of Agouti Species > 10\n then Prevent", false},
		{"else branch", rivertonSpecies + "\n else Prevent", false},
		{"beside a claim trigger", "On event Harvest Or Hunt, or Claim Or Unclaim Property if Population of Species <= 10\n then Prevent", false},
		{"no population condition", "On event Harvest Or Hunt\n then Prevent", false},
	}
	for _, tc := range cases {
		if got := endangeredSpecies(tc.text); got != tc.want {
			t.Errorf("%s: endangeredSpecies = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestAClaimSectionIsExemptOnlyWithClaimingLandOrUnownedLand(t *testing.T) {
	t.Parallel()
	const head = "On event Claim Or Unclaim Property"
	cases := []struct {
		name, text string
		want       bool
	}{
		{"claiming land alone", head + " if Claiming Land\n then Prevent", true},
		{"unowned land alone", head + " if On Unowned Land\n then Prevent.", true},
		{"road claim, land and district", rivertonRoads, true},
		{"land on a later and line", head + "\n if Action Location inside Roads\n and On Unowned Land\n then Prevent (x)", true},
		{"land beside a pollution trigger", "On event Pollute Air\n" + head + " if Claiming Land\n then Prevent", true},
		{"district alone", raodTestText, false},
		{"bare", head + "\n then Prevent", false},
		{"unclaiming", head + " if Unclaiming Land\n then Prevent", false},
		{"claiming or unclaiming", head + " if Claiming Land or Unclaiming Land\n then Prevent", false},
		{"negated", head + " if not Claiming Land\n then Prevent", false},
		{"else branch", head + " if Claiming Land\n then Prevent\n else Prevent", false},
		{"else if branch", head + " if Claiming Land\n then Ignore Auth\n else if On Unowned Land\n then Prevent", false},
		{"a second block with no land", head + " if Claiming Land\n then Prevent\n if Action Location inside Roads\n then Prevent", false},
		{"no prevent", head + " if Claiming Land\n then Pay Citizen 1", false},
		// The next five are Eco 14.3.2's own render, read from /api/v1/laws on ser8 (COI-5203).
		{"render: unowned land, lowercase", head + " if on unowned land\n and Action Location inside Catalog District\n then Prevent.", true},
		{"render: an Any set", head + " if Claiming Land\n or Action Location inside Catalog District\n then Prevent.", false},
		{"render: a second block is an else", head + " if Claiming Land\n and Action Location inside Catalog District\n then Prevent.\r\n\n else Prevent.", false},
		{"render: outside the district", head + " if Action Location outside Catalog District\n then Prevent.", false},
		{"render: an empty If", head + " if \n then Prevent.", false},
	}
	for _, tc := range cases {
		if got := claimLandRequired(tc.text); got != tc.want {
			t.Errorf("%s: claimLandRequired = %v, want %v", tc.name, got, tc.want)
		}
	}
	alert, _ := parseRepealAlert(repealLineRuleTwo)
	named := ruleBroken(alert, []lawSection{{Title: "Roads", Text: raodTestText}}, true)
	if !strings.Contains(named, `"Roads" has a Prevent`) {
		t.Errorf("a district-only claim section is named with the flag on: %s", named)
	}
}

func TestAClaimBesideAnOrdinaryTriggerIsStillNamed(t *testing.T) {
	t.Parallel()
	alert, _ := parseRepealAlert(repealLineRuleTwo)
	got := ruleBroken(alert, []lawSection{{Title: "Mixed", Text: "On event Claim Or Unclaim Property\nOn event Harvest Or Hunt\n then Prevent"}}, true)
	if !strings.Contains(got, `"Mixed" has a Prevent`) {
		t.Errorf("a mixed section is not exempt: %s", got)
	}
}

func TestTheFlagReachesTheFollowUp(t *testing.T) {
	t.Parallel()
	alert, _ := parseRepealAlert(repealLineRuleTwo)
	law := &lawTextResponse{MatchCount: 1, Matches: []lawMatch{{ID: 9, Name: "Basic Town Laws", Creator: "x", Text: "t",
		Sections: []lawSection{{Title: "Protected Species", Text: rivertonSpecies}, {Title: "Bad", Text: "On event Chop Tree\n then Prevent."}}}}}
	for _, on := range []bool{false, true} {
		joined := strings.Join(repealDetail(alert, law, nil, 2000, on), "\n")
		if got := strings.Contains(joined, "Population of Species is less than or equal to 50 or fewer"); got != on {
			t.Errorf("flag %v: follow-up names the species exemption = %v", on, got)
		}
	}
}
