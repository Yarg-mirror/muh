# Démarrage et sélection de l'endpoint

Ce document décrit l’ordre réel de démarrage et la priorité entre
UPnP et l’endpoint auto-appris (le « vu » des handshakes). Pour le
scénario complet (VPS + deux nœuds domestiques), voir
[`EXAMPLE.md`](EXAMPLE.md).

## Ordre d’exécution au démarrage

```text
UPnP (verrouillé)  >  « vu » auto-appris  >  endpoint local
```

Au démarrage, seul UPnP agit (`setupEndpoint`, `src/endpoints.go`) :

- UPnP est tenté, sauf `-upnp=false` ; en cas de succès avec une IP
  externe publique, l’endpoint UPnP est **verrouillé** : aucun « vu »
  ultérieur ne le remplace.
- Sinon, l’endpoint local est annoncé au départ, puis chaque
  `HELLO_ACK`/`PONG` signé portant un « vu » public (suffixe texte
  `ip:port` source, borné à 48 octets) fait adopter cet endpoint en
  mémoire — jamais écrit dans la config, jamais loggé plus d’une
  fois. Privé, loopback et invalide sont ignorés silencieusement ;
  le dernier « vu » public gagne.

Conséquence pratique : aucun flag ne déclare plus l’endpoint à la
main (`-advertise`/`-stun` ont disparu). Un nœud sans UPnP ni pair
joint annonce son endpoint local ; il apprend le public dès le
premier handshake abouti, comme le VPS de [`EXAMPLE.md`](EXAMPLE.md)
dès son premier client.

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

Le VPS doit être démarré avant les clients qui l'utilisent comme
bootstrap : c’est au premier `HELLO` échangé que chacun apprend le
« vu » de l’autre.

## Séquence

```mermaid
sequenceDiagram
    autonumber
    participant L as Nœud local
    participant B as Box / IGD
    participant V as VPS uchat (--network host)

    Note over V: Démarrage du VPS, -upnp=false
    V->>V: écoute UDP public, endpoint local annoncé
    V->>V: Serve()

    Note over L: Démarrage du nœud local
    L->>L: écoute UDP local

    opt UPnP activé
        L->>B: SSDP M-SEARCH puis SOAP AddPortMapping UDP
        B-->>L: externe IP:port
        alt IP externe publique
            L->>L: endpoint UPnP verrouillé
        else IP privée, CGNAT ou échec
            L->>L: UPnP échoué ou refusé, repli « vu »
        end
    end

    L->>V: HELLO bootstrap
    Note over V: observe l’IP:port source du HELLO
    V-->>L: HELLO_ACK signé (+ vu de L)
    L->>L: adopte le vu si public et non verrouillé
    V-->>L: PING initial
    L-->>V: PONG (+ vu de V)
    V->>V: adopte le vu si public et non verrouillé
    V-->>L: PEERS si le nombre de pairs le permet
    Note over L,V: handshake terminé, messages directs possibles
```

## Remarques

- UPnP ne crée une redirection que sur l’IGD du LAN, jamais à travers
  un second routeur : derrière deux NAT, redirection manuelle sur les
  deux équipements. Un IGD annonçant une IP privée, CGNAT ou `0.0.0.0`
  rend le mapping inutilisable — uchat le refuse.
- Pour être joignable, une redirection du port UDP local est donc
  nécessaire (manuelle, ou UPnP sur un réseau simple). Ni UPnP ni le
  « vu » auto-appris ne remplacent un relais : NAT symmetric, CGNAT ou
  UPnP désactivé peuvent encore empêcher les autres pairs d’initier la
  connexion. Le « vu » annonce la bonne adresse, il n’ouvre rien.
- Le « vu » est porté par `HELLO_ACK` (après la clé publique) et par
  `PONG` (suffixe), toujours dans une enveloppe signée : c’est
  l’adresse source vue par le pair émetteur. Un suffixe absent,
  invalide ou de plus de 48 octets est ignoré sans erreur.
- UPnP : le mapping est rafraîchi toutes les 10 minutes (recréé si
  la box a redémarré) ; si l’IP externe change, un WARN est loggé —
  pas de bascule à chaud, les fingerprints des pairs en cours
  casseraient, et l’endpoint UPnP reste verrouillé. Bail permanent,
  supprimé à l’arrêt.
- VPS en conteneur sans `--network host` : l’adresse source observée
  peut différer de l’endpoint public mappé (DNAT). `--network host`
  avec l’IP publique sur l’interface est le cas le plus simple.
