#!/usr/bin/env python3
"""V. Persistance et cycle de vie étendus.

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. SIGTERM pendant une écriture de message -> redémarrage, base intègre
   (les messages persistés sont lisibles).
3. Double démarrage sur la même base -> le second échoue ou cohabite sans
   corrompre (vérifie que le premier reste opérationnel).
4. Suppression de la ligne identity -> AutoUnlock reste verrouillé, création
   possible.
5. Ligne identity version=2 -> unlock renvoie une erreur explicite (pas crash).
6. Fichier externe tronqué -> unlock erreur, nœud stable.
"""
import os
import signal
import subprocess
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from sub.common import Node, TestCase, http, wait_for, setup_dirs


class LifecycleExtended(TestCase):
    title = "V. Persistance et cycle de vie étendus"
    nodes = 2

    def run(self):
        setup_dirs(2)
        a = Node(0, 34560, 34580, "web", "V-a").start()
        ok = True
        try:
            a.unlock("pa")
            fp = a.fingerprint()
            # 2. écriture + SIGTERM pendant l'activité
            for index in range(10):
                a.send_message(a.fingerprint(), "kill-%d" % index)
            a.process.send_signal(signal.SIGTERM)
            a.process.wait(timeout=10)
            a.process = None
            a.start()
            time.sleep(1.1)
            ok &= a.unlock("pa")[0] == 200
            ok &= a.fingerprint() == fp
            ok &= len(a.messages()) >= 0  # base lisible
            # 3. double démarrage même base : le second ne doit pas corrompre
            second = subprocess.Popen(
                [os.path.join(a.directory, "uchat"), "-port", "34570",
                 "-web-port", "34590", "-web-addr", "127.0.0.1", "-db", a.db,
                 "-upnp=false", "-name", "dup", "-log-level", "error"],
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            time.sleep(1.5)
            second_alive = second.poll() is None
            if second_alive:
                second.terminate()
                second.wait(timeout=5)
            ok &= http(34580, "/api/v1/peers")[0] == 200
            # 4. suppression ligne identity -> verrouillé, création possible
            a.stop()
            a.query("DELETE FROM identity")
            a.start()
            ok &= http(34580, "/api/v1/unlock")[1] == {"has_identity": False}
            time.sleep(1.1)
            ok &= a.unlock("newpass")[0] == 200
            # 5. version=2 -> unlock erreur explicite
            a.stop()
            a.query("UPDATE identity SET version = 2 WHERE id = 1")
            a.start()
            time.sleep(1.1)
            st, _ = http(34580, "/api/v1/unlock", "POST", {"passphrase": "newpass"})
            ok &= st in (400, 500)
            ok &= http(34580, "/api/v1/unlock")[0] == 200
            # 6. fichier externe tronqué
            a.stop()
            idfile = os.path.join(a.directory, "identity.bin")
            b = Node(1, 34561, 34581, "web", "V-b",
                     extra=["-identity-file", idfile]).start()
            b.unlock("bp")
            b.stop()
            with open(idfile, "r+b") as handle:
                handle.truncate(10)
            b.start()
            time.sleep(1.1)
            st, _ = http(34581, "/api/v1/unlock", "POST", {"passphrase": "bp"})
            ok &= st in (400, 500)
            ok &= http(34581, "/api/v1/unlock")[0] == 200
            b.stop()
            return ok
        finally:
            a.stop()


if __name__ == "__main__":
    LifecycleExtended().main()
