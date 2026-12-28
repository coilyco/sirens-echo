package community

import (
	"errors"
	"strings"
	"testing"
)

// COI-6262, wiki turn 9400ae8d: Steam and Strange Loop Games were named, never fetched.
const unfetchedReply = "The Steam store page and Strange Loop Games site also do not mention wages."

func fetched(target, body string) ExecutedTool {
	return ExecutedTool{
		Name: "fetch__fetch_url", Original: fetchToolName, Server: fetchToolServer,
		Arguments: `{"url":"` + target + `"}`, Outcome: ToolOutcomeOK,
		Result: "200\n" + strings.Repeat(body+" ", 6),
	}
}

func TestAStatementAttributedToAnUnfetchedSourceIsRefused(t *testing.T) {
	t.Parallel()
	wiki := []ExecutedTool{
		fetched("https://wiki.play.eco/", "The Eco wiki home page."),
		fetched("https://wiki.play.eco/en/Economy", "Economy of Eco."),
		fetched("https://wiki.play.eco/en/FAQ", "Frequently asked questions."),
	}
	err := ValidateGrounding(unfetchedReply, "", wiki...)
	var refusal checkRefusal
	if !errors.As(err, &refusal) || refusal.rule != replyCheckUnfetchedSource {
		t.Fatalf("err = %v, want %s", err, replyCheckUnfetchedSource)
	}
	for _, reply := range []string{
		"The Steam store page says Eco has no wages.",
		"The Strange Loop Games site lists wages as a planned feature.",
	} {
		if err := ValidateGrounding(reply, "", wiki...); err == nil {
			t.Errorf("%q was accepted with no fetch of that source", reply)
		}
	}
}

func TestAStatementAttributedToAFetchedSourceShips(t *testing.T) {
	t.Parallel()
	wiki := fetched("https://wiki.play.eco/en/Economy", "Economy of Eco and its currency.")
	for _, reply := range []string{
		"The wiki page lists the currency as one of its economy topics.",
		"The Eco wiki and the Economy page do not mention a payroll rule.",
		"The Steam store page says the game is a survival sim.",
	} {
		tools := []ExecutedTool{wiki}
		if strings.Contains(reply, "Steam") {
			tools = append(tools, fetched("https://store.steampowered.com/app/382310", "Eco on Steam."))
		}
		if err := ValidateGrounding(reply, "", tools...); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

func TestAGenericSubjectIsLeftAlone(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"Players say wages are the best part of Eco.",
		"The community says the server rules are strict.",
		"From the pages read, wages are not listed.",
		"The market data shows iron at 3.",
		"The server rules mention a daily limit.",
	} {
		if err := ValidateGrounding(reply, ""); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}

func TestAnUnusableFetchDoesNotReachASource(t *testing.T) {
	t.Parallel()
	missing := fetched("https://wiki.play.eco/en/Wages", "x")
	missing.Result = "404\nThere is currently no text in this page."
	if err := ValidateGrounding("The wiki page lists wages.", "", missing); err == nil {
		t.Error("a 404 counted as reaching the wiki")
	}
}

func TestALookalikeHostIsNotAnAliasHost(t *testing.T) {
	t.Parallel()
	aliases := map[string][]string{"valve": {"steampowered.com"}}
	page := fetched("https://steampowered.com.evil.example/app", "Fake.")
	if err := validateGroundingAs("Valve says Eco is a survival sim.", "", aliases, []ExecutedTool{page}); err == nil {
		t.Error("a lookalike host reached the alias source")
	}
}

func TestAnAliasReachesASourceWhoseNameIsNotItsHost(t *testing.T) {
	t.Parallel()
	aliases := map[string][]string{"valve": {"steampowered.com"}}
	reply := "Valve says Eco is a survival sim."
	if err := validateGroundingAs(reply, "", aliases, nil); err == nil {
		t.Error("a configured name was accepted with no fetch")
	}
	page := fetched("https://store.steampowered.com/app/382310", "Eco on Steam.")
	if err := validateGroundingAs(reply, "", aliases, []ExecutedTool{page}); err != nil {
		t.Errorf("an alias host did not reach the source: %v", err)
	}
	if got := sourceAliases("steam=store.steampowered.com, Steam=steampowered.com,bad,=x"); len(got["steam"]) != 2 || len(got) != 1 {
		t.Errorf("aliases = %v", got)
	}
}
