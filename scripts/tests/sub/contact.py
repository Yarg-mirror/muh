"""Flux contact réutilisable : ajout, acceptation, refus (indépendant des tests)."""
import time
from sub.common import http, wait_for


def contact_state(node, target_fp):
    for contact in node.contacts():
        if contact.get("id") == target_fp:
            return contact.get("state", "")
    return ""


def wait_incoming(node, sender_fp, timeout=15):
    return wait_for(lambda: contact_state(node, sender_fp) == "incoming", timeout)


def wait_accepted(a, b, timeout=15):
    return wait_for(lambda: contact_state(b, a.fingerprint()) == "accepted"
                    and contact_state(a, b.fingerprint()) == "accepted", timeout)


def accept_pair(a, b, timeout=15):
    """Contact A -> B : ajout, attente incoming chez B, acceptation, attente
    accepted des deux côtés. Retourne True si toutes les étapes réussissent."""
    if a.add_contact(b.pubkey())[0] != 200:
        return False
    if not wait_incoming(b, a.fingerprint(), timeout):
        return False
    if http(b.web_port, "/api/v1/contact/%s/accept" % a.fingerprint(),
            "POST", {})[0] != 200:
        return False
    return wait_accepted(a, b, timeout)


def refuse_contact(node, sender_fp):
    return http(node.web_port, "/api/v1/contact/%s/refuse" % sender_fp,
                "POST", {})


def unblock_contact(node, contact_fp):
    return http(node.web_port, "/api/v1/contact/%s/unblock" % contact_fp,
                "POST", {})
