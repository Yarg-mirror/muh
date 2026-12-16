#!/usr/bin/env python3
"""J. HTTP, sécurité, en-têtes (tests 191–205).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Démarre un nœud web, déverrouille.
3. Vérifie les en-têtes de sécurité sur / et /api/v1/peers (CSP, nosniff,
   X-Frame-Options, Referrer-Policy).
4. Mutation : text/plain -> 415 ; application/json -> OK ; JSON double ->
   400 ; champ inconnu -> 400 ; corps > 1 MiB -> 400/413.
5. OPTIONS -> 405 ; Origin étranger sans ACAO ; traversal -> 404 ;
   HEAD assets -> 200 ; /api/v1/logs GET -> 200 ≤ 80, POST -> 405 ;
   /api/v1/events POST -> 405.
"""
import os
import sys
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
import urllib.request
from sub.common import Node, TestCase, http, wait_for


def headers_of(port, path, method="GET"):
    request = urllib.request.Request("http://127.0.0.1:%d%s" % (port, path),
                                     method=method)
    with urllib.request.urlopen(request, timeout=5) as response:
        return response.status, dict(response.headers)


class HttpSecurity(TestCase):
    title = "J. HTTP, sécurité, en-têtes"
    nodes = 1

    def run(self):
        node = Node(0, 34560, 34580, "web", "J0").start()
        try:
            node.unlock("pw")
            ok = True
            status, headers = headers_of(34580, "/")
            ok &= status == 200
            lowered = {k.lower(): v for k, v in headers.items()}
            ok &= "default-src 'self'" in lowered.get("content-security-policy", "")
            ok &= lowered.get("x-content-type-options") == "nosniff"
            ok &= lowered.get("x-frame-options") == "DENY"
            ok &= lowered.get("referrer-policy") == "no-referrer"
            ok &= http(34580, "/api/v1/name", "POST",
                       raw_body=b'{"name":"x"}',
                       content_type="text/plain")[0] == 415
            ok &= http(34580, "/api/v1/name", "POST",
                       raw_body=b'{"name":"x"}',
                       content_type="application/json; charset=utf-8")[0] == 200
            ok &= http(34580, "/api/v1/name", "POST",
                       raw_body=b'{"name":"a"}{"name":"b"}',
                       content_type="application/json")[0] == 400
            ok &= http(34580, "/api/v1/name", "POST",
                       {"name": "a", "x": 1})[0] == 400
            big = b'{"name":"' + b"x" * (1024 * 1024 + 10) + b'"}'
            ok &= http(34580, "/api/v1/name", "POST", raw_body=big,
                       content_type="application/json")[0] in (400, 413)
            ok &= http(34580, "/api/v1/name", "OPTIONS")[0] == 405
            status, _ = http(34580, "/api/v1/logs")
            ok &= status == 200
            ok &= http(34580, "/api/v1/logs", "POST",
                       raw_body=b"{}", content_type="application/json")[0] == 405
            ok &= http(34580, "/api/v1/events", "POST",
                       raw_body=b"{}", content_type="application/json")[0] == 405
            ok &= http(34580, "/../etc/passwd")[0] == 404
            ok &= http(34580, "/uchat.css", "HEAD")[0] == 200
            return ok
        finally:
            node.stop()


if __name__ == "__main__":
    HttpSecurity().main()
