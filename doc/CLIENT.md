# Lancer un nœud client

Un nœud client est le poste d’un utilisateur : il rejoint le mesh,
discute dans l’interface web embarquée et stocke ses messages en
local dans SQLite. Pour un point d’ancrage permanent, voir au
contraire [`SERVER.md`](SERVER.md).

## Lancement type

```bash
make build
./bin/uchat -name alice -bootstrap 203.0.113.10:34900
```

Ouvrez ensuite `http://127.0.0.1:8080` : ajoutez un pair dans la barre
latérale (adresse `ip:port`, bouton « Ajouter » — ou `POST
/api/v1/peer`, voir le `README`), ajoutez-le aussi comme contact
avec le second formulaire (clé publique base64 saisie à la main
ou importée depuis un fichier `.pub` avec le bouton ↑), puis
sélectionnez-le dans la liste des contacts et écrivez dans le
composer. Sans `-bootstrap`, le nœud démarre seul et l’ajout à chaud
par la sidebar suffit. La liste de gauche ne montre que les
contacts : pastille verte quand le pair est connecté, grisée
sinon ; le surnom (nickname) s'affiche s'il est défini, sinon le
nom, avec le fingerprint en petit dessous. Le nom annoncé par un
pair est enregistré dès sa connexion : il reste affiché après sa
déconnexion, et un renommage suivi d'un redémarrage se propage au
premier handshake, au lieu de retomber sur le fingerprint.
L’admission en dépend :
l’émission vers un contact non accepté est refusée, et ses messages
entrants restent en quarantaine (vue Demandes) jusqu’à acceptation.

Plusieurs clients sur la même machine : un port UDP **et** un port web
distincts par instance — exemple complet (trois nœuds locaux) dans le
[Démarrage rapide](../README.md#démarrage-rapide) du `README`.

## Paramètres utiles

| Paramètre | Rôle ici |
|---|---|
| `-name` | votre nom affiché aux pairs (aléatoire de 16 caractères par défaut, 16 octets UTF-8 max) |
| `-port` | port UDP d’écoute (distinct si plusieurs instances sur la même machine) |
| `-web-port` | port web (distinct par instance locale ; défaut `8080`) |
| `-web-addr` | écoute HTTP, `127.0.0.1` par défaut — `0.0.0.0` expose l’API et l’interface à tout le réseau, sans authentification |
| `-bootstrap ip:port,…` | pairs de départ, séparés par des virgules ou des espaces |
| `-db chemin` | base SQLite (par défaut `uchat_<port>.db` à côté du binaire) |
| `-log-level debug` | à activer en cas de problème de connexion (reloguer ensuite en `info`) |
| `-upnp` | être joignable depuis l’extérieur — voir ci-dessous |

Table complète des options : [`../README.md`](../README.md#options).

## Sortir vers les pairs, ou être joignable ?

Deux cas très différents :

- **Sortir seulement** (vous initiez les connexions) : `-bootstrap`
  vers un pair joignable suffit, aucun port à ouvrir chez vous. C’est
  le cas ordinaire d’un client derrière une box.
- **Être joignable** (un pair peut initier vers vous) : il faut que
  votre port UDP soit redirigé sur la box. UPnP est tenté par défaut
  au démarrage et peut créer ce mapping sur un réseau simple ;
  sinon, redirection manuelle du port UDP sur la box (sur les deux
  équipements en double NAT). L’endpoint annoncé est alors
  auto-appris : le bootstrap joint vous renvoie votre « vu »
  (`ip:port` source public) dans ses `HELLO_ACK`/`PONG` signés, et
  vous l’adoptez en mémoire — aucun flag à passer, la config n’est
  jamais modifiée. Le « vu » n’ouvre aucun port : la redirection
  entrante reste nécessaire.

Endpoint annoncé, par priorité : UPnP s’il réussit (verrouillé),
sinon le dernier « vu » public appris, sinon l’endpoint local —
séquence complète dans [`STARTUP.md`](STARTUP.md).

## Au quotidien

- **Pastilles des messages sortants** : verte = livré, orange = retry
  en cours, rouge = retry abandonné.
- **Renommer son nœud** : champ dédié en sidebar — le nouveau
  nom est diffusé aux contacts connectés (`CHANGENAME`) et
  pris par les absents au prochain handshake.
- **Surnom d'un contact** : champ par contact dans la page
  Contacts (vide = retirer) ; il reste prioritaire à
  l'affichage même si le pair se renomme entre-temps.
- **Envoi** : `Entrée` envoie le message du composer,
  `Maj+Entrée` garde le saut de ligne. Un message vers un contact
  accepté hors ligne est mis en file et part à sa reconnexion.
- **Historique** : « Tous les messages » est trié par date de
  réception ; la vue d'un contact garde l'ordre d'émission de
  chaque expéditeur, et reste visible quand le pair est absent.
- **Pages** : `/` chat, `/peers.html` pairs, `/logs.html` journaux,
  `/docs.html` API — interface en français selon la langue du
  navigateur.
- **Arrêt** : `Ctrl+C` ou `SIGTERM` envoient un `GOODBYE` à tous vos
  pairs connectés, qui vous retirent immédiatement ; un `kill -9`
  laisse le timeout de vivacité (~75 s par défaut) décider.
- **Données locales** : messages et logs ne sont jamais purgés —
  surveillez le disque (voir les limites dans le `README`).

## Vérifier et dépanner

- `curl http://127.0.0.1:8080/api/v1/peers` : vos pairs connectés.
- Pair listé mais message non livré : problème de redirection/NAT
  entrante (voir la table de dépannage d’[`EXAMPLE.md`](EXAMPLE.md)).
- Problème persistant : relancez avec `-log-level debug` et regardez
  les journaux de démarrage (`stderr` ou page `/logs.html`).
