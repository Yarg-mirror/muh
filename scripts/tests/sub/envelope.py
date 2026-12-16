"""Encodage d'enveloppes binaires uchat en Python (pour tests forgés UDP)."""
import hashlib
import struct
import time

MAGIC = b"UCHT"
VERSION = 1
HEADER = 102
MAX_PAYLOAD = 1252 - HEADER
FLAG_SIGNED = 1

# Types (voir src/envelope/envelope.go)
HELLO, PING, PONG, MSG, MSG_ACK, PEERS, HELLO_ACK, REJECT, PEERS_ACK, \
    GOODBYE, CONTACT_OFFER, CONTACT_OFFER_ACK, SEARCH_PEER, SEARCH_PEER_ACK, \
    PEERS_LAN, CHANGENAME, CHANGENAME_ACK, USER_BINDING = range(18)


def build_payload(typ, payload=b"", flags=0, sender_id=b"\x00" * 16,
                  recipient_id=b"\x00" * 16, seq=0, nonce=b"\x00" * 12):
    header = bytearray(HEADER)
    header[0:4] = MAGIC
    header[4] = VERSION
    header[5] = typ
    header[6] = flags
    header[7] = 0
    header[8:24] = sender_id[:16].ljust(16, b"\x00")
    header[24:40] = recipient_id[:16].ljust(16, b"\x00")
    header[40:48] = struct.pack(">Q", int(time.time() * 1e9))
    header[48:56] = struct.pack(">Q", seq)
    header[56:68] = nonce[:12].ljust(12, b"\x00")
    header[68:70] = struct.pack(">H", len(payload))
    # checksum sur header (checksum=0) || payload
    digest = hashlib.sha256(bytes(header) + payload).digest()
    header[70:102] = digest
    return bytes(header) + payload


def send_udp(address, data, source=("127.0.0.1", 0)):
    import socket
    sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    sock.bind(source)
    sock.sendto(data, address)
    sock.close()
