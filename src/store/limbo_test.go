package store_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/Yarg-mirror/muh/src/store"
)

func messageTableColumns(t *testing.T, dbPath string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer db.Close()
	rows, err := db.Query("PRAGMA table_info(message)")
	if err != nil {
		t.Fatalf("inspect message table: %v", err)
	}
	defer rows.Close()
	columns := []string{}
	for rows.Next() {
		var columnIndex, notNull, primaryKey int
		var columnName, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&columnIndex, &columnName, &columnType,
			&notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatalf("scan message columns: %v", err)
		}
		columns = append(columns, columnName)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("inspect message columns: %v", err)
	}
	return columns
}

func assertLimboColumn(t *testing.T, dbPath string) {
	t.Helper()
	columns := messageTableColumns(t, dbPath)
	for _, column := range columns {
		if column == "limbo" {
			return
		}
	}
	t.Fatalf("message columns = %v, want limbo", columns)
}

func TestMessageTableHasLimboColumn(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "fresh.db")
	messageStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if err := messageStore.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	assertLimboColumn(t, dbPath)
}

func TestMessageLimboColumnMigratesLegacySchema(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	const legacySchema = `CREATE TABLE message (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp TEXT NOT NULL,
		sender TEXT NOT NULL,
		message TEXT NOT NULL
	)`
	if _, err := db.Exec(legacySchema); err != nil {
		t.Fatalf("create legacy schema: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	messageStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open migrated store: %v", err)
	}
	if err := messageStore.Close(); err != nil {
		t.Fatalf("close migrated store: %v", err)
	}
	assertLimboColumn(t, dbPath)
}

func TestMessagesAndPendingHideLimboRows(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "hidden.db")
	messageStore, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer messageStore.Close()

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	const insert = `INSERT INTO message
		(received_at, sender, recipient, message, checksum, delivered,
		 failed, limbo, seq, sender_id, recipient_id)
		VALUES (?, ?, ?, ?, ?, 0, 0, 1, 1, ?, ?)`
	if _, err := db.Exec(insert, "2026-01-01T00:00:00Z", "alice", "bob",
		"hidden", "limbo-sum", "alice-key", "bob-key"); err != nil {
		t.Fatalf("insert limbo row: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	if _, _, err := messageStore.Record("alice", "bob", "visible",
		"normal-sum", "", nil); err != nil {
		t.Fatalf("record visible message: %v", err)
	}

	messages, err := messageStore.Messages(0, 0)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(messages) != 1 || messages[0].Message != "visible" {
		t.Fatalf("messages = %+v, want only the visible row", messages)
	}
	descending, err := messageStore.MessagesDesc(0, 0)
	if err != nil {
		t.Fatalf("messages desc: %v", err)
	}
	if len(descending) != 1 || descending[0].Message != "visible" {
		t.Fatalf("descending = %+v, want only the visible row", descending)
	}
	pending, err := messageStore.Pending("bob-key")
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending = %+v, want no limbo row", pending)
	}
}
