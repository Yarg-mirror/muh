# Format UDP binaire

Ce document décrit le format binaire expérimental utilisé en parallèle de
l'ancien format JSON. Le choix de l'émission se fait avec la constante Go :

```go
envelope.BinaryFormat
```

- `true` : émission au format binaire, format par défaut ;
- `false` : émission au format JSON historique.

Pendant la phase de comparaison, un nœud accepte **les deux formats en
réception**, quel que soit le réglage de la constante. Le format binaire est
détecté par sa signature `UCHT` ; sinon, le paquet est interprété comme du JSON
ou comme un message brut historique.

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
| 4 | 1 | `version` | `u8`, actuellement `0` |
| 5 | 1 | `type` | `u8`, voir la table ci-dessous |
| 6 | 1 | `flags` | `u8`, `0` pour l'instant |
| 7 | 1 | `reserved` | `u8`, doit valoir `0` |
| 8 | 16 | `sender_id` | `[16]byte` |
| 24 | 16 | `recipient_id` | `[16]byte` |
| 40 | 8 | `timestamp` | `int64` UnixNano |
| 48 | 8 | `seq` | `uint64`, actuellement `0` |
| 56 | 12 | `nonce` | `[12]byte`, zéro en v0 |
| 68 | 2 | `payload_len` | `uint16`, big-endian |
| 70 | 32 | `checksum` | SHA-256 binaire |
| 102 | … | `payload` | `payload_len` octets |

Le champ `payload_len` doit être exactement égal à `len(paquet) - 102`.

## Types

Les valeurs de `type` sont celles de `EnvelopeType` :

| Valeur | Type | Payload |
|---:|---|---|
| 0 | `HELLO` | JSON `helloPayload` |
| 1 | `PING` | vide |
| 2 | `PONG` | vide |
| 3 | `MSG` | texte UTF-8 brut |
| 4 | `MSG_ACK` | checksum hexadécimal ASCII |
| 5 | `PEERS` | vide pour l'instant |
| 6 | `HELLO_ACK` | JSON `helloPayload` |
| 7 | `REJECT` | JSON `rejectPayload` |

### `HELLO` et `HELLO_ACK`

Le payload reste le JSON actuel :

```json
{"type":"node","name":"alice"}
```

- `type` vaut `node` ou `headless` ;
- `name` est le nom d'affichage UTF-8, 16 octets maximum.

Les noms ne sont pas répétés dans le header. Les identifiants du header sont
des fingerprints du endpoint.

### `MSG`

Le payload est le texte brut UTF-8, sans échappement JSON. Un message de 1
octet donne donc un paquet de 103 octets, et 1150 octets de texte donnent
1252 octets.

### `MSG_ACK`

Le payload contient le checksum du `MSG` acquitté, sous forme **hexadécimale
ASCII** (64 octets), comme dans l'ancien format. C'est un choix de transition :
il pourra devenir 32 octets binaires dans une version ultérieure.

### `REJECT`

Le payload reste le JSON actuel :

```json
{"reason":"unknown_peer"}
```

### `PEERS`

Payload vide pour l'instant.

## Identifiants

En v0, `sender_id` et `recipient_id` sont des fingerprints de 16 octets du
endpoint canonique `ip:port` :

```text
sender_id    = SHA-256(ip:port de l'émetteur)[:16]
recipient_id = SHA-256(ip:port du destinataire)[:16]
```

Le endpoint est celui observé par le pair : adresse IP source et port source.
Un nœud écoute sur un port fixe ; lorsque la socket est bindée sur une adresse
wildcard, l'IP source est obtenue via la table de routage pour la destination
(`net.DialUDP`), puis combinée avec le port d'écoute.

Un `recipient_id` entièrement nul est autorisé lorsque le destinataire n'est
pas encore connu, notamment pour un premier `HELLO`.

Les identifiants ne sont actuellement ni des clés publiques ni des identités
cryptographiques. En v1, ils deviendront des fingerprints de clés publiques.

## Checksum

Le checksum est calculé sur :

```text
header avec le champ checksum mis à zéro || payload
```

Le calcul couvre donc également `magic`, `version`, `type`, `flags`,
`sender_id`, `recipient_id`, `timestamp`, `seq`, `nonce`, `payload_len` et le
payload. Contrairement au checksum JSON historique, un changement de type ou
de flags est détecté.

Le checksum est un contrôle d'intégrité et de déduplication. Ce n'est **pas**
une authentification : il n'est pas clé. La signature et le chiffrement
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
9. vérifier que `sender_id == fingerprint(remote IP:port)` ;
10. accepter `recipient_id` nul, ou vérifier qu'il correspond au fingerprint
    du endpoint local utilisé pour joindre l'émetteur ;
11. vérifier la politique applicative (`HELLO` peut ajouter un pair inconnu,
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
| `PING` / `PONG` | 102 |
| `MSG` minimal | 103 |
| `MSG` maximal | 1252 |
| Paquet IPv6 sur wire | 1300 |
| Paquet IPv4 sur wire | 1280 |

## Comparaison avec JSON

Le format JSON historique est conservé pour comparaison :

- `envelope.BinaryFormat = false` émet le JSON ;
- le récepteur accepte JSON et binaire ;
- le checksum JSON couvre `sender + recipient + payload + timestamp` ;
- le compteur de l'UI compte l'enveloppe du format actif : 102 + payload en
  binaire, ou la taille JSON échappée en mode JSON.

Le format binaire supprime l'échappement JSON : 1150 octets de texte sont
toujours possibles, quels que soient les caractères.

## Exemple de référence

Enveloppe `MSG`, payload `"hello"`, sender `127.0.0.1:34568`, recipient
`127.0.0.1:34569`, timestamp `2026-12-05T00:00:00Z`, seq `0` :

```text
sender_id    = 6809520dda99f7e7a03ee2987eed2fbb
recipient_id = ef4f562c97008377bb8f1b1d9554e97e
timestamp_ns = 1796428800000000000
checksum     = c2a36e9396c960603b3bbe24a9ac95b20d7903a3feff1d62a0af63e980aaa015
```

Le paquet complet (107 octets) est :

```text
55434854000300006809520dda99f7e7a03ee2987eed2fbbef4f562c97008377bb8f1b1d9554e97e18ee3279c848000000000000000000000000000000000000000000000005c2a36e9396c960603b3bbe24a9ac95b20d7903a3feff1d62a0af63e980aaa01568656c6c6f
```

## Évolutions prévues

Une version `1` pourra réutiliser le même header avec :

- `sender_id`/`recipient_id` = fingerprints de clés publiques ;
- `flags` avec un bit `encrypted` et un bit `signed` ;
- `nonce` rempli ;
- `MSG.payload` = ciphertext AEAD ;
- clés publiques complètes échangées dans `HELLO`.

Le checksum pourra alors devenir un tag d’authentification ou être conservé
pour la déduplication, selon le protocole crypto retenu. Ce n’est pas encore
implémenté ; v0 utilise uniquement le checksum SHA-256 et un nonce nul.
