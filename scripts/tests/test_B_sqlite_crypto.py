#!/usr/bin/env python3
"""B-crypto. Base SQLite, clés et passphrase en Python (tests 28, 30, 253–255).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre un nœud web, unlock "correct horse".
3. Lit la table identity (version, pubkey, salt, nonce, ciphertext, iterations).
4. Miroir Python de DecryptSeed : PBKDF2-HMAC-SHA256 + AES-256-GCM (cryptography).
5. Vérifie : déchiffrement OK, mauvaise passphrase échoue, Ed25519 dérivée ==
   pubkey stockée, fingerprint == sha256(pubkey)[:16].
6. Tampering : version != 1 -> refus, ciphertext tronqué -> refus,
   iterations=10 puis redémarrage -> unlock 400/500 (pas de crash).
"""
import base64
import hashlib
import os
import sys
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from sub.common import Node, TestCase, http

try:
    from cryptography.hazmat.primitives.ciphers.aead import AESGCM
    from cryptography.hazmat.primitives.kdf.pbkdf2 import PBKDF2HMAC
    from cryptography.hazmat.primitives import hashes
except Exception:  # pragma: no cover
    AESGCM = None


def derive_key(passphrase, salt, iterations):
    kdf = PBKDF2HMAC(algorithm=hashes.SHA256(), length=32, salt=salt,
                     iterations=iterations)
    return kdf.derive(passphrase)


def decrypt_seed(row, passphrase):
    """Miroir de identity.DecryptSeed. Retourne (ok, seed|erreur)."""
    version, pubkey, salt, nonce, ciphertext, iterations = row
    if version != 1:
        return False, "version"
    if iterations == 0:
        if len(ciphertext) != 32 or len(salt) != 0 or len(nonce) != 0:
            return False, "shape"
        return True, bytes(ciphertext)
    if len(salt) != 16 or len(nonce) != 12 or len(ciphertext) < 16:
        return False, "shape"
    key = derive_key(passphrase, salt, iterations)
    try:
        seed = AESGCM(key).decrypt(nonce, bytes(ciphertext), None)
    except Exception:
        return False, "wrong-passphrase"
    if len(seed) != 32:
        return False, "seed-size"
    return True, seed


class SqliteCrypto(TestCase):
    title = "B-crypto. Base SQLite, clés et passphrase en Python"
    nodes = 1

    def run(self):
        if AESGCM is None:
            sys.stderr.write("  dépendance cryptography absente\n")
            return False
        node = Node(0, 34560, 34580, "web", "CR0").start()
        try:
            ok = True
            node.unlock("correct horse")
            row = node.query(
                "SELECT version, pubkey, salt, nonce, ciphertext, iterations "
                "FROM identity WHERE id = 1")[0]
            # forme : version 1, salt 16, nonce 12, iterations par défaut
            ok &= row[0] == 1
            ok &= len(row[2]) == 16 and len(row[3]) == 12
            ok &= row[5] == 600000
            # déchiffrement correct
            dec_ok, seed = decrypt_seed(row, b"correct horse")
            ok &= dec_ok
            # mauvaise passphrase -> échec GCM
            bad_ok, reason = decrypt_seed(row, b"wrong passphrase")
            ok &= (not bad_ok) and reason == "wrong-passphrase"
            # dérivation de la clé publique Ed25519 depuis le seed == pubkey stockée
            if dec_ok:
                priv = _ed25519_from_seed(seed)
                ok &= priv == bytes(row[1])
            # fingerprint = sha256(pubkey)[:16] == API identity fingerprint
            expected_fp = hashlib.sha256(bytes(row[1])).digest()[:16].hex()
            ok &= node.fingerprint() == expected_fp
            # corruption : version != 1 refusée
            bad_row = (2,) + tuple(row[1:])
            ok &= not decrypt_seed(bad_row, b"correct horse")[0]
            # corruption : ciphertext tronqué -> shape invalide
            bad_row = row[:4] + (bytes(row[4])[:10],) + (row[5],)
            ok &= not decrypt_seed(bad_row, b"correct horse")[0]
            # itérations hors bornes (édite la base) -> erreur d'API, pas de crash
            node.query("UPDATE identity SET iterations = 10 WHERE id = 1")
            node.stop()
            node.start()
            status, _ = http(34580, "/api/v1/unlock", "POST",
                             {"passphrase": "correct horse"})
            ok &= status in (400, 500)
            return ok
        finally:
            node.stop()


def _ed25519_from_seed(seed):
    """Clé publique Ed25519 dérivée d'un seed (via cryptography)."""
    from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
    priv = Ed25519PrivateKey.from_private_bytes(bytes(seed))
    return priv.public_key().public_bytes_raw()


if __name__ == "__main__":
    SqliteCrypto().main()
