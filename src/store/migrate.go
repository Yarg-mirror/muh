package store

import (
	"database/sql"
	"fmt"
)

// runMigrations applies schema migrations for databases created before
// envelope timestamps and raw envelopes existed.
func runMigrations(db *sql.DB) error {
	if err := ensureReceivedAt(db); err != nil {
		return err
	}
	for _, migration := range columnMigrations {
		if err := ensureColumn(db, migration.column, migration.ddl); err != nil {
			return err
		}
	}
	if err := convertBoolFlagsToStatus(db); err != nil {
		return err
	}
	for _, migration := range contactColumnMigrations {
		if err := ensureTableColumn(db, "contact", migration.column, migration.ddl); err != nil {
			return err
		}
	}
	return ensureIndexes(db)
}

var columnMigrations = []struct{ column, ddl string }{
	{"sent_at", "ALTER TABLE message ADD COLUMN sent_at TEXT NOT NULL DEFAULT ''"},
	{"raw_envelope", "ALTER TABLE message ADD COLUMN raw_envelope BLOB"},
	{"checksum", "ALTER TABLE message ADD COLUMN checksum TEXT NOT NULL DEFAULT ''"},
	{"status", "ALTER TABLE message ADD COLUMN status TEXT NOT NULL DEFAULT 'pending'"},
	{"recipient", "ALTER TABLE message ADD COLUMN recipient TEXT NOT NULL DEFAULT ''"},
	{"seq", "ALTER TABLE message ADD COLUMN seq INTEGER NOT NULL DEFAULT 0"},
	{"sender_id", "ALTER TABLE message ADD COLUMN sender_id TEXT NOT NULL DEFAULT ''"},
	{"recipient_id", "ALTER TABLE message ADD COLUMN recipient_id TEXT NOT NULL DEFAULT ''"},
}

var contactColumnMigrations = []struct{ column, ddl string }{
	{"state", "ALTER TABLE contact ADD COLUMN state TEXT NOT NULL DEFAULT 'candidate'"},
	{"offer_nonce", "ALTER TABLE contact ADD COLUMN offer_nonce TEXT NOT NULL DEFAULT ''"},
}

var schemaIndexes = []string{
	"CREATE INDEX IF NOT EXISTS idx_message_checksum ON message(checksum)",
	"CREATE INDEX IF NOT EXISTS idx_message_pending ON message(status, recipient_id)",
}

// convertBoolFlagsToStatus is the one-shot conversion for databases
// written by the boolean-flags schema: status is recomputed from
// the flags with quarantined dominating (every limbo row stays
// quarantined, preserving read visibility), then the flag columns
// are dropped. Databases already status-only skip it entirely.
func convertBoolFlagsToStatus(db *sql.DB) error {
	hasLimbo, err := hasColumn(db, "limbo")
	if err != nil {
		return err
	}
	if !hasLimbo {
		return nil
	}
	const recompute = `UPDATE message SET status = CASE
		WHEN limbo = 1 THEN 'quarantined'
		WHEN failed = 1 THEN 'failed'
		WHEN delivered = 1 THEN 'delivered'
		ELSE 'pending' END`
	if _, err := db.Exec(recompute); err != nil {
		return fmt.Errorf("convert message flags to status: %w", err)
	}
	if _, err := db.Exec("DROP INDEX IF EXISTS idx_message_pending"); err != nil {
		return fmt.Errorf("drop pending index: %w", err)
	}
	return dropBoolColumns(db)
}

func dropBoolColumns(db *sql.DB) error {
	for _, column := range []string{"delivered", "failed", "limbo"} {
		exists, err := hasColumn(db, column)
		if err != nil {
			return err
		}
		if !exists {
			continue
		}
		if _, err := db.Exec("ALTER TABLE message DROP COLUMN " + column); err != nil {
			return fmt.Errorf("drop column %s: %w", column, err)
		}
	}
	return nil
}

func ensureIndexes(db *sql.DB) error {
	for _, index := range schemaIndexes {
		if _, err := db.Exec(index); err != nil {
			return fmt.Errorf("create index: %w", err)
		}
	}
	return nil
}

// renameTimestampColumn renames the legacy timestamp column to received_at.
func renameTimestampColumn(db *sql.DB) error {
	if _, err := db.Exec(
		"ALTER TABLE message RENAME COLUMN timestamp TO received_at",
	); err != nil {
		return fmt.Errorf("rename timestamp column: %w", err)
	}
	return nil
}

// addReceivedAtColumn adds the received_at column when neither it nor
// the legacy timestamp column exists.
func addReceivedAtColumn(db *sql.DB) error {
	if _, err := db.Exec(
		"ALTER TABLE message ADD COLUMN received_at TEXT NOT NULL DEFAULT ''",
	); err != nil {
		return fmt.Errorf("add column received_at: %w", err)
	}
	return nil
}

// ensureReceivedAt renames the legacy timestamp column, or adds received_at
// when neither exists.
func ensureReceivedAt(db *sql.DB) error {
	hasReceivedAt, err := hasColumn(db, "received_at")
	if err != nil {
		return err
	}
	if hasReceivedAt {
		return nil
	}
	hasTimestamp, err := hasColumn(db, "timestamp")
	if err != nil {
		return err
	}
	if hasTimestamp {
		return renameTimestampColumn(db)
	}
	return addReceivedAtColumn(db)
}

func ensureColumn(db *sql.DB, column, ddl string) error {
	return ensureTableColumn(db, "message", column, ddl)
}

func ensureTableColumn(db *sql.DB, table, column, ddl string) error {
	existed, err := hasTableColumn(db, table, column)
	if err != nil {
		return err
	}
	if existed {
		return nil
	}
	if _, err := db.Exec(ddl); err != nil {
		return fmt.Errorf("add column %s: %w", column, err)
	}
	return nil
}
