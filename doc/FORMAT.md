# Format UDP binaire

Ce document décrit le format binaire utilisé par le transport UDP. C'est le
seul format : tout datagramme qui ne commence pas par la signature `UCHT` est
ignoré.

## Lire ce document

Trois passes suffisent :

- **Vue d’ensemble** : [Tailles](#tailles) et
  [exemple de référence](#exemple-de-référence) — ce qu’un paquet doit
  mesurer et contenir ;
- **Implémentation** : header, types et payloads ci-dessous ;
- **Débogage** : la section [Réception et validation](#réception-et-validation),
  dans l’ordre de contrôle réel.

## Principes

- Header fixe de **102 octets**, suivi d'un payload de longueur variable.
- Entiers **big-endian**, sans padding ni alignement implicite.
- Aucun cast de structure Go : le header est lu/écrit aux offsets documentés
  avec `encoding/binary.BigEndian`.
- Taille totale maximale : **1252 octets**, pour tenir dans un MTU 1300 avec
  IPv6 (`1252 + 8 UDP + 40 IPv6 = 1300`).
- Payload maximal : **1150 octets** (`1252 - 102`).
- Les paquets plus petits que le header, plus gros que 1252, ou dont le header
  est invalide sont ignorés.

## Header

| Offset | Taille | Champ | Encodage |
|---:|---:|---|---|
| 0 | 4 | `magic` | `"UCHT"` = `55 43 48 54` |
| 4 | 1 | `version` | `u8`, actuellement `1` |
| 5 | 1 | `type` | `u8`, voir la table ci-dessous |
| 6 | 1 | `flags` | `u8` : bit 0 (`1`) = enveloppe signée (trailer de 64 octets après le payload, hors `payload_len`) ; autres bits à `0` |
| 7 | 1 | `reserved` | `u8`, doit valoir `0` |
| 8 | 16 | `sender_id` | `[16]byte` |
| 24 | 16 | `recipient_id` | `[16]byte` |
| 40 | 8 | `timestamp` | `int64` UnixNano |
| 48 | 8 | `seq` | `uint64`, actuellement `0` |
| 56 | 12 | `nonce` | `[12]byte`, zéro en v1 |
| 68 | 2 | `payload_len` | `uint16`, big-endian |
| 70 | 32 | `checksum` | SHA-256 binaire |
| 102 | … | `payload` | `payload_len` octets |

Le champ `payload_len` doit être exactement égal à `len(paquet) - 102`, plus 64 octets de trailer de signature si le bit `signed` est positionné. La signature Ed25519 porte sur les octets précédant le trailer (header complet, checksum inclus, puis payload), avec la clé privée correspondant à la clé publique annoncée — seuls `HELLO`/`HELLO_ACK` sont signés à ce jour.

## Types

Les valeurs de `type` sont celles de `EnvelopeType` :

| Valeur | Type | Payload |
|---:|---|---|
| 0 | `HELLO` | `[mode u8][name_len u8][peer_count u16][name][pubkey 32o optionnelle]` |
| 1 | `PING` | vide |
| 2 | `PONG` | `[timestamp int64][peer_count u16]` |
| 3 | `MSG` | texte UTF-8 brut |
| 4 | `MSG_ACK` | checksum binaire 32 octets |
| 5 | `PEERS` | `[total u16][listed u8][records]` |
| 6 | `HELLO_ACK` | `[mode u8][name_len u8][peer_count u16][name][pubkey 32o optionnelle]` |
| 7 | `REJECT` | code `u8` |
| 8 | `PEERS_ACK` | `[total u16][listed u8][records]` |
| 9 | `ENDPOINT_QUERY` | nonce 16 octets |
| 10 | `ENDPOINT_REPLY` | `[nonce 16][endpoint texte]` |
| 11 | `GOODBYE` | `[timestamp int64]` UnixNano big-endian, 8 octets |

### `HELLO` et `HELLO_ACK`

Payload binaire :

| Offset | Taille | Champ |
|---:|---:|---|
| 0 | 1 | `mode` : `0` = `node`, `1` = `headless` |
| 1 | 1 | `name_len` |
| 2 | 2 | `peer_count` : nombre de pairs connectés, `uint16` big-endian |
| 4 | … | `name` UTF-8, `name_len` octets |
| 4+name_len | 32 | `pubkey` Ed25519 (optionnelle, absente des anciens nœuds) |

`name_len` vaut au maximum **16**. `peer_count` est le nombre de pairs
connectés que le nœud possède au moment de l'envoi ; c'est une information
d'observation, pas une garantie. Il est réactualisé à chaque `PING`/`PONG`.
Un payload dont `name_len` ne correspond pas à la longueur reçue, dont le mode
est inconnu ou dont le nom n'est pas de l'UTF-8 valide est rejeté.

Les noms ne sont pas répétés dans le header. Pour un `HELLO`/`HELLO_ACK`
signé, `sender_id` est le fingerprint de la clé publique annoncée
(16 premiers octets de son SHA-256, non réversible) et l'enveloppe est
signée avec la clé privée correspondante : le récepteur vérifie la
signature avec la clé annoncée, ce qui prouve la possession de la clé
privée, pas à elle seule le nom déclaré. La clé apprise est mémorisée
pour le pair (premier usage) ; un HELLO ultérieur annonçant une autre clé
pour le même endpoint est rejeté. Un payload sans clé publique (ancien
nœud) reste accepté sans signature — les identifiants du header sont alors
des fingerprints de l'endpoint, comme avant.

### `MSG`

Le payload est le texte brut UTF-8, sans échappement JSON. Un message de 1
octet donne donc un paquet de 103 octets, et 1150 octets de texte donnent
1252 octets.

### `PONG`

Le payload contient l'horodatage du `PING` correspondant (`int64` UnixNano
big-endian) suivi du `peer_count` du répondeur (`uint16` big-endian) :
**10 octets**. Le nœud qui reçoit le `PONG` calcule le RTT et met à jour le
compteur du pair, sans parsing de chaîne.

### `REJECT`

Le payload est un code `u8` :

| Valeur | Raison |
|---:|---|
| 0 | `unknown_peer` |
| 1 | `full` : le nœud a déjà `maxPeers` pairs ; le demandeur retire l'entrée pending sans réessayer |

### `ENDPOINT_QUERY` et `ENDPOINT_REPLY`

Découverte native de l'endpoint public, utilisée par `-stun`.

`ENDPOINT_QUERY` : payload de 16 octets, un nonce aléatoire. Le récepteur peut
répondre même s'il ne connaît pas l'émetteur et avant tout handshake.

`ENDPOINT_REPLY` : `[nonce 16][endpoint texte]`. `endpoint` est l'adresse
source `ip:port` observée par le répondeur. Le demandeur vérifie le nonce, la
source de la réponse et la validité de l'endpoint. L'observateur est un nœud
uchat public ; ce n'est pas le protocole STUN standard. La découverte a lieu au
démarrage et n'est pas rafraîchie périodiquement.

### `PEERS` et `PEERS_ACK`

Payload : `[total u16][listed u8][records...]`.

| Offset | Taille | Champ |
|---:|---:|---|
| 0 | 2 | `total` : nombre de pairs connectés de l'émetteur |
| 2 | 1 | `listed` : nombre d'enregistrements, **50 maximum** |
| 3 | … | records |

Chaque record : `[family u8][port u16][ip 4 ou 16 octets]`, soit **7 octets
IPv4** et **19 octets IPv6**.

`PEERS` est envoyé à la réception d'un `PONG` : liste triée par `peer_count`
**décroissant**. `PEERS_ACK` répond à un `PEERS` : liste triée **croissant**.
Les deux listes excluent les pairs pending (non handshakés), le destinataire et
le nœud lui-même, et sont tronquées à 50 entrées ; `total` reste le compte
complet. Un `PEERS_ACK` ne déclenche aucune réponse. On n'envoie `PEERS` que
si le pair annonce strictement moins de pairs que nous ; s'il annonce
`total == 200` (plein), on n'envoie ni `PEERS` ni `PEERS_ACK`.

### `GOODBYE`

Payload : `[timestamp int64]` UnixNano big-endian, **8 octets**
(enveloppe de 110 octets) — l’heure d’arrêt déclarée par l’émetteur.
Envoyé une fois lors de l’extinction du nœud, avant la fermeture de
son socket UDP, à chacun de ses pairs connectés. Le récepteur retire
l’émetteur de sa liste (connecté ou pending) au lieu d’attendre le
timeout de vivacité. Pas d’accusé, pas de retransmission : si le
datagramme est perdu ou si le nœud meurt sans prévenir (crash, kill),
le timeout s’applique comme avant. Le timestamp est informatif
(horloge de l’émetteur, jamais utilisée pour ordonner) ; seul
l’émetteur lui-même peut être retiré de cette façon, son fingerprint
étant vérifié avant dispatch.

## Identifiants

En v1, `sender_id` et `recipient_id` sont des fingerprints de 16 octets du
endpoint canonique `ip:port` :

```text
sender_id    = SHA-256(sender ip:port)[:16]
recipient_id = SHA-256(recipient ip:port)[:16]
```

L’endpoint est celui observé par le pair : IP source et port source.
La socket écoute sur un port fixe ; bindée en wildcard, l’IP source
est obtenue via la table de routage pour la destination
(`net.DialUDP`), combinée au port d’écoute. `-advertise`, s’il est
configuré, remplace cet endpoint local pour les deux fingerprints.

- `recipient_id` entièrement nul : autorisé si le destinataire n’est
  pas encore connu, notamment pour un premier `HELLO`.
- Ni clés publiques ni identités cryptographiques en v1 (voir
  [Évolutions prévues](#évolutions-prévues)). Sans `-advertise`,
  l’émetteur calcule `sender_id` depuis son endpoint local et le
  récepteur le compare à la source observée : un NAT qui réécrit
  l’adresse casse alors le handshake ; `-advertise` déclare l’endpoint
  public. Ni découverte automatique ni relais pour l’instant.

## Checksum

Le checksum est calculé sur :

```text
header with checksum field zeroed || payload
```

Le calcul couvre donc aussi `magic`, `version`, `type`, `flags`,
`sender_id`, `recipient_id`, `timestamp`, `seq`, `nonce`,
`payload_len` et le payload : changer de type ou de flags est détecté.

Contrôle d’intégrité et de déduplication uniquement — non lié à une
clé, ce n’est **pas** une authentification. Signature et chiffrement
viendront dans un format versionné ultérieur.

## Réception et validation

Ordre recommandé :

1. rejeter si la taille est inférieure à 102 ou supérieure à 1252 ;
2. vérifier `magic` ;
3. vérifier `version` ;
4. vérifier `reserved == 0` ;
5. vérifier que `type` est une valeur connue ;
6. lire `payload_len` et vérifier la longueur exacte ;
7. vérifier que `payload_len <= 1150` ;
8. recalculer et vérifier le checksum ;
9. traiter `ENDPOINT_QUERY` et `ENDPOINT_REPLY` avant les fingerprints : ils
   sont acceptés avant tout handshake et ne suivent pas les étapes suivantes ;
10. vérifier que `sender_id == fingerprint(remote IP:port)` ;
11. accepter `recipient_id` nul, ou vérifier qu'il correspond au fingerprint
    de l'endpoint local utilisé pour joindre l'émetteur ;
12. vérifier la politique applicative (`HELLO` peut ajouter un pair inconnu,
    les autres types sont refusés et reçoivent un `REJECT` si le pair est
    inconnu).

Un checksum valide mais une mauvaise empreinte d'émetteur ou de destinataire
entraîne le drop du paquet.

## Tailles

| Élément | Taille |
|---|---:|
| Header | 102 |
| Payload maximal | 1150 |
| Enveloppe maximale | 1252 |
| `PING` | 102 |
| `PONG` | 112 |
| `GOODBYE` | 110 |
| `MSG_ACK` | 134 |
| `HELLO` vide | 106 |
| `MSG` minimal | 103 |
| `MSG` maximal | 1252 |
| `PEERS`/`PEERS_ACK` max (50 IPv6) | 1055 |
| Paquet IPv6 sur wire | 1300 |
| Paquet IPv4 sur wire | 1280 |

## Exemple de référence

Enveloppe `MSG`, payload `"hello"`, sender `127.0.0.1:34568`, recipient
`127.0.0.1:34569`, timestamp `2026-12-05T00:00:00Z`, seq `0` :

```text
sender_id    = 6809520dda99f7e7a03ee2987eed2fbb
recipient_id = ef4f562c97008377bb8f1b1d9554e97e
timestamp_ns = 1796428800000000000
checksum     = d0c03f29a60db5e93f5741e6c25d3410b083adef9f29d7f2663054255d517aa4
```

Le paquet complet (107 octets) est :

```text
55434854010300006809520dda99f7e7a03ee2987eed2fbbef4f562c97008377bb8f1b1d9554e97e18ee3279c848000000000000000000000000000000000000000000000005d0c03f29a60db5e93f5741e6c25d3410b083adef9f29d7f2663054255d517aa468656c6c6f
```

## Évolutions prévues

Une version `2` pourra réutiliser le même header :

- `sender_id`/`recipient_id` = fingerprints de clés publiques ;
- `flags` avec un bit `encrypted` et un bit `signed` ;
- `nonce` rempli ;
- `MSG.payload` = ciphertext AEAD ;
- clés publiques complètes échangées dans `HELLO`.

État au 2026-12-10 : le bit `signed`, la clé publique dans `HELLO` et la
signature des `HELLO`/`HELLO_ACK` existent déjà en format v1 (voir
ci-dessus) ; les identifiants des autres types restent des fingerprints
d'endpoint. Restent à la v2 : signer tous les types, chiffrer les `MSG`
et remplir la nonce. Le checksum pourra alors devenir un tag
d’authentification ou rester de la déduplication, selon le protocole
crypto retenu.
