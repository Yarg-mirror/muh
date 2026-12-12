package store

import (
	"database/sql"
	"fmt"
)

// Contact is a manually added node identity, seen or not yet seen.
type Contact struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Nickname string `json:"nickname"`
	Pubkey   string `json:"pubkey"`
	LastSeen string `json:"lastseen"`
}

const contactColumns = "id, name, nickname, pubkey, lastseen"

// UpsertContact inserts contact, or updates only its pubkey when
// the id already exists: name, nickname and lastseen are preserved.
func (s *Store) UpsertContact(contact Contact) (Contact, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	const query = `INSERT INTO contact (id, name, nickname, pubkey, lastseen)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET pubkey = excluded.pubkey
		RETURNING ` + contactColumns
	stored, err := scanContact(s.db.QueryRow(query,
		contact.ID, contact.Name, contact.Nickname, contact.Pubkey, contact.LastSeen))
	if err != nil {
		return Contact{}, fmt.Errorf("upsert contact: %w", err)
	}
	return stored, nil
}

func scanContact(row *sql.Row) (Contact, error) {
	var contact Contact
	err := row.Scan(&contact.ID, &contact.Name, &contact.Nickname, &contact.Pubkey, &contact.LastSeen)
	return contact, err
}
