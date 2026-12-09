# uchat

## Présentation

Nœud de chat pair-à-pair écrit en Go. Le transport est un protocole UDP à
enveloppes binaires typées ; les messages sont stockés localement dans SQLite ;
l'interface web est embarquée dans le binaire (`go:embed`). Les pairs sont
configurés statiquement (`-bootstrap`) ou ajoutés à chaud par l'API ou le
formulaire web. Il n'y a ni relais de messages ni découverte automatique de
pairs au-delà de l'échange de listes `PEERS`.

Un nœud peut fonctionner de trois façons :

- `node` (défaut) : UDP + API + interface web ;
- `-api-only` : UDP + API seulement, sans interface ;
- `-headless` : UDP seul, sans serveur HTTP.

## Protocole UDP

Le transport n'utilise qu'un seul format : un header fixe de **102 octets**
(big-endian), suivi du payload. Le checksum est un SHA-256 ; le payload maximal
est de **1150 octets** et l'enveloppe maximale de **1252 octets**, compatible
avec un MTU de 1300 en IPv6 (`1252 + 8 UDP + 40 IPv6 = 1300`). Tout datagramme
qui ne commence pas par la signature `UCHT` est ignoré.

Le format complet (offsets, validation, exemple de référence) est décrit dans
[`doc/FORMAT.md`](doc/FORMAT.md). Le choix d'UDP, ses compromis et les limites
actuelles de fiabilité sont expliqués dans [`doc/PROTOCOL.md`](doc/PROTOCOL.md).

### Enveloppes

| Valeur | Type | Rôle |
|---:|---|---|
| 0 | `HELLO` | handshake initial |
| 1 | `PING` | contrôle de vivacité |
| 2 | `PONG` | réponse de vivacité (RTT + nombre de pairs) |
| 3 | `MSG` | message de chat (texte UTF-8 brut) |
| 4 | `MSG_ACK` | accusé de réception |
| 5 | `PEERS` | échange de liste de pairs |
| 6 | `HELLO_ACK` | réponse au handshake |
| 7 | `REJECT` | pair inconnu ou nœud plein |
| 8 | `PEERS_ACK` | réponse à `PEERS` |
| 9 | `ENDPOINT_QUERY` | découverte d'endpoint (`-stun`) |
| 10 | `ENDPOINT_REPLY` | endpoint source observé |

### Handshake et pairs

À la connexion, un nœud envoie `HELLO` avec le payload
`[mode u8][name_len u8][peer_count u16][name]`. Le pair répond `HELLO_ACK` avec
le même format. Le mode vaut `headless` pour un nœud lancé avec `-headless`,
`node` sinon. Chaque nœud apprend le nom, le mode et le nombre de pairs de
l'autre. Les fingerprints `sender_id`/`recipient_id` sont portés par le header.

Seul un `HELLO` peut ajouter un pair inconnu. Toute autre enveloppe d'un
émetteur inconnu reçoit un `REJECT` (`unknown_peer`). Quand un nœud reçoit un
`REJECT` d'un pair connu, il renvoie un `HELLO` pour rétablir le handshake, au
plus une fois par seconde et par pair. Un nœud plein (**200 pairs**) répond
`REJECT` (`full`) et le demandeur retire l'entrée pending sans réessayer.

Après chaque `PONG`, si le répondeur annonce strictement moins de pairs que
nous, on lui envoie un `PEERS` contenant jusqu'à **50** adresses de pairs
connectés, triées par nombre de pairs décroissant. Le récepteur ignore les
adresses qu'il connaît, envoie un `HELLO` aux nouvelles, puis répond
`PEERS_ACK` avec sa propre liste triée croissant. Un `PEERS_ACK` ne déclenche
aucune réponse. Les pairs pending ne sont jamais annoncés, et un pair qui
annonce le plafond de 200 pairs ne reçoit ni `PEERS` ni `PEERS_ACK`.

### Vivacité

La vivacité est vérifiée toutes les secondes. Un pair qui n'a envoyé aucune
enveloppe valide depuis un intervalle de ping reçoit un `PING` ; au-delà de
**3 intervalles** sans activité, il est retiré et oublié. Seuls les pairs ayant
terminé le handshake sont listés : une adresse ajoutée par `-bootstrap` ou le
formulaire reste invisible et reçoit un `HELLO` de rappel toutes les 2 secondes,
jusqu'à 3 tentatives (retrait en moins de 10 secondes). Toute enveloppe valide
d'un pair connu rafraîchit son échéance. Un pair retiré qui reparle est d'abord
refusé (`REJECT`), ce qui le pousse à refaire un `HELLO`. Le premier `PING`
d'une période de silence est décalé d'un jitter aléatoire (5 secondes maximum).

### Découverte de l'endpoint

Priorité au démarrage :

```text
-advertise  >  UPnP  >  -stun  >  local endpoint
```

- `-advertise` déclare directement l'endpoint public et désactive UPnP/STUN.
- UPnP est tenté par défaut (`-upnp=true`) et mappe le port UDP local.
- `-stun` interroge un nœud uchat public, qui répond avec l'adresse source
  qu'il observe.
- Sans aucun endpoint découvert, l'endpoint local est conservé.

`-stun` n'est pas le protocole STUN standard : c'est `ENDPOINT_QUERY` /
`ENDPOINT_REPLY`, et tous les nœuds y répondent sans flag particulier. La
découverte n'a lieu qu'au démarrage ; elle n'est pas rafraîchie si le NAT change
en cours d'exécution. Voir [`doc/STARTUP.md`](doc/STARTUP.md) et
[`doc/EXAMPLE.md`](doc/EXAMPLE.md).

UPnP ne crée une redirection que sur l'IGD du LAN. Il ne se propage pas à un
second routeur : derrière deux NAT, il faut une redirection manuelle sur les
deux équipements. Un IGD qui annonce une IP externe privée, CGNAT ou `0.0.0.0`
n'est pas utilisable et uchat refuse le mapping.

## Stockage

Chaque message est enregistré dans une base SQLite (`uchat_<port>.db` par défaut
à côté du binaire, un fichier par instance). Le mode WAL est activé avec
`synchronous=NORMAL` et un `busy_timeout` de 30 secondes.

Un message stocké porte : `sender`, `recipient`, `message`, `checksum`,
`raw_envelope`, `received_at` (insertion locale), `sent_at` (enveloppe),
`delivered` et `failed`. Les checksums non vides sont uniques : une enveloppe
déjà stockée est ignorée, mais son `MSG_ACK` est quand même renvoyé. Une base
existante migre `timestamp` vers `received_at` et ajoute les colonnes
manquantes.

À la réception d'un `MSG`, le nœud stocke le message, répond un `MSG_ACK`
contenant le checksum et passe le message à `delivered=true`. L'expéditeur fait
de même à la réception de l'accusé et efface `failed`.

Un message envoyé non acquitté est retenté en mémoire avec le checksum comme
clé : premières tentatives après 2 s, 4 s puis 8 s, avec trois retransmissions
maximum. Un `MSG_ACK` arrête le retry. Après la dernière tentative et un court
délai de grâce, le message passe à `failed=true` et l'interface affiche une
pastille rouge ; `failed` est remis à `false` si un accusé arrive plus tard. Un
message échoué n'est plus rejoué automatiquement lors d'un handshake.

## Interface web

### Routes

Pages et assets embarqués :

- `GET /` — page de chat ;
- `GET /uchat.css`, `GET /uchat.js`, `GET /i18n.js` — assets partagés ;
- `GET /logs.html` — visionneuse de logs ;
- `GET /docs.html` — documentation statique de l'API ;
- `GET /peers.html` — page des pairs.

API :

- `GET /api/v1/messages?limit=&offset=&order=` — messages paginés (50 par défaut, 200 maximum) ; `order=desc` renvoie les plus récents d'abord ;
- `GET /api/v1/peers` — pairs connectés ;
- `GET /api/v1/logs` — 80 derniers événements de log ;
- `GET /api/v1/events` — flux SSE ;
- `POST /api/v1/message` — `{"address":"...","message":"..."}` ;
- `POST/PUT /api/v1/peer` — `{"address":"..."}`.

`GET /api/v1/peers` ne renvoie que les pairs connectés :

```json
[{"address":"127.0.0.1:34569","name":"bob","mode":"node","peer_count":1,"latency":"0 ms"}]
```

Un pair retiré disparaît de la réponse et de l'interface. L'interface conserve
l'adresse comme valeur du formulaire et affiche le nom dès qu'il est connu.

En `-api-only`, toute route hors `/api/` renvoie `404`, y compris `/docs.html`,
`/peers.html` et `/uchat.css`. En `-headless`, aucun serveur HTTP n'est ouvert.

### SSE

`GET /api/v1/events` ouvre un flux `text/event-stream` : `peers` à l'ouverture
et après chaque retrait (liste complète), puis les événements `message`,
`message_ack`, `message_failed`, `peer`, `log` et un `heartbeat` toutes les
15 secondes.

À la reconnexion, si le `Last-Event-ID` du navigateur est encore dans
l'historique conservé (256 derniers événements), les événements manqués
sont rejoués au lieu d'un nouveau `peers` complet ; au-delà, le
snapshot complet s'applique comme à la première connexion.

Les rafales `peer` et `log` sont coalescées côté serveur ; côté navigateur, les
pairs sont regroupés à 250 ms et les logs suivent la cadence de rendu choisie.
Les `message`, `message_ack` et `message_failed` restent immédiats. Un nœud
accepte au plus **4 flux SSE**
simultanés ; au-delà, la réponse est `503`. Le flux ne remplace pas les routes
REST, qui restent la source de vérité : si `EventSource` échoue, la page
propose un rafraîchissement manuel avec un polling de secours de 60 secondes.

### Sécurité

Toutes les réponses portent une CSP stricte (`script-src 'self'`, sans
`unsafe-inline`), `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY` et
`Referrer-Policy: no-referrer`. Les mutations (`POST`/`PUT`) exigent
`Content-Type: application/json` et un corps limité à 1 MiB.

Les logs sont conservés en mémoire (80 derniers événements) et continuent d'être
écrits sur stderr. L'interface est en anglais par défaut et traduite en français
selon la langue du navigateur ; les traductions sont dans
`src/web/static/i18n.js`.
La page `/docs.html` est l'exception : elle est rédigée en français uniquement.

## Organisation du code

```text
src/main.go        entrypoint, startup and graceful shutdown
src/config.go      command-line flag parsing
src/envelope/      binary format and envelope codecs
src/server/        UDP server (handshake, liveness, peers, messages, discovery)
src/store/         SQLite persistence
src/log/           text and JSON logging
src/upnp/          SSDP discovery and SOAP calls
src/web/           HTTP server, SSE and embedded assets
```

## Utilisation

### Compiler

```bash
make build
```

### Lancer un nœud

Sur le port 34568, sans pair, web sur `127.0.0.1:8080` (nom aléatoire de
16 caractères) :

```bash
./bin/uchat -port 34568 -name alice
```

Trois nœuds connectés entre eux. Chaque instance locale a besoin de son propre
port web (8080 par défaut) :

```bash
./bin/uchat -port 34568 -web-port 8080 -bootstrap "127.0.0.1:34569,127.0.0.1:34570" -name alice &
./bin/uchat -port 34569 -web-port 8081 -bootstrap "127.0.0.1:34568,127.0.0.1:34570" -name bob &
./bin/uchat -port 34570 -web-port 8082 -bootstrap "127.0.0.1:34568,127.0.0.1:34569" -name carol &
```

### Endpoint public

Déclarer l'endpoint d'un nœud derrière un NAT 1:1, un conteneur ou un port
forwarding :

```bash
./bin/uchat -port 34568 -advertise 203.0.113.10:34568
```

Découvrir l'endpoint via un nœud uchat public :

```bash
./bin/uchat -port 34568 -stun 203.0.113.10:34568 -bootstrap 203.0.113.10:34568
```

UPnP est tenté automatiquement au démarrage ; le port local est mappé sur le
même port externe, ou sur `-upnp-external-port`. Désactivation :
`-upnp=false`.

### Être joignable par les autres clients

Pour qu'un pair puisse initier une connexion vers ce nœud, le port UDP
d'écoute doit être redirigé sur la box. C'est le fonctionnement habituel de la
plupart des clients P2P.

- rediriger le port UDP `-port` vers l'IP locale de la machine ;
- avec plusieurs clients sur la même machine, rediriger un port UDP distinct
  par client ;
- en cas de double NAT (box + routeur), faire la redirection sur les deux
  équipements ;
- déclarer l'endpoint public avec `-advertise` si la redirection est manuelle.

UPnP est implémenté et peut créer ce mapping automatiquement sur un réseau
simple : un seul IGD, une IP externe publique et UPnP activé. Il ne chaîne pas
à travers deux routeurs et ne peut rien faire si l'IGD annonce une IP privée,
CGNAT ou `0.0.0.0`. `-stun` ne fait que découvrir l'endpoint public ; il
n'ouvre aucun port.

### API

Envoyer un message :

```bash
curl -X POST http://127.0.0.1:8080/api/v1/message \
  -H 'Content-Type: application/json' \
  -d '{"address":"127.0.0.1:34569","message":"hello peer"}'
```

Ajouter un pair à chaud :

```bash
curl -X POST http://127.0.0.1:8080/api/v1/peer \
  -H 'Content-Type: application/json' \
  -d '{"address":"127.0.0.1:34570"}'
```

### Options

| Option | Défaut | Rôle |
|---|---|---|
| `-port` | `34568` | port UDP d'écoute |
| `-bootstrap` | vide | pairs bootstrap (`ip:port`, virgules ou espaces) |
| `-ping-interval` | `25s` | intervalle des pings (minimum 15s) |
| `-web-port` | `8080` | port du serveur HTTP |
| `-web-addr` | `127.0.0.1` | adresse d'écoute HTTP (`0.0.0.0` pour toutes les interfaces) |
| `-db` | à côté du binaire | chemin de la base SQLite |
| `-advertise` | vide | endpoint UDP public annoncé (`ip:port`) |
| `-stun` | vide | observateur uchat pour découvrir l'endpoint (`ip:port`) |
| `-upnp` | `true` | tentative de redirection UDP via UPnP |
| `-upnp-external-port` | `0` | port UDP externe UPnP (`0` = port local) |
| `-log-level` | `info` | `debug`, `info`, `warn`, `error`, `grave` (alias `fatal`) |
| `-api-only` | `false` | ne sert que `/api/*`, sans interface web |
| `-headless` | `false` | nœud UDP seul (incompatible avec `-api-only`) |
| `-name` | aléatoire (16 car.) | nom du nœud, 16 octets UTF-8 max |

### Makefile

- `make build` — compile le binaire dans `bin/uchat` (build natif, `CGO_ENABLED=0`) ;
- `make all` — cross-compile les 6 plateformes (`linux/darwin/windows` × `amd64/arm64`) ;
- `make <plateforme>` — cross-compile une plateforme, p. ex. `make windows-amd64` ;
- `make run` — compile puis lance le serveur ;
- `make vet` — exécute `go vet` ;
- `make staticcheck` — exécute `staticcheck` (binaire externe requis) ;
- `make test` — exécute `go test -race` ;
- `make check` — exécute `vet`, `staticcheck` puis `test` ;
- `make fmt` — formate le code ;
- `make clean` — supprime les binaires de `bin/` (les bases SQLite y sont conservées).

## Limites de déploiement

- **Réseau direct ou endpoint annoncé.** Par défaut, `sender_id` est le
  fingerprint de l'endpoint local et le récepteur le compare à l'adresse source
  observée. Derrière un NAT 1:1 ou un conteneur DNAT, utiliser `-advertise`,
  UPnP ou `-stun`. Une redirection manuelle du port UDP, ou une redirection
  UPnP réussie, est nécessaire pour être joignable ; `-stun` ne fait que
  découvrir l'endpoint public et n'ouvre aucun port. CGNAT, double NAT, UPnP
  désactivé et NAT symmetric restent bloquants sans redirection sur chaque
  équipement ; seul un port forwarding, un NAT full-cone ou un relais garantit
  la connectivité (le relais n'est pas implémenté).
- **Découverte effectuée une seule fois au démarrage.** `-stun` ne rafraîchit
  pas l'endpoint si le mapping NAT change. UPnP mappe un port au démarrage, avec
  un bail permanent, et le supprime à l'arrêt.
- **Bootstrap tenté une seule fois au démarrage.** Un pair bootstrap absent,
  plein ou brièvement indisponible est oublié après les tentatives initiales ;
  aucun re-bootstrap périodique n'est effectué.
- **Pas de chiffrement ni d'authentification.** Le checksum SHA-256 détecte les
  altérations et déduplique, mais ne protège ni la confidentialité ni l'identité.
  Ne pas transmettre de données sensibles.
- **Croissance non bornée du stockage.** Les messages SQLite et les logs ne sont
  jamais purgés. Surveiller le disque et prévoir une rétention.
- **Pas de supervision HTTP en `-headless`.** Aucun endpoint de santé ;
  utiliser systemd (ou équivalent), les logs stderr et un contrôle du processus.
- **Exposition UDP non protégée.** Pas de rate limiting, de liste d'accès ni de
  protection anti-DoS ; restreindre l'accès au port UDP avec le pare-feu. UPnP
  ouvre automatiquement un port quand il réussit ; utiliser `-upnp=false` pour
  l'éviter.
