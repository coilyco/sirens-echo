package community

import "testing"

func TestBareTimestampsUnwrapsOnlyALoneTag(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]struct{ in, out string }{
		"inline":          {"Raid at `<t:1766000000:F>`.", "Raid at <t:1766000000:F>."},
		"two inline":      {"`<t:1:t>` to `<t:2:R>`", "<t:1:t> to <t:2:R>"},
		"no style":        {"`<t:1>`", "<t:1>"},
		"fenced":          {"Here:\n```\n<t:1:F>\n```\n", "Here:\n<t:1:F>\n"},
		"fenced language": {"```md\n<t:1:F>\n```", "<t:1:F>"},
		"bare":            {"<t:1:F>", "<t:1:F>"},
		"syntax in prose": {"Write `<t:EPOCH:F>`.", "Write `<t:EPOCH:F>`."},
		"span with words": {"`at <t:1:F>`", "`at <t:1:F>`"},
		"fence with text": {"```\nuse `<t:1:F>` here\n```", "```\nuse `<t:1:F>` here\n```"},
		"between fences":  {"```\na\n``` `<t:1>` ```\nb\n```", "```\na\n``` <t:1> ```\nb\n```"},
		"unclosed fence":  {"```\n<t:1:F>", "```\n<t:1:F>"},
		"double ticks":    {"``<t:1:F>``", "``<t:1:F>``"},
	} {
		if got := bareTimestamps(want.in); got != want.out {
			t.Errorf("%s: bareTimestamps(%q) = %q, want %q", name, want.in, got, want.out)
		}
	}
}
