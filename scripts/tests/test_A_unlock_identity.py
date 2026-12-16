#!/usr/bin/env python3
"""B. Déverrouillage et identité utilisateur (tests 15–30).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre un nœud web 34580 ; passphrase vide -> 400.
3. Unlock avec passphrase -> 200 {"status":"unlocked"} ; /api/v1/identity -> 200
   avec pubkey + fingerprint 32 hex.
4. Double unlock -> 409 ; DELETE /unlock -> 405.
5. Redémarre (verrouillé) : mauvaise passphrase -> 400, 2e immédiate -> 429,
   no_passphrase sur ligne existante -> 409, has_identity true.
"""
import os
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from sub.common import Node, TestCase, http


class UnlockIdentity(TestCase):
    title = "B. Déverrouillage et identité utilisateur"
    nodes = 2

    def run(self):
        node = Node(0, 34560, 34580, "web", "B0")
        node.start()
        try:
            ok = True
            # 18. passphrase vide refusée
            ok &= http(34580, "/api/v1/unlock", "POST",
                       {"passphrase": ""})[0] == 400
            # 15. création avec passphrase (attendre le délai anti-rejeu)
            time.sleep(1.1)
            status, body = node.unlock("secret")
            ok &= status == 200 and body == {"status": "unlocked"}
            # 26/27. identity + fingerprint
            status, ident = http(34580, "/api/v1/identity")
            ok &= status == 200 and "pubkey" in ident and len(ident["fingerprint"]) == 32
            # 24. déjà déverrouillé -> 409
            time.sleep(1.1)
            ok &= http(34580, "/api/v1/unlock", "POST",
                       {"passphrase": "secret"})[0] == 409
            # 25. méthode invalide -> 405
            ok &= http(34580, "/api/v1/unlock", "DELETE")[0] == 405
            # 21. mauvaise passphrase -> 400 (après redémarrage verrouillé)
            node.stop()
            node.start()
            time.sleep(1.1)
            ok &= http(34580, "/api/v1/unlock", "POST",
                       {"passphrase": "wrong"})[0] == 400
            # 23. trop tôt -> 429
            ok &= http(34580, "/api/v1/unlock", "POST",
                       {"passphrase": "wrong"})[0] == 429
            # 20. no_passphrase sur ligne existante -> 409
            time.sleep(1.1)
            ok &= http(34580, "/api/v1/unlock", "POST",
                       {"no_passphrase": True})[0] == 409
            # 29. has_identity true après redémarrage verrouillé
            status, body = http(34580, "/api/v1/unlock")
            ok &= status == 200 and body == {"has_identity": True}
            return ok
        finally:
            node.stop()


if __name__ == "__main__":
    UnlockIdentity().main()
