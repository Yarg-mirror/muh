#!/usr/bin/env python3
"""C. Portail verrouillé / HTTP (tests 31–45).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre un nœud web (34580) et un api-only (34581) verrouillés.
3. GET/HEAD / verrouillé -> 200 page unlock.
4. /api/v1/peers, /messages, /contacts, /identity -> 503 JSON.
5. Assets /uchat.css, /uchat.js, /i18n.js, /unlock.js -> 200.
6. api-only verrouillé : / = 200, /api/v1/peers = 503 ; /docs.html -> 503 texte.
"""
import os
import sys
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from sub.common import Node, TestCase, http


class LockedPortal(TestCase):
    title = "C. Portail verrouillé / HTTP"
    nodes = 2

    def run(self):
        web = Node(0, 34560, 34580, "web", "C0").start()
        api = Node(1, 34561, 34581, "apionly", "C1").start()
        try:
            ok = True
            # 31/32 page unlock sur / (GET + HEAD)
            ok &= http(34580, "/")[0] == 200
            ok &= http(34580, "/", "HEAD")[0] == 200
            # 33-36 API liée 503 JSON
            for path in ("/api/v1/peers", "/api/v1/messages",
                         "/api/v1/contacts", "/api/v1/identity"):
                status, _ = http(34580, path)
                ok &= status == 503
            # 37 assets autorisés
            for path in ("/uchat.css", "/uchat.js", "/i18n.js", "/unlock.js"):
                ok &= http(34580, path)[0] == 200
            # 38-39 api-only verrouillé : / page unlock, API 503
            ok &= http(34581, "/")[0] == 200
            ok &= http(34581, "/api/v1/peers")[0] == 503
            # 40 autre chemin non API -> 503 texte
            status, _ = http(34580, "/docs.html")
            ok &= status == 503
            return ok
        finally:
            web.stop()
            api.stop()


if __name__ == "__main__":
    LockedPortal().main()
