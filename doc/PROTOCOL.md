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

- **Livraison** : un datagramme MSG perdu ne sera pas renvoyé automatiquement.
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

Le code actuel fait déjà :

- un enregistrement local avant l'envoi ;
- un `MSG_ACK` contenant le checksum ;
- un dédoublonnage par checksum ;
- une reprise des messages non livrés après un **handshake**.

Mais il manque la retransmission périodique :

- `SendMsg` écrit le datagramme **une seule fois** ;
- si le MSG est perdu, le message reste `delivered = 0` ;
- si le MSG_ACK est perdu, l'expéditeur ne renvoie pas le message ;
- `resendPending` n'est appelé qu'après un HELLO/HELLO_ACK, pas pendant une
  connexion stable ;
- `Seq` vaut actuellement `0` et l'affichage se fait par date de réception,
  pas par ordre d'envoi.

Conséquence : un message peut rester indéfiniment avec une pastille rouge sans
être retenté. Le ACK existe, mais sans timer il n'apporte pas de garantie de
livraison.

## Évolution recommandée

Garder UDP et ajouter une petite couche de fiabilité applicative :

1. armer un retry pour chaque message non acquitté ;
2. utiliser un backoff simple (par exemple 2 s, 4 s, 8 s, 3 à 5 essais) ;
3. arrêter au `MSG_ACK` ;
4. limiter les messages en vol par pair (par exemple 4) pour éviter les
   rafales ;
5. conserver la pastille rouge et exposer un état d'échec après la dernière
   tentative ;
6. ajouter un numéro de séquence par pair si l'ordre doit être garanti.

C'est peu de code, cela reste compatible avec le format binaire actuel et cela
corrige le vrai point faible sans perdre le hole punching UDP.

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
Ce n'est pas un choix suffisant, à lui seul, pour garantir la livraison des
messages. La priorité n'est donc pas de passer à TCP, mais d'ajouter un retry
borné avec backoff et, si nécessaire, une séquence par pair.

TCP devient préférable si la livraison fiable prime et que la connectivité
directe est assurée ou relayée. QUIC devient préférable si la fiabilité,
l'ordre et le chiffrement doivent être fournis par le transport sans
abandonner UDP.
