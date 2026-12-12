package store

import (
	"database/sql"
	"fmt"
)

// Contact states for the mutual-acceptation exchange (CONTACT_OFFER).
const (
	ContactStateCandidate = "candidate"
	ContactStateOutgoing  = "outgoing"
	ContactStateIncoming  = "incoming"
	ContactStateAccepted  = "accepted"
)

// Contact is a manually added node identity, seen or not yet seen.
type Contact struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Nickname   string `json:"nickname"`
	Pubkey     string `json:"pubkey"`
	LastSeen   string `json:"lastseen"`
	State      string `json:"state"`
	OfferNonce string `json:"offer_nonce"`
}

const contactColumns = "id, name, nickname, pubkey, lastseen, state, offer_nonce"

// UpsertContact inserts contact, or updates only its pubkey when
// the id already exists: name, nickname, lastseen, state and
// offer_nonce are preserved. An empty state defaults to candidate.
func (s *Store) UpsertContact(contact Contact) (Contact, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if contact.State == "" {
		contact.State = ContactStateCandidate
	}
	const query = `INSERT INTO contact (id, name, nickname, pubkey, lastseen, state, offer_nonce)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET pubkey = excluded.pubkey
		RETURNING ` + contactColumns
	stored, err := scanContact(s.db.QueryRow(query,
		contact.ID, contact.Name, contact.Nickname, contact.Pubkey, contact.LastSeen,
		contact.State, contact.OfferNonce))
	if err != nil {
		return Contact{}, fmt.Errorf("upsert contact: %w", err)
	}
	return stored, nil
}

func scanContact(row interface{ Scan(dest ...any) error }) (Contact, error) {
	var contact Contact
	err := row.Scan(&contact.ID, &contact.Name, &contact.Nickname, &contact.Pubkey,
		&contact.LastSeen, &contact.State, &contact.OfferNonce)
	return contact, err
}

// GetContact returns the contact with the given id, if stored.
func (s *Store) GetContact(id string) (Contact, bool, error) {
	const query = "SELECT " + contactColumns + " FROM contact WHERE id = ?"
	contact, err := scanContact(s.db.QueryRow(query, id))
	if err == sql.ErrNoRows {
		return Contact{}, false, nil
	}
	if err != nil {
		return Contact{}, false, fmt.Errorf("get contact: %w", err)
	}
	return contact, true, nil
}

// UpdateContact replaces every mutable field of the contact with id.
func (s *Store) UpdateContact(contact Contact) (Contact, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	const query = `UPDATE contact SET name = ?, nickname = ?, pubkey = ?,
		lastseen = ?, state = ?, offer_nonce = ? WHERE id = ?
		RETURNING ` + contactColumns
	stored, err := scanContact(s.db.QueryRow(query,
		contact.Name, contact.Nickname, contact.Pubkey, contact.LastSeen,
		contact.State, contact.OfferNonce, contact.ID))
	if err != nil {
		return Contact{}, fmt.Errorf("update contact: %w", err)
	}
	return stored, nil
}

// DeleteContact removes the contact with the given id (refusal path).
func (s *Store) DeleteContact(id string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if _, err := s.db.Exec("DELETE FROM contact WHERE id = ?", id); err != nil {
		return fmt.Errorf("delete contact: %w", err)
	}
	return nil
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
			&contact.Pubkey, &contact.LastSeen, &contact.State, &contact.OfferNonce); err != nil {
			return nil, fmt.Errorf("scan contact: %w", err)
		}
		contacts = append(contacts, contact)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list contacts: %w", err)
	}
	return contacts, nil
}
