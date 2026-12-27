package community

import (
	"errors"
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
		"Eco has contracts that pay for work.",
		"The Fern Mill store has no iron in stock.",
	} {
		if err := ValidateGrounding(reply, "", ecoGameTools()...); err != nil {
			t.Errorf("%q was refused: %v", reply, err)
		}
	}
}
