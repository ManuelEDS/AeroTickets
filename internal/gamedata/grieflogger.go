package gamedata

import (
	"database/sql"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// LookupPerPage is the number of log entries shown per /lookup page.
const LookupPerPage = 8

// GriefLogger gives read-only access to a GriefLogger SQLite database.
type GriefLogger struct {
	conn *sql.DB
}

// OpenGriefLogger opens an existing GriefLogger database in read-only mode.
func OpenGriefLogger(path string) (*GriefLogger, error) {
	conn, err := openReadOnly(path)
	if err != nil {
		return nil, err
	}
	return &GriefLogger{conn: conn}, nil
}

// Close releases the underlying database connection.
func (g *GriefLogger) Close() error {
	if g == nil || g.conn == nil {
		return nil
	}
	return g.conn.Close()
}

// LookupFilter mirrors the filters supported by GriefLogger's /gl lookup command.
type LookupFilter struct {
	Users     []string
	Actions   []string
	Include   []string
	Exclude   []string
	Since     time.Time
	HasSince  bool
	World     string
	Radius    float64
	UseRadius bool
	CenterX   int
	CenterY   int
	CenterZ   int
	HasCenter bool
}

// LookupEntry is one normalised row returned by a lookup.
type LookupEntry struct {
	Time   time.Time
	User   string
	Action string
	Target string
	Amount int
	Detail string
	X      int
	Y      int
	Z      int
	Level  string
}

// LookupResult contains a single page of lookup results.
type LookupResult struct {
	Entries []LookupEntry
	Total   int
	Page    int
	PerPage int
}

// ParseLookupFilters parses a GriefLogger-style filter string such as:
//
//	user.Steve action.break_block "include.diamond_ore,stone" radius.50 time.7d
//
// Both "." and ":" are accepted as the separator between a filter and its value.
func ParseLookupFilters(input string) (LookupFilter, error) {
	var filter LookupFilter

	tokens, err := splitFilterTokens(input)
	if err != nil {
		return filter, err
	}
	if len(tokens) == 0 {
		return filter, fmt.Errorf("provide at least one filter, for example: user.Steve radius.50")
	}

	for _, token := range tokens {
		separator := strings.IndexAny(token, ".:")
		if separator <= 0 || separator == len(token)-1 {
			return filter, fmt.Errorf("invalid filter %q: use filter.value, for example user.Steve", token)
		}

		key := strings.ToLower(strings.TrimSpace(token[:separator]))
		rawValue := strings.TrimSpace(token[separator+1:])
		values := splitList(rawValue)
		if len(values) == 0 {
			return filter, fmt.Errorf("filter %q has no value", key)
		}

		switch key {
		case "user", "u":
			filter.Users = append(filter.Users, values...)

		case "action", "a":
			for _, value := range values {
				filter.Actions = append(filter.Actions, strings.ToLower(value))
			}

		case "include", "i":
			for _, value := range values {
				filter.Include = append(filter.Include, normalizeMaterial(value))
			}

		case "exclude", "e":
			for _, value := range values {
				filter.Exclude = append(filter.Exclude, normalizeMaterial(value))
			}

		case "radius", "r":
			radius, err := strconv.ParseFloat(values[0], 64)
			if err != nil || radius <= 0 {
				return filter, fmt.Errorf("invalid radius %q: use a positive number, for example radius.50", values[0])
			}
			filter.Radius = radius
			filter.UseRadius = true

		case "time", "t":
			duration, err := parseLookupDuration(values[0])
			if err != nil {
				return filter, err
			}
			filter.Since = time.Now().Add(-duration)
			filter.HasSince = true

		case "world", "level", "w":
			filter.World = values[0]

		default:
			return filter, fmt.Errorf("unknown filter %q: supported filters are user, action, include, exclude, radius, time and world", key)
		}
	}

	if len(filter.Include) > 0 && len(filter.Exclude) > 0 {
		return filter, fmt.Errorf("include and exclude cannot be used together")
	}

	return filter, nil
}

// Lookup runs a filtered query and returns one page of results.
func (g *GriefLogger) Lookup(filter LookupFilter, page, perPage int) (*LookupResult, error) {
	if perPage <= 0 {
		perPage = LookupPerPage
	}
	if page < 1 {
		page = 1
	}

	conditions := make([]string, 0, 8)
	args := make([]any, 0, 16)

	if len(filter.Users) > 0 {
		ids, err := g.resolveUserIDs(filter.Users)
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return &LookupResult{Page: 1, PerPage: perPage}, nil
		}
		conditions = append(conditions, "e.user_id IN ("+placeholders(len(ids))+")")
		for _, id := range ids {
			args = append(args, id)
		}
	}

	if len(filter.Actions) > 0 {
		conditions = append(conditions, "e.action IN ("+placeholders(len(filter.Actions))+")")
		for _, action := range filter.Actions {
			args = append(args, action)
		}
	}

	if len(filter.Include) > 0 {
		conditions = append(conditions, "lower(e.target) IN ("+placeholders(len(filter.Include))+")")
		for _, material := range filter.Include {
			args = append(args, material)
		}
	}
	if len(filter.Exclude) > 0 {
		conditions = append(conditions, "lower(e.target) NOT IN ("+placeholders(len(filter.Exclude))+")")
		for _, material := range filter.Exclude {
			args = append(args, material)
		}
	}

	if filter.HasSince {
		conditions = append(conditions, "e.time >= ?")
		args = append(args, filter.Since.UnixMilli())
	}

	if filter.World != "" {
		world := strings.TrimSpace(filter.World)
		if strings.Contains(world, ":") {
			conditions = append(conditions, "lower(e.level) = lower(?)")
			args = append(args, world)
		} else {
			conditions = append(conditions, "(lower(e.level) = lower(?) OR lower(e.level) = lower(?))")
			args = append(args, world, "minecraft:"+world)
		}
	}

	if filter.UseRadius {
		conditions = append(conditions,
			"((e.x - ?) * (e.x - ?) + (e.y - ?) * (e.y - ?) + (e.z - ?) * (e.z - ?)) <= ?")
		args = append(args,
			filter.CenterX, filter.CenterX,
			filter.CenterY, filter.CenterY,
			filter.CenterZ, filter.CenterZ,
			filter.Radius*filter.Radius,
		)
	}

	where := "1 = 1"
	if len(conditions) > 0 {
		where = strings.Join(conditions, " AND ")
	}

	var total int
	countQuery := griefLoggerEventsCTE + ` SELECT COUNT(*) FROM events e WHERE ` + where
	if err := g.conn.QueryRow(countQuery, args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("failed to count GriefLogger events: %w", err)
	}

	maxPage := (total + perPage - 1) / perPage
	if maxPage < 1 {
		maxPage = 1
	}
	if page > maxPage {
		page = maxPage
	}

	dataQuery := griefLoggerEventsCTE + `
		SELECT e.time, e.user, e.action, e.target, e.amount, e.detail, e.x, e.y, e.z, e.level
		FROM events e WHERE ` + where + `
		ORDER BY e.time DESC
		LIMIT ? OFFSET ?`

	queryArgs := append(append([]any{}, args...), perPage, (page-1)*perPage)
	rows, err := g.conn.Query(dataQuery, queryArgs...)
	if err != nil {
		return nil, fmt.Errorf("failed to query GriefLogger events: %w", err)
	}
	defer rows.Close()

	result := &LookupResult{Total: total, Page: page, PerPage: perPage}
	for rows.Next() {
		var entry LookupEntry
		var timestamp int64
		if err := rows.Scan(
			&timestamp, &entry.User, &entry.Action, &entry.Target, &entry.Amount,
			&entry.Detail, &entry.X, &entry.Y, &entry.Z, &entry.Level,
		); err != nil {
			return nil, fmt.Errorf("failed to scan GriefLogger event: %w", err)
		}
		entry.Time = time.UnixMilli(timestamp)
		result.Entries = append(result.Entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate GriefLogger events: %w", err)
	}

	return result, nil
}

func (g *GriefLogger) resolveUserIDs(names []string) ([]int64, error) {
	seen := make(map[int64]bool)
	var ids []int64

	for _, name := range names {
		rows, err := g.conn.Query(`
			SELECT DISTINCT u.id
			FROM users u
			LEFT JOIN usernames n ON n.uuid = u.uuid
			WHERE lower(u.name) = lower(?) OR lower(n.name) = lower(?)`,
			name, name,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve GriefLogger user %q: %w", name, err)
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, fmt.Errorf("failed to scan GriefLogger user %q: %w", name, err)
			}
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to iterate GriefLogger user %q: %w", name, err)
		}
		rows.Close()
	}

	return ids, nil
}

const griefLoggerEventsCTE = `
WITH events AS (
    SELECT
        b.time AS time,
        u.id AS user_id,
        u.name AS user,
        COALESCE(l.name, '') AS level,
        b.x AS x, b.y AS y, b.z AS z,
        CASE b.action
            WHEN 0 THEN 'break_block'
            WHEN 1 THEN 'place_block'
            WHEN 2 THEN 'interact_block'
            WHEN 3 THEN 'kill_entity'
            WHEN 4 THEN 'interact_entity'
            ELSE 'block_action_' || b.action
        END AS action,
        COALESCE(m.name, '') AS target,
        0 AS amount,
        '' AS detail
    FROM blocks b
    JOIN users u ON u.id = b.user
    LEFT JOIN levels l ON l.id = b.level
    LEFT JOIN materials m ON m.id = b.type

    UNION ALL

    SELECT
        c.time, u.id, u.name, COALESCE(l.name, ''),
        c.x, c.y, c.z,
        CASE c.action
            WHEN 0 THEN 'remove_item'
            WHEN 1 THEN 'add_item'
            WHEN 2 THEN 'drop_item'
            WHEN 3 THEN 'pickup_item'
            WHEN 4 THEN 'craft_item'
            WHEN 5 THEN 'break_item'
            WHEN 6 THEN 'consume_item'
            WHEN 7 THEN 'throw_item'
            WHEN 8 THEN 'shoot_item'
            WHEN 9 THEN 'add_item_ender'
            WHEN 10 THEN 'remove_item_ender'
            ELSE 'item_action_' || c.action
        END,
        COALESCE(m.name, ''), c.amount, ''
    FROM containers c
    JOIN users u ON u.id = c.user
    LEFT JOIN levels l ON l.id = c.level
    LEFT JOIN materials m ON m.id = c.type

    UNION ALL

    SELECT
        i.time, u.id, u.name, COALESCE(l.name, ''),
        i.x, i.y, i.z,
        CASE i.action
            WHEN 0 THEN 'remove_item'
            WHEN 1 THEN 'add_item'
            WHEN 2 THEN 'drop_item'
            WHEN 3 THEN 'pickup_item'
            WHEN 4 THEN 'craft_item'
            WHEN 5 THEN 'break_item'
            WHEN 6 THEN 'consume_item'
            WHEN 7 THEN 'throw_item'
            WHEN 8 THEN 'shoot_item'
            WHEN 9 THEN 'add_item_ender'
            WHEN 10 THEN 'remove_item_ender'
            ELSE 'item_action_' || i.action
        END,
        COALESCE(m.name, ''), i.amount, ''
    FROM items i
    JOIN users u ON u.id = i.user
    LEFT JOIN levels l ON l.id = i.level
    LEFT JOIN materials m ON m.id = i.type

    UNION ALL

    SELECT
        s.time, u.id, u.name, COALESCE(l.name, ''),
        s.x, s.y, s.z,
        CASE s.action
            WHEN 0 THEN 'join'
            WHEN 1 THEN 'quit'
            ELSE 'session_action_' || s.action
        END,
        '', 0, ''
    FROM sessions s
    JOIN users u ON u.id = s.user
    LEFT JOIN levels l ON l.id = s.level

    UNION ALL

    SELECT
        ch.time, u.id, u.name, COALESCE(l.name, ''),
        ch.x, ch.y, ch.z,
        'chat', '', 0, ch.message
    FROM chats ch
    JOIN users u ON u.id = ch.user
    LEFT JOIN levels l ON l.id = ch.level

    UNION ALL

    SELECT
        cmd.time, u.id, u.name, COALESCE(l.name, ''),
        cmd.x, cmd.y, cmd.z,
        'command', '', 0, cmd.command
    FROM commands cmd
    JOIN users u ON u.id = cmd.user
    LEFT JOIN levels l ON l.id = cmd.level
)
`

var (
	lookupDurationValidation = regexp.MustCompile(`^(?:\d+[smhdw])+$`)
	lookupDurationPart       = regexp.MustCompile(`(\d+)([smhdw])`)
)

func parseLookupDuration(value string) (time.Duration, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if !lookupDurationValidation.MatchString(value) {
		return 0, fmt.Errorf("invalid time %q: use a duration such as 30m, 12h, 7d or 2w", value)
	}

	var total time.Duration
	for _, part := range lookupDurationPart.FindAllStringSubmatch(value, -1) {
		amount, err := strconv.Atoi(part[1])
		if err != nil {
			return 0, fmt.Errorf("invalid time %q: %w", value, err)
		}

		var unit time.Duration
		switch part[2] {
		case "s":
			unit = time.Second
		case "m":
			unit = time.Minute
		case "h":
			unit = time.Hour
		case "d":
			unit = 24 * time.Hour
		case "w":
			unit = 7 * 24 * time.Hour
		}
		total += time.Duration(amount) * unit
	}

	if total <= 0 {
		return 0, fmt.Errorf("invalid time %q: duration must be positive", value)
	}
	return total, nil
}

func splitFilterTokens(input string) ([]string, error) {
	var tokens []string
	var current strings.Builder
	var quote rune

	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}

	for _, r := range input {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				current.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
		case unicode.IsSpace(r):
			flush()
		default:
			current.WriteRune(r)
		}
	}

	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote in filter string")
	}
	flush()
	return tokens, nil
}

func splitList(value string) []string {
	parts := strings.Split(value, ",")
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			values = append(values, part)
		}
	}
	return values
}

func normalizeMaterial(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.TrimPrefix(value, "minecraft:")
}

func placeholders(count int) string {
	if count <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", count), ",")
}
