package community

import (
	"path/filepath"
	"reflect"
	"testing"
)

// The two profiles do not share a substrate, so they cannot share one ceiling.

// The property the whole change rests on. A definition that names no budget
// behaves exactly as the constants did, so nothing moves by accident.
func TestAnUnsetBudgetIsThePackagedDefault(t *testing.T) {
	t.Parallel()
	resolved := ModelBudget{}.resolved()
	for _, testCase := range []struct {
		name string
		got  int
		want int
	}{
		{"tool_rounds", resolved.ToolRounds, maxToolRounds},
		{"base_completion_tokens", resolved.BaseCompletionTokens, baseCompletionTokens},
		{"tool_result_bytes", resolved.ToolResultBytes, maxToolResultBytes},
	} {
		if testCase.got != testCase.want {
			t.Errorf("%s = %d, want the packaged %d",
				testCase.name, testCase.got, testCase.want)
		}
	}
}

// A definition names only what it changes, so one raised field does not drag
// the others off their defaults.
func TestOneRaisedFieldLeavesTheRestPackaged(t *testing.T) {
	t.Parallel()
	resolved := ModelBudget{BaseCompletionTokens: 14400}.resolved()
	if resolved.BaseCompletionTokens != 14400 {
		t.Errorf("base_completion_tokens = %d, want 14400", resolved.BaseCompletionTokens)
	}
	if resolved.ToolRounds != maxToolRounds {
		t.Errorf("tool_rounds = %d, want the packaged %d",
			resolved.ToolRounds, maxToolRounds)
	}
}

// A ProxyClient built without a budget is what every test and the evaluation
// runner construct, so the zero value has to be the default rather than zero.
func TestAProxyClientWithNoBudgetUsesTheDefaults(t *testing.T) {
	t.Parallel()
	if got := (ProxyClient{}).budget().ToolRounds; got != maxToolRounds {
		t.Errorf("tool rounds = %d, want the packaged %d", got, maxToolRounds)
	}
	if got := (ProxyClient{}).budget().BaseCompletionTokens; got != baseCompletionTokens {
		t.Errorf("completion budget = %d, want the packaged %d", got, baseCompletionTokens)
	}
}

// Every field is a ceiling, so a negative one would spend without bound or
// refuse everything. Neither is a thing a definition should be able to say.
func TestANegativeBudgetFieldIsRefused(t *testing.T) {
	t.Parallel()
	for _, budget := range []ModelBudget{
		{ToolRounds: -1},
		{BaseCompletionTokens: -1},
		{ToolResultBytes: -1},
	} {
		if err := budget.validate(); err == nil {
			t.Errorf("%+v was accepted", budget)
		}
	}
}

// The shipped definitions, because the point of the change is that these two
// differ. Echo runs a 35B model on the daily driver and must not be raised.
func TestTheShippedDefinitionsDoNotShareACeiling(t *testing.T) {
	t.Parallel()
	echo, err := LoadDefinition(filepath.Join("..", "..", "agents", "echo", "definition.yaml"))
	if err != nil {
		t.Fatalf("load the Echo definition: %v", err)
	}
	deep, err := LoadDefinition(filepath.Join("testdata", "social-profile.definition.yaml"))
	if err != nil {
		t.Fatalf("load the Deep definition: %v", err)
	}

	// reflect.DeepEqual since #635 gave the budget a map field. The assertion
	// is unchanged: Echo names nothing and inherits every packaged default.
	if !reflect.DeepEqual(echo.ModelBudget, ModelBudget{}) {
		t.Errorf("Echo names a budget %+v, and its route is the tower",
			echo.ModelBudget)
	}
	if echo.ModelBudget.resolved().BaseCompletionTokens != baseCompletionTokens {
		t.Error("Echo's completion budget moved off the packaged default")
	}
	if deep.ModelBudget.resolved().BaseCompletionTokens <= baseCompletionTokens {
		t.Errorf("Deep's completion budget is %d, which is not a raise",
			deep.ModelBudget.resolved().BaseCompletionTokens)
	}
}

// A definition carrying a malformed budget is refused at load rather than
// producing a turn that spends what it should not.
func TestAMalformedBudgetIsRefusedAtLoad(t *testing.T) {
	t.Parallel()
	body := validDefinition + `model_budget:
  tool_rounds: -3
`
	if _, err := LoadDefinition(writeDefinition(t, body)); err == nil {
		t.Fatal("a definition with a negative ceiling loaded")
	}
}

// A deployed definition may still name the retired ladder fields, and refusing
// it at load would stop the service starting on a rollout of this change.
func TestARetiredLadderFieldStillLoadsAndIsIgnored(t *testing.T) {
	t.Parallel()
	body := validDefinition + `model_budget:
  base_completion_tokens: 2400
  max_completion_tokens: 9600
  budget_raises: 2
`
	definition, err := LoadDefinition(writeDefinition(t, body))
	if err != nil {
		t.Fatalf("a definition naming the retired fields was refused: %v", err)
	}
	if got := definition.ModelBudget.resolved().BaseCompletionTokens; got != 2400 {
		t.Errorf("base_completion_tokens = %d, want 2400", got)
	}
}
