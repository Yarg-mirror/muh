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
- **Pas de blocage en tête de file** : la perte d'un petit datagramme ne bloque
  pas les messages suivants destinés à d'autres pairs.
- **Messages courts** : une enveloppe tient dans 1252 octets, compatible avec
  un MTU IPv6 de 1300. Le format applicatif est déjà borné.

TCP n’a pas été écarté pour ses performances — 200 connexions seraient
triviales — mais parce que la connectivité directe entre pairs derrière
NAT y est plus difficile, et parce que le projet privilégie un transport
sans état par pair. UPnP ne change pas ce choix : la redirection est
nécessaire en UDP comme en TCP, et TCP ne corrigerait pas ses échecs ;
UDP garde en revanche le hole punching quand UPnP échoue.

## Comparaison TCP / UDP

| Critère | UDP | TCP | Conséquence pour uchat |
|---|---|---|---|
| Traversée de NAT | Bonne avec hole punching | Ouverture simultanée rarement supportée | Avantage décisif pour UDP |
| UPnP | Nécessaire pour l'inbound | Nécessaire aussi | Problème indépendant du protocole |
| État par pair | Aucun socket dédié | Une connexion par pair | UDP simplifie le mesh, mais 200 TCP restent raisonnables |
| Pertes | Aucune retransmission intégrée | Retransmission automatique | UDP doit gérer les pertes dans l'application |
| Ordre | Non garanti | Garanti | UDP peut afficher les messages dans le désordre |
| Blocage en tête de file | Aucun | Oui sur un flux | Peu gênant pour du chat court |
| Congestion | À gérer par l'application | Contrôle intégré | UDP peut saturer si l'envoi n'est pas limité |
| MTU | Enveloppe limitée | Flux sans limite applicative | Le format actuel est déjà adapté |
| Maintien NAT | PING périodique | Keepalive applicatif aussi nécessaire | UDP n'évite pas complètement les connexions continues |
| Sécurité | Spoofing source plus simple | Handshake plus difficile à usurper | Les enveloppes sont signées Ed25519 ; le chiffrement reste à faire |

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
- **Authenticité** : chaque enveloppe est
  signée Ed25519 et vérifiée avec la clé apprise du pair ; un attaquant
  sans la clé privée ne peut pas forger un message valide, même en
  usurpant la source UDP. Restent : l'usurpation au tout premier contact
  (TOFU, avant qu'une clé soit apprise) et le rejeu d'une enveloppe
  signée capturée. Le contenu reste en clair (pas de chiffrement).

## Handshake et échange de pairs

Le format des payloads `HELLO`/`HELLO_ACK` est dans
[`FORMAT.md`](FORMAT.md) (`[mode][name_len][peer_count][name][pubkey]`, mode
`headless` avec `-headless`, `node` sinon) ; la clé publique annoncée
est dans le payload, les `sender_id`/`recipient_id` du header sont des
fingerprints d'endpoints informatifs, jamais contrôlés. Chaque nœud
apprend nom, mode, nombre de pairs
et clé publique Ed25519 de l'autre (vérifiée par la signature du HELLO,
premier usage puis épinglée : une autre clé pour le même endpoint est
rejetée). Le `HELLO_ACK` et le `PONG` portent en suffixe le « vu »
(`ip:port` source observé par l’émetteur, ≤48 octets, signé) : un « vu »
public y est adopté en mémoire comme endpoint annoncé (UPnP verrouillé
excepté), jamais écrit en config.

- Seul un `HELLO` signé peut ajouter un pair inconnu ; toute autre
  enveloppe signée d’un émetteur sans clé apprise reçoit un `REJECT`
  signé (`unknown_peer`) qui déclenche son `HELLO`, et une enveloppe non
  signée est droppée sans réponse. Un
  `REJECT` reçu d’un pair connu déclenche un nouveau `HELLO`, au plus
  une fois par seconde et par pair. Un nœud plein (**200 pairs**)
  répond `REJECT` (`full`) et le demandeur retire l’entrée pending
  sans réessayer.
- Après chaque `PONG`, si le répondeur annonce strictement moins de
  pairs que nous, on lui envoie `PEERS` : jusqu’à **50** adresses de
  pairs connectés, triées par `peer_count` décroissant. Le récepteur
  ignore les adresses connues, envoie un `HELLO` aux nouvelles et
  répond `PEERS_ACK` (liste triée croissant, sans réponse ensuite).
  Les pairs pending ne sont jamais annoncés ; un pair annonçant 200 ne
  reçoit ni `PEERS` ni `PEERS_ACK`.
- En complément, `PEERS_LAN` partage les **candidats LAN** des pairs
  connectés (adresses IPv4 privées annoncées dans le suffixe du
  `HELLO`, voir `FORMAT.md`) : un nœud ne les relaie qu’entre pairs vus
  avec la même IP publique observée — ou déjà joints en LAN —, et le
  récepteur compose le candidat partageant le plus long préfixe commun
  avec ses interfaces en premier, l’adresse publique en dernier. Deux
  pairs derrière le même routeur se rejoignent ainsi en direct, sans
  hairpin NAT ; le link-local n’est jamais annoncé.

## Recherche d'un pair par fingerprint
Quand un fingerprint manque à l'annuaire local, `SEARCH_PEER` est envoyé
aux pairs connectés annonçant le plus de pairs : 3 par tour, 3 tours,
9 pairs distincts au plus (18 paquets avec les réponses). Un
`SEARCH_PEER_ACK` vide signifie « inconnu » et déclenche le tour
suivant ; un endpoint hint déclenche un `HELLO` de vérification, la clé
épinglée sur cet endpoint devant correspondre au fingerprint cherché.
Une seule recherche en vol par fingerprint ; un `PeerLearned` du
fingerprint cherché clôt la recherche.

## Vivacité

Vérifiée toutes les secondes. Un pair sans enveloppe valide depuis un
intervalle de ping reçoit un `PING` ; au-delà de **3 intervalles**
sans activité, il est retiré et oublié. Seuls les pairs ayant terminé
le handshake sont listés : une adresse de `-bootstrap` ou du
formulaire reste invisible et reçoit un `HELLO` de rappel toutes les
2 secondes, jusqu’à 3 tentatives (retrait en moins de 10 secondes).
Toute enveloppe valide d’un pair connu rafraîchit son échéance ; un
pair retiré qui reparle est d’abord refusé (`REJECT`), ce qui le pousse
à refaire un `HELLO`. Le premier `PING` d’une période de silence est
décalé d’un jitter aléatoire (5 secondes maximum).

Arrêt propre : avant de fermer son socket UDP, un nœud envoie un
`GOODBYE` horodaté (voir [`FORMAT.md`](FORMAT.md)) à **tous** ses pairs
connectés — sans le plafond de 50 des échanges `PEERS`, donc jusqu’à
200 — et le récepteur retire l’émetteur immédiatement au lieu
d’attendre 3 intervalles, à condition que le timestamp soit à
±2 minutes de son horloge : hors fenêtre, le `GOODBYE` est ignoré
(anti-rejeu d’un datagramme signé capturé) et le timeout s’applique.
Sans accusé ni retransmission : perte du datagramme, crash ou kill
brutal retombent sur ce même timeout.

## Acceptation mutuelle des contacts

Un contact ajouté manuellement (`candidate`) ne devient de confiance
qu’après un échange signé : `CONTACT_OFFER` (nonce, clé, nom annoncé)
à l’initiative de l’ajouteur : envoyée dès l’ajout si le
pair est connecté, sinon au premier handshake suivant.
Décision locale du destinataire
(`incoming`, boutons Accepter/Refuser dans l’UI ; le refus passe
la ligne en `refused`, persistée avec le nonce de l’offre refusée :
un rejeu de la même offre reste refusé sans re-proposer, une offre
avec un nonce frais re-propose en `incoming`, et l’UI liste les
contact refusés avec annulation du refus qui supprime la ligne),
puis `CONTACT_OFFER_ACK` signé reprenant le
nonce. Les deux côtés convergent en `accepted` ; le nonce stocké est
effacé dès l’acceptation.

Un pair `headless` ne gère pas les contacts : aucun store
contact chez lui (offres reçues ignorées, aucune émise), et
l’émetteur supprime sa ligne `candidate`/`outgoing` vers un
tel pair dès que son mode est connu, au lieu d’émettre.
S’ajouter soi-même est ignoré silencieusement (ligne
supprimée, aucune offre). Détails des payloads dans
[`FORMAT.md`](FORMAT.md).

## Admission des messages

L'identité de l'expéditeur d'un `MSG` est la clé apprise au handshake,
jamais les `sender_id`/`recipient_id` informatifs de l'en-tête. Le
message n'est stocké et acquitté que selon l'état du contact
expéditeur :

- `accepted` : stocké, acquitté et lisible ;
- tout autre état, ou aucune ligne : le premier `MSG` crée la ligne
  `incoming`, puis le message est stocké et acquitté en **limbo** —
  illisible dans le chat principal — dans la limite de 3 messages
  limbo par clé d'expéditeur ; au-delà, drop sans stockage ni
  `MSG_ACK` ;
- l'acceptation du contact rend ses messages limbo lisibles ; le
  refus passe le contact en `refused` (persisté) et purge ses
  messages limbo ;
- un serveur sans store de messages répond `REJECT` code 2
  (`unknown_sender`) au lieu d'acquitter ;
- un destinataire qui a refusé une demande de contact répond
  `REJECT` code 3 (`contact_refused`) quand le demandeur renvoie
  l’offre refusée avec le même nonce ; à la réception, le demandeur
  supprime sa ligne `outgoing` en silence (aucun état refusé affiché
  de son côté) et cesse de renvoyer l’offre.

Symétriquement à l'émission : aucun `MSG` n'est envoyé vers un pair
sans ligne contact locale pour sa clé (tout état accepté, échec
local immédiat sans émission), et un service sans store refuse toute
émission. À la réception d'un `REJECT` code 2, les envois en attente
vers ce pair passent en `failed` définitif — aucun retry, aucun
`HELLO` de reconnexion.

Les messages limbo ne sont ni publiés sur le flux d'événements ni
rejoués après un handshake. Ils ne sont lisibles que par la lecture
dédiée `MessagesLimboBySender`, exposée en
`GET /api/v1/contact/{id}/limbo-messages` pour la section
« Demandes » de `/contacts.html`.

## Changement de nom

Un nœud peut changer son nom à chaud (API `POST /api/v1/name`,
champ dédié dans la sidebar). Le nouveau nom est diffusé par
`CHANGENAME` aux contacts `accepted` connectés au moment du
renommage ; chaque récepteur `accepted` met à jour le nom stocké
du contact et répond `CHANGENAME_ACK` en best-effort avec son
propre nom, qui suit la même règle des deux côtés. Les contacts
absents convergent au prochain handshake : le nom annoncé dans
`HELLO`/`HELLO_ACK` est persisté sur la ligne contact dès
l'apprentissage du pair. L'affichage garde la priorité au
`nickname` local s'il est défini — le renommage met `name` à
jour en dessous sans changer l'étiquette tant que le surnom
existe ; le retirer révèle le dernier nom annoncé. Le nom ainsi
reçu ne sert jamais à admettre un message.

## Identité utilisateur — binding `USER_BINDING`

Le nœud porte une identité **transport** éphémère (clé Ed25519 générée
au démarrage, jamais stockée) et une identité **utilisateur** durable
(clé Ed25519 chiffrée au repos, déverrouillée par passphrase). Le
`HELLO` reste au format 4 octets actuel : il n'annonce **aucune** clé
utilisateur. Verrouillé, le nœud n'annonce rien de son identité
utilisateur.

L'association transport ↔ utilisateur est prouvée par l'enveloppe
dédiée `USER_BINDING` (type suivant `CHANGENAME_ACK`, voir
[`FORMAT.md`](FORMAT.md)). Payload :

`[userPub 32][transportPub 32][userSig 64]`

- `userSig` est signée par la clé utilisateur sur le domaine
  `uchat-user-binding-v1 || userPub || transportPub`
  (`envelope.UserBindingMessage`).
- Le trailer de signature de l'enveloppe est vérifié **avec le
  `transportPub` du payload** (aucune clé apprise requise) : le binding
  est auto-authentifiant et admis depuis une adresse inconnue, avant
  tout `HELLO`. Un payload invalide (taille ≠ 128, signature
  d'enveloppe ou `userSig` fausse) est ignoré sans créer d'état.
- Un binding valide **établit ou déplace** la route utilisateur :
  l'indexation directory du fingerprint utilisateur se fait uniquement
  au binding, jamais à une annonce. Elle se retire à la déconnexion, à
  la rotation ou à la déposition.
- **Mono-session v1** : un seul endpoint routable par identité
  utilisateur. Un nouveau binding valide pour le même fingerprint délie
  (`userPubKey = nil`) l'ancien endpoint et retire son index
  utilisateur ; l'ancien pair reste connecté pour le gossip mais n'est
  plus routable comme utilisateur.
- **Rotation transport** : un binding valide portant une nouvelle clé
  transport pour le même endpoint (ou un autre) remplace l'ancienne et
  retire son fingerprint transport du directory. Le TOFU du `HELLO`
  reste inchangé : un `HELLO` seul avec une clé changée est toujours
  rejeté.
- **Cycle de vie possédé par le mesh** : à `SetUserIdentity`
  (déverrouillage), le binding est diffusé aux pairs connectés ; il est
  envoyé au handshake (`finishHandshake`) et avec chaque `HELLO`
  sortant (après redémarrage, le pair rejette le `HELLO` par TOFU et
  le binding reste indispensable). UDP best-effort, renvoyé au
  handshake suivant après perte.
- Les contacts et les messages sont indexés par fingerprint
  **utilisateur** ; le mapping fingerprint utilisateur → endpoint
  éphémère est une donnée de session (directory du mesh).
- Un nœud verrouillé refuse les `MSG` avec `REJECT` (`code 4`,
  `user_unauthenticated`) : l'expéditeur conserve le message en
  `pending` (retryable, jamais `failed`).

## Fiabilité actuelle

Le transport reste best-effort, mais l'application ajoute un retry borné :

- enregistrement local avant l'envoi ;
- `MSG_ACK` contenant le checksum ;
- dédoublonnage applicatif par checksum ;
- reprise des messages non livrés après un **handshake** ;
- retry en mémoire, indexé par checksum, avec le datagramme brut et l'adresse ;
- délais de 2 s, 4 s puis 8 s, limités à trois retransmissions ;
- un `MSG_ACK` supprime immédiatement l'entrée de retry ;
- après la dernière tentative et un délai de grâce, le statut `failed`
  est persisté et un événement `message_failed` est publié ;
- un ACK tardif repasse le message au statut `delivered`.

Stockage associé : un fichier SQLite par instance
(`uchat_<port>.db` par défaut, WAL, `synchronous=NORMAL`,
`busy_timeout` 30 s) portant `sender`, `recipient`, `message`,
`checksum`, `raw_envelope`, `received_at`, `sent_at`, `status`
(`pending`, `delivered`, `failed` ou `quarantined`). Checksum non vide unique : une enveloppe déjà stockée est
ignorée, mais son `MSG_ACK` est quand même renvoyé. Une base existante
migre `timestamp` vers `received_at` et ajoute les colonnes manquantes.

L'interface affiche :

- **orange** : retry en cours ;
- **rouge** : retry abandonné (statut `failed`) ;
- **vert** : message livré.

Un message échoué garde le statut `failed`, mais il est exclu de la reprise
automatique après handshake : il reste rouge jusqu'à un ACK tardif ou un
nouvel envoi explicite.

## Limites restantes

- `Seq` est un compteur d'émission par destinataire, strictement croissant
  et réamorcé depuis la base au démarrage ; l'ordre d'affichage suit
  `(sender, seq)` avec `received_at` en départage.
- L'état de retry n'est pas persisté au redémarrage : la base conserve
  seulement le statut du message et l'enveloppe brute. Un handshake rejoue les
  messages `pending`.
- Il n'y a pas encore de fenêtre par pair : un pair très sollicité peut
  recevoir plusieurs retries rapprochés.
- Pas de NACK : un trou de séquence ne déclenche pas de renvoi ciblé.
- Pas de chiffrement : les messages sont signés mais en clair. Pas de
  protection anti-rejeu au-delà du dédoublonnage par checksum.

Prochaines étapes possibles : fenêtre de messages en vol, puis
éventuellement QUIC si l'ordre et le chiffrement doivent être
fournis par le transport.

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

UDP est un bon choix pour le transport, le NAT traversal et le mesh
sans état ; le retry borné couvre perte et ACK perdu sans sacrifier le
hole punching. Pas une garantie de livraison pour autant : retries
bornés, ordre non garanti. TCP devient préférable si fiabilité et
ordre priment (pairs joignables ou relayés) ; QUIC si fiabilité, ordre
et chiffrement doivent venir du transport sans abandonner UDP.
