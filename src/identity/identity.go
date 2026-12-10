// Package identity gère la clé Ed25519 durable d'un nœud : génération,
// persistance du seed (0600), chargement et signature/vérification.
// L'identité publique d'un nœud est ID(), dérivée de sa clé publique.
package identity

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// keyFilePerm restreint le fichier de clé au seul propriétaire du nœud.
const keyFilePerm = 0o600

// Identity est une paire de clés Ed25519. La clé privée ne quitte jamais le package.
type Identity struct {
	private ed25519.PrivateKey
	public  ed25519.PublicKey
}

// Generate crée une identité éphémère en mémoire, sans persistance.
func Generate() (*Identity, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate identity: %w", err)
	}
	return &Identity{private: priv, public: priv.Public().(ed25519.PublicKey)}, nil
}

// fromSeed reconstruit une identité depuis un seed Ed25519 de 32 octets,
// le format stocké dans le fichier de clé.
func fromSeed(seed []byte) (*Identity, error) {
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("identity seed must be %d bytes, got %d", ed25519.SeedSize, len(seed))
	}
	priv := ed25519.NewKeyFromSeed(seed)
	return &Identity{private: priv, public: priv.Public().(ed25519.PublicKey)}, nil
}

// Load lit le seed depuis path. Tout fichier absent, tronqué ou trop long
// est une erreur : jamais de régénération silencieuse.
func Load(path string) (*Identity, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("load identity %s: %w", path, err)
	}
	id, err := fromSeed(data)
	if err != nil {
		return nil, fmt.Errorf("load identity %s: %w", path, err)
	}
	return id, nil
}

// LoadOrCreate charge l'identité depuis path, ou en génère une nouvelle
// et la persiste si le fichier n'existe pas encore.
func LoadOrCreate(path string) (*Identity, error) {
	id, err := Load(path)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	id, err = Generate()
	if err != nil {
		return nil, err
	}
	if err := Save(id, path); err != nil {
		return nil, err
	}
	return id, nil
}

// Save persiste le seed de id dans path (perm 0600) via un fichier
// temporaire renommé : un crash pendant l'écriture ne laisse pas
// de clé tronquée à la place de l'ancienne.
func Save(id *Identity, path string) error {
	if id == nil {
		return errors.New("save identity: nil identity")
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".identity-*")
	if err != nil {
		return fmt.Errorf("save identity %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(keyFilePerm); err != nil {
		tmp.Close()
		return fmt.Errorf("save identity %s: %w", path, err)
	}
	if _, err := tmp.Write(id.private.Seed()); err != nil {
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

// PublicKey retourne une copie de la clé publique (32 octets).
func (id *Identity) PublicKey() ed25519.PublicKey {
	return ed25519.PublicKey(bytes.Clone(id.public))
}

// ID est l'identifiant stable du nœud : les 16 premiers octets du
// SHA-256 de la clé publique, même dérivation que envelope.Fingerprint.
func (id *Identity) ID() [16]byte {
	sum := sha256.Sum256(id.public)
	var out [16]byte
	copy(out[:], sum[:16])
	return out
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
