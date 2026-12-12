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

// Contacts lists every stored contact ordered by id.
func (s *Store) Contacts() ([]Contact, error) {
	rows, err := s.db.Query("SELECT " + contactColumns + " FROM contact ORDER BY id ASC")
	if err != nil {
		return nil, fmt.Errorf("list contacts: %w", err)
	}
	defer rows.Close()
	contacts := []Contact{}
	for rows.Next() {
		var contact Contact
		if err := rows.Scan(&contact.ID, &contact.Name, &contact.Nickname,
			&contact.Pubkey, &contact.LastSeen); err != nil {
			return nil, fmt.Errorf("scan contact: %w", err)
		}
		contacts = append(contacts, contact)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list contacts: %w", err)
	}
	return contacts, nil
}
