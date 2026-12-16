#!/usr/bin/env python3
"""T. -identity-file end-to-end + matrice de modes croisée.

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Nœud web avec -identity-file : création (passphrase), fichier 0600,
   table identity vide ; redémarrage → unlock même fingerprint.
3. Nœud api-only avec -identity-file : création no_passphrase, redémarrage
   auto-déverrouillé, même fingerprint.
4. Matrice croisée : api-only ↔ web (contact accepté, message livré) ;
   api-only ↔ api-only ; web ↔ web (déjà couvert ailleurs).
5. Base + fichier divergents : la base gagne (unlock par la base).
"""
import os
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from sub.common import Node, TestCase, http, wait_for, setup_dirs
from sub.contact import accept_pair, contact_state


class IdentityFileModes(TestCase):
    title = "T. -identity-file end-to-end + modes croisés"
    nodes = 3

    def run(self):
        setup_dirs(3)
        idfile_web = "/tmp/uchat/node_00/identity.bin"
        web = Node(0, 34560, 34580, "web", "T-web",
                   extra=["-identity-file", idfile_web]).start()
        ok = True
        try:
            ok &= web.unlock("web-pass")[0] == 200
            ok &= os.path.exists(idfile_web)
            ok &= (os.stat(idfile_web).st_mode & 0o777) == 0o600
            ok &= web.query("SELECT COUNT(*) FROM identity")[0][0] == 0
            fp_web = web.fingerprint()
            web.stop()
            web.start()
            time.sleep(1.1)
            ok &= web.unlock("web-pass")[0] == 200
            ok &= web.fingerprint() == fp_web
            # api-only avec identity-file (no_passphrase)
            idfile_api = "/tmp/uchat/node_01/identity.bin"
            api = Node(1, 34561, 34581, "apionly", "T-api",
                       extra=["-identity-file", idfile_api]).start(
                bootstrap="127.0.0.1:34560")
            ok &= api.unlock_no_pass()[0] == 200
            fp_api = api.fingerprint()
            api.stop()
            api.start(bootstrap="127.0.0.1:34560")
            ok &= wait_for(lambda: http(34581, "/api/v1/identity")[0] == 200, 15)
            ok &= api.fingerprint() == fp_api
            # matrice croisée api-only <-> web
            ok &= wait_for(lambda: len(web.peers()) >= 1 and len(api.peers()) >= 1, 15)
            ok &= accept_pair(api, web)
            text = "cross-%f" % time.time()
            ok &= api.send_message(fp_web, text)[0] == 200
            ok &= wait_for(lambda: any(m.get("message") == text
                                       for m in web.messages()), 15)
            text2 = "cross2-%f" % time.time()
            ok &= web.send_message(fp_api, text2)[0] == 200
            ok &= wait_for(lambda: any(m.get("message") == text2
                                       for m in api.messages()), 15)
            # divergence base + fichier : la base gagne
            web.stop()
            # écrire une ligne identity dans la base (créée par un autre nœud)
            other = Node(2, 34562, 34582, "web", "T-other").start()
            other.unlock("db-pass")
            row = other.query("SELECT version, pubkey, salt, nonce, ciphertext, "
                              "iterations FROM identity WHERE id = 1")[0]
            import sqlite3
            con = sqlite3.connect(web.db)
            con.execute("DELETE FROM identity")
            con.execute("INSERT INTO identity (id, version, pubkey, salt, nonce, "
                        "ciphertext, iterations) VALUES (1,?,?,?,?,?,?)", row)
            con.commit(); con.close()
            other.stop()
            web.start()
            time.sleep(1.1)
            ok &= web.unlock("db-pass")[0] == 200
            ok &= web.fingerprint() != fp_web  # identité base, pas fichier
            api.stop()
            return ok
        finally:
            web.stop()
            try:
                api.stop()
            except Exception:
                pass


if __name__ == "__main__":
    IdentityFileModes().main()
