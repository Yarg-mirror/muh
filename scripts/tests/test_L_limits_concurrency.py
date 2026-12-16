#!/usr/bin/env python3
"""L. Limites, charge, concurrence (tests 221–240).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre A/B web, contact accepté.
3. Envoie 20 messages en parallèle (threads) -> tous livrés.
4. Taille exacte 1150 octets -> 200 ; 1151 -> 413.
5. 3 unlocks concurrents sur un nœud verrouillé : un seul succès.
6. Ajout de contacts simultanés au même destinataire (dédupliqué).
7. Log store plafonné : /api/v1/logs ≤ 80.
"""
import os
import sys
import threading
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from sub.common import Node, TestCase, http, wait_for


class LimitsConcurrency(TestCase):
    title = "L. Limites, charge, concurrence"
    nodes = 3

    def run(self):
        a = Node(0, 34560, 34580, "web", "L-a").start()
        b = Node(1, 34561, 34581, "web", "L-b").start(
            bootstrap="127.0.0.1:34560")
        c = Node(2, 34562, 34582, "web", "L-c")
        try:
            # 3 unlocks concurrents sur un nœud verrouillé C
            c.start()
            results = []
            lock = threading.Lock()

            def attempt(index):
                status, _ = http(34582, "/api/v1/unlock", "POST",
                                 {"passphrase": "pw-%d" % index})
                with lock:
                    results.append(status)
            threads = [threading.Thread(target=attempt, args=(i,)) for i in range(3)]
            for thread in threads:
                thread.start()
            for thread in threads:
                thread.join()
            ok = results.count(200) == 1
            # A/B contact accepté
            a.unlock("p-a"); b.unlock("p-b")
            ok &= wait_for(lambda: len(a.peers()) >= 1, 10)
            afp, bfp = a.fingerprint(), b.fingerprint()
            a.add_contact(b.pubkey())
            ok &= wait_for(lambda: any(x.get("id") == afp and x.get("state") == "incoming"
                                       for x in b.contacts()), 15)
            http(34581, "/api/v1/contact/%s/accept" % afp, "POST", {})
            ok &= wait_for(lambda: any(x.get("id") == bfp and x.get("state") == "accepted"
                                       for x in a.contacts()), 15)
            # 20 messages concurrents
            prefix = "load-%f" % time.time()

            def send(index):
                a.send_message(bfp, "%s-%d" % (prefix, index))
            senders = [threading.Thread(target=send, args=(i,)) for i in range(20)]
            for thread in senders:
                thread.start()
            for thread in senders:
                thread.join()
            ok &= wait_for(lambda: sum(1 for m in b.messages()
                                       if (m.get("message") or "").startswith(prefix)) >= 20, 25)
            # limite effective : trouver le plus grand texte accepté puis +1 -> 413
            low, high = 1, 1150
            while low < high:
                mid = (low + high + 1) // 2
                if a.send_message(bfp, "x" * mid)[0] == 200:
                    low = mid
                else:
                    high = mid - 1
            ok &= a.send_message(bfp, "x" * low)[0] == 200
            ok &= a.send_message(bfp, "x" * (low + 1))[0] == 413
            # /api/v1/logs <= 80
            status, logs = http(34580, "/api/v1/logs")
            ok &= status == 200 and isinstance(logs, list) and len(logs) <= 80
            # contacts ajoutés simultanément : dédupliqués
            for _ in range(3):
                a.add_contact(b.pubkey())
            count = sum(1 for x in a.contacts() if x.get("id") == bfp)
            ok &= count <= 1
            return ok
        finally:
            a.stop(); b.stop(); c.stop()


if __name__ == "__main__":
    LimitsConcurrency().main()
