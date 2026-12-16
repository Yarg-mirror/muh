#!/usr/bin/env python3
"""D. Mesh : handshake, découverte, paires (tests 46–57, 69–70).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre A(web 34560), B(web 34561, bootstrap A), C(web 34562, bootstrap B),
   D(headless 34563, bootstrap A) ; déverrouille les nœuds web.
3. Vérifie bootstrap A↔B et découverte transitive C→A via B, POST /peer,
   adresses invalides -> 400.
4. Arrêt/relance de B -> reconnexion ; arrêt B -> GOODBYE retire B des pairs.
5. Champs /api/v1/peers présents ; nom annoncé (M-b) visible.
"""
import os
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from sub.common import Node, TestCase, http, wait_for


class MeshDiscovery(TestCase):
    title = "D. Mesh : handshake, découverte, paires"
    nodes = 4

    def run(self):
        a = Node(0, 34560, 34580, "web", "M-a").start()
        b = Node(1, 34561, 34581, "web", "M-b", extra=[]).start(
            bootstrap="127.0.0.1:34560")
        c = Node(2, 34562, 34582, "web", "M-c").start(
            bootstrap="127.0.0.1:34561")
        d = Node(3, 34563, 0, "headless", "M-d").start(
            bootstrap="127.0.0.1:34560")
        try:
            a.unlock("p-a"); b.unlock("p-b"); c.unlock("p-c")
            ok = True
            # 46 bootstrap : A et B se voient
            ok &= wait_for(lambda: len(a.peers()) >= 1 and len(b.peers()) >= 1, 10)
            # 47 découverte transitive : C apprend A via B
            ok &= wait_for(lambda: len(c.peers()) >= 2, 10)
            # 49 POST /peer connexion
            ok &= http(34580, "/api/v1/peer", "POST",
                       {"address": "127.0.0.1:34562"})[0] == 200
            # 50-52 adresses invalides
            ok &= http(34580, "/api/v1/peer", "POST",
                       {"address": "not-an-addr"})[0] == 400
            ok &= http(34580, "/api/v1/peer", "POST",
                       {"address": "127.0.0.1:99999"})[0] == 400
            ok &= http(34580, "/api/v1/peer", "POST", {"address": ""})[0] == 400
            # 53 reconnexion après arrêt
            b.stop()
            time.sleep(1.5)
            b.start(bootstrap="127.0.0.1:34560")
            ok &= wait_for(lambda: any(p["address"] == "127.0.0.1:34561"
                                       for p in a.peers()), 15)
            # 54 GOODBYE propre -> A retire B
            b.stop()
            ok &= wait_for(lambda: not any(p["address"] == "127.0.0.1:34561"
                                           for p in a.peers()), 20)
            # 70 champs de /peers
            for peer in a.peers():
                ok &= "address" in peer and "name" in peer and "id" in peer
            # 57 nom annoncé visible
            b.start(bootstrap="127.0.0.1:34560")
            time.sleep(1.1); b.unlock("p-b")
            ok &= wait_for(lambda: any(p["name"] == "M-b" for p in a.peers()), 15)
            return ok
        finally:
            for node in (a, b, c, d):
                node.stop()


if __name__ == "__main__":
    MeshDiscovery().main()
