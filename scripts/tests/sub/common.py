"""Socle commun des scripts de test uchat (stdlib uniquement).

Chaque script dérive de TestCase, appelle `prepare(N)` (nettoie /tmp/uchat,
crée N+3 dossiers node_NN avec une copie du binaire), puis exécute le test
et affiche `[OK]` ou `[FAIL] - {Intitulé}`.
"""
import base64
import hashlib
import json
import os
import shutil
import signal
import socket
import sqlite3
import subprocess
import sys
import time
import urllib.error
import urllib.request

ROOT = "/tmp/uchat"
BIN_SRC = os.environ.get("UCHAT_BIN", None)

# Couleurs désactivées pour garder une sortie script monotone.
OK_TAG = "[OK]"
FAIL_TAG = "[FAIL]"


def find_binary():
    if BIN_SRC and os.path.isfile(BIN_SRC):
        return BIN_SRC
    here = os.path.dirname(os.path.abspath(__file__))
    for rel in ("../../../bin/uchat-linux-amd64", "../../bin/uchat-linux-amd64",
                "../../../uchat", "../../../bin/uchat", "../../../bin/uchat-linux-amd64"):
        path = os.path.normpath(os.path.join(here, rel))
        if os.path.isfile(path):
            return path
    raise SystemExit("binaire uchat introuvable (UCHAT_BIN ou bin/)")


def setup_dirs(node_count):
    """Nettoie /tmp/uchat et crée node_00..node_(count+2) avec le binaire."""
    shutil.rmtree(ROOT, ignore_errors=True)
    os.makedirs(ROOT, exist_ok=True)
    binary = find_binary()
    total = node_count + 3
    paths = []
    for index in range(total):
        directory = os.path.join(ROOT, "node_%02d" % index)
        os.makedirs(directory, exist_ok=True)
        destination = os.path.join(directory, "uchat")
        shutil.copy2(binary, destination)
        os.chmod(destination, 0o755)
        paths.append(directory)
    return paths


def http(port, path, method="GET", body=None, timeout=5, raw_body=None, content_type=None):
    url = "http://127.0.0.1:%d%s" % (port, path)
    data = raw_body
    headers = {}
    if body is not None:
        data = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    if content_type:
        headers["Content-Type"] = content_type
    request = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(request, timeout=timeout) as response:
            payload = response.read().decode(errors="replace")
            try:
                return response.status, json.loads(payload)
            except Exception:
                return response.status, payload
    except urllib.error.HTTPError as error:
        return error.code, error.read().decode(errors="replace")
    except Exception as error:
        return 0, str(error)


def wait_for(predicate, timeout=15, interval=0.25):
    end = time.time() + timeout
    while time.time() < end:
        try:
            if predicate():
                return True
        except Exception:
            pass
        time.sleep(interval)
    return False


class Node:
    def __init__(self, index, port, web_port, mode="web", name=None, extra=None):
        self.index = index
        self.directory = os.path.join(ROOT, "node_%02d" % index)
        self.port = port
        self.web_port = web_port
        self.mode = mode
        self.name = name or ("node%d" % index)
        self.db = os.path.join(self.directory, "node.db")
        self.log_path = os.path.join(self.directory, "node.log")
        self.extra = extra or []
        self.process = None

    def start(self, bootstrap=None, extra=None):
        args = [os.path.join(self.directory, "uchat"),
                "-port", str(self.port), "-db", self.db,
                "-upnp=false", "-name", self.name, "-log-level", "debug"]
        if bootstrap:
            args += ["-bootstrap", bootstrap]
        if self.mode == "headless":
            args.append("-headless")
        else:
            args += ["-web-port", str(self.web_port), "-web-addr", "127.0.0.1"]
            if self.mode == "apionly":
                args.append("-api-only")
        args += (self.extra + (extra or []))
        log_file = open(self.log_path, "a")
        self.process = subprocess.Popen(
            args, stdout=log_file, stderr=subprocess.STDOUT, cwd=self.directory)
        if self.mode != "headless":
            wait_for(lambda: http(self.web_port, "/api/v1/unlock")[0] in (200, 503), 15)
        return self

    def stop(self, sig=signal.SIGTERM):
        if self.process is None:
            return
        try:
            self.process.send_signal(sig)
            self.process.wait(timeout=10)
        except Exception:
            try:
                self.process.kill()
            except Exception:
                pass
        self.process = None

    def unlock(self, passphrase="secret"):
        return http(self.web_port, "/api/v1/unlock", "POST",
                    {"passphrase": passphrase, "no_passphrase": False})

    def unlock_no_pass(self):
        return http(self.web_port, "/api/v1/unlock", "POST", {"no_passphrase": True})

    def identity(self):
        status, body = http(self.web_port, "/api/v1/identity")
        return body if status == 200 and isinstance(body, dict) else {}

    def pubkey(self):
        if self.mode == "headless":
            try:
                with open(self.db + ".pub") as handle:
                    return handle.read().strip()
            except OSError:
                return ""
        return self.identity().get("pubkey", "")

    def fingerprint(self):
        if self.mode == "headless":
            key = self.pubkey()
            if not key:
                return ""
            return hashlib.sha256(base64.b64decode(key)).digest()[:16].hex()
        return self.identity().get("fingerprint", "")

    def unlock_ready(self):
        status, body = http(self.web_port, "/api/v1/unlock")
        return status == 200 and isinstance(body, dict)

    def peers(self):
        status, body = http(self.web_port, "/api/v1/peers")
        return body if status == 200 and isinstance(body, list) else []

    def contacts(self):
        status, body = http(self.web_port, "/api/v1/contacts")
        return body if status == 200 and isinstance(body, list) else []

    def messages(self):
        status, body = http(self.web_port, "/api/v1/messages?limit=200")
        return body if status == 200 and isinstance(body, list) else []

    def limbo(self, contact_id):
        status, body = http(
            self.web_port, "/api/v1/contact/%s/limbo-messages" % contact_id)
        return body if status == 200 and isinstance(body, list) else []

    def add_contact(self, pubkey):
        return http(self.web_port, "/api/v1/contact", "POST", {"pubkey": pubkey})

    def send_message(self, address, message):
        return http(self.web_port, "/api/v1/message", "POST",
                    {"address": address, "message": message})

    def query(self, sql, args=()):
        con = sqlite3.connect(self.db, timeout=5)
        try:
            rows = con.execute(sql, args).fetchall()
            con.commit()
            return rows
        finally:
            con.close()

    def log_text(self):
        try:
            with open(self.log_path, errors="ignore") as handle:
                return handle.read()
        except OSError:
            return ""


def udp_send(address, payload, source=None):
    sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    sock.bind(source or ("127.0.0.1", 0))
    sock.sendto(payload, address)
    sock.close()


class TestCase:
    """À dériver : title = "...", nodes = N, run() -> bool."""
    title = "test"
    nodes = 2

    def prepare(self):
        setup_dirs(self.nodes)
        return self

    def build_nodes(self):
        raise NotImplementedError

    def run(self):
        raise NotImplementedError

    def cleanup(self):
        pass

    def main(self):
        try:
            self.prepare()
            ok = bool(self.run())
        except Exception as error:
            ok = False
            sys.stderr.write("  exception: %r\n" % (error,))
        finally:
            try:
                self.cleanup()
            except Exception:
                pass
        tag = OK_TAG if ok else FAIL_TAG
        print("%s - %s" % (tag, self.title))
        sys.exit(0 if ok else 1)
