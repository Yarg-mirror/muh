## État actuel

Application minimale fonctionnelle : peers configurés statiquement, protocole UDP à enveloppes binaires typées (`HELLO`, `HELLO_ACK`, `PING`, `PONG`, `MSG`, `MSG_ACK`, `PEERS`, `PEERS_ACK`, `REJECT`) avec checksum SHA-256 vérifié à la réception, page web embarquée (`go:embed`), serveur HTTP avec les routes `GET /`, `GET /uchat.css`, `GET /uchat.js`, `GET /i18n.js`, `GET /logs.html`, `GET /docs.html`, `GET /peers.html`, `GET /api/v1/messages`, `GET /api/v1/peers`, `GET /api/v1/logs`, `GET /api/v1/events`, `POST /api/v1/message` et `POST/PUT /api/v1/peer`, arrêt gracieux sur signal, et stockage persistant des messages dans une base SQLite (`uchat_<port>.db` par défaut, à côté du binaire, un fichier par instance). Les peers sont configurés statiquement (`-bootstrap` ou `/api/v1/peer`), mais un nœud qui se présente avec un `HELLO` valide est ajouté automatiquement. Aucun routage de messages entre nodes non connectés directement.

À la connexion d'un peer, le nœud envoie un `HELLO` dont le payload binaire est `[mode u8][longueur u8][nombre de pairs u16][nom]` ; le destinataire répond `HELLO_ACK` avec le même format. Le mode vaut `headless` pour un nœud lancé avec `-headless`, `node` sinon. Chaque nœud apprend ainsi le nom, le mode et le nombre de pairs de l'autre. Le header binaire porte les fingerprints `sender_id`/`recipient_id` ; le checksum couvre le header et le payload.

Seul un `HELLO` peut ajouter un pair inconnu. Toute autre enveloppe d'un émetteur inconnu reçoit un `REJECT` portant le code `unknown_peer`. Quand un nœud reçoit un `REJECT` d'un pair connu, il renvoie automatiquement un `HELLO` pour rétablir le handshake, avec au plus une tentative par seconde et par pair.

Le transport UDP utilise uniquement le format binaire : header fixe de 102 octets suivi du payload brut, jusqu'à 1150 octets de payload. Tout datagramme sans signature `UCHT` est ignoré.

Le format binaire utilise `magic = "UCHT"`, version `1`, big-endian, un checksum SHA-256 sur tout le header (checksum remis à zéro) et le payload. Les identifiants `sender_id`/`recipient_id` sont des fingerprints de 16 octets du endpoint `ip:port` ; les noms restent dans `HELLO` et sont utilisés pour l'affichage. Le checksum couvre aussi le type, les flags, le nonce, la longueur et les IDs. Le détail complet, offsets, validation et exemple de référence sont dans [`doc/FORMAT.md`](doc/FORMAT.md).

Après chaque `PONG`, si le répondeur annonce strictement moins de pairs que lui, un nœud envoie un `PEERS` avec jusqu'à **50** adresses de pairs connectés, triées par nombre de pairs décroissant ; le récepteur exclut les pairs qu'il connaît déjà, envoie un `HELLO` aux nouveaux, puis répond `PEERS_ACK` avec sa propre liste triée croissant. Un nœud complet (200 pairs) répond `REJECT` raison `full` au `HELLO` et le demandeur supprime l'entrée pending sans relancer de `HELLO`. Un `PEERS_ACK` ne déclenche aucune réponse. Les pairs pending ne sont jamais annoncés, un pair qui annonce autant ou plus de pairs que nous ne reçoit pas de `PEERS`, et un pair qui annonce le plafond de 200 pairs ne reçoit ni `PEERS` ni `PEERS_ACK`. Un datagramme `PEERS` tient toujours dans un paquet : 50 entrées IPv6 font 953 octets de payload, 353 en IPv4.

`MaxMessageSize` vaut `1252` et limite l'enveloppe **sérialisée**, pas seulement le texte. C'est la limite compatible avec un MTU de 1300 en IPv4 et IPv6 : `1252 + 8 UDP + 40 IPv6 = 1300`. Les enveloppes plus grosses sont refusées à l'envoi et ignorées à la réception.

Le nom du node est limité à **16 octets UTF-8** (`MaxNameSize`) : 16 caractères ASCII, mais moins de caractères si certains sont encodés sur 2 à 4 octets. Le nom local est validé au démarrage, et les noms appris par `HELLO` sont ignorés s'ils dépassent cette limite.

Le header binaire ajoute **102 octets** fixes au payload : un message de 1 octet produit une enveloppe de 103 octets, et 1150 octets de texte remplissent exactement `MaxMessageSize`. Le format n'échappe plus le texte : la limite porte sur les octets UTF-8, soit environ 575 caractères sur 2 octets ou 287 sur 4 octets.

La liveness est vérifiée toutes les secondes. Un pair qui n'a envoyé aucune enveloppe valide depuis un intervalle de ping reçoit un `PING` ; au-delà de 3 intervalles sans activité, il est retiré de la liste et oublié. Seuls les pairs ayant terminé le handshake `HELLO`/`HELLO_ACK` sont listés : une adresse ajoutée par `-bootstrap` ou le formulaire reste invisible et reçoit un `HELLO` de rappel jusqu'à 3 tentatives ; sans réponse, elle est retirée en moins de 10 secondes. Toute enveloppe valide d'un pair connu rafraîchit son échéance ; un pair retiré qui reparle est d'abord refusé (`REJECT`), ce qui le pousse à refaire un `HELLO`. Le nombre de pairs annoncé est réactualisé à chaque `PING`/`PONG`. Le premier `PING` d'une période de silence est décalé d'un jitter aléatoire borné à 5 secondes, pour éviter que les deux pairs pingent au même tick.

`GET /api/v1/peers` renvoie uniquement les pairs connectés :
```json
[{"address":"127.0.0.1:34569","name":"bob","mode":"node","peer_count":1,"latency":"0 ms"}]
```
Un pair retiré disparaît de la réponse et de l'interface ; l'interface web conserve l'adresse comme valeur du formulaire et affiche le nom dès qu'il est connu.

Les logs conservent l'adresse `IP:PORT` pour les attributs `peer`/`remote`, et ajoutent le nom quand il est connu (par exemple sur `HELLO`). L'interface web, elle, affiche le nom. Le champ `sender` d'un message stocké est le nom de son auteur : le nom local pour un message envoyé, le nom du peer pour un message reçu. Les messages enregistrés avant l'ajout des noms conservent leur ancienne valeur.

`GET /api/v1/logs` renvoie les 80 derniers événements de log sous forme de tableau JSON, du plus ancien au plus récent. Les événements sont conservés en mémoire et la sortie texte sur stderr reste inchangée. La page `GET /logs.html` charge ces 80 événements puis les met à jour via le flux SSE ; le sélecteur (1, 5, 10, 25, 60 secondes ou pause) règle la cadence de rendu visuel, et `0` suspend l'affichage sans arrêter la réception ni la mémoire. L'interface est en anglais par défaut et traduite en français selon la langue du navigateur ; les traductions sont dans `src/web/static/i18n.js`, et ajouter une langue revient à y ajouter un objet. Toutes les réponses web portent une CSP stricte (`script-src 'self'`, sans `unsafe-inline`), `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY` et `Referrer-Policy: no-referrer` ; tous les scripts sont donc servis depuis des fichiers externes. L'API n'envoie pas d'en-tête CORS et les écritures (`POST`/`PUT`) exigent `Content-Type: application/json`.

`GET /api/v1/events` ouvre un flux `text/event-stream` : `peers` à l'ouverture et après chaque retrait (liste complète), puis `message`, `message_ack`, `peer`, `log` et `heartbeat` toutes les 15 secondes. Les rafales `peer` et `log` sont coalescées côté serveur ; côté navigateur, les pairs sont regroupés à 250 ms et les logs suivent la cadence de rendu choisie. Les `message` restent immédiats. Un nœud accepte au plus **4 flux SSE** simultanés (rechargement ou onglets temporaires) : au-delà, la réponse est `503`. Le flux ne remplace pas les routes REST, qui restent la source de vérité et le fallback ; si `EventSource` échoue, la page affiche l'état et propose un rafraîchissement manuel avec un polling de secours de 60 s. En `-api-only`, `/api/v1/events` reste disponible ; en `-headless`, aucun serveur HTTP n'est lancé.

Chaque message stocké porte son auteur (`sender`), son destinataire (`recipient`), son checksum SHA-256, l'enveloppe brute (`raw_envelope`), deux horodatages (`received_at` pour l'insertion locale et `sent_at` pour l'enveloppe) et un indicateur `delivered` initialisé à `false`. Le checksum binaire couvre le header (checksum remis à zéro) et le payload. Les checksums non vides sont uniques : une enveloppe déjà stockée est ignorée, mais son `MSG_ACK` est quand même renvoyé. Les bases existantes migrent `timestamp` vers `received_at` et ajoutent `sent_at`/`raw_envelope`. À la réception d'un message, le node répond un `MSG_ACK` dont le payload contient le checksum du message acquitté ; l'expéditeur passe alors `delivered` à `true`, et le récepteur fait de même pour sa copie locale après avoir envoyé le `MSG_ACK`. Après un `HELLO`/`HELLO_ACK`, les messages sortants non livrés sont renvoyés à partir de leur enveloppe brute. `GET /api/v1/messages` expose `received_at`, `sent_at`, `sender`, `recipient`, `checksum` et `delivered`. La page web affiche les dates d'envoi et de réception et le statut `delivered` / `pending MSG_ACK` de chaque message ; les nouveaux messages et les accusés arrivent par le flux SSE, sans timer. Le compteur de saisie compte l'enveloppe binaire (102 + payload) et désactive l'envoi au-delà de `MaxMessageSize`. Les bases créées avant l'ajout de ces colonnes sont migrées automatiquement à l'ouverture.

## Utilisation

Compiler :
```bash
make build
```

Lancer un node sur le port 34568 sans peer, web sur 8080 (nom aléatoire de 16 caractères par défaut) :
```bash
./bin/uchat -port 34568 -name alice
```

Lancer plusieurs nodes connectés entre eux (exemple 3 nodes, ports distincts) :
```bash
./bin/uchat -port 34568 -bootstrap "127.0.0.1:34569,127.0.0.1:34570" -ping-interval 25s -name alice &
./bin/uchat -port 34569 -bootstrap "127.0.0.1:34568,127.0.0.1:34570" -ping-interval 30s -name bob &
./bin/uchat -port 34570 -bootstrap "127.0.0.1:34568,127.0.0.1:34569" -ping-interval 35s -name carol &
```

Déclarer l'endpoint public d'un nœud derrière un NAT 1:1, un conteneur ou un
port forwarding :
```bash
./bin/uchat -port 34568 -advertise 203.0.113.10:34568
```

Découvrir automatiquement l'endpoint public via un nœud uchat accessible
(le VPS, par exemple) :
```bash
./bin/uchat -port 34568 -stun 203.0.113.10:34568 -bootstrap 203.0.113.10:34568
```
`-stun` n'est pas un serveur STUN standard : il envoie une requête de
découverte native au nœud indiqué, qui répond avec l'IP:port source qu'il
observe. Tous les nœuds répondent à cette requête ; aucun flag n'est nécessaire
sur l'observateur. La découverte a lieu au démarrage, avant le bootstrap.

UPnP est tenté automatiquement au démarrage. Le port local est mappé sur le
même port externe, ou sur `-upnp-external-port`. Désactivation :
`-upnp=false`. Priorité : `-advertise`, puis UPnP, puis `-stun`, puis endpoint
local.

Changer le port web et envoyer un message :
```bash
./bin/uchat -port 34568 -web-port 9090
curl http://127.0.0.1:9090/
curl -X POST http://127.0.0.1:9090/api/v1/message \
  -H 'Content-Type: application/json' \
  -d '{"address":"127.0.0.1:34569","message":"hello peer"}'
```

Ajouter un peer à chaud, via le formulaire « Add a peer » de la page principale ou via l'API (le message doit ensuite cibler un peer connu) :
```bash
curl -X POST http://127.0.0.1:9090/api/v1/peer \
  -H 'Content-Type: application/json' \
  -d '{"address":"127.0.0.1:34570"}'
```

Ne servir que l'API, sans interface web :
```bash
./bin/uchat -port 34568 -api-only
```
Les routes hors `/api/` renvoient alors `404`, y compris `/docs.html`, `/peers.html` et `/uchat.css`. La documentation et l'interface ne sont servies qu'en mode normal ; en `-headless`, aucun serveur HTTP n'est ouvert.

Fonctionner en nœud UDP seul, sans serveur HTTP ni API :
```bash
./bin/uchat -port 34568 -headless
```
`-headless` et `-api-only` sont mutuellement exclusifs.

`-headless` désactive uniquement le serveur HTTP. Le relais de messages entre peers n'est pas implémenté : un nœud headless reçoit, stocke et acquitte les messages comme les autres, mais ne les relaie pas.

Changer le chemin de la base SQLite (par défaut `uchat_<port>.db` à côté du binaire, par exemple `bin/uchat_34568.db` avec `make build`) :
```bash
./bin/uchat -port 34568 -db /path/to/custom.db
```

Intervalle de ping (défaut 120s, min 25s, valeurs < 25s → 25s) :
```bash
./bin/uchat -port 34568 -ping-interval 5s        # clampé à 25s
./bin/uchat -port 34568 -ping-interval -5s       # clampé à 25s
```

La liste des peers (`-bootstrap`) accepte les virgules et/ou les espaces comme séparateurs.

Niveau de log (`-log-level`, défaut `info`) : `debug`, `info`, `warn` ou `error`.

Options disponibles :

| Option | Défaut | Rôle |
|---|---|---|
| `-port` | `34568` | port UDP d'écoute |
| `-bootstrap` | vide | pairs bootstrap (`ip:port`) |
| `-ping-interval` | `120s` | intervalle des pings (minimum 25s) |
| `-web-port` | `8080` | port du serveur HTTP |
| `-db` | à côté du binaire | chemin de la base SQLite |
| `-advertise` | vide | endpoint UDP public annoncé (`ip:port`) |
| `-stun` | vide | observateur uchat pour découvrir l'endpoint public (`ip:port`) |
| `-upnp` | `true` | tentative de redirection UDP via UPnP |
| `-upnp-external-port` | `0` | port UDP externe UPnP (`0` = port local) |
| `-log-level` | `info` | niveau de log |
| `-api-only` | `false` | ne sert que `/api/*`, sans interface web |
| `-headless` | `false` | nœud UDP seul, sans serveur HTTP (incompatible avec `-api-only`) |
| `-name` | aléatoire (16 car.) | nom du node, 16 octets UTF-8 max, affiché dans l'en-tête web |

Cibles Makefile disponibles :
- `make build` — compile le binaire dans `bin/uchat`
- `make run` — compile puis lance le serveur (bloquant)
- `make vet` — exécute `go vet`
- `make staticcheck` — exécute `staticcheck`
- `make test` — exécute `go test`
- `make clean` — supprime `bin/` (binaire et bases par défaut)
- `make fmt` — formate le code

## Limites de déploiement

- **Réseau direct ou endpoint annoncé.** Par défaut, `sender_id` est le
  fingerprint de l'endpoint local et le récepteur le compare à l'adresse source
  observée. Derrière un NAT 1:1 ou un conteneur DNAT, utiliser `-advertise`
  avec l'adresse publique, UPnP automatique, ou `-stun` avec un nœud uchat
  public pour découvrir l'endpoint source observé. UPnP et STUN ne garantissent
  pas l'entrée : CGNAT, double NAT, UPnP désactivé ou NAT symmetric restent
  bloquants ; seul un port forwarding, un NAT full-cone ou un relais garantit
  la connectivité (le relais n'est pas implémenté).
- **Découverte effectuée une seule fois au démarrage.** `-stun` ne rafraîchit
  pas l'endpoint si la mapping NAT change en cours d'exécution. UPnP mappe un
  port au démarrage et le supprime à l'arrêt ; le bail est permanent (0).
- **Bootstrap tenté une seule fois au démarrage.** Un pair bootstrap absent,
  plein (`REJECT full`) ou brièvement indisponible est oublié après les
  tentatives initiales ; aucun re-bootstrap périodique n'est effectué.
- **Pas de chiffrement ni d'authentification.** Le checksum SHA-256 détecte
  les altérations et déduplique, mais ne protège ni la confidentialité ni
  l'identité. Ne pas transmettre de données sensibles.
- **Croissance non bornée du stockage.** Les messages SQLite et les logs ne
  sont jamais purgés. Surveiller le disque, prévoir une rétention et des
  sauvegardes.
- **Pas de supervision HTTP en `-headless`.** Aucun endpoint de santé ; utiliser
  systemd ou équivalent, les logs stderr et un contrôle du processus.
- **Exposition UDP non protégée.** Pas de rate limiting applicatif, de liste
  d'accès ou de protection anti-DoS ; restreindre l'accès au port UDP avec le
  pare-feu. UPnP ouvre automatiquement un port sur la box quand il réussit ;
  utiliser `-upnp=false` pour l'éviter.
