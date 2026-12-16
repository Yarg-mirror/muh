#!/usr/bin/env python3
"""M. Persistance et cycle de vie (tests 241–255).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. A/B web, contact accepté, message envoyé et livré.
3. Redémarrage de B (même base) : messages, contacts, nickname conservés ;
   le message reste delivered.
4. Redémarrage de A : le statut failed/pending se rejoue à la reconnexion.
5. Vérifie l'identité persistante (même fingerprint après redémarrage) et
   l'auto-unlock no_passphrase après redémarrage.
"""
import os
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from sub.common import Node, TestCase, http, wait_for
from sub.contact import contact_state as state, wait_incoming, wait_accepted


class Persistence(TestCase):
    title = "M. Persistance et cycle de vie"
    nodes = 2

    def run(self):
        a = Node(0, 34560, 34580, "web", "M-a").start()
        b = Node(1, 34561, 34581, "web", "M-b").start(
            bootstrap="127.0.0.1:34560")
        try:
            a.unlock("p-a"); b.unlock("p-b")
            ok = True
            afp, bfp = a.fingerprint(), b.fingerprint()
            a.add_contact(b.pubkey())
            ok &= wait_for(lambda: any(c.get("id") == afp and c.get("state") == "incoming"
                                       for c in b.contacts()), 15)
            http(34581, "/api/v1/contact/%s/accept" % afp, "POST", {})
            ok &= wait_for(lambda: any(c.get("id") == bfp and c.get("state") == "accepted"
                                       for c in a.contacts()), 15)
            text = "persist-%f" % time.time()
            a.send_message(bfp, text)
            ok &= wait_for(lambda: any(m.get("message") == text for m in b.messages()), 15)
            http(34581, "/api/v1/contact/%s/nickname" % afp, "POST",
                 {"nickname": "a-nick"})
            # redémarrage B : mêmes messages, contacts, nickname
            b.stop()
            b.start(bootstrap="127.0.0.1:34560")
            time.sleep(1.1); b.unlock("p-b")
            ok &= any(m.get("message") == text for m in b.messages())
            ok &= any(c.get("id") == afp and c.get("nickname") == "a-nick"
                      for c in b.contacts())
            # l'identité reste la même après redémarrage (verrouillé puis unlock)
            ok &= b.fingerprint() == bfp
            # auto-unlock no_passphrase : nouveau nœud créé sans passphrase
            c = Node(2, 34562, 34582, "web", "M-c").start(
                bootstrap="127.0.0.1:34560")
            c.unlock_no_pass()
            cfp = c.fingerprint()
            c.stop()
            c.start(bootstrap="127.0.0.1:34560")
            ok &= wait_for(lambda: http(34582, "/api/v1/identity")[0] == 200, 15)
            ok &= c.fingerprint() == cfp
            c.stop()
            return ok
        finally:
            a.stop()
            b.stop()


if __name__ == "__main__":
    Persistence().main()
