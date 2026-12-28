package community

import (
	"regexp"
	"strings"
)

// checkedObjects pairs what "I checked" names with the reads that could have
// looked at it, matched on stems so "get_stores" names stores (COI-6278).
var checkedObjects = []struct {
	stems []string
	tools []string
}{
	{
		[]string{"store", "price", "trade", "market", "listing", "offer", "stock", "inventory"},
		[]string{"get_stores", "find_trade", "get_trades", "get_market", "price_by_stage", "price_recipe"},
	},
	{[]string{"wiki", "page", "doc", "article", "site", "link"}, []string{"fetch_url"}},
	{[]string{"issue", "ticket", "tracker"}, []string{trackerSearchTool}},
	{[]string{"status", "uptime"}, []string{"get_server_status"}},
}

var checkedSentenceEnd = regexp.MustCompile(`[.!?](?:\s|$)|\n`)

// checkedClaimSupported grounds "I checked X" on a completed read matching X.
// A bare claim takes any read, and an unknown object keeps the old grounds.
func checkedClaimSupported(rest string, executed []ExecutedTool) bool {
	clause := strings.ToLower(rest)
	if end := checkedSentenceEnd.FindStringIndex(clause); end != nil {
		clause = clause[:end[0]]
	}
	if len(clause) > 120 {
		clause = clause[:120]
	}
	named := false
	for _, object := range checkedObjects {
		if !containsAny(clause, object.stems) {
			continue
		}
		named = true
		if !completedRead(executed, object.tools) {
			return false
		}
	}
	return named || (checkedBare(clause) && completedRead(executed, nil))
}

// checkedBare is a claim with no object: it ends, or goes straight to a comma or
// a conjunction.
func checkedBare(clause string) bool {
	clause = strings.TrimSpace(clause)
	if clause == "" || strings.ContainsRune(",;:-", rune(clause[0])) {
		return true
	}
	first, _, _ := strings.Cut(clause, " ")
	return first == "and" || first == "but" || first == "so" || first == "then"
}

func containsAny(text string, stems []string) bool {
	for _, stem := range stems {
		if strings.Contains(text, stem) {
			return true
		}
	}
	return false
}

// completedRead reports a read-only call that did not fail, from the named
// tools or from any when none are named.
func completedRead(executed []ExecutedTool, tools []string) bool {
	for _, tool := range executed {
		if !tool.ReadOnly || tool.Outcome == ToolOutcomeFailed {
			continue
		}
		if len(tools) == 0 || toolIs(tool, tools) {
			return true
		}
	}
	return false
}

func toolIs(tool ExecutedTool, names []string) bool {
	for _, name := range names {
		if tool.Original == name || strings.HasSuffix(tool.Name, "__"+name) {
			return true
		}
	}
	return false
}
