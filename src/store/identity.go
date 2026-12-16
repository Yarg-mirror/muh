package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// IdentityRow represents a row from the identity table.
type IdentityRow struct {
	Version    int
	Pubkey     []byte
	Salt       []byte
	Nonce      []byte
	Ciphertext []byte
	Iterations int
}

// GetIdentityRow retrieves the identity row from the store.
// Returns found=false if no row exists.
func (s *Store) GetIdentityRow() (IdentityRow, bool, error) {
	row := IdentityRow{Version: 1, Pubkey: []byte(nil), Salt: []byte(nil), Nonce: []byte(nil), Ciphertext: []byte(nil), Iterations: 0}
	err := s.db.QueryRow(`
		SELECT version, pubkey, salt, nonce, ciphertext, iterations
		FROM identity
		WHERE id = 1`).Scan(&row.Version, &row.Pubkey, &row.Salt, &row.Nonce, &row.Ciphertext, &row.Iterations)
	if errors.Is(err, sql.ErrNoRows) {
		return IdentityRow{}, false, nil
	}
	if err != nil {
		return IdentityRow{}, false, fmt.Errorf("get identity row: %w", err)
	}
	return row, true, nil
}

// UpsertIdentityRow inserts or updates the identity row in the store.
func (s *Store) UpsertIdentityRow(row IdentityRow) error {
	_, err := s.db.Exec(`
		INSERT INTO identity (id, version, pubkey, salt, nonce, ciphertext, iterations)
		VALUES (1, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			version = excluded.version,
			pubkey = excluded.pubkey,
			salt = excluded.salt,
			nonce = excluded.nonce,
			ciphertext = excluded.ciphertext,
			iterations = excluded.iterations`,
		row.Version, row.Pubkey, row.Salt, row.Nonce, row.Ciphertext, row.Iterations)
	if err != nil {
		return fmt.Errorf("upsert identity row: %w", err)
	}
	return nil
}
