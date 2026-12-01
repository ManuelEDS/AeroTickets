// Package gamedata provides read-only access to the external databases written
// by Minecraft plugins (GriefLogger and LibertyBans).
package gamedata

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// openReadOnly opens an existing SQLite file without allowing writes. The
// primary DSN uses SQLite's read-only mode; if that is not possible (for
// example because of WAL shared-memory permissions), it falls back to a normal
// connection with query_only enabled.
func openReadOnly(path string) (*sql.DB, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("database path is empty")
	}

	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("sqlite database %q is not accessible: %w", path, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("sqlite database path %q is a directory", path)
	}

	dsn := sqliteDSN(path, url.Values{
		"mode":    []string{"ro"},
		"_pragma": []string{"busy_timeout(5000)"},
	})
	conn, err := sql.Open("sqlite", dsn)
	if err == nil {
		conn.SetMaxOpenConns(1)
		conn.SetMaxIdleConns(1)
		if pingErr := conn.Ping(); pingErr == nil {
			return conn, nil
		}
		conn.Close()
	}

	dsn = sqliteDSN(path, url.Values{
		"_pragma": []string{"busy_timeout(5000)", "query_only(1)"},
	})
	conn, err = sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite database %q: %w", path, err)
	}
	conn.SetMaxOpenConns(1)
	conn.SetMaxIdleConns(1)
	if err := conn.Ping(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to open sqlite database %q: %w", path, err)
	}
	return conn, nil
}

func sqliteDSN(path string, values url.Values) string {
	slashPath := filepath.ToSlash(path)
	// Windows drive paths need a leading slash so the URI is file:///C:/...;
	// otherwise SQLite treats "C:" as a URI authority.
	if filepath.IsAbs(path) && !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}
	uri := url.URL{Scheme: "file", Path: slashPath}
	uri.RawQuery = values.Encode()
	return uri.String()
}
