# Lancer un nœud serveur

Un nœud serveur est un point d’ancrage **joignable en permanence** par
les autres nœuds : VPS, machine exposée ou conteneur. Il sert de
bootstrap (premier pair connu des clients) et d’observateur pour la
découverte d’endpoint (`-stun` des clients — tous les nœuds répondent
à `ENDPOINT_QUERY`, sans flag particulier). Pour le scénario complet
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
  -advertise 203.0.113.10:34900 \
  -upnp=false \
  -db /var/lib/uchat/uchat.db \
  -name vps \
  -log-level info
```

- `203.0.113.10` : remplacer par l’IP publique réelle ; `-advertise`
  reprend le **port public** réellement exposé.
- `-upnp=false` est indispensable avec `-advertise` : au démarrage,
  `-advertise` est appliqué en premier, puis UPnP est tenté et
  **remplace** l’endpoint annoncé en cas de succès (voir
  [`STARTUP.md`](STARTUP.md)). Sans lui, un mapping UPnP du LAN
  écraserait votre endpoint public.
- Sans `--network host` (conteneur avec DNAT), `-advertise` est
  indispensable pour compenser la réécriture d’adresse.
- Variante supervision : retirer `-headless`, ajouter `-api-only` —
  l’API reste sur `127.0.0.1:8080` par défaut, consulterable en local.

## Paramètres utiles

| Paramètre | Rôle ici |
|---|---|
| `-port` | port UDP d’écoute — doit être le port public/directé |
| `-advertise ip:port` | endpoint public annoncé (NAT 1:1, DNAT, conteneur) |
| `-upnp=false` | fige `-advertise` (sinon UPnP peut l’écraser au démarrage) |
| `-bootstrap ip:port,…` | pairs de départ (un autre serveur, un pair connu) |
| `-stun ip:port` | découvrir l’endpoint public via un nœud uchat joignable — seulement si pas d’`-advertise` possible ; ne connecte pas, il faudra aussi `-bootstrap` |
| `-db chemin` | base SQLite dédiée (dossier inscriptible par le service, jamais à côté du binaire en service) |
| `-name` | nom annoncé aux pairs (16 octets UTF-8 max) |
| `-log-level` | `debug`/`info`/`warn`/`error`/`grave` — `debug` pour diagnostiquer la joignabilité |

Table complète des options : [`../README.md`](../README.md#options).

## Conditions pour être joignable

- Le port UDP doit arriver jusqu’au nœud : IP publique directe, ou
  redirection du port sur chaque équipement en double NAT.
- CGNAT, double NAT sans redirection sur les deux équipements et NAT
  symmetric restent bloquants ; aucun relais n’est implémenté.
- La découverte (`-stun`, UPnP) n’a lieu **qu’au démarrage** :
  si le mapping change ensuite, redémarrer le nœud. Détail :
  [`STARTUP.md`](STARTUP.md).

## Exemple systemd

```ini
[Unit]
Description=uchat (headless server)
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/opt/uchat/bin/uchat -headless -port 34900 -advertise 203.0.113.10:34900 -upnp=false -db /var/lib/uchat/uchat.db -name vps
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
