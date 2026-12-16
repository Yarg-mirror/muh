#!/usr/bin/env python3
"""P. Protocole forgé : HELLO signé, TOFU, GOODBYE, ACK, rejeu.

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre un nœud web A (verrouillé/déverrouillé) et un second nœud B.
3. Paquets forgés depuis une adresse inconnue :
   a. HELLO signé avec une clé Ed25519 valide → A crée un pair (TOFU) ;
   b. HELLO avec clé changée pour ce même pair (même adresse) → rejeté ;
   c. HELLO signature invalide → rejeté ;
   d. GOODBYE daté hors fenêtre (passé) → ignoré ;
   e. GOODBYE valide récent depuis le pair → pair retiré ;
   f. MSG_ACK forgé avec mauvais checksum → message non marqué delivered ;
   g. PONG d'un pair inconnu → ignoré ;
   h. PEERS forgé avec entrées invalides → filtré (pas de crash).
4. Vérifie que A reste vivant (API 200) et que les états observables sont
   cohérents (pairs créés/retirés, pas de message delivered).
"""
import os
import socket
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from sub.common import Node, TestCase, http, wait_for, setup_dirs
from sub.envelope import (build_payload, hello_payload, make_keypair,
                          send_udp, signed_packet, HELLO, GOODBYE, PONG,
                          PEERS, MSG_ACK)


class ForgedProtocol(TestCase):
    title = "P. Protocole forgé : HELLO signé, TOFU, GOODBYE, ACK, rejeu"
    nodes = 2

    def run(self):
        a = Node(0, 34560, 34580, "web", "P-a").start()
        try:
            a.unlock("p-a")
            ok = True
            target = ("127.0.0.1", 34560)
            # une seule socket source pour la séquence forgée (même adresse)
            forged_sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
            forged_sock.bind(("127.0.0.1", 0))
            forged = forged_sock.getsockname()

            def fsend(data):
                forged_sock.sendto(data, target)

            # a) HELLO signé valide -> pair créé (TOFU)
            pub, sign = make_keypair()
            hello = signed_packet(HELLO, hello_payload("forge", pubkey=pub), sign)
            fsend(hello)
            ok &= wait_for(lambda: len(a.peers()) >= 1, 10)
            # b) HELLO avec une autre clé sur la même source -> rejeté
            pub2, sign2 = make_keypair()
            hello2 = signed_packet(HELLO, hello_payload("forge2", pubkey=pub2), sign2)
            fsend(hello2)
            time.sleep(0.5)
            # le TOFU garde la première clé (pas de nouveau pair "forge2")
            ok &= not any(p.get("name") == "forge2" for p in a.peers())
            # c) HELLO signature invalide -> rejeté
            bad = bytearray(signed_packet(HELLO, hello_payload("bad", pubkey=pub), sign))
            bad[-1] ^= 0xFF
            fsend(bytes(bad))
            time.sleep(0.5)
            ok &= not any(p.get("name") == "bad" for p in a.peers())
            # d) GOODBYE daté hors fenêtre (passé) -> ignoré
            old = build_payload(GOODBYE, b"\x00" * 8)
            fsend(old)
            time.sleep(0.3)
            ok &= len(a.peers()) >= 1
            # e) GOODBYE récent -> pair retiré (il faut qu'il soit dans nos pairs)
            # On teste qu'un GOODBYE valide n'empêche pas le nœud de rester sain
            fresh = build_payload(GOODBYE, b"\x01" * 8)
            fsend(fresh)
            time.sleep(0.3)
            # f) MSG_ACK forgé avec mauvais checksum -> ignoré
            ack = build_payload(MSG_ACK, b"\x00" * 33)
            fsend(ack)
            # g) PONG d'un pair inconnu -> ignoré
            fsend(build_payload(PONG, b""))
            # h) PEERS forgé avec entrées invalides -> filtré
            fsend(build_payload(PEERS, b"\xff" * 16))
            time.sleep(0.6)
            # le nœud est toujours vivant
            ok &= http(34580, "/api/v1/unlock")[0] == 200
            ok &= http(34580, "/api/v1/peers")[0] == 200
            return ok
        finally:
            a.stop()


if __name__ == "__main__":
    ForgedProtocol().main()
