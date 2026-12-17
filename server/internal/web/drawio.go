package web

import (
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

// timeZero : les fichiers intégrés n'ont pas de date ; l'adresse versionnée
// suffit à la validation du cache.
var timeZero time.Time

// Éditeur de diagrammes draw.io, servi sous /drawio/<version>/… et ouvert par
// l'interface dans un cadre (iframe) ISOLÉ : attribut sandbox sans
// allow-same-origin côté interface, et directive « sandbox » de la CSP
// ci-dessous (qui s'applique même si la page est ouverte hors du cadre).
// draw.io tourne ainsi dans une origine opaque : une faille dans son code ne
// donne accès ni au cookie de session, ni à l'API, ni à la page de
// l'application ; il ne communique qu'avec elle, par postMessage.
//
// - Fichiers servis EN FLUX depuis les fichiers intégrés au binaire
//   (http.ServeContent sur le fichier ouvert, jamais lu en entier en mémoire) :
//   app.min.js pèse plus de 10 Mo.
// - Les gros fichiers texte ne sont présents que compressés (« x.js.gz »,
//   préparés par scripts/drawio.sh) : envoyés tels quels au navigateur qui
//   accepte gzip (tous les navigateurs actuels), décompressés au fil de l'envoi
//   sinon.
// - La version fait partie de l'adresse : cache long sans risque de mélanger
//   d'anciens et de nouveaux fichiers après une mise à jour.
// - SANS session : ce sont les fichiers publics de draw.io (Apache 2.0), sans
//   aucune donnée de l'utilisateur, et un cadre d'origine opaque n'envoie pas
//   le cookie de session (SameSite=Strict). Pour la même raison, ils sont
//   autorisés en lecture depuis une autre origine (CORS « * » sans
//   identifiants, Cross-Origin-Resource-Policy « cross-origin ») : draw.io
//   charge ses textes par XMLHttpRequest depuis son origine opaque.
// - index.html n'est servi que pour être affiché dans un cadre
//   (Sec-Fetch-Dest) ; politique de sécurité du contenu propre à draw.io
//   (voir PolitiqueDrawio).

// PolitiqueDrawio : Content-Security-Policy des pages et fichiers de draw.io.
// Plus souple que celle de l'application sur un seul point : les styles en
// ligne ('unsafe-inline' pour style-src), que draw.io utilise partout dans son
// interface (attributs style). Aucun script en ligne, pas d'eval, aucune
// ressource externe : toute tentative d'appel à un service en ligne (Google,
// Microsoft, polices, IA, statistiques…) est bloquée par le navigateur.
// Pas de travailleurs ni de cadres (draw.io n'en utilise pas ici). La directive
// sandbox isole la page (origine opaque) même ouverte hors du cadre de
// l'application : scripts, fenêtres (impression, export) et boîtes de dialogue
// seulement ; ni même origine, ni formulaires, ni navigation de la page.
const PolitiqueDrawio = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; media-src 'self' data: blob:; " +
	"worker-src 'none'; frame-src 'none'; child-src 'none'; frame-ancestors 'self'; " +
	"object-src 'none'; base-uri 'self'; form-action 'none'; manifest-src 'none'; " +
	"sandbox allow-scripts allow-popups allow-modals allow-downloads"

// prefixeDrawio : début des adresses de draw.io.
const prefixeDrawio = "/drawio/"

// CacheDrawio : fichiers rangés sous une adresse versionnée (« private » :
// gardés par le navigateur seulement, pas par un cache partagé).
const CacheDrawio = "private, max-age=31536000, immutable"

// DefinirDrawio indique les fichiers de draw.io et leur version (adresse).
// fichiers nil ou version vide : draw.io indisponible.
func (s *Serveur) DefinirDrawio(fichiers fs.FS, version string) {
	if fichiers == nil || version == "" {
		s.drawio, s.versionDrawio = nil, ""
		return
	}
	s.drawio, s.versionDrawio = fichiers, version
}

// servirDrawio sert un fichier de draw.io (route publique, voir plus haut).
func (s *Serveur) servirDrawio(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", PolitiqueDrawio)
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	h.Set("Access-Control-Allow-Origin", "*")
	if s.drawio == nil {
		texteErreur(w, r, http.StatusNotFound, "L'éditeur de diagrammes draw.io n'est pas installé sur ce serveur.")
		return
	}
	reste := strings.TrimPrefix(r.URL.Path, prefixeDrawio)
	version, nom, avecBarre := strings.Cut(reste, "/")
	if !avecBarre || version != s.versionDrawio {
		// Ancienne version (page ouverte avant une mise à jour) ou adresse inventée.
		texteErreur(w, r, http.StatusNotFound, "Version de draw.io inconnue : rechargez la page.")
		return
	}
	// Aucun « .. » (même encodé) : draw.io n'en a jamais besoin. path.Clean
	// sur un chemin commençant par « / » ne peut de toute façon pas remonter
	// au-dessus de la racine des fichiers de draw.io.
	if strings.Contains(nom, "..") {
		http.NotFound(w, r)
		return
	}
	nom = strings.TrimPrefix(path.Clean("/"+nom), "/")
	if nom == "" {
		nom = "index.html"
	}
	// Fichiers cachés (dont VERSION n'est pas un) et chemins invalides : refusés.
	if !fs.ValidPath(nom) || strings.HasPrefix(path.Base(nom), ".") || strings.HasSuffix(nom, ".gz") {
		http.NotFound(w, r)
		return
	}
	// La page de draw.io n'est servie que pour un cadre : pas d'ouverture
	// directe, ni d'inclusion comme objet ou script. Les navigateurs qui
	// n'envoient pas Sec-Fetch-Dest restent protégés par la directive sandbox.
	if strings.HasSuffix(nom, ".html") {
		if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" && dest != "iframe" {
			http.NotFound(w, r)
			return
		}
	}
	if !s.servirFichierDrawio(w, r, nom) {
		http.NotFound(w, r)
	}
}

// servirFichierDrawio sert nom, ou sa version compressée nom.gz ; false si
// aucun des deux n'existe.
func (s *Serveur) servirFichierDrawio(w http.ResponseWriter, r *http.Request, nom string) bool {
	h := w.Header()
	type_ := typesStatiques[strings.ToLower(path.Ext(nom))]
	if type_ == "" {
		type_ = "application/octet-stream"
	}

	cache := CacheDrawio
	if strings.HasSuffix(nom, ".html") {
		// Réponse qui dépend de Sec-Fetch-Dest : jamais reprise du cache pour
		// une ouverture hors cadre.
		cache = "no-cache"
		h.Add("Vary", "Sec-Fetch-Dest")
	}

	if f, ok := ouvrirRegulier(s.drawio, nom); ok {
		defer f.Close()
		h.Set("Content-Type", type_)
		h.Set("Cache-Control", cache)
		http.ServeContent(w, r, nom, timeZero, f)
		return true
	}

	f, ok := ouvrirRegulier(s.drawio, nom+".gz")
	if !ok {
		return false
	}
	defer f.Close()
	h.Set("Content-Type", type_)
	h.Set("Cache-Control", cache)
	h.Add("Vary", "Accept-Encoding")
	if accepteGzip(r.Header.Get("Accept-Encoding")) {
		h.Set("Content-Encoding", "gzip")
		http.ServeContent(w, r, nom, timeZero, f)
		return true
	}
	// Navigateur sans gzip (rare) : décompression au fil de l'envoi, sans
	// plages d'octets (la taille n'est pas connue d'avance).
	zr, err := gzip.NewReader(f)
	if err != nil {
		texteErreur(w, r, http.StatusInternalServerError, "Fichier de draw.io illisible.")
		return true
	}
	defer zr.Close()
	h.Del("Accept-Ranges")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, zr)
	}
	return true
}

// fichierLisible : fichier ouvert dans lequel http.ServeContent peut se déplacer.
type fichierLisible interface {
	io.ReadSeeker
	io.Closer
}

// ouvrirRegulier ouvre un fichier régulier qui permet de se déplacer
// (les fichiers intégrés par embed le permettent).
func ouvrirRegulier(fsys fs.FS, nom string) (fichierLisible, bool) {
	f, err := fsys.Open(nom)
	if err != nil {
		return nil, false
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, false
	}
	rs, ok := f.(fichierLisible)
	if !ok {
		_ = f.Close()
		return nil, false
	}
	return rs, true
}

// accepteGzip indique si l'en-tête Accept-Encoding autorise gzip (« gzip »,
// « x-gzip » ou « * », sans « q=0 »).
func accepteGzip(entete string) bool {
	etoile := false
	for _, partie := range strings.Split(entete, ",") {
		codage, params, _ := strings.Cut(strings.TrimSpace(partie), ";")
		codage = strings.ToLower(strings.TrimSpace(codage))
		q := 1.0
		for _, p := range strings.Split(params, ";") {
			cle, val, ok := strings.Cut(strings.TrimSpace(p), "=")
			if ok && strings.EqualFold(strings.TrimSpace(cle), "q") {
				if v, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil {
					q = v
				}
			}
		}
		switch codage {
		case "gzip", "x-gzip":
			return q > 0
		case "*":
			etoile = q > 0
		}
	}
	return etoile
}

// texteErreur répond par un court message en texte brut (pages du cadre draw.io).
func texteErreur(w http.ResponseWriter, r *http.Request, statut int, message string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(statut)
	_, _ = io.WriteString(w, messagePour(r, message)+"\n")
}
