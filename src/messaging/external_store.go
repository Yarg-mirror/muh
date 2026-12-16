package messaging

import (
	"errors"
	"fmt"
	"os"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/store"
)

// externalIdentityStore implements IdentityStore with an optional
// external encrypted seed file (T1.8). Precedence is strict: an
// existing row in the database always wins; the external file is read
// only when the database has no row. Writes go to exactly one target
// (never both): the file when a path is configured, the database
// otherwise.
type externalIdentityStore struct {
	db       IdentityStore
	filePath string
}

func newExternalIdentityStore(db IdentityStore, filePath string) IdentityStore {
	if filePath == "" {
		return db
	}
	return &externalIdentityStore{db: db, filePath: filePath}
}

// GetIdentityRow returns the database row when present, else the
// external file (converted to a row), else found=false.
func (s *externalIdentityStore) dbRow() (store.IdentityRow, bool, error) {
	if s.db == nil {
		return store.IdentityRow{}, false, nil
	}
	return s.db.GetIdentityRow()
}

func (s *externalIdentityStore) GetIdentityRow() (store.IdentityRow, bool, error) {
	row, found, err := s.dbRow()
	if err != nil {
		return store.IdentityRow{}, false, err
	}
	if found {
		return row, true, nil
	}
	enc, err := identity.LoadEncryptedSeedFile(s.filePath)
	if errors.Is(err, os.ErrNotExist) {
		return store.IdentityRow{}, false, nil
	}
	if err != nil {
		return store.IdentityRow{}, false, fmt.Errorf("load external identity: %w", err)
	}
	return rowFromEncryptedSeed(enc), true, nil
}

// UpsertIdentityRow writes only to the external file (no double write).
func (s *externalIdentityStore) UpsertIdentityRow(row store.IdentityRow) error {
	enc := identity.EncryptedSeed{
		Version:    row.Version,
		Salt:       row.Salt,
		Nonce:      row.Nonce,
		Ciphertext: row.Ciphertext,
		Iterations: row.Iterations,
	}
	if err := identity.SaveEncryptedSeedFile(s.filePath, enc); err != nil {
		return fmt.Errorf("save external identity: %w", err)
	}
	return nil
}

// rowFromEncryptedSeed converts an external encrypted seed into a
// database row. The checksum public key is absent in the file format:
// the derived key is trusted after successful decryption.
func rowFromEncryptedSeed(enc identity.EncryptedSeed) store.IdentityRow {
	return store.IdentityRow{
		Version:    enc.Version,
		Pubkey:     nil,
		Salt:       enc.Salt,
		Nonce:      enc.Nonce,
		Ciphertext: enc.Ciphertext,
		Iterations: enc.Iterations,
	}
}
