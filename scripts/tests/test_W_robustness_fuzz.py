#!/usr/bin/env python3
"""W. Robustesse / fuzz léger.

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre un nœud web A (unlock).
3. Rafale de 1000 paquets UDP aléatoires (tailles 0..1400) : le nœud reste
   vivant (toutes les routes API répondent 200), aucun crash.
4. Bornes exactes : enveloppe de 1252 octets acceptée/ignorée sans crash,
   1253 octets ignorée (MaxMessageSize).
5. Payload_len incohérent dans l'en-tête -> ignoré.
6. 20 requêtes HTTP concurrentes -> pas de 500.
"""
import os
import random
import socket
import sys
import threading
import time
import urllib.request
import urllib.error
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from sub.common import Node, TestCase, http, wait_for, setup_dirs
from sub.envelope import build_payload, send_udp, MSG, HEADER


class RobustnessFuzz(TestCase):
    title = "W. Robustesse / fuzz léger"
    nodes = 1

    def run(self):
        setup_dirs(1)
        a = Node(0, 34560, 34580, "web", "W-a").start()
        try:
            a.unlock("pa")
            ok = True
            target = ("127.0.0.1", 34560)
            # 3. rafale aléatoire
            for _ in range(1000):
                size = random.randint(0, 1400)
                send_udp(target, os.urandom(size))
            time.sleep(1.0)
            ok &= http(34580, "/api/v1/peers")[0] == 200
            ok &= http(34580, "/api/v1/unlock")[0] == 200
            # 4. bornes exactes
            payload = build_payload(MSG, b"x" * (1252 - HEADER))
            ok &= len(payload) == 1252
            send_udp(target, payload)
            send_udp(target, payload + b"x")  # 1253
            time.sleep(0.4)
            ok &= http(34580, "/api/v1/peers")[0] == 200
            # 5. payload_len incohérent
            bad = bytearray(build_payload(MSG, b"hello"))
            bad[68:70] = b"\xff\xff"
            send_udp(target, bytes(bad))
            time.sleep(0.3)
            ok &= http(34580, "/api/v1/peers")[0] == 200
            # 6. 20 requêtes HTTP concurrentes
            statuses = []
            lock = threading.Lock()

            def fetch():
                try:
                    with urllib.request.urlopen(
                            "http://127.0.0.1:34580/api/v1/peers", timeout=5) as r:
                        code = r.status
                except urllib.error.HTTPError as e:
                    code = e.code
                except Exception:
                    code = 0
                with lock:
                    statuses.append(code)
            threads = [threading.Thread(target=fetch) for _ in range(20)]
            for t in threads:
                t.start()
            for t in threads:
                t.join()
            ok &= all(code == 200 for code in statuses)
            return ok
        finally:
            a.stop()


if __name__ == "__main__":
    RobustnessFuzz().main()
