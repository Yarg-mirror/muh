"""Flux message réutilisable : envoi et attente de livraison."""
from sub.common import wait_for


def send_and_wait(sender, target, text, timeout=15):
    """Envoie text par fingerprint et attend qu'il soit visible chez target."""
    status, body = sender.send_message(target.fingerprint(), text)
    if status != 200:
        return False
    return wait_for(lambda: any(m.get("message") == text
                                for m in target.messages()), timeout)


def wait_messages(node, text, timeout=15):
    return wait_for(lambda: any(m.get("message") == text
                                for m in node.messages()), timeout)


def wait_status(node, text, status, timeout=15):
    return wait_for(lambda: any(m.get("message") == text and m.get("status") == status
                                for m in node.messages()), timeout)
