#!/usr/bin/env python3
"""R. Contacts — cas limites.

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre A/B web liés, unlock ; convergence.
3. A ajoute B -> candidat/outgoing ; B receives incoming ; B accepte ;
   accepted des deux côtés.
4. Unblock d'un contact accepté -> 409 ; refuse d'un contact accepté -> 409.
5. Refus mémorisé après redémarrage : C (3e nœud) envoie une offre à B ;
   B refuse ; B redémarre (même base) ; l'état refused persiste.
6. Après suppression (unblock) d'un contact refusé : contact absent.
"""
import os
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from sub.common import Node, TestCase, http, wait_for, setup_dirs
from sub.contact import (contact_state, wait_incoming, wait_accepted,
                         accept_pair, refuse_contact, unblock_contact)


class ContactsEdge(TestCase):
    title = "R. Contacts — cas limites"
    nodes = 3

    def run(self):
        setup_dirs(3)
        a = Node(0, 34560, 34580, "web", "R-a").start()
        b = Node(1, 34561, 34581, "web", "R-b").start(
            bootstrap="127.0.0.1:34560")
        c = Node(2, 34562, 34582, "web", "R-c").start(
            bootstrap="127.0.0.1:34560")
        try:
            a.unlock("pa"); b.unlock("pb"); c.unlock("pc")
            ok = wait_for(lambda: len(a.peers()) >= 2 and len(b.peers()) >= 2, 15)
            afp, bfp = a.fingerprint(), b.fingerprint()
            # 3. remplissage complet
            ok &= a.add_contact(b.pubkey())[0] == 200
            ok &= wait_incoming(b, afp)
            ok &= http(34581, "/api/v1/contact/%s/accept" % afp, "POST", {})[0] == 200
            ok &= wait_accepted(a, b)
            # 4. unblock/refuse sur un contact accepté -> 409
            ok &= unblock_contact(b, afp)[0] == 409
            ok &= refuse_contact(b, afp)[0] == 409
            # 5. refus mémorisé après redémarrage (C -> B)
            cfp = c.fingerprint()
            ok &= c.add_contact(b.pubkey())[0] == 200
            ok &= wait_incoming(b, cfp)
            ok &= refuse_contact(b, cfp)[0] == 200
            ok &= contact_state(b, cfp) == "refused"
            b.stop()
            b.start(bootstrap="127.0.0.1:34560")
            time.sleep(1.1); b.unlock("pb")
            ok &= contact_state(b, cfp) == "refused"
            # 6. unblock supprime le contact refusé
            ok &= unblock_contact(b, cfp)[0] == 200
            ok &= contact_state(b, cfp) == ""
            return ok
        finally:
            for node in (a, b, c):
                node.stop()


if __name__ == "__main__":
    ContactsEdge().main()
