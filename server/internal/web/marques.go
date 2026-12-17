package web

import (
	"net/http"
)

// Historique des versions, cases à cocher, tâches et étiquettes (session
// requise pour toutes ces routes).

// historique : GET /api/historique?chemin= → {"versions": [{"id", "date",
// "taille"}]}, la plus récente d'abord.
func (s *Serveur) historique(w http.ResponseWriter, r *http.Request) {
	versions, err := s.notes.Historique(r.URL.Query().Get("chemin"))
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"versions": versions})
}

// lireVersion : GET /api/historique/version?chemin=&id= → {"contenu"}.
func (s *Serveur) lireVersion(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	contenu, err := s.notes.LireVersion(q.Get("chemin"), q.Get("id"))
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]string{"contenu": string(contenu)})
}

type demandeRestaurationVersion struct {
	Chemin          string `json:"chemin"`
	ID              string `json:"id"`
	VersionAttendue string `json:"versionAttendue"`
}

// restaurerVersion : POST /api/historique/restaurer {"chemin", "id",
// "versionAttendue"} → {"version"} ; 409 comme PUT /api/fichier si la note a
// changé.
func (s *Serveur) restaurerVersion(w http.ResponseWriter, r *http.Request) {
	var d demandeRestaurationVersion
	if !lireJSON(w, r, &d) {
		return
	}
	version, err := s.notes.RestaurerVersion(d.Chemin, d.ID, d.VersionAttendue)
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]string{"version": version})
}

type demandeCase struct {
	Chemin  string  `json:"chemin"`
	Ligne   int     `json:"ligne"`
	Attendu *string `json:"attendu"`
	Cochee  *bool   `json:"cochee"`
}

// basculerCase : POST /api/fichier/case {"chemin", "ligne", "attendu",
// "cochee"} → {"version"} ; 409 {"erreur", "conflit": true,
// "versionActuelle"} si la ligne a changé.
func (s *Serveur) basculerCase(w http.ResponseWriter, r *http.Request) {
	var d demandeCase
	if !lireJSON(w, r, &d) {
		return
	}
	if d.Attendu == nil || d.Cochee == nil || d.Ligne < 1 {
		erreurJSON(w, r, http.StatusBadRequest, "Requête invalide : « ligne », « attendu » et « cochee » sont obligatoires.")
		return
	}
	version, err := s.notes.BasculerCase(d.Chemin, d.Ligne, *d.Attendu, *d.Cochee)
	if err != nil {
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]string{"version": version})
}

// taches : GET /api/taches → {"taches": [{"chemin", "ligne", "texte",
// "cochee"}], "tronque"}.
func (s *Serveur) taches(w http.ResponseWriter, r *http.Request) {
	taches, tronque, err := s.notes.Taches(r.Context())
	if err != nil {
		if r.Context().Err() != nil {
			return // client parti
		}
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"taches": taches, "tronque": tronque})
}

// etiquettes : GET /api/etiquettes → {"etiquettes": [{"nom", "nombre"}]}.
func (s *Serveur) etiquettes(w http.ResponseWriter, r *http.Request) {
	et, err := s.notes.Etiquettes(r.Context())
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"etiquettes": et})
}

// notesEtiquetees : GET /api/etiquettes/notes?nom= → {"notes": [{"chemin",
// "nom"}]} (sous-étiquettes comprises).
func (s *Serveur) notesEtiquetees(w http.ResponseWriter, r *http.Request) {
	notes, err := s.notes.NotesEtiquetees(r.Context(), r.URL.Query().Get("nom"))
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		s.erreurFichiers(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"notes": notes})
}
