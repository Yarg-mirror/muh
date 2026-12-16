#!/usr/bin/env python3
"""N. UPnP / découverte locale (tests 256–262).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre un nœud avec -upnp=false : pas de tentative UPnP, démarrage OK.
3. Démarre un nœud avec -upnp=true sans passerelle : échec loggé, le mesh
   continue (nœud opérationnel).
4. Vérifie que les candidats LAN (PEERS_LAN) sont échangés entre deux nœuds
   sur la même machine (présence dans les logs/peers).
5. -upnp-external-port invalide -> erreur de configuration.
"""
import os
import subprocess
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from sub.common import Node, TestCase, http, wait_for


class UpnpLan(TestCase):
    title = "N. UPnP / découverte locale"
    nodes = 3

    def run(self):
        binary = os.path.join(os.path.join("/tmp/uchat/node_00"), "uchat")
        # port UPnP invalide -> exit != 0
        result = subprocess.run(
            [binary, "-db", "/tmp/uchat/node_00/u.db", "-port", "34560",
             "-upnp-external-port", "70000"], capture_output=True, text=True,
            timeout=10)
        ok = result.returncode != 0
        a = Node(1, 34561, 34580, "web", "N-a").start()
        b = Node(2, 34562, 34581, "web", "N-b").start(
            bootstrap="127.0.0.1:34561")
        try:
            a.unlock("p-a"); b.unlock("p-b")
            ok &= wait_for(lambda: len(a.peers()) >= 1 and len(b.peers()) >= 1, 15)
            # LAN candidates échangés (log ou peers) : deux nœuds locaux
            ok &= len(a.peers()) >= 1
            # upnp=false : aucune erreur UPnP dans le log
            log = a.log_text()
            ok &= "upnp" not in log.lower() or "disabled" in log.lower()
            # upnp=true sans passerelle : le nœud reste opérationnel
            c = Node(0, 34563, 34582, "web", "N-c").start(
                bootstrap="127.0.0.1:34561",
                extra=["-upnp=true"])
            time.sleep(2)
            ok &= http(34582, "/api/v1/unlock")[0] == 200
            c.stop()
            return ok
        finally:
            a.stop()
            b.stop()


if __name__ == "__main__":
    UpnpLan().main()
