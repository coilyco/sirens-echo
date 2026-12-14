package community

import "strings"

// inventedVersion returns the first release number in a reply that no tool
// result and no supplied context carries. See docs/sirens-echo-grounding.md.
func inventedVersion(
	reply string, suppliedContext string, executed []ExecutedTool,
) (string, bool) {
	if len(executed) == 0 {
		return "", false
	}
	sources := []string{suppliedContext}
	for _, tool := range executed {
		sources = append(sources, tool.Result)
	}
	known := make([]string, 0, len(sources))
	for _, source := range sources {
		known = append(known, versionToken.FindAllString(source, -1)...)
	}
	for _, claimed := range versionToken.FindAllString(reply, -1) {
		if !datedToken(claimed) && !versionKnown(claimed, known) {
			return claimed, true
		}
	}
	return "", false
}

// versionKnown accepts a shortened form, so 0.12.0 is carried by 0.12.0.6.
func versionKnown(claimed string, known []string) bool {
	for _, version := range known {
		if version == claimed || strings.HasPrefix(version, claimed+".") {
			return true
		}
	}
	return false
}

// datedToken is a dotted date, which a reply may reformat from an ISO one.
func datedToken(token string) bool {
	parts := strings.Split(token, ".")
	return len(parts) == 3 && (len(parts[0]) == 4 || len(parts[2]) == 4)
}
