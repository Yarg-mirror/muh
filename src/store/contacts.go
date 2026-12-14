package store

import (
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"fmt"

	"github.com/Yarg-mirror/muh/src/identity"
)

// ContactState is a closed contact state for the mutual-acceptation
// exchange (CONTACT_OFFER). The zero value is not a valid state.
type ContactState string

// Contact states for the mutual-acceptation exchange (CONTACT_OFFER).
const (
	ContactStateCandidate ContactState = "candidate"
	ContactStateOutgoing  ContactState = "outgoing"
	ContactStateIncoming  ContactState = "incoming"
	ContactStateAccepted  ContactState = "accepted"
	ContactStateRefused   ContactState = "refused"
)

// Valid reports whether state is one of the four exchange states.
func (state ContactState) Valid() bool {
	switch state {
	case ContactStateCandidate, ContactStateOutgoing,
		ContactStateIncoming, ContactStateAccepted, ContactStateRefused:
		return true
	default:
		return false
	}
}

// Contact is a manually added node identity, seen or not yet seen.
type Contact struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Nickname   string       `json:"nickname"`
	Pubkey     string       `json:"pubkey"`
	LastSeen   string       `json:"lastseen"`
	State      ContactState `json:"state"`
	OfferNonce string       `json:"offer_nonce"`
}

// validateContactFields checks the state/nonce coupling before a
// write: candidate and accepted never carry a nonce, outgoing
// always carries a hex nonce, incoming and refused carry one only
// when the contact came from an offer (a first message leaves it
// empty); refused keeps the refused offer nonce for replay matching.
func validateContactFields(contact Contact) error {
	if !contact.State.Valid() {
		return fmt.Errorf("invalid contact state %q", contact.State)
	}
	switch contact.State {
	case ContactStateCandidate, ContactStateAccepted:
		if contact.OfferNonce != "" {
			return fmt.Errorf("contact state %s must not carry an offer nonce", contact.State)
		}
	case ContactStateOutgoing:
		if !validOfferNonceHex(contact.OfferNonce) {
			return fmt.Errorf("outgoing contact requires a hex offer nonce")
		}
	case ContactStateIncoming, ContactStateRefused:
		if contact.OfferNonce != "" && !validOfferNonceHex(contact.OfferNonce) {
			return fmt.Errorf("incoming contact offer nonce must be hex")
		}
	}
	return validateContactID(contact)
}

// validateContactID checks ID against the fingerprint of a real
// 32-byte public key. Placeholder pubkeys (legacy rows, tests)
// carry no derived ID and pass unchecked.
func validateContactID(contact Contact) error {
	rawPubkey, err := base64.StdEncoding.DecodeString(contact.Pubkey)
	if err != nil || len(rawPubkey) != ed25519.PublicKeySize {
		return nil
	}
	want := identity.FingerprintOf(ed25519.PublicKey(rawPubkey)).Hex()
	if contact.ID != want {
		return fmt.Errorf("contact id %q does not match its public key fingerprint", contact.ID)
	}
	return nil
}

func validOfferNonceHex(nonce string) bool {
	if nonce == "" {
		return false
	}
	_, err := hex.DecodeString(nonce)
	return err == nil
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
	if err := validateContactFields(contact); err != nil {
		return Contact{}, fmt.Errorf("upsert contact: %w", err)
	}
	return s.execUpsertContact(contact)
}

func (s *Store) execUpsertContact(contact Contact) (Contact, error) {
	const query = `INSERT INTO contact (id, name, nickname, pubkey, lastseen, state, offer_nonce)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET pubkey = excluded.pubkey
		RETURNING ` + contactColumns
	stored, err := scanContact(s.db.QueryRow(query,
		contact.ID, contact.Name, contact.Nickname,
		contact.Pubkey, contact.LastSeen, contact.State, contact.OfferNonce))
	if err != nil {
		return Contact{}, fmt.Errorf("upsert contact: %w", err)
	}
	return stored, nil
}

func scanContact(row interface{ Scan(dest ...any) error }) (Contact, error) {
	var contact Contact
	if err := row.Scan(&contact.ID, &contact.Name, &contact.Nickname, &contact.Pubkey,
		&contact.LastSeen, &contact.State, &contact.OfferNonce); err != nil {
		return Contact{}, err
	}
	if !contact.State.Valid() {
		return Contact{}, fmt.Errorf("invalid contact state %q", contact.State)
	}
	return contact, nil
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

	if err := validateContactFields(contact); err != nil {
		return Contact{}, fmt.Errorf("update contact: %w", err)
	}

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
		contact, err := scanContact(rows)
		if err != nil {
			return nil, fmt.Errorf("scan contact: %w", err)
		}
		contacts = append(contacts, contact)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list contacts: %w", err)
	}
	return contacts, nil
}
