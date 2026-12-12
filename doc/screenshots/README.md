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
l’alignement documentaire.

Pastilles des messages sortants : verte = livré, orange = retry en cours,
rouge = retry abandonné.

| Fichier | Contenu |
|---|---|
| `chat-all.png` | Vue globale « Tous les messages » : messages entrants de bob et carol, sortant d’alice vers bob acquitté (pastille verte), composer désactivé faute de contact sélectionné. La barre latérale ne liste que les contacts (bob seul, en présence) ; carol, simple pair, n’y figure pas. Le nœud headless est masqué. |
| `chat-live.png` | Vue filtrée sur bob, composer rempli non envoyé : entrant de bob, puis sortants d’alice en pastilles verte (livré), rouge (retry abandonné, bob muet) et orange (retry en cours, second message pendant l’absence de bob). Le nœud headless est masqué. |
| `chat-delivered.png` | Vue filtrée sur bob juste après acquittement : entrant de bob et sortant d’alice à la pastille verte. |
| `logs-live.png` | Page de logs alimentée par SSE (événements INFO de démarrage d’alice). |
| `docs-normal.png` | `/docs.html` en mode normal, en pleine hauteur, avec les limites de déploiement. |
| `peers-live.png` | Page des pairs d’alice : bob et carol (`personne`), relay (`serveur`) — tous les types de pairs y sont gardés — avec le point d’état SSE vert. |

`chat-live.png` et `peers-live.png` sont référencées dans le `README`
racine ; les autres captures restent présentées ici.
