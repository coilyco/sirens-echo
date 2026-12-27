package community

import (
	"context"
	"strings"
	"testing"
)

func weekendSpread(t *testing.T, arguments map[string]any) ToolResult {
	t.Helper()
	session, err := (&WeekendSpreadProvider{}).Open(context.Background())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	result, err := session.Call(context.Background(), weekendSpreadTool, arguments)
	if err != nil {
		t.Fatalf("Call(%v): %v", arguments, err)
	}
	return result
}

// The week of Friday 2026-10-30 crosses the fall-back at 02:00 on Sunday 2026-11-01.
// Expected instants came from zoneinfo separately, not from this tool.
func TestTheSpreadKeepsItsHoursAcrossAFallBackWeek(t *testing.T) {
	t.Parallel()
	want := strings.Join([]string{
		"**Friday**",
		"",
		"- 0️⃣ <t:1793408400:F>",
		"- 1️⃣ <t:1793415600:F>",
		"",
		"**Saturday**",
		"",
		"- 2️⃣ <t:1793480400:F>",
		"- 3️⃣ <t:1793487600:F>",
		"- 4️⃣ <t:1793494800:F>",
		"- 5️⃣ <t:1793502000:F>",
		"",
		"**Sunday**",
		"",
		"- 6️⃣ <t:1793570400:F>",
		"- 7️⃣ <t:1793577600:F>",
		"- 8️⃣ <t:1793584800:F>",
		"- 9️⃣ <t:1793592000:F>",
	}, "\n")
	got := weekendSpread(t, map[string]any{"friday": "2026-10-30"})
	if got.IsError || got.Text != want {
		t.Fatalf("spread =\n%s\nwant\n%s", got.Text, want)
	}
	// Saturday 14:00 PDT plus a day is Sunday 13:00 PST, so a day of seconds is wrong.
	if 1793480400+24*3600 == 1793570400 {
		t.Fatal("the fixture does not cross the daylight saving change")
	}
}

// The spring-forward week runs the other way: Sunday 2027-03-14 starts at 02:00.
func TestTheSpreadKeepsItsHoursAcrossASpringForwardWeek(t *testing.T) {
	t.Parallel()
	got := weekendSpread(t, map[string]any{"friday": "2027-03-12"}).Text
	for _, line := range []string{
		"- 0️⃣ <t:1804903200:F>", "- 5️⃣ <t:1804996800:F>", "- 6️⃣ <t:1805058000:F>", "- 9️⃣ <t:1805079600:F>",
	} {
		if !strings.Contains(got, line) {
			t.Errorf("missing %q in\n%s", line, got)
		}
	}
}

// The agreed example from the tracker record, week of Friday 2026-08-28.
func TestTheSpreadReproducesTheAgreedExample(t *testing.T) {
	t.Parallel()
	got := weekendSpread(t, map[string]any{"friday": "2026-08-28"}).Text
	var stamps []string
	for _, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(line, "- ") {
			stamps = append(stamps, line[strings.Index(line, "<t:"):])
		}
	}
	want := []string{
		"<t:1787965200:F>", "<t:1787972400:F>", "<t:1788037200:F>", "<t:1788044400:F>",
		"<t:1788051600:F>", "<t:1788058800:F>", "<t:1788123600:F>", "<t:1788130800:F>",
		"<t:1788138000:F>", "<t:1788145200:F>",
	}
	if strings.Join(stamps, " ") != strings.Join(want, " ") {
		t.Errorf("stamps = %v", stamps)
	}
	if strings.Contains(got, "`") {
		t.Error("a timestamp sits inside a code span, which Discord does not render")
	}
}

// Parameters move the spread, and the numbering stays one run from zero.
func TestAParameterisedSpreadNumbersContinuouslyAndSkipsAnEmptyDay(t *testing.T) {
	t.Parallel()
	got := weekendSpread(t, map[string]any{
		"friday": "2026-08-28", "friday_slots": 0, "saturday_slots": 3, "sunday_slots": 2,
		"weekend_start_hour": 10, "cadence_hours": 4,
	}).Text
	if strings.Contains(got, "Friday") {
		t.Errorf("a day with no slots has a header:\n%s", got)
	}
	for _, keycap := range []string{"0️⃣", "1️⃣", "2️⃣", "3️⃣", "4️⃣"} {
		if strings.Count(got, keycap) != 1 {
			t.Errorf("keycap %s count != 1 in\n%s", keycap, got)
		}
	}
	if strings.Contains(got, "5️⃣") {
		t.Errorf("more slots than asked for:\n%s", got)
	}
}

// A refusal is a readable result the model can correct, not a failed turn.
func TestTheSpreadRefusesWhatItCannotRender(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		arguments map[string]any
		wants     string
	}{
		"no date":       {map[string]any{}, "friday must be a date"},
		"not a date":    {map[string]any{"friday": "next week"}, "friday must be a date"},
		"not a friday":  {map[string]any{"friday": "2026-08-29"}, "is a Saturday"},
		"past midnight": {map[string]any{"friday": "2026-08-28", "friday_start_hour": 22}, "runs past midnight"},
		"bad cadence":   {map[string]any{"friday": "2026-08-28", "cadence_hours": 0}, "cadence_hours"},
		"too many":      {map[string]any{"friday": "2026-08-28", "saturday_slots": 5}, "more than the 10 keycaps"},
		"no slots": {map[string]any{
			"friday": "2026-08-28", "friday_slots": 0, "saturday_slots": 0, "sunday_slots": 0,
		}, "zero slots"},
	} {
		result := weekendSpread(t, testCase.arguments)
		if !result.IsError || !strings.Contains(result.Text, testCase.wants) {
			t.Errorf("%s: got %q, want an error holding %q", name, result.Text, testCase.wants)
		}
	}
}

func TestAnUnknownScheduleToolIsAnError(t *testing.T) {
	t.Parallel()
	session, err := (&WeekendSpreadProvider{}).Open(context.Background())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := session.Call(context.Background(), "calendar", nil); err == nil {
		t.Error("an unserved tool name was accepted")
	}
}

func TestTheSpreadOffersOneToolAndNoReferenceMaterial(t *testing.T) {
	t.Parallel()
	session, err := (&WeekendSpreadProvider{}).Open(context.Background())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	tools := session.Tools()
	if len(tools) != 1 || tools[0].Name != weekendSpreadTool || tools[0].Server != weekendSpreadServer {
		t.Fatalf("tools = %#v", tools)
	}
	if len(session.Grounding()) != 0 || len(session.Guidance()) != 0 {
		t.Error("the schedule tool volunteers reference material")
	}
}
