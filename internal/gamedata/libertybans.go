package gamedata

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// HistoryPerPage is the number of punishments shown per /history page.
const HistoryPerPage = 8

// LibertyBans gives read-only access to a LibertyBans SQLite database.
type LibertyBans struct {
	conn *sql.DB
}

// OpenLibertyBans opens an existing LibertyBans database in read-only mode.
func OpenLibertyBans(path string) (*LibertyBans, error) {
	conn, err := openReadOnly(path)
	if err != nil {
		return nil, err
	}
	return &LibertyBans{conn: conn}, nil
}

// Close releases the underlying database connection.
func (l *LibertyBans) Close() error {
	if l == nil || l.conn == nil {
		return nil
	}
	return l.conn.Close()
}

// Punishment is a single LibertyBans punishment history entry.
type Punishment struct {
	ID           int64
	Type         int
	TypeName     string
	Reason       string
	Operator     string
	OperatorUUID string
	Scope        string
	Start        time.Time
	End          time.Time
	Permanent    bool
	Active       bool
}

// HistoryResult contains a single page of a player's punishment history.
type HistoryResult struct {
	Player      string
	PlayerUUID  string
	Found       bool
	Punishments []Punishment
	Total       int
	Page        int
	PerPage     int
}

// PlayerHistory looks up a player by their in-game nickname (including old
// names stored in libertybans_names) and returns their punishment history.
func (l *LibertyBans) PlayerHistory(name string, page, perPage int) (*HistoryResult, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("player nickname is empty")
	}
	if perPage <= 0 {
		perPage = HistoryPerPage
	}
	if page < 1 {
		page = 1
	}

	result := &HistoryResult{Player: name, Page: 1, PerPage: perPage}

	var playerUUID []byte
	err := l.conn.QueryRow(`
		SELECT uuid FROM libertybans_names
		WHERE lower(name) = lower(?)
		ORDER BY updated DESC
		LIMIT 1`,
		name,
	).Scan(&playerUUID)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to resolve LibertyBans player %q: %w", name, err)
	}

	result.Found = true
	result.PlayerUUID = formatUUID(playerUUID)

	var total int
	err = l.conn.QueryRow(`
		SELECT COUNT(*)
		FROM libertybans_history h
		JOIN libertybans_punishments p ON p.id = h.id
		JOIN libertybans_victims v ON v.id = h.victim
		WHERE v.type = 0 AND v.uuid = ?`,
		playerUUID,
	).Scan(&total)
	if err != nil {
		return nil, fmt.Errorf("failed to count punishments for %q: %w", name, err)
	}
	result.Total = total

	maxPage := (total + perPage - 1) / perPage
	if maxPage < 1 {
		maxPage = 1
	}
	if page > maxPage {
		page = maxPage
	}
	result.Page = page

	rows, err := l.conn.Query(`
		SELECT
			p.id, p.type, p.reason,
			COALESCE(s.value, p.scope, ''),
			p.start, p."end", p.operator
		FROM libertybans_history h
		JOIN libertybans_punishments p ON p.id = h.id
		JOIN libertybans_victims v ON v.id = h.victim
		LEFT JOIN libertybans_scopes s ON s.id = p.scope_id
		WHERE v.type = 0 AND v.uuid = ?
		ORDER BY p.start DESC, p.id DESC
		LIMIT ? OFFSET ?`,
		playerUUID, perPage, (page-1)*perPage,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to query punishments for %q: %w", name, err)
	}
	defer rows.Close()

	now := time.Now()
	var operatorUUIDs [][]byte
	for rows.Next() {
		var punishment Punishment
		var start, end int64
		var operatorUUID []byte

		if err := rows.Scan(
			&punishment.ID, &punishment.Type, &punishment.Reason, &punishment.Scope,
			&start, &end, &operatorUUID,
		); err != nil {
			return nil, fmt.Errorf("failed to scan punishment for %q: %w", name, err)
		}

		punishment.TypeName = punishmentTypeName(punishment.Type)
		punishment.OperatorUUID = formatUUID(operatorUUID)
		punishment.Start = time.UnixMilli(start)
		punishment.Permanent = end == 0
		if !punishment.Permanent {
			punishment.End = time.UnixMilli(end)
		}
		punishment.Active = punishment.Permanent || punishment.End.After(now)
		if punishment.Scope == "" {
			punishment.Scope = "global"
		}

		result.Punishments = append(result.Punishments, punishment)
		operatorUUIDs = append(operatorUUIDs, operatorUUID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate punishments for %q: %w", name, err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("failed to close punishment rows for %q: %w", name, err)
	}

	// Operator names are resolved after the rows are closed: the connection is
	// limited to a single open handle, so nested queries while iterating would
	// deadlock.
	operatorNames := make(map[string]string)
	for index := range result.Punishments {
		result.Punishments[index].Operator = operatorDisplayName(l, operatorUUIDs[index], operatorNames)
	}

	return result, nil
}

func operatorDisplayName(db *LibertyBans, uuid []byte, cache map[string]string) string {
	if len(uuid) != 16 || isZeroUUID(uuid) {
		return "Console"
	}

	key := string(uuid)
	if name, ok := cache[key]; ok {
		return name
	}

	var name string
	err := db.conn.QueryRow(`
		SELECT name FROM libertybans_names
		WHERE uuid = ?
		ORDER BY updated DESC
		LIMIT 1`,
		uuid,
	).Scan(&name)
	if err != nil {
		name = formatUUID(uuid)
	}
	cache[key] = name
	return name
}

func punishmentTypeName(punishmentType int) string {
	switch punishmentType {
	case 0:
		return "BAN"
	case 1:
		return "MUTE"
	case 2:
		return "WARN"
	case 3:
		return "KICK"
	default:
		return "UNKNOWN"
	}
}

// formatUUID converts a 16-byte UUID BLOB into its canonical textual form.
func formatUUID(uuid []byte) string {
	if len(uuid) != 16 {
		return ""
	}
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		uuid[0:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:16])
}

func isZeroUUID(uuid []byte) bool {
	for _, b := range uuid {
		if b != 0 {
			return false
		}
	}
	return len(uuid) == 16
}
