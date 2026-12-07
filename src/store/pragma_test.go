package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestOpenAppliesPragmasToEveryConnection(t *testing.T) {
	messageStore, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer messageStore.Close()

	ctx := context.Background()
	connections := make([]*sql.Conn, 0, 2)
	for range 2 {
		conn, err := messageStore.db.Conn(ctx)
		if err != nil {
			t.Fatalf("acquire connection: %v", err)
		}
		defer conn.Close()
		connections = append(connections, conn)
	}

	for i, conn := range connections {
		var busyTimeout, synchronous int
		if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").
			Scan(&busyTimeout); err != nil {
			t.Fatalf("connection %d busy_timeout: %v", i, err)
		}
		if busyTimeout != 30000 {
			t.Fatalf("connection %d busy_timeout = %d, want 30000", i, busyTimeout)
		}
		if err := conn.QueryRowContext(ctx, "PRAGMA synchronous").
			Scan(&synchronous); err != nil {
			t.Fatalf("connection %d synchronous: %v", i, err)
		}
		if synchronous != 1 {
			t.Fatalf("connection %d synchronous = %d, want NORMAL (1)", i, synchronous)
		}
		var journalMode string
		if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode").
			Scan(&journalMode); err != nil {
			t.Fatalf("connection %d journal_mode: %v", i, err)
		}
		if journalMode != "wal" {
			t.Fatalf("connection %d journal_mode = %q, want wal", i, journalMode)
		}
	}
}
