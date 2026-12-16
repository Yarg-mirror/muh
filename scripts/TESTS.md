# TESTS.md — Jeu de 150 tests multi-nœuds uchat

Chaque ligne pointe vers son script (`scripts/tests/...`). Vue regroupée : `TESTS_SCRIPTS.md`.

Tests d'intégration (plusieurs nœuds réels sur UDP 34560–34569, ports web 34580–34589)
visant le comportement observable : API HTTP, échanges UDP, base SQLite, logs, SSE.
Chaque test est faisable via l'API web/API-only, les logs ou la base ; les tests
« protocole » utilisent des paquets UDP forgés (comme le harness du 2026-12-16).

Conventions :
- **nœud web** (`-web-port`, UI), **api-only** (`-api-only`), **headless** (`-headless`, sans store).
- **lié** = pair ayant reçu un `USER_BINDING` valide (`PeerInfo.UserID` non vide).
- Codes HTTP : 200 OK, 400, 404, 405, 409, 429, 500, 503.
- `POST` mutations : `Content-Type: application/json` obligatoire.

## A. Démarrage, modes, configuration (1–14)

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 1 | Démarrage nœud web verrouillé | lancer `-port -web-port -db` | `GET /api/v1/unlock` → 200 `{"has_identity":false}` `scripts/tests/test_A_modes_config.py` |
| 2 | Démarrage api-only verrouillé | `-api-only` | idem ; `GET /` → 200 page unlock `scripts/tests/test_A_modes_config.py` |
| 3 | Démarrage headless | `-headless` | pas de port web ; HELLO/PING actifs `scripts/tests/test_A_modes_config.py` |
| 4 | Config par défaut | lancer sans flags | UDP 34560, web 8080, `uchat_34560.db` `scripts/tests/test_A_modes_config.py` |
| 5 | Config fichier `config.json` | `-config` avec `port`, `web-port`, `name`, `headless`, `api-only` | valeurs appliquées `scripts/tests/test_A_modes_config.py` |
| 6 | Variable d'environnement | `UCHAT_IDENTITY_FILE` / `UCHAT_DB` | prises en compte `scripts/tests/test_A_modes_config.py` |
| 7 | Flag `-db` explicite | base dans un autre dossier | fichier créé là `scripts/tests/test_A_modes_config.py` |
| 8 | Flag `-identity-file` création | unlock → fichier créé en `0600` | fichier existe, perms 0600 `scripts/tests/test_A_modes_config.py` |
| 9 | Rechargement fichier externe après redémarrage | arrêt + relance même fichier | `has_identity` true, unlock OK, même fingerprint `scripts/tests/test_A_modes_config.py` |
| 10 | Précédence base > fichier | ligne base + fichier divergents | la passphrase de la base déverrouille, le fichier est ignoré `scripts/tests/test_A_modes_config.py` |
| 11 | Aucune double écriture | création en mode fichier | table `identity` vide `scripts/tests/test_A_modes_config.py` |
| 12 | `-name` invalide > 16 octets | `-name` 17+ | démarrage refusé (même `ValidateName`) `scripts/tests/test_A_modes_config.py` |
| 13 | Port déjà utilisé | deux nœuds même port | le second échoue proprement (log d'erreur, exit) `scripts/tests/test_A_modes_config.py` |
| 14 | `-upnp=false` / `-upnp-external-port 0` | mode sans UPnP | démarrage normal `scripts/tests/test_A_modes_config.py` |

## B. Déverrouillage, identité utilisateur (15–30)

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 15 | Création avec passphrase | `POST /api/v1/unlock {"passphrase":"x"}` | 200 `{"status":"unlocked"}` `scripts/tests/test_A_unlock_identity.py` |
| 16 | Création no_passphrase | `{"no_passphrase":true}` | 200, 2e démarrage auto-déverrouillé `scripts/tests/test_A_unlock_identity.py` |
| 17 | Auto-unlock `iterations==0` au redémarrage | arrêt + relance | `GET /api/v1/unlock` → `has_identity:true`, `GET /api/v1/identity` → 200 `scripts/tests/test_A_unlock_identity.py` |
| 18 | Passphrase vide sans opt-in | `{"passphrase":""}` sur base vide | 400 `scripts/tests/test_A_unlock_identity.py` |
| 19 | Passphrase vide sur ligne existante | `{"passphrase":""}` | 400 `scripts/tests/test_A_unlock_identity.py` |
| 20 | `no_passphrase` sur ligne existante | `{"no_passphrase":true}` | 409 `scripts/tests/test_A_unlock_identity.py` |
| 21 | Mauvaise passphrase | mauvaise passphrase | 400 générique `scripts/tests/test_A_unlock_identity.py` |
| 22 | 3 mauvaises passphrases | 3 essais espacés | processus s'arrête après le 3e `scripts/tests/test_A_unlock_identity.py` |
| 23 | Trop tôt | 2 tentatives < 1 s | 429 `scripts/tests/test_A_unlock_identity.py` |
| 24 | Déjà déverrouillé | `POST /unlock` une 2e fois | 409 `scripts/tests/test_A_unlock_identity.py` |
| 25 | Méthode invalide `DELETE /unlock` | | 405 `scripts/tests/test_A_unlock_identity.py` |
| 26 | `GET /api/v1/identity` verrouillé | | 503 `scripts/tests/test_A_unlock_identity.py` |
| 27 | `GET /api/v1/identity` déverrouillé | | 200 `{"pubkey","fingerprint"}` `scripts/tests/test_A_unlock_identity.py` |
| 28 | Fingerprint = SHA-256(pubkey)[:16] hex | comparer calcul | identique `scripts/tests/test_A_unlock_identity.py` |
| 29 | `GET /api/v1/unlock` a bien `has_identity` (oui si ligne stockée) | après redémarrage verrouillé | `true` `scripts/tests/test_A_unlock_identity.py` |
| 30 | Ligne corrompue (checksum ≠ clé dérivée) | édition base | erreur explicite, pas d'arrêt `scripts/tests/test_B_sqlite_crypto.py` |

## C. Portail verrouillé / HTTP (31–45)

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 31 | `GET /` verrouillé (web) | | 200 page unlock `scripts/tests/test_C_locked_portal.py` |
| 32 | `HEAD /` verrouillé | | 200 `scripts/tests/test_C_locked_portal.py` |
| 33 | `GET /api/v1/peers` verrouillé | | 503 JSON `scripts/tests/test_C_locked_portal.py` |
| 34 | `GET /api/v1/messages` verrouillé | | 503 JSON `scripts/tests/test_C_locked_portal.py` |
| 35 | `GET /api/v1/contacts` verrouillé | | 503 JSON `scripts/tests/test_C_locked_portal.py` |
| 36 | `GET /api/v1/identity` verrouillé | | 503 `scripts/tests/test_C_locked_portal.py` |
| 37 | Assets autorisés verrouillé | `/uchat.css`, `/uchat.js`, `/i18n.js`, `/unlock.js` | 200 `scripts/tests/test_C_locked_portal.py` |
| 38 | api-only verrouillé `GET /` | | 200 page unlock `scripts/tests/test_C_locked_portal.py` |
| 39 | api-only verrouillé `/api/v1/peers` | | 503 JSON `scripts/tests/test_C_locked_portal.py` |
| 40 | Autre chemin non API verrouillé | `/docs.html` | 503 texte `scripts/tests/test_C_locked_portal.py` |
| 41 | Déverrouillé : `GET /` web | | 200 UI `scripts/tests/test_C_locked_portal.py` |
| 42 | Déverrouillé : `GET /` api-only | | 404 `scripts/tests/test_C_locked_portal.py` |
| 43 | Mutations sans JSON content-type | `POST /api/v1/name` sans header | 415 `scripts/tests/test_A_modes_config.py` |
| 44 | JSON invalide | corps malformé, champ inconnu | 400 `scripts/tests/test_A_modes_config.py` |
| 45 | `GET /api/v1/unknown` | | 404 `scripts/tests/test_A_modes_config.py` |

## D. Mesh — handshake, découverte, paires (46–70)

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 46 | Bootstrap simple | B `-bootstrap A` | A et B se voient (PeerInfos) `scripts/tests/test_D_mesh_discovery.py` |
| 47 | Découverte transitive | A-B-C en chaîne | C apprend A via gossip PEERS `scripts/tests/test_D_mesh_discovery.py` |
| 48 | 10 nœuds convergent | 10 nœuds, bootstraps croisés | chaque nœud voit ≥ 8 pairs `scripts/tests/test_D_mesh_discovery.py` |
| 49 | `POST /api/v1/peer` connexion | ajouter `ip:port` | 200 `{"status":"added"}` `scripts/tests/test_D_mesh_discovery.py` |
| 50 | `POST /api/v1/peer` adresse invalide | `not-an-addr` | 400 `scripts/tests/test_D_mesh_discovery.py` |
| 51 | `POST /api/v1/peer` port hors bornes | `127.0.0.1:99999` | 400 `scripts/tests/test_D_mesh_discovery.py` |
| 52 | `POST /api/v1/peer` adresse vide | `""` | 400 `scripts/tests/test_D_mesh_discovery.py` |
| 53 | Reconnexion après arrêt | arrêt B, relance B | pair retrouvé `scripts/tests/test_D_mesh_discovery.py` |
| 54 | GOODBYE propre | SIGTERM B | A retire B des pairs `scripts/tests/test_D_mesh_discovery.py` |
| 55 | GOODBYE falsifié / rejoué | datagramme GOODBYE ancien | ignoré (fenêtre 2 min) `scripts/tests/test_D_mesh_discovery.py` |
| 56 | Liveness expirée | pair muet (SIGSTOP) | retiré après ~3 intervalles `scripts/tests/test_D_mesh_discovery.py` |
| 57 | Nom annoncé HELLO visible | PeerInfo.Name = nom | via `/api/v1/peers` `scripts/tests/test_D_mesh_discovery.py` |
| 58 | Nom > 16 octets refusé | HELLO forgé | ignoré `scripts/tests/test_D_mesh_discovery.py` |
| 59 | Paquet > 1252 octets | UDP forgé | ignoré, pas de crash `scripts/tests/test_D_mesh_discovery.py` |
| 60 | Paquet tronqué | UDP forge 3 octets | ignoré `scripts/tests/test_D_mesh_discovery.py` |
| 61 | Type d'enveloppe inconnu | UDP forge type 200 | ignoré `scripts/tests/test_D_mesh_discovery.py` |
| 62 | Non-HELLO depuis inconnu | MSG d'une adresse inconnue | REJECT unknown_peer `scripts/tests/test_D_mesh_discovery.py` |
| 63 | MSG sans signature | enveloppe unsigned | rejeté/ignoré `scripts/tests/test_D_mesh_discovery.py` |
| 64 | Signature invalide | sig altérée | ignoré `scripts/tests/test_D_mesh_discovery.py` |
| 65 | REJECT inconnu ignoré | REJECT d'un inconnu | pas de boucle `scripts/tests/test_D_mesh_discovery.py` |
| 66 | Limite de pairs | > MaxPeers (200) | REJECT full `scripts/tests/test_D_mesh_discovery.py` |
| 67 | Pair plein mais connu | pair existant à la limite | encore accepté `scripts/tests/test_D_mesh_discovery.py` |
| 68 | PEERS/PEERS_ACK échangés | log | listes reçues `scripts/tests/test_D_mesh_discovery.py` |
| 69 | PEERS_LAN / candidats LAN | 2 nœuds même machine | candidats échangés `scripts/tests/test_D_mesh_discovery.py` |
| 70 | `GET /api/v1/peers` champs | | address, name, id, mode, peer_count, latency, user_id `scripts/tests/test_D_mesh_discovery.py` |

## E. Identité utilisateur dans le mesh (bindings, rotation) (71–92)

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 71 | USER_BINDING accepté avant HELLO | depuis adresse inconnue | pair créé, `user_id` exposé `scripts/tests/test_E_bindings.py` |
| 72 | Binding valide + HELLO même clé | | handshake normal `scripts/tests/test_E_bindings.py` |
| 73 | Payload binding ≠ 128 octets | forgé | ignoré `scripts/tests/test_E_bindings.py` |
| 74 | `userSig` fausse | forgé | ignoré `scripts/tests/test_E_bindings.py` |
| 75 | Enveloppe signée par autre clé que `transportPub` | forgé | rejeté `scripts/tests/test_E_bindings.py` |
| 76 | USER_BINDING transport = clé propre | | rejeté `scripts/tests/test_E_bindings.py` |
| 77 | USER_BINDING user = clé propre | | rejeté `scripts/tests/test_E_bindings.py` |
| 78 | Binding contradictoire même adresse | 2e binding autre `userPub` | rejeté `scripts/tests/test_E_bindings.py` |
| 79 | Mono-session : 2e endpoint même user | B puis C bindent même identité | B délié (`user_id` vide), C lié `scripts/tests/test_E_bindings.py` |
| 80 | Ancien peer délié non routable | message vers l'ancien | pas livré à l'ancien `scripts/tests/test_E_bindings.py` |
| 81 | Rotation adresse via binding | même adresse, nouvelle clé transport | ancien fingerprint transport déindexé `scripts/tests/test_E_bindings.py` |
| 82 | `HELLO` seul clé changée | | toujours rejeté (TOFU) `scripts/tests/test_E_bindings.py` |
| 83 | Déconnexion retire l'index utilisateur | arrêt du nœud lié | `user_id` disparu des pairs `scripts/tests/test_E_bindings.py` |
| 84 | HELLO seul sans binding | | `user_id` vide `scripts/tests/test_E_bindings.py` |
| 85 | Binding diffusé au `SetUserIdentity` | unlock A | B reçoit USER_BINDING, `user_id` A `scripts/tests/test_E_bindings.py` |
| 86 | Binding envoyé au handshake | connexion après unlock | reçu `scripts/tests/test_E_bindings.py` |
| 87 | Binding envoyé avec chaque HELLO | reconnexion | reçu `scripts/tests/test_E_bindings.py` |
| 88 | Binding reçu après déverrouillage | pair déverrouillé après connexion | `user_id` mis à jour `scripts/tests/test_E_bindings.py` |
| 89 | Binding vers un nœud verrouillé | A déverrouillé, B verrouillé | B ne l'accepte pas comme identité (B lockedMode : mesh accepte le binding mais n'émet pas) `scripts/tests/test_E_bindings.py` |
| 90 | `GET /api/v1/peers` user_id d'un pair lié | | = fingerprint utilisateur `scripts/tests/test_E_bindings.py` |
| 91 | Renommage d'un pair lié | CHANGENAME | nom propagé dans PeerInfo/contact `scripts/tests/test_E_bindings.py` |
| 92 | Échec de binding journalisé | | log Warn, rien d'autre `scripts/tests/test_E_bindings.py` |

## F. Contacts : offre, acceptation, refus (93–115)

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 93 | `POST /api/v1/contact` pubkey valide | | 200 `{"status":"added","id":fp}` `scripts/tests/test_F_contacts.py` |
| 94 | Contact crée en `candidate`/`outgoing` | | offre envoyée si pair connecté `scripts/tests/test_F_contacts.py` |
| 95 | Pubkey base64 invalide | | 400 `scripts/tests/test_F_contacts.py` |
| 96 | Pubkey mauvaise taille | | 400 `scripts/tests/test_F_contacts.py` |
| 97 | Offre reçue → `incoming` | B ajoute A | B voit `incoming` `scripts/tests/test_F_contacts.py` |
| 98 | Acceptation | B `accept` | 200, A et B `accepted` `scripts/tests/test_F_contacts.py` |
| 99 | Acceptation d'un contact non incoming | | 409 `scripts/tests/test_F_contacts.py` |
| 100 | Acceptation contact inconnu | id aléatoire | 404 `scripts/tests/test_F_contacts.py` |
| 101 | Refus | B `refuse` | 200, B `refused`, messages limbo purgés `scripts/tests/test_F_contacts.py` |
| 102 | Refus d'un non incoming | | 409 `scripts/tests/test_F_contacts.py` |
| 103 | Unblock | B `unblock` | 200, contact supprimé (liste vide) `scripts/tests/test_F_contacts.py` |
| 104 | Unblock d'un non refusé | | 409 `scripts/tests/test_F_contacts.py` |
| 105 | Unblock d'un inconnu | | 404 `scripts/tests/test_F_contacts.py` |
| 106 | Nickname valide | | 200, stocké `scripts/tests/test_F_contacts.py` |
| 107 | Nickname > 32 octets | | 400 `scripts/tests/test_F_contacts.py` |
| 108 | Nickname non UTF-8 | | 400 `scripts/tests/test_F_contacts.py` |
| 109 | Nickname contact inconnu | | 404 `scripts/tests/test_F_contacts.py` |
| 110 | Contact ajouté hors ligne | B arrêté | état `outgoing`, offre à la reconnexion `scripts/tests/test_F_contacts.py` |
| 111 | Offre après reconnexion | B revient | B `incoming` `scripts/tests/test_F_contacts.py` |
| 112 | Refus mémorisé après redémarrage | B refuse, redémarre | reste `refused` `scripts/tests/test_F_contacts.py` |
| 113 | Nouvelle offre avec nouveau nonce après refus | A re-crée | B `incoming` de nouveau `scripts/tests/test_F_contacts.py` |
| 114 | Contact accepté des deux côtés | | A `accepted`, B `accepted` `scripts/tests/test_F_contacts.py` |
| 115 | `GET /api/v1/contacts` liste | | tableau JSON des contacts `scripts/tests/test_F_contacts.py` |

## G. Messages : envoi, ack, retry, offline, limbo (116–150)

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 116 | Message texte A→B (contact accepté) | | `POST /message` 200 `{"status":"sent"}` `scripts/tests/test_G_messages.py` |
| 117 | Message livré chez B | | B `/api/v1/messages` contient le texte `scripts/tests/test_G_messages.py` |
| 118 | Accusé `MSG_ACK` | | A message `delivered` `scripts/tests/test_G_messages.py` |
| 119 | Envoi a une adresse de paire (ip:port) | `address` = adresse UDP | reçu `scripts/tests/test_G_messages.py` |
| 120 | Envoi par fingerprint | `address` = fingerprint | route vers l'endpoint `scripts/tests/test_G_messages.py` |
| 121 | Envoi à un contact non accepté | | 200, limbo chez le destinataire `scripts/tests/test_G_messages.py` |
| 122 | Limbo non visible dans messages | | absent de `/messages`, présent `/limbo-messages` `scripts/tests/test_G_messages.py` |
| 123 | Accept révèle le limbo | | messages limbo deviennent visibles `scripts/tests/test_G_messages.py` |
| 124 | Refus purge le limbo | | limbo disparu `scripts/tests/test_G_messages.py` |
| 125 | Envoi vers nœud hors ligne | B arrêté | 200 `{"status":"queued"}` `scripts/tests/test_G_messages.py` |
| 126 | Message hors ligne en base | | status `failed`, rejouable `scripts/tests/test_G_messages.py` |
| 127 | Reconnexion rejoue hors ligne | B relancé | B reçoit le message `scripts/tests/test_G_messages.py` |
| 128 | Rejeu limité aux contacts acceptés | contact outgoing + cible hors ligne | pas de rejeu au handshake `scripts/tests/test_G_messages.py` |
| 129 | Rejeu après acceptation | accepter | message livré `scripts/tests/test_G_messages.py` |
| 130 | Nœud verrouillé rejette MSG | B verrouillé | REJECT user_unauthenticated `scripts/tests/test_G_messages.py` |
| 131 | Expéditeur garde en attente | | message `pending`, pas `failed` `scripts/tests/test_G_messages.py` |
| 132 | Livraison après déverrouillage | B unlock | message livré `scripts/tests/test_G_messages.py` |
| 133 | Message trop grand | > BinaryMaxPayload | 413 `scripts/tests/test_G_messages.py` |
| 134 | Message vide | | 400 `scripts/tests/test_G_messages.py` |
| 135 | Adresse vide | | 400 `scripts/tests/test_G_messages.py` |
| 136 | Adresse invalide | | 400 `scripts/tests/test_G_messages.py` |
| 137 | `POST /api/v1/message` GET | | 405 `scripts/tests/test_G_messages.py` |
| 138 | Retry après absence d'ACK | destinataire muet | renvoi ~2 s, max 3 tentatives `scripts/tests/test_G_messages.py` |
| 139 | Message `failed` après épuisement | | status `failed` `scripts/tests/test_G_messages.py` |
| 140 | `GET /api/v1/messages` limit/offset/order | | pagination, `desc` `scripts/tests/test_G_messages.py` |
| 141 | Message à un nœud headless | | REJECT unknown_sender `scripts/tests/test_G_messages.py` |
| 142 | Envoi croisé web↔api-only | | livré `scripts/tests/test_G_messages.py` |
| 143 | Envoi croisé web↔headless (headless rejette) | | reject `scripts/tests/test_G_messages.py` |
| 144 | 10 nœuds : message A→C via gossip | | livré même sans lien direct `scripts/tests/test_G_messages.py` |
| 145 | Même message depuis deux émetteurs | | deux entrées distinctes `scripts/tests/test_G_messages.py` |
| 146 | Contenu unicode / emoji | | conservé intact `scripts/tests/test_G_messages.py` |
| 147 | Contenu exact 1150 octets (limite payload) | | accepté `scripts/tests/test_G_messages.py` |
| 148 | Contenu 1151 octets | | 413 `scripts/tests/test_G_messages.py` |
| 149 | Événement SSE `message` | abonnement `/api/v1/events` | événement reçu `scripts/tests/test_G_messages.py` |
| 150 | Événement SSE `message_ack` / `peers` / `contact` | | événements reçus `scripts/tests/test_G_messages.py` |

## Notes d'exécution

- Les ports UDP 34560–34569 sont libres pour 10 nœuds ; les ports web
  34580–34589 (web) et 34590+ (tests isolés).
- Un test « forgé » envoie des datagrammes UDP bruts depuis un socket local
  (comme `src/mesh/binding_test.go`), sans passer par l'API.
- Les tests « arrêt » utilisent SIGTERM puis relance avec la même base.
- Les tests de limbo/contact utilisent un second nœud réel et attendent en
  boucle court (≤ 15 s) la convergence.
- Les tests de retard (rejeu, liveness, retry) ajustent les intervalles
  quand c'est possible (flags/config) ou tolèrent les délais observés.

---

# Enrichissement — cas complémentaires et matrice des modes

Les tests 151+ complètent les 150 premiers : matrice de modes, validation de
configuration, surface HTTP/SSE/logs/assets, persistance, UPnP, concurrence,
limites, et cas d'erreur transverses non couverts plus haut.

## H. Matrice des modes d'application (151–172)

Trois modes : **web** (UI + API), **api-only** (API seule), **headless** (UDP seul,
sans store). Chaque ligne teste un mode ou une combinaison.

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 151 | `-headless` + `-api-only` | lancer les deux flags | erreur au démarrage (mutuellement exclusifs) `scripts/tests/test_H_modes_matrix.py` |
| 152 | web : `/` sert l'UI | déverrouillé | 200 `index.html` injecté du nom `scripts/tests/test_H_modes_matrix.py` |
| 153 | web : `/docs.html`, `/peers.html`, `/contacts.html`, `/logs.html` | | 200 `scripts/tests/test_H_modes_matrix.py` |
| 154 | web : assets `/uchat.js`, `/chat.js`, `/contacts.js`, `/logs.js`, `/peers.js`, `/i18n.js`, `/uchat.css` | | 200, `Cache-Control: no-cache` `scripts/tests/test_H_modes_matrix.py` |
| 155 | web : `/contact.html` inconnu | | 404 `scripts/tests/test_H_modes_matrix.py` |
| 156 | api-only : `/` déverrouillé | | 404 `scripts/tests/test_H_modes_matrix.py` |
| 157 | api-only : `/docs.html`, `/uchat.js`, `/uchat.css` déverrouillés | | 404 (aucune route non `/api/`) `scripts/tests/test_H_modes_matrix.py` |
| 158 | api-only : toutes les routes `/api/v1/*` actives | | 200 (déverrouillé) `scripts/tests/test_H_modes_matrix.py` |
| 159 | api-only verrouillé : `/` et assets | | 200 page unlock (hors mux api-only) `scripts/tests/test_H_modes_matrix.py` |
| 160 | api-only verrouillé : `/api/v1/*` | | 503 JSON sauf `/api/v1/unlock` `scripts/tests/test_H_modes_matrix.py` |
| 161 | headless : aucun port web ouvert | tester TCP 8080 | connexion refusée `scripts/tests/test_H_modes_matrix.py` |
| 162 | headless : pas de store | `POST /message` impossible (pas d'API) | n/a ; répond REJECT unknown_sender aux MSG reçus `scripts/tests/test_H_modes_matrix.py` |
| 163 | headless : participe au mesh | HELLO/PING/PEERS | visible dans `/api/v1/peers` des autres `scripts/tests/test_H_modes_matrix.py` |
| 164 | headless : gossip de peers | A(web)-H(headless)-B(web) | B voit A, A voit B via H `scripts/tests/test_H_modes_matrix.py` |
| 165 | headless : reçoit USER_BINDING sans crash | A lié diffuse son binding à H (headless, sans store) | H reste pair, aucun crash, log debug `scripts/tests/test_H_modes_matrix.py` |
| 166 | web : mtime/Cache-Control des pages | | `no-cache` `scripts/tests/test_H_modes_matrix.py` |
| 167 | web : `index` injecte le nom du nœud | `{{NAME}}` remplacé | nom présent `scripts/tests/test_H_modes_matrix.py` |
| 168 | web : méthode HEAD sur `/` | | 200 sans corps `scripts/tests/test_H_modes_matrix.py` |
| 169 | web : SPA/route inconnue `/foo` | | 404 (pas de catch-all) `scripts/tests/test_H_modes_matrix.py` |
| 170 | mode web : SSE `/api/v1/events` ouvert | | `Content-Type: text/event-stream`, `retry:` `scripts/tests/test_H_modes_matrix.py` |
| 171 | api-only : SSE `/api/v1/events` | | même flux `scripts/tests/test_H_modes_matrix.py` |
| 172 | headless : aucun SSE | pas de port web | n/a `scripts/tests/test_H_modes_matrix.py` |

## I. Configuration et validation (173–190)

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 173 | `-port 0` | port UDP 0 (invalide) | erreur ou port éphémère selon validation (`portOutOfRange`) `scripts/tests/test_I_config_validation.py` |
| 174 | `-port 70000` | | erreur "invalid UDP port" `scripts/tests/test_I_config_validation.py` |
| 175 | `-web-port 70000` | | erreur "invalid web port" `scripts/tests/test_I_config_validation.py` |
| 176 | `-web-port 0` | | port éphémère accepté (ou validé) `scripts/tests/test_I_config_validation.py` |
| 177 | `-ping-interval 5s` | < 15 s | ramené à 15 s (`pingMinimalInterval`) `scripts/tests/test_I_config_validation.py` |
| 178 | `-upnp-external-port -1` / `70000` | | erreur "invalid UPnP external port" `scripts/tests/test_I_config_validation.py` |
| 179 | `-log-level bogus` | | erreur "invalid log level" `scripts/tests/test_I_config_validation.py` |
| 180 | `-name ""` | | nom aléatoire 16 caractères généré `scripts/tests/test_I_config_validation.py` |
| 181 | `-name` avec UTF-8 valide « café » | | accepté `scripts/tests/test_I_config_validation.py` |
| 182 | `-name` 16 octets exacts | | accepté `scripts/tests/test_I_config_validation.py` |
| 183 | `-name` 17 octets | | erreur `scripts/tests/test_I_config_validation.py` |
| 184 | `-name` non UTF-8 | | erreur `scripts/tests/test_I_config_validation.py` |
| 185 | `-config` fichier inexistant | | config seed créée à cet emplacement `scripts/tests/test_I_config_validation.py` |
| 186 | `-config` JSON malformé | | démarrage refusé `scripts/tests/test_I_config_validation.py` |
| 187 | `-config` clé inconnue | | refus ou ignorée selon `DisallowUnknownFields` (test réel) `scripts/tests/test_I_config_validation.py` |
| 188 | précédence flag > env > fichier > défaut | même paramètre aux 3 sources | le flag gagne `scripts/tests/test_I_config_validation.py` |
| 189 | `UCHAT_PORT` invalide | | démarrage refusé (parse) `scripts/tests/test_I_config_validation.py` |
| 190 | config seed écrite au 1er démarrage | supprimer `config.json` | recréé avec les valeurs par défaut `scripts/tests/test_I_config_validation.py` |

## J. HTTP, sécurité, en-têtes (191–205)

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 191 | En-têtes de sécurité sur toute réponse | `Content-Security-Policy`, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer` | présents `scripts/tests/test_J_http_security.py` |
| 192 | CSP contient `default-src 'self'` | | oui `scripts/tests/test_J_http_security.py` |
| 193 | Requête cross-origin simple sans JSON | `POST /api/v1/name` `Content-Type: text/plain` | 415 `scripts/tests/test_J_http_security.py` |
| 194 | `Content-Type: application/json; charset=utf-8` | | accepté `scripts/tests/test_J_http_security.py` |
| 195 | Corps JSON trop grand (> maxBodySize) | | 400/413 `scripts/tests/test_J_http_security.py` |
| 196 | Deux objets JSON dans un corps | `{"name":"a"}{"name":"b"}` | 400 `scripts/tests/test_J_http_security.py` |
| 197 | Champ JSON inconnu | `{"name":"a","x":1}` | 400 `scripts/tests/test_J_http_security.py` |
| 198 | Requête `OPTIONS` sur `/api/v1/name` | | 405 (pas d'opt-in CORS) `scripts/tests/test_J_http_security.py` |
| 199 | En-tête `Origin` étranger | | pas de `Access-Control-Allow-Origin` `scripts/tests/test_J_http_security.py` |
| 200 | `/api/v1/logs` contient des JSON | | 200 tableau ≤ 80 (`HistorySize`) `scripts/tests/test_J_http_security.py` |
| 201 | `/api/v1/logs` GET seulement | POST | 405 `scripts/tests/test_J_http_security.py` |
| 202 | `/api/v1/events` GET seulement | POST | 405 `scripts/tests/test_J_http_security.py` |
| 203 | Chemin traversée `/../etc/passwd` | | 404 `scripts/tests/test_J_http_security.py` |
| 204 | Méthode HEAD sur assets | | 200 `scripts/tests/test_J_http_security.py` |
| 205 | Réponses JSON `Content-Type: application/json` | | oui `scripts/tests/test_J_http_security.py` |

## K. SSE / événements temps réel (206–220)

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 206 | Connexion SSE reçoit `peers` initial | ouvrir `/api/v1/events` | événement initial avec les pairs `scripts/tests/test_K_sse.py` |
| 207 | SSE `message` sur réception | envoyer message à B | B émet `message` `scripts/tests/test_K_sse.py` |
| 208 | SSE `message` sur envoi local | | émet `message` (stored) `scripts/tests/test_K_sse.py` |
| 209 | SSE `message_ack` | ack reçu | émet `message_ack` `scripts/tests/test_K_sse.py` |
| 210 | SSE `message_failed` | retry épuisé | émet `message_failed` `scripts/tests/test_K_sse.py` |
| 211 | SSE `contact` | ajout/accept/refus | émet `contact` `scripts/tests/test_K_sse.py` |
| 212 | SSE `peer` | connexion/déconnexion | émet `peer` `scripts/tests/test_K_sse.py` |
| 213 | SSE `log` | nouvelle entrée de log | émet `log` `scripts/tests/test_K_sse.py` |
| 214 | `retry:` présent dans le flux, heartbeat `event: heartbeat` | | ligne `retry: <ms>`, heartbeat périodique `scripts/tests/test_K_sse.py` |
| 215 | Reprise `Last-Event-ID` | se reconnecter avec l'id | rejoue seulement les événements > id `scripts/tests/test_K_sse.py` |
| 216 | Plusieurs abonnés SSE | 2 clients | les deux reçoivent `scripts/tests/test_K_sse.py` |
| 217 | Déconnexion d'abonné | fermer un client | l'autre continue, pas de blocage `scripts/tests/test_K_sse.py` |
| 218 | `Last-Event-ID` invalide | en-tête non numérique | traité comme absent `scripts/tests/test_K_sse.py` |
| 219 | Événement après verrouillage | nœud verrouillé | `/api/v1/events` répond 503 `scripts/tests/test_K_sse.py` |
| 220 | SSE `message` avec id croissant | | `id:` strictement croissant `scripts/tests/test_K_sse.py` |

## L. Limites, charge, concurrence (221–240)

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 221 | 200 pairs max | dépasser `maxPeers` | REJECT full `scripts/tests/test_L_limits_concurrency.py` |
| 222 | 200 pairs exactement | | accepté `scripts/tests/test_L_limits_concurrency.py` |
| 223 | 10 nœuds : tous voient tous | convergence à 10 | chaque `/api/v1/peers` ≥ 9 `scripts/tests/test_L_limits_concurrency.py` |
| 224 | Envoi simultané de 20 messages | depuis 5 nœuds | tous livrés `scripts/tests/test_L_limits_concurrency.py` |
| 225 | 2 émetteurs même contact en parallèle | | pas de corruption SQLite `scripts/tests/test_L_limits_concurrency.py` |
| 226 | 3 déverrouillages concurrents | 3 POST `/unlock` simultanés | un seul 200, autres 409/400/429 `scripts/tests/test_L_limits_concurrency.py` |
| 227 | 2 unlocks concurrents dans le processus | test unitaire | un seul succès `scripts/tests/test_L_limits_concurrency.py` |
| 228 | 3 contacts ajoutés simultanément | même destinataire | dédupliqués par id `scripts/tests/test_L_limits_concurrency.py` |
| 229 | Rejeu massif après reconnexion | 20 messages en attente | tous rejoués `scripts/tests/test_L_limits_concurrency.py` |
| 230 | Limite taille message exacte | 1150 octets | 200 `scripts/tests/test_L_limits_concurrency.py` |
| 231 | Limite taille message +1 | 1151 | 413 `scripts/tests/test_L_limits_concurrency.py` |
| 232 | Nombre d'événements SSE en attente | abonné lent | pas de blocage (buffer) `scripts/tests/test_L_limits_concurrency.py` |
| 233 | Log store plafonné à 80 | générer > 80 logs | `/api/v1/logs` renvoie 80 max `scripts/tests/test_L_limits_concurrency.py` |
| 234 | Thread SQLite : lectures pendant écritures | messages concurrents | WAL, pas de `database locked` `scripts/tests/test_L_limits_concurrency.py` |
| 235 | Redémarrage pendant une écriture | SIGTERM sous trafic | base intègre (WAL) `scripts/tests/test_L_limits_concurrency.py` |
| 236 | Fermer le socket UDP d'un nœud | | l'autre retire le pair (liveness) `scripts/tests/test_L_limits_concurrency.py` |
| 237 | Paquets UDP malformés en rafale | 1000 paquets aléatoires | pas de crash, logs debug `scripts/tests/test_L_limits_concurrency.py` |
| 238 | Très long nom de contact | nickname 32 exacts | 200 `scripts/tests/test_L_limits_concurrency.py` |
| 239 | Id de contact majuscules/minuscules | | normalisation hex attendue `scripts/tests/test_L_limits_concurrency.py` |
| 240 | Chemins API avec id vide `/api/v1/contact//accept` | | 404/405 `scripts/tests/test_L_limits_concurrency.py` |

## M. Persistance et cycle de vie (241–255)

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 241 | Messages persistants après redémarrage | envoyer, relancer | `/messages` contient tout `scripts/tests/test_M_persistence.py` |
| 242 | Contacts persistants | idem | `/contacts` conservé `scripts/tests/test_M_persistence.py` |
| 243 | Nickname persistant | | `scripts/tests/test_M_persistence.py` |
| 244 | État limbo persistant | | visible après relance `scripts/tests/test_M_persistence.py` |
| 245 | Statut `delivered` persistant | | `scripts/tests/test_M_persistence.py` |
| 246 | Statut `failed` rejouable au redémarrage | | rejoué au handshake `scripts/tests/test_M_persistence.py` |
| 247 | Séquences outgoing re-seedées au déverrouillage | redémarrer, unlock | nouveaux messages séquencés sans collision `scripts/tests/test_M_persistence.py` |
| 248 | Conteneur fichier externe persistant | | même fingerprint après redémarrage `scripts/tests/test_M_persistence.py` |
| 249 | Base + `-identity-file` divergents | | base gagne (test 10) `scripts/tests/test_M_persistence.py` |
| 250 | Purge de l'identité en base | ligne supprimée puis `AutoUnlock` | reste verrouillé, création possible `scripts/tests/test_M_persistence.py` |
| 251 | `GOODBYE` puis relance immédiate | | pas de faux « pair fantôme » `scripts/tests/test_M_persistence.py` |
| 252 | Double démarrage même base | | second échoue ou partage (SQLite locking) `scripts/tests/test_M_persistence.py` |
| 253 | Limite `iterations` hors bornes en base | édition base | `DecryptSeed` erreur `scripts/tests/test_B_sqlite_crypto.py` |
| 254 | Ligne identity `version != 1` | | erreur de déchiffrement `scripts/tests/test_B_sqlite_crypto.py` |
| 255 | Fichier externe tronqué/octets en trop | | erreur explicite `scripts/tests/test_B_sqlite_crypto.py` |

## N. UPnP / découverte locale (256–262)

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 256 | `-upnp=false` | | pas de tentative UPnP `scripts/tests/test_N_upnp_lan.py` |
| 257 | `-upnp=true` sans passerelle | | échec loggé, démarrage continue `scripts/tests/test_N_upnp_lan.py` |
| 258 | `-upnp-external-port` valide | | transmis à la requête UPnP `scripts/tests/test_N_upnp_lan.py` |
| 259 | Nœud derrière « NAT » (simulé, LAN candidates) | | PEERS_LAN échangés `scripts/tests/test_N_upnp_lan.py` |
| 260 | Candidats LAN dans HELLO | | reçus et utilisés `scripts/tests/test_N_upnp_lan.py` |
| 261 | Découverte du plan de dial (fallback port) | | connexion via candidat LAN `scripts/tests/test_N_upnp_lan.py` |
| 262 | UPnP tombe après démarrage | | mesh continue sans mapping `scripts/tests/test_N_upnp_lan.py` |

## O. Cas transverses / sécurité supplémentaire (263–275)

| # | Test | Étapes | Attendu |
|---|---|---|---|
| 263 | Usurpation d'expéditeur dans MSG | envoyer MSG avec `SenderID` d'un autre | refusé (senderIdentity → pair lié) `scripts/tests/test_O_transverse_security.py` |
| 264 | MSG d'un pair non lié avec `SenderID` utilisateur | | non accepté comme ce user `scripts/tests/test_O_transverse_security.py` |
| 265 | Rejeu d'un MSG capturé (même checksum) | 2× le même datagramme | dédupliqué (un seul message) `scripts/tests/test_O_transverse_security.py` |
| 266 | Rejeu d'un USER_BINDING ancien | | mono-session : dernier gagne `scripts/tests/test_O_transverse_security.py` |
| 267 | Rejeu d'un CONTACT_OFFER avec ancien nonce | | refusé si déjà refusé `scripts/tests/test_O_transverse_security.py` |
| 268 | CONTACT_OFFER avec pubkey ≠ clé du pair | | ignoré (`key mismatch`) `scripts/tests/test_O_transverse_security.py` |
| 269 | MSG_ACK forgé pour un autre checksum | | ignoré `scripts/tests/test_O_transverse_security.py` |
| 270 | MSG_ACK d'une adresse inconnue | | ignoré `scripts/tests/test_O_transverse_security.py` |
| 271 | CHANGENAME d'un pair non lié | | ignoré (binding requis) `scripts/tests/test_O_transverse_security.py` |
| 272 | CHANGENAME d'un inconnu | | ignoré `scripts/tests/test_O_transverse_security.py` |
| 273 | CHANGENAME vers un contact non accepté | | non diffusé `scripts/tests/test_O_transverse_security.py` |
| 274 | Renommage vers un nom vide / trop long | `POST /name` | 400 `scripts/tests/test_O_transverse_security.py` |
| 275 | Décodage d'un paquet UDP de 1253 octets | | ignoré (MaxMessageSize) `scripts/tests/test_O_transverse_security.py` |

---

## Matrice mode × fonction à couvrir

| Fonction | web | api-only | headless |
|---|---|---|---|
| Déverrouillage / identité | ✓ (151–155, B) | ✓ (156–160, B) | n/a (pas d'identité utilisateur) |
| UI : pages, assets, i18n | ✓ | ✗ (404 attendu) | ✗ |
| API REST complète | ✓ | ✓ | ✗ |
| SSE `/api/v1/events` | ✓ | ✓ | ✗ |
| Mesh : HELLO/PING/GOODBYE/PEERS | ✓ | ✓ | ✓ |
| USER_BINDING (reçus/diffusés) | ✓ | ✓ | ✓ (reçoit, n'émet pas d'identité) |
| Contacts / messages | ✓ | ✓ | ✗ (rejette `unknown_sender`) |
| UPnP / LAN candidates | ✓ | ✓ | ✓ |
| Logs (endpoint) | ✓ | ✓ | ✗ (pas de web) |
| `-identity-file` | ✓ | ✓ | n/a |

Cette matrice permet de vérifier que chaque fonctionnalité est testée sur
chaque mode où elle est censée être disponible **et** refusée (ou absente)
là où elle ne l'est pas.

---

# Vérification de faisabilité de script (tous les tests)

Pour chaque test : **S** = scriptable en boîte noire (API HTTP, fichiers, processus,
SQLite en lecture/écriture, signaux) ; **S+** = scriptable avec une étape
spécifique (paquet UDP forgé via petit helper Go utilisant `src/envelope`,
attente d'un délai protocolaire, édition SQLite, socket brut) ; **U** = nécessite
un test unitaire interne (état mémoire non exposé, course intra-processus,
fonction pure) ; **N** = non observable de l'extérieur.

## A. Démarrage/config (1–14) — tous S ou S+
1–4 S · 5–8 S (flags/fichier) · 9 S (redémarrage) · 10 S+ (édition SQLite pour
créer la ligne divergente) · 11 S (lire la base) · 12 S (flag) · 13 S (second
processus) · 14 S.

## B. Déverrouillage (15–30) — S, sauf 22 et 30
15–21 S · **22 S+** (3 tentatives espacées > 1 s, observer la sortie du
processus) · 23 S (2 POST < 1 s) · 24–29 S · **30 S+** (éditer `pubkey` dans la
table `identity` via sqlite3, relancer, observer l'erreur dans `/api/v1/logs`).

## C. Portail verrouillé / HTTP (31–45) — tous S
31–42 S · 43–45 S.

## D. Mesh (46–70) — S sauf tests forgés (S+)
46–52 S · 53–54 S · **55 S+** (envoyer un GOODBYE daté hors fenêtre) ·
**56 S+** (SIGSTOP/SIGCONT + attente liveness ≈ 3×ping) · 57–58 S+ (57 S) ·
**59–61 S+** (datagrammes bruts) · **62 S+** (MSG d'un socket non enregistré) ·
**63–65 S+** · **66–67 S+** (forger 200 HELLO ou remplir 200 pairs ; 200 nœuds
coûteux → peut se limiter à vérifier le code/limite par unité, sinon S+) ·
68–70 S.

## E. Bindings (71–92) — S+ pour les forgés, S pour l'API
71–78 **S+** (USER_BINDING forgé avec clés générées ; l'enveloppe signée doit
être construite avec `src/envelope`) · 79–85 S (deux nœuds réels) ·
86–88 S · **89** S+ (verrouillé = pas de binding émis, observer `user_id` côté
autre) · 90–91 S · **92** S (lire `/api/v1/logs`).

## F. Contacts (93–115) — tous S (API)
93–110 S · 111 S (relance) · 112–115 S.

## G. Messages (116–150) — S, quelques S+
116–125 S · **126 S+** (lire le statut en base ou `/messages`) · 127–132 S ·
133–137 S · **138 S+** (destinataire muet : SIGSTOP, observer les renvois
~2 s ×3 via logs) · **139 S+** (SIGSTOP > 3 retries → `/messages` `failed`) ·
140–147 S · **148 S** (413) · 149–150 S (SSE, client streaming).

## H. Matrice des modes (151–172) — S, sauf n/a headless
151–164 S · **165 S** (observer absence de crash) · 166–172 S (172 = absence de
port → S).

## I. Config/validation (173–190) — S
Tous S (lancement de processus avec flags/env/fichiers, lecture erreur stderr).

## J. HTTP/sécurité (191–205) — S
Tous S (requêtes HTTP brutes, en-têtes, OPTIONS, corps JSON).

## K. SSE (206–220) — S (client SSE scriptable)
Tous S (connexion streaming, `Last-Event-ID`, multi-clients) ; 219 S.

## L. Limites/concurrence (221–240) — S ou S+
**221–222 S+** (200 pairs : coûteux mais faisable via 200 sockets forgés ou
clients ; sinon vérifiable en unité) · 223–225 S (threads/clients concurrents) ·
**226 S** (3 POST simultanés) · **227 U** (in-process : deux `Unlock`
concurrents dans le même processus) · 228–234 S · **235 S+** (SIGTERM pendant
écriture, vérifier intégrité SQLite) · 236–239 S · 240 S.

## M. Persistance (241–255) — S, sauf 249-255 S+
241–248 S (relance du processus) · **249 S+** (édition DB + fichier) ·
**250 S+** (supprimer la ligne identity en base) · **251** S ·
**252** S (second processus même base) · **253–255 S+** (édition SQLite /
fichier externe tronqué).

## N. UPnP/LAN (256–262) — S+ (nécessite un faux serveur SSDP/SOAP local)
**256–258 S+** (répondre à M-SEARCH avec un faux gateway SSDP, ou vérifier
l'absence d'envoi) · **259–262 S+** (PEERS_LAN / candidats forcés via faits
réseau ou unité). Sur une machine sans passerelle UPnP, 257 et 262 restent
scriptables (échec loggé) ; 259–261 demandent un environnement réseau simulé
ou tests unitaires.

## O. Transverses/sécurité (263–275) — S+ (forged UDP) ou S
**263–275 S+** pour tout ce qui forge des enveloppes (MSG/ACK/binding/
CHANGENAME) ; 274 S (API) ; 275 S+ (datagramme 1253 octets).

## Bilan automatique

| Catégorie | Nombre | Remarque |
|---|---|---|
| **S** (boîte noire directe) | ~200 | API HTTP, SSE, fichiers, processus, signaux |
| **S+** (avec helper/forged UDP/sqlite/délai) | ~65 | helper Go `envelope` + sqlite3 + attentes |
| **U** (unitaire interne) | 2 | #22 variante fatalf déjà couvert par unité ; #227 course concurrence |
| **N** (non testable en black-box) | 0 | aucun test n'est impossible |

Tous les tests sont donc faisables en script, soit directement (S), soit avec
un petit helper d'envoi d'enveloppes binaires compilé depuis `src/envelope`
(S+). Les seuls qui restent plus sûrement en test unitaire Go sont la course
concurrente interne (#227) et le comptage exact de `fatalExit` (#22 variante
processus) — les deux existent déjà dans `src/messaging/unlock_test.go`.

Note pratique : côté nœud **headless**, il n'y a ni API ni SSE ; on observe via
les logs stdout, les paquets UDP émis (socket sniffer local) et la base SQLite
(via `sqlite3` en lecture). C'est suffisant pour D (mesh), N (UPnP) et partie
de K.
