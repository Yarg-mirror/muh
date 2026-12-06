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

	hasReceivedAt, err := hasColumn(db, "received_at")
	if err != nil {
		return err
	}
	if !hasReceivedAt {
		hasTimestamp, err := hasColumn(db, "timestamp")
		if err != nil {
			return err
		}
		if hasTimestamp {
			if _, err := db.Exec(
				"ALTER TABLE message RENAME COLUMN timestamp TO received_at",
			); err != nil {
				return fmt.Errorf("rename timestamp column: %w", err)
			}
		} else if _, err := db.Exec(
			"ALTER TABLE message ADD COLUMN received_at TEXT NOT NULL DEFAULT ''",
		); err != nil {
			return fmt.Errorf("add column received_at: %w", err)
		}
	}

	migrations := []struct{ column, ddl string }{
		{"sent_at", "ALTER TABLE message ADD COLUMN sent_at TEXT NOT NULL DEFAULT ''"},
		{"raw_envelope", "ALTER TABLE message ADD COLUMN raw_envelope BLOB"},
		{"checksum", "ALTER TABLE message ADD COLUMN checksum TEXT NOT NULL DEFAULT ''"},
		{"delivered", "ALTER TABLE message ADD COLUMN delivered INTEGER NOT NULL DEFAULT 0"},
		{"recipient", "ALTER TABLE message ADD COLUMN recipient TEXT NOT NULL DEFAULT ''"},
	}
	for _, m := range migrations {
		existed, err := hasColumn(db, m.column)
		if err != nil {
			return err
		}
		if existed {
			continue
		}
		if _, err := db.Exec(m.ddl); err != nil {
			return fmt.Errorf("add column %s: %w", m.column, err)
		}
	}

	indexes := []string{
		"CREATE INDEX IF NOT EXISTS idx_message_checksum ON message(checksum)",
		"CREATE INDEX IF NOT EXISTS idx_message_pending ON message(sender, delivered, recipient)",
	}
	for _, index := range indexes {
		if _, err := db.Exec(index); err != nil {
			return fmt.Errorf("create message index: %w", err)
		}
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
