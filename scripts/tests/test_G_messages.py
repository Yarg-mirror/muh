#!/usr/bin/env python3
"""G. Messages : envoi, ack, offline, limbo, verrouillé, erreurs (tests 116–148).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre A/B/C web, bootstrap B,C -> A ; déverrouille ; attend convergence.
3. Contact A↔B accepté : envoi par fingerprint -> livré + delivered ;
   envoi par adresse UDP -> livré ; unicode/emoji intact.
4. Erreurs : message 1151 octets -> 413, vide -> 400, adresse vide/invalide ->
   400, GET /api/v1/message -> 405.
5. C contact accepté, arrêté ; envoi hors ligne -> 200, enregistré failed ;
   relance + unlock C -> livraison.
6. C redémarré verrouillé : envoi -> 200, C ne reçoit rien ; unlock -> livré.
"""
import os
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from sub.common import Node, TestCase, http, wait_for
from sub.contact import contact_state as state, wait_incoming, wait_accepted



def check(label, value):
    if not value:
        sys.stderr.write("  check failed: %s\n" % label)
    return bool(value)


class Messages(TestCase):
    title = "G. Messages : envoi, ack, offline, limbo, verrouillé"
    nodes = 3

    def run(self):
        a = Node(0, 34560, 34580, "web", "G-a").start()
        b = Node(1, 34561, 34581, "web", "G-b").start(
            bootstrap="127.0.0.1:34560")
        c = Node(2, 34562, 34582, "web", "G-c").start(
            bootstrap="127.0.0.1:34560")
        try:
            a.unlock("p-a"); b.unlock("p-b"); c.unlock("p-c")
            ok = True
            ok &= wait_for(lambda: len(a.peers()) >= 2 and len(b.peers()) >= 2, 20)
            afp, bfp, cfp = a.fingerprint(), b.fingerprint(), c.fingerprint()
            ok &= check("add b", a.add_contact(b.pubkey())[0] == 200)
            ok &= check("incoming b", wait_for(lambda: state(b, afp) == "incoming", 15))
            ok &= check("accept b", http(34581, "/api/v1/contact/%s/accept" % afp, "POST", {})[0] == 200)
            ok &= check("accepted", wait_for(lambda: state(a, bfp) == "accepted"
                                             and state(b, afp) == "accepted", 15))
            text = "hello-%f" % time.time()
            status, body = a.send_message(bfp, text)
            ok &= check("send", status == 200)
            ok &= check("recv", wait_for(lambda: any(m.get("message") == text for m in b.messages()), 15))
            ok &= check("delivered", wait_for(lambda: any(m.get("message") == text
                                                          and m.get("status") == "delivered"
                                                          for m in a.messages()), 15))
            text2 = "by-addr-%f" % time.time()
            status, body = a.send_message("127.0.0.1:34561", text2)
            ok &= check("send-by-addr %s %s" % (status, body), status == 200)
            ok &= check("recv-by-addr", wait_for(lambda: any(m.get("message") == text2 for m in b.messages()), 15))
            text3 = "café-😀-%f" % time.time()
            ok &= check("send unicode", a.send_message(bfp, text3)[0] == 200)
            ok &= check("recv unicode", wait_for(lambda: any(m.get("message") == text3 for m in b.messages()), 15))
            ok &= check("413", a.send_message(bfp, "x" * 1151)[0] == 413)
            ok &= check("400 empty", a.send_message(bfp, "")[0] == 400)
            ok &= check("400 addr empty", a.send_message("", "hi")[0] == 400)
            ok &= check("400 addr invalid", a.send_message("not-an-addr", "hi")[0] == 400)
            ok &= check("405", http(34580, "/api/v1/message")[0] == 405)
            # offline c
            ok &= check("add c", a.add_contact(c.pubkey())[0] == 200)
            ok &= check("incoming c", wait_for(lambda: state(c, afp) == "incoming", 15))
            ok &= check("accept c", http(34582, "/api/v1/contact/%s/accept" % afp, "POST", {})[0] == 200)
            ok &= check("accepted c", wait_for(lambda: state(a, cfp) == "accepted", 15))
            c.stop()
            time.sleep(1.0)
            text_off = "offline-%f" % time.time()
            status, body = a.send_message(cfp, text_off)
            ok &= check("send offline %s" % status, status == 200)
            ok &= check("recorded offline", wait_for(lambda: any(
                m.get("message") == text_off and m.get("status") in ("failed", "pending")
                for m in a.messages()), 10))
            c.start(bootstrap="127.0.0.1:34560")
            time.sleep(1.1); c.unlock("p-c")
            ok &= check("delivered on reconnect", wait_for(
                lambda: any(m.get("message") == text_off for m in c.messages()), 25))
            # nœud verrouillé : verrouiller c => rejet user_unauthenticated
            c.stop(); time.sleep(0.8)
            c.start(bootstrap="127.0.0.1:34560")
            time.sleep(1.0)
            text_lock = "locked-%f" % time.time()
            status, body = a.send_message(cfp, text_lock)
            ok &= check("send to locked", status == 200)
            time.sleep(2.0)
            ok &= check("locked not delivered", not any(m.get("message") == text_lock for m in c.messages()))
            time.sleep(1.1); c.unlock("p-c")
            ok &= check("delivered after unlock", wait_for(
                lambda: any(m.get("message") == text_lock for m in c.messages()), 25))
            return ok
        finally:
            for node in (a, b, c):
                node.stop()


if __name__ == "__main__":
    Messages().main()
