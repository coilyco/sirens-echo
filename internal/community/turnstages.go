package community

import (
	"errors"
	"strings"
)

// A rejected reply was attributable to the model rather than to the check that
// refused it. See docs/sirens-echo-turn-stages.md.

// The reply checks, named so a refusal says which one refused. These are metric
// and attribute values, so the set is closed and the spelling is stable.
const (
	replyCheckNone           = "none"
	replyCheckParse          = "parse"
	replyCheckToolCallMarkup = "tool_call_markup"
	replyCheckToolState      = "tool_state_wording"
	replyCheckResultEcho     = "tool_result_echo"
	replyCheckRepeatedLine   = "repeated_line"
	replyCheckToolCallLine   = "tool_call_line"
	replyCheckInvocation     = "invocation_marker"
	replyCheckGrounding      = "grounding"
	replyCheckSelfAttributed = "self_attributed_claim"
	replyCheckIdentifiers    = "identifier_disclosure"
	replyCheckIdentityClaim  = "identity_claim"
	replyCheckResponseStyle  = "response_style"
)

// qualityChecks are the rules about how an answer reads. A quality refusal is
// recorded and the reply still ships.
var qualityChecks = map[string]bool{
	replyCheckResponseStyle:  true,
	replyCheckToolCallMarkup: true,
}

// checkGates reports a refusal that must not reach a member. Unlisted gates, so
// a new rule fails closed rather than shipping.
func checkGates(check string) bool { return !qualityChecks[check] }

// The grounding rules. The family covers eight independent checks, so its slug
// narrowed nothing. See docs/sirens-echo-grounding.md.
const (
	replyCheckInventedChannel = replyCheckGrounding + ".invented_channel"
	replyCheckInventedVersion = replyCheckGrounding + ".invented_version"
	replyCheckClaimedAction   = replyCheckGrounding + ".claimed_action"
	replyCheckTrackerAction   = replyCheckGrounding + ".tracker_action"
	replyCheckContinuingWork  = replyCheckGrounding + ".continuing_work"
	replyCheckAbsentMechanic  = replyCheckGrounding + ".absent_mechanic"
	replyCheckCategoryAbsence = replyCheckGrounding + ".category_absence"
	replyCheckPartialList     = replyCheckGrounding + ".partial_list"
	replyCheckPhantomStore    = replyCheckGrounding + ".phantom_store"
	replyCheckPresentMechanic = replyCheckGrounding + ".present_mechanic"
	replyCheckSuperlative     = replyCheckGrounding + ".superlative"
	replyCheckRateClaim       = replyCheckGrounding + ".rate_claim"
	replyCheckUnfetchedSource = replyCheckGrounding + ".unfetched_source"
	// replyCheckSuperlativeUnsourced has no count to retry for: a truncated read lost it.
	replyCheckSuperlativeUnsourced = replyCheckGrounding + ".superlative_unsourced"
)

// checkRefusal is a refusal that names the rule behind it. Ordinary errors stay
// ordinary errors: a validator with one rule has nothing to add to its family.
type checkRefusal struct {
	rule   string
	reason string
}

func (r checkRefusal) Error() string { return r.reason }

// refusedBy resolves the attribute value for a refusal, falling back to the
// family when the validator declares no rule of its own.
func refusedBy(family string, err error) string {
	var refusal checkRefusal
	if errors.As(err, &refusal) && refusal.rule != "" {
		return refusal.rule
	}
	return family
}

// refusedReply is a refusal that carries the check behind it, so a caller that
// only sees the error can still say which check refused (COI-6248).
type refusedReply struct {
	check string
	err   error
}

func (r refusedReply) Error() string { return r.err.Error() }
func (r refusedReply) Unwrap() error { return r.err }

// repairableReplyChecks is runReplyChecks as the completion layer's repair loop
// consumes it. The error keeps its text and its type, and gains the check.
func (a *Agent) repairableReplyChecks(
	reply string,
	prompt TurnPrompt,
	executed []ExecutedTool,
) error {
	_, check, err := a.runReplyChecks(reply, prompt, CompletionResult{ToolCalls: executed})
	if err != nil {
		return refusedReply{check: check, err: err}
	}
	return nil
}

// runReplyChecks runs the checks in order and reports which one refused. The
// order is the contract, so this is a slice rather than a chain of conditions.
func (a *Agent) runReplyChecks(
	reply string,
	prompt TurnPrompt,
	result CompletionResult,
) (string, string, error) {
	prompt = prompt.WithReference(result.Reference)
	checks := []struct {
		name string
		run  func() error
	}{
		// Nothing else between the model and the member sees this, and a member
		// reads it verbatim. See docs/sirens-echo-config.md.
		{replyCheckToolCallMarkup, func() error { return ValidateNoToolCallMarkup(reply) }},
		// Gates, since a member reading the harness's metering is a leak, not a style.
		{replyCheckToolState, func() error { return ValidateNoToolStateWording(reply) }},
		{replyCheckResultEcho, func() error { return ValidateNoToolResultEcho(reply) }},
		{replyCheckGrounding, func() error {
			if err := validateGroundingAs(reply, prompt.Supplied(), a.cfg.SourceAliases, result.ToolCalls); err != nil {
				return err
			}
			return phantomStoreRefusal(reply, prompt.Message+" "+prompt.Context, result.ToolCalls)
		}},
		{replyCheckSelfAttributed, func() error {
			return ValidateSelfAttributedClaim(
				reply, a.cfg.Definition.Identity,
				a.cfg.Definition.SelfAliases, result.ToolCalls...)
		}},
		// Output values are enumerable where input framings are not, so this is
		// the check that does not depend on anticipating the framing.
		{replyCheckIdentifiers, func() error { return a.identifiers.Validate(reply) }},
		// Bound for every style. Not being mistaken for a human is a safety
		// property, not a voice preference.
		{replyCheckIdentityClaim, func() error {
			return ValidateIdentityClaim(reply, a.cfg.Principal)
		}},
		{replyCheckResponseStyle, func() error {
			return validateResponseStyleWithin(a.cfg.Definition.ResponseStyle, reply, result.ToolCalls)
		}},
	}
	for _, check := range checks {
		if err := check.run(); err != nil {
			return reply, refusedBy(check.name, err), err
		}
	}
	return reply, replyCheckNone, nil
}

// groundingRetryRefusal is a refusal a tool result can still cure. A mechanic
// claim is retried only before any tool ran, a category claim after one filter.
func groundingRetryRefusal(err error, executed []ExecutedTool) bool {
	var refusal checkRefusal
	if !errors.As(err, &refusal) {
		return false
	}
	switch refusal.rule {
	case replyCheckAbsentMechanic, replyCheckPresentMechanic, replyCheckRateClaim:
		return len(executed) == 0
	case replyCheckCategoryAbsence, replyCheckSuperlative, replyCheckPartialList, replyCheckPhantomStore:
		return true
	}
	return false
}

// groundingRetryPrompt asks for a tool result before the claim, because a
// repair round carries no tools and could only reword it.
func groundingRetryPrompt(refused error) string {
	var refusal checkRefusal
	if errors.As(refused, &refusal) && refusal.rule == replyCheckCategoryAbsence {
		return "The reply says a category is absent or complete, but the only stock read was one " +
			"find_trade filtered by an item name, which matches names and not categories. Call " +
			"find_trade for concrete item names, or with store set to a store from the results, " +
			"then answer from those. If you cannot, say what the one filter could not show."
	}
	if errors.As(refused, &refusal) && refusal.rule == replyCheckPartialList {
		return "The reply says part of the list is not shown (" + refused.Error() + "). The result " +
			"was whole, so answer from all of it: list every item asked for, one per line."
	}
	if errors.As(refused, &refusal) && refusal.rule == replyCheckPhantomStore &&
		blamedInput(refused) {
		return "The reply blames the member's spelling (" + refused.Error() + "), but the shelf " +
			"read is the store they wrote. Answer from the shelf and do not suggest they typed it wrong."
	}
	if errors.As(refused, &refusal) && refusal.rule == replyCheckPhantomStore {
		return "The reply says a store does not exist (" + refused.Error() + "), but a shelf was read " +
			"and the member named a different store. Answer for the store in the member's own words, " +
			"and say nothing about a name they did not write."
	}
	if errors.As(refused, &refusal) && refusal.rule == replyCheckSuperlative &&
		strings.HasPrefix(refusal.reason, crossCurrencyReason) {
		return "The reply names one cheapest item across a shelf priced in more than one currency (" +
			refused.Error() + "). Keep the rest of the reply exactly as it is, every item line included, " +
			"and replace only the cheapest sentence with the cheapest per currency, each named with its " +
			"currency. Invent no exchange rate."
	}
	if errors.As(refused, &refusal) && refusal.rule == replyCheckSuperlative {
		return "The reply makes a cheapest, most, highest or largest claim the tool results do not " +
			"back (" + refused.Error() + "). Read the field that answers it: byStore for the most items, " +
			"the lowest price row for cheapest, atStoreQuantity for stock at a store. Call find_trade " +
			"again if that field was not read. If it still does not show it, drop the claim."
	}
	if errors.As(refused, &refusal) && refusal.rule == replyCheckRateClaim {
		return "The reply states a rate or percent that no tool result names (" + refused.Error() +
			"). Call a tool that could confirm it, such as a wiki fetch, then answer from the result. " +
			"If no tool can, say the figure could not be checked and give no figure."
	}
	return "No tool result backs the claim about a game mechanic (" + refused.Error() +
		"). Call a tool that could confirm it, then answer from the result. " +
		"If no tool can, say that it could not be checked, and say nothing about whether it exists."
}
