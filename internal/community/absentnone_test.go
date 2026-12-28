package community

import (
	"strings"
	"testing"
)

// COI-6271, wiki 83df0af9: both sentences shipped with no check event.
var wageNoneSentences = []string{
	"No built-in wages in Eco.",
	"There's no native wage or salary mechanic.",
	"There\u2019s no native wage or salary mechanic.",
	"There're no built-in wages here.",
	"No native wage or salary mechanic in the game.",
}

func wageEvidence() []ExecutedTool {
	economy := fetchCall("200\n" + strings.Repeat("The economy of Eco runs on stores, contracts, work parties and labor. ", 4))
	missing := fetchCall("404\nThere is currently no text in this page. # Wages From Eco - English Wiki.")
	return []ExecutedTool{economy, missing}
}

func TestANoneFormAbsenceNeedsAResultNamingTheMechanic(t *testing.T) {
	t.Parallel()
	for _, reply := range wageNoneSentences[:4] {
		for name, tools := range map[string][]ExecutedTool{"no tools": nil, "a page without wages": wageEvidence()} {
			if err := ValidateGrounding(reply, "", tools...); err == nil {
				t.Errorf("%q was accepted with %s", reply, name)
			}
		}
		if err := ValidateGrounding(reply, "", wagePage()); err != nil {
			t.Errorf("%q was refused behind a page naming wages: %v", reply, err)
		}
	}
	for _, reply := range []string{wageNoneSentences[0], wageNoneSentences[4]} {
		if err := ValidateGrounding(reply, ""); err == nil {
			t.Errorf("%q was accepted with no tool result", reply)
		}
	}
}

func TestHonestNoneSentencesAreLeftAlone(t *testing.T) {
	t.Parallel()
	for _, reply := range []string{
		"No issue has been filed for this.",
		"There's no tool for that.",
		"No players are online in Eco right now.",
		"There're no open elections.",
		"No built-in help command exists.",
	} {
		if err := ValidateGrounding(reply, ""); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}
