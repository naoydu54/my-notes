#!/bin/sh
# Prépare les fichiers de l'éditeur de diagrammes draw.io servis par le serveur
# de notes (mode embarqué : embed=1&proto=json), dans
# server/internal/interfaceweb/dist/drawio/ (non versionné).
#
# Utilisation :
#   scripts/drawio.sh [chemin/vers/draw.war] [dossier/de/sortie]
# Sans chemin, draw.war est téléchargé depuis les publications officielles de
# draw.io sur GitHub. Dans tous les cas, son empreinte SHA-256 est vérifiée :
# un fichier différent de celui attendu est refusé.
#
# Seul le nécessaire est gardé (liste blanche ci-dessous) ; js/PreConfig.js,
# js/PostConfig.js et index.html sont remplacés par ceux de scripts/drawio/,
# et styles/notes-app.css (ajustements de l'interface) y est ajouté.
# Les gros fichiers texte sont compressés (gzip -9) et SEULE la version
# compressée est gardée : le serveur l'envoie telle quelle, ou la décompresse
# au fil de l'envoi pour un navigateur sans gzip.
#
# Dépendances : sh, unzip, sha256sum, gzip, find (et wget ou curl sans chemin).
# Aucun script de draw.io n'est exécuté ici.
set -eu

VERSION_DRAWIO=32.8.8
SHA256_DRAWIO=cc6328e611ed6c5ccb9d8573ddbe07c5c3f0b4f6a37dde02eb01ff81e121ef98
URL_DRAWIO="https://github.com/jgraph/drawio/releases/download/v${VERSION_DRAWIO}/draw.war"

ici=$(cd "$(dirname "$0")" && pwd)
racine=$(cd "$ici/.." && pwd)
war=${1:-}
sortie=${2:-"$racine/server/internal/interfaceweb/dist/drawio"}

travail=$(mktemp -d)
trap 'rm -rf "$travail"' EXIT INT TERM

if [ -z "$war" ]; then
	war="$travail/draw.war"
	echo "Téléchargement de draw.io $VERSION_DRAWIO…"
	if command -v wget >/dev/null 2>&1; then
		wget -q -O "$war" "$URL_DRAWIO"
	else
		curl -fsSL -o "$war" "$URL_DRAWIO"
	fi
fi

echo "$SHA256_DRAWIO  $war" | sha256sum -c - >/dev/null 2>&1 || {
	echo "ERREUR : l'empreinte SHA-256 de $war ne correspond pas à draw.io $VERSION_DRAWIO." >&2
	exit 1
}

# Liste blanche : fichiers utilisés par l'éditeur embarqué (relevés en
# chargeant l'éditeur et en utilisant ses fonctions ; voir docs/avancement.md).
#   js/bootstrap.js, js/main.js      : démarrage
#   js/app.min.js                    : éditeur (mxGraph compris)
#   js/shapes-14-6-5.min.js, js/stencils.min.js, js/extensions.min.js :
#                                      formes et extensions, chargées au démarrage
#   styles/                          : feuilles de style, police « main levée »
#   resources/dia.txt, dia_fr.txt, dia_es.txt, dia_de.txt :
#                                      textes (anglais de base, français,
#                                      espagnol, allemand)
#   images/                          : icônes de l'interface (sans les aperçus
#                                      sidebar-*.png du dialogue « Plus de formes »
#                                      complet, jamais affiché hors ligne)
#   img/lib/, img/clipart/Gear_128x128.png : images des bibliothèques de formes
#   mxgraph/css, mxgraph/images      : feuilles de style et icônes de mxGraph
# Non repris, entre autres : WEB-INF, META-INF, service worker et workbox,
# modèles (templates), extensions (plugins), connecteurs (connect, OneDrive,
# Teams, Trello, Monday, import Visio), formules (math4), visionneuses
# (viewer*.min.js, integrate.min.js), sources non compilées (js/diagramly,
# js/grapheditor, mxgraph/src), formes non compilées (shapes, stencils : déjà
# dans stencils.min.js et shapes-14-6-5.min.js), autres langues, fichiers .map.
mkdir "$travail/war"
unzip -q "$war" \
	'js/bootstrap.js' 'js/main.js' 'js/app.min.js' \
	'js/shapes-14-6-5.min.js' 'js/stencils.min.js' 'js/extensions.min.js' \
	'styles/*' 'resources/dia.txt' 'resources/dia_fr.txt' \
	'resources/dia_es.txt' 'resources/dia_de.txt' \
	'images/*' 'img/lib/*' 'img/clipart/Gear_128x128.png' \
	'mxgraph/css/*' 'mxgraph/images/*' \
	-x 'images/sidebar-*' 'images/manifest.json' 'images/browserconfig.xml' \
	'styles/default-old.xml' \
	-d "$travail/war"

w="$travail/war"

# Fichiers propres au serveur de notes.
cp "$ici/drawio/index.html" "$w/index.html"
cp "$ici/drawio/PreConfig.js" "$w/js/PreConfig.js"
cp "$ici/drawio/PostConfig.js" "$w/js/PostConfig.js"
# Feuille de style propre (masque le lien vers GitHub de l'interface).
cp "$ici/drawio/notes-app.css" "$w/styles/notes-app.css"
# Licence de draw.io (Apache 2.0), conservée avec les fichiers redistribués.
printf '%s\n' "draw.io $VERSION_DRAWIO (https://github.com/jgraph/drawio)" \
	"Copyright (c) 2006-2026 JGraph Ltd, draw.io AG." \
	"Distribué sous licence Apache 2.0 : https://www.apache.org/licenses/LICENSE-2.0" \
	"Fichiers d'origine non modifiés, sauf index.html, js/PreConfig.js et js/PostConfig.js" \
	"(remplacés) et styles/notes-app.css (ajouté) ; une partie des fichiers d'origine n'est pas reprise." >"$w/LICENCE-drawio.txt"

# Compression des fichiers texte de plus de 1 Kio (seule la version
# compressée est gardée). gzip -n : sans nom ni date, résultat reproductible.
find "$w" -type f \( -name '*.js' -o -name '*.css' -o -name '*.txt' -o -name '*.xml' \
	-o -name '*.svg' -o -name '*.html' -o -name '*.json' -o -name '*.ttf' \) -size +1k \
	! -name 'index.html' ! -name 'LICENCE-drawio.txt' -exec gzip -9 -n {} +

# Identifiant de cette préparation (version + empreinte de tous les fichiers),
# utilisé par le serveur dans l'adresse des fichiers.
empreinte=$(cd "$w" && find . -type f -exec sha256sum {} + | LC_ALL=C sort -k2 | sha256sum | cut -c1-12)
printf '%s-%s\n' "$VERSION_DRAWIO" "$empreinte" >"$w/VERSION"

rm -rf "$sortie"
mkdir -p "$(dirname "$sortie")"
mv "$w" "$sortie"
echo "draw.io $VERSION_DRAWIO prêt dans $sortie ($(du -sh "$sortie" | cut -f1), $(find "$sortie" -type f | wc -l) fichiers)."
