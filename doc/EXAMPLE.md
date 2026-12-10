# Exemple de déploiement à trois nœuds

Scénario :

- un VPS public fait office de bootstrap et d'observateur de découverte ;
- deux nœuds domestiques derrière une box se connectent au VPS ;
- le premier test mise sur **UPnP** pour ouvrir automatiquement le port UDP des
  deux nœuds domestiques.

## Commandes

### VPS

```bash
./bin/uchat \
  -headless \
  -port 34900 \
  -advertise 203.0.113.10:34900 \
  -upnp=false
```

- démarrer le VPS en premier : c’est l’observateur `-stun` des nœuds
  domestiques ;
- `203.0.113.10` doit être remplacé par l’IP publique réelle du VPS ;
- `-advertise` doit utiliser le **port public** réellement exposé ;
- `-upnp=false` est indispensable ici : UPnP est tenté *après*
  `-advertise` au démarrage et remplacerait l’endpoint déclaré en cas
  de succès (voir [`STARTUP.md`](STARTUP.md)) ;
- si le VPS est dans un conteneur sans `--network host`, `-advertise`
  est indispensable pour compenser le DNAT.

### Maison 1

```bash
./bin/uchat \
  -port 34568 \
  -stun 203.0.113.10:34900 \
  -bootstrap 203.0.113.10:34900
```

### Maison 2

```bash
./bin/uchat \
  -port 34569 \
  -stun 203.0.113.10:34900 \
  -bootstrap 203.0.113.10:34900
```

`-stun` découvre l'endpoint public, mais ne connecte pas au réseau : il faut
aussi `-bootstrap`.

## Priorité de l'endpoint

```text
-advertise  >  UPnP  >  -stun  >  local endpoint
```

Sur les nœuds domestiques (sans `-advertise`) :

1. UPnP est tenté en premier (activé par défaut) ;
2. si le mapping réussit et que l’IP externe est publique, l’endpoint
   UPnP est utilisé et `-stun` n’est pas tenté ;
3. si UPnP échoue ou est refusé, `-stun` interroge le VPS et une
   réponse valide fixe l’endpoint observé ;
4. si les deux échouent, l’endpoint local est conservé.

Le VPS répond aux requêtes `ENDPOINT_QUERY` sans flag supplémentaire ;
chez lui, `-advertise` reste figé car `-upnp=false` et aucun `-stun`
n’est passé. Ordre complet : [`STARTUP.md`](STARTUP.md).

## Connectivité attendue

| Lien | Résultat attendu |
|---|---|
| Maison 1 ↔ VPS | Oui, si le VPS est joignable et que le handshake sortant passe. |
| Maison 2 ↔ VPS | Oui, dans les mêmes conditions. |
| Maison 1 ↔ Maison 2 | **Oui si UPnP a créé les deux redirections** ; sinon dépend du NAT. |
| Sans UPnP | Seulement si port forwarding, NAT full-cone, VPN/LAN commun ou IPv6 public. |

`-stun` seul ne garantit pas qu'un pair puisse initier une connexion vers un
nœud domestique. UPnP ou un port forwarding sont nécessaires pour cela.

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

