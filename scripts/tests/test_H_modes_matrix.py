#!/usr/bin/env python3
"""H. Matrice des modes d'application (151–172).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Vérifie -headless + -api-only refusé (exit != 0).
3. Démarre web(34580), api-only(34581), headless(34562 bootstrap web).
4. Verrouillé : api-only / = 200, /api/v1/peers = 503 ; /uchat.css = 200,
   /chat.js = 503.
5. Déverrouille web + api-only : web / et docs 200 + assets ; api-only / et
   docs = 404, /api/v1/peers = 200 ; headless sans port web.
6. Envoi vers headless (rejet attendu) : jamais delivered.
"""
import os
import sys
import time

from sub.common import Node, TestCase, http, wait_for


class ModesMatrix(TestCase):
    title = "H. Matrice des modes d'application (web/api-only/headless)"
    nodes = 3

    def run(self):
        web = Node(0, 34560, 34580, "web", "H-web").start()
        api = Node(1, 34561, 34581, "apionly", "H-api").start()
        headless = Node(2, 34562, 0, "headless", "H-head").start(bootstrap="127.0.0.1:34560")
        try:
            ok = True
            # 1. headless + api-only mutuellement exclusifs
            import subprocess
            result = subprocess.run(
                [os.path.join(headless.directory, "uchat"), "-port", "34569",
                 "-db", "/tmp/uchat/node_02/x.db", "-headless", "-api-only"],
                capture_output=True, text=True, timeout=10)
            ok &= result.returncode != 0
            # tête verrouillée : seuls css/uchat.js/i18n.js/unlock.js passent
            ok &= http(34581, "/")[0] == 200
            ok &= http(34581, "/api/v1/peers")[0] == 503
            ok &= http(34580, "/uchat.css")[0] == 200
            ok &= http(34580, "/chat.js")[0] == 503
            web.unlock("pw")
            api.unlock("pw")
            ok &= http(34580, "/")[0] == 200
            ok &= http(34580, "/docs.html")[0] == 200
            for asset in ("/uchat.js", "/chat.js", "/contacts.js",
                          "/logs.js", "/peers.js", "/i18n.js", "/uchat.css"):
                ok &= http(34580, asset)[0] == 200
            ok &= http(34581, "/")[0] == 404
            ok &= http(34581, "/docs.html")[0] == 404
            ok &= http(34581, "/api/v1/peers")[0] == 200
            # headless n'ouvre pas de port web
            ok &= http(34582, "/api/v1/unlock")[0] == 0
            # headless rejette les MSG (pas de store) : envoi depuis web → 200 mais pas livré
            ok &= wait_for(lambda: any(p["address"] == "127.0.0.1:34562"
                                       for p in web.peers()), 15)
            headless_fp = headless.fingerprint()
            text = "to-headless-%f" % time.time()
            status, _ = web.send_message(headless_fp, text)
            time.sleep(2)
            ok &= status in (200, 500)
            ok &= not any(m.get("message") == text and m.get("status") == "delivered"
                          for m in web.messages())
            return ok
        finally:
            for node in (web, api, headless):
                node.stop()


if __name__ == "__main__":
    ModesMatrix().main()
