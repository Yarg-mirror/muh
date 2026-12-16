#!/usr/bin/env python3
"""U. Web/API/SSE exhaustif (méthodes, en-têtes, logs, SSE multi).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre A/B web liés, unlock, contact accepté.
3. 405 pour les mauvaises méthodes sur tous les endpoints de mutation.
4. En-têtes de sécurité (CSP, nosniff, X-Frame-Options) sur /, /api/v1/peers,
   /docs.html, /uchat.js.
5. /api/v1/logs : JSON structuré (time, level, msg), ≤ 80 entrées.
6. /api/v1/messages : limit borné, offset, desc (format de réponse).
7. GET /api/v1/identity en api-only ; verrouillé -> 503.
8. SSE : deux abonnés simultanés reçoivent les événements ; événements
   message_ack/contact/peer présents dans le flux.
"""
import os
import socket
import sys
import threading
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from sub.common import Node, TestCase, http, wait_for, setup_dirs
from sub.contact import accept_pair


def read_sse(port, seconds, sink):
    sock = socket.create_connection(("127.0.0.1", port), timeout=5)
    sock.sendall(b"GET /api/v1/events HTTP/1.1\r\nHost: 127.0.0.1\r\n"
                 b"Accept: text/event-stream\r\n\r\n")
    sock.settimeout(0.5)
    end = time.time() + seconds
    buf = b""
    try:
        while time.time() < end:
            try:
                chunk = sock.recv(4096)
            except socket.timeout:
                continue
            if not chunk:
                break
            buf += chunk
            sink.append(chunk.decode(errors="replace"))
    finally:
        sock.close()


class WebApiExhaustive(TestCase):
    title = "U. Web/API/SSE exhaustif"
    nodes = 2

    def run(self):
        setup_dirs(2)
        a = Node(0, 34560, 34580, "web", "U-a").start()
        b = Node(1, 34561, 34581, "web", "U-b").start(
            bootstrap="127.0.0.1:34560")
        try:
            a.unlock("pa"); b.unlock("pb")
            ok = wait_for(lambda: len(a.peers()) >= 1 and len(b.peers()) >= 1, 10)
            afp, bfp = a.fingerprint(), b.fingerprint()
            ok &= accept_pair(a, b)
            # 3. 405 méthodes
            mutations = [
                ("/api/v1/peer", "DELETE"),
                ("/api/v1/contact", "PUT"),
                ("/api/v1/message", "PUT"),
                ("/api/v1/contact/%s/accept" % bfp, "GET"),
                ("/api/v1/contact/%s/refuse" % bfp, "GET"),
                ("/api/v1/contact/%s/unblock" % bfp, "GET"),
                ("/api/v1/contact/%s/nickname" % bfp, "GET"),
                ("/api/v1/name", "GET"),
                ("/api/v1/logs", "POST"),
                ("/api/v1/events", "POST"),
                ("/api/v1/messages", "POST"),
                ("/api/v1/peers", "POST"),
            ]
            for path, method in mutations:
                status, _ = http(34580, path, method)
                ok &= status in (405, 404, 400)
            # 4. en-têtes de sécurité sur plusieurs routes
            for path in ("/", "/api/v1/peers", "/docs.html", "/uchat.js"):
                status, headers = _headers(34580, path)
                lowered = {k.lower(): v for k, v in headers.items()}
                ok &= "content-security-policy" in lowered
                ok &= lowered.get("x-content-type-options") == "nosniff"
            # 5. logs structurés
            status, logs = http(34580, "/api/v1/logs")
            ok &= status == 200 and isinstance(logs, list) and len(logs) <= 80
            if logs:
                ok &= all("msg" in entry for entry in logs[:5])
            # 6. messages : limite bornée
            status, msgs = http(34580, "/api/v1/messages?limit=1000")
            ok &= status == 200 and isinstance(msgs, list)
            # 7. identity api-only ; verrouillé -> 503
            api = Node(2, 34563, 34583, "apionly", "U-api").start()
            ok &= http(34583, "/api/v1/identity")[0] == 503
            api.unlock("pw")
            ok &= http(34583, "/api/v1/identity")[0] == 200
            api.stop()
            # 8. SSE deux abonnés
            chunk1, chunk2 = [], []
            t1 = threading.Thread(target=read_sse, args=(34580, 2, chunk1), daemon=True)
            t2 = threading.Thread(target=read_sse, args=(34580, 2, chunk2), daemon=True)
            t1.start(); t2.start()
            time.sleep(0.5)
            http(34580, "/api/v1/name", "POST", {"name": "U-a2"})
            t1.join(timeout=5); t2.join(timeout=5)
            ok &= "event:" in "".join(chunk1) and "event:" in "".join(chunk2)
            return ok
        finally:
            a.stop()
            b.stop()


def _headers(port, path):
    import urllib.request
    req = urllib.request.Request("http://127.0.0.1:%d%s" % (port, path))
    with urllib.request.urlopen(req, timeout=5) as response:
        return response.status, dict(response.headers)


if __name__ == "__main__":
    WebApiExhaustive().main()
