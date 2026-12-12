# Démarrage et sélection de l'endpoint

Ce document décrit l’ordre réel de démarrage et la priorité entre
`-advertise`, UPnP et `-stun`. Pour le scénario complet (VPS +
deux nœuds domestiques), voir [`EXAMPLE.md`](EXAMPLE.md).

## Ordre d’exécution au démarrage

```text
-advertise, puis UPnP, puis -stun, sinon endpoint local
```

Dans le code (`setupEndpoint`, `src/endpoints.go`), chaque étape
réussie **remplace** l’endpoint annoncé par la précédente :

- `-advertise` est appliqué en premier, s’il est fourni.
- UPnP est ensuite tenté, sauf `-upnp=false` — même avec
  `-advertise` : en cas de succès, l’endpoint UPnP remplace celui
  déclaré, et la séquence s’arrête là (pas de `-stun`).
- `-stun` n’est tenté que si UPnP n’a rien établi ; une réponse valide
  remplace à son tour l’endpoint.
- Sans aucun succès : l’endpoint `-advertise` (s’il y en a un) ou
  l’endpoint local est conservé.

Conséquence pratique : `-advertise` seul ne fige pas l’endpoint.
Ajoutez `-upnp=false` (et pas de `-stun`) pour garder exactement
l’endpoint déclaré, comme le VPS de [`EXAMPLE.md`](EXAMPLE.md).

## Fichier de configuration

Au premier démarrage, si aucun `config.json` n’existe à côté du
binaire, il est créé avec les paramètres effectifs de ce
démarrage (flags et défauts appliqués) : le lancement suivant se
fait avec `./uchat` seul. Si le fichier existe, il prime sur les
défauts codés ; un flag explicite le complète ou l’écrase
paramètre par paramètre. `-config chemin` désigne un autre
fichier, ou `UCHAT_CONFIG` le sélectionne. S’il est absent, un
WARN est loggé et le fichier est seedé avec les défauts codés,
l’environnement et les flags explicites en écrasement — sauf
si une variable `UCHAT_...` de paramètre est déclarée : alors
aucun fichier n’est créé, pour ne pas figer les valeurs du
déploiement courant dans `config.json`. JSON invalide, mauvais
types ou `ping-interval` illisible = démarrage refusé, côté
fichier comme côté environnement. Priorité décroissante :
flag explicite, puis variable d’environnement `UCHAT_...`,
puis `config.json`, puis défaut codé. Une variable déclarée
vide écrase pour les chaînes et est une erreur pour les types
parsés. Un champ inconnu est loggé en erreur puis ignoré, les
autres paramètres restent appliqués. Le chemin de DB calculé
par défaut n’est pas écrit dans le fichier seedé : il est
recalculé à chaque démarrage, le fichier reste valable si le
binaire change de dossier.

Le VPS doit être démarré avant les clients qui l'utilisent comme observateur
`-stun`. Il n'a pas besoin d'un flag spécial : tous les nœuds répondent à
`ENDPOINT_QUERY`.

## Séquence

```mermaid
sequenceDiagram
    autonumber
    participant L as Nœud local
    participant B as Box / IGD
    participant V as VPS uchat<br/>--network host<br/>-advertise IP:PORT

    Note over V: Démarrage du VPS
    V->>V: écoute UDP public
    V->>V: SetAdvertise(IP:port public)
    Note over V: -advertise appliqué en premier<br/>-upnp=false, pas de -stun : conservé tel quel
    V->>V: Serve() et réponse aux ENDPOINT_QUERY

    Note over L: Démarrage du nœud local
    L->>L: écoute UDP local

    opt -advertise fourni
        L->>L: SetAdvertise(IP:PORT) appliqué en premier
    end

    opt UPnP activé
        L->>B: SSDP M-SEARCH
        B-->>L: descriptor LOCATION
        L->>B: HTTP GET descriptor
        B-->>L: WANIPConnection / WANPPPConnection services
        L->>B: SOAP GetExternalIPAddress
        B-->>L: IP externe
        L->>B: SOAP AddPortMapping UDP interne -> externe
        B-->>L: mapping actif
        alt IP externe publique
            L->>L: SetAdvertise(IP externe:port externe)<br/>écrase -advertise
        else IP privée, CGNAT ou échec
            L->>L: UPnP échoué ou refusé, repli
        end
    end

    opt UPnP n’a rien établi et -stun fourni
        L->>V: ENDPOINT_QUERY(nonce) depuis la socket UDP principale
        Note over V: observe l’IP:port source
        V-->>L: ENDPOINT_REPLY(nonce, IP:port source observé)
        L->>L: SetAdvertise(endpoint observé)
    end

    Note over L: UPnP/-stun en échec<br/>-advertise (si présent) ou endpoint local conservé

    L->>V: HELLO bootstrap
    Note over L,V: sender_id et recipient_id<br/>utilisent l’endpoint choisi
    V-->>L: HELLO_ACK
    V-->>L: PING initial
    L-->>V: PONG
    V-->>L: PEERS si le nombre de pairs le permet
    Note over L,V: handshake terminé, messages directs possibles<br/>si l’endpoint est joignable depuis les autres pairs
```

## Remarques

- UPnP ne crée une redirection que sur l’IGD du LAN, jamais à travers
  un second routeur : derrière deux NAT, redirection manuelle sur les
  deux équipements. Un IGD annonçant une IP privée, CGNAT ou `0.0.0.0`
  rend le mapping inutilisable — uchat le refuse.
- Pour être joignable, une redirection du port UDP local est donc
  nécessaire (manuelle, ou UPnP sur un réseau simple). Ni UPnP ni
  `-stun` ne remplacent un relais : NAT symmetric, CGNAT ou UPnP
  désactivé peuvent encore empêcher les autres pairs d’initier la
  connexion.
- `-stun` est une découverte native uchat (`ENDPOINT_QUERY`/`REPLY`),
  pas le protocole STUN standard ; le VPS répond avec l’adresse source
  observée, sans flag particulier.
- UPnP : le mapping est rafraîchi toutes les 10 minutes (recréé si
  la box a redémarré) ; si l’IP externe change, un WARN dit de
  redémarrer avec `-advertise` sur la nouvelle IP — pas de bascule
  à chaud, les fingerprints des pairs en cours casseraient. Bail
  permanent, supprimé à l’arrêt. `-stun` reste une découverte au
  démarrage seulement, jamais rafraîchie.
- VPS en conteneur sans `--network host` : `-advertise` (ou découverte
  compatible DNAT) indispensable. `--network host` avec l’IP publique
  sur l’interface est le cas le plus simple.
