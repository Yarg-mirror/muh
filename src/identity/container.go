package identity

import (
	"crypto/ed25519"
	"encoding/binary"
	"fmt"
	"os"
)

// Conteneur fichier externe du seed chiffré (T1.8, option).
// Format binaire (tous les entiers en big-endian) :
//
//	[version 1][iterations 4][len(salt) 2][salt][len(nonce) 2][nonce]
//	[len(ciphertext) 2][ciphertext]
//
// Fichier créé en 0600.
const (
	encryptedSeedFilePerm = 0o600
	seedFileVersionSize   = 1
	seedFileIterSize      = 4
	seedFileLenSize       = 2
	seedFileHeaderSize    = seedFileVersionSize + seedFileIterSize + 3*seedFileLenSize
	seedMaxFieldLen       = 0xFFFF
)

// SaveEncryptedSeedFile écrit un EncryptedSeed dans un fichier externe.
func SaveEncryptedSeedFile(path string, enc EncryptedSeed) error {
	raw, err := encodeEncryptedSeedFile(enc)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, raw, encryptedSeedFilePerm); err != nil {
		return fmt.Errorf("save encrypted seed file %s: %w", path, err)
	}
	if err := os.Chmod(path, encryptedSeedFilePerm); err != nil {
		return fmt.Errorf("chmod encrypted seed file %s: %w", path, err)
	}
	return nil
}

func encodeEncryptedSeedFile(enc EncryptedSeed) ([]byte, error) {
	if enc.Version < 0 || enc.Version > 0xFF {
		return nil, fmt.Errorf("encrypted seed version out of range: %d", enc.Version)
	}
	if len(enc.Salt) > seedMaxFieldLen || len(enc.Nonce) > seedMaxFieldLen ||
		len(enc.Ciphertext) > seedMaxFieldLen {
		return nil, fmt.Errorf("encrypted seed field too large")
	}
	if enc.Iterations < 0 {
		return nil, fmt.Errorf("encrypted seed iterations negative")
	}
	out := make([]byte, 0, seedFileHeaderSize+len(enc.Salt)+len(enc.Nonce)+len(enc.Ciphertext))
	out = append(out, byte(enc.Version))
	out = binary.BigEndian.AppendUint32(out, uint32(enc.Iterations))
	out = appendField(out, enc.Salt)
	out = appendField(out, enc.Nonce)
	out = appendField(out, enc.Ciphertext)
	return out, nil
}

func appendField(out, field []byte) []byte {
	out = binary.BigEndian.AppendUint16(out, uint16(len(field)))
	return append(out, field...)
}

// LoadEncryptedSeedFile lit un EncryptedSeed depuis un fichier externe.
func LoadEncryptedSeedFile(path string) (EncryptedSeed, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return EncryptedSeed{}, fmt.Errorf("load encrypted seed file %s: %w", path, err)
	}
	return decodeEncryptedSeedFile(raw)
}

func decodeEncryptedSeedFile(raw []byte) (EncryptedSeed, error) {
	if len(raw) < seedFileHeaderSize {
		return EncryptedSeed{}, fmt.Errorf("encrypted seed file too short")
	}
	fields, offset, err := readSeedFileFields(raw)
	if err != nil {
		return EncryptedSeed{}, err
	}
	if offset != len(raw) {
		return EncryptedSeed{}, fmt.Errorf("encrypted seed file has trailing bytes")
	}
	return EncryptedSeed{
		Version:    int(raw[0]),
		Iterations: int(binary.BigEndian.Uint32(raw[1:5])),
		Salt:       fields[0],
		Nonce:      fields[1],
		Ciphertext: fields[2],
	}, nil
}

// readSeedFileFields lit salt, nonce et ciphertext depuis raw à partir
// de l'offset 5, retournant les trois champs et la nouvelle offset.
func readSeedFileFields(raw []byte) ([3][]byte, int, error) {
	var fields [3][]byte
	offset := 5
	var err error
	for idx := range fields {
		fields[idx], offset, err = readField(raw, offset)
		if err != nil {
			return fields, offset, err
		}
	}
	return fields, offset, nil
}

func readField(raw []byte, offset int) ([]byte, int, error) {
	if offset+seedFileLenSize > len(raw) {
		return nil, offset, fmt.Errorf("encrypted seed file truncated")
	}
	size := int(binary.BigEndian.Uint16(raw[offset : offset+seedFileLenSize]))
	offset += seedFileLenSize
	if offset+size > len(raw) {
		return nil, offset, fmt.Errorf("encrypted seed file truncated")
	}
	return append([]byte(nil), raw[offset:offset+size]...), offset + size, nil
}

// VerifySeedMatchesChecksum vérifie que la clé publique dérivée du seed
// correspond au checksum stocké (clé publique de la ligne identity).
func VerifySeedMatchesChecksum(seed, checksum []byte) bool {
	if len(seed) != ed25519.SeedSize || len(checksum) != ed25519.PublicKeySize {
		return false
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	return string(pub) == string(checksum)
}
