# uchat

Nœud de chat pair-à-pair en Go : transport UDP à enveloppes binaires,
messages stockés dans SQLite, interface web embarquée dans le binaire
(`go:embed`). Les pairs se configurent au lancement (`-bootstrap`) ou à
chaud (API, formulaire web). Ni relais, ni découverte automatique au-delà
de l’échange de listes `PEERS`.

## Démarrage rapide

Prérequis : Go 1.27.4 (voir `go.mod`).

```bash
make build
./bin/uchat -port 34568 -name alice
```

Le nœud écoute en UDP sur `34568` et sert le web sur
`http://127.0.0.1:8080` (nom aléatoire de 16 caractères si `-name` est
absent). Ouvrez cette URL : ajoutez un pair dans la barre latérale
(adresse `ip:port`, bouton « Ajouter », ou `POST /api/v1/peer`
ci-dessous), sélectionnez-le, écrivez dans le composer.

Trois nœuds sur la même machine — chacun a son port web :

```bash
./bin/uchat -port 34568 -web-port 8080 -bootstrap "127.0.0.1:34569,127.0.0.1:34570" -name alice &
./bin/uchat -port 34569 -web-port 8081 -bootstrap "127.0.0.1:34568,127.0.0.1:34570" -name bob &
./bin/uchat -port 34570 -web-port 8082 -bootstrap "127.0.0.1:34568,127.0.0.1:34569" -name carol &
```

## Interface

| Chat (sidebar des pairs, composer, pastilles d’état) | Pairs (diagnostic : adresse, nom, type, pairs, latence) |
|---|---|
| ![Chat uchat](doc/screenshots/chat-live.png) | ![Pairs uchat](doc/screenshots/peers-live.png) |

Captures du 2026-12-12 (Chromium headless, interface en français) —
voir [`doc/screenshots/README.md`](doc/screenshots/README.md) pour les
autres vues. Pastille verte : livré ; orange : retry en cours ;
rouge : retry abandonné.

Pages embarquées : `/` chat, `/peers.html` pairs, `/contacts.html`
contacts, `/logs.html` logs, `/docs.html` documentation de l’API
(en français uniquement). Assets : `/uchat.css`, `/uchat.js`,
`/chat.js`, `/logs.js`, `/peers.js`, `/contacts.js`, `/i18n.js`.
L’interface est en anglais par
défaut, traduite en français selon la langue du navigateur
(`src/web/static/i18n.js`).

## Modes de fonctionnement

| Mode | UDP | API HTTP | Interface web | Quand l’utiliser |
|---|---|---|---|---|
| `node` (défaut) | oui | oui | oui | Usage normal |
| `-api-only` | oui | oui | non (404 hors `/api/`) | Piloter le nœud par l’API seule |
| `-headless` | oui | non | non | Relais bootstrap/observateur, service minimal |

## Connecter des pairs

Un pair inconnu n’est ajouté que par un `HELLO` (voir
[`doc/PROTOCOL.md`](doc/PROTOCOL.md)). Deux façons d’en amorcer :

- au lancement : `-bootstrap "ip:port,ip:port"` ;
- à chaud : formulaire web ou `POST /api/v1/peer` (ci-dessous).

### Être joignable

Pour qu’un pair puisse *initier* la connexion, le port UDP doit être
redirigé sur la box (plusieurs clients sur la même machine : un port
UDP distinct par client ; double NAT : redirection sur les deux
équipements). Endpoint public annoncé, par priorité décroissante :
UPnP (endpoint verrouillé, sauf `-upnp=false`), puis l’endpoint
**auto-appris** : le « vu » (`ip:port` source) porté par les
`HELLO_ACK`/`PONG` signés du premier pair joint, adopté en mémoire
(JSON de config jamais modifié) dès qu’il est public — privé, loopback
et invalide sont ignorés, le dernier « vu » public gagne. Sans « vu »
public, l’endpoint local est annoncé. Aucun flag ne déclare plus
l’endpoint à la main.

```bash
# Nœud derrière une box : UPnP tente le mapping, sinon le « vu » du
# bootstrap est adopté au premier HELLO_ACK :
./bin/uchat -port 34568 -bootstrap 203.0.113.10:34568
```

UPnP mappe le port local — même port externe, ou
`-upnp-external-port` — uniquement sur l’IGD du LAN : pas de chaîne à
travers deux routeurs, rien si l’IP externe est privée/CGNAT/`0.0.0.0`.
Le « vu » observé n’ouvre aucun port : il rend l’adresse apprise
joignable seulement si le NAT laisse effectivement passer le trafic
vers le port local. Détail et séquence :
[`doc/STARTUP.md`](doc/STARTUP.md) ; déploiement complet à trois nœuds :
[`doc/EXAMPLE.md`](doc/EXAMPLE.md). Désactiver UPnP : `-upnp=false`.

## API

```bash
# Envoyer un message
curl -X POST http://127.0.0.1:8080/api/v1/message \
  -H 'Content-Type: application/json' \
  -d '{"address":"127.0.0.1:34569","message":"hello peer"}'

# Ajouter un pair à chaud
curl -X POST http://127.0.0.1:8080/api/v1/peer \
  -H 'Content-Type: application/json' \
  -d '{"address":"127.0.0.1:34570"}'
```

| Route | Rôle |
|---|---|
| `GET /api/v1/messages?limit=&offset=&order=` | messages lisibles paginés (50 par défaut, 200 max ; `order=desc` = récents d’abord) ; la quarantaine des contacts non `accepted` est exclue |
| `GET /api/v1/peers` | pairs connectés uniquement (voir ci-dessous) |
| `GET /api/v1/contacts` | contacts stockés (`id`, `name`, `nickname`, `pubkey`, `lastseen`, `state`) |
| `GET /api/v1/logs` | 80 derniers événements de log |
| `GET /api/v1/events` | flux SSE (ci-dessous) |
| `POST /api/v1/message` | `{"address":"...","message":"..."}` |
| `POST`/`PUT /api/v1/peer` | `{"address":"..."}` |
| `POST /api/v1/contact` | `{"pubkey":"..."}` (clé publique base64, 32 octets) ; contact créé en état `candidate`, offre envoyée dès l’ajout si le pair est connecté, sinon au prochain handshake |
| `POST /api/v1/contact/{id}/accept` | accepte une demande `incoming` et répond par l’ACK signé |
| `POST /api/v1/contact/{id}/refuse` | refuse une demande `incoming` (suppression silencieuse) |
| `GET /api/v1/contact/{id}/limbo-messages` | messages en quarantaine du contact, par `seq` (section Demandes de `/contacts.html`) |

Admission des messages : seuls les messages des contacts `accepted`
sont lisibles. Ceux d'un contact non `accepted` — ou d'un inconnu, dont
le premier message crée une ligne `incoming` — sont stockés en
quarantaine, trois par clé au maximum, et ne deviennent lisibles qu'à
l'acceptation ; le refus purge contact et messages. Un nœud sans store
répond `REJECT unknown_sender` (code 2) — l'émetteur passe alors ses
envois en échec définitif, sans retry. À l'émission, une ligne contact
locale est exigée pour la clé du destinataire. Détail :
[`doc/PROTOCOL.md`](doc/PROTOCOL.md).

```json
[{"address":"127.0.0.1:34569","name":"bob","mode":"node","peer_count":1,"latency":"0 ms"}]
```

Un pair retiré disparaît de la réponse et de l’interface ; l’adresse
reste dans le formulaire, le nom s’affiche dès qu’il est connu.

### Flux SSE (`GET /api/v1/events`)

`peers` (liste complète) à l’ouverture et après chaque retrait, puis
`message`, `message_ack`, `message_failed`, `peer`, `contact`, `log` et un
`heartbeat` toutes les 15 secondes. À la reconnexion, un
`Last-Event-ID` encore dans l’historique conservé (256 événements)
rejoue les événements manqués ; au-delà, snapshot `peers` complet.

Rafales `peer`/`log` coalescées côté serveur ; navigateur : pairs
regroupés à 250 ms, logs à la cadence de rendu ; `message*` immédiats.
Maximum **8 flux** simultanés, sinon `503`. Le flux ne remplace pas
REST (source de vérité) : si `EventSource` échoue, la page propose un
rafraîchissement manuel, avec polling de secours de 60 secondes.

### Sécurité web

CSP stricte (`script-src 'self'`, sans `unsafe-inline`),
`X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`,
`Referrer-Policy: no-referrer`. Mutations (`POST`/`PUT`) : exigent
`Content-Type: application/json`, corps limité à 1 MiB. Logs : 80
derniers événements en mémoire, toujours aussi sur stderr.

## Options

| Option | Défaut | Rôle |
|---|---|---|
| `-config` | `config.json` à côté du binaire | fichier JSON de configuration (créé au premier démarrage) |
| `-port` | `34568` | port UDP d’écoute |
| `-bootstrap` | vide | pairs bootstrap (`ip:port`, virgules ou espaces) |
| `-ping-interval` | `25s` | intervalle des pings (minimum 15s) |
| `-web-port` | `8080` | port du serveur HTTP |
| `-web-addr` | `127.0.0.1` | adresse d’écoute HTTP (`0.0.0.0` = toutes interfaces) |
| `-db` | à côté du binaire | chemin de la base SQLite |
| `-identity-file` | vide (base) | fichier externe du seed utilisateur chiffré ; précédence stricte : une ligne en base gagne, le fichier n'est lu que si la base est vide (aucune double écriture) |
| `-upnp` | `true` | tentative de redirection UDP via UPnP (endpoint verrouillé si succès) |
| `-upnp-external-port` | `0` | port UDP externe UPnP (`0` = port local) |
| `-log-level` | `info` | `debug`, `info`, `warn`, `error`, `grave` (alias `fatal`) |
| `-api-only` | `false` | ne sert que `/api/*`, sans interface web |
| `-headless` | `false` | nœud UDP seul (incompatible avec `-api-only`) |
| `-name` | aléatoire (16 car.) | nom du nœud, 16 octets UTF-8 max |
| `-version` | — | affiche module, version, commit et date, puis sort (code 0) |

Au premier démarrage sans fichier, `config.json` est créé avec
les paramètres effectifs : ensuite `./uchat` seul suffit.
Priorité : flag explicite, puis variable `UCHAT_...`, puis
fichier, puis défauts codés. Si une variable de paramètre est
déclarée, aucun fichier absent n’est seedé. Absent explicite =
WARN + seed ; inconnu = erreur loggée + ignoré ; invalide =
refusé.
Détail : [`doc/STARTUP.md`](doc/STARTUP.md).
Exploitation en service (données, sauvegarde, proxy) :
[`doc/DEPLOY.md`](doc/DEPLOY.md).

## Commandes Makefile

- `make build` — binaire natif dans `bin/uchat` (`CGO_ENABLED=0`) ;
- `make all` — cross-compile les 6 plateformes (`linux/darwin/windows`
  × `amd64/arm64`) ; `make <plateforme>` pour une seule (p. ex.
  `make windows-amd64`) ;
- `make run` — compile puis lance ;
- `make vet` / `make staticcheck` (binaire externe requis) /
  `make test` (`go test -race`) ;
- `make test-js` — tests JS comportementaux (`bun`, sinon `node` ;
  skippés explicitement si ni l’un ni l’autre) ;
- `make check` — `vet`, `staticcheck`, `test`, `test-js` ;
- `make fmt` — `goimports` sur `src/` ;
- `make clean` — supprime **tout** `bin/` (`rm -rf`), bases SQLite
  stockées dans `bin/` incluses.

## Données et limites

Chaque instance a sa base SQLite (`uchat_PORT.db` à côté du binaire
par défaut, WAL, `synchronous=NORMAL`, `busy_timeout` 30 s) et sa paire
de clés Ed25519 (`uchat_PORT.db.key` seed base64 0600, `uchat_PORT.db.pub`
base64) dans le même dossier : sauvegarder le `.key` avec la base, sa
perte signifie une nouvelle identité. Les messages des contacts
`accepted` ne sont jamais purgés — surveiller le disque ; le limbo
est capé à 3 par clé et purgé au refus. À connaître avant de déployer :

- **NAT** : l'identité d'un pair est le fingerprint de sa clé publique,
  donc un NAT qui réécrit l'adresse ne casse pas l'authentification ;
  mais joindre un nœud derrière NAT demande toujours une redirection
  manuelle ou UPnP réussie, un NAT 1:1/full-cone ou un IPv6 public ;
  CGNAT, double NAT et NAT symmetric restent bloquants sans
  redirection sur chaque équipement. Aucun relais n'est implémenté.
- **Découverte unique** : UPnP agit au démarrage (bail permanent,
  supprimé à l’arrêt) ; l’endpoint auto-appris est réactualisé à
  chaque `HELLO_ACK`/`PONG` portant un « vu » public, sans toucher à
  la config.
- **Bootstrap unique** : un pair absent, plein ou brièvement
  indisponible au démarrage est oublié ; pas de re-bootstrap.
- **Pas de chiffrement** : les messages sont authentifiés (signature
  Ed25519 vérifiée du pair) mais circulent en clair ; le SHA-256 ne sert
  qu'à l'intégrité et au dédoublonnage. Ne pas transmettre de données
  sensibles.
- **Stockage non borné** : messages `accepted` et logs jamais purgés ;
  le limbo est capé à 3 par clé et purgé au refus (voir ci-dessus).
- **Pas de supervision HTTP en `-headless`** : aucun endpoint de
  santé ; utiliser systemd (ou équivalent), stderr et le contrôle du
  processus.
- **Exposition UDP non protégée** : ni rate limiting, ni liste
  d’accès, ni protection anti-DoS — restreindre au pare-feu. UPnP
  ouvre automatiquement un port quand il réussit (`-upnp=false` pour
  l’éviter).

## Comment ça marche

Un seul format filaire : header fixe de **102 octets** big-endian +
payload (max **1086 octets** en enveloppe signée, enveloppe max **1252**,
MTU IPv6 1300), checksum SHA-256, magic `UCHT` obligatoire, enveloppes
signées Ed25519. Handshake `HELLO` (clé publique obligatoire),
vivacité `PING`/`PONG`, messages acquittés avec retry borné
(2 s/4 s/8 s, 3 retransmissions), découverte de pairs par listes
`PEERS` (50 adresses max, plafond de 200 pairs) ; à l’arrêt, un
`GOODBYE` horodaté est envoyé à tous les pairs connectés, qui retirent
le nœud immédiatement au lieu d’attendre le timeout de vivacité.
Format octet par octet : [`doc/FORMAT.md`](doc/FORMAT.md) ; choix UDP
et fiabilité :
[`doc/PROTOCOL.md`](doc/PROTOCOL.md).

```text
src/main.go        point d'entrée (config, journal, lancement)
src/startup.go     assemblage des services et démarrage
src/shutdown.go    arrêt propre sur signal
src/endpoints.go   endpoints UDP initiaux et UPnP
src/services.go    services messagerie, web et bootstrap
src/config/        analyse des options (flags, env, JSON)
src/envelope/      format binaire et codecs d’enveloppes
src/identity/      paire de clés Ed25519 du nœud
src/mesh/          maillage UDP : handshake, vivacité, pairs, endpoint
src/messaging/     messages entre utilisateurs : envoi, retry, contacts
src/store/         persistance SQLite
src/log/           journalisation texte et JSON
src/upnp/          découverte SSDP et appels SOAP
src/web/           serveur HTTP, SSE et assets embarqués
```

## Documentation

Parcours selon votre objectif — chaque sujet est détaillé une seule
fois, dans le document indiqué :

| Objectif | Lire |
|---|---|
| Lancer un nœud serveur (ancrage joignable, VPS) | [`doc/SERVER.md`](doc/SERVER.md) |
| Lancer un nœud client (poste utilisateur, web) | [`doc/CLIENT.md`](doc/CLIENT.md) |
| Déployer (VPS + nœuds domestiques, vérification, dépannage) | [`doc/EXAMPLE.md`](doc/EXAMPLE.md) |
| Comprendre le choix de l’endpoint public | [`doc/STARTUP.md`](doc/STARTUP.md) |
| Comprendre le transport (pourquoi UDP, fiabilité, limites) | [`doc/PROTOCOL.md`](doc/PROTOCOL.md) |
| Implémenter ou déboguer le format binaire | [`doc/FORMAT.md`](doc/FORMAT.md) |
| Contribuer au cycle de vie JS/SSE du navigateur | [`doc/JS-SSE-CHECKLIST.md`](doc/JS-SSE-CHECKLIST.md) |
| Voir les captures de l’interface | [`doc/screenshots/README.md`](doc/screenshots/README.md) |

Ordre de découverte conseillé : `CLIENT` ou `SERVER` (selon votre
profil) → `EXAMPLE` (pratique) → `STARTUP` → `PROTOCOL` → `FORMAT`
(référence). La page `/docs.html` embarquée
résume aussi l’API côté utilisateur.
