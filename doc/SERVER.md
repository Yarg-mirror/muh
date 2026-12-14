# Lancer un nœud serveur

Un nœud serveur est un point d’ancrage **joignable en permanence** par
les autres nœuds : VPS, machine exposée ou conteneur. Il sert de
bootstrap (premier pair connu des clients) ; il apprend son endpoint
public par le « vu » auto-appris des handshakes (aucun flag ne le
déclare plus à la main). Pour le scénario complet
VPS + deux nœuds domestiques, voir [`EXAMPLE.md`](EXAMPLE.md) ;
pour l’ordre de sélection de l’endpoint, [`STARTUP.md`](STARTUP.md).

## Choisir la forme

| Forme | HTTP | Quand |
|---|---|---|
| `-headless` | aucun | VPS minimal : UDP seul, supervision par les logs et le processus |
| `-api-only` | API seule (404 hors `/api/`) | Supervision par `curl /api/v1/peers` en local |
| `node` (défaut) | API + interface web | Administration occasionnelle depuis le navigateur |

## Commande type (VPS)

```bash
./bin/uchat \
  -headless \
  -port 34900 \
  -upnp=false \
  -db /var/lib/uchat/uchat.db \
  -name vps \
  -log-level info
```

- `-upnp=false` évite qu’un IGD du LAN impose un endpoint verrouillé
  faux (voir [`STARTUP.md`](STARTUP.md)). Sans UPnP, l’endpoint
  annoncé est auto-appris dès le premier handshake : le « vu » public
  renvoyé par le pair est adopté en mémoire, jamais écrit en config.
- Deux pairs derrière le même routeur se rejoignent en direct
  par le LAN : chaque nœud annonce ses adresses IPv4 privées
  (dans les HELLO, puis relayées par les pairs) et compose
  d’abord le candidat privé du pair vu avec la même IP
  publique observée que la sienne — aucun hairpin NAT requis.
  Le relais de candidats est filtré par cette même IP
  publique observée (jamais vers un pair d’un autre réseau
  public), le link-local 169.254 est exclu, et l’endpoint
  public reste le dernier recours si le candidat LAN ne
  répond pas.
- Sans `--network host` (conteneur avec DNAT), l’adresse source
  observée peut différer de l’endpoint public mappé : `--network host`
  reste le cas simple et fiable.
- Variante supervision : retirer `-headless`, ajouter `-api-only` —
  l’API reste sur `127.0.0.1:8080` par défaut, consulterable en local.

## Paramètres utiles

| Paramètre | Rôle ici |
|---|---|
| `-port` | port UDP d’écoute — doit être le port public/directé |
| `-upnp=false` | pas d’endpoint UPnP verrouillé : l’endpoint est auto-appris par le « vu » |
| `-bootstrap ip:port,…` | pairs de départ (un autre serveur, un pair connu) |
| `-db chemin` | base SQLite dédiée (dossier inscriptible par le service, jamais à côté du binaire en service) |
| `-name` | nom annoncé aux pairs (16 octets UTF-8 max) |
| `-log-level` | `debug`/`info`/`warn`/`error`/`grave` — `debug` pour diagnostiquer la joignabilité |

Table complète des options : [`../README.md`](../README.md#options).

## Conditions pour être joignable

- Le port UDP doit arriver jusqu’au nœud : IP publique directe, ou
  redirection du port sur chaque équipement en double NAT.
- CGNAT, double NAT sans redirection sur les deux équipements et NAT
  symmetric restent bloquants ; aucun relais n’est implémenté.
- UPnP n’agit **qu’au démarrage** (mapping rafraîchi ensuite, endpoint
  verrouillé) ; le « vu » auto-appris, lui, se réactualise à chaque
  handshake/`PONG`. Détail : [`STARTUP.md`](STARTUP.md).

## Exemple systemd

```ini
[Unit]
Description=uchat (headless server)
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/opt/uchat/bin/uchat -headless -port 34900 -upnp=false -db /var/lib/uchat/uchat.db -name vps
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

`systemd` arrête le service par `SIGTERM` : uchat envoie alors un
`GOODBYE` à tous ses pairs connectés avant de fermer son socket UDP
— ils le retirent immédiatement au lieu d’attendre le timeout de
vivacité (voir [`PROTOCOL.md`](PROTOCOL.md)). Un `kill -9` ou un
crash ne prévient personne : le timeout s’applique alors.

## Vérifier

- Logs de démarrage : écoute UDP sur le port, endpoint annoncé.
- Depuis un client : `-bootstrap` vers ce serveur, puis le serveur
  apparaît dans `/api/v1/peers` du client et un message envoyé est
  acquitté (pastille verte). En `-headless` il n’y a ni HTTP ni
  endpoint de santé : la supervision se fait par les logs stderr et
  l’état du processus.
- Symptômes (bootstrap muet, `REJECT full`, mapping refusé…) :
  table de dépannage dans [`EXAMPLE.md`](EXAMPLE.md).
