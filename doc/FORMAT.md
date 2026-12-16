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
- Payload maximal : **1150 octets** (`1252 - 102`) pour une enveloppe non signée ; **1086 octets** pour une enveloppe signée (trailer de 64 octets inclus dans les 1252).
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
| 48 | 8 | `seq` | `uint64`, compteur par destinataire strictement croissant (`0` = pas de séquence : envoi à un pair dont la clé n’est pas encore apprise) |
| 56 | 12 | `nonce` | `[12]byte`, zéro en v1 |
| 68 | 2 | `payload_len` | `uint16`, big-endian |
| 70 | 32 | `checksum` | SHA-256 binaire |
| 102 | … | `payload` | `payload_len` octets |

Le champ `payload_len` doit être exactement égal à `len(paquet) - 102`, plus 64 octets de trailer de signature si le bit `signed` est positionné. La signature Ed25519 porte sur les octets précédant le trailer (header complet, checksum inclus, puis payload), avec la clé privée correspondant à la clé publique annoncée (`HELLO`/`HELLO_ACK`) ou apprise lors du handshake (tous les autres types). Tous les types sont signés ; une enveloppe non signée est rejetée.

## Types

Les valeurs de `type` sont celles de `EnvelopeType` :

| Valeur | Type | Payload |
|---:|---|---|
| 0 | `HELLO` | `[mode u8][name_len u8][peer_count u16][name][pubkey 32o obligatoire]` |
| 1 | `PING` | vide |
| 2 | `PONG` | `[timestamp int64][peer_count u16][vu texte optionnel]` |
| 3 | `MSG` | texte UTF-8 brut |
| 4 | `MSG_ACK` | checksum binaire 32 octets |
| 5 | `PEERS` | `[total u16][listed u8][records]` |
| 6 | `HELLO_ACK` | `[mode u8][name_len u8][peer_count u16][name][pubkey 32o][vu texte optionnel]` |
| 7 | `REJECT` | code `u8` |
| 8 | `PEERS_ACK` | `[total u16][listed u8][records]` |
| 9 | `GOODBYE` | `[timestamp int64]` UnixNano big-endian, 8 octets |
| 10 | `CONTACT_OFFER` | `[nonce 16][pubkey 32][name_len u8][name]` signé |
| 11 | `CONTACT_OFFER_ACK` | `[nonce 16][pubkey 32]` signé |
| 12 | `SEARCH_PEER` | `[fingerprint 16]` signé |
| 13 | `SEARCH_PEER_ACK` | `[fingerprint 16][endpoint texte optionnel]` signé |
| 14 | `PEERS_LAN` | `[total u16][listed u8][entrées]` : adresses publiques + candidats LAN |
| 15 | `CHANGENAME` | nouveau nom UTF-8 brut (1 à 16 octets), signé |
| 16 | `CHANGENAME_ACK` | nom propre du répondeur UTF-8 brut (1 à 16 octets), signé |
| 17 | `USER_BINDING` | `[userPub 32][transportPub 32][userSig 64]` signé |

### `HELLO` et `HELLO_ACK`

Payload binaire :

| Offset | Taille | Champ |
|---:|---:|---|
| 0 | 1 | `mode` : `0` = `node`, `1` = `headless` |
| 1 | 1 | `name_len` |
| 2 | 2 | `peer_count` : nombre de pairs connectés, `uint16` big-endian |
| 4 | … | `name` UTF-8, `name_len` octets |
| 4+name_len | 32 | `pubkey` Ed25519 |
| 4+name_len+32 | ≤48 | suffixe : `vu` `ip:port` source observé (HELLO_ACK seul, optionnel), suivi d’un séparateur `0x00` et des candidats LAN optionnels (voir ci-dessous) |

`name_len` vaut au maximum **16**. `peer_count` est le nombre de pairs
connectés que le nœud possède au moment de l'envoi ; c'est une information
d'observation, pas une garantie. Il est réactualisé à chaque `PING`/`PONG`.
Un payload dont `name_len` ne correspond pas à la longueur reçue (suffixe
`vu` au-delà de la clé : tout dépassement de 48 octets est ignoré, pas
rejeté), dont le mode est inconnu ou dont le nom n'est pas de l'UTF-8
valide est rejeté. Le `vu` n’existe qu’après une clé publique : un
`HELLO_ACK` sans clé ne porte donc jamais de `vu`. Un suffixe portant
des candidats LAN commence par le `vu` (vide pour un `HELLO` initial),
puis un octet `0x00`, puis **4 candidats maximum de 6 octets**
(`IPv4 4o + port u16`) : le suffixe total reste borné à 48 octets, donc
un décodeur antérieur accepte le payload et ignore le `vu` devenu
illisible, sans perdre le handshake.

Les noms ne sont pas répétés dans le header. Pour un `HELLO`/`HELLO_ACK`
signé, l'enveloppe est signée avec la clé privée annoncée : le récepteur
vérifie la signature avec cette clé, ce qui prouve la possession de la
clé privée, pas à elle seule le nom déclaré. `sender_id` reste
informatif (voir « Identifiants »). La clé apprise est mémorisée
pour le pair (premier usage) ; un HELLO ultérieur annonçant une autre clé
pour le même endpoint est rejeté. Un payload sans clé publique est
rejeté : il n'y a pas de forme non signée acceptée.

### `MSG`

Le payload est le texte brut UTF-8, sans échappement JSON. Un `MSG`
signé de 1 octet donne un paquet de 167 octets (102 header + 1 texte +
64 signature), et 1086 octets de texte donnent les 1252 octets maximaux.

### `PONG`

Le payload contient l'horodatage du `PING` correspondant (`int64` UnixNano
big-endian) suivi du `peer_count` du répondeur (`uint16` big-endian) :
**10 octets**, plus un suffixe optionnel `vu` (≤48 octets) : l’`ip:port`
source du `PING` observée par le répondeur. Le nœud qui reçoit le `PONG`
calcule le RTT, met à jour le compteur du pair, et adopte le `vu` s’il est
public (voir « Identifiants »). Un suffixe de plus de 48 octets est ignoré.

### `REJECT`

Le payload est un code `u8` :

| Valeur | Raison |
|---:|---|
| 0 | `unknown_peer` |
| 1 | `full` : le nœud a déjà `maxPeers` pairs ; le demandeur retire l'entrée pending sans réessayer |
| 2 | `unknown_sender` : nœud sans store de messages ; le `MSG` n'est ni stocké ni acquitté ; côté émetteur, les envois en attente vers ce pair passent en `failed`, sans retry ni `HELLO` |
| 3 | `contact_refused` : offre de contact refusée par le destinataire ; le demandeur supprime sa ligne `outgoing` en silence et cesse de renvoyer l’offre |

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

### `PEERS_LAN`

Payload : même en-tête que `PEERS`, puis par entrée : le record de
l’adresse publique du pair, un compteur `u8` (≤ 4), puis autant de
records candidats (même format). Seules les entrées avec candidats
partent dans ce type ; il est envoyé en plus de `PEERS` aux mêmes
déclencheurs, borné à 1000 octets. Un nœud ne relaie les candidats
d’un pair que vers un destinataire vu avec la même IP publique
observée que ce pair, ou déjà joint en adresse privée. Le récepteur
enregistre les candidats par adresse publique, compose d’abord le
candidat partageant le plus long préfixe commun avec ses propres
interfaces, puis les suivants, puis l’adresse publique en dernier.
Les candidats non privés, loopback et ses propres adresses sont
filtrés à la réception ; les adresses link-local ne sont jamais
annoncées.

### `GOODBYE`

Payload : `[timestamp int64]` UnixNano big-endian, **8 octets**
(enveloppe de 110 octets) — l’heure d’arrêt déclarée par l’émetteur.
Envoyé une fois lors de l’extinction du nœud, avant la fermeture de
son socket UDP, à chacun de ses pairs connectés. Le récepteur retire
l’émetteur de sa liste (connecté ou pending) au lieu d’attendre le
timeout de vivacité. Pas d’accusé, pas de retransmission : si le
datagramme est perdu ou si le nœud meurt sans prévenir (crash, kill),
le timeout s’applique comme avant. Le timestamp borne la fraîcheur :
le récepteur n’accepte le `GOODBYE` que si le timestamp est à
±2 minutes de son horloge — hors fenêtre, il est ignoré (anti-rejeu)
et le timeout s’applique. Jamais utilisé pour ordonner ; seul
l’émetteur lui-même peut être retiré de cette façon, son fingerprint
étant vérifié avant dispatch.

### `CONTACT_OFFER` / `CONTACT_OFFER_ACK`

`CONTACT_OFFER` : `[nonce 16][pubkey 32][name_len u8][name UTF-8]`
(49 + nom octets), signé par l’émetteur et lié au destinataire par
`recipient_id`. Le nonce est aléatoire (16 octets, jamais réutilisé
pour une autre offre) ; il prouve la possession de la clé annoncée.
`CONTACT_OFFER_ACK` : `[nonce 16][pubkey 32]` (48 octets), signature
de l’accepteur, nonce repris de l’offre reçue. Le récepteur d’un ACK
n’accepte que le nonce de son offre `outgoing` en cours et la clé du
pair ayant fait le handshake. Offres croisées : chacun accepte
localement et répond par l’ACK de l’offre reçue. Pas de limite de
temps : un resend au (re)connect rejoue la même offre (même nonce),
au plus une fois par heure et par fingerprint.

### `CHANGENAME` / `CHANGENAME_ACK`

Payload : le nom UTF-8 brut, sans préfixe (1 à 16 octets, même
validation que le nom du `HELLO`), signé et lié au destinataire
par `recipient_id`. `CHANGENAME` est émis par un nœud qui vient
de changer de nom vers chacun de ses contacts `accepted`
connectés. `CHANGENAME_ACK` est l'accusé best-effort du
récepteur, portant son propre nom courant au même format — son
récepteur suit la même règle de mise à jour. La mise à jour du
nom stocké n'a lieu que si l'émetteur est un contact `accepted`
du récepteur (sinon l'enveloppe est ignorée, sans ACK), et
l'identité de l'émetteur est liée à la clé apprise au handshake
pour son adresse, pas seulement au `sender_id` d'en-tête. Jamais
utilisé pour ordonner ni admettre. Un contact absent au moment
du renommage convergence au prochain `HELLO` (la persistance du
nom annoncé au handshake joue le même rôle).

### `USER_BINDING`

Payload binaire (128 octets exactement) :

| Offset | Taille | Champ |
|---:|---:|---|
| 0 | 32 | `userPub` : clé publique Ed25519 de l'utilisateur |
| 32 | 32 | `transportPub` : clé publique Ed25519 du transport |
| 64 | 64 | `userSig` : signature Ed25519 de `userPub` |

`userSig` signe le message `uchat-user-binding-v1 || userPub ||
transportPub` (préfixe ASCII 21 octets, soit 85 octets au total).

Le binding est **auto-authentifiant** : le trailer de signature de
l'enveloppe est vérifié avec le `transportPub` du payload (pas de clé
apprise requise), et `userSig` avec `userPub`. Une taille de payload ≠
128 octets, une signature d'enveloppe fausse ou un `userSig` invalide
font ignorer l'enveloppe. Un binding valide est admis depuis une
adresse inconnue avant tout `HELLO` ; il établit ou déplace la route
utilisateur (mono-session : le dernier binding valide délie l'ancien
endpoint) et le mesh répond `HELLO_ACK` au nouvel endpoint.

## Identifiants

`sender_id` et `recipient_id` décrivent le saut mesh. Pour un `MSG`
à clé connue, ce sont les fingerprints de clé des deux nœuds ; sinon,
les fingerprints des endpoints `ip:port`.

```text
sender_id    = SHA-256(endpoint local ou annoncé)[:16]
recipient_id = SHA-256(endpoint distant observé)[:16]
```

Ces champs sont **informatifs** : la preuve d’identité vient de la
signature et de l’épinglage de la clé sur l’endpoint, pas de leur
valeur. Le récepteur ne les compare à rien — un écart `ip:port` est
normal par design derrière un NAT (mapping dépendant de la destination,
port UPnP différent) et ne produit aucun avertissement. L’identité
utilisateur, elle, est portée par les fingerprints de clés dans les
payloads (`HELLO`, `CONTACT_OFFER`, `MSG`).

L’endpoint annoncé (celui qu’un pair utilise pour nous joindre) vient,
par priorité : de l’endpoint UPnP verrouillé s’il existe, sinon du
dernier « vu » public adopté depuis un `HELLO_ACK`/`PONG` signé,
sinon de l’adresse locale. Le « vu » est purement mémoire : aucune
config n’est modifiée. Voir [`STARTUP.md`](STARTUP.md).

## Checksum

Le checksum est calculé sur :

```text
header with checksum field zeroed || payload
```

Le calcul couvre donc aussi `magic`, `version`, `type`, `flags`,
`sender_id`, `recipient_id`, `timestamp`, `seq`, `nonce`,
`payload_len` et le payload : changer de type ou de flags est détecté.

Contrôle d’intégrité et de déduplication uniquement — non lié à une
clé, ce n’est **pas** une authentification. L’authentification est le
trailer de signature Ed25519 quand le bit `signed` est positionné.

## Réception et validation

Ordre appliqué :

1. rejeter si la taille est inférieure à 102 ou supérieure à 1252 ;
2. vérifier `magic` ;
3. vérifier `version` ;
4. vérifier `reserved == 0` ;
5. vérifier que `type` est une valeur connue ;
6. lire `payload_len` et vérifier la longueur exacte (+64 si `signed`) ;
7. vérifier que `payload_len &lt;= 1150` et que le datagramme signé tient en 1252 ;
8. recalculer et vérifier le checksum ;
9. vérifier la signature : clé annoncée pour `HELLO`/`HELLO_ACK`, clé
    apprise du pair pour les autres types — une enveloppe non signée, ou
    signée par une clé non apprise, est rejetée (un `REJECT` signé est
    renvoyé à un émetteur signé mais inconnu, hors `HELLO`) ;
10. vérifier la politique applicative (`HELLO` peut ajouter un pair
    inconnu, les autres types exigent un pair connu).

Un checksum valide mais une mauvaise signature entraîne le drop du
paquet ; `sender_id`/`recipient_id` ne sont jamais contrôlés.

## Tailles

Sur le fil, toute enveloppe est signée : trailer Ed25519 de 64 octets
inclus dans les tailles ci-dessous.

| Élément | Taille |
|---|---:|
| Header | 102 |
| Payload maximal | 1150 (1086 en enveloppe signée, trailer inclus dans les 1252) |
| Enveloppe maximale | 1252 |
| `PING` | 166 |
| `PONG` | 176 |
| `GOODBYE` | 174 |
| `CONTACT_OFFER_ACK` | 214 |
| `CONTACT_OFFER` minimal (nom 1 octet) | 216 |
| `MSG_ACK` | 198 |
| `HELLO` minimal (nom vide + clé) | 202 |
| `MSG` minimal | 167 |
| `MSG` maximal | 1252 |
| `PEERS`/`PEERS_ACK` max (50 IPv6) | 1119 |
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

Le header + payload (107 octets, avant le trailer de signature de
64 octets qui porte sur ces octets) est :

```text
55434854010300006809520dda99f7e7a03ee2987eed2fbbef4f562c97008377bb8f1b1d9554e97e18ee3279c848000000000000000000000000000000000000000000000005d0c03f29a60db5e93f5741e6c25d3410b083adef9f29d7f2663054255d517aa468656c6c6f
```

## Évolutions prévues

Une version `2` pourra réutiliser le même header :

- `sender_id`/`recipient_id` = fingerprints de clés publiques (v2) ;
- `flags` avec un bit `encrypted` et un bit `signed` ;
- `nonce` rempli ;
- `MSG.payload` = ciphertext AEAD ;
- clés publiques complètes échangées dans `HELLO`.

État au 2026-12-10 : le bit `signed`, les clés publiques dans `HELLO`, les
fingerprints de clés et la signature de tous les types existent déjà en
format v1 (voir ci-dessus), sans forme héritée acceptée. Restent à la v2 : chiffrer les `MSG` et remplir la
nonce. Le checksum pourra alors devenir un tag d’authentification ou
rester de la déduplication, selon le protocole crypto retenu.
