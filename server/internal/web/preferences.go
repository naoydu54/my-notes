package web

import (
	"encoding/json"
	"errors"
	"net/http"

	"notes-app/server/internal/fichiers"
)

// liensEntrants : GET /api/liens/entrants?chemin=… → [{"chemin", "liens"}]
// (notes qui pointent vers ce fichier ou ce dossier, triées par chemin).
func (s *Serveur) liensEntrants(w http.ResponseWriter, r *http.Request) {
	res, err := s.notes.LiensEntrants(r.Context(), r.URL.Query().Get("chemin"))
	if err != nil {
		if r.Context().Err() != nil {
			return // client parti
		}
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, res)
}

// listerCorbeille : GET /api/corbeille → [{"chemin", "origine", "type",
// "taille", "modifie"}].
func (s *Serveur) listerCorbeille(w http.ResponseWriter, r *http.Request) {
	res, err := s.notes.ListerCorbeille()
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, res)
}

// restaurer : POST /api/corbeille/restaurer {"chemin": ".trash/…"} →
// {"chemin": "<chemin restauré>"} ; 409 si l'origine est occupée.
func (s *Serveur) restaurer(w http.ResponseWriter, r *http.Request) {
	var d demandeChemin
	if !lireJSON(w, r, &d) {
		return
	}
	origine, err := s.notes.Restaurer(d.Chemin)
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]string{"chemin": origine})
}

// lirePreferences : GET /api/preferences → {"preferences", "version"}.
func (s *Serveur) lirePreferences(w http.ResponseWriter, r *http.Request) {
	p, version, err := s.notes.LirePreferences()
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"preferences": p, "version": version})
}

type demandePreferences struct {
	Preferences json.RawMessage `json:"preferences"`
	Version     *string         `json:"version"`
}

// ecrirePreferences : PUT /api/preferences {"preferences", "version"} →
// {"version"} ; 409 {"erreur", "conflit": true, "version", "preferences"}
// si les préférences ont changé depuis leur lecture.
func (s *Serveur) ecrirePreferences(w http.ResponseWriter, r *http.Request) {
	var d demandePreferences
	if !lireJSON(w, r, &d) {
		return
	}
	if d.Preferences == nil || d.Version == nil {
		erreurJSON(w, r, http.StatusBadRequest, "Requête invalide : « preferences » et « version » sont obligatoires.")
		return
	}
	version, err := s.notes.EcrirePreferences(d.Preferences, *d.Version)
	var conflit *fichiers.ErreurConflitPreferences
	switch {
	case errors.As(err, &conflit):
		ecrireJSON(w, http.StatusConflict, map[string]any{
			"erreur": messagePour(r, conflit.Error()), "conflit": true,
			"version": conflit.Version, "preferences": conflit.Preferences,
		})
	case err != nil:
		s.erreurFichiers(w, r, err)
	default:
		ecrireJSON(w, http.StatusOK, map[string]string{"version": version})
	}
}
