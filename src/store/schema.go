package store

import (
	"database/sql"
	"fmt"

	"github.com/Yarg-mirror/muh/src/log"
)

const messageSchema = `CREATE TABLE IF NOT EXISTS message (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	received_at TEXT NOT NULL,
	sent_at TEXT NOT NULL DEFAULT '',
	sender TEXT NOT NULL,
	recipient TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL,
	raw_envelope BLOB,
	checksum TEXT NOT NULL DEFAULT '',
	delivered INTEGER NOT NULL DEFAULT 0,
	failed INTEGER NOT NULL DEFAULT 0,
	limbo INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'pending'
		CHECK(status IN ('pending', 'delivered', 'failed', 'quarantined'))
)`

const contactSchema = `CREATE TABLE IF NOT EXISTS contact (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL DEFAULT '',
	nickname TEXT NOT NULL DEFAULT '',
	pubkey TEXT NOT NULL,
	lastseen TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL DEFAULT 'candidate',
	offer_nonce TEXT NOT NULL DEFAULT ''
)`

func createSchema(db *sql.DB) error {
	if _, err := db.Exec(messageSchema); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	if _, err := db.Exec(contactSchema); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	if err := runMigrations(db); err != nil {
		return err
	}
	log.Debug("schema created/verified")
	return nil
}

func scanColumnExists(rows *sql.Rows, column string) (bool, error) {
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

func hasColumn(db *sql.DB, column string) (bool, error) {
	return hasTableColumn(db, "message", column)
}

func hasTableColumn(db *sql.DB, table, column string) (bool, error) {
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false, fmt.Errorf("inspect %s table: %w", table, err)
	}
	defer rows.Close()
	return scanColumnExists(rows, column)
}
