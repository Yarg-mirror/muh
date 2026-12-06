# Démarrage et sélection de l'endpoint

Ce document décrit l'ordre réel de démarrage et la priorité entre
`-advertise`, UPnP et `-stun`.

## Priorité

```text
-advertise  >  UPnP  >  -stun  >  endpoint local
```

- `-advertise` est prioritaire et empêche toute tentative UPnP/STUN.
- UPnP n'est tenté que si `-upnp` est actif (par défaut) et qu'aucun
  advertise n'est fourni.
- Si UPnP échoue, `-stun` est tenté.
- Sans aucun endpoint découvert, le nœud utilise son endpoint local.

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
    V->>V: listen UDP public
    V->>V: SetAdvertise(IP publique:port)
    Note over V: -advertise prioritaire<br/>UPnP et STUN ignorés
    V->>V: Serve() et réponses ENDPOINT_QUERY

    Note over L: Démarrage du nœud local
    L->>L: listen UDP local

    alt -advertise fourni
        L->>L: SetAdvertise(IP:PORT)
    else UPnP actif
        L->>B: SSDP M-SEARCH
        B-->>L: LOCATION du descripteur
        L->>B: HTTP GET descripteur
        B-->>L: services WANIPConnection / WANPPPConnection
        L->>B: SOAP GetExternalIPAddress
        B-->>L: IP externe
        L->>B: SOAP AddPortMapping UDP interne -> externe
        B-->>L: mapping actif
        alt IP externe publique
            L->>L: SetAdvertise(IP externe:port externe)
        else IP privée, CGNAT ou échec
            L->>L: UPnP ignoré, fallback
        end
    end

    opt endpoint non défini et -stun fourni
        L->>V: ENDPOINT_QUERY(nonce) depuis le socket UDP principal
        Note over V: observe l'IP:port source du paquet
        V-->>L: ENDPOINT_REPLY(nonce, IP:port source observé)
        L->>L: SetAdvertise(endpoint observé)
    end

    Note over L: sans advertise, UPnP ou STUN réussi<br/>endpoint local conservé

    L->>V: HELLO de bootstrap
    Note over L,V: sender_id et recipient_id<br/>utilisent l'endpoint sélectionné
    V-->>L: HELLO_ACK
    V-->>L: PING initial
    L-->>V: PONG
    V-->>L: PEERS si le nombre de pairs le permet
    Note over L,V: handshake terminé, messages directs possibles<br/>si l'endpoint est joignable depuis les autres pairs
```

## Remarques

- UPnP crée une redirection sur la box ; si la box est derrière un CGNAT,
  l'IP externe n'est pas publique et le mapping n'est pas utilisable depuis
  Internet.
- `-stun` est une découverte native uchat, pas le protocole STUN standard.
  Le VPS répond avec l'adresse source qu'il observe.
- La découverte est effectuée une seule fois au démarrage ; elle n'est pas
  rafraîchie si la mapping NAT change en cours d'exécution.
- Un VPS en conteneur sans `--network host` doit utiliser `-advertise` ou une
  découverte compatible avec son DNAT. Le mode `--network host` avec l'IP
  publique directement sur l'interface est le cas le plus simple.
- UPnP et STUN ne remplacent pas un relais : un NAT symmetric, un CGNAT ou un
  UPnP désactivé peut encore empêcher les autres pairs d'initier la connexion.
