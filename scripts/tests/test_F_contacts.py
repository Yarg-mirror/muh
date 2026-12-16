#!/usr/bin/env python3
"""F. Contacts : offre, acceptation, refus (tests 93–115).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre A/B/C web, bootstrap B,C -> A ; déverrouille.
3. A ajoute le pubkey de B -> 200 ; pubkey invalide -> 400 ; B passe incoming.
4. B accepte -> 200, A et B accepted ; acceptation non incoming -> 409,
   contact inconnu -> 404.
5. Nickname : valide 200 + stocké, trop long 400, inconnu 404.
6. A ajoute C -> C incoming ; C refuse -> refused ; refus non incoming 409 ;
   unblock -> supprimé ; unblock d'un inconnu -> 404.
"""
import os
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from sub.common import Node, TestCase, http, wait_for
from sub.contact import contact_state as state, wait_incoming, wait_accepted



class Contacts(TestCase):
    title = "F. Contacts : offre, acceptation, refus"
    nodes = 3

    def run(self):
        a = Node(0, 34560, 34580, "web", "F-a").start()
        b = Node(1, 34561, 34581, "web", "F-b").start(
            bootstrap="127.0.0.1:34560")
        c = Node(2, 34562, 34582, "web", "F-c").start(
            bootstrap="127.0.0.1:34560")
        try:
            for node in (a, b, c):
                node.unlock("pw-" + node.name)
            ok = True
            afp, bfp, cfp = a.fingerprint(), b.fingerprint(), c.fingerprint()
            # 93/95/96 ajout + pubkey invalide
            ok &= a.add_contact(b.pubkey())[0] == 200
            ok &= a.add_contact("!!notbase64!!")[0] == 400
            ok &= a.add_contact("AAAA")[0] == 400
            # 97 état incoming chez B
            ok &= wait_for(lambda: state(b, afp) == "incoming", 15)
            # 98 acceptation
            ok &= http(34581, "/api/v1/contact/%s/accept" % afp, "POST", {})[0] == 200
            ok &= wait_for(lambda: state(a, bfp) == "accepted"
                           and state(b, afp) == "accepted", 15)
            # 99 acceptation non incoming -> 409 ; 100 inconnu -> 404
            ok &= http(34581, "/api/v1/contact/%s/accept" % afp, "POST", {})[0] == 409
            ok &= http(34581, "/api/v1/contact/deadbeefdeadbeefdeadbeefdeadbeef/accept",
                       "POST", {})[0] == 404
            # 106/107/108/109 nickname
            ok &= http(34580, "/api/v1/contact/%s/nickname" % bfp, "POST",
                       {"nickname": "bea"})[0] == 200
            ok &= wait_for(lambda: any(c.get("id") == bfp and c.get("nickname") == "bea"
                                       for c in a.contacts()), 5)
            ok &= http(34580, "/api/v1/contact/%s/nickname" % bfp, "POST",
                       {"nickname": "x" * 33})[0] == 400
            ok &= http(34580, "/api/v1/contact/deadbeefdeadbeefdeadbeefdeadbeef/nickname",
                       "POST", {"nickname": "x"})[0] == 404
            # 101 refus depuis un 3e contact C -> A
            ok &= a.add_contact(c.pubkey())[0] == 200
            ok &= wait_for(lambda: state(c, afp) == "incoming", 15)
            ok &= http(34582, "/api/v1/contact/%s/refuse" % afp, "POST", {})[0] == 200
            ok &= state(c, afp) == "refused"
            # 102 refus non incoming -> 409 ; 103-105 unblock
            ok &= http(34582, "/api/v1/contact/%s/refuse" % afp, "POST", {})[0] == 409
            ok &= http(34582, "/api/v1/contact/%s/unblock" % afp, "POST", {})[0] == 200
            ok &= state(c, afp) == ""
            ok &= http(34582, "/api/v1/contact/%s/unblock" % afp, "POST", {})[0] == 404
            ok &= http(34582, "/api/v1/contact/deadbeefdeadbeefdeadbeefdeadbeef/unblock",
                       "POST", {})[0] == 404
            return ok
        finally:
            for node in (a, b, c):
                node.stop()


if __name__ == "__main__":
    Contacts().main()
