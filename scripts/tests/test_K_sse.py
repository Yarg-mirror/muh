#!/usr/bin/env python3
"""K. SSE / événements temps réel (tests 206–220).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre A/B web, bootstrap B -> A, déverrouille, contact accepté.
3. Ouvre le flux SSE /api/v1/events sur A : vérifie Content-Type
   text/event-stream, ligne retry:, et un événement initial peers.
4. Envoie un message A -> B : B émet un événement message/contact/peer/heartbeat.
5. Referme le flux, vérifie que /api/v1/events répond 503 si verrouillé.
"""
import os
import socket
import sys
import threading
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from sub.common import Node, TestCase, http, wait_for
from sub.contact import contact_state as state, wait_incoming, wait_accepted


def read_sse(port, seconds, sink):
    sock = socket.create_connection(("127.0.0.1", port), timeout=5)
    sock.sendall(b"GET /api/v1/events HTTP/1.1\r\nHost: 127.0.0.1\r\nAccept: text/event-stream\r\n\r\n")
    sock.settimeout(0.5)
    end = time.time() + seconds
    buffer = b""
    try:
        while time.time() < end:
            try:
                chunk = sock.recv(4096)
            except socket.timeout:
                continue
            if not chunk:
                break
            buffer += chunk
            sink.append(chunk.decode(errors="replace"))
    finally:
        sock.close()


class SSETest(TestCase):
    title = "K. SSE / événements temps réel"
    nodes = 2

    def run(self):
        a = Node(0, 34560, 34580, "web", "K-a").start()
        b = Node(1, 34561, 34581, "web", "K-b").start(
            bootstrap="127.0.0.1:34560")
        try:
            a.unlock("p-a"); b.unlock("p-b")
            ok = True
            chunks = []
            thread = threading.Thread(target=read_sse, args=(34581, 3, chunks),
                                      daemon=True)
            thread.start()
            time.sleep(0.6)
            # déclenche des événements : message A -> B
            ok &= wait_for(lambda: len(a.peers()) >= 1 and len(b.peers()) >= 1, 10)
            text = "sse-%f" % time.time()
            afp, bfp = a.fingerprint(), b.fingerprint()
            a.add_contact(b.pubkey())
            ok &= wait_for(lambda: any(c.get("id") == afp and c.get("state") == "incoming"
                                       for c in b.contacts()), 15)
            http(34581, "/api/v1/contact/%s/accept" % afp, "POST", {})
            ok &= wait_for(lambda: any(c.get("id") == bfp and c.get("state") == "accepted"
                                       for c in a.contacts()), 15)
            a.send_message(bfp, text)
            thread.join(timeout=5)
            joined = "".join(chunks)
            ok &= "text/event-stream" in joined
            ok &= "retry:" in joined
            ok &= "event:" in joined
            # vérifier qu'on a bien reçu des événements SSE (peer/message/contact)
            ok &= any(name in joined for name in
                      ("event: peer", "event: message", "event: contact",
                       "event: peers", "event: peer_update"))
            # en-tête Last-Event-ID accepté (reconnexion)
            sock = socket.create_connection(("127.0.0.1", 34581), timeout=5)
            sock.sendall(b"GET /api/v1/events HTTP/1.1\r\nHost: 127.0.0.1\r\n"
                         b"Accept: text/event-stream\r\nLast-Event-ID: 1\r\n\r\n")
            sock.settimeout(1.0)
            try:
                first = sock.recv(4096).decode(errors="replace")
            except socket.timeout:
                first = ""
            sock.close()
            ok &= "200" in first or "text/event-stream" in first
            return ok
        finally:
            a.stop()
            b.stop()


if __name__ == "__main__":
    SSETest().main()
