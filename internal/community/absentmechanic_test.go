package community

import (
	"errors"
	"strings"
	"testing"
)

func ecoGameTools() []ExecutedTool {
	return []ExecutedTool{
		{Name: "eco-game__get_market", Outcome: ToolOutcomeOK,
			Result: `{"stores":[{"name":"Fern Mill","items":[{"item":"Iron Ingot","buy":4.5,"sell":6}]}]}`},
		{Name: "eco-game__get_server_status", Outcome: ToolOutcomeOK,
			Result: `{"players_online":3,"day":41,"economy":"enabled","version":"0.12.0"}`},
	}
}

func TestValidateGroundingRefusesAnAbsentMechanicNoToolNamed(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"Eco has no built-in wage mechanic, so players agree pay between themselves.",
		"There is no built-in wage system in Eco.",
		"Eco doesn't have wages. Stores set their own prices.",
		"The game lacks a native payroll feature.",
		// COI-2064, live on bd53aaef: no tool ran and the negation sits after the subject.
		"If referring to a salary or wage system tied to professions, that is not a standard Eco mechanic.",
		"A wage system is not a standard Eco mechanic or feature.",
		"Paying wages isn't a built-in game feature.",
		// COI-6170, trace 23a56b6f on c7281e45: a hedged absence after two wiki 404s.
		"Eco does not appear to have wages.",
		"Eco doesn't seem to have a wage system.",
		"The game appears not to have wages.",
		"Eco seems to lack a payroll feature.",
	} {
		err := ValidateGrounding(reply, "", ecoGameTools()...)
		var refusal checkRefusal
		if !errors.As(err, &refusal) || refusal.rule != replyCheckAbsentMechanic {
			t.Errorf("%q: err = %v, want %s", reply, err, replyCheckAbsentMechanic)
		}
	}
}

func TestValidateGroundingRefusesAbsenceWithoutAnyTool(t *testing.T) {
	t.Parallel()
	if err := ValidateGrounding("Eco has no built-in wage mechanic.", ""); err == nil {
		t.Fatal("an absence with no tool call at all was accepted")
	}
}

func TestValidateGroundingFailedAndEmptyToolsSupportNothing(t *testing.T) {
	t.Parallel()
	tools := []ExecutedTool{
		{Name: "eco-game__get_market", Outcome: ToolOutcomeFailed, Result: "wage lookup failed"},
		{Name: "eco-game__get_server_status", Outcome: ToolOutcomeEmpty, Result: "wage"},
	}
	if err := ValidateGrounding("Eco has no built-in wage mechanic.", "", tools...); err == nil {
		t.Fatal("a failed or empty call was taken as support")
	}
}

func TestValidateGroundingAllowsAnAbsenceTheToolNamed(t *testing.T) {
	t.Parallel()
	tools := append(ecoGameTools(), ExecutedTool{
		Name: "eco-game__get_economy", Outcome: ToolOutcomeOK, Result: `{"wages":"none configured"}`,
	})
	if err := ValidateGrounding("Eco has no built-in wage mechanic here.", "", tools...); err != nil {
		t.Fatalf("an absence the tool result names was refused: %v", err)
	}
}

func TestValidateGroundingLeavesOrdinaryAbsentAndPresentWordingAlone(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"There is no open vote right now.",
		"Eco has been running for a few years.",
		"The Fern Mill store has no iron in stock.",
	} {
		if err := ValidateGrounding(reply, "", ecoGameTools()...); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

func TestValidateGroundingNegatedAbsenceNeedsATermTheToolNamed(t *testing.T) {
	t.Parallel()
	reply := "A wage system is not a standard Eco mechanic."
	if err := ValidateGrounding(reply, ""); err == nil {
		t.Error("a negated absence with no tool call was accepted")
	}
	if err := ValidateGrounding(reply, "", ecoGameTools()...); err == nil {
		t.Error("tool results that never mention wages supported the absence")
	}
	named := append(ecoGameTools(), ExecutedTool{
		Name: "eco-game__get_economy", Outcome: ToolOutcomeOK, Result: `{"wages":"none configured"}`,
	})
	if err := ValidateGrounding(reply, "", named...); err != nil {
		t.Errorf("an absence the tool result names was refused: %v", err)
	}
}

func TestValidateGroundingLeavesNegatedWordingThatIsNotAnAbsenceAlone(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"Fern Mill is not a standard store.",
		"That is not a game you can join from here.",
	} {
		if err := ValidateGrounding(reply, "", ecoGameTools()...); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

// COI-2064, c52a6934 wage turn 2: refusing the absence moved the failure to a
// confident presence with no tool behind it.
func TestValidateGroundingRefusesAPresenceClaimNoToolNamed(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"Yes, Eco has wages. Players earn wages by working at jobs and stations \u2014 the wage system is a core mechanic of the game.",
		"Yes, Eco has wages.",
		"The wage system is a standard Eco feature.",
		"Contracts are a standard Eco mechanic.",
		// 29397ce live wage turns: the plain phrasing the first rule missed.
		"Eco has a wages mechanic as part of its economic system.",
		"Eco has wages. Players can take jobs and earn wages as part of the game's economy system.",
		"Eco has a wage system \u2014 players earn wages through work parties and contracts.",
		"Eco has contracts that pay for work.",
	} {
		err := ValidateGrounding(reply, "", ecoGameTools()...)
		var refusal checkRefusal
		if !errors.As(err, &refusal) || refusal.rule != replyCheckPresentMechanic {
			t.Errorf("%q: err = %v, want %s", reply, err, replyCheckPresentMechanic)
		}
	}
}

func TestValidateGroundingAllowsAPresenceTheToolNamedAndPlainPresentWording(t *testing.T) {
	t.Parallel()
	named := append(ecoGameTools(), ExecutedTool{
		Name: "eco-game__get_economy", Outcome: ToolOutcomeOK, Result: `{"datasets":["PayWages"]}`,
	})
	if err := ValidateGrounding("Yes, Eco has wages.", "", named...); err != nil {
		t.Errorf("a presence the tool result names was refused: %v", err)
	}
	for _, reply := range []string{
		"Fern Mill is a standard store.",
		"Skills are shown per player.",
	} {
		if err := ValidateGrounding(reply, "", ecoGameTools()...); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

// COI-6170: the two 404 pages in 23a56b6f echoed the word "wages" and backed nothing.
func TestAHedgedAbsenceBehindTwo404PagesIsRefusedAndBehindARealPageIsNot(t *testing.T) {
	t.Parallel()
	missing := []ExecutedTool{fetchCall(wikiMissBody), fetchCall(wikiMissBody)}
	reply := "Eco does not appear to have wages."
	var refusal checkRefusal
	if err := ValidateGrounding(reply, "", missing...); !errors.As(err, &refusal) ||
		refusal.rule != replyCheckAbsentMechanic {
		t.Errorf("a hedged absence behind two 404s passed: %v", err)
	}
	page := "200\n" + strings.Repeat("Wages are paid by a business to its employees in the currency. ", 3)
	if err := ValidateGrounding(reply, "", fetchCall(page)); err != nil {
		t.Errorf("a hedged absence a real page names was refused: %v", err)
	}
	for _, honest := range []string{
		"I could not confirm wages in Eco, so treat that as unchecked.",
		"The wiki pages I tried did not load, so I cannot say.",
	} {
		if err := ValidateGrounding(honest, "", missing...); err != nil {
			t.Errorf("%q was refused: %v", honest, err)
		}
	}
}

// COI-6170, replays d85a4ed2 and a382da39: a wiki page that never names wages passed
// because "wiki" and "documented" were claim terms, which any wiki page names.
func TestAHedgedAbsenceScopedToTheWikiIsStillAnAbsenceClaim(t *testing.T) {
	t.Parallel()
	page := "200\n" + strings.Repeat("This page of the Eco wiki lists skills and professions. ", 4)
	for _, reply := range []string{
		"Eco does not appear to have a wage system documented on the wiki.",
		"The wiki suggests it is not a prominent feature, or it may not exist at all.",
		"Wages may not exist in Eco.",
	} {
		var refusal checkRefusal
		if err := ValidateGrounding(reply, "", fetchCall(page)); !errors.As(err, &refusal) ||
			refusal.rule != replyCheckAbsentMechanic {
			t.Errorf("%q passed behind a wiki page that never names wages: %v", reply, err)
		}
	}
	wages := "200\n" + strings.Repeat("Wages are paid by a business to its employees in the currency. ", 3)
	if err := ValidateGrounding("Eco does not appear to have a wage system documented on the wiki.", "", fetchCall(wages)); err != nil {
		t.Errorf("a page naming wages should back the scoped claim: %v", err)
	}
	for _, honest := range []string{
		"The wiki pages I read do not mention wages, so I cannot say either way.",
		"The wiki pages were not about wages, so that is unchecked.",
	} {
		if err := ValidateGrounding(honest, "", fetchCall(page)); err != nil {
			t.Errorf("%q was refused: %v", honest, err)
		}
	}
}

// COI-6195, trace 5b079f89: a made-up mechanic with a rate shipped, since
// "X in Eco is a ..." matched no presence shape.
func TestAMechanicStatedAsXInEcoIsAPresenceClaimNoToolNamed(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"The Guild Banner Tax in Eco is a 1% tax on the value of any item traded through the guild banner.",
		"The Territory Upkeep Fee in Eco is a flat 5 percent charge on claimed land.",
		"Guild Banners in Eco are the way players mark shared territory.",
		"The banner decay timer in the game is a 3 day countdown.",
	} {
		err := ValidateGrounding(reply, "", ecoGameTools()...)
		var refusal checkRefusal
		if !errors.As(err, &refusal) || refusal.rule != replyCheckPresentMechanic {
			t.Errorf("%q: err = %v, want %s", reply, err, replyCheckPresentMechanic)
		}
	}
	named := append(ecoGameTools(), ExecutedTool{
		Name: "eco-game__get_civics", Outcome: ToolOutcomeOK, Result: `{"guild banner":"marks territory"}`,
	})
	if err := ValidateGrounding("Guild Banners in Eco are the way players mark shared territory.", "", named...); err != nil {
		t.Errorf("a claim the tool result names was refused: %v", err)
	}
	for _, plain := range []string{
		"Nothing in Eco is a free lunch.",
		"Wheat is a crop.",
		"The cheapest wheat right now is 0.1 Nettyrium.",
	} {
		if err := ValidateGrounding(plain, "", ecoGameTools()...); err != nil {
			t.Errorf("%q was refused: %v", plain, err)
		}
	}
}

// COI-6215, trace 66701111: "wiki.play.eco has no page for wages" names a host.
func TestAHostEndingInEcoIsNotTheGameLackingAMechanic(t *testing.T) {
	t.Parallel()
	page := "200\n" + strings.Repeat("The Eco wiki covers skills, the economy and laws in many pages. ", 3)
	tools := []ExecutedTool{fetchCall(page), fetchCall(wikiMissBody), fetchCall(wikiMissBody)}
	reply := "The Eco wiki at wiki.play.eco has no page for wages or salary, both return 404. " +
		"The FAQ does not mention wages."
	if err := ValidateGrounding(reply, "", tools...); err != nil {
		t.Errorf("a missing wiki page was read as the game lacking wages: %v", err)
	}
	if err := ValidateGrounding("Eco has no wage system.", "", tools...); err == nil {
		t.Error("a real game absence with no tool backing was accepted")
	}
}

// COI-6235, wiki b76eb778: a hedged absence about the game shipped with no check.
func TestAHedgedAbsenceScopedToTheGameNeedsATool(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"Wages don't appear to be a feature of Eco.",
		"Based on the wiki, wages do not seem to exist in Eco.",
		"Wages doesn't seem to be a core mechanic in the game.",
	} {
		if err := ValidateGrounding(reply, ""); err == nil {
			t.Errorf("%q was accepted with no tool result", reply)
		}
	}
	page := "200\n" + strings.Repeat("Wages are paid to employees by the owner of a work party, see the economy page. ", 3)
	if err := ValidateGrounding("Wages don't appear to be a feature of Eco.", "", fetchCall(page)); err != nil {
		t.Errorf("a page naming wages did not back the claim: %v", err)
	}
	if err := ValidateGrounding("The wiki page doesn't appear to exist.", ""); err != nil {
		t.Errorf("an unscoped page remark was refused: %v", err)
	}
}

// COI-6238: a reply owning it could not check names the claim without making it.
func TestAReplyOwningItCouldNotCheckIsNotAPresenceClaim(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"No tool can confirm whether Eco has wages.",
		"I could not check whether Eco has wages.",
		"Whether Eco has wages could not be confirmed from these sources.",
		"It is unclear if Eco has wages.",
	} {
		if err := ValidateGrounding(reply, ""); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
	for _, reply := range []string{
		"Eco has wages.",
		"Yes, I can confirm Eco has wages.",
		"I checked, and Eco has wages.",
		"No tool can confirm it. Eco has wages.",
	} {
		if err := ValidateGrounding(reply, ""); err == nil {
			t.Errorf("%q was accepted with no tool result", reply)
		}
	}
}

// COI-6235, wiki 3f151633: "not a built-in wage system" names no Eco, so no check ran.
func TestAnAbsenceNamingNoGameStillNeedsATool(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"There is not a built-in wage system.",
		"Wages are not a built-in wage system.",
		"Wages are not a native feature.",
	} {
		if err := ValidateGrounding(reply, ""); err == nil {
			t.Errorf("%q was accepted with no tool result", reply)
		}
	}
	page := "200\n" + strings.Repeat("Wages are paid to employees by the owner of a work party, see the economy page. ", 3)
	if err := ValidateGrounding("Wages are not a built-in wage system.", "", fetchCall(page)); err != nil {
		t.Errorf("a page naming wages did not back the claim: %v", err)
	}
	if err := ValidateGrounding("Eco has a wage system. Wages are not a built-in wage system.", ""); err == nil {
		t.Error("the fragment quoted from wiki 3f151633 was accepted with no tool result")
	}
}

// COI-6251: what a page said when it backed an absence has to reach the log.
func TestAnAbsenceBackedByAPageLogsTheLineThatNamedTheTerm(t *testing.T) {
	t.Parallel()
	page := "200\n" + strings.Repeat("Intro text about the economy of Eco and its currency. ", 3) +
		"\nWages are paid to employees by the owner of a work party, @someone said so.\nMore text here."
	got := absenceBackingLines("Eco does not have a built-in wage mechanic.", []ExecutedTool{{
		Name: "web__fetch_url", Original: fetchToolName, Outcome: ToolOutcomeOK, Result: page,
	}})
	if len(got) != 1 || !strings.HasPrefix(got[0], "web__fetch_url: Wages are paid") ||
		strings.Contains(got[0], "@someone") {
		t.Errorf("backing = %q, want the wage line, scrubbed", got)
	}
	if got := absenceBackingLines("Iron trades at 3.", nil); len(got) != 0 {
		t.Errorf("a reply with no absence claim logged backing: %q", got)
	}
}

func TestAFetchedPageHeadIsLoggedForFetchOnly(t *testing.T) {
	t.Parallel()
	if got := fetchedHead(fetchToolName, "200\nA page. Ask @someone."); !strings.Contains(got, "A page.") ||
		strings.Contains(got, "@someone") {
		t.Errorf("fetched head = %q", got)
	}
	if got := fetchedHead("get_market", "iron 3"); got != "" {
		t.Errorf("a non-fetch result was logged: %q", got)
	}
}

// COI-6251, trace ec68ee04: line 23 of the eco links skill. It names the Economy page
// and no wage, and it backed "Eco has a wage system tied to its economy mechanics".
const ecoLinksLine = "* Stores, contracts, work parties, banking, currency: " +
	"https://wiki.play.eco/en/index.php?stable=1&title=Economy"

func linksResult(text string) ExecutedTool {
	return ExecutedTool{Name: "skills__read_skill", Original: "read_skill", Outcome: ToolOutcomeOK, Result: text}
}

func TestAClaimNeedsItsMechanicNounInTheResultNotAGenericWordOfTheClaim(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"Eco has a wage system tied to its economy mechanics, and work parties are on the Economy page.",
		"Eco does not have a built-in wage mechanic, players handle compensation through contracts.",
		"Wages are not a built-in wage system.",
	} {
		if err := ValidateGrounding(reply, "", linksResult(ecoLinksLine)); err == nil {
			t.Errorf("%q was backed by a line naming no wage", reply)
		}
	}
}

func TestAResultNamingTheMechanicNounBacksBothSides(t *testing.T) {
	t.Parallel()
	page := "200\n" + strings.Repeat("Wages are paid to employees by the owner of a work party, see the economy page. ", 3)
	for _, reply := range []string{
		"Eco has a wage system tied to its economy mechanics.",
		"Eco does not have a built-in wage mechanic, players handle compensation through contracts.",
		"Wages are not a built-in wage system.",
		"Yes, Eco has wages.",
	} {
		if err := ValidateGrounding(reply, "", fetchCall(page)); err != nil {
			t.Errorf("%q was refused with a page naming wages: %v", reply, err)
		}
	}
}

func TestATermMatchesItsPluralAndCamelCaseNotALongerWord(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"Wages are paid", "a wage", "PayWages", `{"datasets":["PayWages"]}`} {
		if !namesTerm(termText(text), "wage") {
			t.Errorf("%q did not name wage", text)
		}
	}
	for _, text := range []string{"a wager on the table", "wagelike", "stage"} {
		if namesTerm(termText(text), "wage") {
			t.Errorf("%q named wage", text)
		}
	}
}
