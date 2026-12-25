package store

import (
	"database/sql"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Dump is everything in the database that tpom kept on this computer before
// there were accounts. Times are the computer's clock, without a time zone.
type Dump struct {
	Habits   []map[string]any `json:"habits"`
	Sessions []map[string]any `json:"sessions"`
}

// ReadDump reads the database at path without changing it: nil when there is
// none.
func ReadDump(path string) (*Dump, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	db, err := sql.Open("sqlite", address(filepath.ToSlash(path)))
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var d Dump
	// As text: the driver would read these times as UTC.
	if d.Habits, err = readAll(db, `SELECT id, name, color, CAST(created_at AS TEXT) AS created_at, archived
		FROM habits ORDER BY id`); err != nil {
		return nil, err
	}
	d.Sessions, err = readAll(db, `SELECT id, habit_id, CAST(start_time AS TEXT) AS start_time,
		CAST(end_time AS TEXT) AS end_time, planned_minutes, actual_seconds, overtime_seconds, completed
		FROM sessions ORDER BY id`)
	return &d, err
}

// address is the address of the database at path, to read only.
func address(path string) string {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // C:/Users/…: without it C: is taken for a server
	}
	return (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}).String()
}

func readAll(db *sql.DB, query string) ([]map[string]any, error) {
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	all := []map[string]any{}
	for rows.Next() {
		values, into := make([]any, len(cols)), make([]any, len(cols))
		for i := range values {
			into[i] = &values[i]
		}
		if err := rows.Scan(into...); err != nil {
			return nil, err
		}
		row := map[string]any{}
		for i, col := range cols {
			row[col] = values[i]
		}
		all = append(all, row)
	}
	return all, rows.Err()
}
