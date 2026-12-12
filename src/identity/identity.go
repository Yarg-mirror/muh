// Package identity gère la clé Ed25519 durable d'un nœud : génération,
// persistance en paire de fichiers base64 (
// base.key = base64 du seed privé (0600), base.pub = base64 de la clé
// publique (0644)),
// chargement avec vérification de la paire, signature et vérification.
// L'identité publique d'un nœud est ID(), dérivée de sa clé publique.
package identity

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// keyFilePerm restreint le fichier de clé privée au seul propriétaire.
const keyFilePerm = 0o600

// pubFilePerm laisse la clé publique lisible par tous : elle n'est pas secrète.
const pubFilePerm = 0o644

// Identity est une paire de clés Ed25519. La clé privée ne quitte
// jamais le package.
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
// le format décodé depuis le fichier .key en base64.
func fromSeed(seed []byte) (*Identity, error) {
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("identity seed must be %d bytes, got %d", ed25519.SeedSize, len(seed))
	}
	priv := ed25519.NewKeyFromSeed(seed)
	return &Identity{private: priv, public: priv.Public().(ed25519.PublicKey)}, nil
}

// keyPath et pubPath dérivent les deux fichiers de la paire depuis base :
// Load, Save et LoadOrCreate ne prennent que cette base, sans extension.
func keyPath(base string) string { return base + ".key" }
func pubPath(base string) string { return base + ".pub" }

// Load reconvertit la paire base64 (base.key, base.pub) en identité :
// le seed décodé reconstruit la clé privée, et la clé publique du .pub
// doit être exactement celle dérivée du seed, sinon erreur.
func Load(base string) (*Identity, error) {
	id, err := loadKey(keyPath(base))
	if err != nil {
		return nil, err
	}
	pub, err := loadPub(pubPath(base))
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(pub, id.public) {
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

// LoadOrCreate charge la paire depuis base, ou génère et persiste une
// nouvelle paire si aucun des deux fichiers n'existe. Une paire à moitié
// présente ou corrompue est une erreur, jamais une régénération.
func LoadOrCreate(base string) (*Identity, error) {
	if !exists(keyPath(base)) && !exists(pubPath(base)) {
		id, err := Generate()
		if err != nil {
			return nil, err
		}
		if err := Save(id, base); err != nil {
			return nil, err
		}
		return id, nil
	}
	return Load(base)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Save écrit la paire base64 de id sous base.key (seed privé, 0600) et
// base.pub (clé publique, 0644), chacune via un temporaire renommé :
// un crash pendant l'écriture ne laisse pas de fichier tronqué.
func Save(id *Identity, base string) error {
	if id == nil {
		return errors.New("save identity: nil identity")
	}
	keyData := append([]byte(base64.StdEncoding.EncodeToString(id.private.Seed())), '\n')
	if err := writeAtomic(keyPath(base), keyData, keyFilePerm); err != nil {
		return err
	}
	pubData := append([]byte(base64.StdEncoding.EncodeToString(id.public)), '\n')
	return writeAtomic(pubPath(base), pubData, pubFilePerm)
}

// writeAndCloseTemp writes data to a temp file, closes it, and
// renames it over path.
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

// PublicKey retourne une copie de la clé publique (32 octets).
func (id *Identity) PublicKey() ed25519.PublicKey {
	return ed25519.PublicKey(bytes.Clone(id.public))
}

// Fingerprint dérive l'identifiant 16 octets d'une clé publique quelconque :
// les 16 premiers octets de son SHA-256. Non réversible par construction.
func Fingerprint(pub ed25519.PublicKey) [16]byte {
	sum := sha256.Sum256(pub)
	var out [16]byte
	copy(out[:], sum[:16])
	return out
}

// ID est l'identifiant stable du nœud : Fingerprint de sa clé publique.
func (id *Identity) ID() [16]byte {
	return Fingerprint(id.public)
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
