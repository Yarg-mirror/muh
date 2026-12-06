package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/kane/uchat/src/log"

	_ "modernc.org/sqlite"
)

// createSchema creates the message table if it doesn't exist and migrates
// databases created before envelope timestamps and raw envelopes existed.
// createSchema creates the message table if it doesn't exist and runs migrations.
func createSchema(db *sql.DB) error {
	const schema = `CREATE TABLE IF NOT EXISTS message (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		received_at TEXT NOT NULL,
		sent_at TEXT NOT NULL DEFAULT '',
		sender TEXT NOT NULL,
		recipient TEXT NOT NULL DEFAULT '',
		message TEXT NOT NULL,
		raw_envelope BLOB,
		checksum TEXT NOT NULL DEFAULT '',
		delivered INTEGER NOT NULL DEFAULT 0
	)`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}

	if err := runMigrations(db); err != nil {
		return err
	}

	log.Debug("schema created/verified")
	return nil
}

// hasColumn reports whether the message table has the given column.
func hasColumn(db *sql.DB, column string) (bool, error) {
	rows, err := db.Query("PRAGMA table_info(message)")
	if err != nil {
		return false, fmt.Errorf("inspect message table: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid, notNull, pk int
			name, colType    string
			defaultValue     sql.NullString
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &defaultValue, &pk); err != nil {
			return false, fmt.Errorf("scan table_info: %w", err)
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func timestamp() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}
