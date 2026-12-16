# Captures de l'interface

Captures prises le 2026-12-12 avec Chromium headless (Playwright,
viewport 1365×768, locale `fr-FR`, thème sombre), sur un scénario réel
à quatre nœuds (alice, bob, carol et un relay headless) échangeant de
vrais messages. Pour les états orange/rouge de `chat-live.png`, bob a
été temporairement mis en pause (`SIGSTOP`) le temps des retries —
aucune donnée inventée, aucune image retouchée. La page de
documentation est capturée en pleine hauteur. Toutes les captures
ci-dessous ont été régénérées le 2026-12-12 depuis un nœud réel
(même protocole), après les formulaires pair/contact compacts et
l’alignement documentaire. `docs-normal.png` seule a été
régénérée le 2026-12-14 depuis un nœud réel (même protocole),
après l’ajout des lignes accept/refuse à `/docs.html`.
`chat-all.png` et `docs-normal.png` ont été régénérées le
2026-12-15 depuis un nœud réel (même protocole), après le tri
chronologique de la vue globale, le filtrage des conversations
par fingerprint, l’envoi par Entrée et la correction du
débordement des tableaux de `/docs.html`. `docs-normal.png` a été
régénérée le 2026-12-16 depuis un nœud réel (même protocole), après
l’ajout des routes `/api/v1/unlock` et `/api/v1/identity` au tableau
REST.

Pastilles des messages sortants : verte = livré, orange = retry en cours,
rouge = retry abandonné.

| Fichier | Contenu |
|---|---|
| `chat-all.png` | Vue globale « Tous les messages » d’alice après acceptation de carol, en ordre chronologique de réception : `demande un` et `demande deux` révélés, puis le sortant « pour relay » en échec définitif (pastille rouge), composer désactivé faute de contact sélectionné. La barre latérale ne liste que carol : le contact relay est retiré silencieusement après le rejet borné de son offre par le nœud sans store. |
| `contacts-demandes.png` | Page `/contacts.html` d’alice : carol en attente (« demande reçue », boutons Accepter/Refuser) et section « Demandes » listant les messages limbo `#1 demande un` et `#2 demande deux`, triés par `seq`. |
| `chat-live.png` | Vue filtrée sur bob, composer rempli non envoyé : entrant de bob, puis sortants d’alice en pastilles verte (livré), rouge (retry abandonné, bob muet) et orange (retry en cours, second message pendant l’absence de bob). Le nœud headless est masqué. |
| `chat-delivered.png` | Vue filtrée sur bob juste après acquittement : entrant de bob et sortant d’alice à la pastille verte. |
| `logs-live.png` | Page de logs alimentée par SSE (événements INFO de démarrage d’alice). |
| `docs-normal.png` | `/docs.html` en mode normal, en pleine hauteur, avec les limites de déploiement (régénérée le 2026-12-15). |
| `peers-live.png` | Page des pairs d’alice : bob et carol (`personne`), relay (`serveur`) — tous les types de pairs y sont gardés — avec le point d’état SSE vert. |

`chat-live.png` et `peers-live.png` sont référencées dans le `README`
racine ; les autres captures restent présentées ici.
