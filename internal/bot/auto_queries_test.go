package bot

import (
	"strings"
	"testing"
	"time"

	"aerobot/internal/gamedata"
	"aerobot/internal/models"
)

func TestParseCoordinateTriplet(t *testing.T) {
	tests := []struct {
		name  string
		input string
		x     int
		y     int
		z     int
		ok    bool
	}{
		{name: "labelled integers", input: "X: 1024, Y: -300, Z: 512", x: 1024, y: -300, z: 512, ok: true},
		{name: "decimals floor to block", input: "100.9 64.1 -50.2", x: 100, y: 64, z: -51, ok: true},
		{name: "too few", input: "100 64", ok: false},
		{name: "too many", input: "100 64 -50 999", ok: false},
		{name: "no numbers", input: "somewhere near spawn", ok: false},
		{name: "empty", input: "", ok: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			x, y, z, ok := parseCoordinateTriplet(test.input)
			if ok != test.ok {
				t.Fatalf("expected ok=%v, got %v", test.ok, ok)
			}
			if !test.ok {
				return
			}
			if x != test.x || y != test.y || z != test.z {
				t.Errorf("expected (%d, %d, %d), got (%d, %d, %d)", test.x, test.y, test.z, x, y, z)
			}
		})
	}
}

func TestAutomaticGriefLookupFilter(t *testing.T) {
	filter := automaticGriefLookupFilter(100, 64, -50)

	if !filter.UseRadius || filter.Radius != automaticGriefLookupRadius {
		t.Errorf("expected radius %d, got use=%v radius=%v", automaticGriefLookupRadius, filter.UseRadius, filter.Radius)
	}
	if filter.CenterX != 100 || filter.CenterY != 64 || filter.CenterZ != -50 {
		t.Errorf("unexpected center: %d, %d, %d", filter.CenterX, filter.CenterY, filter.CenterZ)
	}
	if len(filter.Actions) != 2 || filter.Actions[0] != "break_block" || filter.Actions[1] != "remove_item" {
		t.Errorf("unexpected actions: %v", filter.Actions)
	}
}

func TestGriefingValidationRequiresThreeCoordinates(t *testing.T) {
	values := ticketModalValues{
		nickname:        "Steve",
		category:        string(models.CategoryGriefing),
		categoryDetails: "100 64",
	}
	if message := values.validationError(); message == "" {
		t.Fatal("expected invalid coordinate count to be rejected")
	}

	values.categoryDetails = "100 64 -50"
	if message := values.validationError(); message != "" {
		t.Fatalf("expected valid coordinates to pass, got %q", message)
	}
}

func TestBuildGriefLookupReport(t *testing.T) {
	ticket := &models.Ticket{
		ID:             42,
		ChannelID:      "chan-42",
		IngameNickname: "Griefer42",
		Category:       string(models.CategoryGriefing),
	}

	result := &gamedata.LookupResult{
		Total:   2,
		Page:    1,
		PerPage: automaticGriefLookupPerPage,
		Entries: []gamedata.LookupEntry{
			{
				Time:   time.Date(2026, 11, 12, 7, 0, 0, 0, time.UTC),
				User:   "Griefer42",
				Action: "break_block",
				Target: "diamond_ore",
				Amount: 0,
				X:      105,
				Y:      12,
				Z:      -48,
				Level:  "minecraft:overworld",
			},
			{
				Time:   time.Date(2026, 11, 12, 7, 5, 0, 0, time.UTC),
				User:   "Griefer42",
				Action: "remove_item",
				Target: "diamond",
				Amount: 64,
				X:      104,
				Y:      12,
				Z:      -47,
				Level:  "minecraft:overworld",
			},
		},
	}

	report := string(buildGriefLookupReport(ticket, 100, 64, -50, result))
	for _, want := range []string{
		"# GriefLogger Automatic Lookup",
		"- **Ticket:** #42",
		"- **Coordinates:** 100, 64, -50",
		"- **Radius:** 5 blocks",
		"**2 matching event(s).**",
		"Griefer42",
		"break_block",
		"diamond_ore",
		"remove_item",
		"105, 12, -48",
		"64",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("expected report to contain %q:\n%s", want, report)
		}
	}
}

func TestBuildGriefLookupReportNoMatches(t *testing.T) {
	report := string(buildGriefLookupReport(
		&models.Ticket{ID: 1, IngameNickname: "Steve"},
		0, 0, 0,
		&gamedata.LookupResult{Page: 1, PerPage: automaticGriefLookupPerPage},
	))
	if !strings.Contains(report, "No block breaks or item removals were found") {
		t.Errorf("expected no-match message in report:\n%s", report)
	}
}

func TestHistoryPageCount(t *testing.T) {
	if got := historyPageCount(&gamedata.HistoryResult{Total: 9, PerPage: 8}); got != 2 {
		t.Errorf("expected 2 pages, got %d", got)
	}
	if got := historyPageCount(nil); got != 1 {
		t.Errorf("expected 1 page for nil result, got %d", got)
	}
}
