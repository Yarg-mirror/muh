# Captures de l'interface

Captures prises le 2026-12-07 avec Chromium headless, viewport 1365×768,
avec l’interface en français (`fr-FR`). Les pages de documentation sont
capturées en pleine hauteur.

Pastilles des messages sortants : verte = livré, orange = retry en cours,
rouge = retry abandonné.

| Fichier | Contenu |
|---|---|
| `chat-all.png` | Vue globale : messages envoyés affichés avec `expéditeur → destinataire`, pastilles verte/orange/rouge et composer désactivé. Le nœud headless est masqué. |
| `chat-live.png` | Nouvelle disposition : sidebar des pairs, `bob` sélectionné et composer rempli. Messages sortants alignés à droite avec pastilles verte/orange/rouge, horodatages mêlant aujourd’hui et jours précédents. Le nœud headless est masqué. |
| `chat-delivered.png` | Message envoyé et acquitté (pastille verte) dans la vue filtrée sur `bob`. |
| `logs-live.png` | Page de logs alimentée par SSE. |
| `docs-normal.png` | `/docs.html` en mode normal, avec les limites de déploiement. |
| `peers-live.png` | `/peers.html` avec bob, carol et le nœud headless. Cette page de diagnostic garde tous les types de pairs. |

`chat-live.png` et `peers-live.png` sont référencées dans le `README`
racine ; les autres captures restent présentées ici.
