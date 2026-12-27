package community

import (
	"strings"
	"testing"
)

func tradeCall(result string) ExecutedTool {
	return ExecutedTool{
		Name: "find_trade", Server: "eco-game", Original: "find_trade", Result: result,
	}
}

// COI-3373: a store named "food? where?!" tripped the exclamation check on
// every reply that quoted it, and the repair round could not remove the name.
func TestNeutralStyleAllowsExclamationQuotedFromAToolResult(t *testing.T) {
	t.Parallel()
	result := `{"stores":[{"name":"food? where?!","items":["Corn"]}]}`
	cases := map[string]string{
		"bare":     "The store food? where?! sells corn.",
		"quoted":   `The store "food? where?!" sells corn.`,
		"backtick": "The store `food? where?!` sells corn.",
	}
	for name, reply := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := validateNeutralStyleWithin(reply, []ExecutedTool{tradeCall(result)}); err != nil {
				t.Fatalf("a quoted store name was refused: %v", err)
			}
			if err := ValidateNeutralStyle(reply); err == nil {
				t.Fatal("the same reply with no tool result must still be refused")
			}
		})
	}
}

func TestNeutralStyleStillRefusesTheModelsOwnExclamation(t *testing.T) {
	t.Parallel()
	// The tool returned the word, so the single token alone must not excuse it.
	call := tradeCall(`{"note":"a find! on the east road","stores":[{"name":"food? where?!"}]}`)
	for _, reply := range []string{
		"Great find! The store food? where?! sells corn.",
		"The store food? where?! sells corn. Enjoy!",
		"That was a great find!",
	} {
		if err := validateNeutralStyleWithin(reply, []ExecutedTool{call}); err == nil {
			t.Errorf("accepted the model's own exclamation: %q", reply)
		}
	}
}

// COI-3373: turn 2 delivered 1807 characters because the receipt was appended
// after a model text that had spent all but 53 of the 1800.
func TestParseReplyWithinReservesTheToolReceipt(t *testing.T) {
	t.Parallel()
	calls := []ExecutedTool{tradeCall("{}")}
	footer := toolDisclosure(calls)
	if footer == "" {
		t.Fatal("test needs a call that renders a receipt")
	}
	room := 1800 - runeLen(footer) - 2
	fits := strings.Repeat("a", room)
	reply, err := ParseReplyWithin(fits, calls)
	if err != nil {
		t.Fatalf("a reply that exactly fits was refused: %v", err)
	}
	if got := runeLen(AssembleReply(reply, 0, calls...)); got > 1800 {
		t.Fatalf("delivered %d characters, over 1800", got)
	}
	if _, err := ParseReplyWithin(fits+"a", calls); err == nil {
		t.Fatal("a reply one rune over the room was accepted")
	}
	if _, err := ParseReplyWithin(fits+"a", nil); err != nil {
		t.Fatalf("with no tool call the whole 1800 stays available: %v", err)
	}
}

func TestParseReplyWithinKeepsRoomForAnAnswerUnderALongReceipt(t *testing.T) {
	t.Parallel()
	var calls []ExecutedTool
	for index := range 40 {
		call := tradeCall("{}")
		call.Original = strings.Repeat("t", index+1)
		calls = append(calls, call)
	}
	if _, err := ParseReplyWithin(strings.Repeat("a", 400), calls); err != nil {
		t.Fatalf("the floor left no room for an answer: %v", err)
	}
}

// COI-5971: live replies wrap the name in prose punctuation or markdown, which
// the neighbour match used to treat as part of the name.
func TestNeutralStyleAllowsAQuotedNameWithProseDecoration(t *testing.T) {
	t.Parallel()
	call := tradeCall(`{"stores":[{"name":"food? where?!","owner":"Vaenna"}]}`)
	for _, reply := range []string{
		"The store is called Vaenna's food? where?!, owned by Vaenna.",
		"Sold at **food? where?!** for 0.10 Credit.",
		"Sold at (food? where?!) for 0.10 Credit.",
		"The store is food? where?!.",
		"Sold at _food? where?!_: corn.",
	} {
		if err := validateNeutralStyleWithin(reply, []ExecutedTool{call}); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
	if err := validateNeutralStyleWithin("Great find!, said the store.", []ExecutedTool{call}); err == nil {
		t.Error("the model's own exclamation passed")
	}
}
