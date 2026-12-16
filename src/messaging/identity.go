package messaging

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/Yarg-mirror/muh/src/identity"
	"github.com/Yarg-mirror/muh/src/log"
	"github.com/Yarg-mirror/muh/src/store"
)

// unlockMinDelay est le délai minimal entre deux tentatives de
// déverrouillage par passphrase.
const unlockMinDelay = time.Second

// maxUnlockAttempts est le nombre d'échecs avant arrêt du processus.
const maxUnlockAttempts = 3

// ErrUnlockTooSoon est retournée lorsqu'une tentative arrive trop tôt.
var ErrUnlockTooSoon = errors.New("unlock attempt too soon")

// fatalExit est remplacé dans les tests pour éviter os.Exit.
var fatalExit = func(code int) { os.Exit(code) }

// ensureSeed returns seed, or the plain decrypted seed from the row when
// seed is nil (iterations==0 auto-unlock path).
func ensureSeed(row store.IdentityRow, seed []byte) ([]byte, error) {
	if seed != nil {
		return seed, nil
	}
	return identity.DecryptSeed(encryptedSeedFromRow(row), nil)
}

// encryptedSeedFromRow converts a stored row to the decrypt input.
func encryptedSeedFromRow(row store.IdentityRow) identity.EncryptedSeed {
	return identity.EncryptedSeed{
		Version:    row.Version,
		Salt:       row.Salt,
		Nonce:      row.Nonce,
		Ciphertext: row.Ciphertext,
		Iterations: row.Iterations,
	}
}

// ErrEmptyPassphrase est retournée pour une passphrase vide sans
// l'option explicite noPassphrase.
var ErrEmptyPassphrase = errors.New("empty passphrase")

// ErrNoIdentity est retournée quand aucune ligne identity n'existe.
var ErrNoIdentity = errors.New("no identity")

// IdentityStore est le stockage de la ligne identity (optionnel).
type IdentityStore interface {
	GetIdentityRow() (store.IdentityRow, bool, error)
	UpsertIdentityRow(row store.IdentityRow) error
}

// SetIdentityFile configure un conteneur fichier externe pour le seed
// chiffré (T1.8). Une ligne en base garde la précédence ; les écritures
// suivent le conteneur fichier. Doit être appelé avant Unlock/AutoUnlock.
func (s *Service) SetIdentityFile(path string) {
	s.userMu.Lock()
	defer s.userMu.Unlock()
	s.identityStore = newExternalIdentityStore(s.identityStore, path)
}

// SetLockedMode active le mode verrouillé (identité utilisateur requise).
func (s *Service) SetLockedMode(locked bool) {
	s.userMu.Lock()
	s.lockedMode = locked
	s.userMu.Unlock()
}

// IsLocked indique si le service attend une passphrase ou un
// auto-déverrouillage.
func (s *Service) IsLocked() bool {
	s.userMu.Lock()
	defer s.userMu.Unlock()
	return s.isLockedLocked()
}

func (s *Service) isLockedLocked() bool {
	if !s.lockedMode {
		return false
	}
	return s.userIdentity == nil
}

// UserFingerprint retourne le fingerprint hexadécimal de l'identité
// utilisateur déverrouillée, ou "" si verrouillé.
func (s *Service) UserFingerprint() string {
	s.userMu.Lock()
	defer s.userMu.Unlock()
	if s.userIdentity == nil {
		return ""
	}
	return s.userIdentity.ID().Hex()
}

// HasIdentity indique si une ligne identity existe en store (ou dans le
// fichier externe), indépendamment du verrouillage : sert au web à
// distinguer création et déverrouillage dans le formulaire.
func (s *Service) HasIdentity() bool {
	s.userMu.Lock()
	idStore := s.identityStore
	s.userMu.Unlock()
	if idStore == nil {
		return false
	}
	_, found, err := idStore.GetIdentityRow()
	if err != nil {
		log.Error("identity existence check failed", "error", err)
		return false
	}
	return found
}

// userPublicKeyLocked retourne la clé publique utilisateur (copie) ou nil.
// Caller must hold userMu.
func (s *Service) userPublicKeyLocked() ed25519.PublicKey {
	if s.userIdentity == nil {
		return nil
	}
	return s.userIdentity.PublicKey()
}

// ownUserPublicKey retourne la clé publique utilisateur ou nil.
func (s *Service) ownUserPublicKey() ed25519.PublicKey {
	s.userMu.Lock()
	defer s.userMu.Unlock()
	return s.userPublicKeyLocked()
}

// UserPublicKey retourne la clé publique utilisateur déverrouillée (copie)
// ou nil si verrouillé : utilisée par l'API pour distribuer la clé.
func (s *Service) UserPublicKey() ed25519.PublicKey {
	pub := s.ownUserPublicKey()
	if pub == nil {
		return nil
	}
	return append(ed25519.PublicKey(nil), pub...)
}

// Unlock est l'opération utilisateur (création ou déverrouillage).
func (s *Service) Unlock(passphrase []byte, noPassphrase bool) error {
	s.userMu.Lock()
	defer s.userMu.Unlock()
	if err := s.checkUnlockPreconditionsLocked(); err != nil {
		return err
	}
	idStore := s.identityStore
	row, found, err := idStore.GetIdentityRow()
	if err != nil {
		return fmt.Errorf("get identity row: %w", err)
	}
	if !found {
		return s.createIdentityLocked(idStore, passphrase, noPassphrase)
	}
	if noPassphrase {
		return ErrInvalidContactState
	}
	return s.decryptAndActivateLocked(row, passphrase)
}

// checkUnlockPreconditionsLocked vérifie l'état verrouillé, le délai
// anti-rejeu et la présence d'un store identité.
func (s *Service) checkUnlockPreconditionsLocked() error {
	if !s.lockedMode || s.userIdentity != nil {
		return ErrInvalidContactState
	}
	now := time.Now()
	if !s.lastAttempt.IsZero() && now.Sub(s.lastAttempt) < unlockMinDelay {
		return ErrUnlockTooSoon
	}
	s.lastAttempt = now
	if s.identityStore == nil {
		return ErrNoIdentity
	}
	return nil
}

// AutoUnlock déverrouille automatiquement une ligne existante
// iterations == 0 (opt-in sans passphrase). Ne crée rien.
func (s *Service) AutoUnlock() error {
	s.userMu.Lock()
	defer s.userMu.Unlock()
	if !s.lockedMode || s.userIdentity != nil {
		return ErrInvalidContactState
	}
	return s.autoUnlockLocked()
}

// autoUnlockLocked active l'identité stockée iterations==0 sans rien créer.
func (s *Service) autoUnlockLocked() error {
	if s.identityStore == nil {
		return ErrNoIdentity
	}
	row, found, err := s.identityStore.GetIdentityRow()
	if err != nil {
		return fmt.Errorf("get identity row: %w", err)
	}
	if !found || row.Iterations != 0 {
		return ErrInvalidContactState
	}
	return s.activateFromRowLocked(row, nil)
}

func (s *Service) createIdentityLocked(idStore IdentityStore, passphrase []byte, noPassphrase bool) error {
	if !noPassphrase && len(passphrase) == 0 {
		return ErrEmptyPassphrase
	}
	id, row, err := newIdentityRow(passphrase, noPassphrase)
	if err != nil {
		return err
	}
	if err := idStore.UpsertIdentityRow(row); err != nil {
		return fmt.Errorf("upsert identity row: %w", err)
	}
	s.activateIdentityLocked(id)
	return nil
}

// newIdentityRow génère une identité neuve et la ligne chiffrée associée.
func newIdentityRow(passphrase []byte, noPassphrase bool) (*identity.Identity,
	store.IdentityRow, error) {
	id, err := identity.Generate()
	if err != nil {
		return nil, store.IdentityRow{}, fmt.Errorf("generate identity: %w", err)
	}
	iterations := identity.PasswordIterations
	if noPassphrase {
		iterations = 0
	}
	enc, err := identity.EncryptSeed(id.SeedBytes(), passphrase, iterations)
	if err != nil {
		return nil, store.IdentityRow{}, fmt.Errorf("encrypt seed: %w", err)
	}
	return id, identityRowFromEncrypted(id, enc), nil
}

// identityRowFromEncrypted construit la ligne store depuis le chiffré.
func identityRowFromEncrypted(id *identity.Identity, enc identity.EncryptedSeed) store.IdentityRow {
	return store.IdentityRow{
		Version:    enc.Version,
		Pubkey:     id.PublicKey(),
		Salt:       enc.Salt,
		Nonce:      enc.Nonce,
		Ciphertext: enc.Ciphertext,
		Iterations: enc.Iterations,
	}
}

func (s *Service) decryptAndActivateLocked(row store.IdentityRow, passphrase []byte) error {
	enc := identity.EncryptedSeed{
		Version:    row.Version,
		Salt:       row.Salt,
		Nonce:      row.Nonce,
		Ciphertext: row.Ciphertext,
		Iterations: row.Iterations,
	}
	seed, err := identity.DecryptSeed(enc, passphrase)
	if err != nil {
		return s.decryptErrorLocked(err)
	}
	return s.activateFromRowLocked(row, seed)
}

// decryptErrorLocked maps a DecryptSeed error: wrong passphrase is counted
// and may terminate the process, any other error is returned as is.
func (s *Service) decryptErrorLocked(err error) error {
	if errors.Is(err, identity.ErrWrongPassphrase) {
		return s.handleWrongPassphraseLocked()
	}
	return err
}

func (s *Service) activateFromRowLocked(row store.IdentityRow, seed []byte) error {
	var err error
	seed, err = ensureSeed(row, seed)
	if err != nil {
		return err
	}
	id, err := identity.FromSeed(seed)
	if err != nil {
		return fmt.Errorf("derive identity from seed: %w", err)
	}
	// Conteneur fichier : le checksum PublicKey n'est pas stocké dans le
	// fichier ; pour la base il oblige la clé dérivée à correspondre.
	if len(row.Pubkey) > 0 && !equalPublicKeys(id.PublicKey(), row.Pubkey) {
		return fmt.Errorf("seed public key does not match stored checksum")
	}
	s.activateIdentityLocked(id)
	return nil
}

func (s *Service) activateIdentityLocked(id *identity.Identity) {
	s.userIdentity = id
	own := id.ID().Hex()
	s.mesh.SetUserIdentity(id)
	s.reseedSeqsFor(own)
}

// reseedSeqsFor recharge les compteurs de séquence depuis la base pour
// le fingerprint utilisateur déverrouillé. Caller may hold userMu.
func (s *Service) reseedSeqsFor(own string) {
	if s.store == nil || own == "" {
		return
	}
	seqs, err := s.store.OutgoingSeqs(own)
	if err != nil {
		log.Error("seed emission seq counters failed", "error", err)
		return
	}
	s.seqMu.Lock()
	s.seqs = seqs
	s.seqMu.Unlock()
}

func (s *Service) handleWrongPassphraseLocked() error {
	s.unlockAttempts++
	if s.unlockAttempts >= maxUnlockAttempts {
		log.Error("too many wrong passphrase attempts, shutting down")
		fatalExit(1)
	}
	return identity.ErrWrongPassphrase
}

// ownSenderFingerprint retourne le fingerprint que ce nœud utilise comme
// identité émettrice : l'identité utilisateur déverrouillée si présente,
// sinon le fingerprint transport du mesh (headless/legacy).
func (s *Service) ownSenderFingerprint() (identity.Fingerprint, bool) {
	if fp, ok := boundFingerprint(s.UserFingerprint()); ok {
		return fp, true
	}
	return ownFingerprintBytes(s.mesh.OwnPublicKey())
}

// peerBound est appelé par le mesh quand un USER_BINDING valide est
// accepté : le pair est désormais routable par son fingerprint utilisateur.
// On rejoue les messages en attente vers ce fingerprint utilisateur.
func (s *Service) peerBound(remote *net.UDPAddr, userFingerprint string) {
	if userFingerprint == "" {
		return
	}
	name := s.mesh.PeerLabel(remote.String())
	s.resendPending(remote, name, userFingerprint)
}

func equalPublicKeys(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
