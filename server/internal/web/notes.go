package web

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"notes-app/server/internal/fichiers"
)

// tailleMaxCorpsNote : corps maximal de PUT /api/fichier. Le contenu lui-même
// est limité à 10 Mio ; la marge couvre l'échappement JSON (sauts de ligne,
// guillemets… prennent 2 octets ou plus une fois encodés).
const tailleMaxCorpsNote = 2*fichiers.TailleMaxNote + 64<<10

// Écritures volumineuses : au-delà de seuilEcritureVolumineuse (ou de taille
// inconnue), une écriture occupe l'une des placesEcrituresVolumineuses ; le
// décodage d'un corps de 20 Mio mobilise plusieurs fois cette taille en
// mémoire, et plusieurs en parallèle suffiraient à épuiser un petit
// conteneur. Sans place libre après attenteEcritureVolumineuse : 503.
const (
	seuilEcritureVolumineuse    = 1 << 20 // 1 Mio
	placesEcrituresVolumineuses = 2
	attenteEcritureVolumineuse  = 15 * time.Second
)

// Lectures volumineuses : renvoyer une note de plus de
// seuilEcritureVolumineuse en JSON mobilise aussi plusieurs fois sa taille
// (contenu, chaîne, encodage) ; trente lectures parallèles d'une note de
// 4 Mio dépassaient 250 Mo. Au-delà du seuil, une lecture occupe l'une des
// placesLecturesVolumineuses (attente bornée, puis 503).
const placesLecturesVolumineuses = 2

// placeLectureVolumineuse réserve si nécessaire une place de lecture
// volumineuse pour chemin. Renvoie la fonction qui la libère, ou nil si la
// réponse (503) est déjà écrite. Chemin invalide ou introuvable : aucune
// place (la lecture qui suit renverra l'erreur).
func (s *Serveur) placeLectureVolumineuse(w http.ResponseWriter, r *http.Request, chemin string) func() {
	f, info, err := s.notes.OuvrirBrut(chemin)
	if err != nil {
		return func() {}
	}
	_ = f.Close()
	if info.Size() <= seuilEcritureVolumineuse {
		return func() {}
	}
	attente := s.attenteEcriture
	if attente <= 0 {
		attente = attenteEcritureVolumineuse
	}
	minuteur := time.NewTimer(attente)
	defer minuteur.Stop()
	select {
	case s.placesLecture <- struct{}{}:
		return func() { <-s.placesLecture }
	case <-minuteur.C:
		w.Header().Set("Retry-After", "5")
		erreurJSON(w, r, http.StatusServiceUnavailable, "Serveur occupé par d'autres lectures volumineuses, réessayez dans un instant.")
		return nil
	case <-r.Context().Done():
		return nil
	}
}

// politiqueBrut : CSP des fichiers servis bruts (un SVG ou un PDF ne peut
// exécuter aucun script ni charger de ressource externe).
// frame-ancestors 'self' : seules les pages de l'application peuvent les
// intégrer (doublé par X-Frame-Options: SAMEORIGIN).
const politiqueBrut = "sandbox; default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; frame-ancestors 'self'"

// typesBruts : liste blanche des types servis tels quels ; tout le reste (et
// les PDF) est proposé en téléchargement.
var typesBruts = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".pdf":  "application/pdf",
	".txt":  "text/plain; charset=utf-8",
	".md":   "text/plain; charset=utf-8",
}

// routesNotes enregistre les routes d'accès aux notes (toutes avec session).
func (s *Serveur) routesNotes(mux *http.ServeMux) {
	route := func(motif string, h http.HandlerFunc) {
		mux.Handle(motif, s.exigerSession(h))
	}
	route("GET /api/arbre", s.arbre)
	route("GET /api/fichier", s.lireFichier)
	route("PUT /api/fichier", s.ecrireFichier)
	route("GET /api/brut", s.brut)
	route("POST /api/dossier", s.creerDossier)
	route("POST /api/deplacer", s.deplacer)
	route("POST /api/corbeille", s.corbeille)
	route("GET /api/recherche", s.recherche)
	route("GET /api/liens/resoudre", s.resoudreLien)
	route("GET /api/fichiers", s.listeFichiers)
	route("POST /api/televerser", s.televerser)
	route("GET /api/liens/entrants", s.liensEntrants)
	route("GET /api/corbeille", s.listerCorbeille)
	route("POST /api/corbeille/restaurer", s.restaurer)
	route("GET /api/preferences", s.lirePreferences)
	route("PUT /api/preferences", s.ecrirePreferences)
	route("GET /api/historique", s.historique)
	route("GET /api/historique/version", s.lireVersion)
	route("POST /api/historique/restaurer", s.restaurerVersion)
	route("POST /api/fichier/case", s.basculerCase)
	route("GET /api/taches", s.taches)
	route("GET /api/etiquettes", s.etiquettes)
	route("GET /api/etiquettes/notes", s.notesEtiquetees)
}

// erreurFichiers traduit une erreur du service de fichiers en réponse HTTP.
// Les erreurs inattendues sont journalisées (jamais le contenu des notes) et
// renvoyées sous un message générique, sans aucun chemin du serveur.
func (s *Serveur) erreurFichiers(w http.ResponseWriter, r *http.Request, err error) {
	var conflit *fichiers.ErreurConflit
	switch {
	case errors.As(err, &conflit):
		ecrireJSON(w, http.StatusConflict, map[string]any{
			"erreur": messagePour(r, conflit.Error()), "conflit": true, "versionActuelle": conflit.VersionActuelle,
		})
	case errors.Is(err, fichiers.ErrTropGrosPreferences):
		erreurJSON(w, r, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, fichiers.ErrCheminInvalide), errors.Is(err, fichiers.ErrNomInterdit),
		errors.Is(err, fichiers.ErrPreferencesInvalides), errors.Is(err, fichiers.ErrDemandeInvalide):
		erreurJSON(w, r, http.StatusBadRequest, err.Error())
	case errors.Is(err, fichiers.ErrOccupe):
		w.Header().Set("Retry-After", "2")
		erreurJSON(w, r, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, fichiers.ErrEstUnDossier):
		erreurJSON(w, r, http.StatusBadRequest, err.Error())
	case errors.Is(err, fichiers.ErrIntrouvable):
		erreurJSON(w, r, http.StatusNotFound, err.Error())
	case errors.Is(err, fichiers.ErrExisteDeja):
		erreurJSON(w, r, http.StatusConflict, err.Error())
	case errors.Is(err, fichiers.ErrTropGros):
		erreurJSON(w, r, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, fichiers.ErrNonPrisEnCharge):
		erreurJSON(w, r, http.StatusForbidden, err.Error())
	default:
		s.journal.Error("accès aux fichiers impossible", "methode", r.Method, "route", cheminJournal(r.URL.Path), "erreur", err)
		erreurJSON(w, r, http.StatusInternalServerError, "Erreur lors de l'accès aux fichiers.")
	}
}

// lireJSON décode le corps JSON de la requête dans v.
func lireJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		erreurJSON(w, r, http.StatusUnsupportedMediaType, "Format de requête attendu : JSON.")
		return false
	}
	return decoderCorps(w, r, r.Body, v)
}

// decoderCorps décode un unique objet JSON lu dans corps (champs inconnus
// refusés). Tout ce qui suit l'objet, hormis des blancs, est refusé : un
// corps « {…}{…} » ou « {…}x » n'est pas une requête valide. Corps trop
// gros : 413 ; sinon 400. Renvoie false si la réponse d'erreur est envoyée.
func decoderCorps(w http.ResponseWriter, r *http.Request, corps io.Reader, v any) bool {
	dec := json.NewDecoder(corps)
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		if _, fin := dec.Token(); fin != io.EOF {
			err = fin
			if err == nil {
				err = errors.New("données après l'objet JSON")
			}
		}
	}
	if err != nil {
		var trop *http.MaxBytesError
		if errors.As(err, &trop) {
			erreurJSON(w, r, http.StatusRequestEntityTooLarge, "Requête trop volumineuse.")
		} else {
			erreurJSON(w, r, http.StatusBadRequest, "Requête invalide.")
		}
		return false
	}
	return true
}

func (s *Serveur) arbre(w http.ResponseWriter, r *http.Request) {
	racine, err := s.notes.Arbre()
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"racine": racine})
}

func (s *Serveur) lireFichier(w http.ResponseWriter, r *http.Request) {
	chemin := r.URL.Query().Get("chemin")
	liberer := s.placeLectureVolumineuse(w, r, chemin)
	if liberer == nil {
		return
	}
	defer liberer()
	contenu, version, err := s.notes.Lire(chemin)
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	modifiable := utf8.Valid(contenu)
	texte := ""
	if modifiable {
		texte = string(contenu)
	}
	ecrireJSON(w, http.StatusOK, map[string]any{
		"chemin": chemin, "contenu": texte, "version": version, "modifiable": modifiable,
	})
}

type demandeEcriture struct {
	Chemin          string `json:"chemin"`
	Contenu         string `json:"contenu"`
	VersionAttendue string `json:"versionAttendue"`
}

func (s *Serveur) ecrireFichier(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > tailleMaxCorpsNote {
		// Refus avant de prendre une place d'écriture volumineuse et de lire
		// jusqu'à 20 Mio pour rien.
		refuserCorpsTropGros(w, r)
		return
	}
	if r.ContentLength < 0 || r.ContentLength > seuilEcritureVolumineuse {
		attente := s.attenteEcriture
		if attente <= 0 {
			attente = attenteEcritureVolumineuse
		}
		minuteur := time.NewTimer(attente)
		select {
		case s.placesEcriture <- struct{}{}:
			minuteur.Stop()
			defer func() { <-s.placesEcriture }()
		case <-minuteur.C:
			w.Header().Set("Retry-After", "5")
			erreurJSON(w, r, http.StatusServiceUnavailable,
				"Serveur occupé par d'autres enregistrements volumineux, réessayez dans un instant.")
			return
		case <-r.Context().Done():
			minuteur.Stop()
			return // client parti : rien n'a été écrit
		}
	}
	var d demandeEcriture
	if !lireJSON(w, r, &d) {
		return
	}
	contenu := []byte(d.Contenu)
	d.Contenu = "" // la chaîne décodée peut être libérée pendant l'écriture
	version, err := s.notes.Ecrire(d.Chemin, contenu, d.VersionAttendue)
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]string{"version": version})
}

func (s *Serveur) brut(w http.ResponseWriter, r *http.Request) {
	f, info, err := s.notes.OuvrirBrut(r.URL.Query().Get("chemin"))
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	defer f.Close()
	s.servirBrut(w, r, f, info)
}

// servirBrut envoie un fichier avec les en-têtes protecteurs des fichiers
// bruts (type de la liste blanche, CSP « sandbox », PDF et types inconnus en
// téléchargement).
func (s *Serveur) servirBrut(w http.ResponseWriter, r *http.Request, f io.ReadSeeker, info fs.FileInfo) {
	nom := info.Name()
	h := w.Header()
	ext := strings.ToLower(path.Ext(nom))
	t, ok := typesBruts[ext]
	if !ok {
		t = "application/octet-stream"
	}
	h.Set("Content-Type", t)
	// Les PDF sont téléchargés : la CSP « sandbox » empêche les navigateurs de
	// les afficher, et l'afficheur PDF intégré n'est pas une surface à exposer.
	if !ok || ext == ".pdf" {
		disp := mime.FormatMediaType("attachment", map[string]string{"filename": nom})
		if disp == "" {
			disp = "attachment"
		}
		h.Set("Content-Disposition", disp)
	}
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", politiqueBrut)
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "private, no-cache")
	}
	http.ServeContent(w, r, nom, info.ModTime(), f)
}

type demandeChemin struct {
	Chemin string `json:"chemin"`
}

func (s *Serveur) creerDossier(w http.ResponseWriter, r *http.Request) {
	var d demandeChemin
	if !lireJSON(w, r, &d) {
		return
	}
	if err := s.notes.CreerDossier(d.Chemin); err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusCreated, map[string]string{"chemin": d.Chemin})
}

type demandeDeplacement struct {
	De         string `json:"de"`
	Vers       string `json:"vers"`
	MajLiens   bool   `json:"majLiens"`
	Simulation bool   `json:"simulation"`
}

func (s *Serveur) deplacer(w http.ResponseWriter, r *http.Request) {
	var d demandeDeplacement
	if !lireJSON(w, r, &d) {
		return
	}
	res, err := s.notes.Deplacer(r.Context(), d.De, d.Vers, d.MajLiens, d.Simulation)
	if err != nil {
		if r.Context().Err() != nil {
			return // client parti : rien n'a été déplacé
		}
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{
		"fichiersModifies": res.FichiersModifies,
		"echecs":           nonNul(res.Echecs),
		"nonAnalysees":     nonNul(res.NonAnalysees),
	})
}

func (s *Serveur) corbeille(w http.ResponseWriter, r *http.Request) {
	var d demandeChemin
	if !lireJSON(w, r, &d) {
		return
	}
	cible, err := s.notes.MettreALaCorbeille(d.Chemin)
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]string{"chemin": cible})
}

// recherche : GET /api/recherche?q=&dossier=&etiquette=&tri= →
// {"resultats": [{"chemin", "nom", "extraits", "modifie"}]}. dossier,
// etiquette et tri (pertinence | date | nom) sont facultatifs ; q peut être
// vide si etiquette est donnée (notes de l'étiquette, sans extraits).
func (s *Serveur) recherche(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	q := params.Get("q")
	filtres := fichiers.FiltresRecherche{
		Dossier:   params.Get("dossier"),
		Etiquette: params.Get("etiquette"),
		Tri:       params.Get("tri"),
	}
	vide := strings.TrimSpace(q) == ""
	if !(vide && strings.TrimSpace(filtres.Etiquette) != "") &&
		utf8.RuneCountInString(fichiers.Normaliser(strings.TrimSpace(q))) < fichiers.RechercheMinCaracteres {
		erreurJSON(w, r, http.StatusBadRequest, "La recherche doit contenir au moins 2 caractères.")
		return
	}
	res, err := s.notes.RechercherAvec(r.Context(), q, filtres)
	if err != nil {
		if r.Context().Err() != nil {
			return // client parti
		}
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"resultats": res})
}

// maxCiblesResolution : nombre maximal de cibles résolues en une requête.
const maxCiblesResolution = 200

// resoudreLien résout une cible (« cible=x » → {"chemin": …|null}) ou un lot
// de cibles (plusieurs « cible= » → {"resultats": {"<cible>": …|null}}).
func (s *Serveur) resoudreLien(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cibles, depuis := q["cible"], q.Get("depuis")
	if len(cibles) > maxCiblesResolution {
		erreurJSON(w, r, http.StatusBadRequest, "Trop de liens à résoudre en une fois (200 au plus).")
		return
	}
	resoudre := func(cible string) (*string, error) {
		p, ok, err := s.notes.ResoudreLien(cible, depuis)
		if err != nil || !ok {
			return nil, err
		}
		return &p, nil
	}
	if len(cibles) <= 1 {
		chemin, err := resoudre(q.Get("cible"))
		if err != nil {
			s.erreurFichiers(w, r, err)
			return
		}
		ecrireJSON(w, http.StatusOK, map[string]any{"chemin": chemin})
		return
	}
	resultats := make(map[string]*string, len(cibles))
	for _, c := range cibles {
		if _, fait := resultats[c]; fait {
			continue
		}
		chemin, err := resoudre(c)
		if err != nil {
			s.erreurFichiers(w, r, err)
			return
		}
		resultats[c] = chemin
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"resultats": resultats})
}

// listeFichiers renvoie la liste plate et triée des fichiers visibles.
func (s *Serveur) listeFichiers(w http.ResponseWriter, r *http.Request) {
	liste, err := s.notes.Fichiers()
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"fichiers": nonNul(liste)})
}

// nonNul renvoie une liste vide plutôt que nil (JSON « [] » et non « null »).
func nonNul(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}
