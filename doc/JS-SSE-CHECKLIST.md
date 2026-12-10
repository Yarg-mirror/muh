# Checklist manuelle JS/SSE

Couche automatisée : `node src/web/stream_action.test.js` (ou
`make test-js`) couvre la table de décision pure de `streamAction`, le
saut des frames malformées, la recréation sur heartbeat périmé, le
timing de reconnexion `CLOSED` et le chemin navigateur non supporté,
avec DOM/`EventSource`/timers simulés.

Exécutez cette checklist dans un navigateur réel après toute
modification du cycle de vie du flux (`connectEvents` dans
`src/web/static/uchat.js`), et notez le navigateur + la date.

## Scénarios

| # | Scénario | Attendu |
|---|---|---|
| 1 | Court aller-retour d’onglet (masqué < 45 s, retour) | Flux toujours `OPEN`, aucun message en double, statut « connecté » inchangé |
| 2 | Long masquage (> 45 s, heartbeats manqués) | Au retour, le flux figé est recréé : statut erreur→ok, pairs/messages rafraîchis |
| 3 | Onglet jeté par Firefox, puis restauré | `pageshow` recrée le flux fermé ; les listes se rechargent |
| 4 | Restauration bfcache (précédent/suivant) | `pageshow` reprend ou recrée ; aucune erreur console |
| 5 | Serveur arrêté en pleine session, puis redémarré | La page bascule en polling (chat/logs), statut « perdu » ; au redémarrage, le flux se reconnecte |
| 6 | Ouverture d’un 5ᵉ onglet (plafond serveur : 4 flux) | `503` géré proprement : statut « indisponible », polling de secours chat/logs, pas de boucle de crash |
| 7 | Navigateur sans `EventSource` (override devtools) | Message « non supporté » affiché ; chat/logs en polling ; page pairs : point déconnecté |
| 8 | Permission de notification refusée | Aucun crash, aucune boucle de demande ; les messages arrivent toujours en direct |
| 9 | Permission accordée, onglet masqué, message reçu | Une notification bureau ; le clic restaure l’onglet |
| 10 | Frame SSE malformée injectée (devtools/proxy `curl`) | Frame sautée silencieusement ; les frames valides suivantes sont traitées |

## Pages

Exécutez au moins les scénarios 1–3 sur chacune des pages chat, logs
et pairs — `connectEvents` est partagé, mais les widgets de statut et
les secours sont propres à chaque page (les pairs n’ont par
construction pas de polling de secours).
