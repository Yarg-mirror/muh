// Package identity gère la clé Ed25519 durable d'un nœud : paire base64
// base.key (seed privé, 0600) / base.pub (clé publique, 0644), chargée
// avec vérification ; l'identité publique est ID(), dérivée de la clé.
package identity

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrWrongPassphrase est retournée lorsque la passphrase fournie ne permet pas
// de déchiffrer le seed (échec PBKDF2 / AES-GCM).
var ErrWrongPassphrase = errors.New("wrong passphrase")

// keyFilePerm restreint le fichier de clé privée au seul propriétaire.
const keyFilePerm = 0o600

// pubFilePerm laisse la clé publique lisible par tous : elle n'est pas secrète.
const pubFilePerm = 0o644

// PasswordIterations est le nombre d'itérations PBKDF2 par défaut pour le
// chiffrement du seed au repos (600 000).
const PasswordIterations = 600000

const (
	SeedFormatVersion     = 1
	MinPasswordIterations = 100000
	MaxPasswordIterations = 2000000
	saltSize              = 16
	nonceSize             = 12
	aesKeySize            = 32
	gcmTagSize            = 16
)

// EncryptedSeed représente un seed chiffré au repos.
type EncryptedSeed struct {
	Version    int    // 1
	Salt       []byte // 16 octets, aléatoire (non nil)
	Nonce      []byte // 12 octets, aléatoire (non nil)
	Ciphertext []byte // seed chiffré AES-256-GCM
	Iterations int    // 0 = pas de passphrase
}

// EncryptSeed chiffre un seed au repos avec PBKDF2 + AES-256-GCM.
// randomBytes renvoie n octets aléatoires cryptographiques.
func randomBytes(n int, label string) ([]byte, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("generate %s: %w", label, err)
	}
	return buf, nil
}

// newAESGCM dérive la clé PBKDF2 et retourne l'AEAD AES-256-GCM.
func newAESGCM(passphrase, salt []byte, iterations int) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, string(passphrase), salt, iterations, aesKeySize)
	if err != nil {
		return nil, fmt.Errorf("derive key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create aes block: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return gcm, nil
}

func EncryptSeed(seed, passphrase []byte, iterations int) (EncryptedSeed, error) {
	if iterations == 0 {
		return plainSeedContainer(seed), nil
	}
	if err := validateIterations(iterations); err != nil {
		return EncryptedSeed{}, err
	}
	salt, nonce, err := randomSaltNonce()
	if err != nil {
		return EncryptedSeed{}, err
	}
	gcm, err := newAESGCM(passphrase, salt, iterations)
	if err != nil {
		return EncryptedSeed{}, err
	}
	return EncryptedSeed{
		Version: SeedFormatVersion, Salt: salt, Nonce: nonce,
		Ciphertext: gcm.Seal(nil, nonce, seed, nil), Iterations: iterations,
	}, nil
}

// randomSaltNonce tire un sel et un nonce aléatoires pour AES-GCM.
func randomSaltNonce() ([]byte, []byte, error) {
	salt, err := randomBytes(saltSize, "salt")
	if err != nil {
		return nil, nil, err
	}
	nonce, err := randomBytes(nonceSize, "nonce")
	if err != nil {
		return nil, nil, err
	}
	return salt, nonce, nil
}

// plainSeedContainer encadre un seed sans chiffrement (iterations=0).
func plainSeedContainer(seed []byte) EncryptedSeed {
	return EncryptedSeed{
		Version:    SeedFormatVersion,
		Salt:       []byte{},
		Nonce:      []byte{},
		Ciphertext: append([]byte(nil), seed...),
		Iterations: 0,
	}
}

func validateIterations(iterations int) error {
	if iterations < MinPasswordIterations || iterations > MaxPasswordIterations {
		return fmt.Errorf("iterations must be between %d and %d", MinPasswordIterations, MaxPasswordIterations)
	}
	return nil
}

// decryptPlainSeed valide et retourne le seed brut (iterations=0).
func decryptPlainSeed(enc EncryptedSeed) ([]byte, error) {
	if len(enc.Ciphertext) != ed25519.SeedSize {
		return nil, fmt.Errorf("iterations=0 requires ciphertext equal to raw seed (%d bytes), got %d", ed25519.SeedSize, len(enc.Ciphertext))
	}
	if len(enc.Salt) != 0 {
		return nil, fmt.Errorf("iterations=0 requires empty salt, got %d bytes", len(enc.Salt))
	}
	if len(enc.Nonce) != 0 {
		return nil, fmt.Errorf("iterations=0 requires empty nonce, got %d bytes", len(enc.Nonce))
	}
	return append([]byte(nil), enc.Ciphertext...), nil // copy, never internal slice
}

// DecryptSeed déchiffre un seed chiffré au repos avec AES‑GCM.
func DecryptSeed(enc EncryptedSeed, passphrase []byte) ([]byte, error) {
	if err := validateEncryptedSeed(enc); err != nil {
		return nil, err
	}
	if enc.Iterations == 0 {
		return decryptPlainSeed(enc)
	}
	gcm, err := newAESGCM(passphrase, enc.Salt, enc.Iterations)
	if err != nil {
		return nil, err
	}
	plaintext, err := gcm.Open(nil, enc.Nonce, enc.Ciphertext, nil)
	if err != nil {
		// Échec de déchiffrement authentifié = mauvaise passphrase ou ciphertext corrompu.
		return nil, ErrWrongPassphrase
	}
	return plaintext, nil
}

// validateEncryptedSeed vérifie la version et la forme des blobs.
func validateEncryptedSeed(enc EncryptedSeed) error {
	if enc.Version != SeedFormatVersion {
		return fmt.Errorf("EncryptedSeed version must be %d, got %d", SeedFormatVersion, enc.Version)
	}
	if enc.Iterations == 0 {
		return nil
	}
	if len(enc.Salt) != saltSize || len(enc.Nonce) != nonceSize || len(enc.Ciphertext) < gcmTagSize {
		return fmt.Errorf("iterations>0 requires salt (%d), nonce (%d), and ciphertext with auth tag (>=%d bytes)", saltSize, nonceSize, gcmTagSize)
	}
	return nil
}

// Identity est une paire de clés Ed25519. La clé privée ne quitte
// jamais le package ; la clé publique est toujours dérivée de la
// privée, jamais stockée séparément.
type Identity struct {
	private ed25519.PrivateKey
}

// Generate crée une identité éphémère en mémoire, sans persistance.
func Generate() (*Identity, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate identity: %w", err)
	}
	return &Identity{private: priv}, nil
}

// SeedBytes retourne une copie du seed Ed25519 de 32 octets de l'identité.
func (id *Identity) SeedBytes() []byte {
	seed := make([]byte, ed25519.SeedSize)
	copy(seed, id.private.Seed())
	return seed
}

// FromSeed reconstruit une identité depuis un seed Ed25519 de 32 octets
// (contrepartie exportée de fromSeed pour le stockage en base).
func FromSeed(seed []byte) (*Identity, error) {
	return fromSeed(seed)
}

// fromSeed reconstruit une identité depuis un seed Ed25519 de 32 octets,
// le format décodé depuis le fichier .key en base64.
func fromSeed(seed []byte) (*Identity, error) {
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("identity seed must be %d bytes, got %d", ed25519.SeedSize, len(seed))
	}
	priv := ed25519.NewKeyFromSeed(seed)
	return &Identity{private: priv}, nil
}

// keyPath et pubPath dérivent les deux fichiers de la paire depuis base :
// Load, Save et LoadOrCreate ne prennent que cette base, sans extension.
func keyPath(base string) string { return base + ".key" }
func pubPath(base string) string { return base + ".pub" }

// Load reconstruit l'identité depuis la paire base64 : la clé publique
// du .pub doit égaler celle dérivée du seed, sinon erreur.
func Load(base string) (*Identity, error) {
	id, err := loadKey(keyPath(base))
	if err != nil {
		return nil, err
	}
	pub, err := loadPub(pubPath(base))
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(pub, id.publicKey()) {
		return nil, fmt.Errorf("load identity %s: public key in .pub does not match .key", base)
	}
	return id, nil
}

func loadKey(path string) (*Identity, error) {
	seed, err := decodeBase64File(path)
	if err != nil {
		return nil, err
	}
	id, err := fromSeed(seed)
	if err != nil {
		return nil, fmt.Errorf("load identity %s: %w", path, err)
	}
	return id, nil
}

func loadPub(path string) (ed25519.PublicKey, error) {
	pub, err := decodeBase64File(path)
	if err != nil {
		return nil, err
	}
	if len(pub) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("load identity %s: public key must be %d bytes, got %d", path, ed25519.PublicKeySize, len(pub))
	}
	return ed25519.PublicKey(pub), nil
}

func decodeBase64File(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("load identity %s: %w", path, err)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("load identity %s: invalid base64: %w", path, err)
	}
	return decoded, nil
}

// LoadOrCreate charge la paire, ou en génère une si aucun fichier n'existe.
// Paire à moitié présente ou corrompue = erreur, jamais régénérée.
func LoadOrCreate(base string) (*Identity, error) {
	if exists(keyPath(base)) || exists(pubPath(base)) {
		return Load(base)
	}
	id, err := Generate()
	if err != nil {
		return nil, err
	}
	if err := Save(id, base); err != nil {
		return nil, err
	}
	return id, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Save écrit base.key (seed, 0600) et base.pub (clé publique, 0644) via
// temporaires renommés : un crash ne laisse pas de fichier tronqué.
func Save(id *Identity, base string) error {
	if id == nil {
		return errors.New("save identity: nil identity")
	}
	keyData := append([]byte(base64.StdEncoding.EncodeToString(id.private.Seed())), '\n')
	if err := writeAtomic(keyPath(base), keyData, keyFilePerm); err != nil {
		return err
	}
	pubData := append([]byte(base64.StdEncoding.EncodeToString(id.publicKey())), '\n')
	return writeAtomic(pubPath(base), pubData, pubFilePerm)
}

func writeAndCloseTemp(tmp *os.File, tmpName, path string, data []byte) error {
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("save identity %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("save identity %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("save identity %s: %w", path, err)
	}
	return nil
}

func writeAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".identity-*")
	if err != nil {
		return fmt.Errorf("save identity %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return fmt.Errorf("save identity %s: %w", path, err)
	}
	return writeAndCloseTemp(tmp, tmpName, path, data)
}

// publicKey dérive la clé publique de la privée, sans copie.
func (id *Identity) publicKey() ed25519.PublicKey {
	return id.private.Public().(ed25519.PublicKey)
}

// PublicKey retourne une copie de la clé publique (32 octets).
func (id *Identity) PublicKey() ed25519.PublicKey {
	return ed25519.PublicKey(bytes.Clone(id.publicKey()))
}

// Fingerprint est l'identifiant 16 octets d'une clé publique :
// les 16 premiers octets de son SHA-256. Le zéro est la sentinelle
// « aucun fingerprint », jamais produit par une vraie clé.
type Fingerprint [16]byte

// Hex retourne la forme hexadécimale minuscule du fingerprint.
func (fingerprint Fingerprint) Hex() string {
	return hex.EncodeToString(fingerprint[:])
}

// IsZero rapporte si le fingerprint est la sentinelle zéro.
func (fingerprint Fingerprint) IsZero() bool {
	return fingerprint == Fingerprint{}
}

// ParseFingerprintHex parse un fingerprint hexadécimal de 32 caractères.
func ParseFingerprintHex(text string) (Fingerprint, error) {
	if len(text) != 32 {
		return Fingerprint{}, fmt.Errorf("fingerprint must be 32 hex characters")
	}
	raw, err := hex.DecodeString(text)
	if err != nil {
		return Fingerprint{}, fmt.Errorf("fingerprint must be 32 hex characters: %w", err)
	}
	var fingerprint Fingerprint
	copy(fingerprint[:], raw)
	return fingerprint, nil
}

// FingerprintOf dérive l'identifiant d'une clé publique quelconque.
// Non réversible par construction.
func FingerprintOf(pub ed25519.PublicKey) Fingerprint {
	sum := sha256.Sum256(pub)
	var out Fingerprint
	copy(out[:], sum[:16])
	return out
}

// ID est l'identifiant stable du nœud : FingerprintOf de sa clé publique.
func (id *Identity) ID() Fingerprint {
	return FingerprintOf(id.publicKey())
}

// Sign produit la signature Ed25519 de message (64 octets).
func (id *Identity) Sign(message []byte) []byte {
	return ed25519.Sign(id.private, message)
}

// Verify rapporte si sig est une signature valide de message par pub.
// Une clé publique de mauvaise taille vaut rejet, jamais un panic.
func Verify(pub ed25519.PublicKey, message, sig []byte) bool {
	if len(pub) != ed25519.PublicKeySize {
		return false
	}
	return ed25519.Verify(pub, message, sig)
}
