# Protocole : pourquoi UDP

Ce document explique le choix du transport UDP et ses compromis. Le format
binaire est décrit dans [`FORMAT.md`](FORMAT.md), et la sélection de
l'endpoint dans [`STARTUP.md`](STARTUP.md).

## Décision

UDP a été choisi pour le transport P2P pour quatre raisons principales :

- **Un seul socket et un seul port** : les pairs sont une entrée dans une map,
  pas une connexion avec son propre état, son buffer et son cycle de vie.
- **Traversée de NAT** : le hole punching UDP fonctionne sur la majorité des
  NAT, alors que l'ouverture simultanée TCP est mal supportée. C'est le
  véritable avantage d'UDP pour un mesh P2P.
- **Pas de head-of-line blocking** : la perte d'un petit datagramme ne bloque
  pas les messages suivants destinés à d'autres pairs.
- **Messages courts** : une enveloppe tient dans 1252 octets, compatible avec
  un MTU IPv6 de 1300. Le format applicatif est déjà borné.

TCP n'a pas été écarté pour des raisons de performances : 200 connexions TCP
seraient triviales. Il a été écarté parce que la connectivité directe entre
pairs derrière NAT est plus difficile, et parce que le projet privilégie un
transport sans état par pair.

UPnP ne change pas ce choix : une redirection de port est nécessaire pour le
trafic entrant avec UDP comme avec TCP. Les échecs UPnP ne sont pas causés par
UDP, et TCP ne les corrigerait pas. UDP garde en revanche une chance de
fonctionner par hole punching quand UPnP échoue.

## Comparaison TCP / UDP

| Critère | UDP | TCP | Conséquence pour uchat |
|---|---|---|---|
| Traversée de NAT | Bonne avec hole punching | Ouverture simultanée rarement supportée | Avantage décisif pour UDP |
| UPnP | Nécessaire pour l'inbound | Nécessaire aussi | Problème indépendant du protocole |
| État par pair | Aucun socket dédié | Une connexion par pair | UDP simplifie le mesh, mais 200 TCP restent raisonnables |
| Pertes | Aucune retransmission intégrée | Retransmission automatique | UDP doit gérer les pertes dans l'application |
| Ordre | Non garanti | Garanti | UDP peut afficher les messages dans le désordre |
| Head-of-line blocking | Aucun | Oui sur un flux | Peu gênant pour du chat court |
| Congestion | À gérer par l'application | Contrôle intégré | UDP peut saturer si l'envoi n'est pas limité |
| MTU | Enveloppe limitée | Flux sans limite applicative | Le format actuel est déjà adapté |
| Maintien NAT | PING périodique | Keepalive applicatif aussi nécessaire | UDP n'évite pas complètement les connexions continues |
| Sécurité | Spoofing source plus simple | Handshake plus difficile à usurper | Le checksum n'est pas une authentification ; les deux ont besoin de chiffrement |

Le PING par défaut est de **25 secondes** (minimum 15 secondes). Il sert à la
fois à la vivacité, au RTT et au maintien des mappings NAT. Un mapping UDP
reste un état dans le routeur : UDP supprime les connexions applicatives, pas
toutes les connexions réseau.

## Ce que UDP ne garantit pas

- **Livraison** : UDP ne garantit pas la livraison ; l'application retente
  trois fois puis abandonne.
- **Ordre** : deux messages peuvent arriver inversés.
- **Déduplication réseau** : le dédoublonnage applicatif existe par checksum,
  mais le réseau peut dupliquer un paquet.
- **Congestion** : aucun contrôle de débit intégré ; il faut limiter les
  messages en vol.
- **Authenticité** : le checksum SHA-256 détecte une corruption, pas une
  usurpation. Un attaquant capable de forger une source UDP peut injecter un
  message structurellement valide. TCP réduit l'usurpation hors chemin, mais ne
  remplace pas une authentification cryptographique.

## Fiabilité actuelle

Le transport reste best-effort, mais l'application ajoute un retry borné :

- enregistrement local avant l'envoi ;
- `MSG_ACK` contenant le checksum ;
- dédoublonnage applicatif par checksum ;
- reprise des messages non livrés après un **handshake** ;
- retry en mémoire, indexé par checksum, avec le datagramme brut et l'adresse ;
- délais de 2 s, 4 s puis 8 s, limités à trois retransmissions ;
- un `MSG_ACK` supprime immédiatement l'entrée de retry ;
- après la dernière tentative et un délai de grâce, `failed = 1` est persisté
  et un événement `message_failed` est publié ;
- un ACK tardif remet `failed = 0` et le message repasse à `delivered = 1`.

L'interface affiche :

- **orange** : retry en cours ;
- **rouge** : retry abandonné (`failed = true`) ;
- **vert** : message livré.

Un message échoué reste `delivered = 0`, mais il est exclu de la reprise
automatique après handshake : il reste rouge jusqu'à un ACK tardif ou un
nouvel envoi explicite.

## Limites restantes

- `Seq` vaut toujours `0` ; l'ordre d'affichage reste basé sur `received_at`.
- L'état de retry n'est pas persisté au redémarrage : la base conserve
  seulement `delivered`, `failed` et l'enveloppe brute. Un handshake rejoue les
  messages non livrés et non échoués.
- Il n'y a pas encore de fenêtre par pair : un pair très sollicité peut
  recevoir plusieurs retries rapprochés.
- Pas de NACK : un trou de séquence ne déclenche pas de renvoi ciblé.
- Pas d'authentification cryptographique : le checksum ne protège pas contre
  l'usurpation.

Prochaines étapes possibles : séquence par pair et colonne `seq`, fenêtre de
messages en vol, puis éventuellement QUIC si l'ordre et le chiffrement doivent
être fournis par le transport.

## Alternatives

- **TCP** : plus simple pour la fiabilité et l'ordre, avec un framing de flux
  et une connexion par pair. Pertinent si les pairs sont joignables
  directement ou via un relais, moins pertinent pour un mesh derrière NAT.
- **QUIC** : fiable, ordonné, chiffré et avec contrôle de congestion, tout en
  restant sur UDP. C'est le compromis moderne, mais il ajoute une dépendance
  et plus de complexité.
- **UDP + TCP hybride** : UDP pour la découverte et la présence, TCP pour les
  messages. Plus complexe (deux ports, deux chemins UPnP) et probablement
  inutile pour le volume actuel.

## Verdict

UDP est un bon choix pour le transport, le NAT traversal et le mesh sans état.
Le retry borné couvre maintenant la perte et l'ACK perdu sans sacrifier le hole
punching UDP. Ce n'est toujours pas une garantie de livraison : les retries
sont bornés et l'ordre n'est pas garanti.

TCP devient préférable si la livraison fiable et l'ordre priment, avec des
pairs joignables ou relayés. QUIC devient préférable si fiabilité, ordre et
chiffrement doivent être fournis par le transport sans abandonner UDP.
