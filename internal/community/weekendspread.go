package community

import (
	"context"
	"fmt"
	"strings"
	"time"
	// The base image may carry no zoneinfo, and the tool is wrong without it.
	_ "time/tzdata"
)

// The Pacific weekend spread (COI-638), docs/sirens-echo-weekend-spread.md.

const (
	weekendSpreadServer = "schedule"
	weekendSpreadTool   = "weekend_spread"
)

// weekendKeycaps number the slots, one continuous run across the whole weekend.
var weekendKeycaps = []string{"0️⃣", "1️⃣", "2️⃣", "3️⃣", "4️⃣", "5️⃣", "6️⃣", "7️⃣", "8️⃣", "9️⃣"}

// WeekendSpreadProvider renders the spread in process: it needs no network and no state.
type WeekendSpreadProvider struct{}

func (p *WeekendSpreadProvider) Open(context.Context) (ToolSession, error) {
	return &weekendSpreadSession{}, nil
}

type weekendSpreadSession struct{}

func (s *weekendSpreadSession) Close() error                   { return nil }
func (s *weekendSpreadSession) Grounding() []GroundingDocument { return nil }
func (s *weekendSpreadSession) Guidance() []ServerGuidance     { return nil }
func (s *weekendSpreadSession) Unavailable() []string          { return nil }

func (s *weekendSpreadSession) Tools() []ToolDefinition {
	return []ToolDefinition{{
		Name:     weekendSpreadTool,
		Original: weekendSpreadTool,
		Server:   weekendSpreadServer,
		ReadOnly: true,
		Description: "Render the Pacific Friday to Sunday scheduling spread: bold day headers and " +
			"one numbered line per slot, each a Discord timestamp. Paste the result into the reply " +
			"exactly as returned, outside any code block, so every reader sees their own local time. " +
			"Give the Friday's date. Every other value defaults to the usual spread: Friday 18:00 " +
			"for 2 slots, Saturday and Sunday 14:00 for 4 slots each, every 2 hours.",
		InputSchema: scratchObjectSchema(map[string]any{
			"friday": scratchStringProperty("The Friday's date as YYYY-MM-DD, in Pacific time."),
			"friday_start_hour": scratchIntegerProperty(
				"Hour of Friday's first slot, 0 to 23 Pacific. Default 18."),
			"weekend_start_hour": scratchIntegerProperty(
				"Hour of Saturday's and Sunday's first slot, 0 to 23 Pacific. Default 14."),
			"friday_slots":   scratchIntegerProperty("Slots on Friday. Default 2."),
			"saturday_slots": scratchIntegerProperty("Slots on Saturday. Default 4."),
			"sunday_slots":   scratchIntegerProperty("Slots on Sunday. Default 4."),
			"cadence_hours": scratchIntegerProperty(
				"Hours between slots within a day. Default 2."),
		}, []string{"friday"}),
	}}
}

func (s *weekendSpreadSession) Call(
	_ context.Context,
	name string,
	arguments map[string]any,
) (ToolResult, error) {
	if name != weekendSpreadTool {
		return ToolResult{}, fmt.Errorf("model requested unavailable schedule tool %q", name)
	}
	text, err := renderWeekendSpread(arguments)
	if err != nil {
		return scratchRefusal("%s", err.Error())
	}
	return ToolResult{Text: text}, nil
}

// weekendInt reads an optional integer, so an absent key is the default and a
// present zero is a real zero (a day with no slots).
func weekendInt(arguments map[string]any, key string, fallback int) int {
	if _, ok := arguments[key]; !ok {
		return fallback
	}
	return scratchIntArg(arguments, key)
}

// renderWeekendSpread converts each slot from Pacific wall-clock hours, so a daylight
// saving week keeps its hours. Numbering never resets across days.
func renderWeekendSpread(arguments map[string]any) (string, error) {
	pacific, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		return "", fmt.Errorf("the Pacific time zone is unavailable: %v", err)
	}
	given := strings.TrimSpace(scratchStringArg(arguments, "friday"))
	friday, err := time.ParseInLocation("2006-01-02", given, pacific)
	if err != nil {
		return "", fmt.Errorf("friday must be a date like 2026-08-28, got %q", given)
	}
	if friday.Weekday() != time.Friday {
		return "", fmt.Errorf("%s is a %s, so give the date of the Friday", given, friday.Weekday())
	}
	fridayStart := weekendInt(arguments, "friday_start_hour", 18)
	weekendStart := weekendInt(arguments, "weekend_start_hour", 14)
	cadence := weekendInt(arguments, "cadence_hours", 2)
	days := []struct {
		name  string
		start int
		slots int
	}{
		{"Friday", fridayStart, weekendInt(arguments, "friday_slots", 2)},
		{"Saturday", weekendStart, weekendInt(arguments, "saturday_slots", 4)},
		{"Sunday", weekendStart, weekendInt(arguments, "sunday_slots", 4)},
	}
	if cadence < 1 || cadence > 12 {
		return "", fmt.Errorf("cadence_hours must be 1 to 12, got %d", cadence)
	}
	total := 0
	for _, day := range days {
		if day.slots < 0 {
			return "", fmt.Errorf("%s has %d slots, which cannot be negative", day.name, day.slots)
		}
		if day.start < 0 || day.start > 23 {
			return "", fmt.Errorf("%s starts at hour %d, which is not 0 to 23", day.name, day.start)
		}
		if day.slots > 0 && day.start+(day.slots-1)*cadence > 23 {
			return "", fmt.Errorf("%s runs past midnight: %d slots every %d hours from %d:00",
				day.name, day.slots, cadence, day.start)
		}
		total += day.slots
	}
	if total == 0 {
		return "", fmt.Errorf("every day has zero slots")
	}
	if total > len(weekendKeycaps) {
		return "", fmt.Errorf("%d slots is more than the %d keycaps numbered 0 to %d",
			total, len(weekendKeycaps), len(weekendKeycaps)-1)
	}
	var out strings.Builder
	number := 0
	for index, day := range days {
		if day.slots == 0 {
			continue
		}
		if out.Len() > 0 {
			out.WriteString("\n")
		}
		fmt.Fprintf(&out, "**%s**\n\n", day.name)
		date := friday.AddDate(0, 0, index)
		for slot := 0; slot < day.slots; slot++ {
			at := time.Date(date.Year(), date.Month(), date.Day(), day.start+slot*cadence, 0, 0, 0, pacific)
			fmt.Fprintf(&out, "- %s <t:%d:F>\n", weekendKeycaps[number], at.Unix())
			number++
		}
	}
	return strings.TrimRight(out.String(), "\n"), nil
}
