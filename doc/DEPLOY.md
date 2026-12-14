# Exploiter un nœud en service

Identifier le binaire déployé, placer ses données hors du
répertoire du binaire et sauvegarder sa base : ce sont les
trois points qui comptent en service. Pour lancer un nœud
serveur et le rendre joignable, voir [`SERVER.md`](SERVER.md)
(exemple systemd inclus).

## Version du binaire

```bash
./uchat -version
```

Affiche le module, la version (ou `(devel)` pour un build
depuis les sources), le commit VCS et sa date quand le
binaire les embarque, puis sort avec le code 0 sans démarrer
le nœud. Utile pour vérifier quel binaire tourne réellement
sous le service.

## Données du service

En service, ne laissez ni la base ni la configuration à côté
du binaire : le dossier doit être inscriptible par
l'utilisateur du service, sinon le premier lancement échoue
ou repart sur des chemins relatifs imprévus.

```bash
mkdir -p /var/lib/uchat
chown uchat:uchat /var/lib/uchat
./uchat -config /var/lib/uchat/config.json \
  -db /var/lib/uchat/uchat.db -headless -port 34900
```

Avec l'unité de [`SERVER.md`](SERVER.md#exemple-systemd),
ajoutez `User=uchat` et gardez le `-db` (et le `-config`) dans
ce dossier dédié plutôt que de répéter les flags dans l'unité.

## Sauvegarde SQLite

Les pages récentes vivent dans le fichier `-wal` tant que le
nœud tourne : **ne copiez jamais le seul fichier principal
pendant le fonctionnement**, la copie serait incohérente.

- À l'arrêt (simple et sûr) : `systemctl stop uchat`, copiez
  la base, relancez le service.
- À chaud : utilisez l'API de secours de `sqlite3`, qui lit
  une image cohérente, WAL inclus :

```bash
sqlite3 /var/lib/uchat/uchat.db ".backup /var/lib/uchat/backup.db"
```

Restauration : arrêtez le service, remplacez la base par la
copie, supprimez tout `-wal`/`-shm` résiduel à côté, puis
relancez. Les copies faites à chaud via `.backup` n'ont pas
de `-wal` associé.

## Exposer l'interface web

L'écoute HTTP reste sur `127.0.0.1` par défaut, sans
authentification intégrée : gardez ce défaut et, si un accès
distant est nécessaire, placez un reverse-proxy authentifiant
devant le nœud plutôt que `-web-addr 0.0.0.0` en direct (qui
expose l'API et les mutations à tout le réseau). Exemple
nginx, à adapter :

```nginx
server {
    listen 443 ssl;
    server_name uchat.example.org;

    auth_basic "uchat";
    auth_basic_user_file /etc/nginx/uchat.htpasswd;

    location / {
        proxy_pass http://127.0.0.1:8080;
    }
}
```

En conteneur sans réseau host, l'endpoint UDP exige un
mapping DNAT ou UPnP sur la box ; `--network host` reste le
cas simple (voir [`SERVER.md`](SERVER.md)).
