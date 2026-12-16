"""Fabriques de nœuds réutilisables pour les scripts de test."""
from sub.common import Node, setup_dirs, wait_for


def start_web_pair(index_a=0, port_a=34560, web_a=34580,
                   index_b=1, port_b=34561, web_b=34581):
    """Prépare N+3 dossiers puis démarre deux nœuds web liés par bootstrap."""
    setup_dirs(2)
    a = Node(index_a, port_a, web_a, "web", "pair-a").start()
    b = Node(index_b, port_b, web_b, "web", "pair-b").start(
        bootstrap="127.0.0.1:%d" % port_a)
    return a, b


def start_web_trio():
    setup_dirs(3)
    a = Node(0, 34560, 34580, "web", "trio-a").start()
    b = Node(1, 34561, 34581, "web", "trio-b").start(
        bootstrap="127.0.0.1:34560")
    c = Node(2, 34562, 34582, "web", "trio-c").start(
        bootstrap="127.0.0.1:34560")
    return a, b, c


def unlock_all(*nodes, passphrase="pw"):
    results = []
    for node in nodes:
        results.append(node.unlock(passphrase + "-" + node.name))
    return results
