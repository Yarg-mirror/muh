package messaging

import (
	"encoding/hex"

	"github.com/Yarg-mirror/muh/src/envelope"
	"github.com/Yarg-mirror/muh/src/store"
)

func pendingOfferState(state store.ContactState) bool {
	return state == store.ContactStateCandidate ||
		state == store.ContactStateOutgoing
}

func contactOfferNonce(contact store.Contact) (OfferNonce, bool) {
	raw, err := hex.DecodeString(contact.OfferNonce)
	if err != nil {
		return OfferNonce{}, false
	}
	return offerNonceFromBytes(raw)
}

func offerNonceFromBytes(raw []byte) (OfferNonce, bool) {
	if len(raw) != envelope.OfferNonceSize {
		return OfferNonce{}, false
	}
	var nonce OfferNonce
	copy(nonce[:], raw)
	return nonce, true
}

func offerNonceHex(raw []byte) string {
	nonce, ok := offerNonceFromBytes(raw)
	if !ok {
		return hex.EncodeToString(raw)
	}
	return nonce.Hex()
}

func (s *Service) refusedOffer(contactID string, offerNonce []byte) bool {
	if s.refusedOffers == nil {
		return false
	}
	nonce, ok := offerNonceFromBytes(offerNonce)
	if !ok {
		return false
	}
	key := refusedOfferKey{contactID: contactID, nonce: nonce}
	_, refused := s.refusedOffers[key]
	return refused
}

func (s *Service) forgetRefused(contactID string) {
	for key := range s.refusedOffers {
		if key.contactID == contactID {
			delete(s.refusedOffers, key)
		}
	}
}

func (s *Service) rememberRefused(contact store.Contact) {
	nonce, ok := contactOfferNonce(contact)
	if !ok {
		return
	}
	if s.refusedOffers == nil {
		s.refusedOffers = make(map[refusedOfferKey]struct{})
	}
	key := refusedOfferKey{contactID: contact.ID, nonce: nonce}
	s.refusedOffers[key] = struct{}{}
}
