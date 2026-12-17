<div align="center">

<img src="web/public/icone-192.png" alt="" width="96" height="96">

# Notes

**Vos notes Markdown, chez vous.**
Une application web de notes, légère et auto-hébergée, compatible avec les coffres Obsidian.
Pensée pour un petit NAS et utilisable sur ordinateur comme sur iPhone.

🇫🇷 Français · [🇬🇧 English](README.md)

![Go](https://img.shields.io/badge/serveur-Go-00ADD8?logo=go&logoColor=white)
![React](https://img.shields.io/badge/interface-React%20%2B%20TypeScript-3178C6?logo=typescript&logoColor=white)
![Docker](https://img.shields.io/badge/un%20seul-conteneur-2496ED?logo=docker&logoColor=white)
![Mémoire](https://img.shields.io/badge/m%C3%A9moire-~10%20Mo%20au%20repos-5b4bd6)
![Hors ligne](https://img.shields.io/badge/aucun%20appel-externe-2e7d32)

<img src="docs/captures/apercu.png" alt="L'éditeur de notes avec la liste des notes à gauche" width="900">

</div>

---

## Pourquoi ?

- **Vos notes restent de simples fichiers `.md`** dans un dossier : pas de base de données, pas de format propriétaire. Vous pouvez les ouvrir avec n'importe quel éditeur, les sauvegarder et les synchroniser comme vous voulez.
- **Vous les gardez chez vous.** Tout tourne dans un seul conteneur Docker sur votre serveur ou votre NAS. Aucune ressource n'est chargée depuis Internet et aucune donnée ne part ailleurs.
- **Vos fichiers sont respectés.**
  - Ouvrir une note ne la modifie jamais.
  - Le texte n'est jamais reformaté.
  - Les fins de ligne et l'encodage sont conservés.
  - Chaque enregistrement est atomique et les modifications concurrentes sont détectées.
- **Vous quittez Obsidian sans rien perdre.** L'import fidèle convertit aussi les dessins Excalidraw et produit un rapport détaillé.

## Fonctionnalités

<table>
<tr><td width="50%" valign="top">

### ✍️ Écrire
- Éditeur avec **aperçu en direct** (CodeMirror 6)
- **Menu `/`** : titres, listes, cases à cocher, tableaux, blocs de code…
- Coloration du code, images et propriétés affichées dans l'éditeur
- **Coller une capture d'écran** : elle est enregistrée automatiquement
- **Prendre une photo** depuis le téléphone (menu `/` → « Prendre une photo », appareils tactiles) ; les images trop grandes (plus de 2560 px ou 1,5 Mo) sont réduites avant l'envoi, ce qui retire aussi leurs métadonnées, dont la **position GPS** ; une image plus petite qui contient une position GPS est réenregistrée elle aussi (réglage « Images », activé par défaut)
- **Modèles** de notes et **note du jour**
- Enregistrement automatique avec indicateur d'état

</td><td width="50%" valign="top">

### 🔗 Relier
- Liens `[[Note]]`, alias, titres, intégrations `![[…]]` **comme dans Obsidian**
- **Liens entrants** : quelles notes pointent ici ?
- Renommer ou déplacer : les liens sont mis à jour (après confirmation)
- **Étiquettes** `#tag` (texte et propriétés)
- **Liste des tâches** de toutes les notes

</td></tr>
<tr><td valign="top">

### 🎨 Dessiner
- **Excalidraw** intégré (`.excalidraw`)
- **draw.io** intégré (`.drawio.svg`, une image qui reste modifiable)
- Les deux sont servis localement, sans aucun service externe

</td><td valign="top">

### 🗂️ Organiser
- Arborescence avec **glisser-déposer** et **ordre manuel**
- **Favoris**, notes **récentes**, **sommaire** de la note
- **Recherche plein texte** filtrable par dossier et par étiquette
- **Corbeille** avec restauration, **historique des versions**

</td></tr>
<tr><td valign="top">

### 📱 Partout
- Interface pensée pour le **tactile** (iPhone, iPad) et pour l'ordinateur
- **Installable** comme une application (PWA)
- **7 thèmes** : clair, sépia, menthe, sombre, bleu nuit, noir, automatique
- Interface disponible en **français, anglais, espagnol et allemand** (au choix dans les Réglages, ou selon le navigateur)
- Raccourcis clavier (Ctrl+K, Alt+N, Alt+J…)
- **Export PDF** et impression

</td><td valign="top">

### 🔒 Sûr
- Compte unique, mot de passe en **argon2id**, **double authentification (TOTP)** facultative
- **Clés d'accès** (passkeys) : connexion par Face ID, Touch ID, empreinte ou clé de sécurité
- **Appareils connectés** visibles et déconnectables à distance ; **historique des connexions** et alerte des tentatives échouées
- Tentatives de connexion limitées, sessions signées, durée et inactivité réglables
- CSP stricte, rendu Markdown assaini
- Accès aux fichiers confiné au dossier des notes (`os.Root`)
- **Partage en lecture seule** par lien secret, facultatif et désactivable

</td></tr>
</table>

<div align="center">
<img src="docs/captures/lecture-sombre.png" alt="Vue lecture en thème sombre" width="440">
<img src="docs/captures/iphone.png" alt="L'application sur un téléphone" width="200">
</div>

## Utiliser l'application

| | |
|---|---|
| **Étiquettes** `#jardin` | classer les notes par thème → [guide](docs/guide/etiquettes.md) |
| **Liens** `[[Note]]` | relier les notes, afficher images et dessins → [guide](docs/guide/liens.md) |
| **Onglets** | plusieurs notes ouvertes, écran partagé → [guide](docs/guide/onglets.md) |
| **Texte enrichi** `/texte` | mettre en forme avec des boutons → [guide](docs/guide/texte-enrichi.md) |
| **Édition, Markdown, Lecture** | les trois façons d'afficher une note → [guide](docs/guide/mode-markdown.md) |
| **Mot de passe oublié** | clé de récupération, e-mail → [guide](docs/guide/recuperation.md) |

## Installation rapide

**Prérequis :** Docker. Pour un NAS Synology, utilisez Container Manager.

**1. Construire l'image**

```sh
git clone <adresse-du-dépôt> notes && cd notes
make docker        # ou : docker build -t notes-app:latest .
```

**2. Lancer le conteneur**

```sh
docker run -d --name notes \
  --read-only --security-opt no-new-privileges:true --memory 256m \
  -p 127.0.0.1:8090:8080 \
  -v /chemin/vers/mes/notes:/data/notes \
  -e NOTES_ORIGINE_PUBLIQUE=https://notes.exemple.fr \
  notes-app:latest
```

**3. Créer votre compte**

Au premier lancement, aucun compte n'existe (le journal du conteneur l'indique : « Aucun compte : ouvrez l'application pour le créer »). Ouvrez l'application : l'écran « Créer votre compte » demande l'identifiant et le mot de passe (12 caractères au moins, à confirmer) de votre choix, puis vous êtes connecté. L'application affiche ensuite une **clé de récupération**, une seule fois : notez-la en lieu sûr (gestionnaire de mots de passe ou papier) ; elle ne sert qu'à choisir un nouveau mot de passe si vous l'oubliez (voir [Mot de passe oublié](#mot-de-passe-oublié)). L'envoi d'e-mails de récupération peut être configuré ensuite (facultatif).

Tant que le compte n'existe pas, la première personne qui ouvre l'application le crée : créez-le juste après le premier lancement, **avant** de rendre l'application accessible depuis Internet.

**4. Le rendre accessible en HTTPS**

Placez un proxy inverse en HTTPS devant le conteneur : celui de DSM, Caddy, Nginx…
Pour Container Manager, un exemple complet et commenté se trouve dans [`deploy/compose.yaml`](deploy/compose.yaml).

## Venir d'Obsidian

Montez une **copie** de votre coffre en lecture seule, puis simulez d'abord l'import :

```sh
docker exec notes /app/notes import --from /data/import --to /data/notes --dry-run
```

La simulation n'écrit rien et produit un rapport :
- fichiers copiés et convertis ;
- liens résolus ou cassés ;
- dessins convertis.

Relancez la commande sans `--dry-run` quand le rapport vous convient. L'import est **idempotent** : le relancer ne crée pas de doublon.

## Réglages

Tous les réglages passent par des variables d'environnement, avec des valeurs par défaut sûres.

| Variable | Rôle | Défaut |
|---|---|---|
| `NOTES_ORIGINE_PUBLIQUE` | Adresse publique exacte (`https://…`) | *obligatoire* |
| `NOTES_UTILISATEUR` | Identifiant de connexion, **avec** `NOTES_MOT_DE_PASSE_EMPREINTE`. Les deux absentes : compte créé depuis l'interface au premier lancement (écran « Créer votre compte ») | facultatif |
| `NOTES_MOT_DE_PASSE_EMPREINTE` | Empreinte argon2id (`docker run --rm -it notes-app hash-password` ; dans un `compose.yaml`, doubler chaque `$`), **avec** `NOTES_UTILISATEUR`. Définies, elles remplacent le compte créé dans l'interface | facultatif |
| `NOTES_TOTP_SECRET` | Secret TOTP ; vide = désactivé | vide |
| `NOTES_CLE_SECRETE` | Secret facultatif (32 caractères au moins, ex. `openssl rand -base64 48`) ajouté aux clés des sessions, partages, clés de connecteur IA et clés d'accès. Le définir ou le changer **déconnecte toutes les sessions et invalide tous les liens de partage, toutes les clés de connecteur et toutes les clés d'accès** (à enregistrer de nouveau) | vide |
| `NOTES_PROXYS_CONFIANCE` | Proxys autorisés à fournir `X-Forwarded-For` (`aucun` pour n'en avoir aucun) | passerelle du conteneur |
| `PUID`, `PGID` | Compte propriétaire des fichiers | déduit du dossier des notes |
| `PGROUPES` | Groupes supplémentaires de ce compte (GID séparés par des virgules, ex. `100,101`) ; remplace la valeur par défaut | `PGID` et `101` (groupe « administrators » de Synology DSM, par qui les ACL des dossiers partagés accordent souvent l'écriture) |
| `NOTES_SESSION_DUREE_MAX` | Durée maximale d'une session : nombre suivi de `d` (jours), `h` (heures) ou `m` (minutes), ex. `30d`, `12h`, `1d12h`. Ancien nom `NOTES_SESSION_MAX` accepté | `30d` |
| `NOTES_SESSION_INACTIVITE` | Déconnexion après une période sans activité (même format, ex. `7d`) ; `0` = désactivée. Ne peut pas dépasser la durée maximale | `7d` |
| `NOTES_SESSIONS_PERSISTANTES` | Rester connecté après un redémarrage | `1` |
| `NOTES_PARTAGE` | Partage de notes par lien | `1` |
| `NOTES_CONNECTEUR_IA` | Connecteur IA (serveur MCP sur `/mcp`) | `1` |
| `NOTES_TELEVERSEMENT_MAX_MO` | Taille maximale d'un fichier envoyé | `20` |
| `NOTES_DOSSIER_PIECES_JOINTES` | Dossier des images et PDF ajoutés | `Pièces jointes` |
| `NOTES_DOSSIER` | Dossier des notes dans le conteneur | `/data/notes` |
| `NOTES_ADRESSE` | Adresse d'écoute dans le conteneur | `:8080` |
| `NOTES_JOURNAL` | Niveau de journal (`debug`, `info`…) | `info` |
| `NOTES_SMTP_SERVEUR` | Serveur d'e-mail (SMTP) pour les liens de récupération et les alertes. Définies, les variables `NOTES_SMTP_*` priment sur le réglage fait dans l'interface (affiché alors en lecture seule) | vide |
| `NOTES_SMTP_PORT` | Port SMTP | `587` (`465` avec `tls`, `25` avec `aucune`) |
| `NOTES_SMTP_SECURITE` | `tls` (TLS dès la connexion), `starttls` ou `aucune` (relais local) ; le certificat est toujours vérifié | `starttls` |
| `NOTES_SMTP_UTILISATEUR`, `NOTES_SMTP_MOT_DE_PASSE` | Identification SMTP (vide : aucune) | vide |
| `NOTES_SMTP_EXPEDITEUR` | Adresse de l'expéditeur | `NOTES_SMTP_UTILISATEUR` |
| `NOTES_EMAIL_RECUPERATION` | Adresse qui reçoit les liens de récupération et les alertes (obligatoire avec `NOTES_SMTP_SERVEUR`) | vide |

L'application crée un dossier caché `.notes-app/` dans le dossier des notes. Il contient les préférences partagées, l'historique des versions, le journal de la corbeille, les sessions, les partages et les clés du connecteur IA (empreintes seulement), l'historique des connexions (`connexions.json` : 50 dernières connexions, appareil, adresse IP masquée) les clés d'accès (`cles-acces.json` : clés publiques seulement, scellées par un HMAC) et, pour un compte créé depuis l'interface, le compte (`compte.json` : identifiant, empreinte argon2id du mot de passe, empreinte de la clé de récupération, réglage e-mail avec le mot de passe SMTP chiffré ; scellé par un HMAC, droits 0600). Un `compte.json` illisible ou modifié à la main empêche le démarrage (message explicite) : le serveur ne repasse jamais seul en mode installation. Au démarrage, le serveur vérifie aussi qu'il peut écrire dans le dossier des notes (il y crée `.notes-app/` et un fichier temporaire) ; sinon il refuse de démarrer et indique le compte et les groupes utilisés (`uid=… gid=… (groupes …)`) : donnez à ce compte les droits de lecture et d'écriture sur le dossier, ou indiquez `PUID`/`PGID`/`PGROUPES`.

Une durée invalide (`NOTES_SESSION_DUREE_MAX`, `NOTES_SESSION_INACTIVITE`) empêche le démarrage avec un message explicite. La politique en vigueur est affichée (en lecture seule) dans **Réglages → Sécurité**.

Les dossiers techniques du NAS Synology (`@eaDir`, `#recycle`, `#snapshot`) sont ignorés, comme les éléments cachés : ils n'apparaissent ni dans l'arborescence ni dans la recherche, et ne sont pas copiés par l'import.

## Sécurité de l'installation

- **Vérifiez que le reverse proxy transmet la vraie adresse du client.** Après l'installation, depuis une autre connexion (téléphone en 4G par exemple), envoyez une connexion volontairement fausse avec une adresse forgée :
  ```sh
  curl -s https://notes.exemple.fr/api/connexion -H 'Content-Type: application/json' \
    -H 'Origin: https://notes.exemple.fr' -H 'X-Forwarded-For: 1.2.3.4' \
    -d '{"identifiant":"essai","motDePasse":"faux"}'
  ```
  puis regardez le journal (`docker logs notes`) : la ligne « échec de connexion » doit afficher votre **vraie** adresse publique, ni `1.2.3.4` (en-tête forgé accepté) ni l'adresse du proxy (`NOTES_PROXYS_CONFIANCE` mal réglé : tous les visiteurs partageraient la même limitation des tentatives).
- **Mettez à jour régulièrement les images de base** épinglées par empreinte dans le `Dockerfile` (`golang:1.27-alpine`, `node:24-alpine`, `distroless`) pour profiter des correctifs de sécurité : `docker pull golang:1.27-alpine`, puis `docker inspect --format '{{index .RepoDigests 0}}' golang:1.27-alpine` donne la nouvelle empreinte (`sha256:…`) à recopier dans les lignes `FROM`, et reconstruisez l'image.
- **Activez la double authentification (TOTP)** si l'application est accessible depuis Internet.
- **Définissez `NOTES_CLE_SECRETE`** : sans elle, quelqu'un qui connaît votre `compose.yaml` et peut écrire dans le dossier des notes pourrait fabriquer une session.
- **Pouvoir écrire dans le dossier des notes équivaut à pouvoir prendre le compte** créé depuis l'interface : supprimer `.notes-app/compte.json` puis redémarrer le conteneur rouvre l'installation (le premier qui ouvre alors l'application crée le compte), comme c'était déjà le cas pour `sessions.json`. Avec `NOTES_CLE_SECRETE`, un `compte.json` fabriqué ou modifié est refusé, et le mot de passe SMTP enregistré est chiffré avec une clé qui en dépend (sans elle, ce chiffrement ne protège que d'une lecture distraite : la clé se déduit du fichier lui-même). Protégez l'accès en écriture au dossier partagé.
- **Une clé de connecteur IA en lecture lit tout le coffre** (la restriction à un dossier ne vaut que pour l'écriture) : ne la confiez qu'à un assistant à qui vous confiez toutes vos notes.

## Sécurité du compte (Réglages → Sécurité)

- **Appareils connectés** : chaque session ouverte, avec l'appareil reconnu (« iPhone · Safari »), la date de connexion, la dernière activité (mise à jour au plus toutes les 5 minutes) et l'adresse IP approximative (IPv4 sans son dernier nombre, IPv6 réduite à son préfixe /48 ; l'adresse complète n'est jamais enregistrée). Boutons **Déconnecter** et **Déconnecter tous les autres appareils**.
- **Connexions récentes** : les 50 dernières connexions réussies (date, appareil, adresse approximative, méthode : mot de passe, mot de passe + code, clé d'accès). Après chaque connexion, un bandeau discret rappelle la connexion précédente et signale, en évidence, les **tentatives échouées** depuis.
- **Clés d'accès (passkeys)** : se connecter avec Face ID, Touch ID, l'empreinte digitale ou une clé de sécurité, sans mot de passe ni code (la clé d'accès vérifie elle-même l'utilisateur ; c'est la méthode la plus sûre). Le mot de passe reste utilisable en secours. Ajouter une clé exige de ressaisir le mot de passe (et le code TOTP). Les clés d'accès demandent une adresse publique en **nom de domaine** (HTTPS), pas une adresse IP ; leur identifiant (RP ID) est le nom d'hôte de `NOTES_ORIGINE_PUBLIQUE` : **changer de nom de domaine rend les clés existantes inutilisables**. Changer le mot de passe ou le TOTP ne les retire pas ; changer `NOTES_CLE_SECRETE` (ou `NOTES_UTILISATEUR`) si. Sans `NOTES_CLE_SECRETE`, le sceau du fichier des clés protège peu (il ne dépend alors que de l'identifiant) : définissez-la.

## Mot de passe oublié

Pour un compte créé depuis l'interface (sans `NOTES_UTILISATEUR` ni `NOTES_MOT_DE_PASSE_EMPREINTE`) :

- **Changer de mot de passe** : Réglages → Sécurité → « Changer le mot de passe » (mot de passe actuel, code TOTP s'il est activé, nouveau mot de passe deux fois). Les autres appareils sont déconnectés ; partages, clés de connecteur et clés d'accès restent valables.
- **Clé de récupération** : donnée à la création du compte, une seule fois (bouton Copier, puis « J'ai noté ma clé ») ; seule son empreinte est enregistrée. Sur l'écran de connexion, « Mot de passe oublié ? » → clé + nouveau mot de passe : le mot de passe est changé, **tous les appareils sont déconnectés**, la clé utilisée cesse de fonctionner et une nouvelle est affichée. On peut en créer une nouvelle à tout moment dans Réglages → Sécurité (mot de passe redemandé).
- **Lien par e-mail (facultatif)** : si un serveur d'e-mail est configuré (Réglages → Sécurité → « E-mail de récupération », proposé aussi à la création du compte, ou variables `NOTES_SMTP_*`), « Mot de passe oublié ? » → « Recevoir un lien par e-mail » envoie un lien **à usage unique, valable 15 minutes** (3 envois par heure au plus ; la réponse est la même que l'e-mail soit configuré ou non). Le lien est construit avec `NOTES_ORIGINE_PUBLIQUE`. Un bouton « Envoyer un e-mail de test » vérifie le réglage et affiche l'erreur du serveur d'e-mail s'il y en a une. Pour Gmail ou Outlook, utilisez un mot de passe d'application.
- **Alertes** : si l'e-mail est configuré, un message prévient quand le mot de passe ou la clé de récupération change.
- Les tentatives (clé de récupération, lien) sont comptées par la même limitation que la connexion et apparaissent dans les connexions récentes.

Pour un compte défini par `NOTES_UTILISATEUR` et `NOTES_MOT_DE_PASSE_EMPREINTE`, le mot de passe se change dans la configuration (nouvelle empreinte avec `hash-password`, puis redémarrage) ; la récupération depuis l'interface n'est pas proposée.

## Connecteur IA

L'application elle-même ne contient aucune IA. Mais vous pouvez brancher un **assistant IA** externe sur vos notes (Claude, ChatGPT, Cursor, ou tout client compatible **MCP**, le *Model Context Protocol*), pour qu'il les cherche et les lise quand vous lui posez une question — par exemple « qu'avais-je noté sur la chaudière l'hiver dernier ? » ou « résume mes notes sur le projet X ».

**Attention :** quand vous posez une question à l'assistant, les notes qu'il cherche et lit sont **envoyées au fournisseur d'IA** de cet assistant et traitées selon ses conditions. Ne branchez qu'un assistant à qui vous confiez ce contenu, et révoquez sa clé quand vous ne l'utilisez plus.

**Créer une clé :** menu du compte → **Connecteur IA** → donnez-lui un nom, choisissez *Lecture seule* ou *Lecture et écriture* (éventuellement limitée à un dossier, par exemple `Inbox` : l'assistant ne peut alors modifier que les notes de ce dossier, mais lit toujours tout), confirmez avec votre mot de passe (et le code TOTP s'il est activé), puis **Créer la clé**. La clé et la configuration toute prête ne sont affichées **qu'une seule fois** : copiez-les tout de suite. Seule une empreinte de la clé est enregistrée (dans `.notes-app/connecteurs.json`) ; changer le mot de passe du compte révoque toutes les clés.

**Ce que l'assistant peut faire :**

- toujours : chercher dans les notes (`search_notes`, avec filtres de dossier, d'étiquette et de tri), lire une note (`read_note`, 200 Kio au plus), lister les notes et dossiers, les étiquettes, les notes d'une étiquette, les tâches, les liens entrants, et lire la note du jour ;
- avec une clé *Lecture et écriture* seulement : créer une nouvelle note (`create_note`, n'écrase jamais), ajouter du texte à la fin d'une note (`append_to_note`, respecte les fins de ligne du fichier et garde la version précédente dans l'historique), cocher ou décocher une tâche (`set_task`). Il ne peut jamais supprimer, renommer ni écraser une note, ni toucher aux fichiers cachés, à la corbeille ou à `.notes-app/`. Chaque modification est notée dans le journal avec l'identifiant de la clé (jamais la clé elle-même), et une clé ne peut pas faire plus de 30 modifications par minute. Laissez activée, dans votre assistant, la demande de confirmation avant les outils d'écriture.

**Configuration du client** (remplacez l'adresse et la clé) :

```json
{
  "mcpServers": {
    "notes": {
      "type": "http",
      "url": "https://notes.exemple.fr/mcp",
      "headers": { "Authorization": "Bearer VOTRE-CLÉ" }
    }
  }
}
```

Claude Code (la clé reste alors dans l'historique du terminal : effacez-la ensuite, ou passez par le fichier de configuration) :

```sh
claude mcp add --transport http notes https://notes.exemple.fr/mcp --header "Authorization: Bearer VOTRE-CLÉ"
```

Pour un client qui ne permet pas d'ajouter un en-tête, utilisez l'adresse qui contient la clé : `https://notes.exemple.fr/mcp/VOTRE-CLÉ`. La clé fait alors partie de l'adresse : elle sera écrite dans les journaux du reverse proxy et conservée chez le fournisseur de l'assistant. Préférez l'en-tête `Authorization: Bearer` dès que possible.

Le connecteur utilise le transport MCP « Streamable HTTP » (`POST /mcp`, réponses JSON). Il s'authentifie par une **clé fixe** : il fonctionne avec les clients qui acceptent un en-tête ou une adresse personnalisés (Claude Code, Cursor, VS Code et la plupart des outils MCP ; pour un client qui ne lance que des serveurs locaux, comme certaines versions de Claude Desktop, passez par un pont local tel que `mcp-remote`). Les clients qui exigent une connexion OAuth (par exemple les connecteurs ajoutés depuis une interface web) ne sont pas encore pris en charge. Pour désactiver complètement la fonction : `NOTES_CONNECTEUR_IA=0`.

## Sous le capot

| Partie | Technologie |
|---|---|
| Serveur de notes | Go (bibliothèque standard en priorité), un seul binaire |
| Interface | React 19, TypeScript strict, Vite |
| Éditeur | CodeMirror 6 |
| Rendu | markdown-it + DOMPurify |
| Dessins | Excalidraw, draw.io, servis localement |
| Image | Docker multi-étapes, *distroless*, environ 35 Mo ; démarre en root le temps de lire à qui appartiennent les notes, puis prend ce compte sans aucun privilège |
| Mémoire | environ 7 Mo au repos (46 notes) ; pic mesuré à 206 Mo sous forte charge (40 lectures et 25 écritures de 9 Mo simultanées) ; limite conseillée 256 Mo |

```sh
make verifier   # formatage, analyse statique, types et tests (serveur + interface)
make build      # binaire bin/notes avec l'interface intégrée
```

## Licence

Copyright © 2026 Yoann Lecrivain. Distribué sous licence [GNU AGPL v3](LICENSE).

En pratique : vous pouvez librement utiliser, installer chez vous, étudier et modifier l'application. Si vous distribuez une version modifiée, ou si vous la proposez à d'autres personnes comme service en ligne, vous devez publier son code source sous la même licence.

## Mentions

Ce projet n'est ni affilié à Obsidian, ni à Excalidraw, ni à draw.io (JGraph), ni approuvé par eux. Ces noms sont cités pour indiquer la compatibilité.
