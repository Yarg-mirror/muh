# uchat

UDP peer-to-peer application minimale en Go, accompagnée d'un petit serveur HTTP.

## Description

`uchat` lance un node UDP capable d'envoyer et de recevoir des messages `ping`/`pong`
vers plusieurs peers connectés, et expose en parallèle un serveur HTTP minimal.
Chaque instance est indépendante : elle écoute sur son propre port UDP, maintient sa
liste de peers, et répond directement à l'émetteur d'un message (aucun relais, aucun
forwarding entre nodes).

## Fonctionnement

- Chaque node lie une socket UDP sur le port donné par `-port`.
- La liste des peers est fournie via `-peers` (adresses `ip:port`, séparées par des
  virgules ou des espaces).
- À intervalles réguliers (`-ping-interval`, défaut 10s), chaque node envoie `"ping"`
  à tous ses peers.
- Lorsqu'un node reçoit un `"ping"`, il répond `"pong"` à l'expéditeur uniquement.
- Les actions d'envoi et de réception sont journalisées sur la sortie standard.
- Un serveur HTTP écoute sur `-web-port` (défaut 8080). La route `/` renvoie
  `hello world` et la route `POST /message` envoie un message à un peer. Le serveur
  UDP est exposé au package web via l'interface `Sender` (`SendMsg`).
- La goroutine principale ne fait aucun travail réseau : les serveurs UDP et HTTP
  tournent chacun dans leur propre goroutine. `main` attend un signal (ou une erreur
  fatale du serveur HTTP), puis coordonne l'arrêt gracieux.
- L'arrêt propre se fait sur `SIGINT` / `SIGTERM` (Ctrl+C) : le signal déclenche
  l'arrêt gracieux du serveur HTTP (avec un délai de 5s) et la fermeture de la socket
  UDP.

## Arborescence

```
uchat/
├── go.mod
├── Makefile
├── README.md
├── bin/               # binaires compilés
├── src/
│   ├── main.go        # point d'entrée (flags, cycle de vie, signaux)
│   ├── server/        # package serveur (écoute, connect, ping, pong, shutdown gracieux)
│   └── web/           # package web (serveur HTTP, route /)
```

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

Cibles Makefile disponibles :

- `make build` — compile le binaire dans `bin/uchat`
- `make run` — lance le serveur (bloquant)
- `make vet` — exécute `go vet`
- `make test` — exécute `go test`
- `make clean` — supprime le binaire

## État actuel

Application minimale fonctionnelle : découverte statique des peers, échange
bidirectionnel `ping`/`pong` sur UDP, serveur HTTP avec les routes `/` et
`POST /message`, arrêt gracieux sur signal. Aucun protocole de découverte dynamique,
aucun routage de messages entre nodes non connectés directement.
