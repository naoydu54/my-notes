package web

import (
	"io"
	"math"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"notes-app/server/internal/auth"
	"notes-app/server/internal/fichiers"
	"notes-app/server/internal/liens"
)

// Partage d'une note en lecture seule (désactivable par NOTES_PARTAGE=0 :
// toutes ces routes renvoient alors 404).

// durees : durées de partage acceptées (0 = illimité).
var durees = map[string]time.Duration{
	"1j":       24 * time.Hour,
	"7j":       7 * 24 * time.Hour,
	"30j":      30 * 24 * time.Hour,
	"illimite": 0,
}

// typesPartageables : pièces jointes qu'une page partagée peut afficher.
var typesPartageables = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".svg": true, ".pdf": true,
}

const messagePartageInconnu = "Ce lien de partage n'existe pas ou a expiré."

// maxRequetesPubliques : requêtes publiques (/api/public/…) analysées en même
// temps ; au-delà, attente bornée par attentePublique, puis 503.
const maxRequetesPubliques = 4

// attentePublique : attente maximale d'une place (variable pour les tests).
var attentePublique = 2 * time.Second

// prendrePlacePublique réserve une place parmi les requêtes publiques. Si
// aucune ne se libère à temps, répond 503 et renvoie nil. Sinon, appeler la
// fonction renvoyée (une seule fois) pour libérer la place.
func (s *Serveur) prendrePlacePublique(w http.ResponseWriter, r *http.Request) func() {
	minuteur := time.NewTimer(attentePublique)
	defer minuteur.Stop()
	select {
	case s.publiques <- struct{}{}:
		var une sync.Once
		return func() { une.Do(func() { <-s.publiques }) }
	case <-minuteur.C:
		enTetesPublics(w)
		w.Header().Set("Retry-After", "2")
		erreurJSON(w, r, http.StatusServiceUnavailable, "Serveur occupé, réessayez dans un instant.")
		return nil
	case <-r.Context().Done():
		return nil
	}
}

// routesPartage enregistre les routes du partage (si activé).
func (s *Serveur) routesPartage(mux *http.ServeMux) {
	if !s.cfg.Partage {
		// Sans cela, /partage/… serait servi par l'interface (adresse sans extension).
		mux.HandleFunc("/partage/", http.NotFound)
		return
	}
	route := func(motif string, h http.HandlerFunc) {
		mux.Handle(motif, s.exigerSession(h))
	}
	route("GET /api/partages", s.listerPartages)
	route("POST /api/partages", s.creerPartage)
	route("POST /api/partages/supprimer", s.supprimerPartage)
	route("POST /api/partages/supprimer-invalides", s.supprimerPartagesInvalides)
	route("POST /api/partages/reactiver", s.reactiverPartage)

	mux.HandleFunc("GET /partage/", s.pagePartage)
	mux.HandleFunc("GET /api/public/{jeton}", s.notePublique)
	mux.HandleFunc("GET /api/public/{jeton}/brut", s.brutPublic)
}

// listerPartages : GET /api/partages → {"partages": [{"id", "chemin",
// "cree", "expire"}]} (expire : null si illimité).
func (s *Serveur) listerPartages(w http.ResponseWriter, r *http.Request) {
	liste, err := s.notes.ListerPartages()
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"partages": liste})
}

type demandePartage struct {
	Chemin string `json:"chemin"`
	Duree  string `json:"duree"`
}

// creerPartage : POST /api/partages {"chemin", "duree": "1j"|"7j"|"30j"|
// "illimite"} → {"id", "url"}. Le lien n'est renvoyé qu'ici, une seule fois.
func (s *Serveur) creerPartage(w http.ResponseWriter, r *http.Request) {
	var d demandePartage
	if !lireJSON(w, r, &d) {
		return
	}
	duree, ok := durees[d.Duree]
	if !ok {
		erreurJSON(w, r, http.StatusBadRequest, "Durée invalide : choisissez « 1j » (1 jour), « 7j » (7 jours), « 30j » (30 jours) ou « illimite » (sans limite).")
		return
	}
	id, jeton, err := s.notes.CreerPartage(d.Chemin, duree)
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]string{"id": id, "url": s.cfg.OriginePublique + "/partage/" + jeton})
}

type demandeID struct {
	ID string `json:"id"`
}

// supprimerPartage : POST /api/partages/supprimer {"id"} → {"ok": true} ;
// 404 si le partage n'existe pas.
func (s *Serveur) supprimerPartage(w http.ResponseWriter, r *http.Request) {
	var d demandeID
	if !lireJSON(w, r, &d) {
		return
	}
	if err := s.notes.SupprimerPartage(d.ID); err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// reactiverPartage : POST /api/partages/reactiver {"id"} → {"ok": true}.
// Confirme un partage « à confirmer » (note remplacée hors de
// l'application) : le lien montre de nouveau la note, dans son état actuel.
// 404 si le partage n'existe pas, 400 s'il n'est pas à confirmer.
func (s *Serveur) reactiverPartage(w http.ResponseWriter, r *http.Request) {
	var d demandeID
	if !lireJSON(w, r, &d) {
		return
	}
	if err := s.notes.ReactiverPartage(d.ID); err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// supprimerPartagesInvalides : POST /api/partages/supprimer-invalides →
// {"supprimes": n} (partages créés avec une autre clé de signature).
func (s *Serveur) supprimerPartagesInvalides(w http.ResponseWriter, r *http.Request) {
	n, err := s.notes.SupprimerPartagesInvalides()
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]int{"supprimes": n})
}

// --- Routes publiques (sans session) ---------------------------------------------

// enTetesPublics : les pages et données partagées ne sont ni indexées ni
// mises en cache.
func enTetesPublics(w http.ResponseWriter) {
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Cache-Control", "no-store")
}

// pagePartage : GET /partage/{jeton} sert la page de l'interface, qui lit
// ensuite la note par /api/public/{jeton}.
func (s *Serveur) pagePartage(w http.ResponseWriter, r *http.Request) {
	enTetesPublics(w)
	if s.interf == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, pageSansInterface)
		return
	}
	if !s.servirFichierCache(w, r, "index.html", "no-store") {
		http.NotFound(w, r)
	}
}

// notePartagee vérifie le jeton de la requête. Les échecs sont comptés par
// un limiteur propre au partage (par IP réelle, distinct de celui de la
// connexion) : une adresse qui essaie des
// jetons en rafale est bloquée. Renvoie false si la réponse est déjà écrite.
func (s *Serveur) notePartagee(w http.ResponseWriter, r *http.Request) (string, bool) {
	enTetesPublics(w)
	cle := auth.CleLimitation(auth.IPReelle(r, s.cfg.ProxysConfiance))
	if bloque, reste := s.limiteurPartage.Bloque(cle); bloque {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(reste.Seconds()))))
		erreurJSON(w, r, http.StatusTooManyRequests, "Trop de tentatives. Réessayez dans "+formaterDuree(reste)+".")
		return "", false
	}
	chemin, ok := s.notes.NotePartagee(r.PathValue("jeton"))
	if !ok {
		s.limiteurPartage.Echec(cle)
		erreurJSON(w, r, http.StatusNotFound, messagePartageInconnu)
		return "", false
	}
	return chemin, true
}

// notePublique : GET /api/public/{jeton} → {"nom", "contenu"}.
func (s *Serveur) notePublique(w http.ResponseWriter, r *http.Request) {
	liberer := s.prendrePlacePublique(w, r)
	if liberer == nil {
		return
	}
	defer liberer()
	chemin, ok := s.notePartagee(w, r)
	if !ok {
		return
	}
	libererLecture := s.placeLectureVolumineuse(w, r, chemin)
	if libererLecture == nil {
		return
	}
	defer libererLecture()
	contenu, _, err := s.notes.Lire(chemin)
	if err != nil {
		erreurJSON(w, r, http.StatusNotFound, messagePartageInconnu)
		return
	}
	nom := strings.TrimSuffix(path.Base(chemin), path.Ext(chemin))
	// Les commentaires « %% … %% » ne sont jamais transmis : ils ne sont pas
	// affichés, et leur texte (ou leurs pièces jointes) ne doit pas fuiter.
	ecrireJSON(w, http.StatusOK, map[string]string{"nom": nom, "contenu": string(liens.MasquerCommentaires(contenu))})
}

// brutPublic : GET /api/public/{jeton}/brut?chemin= sert une image ou un PDF
// que la note partagée intègre ou lie. chemin est soit le chemin du fichier,
// soit la cible du lien telle qu'écrite dans la note (résolue depuis la
// note). Tout autre fichier, et toute note, est refusé (404).
func (s *Serveur) brutPublic(w http.ResponseWriter, r *http.Request) {
	liberer := s.prendrePlacePublique(w, r)
	if liberer == nil {
		return
	}
	defer liberer() // au plus tard ; libérée avant l'envoi du fichier
	note, ok := s.notePartagee(w, r)
	if !ok {
		return
	}
	introuvable := func() { erreurJSON(w, r, http.StatusNotFound, "Fichier introuvable.") }
	contenu, _, err := s.notes.Lire(note)
	if err != nil {
		introuvable()
		return
	}
	autorises := map[string]bool{}
	resolveur := s.notes.Resolveur()
	// Une pièce jointe citée seulement dans un commentaire n'est pas servie.
	for _, l := range liens.Analyser(liens.SansCommentaires(contenu)) {
		if p, ok := resolveur.Resoudre(l.Cible, note); ok && typesPartageables[strings.ToLower(path.Ext(p))] {
			autorises[p] = true
		}
	}
	demande := r.URL.Query().Get("chemin")
	cible := demande
	if !autorises[cible] {
		p, ok, err := s.notes.ResoudreLien(demande, note)
		if err != nil || !ok || !autorises[p] {
			introuvable()
			return
		}
		cible = p
	}
	f, info, err := s.notes.OuvrirBrut(cible)
	if err != nil {
		introuvable()
		return
	}
	defer f.Close()
	// L'autorisation est vérifiée : l'envoi (qui peut être lent) ne bloque
	// pas les autres visiteurs.
	liberer()
	s.servirBrut(w, r, f, info)
}

// Vérification à la compilation : le service de fichiers sert de stockage
// des sessions.
var _ auth.Stockage = (*fichiers.Service)(nil)
