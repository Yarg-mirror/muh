## État actuel

Application minimale fonctionnelle : découverte statique des peers, échange bidirectionnel `ping`/`pong` sur UDP, page d'accueil HTML/CSS embarquée (`go:embed`), serveur HTTP avec les routes `GET /api/v1/messages`, `GET /api/v1/peers` et `POST /api/v1/message`, arrêt gracieux sur signal, et stockage persistant des messages dans une base SQLite (`uchat_<port>.db` par défaut, un fichier par instance). Aucun protocole de découverte dynamique, aucun routage de messages entre nodes non connectés directement.

## Utilisation

Compiler :
```bash
make build
```

Lancer un node sur le port 34567 sans peer, web sur 8080 :
```bash
./bin/uchat -port 34567
```

Lancer plusieurs nodes connectés entre eux (exemple 3 nodes) :
```bash
./bin/uchat -port 34567 -peers "127.0.0.1:34568,127.0.0.1:34569" -ping-interval 5s &
./bin/uchat -port 34568 -peers "127.0.0.1:34567,127.0.0.1:34569" -ping-interval 7s &
./bin/uchat -port 34569 -peers "127.0.0.1:34567,127.0.0.1:34568" -ping-interval 9s &
```

Changer le port web :
```bash
./bin/uchat -port 34567 -web-port 9090
curl http://127.0.0.1:9090/
curl -X POST http://127.0.0.1:9090/message \
  -d '{"adresse":"127.0.0.1:34568","message":"hello peer"}'
```

Changer le chemin de la base SQLite (optionnel, par défaut `uchat_<port>.db`) :
```bash
./bin/uchat -port 34567 -db /path/to/custom.db
```

Intervalle de ping (défaut 120s, min 25s, négatif → 120s) :
```bash
./bin/uchat -port 34567 -ping-interval 5s        # clampé à 25s
./bin/uchat -port 34567 -ping-interval -5s       # défaut, 120s
```

Cibles Makefile disponibles :
- `- `make build` — compile le binaire dans `bin/uchat`
- `- `make run` — lance le serveur (bloquant)
- `- `make vet` — exécute `go vet`
- `- `make test` — exécute `go test`
- `- `make clean` — supprime le binaire et la base SQLite
- `- `make fmt` — formate le code