## État actuel

Application minimale fonctionnelle : découverte statique des peers, échange bidirectionnel `ping`/`pong` sur UDP, page d'accueil HTML/CSS embarquée (`go:embed`), serveur HTTP avec les routes `GET /api/v1/messages`, `GET /api/v1/peers` et `POST /api/v1/message`, arrêt gracieux sur signal, et stockage persistant des messages dans une base SQLite (`uchat_<port>.db` par défaut, un fichier par instance). Aucun protocole de découverte dynamique, aucun routage de messages entre nodes non connectés directement.

Chaque message stocké porte son checksum SHA-256 et un indicateur `delivered` initialisé à `false`. À la réception d'un message, le node répond un `ACK` dont le payload contient le checksum du message acquitté ; l'expéditeur passe alors `delivered` à `true`, et le récepteur fait de même pour sa copie locale après avoir envoyé l'ACK. `GET /api/v1/messages` expose les champs `checksum` et `delivered`.

## Utilisation

Compiler :
```bash
make build
```

Lancer un node sur le port 34568 sans peer, web sur 8080 :
```bash
./bin/uchat -port 34568
```

Lancer plusieurs nodes connectés entre eux (exemple 3 nodes, ports distincts) :
```bash
./bin/uchat -port 34568 -peers "127.0.0.1:34569,127.0.0.1:34570" -ping-interval 5s &
./bin/uchat -port 34569 -peers "127.0.0.1:34568,127.0.0.1:34570" -ping-interval 7s &
./bin/uchat -port 34570 -peers "127.0.0.1:34568,127.0.0.1:34569" -ping-interval 9s &
```

Changer le port web :
```bash
./bin/uchat -port 34568 -web-port 9090
curl http://127.0.0.1:9090/
curl -X POST http://127.0.0.1:9090/message \
  -d '{"adresse":"127.0.0.1:34568","message":"hello peer"}'
```

Désactiver le serveur web :
```bash
./bin/uchat -port 34568 -no-web-server
```

Changer le chemin de la base SQLite (optionnel, par défaut `uchat_<port>.db` dans le répertoire courant) :
```bash
./bin/uchat -port 34568 -db /path/to/custom.db
```

Intervalle de ping (défaut 120s, min 25s, valeurs < 25s → 25s) :
```bash
./bin/uchat -port 34568 -ping-interval 5s        # clampé à 25s
./bin/uchat -port 34568 -ping-interval -5s       # clampé à 25s
```

La liste des peers (`-peers`) accepte les virgules et/ou les espaces comme séparateurs.

Cibles Makefile disponibles :
- `- `make build` — compile le binaire dans `bin/uchat`
- `- `make run` — lance le serveur (bloquant)
- `- `make vet` — exécute `go vet`
- `- `make test` — exécute `go test`
- `- `make clean` — supprime le binaire et la base SQLite
- `- `make fmt` — formate le code