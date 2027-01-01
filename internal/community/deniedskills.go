package community

// DeniedComposedSkills must never reach an agent that answers strangers. The
// committed bundles are held to it by TestCommittedBundlesLoadAndValidate.
var DeniedComposedSkills = map[string]string{
	"kai-career":              "private career context",
	"kai-job-search":          "private job search",
	"tooling-collaboration":   "private collaboration context",
	"coilyco-design-language": "art direction, and low-context: required",
}

// RetiredDeniedSkills left the catalogues, pruned or moved to voice-corpus.
// Still denied, so a revival is refused rather than admitted by an absence.
var RetiredDeniedSkills = map[string]string{
	"kai-bio-surface":            "resume and identity surface, deleted with the composed catalogue (COI-4978)",
	"kapwing-pr-review":          "employer team and domain context, deleted with the composed catalogue (COI-4978)",
	"kai-grill-me":               "private operating context",
	"writing-public-repos":       "names private sibling repositories",
	"personal-preference-social": "an organization cannot own a person's social accounts",
	"tooling-cross-repo-infra":   "fleet mutation surface",
	"kai-linkedin-voice":         "a member's personal channel voice, moved to voice-corpus",
	"kai-linkedin-video":         "a member's personal channel format, moved to voice-corpus",
	"kai-engineering-voice":      "code review and eng-channel posts, moved to voice-corpus",
}

// deniedReason reports why a name is refused, across both halves of the list.
func deniedReason(name string) (string, bool) {
	if reason, ok := DeniedComposedSkills[name]; ok {
		return reason, true
	}
	reason, ok := RetiredDeniedSkills[name]
	return reason, ok
}
