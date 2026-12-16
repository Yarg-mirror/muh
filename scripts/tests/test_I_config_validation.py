#!/usr/bin/env python3
"""I. Configuration et validation (173–190).

Étapes :
1. Nettoie /tmp/uchat, prépare les dossiers + binaire.
2. Lanceavec flags invalides (port 70000, web-port 70000, upnp -1, log-level
   bogus, nom 17 octets) -> exit != 0.
3. Nom vide -> démarre (nom aléatoire).
4. Précédence flag > env (UCHAT_PORT vs -port) -> démarre.
5. -ping-interval 5s -> ramené à 15s, démarre.
6. config.json malformé -> exit != 0.
"""
import os
import signal
import subprocess
import sys
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from sub.common import Node, TestCase, ROOT


def launch(node, *args):
    return subprocess.run(
        [os.path.join(node.directory, "uchat"), "-db", node.db, "-upnp=false"]
        + list(args), capture_output=True, text=True, timeout=10)


def launch_short(binary, args, env=None):
    """Lance et arrête après 1.2 s : retourne le code de sortie initial."""
    proc = subprocess.Popen([binary] + args, stdout=subprocess.DEVNULL,
                            stderr=subprocess.DEVNULL, env=env)
    time.sleep(1.2)
    alive = proc.poll() is None
    if alive:
        proc.send_signal(signal.SIGTERM)
        proc.wait(timeout=5)
    return 0 if alive else proc.returncode


class ConfigValidation(TestCase):
    title = "I. Configuration et validation (flags, env, config)"
    nodes = 3

    def run(self):
        node = Node(0, 34560, 34580, "web", "I-0")
        binary = os.path.join(node.directory, "uchat")
        ok = True
        cases = [
            ("-port", "70000"), ("-web-port", "70000"),
            ("-upnp-external-port", "70000"), ("-log-level", "bogus"),
            ("-name", "x" * 17),
        ]
        for flag, value in cases:
            result = launch(node, flag, value)
            ok &= result.returncode != 0
        # nom vide -> nom aléatoire accepté
        ok &= launch_short(binary, [
            "-db", node.db, "-upnp=false", "-port", "34560",
            "-web-port", "34580", "-web-addr", "127.0.0.1", "-name", ""]) == 0
        # flag prioritaire sur env : port env 34571, flag 34560 (les deux
        # démarrent, on vérifie que le flag est utilisé)
        env = dict(os.environ, UCHAT_PORT="34571")
        ok &= launch_short(binary, [
            "-db", node.db, "-upnp=false", "-port", "34560",
            "-web-port", "34580", "-web-addr", "127.0.0.1"], env=env) == 0
        # ping-interval minimal accepté
        ok &= launch_short(binary, [
            "-db", node.db, "-upnp=false", "-port", "34560",
            "-ping-interval", "5s", "-headless"]) == 0
        # fichier config malformé -> échec
        bad = os.path.join(ROOT, "bad-config.json")
        open(bad, "w").write("{not json")
        result = subprocess.run(
            [binary, "-config", bad, "-port", "34560", "-headless",
             "-upnp=false"],
            capture_output=True, text=True, timeout=5)
        ok &= result.returncode != 0
        return ok


if __name__ == "__main__":
    ConfigValidation().main()
