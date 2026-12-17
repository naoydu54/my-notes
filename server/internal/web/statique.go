package web

import (
	"bytes"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

const pageSansInterface = `<!DOCTYPE html>
<html lang="fr"><head><meta charset="utf-8"><title>Notes</title></head>
<body><h1>Interface non compilée</h1>
<p>Le serveur de notes fonctionne, mais l'interface n'a pas été intégrée au binaire.
Construisez-la avec <code>make web</code> puis recompilez.</p></body></html>
`

// typesStatiques : type MIME des fichiers de l'interface, fixé ici plutôt que
// déduit de la table du système (l'image Docker n'a pas de /etc/mime.types,
// et la table intégrée à Go ignore les polices). Avec « nosniff », un type
// faux ou absent peut faire refuser un script, une feuille de style ou un
// module WebAssembly par le navigateur.
var typesStatiques = map[string]string{
	".html":        "text/html; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".json":        "application/json",
	".map":         "application/json",
	".webmanifest": "application/manifest+json",
	".wasm":        "application/wasm",
	".woff2":       "font/woff2",
	".woff":        "font/woff",
	".ttf":         "font/ttf",
	".otf":         "font/otf",
	".svg":         "image/svg+xml",
	".png":         "image/png",
	".jpg":         "image/jpeg",
	".jpeg":        "image/jpeg",
	".gif":         "image/gif",
	".webp":        "image/webp",
	".avif":        "image/avif",
	".ico":         "image/x-icon",
	".txt":         "text/plain; charset=utf-8",
	".xml":         "application/xml",
}

// statique sert l'interface compilée. Toute adresse inconnue sans extension
// renvoie index.html (l'interface gère alors elle-même la navigation).
// Les dossiers ne sont jamais listés.
func (s *Serveur) statique(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Méthode non autorisée", http.StatusMethodNotAllowed)
		return
	}
	if s.interf == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, pageSansInterface)
		return
	}

	// path.Clean sur un chemin commençant par « / » ne peut pas remonter au-dessus de la racine.
	nom := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if nom == "" {
		nom = "index.html"
	}
	if s.servirFichier(w, r, nom) {
		return
	}
	if path.Ext(nom) != "" {
		http.NotFound(w, r)
		return
	}
	if !s.servirFichier(w, r, "index.html") {
		http.NotFound(w, r)
	}
}

// servirFichier sert un fichier régulier de l'interface ; false s'il n'existe pas.
func (s *Serveur) servirFichier(w http.ResponseWriter, r *http.Request, nom string) bool {
	return s.servirFichierCache(w, r, nom, "")
}

// servirFichierCache : comme servirFichier ; cache non vide impose la valeur
// de Cache-Control.
func (s *Serveur) servirFichierCache(w http.ResponseWriter, r *http.Request, nom, cache string) bool {
	if !fs.ValidPath(nom) {
		return false
	}
	info, err := fs.Stat(s.interf, nom)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	contenu, err := fs.ReadFile(s.interf, nom)
	if err != nil {
		return false
	}
	if cache != "" {
		w.Header().Set("Cache-Control", cache)
	} else if strings.HasPrefix(nom, "assets/") {
		// Fichiers dont le nom contient une empreinte : cache long.
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if t, ok := typesStatiques[strings.ToLower(path.Ext(nom))]; ok {
		w.Header().Set("Content-Type", t)
	}
	http.ServeContent(w, r, nom, time.Time{}, bytes.NewReader(contenu))
	return true
}
