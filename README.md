## État actuel

Application minimale fonctionnelle : peers configurés statiquement, protocole UDP à enveloppes JSON typées (`HELLO`, `HELLO_ACK`, `PING`, `PONG`, `MSG`, `MSG_ACK`, `PEERS`, `REJECT`) avec checksum SHA-256 vérifié à la réception, page web embarquée (`go:embed`), serveur HTTP avec les routes `GET /`, `GET /uchat.css`, `GET /uchat.js`, `GET /i18n.js`, `GET /logs.js`, `GET /logs.html`, `GET /docs.html`, `GET /peers.html`, `GET /peers.js`, `GET /api/v1/messages`, `GET /api/v1/peers`, `GET /api/v1/logs`, `GET /api/v1/events`, `POST /api/v1/message` et `POST/PUT /api/v1/peer`, arrêt gracieux sur signal, et stockage persistant des messages dans une base SQLite (`uchat_<port>.db` par défaut, à côté du binaire, un fichier par instance). Les peers sont configurés statiquement (`-bootstrap` ou `/api/v1/peer`), mais un nœud qui se présente avec un `HELLO` valide est ajouté automatiquement. Aucun routage de messages entre nodes non connectés directement.

À la connexion d'un peer, le nœud envoie un `HELLO` dont le payload est `{"type":"node|headless","name":"..."}` ; le destinataire répond `HELLO_ACK` avec le même format. Le mode vaut `headless` pour un nœud lancé avec `-headless`, `node` sinon. Chaque nœud apprend ainsi le nom et le mode de l'autre. Toutes les enveloppes portent aussi un champ `recipient` ; le checksum couvre `sender`, `recipient`, le payload et le timestamp.

Seul un `HELLO` peut ajouter un pair inconnu. Toute autre enveloppe d'un émetteur inconnu reçoit un `REJECT` avec `{"reason":"unknown_peer"}`. Quand un nœud reçoit un `REJECT` d'un pair connu, il renvoie automatiquement un `HELLO` pour rétablir le handshake, avec au plus une tentative par seconde et par pair.

Deux formats de transport UDP coexistent, choisis par `envelope.BinaryFormat` :
- `true` (format binaire par défaut) : header fixe de 102 octets, payload brut jusqu'à 1150 octets ;
- `false` : ancien format JSON.

Le récepteur accepte les deux formats pendant la phase de comparaison. Le format binaire utilise `magic = "UCHT"`, version `0`, big-endian, un checksum SHA-256 sur tout le header (checksum remis à zéro) et le payload. Les identifiants `sender_id`/`recipient_id` sont des fingerprints de 16 octets du endpoint `ip:port` ; les noms restent dans `HELLO` et sont utilisés pour l'affichage. Dans le format binaire, le checksum couvre aussi le type, les flags, le nonce, la longueur et les IDs. Le détail complet, offsets, validation et exemple de référence sont dans [`doc/FORMAT.md`](doc/FORMAT.md).

`MaxMessageSize` vaut `1252` et limite l'enveloppe **sérialisée**, pas seulement le texte. C'est la limite compatible avec un MTU de 1300 en IPv4 et IPv6 : `1252 + 8 UDP + 40 IPv6 = 1300`. Les enveloppes plus grosses sont refusées à l'envoi et ignorées à la réception.

Le nom du node est limité à **16 octets UTF-8** (`MaxNameSize`) : 16 caractères ASCII, mais moins de caractères si certains sont encodés sur 2 à 4 octets. Le nom local est validé au démarrage, et les noms appris par `HELLO` sont ignorés s'ils dépassent cette limite.

Avec des noms de 16 octets et un timestamp de 30 caractères, l'enveloppe ajoute 217 octets au payload JSON :
- meilleur cas, texte ASCII ordinaire : jusqu'à **1035 octets** ;
- pire cas, tous les octets échappés (`<`, `>`, `&`, NUL...) : **172 octets** ;
- maximum en mélangeant caractères échappés et normaux : **175 octets**.

En UTF-8, la limite reste en octets : environ 517 caractères sur 2 octets ou 258 sur 4 octets dans le meilleur cas.

La liveness est vérifiée toutes les secondes. Un pair est `online` tant qu'une enveloppe valide a été reçue dans le dernier intervalle de ping, `absent` après 1 à 3 intervalles sans activité, et `offline` au-delà. Un pair absent reçoit un `PING` à chaque intervalle manqué ; un pair hors ligne reste listé mais n'est plus pingé. Toute enveloppe valide d'un pair connu le repasse `online`, et un ajout via `Connect`/le formulaire renvoie un `HELLO`. Les pairs configurés par `-bootstrap` et les pairs découverts sont gérés de façon identique.

`GET /api/v1/peers` renvoie des objets avec leur état :
```json
[{"address":"127.0.0.1:34569","name":"bob","mode":"node","status":"online"}]
```
`status` vaut `online`, `absent` ou `offline`. Le nom et le mode peuvent être absents avant la réception du `HELLO`/`HELLO_ACK`. L'interface web conserve l'adresse comme valeur du formulaire mais affiche le nom et l'état dès qu'ils sont connus.

Les logs conservent l'adresse `IP:PORT` pour les attributs `peer`/`remote`, et ajoutent le nom quand il est connu (par exemple sur `HELLO`). L'interface web, elle, affiche le nom. Le champ `sender` d'un message stocké est le nom de son auteur : le nom local pour un message envoyé, le nom du peer pour un message reçu. Les messages enregistrés avant l'ajout des noms conservent leur ancienne valeur.

`GET /api/v1/logs` renvoie les 80 derniers événements de log sous forme de tableau JSON, du plus ancien au plus récent. Les événements sont conservés en mémoire et la sortie texte sur stderr reste inchangée. La page `GET /logs.html` charge ces 80 événements puis les met à jour via le flux SSE ; le sélecteur (1, 5, 10, 25, 60 secondes ou pause) règle la cadence de rendu visuel, et `0` suspend l'affichage sans arrêter la réception ni la mémoire. L'interface est en anglais par défaut et traduite en français selon la langue du navigateur ; les traductions sont dans `src/web/static/i18n.js`, et ajouter une langue revient à y ajouter un objet. Toutes les réponses web portent une CSP stricte (`script-src 'self'`, sans `unsafe-inline`), `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY` et `Referrer-Policy: no-referrer` ; tous les scripts sont donc servis depuis des fichiers externes. L'API n'envoie pas d'en-tête CORS et les écritures (`POST`/`PUT`) exigent `Content-Type: application/json`.

`GET /api/v1/events` ouvre un flux `text/event-stream` : `peers` à l'ouverture, puis `message`, `message_ack`, `peer`, `log` et `heartbeat` toutes les 15 secondes. Les rafales `peer` et `log` sont coalescées côté serveur ; côté navigateur, les pairs sont regroupés à 250 ms et les logs suivent la cadence de rendu choisie. Les `message` restent immédiats. Un nœud accepte au plus **4 flux SSE** simultanés (rechargement ou onglets temporaires) : au-delà, la réponse est `503`. Le flux ne remplace pas les routes REST, qui restent la source de vérité et le fallback ; si `EventSource` échoue, la page affiche l'état et propose un rafraîchissement manuel avec un polling de secours de 60 s. En `-api-only`, `/api/v1/events` reste disponible ; en `-headless`, aucun serveur HTTP n'est lancé.

Chaque message stocké porte son auteur (`sender`), son destinataire (`recipient`), son checksum SHA-256, l'enveloppe brute (`raw_envelope`), deux horodatages (`received_at` pour l'insertion locale et `sent_at` pour l'enveloppe) et un indicateur `delivered` initialisé à `false`. Le checksum couvre `sender + recipient + payload + timestamp`. Les checksums non vides sont uniques : une enveloppe déjà stockée est ignorée, mais son `MSG_ACK` est quand même renvoyé. Les bases existantes migrent `timestamp` vers `received_at` et ajoutent `sent_at`/`raw_envelope`. À la réception d'un message, le node répond un `MSG_ACK` dont le payload contient le checksum du message acquitté ; l'expéditeur passe alors `delivered` à `true`, et le récepteur fait de même pour sa copie locale après avoir envoyé le `MSG_ACK`. Après un `HELLO`/`HELLO_ACK`, les messages sortants non livrés sont renvoyés à partir de leur enveloppe brute. `GET /api/v1/messages` expose `received_at`, `sent_at`, `sender`, `recipient`, `checksum` et `delivered`. La page web affiche les dates d'envoi et de réception et le statut `delivered` / `pending MSG_ACK` de chaque message ; les nouveaux messages et les accusés arrivent par le flux SSE, sans timer. Le compteur de saisie compte l'enveloppe JSON sérialisée et désactive l'envoi au-delà de `MaxMessageSize`. Les bases créées avant l'ajout de ces colonnes sont migrées automatiquement à l'ouverture.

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

Changer le port web et envoyer un message :
```bash
./bin/uchat -port 34568 -web-port 9090
curl http://127.0.0.1:9090/
curl -X POST http://127.0.0.1:9090/api/v1/message \
  -H 'Content-Type: application/json' \
  -d '{"adresse":"127.0.0.1:34569","message":"hello peer"}'
```

Ajouter un peer à chaud, via le formulaire « Add a peer » de la page principale ou via l'API (le message doit ensuite cibler un peer connu) :
```bash
curl -X POST http://127.0.0.1:9090/api/v1/peer \
  -H 'Content-Type: application/json' \
  -d '{"adresse":"127.0.0.1:34570"}'
```

Ne servir que l'API, sans interface web :
```bash
./bin/uchat -port 34568 -api-only
```
Les routes hors `/api/` renvoient alors `404`, sauf la documentation statique `GET /docs.html`, la liste des pairs `GET /peers.html` et la feuille de style partagée `GET /uchat.css`. Cette page informative liste les routes, le format SSE et les limites ; elle est aussi servie en mode normal, mais pas en `-headless` (aucun serveur HTTP).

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
| `-log-level` | `info` | niveau de log |
| `-api-only` | `false` | ne sert que `/api/*`, sans interface web |
| `-headless` | `false` | nœud UDP seul, sans serveur HTTP (incompatible avec `-api-only`) |
| `-name` | aléatoire (16 car.) | nom du node, 16 octets UTF-8 max, affiché dans l'en-tête web |

Cibles Makefile disponibles :
- `make build` — compile le binaire dans `bin/uchat`
- `make run` — compile puis lance le serveur (bloquant)
- `make vet` — exécute `go vet`
- `make test` — exécute `go test`
- `make clean` — supprime `bin/` (binaire et bases par défaut)
- `make fmt` — formate le code
