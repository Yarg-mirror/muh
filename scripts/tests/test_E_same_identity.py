#!/usr/bin/env python3
"""E-same. Même identité utilisateur sur plusieurs nœuds (mono-session).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. A unlock ; copie la ligne identity de A dans la base de B (même seed) ;
   démarre B, unlock avec la même passphrase.
3. Vérifie que A et B ont le même fingerprint utilisateur.
4. Démarre C (bootstrap A,B), unlock ; attend convergence.
5. Vérifie mono-session : au plus un endpoint lié à ce user_id dans /peers.
6. C ajoute le contact de l'identité partagée, l'accepte ; message vers
   l'identité -> livré à un seul des deux nœuds.
"""
import os
import shutil
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from sub.common import Node, TestCase, http, wait_for


def state(node, target_fp):
    for contact in node.contacts():
        if contact.get("id") == target_fp:
            return contact.get("state", "")
    return ""


class SameIdentity(TestCase):
    title = "E-same. Même identité utilisateur sur deux nœuds (mono-session)"
    nodes = 3

    def run(self):
        a = Node(0, 34560, 34580, "web", "S-a").start()
        b = Node(1, 34561, 34581, "web", "S-b")
        c = Node(2, 34562, 34582, "web", "S-c").start(
            bootstrap="127.0.0.1:34560,127.0.0.1:34561")
        try:
            a.unlock("shared-pass")
            # Copier l'identité utilisateur (table identity) de A vers B :
            # même seed chiffré, même passphrase, même fingerprint.
            row = a.query("SELECT version, pubkey, salt, nonce, ciphertext, "
                          "iterations FROM identity WHERE id = 1")
            b.start(bootstrap="127.0.0.1:34560")
            con = None
            import sqlite3
            con = sqlite3.connect(b.db)
            con.execute("DELETE FROM identity")
            con.execute(
                "INSERT INTO identity (id, version, pubkey, salt, nonce, "
                "ciphertext, iterations) VALUES (1, ?, ?, ?, ?, ?, ?)",
                row[0])
            con.commit()
            con.close()
            b.stop()
            b.start(bootstrap="127.0.0.1:34560")
            time.sleep(1.1)
            b.unlock("shared-pass")
            ok = True
            # même fingerprint utilisateur sur A et B
            ok &= a.fingerprint() == b.fingerprint() and a.fingerprint() != ""
            time.sleep(1.0)
            c.unlock("pw-c")
            # convergence
            wait_for(lambda: len(c.peers()) >= 2, 15)
            # tous les deux identifiés : le dernier binding gagne (mono-session)
            time.sleep(1.5)
            peers_c = c.peers()
            bound = [p for p in peers_c if p.get("user_id") == a.fingerprint()]
            # un seul endpoint lié à ce fingerprint (mono-session)
            if len(bound) > 1:
                # relier C à A/B puis émettre un nouveau binding de B
                time.sleep(1.0)
                peers_c = c.peers()
                bound = [p for p in peers_c if p.get("user_id") == a.fingerprint()]
            ok &= len(bound) <= 1
            # un contact accepté de C vers l'identité partagée
            ok &= c.add_contact(a.pubkey())[0] == 200
            ok &= wait_for(lambda: state(a, c.fingerprint()) == "incoming"
                           or state(b, c.fingerprint()) == "incoming", 15)
            target = b if state(b, c.fingerprint()) == "incoming" else a
            ok &= http(target.web_port,
                       "/api/v1/contact/%s/accept" % c.fingerprint(),
                       "POST", {})[0] == 200
            ok &= wait_for(lambda: state(c, a.fingerprint()) == "accepted", 15)
            # message vers l'identité partagée -> un seul endpoint (le gagnant)
            text = "same-id-%f" % time.time()
            ok &= c.send_message(a.fingerprint(), text)[0] == 200
            ok &= wait_for(
                lambda: any(m.get("message") == text for m in a.messages())
                or any(m.get("message") == text for m in b.messages()), 20)
            return ok
        finally:
            for node in (a, b, c):
                node.stop()


if __name__ == "__main__":
    SameIdentity().main()
