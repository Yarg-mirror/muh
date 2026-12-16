#!/usr/bin/env python3
"""E. Bindings : user_id visible, diffusion, rotation, déconnexion (71–92).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. A/B web avec bootstrap B -> A ; A unlock -> binding diffusé.
3. B unlock -> A et B voient le user_id de l'autre dans /peers.
4. C (non lié) rejoint : son user_id est vide chez A.
5. B s'arrête -> son user_id disparaît des pairs de A.
6. Renommage (POST /name) ; B redémarre (nouvelle clé transport) et se
   déverrouille -> user_id visible à nouveau.
"""
import os
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from sub.common import Node, TestCase, http, wait_for


class Bindings(TestCase):
    title = "E. Bindings USER_BINDING (user_id, diffusion, rotation)"
    nodes = 3

    def run(self):
        a = Node(0, 34560, 34580, "web", "E-a").start()
        b = Node(1, 34561, 34581, "web", "E-b").start(
            bootstrap="127.0.0.1:34560")
        try:
            ok = True
            a.unlock("pa")
            # 85 diffusion du binding au déverrouillage (A déjà connecté à B)
            ok &= wait_for(lambda: any(p["address"] == "127.0.0.1:34561"
                                       for p in a.peers()), 10)
            time.sleep(1.1)
            b.unlock("pb")
            ok &= wait_for(lambda: any(p.get("user_id") == a.fingerprint()
                                       for p in b.peers()), 10)
            # 90 user_id exposé
            ok &= any(p.get("user_id") == b.fingerprint() for p in a.peers())
            # 84 HELLO seul sans binding : un nœud non lié n'a pas de user_id
            c = Node(2, 34562, 34582, "web", "E-c").start(
                bootstrap="127.0.0.1:34560")
            ok &= wait_for(lambda: any(p["address"] == "127.0.0.1:34562"
                                       for p in a.peers()), 10)
            peers_c = [p for p in a.peers() if p["address"] == "127.0.0.1:34562"]
            ok &= peers_c and peers_c[0].get("user_id", "") == ""
            # 83 déconnexion retire l'index utilisateur
            b.stop()
            ok &= wait_for(lambda: not any(p["address"] == "127.0.0.1:34561"
                                           for p in a.peers()), 20)
            # 91 renommage propagé d'un pair lié
            a2 = http(34580, "/api/v1/name", "POST", {"name": "E-a2"})
            ok &= a2[0] == 200
            # rotation de clé transport : B redémarre (nouvelle clé transport)
            b.start(bootstrap="127.0.0.1:34560")
            time.sleep(1.1); b.unlock("pb")
            ok &= wait_for(lambda: any(p.get("user_id") == b.fingerprint()
                                       for p in a.peers()), 15)
            c.stop()
            return ok
        finally:
            for node in (a, b):
                node.stop()
            try:
                c.stop()
            except Exception:
                pass


if __name__ == "__main__":
    Bindings().main()
