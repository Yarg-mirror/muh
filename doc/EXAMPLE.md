# Exemple de déploiement à trois nœuds

Scénario :

- un VPS public fait office de bootstrap ;
- deux nœuds domestiques derrière une box se connectent au VPS ;
- le premier test mise sur **UPnP** pour ouvrir automatiquement le port UDP des
  deux nœuds domestiques.

## Commandes

### VPS

```bash
./bin/uchat \
  -headless \
  -port 34900 \
  -upnp=false
```

- démarrer le VPS en premier : c’est le bootstrap des nœuds domestiques ;
- `-upnp=false` évite tout mapping LAN parasite : sur un VPS, aucun
  IGD n’existe normalement, mais si le réseau local en expose un, son
  endpoint serait verrouillé à tort (voir [`STARTUP.md`](STARTUP.md)) ;
- sans UPnP, l’endpoint annoncé du VPS est auto-appris : dès le premier
  `HELLO` reçu, son `HELLO_ACK`/ses `PONG` portent le « vu » du client,
  et symétriquement le VPS adopte le « vu » que le client lui renvoie
  dans son `HELLO_ACK` — aucun flag ne déclare l’endpoint à la main ;
- si le VPS est dans un conteneur sans `--network host`, l’adresse
  source observée peut différer de l’endpoint public mappé (DNAT) :
  `--network host` reste le cas simple et fiable.

### Maison 1

```bash
./bin/uchat \
  -port 34568 \
  -bootstrap 203.0.113.10:34900
```

### Maison 2

```bash
./bin/uchat \
  -port 34569 \
  -bootstrap 203.0.113.10:34900
```

Au premier `HELLO_ACK` du VPS, chaque nœud domestique adopte le
« vu » public porté par le handshake (voir ci-dessous).

## Priorité de l'endpoint

```text
UPnP (verrouillé)  >  « vu » auto-appris  >  endpoint local
```

Sur les nœuds domestiques :

1. UPnP est tenté en premier (activé par défaut) ;
2. si le mapping réussit et que l’IP externe est publique, l’endpoint
   UPnP est verrouillé et aucun « vu » ne le remplace ;
3. sinon, dès le premier `HELLO_ACK`/`PONG` du VPS portant un « vu »
   public, cet endpoint est adopté en mémoire (jamais écrit dans la
   config) ; le dernier « vu » public gagne ensuite ;
4. sans « vu » public, l’endpoint local est annoncé.

Ordre complet : [`STARTUP.md`](STARTUP.md).

## Connectivité attendue

| Lien | Résultat attendu |
|---|---|
| Maison 1 ↔ VPS | Oui, si le VPS est joignable et que le handshake sortant passe. |
| Maison 2 ↔ VPS | Oui, dans les mêmes conditions. |
| Maison 1 ↔ Maison 2 | **Oui si UPnP a créé les deux redirections** ; sinon dépend du NAT. |
| Sans UPnP | Seulement si port forwarding, NAT full-cone, VPN/LAN commun ou IPv6 public. |

Le « vu » auto-appris seul ne garantit pas qu'un pair puisse initier une
connexion vers un nœud domestique : il ne fait qu’annoncer la bonne
adresse. UPnP ou un port forwarding restent nécessaires pour ouvrir
le passage entrant.

## Vérification

Lancer les trois nœuds avec des logs verbeux :

```bash
./bin/uchat -log-level debug # sur chaque nœud
```

Sur chaque nœud domestique, vérifier le mapping UPnP :

```text
UPnP mapping active endpoint=203.0.113.20:34568
```

Puis vérifier les pairs :

```bash
curl http://127.0.0.1:8080/api/v1/peers
```

Résultats :

- VPS présent dans chaque nœud domestique : bootstrap et handshake OK ;
- les deux maisons présentes l'une chez l'autre : propagation `PEERS` OK ;
- message envoyé avec `delivered` : dialogue direct OK ;
- pair listé mais message non livré : problème de NAT/redirection entrante.

## Dépannage

| Symptôme | Cause probable |
|---|---|
| Aucun pair bootstrap | UDP bloqué, mauvaise IP/port, VPS non démarré. |
| `REJECT full` | Le VPS a déjà 200 pairs. |
| `UPnP mapping unavailable` | UPnP désactivé sur la box, CGNAT ou double NAT. |
| Les maisons se voient mais ne se parlent pas | Mapping UPnP absent/invalide ou NAT restricted/symmetric. |
| Un seul nœud domestique fonctionne | Conflit de port externe UPnP ou redirection manquante. |

