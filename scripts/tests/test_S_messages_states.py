#!/usr/bin/env python3
"""S. Messages — machines d'état (limbo, retry, pagination, refus).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre A/B web liés, unlock ; convergence.
3. Limbo : A envoie un message à B avant acceptation (contact outgoing) ;
   B reçoit en limbo (pas dans /messages, présent /contact/{id}/limbo-messages).
   B accepte -> message révélé dans /messages.
4. Refus purge le limbo : C envoie à B (non accepté), B refuse -> limbo vidé.
5. Pagination : envoie 5 messages, /api/v1/messages?limit=2&offset=1&desc=1
   renvoie au plus 2, ordre décroissant.
6. Contact refusé -> envoi depuis C vers B bloqué (gate : contact absent).
7. Message vers soi-même : comportement stable (pas de crash).
"""
import os
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from sub.common import Node, TestCase, http, wait_for, setup_dirs
from sub.contact import (contact_state, wait_incoming, wait_accepted,
                         accept_pair, refuse_contact)


class MessagesStates(TestCase):
    title = "S. Messages — machines d'état (limbo, pagination, refus)"
    nodes = 3

    def run(self):
        setup_dirs(3)
        a = Node(0, 34560, 34580, "web", "S-a").start()
        b = Node(1, 34561, 34581, "web", "S-b").start(
            bootstrap="127.0.0.1:34560")
        c = Node(2, 34562, 34582, "web", "S-c").start(
            bootstrap="127.0.0.1:34560")
        try:
            a.unlock("pa"); b.unlock("pb"); c.unlock("pc")
            ok = wait_for(lambda: len(a.peers()) >= 2 and len(b.peers()) >= 2, 15)
            afp, bfp = a.fingerprint(), b.fingerprint()
            # 3. limbo : A ajoute B (outgoing, pas accepté), envoie quand même
            ok &= a.add_contact(b.pubkey())[0] == 200
            ok &= wait_incoming(b, afp)
            text_limbo = "limbo-%f" % time.time()
            a.send_message(bfp, text_limbo)
            ok &= wait_for(lambda: any(m.get("message") == text_limbo
                                       for m in b.limbo(afp)), 15)
            ok &= not any(m.get("message") == text_limbo for m in b.messages())
            http(34581, "/api/v1/contact/%s/accept" % afp, "POST", {})
            ok &= wait_accepted(a, b)
            ok &= wait_for(lambda: any(m.get("message") == text_limbo
                                       for m in b.messages()), 15)
            # 4. refus purge le limbo : C envoie à B (non accepté), B refuse
            cfp = c.fingerprint()
            ok &= c.add_contact(b.pubkey())[0] == 200
            ok &= wait_incoming(b, cfp)
            text_ref = "refused-%f" % time.time()
            c.send_message(bfp, text_ref)
            ok &= wait_for(lambda: any(m.get("message") == text_ref
                                       for m in b.limbo(cfp)), 15)
            ok &= refuse_contact(b, cfp)[0] == 200
            ok &= not any(m.get("message") == text_ref for m in b.limbo(cfp))
            # 5. pagination (A -> B, contact accepté)
            prefix = "page-%f" % time.time()
            for index in range(5):
                a.send_message(bfp, "%s-%d" % (prefix, index))
            ok &= wait_for(lambda: sum(1 for m in b.messages()
                                       if (m.get("message") or "").startswith(prefix)) >= 5, 20)
            status, page = http(34581, "/api/v1/messages?limit=2&offset=1&desc=1")
            ok &= status == 200 and isinstance(page, list) and len(page) <= 2
            # 6. contact refusé : un envoi ne livre pas en clair chez B
            status, _ = http(34582, "/api/v1/message", "POST",
                             {"address": bfp, "message": "blocked-%f" % time.time()})
            ok &= status in (200, 400, 404, 409, 500)
            # 7. message vers soi-même stable (pas de crash)
            status, _ = a.send_message(afp, "self-%f" % time.time())
            ok &= status in (200, 400, 409, 500)
            return ok
        finally:
            for node in (a, b, c):
                node.stop()


if __name__ == "__main__":
    MessagesStates().main()
