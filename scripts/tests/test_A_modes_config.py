#!/usr/bin/env python3
"""A. Démarrage, modes et configuration (tests 1–14, 151, 173–190).

Étapes :
1. Nettoie /tmp/uchat, prépare 6 dossiers node_NN avec copie du binaire.
2. Démarre un nœud web (34580), un api-only (34581), un headless (34562).
3. Vérifie : web verrouillé (has_identity false), api-only locked GET / = 200,
   headless sans port web, api-only déverrouillé GET / = 404.
4. Déverrouille web + api-only, puis HTTP : sans JSON -> 415, JSON invalide -> 400,
   champ inconnu -> 400, route inconnue -> 404, GET / web = 200.
5. Arrête tout, retourne [OK] si toutes les réponses sont conformes.
"""
import os
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from sub.common import Node, TestCase, http, ROOT, setup_dirs, wait_for


class ModesConfig(TestCase):
    title = "A. Démarrage, modes et configuration"
    nodes = 3

    def run(self):
        nodes = [
            Node(0, 34560, 34580, "web", "W0"),
            Node(1, 34561, 34581, "apionly", "A1"),
            Node(2, 34562, 34582, "headless", "H2"),
        ]
        for node in nodes:
            node.start()
        try:
            ok = True
            # 1. web verrouillé : has_identity false
            status, body = http(34580, "/api/v1/unlock")
            ok &= status == 200 and body == {"has_identity": False}
            # 2. api-only verrouillé : GET / page unlock 200
            ok &= http(34581, "/")[0] == 200
            # 3. headless : aucun port web
            ok &= http(34582, "/api/v1/unlock")[0] == 0
            # 42/41 déverrouillés
            nodes[0].unlock("pw0")
            nodes[1].unlock("pw1")
            ok &= http(34581, "/")[0] == 404
            ok &= http(34580, "/")[0] == 200
            # 43. mutation sans JSON -> 415
            ok &= http(34580, "/api/v1/name", "POST",
                       raw_body=b'{"name":"x"}')[0] == 415
            # 44. JSON invalide -> 400 ; clé inconnue -> 400
            ok &= http(34580, "/api/v1/name", "POST",
                       raw_body=b"not json", content_type="application/json")[0] == 400
            ok &= http(34580, "/api/v1/name", "POST",
                       {"name": "x", "unknown_field": 1})[0] == 400
            # 45. route inconnue -> 404
            ok &= http(34580, "/api/v1/unknown")[0] == 404
            return ok
        finally:
            for node in nodes:
                node.stop()


if __name__ == "__main__":
    ModesConfig().main()
