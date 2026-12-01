package gamedata_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"aerobot/internal/gamedata"

	_ "modernc.org/sqlite"
)

func buildTestDatabase(t *testing.T, scripts ...string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "test.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("failed to open test database: %v", err)
	}
	defer db.Close()

	for _, script := range scripts {
		data, err := os.ReadFile(filepath.Join("..", "..", "mocks", script))
		if err != nil {
			t.Fatalf("failed to read %s: %v", script, err)
		}
		if _, err := db.Exec(string(data)); err != nil {
			t.Fatalf("failed to execute %s: %v", script, err)
		}
	}

	return path
}

func TestParseLookupFilters(t *testing.T) {
	filter, err := gamedata.ParseLookupFilters(`user.Steve,Alex action.break_block,place_block "include.minecraft:diamond_ore,stone" radius.50 time.2h world.overworld`)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}

	if len(filter.Users) != 2 || filter.Users[0] != "Steve" || filter.Users[1] != "Alex" {
		t.Errorf("unexpected users: %v", filter.Users)
	}
	if len(filter.Actions) != 2 || filter.Actions[0] != "break_block" {
		t.Errorf("unexpected actions: %v", filter.Actions)
	}
	if len(filter.Include) != 2 || filter.Include[0] != "diamond_ore" || filter.Include[1] != "stone" {
		t.Errorf("unexpected include values: %v", filter.Include)
	}
	if !filter.UseRadius || filter.Radius != 50 {
		t.Errorf("unexpected radius: %v %v", filter.UseRadius, filter.Radius)
	}
	if !filter.HasSince {
		t.Error("expected time filter to be set")
	}
	if filter.World != "overworld" {
		t.Errorf("unexpected world: %q", filter.World)
	}

	if _, err := gamedata.ParseLookupFilters("include.stone exclude.dirt"); err == nil {
		t.Error("expected include+exclude conflict to be rejected")
	}
	if _, err := gamedata.ParseLookupFilters("radius.-1"); err == nil {
		t.Error("expected negative radius to be rejected")
	}
	if _, err := gamedata.ParseLookupFilters("time.7y"); err == nil {
		t.Error("expected unsupported time unit to be rejected")
	}
	if _, err := gamedata.ParseLookupFilters(`user."Steve`); err == nil {
		t.Error("expected unterminated quote to be rejected")
	}
}

func TestGriefLoggerLookup(t *testing.T) {
	path := buildTestDatabase(t, "grieflogger.sql", "grieflogger_testdata.sql")
	db, err := gamedata.OpenGriefLogger(path)
	if err != nil {
		t.Fatalf("failed to open GriefLogger database: %v", err)
	}
	defer db.Close()

	t.Run("user filter", func(t *testing.T) {
		result, err := db.Lookup(gamedata.LookupFilter{Users: []string{"Griefer42"}}, 1, 100)
		if err != nil {
			t.Fatalf("lookup failed: %v", err)
		}
		if result.Total == 0 {
			t.Fatal("expected Griefer42 events")
		}
		for _, entry := range result.Entries {
			if entry.User != "Griefer42" {
				t.Errorf("unexpected user %q", entry.User)
			}
		}
	})

	t.Run("old username resolves", func(t *testing.T) {
		result, err := db.Lookup(gamedata.LookupFilter{Users: []string{"Steve_Old"}}, 1, 100)
		if err != nil {
			t.Fatalf("lookup failed: %v", err)
		}
		if result.Total == 0 {
			t.Fatal("expected events for Steve's old username")
		}
		for _, entry := range result.Entries {
			if entry.User != "Steve" {
				t.Errorf("expected old username to resolve to Steve, got %q", entry.User)
			}
		}
	})

	t.Run("action include and radius", func(t *testing.T) {
		result, err := db.Lookup(gamedata.LookupFilter{
			Actions:   []string{"break_block"},
			Include:   []string{"diamond_ore"},
			UseRadius: true,
			Radius:    5,
			CenterX:   105,
			CenterY:   12,
			CenterZ:   -48,
		}, 1, 100)
		if err != nil {
			t.Fatalf("lookup failed: %v", err)
		}
		if result.Total != 2 {
			t.Fatalf("expected 2 diamond_ore break events near the mine, got %d", result.Total)
		}
		for _, entry := range result.Entries {
			if entry.Action != "break_block" || entry.Target != "diamond_ore" {
				t.Errorf("unexpected entry: %+v", entry)
			}
		}
	})

	t.Run("automatic ticket filter", func(t *testing.T) {
		result, err := db.Lookup(gamedata.LookupFilter{
			Actions:   []string{"break_block", "remove_item"},
			UseRadius: true,
			Radius:    5,
			CenterX:   104,
			CenterY:   12,
			CenterZ:   -47,
		}, 1, 500)
		if err != nil {
			t.Fatalf("lookup failed: %v", err)
		}
		if result.Total != 5 {
			t.Fatalf("expected 5 grief events near the stolen chest, got %d", result.Total)
		}
		for _, entry := range result.Entries {
			if entry.Action != "break_block" && entry.Action != "remove_item" {
				t.Errorf("unexpected action: %q", entry.Action)
			}
		}
	})

	t.Run("time filter", func(t *testing.T) {
		filter, err := gamedata.ParseLookupFilters("time.1h")
		if err != nil {
			t.Fatalf("failed to parse time filter: %v", err)
		}
		result, err := db.Lookup(filter, 1, 100)
		if err != nil {
			t.Fatalf("lookup failed: %v", err)
		}
		if result.Total == 0 {
			t.Fatal("expected recent events in the last hour")
		}
		for _, entry := range result.Entries {
			if entry.Time.Before(filter.Since) {
				t.Errorf("entry outside time filter: %s", entry.Time)
			}
		}
	})

	t.Run("world filter", func(t *testing.T) {
		result, err := db.Lookup(gamedata.LookupFilter{World: "the_nether"}, 1, 100)
		if err != nil {
			t.Fatalf("lookup failed: %v", err)
		}
		if result.Total != 1 {
			t.Fatalf("expected one nether event, got %d", result.Total)
		}
		if result.Entries[0].Level != "minecraft:the_nether" {
			t.Errorf("unexpected level: %q", result.Entries[0].Level)
		}
	})

	t.Run("unknown user", func(t *testing.T) {
		result, err := db.Lookup(gamedata.LookupFilter{Users: []string{"NobodyHere"}}, 1, 100)
		if err != nil {
			t.Fatalf("lookup failed: %v", err)
		}
		if result.Total != 0 || len(result.Entries) != 0 {
			t.Errorf("expected no results, got %d", result.Total)
		}
	})
}

func TestLibertyBansHistory(t *testing.T) {
	path := buildTestDatabase(t, "libertybans_sqlite.sql", "libertybans_testdata.sql")
	db, err := gamedata.OpenLibertyBans(path)
	if err != nil {
		t.Fatalf("failed to open LibertyBans database: %v", err)
	}
	defer db.Close()

	t.Run("history by current name", func(t *testing.T) {
		result, err := db.PlayerHistory("Steve", 1, 100)
		if err != nil {
			t.Fatalf("history failed: %v", err)
		}
		if !result.Found {
			t.Fatal("expected Steve to be found")
		}
		if result.PlayerUUID != "8667ba71-b85a-4004-af54-457a9734eed7" {
			t.Errorf("unexpected UUID: %q", result.PlayerUUID)
		}
		if result.Total != 7 {
			t.Fatalf("expected 7 punishments for Steve, got %d", result.Total)
		}

		types := make(map[string]int)
		var hasActivePermanentBan bool
		for _, punishment := range result.Punishments {
			types[punishment.TypeName]++
			if punishment.Operator == "" {
				t.Error("expected operator name to be resolved")
			}
			if punishment.ID == 2006 && punishment.Active && punishment.Permanent && punishment.TypeName == "BAN" {
				hasActivePermanentBan = true
			}
		}
		for _, want := range []string{"BAN", "MUTE", "WARN", "KICK"} {
			if types[want] == 0 {
				t.Errorf("expected at least one %s", want)
			}
		}
		if !hasActivePermanentBan {
			t.Error("expected punishment 2006 to be an active permanent ban")
		}
	})

	t.Run("history by old name", func(t *testing.T) {
		result, err := db.PlayerHistory("xXGrieferXx", 1, 100)
		if err != nil {
			t.Fatalf("history failed: %v", err)
		}
		if !result.Found || result.Total != 6 {
			t.Fatalf("expected Griefer42's 6 punishments via old name, got found=%v total=%d", result.Found, result.Total)
		}
	})

	t.Run("pagination", func(t *testing.T) {
		result, err := db.PlayerHistory("Steve", 1, 3)
		if err != nil {
			t.Fatalf("history failed: %v", err)
		}
		if len(result.Punishments) != 3 {
			t.Fatalf("expected 3 punishments on page 1, got %d", len(result.Punishments))
		}
		if result.Page != 1 {
			t.Errorf("expected page 1, got %d", result.Page)
		}

		lastPage, err := db.PlayerHistory("Steve", 99, 3)
		if err != nil {
			t.Fatalf("history failed: %v", err)
		}
		if lastPage.Page != 3 {
			t.Errorf("expected page to be clamped to 3, got %d", lastPage.Page)
		}
		if len(lastPage.Punishments) != 1 {
			t.Errorf("expected 1 punishment on last page, got %d", len(lastPage.Punishments))
		}
	})

	t.Run("unknown player", func(t *testing.T) {
		result, err := db.PlayerHistory("NoSuchPlayer", 1, 10)
		if err != nil {
			t.Fatalf("history failed: %v", err)
		}
		if result.Found || result.Total != 0 {
			t.Errorf("expected unknown player, got found=%v total=%d", result.Found, result.Total)
		}
	})
}
