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
	seq INTEGER NOT NULL DEFAULT 0,
	sender_id TEXT NOT NULL DEFAULT '',
	recipient_id TEXT NOT NULL DEFAULT '',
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

const identitySchema = `CREATE TABLE IF NOT EXISTS identity (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	version INTEGER NOT NULL DEFAULT 1,
	pubkey BLOB NOT NULL,
	salt BLOB NOT NULL,
	nonce BLOB NOT NULL,
	ciphertext BLOB NOT NULL,
	iterations INTEGER NOT NULL
)`

func createSchema(db *sql.DB) error {
	if _, err := db.Exec(messageSchema); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	if _, err := db.Exec(contactSchema); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	if _, err := db.Exec(identitySchema); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	if err := ensureIndexes(db); err != nil {
		return err
	}
	log.Debug("schema created/verified")
	return nil
}

var schemaIndexes = []string{
	"CREATE INDEX IF NOT EXISTS idx_message_checksum ON message(checksum)",
	"CREATE INDEX IF NOT EXISTS idx_message_pending ON message(status, recipient_id)",
}

func ensureIndexes(db *sql.DB) error {
	for _, index := range schemaIndexes {
		if _, err := db.Exec(index); err != nil {
			return fmt.Errorf("ensure indexes: %w", err)
		}
	}
	return nil
}
