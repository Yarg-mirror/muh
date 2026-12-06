# Démarrage et sélection de l'endpoint

Ce document décrit l'ordre réel de démarrage et la priorité entre
`-advertise`, UPnP et `-stun`.

## Priorité

```text
-advertise  >  UPnP  >  -stun  >  local endpoint
```

- `-advertise` est prioritaire et empêche toute tentative UPnP/STUN.
- UPnP n'est tenté que si `-upnp` est actif (par défaut) et qu'aucun advertise
  n'est fourni.
- Si UPnP échoue, `-stun` est tenté.
- Sans aucun endpoint découvert, le nœud utilise son endpoint local.

Le VPS doit être démarré avant les clients qui l'utilisent comme observateur
`-stun`. Il n'a pas besoin d'un flag spécial : tous les nœuds répondent à
`ENDPOINT_QUERY`.

## Séquence

```mermaid
sequenceDiagram
    autonumber
    participant L as Local node
    participant B as Router / IGD
    participant V as uchat VPS<br/>--network host<br/>-advertise IP:PORT

    Note over V: VPS startup
    V->>V: listen on public UDP
    V->>V: SetAdvertise(public IP:port)
    Note over V: -advertise takes priority<br/>UPnP and STUN ignored
    V->>V: Serve() and answer ENDPOINT_QUERY

    Note over L: Local node startup
    L->>L: listen on local UDP

    alt -advertise provided
        L->>L: SetAdvertise(IP:PORT)
    else UPnP enabled
        L->>B: SSDP M-SEARCH
        B-->>L: descriptor LOCATION
        L->>B: HTTP GET descriptor
        B-->>L: WANIPConnection / WANPPPConnection services
        L->>B: SOAP GetExternalIPAddress
        B-->>L: external IP
        L->>B: SOAP AddPortMapping UDP internal -> external
        B-->>L: mapping active
        alt public external IP
            L->>L: SetAdvertise(external IP:external port)
        else private IP, CGNAT or failure
            L->>L: UPnP skipped, fallback
        end
    end

    opt endpoint not set and -stun provided
        L->>V: ENDPOINT_QUERY(nonce) from main UDP socket
        Note over V: observes source IP:port
        V-->>L: ENDPOINT_REPLY(nonce, observed source IP:port)
        L->>L: SetAdvertise(observed endpoint)
    end

    Note over L: no advertise, successful UPnP or STUN<br/>local endpoint kept

    L->>V: bootstrap HELLO
    Note over L,V: sender_id and recipient_id<br/>use the selected endpoint
    V-->>L: HELLO_ACK
    V-->>L: initial PING
    L-->>V: PONG
    V-->>L: PEERS if peer count allows
    Note over L,V: handshake done, direct messages possible<br/>if the endpoint is reachable from other peers
```

## Remarques

- UPnP crée une redirection sur la box ; si la box est derrière un CGNAT,
  l'IP externe n'est pas publique et le mapping n'est pas utilisable depuis
  Internet.
- Pour être joignable par les autres pairs, une redirection manuelle du port
  UDP sur la box est nécessaire. Avec deux NAT, elle doit être faite sur les
  deux équipements. UPnP peut la créer automatiquement sur un réseau simple,
  mais ne se propage pas d'un routeur à l'autre.
- `-stun` est une découverte native uchat, pas le protocole STUN standard.
  Le VPS répond avec l'adresse source qu'il observe.
- La découverte est effectuée une seule fois au démarrage ; elle n'est pas
  rafraîchie si le mapping NAT change en cours d'exécution.
- Un VPS en conteneur sans `--network host` doit utiliser `-advertise` ou une
  découverte compatible avec son DNAT. Le mode `--network host` avec l'IP
  publique directement sur l'interface est le cas le plus simple.
- UPnP et STUN ne remplacent pas un relais : un NAT symmetric, un CGNAT ou un
  UPnP désactivé peut encore empêcher les autres pairs d'initier la connexion.
